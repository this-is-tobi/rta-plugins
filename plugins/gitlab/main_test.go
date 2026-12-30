package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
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
		"gitlab.issue.show":      conn(map[string]any{"project": "g/p", "number": 1}),
		"gitlab.mr.list":         conn(map[string]any{"project": "g/p"}),
		"gitlab.mr.show":         conn(map[string]any{"project": "g/p", "number": 1}),
		"gitlab.pipeline.list":   conn(map[string]any{"project": "g/p"}),
		"gitlab.pipeline.show":   conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.log.get":         conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.release.list":    conn(map[string]any{"project": "g/p"}),
		"gitlab.release.show":    conn(map[string]any{"project": "g/p", "tag": "v1"}),
		"gitlab.pipeline.retry":  conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.pipeline.cancel": conn(map[string]any{"project": "g/p", "id": 1}),
		"gitlab.job.retry":       conn(map[string]any{"project": "g/p", "id": 1}),
	}
}

const fakeToken = "fake-token"

// tokenOf is the token a request carries, as GitLab reads one that may be any
// kind of token: a web login's, the one kind it takes in no other header, is
// refused as a PRIVATE-TOKEN.
func tokenOf(r *http.Request) string {
	if held := r.Header.Get("PRIVATE-TOKEN"); held != "" {
		return "a PRIVATE-TOKEN, which a web login's token is refused as"
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token
}

// fakeGitLab answers the few paths these tests read, keyed by the escaped
// path, since a project's full path is one %2F-encoded segment.
func fakeGitLab(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := tokenOf(r); got != fakeToken {
			t.Errorf("%s arrived with the token %q", r.URL.EscapedPath(), got)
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

// A redirect to another host is refused, and the far side never sees a request.
// Go's client strips the token from one to another domain, and not from one to
// a subdomain of the first.
func TestARedirectToAnotherHostIsRefused(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the other host was reached, with the token %q", tokenOf(r))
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

// A grant is held to the name as it was given, and one of the folder g/p/ is none
// of g/p: a name that ends in "/", or starts with two, is asked for nowhere.
func TestAGrantOfAFolderDoesNotReachTheProjectBesideIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the server was asked for %s", r.URL.EscapedPath())
	}))
	t.Cleanup(srv.Close)
	held := 0
	for _, c := range Plugin().Capabilities {
		if c.Scope != "project" {
			continue
		}
		held++
		for _, project := range []string{"g/p/", "g/p//", " g/p/ ", "//g/p", "/g/p/"} {
			for _, dry := range []bool{false, true} {
				inputs := map[string]any{"url": srv.URL, "token": fakeToken, "project": project, "id": 7}
				_, err := sdktest.Run(t.Context(), Plugin(), c.ID, inputs, dry)
				if verr := view.AsError(err, ""); verr == nil || verr.Code != "gitlab.project.invalid" || verr.Input != "project" {
					t.Errorf("%s of %q (dry run %v): %v, want gitlab.project.invalid on project", c.ID, project, dry, err)
				}
			}
		}
	}
	if held == 0 {
		t.Fatal("no grant names a project: the declarations are no longer read")
	}
}

