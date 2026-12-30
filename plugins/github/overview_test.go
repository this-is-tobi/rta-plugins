package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The searches the overview makes of a GitHub holding o/r, word for word: a
// list is what its query asks, so a test names the query it means.
const (
	reviewQ    = "is:pr is:open review-requested:@me archived:false"
	assignedQ  = "is:issue is:open assignee:@me archived:false"
	incidentsQ = `repo:o/r is:issue is:open label:"incident"`
	issuesQ    = `repo:o/r is:issue is:open -label:"incident"`
	openPRsQ   = "repo:o/r is:pr is:open"
)

// morningGitHub is a GitHub holding o/r, whose default branch is main, on a
// morning with one red workflow, one open incident, two pull requests waiting
// on ann's review, one issue assigned to her and three pull requests open in
// o/r, two of them hers. A search is answered by its
// q, and one nobody prepared fails the test, so every search a page makes is
// one a test states; a refused search answers 403, as GitHub answers a
// fine-grained token without access to what it reads.
type morningGitHub struct {
	t        *testing.T
	token    string
	routes   map[string]string
	searches map[string]string
	refused  map[string]bool
	// graphql is all GitHub has to say of ann's own pull requests, as one answer to
	// everything the page asks of them, under graphqlStatus, and graphqlRemains what is
	// left of its budget. Each query is answered with its share of it (answerTo), and
	// the ones about how they stand with standing instead, where a test gives it.
	graphql        string
	graphqlStatus  int
	graphqlRemains string
	standing       string
	// arrive is called as each request does, before anything answers it.
	arrive func()

	mu    sync.Mutex
	asked []url.Values
	runs  url.Values
	paths []string
	query map[string]any
}

func newMorningGitHub(t *testing.T) *morningGitHub {
	t.Helper()
	return &morningGitHub{
		t:     t,
		token: fakeToken,
		routes: map[string]string{
			"/user":       `{"login":"ann"}`,
			"/rate_limit": `{"resources":{"core":{"limit":5000,"remaining":4990,"reset":1800000000}}}`,
			"/repos/o/r": `{"full_name":"o/r","visibility":"public","default_branch":"main",` +
				`"open_issues_count":5,"pushed_at":"2026-12-18T07:00:00Z"}`,
			"/repos/o/r/actions/runs": runsBody(
				ghRun(31, 1, "ci", "failure", "2026-12-18T08:00:00Z"),
				ghRun(30, 1, "ci", "success", "2026-12-17T08:00:00Z"),
				ghRun(21, 2, "lint", "success", "2026-12-18T08:00:00Z"),
				ghRun(20, 2, "lint", "failure", "2026-12-17T08:00:00Z")),
		},
		searches: map[string]string{
			reviewQ:    searchBody(2, ghIssue(7, "o/r", "fix the probe"), drafted(ghIssue(12, "x/y", "bump the chart"))),
			assignedQ:  searchBody(1, ghIssue(3, "x/y", "a flaky test")),
			incidentsQ: searchBody(1, ghIssue(9, "o/r", "the database is down")),
			issuesQ:    searchBody(6, ghIssue(4, "o/r", "a typo"), ghIssue(5, "o/r", "a slow start")),
			openPRsQ: searchBody(3, by("ann", ghIssue(41, "o/r", "retry the upload")),
				drafted(ghIssue(7, "o/r", "fix\nthe  probe")), by("ann", ghIssue(44, "o/r", "a newer linter"))),
		},
		refused:       map[string]bool{},
		graphqlStatus: http.StatusOK,
		graphql: pullsBody(3,
			ghPull(41, "o/r", "retry the upload", "FAILURE", "APPROVED", "MERGEABLE", "UNSTABLE"),
			ghPull(13, "x/y", "a dark theme", "PENDING", "REVIEW_REQUIRED", "MERGEABLE", "BLOCKED"),
			ghPull(44, "o/r", "a newer linter", "SUCCESS", "APPROVED", "MERGEABLE", "CLEAN")),
	}
}

