package main

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// imageRow is one line of `docker image ls --format json`.
//
// Size arrives as a human string ("1.6GB"), not a number — the CLI formats
// before it prints. parseSize turns it back into bytes so the overview can
// add them up and so the largest-first sort means what it says.
type imageRow struct {
	ID           string `json:"ID"`
	Repository   string `json:"Repository"`
	Tag          string `json:"Tag"`
	Size         string `json:"Size"`
	CreatedSince string `json:"CreatedSince"`
	Containers   string `json:"Containers"`
	// dangling is an untagged leftover of a rebuild — the usual answer to
	// "where did my disk go". It is docker's word and not read off the tag:
	// an image pulled by its digest has none either, and is no leftover.
	dangling bool
}

func (r imageRow) name() string {
	if r.dangling {
		return "<dangling>"
	}
	return r.Repository + ":" + r.Tag
}

// parseSize reads the CLI's formatted size back into bytes.
//
// Docker writes decimal units ("1.6GB" is 1.6 × 10^9, not 2^30), which is
// what its own `system df` totals agree with, so this uses the same base.
// An unparseable value yields 0 rather than an error: a size that could not
// be read must not fail a listing that is otherwise correct.
func parseSize(s string) int64 {
	n, _ := sizeBytes(s)
	return n
}

// sizeBytes is parseSize and whether s was a size at all, which a cell's
// value needs: a size that could not be read has no value, where a sort
// orders it as nothing. Rounded to the byte, since 4.35 × 10^9 is a hair
// under 4350000000 in floating point.
func sizeBytes(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	units := []struct {
		suffix string
		mul    float64
	}{
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"KB", 1e3}, {"B", 1},
	}
	for _, u := range units {
		if !strings.HasSuffix(s, u.suffix) {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(s, u.suffix)), 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return int64(math.Round(n * u.mul)), true
	}
	return 0, false
}

// sizeCell is a size shown as the CLI wrote it and valued as the bytes that
// text says. The CLI rounds to three significant digits before it prints, and
// hands over nothing finer, so the value is as round as the text: what a
// program compares is the figure docker reported, in bytes rather than in a
// string to take apart.
func sizeCell(s string) view.Cell {
	n, ok := sizeBytes(s)
	if !ok {
		return view.Plain(s)
	}
	return view.Size(s, n)
}

// fetchImages asks twice. Since v29 a plain `image ls` leaves the dangling images
// out, and `--all` is no way to have them back: with the classic store it lists the
// layers of every build beside them. Before v29 they are in both answers.
func fetchImages(ctx context.Context, c connection) ([]imageRow, *view.Error) {
	rows, verr := listImages(ctx, c)
	if verr != nil {
		return nil, verr
	}
	leftovers, verr := listImages(ctx, c, "--filter", "dangling=true")
	if verr != nil {
		return nil, verr
	}
	listed := map[string]bool{}
	for _, r := range rows {
		listed[r.ID] = true
	}
	dangling := map[string]bool{}
	for _, r := range leftovers {
		dangling[r.ID] = true
		if !listed[r.ID] {
			rows = append(rows, r)
		}
	}
	for i := range rows {
		rows[i].dangling = dangling[rows[i].ID]
	}
	sort.Slice(rows, func(i, j int) bool {
		return parseSize(rows[i].Size) > parseSize(rows[j].Size)
	})
	return rows, nil
}

func listImages(ctx context.Context, c connection, filter ...string) ([]imageRow, *view.Error) {
	raw, verr := run(ctx, c, append([]string{"image", "ls", "--format", "json", "--no-trunc"}, filter...)...)
	if verr != nil {
		return nil, verr
	}
	return jsonLines[imageRow](raw)
}

func imageTable(rows []imageRow) view.Table {
	// When it was made goes before the id does: every dangling image is called
	// that, and its id is the one thing that removes it.
	t := view.Table{Columns: []view.Column{
		{Name: "image"}, {Name: "id", Role: view.RoleID}, {Name: "size", Kind: view.KindBytes}, {Name: "created", Priority: 1},
	}}
	for _, r := range rows {
		t.Add(view.Plain(r.name()), view.Plain(short(r.ID)), sizeCell(r.Size), view.Plain(r.CreatedSince))
	}
	t.Total = len(t.Rows)
	return t
}

func runImageList(ctx context.Context, req plugin.Request) (view.View, error) {
	c, verr := connectionOf(req)
	if verr != nil {
		return nil, verr
	}
	rows, verr := fetchImages(ctx, c)
	if verr != nil {
		return nil, verr
	}
	t := imageTable(rows)
	t.Empty = "no images"
	return t, nil
}
