package main

import (
	"context"
	"encoding/xml"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// drawnTail is what a call on a key's drawing is told after the call on the
// key itself, as kv says it.
const drawnTail = " names it — a list draws a key that does not read as itself in quotes, as a JSON string, " +
	"and this is that drawing: the key is the string decoded"

// holdingOne is test-bucket holding one object, under key. A HEAD or a GET of
// it answers and a copy from it lands; a HEAD of any other key is a bare not
// found, and a GET of one or a copy from one is NoSuchKey naming it, as a
// server's own answer does. A removal of anything is done.
func holdingOne(t *testing.T, key string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/test-bucket" || r.URL.Path == "/test-bucket/" {
			return
		}
		object := strings.TrimPrefix(r.URL.Path, "/test-bucket/")
		if src := r.Header.Get("X-Amz-Copy-Source"); src != "" {
			object, _ = url.PathUnescape(strings.TrimPrefix(strings.TrimPrefix(src, "/"), "test-bucket/"))
		}
		held := object == key
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodHead && held:
			w.Header().Set("Last-Modified", "Mon, 01 Sep 2026 10:00:00 GMT")
			w.Header().Set("ETag", `"e"`)
			w.Header().Set("Content-Length", "5")
		case r.Method == http.MethodHead:
			w.WriteHeader(http.StatusNotFound)
		case held && r.Method == http.MethodGet:
			w.Header().Set("Last-Modified", "Mon, 01 Sep 2026 10:00:00 GMT")
			_, _ = w.Write([]byte("value"))
		case held:
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<CopyObjectResult><LastModified>2026-08-01T10:00:00.000Z</LastModified>` +
				`<ETag>"e"</ETag></CopyObjectResult>`))
		default:
			var named strings.Builder
			if err := xml.EscapeText(&named, []byte(object)); err != nil {
				t.Error(err)
			}
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code>` +
				`<Message>gone</Message><BucketName>test-bucket</BucketName><Key>` + named.String() + `</Key></Error>`))
		}
	}))
	t.Cleanup(srv.Close)
	return endpointOf(t, srv)
}

// An agent is shown a key only as its cell, and the cell of a key that does not
// read as itself is the key in quotes, as a JSON string. Copied as it reads, it
// names the quotes and the escapes as text, which nothing is at, and the
// refusal sent the agent back to the listing it had copied the cell from. A
// call on such a drawing, of a key an object is at, is handed the call on the
// key, as the caller's surface spells it, with the call's other inputs kept.
func TestACallOnAKeysDrawingIsHandedTheCallOnTheKey(t *testing.T) {
	if plugin.ListedName(escKey) != escShown {
		t.Fatalf("the key's drawing is %s, want %s", plugin.ListedName(escKey), escShown)
	}
	key := func(k string) plugin.Arg { return plugin.Arg{Name: "key", Value: k, Positional: true} }
	bucket := plugin.Arg{Name: "bucket", Value: "test-bucket"}
	dest := plugin.Arg{Name: "dest-key", Value: "copy"}
	out := filepath.Join(t.TempDir(), "got.bin")
	for _, tc := range []struct {
		capID  string
		run    plugin.Handler
		sf     plugin.Surface
		values map[string]any
		want   []plugin.Arg
	}{
		{"s3.object.get", runObjectGet, plugin.SurfaceCLI, nil, []plugin.Arg{key(escKey), bucket}},
		{"s3.object.get", runObjectGet, plugin.SurfaceCLI, map[string]any{"out": out},
			[]plugin.Arg{key(escKey), bucket, {Name: "out", Value: out}}},
		{"s3.object.get", runObjectGet, plugin.SurfaceMCP, nil, []plugin.Arg{key(escKey)}},
		{"s3.object.show", runObjectShow, plugin.SurfaceCLI, nil, []plugin.Arg{key(escKey), bucket}},
		{"s3.object.show", runObjectShow, plugin.SurfaceMCP, nil, []plugin.Arg{key(escKey), bucket}},
		{"s3.object.copy", runObjectCopy, plugin.SurfaceCLI, map[string]any{"dest-key": "copy"},
			[]plugin.Arg{key(escKey), dest, bucket}},
		{"s3.object.copy", runObjectCopy, plugin.SurfaceMCP, map[string]any{"dest-key": "copy"},
			[]plugin.Arg{key(escKey), dest}},
		{"s3.object.copy", runObjectCopy, plugin.SurfaceCLI, map[string]any{"dest-key": "copy", "dest-bucket": "test-bucket"},
			[]plugin.Arg{key(escKey), dest, bucket, {Name: "dest-bucket", Value: "test-bucket"}}},
		{"s3.object.rename", runObjectRename, plugin.SurfaceCLI, map[string]any{"dest-key": "copy"},
			[]plugin.Arg{key(escKey), dest, bucket}},
		{"s3.object.rename", runObjectRename, plugin.SurfaceMCP, map[string]any{"dest-key": "copy"},
			[]plugin.Arg{key(escKey), dest}},
		{"s3.object.rm", runObjectRemove, plugin.SurfaceCLI, nil, []plugin.Arg{key(escKey), bucket}},
		{"s3.object.rm", runObjectRemove, plugin.SurfaceMCP, nil, []plugin.Arg{key(escKey)}},
	} {
		t.Run(tc.capID+" "+string(tc.sf)+" "+strings.Join(slices.Sorted(maps.Keys(tc.values)), ","), func(t *testing.T) {
			values := map[string]any{"bucket": "test-bucket", "key": escShown}
			for k, v := range tc.values {
				values[k] = v
			}
			r := reqFor(t, tc.capID, holdingOne(t, escKey), values).WithSurface(tc.sf)
			want := nextCall(r, tc.capID, tc.want...) + drawnTail
			v, err := tc.run(context.Background(), r)
			if tc.capID == "s3.object.rm" {
				if err != nil {
					t.Fatal(err)
				}
				body := v.(view.Text).Body
				if wantBody := "no object at " + address("test-bucket", escShown) + ": nothing removed; " + want; body != wantBody {
					t.Errorf("answer = %q,\nwant it to hand over the call on the key: %q", body, wantBody)
				}
				return
			}
			verr := view.AsError(err, "unclassified")
			if verr == nil || verr.Code != "s3.object.notfound" {
				t.Fatalf("err = %v, want s3.object.notfound", err)
			}
			if verr.Hint != want {
				t.Errorf("hint = %q,\nwant it to hand over the call on the key: %q", verr.Hint, want)
			}
		})
	}
}

