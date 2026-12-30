package main

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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
		"github.issue.show":   conn(map[string]any{"repo": "o/r", "number": 1}),
		"github.pr.list":      conn(map[string]any{"repo": "o/r"}),
		"github.pr.show":      conn(map[string]any{"repo": "o/r", "number": 1}),
		"github.run.list":     conn(map[string]any{"repo": "o/r"}),
		"github.run.show":     conn(map[string]any{"repo": "o/r", "id": 1}),
		"github.log.get":      conn(map[string]any{"repo": "o/r", "id": 1}),
		"github.release.list": conn(map[string]any{"repo": "o/r"}),
		"github.release.show": conn(map[string]any{"repo": "o/r", "tag": "v1"}),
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

// A space or a colon is no part of a GitHub name, and reached the search API's
// query as a qualifier of its own: "o/r user:x" widened a listing to x's
// repositories and labelled their rows o/r user:x.
func TestARepoThatIsNotOwnerNameIsRefused(t *testing.T) {
	for _, repo := range []string{"just-a-name", "o/r/extra", "/r", "o/r user:x", "o/r x", "o:x/r", "o/..", "o/."} {
		_, err := run(t, "github.pr.list", map[string]any{"url": "http://127.0.0.1:1", "token": fakeToken, "repo": repo})
		if verr, ok := err.(*view.Error); !ok || verr.Code != "github.repo.invalid" {
			t.Errorf("repo %q: err = %v, want github.repo.invalid", repo, err)
		}
	}
}

// A grant is held to the name as it was given, and one of the folder o/r/ is none
// of o/r: a name that ends in "/", or starts with two, is asked for nowhere.
func TestAGrantOfAFolderDoesNotReachTheRepositoryBesideIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the server was asked for %s", r.URL.EscapedPath())
	}))
	t.Cleanup(srv.Close)
	held := 0
	for _, c := range Plugin().Capabilities {
		if c.Scope != "repo" {
			continue
		}
		held++
		for _, repo := range []string{"o/r/", "o/r//", " o/r/ ", "//o/r", "/o/r/"} {
			for _, dry := range []bool{false, true} {
				inputs := map[string]any{"url": srv.URL, "token": fakeToken, "repo": repo, "id": 7}
				_, err := sdktest.Run(t.Context(), Plugin(), c.ID, inputs, dry)
				if verr := view.AsError(err, ""); verr == nil || verr.Code != "github.repo.invalid" || verr.Input != "repo" {
					t.Errorf("%s of %q (dry run %v): %v, want github.repo.invalid on repo", c.ID, repo, dry, err)
				}
			}
		}
	}
	if held == 0 {
		t.Fatal("no grant names a repository: the declarations are no longer read")
	}
}

