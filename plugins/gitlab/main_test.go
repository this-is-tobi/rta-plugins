package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleRedaction, "gitlab.log.get",
			"it returns the log itself, which is why it is behind a grant; there is no credential beside it to mask"))
}

func conformanceInputs(dir string) map[string]map[string]any {
	conn := func(m map[string]any) map[string]any {
		m["url"] = "http://" + sdktest.Nowhere(dir)
		m["token"] = "conformance"
		return m
	}
	return map[string]map[string]any{
		"gitlab.overview":        conn(map[string]any{}),
		"gitlab.project.list":    conn(map[string]any{}),
		"gitlab.issue.list":      conn(map[string]any{"project": "g/p"}),
		"gitlab.mr.list":         conn(map[string]any{"project": "g/p"}),
		"gitlab.mr.show":         conn(map[string]any{"project": "g/p", "number": 1}),
		"gitlab.pipeline.list":   conn(map[string]any{"project": "g/p"}),
		"gitlab.pipeline.show":   conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.log.get":         conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.release.list":    conn(map[string]any{"project": "g/p"}),
		"gitlab.pipeline.retry":  conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.pipeline.cancel": conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.job.retry":       conn(map[string]any{"project": "g/p", "id": 1}),
	}
}

const fakeToken = "fake-token"

