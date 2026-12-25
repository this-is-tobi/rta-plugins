package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A listing cut off at its bound says so. pg.table.list and pg.activity asked
// the server for exactly `limit` rows and showed whatever came back, so a
// database with a hundred tables listed with a limit of fifty read like a
// database with fifty, and a server with eighty sessions like one with fifty:
// the answer an agent would act on, on the screen somebody opened to find out
// what is there. The queries ask one row past the bound, which tells a full
// page from a page that ends on the boundary.
func TestAListingThatWasCutOffSaysSo(t *testing.T) {
	cut, err := listed(&fakeRows{cols: []string{"id"}, remaining: 4}, 3, "table", true, plugin.SurfaceMCP)
	if err != nil {
		t.Fatal(err)
	}
	if len(cut.Rows) != 3 {
		t.Errorf("rows = %d, want the bound of 3 with the extra row dropped", len(cut.Rows))
	}
	if len(cut.Warnings) != 1 || cut.Warnings[0].Code != "pg.list.partial" {
		t.Fatalf("warnings = %+v, want the one that says it stopped", cut.Warnings)
	}
	if w := cut.Warnings[0]; !strings.Contains(w.Message, "stopped at 3 tables") ||
		!strings.Contains(w.Hint, `the "limit" argument`) {
		t.Errorf("warning = %+v, want it to say it stopped at 3 tables and how to go on", w)
	}
	// A field says it too, for what reads the answer without reading the sentence.
	if !cut.More || cut.Total != 0 {
		t.Errorf("more = %v, total = %d, want a list that goes on, uncounted", cut.More, cut.Total)
	}

	whole, err := listed(&fakeRows{cols: []string{"id"}, remaining: 3}, 3, "table", true, plugin.SurfaceMCP)
	if err != nil {
		t.Fatal(err)
	}
	if len(whole.Rows) != 3 || len(whole.Warnings) != 0 || whole.More {
		t.Errorf("a listing that ends on its bound reported more: %d rows, %+v", len(whole.Rows), whole.Warnings)
	}
}

// Where the cut is the point it says nothing: the overview's five largest
// tables are five on purpose, and a warning there would name a `limit` the
// overview does not take.
func TestAListingCutOnPurposeIsQuiet(t *testing.T) {
	cut, err := listed(&fakeRows{cols: []string{"id"}, remaining: 6}, 5, "table", false, plugin.SurfaceMCP)
	if err != nil {
		t.Fatal(err)
	}
	if len(cut.Rows) != 5 || len(cut.Warnings) != 0 || cut.More {
		t.Errorf("%d rows, warnings %+v, more %v; want five rows, none and no more", len(cut.Rows), cut.Warnings, cut.More)
	}
}

// At a thousand there is no higher limit to ask for.
func TestAtTheMostAListingTakesNoHintSaysRaiseIt(t *testing.T) {
	cut, err := listed(&fakeRows{cols: []string{"id"}, remaining: mostListed + 1}, mostListed, "table", true, plugin.SurfaceCLI)
	if err != nil {
		t.Fatal(err)
	}
	if !cut.More || len(cut.Warnings) != 1 || strings.Contains(cut.Warnings[0].Hint, "raise") {
		t.Errorf("more = %v, warnings = %+v; want the list to go on and no advice to raise the limit", cut.More, cut.Warnings)
	}
}
