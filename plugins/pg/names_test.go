package main

import (
	"fmt"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// quotedName is %q for a name that reads as itself, so the messages that
// quoted it before read as they did, and ListedName's spelling otherwise —
// which writes out what %q leaves, since strconv counts a Hangul filler
// printable.
func TestAQuotedNameIsWhatAMessageAlwaysSaidUnlessItIsOdd(t *testing.T) {
	for _, name := range []string{"orders", "café table", `a"b`, "日本語"} {
		if got, want := quotedName(name), fmt.Sprintf("%q", name); got != want {
			t.Errorf("quotedName(%q) = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]string{
		oddName:           oddShown,
		"hangul\u3164end": `"hangul\u3164end"`,
		"":                `""`,
		"\"leading":       `"\"leading"`,
	} {
		if got := quotedName(name); got != want {
			t.Errorf("quotedName(%q) = %q, want %q", name, got, want)
		}
	}
}

// A name in a column of names is drawn as a list draws one and valued as the
// name itself; a NULL name is an empty cell, absent, and stays so, with no
// value, rather than a pair of quotes or a name written as nothing. A cell of
// a text column is not touched.
func TestANameIsDrawnAsAListDrawsOneAndANullStaysAnEmptyCell(t *testing.T) {
	for _, tc := range []struct {
		kind              view.ColumnKind
		text, shown, want string
	}{
		{view.KindName, oddName, oddShown, oddName},
		{view.KindName, plainName, plainName, plainName},
		{view.KindName, "", "", ""},
		{view.KindText, "line\none", "line\none", ""},
	} {
		got := typedCell(tc.kind, tc.text)
		if got.Text != tc.shown || got.Value != tc.want {
			t.Errorf("a %q cell of %q is %q valued %q, want %q valued %q", tc.kind, tc.text, got.Text, got.Value, tc.shown, tc.want)
		}
	}
}