// The owner whose repositories are listed is a segment of the address too, and
// escaping leaves ".." as it is.
func TestAnOwnerThatIsNoNameIsRefused(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	for _, owner := range []string{"..", ".", "o/r", "../user", "o x"} {
		_, err := run(t, "github.repo.list", map[string]any{"url": srv.URL, "token": fakeToken, "owner": owner})
		if verr, ok := err.(*view.Error); !ok || verr.Code != "github.owner.invalid" || verr.Input != "owner" || verr.Hint == "" {
			t.Errorf("owner %q: err = %v, want github.owner.invalid on owner", owner, err)
		}
	}
	if len(asked) > 0 {
		t.Errorf("the server was asked for %q", asked)
	}
	if _, err := run(t, "github.repo.list", map[string]any{"url": srv.URL, "token": fakeToken, "owner": " an-owner_x "}); err != nil {
		t.Errorf("%v", err)
	}
	if len(asked) != 1 || asked[0] != "/orgs/an-owner_x/repos" {
		t.Errorf("asked %q, want /orgs/an-owner_x/repos", asked)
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
	if want := (view.Text{Body: "line 48\nline 49\nline 50", Syntax: "log", Empty: "the job wrote no log"}); !reflect.DeepEqual(v, want) {
		t.Errorf("tail = %#v, want %#v", v, want)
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
		w.WriteHeader(map[bool]int{true: http.StatusAccepted, false: http.StatusCreated}[strings.HasSuffix(r.URL.Path, "/cancel")])
		_, _ = w.Write([]byte(`{}`))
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
	if got := lineOf(t, v.(view.KeyValue), "repository"); got.Status != view.GradePlain {
		t.Errorf("repository = %+v, want a name drawn as one", got)
	}
	v, err = run(t, "github.run.cancel", in())
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.KeyValue).Pairs[0]; got.Key != "cancelling" || got.Value != "run 42" {
		t.Errorf("receipt = %v", got)
	}
	want := []string{"POST /repos/o/r/actions/runs/42/rerun-failed-jobs ", "POST /repos/o/r/actions/runs/42/cancel "}
	if strings.Join(sent, "|") != strings.Join(want, "|") {
		t.Errorf("sent %q, want %q", sent, want)
	}
	if _, err := sdktest.Run(context.Background(), Plugin(), "github.run.retry", in(), true); err != nil || len(sent) != 2 {
		t.Errorf("a dry run sent a request or failed: %v, %q", err, sent)
	}
}

// GitHub lists an issue's comments oldest first, so the latest five are the
// last page by the comment count, and when that page holds fewer than five,
// the page before it too: seven comments are pages 2 and 1 of five.
func TestIssueShowReadsTheIssueAndItsLatestFiveComments(t *testing.T) {
	long := strings.Repeat("a", 5000)
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/issues/7":
			_, _ = w.Write([]byte(`{"number":7,"title":"a crash","state":"closed","state_reason":"not_planned",
				"user":{"login":"ann"},"assignees":[{"login":"bob"},{"login":"cy"}],"labels":[{"name":"bug"}],
				"milestone":{"title":"v1"},"comments":7,"created_at":"2026-12-01T10:00:00Z",
				"updated_at":"2026-12-02T10:00:00Z","closed_at":"2026-12-03T10:00:00Z",
				"html_url":"https://github.com/o/r/issues/7","body":"` + long + `"}`))
		case "/repos/o/r/issues/7/comments":
			if got := r.URL.Query().Get("per_page"); got != "5" {
				t.Errorf("per_page = %q, want 5", got)
			}
			page := r.URL.Query().Get("page")
			pages = append(pages, page)
			from, to := map[string]int{"1": 1, "2": 6}[page], map[string]int{"1": 5, "2": 7}[page]
			var items []string
			for n := from; from > 0 && n <= to; n++ {
				items = append(items, fmt.Sprintf(`{"user":{"login":"u%d"},"body":"comment %d\nsecond line",`+
					`"created_at":"2026-12-0%dT10:00:00Z"}`, n, n, n))
			}
			_, _ = w.Write([]byte("[" + strings.Join(items, ",") + "]"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections)
	var ids []string
	for _, s := range page.Items {
		ids = append(ids, s.ID)
	}
	if want := []string{"issue", "description", "comments"}; !slices.Equal(ids, want) {
		t.Fatalf("sections = %v, want %v", ids, want)
	}
	facts := map[string]string{}
	for _, p := range page.Items[0].View.(view.KeyValue).Pairs {
		facts[p.Key] = p.Value
	}
	if facts["state"] != "closed — not planned" || facts["assignees"] != "bob, cy" || facts["milestone"] != "v1" ||
		facts["comments"] != "7" || facts["url"] != "https://github.com/o/r/issues/7" {
		t.Errorf("facts = %v", facts)
	}
	desc := page.Items[1].View.(view.Text)
	if !desc.Markdown || !strings.HasPrefix(desc.Body, strings.Repeat("a", 4000)) ||
		strings.HasPrefix(desc.Body, strings.Repeat("a", 4001)) || !strings.Contains(desc.Body[4000:], "4000") {
		t.Errorf("description: markdown %v, %d bytes ending %q; want the first 4000 characters and a line saying "+
			"it was cut there", desc.Markdown, len(desc.Body), desc.Body[max(0, len(desc.Body)-80):])
	}
	comments := page.Items[2].View.(view.Table)
	var authors []string
	for _, row := range comments.Rows {
		authors = append(authors, row[0])
	}
	if want := []string{"u3", "u4", "u5", "u6", "u7"}; !slices.Equal(authors, want) {
		t.Errorf("comments by %v, want the latest five oldest first, %v", authors, want)
	}
	if len(comments.Rows) > 0 && comments.Rows[0][2] != "comment 3 second line" {
		t.Errorf("comment = %q, want its lines folded into one", comments.Rows[0][2])
	}
	if !slices.Equal(pages, []string{"2", "1"}) {
		t.Errorf("comment pages read = %v, want the last, then the one before it", pages)
	}
}

// A description cut inside a code block, a pasted log most often, closes the
// block before the line saying where it was cut: left open, the renderer drew
// that line as more of the log.
func TestADescriptionCutInsideACodeBlockClosesItFirst(t *testing.T) {
	body := "It crashes:\n\n```\n" + strings.Repeat("panic line\n", 600) + "```\n"
	srv := fakeGitHub(t, map[string]string{
		"/repos/o/r/issues/7": `{"number":7,"title":"t","state":"open","user":{"login":"ann"},"comments":0,"body":` +
			strconv.Quote(body) + `}`,
	})
	v, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	desc := v.(view.Sections).Items[1].View.(view.Text).Body
	at := strings.Index(desc, "*cut at")
	if at < 0 || strings.Count(desc[:at], "```")%2 != 0 {
		t.Errorf("the line saying where the description was cut is inside its code block: %q", desc[max(0, len(desc)-120):])
	}
}

// The thread is the page's last part, and a refusal reading it — a token
// without Issues access to it, the budget spent — leaves the issue standing
// with the reason where the comments would be.
func TestAThreadThatCouldNotBeReadLeavesThePageStanding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/r/issues/7/comments" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"number":7,"title":"t","state":"open","user":{"login":"ann"},"comments":2,"body":"b"}`))
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	comments := v.(view.Sections).Items[2].View.(view.Table)
	if len(comments.Rows) != 0 || len(comments.Warnings) != 1 || !strings.Contains(comments.Empty, "could not be read") {
		t.Errorf("comments = %d rows, warnings %v, empty %q; want none, the refusal, and a sentence saying so",
			len(comments.Rows), comments.Warnings, comments.Empty)
	}
}

// An issue nobody commented on costs its one request: without a token the
// budget is sixty an hour, and a page of no comments is no answer to spend one on.
func TestAnIssueWithoutCommentsIsOneRequest(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		_, _ = w.Write([]byte(`{"number":7,"title":"t","state":"open","user":{"login":"ann"},"comments":0,"body":""}`))
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 {
		t.Errorf("read %v, want the issue alone", asked)
	}
	if got := v.(view.Sections).Items[2].View.(view.Table).Empty; got != "no comments" {
		t.Errorf("comments empty = %q, want no comments", got)
	}
}

func TestIssueShowRefusesAPullRequest(t *testing.T) {
	srv := fakeGitHub(t, map[string]string{
		"/repos/o/r/issues/7": `{"number":7,"title":"t","state":"open","user":{"login":"ann"},"pull_request":{}}`,
	})
	_, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "github.issue.pullrequest" || !strings.Contains(verr.Hint, "github pr show 7") {
		t.Errorf("err = %v, want github.issue.pullrequest with a hint naming github pr show 7", err)
	}
}

func TestEveryListOpensItsRowsDetail(t *testing.T) {
	want := map[string][]plugin.Action{
		"github.issue.list": {{Key: "enter", Label: "show", Target: "github.issue.show", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"number": "#"}}},
		"github.pr.list": {{Key: "enter", Label: "show", Target: "github.pr.show", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"number": "#"}}},
		"github.run.list": {
			{Key: "enter", Label: "show", Target: "github.run.show", Source: plugin.ActionRow, Bare: true},
			{Key: "R", Label: "retry run", Target: "github.run.retry", Source: plugin.ActionRow, Confirm: true},
			{Key: "X", Label: "cancel run", Target: "github.run.cancel", Source: plugin.ActionRow, Confirm: true}},
		"github.release.list": {{Key: "enter", Label: "show", Target: "github.release.show", Source: plugin.ActionRow, Bare: true}},
		"github.repo.list": {{Key: "enter", Label: "overview", Target: "github.overview", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"repo": "Repository"}}},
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

