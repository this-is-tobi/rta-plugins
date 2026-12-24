package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// refusal answers every write on run 42 of o/r with status and message, and its page
// with page, or with a 404 where page is empty. It returns what the action was refused
// with, and what the server was asked.
func refusal(t *testing.T, id string, status int, message, page string) (*view.Error, []string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost:
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"message":%q}`, message)
		case r.URL.Path == "/repos/o/r/actions/runs/42" && page != "":
			_, _ = w.Write([]byte(page))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	_, err := run(t, id, map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "id": 42})
	var verr *view.Error
	if !errors.As(err, &verr) {
		t.Fatalf("%s answered %v, want a refusal", id, err)
	}
	return verr, asked
}

func runBody(status, conclusion string, created time.Time) string {
	return fmt.Sprintf(`{"id":42,"name":"ci","status":%q,"conclusion":%q,"created_at":%q}`,
		status, conclusion, created.UTC().Format(time.RFC3339))
}

// A key on a row acts on a run as the list last saw it, which may have ended since, so
// what GitHub refuses is mostly a run in the wrong state. The run is asked then, and only
// then, and the answer says what it is doing. GitHub's own words come along: the reason
// it gives is the one it acted on.
func TestARefusedActionSaysWhatTheRunIsDoing(t *testing.T) {
	recent := time.Now().Add(-time.Hour)
	const (
		completed   = "Cannot cancel a workflow run that is completed."
		unretriable = "This workflow run cannot be retried"
	)
	for _, tc := range []struct {
		name, id, message, run string
		status                 int
		code                   string
		says                   []string
	}{
		{"a cancel of a finished run", "github.run.cancel", completed, runBody("completed", "timed_out", recent),
			http.StatusConflict, "github.run.finished", []string{"run 42 has finished (timed out)", "nothing left to cancel"}},
		{"a retry of a run still going", "github.run.retry", unretriable, runBody("in_progress", "", recent),
			http.StatusForbidden, "github.run.unfinished", []string{"run 42 has not finished (in progress)", "once it has"}},
		{"a retry of a run that passed", "github.run.retry", unretriable, runBody("completed", "success", recent),
			http.StatusForbidden, "github.run.passed", []string{"run 42 passed", "no failed job"}},
		{"a retry of an old run", "github.run.retry", unretriable, runBody("completed", "failure", time.Now().AddDate(0, 0, -31)),
			http.StatusForbidden, "github.run.expired", []string{"run 42", "30 days"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verr, asked := refusal(t, tc.id, tc.status, tc.message, tc.run)
			if verr.Code != tc.code {
				t.Errorf("code = %s, want %s (%s)", verr.Code, tc.code, verr.Message)
			}
			for _, want := range tc.says {
				if !strings.Contains(verr.Message, want) {
					t.Errorf("message = %q, want it to say %q", verr.Message, want)
				}
			}
			if !strings.Contains(verr.Hint, tc.message) {
				t.Errorf("hint = %q, want GitHub's own words in it", verr.Hint)
			}
			if len(asked) != 2 || asked[1] != "GET /repos/o/r/actions/runs/42" {
				t.Errorf("asked %q, want the action and then the run", asked)
			}
		})
	}
}

// What a token may not do has nothing to do with the run, and the run is not asked: a
// person told that a run has nothing to retry looks at the run, when the token is what
// has to change.
func TestAPermissionRefusalIsAboutTheToken(t *testing.T) {
	passed := runBody("completed", "success", time.Now().Add(-time.Hour))
	for _, message := range []string{"Resource not accessible by personal access token", "Must have admin rights to Repository."} {
		verr, asked := refusal(t, "github.run.retry", http.StatusForbidden, message, passed)
		if verr.Code != "github.denied" || !strings.Contains(verr.Message, message) || !strings.Contains(verr.Hint, "write access to Actions") {
			t.Errorf("%s: %s: %s — %s", message, verr.Code, verr.Message, verr.Hint)
		}
		if len(asked) != 1 {
			t.Errorf("%s: asked %q, want the action alone", message, asked)
		}
	}
}

// The run explains a refusal or it does not. One that cannot be read, or whose state is
// no reason, leaves the refusal as GitHub worded it, and never one about reading the run.
func TestARefusalTheRunDoesNotExplainKeepsGitHubsWords(t *testing.T) {
	recent := time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name, id, run string
		status        int
		code          string
	}{
		{"a run that cannot be read", "github.run.retry", "", http.StatusForbidden, "github.denied"},
		{"a failed run of this week", "github.run.retry", runBody("completed", "failure", recent), http.StatusForbidden, "github.denied"},
		{"a run that does not say when it began", "github.run.retry", `{"id":42,"status":"completed","conclusion":"failure"}`,
			http.StatusForbidden, "github.denied"},
		{"a cancel of a run still going", "github.run.cancel", runBody("in_progress", "", recent), http.StatusConflict, "github.conflict"},
	} {
		verr, _ := refusal(t, tc.id, tc.status, "a reason of its own", tc.run)
		if verr.Code != tc.code || !strings.Contains(verr.Message, "a reason of its own") {
			t.Errorf("%s: %s: %s", tc.name, verr.Code, verr.Message)
		}
	}
	// Anything else a write meets is not the run's state either, and costs no second call.
	verr, asked := refusal(t, "github.run.cancel", http.StatusNotFound, "Not Found", runBody("completed", "success", recent))
	if verr.Code != "github.notfound" || !slices.Equal(asked, []string{"POST /repos/o/r/actions/runs/42/cancel"}) {
		t.Errorf("a run that is not there: %s, asked %q", verr.Code, asked)
	}
}

// The keys on a run are about the run of the row, in the repository of the row. A write
// takes its repository from no checkout, and a list read in one was given none to hand
// over, so nothing but the row says it: without the column the key would act in the one
// the configuration names, or be refused for naming none.
func TestTheKeysOnARunReachItInItsOwnRepository(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			sent = append(sent, r.URL.Path)
			w.WriteHeader(http.StatusCreated)
			return
		}
		_, _ = w.Write([]byte(`{"total_count":1,"workflow_runs":[{"id":77,"name":"ci","status":"completed","conclusion":"failure"}]}`))
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "github.run.list", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "other/x"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := strconv.Atoi(cells(t, v.(view.Table), "ID")[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range runListCapability().Actions {
		if !a.Confirm {
			continue
		}
		if _, err := run(t, a.Target, map[string]any{"url": srv.URL, "token": fakeToken, "id": id,
			"repo": cells(t, v.(view.Table), "Repo")[0]}); err != nil {
			t.Errorf("%s: %v", a.Target, err)
		}
	}
	if want := []string{"/repos/other/x/actions/runs/77/rerun-failed-jobs", "/repos/other/x/actions/runs/77/cancel"}; !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q", sent, want)
	}
}

// What a key on a run did is a line over the list it was pressed on, and the list is read
// again under it. The line is the receipt's first pair and nothing else of it, so that pair
// says what was done and to which run. GitHub takes a cancel and stops the run later, so
// the list under the line may still have it running, and the line does not say it is over.
func TestARunIsActedOnWithoutLeavingTheList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(srv.Close)
	for id, want := range map[string]string{
		"github.run.retry":  "retried run 42",
		"github.run.cancel": "cancelling run 42",
	} {
		if !declared(t, id).Flash {
			t.Errorf("%s opens its receipt as a page over the list it was run from", id)
		}
		v, err := run(t, id, map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "id": 42})
		if err != nil {
			t.Fatal(err)
		}
		if first := v.(view.KeyValue).Pairs[0]; first.Key+" "+first.Value != want {
			t.Errorf("%s says %q over the list, want %q", id, first.Key+" "+first.Value, want)
		}
	}
}