// The group is one segment of the address as a project is, and escaping leaves
// ".." as it is: the projects of the group ".." are every project the token can
// see.
func TestAGroupThatIsNotAPathIsRefused(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	for _, group := range []string{"..", ".", "g/..", "../g", "g//sub", "g/./sub"} {
		_, err := run(t, "gitlab.project.list", map[string]any{"url": srv.URL, "token": fakeToken, "group": group})
		if verr, ok := err.(*view.Error); !ok || verr.Code != "gitlab.group.invalid" || verr.Input != "group" || verr.Hint == "" {
			t.Errorf("group %q: err = %v, want gitlab.group.invalid on group", group, err)
		}
	}
	if len(asked) > 0 {
		t.Errorf("the instance was asked for %q", asked)
	}
	for _, group := range []string{"g/sub", "/g/sub/"} {
		asked = nil
		if _, err := run(t, "gitlab.project.list", map[string]any{"url": srv.URL, "token": fakeToken, "group": group}); err != nil {
			t.Errorf("group %q: %v", group, err)
		}
		if len(asked) != 1 || asked[0] != "/groups/g%2Fsub/projects" {
			t.Errorf("group %q asked %q, want /groups/g%%2Fsub/projects", group, asked)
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

// It is declared to be a log, which a terminal draws by how bad its lines are.
func TestAJobLogIsDeclaredToBeOne(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{"/projects/g%2Fp/jobs/9/trace": "one\n\x1b[31;1mERROR: tests failed\x1b[0;m\n"})
	v, err := run(t, "gitlab.log.get", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "id": 9, "lines": 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := (view.Text{Body: "ERROR: tests failed", Syntax: "log", Empty: "the job wrote no log"}); !reflect.DeepEqual(v, want) {
		t.Errorf("log = %#v, want %#v", v, want)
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

// A row says how long ago, which is what a list is gone through for, and carries when
// beside it: a sort and -o json go by the time and not by the words.
func TestAListingSaysHowLongAgoAndKeepsWhen(t *testing.T) {
	at := time.Now().Add(-49 * time.Hour).UTC().Truncate(time.Second)
	srv := fakeGitLab(t, map[string]string{"/projects/g%2Fp/pipelines": `[{"id":1,"ref":"main","status":"success","created_at":"` + at.Format(time.RFC3339) + `"}]`})
	v, err := run(t, "gitlab.pipeline.list", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p"})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	i := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Kind == view.KindTimestamp })
	if got := tbl.Rows[0][i]; got != "2d ago" {
		t.Errorf("the row says %q", got)
	}
	if got := tbl.Values[0][i]; got != at.Format(time.RFC3339) {
		t.Errorf("the time beside it is %q, want %s", got, at.Format(time.RFC3339))
	}
}

// Only what is still open asks for anybody: what was merged or closed is done with.
func TestOnlyAnOpenStateIsGradedAsOne(t *testing.T) {
	for state, want := range map[string]string{"opened": "ok", "merged": "info", "closed": "info", "locked": "info"} {
		if got := stateCell(state); got.Value != want {
			t.Errorf("%s is graded %q, want %q", state, got.Value, want)
		}
	}
}

// A colour is where to look. The statuses are those of the pipelines API
// (docs.gitlab.com/api/pipelines); a job that deploys on demand is manual in every
// pipeline, for as long as nobody wants it.
func TestAJobIsColouredByWhetherItNeedsAnybody(t *testing.T) {
	for want, statuses := range map[string][]string{
		"ok":      {"success"},
		"fail":    {"failed"},
		"running": {"created", "waiting_for_resource", "waiting_for_callback", "preparing", "pending", "running"},
		"info":    {"scheduled", "manual", "skipped", "canceled", "canceling"},
		"warn":    {"a_status_of_tomorrow"},
	} {
		for _, status := range statuses {
			if got := pipelineCell(status); got.Value != want {
				t.Errorf("%s is graded %q, want %q", status, got.Value, want)
			}
		}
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
		case strings.HasSuffix(r.URL.Path, "/pipelines/5/jobs"):
			_, _ = w.Write([]byte(`[{"id":7,"status":"failed"}]`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":5,"status":"running"}`))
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
	// A job just asked for is pending, which is what was asked and nothing to look at.
	for _, key := range []string{"project", "status"} {
		if got := lineOf(t, v.(view.KeyValue), key); got.Status != view.GradePlain {
			t.Errorf("%s = %+v, want it drawn plain", key, got)
		}
	}
	if _, err := run(t, "gitlab.pipeline.retry", in(5)); err != nil {
		t.Fatal(err)
	}
	_, err = run(t, "gitlab.pipeline.cancel", in(5))
	if verr, ok := err.(*view.Error); !ok || verr.Code != "gitlab.refused" || !strings.Contains(verr.Hint, "api scope") {
		t.Errorf("err = %v", err)
	}
	want := []string{"POST /projects/g%2Fp/jobs/7/retry ",
		"GET /projects/g%2Fp/pipelines/5/jobs ", "POST /projects/g%2Fp/pipelines/5/retry ",
		"GET /projects/g%2Fp/pipelines/5 ", "POST /projects/g%2Fp/pipelines/5/cancel "}
	if strings.Join(sent, "|") != strings.Join(want, "|") {
		t.Errorf("sent %q, want %q", sent, want)
	}
	if _, err := sdktest.Run(context.Background(), Plugin(), "gitlab.job.retry", in(7), true); err != nil || len(sent) != len(want) {
		t.Errorf("a dry run sent a request or failed: %v, %q", err, sent)
	}
}

// issueFacts is an issue page's first section, by key.
func issueFacts(t *testing.T, v view.View) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, p := range v.(view.Sections).Items[0].View.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	return got
}

func showIssue(t *testing.T, srv *httptest.Server) view.View {
	t.Helper()
	v, err := run(t, "gitlab.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestIssueShowReadsTheIssue(t *testing.T) {
	long := strings.Repeat("a", 5000)
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues/7": `{"iid":7,"title":"a crash","state":"closed","issue_type":"incident",
			"confidential":true,"author":{"username":"ann"},"assignees":[{"username":"bob"},{"username":"cy"}],
			"labels":["bug","p1"],"milestone":{"title":"v1"},"user_notes_count":0,
			"created_at":"2026-12-01T10:00:00Z","updated_at":"2026-12-02T10:00:00Z","closed_at":"2026-12-03T10:00:00Z",
			"web_url":"https://gitlab.example/g/p/-/issues/7","description":"` + long + `"}`,
	})
	v := showIssue(t, srv)
	page := v.(view.Sections)
	var ids []string
	for _, s := range page.Items {
		ids = append(ids, s.ID)
	}
	if want := []string{"issue", "description", "comments"}; !slices.Equal(ids, want) {
		t.Fatalf("sections = %v, want %v", ids, want)
	}
	got := issueFacts(t, v)
	want := map[string]string{"title": "a crash", "state": "closed", "type": "incident", "author": "ann",
		"assignees": "bob, cy", "labels": "bug, p1", "milestone": "v1", "created": "2026-12-01T10:00:00Z",
		"updated": "2026-12-02T10:00:00Z", "closed": "2026-12-03T10:00:00Z", "comments": "0",
		"url": "https://gitlab.example/g/p/-/issues/7"}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %q, want %q", k, got[k], w)
		}
	}
	if !strings.HasPrefix(got["confidential"], "yes") {
		t.Errorf("confidential = %q, want it said", got["confidential"])
	}
	desc := page.Items[1].View.(view.Text)
	if !desc.Markdown || !strings.HasPrefix(desc.Body, strings.Repeat("a", 4000)) ||
		strings.HasPrefix(desc.Body, strings.Repeat("a", 4001)) || !strings.Contains(desc.Body[4000:], "4000") {
		t.Errorf("description: markdown %v, %d bytes ending %q; want the first 4000 characters and a line saying "+
			"it was cut there", desc.Markdown, len(desc.Body), desc.Body[max(0, len(desc.Body)-80):])
	}
}

// An open issue says open, as the other forge plugins do and GitLab does not,
// and the page has no line for what the issue has not got.
func TestAPlainIssueSaysOnlyWhatItIs(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues/7": `{"iid":7,"title":"t","state":"opened","issue_type":"issue",
			"author":{"username":"ann"},"user_notes_count":0}`,
	})
	v := showIssue(t, srv)
	got := issueFacts(t, v)
	if got["state"] != "open" || got["assignees"] != "nobody" || got["labels"] != "none" {
		t.Errorf("facts = %v", got)
	}
	for _, k := range []string{"type", "confidential", "milestone", "closed"} {
		if _, said := got[k]; said {
			t.Errorf("a plain open issue says %s: %q", k, got[k])
		}
	}
	if desc := v.(view.Sections).Items[1].View.(view.Text); desc.Body != "" || desc.Empty != "no description" {
		t.Errorf("description = %+v, want none, saying so", desc)
	}
}

// GitLab records each change to an issue — a label added, an assignee set —
// as a note of its own, a system note, among the comments people wrote. The
// page's comments are the people's: the five latest, oldest of them first,
// asked of GitLab as comments only and sifted again for an instance that
// ignores the asking.
func TestIssueShowLeavesSystemNotesOut(t *testing.T) {
	var asked url.Values
	notes := make([]string, 0, 9)
	for n := 9; n >= 1; n-- { // newest first, as asked; 8, 5 and 2 are system notes
		notes = append(notes, fmt.Sprintf(`{"author":{"username":"u%d"},"body":"note %d\nsecond line",`+
			`"system":%t,"created_at":"2026-12-0%dT10:00:00Z"}`, n, n, n%3 == 2, n))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/projects/g%2Fp/issues/7":
			_, _ = w.Write([]byte(`{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},"user_notes_count":6}`))
		case "/projects/g%2Fp/issues/7/notes":
			asked = r.URL.Query()
			_, _ = w.Write([]byte("[" + strings.Join(notes, ",") + "]"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	comments := showIssue(t, srv).(view.Sections).Items[2].View.(view.Table)
	var authors []string
	for _, row := range comments.Rows {
		authors = append(authors, row[0])
	}
	if want := []string{"u3", "u4", "u6", "u7", "u9"}; !slices.Equal(authors, want) {
		t.Errorf("comments by %v, want the five latest people's, oldest first: %v", authors, want)
	}
	if len(comments.Rows) > 0 && comments.Rows[0][2] != "note 3 second line" {
		t.Errorf("comment = %q, want its lines folded into one", comments.Rows[0][2])
	}
	for k, w := range map[string]string{"sort": "desc", "order_by": "created_at", "per_page": "20",
		"activity_filter": "only_comments"} {
		if got := asked.Get(k); got != w {
			t.Errorf("notes asked with %s=%q, want %q", k, got, w)
		}
	}
}

// An internal comment is for the project's members, and a page can be pasted
// anywhere: its row says what it is, under the field's name before GitLab 15
// as well as after.
func TestAnInternalCommentSaysSo(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues/7": `{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},"user_notes_count":3}`,
		"/projects/g%2Fp/issues/7/notes": `[{"author":{"username":"bob"},"body":"the host is db-3","internal":true},
			{"author":{"username":"cy"},"body":"and db-4","confidential":true},
			{"author":{"username":"ann"},"body":"seen it too"}]`,
	})
	rows := showIssue(t, srv).(view.Sections).Items[2].View.(view.Table).Rows
	if len(rows) != 3 || rows[0][2] != "seen it too" || rows[1][2] != "(internal) and db-4" ||
		rows[2][2] != "(internal) the host is db-3" {
		t.Errorf("rows = %v", rows)
	}
}

// A confidential issue's title is often the part that matters ("XSS in the
// login form"), and the listing says what it is, as the issue's page does.
func TestAConfidentialIssueSaysSoInItsRow(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues?state=opened": `[{"iid":2,"title":"XSS in the login form","state":"opened","confidential":true,
			"author":{"username":"ann"}},{"iid":1,"title":"a typo","state":"opened","author":{"username":"bob"}}]`,
	})
	v, err := run(t, "gitlab.issue.list", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p"})
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 2 || rows[0][1] != "(confidential) XSS in the login form" || rows[1][1] != "a typo" {
		t.Errorf("rows = %v", rows)
	}
}

// A count can promise comments the thread does not hand back — notes the
// token may not see, or on an instance older than the comments-only filter,
// twenty records of changes — and the page says so rather than that there are
// none.
func TestACountAheadOfItsThreadSaysSo(t *testing.T) {
	system := make([]string, 0, 20)
	for range 20 {
		system = append(system, `{"author":{"username":"bot"},"body":"added ~bug label","system":true}`)
	}
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues/7":       `{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},"user_notes_count":3}`,
		"/projects/g%2Fp/issues/7/notes": "[" + strings.Join(system, ",") + "]",
	})
	if got := showIssue(t, srv).(view.Sections).Items[2].View.(view.Table).Empty; !strings.Contains(got, "3 comments") {
		t.Errorf("comments empty = %q, want it to say the 3 the issue counts did not come back", got)
	}
}

// A description cut inside a code block, a pasted log most often, closes the
// block before the line saying where it was cut: left open, the renderer drew
// that line as more of the log.
func TestADescriptionCutInsideACodeBlockClosesItFirst(t *testing.T) {
	body := "It crashes:\n\n```\n" + strings.Repeat("panic line\n", 600) + "```\n"
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues/7": `{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},` +
			`"user_notes_count":0,"description":` + strconv.Quote(body) + `}`,
	})
	desc := showIssue(t, srv).(view.Sections).Items[1].View.(view.Text).Body
	at := strings.Index(desc, "*cut at")
	if at < 0 || strings.Count(desc[:at], "```")%2 != 0 {
		t.Errorf("the line saying where the description was cut is inside its code block: %q", desc[max(0, len(desc)-120):])
	}
}

// The thread is the page's last part, and a refusal reading it leaves the
// issue standing with the reason where the comments would be.
func TestAThreadThatCouldNotBeReadLeavesThePageStanding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/notes") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"403 Forbidden"}`))
			return
		}
		_, _ = w.Write([]byte(`{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},"user_notes_count":2}`))
	}))
	t.Cleanup(srv.Close)
	comments := showIssue(t, srv).(view.Sections).Items[2].View.(view.Table)
	if len(comments.Rows) != 0 || len(comments.Warnings) != 1 || !strings.Contains(comments.Empty, "could not be read") {
		t.Errorf("comments = %d rows, warnings %v, empty %q; want none, the refusal, and a sentence saying so",
			len(comments.Rows), comments.Warnings, comments.Empty)
	}
}

