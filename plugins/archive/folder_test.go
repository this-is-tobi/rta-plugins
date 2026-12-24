package main

import (
	"archive/tar"
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// treeItems are what the folder tests list: folders the archive names and folders it only
// implies, the way zips made by a library leave them out.
var treeItems = []item{
	{name: "readme.md", body: "# hello\n"},
	{name: "docs/", typ: tar.TypeDir, mode: 0o755},
	{name: "docs/a.txt", body: "a"},
	{name: "docs/deep/b.txt", body: "bb"},
	{name: "docs-old/c.txt", body: "ccc"},
}

func namesIn(tbl view.Table) []string {
	var names []string
	for i := range tbl.Rows {
		names = append(names, tbl.Value(i, 0))
	}
	return names
}

func TestAFolderOfAnArchiveIsListedAlone(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, append(slices.Clone(treeItems), item{name: "../out", body: "x"}))
	for folder, want := range map[string]string{
		"docs": "docs/ docs/a.txt docs/deep/b.txt", "docs/": "docs/ docs/a.txt docs/deep/b.txt", "./docs/deep": "docs/deep/b.txt",
		"docs-old": "docs-old/c.txt", "nowhere": "", ".": "readme.md docs/ docs/a.txt docs/deep/b.txt docs-old/c.txt ../out",
	} {
		v, err := run(t, "archive.list", map[string]any{"file": arc, "folder": folder})
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		if got := strings.Join(namesIn(tbl), " "); got != want {
			t.Errorf("%q lists %q, want %q", folder, got, want)
		}
		if len(tbl.Rows) != tbl.Total {
			t.Errorf("%q: %d rows of %d", folder, len(tbl.Rows), tbl.Total)
		}
		if verdict := tbl.Warnings[0].Message; !strings.Contains(verdict, "would refuse it: 1 entry with a problem") {
			t.Errorf("%q: verdict %q, want the whole archive judged whatever is listed", folder, verdict)
		}
	}
	v, err := run(t, "archive.list", map[string]any{"file": arc, "folder": "nowhere"})
	if err != nil || v.(view.Table).Empty != "nothing in nowhere/" {
		t.Errorf("empty = %q, %v", v.(view.Table).Empty, err)
	}
	v, err = run(t, "archive.list", map[string]any{"file": arc, "folder": "docs", "limit": 1})
	if err != nil || len(v.(view.Table).Rows) != 1 || v.(view.Table).Total != 3 {
		t.Errorf("a limit of 1 in docs: %d rows of %d, want 1 of 3", len(v.(view.Table).Rows), v.(view.Table).Total)
	}
}

// A warning beside an answer says something of it is missing, unless it says it does not, and
// a screen heads the page as partial for it.
func TestOnlyAListingWithSomethingMissingIsPartial(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, treeItems)
	for name, tc := range map[string]struct {
		inputs  map[string]any
		partial bool
	}{
		"whole":            {map[string]any{}, false},
		"one folder of it": {map[string]any{"folder": "docs"}, false},
		"cut by the limit": {map[string]any{"limit": 2}, true},
		"too many entries": {map[string]any{"max-entries": 2}, true},
	} {
		inputs := tc.inputs
		inputs["file"] = arc
		v, err := run(t, "archive.list", inputs)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(view.WarningsOf(v), func(w view.Error) bool { return !w.Advisory }); got != tc.partial {
			t.Errorf("%s: partial %v, want %v: %+v", name, got, tc.partial, view.WarningsOf(v))
		}
	}
}

func TestAnEntryIsListedWithWhenItWasChanged(t *testing.T) {
	dir := t.TempDir()
	when := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	tarred, zippedUp := filepath.Join(dir, "a.tar.gz"), filepath.Join(dir, "a.zip")
	writeTar(t, tarred, []item{{name: "dated", body: "x", when: when}, {name: "undated", body: "x"}})
	f, err := os.Create(zippedUp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, h := range []*zip.FileHeader{{Name: "dated", Modified: when}, {Name: "undated"}} {
		w, _ := zw.CreateHeader(h)
		_, _ = w.Write([]byte("x"))
	}
	_ = zw.Close()
	_ = f.Close()
	for _, arc := range []string{tarred, zippedUp} {
		v, err := run(t, "archive.list", map[string]any{"file": arc})
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "Modified" })
		if at < 0 {
			t.Fatalf("%s has no Modified column: %+v", arc, tbl.Columns)
		}
		if got := tbl.Value(0, at); got != "2026-03-04T05:06:07Z" {
			t.Errorf("%s: dated = %q", filepath.Base(arc), got)
		}
		if tbl.Rows[1][at] != "" || tbl.Value(1, at) != "" {
			t.Errorf("%s: an entry with no date shows %q", filepath.Base(arc), tbl.Rows[1][at])
		}
	}
}

