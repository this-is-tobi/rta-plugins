package main

import (
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// pagedPull is a GitHub whose pull request 7 has the checks and the reviews
// given, in pages of the size it is asked for, each naming the next.
func pagedPull(t *testing.T, checks, reviews []string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := func(all []string) string {
			size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
			at, _ := strconv.Atoi(r.URL.Query().Get("page"))
			from := min(len(all), max(0, at-1)*size)
			to := min(len(all), from+size)
			if to < len(all) {
				w.Header().Set("Link", `<http://`+r.Host+r.URL.Path+`?page=`+strconv.Itoa(at+1)+`>; rel="next"`)
			}
			return strings.Join(all[from:to], ",")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			_, _ = fmt.Fprintf(w, `{"total_count":%d,"check_runs":[%s]}`, len(checks), page(checks))
		case strings.HasSuffix(r.URL.Path, "/reviews"):
			_, _ = fmt.Fprintf(w, `[%s]`, page(reviews))
		default:
			_, _ = w.Write([]byte(`{"number":7,"title":"t","state":"open","mergeable":true,"head":{"ref":"f","sha":"abc"},"base":{"ref":"main"}}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func repeated(n int, one string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = one
	}
	return out
}

// A pull request's verdicts are the last word of all its checks and all its
// reviews. Read off the first hundred of each, a hundred and first check that
// failed was "100 success" in green, and a reviewer who asked for changes later
// was still said to approve. Where the reading stops before the end, what was
// read is no verdict, and is never drawn as a good one.
func TestAPullRequestIsJudgedByAllOfItsChecksAndReviews(t *testing.T) {
	const (
		passed    = `{"name":"unit","status":"completed","conclusion":"success"}`
		failed    = `{"name":"security","status":"completed","conclusion":"failure"}`
		approved  = `{"user":{"login":"bob"},"state":"APPROVED"}`
		commented = `{"user":{"login":"zed"},"state":"COMMENTED"}`
		changes   = `{"user":{"login":"bob"},"state":"CHANGES_REQUESTED"}`
	)
	most := mostPages * 100
	for name, tc := range map[string]struct {
		checks, reviews []string
		wantChecks      string
		grade           view.Grade
		wantReviews     string
		reviewsGrade    view.Grade
		warnings        int
	}{
		"the 101st failed, and a later review asks for changes": {
			append(repeated(100, passed), failed), append(append([]string{approved}, repeated(99, commented)...), changes),
			"100 success, 1 failure", view.GradeFail, "changes requested by bob", "", 0},
		"all of three pages passed": {
			repeated(250, passed), []string{approved}, "250 success", view.GradeOK, "approved by bob", "", 0},
		"as many as are read": {
			repeated(most, passed), append(repeated(most-1, commented), approved), "1000 success", view.GradeOK, "approved by bob", "", 0},
		"one more than are read": {
			append(repeated(most, passed), failed), append(append([]string{approved}, repeated(most-1, commented)...), changes),
			"unknown — 1000 success among the first 1000, and there are more", view.GradeWarn,
			"unknown — approved by bob among the first 1000, and there are more", view.GradeWarn, 2},
		"more than are read, one of them failed": {
			append([]string{failed}, repeated(most, passed)...), nil,
			"1 failure, 999 success among the first 1000, and there are more", view.GradeFail, "none yet", "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			srv := pagedPull(t, tc.checks, tc.reviews)
			v, err := run(t, "github.pr.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
			if err != nil {
				t.Fatal(err)
			}
			page := v.(view.KeyValue)
			if got := lineOf(t, page, "checks"); got.Value != tc.wantChecks || got.Status != tc.grade {
				t.Errorf("checks = %q graded %q, want %q graded %q", got.Value, got.Status, tc.wantChecks, tc.grade)
			}
			if got := lineOf(t, page, "reviews"); got.Value != tc.wantReviews || got.Status != tc.reviewsGrade {
				t.Errorf("reviews = %q graded %q, want %q graded %q", got.Value, got.Status, tc.wantReviews, tc.reviewsGrade)
			}
			if len(page.Warnings) != tc.warnings {
				t.Errorf("warnings = %+v, want %d", page.Warnings, tc.warnings)
			}
		})
	}
}

// The last lines of a log are at its end, however long it is, and the end is
// where a job says why it failed. The first 16 MiB were read, and of a longer
// log the "last lines" came from its middle without a word. A server may serve
// the log itself or from storage.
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
			storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.log))
			}))
			t.Cleanup(storage.Close)
			ca := filepath.Join(t.TempDir(), "ca.pem")
			if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: storage.Certificate().Raw}), 0o600); err != nil {
				t.Fatal(err)
			}
			for from, handler := range map[string]http.HandlerFunc{
				"storage": func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, storage.URL+"/signed", http.StatusFound)
				},
				"the server": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tc.log)) },
			} {
				api := httptest.NewServer(handler)
				t.Cleanup(api.Close)
				v, err := run(t, "github.log.get", map[string]any{"url": api.URL, "token": fakeToken, "ca-file": ca,
					"repo": "o/r", "id": 9, "lines": tc.lines})
				if err != nil {
					t.Fatalf("from %s: %v", from, err)
				}
				got := v.(view.Text)
				if !strings.HasPrefix(got.Body, tc.want) || tc.warning == "" && got.Body != tc.want {
					t.Errorf("from %s: the last lines are %q, want %q", from, got.Body, tc.want)
				}
				if tc.warning == "" && len(got.Warnings) == 0 {
					continue
				}
				if len(got.Warnings) != 1 || tc.warning == "" || !strings.Contains(got.Warnings[0].Message, tc.warning) {
					t.Errorf("from %s: warnings = %+v, want one that says %q", from, got.Warnings, tc.warning)
				}
			}
		})
	}
}