// GitLab answers an issue's notes only to a caller with a token, on every
// instance and for a public project too: without one, the page asks for the
// issue alone, and its comments say where a token is read from.
func TestCommentsWithoutATokenAreNotAskedFor(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		if strings.HasSuffix(r.URL.Path, "/notes") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},"user_notes_count":3}`))
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "gitlab.issue.show", map[string]any{"url": srv.URL, "project": "g/p", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 {
		t.Errorf("read %v, want the issue alone", asked)
	}
	comments := v.(view.Sections).Items[2].View.(view.Table)
	if len(comments.Warnings) != 1 || comments.Warnings[0].Code != "gitlab.token.required" ||
		!strings.Contains(comments.Warnings[0].Hint, "RTA_GITLAB_TOKEN") {
		t.Errorf("comments warnings = %v, want gitlab.token.required naming where a token is read from", comments.Warnings)
	}
}

// An issue nobody commented on costs its one request: the thread's count is
// on the issue, and a page of no comments is no answer to spend one on.
func TestAnIssueWithoutCommentsIsOneRequest(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		_, _ = w.Write([]byte(`{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},"user_notes_count":0}`))
	}))
	t.Cleanup(srv.Close)
	v := showIssue(t, srv)
	if len(asked) != 1 {
		t.Errorf("read %v, want the issue alone", asked)
	}
	if got := v.(view.Sections).Items[2].View.(view.Table).Empty; got != "no comments" {
		t.Errorf("comments empty = %q, want no comments", got)
	}
}

func TestEveryListOpensItsRowsDetail(t *testing.T) {
	want := map[string][]plugin.Action{
		"gitlab.issue.list": {{Key: "enter", Label: "show", Target: "gitlab.issue.show", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"number": "#"}}},
		"gitlab.mr.list": {{Key: "enter", Label: "show", Target: "gitlab.mr.show", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"number": "!"}}},
		"gitlab.pipeline.list": {
			{Key: "enter", Label: "show", Target: "gitlab.pipeline.show", Source: plugin.ActionRow, Bare: true},
			{Key: "R", Label: "retry pipeline", Target: "gitlab.pipeline.retry", Source: plugin.ActionRow, Confirm: true},
			{Key: "X", Label: "cancel pipeline", Target: "gitlab.pipeline.cancel", Source: plugin.ActionRow, Confirm: true}},
		"gitlab.release.list": {{Key: "enter", Label: "show", Target: "gitlab.release.show", Source: plugin.ActionRow, Bare: true}},
		"gitlab.project.list": {{Key: "enter", Label: "overview", Target: "gitlab.overview", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"project": "Project"}}},
	}
	for _, c := range Plugin().Capabilities {
		w, listed := want[c.ID]
		if !listed {
			continue
		}
		delete(want, c.ID)
		if !reflect.DeepEqual(c.Actions, w) {
			t.Errorf("%s actions = %+v, want %+v", c.ID, c.Actions, w)
		}
	}
	if len(want) > 0 {
		t.Errorf("no such capabilities: %v", want)
	}
}

// The first column is what enter hands on and what an agent copies, so it holds the path
// and nothing beside it: "g/old (archived)" is a project the instance does not have.
func TestAnArchivedProjectIsNamedAsItIs(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects": `[{"path_with_namespace":"g/old","visibility":"public","archived":true},{"path_with_namespace":"g/p","visibility":"private"}]`,
	})
	v, err := run(t, "gitlab.project.list", map[string]any{"url": srv.URL, "token": fakeToken})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][2]string{{"g/old", "public, archived"}, {"g/p", "private"}} {
		row := v.(view.Table).Rows[i]
		if got := [2]string{row[0], row[1]}; got != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
}

// A key on a row fills an input from the column named for it, and a listing read in a
// checkout was given no project to hand over beside it. So each list names its rows'
// project: without that column, a key onto a write or a log, which takes its project
// from no checkout, went to the one the configuration names or to none. A narrow screen
// gives the column up first, since every row of one listing says the same, and the row
// still holds it.
func TestEveryListNamesItsRowsProject(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fsub%2Fp/issues?state=opened":         `[{"iid":1,"title":"t","state":"opened","author":{"username":"ann"}}]`,
		"/projects/g%2Fsub%2Fp/merge_requests?state=opened": `[{"iid":2,"title":"t","state":"opened","author":{"username":"ann"}}]`,
		"/projects/g%2Fsub%2Fp/pipelines":                   `[{"id":3,"ref":"main","status":"success"}]`,
		"/projects/g%2Fsub%2Fp/releases":                    `[{"tag_name":"v1"}]`,
	})
	for _, id := range []string{"gitlab.issue.list", "gitlab.mr.list", "gitlab.pipeline.list", "gitlab.release.list"} {
		v, err := run(t, id, map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/sub/p"})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		tbl := v.(view.Table)
		at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return strings.EqualFold(c.Name, "project") })
		if at < 0 || len(tbl.Rows) == 0 {
			t.Errorf("%s: no column named for the project input, or no rows: %v", id, tbl.Columns)
			continue
		}
		if tbl.Columns[at].Priority == 0 {
			t.Errorf("%s: the project column is never given up for width", id)
		}
		for _, row := range tbl.Rows {
			if row[at] != "g/sub/p" {
				t.Errorf("%s: a row names project %q, want g/sub/p", id, row[at])
			}
		}
	}
}

func lineOf(t *testing.T, kv view.KeyValue, key string) view.Pair {
	t.Helper()
	at := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == key })
	if at < 0 {
		t.Fatalf("no line %q in %+v", key, kv.Pairs)
	}
	return kv.Pairs[at]
}

func pairsOf(v view.View) []view.Pair {
	switch v := v.(type) {
	case view.KeyValue:
		return v.Pairs
	case view.Sections:
		var out []view.Pair
		for _, s := range v.Items {
			out = append(out, pairsOf(s.View)...)
		}
		return out
	}
	return nil
}

// A line is graded by the word it begins with unless it declares one. A title, a
// name, a label, a branch and a job are other people's to word, and "Failed logins
// are not counted" is an issue and not a failure.
func TestNobodysWordingColoursAPage(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues/1": `{"iid":1,"title":"failing","state":"opened","author":{"username":"failing"},"labels":["failing"],` +
			`"assignees":[{"username":"failing"}],"milestone":{"title":"failing"},"user_notes_count":0}`,
		"/projects/g%2Fp/merge_requests/2": `{"iid":2,"title":"failing","state":"opened","author":{"username":"failing"},` +
			`"source_branch":"failing","target_branch":"main","detailed_merge_status":"ci_must_pass","head_pipeline":{"id":9,"status":"failed"}}`,
		"/projects/g%2Fp/pipelines/9/jobs": `[{"name":"unit","stage":"failing"}]`,
		"/projects/g%2Fp/releases": `[{"tag_name":"failing","name":"failing","author":{"username":"failing"},` +
			`"milestones":[{"title":"failing"}]}]`,
	})
	morning := newMorningGitLab(t)
	morning.routes[graphqlKey] = reply{body: strings.Replace(youBody(0, nil, 0), `"ann"`, `"failing"`, 1)}
	morning.routes["/projects/g%2Fp"] = reply{body: `{"path_with_namespace":"failing/p","default_branch":"failing","visibility":"public"}`}
	morning.routes["/projects/g%2Fp/pipelines?ref=failing"] = reply{body: `[]`}
	for _, tc := range []struct {
		id, url string
		extra   map[string]any
		want    []string
	}{
		{"gitlab.issue.show", srv.URL, map[string]any{"number": 1}, []string{"title", "author", "assignees", "labels", "milestone"}},
		{"gitlab.mr.show", srv.URL, map[string]any{"number": 2}, []string{"title", "author", "branches", "failed"}},
		{"gitlab.release.show", srv.URL, nil, []string{"tag", "title", "author", "milestones"}},
		{"gitlab.overview", morning.serve().URL + "/api/v4", map[string]any{"detail": true}, []string{"account", "project", "default branch"}},
	} {
		inputs := map[string]any{"url": tc.url, "token": fakeToken, "project": "g/p"}
		maps.Copy(inputs, tc.extra)
		v, err := run(t, tc.id, inputs)
		if err != nil {
			t.Errorf("%s: %v", tc.id, err)
			continue
		}
		var said []string
		for _, p := range pairsOf(v) {
			if !strings.HasPrefix(p.Value, "failing") {
				continue
			}
			said = append(said, p.Key)
			if p.Status != view.GradePlain {
				t.Errorf("%s: %s is %q and declares %q", tc.id, p.Key, p.Value, p.Status)
			}
		}
		if !slices.Equal(said, tc.want) {
			t.Errorf("%s: other people's words on %v, want %v", tc.id, said, tc.want)
		}
	}
}

// GitLab's words for a pipeline are not the ones a line is graded by: "success"
// was drawn like nothing in particular and "pending" amber, over a pipeline
// waiting its turn. A conflict is what only its author can clear.
func TestAMergeRequestsPageGradesItsPipelineAndItsConflict(t *testing.T) {
	for _, tc := range []struct {
		facts           string
		pipeline, merge view.Grade
	}{
		{`"detailed_merge_status":"mergeable","head_pipeline":{"id":9,"status":"success"}`, view.GradeOK, view.GradePlain},
		{`"detailed_merge_status":"ci_still_running","head_pipeline":{"id":9,"status":"pending"}`, view.GradeRunning, view.GradePlain},
		{`"detailed_merge_status":"ci_must_pass","head_pipeline":{"id":9,"status":"failed"}`, view.GradeFail, view.GradePlain},
		{`"has_conflicts":true,"detailed_merge_status":"conflict","head_pipeline":{"id":9,"status":"success"}`, view.GradeOK, view.GradeWarn},
		{`"detailed_merge_status":"conflict","head_pipeline":{"id":9,"status":"success"}`, view.GradeOK, view.GradeWarn},
	} {
		srv := fakeGitLab(t, map[string]string{
			"/projects/g%2Fp/merge_requests/7": `{"iid":7,"title":"t","state":"opened","target_branch":"main",` + tc.facts + `}`,
			"/projects/g%2Fp/pipelines/9/jobs": `[{"name":"unit","stage":"test"}]`,
		})
		v, err := run(t, "gitlab.mr.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "number": 7})
		if err != nil {
			t.Fatal(err)
		}
		if got := lineOf(t, v.(view.KeyValue), "pipeline").Status; got != tc.pipeline {
			t.Errorf("%s: pipeline is graded %q, want %q", tc.facts, got, tc.pipeline)
		}
		if got := lineOf(t, v.(view.KeyValue), "merge status").Status; got != tc.merge {
			t.Errorf("%s: merge status is graded %q, want %q", tc.facts, got, tc.merge)
		}
	}
}

// What is done has nothing left to merge: its page read "merge status —" and
// nothing of who merged or closed it, or when.
func TestAMergeRequestsPageSaysHowItEnded(t *testing.T) {
	for name, tc := range map[string]struct {
		facts string
		want  map[string]string
	}{
		"open, and set to merge by itself": {`"state":"opened","detailed_merge_status":"mergeable","merge_user":{"username":"bea"}`,
			map[string]string{"merge status": "mergeable"}},
		"merged": {`"state":"merged","merged_at":"2026-12-02T12:00:00+02:00",` +
			`"merge_user":{"username":"bea"},"merged_by":{"username":"cal"}`,
			map[string]string{"merged": "2026-12-02T10:00:00Z by bea"}},
		"merged, of a GitLab without merge_user": {`"state":"merged","merged_at":"2026-12-02T10:00:00Z","merged_by":{"username":"cal"}`,
			map[string]string{"merged": "2026-12-02T10:00:00Z by cal"}},
		"merged by nobody GitLab names": {`"state":"merged","merged_at":"2026-12-02T10:00:00Z","merge_user":null`,
			map[string]string{"merged": "2026-12-02T10:00:00Z"}},
		"merged by a user with no username": {`"state":"merged","merged_at":"2026-12-02T10:00:00Z","merge_user":{}`,
			map[string]string{"merged": "2026-12-02T10:00:00Z"}},
		"merged, with no time said": {`"state":"merged","closed_at":"2026-12-03T10:00:00Z"`, map[string]string{}},
		"closed without a merge": {`"state":"closed","closed_at":"2026-12-03T10:00:00Z","closed_by":{"username":"dee"}`,
			map[string]string{"closed": "2026-12-03T10:00:00Z by dee"}},
		"being merged": {`"state":"locked"`, map[string]string{}},
	} {
		srv := fakeGitLab(t, map[string]string{
			"/projects/g%2Fp/merge_requests/7": `{"iid":7,"title":"t",` + tc.facts + `}`,
		})
		v, err := run(t, "gitlab.mr.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "number": 7})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, p := range v.(view.KeyValue).Pairs {
			if p.Key == "merge status" || p.Key == "merged" || p.Key == "closed" {
				got[p.Key] = p.Value
			}
		}
		if !maps.Equal(got, tc.want) {
			t.Errorf("%s: the page says %v, want %v", name, got, tc.want)
		}
		// A username is its owner's to choose, and one can be a word rta grades.
		for _, key := range []string{"merged", "closed"} {
			if _, ok := tc.want[key]; ok && lineOf(t, v.(view.KeyValue), key).Status != view.GradePlain {
				t.Errorf("%s: the line naming who did it is graded by its words", name)
			}
		}
	}
}

// A merge request from a fork runs its pipeline in the fork's project. Asked of
// the target, its jobs were an address with nothing at it, and the page named no
// project that pipeline.show could be given.
func TestAForksPipelineIsReadInTheForksProject(t *testing.T) {
	const unreadable = "could not be read — the pipeline is in the fork's project, which this identity cannot read"
	const jobs = `[{"name":"unit","stage":"test"}]`
	for name, tc := range map[string]struct {
		pipeline string
		answers  map[string]string
		status   int // of a path with no answer
		asked    []string
		project  string // "" for no line
		failed   string
	}{
		"a fork": {`"project_id":2`,
			map[string]string{"/projects/2": `{"path_with_namespace":"ann/p"}`, "/projects/2/pipelines/9/jobs": jobs},
			http.StatusNotFound, []string{"/projects/2", "/projects/2/pipelines/9/jobs"}, "ann/p", "test/unit"},
		"a private fork": {`"project_id":2`, nil,
			http.StatusNotFound, []string{"/projects/2", "/projects/2/pipelines/9/jobs"}, "", unreadable},
		"a fork whose CI is kept to its members": {`"project_id":2`,
			map[string]string{"/projects/2": `{"path_with_namespace":"ann/p"}`},
			http.StatusForbidden, []string{"/projects/2", "/projects/2/pipelines/9/jobs"}, "ann/p", unreadable},
		"the target's own": {`"project_id":1`, map[string]string{"/projects/1/pipelines/9/jobs": jobs},
			http.StatusNotFound, []string{"/projects/1/pipelines/9/jobs"}, "", "test/unit"},
		"the target's own, refused": {`"project_id":1`, nil,
			http.StatusForbidden, []string{"/projects/1/pipelines/9/jobs"}, "",
			"could not be read — the token may not read this: no detail given"},
		"no project said": {`"ref":"main"`, map[string]string{"/projects/g%2Fp/pipelines/9/jobs": jobs},
			http.StatusNotFound, []string{"/projects/g%2Fp/pipelines/9/jobs"}, "", "test/unit"},
	} {
		var asked []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.EscapedPath()
			switch path {
			case "/projects/g%2Fp/merge_requests/7":
				_, _ = w.Write([]byte(`{"iid":7,"title":"t","state":"opened","project_id":1,` +
					`"head_pipeline":{"id":9,"status":"failed",` + tc.pipeline + `}}`))
				return
			case "/projects/g%2Fp/merge_requests/7/approvals":
				_, _ = w.Write([]byte(`{}`))
				return
			}
			asked = append(asked, path)
			body, ok := tc.answers[path]
			if !ok {
				w.WriteHeader(tc.status)
				return
			}
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		v, err := run(t, "gitlab.mr.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "number": 7})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(asked, tc.asked) {
			t.Errorf("%s: asked %q, want %q", name, asked, tc.asked)
		}
		got := map[string]view.Pair{}
		for _, p := range v.(view.KeyValue).Pairs {
			got[p.Key] = p
		}
		if got["failed"].Value != tc.failed || got["pipeline project"].Value != tc.project {
			t.Errorf("%s: failed %q in project %q, want %q in %q", name,
				got["failed"].Value, got["pipeline project"].Value, tc.failed, tc.project)
		}
		if tc.project != "" && got["pipeline project"].Status != view.GradePlain {
			t.Errorf("%s: the fork's path is graded by its words", name)
		}
	}
}

// What GitLab failed to answer is not a fork that cannot be read: the line says
// what happened.
func TestAForksJobsThatFailToComeSayWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() == "/projects/g%2Fp/merge_requests/7" {
			_, _ = w.Write([]byte(`{"iid":7,"state":"opened","project_id":1,` +
				`"head_pipeline":{"id":9,"status":"failed","project_id":2}}`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "gitlab.mr.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	if got := lineOf(t, v.(view.KeyValue), "failed").Value; !strings.Contains(got, "returned 500") {
		t.Errorf("failed = %q, want the failure as it came", got)
	}
}

// A pipeline's page is opened to find what failed, and the log says why: L on a
// job reads it, with the job's own id and the project it is in. log.get names its
// project in a grant and so takes it from no checkout: a row without that column
// would be refused for want of what the page already knew.
func TestAJobsRowOpensItsLog(t *testing.T) {
	at := slices.IndexFunc(Plugin().Capabilities, func(c plugin.Capability) bool { return c.ID == "gitlab.pipeline.show" })
	want := []plugin.Action{
		{Key: "L", Label: "log", Target: "gitlab.log.get", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"id": "Job ID"}},
		{Key: "R", Label: "retry job", Target: "gitlab.job.retry", Source: plugin.ActionRow, Confirm: true,
			Seed: map[string]string{"id": "Job ID"}},
		// About the pipeline, whatever job the cursor is on.
		{Key: "P", Label: "retry pipeline", Target: "gitlab.pipeline.retry", Source: plugin.ActionSelf, Confirm: true},
		{Key: "X", Label: "cancel pipeline", Target: "gitlab.pipeline.cancel", Source: plugin.ActionSelf, Confirm: true}}
	if got := Plugin().Capabilities[at].Actions; !reflect.DeepEqual(got, want) {
		t.Errorf("actions = %+v, want %+v", got, want)
	}
	// The shape of the answer documented under "List all jobs by pipeline"
	// (docs.gitlab.com/api/jobs).
	srv := fakeGitLab(t, map[string]string{"/projects/g%2Fsub%2Fp/pipelines/3/jobs": `[{"id":21,"name":"unit","stage":"test",` +
		`"status":"failed","failure_reason":"script_failure","duration":61.4,"allow_failure":false}]`})
	v, err := run(t, "gitlab.pipeline.show", map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/sub/p", "id": 3})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	for column, want := range map[string]string{"Job ID": "21", "Project": "g/sub/p", "Why it failed": "script failure"} {
		if got := cells(t, tbl, column); !slices.Equal(got, []string{want}) {
			t.Errorf("%s = %v, want %s", column, got, want)
		}
	}
}

// The description is drawn by rta's renderer and, through -o markdown or a
// client rendering the JSON, by others: a code block it leaves open, cut or
// not, is closed by the run that opened it, and a cut falls between
// characters, never inside one. A block is what a CommonMark reader takes for
// one, and the line closing it is indented as the one that opened it: a
// closing line that reader does not take as one opens a block of its own,
// which swallows the line saying where the description was cut and, in a
// document, everything after it.
func TestTheDescriptionClosesTheBlockItLeavesOpen(t *testing.T) {
	cutLine := func(n int) string {
		return "\n\n*cut at 4000 of " + strconv.Itoa(n) + " characters; the issue's page has the rest*"
	}
	for _, tc := range []struct{ name, body, want string }{
		{"a closed block", "a\n```\nx\n```\nb", "a\n```\nx\n```\nb"},
		{"an open block", "a\n```\nx\n", "a\n```\nx\n```"},
		{"an info string", "```go\nx", "```go\nx\n```"},
		{"an indented fence", "  ```\nx", "  ```\nx\n  ```"},
		{"a block in a list item", "1. Run:\n   ```sh\n   make", "1. Run:\n   ```sh\n   make\n   ```"},
		{"a code span opening a line", "```npm i``` fails\nmore", "```npm i``` fails\nmore"},
		{"four backticks", "````\nx", "````\nx\n````"},
		{"three backticks inside four", "````\n```\nx", "````\n```\nx\n````"},
		{"a fence with words after it", "```\nx\n``` y\nz", "```\nx\n``` y\nz\n```"},
		{"a closing fence with spaces after it", "```\nx\n```  \ny", "```\nx\n```  \ny"},
		{"four spaces in", "a\n\n    ```\n    x", "a\n\n    ```\n    x"},
		{"a tab in", "\t```\nx", "\t```\nx"},
		{"CRLF line ends", "```\r\nx\r\n", "```\r\nx\r\n```"},
		{"tildes holding backticks", "~~~\n```\nx", "~~~\n```\nx\n~~~"},
		{"a cut inside a block", "```\n" + strings.Repeat("x", 5000), "```\n" + strings.Repeat("x", 3996) + "\n```" + cutLine(5004)},
		{"a cut after a closed block", "```\nx\n```\n" + strings.Repeat("a", 5000),
			"```\nx\n```\n" + strings.Repeat("a", 3990) + cutLine(5010)},
		{"a cut in multi-byte text", strings.Repeat("日", 4100), strings.Repeat("日", 4000) + cutLine(4100)},
	} {
		if got := cutDescription(tc.body, "issue"); got != tc.want {
			t.Errorf("%s: got …%q, want …%q", tc.name, got[max(0, len(got)-90):], tc.want[max(0, len(tc.want)-90):])
		}
	}
}