// The first column is what enter hands on and what an agent copies, so it holds the name
// and nothing beside it: "o/old (archived)" is a repository GitHub does not have.
func TestAnArchivedRepositoryIsNamedAsItIs(t *testing.T) {
	srv := fakeGitHub(t, map[string]string{
		"/user/repos": `[{"full_name":"o/old","visibility":"public","archived":true},{"full_name":"o/r","visibility":"private"}]`,
	})
	v, err := run(t, "github.repo.list", map[string]any{"url": srv.URL, "token": fakeToken})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][2]string{{"o/old", "public, archived"}, {"o/r", "private"}} {
		row := v.(view.Table).Rows[i]
		if got := [2]string{row[0], row[1]}; got != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
}

// A key on a row fills an input from the column named for it, and a listing read in a
// checkout was given no repository to hand over beside it. So each list names its rows'
// repository: without that column, a key onto a write or a log, which takes its
// repository from no checkout, went to the one the configuration names or to none. A
// narrow screen gives the column up first, since every row of one listing says the
// same, and the row still holds it.
func TestEveryListNamesItsRowsRepository(t *testing.T) {
	srv := fakeGitHub(t, map[string]string{
		"/search/issues":   `{"total_count":1,"items":[{"number":1,"title":"t","state":"open","user":{"login":"ann"}}]}`,
		"/repos/o/r/pulls": `[{"number":2,"title":"t","state":"open","user":{"login":"ann"},"head":{"ref":"f"},"base":{"ref":"main"}}]`,
		"/repos/o/r/actions/runs": `{"total_count":1,"workflow_runs":[{"id":3,"name":"ci","status":"completed",` +
			`"conclusion":"success"}]}`,
		"/repos/o/r/releases": `[{"tag_name":"v1"}]`,
	})
	for _, id := range []string{"github.issue.list", "github.pr.list", "github.run.list", "github.release.list"} {
		v, err := run(t, id, map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r"})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		tbl := v.(view.Table)
		at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return strings.EqualFold(c.Name, "repo") })
		if at < 0 || len(tbl.Rows) == 0 {
			t.Errorf("%s: no column named for the repo input, or no rows: %v", id, tbl.Columns)
			continue
		}
		if tbl.Columns[at].Priority == 0 {
			t.Errorf("%s: the repository column is never given up for width", id)
		}
		for _, row := range tbl.Rows {
			if row[at] != "o/r" {
				t.Errorf("%s: a row names repository %q, want o/r", id, row[at])
			}
		}
	}
}

