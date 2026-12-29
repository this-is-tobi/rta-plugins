package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers here are held to the AWS command's and mc's: each of these was another
// one, or left something out, when both were asked the same question.

// foldersAndData is a folder somebody made in a console, an object whose key ends as a
// folder's does, and one object under it.
func foldersAndData() []fakeKey {
	at := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	return []fakeKey{{"data/", 5000, at}, {"data/x", 1000, at}, {"void/", 0, at}}
}

// A key that ends in a slash and holds data is an object. The list had its size, and the
// tree and the overview left it out of the count and out of the bytes.
func TestAnObjectWhoseKeyEndsInASlashIsCounted(t *testing.T) {
	srv := newBucketFake(t, "test-bucket", foldersAndData())
	root := treeOf(t, srv.Server, map[string]any{}).Roots[0]
	if want := "2 objects, 5.9 KiB"; root.Detail != want {
		t.Errorf("the tree says %q, want %q", root.Detail, want)
	}
	if got := find(t, root.Children, "data"); got.Ref != "data/" || got.Detail != `4.9 KiB — the key is "data/"` {
		t.Errorf("the object is drawn as %+v", got)
	}
	find(t, root.Children, "data/", "x")
	find(t, root.Children, "void/")
	// And where it is the prefix that was asked for.
	under := treeOf(t, srv.Server, map[string]any{"prefix": "data/"}).Roots[0]
	if got := find(t, under.Children, "data/"); under.Detail != "2 objects, 5.9 KiB" || got.Ref != "data/" || got.Detail != "4.9 KiB" {
		t.Errorf("under its own name: %q, and the object is drawn as %+v", under.Detail, got)
	}

	v, err := runOverview(t.Context(), reqFor(t, "s3.overview", endpointOf(t, srv.Server), map[string]any{"bucket": "test-bucket"}))
	if err != nil {
		t.Fatal(err)
	}
	if page := pairsOf(t, v); page["objects"] != "2" || page["size"] != "5.9 KiB" {
		t.Errorf("the overview says %q and %q, want 2 objects of 5.9 KiB", page["objects"], page["size"])
	}
}

// Asked for as an object, the marker of a folder is one, with a size and a date. Only a
// folder that the listing made of the keys under it has neither.
func TestTheMarkerOfAFolderIsListedAsTheObjectItIs(t *testing.T) {
	srv := newBucketFake(t, "test-bucket", foldersAndData())
	for name, tc := range map[string]struct {
		values map[string]any
		want   []string
	}{
		"every key":        {map[string]any{"recursive": true}, []string{"data/ 4.9 KiB 2026-08-01 10:00", "data/x 1000 B 2026-08-01 10:00", "void/ 0 B 2026-08-01 10:00"}},
		"the folder's own": {map[string]any{"prefix": "void/"}, []string{"void/ 0 B 2026-08-01 10:00"}},
		"by folder":        {map[string]any{}, []string{"data/  ", "void/  "}},
	} {
		tc.values["bucket"] = "test-bucket"
		v, err := runObjectList(t.Context(), reqFor(t, "s3.object.list", endpointOf(t, srv.Server), tc.values))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, row := range v.(view.Table).Rows {
			got = append(got, strings.Join(row, " "))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// The tree draws no level without a name, so `a//b` read as a/b, which is another key or
// none. A leaf whose levels do not spell its key says the key.
func TestALeafOfTheTreeSaysTheKeyItsLevelsDoNotSpell(t *testing.T) {
	const kb = "1000 B"
	for name, tc := range map[string]struct {
		key, prefix string
		path        []string
		want        string
	}{
		"an empty level":                {"a//b", "", []string{"a/", "b"}, kb + ` — the key is "a//b"`},
		"a slash in front":              {"/lead", "", []string{"lead"}, kb + ` — the key is "/lead"`},
		"spelled":                       {"a/b", "", []string{"a/", "b"}, kb},
		"spelled under a prefix":        {"logs/a/b", "logs/", []string{"a/", "b"}, kb},
		"the prefix without slash":      {"logs/a/b", "logs", []string{"a/", "b"}, kb},
		"the prefix part of a name":     {"logs-1", "logs", []string{"-1"}, kb},
		"an empty level under one":      {"logs//b", "logs", []string{"b"}, kb + ` — the key is "logs//b"`},
		"an empty level under a folder": {"logs//b", "logs/", []string{"b"}, kb + ` — the key is "logs//b"`},
		"the prefix itself":             {"logs", "logs", []string{"logs"}, kb + ` — the key is "logs"`},
	} {
		root := treeOf(t, keyServer(t, tc.key), map[string]any{"prefix": tc.prefix}).Roots[0]
		if got := find(t, root.Children, tc.path...); got.Detail != tc.want || got.Ref != tc.key {
			t.Errorf("%s: %q opens %q, want %q opening %q", name, got.Detail, got.Ref, tc.want, tc.key)
		}
	}
}

// The class an object is stored in comes in a header of the answer, which the client reads
// into no field: an archived object was shown without one, as a standard one is. And the
// date had no zone, beside commands that write theirs in the reader's.
func TestAnObjectSaysItsStorageClassAndTheZoneOfItsDate(t *testing.T) {
	for class, want := range map[string]string{"GLACIER": "GLACIER", "": ""} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "5")
			w.Header().Set("ETag", `"e"`)
			w.Header().Set("Last-Modified", "Sat, 01 Aug 2026 10:00:00 GMT")
			if class != "" {
				w.Header().Set("X-Amz-Storage-Class", class)
			}
		}))
		t.Cleanup(srv.Close)
		v, err := runObjectShow(t.Context(), reqFor(t, "s3.object.show", endpointOf(t, srv), map[string]any{"bucket": "test-bucket", "key": "k"}))
		if err != nil {
			t.Fatal(err)
		}
		page := pairsOf(t, v)
		if got, there := page["storage-class"]; got != want || there != (want != "") {
			t.Errorf("the class is %q, want %q", got, want)
		}
		if want := "2026-08-01 10:00:00 UTC"; page["modified"] != want {
			t.Errorf("modified = %q, want %q", page["modified"], want)
		}
	}
}
