package main

import (
	"context"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleRedaction, "github.log.get",
			"it returns the log itself, which is why it is behind a grant; there is no credential beside it to mask"))
}

func conformanceInputs(dir string) map[string]map[string]any {
	conn := func(m map[string]any) map[string]any {
		m["url"] = "http://" + sdktest.Nowhere(dir)
		m["token"] = "conformance"
		return m
	}
	return map[string]map[string]any{
		"github.overview":     conn(map[string]any{}),
		"github.repo.list":    conn(map[string]any{}),
		"github.issue.list":   conn(map[string]any{"repo": "o/r"}),
		"github.pr.list":      conn(map[string]any{"repo": "o/r"}),
		"github.pr.show":      conn(map[string]any{"repo": "o/r", "number": 1}),
		"github.run.list":     conn(map[string]any{"repo": "o/r"}),
		"github.run.show":     conn(map[string]any{"repo": "o/r", "id": 1}),
		"github.log.get":      conn(map[string]any{"repo": "o/r", "id": 1}),
		"github.release.list": conn(map[string]any{"repo": "o/r"}),
		"github.run.retry":    conn(map[string]any{"repo": "o/r", "id": 1}),
		"github.run.cancel":   conn(map[string]any{"repo": "o/r", "id": 1}),
	}
}

const fakeToken = "fake-token"

// fakeGitHub answers the few paths these tests read, and records whether
// every request carried the token.
func fakeGitHub(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+fakeToken {
			t.Errorf("%s arrived with Authorization %q", r.URL.Path, got)
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func run(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, false)
}

func TestIssueListReadsIssuesThroughSearch(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/issues" {
			t.Errorf("read %s, want the search API", r.URL.Path)
		}
		asked = r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`{"total_count":4,"items":[{"number":1,"title":"a bug","state":"open","user":{"login":"ann"}}]}`))
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "github.issue.list", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "label": "bug", "limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := `repo:o/r is:issue is:open label:"bug"`; asked != want {
		t.Errorf("q = %q, want %q", asked, want)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 1 || tbl.Rows[0][1] != "a bug" || len(tbl.Warnings) != 1 {
		t.Errorf("rows = %v, warnings = %v: one issue, and the three more said", tbl.Rows, tbl.Warnings)
	}
}

func TestPRShowNamesTheChecksThatFailed(t *testing.T) {
	srv := fakeGitHub(t, map[string]string{
		"/repos/o/r/pulls/7": `{"number":7,"title":"t","state":"open","mergeable":true,"mergeable_state":"clean",
			"user":{"login":"ann"},"head":{"ref":"feat","sha":"abc"},"base":{"ref":"main"}}`,
		"/repos/o/r/commits/abc/check-runs": `{"check_runs":[{"name":"lint","status":"completed","conclusion":"success"},
			{"name":"test","status":"completed","conclusion":"failure"},{"name":"e2e","status":"in_progress"}]}`,
	})
	v, err := run(t, "github.pr.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	if got["checks"] != "1 success, 1 failure, 1 in progress" || got["failed"] != "test" || got["mergeable"] != "yes" {
		t.Errorf("pairs = %v", got)
	}
}

// A redirect to another host would carry the token there; it is refused, and
// the far side never sees a request.
func TestARedirectToAnotherHostIsRefused(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the other host was reached, with Authorization %q", r.Header.Get("Authorization"))
	}))
	t.Cleanup(far.Close)
	near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(far.URL, "127.0.0.1", "localhost", 1)+r.URL.Path, http.StatusMovedPermanently)
	}))
	t.Cleanup(near.Close)
	_, err := run(t, "github.pr.list", map[string]any{"url": near.URL, "token": fakeToken, "repo": "o/r"})
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "github.redirect.refused" {
		t.Errorf("err = %v, want github.redirect.refused", err)
	}
}