// The hint is for a drawing of a key an object is at, and nothing else: a
// drawing of a key nothing is at, and a key that is no drawing at all, are
// answered as they always were, with the listing that shows what is there.
func TestOnlyADrawingOfAKeyAnObjectIsAtIsHandedTheCallOnIt(t *testing.T) {
	for _, tc := range []struct{ name, held, called string }{
		{"a drawing of a key nothing is at", "other", escShown},
		{"a key that is no drawing", escKey, "absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reqFor(t, "s3.object.show", holdingOne(t, tc.held),
				map[string]any{"bucket": "test-bucket", "key": tc.called})
			_, err := runObjectShow(context.Background(), r)
			verr := view.AsError(err, "unclassified")
			if verr == nil || verr.Code != "s3.object.notfound" {
				t.Fatalf("err = %v, want s3.object.notfound", err)
			}
			if want := nextCall(r, "s3.object.list", plugin.Arg{Name: "bucket", Value: "test-bucket"}) +
				" shows what is there"; verr.Hint != want {
				t.Errorf("hint = %q, want the listing as before: %q", verr.Hint, want)
			}
		})
		t.Run(tc.name+", removed", func(t *testing.T) {
			r := reqFor(t, "s3.object.rm", holdingOne(t, tc.held),
				map[string]any{"bucket": "test-bucket", "key": tc.called})
			v, err := runObjectRemove(context.Background(), r)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := v.(view.Text).Body, "no object at "+address("test-bucket", tc.called)+": nothing removed"; got != want {
				t.Errorf("answer = %q, want %q", got, want)
			}
		})
	}
}

// A key that opens with a quotation mark is spelled the way a list draws
// another key, so a call copied off that list lands on it in place of the key
// it drew, and the answer that would have handed over the call on that key
// never comes. No write here makes one: each refuses the name it creates — the
// key an upload is stored under, the destination of a copy or a move — before
// anything is sent, a dry run included.
func TestNoWriteMakesAKeyThatOpensWithAQuotationMark(t *testing.T) {
	drawing := plugin.ListedName("db\npass")
	for _, tc := range []struct {
		id, input string
		values    map[string]any
	}{
		{"s3.object.set", "key", map[string]any{"bucket": "shop", "key": drawing, "value": "x"}},
		{"s3.object.set", "key", map[string]any{"bucket": "shop", "key": `"plain`, "value": "x"}},
		{"s3.object.copy", "dest-key", map[string]any{"bucket": "shop", "key": "a", "dest-key": drawing}},
		{"s3.object.rename", "dest-key", map[string]any{"bucket": "shop", "key": "a", "dest-key": drawing}},
	} {
		for _, r := range []plugin.Request{
			reqFor(t, tc.id, nothingListens, maps.Clone(tc.values)),
			dryReq(t, tc.id, nothingListens, maps.Clone(tc.values)),
		} {
			_, err := capabilityOf(t, tc.id).Run(context.Background(), r)
			if ve := view.AsError(err, ""); ve == nil || ve.Code != "s3.key.quoted" || ve.Input != tc.input {
				t.Errorf("%s %v (dry run %v): %+v, want s3.key.quoted on %s", tc.id, tc.values, r.DryRun, ve, tc.input)
			}
		}
	}
	// A quotation mark anywhere but first spells no drawing, and the source of
	// a copy is a key the bucket holds already, whatever it is called.
	for _, tc := range []struct {
		id     string
		values map[string]any
	}{
		{"s3.object.set", map[string]any{"bucket": "shop", "key": `say "hi"`, "value": "x"}},
		{"s3.object.copy", map[string]any{"bucket": "shop", "key": drawing, "dest-key": "b"}},
	} {
		r := dryReq(t, tc.id, nothingListens, maps.Clone(tc.values))
		if _, err := capabilityOf(t, tc.id).Run(context.Background(), r); err != nil {
			t.Errorf("%s %v: %v, want the dry run's preview", tc.id, tc.values, err)
		}
	}
}
