package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The shape is the server's own: CollectionStatus is green, yellow, grey or
// red, and OptimizersStatus is "ok" or {"error": "..."} (qdrant's
// lib/collection/src/operations/types.rs, snake_case).
const optimizerText = "Service internal error: Optimization failed:\nNo space left on device (os error 28)"

func brokenRoutes(n int, status map[string]string, errors map[string]string) map[string]string {
	routes := manyRoutes(n, status)
	for name, text := range errors {
		routes["/collections/"+name] = strings.Replace(routes["/collections/"+name], `"status":"red",`,
			`"status":"red","optimizer_status":{"error":`+quoteJSON(text)+`},`, 1)
	}
	return routes
}

func quoteJSON(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\x1b", `\u001b`).Replace(s) + `"`
}

func TestARedCollectionSaysWhyOnTheStatusLineAndCutToATile(t *testing.T) {
	kv := compactOf(t, newFakeQdrant(t, brokenRoutes(3, map[string]string{"c001": "red"},
		map[string]string{"c001": optimizerText})), map[string]any{})
	got := pair(kv, "status")
	if !strings.HasPrefix(got, "fail — c001 is red: Service internal error: Optimization failed:") || !strings.HasSuffix(got, "…") {
		t.Errorf("status = %q", got)
	}
	if strings.ContainsAny(got, "\n\x1b") {
		t.Errorf("status carries control characters: %q", got)
	}
	assertFitsATile(t, kv)
}

// Somebody else's text reaches no terminal as it came: an escape in it is
// written out, the way a name is.
func TestAnOptimizerErrorWithAnEscapeIsWrittenOut(t *testing.T) {
	kv := compactOf(t, newFakeQdrant(t, brokenRoutes(1, map[string]string{"c000": "red"},
		map[string]string{"c000": "boom \x1b[31m"})), map[string]any{})
	if got := pair(kv, "status"); strings.Contains(got, "\x1b") || !strings.Contains(got, `\u001b`) {
		t.Errorf("status = %q", got)
	}
}

func TestTheDetailHoldsTheOptimizerErrorWhole(t *testing.T) {
	routes := brokenRoutes(2, map[string]string{"c000": "red"}, map[string]string{"c000": optimizerText})
	f := newFakeQdrant(t, routes)
	v, err := runOverview(t.Context(), reqAt(t, f, "qdrant.overview", map[string]any{"detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	var warnings []view.Error
	var table view.Table
	for _, s := range v.(view.Sections).Items {
		if s.ID == "collections" {
			table = s.View.(view.Table)
			warnings = table.Warnings
		}
	}
	if len(warnings) != 1 || !warnings[0].Advisory || !strings.HasPrefix(warnings[0].Message, "c000: ") ||
		!strings.Contains(warnings[0].Message, "No space left on device (os error 28)") {
		t.Errorf("warnings = %+v", warnings)
	}
	if got := table.Grade(0, 4); got != view.GradeFail {
		t.Errorf("the red row is graded %q", got)
	}

	show, err := runCollectionShow(t.Context(), reqAt(t, f, "qdrant.collection.show", map[string]any{"collection": "c000"}))
	if err != nil {
		t.Fatal(err)
	}
	kv := show.(view.KeyValue)
	if got := pair(kv, "optimizer error"); !strings.Contains(got, "No space left on device (os error 28)") {
		t.Errorf("optimizer error = %q", got)
	}
}

// Yellow is Qdrant at work and needs nobody; grey waits for a write that
// somebody has to send.
func TestYellowIsSaidAndGreyIsAWarning(t *testing.T) {
	kv := compactOf(t, newFakeQdrant(t, manyRoutes(3, map[string]string{"c001": "yellow"})), map[string]any{})
	if got := pair(kv, "status"); got != "ok" {
		t.Errorf("yellow: status = %q", got)
	}
	if got := pair(kv, "collections"); got != "3, 1 yellow, 2 green" {
		t.Errorf("yellow: collections = %q", got)
	}
	kv = compactOf(t, newFakeQdrant(t, manyRoutes(3, map[string]string{"c001": "grey"})), map[string]any{})
	if got, want := pair(kv, "status"), "warn — c001 is grey: optimization waits for the next write"; got != want {
		t.Errorf("grey: status = %q, want %q", got, want)
	}
	assertFitsATile(t, kv)
}

func TestACollectionNamedLikeAGradeDoesNotColourItsPage(t *testing.T) {
	routes := manyRoutes(1, nil)
	routes["/collections/fail"] = routes["/collections/c000"]
	show, err := runCollectionShow(t.Context(), reqAt(t, newFakeQdrant(t, routes), "qdrant.collection.show",
		map[string]any{"collection": "fail"}))
	if err != nil {
		t.Fatal(err)
	}
	kv := show.(view.KeyValue)
	if got := kv.Grade(0); got != view.GradePlain {
		t.Errorf("the collection line is graded %q", got)
	}
}

func TestEnterOnACollectionShowsIt(t *testing.T) {
	want := plugin.Action{Key: "enter", Label: "show", Target: "qdrant.collection.show", Source: plugin.ActionRow,
		Seed: map[string]string{"collection": "Collection"}, Bare: true}
	onOverview := want
	onOverview.Section = "collections"
	for id, w := range map[string]plugin.Action{"qdrant.collection.list": want, "qdrant.overview": onOverview} {
		var got []plugin.Action
		for _, c := range Plugin().Capabilities {
			if c.ID == id {
				got = c.Actions
			}
		}
		if len(got) != 1 || got[0].Key != w.Key || got[0].Target != w.Target || got[0].Section != w.Section ||
			got[0].Seed["collection"] != "Collection" || !got[0].Bare {
			t.Errorf("%s actions = %+v, want %+v", id, got, w)
		}
	}
}

// Qdrant's words for a collection are none of rta's, so each is graded here.
func TestACollectionIsGradedByQdrantsWordForIt(t *testing.T) {
	for status, want := range map[string]view.Grade{
		"green": view.GradeOK, "yellow": view.GradeRunning, "grey": view.GradeWarn, "red": view.GradeFail,
		"missing": view.GradeWarn, statusUnreadable: view.GradeWarn,
	} {
		table := view.Table{Columns: []view.Column{{Name: "Status", Kind: view.KindStatus}}}
		table.Add(statusCell(status))
		if got := table.Grade(0, 0); got != want {
			t.Errorf("a %s collection is graded %q, want %q", status, got, want)
		}
	}
}
