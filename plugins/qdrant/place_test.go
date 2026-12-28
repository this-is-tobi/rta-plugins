package main

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// "." and ".." are what escaping a name leaves as they are, and an address holds
// each as a step: a snapshot asked of the collection ".." is, to whatever
// resolves the address on the way, one of the whole instance. What resolves it
// may read an escaped "/" as one first, so a step inside a name is one as well,
// and a name that ends in "/" is the collection without it. Every capability that
// takes a collection refuses them before anything is sent, a dry run included.
func TestACollectionNamedAsAStepIsNeverAskedFor(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "docs.snapshot")
	if err := os.WriteFile(file, []byte("a snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	held := 0
	for _, c := range Plugin().Capabilities {
		if !slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == "collection" && f.Type == plugin.String }) {
			continue
		}
		held++
		for _, name := range []string{".", "..", "../cluster", "docs/..", "x/../..", "x/./y", "../../cluster", "docs/", "/docs", "a//b", "/"} {
			for _, build := range []func(*testing.T, string, map[string]any) plugin.Request{req, dryReq} {
				i := newInstance(t)
				r := build(t, c.ID, map[string]any{"url": i.address(), "collection": name, "file": file, "out": filepath.Join(dir, "out")})
				_, err := c.Run(t.Context(), r)
				if ve := view.AsError(err, ""); ve == nil || ve.Code != "qdrant.collection.invalid" || ve.Input != "collection" || ve.Hint == "" {
					t.Errorf("%s of %q (dry run %v): %+v, want qdrant.collection.invalid on collection", c.ID, name, r.DryRun, ve)
				}
				if asked := i.requests(); len(asked) > 0 {
					t.Errorf("%s of %q (dry run %v) asked %q", c.ID, name, r.DryRun, asked)
				}
			}
		}
	}
	if held == 0 {
		t.Fatal("no capability takes a collection: the declarations are no longer read")
	}
}

// A name that only resembles a step is one, and is asked for in its place.
func TestAnOddCollectionNameIsAskedForInItsPlace(t *testing.T) {
	for name, want := range map[string]string{
		"a/b": "/collections/a%2Fb", "a/..b": "/collections/a%2F..b", "...": "/collections/...", ".hidden": "/collections/.hidden", "v1..v2": "/collections/v1..v2",
		"%2e%2e": "/collections/%252e%252e", "a?b#c": "/collections/a%3Fb%23c",
	} {
		got, verr := newRequest(t.Context(), req(t, "qdrant.overview", map[string]any{"url": "http://127.0.0.1:1"}),
			http.MethodGet, pathFor("/collections/%s", name)+"?wait=true", nil)
		if verr != nil {
			t.Errorf("%q: %s, and it is a name", name, told(verr))
		} else if got.URL.EscapedPath() != want {
			t.Errorf("%q is asked for at %s, want %s", name, got.URL.EscapedPath(), want)
		}
	}
	// The instance names its own snapshots, and that is no input of the call's.
	for _, snapshot := range []string{"..", "../../other/snapshots/x", "x/.."} {
		_, verr := newRequest(t.Context(), req(t, "qdrant.dump", map[string]any{"url": "http://127.0.0.1:1", "collection": "docs"}),
			http.MethodDelete, pathFor("/collections/%s/snapshots/", "docs")+pathFor("%s", snapshot)+"?wait=true", nil)
		if verr == nil || verr.Code != "qdrant.collection.invalid" || verr.Input != "" {
			t.Errorf("a snapshot named %q: %+v, want a refusal that names no input", snapshot, verr)
		}
	}
}
