package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."))
}

func conformanceInputs(dir string) map[string]map[string]any {
	conn := func(m map[string]any) map[string]any {
		m["url"] = "http://" + sdktest.Nowhere(dir)
		m["token"] = "conformance"
		return m
	}
	return map[string]map[string]any{
		"github.overview":   conn(map[string]any{}),
		"github.repo.list":  conn(map[string]any{}),
		"github.issue.list": conn(map[string]any{"repo": "o/r"}),
		"github.pr.list":    conn(map[string]any{"repo": "o/r"}),
		"github.pr.show":    conn(map[string]any{"repo": "o/r", "number": 1}),
		"github.run.list":   conn(map[string]any{"repo": "o/r"}),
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

func TestIssueListLeavesPullRequestsOut(t *testing.T) {
	srv := fakeGitHub(t, map[string]string{
		"/repos/o/r/issues": `[{"number":1,"title":"a bug","state":"open","user":{"login":"ann"}},
			{"number":2,"title":"a fix","state":"open","user":{"login":"bob"},"pull_request":{}}]`,
	})
	v, err := run(t, "github.issue.list", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 1 || tbl.Rows[0][1] != "a bug" {
		t.Errorf("rows = %v, want the issue alone", tbl.Rows)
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
