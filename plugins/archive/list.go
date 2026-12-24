package main

import (
	"context"
	"errors"
	"io"
	"math"
	"strconv"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func listCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "archive.list",
		Summary:  "What an archive holds, and what unpacking it would refuse or change",
		Keywords: []string{"contents", "inspect", "zip", "tar", "bomb", "traversal"},
		Examples: []plugin.Example{
			{Title: "look inside before unpacking", Inputs: map[string]any{"file": "~/Downloads/release.tar.gz"}},
			{Title: "only what is wrong with it", Inputs: map[string]any{"file": "~/Downloads/bundle.zip", "problems": true}},
		},
		Description: "Every entry — name, kind, size, and for a zip what it is compressed to — with what " +
			"`archive.unpack` would refuse about it: a path that climbs out of the folder or is absolute, a " +
			"link that leads out or that a later entry is written through, a device file, a zip entry that is " +
			"encrypted or compressed in a way this does not read, a second entry for the same path. Below the table, the verdict, and what the archive unpacks to against the " +
			"operator's bounds.\n\n" +
			"Nothing is written. A tar is decompressed to be listed, counted against the same bounds as an " +
			"unpacking, so a bomb is stopped here too.",
		Agent: "Lists an archive's entries (name, kind, size, mode) with what archive.unpack would refuse or change, " +
			"and a verdict. `problems` shows only the entries with one. Writes nothing.",
		Safety:     plugin.Read,
		Idempotent: true,
		Actions:    []plugin.Action{{Key: "u", Label: "unpack", Target: "archive.unpack", Source: plugin.ActionSelf}},
		Inputs: append([]plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the archive"},
			{Name: "problems", Type: plugin.Bool, Default: false, Help: "only the entries unpacking would refuse or change"},
			{Name: "limit", Short: "n", Type: plugin.Int, Config: "list.limit", Default: 500, Min: 1, Max: 100000,
				Help: "how many entries to show"},
		}, append(limitFields(), openFields()...)...),
		Run: runList,
	}
}

func runList(ctx context.Context, req plugin.Request) (view.View, error) {
	src, verr := openSource(req, "file")
	if verr != nil {
		return nil, verr
	}
	defer src.Close()
	b := newBudget(req, src.size)
	j := newJudge()
	limit, onlyProblems := req.Int("limit"), req.Bool("problems")
	t := view.Table{Columns: []view.Column{{Name: "Name", Kind: view.KindName}, col("Kind"), {Name: "Size", Kind: view.KindBytes},
		{Name: "Packed", Kind: view.KindBytes, Priority: 2}, {Name: "Mode", Priority: 1}, {Name: "Problem", Kind: view.KindStatus}}}
	refused, changed, shown := 0, 0, 0
	// What the entries say they hold. A zip is listed from its directory and a tar's holes
	// are not read, so what was decompressed for the listing is less than what unpacking
	// would write.
	said := int64(0)
	tooMany := false
	err := src.walk(b, func(e entry, content io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if j.count >= req.Int("max-entries") {
			tooMany = true
			return errStop
		}
		_, problems := j.check(e)
		if fatalOf(problems) {
			refused++
		} else if len(problems) > 0 {
			changed++
		}
		size := e.size
		// A single compressed file says nothing of its size: read it, against
		// the budget, to know.
		if src.f.container == "" && content != nil {
			n, err := io.Copy(io.Discard, content)
			if err != nil {
				return src.readErr(err)
			}
			size = n
		}
		if e.kind == kindFile && size > 0 {
			said = min(said, math.MaxInt64-size) + size
		}
		if (onlyProblems && len(problems) == 0) || shown >= limit {
			return nil
		}
		shown++
		if e.kind != kindFile {
			size, e.packed = -1, -1
		}
		t.Add(nameCell(e), view.Plain(e.kind.String()), sizeCell(size), sizeCell(e.packed),
			view.Plain(modeText(e)), problemCell(problems))
		return nil
	})
	t.Total = shown
	if onlyProblems {
		t.Total = refused + changed
	} else if !tooMany && err == nil {
		t.Total = j.count
	}
	verdict := ""
	switch {
	case errors.Is(err, errOverBudget), err == nil && said > b.limit:
		verdict = "archive.unpack would refuse it: it unpacks to more than " + b.why
	case tooMany:
		verdict = "archive.unpack would refuse it: it holds more than " + format.CountOf(req.Int("max-entries"), "entry") + " (max-entries)"
	case err != nil && !errors.Is(err, errStop):
		return nil, err
	case refused > 0:
		verdict = "archive.unpack would refuse it: " + format.CountOf(refused, "entry") + " with a problem above"
	default:
		verdict = "archive.unpack would unpack it: " + format.CountOf(j.count, "entry") + ", " + format.Bytes(max(said, b.used())) +
			" decompressed from " + format.Bytes(src.size)
		if changed > 0 {
			verdict += ", changing " + format.CountOf(changed, "entry") + "'s mode"
		}
	}
	t.Warnings = append(t.Warnings, view.Error{Code: "archive.verdict", Message: verdict})
	if t.Total > shown {
		t.Warnings = append(t.Warnings, view.Error{Code: "archive.list.partial",
			Message: "showing " + strconv.Itoa(shown) + " of " + strconv.Itoa(t.Total) + " entries",
			Hint:    req.Surface().InputName("limit") + " shows more"})
	}
	if len(t.Rows) == 0 {
		t.Empty = "no entries"
		if onlyProblems {
			t.Empty = "no entry has a problem"
		}
	}
	return t, nil
}

var errStop = errors.New("stop")

// nameCell is the entry's name as a list of names draws one, and where a link leads beside
// it. Whoever made the archive chose both: a line break or an escape in one is spelled out,
// where a terminal would show another, ordinary name.
func nameCell(e entry) view.Cell {
	c := view.Name(e.name)
	if e.kind == kindSymlink || e.kind == kindHardlink {
		c.Text += " → " + plugin.ListedName(e.link)
	}
	c.Text = format.Clip(c.Text, 200)
	return c
}

func sizeCell(n int64) view.Cell {
	if n < 0 {
		return view.Plain("")
	}
	return view.Bytes(n)
}

func modeText(e entry) string {
	if e.kind == kindSymlink {
		return ""
	}
	return e.mode.String()
}

func problemCell(ps []problem) view.Cell {
	switch {
	case len(ps) == 0:
		return view.Plain("")
	case fatalOf(ps):
		return view.Status(texts(ps), "fail")
	}
	return view.Status(texts(ps), "warn")
}

func itoa(n int) string { return strconv.Itoa(n) }
