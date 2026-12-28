package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The last lines of a log are at its end, however long it is, and the end is
// where a job says why it failed. The first 16 MiB were read, and of a longer
// log the "last lines" came from its middle without a word.
func TestTheLastLinesAreTheLogsLast(t *testing.T) {
	const reason = "ERROR the reason it failed"
	heldBefore, readBefore := maxResponseBytes, maxLogBytes
	t.Cleanup(func() { maxResponseBytes, maxLogBytes = heldBefore, readBefore })
	numbered := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "line %d\n", i)
		}
		return b.String()
	}
	for name, tc := range map[string]struct {
		log     string
		lines   int
		want    string
		warning string
	}{
		"longer than what is held":      {numbered(500) + reason + "\n", 2, "line 499\n" + reason, ""},
		"as long as what is held":       {strings.Repeat("x", 80) + "\n" + reason[:19], 1, reason[:19], ""},
		"fewer lines held than asked":   {numbered(500), 50, "line 489", "fewer than the 50 lines asked for"},
		"one line longer than all held": {strings.Repeat("x", 500) + "\n", 1, strings.Repeat("x", 99), ""},
		"longer than what is read":      {numbered(5000), 1, "line ", "its end was not read"},
		"exactly what is read":          {"abc\n" + strings.Repeat("a line\n", 1428), 1, "a line", ""},
	} {
		t.Run(name, func(t *testing.T) {
			maxResponseBytes, maxLogBytes = 100, 10_000
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.log))
			}))
			t.Cleanup(srv.Close)
			v, err := run(t, "gitlab.log.get", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "id": 9, "lines": tc.lines})
			if err != nil {
				t.Fatal(err)
			}
			got := v.(view.Text)
			if !strings.HasPrefix(got.Body, tc.want) || tc.warning == "" && got.Body != tc.want {
				t.Errorf("the last lines are %q, want %q", got.Body, tc.want)
			}
			if tc.warning == "" && len(got.Warnings) == 0 {
				return
			}
			if len(got.Warnings) != 1 || tc.warning == "" || !strings.Contains(got.Warnings[0].Message, tc.warning) {
				t.Errorf("warnings = %+v, want one that says %q", got.Warnings, tc.warning)
			}
		})
	}
}