// A line is graded by the word it begins with unless it declares one. A title, a
// name, a label, a branch and a check are other people's to word, and "Failed
// logins are not counted" is an issue and not a failure.
func TestNobodysWordingColoursAPage(t *testing.T) {
	srv := fakeGitHub(t, map[string]string{
		"/repos/o/r/issues/1": `{"number":1,"title":"failing","state":"open","user":{"login":"failing"},"labels":[{"name":"failing"}],` +
			`"assignees":[{"login":"failing"}],"milestone":{"title":"failing"},"comments":0}`,
		"/repos/o/r/pulls/2": `{"number":2,"title":"failing","state":"open","mergeable":true,"mergeable_state":"clean",` +
			`"user":{"login":"failing"},"head":{"ref":"failing","sha":"abc"},"base":{"ref":"main"}}`,
		"/repos/o/r/pulls/2/reviews":        `[]`,
		"/repos/o/r/commits/abc/check-runs": `{"check_runs":[{"name":"failing","status":"completed","conclusion":"failure"}]}`,
		"/repos/o/r/releases/latest":        `{"tag_name":"failing","name":"failing","author":{"login":"failing"}}`,
	})
	morning := newMorningGitHub(t)
	morning.routes["/repos/o/r"] = `{"full_name":"failing/r","default_branch":"failing","visibility":"public"}`
	for _, tc := range []struct {
		id, url string
		extra   map[string]any
		want    []string
	}{
		{"github.issue.show", srv.URL, map[string]any{"number": 1}, []string{"title", "author", "assignees", "labels", "milestone"}},
		{"github.pr.show", srv.URL, map[string]any{"number": 2}, []string{"title", "author", "branches", "failed"}},
		{"github.release.show", srv.URL, nil, []string{"tag", "title", "author"}},
		{"github.overview", morning.serve().URL, map[string]any{"detail": true}, []string{"repository", "default branch"}},
	} {
		inputs := map[string]any{"url": tc.url, "token": fakeToken, "repo": "o/r"}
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

// "1 success, 1 failure" begins with a number, and "no — conflicts with main"
// with nothing rta grades: both were drawn like a pull request with nothing
// wrong. The names of the checks that failed are not graded a second time.
func TestAPullRequestsPageGradesItsChecksAndItsConflict(t *testing.T) {
	for name, tc := range map[string]struct {
		mergeable     string
		checks        string
		merge, graded view.Grade
	}{
		"all passed":  {"true", `{"name":"a","status":"completed","conclusion":"success"}`, "", view.GradeOK},
		"one failed":  {"true", `{"name":"a","status":"completed","conclusion":"success"},{"name":"b","status":"completed","conclusion":"timed_out"}`, "", view.GradeFail},
		"one running": {"true", `{"name":"a","status":"completed","conclusion":"success"},{"name":"b","status":"in_progress"}`, "", ""},
		"one skipped": {"true", `{"name":"a","status":"completed","conclusion":"skipped"},{"name":"b","status":"completed","conclusion":"success"}`, "", view.GradeOK},
		"none":        {"true", ``, "", ""},
		"a conflict":  {"false", `{"name":"a","status":"completed","conclusion":"success"}`, view.GradeWarn, view.GradeOK},
	} {
		srv := fakeGitHub(t, map[string]string{
			"/repos/o/r/pulls/7": `{"number":7,"title":"t","state":"open","mergeable":` + tc.mergeable + `,"user":{"login":"ann"},` +
				`"head":{"ref":"feat","sha":"abc"},"base":{"ref":"main"}}`,
			"/repos/o/r/pulls/7/reviews":        `[]`,
			"/repos/o/r/commits/abc/check-runs": `{"check_runs":[` + tc.checks + `]}`,
		})
		v, err := run(t, "github.pr.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
		if err != nil {
			t.Fatal(err)
		}
		if got := lineOf(t, v.(view.KeyValue), "checks").Status; got != tc.graded {
			t.Errorf("%s: checks is graded %q, want %q", name, got, tc.graded)
		}
		if got := lineOf(t, v.(view.KeyValue), "mergeable").Status; got != tc.merge {
			t.Errorf("%s: mergeable is graded %q, want %q", name, got, tc.merge)
		}
	}
}

// What is done has nothing left to merge: its page read "mergeable —" and
// nothing of who merged it or when.
func TestAPullRequestsPageSaysHowItEnded(t *testing.T) {
	for name, tc := range map[string]struct {
		facts string
		want  map[string]string
	}{
		"open": {`"state":"open","mergeable":true`, map[string]string{"mergeable": "yes"}},
		"merged": {`"state":"closed","merged":true,"merged_at":"2026-12-02T12:00:00+02:00",` +
			`"closed_at":"2026-12-02T10:00:00Z","merged_by":{"login":"bea"}`,
			map[string]string{"merged": "2026-12-02T10:00:00Z by bea"}},
		"merged by nobody GitHub names": {`"state":"closed","merged_at":"2026-12-02T10:00:00Z","merged_by":null`,
			map[string]string{"merged": "2026-12-02T10:00:00Z"}},
		"merged by a user with no login": {`"state":"closed","merged_at":"2026-12-02T10:00:00Z","merged_by":{}`,
			map[string]string{"merged": "2026-12-02T10:00:00Z"}},
		"closed without a merge": {`"state":"closed","merged":false,"merged_at":null,"closed_at":"2026-12-03T10:00:00Z"`,
			map[string]string{"closed": "2026-12-03T10:00:00Z"}},
		"merged, with no time said": {`"state":"closed","merged":true,"closed_at":"2026-12-03T10:00:00Z"`,
			map[string]string{}},
	} {
		srv := fakeGitHub(t, map[string]string{
			"/repos/o/r/pulls/7":         `{"number":7,"title":"t",` + tc.facts + `}`,
			"/repos/o/r/pulls/7/reviews": `[]`,
		})
		v, err := run(t, "github.pr.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, p := range v.(view.KeyValue).Pairs {
			if p.Key == "mergeable" || p.Key == "merged" || p.Key == "closed" {
				got[p.Key] = p.Value
			}
		}
		if !maps.Equal(got, tc.want) {
			t.Errorf("%s: the page says %v, want %v", name, got, tc.want)
		}
		// A login is GitHub's to hand out, and one can be a word rta grades.
		if _, ok := tc.want["merged"]; ok && lineOf(t, v.(view.KeyValue), "merged").Status != view.GradePlain {
			t.Errorf("%s: the line naming who merged it is graded by its words", name)
		}
	}
}

// The checks of a private repository are refused to every fine-grained token,
// and no setting of it changes that: said, and not a warning on every page.
func TestChecksRefusedToTheTokenAreNotAWarning(t *testing.T) {
	for status, want := range map[int]view.Grade{http.StatusForbidden: view.GradePlain, http.StatusBadGateway: ""} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/check-runs"):
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
			case strings.HasSuffix(r.URL.Path, "/reviews"):
				_, _ = w.Write([]byte(`[]`))
			default:
				_, _ = w.Write([]byte(`{"number":7,"title":"t","state":"open","mergeable":true,"head":{"ref":"f","sha":"abc"},"base":{"ref":"main"}}`))
			}
		}))
		t.Cleanup(srv.Close)
		v, err := run(t, "github.pr.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
		if err != nil {
			t.Fatal(err)
		}
		if got := lineOf(t, v.(view.KeyValue), "checks"); !strings.HasPrefix(got.Value, "could not be read") || got.Status != want {
			t.Errorf("%d: checks = %+v, want it declared %q", status, got, want)
		}
	}
}

