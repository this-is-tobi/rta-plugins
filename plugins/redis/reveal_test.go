package main

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// lineOf is the line of a page under the name key.
func lineOf(t *testing.T, page view.KeyValue, key string) view.Pair {
	t.Helper()
	for _, p := range page.Pairs {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("no line %q in %+v", key, page.Pairs)
	return view.Pair{}
}

// What a key holds was written by somebody else, and so were the names of a
// hash's fields. A host grades a line by its words, so a job whose state is
// "failed" was drawn as a failure of the page's, and a session kept as JSON was
// one long line of text: the page says the value is nobody's verdict, and names
// the language it is written in. The value itself is what a pipe and an agent
// get, so it is the one the server holds, to the byte.
func TestAStoredValueIsGradedByNothingAndDrawnInItsLanguage(t *testing.T) {
	for value, syntax := range map[string]string{
		"failed":                        "",
		"expired 3 days ago":            "",
		`{"user":42,"roles":["admin"]}`: "json",
		"name: shop\nreplicas: 3\n":     "yaml",
	} {
		srv := newFakeServer(t, map[string]string{
			"TYPE one": "+string\r\n", "TTL one": ":-1\r\n", "GET one": bulk(value),
			"TYPE many": "+hash\r\n", "TTL many": ":-1\r\n", "HGETALL many": array(bulk("state"), bulk(value)),
		})
		for key, line := range map[string]string{"one": "value", "many": "field state"} {
			v, err := run(t, "redis.key.get", srv, map[string]any{"key": key})
			if err != nil {
				t.Fatal(err)
			}
			p := lineOf(t, v.(view.KeyValue), line)
			if p.Value != value {
				t.Errorf("%s: %q came back as %q", line, value, p.Value)
			}
			if p.Status != view.StatusPlain {
				t.Errorf("%s: %q is graded %q by the page, want a line nothing grades", line, value, p.Status)
			}
			if p.Syntax != syntax {
				t.Errorf("%s: %q is drawn as %q, want %q", line, value, p.Syntax, syntax)
			}
		}
	}
}
