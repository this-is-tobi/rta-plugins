package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers here are held to the REST API's own: each of these was another one, or
// left something out, when both were asked the same question.

// Qdrant writes the sparse vectors beside the others and not among them, so a collection
// that has no other kind was described as one with no vectors, and a multivector as one
// vector of its size.
func TestTheCollectionPageNamesEveryKindOfVector(t *testing.T) {
	for name, tc := range map[string]struct {
		params string
		want   []string
	}{
		"sparse alone": {`{"vectors":{},"sparse_vectors":{"bm25":{"modifier":"idf"}}}`,
			[]string{"vector bm25: sparse, idf modifier"}},
		"beside dense ones": {`{"vectors":{"image":{"size":4,"distance":"Dot"}},"sparse_vectors":{"bm25":{},"splade":{"modifier":"none"}}}`,
			[]string{"vector image: 4 dimensions, Dot distance", "vector bm25: sparse", "vector splade: sparse"}},
		"a multivector": {`{"vectors":{"size":4,"distance":"Cosine","datatype":"float16","multivector_config":{"comparator":"max_sim"}}}`,
			[]string{"vectors: 4 dimensions, Cosine distance, float16, multivector (max_sim)"}},
		"named and on disk": {`{"vectors":{"col":{"size":4,"distance":"Dot","on_disk":true,"multivector_config":{"comparator":"max_sim"}}}}`,
			[]string{"vector col: 4 dimensions, Dot distance, multivector (max_sim), on disk"}},
		"none":                   {`{"vectors":{}}`, []string{"vectors: none"}},
		"left out of the answer": {`{}`, []string{"vectors: not reported"}},
	} {
		f := newFakeQdrant(t, map[string]string{"/collections/docs": envelope(
			`{"status":"green","optimizer_status":"ok","points_count":0,"indexed_vectors_count":0,"segments_count":4,"config":{"params":` + tc.params + `}}`)})
		v, err := runCollectionShow(t.Context(), reqAt(t, f, "qdrant.collection.show", map[string]any{"collection": "docs"}))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range v.(view.KeyValue).Pairs {
			if strings.HasPrefix(p.Key, "vector") {
				got = append(got, p.Key+": "+p.Value)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// One sparse vector or multivector on a point had all of its vectors read as unreadable.
// What is said of either is its size, as of a named one, and none of what it holds.
func TestTheVectorsOfAPointAreSummedUpWhateverTheirKind(t *testing.T) {
	for raw, want := range map[string]string{
		`{"bm25":{"indices":[1,7],"values":[0.5,0.25]},"image":[1.0,2.0,3.0,4.0]}`: "bm25:sparse(2) image:4d",
		`{"s":{"indices":[],"values":[]}}`:                                         "s:sparse(0)",
		`[[0.1,0.2,0.3],[0.4,0.5,0.6]]`:                                            "2×3d",
		`{"col":[[0.1,0.2]]}`:                                                      "col:1×2d",
		`{}`:                                                                       "",
		`{"odd":{"text":"a"}}`:                                                     "odd:unreadable",
		`"text"`:                                                                   "unreadable",
	} {
		if got := vectorSummary(json.RawMessage(raw)); got != want {
			t.Errorf("%s is %q, want %q", raw, got, want)
		}
	}
}

// An instance that asks for no key takes a call that brings one. The refusal said the
// opposite, and sent whoever had a wrong key to take it away.
func TestARefusedKeyIsNotSaidToBeOneTooMany(t *testing.T) {
	verr := classifyStatus(http.StatusUnauthorized, []byte("Invalid API key or JWT"), req(t, "qdrant.overview", nil))
	if want := "the API key is read from $RTA_QDRANT_API_KEY or --api-key, or a reference in the `secrets:` of a profile"; verr.Code != "qdrant.auth.failed" || verr.Hint != want {
		t.Errorf("%s: %q, want %q", verr.Code, verr.Hint, want)
	}
}