func suggestionsOf(t *testing.T, id, input string, values map[string]any) []string {
	t.Helper()
	c := Plugin().Capability(id)
	for _, f := range c.Inputs {
		if f.Name == input {
			req := plugin.CompletionRequest(c, plugin.Resolve(c, plugin.Inputs{Caller: values}))
			return f.Candidates(context.Background(), req)
		}
	}
	t.Fatalf("%s has no input %s", id, input)
	return nil
}

// The shell asks on a press of tab and gives no text typed, so the answer is every folder,
// the ones the archive only implies included.
func TestAFolderIsCompletedFromTheArchive(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.tar.gz")
	writeTar(t, arc, treeItems)
	if got := strings.Join(suggestionsOf(t, "archive.list", "folder", map[string]any{"file": arc}), " "); got != "docs-old/ docs/ docs/deep/" {
		t.Errorf("folders = %q", got)
	}
	dotted := filepath.Join(dir, "dotted.tar.gz")
	writeTar(t, dotted, []item{{name: "./", typ: tar.TypeDir}, {name: "./docs/", typ: tar.TypeDir}, {name: "./docs/deep/b.txt", body: "b"}})
	if got := strings.Join(suggestionsOf(t, "archive.list", "folder", map[string]any{"file": dotted}), " "); got != "./docs/ ./docs/deep/" {
		t.Errorf("folders = %q, want each once and as the archive spells it", got)
	}
	for _, missing := range []string{"", filepath.Join(dir, "none.zip"), filepath.Join(dir, "notes.txt")} {
		if got := suggestionsOf(t, "archive.list", "folder", map[string]any{"file": missing}); len(got) != 0 {
			t.Errorf("%q offers %q", missing, got)
		}
	}
}

// A person waits for a press of tab, and a stranger's archive is as long as it likes.
func TestACompletionIsBounded(t *testing.T) {
	dir := t.TempDir()
	many := []item{{name: "deep/er/x"}}
	for i := range maxSuggested - 1 {
		many = append(many, item{name: itoa(i) + "/", typ: tar.TypeDir})
	}
	arc := filepath.Join(dir, "many.tar.gz")
	writeTar(t, arc, many)
	got := suggestionsOf(t, "archive.list", "folder", map[string]any{"file": arc})
	if len(got) != maxSuggested || !slices.Contains(got, "deep/") || slices.Contains(got, "deep/er/") {
		t.Errorf("%d folders are offered, the deepest among them %v, want %d and the deepest left out",
			len(got), slices.Contains(got, "deep/er/"), maxSuggested)
	}
	long := filepath.Join(dir, "long.tar.gz")
	writeTar(t, long, []item{{name: "near/", typ: tar.TypeDir}, {name: "zeros", body: string(make([]byte, suggestedFrom+1<<20))}, {name: "far/", typ: tar.TypeDir}})
	if got := strings.Join(suggestionsOf(t, "archive.list", "folder", map[string]any{"file": long}), " "); got != "near/" {
		t.Errorf("folders = %q, want the ones near the start", got)
	}
}

// A tar holds a path of any length, and each folder on the way of one is looked up: one entry
// of a few hundred bytes compressed held archive.list for minutes.
func TestAPathNoFileSystemTakesIsRefusedAndNotWalked(t *testing.T) {
	dir := t.TempDir()
	for name, path := range map[string]string{
		"deep":   strings.Repeat("d/", 20_000) + "a.txt",
		"folded": strings.Repeat("d/../", 20_000) + "a.txt",
	} {
		arc := filepath.Join(dir, name+".tar.gz")
		writeTar(t, arc, []item{{name: "fine.txt", body: "ok"}, {name: path, body: "x"}})
		into := filepath.Join(dir, "out-"+name)
		_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
		if code(err) != "archive.refused" || !strings.Contains(err.Error(), "a path longer than a file system takes") {
			t.Errorf("%s: %v", name, err)
		}
		if got := entries(t, into); len(got) != 0 {
			t.Errorf("%s: written: %v", name, got)
		}
		if got := strings.Join(suggestionsOf(t, "archive.list", "folder", map[string]any{"file": arc}), " "); got != "" {
			t.Errorf("%s: %d bytes of folders are offered", name, len(got))
		}
	}
	// The longest there is, as deep as it goes.
	longest := strings.Repeat("d/", maxPath/2-1) + "ab"
	arc := filepath.Join(dir, "longest.tar.gz")
	writeTar(t, arc, []item{{name: longest, body: "x"}})
	if got := verdictOf(t, map[string]any{"file": arc}); !strings.Contains(got, "would unpack it: 1 entry") {
		t.Errorf("%d bytes: %q", len(longest), got)
	}
}