func TestARepoThatIsNotOwnerNameIsRefused(t *testing.T) {
	for _, repo := range []string{"just-a-name", "o/r/extra", "/r"} {
		_, err := run(t, "github.pr.list", map[string]any{"url": "http://127.0.0.1:1", "token": fakeToken, "repo": repo})
		if verr, ok := err.(*view.Error); !ok || verr.Code != "github.repo.invalid" {
			t.Errorf("repo %q: err = %v, want github.repo.invalid", repo, err)
		}
	}
}

// A log is served by a redirect to storage on another host: it is followed
// over https, the token is not carried there, and the tail comes back.
func TestAJobLogIsFetchedWithoutCarryingTheToken(t *testing.T) {
	var lines []string
	for i := 1; i <= 50; i++ {
		lines = append(lines, "line "+strconv.Itoa(i))
	}
	storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("the storage host was sent Authorization %q", got)
		}
		_, _ = w.Write([]byte(strings.Join(lines, "\n") + "\n"))
	}))
	t.Cleanup(storage.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: storage.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, storage.URL+"/signed", http.StatusFound)
	}))
	t.Cleanup(api.Close)
	v, err := run(t, "github.log.get", map[string]any{"url": api.URL, "token": fakeToken, "ca-file": ca, "repo": "o/r", "id": 9, "lines": 3})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Text).Body; got != "line 48\nline 49\nline 50" {
		t.Errorf("tail = %q", got)
	}
}

// The same redirect to plain http is refused: a log never crosses in the clear.
func TestAJobLogIsNotFetchedOverPlainHTTP(t *testing.T) {
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the plain-http storage host was reached")
	}))
	t.Cleanup(storage.Close)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, storage.URL+"/signed", http.StatusFound)
	}))
	t.Cleanup(api.Close)
	_, err := run(t, "github.log.get", map[string]any{"url": api.URL, "token": fakeToken, "repo": "o/r", "id": 9})
	if verr, ok := err.(*view.Error); !ok || verr.Code != "github.redirect.refused" {
		t.Errorf("err = %v, want github.redirect.refused", err)
	}
}

func TestReviewsCountEachReviewersLatestVerdict(t *testing.T) {
	got := reviewSummary([]reviewRep{
		{User: userRep{Login: "ann"}, State: "CHANGES_REQUESTED"},
		{User: userRep{Login: "bob"}, State: "APPROVED"},
		{User: userRep{Login: "ann"}, State: "COMMENTED"},
		{User: userRep{Login: "ann"}, State: "APPROVED"},
		{User: userRep{Login: "cy"}, State: "CHANGES_REQUESTED"},
	})
	if want := "changes requested by cy; approved by ann, bob"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A retry and a cancel are one POST each, to the run's own path, with no body:
// nothing an agent wrote leaves with them.
func TestRunActionsPostToTheRunAndCarryNothing(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.Path+" "+string(body))
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"Cannot cancel a workflow run that is completed."}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(srv.Close)
	in := func() map[string]any {
		return map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "id": 42}
	}
	v, err := run(t, "github.run.retry", in())
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.KeyValue).Pairs[0]; got.Key != "retried" || got.Value != "run 42" {
		t.Errorf("receipt = %v", got)
	}
	_, err = run(t, "github.run.cancel", in())
	if verr, ok := err.(*view.Error); !ok || verr.Code != "github.conflict" || !strings.Contains(verr.Message, "completed") {
		t.Errorf("err = %v", err)
	}
	want := []string{"POST /repos/o/r/actions/runs/42/rerun-failed-jobs ", "POST /repos/o/r/actions/runs/42/cancel "}
	if strings.Join(sent, "|") != strings.Join(want, "|") {
		t.Errorf("sent %q, want %q", sent, want)
	}
	if _, err := sdktest.Run(context.Background(), Plugin(), "github.run.retry", in(), true); err != nil || len(sent) != 2 {
		t.Errorf("a dry run sent a request or failed: %v, %q", err, sent)
	}
}