// A title is cut by the drawing, at the width there is, and by nothing before it: a listing
// that cut its own did so in json, in csv and for an agent too, and each of those has no width.
// What a cut may not take, that a row is confidential or not out yet, goes in front.
func TestAListHandsItsTextOverWhole(t *testing.T) {
	title := strings.TrimSpace(strings.Repeat("every word of a long title ", 9))
	const names = "area::importer, priority::critical, needs-changelog, good first issue, help wanted"
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues?state=opened": `[{"iid":1,"title":"` + title + `","state":"opened","confidential":true,
			"labels":["area::importer","priority::critical","needs-changelog","good first issue","help wanted"]}]`,
		"/projects/g%2Fp/merge_requests?state=opened": `[{"iid":2,"title":"` + title + `","state":"opened"}]`,
		"/projects/g%2Fp/releases":                    `[{"tag_name":"v2","name":"` + title + `","upcoming_release":true}]`,
	})
	for id, want := range map[string]map[string]string{
		"gitlab.issue.list":   {"Title": "(confidential) " + title, "Labels": names},
		"gitlab.mr.list":      {"Title": title},
		"gitlab.release.list": {"Title": "(upcoming) " + title},
	} {
		v, err := run(t, id, map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p"})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		for column, text := range want {
			if got := cells(t, v.(view.Table), column); len(got) != 1 || got[0] != text {
				t.Errorf("%s: %s = %q", id, column, got)
			}
		}
	}

	g := newMorningGitLab(t)
	for key, r := range g.routes {
		r.body = longTitles(r.body, title)
		g.routes[key] = r
	}
	page := g.page(nil)
	for _, id := range []string{"yours", "review", "assigned", "incidents", "mrs", "issues"} {
		got := cells(t, listOf(t, page, id), "Title")
		if len(got) == 0 || slices.ContainsFunc(got, func(s string) bool { return strings.TrimPrefix(s, "(confidential) ") != title }) {
			t.Errorf("%s holds the titles %q", id, got)
		}
	}
}

// longTitles is body with every title in it made title.
func longTitles(body, title string) string {
	return regexp.MustCompile(`"title":"[^"]*"`).ReplaceAllString(body, `"title":"`+title+`"`)
}
