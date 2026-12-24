package main

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// valuePair is the line of the page a key's value is on.
func valuePair(t *testing.T, value string) view.Pair {
	t.Helper()
	page := kvGetResult("/config/app", []byte(value), 1, 1, 1, 0).(view.KeyValue)
	for _, p := range page.Pairs {
		if p.Key == "value" {
			return p
		}
	}
	t.Fatalf("no line for the value in %+v", page.Pairs)
	return view.Pair{}
}

// What a key holds was written by somebody else. A host grades a line by its
// words, so a key holding "failed" was drawn as a failure of the page's, and a
// document was one long line of text: the page says the value is nobody's
// verdict, and names the language it is written in. The value itself is what a
// pipe and an agent get, so it is the one etcd holds, to the byte.
func TestAStoredValueIsGradedByNothingAndDrawnInItsLanguage(t *testing.T) {
	for value, syntax := range map[string]string{
		"failed":                       "",
		"expired 3 days ago":           "",
		`{"replicas":3,"zone":"eu-1"}`: "json",
		"[1, 2]":                       "json",
		"name: shop\nreplicas: 3\n":    "yaml",
	} {
		p := valuePair(t, value)
		if p.Value != value {
			t.Errorf("%q came back as %q", value, p.Value)
		}
		if p.Status != view.StatusPlain {
			t.Errorf("%q is graded %q by the page, want a line nothing grades", value, p.Status)
		}
		if p.Syntax != syntax {
			t.Errorf("%q is drawn as %q, want %q", value, p.Syntax, syntax)
		}
	}
}
