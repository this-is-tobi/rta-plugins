package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The total of a listing is what was counted, and it says the list goes on only
// where a higher limit brings more of it. A walk that stopped at a bound has
// counted what it read and no further.
func TestAListingSaysHowFarItWasCounted(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, treeItems)
	for name, tc := range map[string]struct {
		inputs map[string]any
		rows   int
		total  int
		more   bool
		said   string
	}{
		"whole":                     {map[string]any{}, 5, 5, false, ""},
		"cut by the limit":          {map[string]any{"limit": 2}, 2, 5, false, "showing 2 of 5 entries"},
		"stopped, more to show":     {map[string]any{"max-entries": 3, "limit": 2}, 2, 3, true, "showing 2 of at least 3 entries"},
		"stopped, all of it shown":  {map[string]any{"max-entries": 3}, 3, 0, false, ""},
		"stopped, only problems":    {map[string]any{"max-entries": 3, "problems": true}, 0, 0, false, ""},
		"stopped, one folder of it": {map[string]any{"max-entries": 3, "folder": "docs"}, 2, 0, false, ""},
	} {
		inputs := tc.inputs
		inputs["file"] = arc
		v, err := run(t, "archive.list", inputs)
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		if len(tbl.Rows) != tc.rows || tbl.Total != tc.total || tbl.More != tc.more {
			t.Errorf("%s: %d rows, total %d, more %v; want %d, %d, %v",
				name, len(tbl.Rows), tbl.Total, tbl.More, tc.rows, tc.total, tc.more)
		}
		said := ""
		for _, w := range tbl.Warnings {
			if w.Code == "archive.list.partial" {
				said = w.Message
			}
		}
		if said != tc.said {
			t.Errorf("%s: warning %q, want %q", name, said, tc.said)
		}
	}
}

// At a hundred thousand there is no higher limit to ask for.
func TestAtTheMostAListingHintDoesNotSayTheLimitShowsMore(t *testing.T) {
	if got := showMoreHint(plugin.SurfaceCLI, mostEntries-1); got != "--limit shows more" {
		t.Errorf("below the most: %q", got)
	}
	if got := showMoreHint(plugin.SurfaceCLI, mostEntries); strings.Contains(got, "shows more") {
		t.Errorf("at the most: %q, want no advice to raise the limit", got)
	}
}