// A run's page is opened to find what failed, and the log says why: L on a job
// reads it, with the job's own id and the repository it is in. log.get names its
// repository in a grant and so takes it from no checkout: a row without that
// column would be refused for want of what the page already knew.
func TestAJobsRowOpensItsLog(t *testing.T) {
	at := slices.IndexFunc(Plugin().Capabilities, func(c plugin.Capability) bool { return c.ID == "github.run.show" })
	want := []plugin.Action{
		{Key: "L", Label: "log", Target: "github.log.get", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"id": "Job ID"}},
		// About the run, whatever job the cursor is on: GitHub runs again the jobs of
		// a run that failed, and not the one a row is about.
		{Key: "R", Label: "retry run", Target: "github.run.retry", Source: plugin.ActionSelf, Confirm: true},
		{Key: "X", Label: "cancel run", Target: "github.run.cancel", Source: plugin.ActionSelf, Confirm: true}}
	if got := Plugin().Capabilities[at].Actions; !reflect.DeepEqual(got, want) {
		t.Errorf("actions = %+v, want %+v", got, want)
	}
	// The shape of the answer documented under "List jobs for a workflow run"
	// (docs.github.com/en/rest/actions/workflow-jobs).
	srv := fakeGitHub(t, map[string]string{"/repos/o/r/actions/runs/3/jobs": `{"total_count":1,"jobs":[{"id":21,"name":"test",` +
		`"status":"completed","conclusion":"failure","started_at":"2026-12-18T08:00:00Z","completed_at":"2026-12-18T08:05:00Z",` +
		`"steps":[{"name":"Set up job","conclusion":"success"},{"name":"go test","conclusion":"failure"}]}]}`})
	v, err := run(t, "github.run.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "id": 3})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	for column, want := range map[string]string{"Job ID": "21", "Repo": "o/r", "Failed step": "go test"} {
		if got := cells(t, tbl, column); !slices.Equal(got, []string{want}) {
			t.Errorf("%s = %v, want %s", column, got, want)
		}
	}
}