func (g *morningGitHub) serve() *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := ""
		if g.token != "" {
			want = "Bearer " + g.token
		}
		if got := r.Header.Get("Authorization"); got != want {
			g.t.Errorf("%s arrived with Authorization %q, want %q", r.URL.Path, got, want)
		}
		if g.arrive != nil {
			g.arrive()
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		g.paths = append(g.paths, r.URL.Path)
		switch r.URL.Path {
		case "/graphql":
			var sent struct {
				Variables map[string]any `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil || r.Method != http.MethodPost {
				g.t.Errorf("%s /graphql with a body that is no query: %v", r.Method, err)
			}
			ids, stands := sent.Variables["ids"].([]any)
			if !stands {
				g.query = sent.Variables
			}
			if g.graphqlRemains != "" {
				w.Header().Set("X-RateLimit-Remaining", g.graphqlRemains)
				w.Header().Set("X-RateLimit-Resource", "graphql")
			}
			w.WriteHeader(g.graphqlStatus)
			body := answerTo(g.t, g.graphql, ids)
			if stands && g.standing != "" {
				body = g.standing
			}
			_, _ = w.Write([]byte(body))
			return
		case "/search/issues":
			q := r.URL.Query().Get("q")
			g.asked = append(g.asked, r.URL.Query())
			if g.refused[q] {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
				return
			}
			body, ok := g.searches[q]
			if !ok {
				g.t.Errorf("a search nobody prepared: %q", q)
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
				return
			}
			_, _ = w.Write([]byte(body))
			return
		case "/repos/o/r/actions/runs":
			g.runs = r.URL.Query()
		}
		body, ok := g.routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	g.t.Cleanup(srv.Close)
	return srv
}

// page runs the overview of o/r with ann's token and its detail, the inputs
// given laid over those; a test leaves the repository or the token out by giving
// "". The tile has its own (tile_test.go).
func (g *morningGitHub) page(inputs map[string]any) view.Sections {
	g.t.Helper()
	in := map[string]any{"url": g.serve().URL, "token": g.token, "repo": "o/r", "detail": true}
	maps.Copy(in, inputs)
	v, err := run(g.t, "github.overview", in)
	if err != nil {
		g.t.Fatal(err)
	}
	page, ok := v.(view.Sections)
	if !ok {
		g.t.Fatalf("the overview answered a %T, want a page of sections", v)
	}
	return page
}

// searched is each search's q, sorted: the page asks them at the same time.
func (g *morningGitHub) searched() []string {
	qs := []string{}
	for _, q := range g.queries() {
		qs = append(qs, q.Get("q"))
	}
	return sorted(qs...)
}

func sorted(s ...string) []string { return slices.Sorted(slices.Values(s)) }

// queries is each search's whole query, and runs the runs request's, read
// under the lock the handler wrote them under.
func (g *morningGitHub) queries() []url.Values {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.asked)
}

// read is the path of every request made, as they arrived.
func (g *morningGitHub) read() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.paths)
}

func (g *morningGitHub) runsAsked() url.Values {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runs
}

// ghRun is one run of a branch, cut down from the answer documented under "List
// workflow runs for a repository" (docs.github.com/en/rest/actions/workflow-runs):
// the commit it ran is beside it, and head_commit may be null.
func ghRun(id, workflow int, name, conclusion, created string) map[string]any {
	return map[string]any{"id": id, "workflow_id": workflow, "name": name, "head_branch": "main", "event": "push",
		"status": "completed", "conclusion": conclusion, "created_at": created,
		"head_sha": fmt.Sprintf("%07dcafe", id), "head_repository": map[string]any{"full_name": "o/r"},
		"head_commit": map[string]any{"id": fmt.Sprintf("%07dcafe", id), "message": fmt.Sprintf("change %d\n\nat length", id),
			"author": map[string]any{"name": "Ada", "email": "ada@example.com"}}}
}

func ghIssue(number int, repo, title string) map[string]any {
	return map[string]any{"number": number, "title": title, "state": "open", "user": map[string]any{"login": "bob"},
		"labels": []any{map[string]any{"name": "bug"}}, "comments": 4, "draft": false,
		"repository_url": "https://api.github.com/repos/" + repo,
		"created_at":     "2026-12-16T09:00:00Z", "updated_at": "2026-12-18T09:00:00Z"}
}

func drafted(issue map[string]any) map[string]any {
	issue["draft"] = true
	return issue
}

func by(login string, issue map[string]any) map[string]any {
	issue["user"] = map[string]any{"login": login}
	return issue
}

func runsBody(runs ...map[string]any) string {
	return mustJSON(map[string]any{"total_count": len(runs), "workflow_runs": runs})
}

func searchBody(total int, items ...map[string]any) string {
	if items == nil {
		items = []map[string]any{}
	}
	return mustJSON(map[string]any{"total_count": total, "incomplete_results": false, "items": items})
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func sectionIDs(p view.Sections) []string {
	ids := make([]string, 0, len(p.Items))
	for _, s := range p.Items {
		ids = append(ids, s.Key())
	}
	return ids
}

func sectionOf(t *testing.T, p view.Sections, id string) view.Section {
	t.Helper()
	at := slices.IndexFunc(p.Items, func(s view.Section) bool { return s.Key() == id })
	if at < 0 {
		t.Fatalf("no section %q on the page: %v", id, sectionIDs(p))
	}
	return p.Items[at]
}

func listOf(t *testing.T, p view.Sections, id string) view.Table {
	t.Helper()
	tbl, ok := sectionOf(t, p, id).View.(view.Table)
	if !ok {
		t.Fatalf("section %q holds a %T, want a list", id, sectionOf(t, p, id).View)
	}
	return tbl
}

// cells is one column of a list, by its name.
func cells(t *testing.T, tbl view.Table, name string) []string {
	t.Helper()
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == name })
	if at < 0 {
		t.Fatalf("no column %q among %v", name, tbl.Columns)
	}
	out := make([]string, 0, len(tbl.Rows))
	for _, row := range tbl.Rows {
		out = append(out, row[at])
	}
	return out
}

// moments is one column of times by the moment each cell stands for: its text
// says how far that is, which is true for a minute.
func moments(t *testing.T, tbl view.Table, name string) []string {
	t.Helper()
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == name })
	if at < 0 {
		t.Fatalf("no column %q among %v", name, tbl.Columns)
	}
	out := make([]string, 0, len(tbl.Rows))
	for i := range tbl.Rows {
		out = append(out, tbl.Value(i, at))
	}
	return out
}

func factsOf(t *testing.T, p view.Sections, id string) map[string]string {
	t.Helper()
	kv, ok := sectionOf(t, p, id).View.(view.KeyValue)
	if !ok {
		t.Fatalf("section %q holds a %T, want facts", id, sectionOf(t, p, id).View)
	}
	got := map[string]string{}
	for _, pair := range kv.Pairs {
		got[pair.Key] = pair.Value
	}
	return got
}

func statusOf(t *testing.T, p view.Sections) string {
	t.Helper()
	return factsOf(t, p, "summary")["status"]
}

func TestTheOverviewIsTheMorningPage(t *testing.T) {
	page := newMorningGitHub(t).page(nil)
	if got, want := sectionIDs(page), []string{"summary", "branch", "review", "yours", "incidents", "assigned", "pulls", "issues", "repository"}; !slices.Equal(got, want) {
		t.Fatalf("sections = %v, want %v", got, want)
	}
	titles := map[string]string{"summary": "Summary", "review": "Waiting on your review", "yours": "Your pull requests",
		"assigned": "Assigned to you", "branch": "Failing on main", "incidents": "Open incidents", "pulls": "Open pull requests",
		"issues": "Recent issues", "repository": "Repository"}
	for _, s := range page.Items {
		if s.Title != titles[s.ID] {
			t.Errorf("section %s is titled %q, want %q", s.ID, s.Title, titles[s.ID])
		}
	}
	// The page opens with the tile, which a person came from, and the account.
	summary := sectionOf(t, page, "summary").View.(view.KeyValue)
	var keys []string
	for _, p := range summary.Pairs {
		keys = append(keys, p.Key)
	}
	if want := []string{"status", "main", "reviews", "my PRs", "incidents", "assigned", "open", "account"}; !slices.Equal(keys, want) {
		t.Errorf("summary = %v, want %v", keys, want)
	}
	if status := statusOf(t, page); status != "fail — main is red" {
		t.Errorf("status = %q", status)
	}
	if summary.Pairs[len(summary.Pairs)-1].Value != "ann" || summary.Numbers["reviews"] != 2 {
		t.Errorf("account = %q, numbers = %v", summary.Pairs[len(summary.Pairs)-1].Value, summary.Numbers)
	}
	if facts := factsOf(t, page, "repository"); facts["open"] != "3 pull requests, 2 issues" || facts["default branch"] != "main" {
		t.Errorf("repository = %v", facts)
	}
	if len(page.Warnings) != 0 {
		t.Errorf("warnings = %v, want none on a page that read everything", page.Warnings)
	}
}

// Each list shows what it was asked: the red workflow and nothing that went
// green, the incident, the five latest issues, a draft said, and every pull
// request open in the repository, ann's own among them.
func TestEachListHoldsWhatItsSearchFound(t *testing.T) {
	page := newMorningGitHub(t).page(nil)
	for _, tc := range []struct {
		section, column string
		want            []string
	}{
		{"review", "#", []string{"7", "12"}},
		{"review", "Draft", []string{"no", "yes"}},
		{"review", "Author", []string{"bob", "bob"}},
		{"assigned", "#", []string{"3"}},
		{"assigned", "Labels", []string{"bug"}},
		{"branch", "Workflow", []string{"ci"}},
		{"branch", "ID", []string{"31"}},
		{"incidents", "#", []string{"9"}},
		{"incidents", "Comments", []string{"4"}},
		{"pulls", "#", []string{"41", "7", "44"}},
		{"pulls", "Title", []string{"retry the upload", "fix the probe", "a newer linter"}},
		{"pulls", "Author", []string{"ann", "bob", "ann"}},
		{"pulls", "Draft", []string{"no", "yes", "no"}},
		{"yours", "#", []string{"41", "44", "13"}},
		{"issues", "Title", []string{"a typo", "a slow start"}},
	} {
		if got := cells(t, listOf(t, page, tc.section), tc.column); !slices.Equal(got, tc.want) {
			t.Errorf("%s %s = %v, want %v", tc.section, tc.column, got, tc.want)
		}
	}
	// A top-N list is the whole of what it claims to be, and its total says
	// the rest is there: a warning would turn the tile amber over nothing a
	// person can act on.
	issues := listOf(t, page, "issues")
	if issues.Total != 6 || len(issues.Warnings) != 0 {
		t.Errorf("issues total = %d, warnings = %v: want 6 and none", issues.Total, issues.Warnings)
	}
}

// Five searches a refresh, one after another: the search budget is thirty a
// minute with a token, and a tile refreshes every five.
func TestThePageSpendsFiveSearches(t *testing.T) {
	g := newMorningGitHub(t)
	g.page(map[string]any{"limit": 7})
	if got := g.searched(); len(got) != 5 {
		t.Errorf("searched %d times: %q", len(got), got)
	}
	for _, q := range g.queries() {
		// The review that has waited longest is the first row, or a list cut at its
		// limit would leave out the one the tile gives the age of.
		want := map[string]string{reviewQ: "created asc", assignedQ: "updated desc", incidentsQ: "created desc",
			issuesQ: "updated desc", openPRsQ: "updated desc"}[q.Get("q")]
		if got := q.Get("sort") + " " + q.Get("order"); want != "" && got != want {
			t.Errorf("%q sorted by %q, want %q", q.Get("q"), got, want)
		}
		perPage := map[string]string{reviewQ: "7", assignedQ: "7", incidentsQ: "7", issuesQ: "5", openPRsQ: "7"}[q.Get("q")]
		if q.Get("per_page") != perPage {
			t.Errorf("%q asked for %s rows, want %s", q.Get("q"), q.Get("per_page"), perPage)
		}
	}
	if runs := g.runsAsked(); runs.Get("branch") != "main" || runs.Get("per_page") != "50" || runs.Get("exclude_pull_requests") != "true" {
		t.Errorf("runs asked with %v", runs)
	}
}

// Without a token a search allows ten a minute, and the page makes no search
// about somebody it cannot name.
func TestThePageWithoutATokenSpendsThreeSearches(t *testing.T) {
	g := newMorningGitHub(t)
	g.token = ""
	g.page(nil)
	if got := g.searched(); !slices.Equal(got, sorted(incidentsQ, openPRsQ, issuesQ)) {
		t.Errorf("searched %q", got)
	}
}

// Cut at the limit, the list says how many are open in all, and the lines count
// all of them and not the rows; GitHub's own count is of issues and pull
// requests together.
func TestTheOpenPullRequestsAreCountedPastTheLimit(t *testing.T) {
	g := newMorningGitHub(t)
	g.routes["/repos/o/r"] = `{"full_name":"o/r","default_branch":"main","open_issues_count":52}`
	g.searches[openPRsQ] = searchBody(40, ghIssue(41, "o/r", "retry the upload"), ghIssue(7, "o/r", "fix the probe"))
	page := g.page(map[string]any{"limit": 2})
	if pulls := listOf(t, page, "pulls"); len(pulls.Rows) != 2 || pulls.Total != 40 || len(pulls.Warnings) != 0 {
		t.Errorf("%d rows of %d, warnings = %v: want 2 of 40 and none", len(pulls.Rows), pulls.Total, pulls.Warnings)
	}
	for _, section := range []string{"summary", "repository"} {
		if open := factsOf(t, page, section)["open"]; open != "40 pull requests, 12 issues" {
			t.Errorf("%s: open = %q", section, open)
		}
	}
}

// The search is an index behind the repository's own count, so a pull request
// closed a moment ago is in one and not in the other.
func TestTheOpenIssuesAreNeverFewerThanNone(t *testing.T) {
	g := newMorningGitHub(t)
	g.routes["/repos/o/r"] = `{"full_name":"o/r","default_branch":"main","open_issues_count":2}`
	if open := factsOf(t, g.page(nil), "repository")["open"]; open != "3 pull requests, 0 issues" {
		t.Errorf("open = %q", open)
	}
}

// With nothing open the page says so under the list and among the facts, and
// has no line for it.
func TestARepositoryWithNothingOpenSaysSo(t *testing.T) {
	page := healthyMorning(t).page(nil)
	if pulls := listOf(t, page, "pulls"); len(pulls.Rows) != 0 || pulls.Empty != "no open pull requests" {
		t.Errorf("pulls = %+v", pulls)
	}
	if open := factsOf(t, page, "repository")["open"]; open != "0 pull requests, 0 issues" {
		t.Errorf("open = %q", open)
	}
	if line, said := factsOf(t, page, "summary")["open"]; said {
		t.Errorf("the summary says open: %q of a repository with nothing open", line)
	}
}

// Refused, the pull requests cost the page their list and the count, which is
// read from them, and nothing else.
func TestOpenPullRequestsThatCouldNotBeReadCostTheListAndTheCount(t *testing.T) {
	g := newMorningGitHub(t)
	g.refused[openPRsQ] = true
	page := g.page(nil)
	pulls := listOf(t, page, "pulls")
	if len(pulls.Rows) != 0 || len(pulls.Warnings) != 1 || pulls.Warnings[0].Code != "github.denied" || pulls.Warnings[0].Hint == "" {
		t.Errorf("pulls = %+v: want no rows and the refusal with what to change", pulls)
	}
	for _, section := range []string{"summary", "repository"} {
		if open := factsOf(t, page, section)["open"]; !strings.HasPrefix(open, "could not be read — the token may not read this") {
			t.Errorf("%s: open = %q, want the refusal", section, open)
		}
	}
	numbers := sectionOf(t, page, "summary").View.(view.KeyValue).Numbers
	for _, name := range []string{"open_pulls", "open_issues"} {
		if n, counted := numbers[name]; counted {
			t.Errorf("%s = %v of a list that could not be read", name, n)
		}
	}
	if got := cells(t, listOf(t, page, "issues"), "#"); len(got) != 2 {
		t.Errorf("issues = %v, want the recent issues all the same", got)
	}
}

// enter on a row opens its page, in the repository the row is in: the lists
// about you cross repositories, and nothing but the row says which one.
func TestEveryListOnThePageOpensItsRow(t *testing.T) {
	show := func(target, section string, seed map[string]string) plugin.Action {
		return plugin.Action{Key: "enter", Label: "show", Target: target, Source: plugin.ActionRow, Bare: true,
			Seed: seed, Section: section}
	}
	number := map[string]string{"number": "#"}
	want := []plugin.Action{
		show("github.run.show", "branch", nil),
		// No key to cancel one: a row of this list is a run that ended.
		{Key: "R", Label: "retry run", Target: "github.run.retry", Source: plugin.ActionRow, Section: "branch", Confirm: true},
		show("github.pr.show", "review", number),
		show("github.pr.show", "yours", number),
		show("github.issue.show", "incidents", number),
		show("github.issue.show", "assigned", number),
		show("github.pr.show", "pulls", number),
		show("github.issue.show", "issues", number),
	}
	c := overviewCapability()
	if !reflect.DeepEqual(c.Actions, want) {
		t.Fatalf("actions = %+v\nwant      %+v", c.Actions, want)
	}
	page := newMorningGitHub(t).page(nil)
	repos := map[string][]string{"review": {"o/r", "x/y"}, "yours": {"o/r", "o/r", "x/y"}, "assigned": {"x/y"},
		"branch": {"o/r"}, "incidents": {"o/r"}, "pulls": {"o/r", "o/r", "o/r"}, "issues": {"o/r", "o/r"}}
	for _, a := range c.Actions {
		tbl := listOf(t, page, a.Section)
		if got := cells(t, tbl, "Repo"); !slices.Equal(got, repos[a.Section]) {
			t.Errorf("%s: Repo = %v, want %v", a.Section, got, repos[a.Section])
		}
		// The key the target is opened by: the seed's column, or the one named
		// for the target's own key, which run.show's id is.
		key := "ID"
		if column, seeded := a.Seed["number"]; seeded {
			key = column
		}
		if len(cells(t, tbl, key)) == 0 {
			t.Errorf("%s: no %s to open a row by", a.Section, key)
		}
	}
}

func TestANewerGreenRunClearsTheWorkflow(t *testing.T) {
	g := newMorningGitHub(t)
	g.routes["/repos/o/r/actions/runs"] = runsBody(
		ghRun(32, 1, "ci", "success", "2026-12-18T09:00:00Z"),
		ghRun(31, 1, "ci", "failure", "2026-12-18T08:00:00Z"))
	page := g.page(nil)
	branch := listOf(t, page, "branch")
	if len(branch.Rows) != 0 || branch.Empty == "" {
		t.Errorf("branch = %v, empty %q: want no rows and a sentence saying main passed", branch.Rows, branch.Empty)
	}
	if status := statusOf(t, page); status != "warn — 1 open incident" {
		t.Errorf("status = %q: an incident, and main no longer red", status)
	}
}

// Only a finished run says whether the branch works. One still going, or one
// a newer push cancelled, says nothing yet: read as the newest, it hid a red
// branch for as long as the next run took, or for good on a busy branch
// whose runs cancel each other.
func TestARunWithoutAVerdictKeepsTheLastOne(t *testing.T) {
	for _, newest := range []map[string]any{
		{"status": "in_progress", "conclusion": nil},
		{"status": "completed", "conclusion": "cancelled"},
		{"status": "completed", "conclusion": "skipped"},
	} {
		g := newMorningGitHub(t)
		run := ghRun(32, 1, "ci", "", "2026-12-18T09:00:00Z")
		maps.Copy(run, newest)
		g.routes["/repos/o/r/actions/runs"] = runsBody(run, ghRun(31, 1, "ci", "failure", "2026-12-18T08:00:00Z"))
		if got := cells(t, listOf(t, g.page(nil), "branch"), "ID"); !slices.Equal(got, []string{"31"}) {
			t.Errorf("newest %v: branch IDs = %v, want the failed run 31", newest, got)
		}
	}
}

// A run about a pull request is not the branch: one merging main into a
// release branch runs with head_branch main, and so does a workflow_run that
// follows a fork's pull request from its own main; neither says what main
// itself does.
func TestARunAboutAPullRequestIsNotTheBranch(t *testing.T) {
	g := newMorningGitHub(t)
	fromAPullRequest := ghRun(33, 3, "e2e", "failure", "2026-12-18T10:00:00Z")
	fromAPullRequest["event"] = "pull_request"
	afterAFork := ghRun(34, 4, "report", "failure", "2026-12-18T10:00:00Z")
	afterAFork["event"] = "workflow_run"
	afterAFork["head_repository"] = map[string]any{"full_name": "fork/r"}
	g.routes["/repos/o/r/actions/runs"] = runsBody(fromAPullRequest, afterAFork,
		ghRun(32, 1, "ci", "success", "2026-12-18T09:00:00Z"))
	if branch := listOf(t, g.page(nil), "branch"); len(branch.Rows) != 0 {
		t.Errorf("branch = %v, want none of the pull request's runs", branch.Rows)
	}
}

// A workflow is red since the first of the failures its newest run ends, and the
// commit to look at is that run's: the ones after it failed on a branch that was
// broken already. A run with no verdict between two failures ends nothing.
func TestARedWorkflowSaysSinceWhenAndWhatBrokeIt(t *testing.T) {
	g := newMorningGitHub(t)
	cancelled := ghRun(33, 1, "ci", "cancelled", "2026-12-18T07:00:00Z")
	g.routes["/repos/o/r/actions/runs"] = runsBody(
		ghRun(34, 1, "ci", "failure", "2026-12-18T08:00:00Z"),
		cancelled,
		ghRun(32, 1, "ci", "timed_out", "2026-12-17T08:00:00Z"),
		ghRun(31, 1, "ci", "success", "2026-12-16T08:00:00Z"),
		ghRun(30, 1, "ci", "failure", "2026-12-15T08:00:00Z"))
	branch := listOf(t, g.page(nil), "branch")
	for column, want := range map[string]string{"ID": "34", "Commit": "0000032 change 32", "By": "Ada"} {
		if got := cells(t, branch, column); !slices.Equal(got, []string{want}) {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
	if got := moments(t, branch, "Red since"); !slices.Equal(got, []string{"2026-12-17T08:00:00Z"}) {
		t.Errorf("Red since = %q, want the run that broke it, 32", got)
	}
}

// Fifty runs may not reach back to the one that broke a branch. Then the time
// told is the oldest failure read, as a bound, and no commit and nobody is named:
// the oldest one read failed on a branch that may have been broken already. A
// branch whose every run was read has no older one, and its first failure is the
// first run it had.
func TestAStreakLongerThanTheRunsReadIsABound(t *testing.T) {
	two := []map[string]any{ghRun(34, 1, "ci", "failure", "2026-12-18T08:00:00Z"),
		ghRun(32, 1, "ci", "failure", "2026-12-17T08:00:00Z")}
	for _, tc := range []struct {
		total              int
		bound              bool
		wantCommit, wantBy string
	}{
		{total: 2, wantCommit: "0000032 change 32", wantBy: "Ada"},
		{total: 3, bound: true, wantCommit: "before the runs read"},
	} {
		g := newMorningGitHub(t)
		g.routes["/repos/o/r/actions/runs"] = mustJSON(map[string]any{"total_count": tc.total, "workflow_runs": two})
		branch := listOf(t, g.page(nil), "branch")
		if got := cells(t, branch, "Red since")[0]; strings.HasPrefix(got, "at least ") != tc.bound {
			t.Errorf("%d runs in all: Red since = %q, at least said: want %v", tc.total, got, tc.bound)
		}
		if got := moments(t, branch, "Red since"); !slices.Equal(got, []string{"2026-12-17T08:00:00Z"}) {
			t.Errorf("%d runs in all: Red since = %q", tc.total, got)
		}
		if commit, by := cells(t, branch, "Commit")[0], cells(t, branch, "By")[0]; commit != tc.wantCommit || by != tc.wantBy {
			t.Errorf("%d runs in all: Commit = %q by %q, want %q by %q", tc.total, commit, by, tc.wantCommit, tc.wantBy)
		}
	}
}

// The workflow that broke last is what somebody can still do something about in
// the change they have in mind; one red for a month comes after it.
func TestTheWorkflowThatBrokeLastComesFirst(t *testing.T) {
	g := newMorningGitHub(t)
	g.routes["/repos/o/r/actions/runs"] = runsBody(
		ghRun(40, 1, "a nightly", "failure", "2026-12-18T09:00:00Z"),
		ghRun(39, 2, "ci", "failure", "2026-12-18T08:00:00Z"),
		ghRun(38, 2, "ci", "success", "2026-12-18T07:00:00Z"),
		ghRun(10, 1, "a nightly", "failure", "2026-11-18T09:00:00Z"))
	if got := cells(t, listOf(t, g.page(nil), "branch"), "Workflow"); !slices.Equal(got, []string{"ci", "a nightly"}) {
		t.Errorf("workflows = %v, want the one that broke last first", got)
	}
}

// GitHub answers head_commit: null for a run whose commit is gone, and the sha
// is still the run's.
func TestARunWithoutItsCommitStillNamesTheSHA(t *testing.T) {
	g := newMorningGitHub(t)
	run := ghRun(34, 1, "ci", "failure", "2026-12-18T08:00:00Z")
	run["head_commit"] = nil
	g.routes["/repos/o/r/actions/runs"] = runsBody(run)
	branch := listOf(t, g.page(nil), "branch")
	if commit, by := cells(t, branch, "Commit"), cells(t, branch, "By"); commit[0] != "0000034" || by[0] != "" {
		t.Errorf("Commit = %q by %q, want the sha alone", commit, by)
	}
}

// A GitHub Enterprise Server's search answers its own address, with the API
// under /api/v3: the Repo column still reads owner/name, or enter opens the
// wrong repository. An owner may be named repos, which a reading after the
// last "/repos/" took for the path's own segment.
func TestTheRepoColumnReadsAnEnterpriseServersURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://ghe.example/api/v3/repos/acme/api.js": "acme/api.js",
		"https://api.github.com/repos/o/r":             "o/r",
		"https://api.github.com/repos/repos/x":         "repos/x",
		"https://api.github.com/repos/o/r/":            "o/r",
		"https://api.github.com/users/o":               "",
	} {
		if got := repoFromAPIURL(in); got != want {
			t.Errorf("repoFromAPIURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// One list refused while the rest answer: the page stands, the refused list
// keeps its place with the error and what to change, and the line says it
// could not be read, so the tile turns yellow for something a person can act
// on.
func TestAListThatCouldNotBeReadKeepsItsPlace(t *testing.T) {
	g := newMorningGitHub(t)
	g.refused[reviewQ] = true
	page := g.page(nil)
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "branch", "review", "yours", "incidents", "assigned", "pulls", "issues", "repository"}) {
		t.Fatalf("sections = %v", got)
	}
	review := listOf(t, page, "review")
	if len(review.Rows) != 0 || len(review.Warnings) != 1 || review.Warnings[0].Advisory || review.Warnings[0].Code != "github.denied" {
		t.Fatalf("review = %+v: want no rows and the refusal, not advisory", review)
	}
	if review.Warnings[0].Hint == "" {
		t.Errorf("the refusal says nothing of what to change")
	}
	if len(cells(t, listOf(t, page, "assigned"), "#")) != 1 {
		t.Errorf("the other lists are read")
	}
	if line := factsOf(t, page, "summary")["reviews"]; !strings.HasPrefix(line, "could not be read — ") {
		t.Errorf("reviews = %q: want the unread list said, and no count read from it", line)
	}
}

// Without a token, GitHub cannot say who you are: the lists about you are
// left out, and a note says a token shows them. Advisory, so the tile keeps
// its colour over a page missing nothing it could have read. The pull requests
// open in the repository are about nobody, and are all there.
func TestWithoutATokenTheListsAboutYouAreLeftOut(t *testing.T) {
	g := newMorningGitHub(t)
	g.token = ""
	page := g.page(map[string]any{"token": ""})
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "branch", "incidents", "pulls", "issues", "repository"}) {
		t.Errorf("sections = %v", got)
	}
	if got := cells(t, listOf(t, page, "pulls"), "#"); !slices.Equal(got, []string{"41", "7", "44"}) {
		t.Errorf("pulls = %v, want every open one", got)
	}
	if len(page.Warnings) != 1 || !page.Warnings[0].Advisory || page.Warnings[0].Hint == "" {
		t.Errorf("warnings = %+v, want one advisory note saying where a token goes", page.Warnings)
	}
	if got := g.searched(); slices.Contains(got, reviewQ) || slices.Contains(got, assignedQ) {
		t.Errorf("searched %q without a token", got)
	}
	if account := factsOf(t, page, "summary")["account"]; !strings.HasPrefix(account, "anonymous") {
		t.Errorf("account = %q", account)
	}
}

func TestWithoutARepositoryOnlyTheListsAboutYouAreShown(t *testing.T) {
	g := newMorningGitHub(t)
	page := g.page(map[string]any{"repo": ""})
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "review", "yours", "assigned"}) {
		t.Errorf("sections = %v", got)
	}
	if got := g.searched(); !slices.Equal(got, sorted(reviewQ, assignedQ)) {
		t.Errorf("searched %q", got)
	}
	if status := statusOf(t, page); status != "ok" {
		t.Errorf("status = %q", status)
	}
}

// With neither, the page was one line saying who was not asking, green on a dashboard
// that everybody who installed the plugin sees. There is nothing to ask GitHub about,
// so nothing is asked, and the tile says what fills it in.
func TestWithNeitherATokenNorARepositoryThereIsNothingToRead(t *testing.T) {
	for _, detail := range []bool{false, true} {
		g := newMorningGitHub(t)
		g.token = ""
		_, err := run(t, "github.overview", map[string]any{"url": g.serve().URL, "detail": detail})
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "github.overview.empty" {
			t.Fatalf("detail %v: err = %v, want github.overview.empty", detail, err)
		}
		if !strings.Contains(verr.Absent, "token") || !strings.Contains(verr.Absent, "repository") {
			t.Errorf("detail %v: a tile says %q, want what is not there", detail, verr.Absent)
		}
		if !strings.Contains(verr.Hint, "$RTA_GITHUB_TOKEN") || !strings.Contains(verr.Hint, "--repo owner/name") {
			t.Errorf("detail %v: hint = %q, want both ways to fill it in", detail, verr.Hint)
		}
		if asked := g.read(); len(asked) != 0 {
			t.Errorf("detail %v: asked %q of GitHub", detail, asked)
		}
	}
}

// The incidents of a tracker are read without a token and without a repository, so a
// tile that names one has something to show.
func TestATrackerAloneIsSomethingToRead(t *testing.T) {
	g := newMorningGitHub(t)
	g.token = ""
	tracker := map[string]any{"repo": "", "incident-repo": "o/r"}
	if got := lineOf(t, g.tile(tracker), "incidents"); !strings.Contains(got.Value, "1") {
		t.Errorf("incidents = %+v, want the one that is open", got)
	}
	tracker["url"], tracker["incident-label"] = g.serve().URL, " "
	var verr *view.Error
	if _, err := run(t, "github.overview", tracker); !errors.As(err, &verr) || verr.Code != "github.overview.empty" {
		t.Errorf("a tracker with no label to look for: err = %v, want github.overview.empty", err)
	}
}

// A repository the token cannot see, as the checkout's often is for a
// fine-grained token scoped to others: the lists about you still stand, and
// the page says what it could not read and why.
func TestARepositoryThatCouldNotBeReadLeavesTheListsAboutYou(t *testing.T) {
	g := newMorningGitHub(t)
	delete(g.routes, "/repos/o/r")
	page := g.page(nil)
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "review", "yours", "assigned"}) {
		t.Errorf("sections = %v", got)
	}
	if len(page.Warnings) != 1 || page.Warnings[0].Advisory || page.Warnings[0].Code != "github.notfound" {
		t.Errorf("warnings = %+v, want the repository's 404, not advisory", page.Warnings)
	}
	if got := g.searched(); !slices.Equal(got, sorted(reviewQ, assignedQ)) {
		t.Errorf("searched %q: nothing about a repository it could not read", got)
	}
	if status := statusOf(t, page); status != "warn — repository could not be read" {
		t.Errorf("status = %q", status)
	}
}

// Incidents filed in a tracker of their own are read from it, under the label
// they carry there, whether or not a repository is in view.
func TestIncidentsAreReadFromTheTrackerWhenOneIsNamed(t *testing.T) {
	tracker := `repo:o/incidents is:issue is:open label:"sev 1"`
	for _, repo := range []string{"o/r", ""} {
		g := newMorningGitHub(t)
		g.searches[tracker] = searchBody(1, ghIssue(2, "o/incidents", "the queue is stuck"))
		g.searches[`repo:o/r is:issue is:open -label:"sev 1"`] = searchBody(0)
		page := g.page(map[string]any{"repo": repo, "incident-repo": "o/incidents", "incident-label": `sev" 1`})
		if searched := g.searched(); !slices.Contains(searched, tracker) || slices.Contains(searched, incidentsQ) {
			t.Errorf("repo %q: searched %q, want the tracker's incidents and not the repository's", repo, searched)
		}
		if got := cells(t, listOf(t, page, "incidents"), "Repo"); !slices.Equal(got, []string{"o/incidents"}) {
			t.Errorf("repo %q: incidents in %v", repo, got)
		}
	}
}

// A label with nothing in it marks nothing as an incident: there is no list of
// them, and the recent issues leave nothing out.
func TestWithoutAnIncidentLabelThereIsNoIncidentList(t *testing.T) {
	g := newMorningGitHub(t)
	g.searches["repo:o/r is:issue is:open"] = searchBody(1, ghIssue(4, "o/r", "a typo"))
	page := g.page(map[string]any{"incident-label": ` " `})
	if got := sectionIDs(page); slices.Contains(got, "incidents") {
		t.Errorf("sections = %v, want no incidents", got)
	}
	if got := g.searched(); !slices.Contains(got, "repo:o/r is:issue is:open") || slices.Contains(got, issuesQ) {
		t.Errorf("searched %q, want the recent issues with nothing left out", got)
	}
}

// The tracker reaches the search's query, where a space or a colon starts a
// qualifier of its own, exactly as repo does.
func TestAnIncidentTrackerThatIsNotOwnerNameIsRefused(t *testing.T) {
	for _, tracker := range []string{"o/x user:evil", "just-a-name", "o/r/extra"} {
		_, err := run(t, "github.overview", map[string]any{"url": "http://127.0.0.1:1", "token": fakeToken,
			"incident-repo": tracker})
		if verr, ok := err.(*view.Error); !ok || verr.Code != "github.repo.invalid" || verr.Input != "incident-repo" {
			t.Errorf("incident-repo %q: err = %v, want github.repo.invalid on incident-repo", tracker, err)
		}
	}
}

// The search budget is a minute's, not the hour's the core budget is, and
// the page spends five of it a refresh: a person told the hour's was spent
// waits an hour for what comes back in a minute.
func TestASpentSearchBudgetIsTheMinutes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Resource", "search")
		w.Header().Set("X-RateLimit-Reset", "1800000000")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
	}))
	t.Cleanup(srv.Close)
	_, err := run(t, "github.issue.list", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r"})
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "github.rate.limited" || !strings.Contains(verr.Message, "this minute's search budget") {
		t.Errorf("err = %v, want github.rate.limited for the minute's searches", err)
	}
}