// fakeGitLab answers the few paths these tests read, keyed by the escaped
// path, since a project's full path is one %2F-encoded segment.
func fakeGitLab(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != fakeToken {
			t.Errorf("%s arrived with PRIVATE-TOKEN %q", r.URL.EscapedPath(), got)
		}
		key := r.URL.EscapedPath()
		if q := r.URL.Query().Get("state"); q != "" {
			key += "?state=" + q
		}
		body, ok := routes[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"404 Not Found"}`))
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

// A nested project is one encoded segment, and open is asked for in GitLab's
// own word for it.
func TestANestedProjectIsOneSegmentAndOpenIsOpened(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fsub%2Fp/issues?state=opened": `[{"iid":3,"title":"a bug","state":"opened","author":{"username":"ann"},"labels":["bug"]}]`,
	})
	v, err := run(t, "gitlab.issue.list", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/sub/p"})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 1 || tbl.Rows[0][1] != "a bug" || tbl.Rows[0][2] != "open" {
		t.Errorf("rows = %v", tbl.Rows)
	}
}

func TestMRShowNamesTheJobsThatFailed(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/merge_requests/7": `{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},
			"source_branch":"feat","target_branch":"main","detailed_merge_status":"ci_must_pass","changes_count":"4",
			"head_pipeline":{"id":99,"status":"failed"}}`,
		"/projects/g%2Fp/pipelines/99/jobs": `[{"name":"unit","stage":"test"},{"name":"lint","stage":"check"}]`,
	})
	v, err := run(t, "gitlab.mr.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	if got["pipeline"] != "failed (#99)" || got["failed"] != "test/unit, check/lint" || got["merge status"] != "ci must pass" {
		t.Errorf("pairs = %v", got)
	}
}

// A redirect to another host would carry PRIVATE-TOKEN there, which Go's
// client does not strip; it is refused, and the far side never sees a request.
func TestARedirectToAnotherHostIsRefused(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the other host was reached, with PRIVATE-TOKEN %q", r.Header.Get("PRIVATE-TOKEN"))
	}))
	t.Cleanup(far.Close)
	near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(far.URL, "127.0.0.1", "localhost", 1)+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(near.Close)
	_, err := run(t, "gitlab.mr.list", map[string]any{"url": near.URL, "token": fakeToken, "project": "g/p"})
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "gitlab.redirect.refused" {
		t.Errorf("err = %v, want gitlab.redirect.refused", err)
	}
}

func TestAProjectThatIsNotAPathIsRefused(t *testing.T) {
	for _, project := range []string{"just-a-name", "g//p", "g/../p", "g/./p"} {
		_, err := run(t, "gitlab.mr.list", map[string]any{"url": "http://127.0.0.1:1", "token": fakeToken, "project": project})
		if verr, ok := err.(*view.Error); !ok || verr.Code != "gitlab.project.invalid" {
			t.Errorf("project %q: err = %v, want gitlab.project.invalid", project, err)
		}
	}
}

// A log reads as the terminal left it: colours gone, a section's heading
// kept, its end marker dropped, and a progress bar at its last state.
func TestALogReadsAsTheTerminalLeftIt(t *testing.T) {
	raw := "section_start:1700000000:prepare\r\x1b[0K\x1b[36;1mPreparing the executor\x1b[0;m\n" +
		"Downloading 10%\rDownloading 100%\n" +
		"\x1b[31;1mERROR: tests failed\x1b[0;m\n" +
		"section_end:1700000001:prepare\r\x1b[0K\n"
	want := "Preparing the executor\nDownloading 100%\nERROR: tests failed\n"
	if got := plainLog(raw); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPipelineJobsReadInStageOrderWithTheirReason(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/pipelines/5/jobs": `[{"id":3,"name":"deploy","stage":"deploy","status":"skipped"},
			{"id":2,"name":"unit","stage":"test","status":"failed","failure_reason":"script_failure","duration":61.4},
			{"id":1,"name":"build","stage":"build","status":"success","duration":30}]`,
	})
	v, err := run(t, "gitlab.pipeline.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "id": 5})
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 3 || rows[0][1] != "build" || rows[1][4] != "script failure" || rows[1][3] != "1m1s" {
		t.Errorf("rows = %v", rows)
	}
}

func TestApprovalsSayWhoAndHowManyMore(t *testing.T) {
	a := approvalsRep{ApprovalsLeft: 1}
	a.ApprovedBy = append(a.ApprovedBy, struct {
		User userRep `json:"user"`
	}{User: userRep{Username: "ann"}})
	if got := approvalSummary(a); got != "approved by ann; 1 more approval needed" {
		t.Errorf("got %q", got)
	}
}

// Each action is one POST, to the project's own path, with no body: nothing
// an agent wrote leaves with it.
func TestPipelineAndJobActionsPostAndCarryNothing(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent = append(sent, r.Method+" "+r.URL.EscapedPath()+" "+string(body))
		switch {
		case strings.HasSuffix(r.URL.Path, "/jobs/7/retry"):
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":8,"status":"pending","web_url":"https://gl.example/g/p/-/jobs/8"}`))
		case strings.HasSuffix(r.URL.Path, "/cancel"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"403 Forbidden"}`))
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":5,"status":"running"}`))
		}
	}))
	t.Cleanup(srv.Close)
	in := func(id int) map[string]any {
		return map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "id": id}
	}
	v, err := run(t, "gitlab.job.retry", in(7))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	if got["retried job"] != "7" || got["new job"] != "8" || got["status"] != "pending" {
		t.Errorf("receipt = %v", got)
	}
	if _, err := run(t, "gitlab.pipeline.retry", in(5)); err != nil {
		t.Fatal(err)
	}
	_, err = run(t, "gitlab.pipeline.cancel", in(5))
	if verr, ok := err.(*view.Error); !ok || verr.Code != "gitlab.refused" || !strings.Contains(verr.Hint, "api scope") {
		t.Errorf("err = %v", err)
	}
	want := []string{"POST /projects/g%2Fp/jobs/7/retry ", "POST /projects/g%2Fp/pipelines/5/retry ",
		"POST /projects/g%2Fp/pipelines/5/cancel "}
	if strings.Join(sent, "|") != strings.Join(want, "|") {
		t.Errorf("sent %q, want %q", sent, want)
	}
	if _, err := sdktest.Run(context.Background(), Plugin(), "gitlab.job.retry", in(7), true); err != nil || len(sent) != 3 {
		t.Errorf("a dry run sent a request or failed: %v, %q", err, sent)
	}
}
