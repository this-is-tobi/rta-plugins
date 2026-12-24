package main

import (
	"archive/tar"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A line too short for an archive's entries gives up what an entry packs to,
// then when it was changed, then its mode, and never what is wrong with it: a mode that unpacking would
// change is said there too.
func TestAnEntryGivesUpItsPackedSizeItsDateAndItsModeBeforeItsProblem(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, []item{{name: "bin/tool", body: "x", mode: 0o4755}})
	v, err := run(t, "archive.list", map[string]any{"file": arc})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	var spare []string
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	if title, got := tbl.Columns[tbl.TitleColumn()].Name, strings.Join(spare, ", "); title != "Name" || got != "Packed, Modified, Mode" {
		t.Errorf("a row is headed by %s and gives up %s, want Name, and Packed, Modified, Mode", title, got)
	}
	if problem := tbl.Rows[0][len(tbl.Columns)-1]; !strings.Contains(problem, "setuid") {
		t.Errorf("problem = %q, want it to name the setuid bit the mode holds", problem)
	}
}

// Whoever made the archive chose its names, so each is drawn as a list of names draws one,
// and a program reads the name and the sizes themselves.
func TestAnEntryIsNamedAsItIsAndItsSizeIsANumber(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, []item{
		{name: "plain.txt", body: strings.Repeat("x", 2048), mode: 0o644},
		{name: "a\nb.txt", body: "x", mode: 0o644},
	})
	v, err := run(t, "archive.list", map[string]any{"file": arc})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	for i, want := range []struct{ text, name, size, bytes string }{
		{"plain.txt", "plain.txt", "2.0 KiB", "2048"},
		{`"a\nb.txt"`, "a\nb.txt", "1 B", "1"},
	} {
		if tbl.Rows[i][0] != want.text || tbl.Value(i, 0) != want.name || tbl.Rows[i][2] != want.size || tbl.Value(i, 2) != want.bytes {
			t.Errorf("row %d is %q named %q, of %q valued %q, want %+v", i, tbl.Rows[i][0], tbl.Value(i, 0), tbl.Rows[i][2], tbl.Value(i, 2), want)
		}
	}
}

// The reason an archive is refused for holds paths its maker chose, in the one line a person
// reads before deciding.
func TestAPathInWhatIsWrongIsDrawnAsANameIs(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, []item{
		{name: "abs", typ: tar.TypeSymlink, link: "/etc/\x1b[1mhosts"}, {name: "out", typ: tar.TypeSymlink, link: "../a\x1b[1mb"},
		{name: "l\x1b[1mk", typ: tar.TypeSymlink, link: "sub"}, {name: "l\x1b[1mk/x", body: "x"},
		{name: "f\x1b[1me", body: "x"}, {name: "f\x1b[1me/x", body: "x"},
	})
	v, err := run(t, "archive.list", map[string]any{"file": arc, "problems": true})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	for i, want := range []string{`"/etc/\u001b[1mhosts"`, `"../a\u001b[1mb"`, `through "l\u001b[1mk"`, `below "f\u001b[1me"`} {
		if i >= len(tbl.Rows) {
			t.Fatalf("%d rows", len(tbl.Rows))
		}
		if got := tbl.Rows[i][len(tbl.Columns)-1]; !strings.Contains(got, want) || strings.Contains(got, "\x1b") {
			t.Errorf("problem = %q, want %s in it", got, want)
		}
	}
}
