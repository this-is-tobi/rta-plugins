package main

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Over MCP the cursor is a bare `page.next` with no input named beside it, so
// a scroll that stopped says so in words and names the argument that continues
// it, which etcd.kv.list does for the same reason. The input is `offset`
// because the id is the first point of the next page, not the last of this one.
func TestAStoppedScrollNamesTheArgumentThatContinuesIt(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{
		"/collections/docs/points/scroll": `{"result":{"points":[
			{"id":1,"payload":{}},{"id":2,"payload":{}}
		],"next_page_offset":3}}`,
	})
	v, err := runPointsScroll(context.Background(),
		reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs"}).WithSurface(plugin.SurfaceMCP))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "qdrant.points.scroll.partial" {
		t.Fatalf("warnings = %+v, want the one that says it stopped", tbl.Warnings)
	}
	if want := `the "offset" argument set to "3"`; !strings.Contains(tbl.Warnings[0].Hint, want) {
		t.Errorf("hint = %q, want it to contain %s", tbl.Warnings[0].Hint, want)
	}
	// And says so without a cursor being read: a Total of the rows sent would
	// say they are all of them.
	if !tbl.More || tbl.Total != 0 {
		t.Errorf("more = %v, total = %d, want a list that goes on, uncounted", tbl.More, tbl.Total)
	}
}

// At a thousand there is no higher limit to ask for.
func TestAScrollAtTheMostDoesNotSayRaiseTheLimit(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{
		"/collections/docs/points/scroll": `{"result":{"points":[{"id":1,"payload":{}}],"next_page_offset":3}}`,
	})
	v, err := runPointsScroll(context.Background(),
		reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs", "limit": mostPoints}).WithSurface(plugin.SurfaceMCP))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if !tbl.More || len(tbl.Warnings) != 1 || strings.Contains(tbl.Warnings[0].Hint, "raise") {
		t.Errorf("more = %v, warnings = %+v; want the list to go on and no advice to raise the limit", tbl.More, tbl.Warnings)
	}
}

// The last page carries neither a cursor nor a warning.
func TestAScrollThatReachedTheEndSaysNothingAboutMore(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{
		"/collections/docs/points/scroll": `{"result":{"points":[{"id":1,"payload":{}}],"next_page_offset":null}}`,
	})
	v, err := runPointsScroll(context.Background(),
		reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs"}).WithSurface(plugin.SurfaceMCP))
	if err != nil {
		t.Fatal(err)
	}
	if tbl := v.(view.Table); tbl.Page != nil || len(tbl.Warnings) != 0 || tbl.More || tbl.Total != 1 {
		t.Errorf("the last page reported more: page = %+v, warnings = %+v, more %v, total %d",
			tbl.Page, tbl.Warnings, tbl.More, tbl.Total)
	}
}
