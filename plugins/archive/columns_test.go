package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A line too short for an archive's entries gives up what an entry packs to,
// then its mode, and never what is wrong with it: a mode that unpacking would
// change is said there too.
func TestAnEntryGivesUpItsPackedSizeAndItsModeBeforeItsProblem(t *testing.T) {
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
	if title, got := tbl.Columns[tbl.TitleColumn()].Name, strings.Join(spare, ", "); title != "Name" || got != "Packed, Mode" {
		t.Errorf("a row is headed by %s and gives up %s, want Name, and Packed, Mode", title, got)
	}
	if problem := tbl.Rows[0][len(tbl.Columns)-1]; !strings.Contains(problem, "setuid") {
		t.Errorf("problem = %q, want it to name the setuid bit the mode holds", problem)
	}
}
