package main

import (
	"context"
	"errors"
	"io"
	"math"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// mostEntries is the most one listing shows, the bound of its limit.
const mostEntries = 100000

func listCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "archive.list",
		Summary:  "What an archive holds, and what unpacking it would refuse or change",
		Keywords: []string{"contents", "inspect", "zip", "tar", "bomb", "traversal"},
		Examples: []plugin.Example{
			{Title: "look inside before unpacking", Inputs: map[string]any{"file": "~/Downloads/release.tar.gz"}},
			{Title: "only what is wrong with it", Inputs: map[string]any{"file": "~/Downloads/bundle.zip", "problems": true}},
			{Title: "one folder of a large one", Inputs: map[string]any{"file": "~/Downloads/release.tar.gz", "folder": "docs"}},
		},
		Description: "Every entry — name, kind, size, when it was changed, and for a zip what it is compressed to — with what " +
			"`archive.unpack` would refuse about it: a path that climbs out of the folder or is absolute, a " +
			"link that leads out or that a later entry is written through, a device file, a zip entry that is " +
			"encrypted or compressed in a way this does not read, a second entry for the same path. Below the table, the verdict, and what the archive unpacks to against the " +
			"operator's bounds: on the whole of it, whatever `folder` and `problems` leave out of the table.\n\n" +
			"Nothing is written. A tar is decompressed to be listed, counted against the same bounds as an " +
			"unpacking, so a bomb is stopped here too.",
		Agent: "Lists an archive's entries (name, kind, size, date, mode) with what archive.unpack would refuse or change, " +
			"and a verdict on the whole archive. `problems` shows only the entries with one, `folder` only what is in " +
			"that folder of the archive, at any depth. Writes nothing.",
		Safety:     plugin.Read,
		Idempotent: true,
		Actions: []plugin.Action{
			opensEntry(),
			{Key: "u", Label: "unpack", Target: "archive.unpack", Source: plugin.ActionSelf},
		},
		Inputs: append([]plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the archive"},
			{Name: "folder", Type: plugin.String, Default: ".", Suggest: suggestNames(true),
				Help: "only what is in this folder of the archive, at any depth"},
			{Name: "problems", Type: plugin.Bool, Default: false, Help: "only the entries unpacking would refuse or change"},
			{Name: "limit", Short: "n", Type: plugin.Int, Config: "list.limit", Default: 500, Min: 1, Max: mostEntries,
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
	fileCol, fileCell := fileColumn(req, src)
	t := view.Table{Columns: append([]view.Column{{Name: "Name", Kind: view.KindName}, col("Kind"), {Name: "Size", Kind: view.KindBytes},
		{Name: "Packed", Kind: view.KindBytes, Priority: 3}, {Name: "Modified", Kind: view.KindTimestamp, Priority: 2},
		{Name: "Mode", Priority: 1}, {Name: "Problem", Kind: view.KindStatus}}, fileCol...)}
	folder := folderOf(req.String("folder"))
	refused, changed, listed, shown := 0, 0, 0, 0
	// What the entries say they hold. A zip is listed from its directory and a tar's holes
	// are not read, so what was decompressed for the listing is less than what unpacking
	// would write.
	said := int64(0)
	tooMany := false
	err := src.walk(b, func(e entry, content io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		clean, problems := j.check(e)
		if j.over(req.Int("max-entries")) {
			tooMany = true
			return errStop
		}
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
		if (onlyProblems && len(problems) == 0) || !within(clean, folder) {
			return nil
		}
		if listed++; shown >= limit {
			return nil
		}
		shown++
		if e.kind != kindFile {
			size, e.packed = -1, -1
		}
		t.Add(append([]view.Cell{nameCell(e), view.Plain(e.kind.String()), sizeCell(size), sizeCell(e.packed),
			whenCell(e.mtime), view.Plain(modeText(e)), problemCell(problems)}, fileCell...)...)
		return nil
	})
	// The walk that stopped at a bound has counted what it read and no further.
	// A list of more than the rows is counted to there and goes on past it,
	// which is what More says (view.Table.More): a higher limit shows more of
	// what was read. One that shows all of what was read has no count to give,
	// the rows not being all the archive holds, and no limit to raise.
	stopped := tooMany || errors.Is(err, errOverBudget)
	switch {
	case !stopped:
		t.Total = listed
	case listed > shown:
		t.Total, t.More = listed, true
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
		verdict = "archive.unpack would refuse it: " + format.CountOf(refused, "entry") + " with a problem"
		if folder == "." {
			verdict += " above"
		}
	default:
		verdict = "archive.unpack would unpack it: " + format.CountOf(j.count, "entry") + ", " + format.Bytes(max(said, b.used())) +
			" decompressed from " + format.Bytes(src.size)
		if changed > 0 {
			verdict += ", changing " + format.CountOf(changed, "entry") + "'s mode"
		}
	}
	// Beside a listing that has every entry, and about what is missing from one that stopped.
	t.Warnings = append(t.Warnings, view.Error{Code: "archive.verdict", Message: verdict, Advisory: err == nil})
	if t.Total > shown {
		of := strconv.Itoa(t.Total)
		if t.More {
			of = "at least " + of
		}
		t.Warnings = append(t.Warnings, view.Error{Code: "archive.list.partial",
			Message: "showing " + strconv.Itoa(shown) + " of " + of + " entries",
			Hint:    showMoreHint(req.Surface(), limit)})
	}
	if len(t.Rows) == 0 {
		t.Empty = "no entries"
		if onlyProblems {
			t.Empty = "no entry has a problem"
		}
		if folder != "." {
			t.Empty = "nothing in " + plugin.ListedName(folder+"/")
			if onlyProblems {
				t.Empty = "no entry in " + plugin.ListedName(folder+"/") + " has a problem"
			}
		}
	}
	return t, nil
}

var errStop = errors.New("stop")

// showMoreHint is how to see more of a listing cut at limit, where there is a
// way to.
func showMoreHint(sf plugin.Surface, limit int) string {
	if limit >= mostEntries {
		return strconv.Itoa(mostEntries) + " is the most one call lists"
	}
	return sf.InputName("limit") + " shows more"
}

// nameCell is the entry's name as a list of names draws one, and where a link leads beside
// it, when that could be read. Whoever made the archive chose both: a line break or an escape in one is spelled out,
// where a terminal would show another, ordinary name.
//
// A name that is not UTF-8 has its drawing for a value too: no value can hold the name, and
// archive.show finds the entry by the drawing, where a row with no value opens nothing.
func nameCell(e entry) view.Cell {
	c := view.Name(e.name)
	if !utf8.ValidString(e.name) && view.ValueOK(view.KindName, c.Text) {
		c.Value = c.Text
	}
	if e.link != "" && (e.kind == kindSymlink || e.kind == kindHardlink) {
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

// whenCell is when an entry was changed, or nothing for one that does not say: a tar made
// to come out the same each time has 0 there, which is the first of January 1970.
func whenCell(when time.Time) view.Cell {
	if when.Unix() <= 0 {
		return view.Plain("")
	}
	return view.Ago(when)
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
		return view.Status(texts(ps), view.GradeFail)
	}
	return view.Status(texts(ps), view.GradeWarn)
}

func itoa(n int) string { return strconv.Itoa(n) }