// A row says how long ago, which is what a list is gone through for, and carries when
// beside it: a sort and -o json go by the time and not by the words.
func TestAListingSaysHowLongAgoAndKeepsWhen(t *testing.T) {
	at := time.Now().Add(-49 * time.Hour).UTC().Truncate(time.Second)
	srv := fakeGitHub(t, map[string]string{"/repos/o/r/actions/runs": `{"total_count":1,"workflow_runs":[{"id":1,"name":"ci","status":"completed","conclusion":"success","created_at":"` + at.Format(time.RFC3339) + `"}]}`})
	v, err := run(t, "github.run.list", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r"})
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
	for state, want := range map[string]string{"open": "ok", "merged": "info", "closed": "info"} {
		if got := stateCell(state); got.Value != want {
			t.Errorf("%s is graded %q, want %q", state, got.Value, want)
		}
	}
}

// A colour is where to look. A run of twenty jobs where one failed and stopped the rest
// was twenty rows of red and amber with the one to open somewhere among them.
func TestAJobIsColouredByWhetherItNeedsAnybody(t *testing.T) {
	for want, conclusions := range map[string][]string{
		"ok":   {"success"},
		"fail": {"failure", "timed_out", "startup_failure"},
		"info": {"cancelled", "skipped", "neutral"},
		"warn": {"action_required", "stale"},
	} {
		for _, conclusion := range conclusions {
			if got := runCell(runRep{Status: "completed", Conclusion: conclusion}); got.Value != want {
				t.Errorf("%s is graded %q, want %q", conclusion, got.Value, want)
			}
		}
	}
	for _, status := range []string{"queued", "in_progress", "waiting", "requested", "pending"} {
		if got := runCell(runRep{Status: status}); got.Value != "running" || got.Text != strings.ReplaceAll(status, "_", " ") {
			t.Errorf("a run that is %s is %q, graded %q", status, got.Text, got.Value)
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

// GitHub answers 410 for an issue that was deleted and for every issue of a
// repository whose issues are turned off: neither is a connection problem,
// which is what the answer read as.
func TestAGoneIssueSaysWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusGone)
		_, _ = w.Write([]byte(`{"message":"Issues are disabled for this repo"}`))
	}))
	t.Cleanup(srv.Close)
	_, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "github.gone" || !strings.Contains(verr.Message, "Issues are disabled") ||
		!strings.Contains(verr.Hint, "turned off") {
		t.Errorf("err = %v, want github.gone with GitHub's words and a hint saying why", err)
	}
}

// The latest five can span two pages, and the second read failing — the
// budget spent between the two — keeps what the first one read.
func TestAThreadReadInPartKeepsWhatItRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/issues/7":
			_, _ = w.Write([]byte(`{"number":7,"title":"t","state":"open","user":{"login":"ann"},"comments":6,"body":"b"}`))
		case r.URL.Query().Get("page") == "2":
			_, _ = w.Write([]byte(`[{"user":{"login":"u6"},"body":"six","created_at":"2026-12-06T10:00:00Z"}]`))
		default:
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
		}
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	comments := v.(view.Sections).Items[2].View.(view.Table)
	if len(comments.Rows) != 1 || comments.Rows[0][0] != "u6" || len(comments.Warnings) != 1 ||
		comments.Warnings[0].Code != "github.rate.limited" {
		t.Errorf("comments = %v, warnings %v; want u6's, and the refusal of the page before it", comments.Rows, comments.Warnings)
	}
}

// A count can promise comments the thread does not hand back, and the page
// says so rather than that there are none.
func TestACountAheadOfItsThreadSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/r/issues/7" {
			_, _ = w.Write([]byte(`{"number":7,"title":"t","state":"open","user":{"login":"ann"},"comments":7,"body":"b"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Sections).Items[2].View.(view.Table).Empty; !strings.Contains(got, "7 comments") {
		t.Errorf("comments empty = %q, want it to say the 7 the issue counts did not come back", got)
	}
}

// A title is cut by the drawing, at the width there is, and by nothing before it: a listing
// that cut its own did so in json, in csv and for an agent too, and each of those has no width.
func TestAListHandsItsTextOverWhole(t *testing.T) {
	title := strings.TrimSpace(strings.Repeat("every word of a long title ", 9))
	labelled := `[{"name":"area/importer"},{"name":"priority/critical-urgent"},{"name":"needs-changelog"},{"name":"good first issue"}]`
	const names = "area/importer, priority/critical-urgent, needs-changelog, good first issue"
	srv := fakeGitHub(t, map[string]string{
		"/search/issues":      `{"total_count":1,"items":[{"number":1,"title":"` + title + `","state":"open","labels":` + labelled + `}]}`,
		"/repos/o/r/pulls":    `[{"number":2,"title":"` + title + `","state":"open"}]`,
		"/repos/o/r/releases": `[{"tag_name":"v1","name":"` + title + `"}]`,
	})
	for id, want := range map[string]map[string]string{
		"github.issue.list":   {"Title": title, "Labels": names},
		"github.pr.list":      {"Title": title},
		"github.release.list": {"Title": title},
	} {
		v, err := run(t, id, map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r"})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		for column, text := range want {
			if got := cells(t, v.(view.Table), column); len(got) != 1 || got[0] != text {
				t.Errorf("%s: %s = %q", id, column, got)
			}
		}
	}

	g := newMorningGitHub(t)
	for q, body := range g.searches {
		g.searches[q] = strings.NewReplacer("fix the probe", title, "retry the upload", title, "a flaky test", title, "the database is down", title, "a typo", title).Replace(body)
	}
	g.graphql = strings.ReplaceAll(g.graphql, "retry the upload", title)
	page := g.page(nil)
	for _, id := range []string{"yours", "review", "assigned", "incidents", "pulls", "issues"} {
		if got := cells(t, listOf(t, page, id), "Title"); !slices.Contains(got, title) {
			t.Errorf("%s holds the titles %q", id, got)
		}
	}
}
