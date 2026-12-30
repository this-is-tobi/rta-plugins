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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The listings the overview reads of a GitLab holding g/p, keyed by path and
// the parameters that pick each one (listingKey): a list is what its key asks,
// so a test names the listing it means. graphqlKey is the GraphQL API, which
// answers what is the token user's own; reviewKey is the REST listing the list falls back
// to on an instance whose GraphQL API cannot tell a finished review apart.
const (
	graphqlKey   = "/api/graphql"
	reviewKey    = "/merge_requests?scope=all&state=opened&reviewer_username=ann"
	assignedKey  = "/issues?scope=assigned_to_me&state=opened"
	incidentsKey = "/projects/g%2Fp/issues?state=opened&issue_type=incident"
	issuesKey    = "/projects/g%2Fp/issues?state=opened&issue_type=issue"
	openMRsKey   = "/projects/g%2Fp/merge_requests?state=opened"
	// openIssuesKey is every open issue whatever its type, read for the count.
	openIssuesKey = "/projects/g%2Fp/issues?state=opened"
	pipelinesKey  = "/projects/g%2Fp/pipelines?ref=main"
)

// listingKey is a request's path below the REST base, /api/v4, and the
// parameters that pick a listing, in a fixed order; the page's paging and
// ordering are a test's own to assert.
func listingKey(r *http.Request) string {
	key := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v4")
	var picked []string
	for _, p := range []string{"scope", "state", "reviewer_username", "issue_type", "ref"} {
		if v := r.URL.Query().Get(p); v != "" {
			picked = append(picked, p+"="+v)
		}
	}
	if len(picked) > 0 {
		key += "?" + strings.Join(picked, "&")
	}
	return key
}

// reply is one answer: its body, X-Total ("" for none) and whether a next
// page is said to exist.
type reply struct {
	body  string
	total string
	next  bool
}

// morningGitLab is a GitLab holding g/p, whose default branch is main, on a
// morning with a failed pipeline, one open incident, two merge requests
// waiting on ann's review, one issue assigned to her and two merge requests
// open in g/p. A request nobody
// prepared fails the test, so every request a page makes is one a test
// states, and so does one that is not a GET or carries a body; refused
// answers the status it names, as GitLab answers a token without access to
// what a request reads.
type morningGitLab struct {
	t       *testing.T
	token   string
	routes  map[string]reply
	refused map[string]int

	// arrive is called as each request does, before anything answers it.
	arrive func()

	mu      sync.Mutex
	asked   []string
	queries map[string]url.Values
}

func newMorningGitLab(t *testing.T) *morningGitLab {
	t.Helper()
	return &morningGitLab{
		t:     t,
		token: fakeToken,
		routes: map[string]reply{
			"/user":    {body: `{"username":"ann"}`},
			"/version": {body: `{"version":"18.6.0"}`},
			"/projects/g%2Fp": {body: `{"path_with_namespace":"g/p","visibility":"public","default_branch":"main",` +
				`"last_activity_at":"2026-12-18T07:00:00Z"}`},
			pipelinesKey: {body: pipelinesBody(
				glPipeline(42, "failed", "2026-12-18T08:00:00Z"),
				glPipeline(41, "success", "2026-12-17T08:00:00Z"))},
			openIssuesKey: {body: listBody(glIssue(4, "g/p", "a typo")), total: "4"},
			openMRsKey: {body: listBody(glMR(7, "g/p", "fix\nthe  probe", false), by("cleo", glMR(5, "g/p", "tidy the docs", true))),
				total: "2"},
			graphqlKey: {body: youBody(2, []map[string]any{gqlMR(7, "g/p", "fix the probe", false), gqlMR(12, "x/y", "bump the chart", true)},
				1, gqlOwn(20, "x/y", "retry the upload", "FAILED", "CI_MUST_PASS"))},
			reviewKey: {body: listBody(glMR(7, "g/p", "fix the probe", false), glMR(12, "x/y", "bump the chart", true),
				glMR(15, "x/y", "approved yesterday", false)), total: "3"},
			assignedKey:  {body: listBody(confidential(glIssue(3, "x/y", "a flaky test"))), total: "1"},
			incidentsKey: {body: listBody(glIssue(9, "g/p", "the database is down")), total: "1"},
			issuesKey:    {body: listBody(glIssue(4, "g/p", "a typo"), glIssue(5, "g/p", "a slow start")), total: "6"},
		},
		refused: map[string]int{},
		queries: map[string]url.Values{},
	}
}

func (g *morningGitLab) serve() *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := tokenOf(r); got != g.token {
			g.t.Errorf("%s arrived with the token %q, want %q", r.URL.EscapedPath(), got, g.token)
		}
		if r.Method != http.MethodGet || r.ContentLength != 0 {
			g.t.Errorf("%s %s with %d bytes: the page only reads, by GET, and sends nothing", r.Method,
				r.URL.EscapedPath(), r.ContentLength)
		}
		if g.arrive != nil {
			g.arrive()
		}
		key := listingKey(r)
		g.mu.Lock()
		defer g.mu.Unlock()
		g.asked = append(g.asked, key)
		g.queries[key] = r.URL.Query()
		if code := g.refused[key]; code != 0 {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"message":"` + strconv.Itoa(code) + ` ` + http.StatusText(code) + `"}`))
			return
		}
		rep, ok := g.routes[key]
		if !ok {
			g.t.Errorf("a request nobody prepared: %s", key)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"404 Not Found"}`))
			return
		}
		if rep.total != "" {
			w.Header().Set("X-Total", rep.total)
		}
		if rep.next {
			w.Header().Set("X-Next-Page", "2")
		}
		_, _ = w.Write([]byte(rep.body))
	}))
	g.t.Cleanup(srv.Close)
	return srv
}

// page runs the overview of g/p with ann's token and its detail, against the REST
// API at /api/v4 as an instance serves it, the inputs given laid over those; a
// test leaves the project or the token out by giving "". The tile has its own
// (tile_test.go).
func (g *morningGitLab) page(inputs map[string]any) view.Sections {
	g.t.Helper()
	in := map[string]any{"url": g.serve().URL + "/api/v4", "token": g.token, "project": "g/p", "detail": true}
	maps.Copy(in, inputs)
	v, err := run(g.t, "gitlab.overview", in)
	if err != nil {
		g.t.Fatal(err)
	}
	page, ok := v.(view.Sections)
	if !ok {
		g.t.Fatalf("the overview answered a %T, want a page of sections", v)
	}
	return page
}

// requested is each request's key, sorted, since the page makes them at the same time,
// and read under the lock the handler wrote them under; query is one's whole query.
func (g *morningGitLab) requested() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return sorted(g.asked...)
}

func sorted(s ...string) []string { return slices.Sorted(slices.Values(s)) }

func (g *morningGitLab) query(key string) url.Values {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.queries[key]
}

// glPipeline is one pipeline of a branch, cut down from the answer documented
// under "List project pipelines" (docs.gitlab.com/api/pipelines): it has the sha
// of the commit it ran, and neither that commit's title nor who wrote it.
func glPipeline(id int, status, created string) map[string]any {
	return map[string]any{"id": id, "ref": "main", "source": "push", "status": status, "created_at": created,
		"sha": fmt.Sprintf("%08dcafe", id)}
}

func glIssue(iid int, project, title string) map[string]any {
	return map[string]any{"iid": iid, "title": title, "state": "opened", "author": map[string]any{"username": "bob"},
		"labels": []any{"bug"}, "user_notes_count": 4,
		"references": map[string]any{"full": project + "#" + strconv.Itoa(iid)},
		"created_at": "2026-12-16T09:00:00Z", "updated_at": "2026-12-18T09:00:00Z"}
}

func glMR(iid int, project, title string, draft bool) map[string]any {
	return map[string]any{"iid": iid, "title": title, "state": "opened", "draft": draft,
		"author": map[string]any{"username": "bob"}, "source_branch": "f", "target_branch": "main",
		"references": map[string]any{"full": project + "!" + strconv.Itoa(iid)},
		"created_at": "2026-12-16T09:00:00Z", "updated_at": "2026-12-18T09:00:00Z"}
}

// gqlMR is a merge request as the GraphQL API answers one: its iid a string,
// its fields named in camel case, its project in its full reference.
func gqlMR(iid int, project, title string, draft bool) map[string]any {
	return map[string]any{"iid": strconv.Itoa(iid), "title": title, "draft": draft,
		"createdAt": "2026-12-16T09:00:00Z", "updatedAt": "2026-12-18T09:00:00Z",
		"author": map[string]any{"username": "bob"}, "reference": project + "!" + strconv.Itoa(iid)}
}

// youBody is the query's answer: how many merge requests wait on ann's review and
// the ones of them answered, and how many she has open and the ones of those.
func youBody(reviews int, waiting []map[string]any, mine int, own ...map[string]any) string {
	if waiting == nil {
		waiting = []map[string]any{}
	}
	if own == nil {
		own = []map[string]any{}
	}
	b, err := json.Marshal(map[string]any{"data": map[string]any{"currentUser": map[string]any{"username": "ann",
		"reviewRequestedMergeRequests": map[string]any{"count": reviews, "nodes": waiting},
		"authoredMergeRequests":        map[string]any{"count": mine, "nodes": own}},
		"project": map[string]any{"releases": map[string]any{"nodes": []any{}}}}})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func by(username string, mr map[string]any) map[string]any {
	mr["author"] = map[string]any{"username": username}
	return mr
}

func confidential(issue map[string]any) map[string]any {
	issue["confidential"] = true
	return issue
}

func pipelinesBody(pipelines ...map[string]any) string { return listBody(pipelines...) }

func listBody(items ...map[string]any) string {
	if items == nil {
		items = []map[string]any{}
	}
	b, err := json.Marshal(items)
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

// healthyMorning is a GitLab with nothing to do in it: main passed, and nothing
// waits on ann, is hers or is on fire.
func healthyMorning(t *testing.T) *morningGitLab {
	g := newMorningGitLab(t)
	g.routes[pipelinesKey] = reply{body: pipelinesBody(glPipeline(42, "success", "2026-12-18T08:00:00Z"))}
	g.routes[graphqlKey] = reply{body: youBody(0, nil, 0)}
	for _, key := range []string{assignedKey, incidentsKey, openMRsKey, openIssuesKey} {
		g.routes[key] = reply{body: `[]`, total: "0"}
	}
	return g
}

func statusOf(t *testing.T, p view.Sections) string {
	t.Helper()
	return factsOf(t, p, "summary")["status"]
}

func TestTheOverviewIsTheMorningPage(t *testing.T) {
	page := newMorningGitLab(t).page(nil)
	if got, want := sectionIDs(page), []string{"summary", "branch", "review", "yours", "incidents", "assigned", "mrs", "issues", "repository"}; !slices.Equal(got, want) {
		t.Fatalf("sections = %v, want %v", got, want)
	}
	titles := map[string]string{"summary": "Summary", "review": "Waiting on your review", "yours": "Your merge requests", "assigned": "Assigned to you",
		"branch": "Failing on main", "incidents": "Open incidents", "mrs": "Open merge requests", "issues": "Recent issues",
		"repository": "Project"}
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
	if want := []string{"status", "main", "reviews", "my MRs", "incidents", "assigned", "open", "account", "version"}; !slices.Equal(keys, want) {
		t.Errorf("summary = %v, want %v", keys, want)
	}
	if status := statusOf(t, page); status != "fail — main is red" {
		t.Errorf("status = %q", status)
	}
	if summary := factsOf(t, page, "summary"); summary["account"] != "ann" || summary["version"] != "18.6.0" {
		t.Errorf("summary = %v: the account and the version", summary)
	}
	if summary.Numbers["reviews"] != 2 {
		t.Errorf("numbers = %v", summary.Numbers)
	}
	facts := factsOf(t, page, "repository")
	if facts["open"] != "2 merge requests, 4 issues" || facts["default branch"] != "main" ||
		!strings.HasPrefix(facts["latest pipeline"], "#42 failed, ") {
		t.Errorf("project = %v", facts)
	}
	if len(page.Warnings) != 0 {
		t.Errorf("warnings = %v, want none on a page that read everything", page.Warnings)
	}
}

// Each list shows what it was asked: the failed pipeline, the incident, the
// merge requests open in the project, the five latest issues, a merge request's
// draft said, a confidential issue's title marked as one.
func TestEachListHoldsWhatItsListingFound(t *testing.T) {
	page := newMorningGitLab(t).page(nil)
	for _, tc := range []struct {
		section, column string
		want            []string
	}{
		{"review", "!", []string{"7", "12"}},
		{"review", "Draft", []string{"no", "yes"}},
		{"review", "Author", []string{"bob", "bob"}},
		{"assigned", "#", []string{"3"}},
		{"assigned", "Title", []string{"(confidential) a flaky test"}},
		{"branch", "ID", []string{"42"}},
		{"incidents", "#", []string{"9"}},
		{"incidents", "Comments", []string{"4"}},
		{"mrs", "!", []string{"7", "5"}},
		{"mrs", "Title", []string{"fix the probe", "tidy the docs"}},
		{"mrs", "Author", []string{"bob", "cleo"}},
		{"mrs", "Draft", []string{"no", "yes"}},
		{"issues", "Title", []string{"a typo", "a slow start"}},
	} {
		if got := cells(t, listOf(t, page, tc.section), tc.column); !slices.Equal(got, tc.want) {
			t.Errorf("%s %s = %v, want %v", tc.section, tc.column, got, tc.want)
		}
	}
	issues := listOf(t, page, "issues")
	if issues.Total != 6 || len(issues.Warnings) != 0 {
		t.Errorf("issues total = %d, warnings = %v: want 6 and none", issues.Total, issues.Warnings)
	}
}

// Each listing once, newest first, as many rows as limit asks — five for the
// recent issues, one where only the count is read — and a page of the branch's
// pipelines, to find the newest that finished: nine requests.
func TestThePageAsksEachListingOnce(t *testing.T) {
	g := newMorningGitLab(t)
	g.page(map[string]any{"limit": 7})
	asked := g.requested()
	if len(asked) != 9 {
		t.Errorf("%d requests, want nine: %q", len(asked), asked)
	}
	for _, key := range []string{graphqlKey, assignedKey, incidentsKey, issuesKey, pipelinesKey, openMRsKey, openIssuesKey} {
		if n := len(slices.DeleteFunc(slices.Clone(asked), func(k string) bool { return k != key })); n != 1 {
			t.Errorf("%s asked %d times", key, n)
		}
	}
	if slices.Contains(asked, reviewKey) {
		t.Errorf("the REST reviewer listing was asked as well as the GraphQL API, which answered")
	}
	for key, want := range map[string][3]string{
		assignedKey:  {"updated_at", "desc", "7"},
		incidentsKey: {"created_at", "desc", "7"},
		issuesKey:    {"updated_at", "desc", "5"},
		openMRsKey:   {"updated_at", "desc", "7"},
	} {
		q := g.query(key)
		if got := [3]string{q.Get("order_by"), q.Get("sort"), q.Get("per_page")}; got != want {
			t.Errorf("%s ordered and paged %v, want %v", key, got, want)
		}
	}
	if got := g.query(pipelinesKey).Get("per_page"); got != "20" {
		t.Errorf("pipelines asked %s at a time, want 20", got)
	}
	if got := g.query(openIssuesKey).Get("per_page"); got != "1" {
		t.Errorf("%s issues asked for their count, want one", got)
	}
}

// Cut at the limit, the list says how many are open in all, and the lines count
// all of them and not the rows.
func TestTheOpenMergeRequestsAreCountedPastTheLimit(t *testing.T) {
	g := newMorningGitLab(t)
	g.routes[openMRsKey] = reply{body: listBody(glMR(7, "g/p", "fix the probe", false), glMR(5, "g/p", "tidy the docs", true)),
		total: "40", next: true}
	page := g.page(map[string]any{"limit": 2})
	if mrs := listOf(t, page, "mrs"); len(mrs.Rows) != 2 || mrs.Total != 40 || len(mrs.Warnings) != 0 {
		t.Errorf("%d rows of %d, warnings = %v: want 2 of 40 and none", len(mrs.Rows), mrs.Total, mrs.Warnings)
	}
	for _, section := range []string{"summary", "repository"} {
		if open := factsOf(t, page, section)["open"]; open != "40 merge requests, 4 issues" {
			t.Errorf("%s: open = %q", section, open)
		}
	}
}

// The list is what is open in the project, whoever opened it: ann's own are in
// it, and in the list of hers.
func TestYourOwnAreAmongTheOpenMergeRequests(t *testing.T) {
	g := brokenMorning(t)
	g.routes[openMRsKey] = reply{body: listBody(by("ann", glMR(41, "g/p", "retry the upload", false)), glMR(7, "g/p", "fix the probe", false),
		by("ann", glMR(44, "g/p", "a newer linter", false))), total: "3"}
	page := g.page(nil)
	if got := cells(t, listOf(t, page, "mrs"), "!"); !slices.Equal(got, []string{"41", "7", "44"}) {
		t.Errorf("mrs = %v, want every open one", got)
	}
	if got := cells(t, listOf(t, page, "yours"), "!"); !slices.Contains(got, "41") || !slices.Contains(got, "44") {
		t.Errorf("yours = %v, want ann's two of g/p among them", got)
	}
}

// With nothing open the page says so under the list and among the facts, and
// has no line for it.
func TestAProjectWithNothingOpenSaysSo(t *testing.T) {
	page := healthyMorning(t).page(nil)
	if mrs := listOf(t, page, "mrs"); len(mrs.Rows) != 0 || mrs.Empty != "no open merge requests" {
		t.Errorf("mrs = %+v", mrs)
	}
	if open := factsOf(t, page, "repository")["open"]; open != "0 merge requests, 0 issues" {
		t.Errorf("open = %q", open)
	}
	if line, said := factsOf(t, page, "summary")["open"]; said {
		t.Errorf("the summary says open: %q of a project with nothing open", line)
	}
}

// Refused, the merge requests cost the page their list and the count, which is
// read from it, and nothing else; the issues refused cost the count alone.
func TestOpenMergeRequestsThatCouldNotBeReadCostTheListAndTheCount(t *testing.T) {
	g := newMorningGitLab(t)
	g.refused[openMRsKey] = http.StatusForbidden
	page := g.page(nil)
	mrs := listOf(t, page, "mrs")
	if len(mrs.Rows) != 0 || len(mrs.Warnings) != 1 || mrs.Warnings[0].Code != "gitlab.denied" || mrs.Warnings[0].Hint == "" {
		t.Errorf("mrs = %+v: want no rows and the refusal with what to change", mrs)
	}
	if got := cells(t, listOf(t, page, "issues"), "#"); len(got) != 2 {
		t.Errorf("issues = %v, want the recent issues all the same", got)
	}

	h := newMorningGitLab(t)
	h.refused[openIssuesKey] = http.StatusForbidden
	uncounted := h.page(nil)
	if got := cells(t, listOf(t, uncounted, "mrs"), "!"); len(got) != 2 {
		t.Errorf("mrs = %v, want the merge requests, which were read", got)
	}
	for name, page := range map[string]view.Sections{"merge requests": page, "issues": uncounted} {
		for _, section := range []string{"summary", "repository"} {
			if open := factsOf(t, page, section)["open"]; open != "could not be read — the token may not read this: 403 Forbidden" {
				t.Errorf("%s refused: %s: open = %q, want the refusal", name, section, open)
			}
		}
		if n, counted := sectionOf(t, page, "summary").View.(view.KeyValue).Numbers["open_issues"]; counted {
			t.Errorf("%s refused: open_issues = %v", name, n)
		}
	}
}

// GitLab answers 403 to the merge requests of a project that has them switched
// off, at every refresh, and nobody has anything to repair: they are not asked
// for, and the project counts its issues.
func TestAProjectWithoutMergeRequestsIsNotAskedForThem(t *testing.T) {
	g := newMorningGitLab(t)
	g.routes["/projects/g%2Fp"] = reply{body: `{"path_with_namespace":"g/p","default_branch":"main","merge_requests_enabled":false}`}
	g.refused[openMRsKey] = http.StatusForbidden
	page := g.page(nil)
	if ids := sectionIDs(page); slices.Contains(ids, "mrs") || slices.Contains(g.requested(), openMRsKey) {
		t.Errorf("sections = %v, requested %q", ids, g.requested())
	}
	if open := factsOf(t, page, "repository")["open"]; open != "4 issues" {
		t.Errorf("open = %q", open)
	}

	g = newMorningGitLab(t)
	g.routes["/projects/g%2Fp"] = reply{body: `{"path_with_namespace":"g/p","default_branch":"main","merge_requests_enabled":true}`}
	if got := cells(t, listOf(t, g.page(nil), "mrs"), "!"); len(got) != 2 {
		t.Errorf("mrs = %v of a project that has them", got)
	}
}

// A public project can keep its merge requests, or its issues, to its members, and
// answers 403 for them to a caller without a token. Its owner chose that, and nobody
// has anything to repair: what was kept back is left out, and colours nothing.
func TestWhatAPublicProjectKeepsToItsMembersIsNoFaultWithoutAToken(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refused []string
		open    string
		listed  bool
	}{
		{"merge requests", []string{openMRsKey}, "4 issues", false},
		{"issues", []string{openIssuesKey}, "2 merge requests", true},
		{"both", []string{openMRsKey, openIssuesKey}, "", false},
	} {
		g := newMorningGitLab(t)
		g.token = ""
		for _, key := range tc.refused {
			g.refused[key] = http.StatusForbidden
		}
		page := g.page(map[string]any{"token": ""})
		if got := slices.Contains(sectionIDs(page), "mrs"); got != tc.listed {
			t.Errorf("%s: the list is there = %v, want %v", tc.name, got, tc.listed)
		}
		for _, section := range []string{"summary", "repository"} {
			if open := factsOf(t, page, section)["open"]; open != tc.open {
				t.Errorf("%s: %s: open = %q, want %q", tc.name, section, open, tc.open)
			}
		}
		if status := factsOf(t, page, "summary")["status"]; strings.Contains(status, "could not") {
			t.Errorf("%s: status = %q for something nobody can repair", tc.name, status)
		}
	}
}

// A 403 to a caller without a token named a token that may not read it.
func TestARefusalWithoutATokenAsksForOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"403 Forbidden"}`))
	}))
	t.Cleanup(srv.Close)
	for token, want := range map[string]string{"": "gitlab.token.required", fakeToken: "gitlab.denied"} {
		_, err := run(t, "gitlab.mr.list", map[string]any{"url": srv.URL, "token": token, "project": "g/p"})
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != want {
			t.Errorf("token given = %v: err = %v, want %s", token != "", err, want)
		}
	}
}

// The review list is what waits on your review: asked and not yet reviewed, a
// review started and not submitted, or an approval taken back. One you
// approved, commented on or asked changes of has gone back to its author until
// they ask again, as GitHub drops a review request once the review is in.
// The one that has waited longest first, or a list cut at its limit would leave
// out the one the tile gives the age of; limit of them, and the count of them all.
func TestTheReviewListIsWhatWaitsOnYourReview(t *testing.T) {
	g := newMorningGitLab(t)
	g.routes[graphqlKey] = reply{body: youBody(14, []map[string]any{gqlMR(7, "g/p", "fix the probe", false)}, 0)}
	page := g.page(map[string]any{"limit": 7})
	q := g.query(graphqlKey)
	query := q.Get("query")
	for _, want := range []string{"currentUser", "reviewRequestedMergeRequests(", "state: opened",
		"reviewStates: [UNREVIEWED, REVIEW_STARTED, UNAPPROVED]", "sort: CREATED_ASC", "first: $first", "count"} {
		if !strings.Contains(query, want) {
			t.Errorf("the review query lacks %q:\n%s", want, query)
		}
	}
	if got := q.Get("variables"); got != `{"first":7,"mine":30,"named":true,"project":"g/p"}` {
		t.Errorf("variables = %s, want limit as first", got)
	}
	review := listOf(t, page, "review")
	if review.Total != 14 || len(review.Rows) != 1 || len(review.Warnings) != 0 {
		t.Errorf("review = %d rows of %d, warnings %v: want 1 of 14 and none", len(review.Rows), review.Total, review.Warnings)
	}
	if line := factsOf(t, page, "summary")["reviews"]; !strings.HasPrefix(line, "14, oldest ") {
		t.Errorf("reviews = %q: want the count of them all", line)
	}
}

// An instance whose GraphQL API cannot filter by review state — older than
// the filter, or behind a base that is not /api/v4 — still answers the REST
// listing of every open merge request naming you as a reviewer. The list
// shows that, says so in a note that grades nothing, and the line says that no
// more than those wait on you.
func TestAGitLabThatCannotTellReviewsApartListsEveryReviewer(t *testing.T) {
	unknownArgument := `{"errors":[{"message":"Field 'reviewRequestedMergeRequests' doesn't accept argument 'reviewStates'"}]}`
	for name, tc := range map[string]struct {
		graphql *reply
		code    int
		base    string
	}{
		"an older instance":     {graphql: &reply{body: unknownArgument}},
		"no user in the answer": {graphql: &reply{body: `{"data":{"currentUser":null}}`}},
		"a list refused in part": {graphql: &reply{body: `{"data":{"currentUser":{"username":"ann","reviewRequestedMergeRequests":null}},` +
			`"errors":[{"message":"The resource that you are attempting to access does not exist or you don't have permission"}]}`}},
		"a list answered as null": {graphql: &reply{body: `{"data":{"currentUser":{"username":"ann","reviewRequestedMergeRequests":null}}}`}},
		"a list beside an error": {graphql: &reply{body: `{"data":{"currentUser":{"username":"ann","reviewRequestedMergeRequests":` +
			`{"count":1,"nodes":[null]}}},"errors":[{"message":"Internal server error"}]}`}},
		"no graphql answering":     {code: http.StatusNotFound},
		"a base that is not v4":    {base: "/"},
		"a graphql answer garbled": {graphql: &reply{body: `<html>`}},
	} {
		t.Run(name, func(t *testing.T) {
			g := newMorningGitLab(t)
			delete(g.routes, graphqlKey)
			switch {
			case tc.graphql != nil:
				g.routes[graphqlKey] = *tc.graphql
			case tc.code != 0:
				g.refused[graphqlKey] = tc.code
			}
			in := map[string]any{"limit": 7}
			if tc.base != "" {
				in["url"] = g.serve().URL + tc.base
			}
			page := g.page(in)
			asked := g.requested()
			if tc.base != "" && slices.Contains(asked, graphqlKey) {
				t.Errorf("asked the GraphQL API beside a base that is not /api/v4, where nothing says it is")
			}
			if !slices.Contains(asked, reviewKey) {
				t.Fatalf("requested %q: want the REST reviewer listing", asked)
			}
			q := g.query(reviewKey)
			if got := [3]string{q.Get("order_by"), q.Get("sort"), q.Get("per_page")}; got != [3]string{"created_at", "asc", "7"} {
				t.Errorf("the reviewer listing ordered and paged %v", got)
			}
			review := listOf(t, page, "review")
			if got := cells(t, review, "!"); !slices.Equal(got, []string{"7", "12", "15"}) || review.Total != 3 {
				t.Errorf("review = %v of %d, want the REST listing's 7, 12, 15 of 3", got, review.Total)
			}
			if len(review.Warnings) != 1 || !review.Warnings[0].Advisory || review.Warnings[0].Code != "gitlab.review.unfiltered" ||
				review.Warnings[0].Hint == "" {
				t.Errorf("review warnings = %+v, want one advisory note saying why, with what GitLab answered", review.Warnings)
			}
			if line := factsOf(t, page, "summary")["reviews"]; line != "at most 3" {
				t.Errorf("reviews = %q: want them counted as what they are", line)
			}
			if account := factsOf(t, page, "summary")["account"]; account != "ann" {
				t.Errorf("account = %q", account)
			}
			// Your own merge requests have no other place to be read from: said on
			// their list, and never a warning, since nobody here can repair it.
			yours := listOf(t, page, "yours")
			if len(yours.Rows) != 0 || yours.Empty != "could not be read" || len(yours.Warnings) != 1 ||
				!yours.Warnings[0].Advisory || yours.Warnings[0].Code != "gitlab.overview.yours" || yours.Warnings[0].Hint == "" {
				t.Errorf("yours = %+v, want its place kept with one advisory note", yours)
			}
		})
	}
}

// Where the page cannot have your merge requests, its note names the list that can, as the
// caller would ask for it: a command where there is one to type, and a tool for an agent.
func TestTheNoteOnYourMergeRequestsNamesTheListAsItIsCalled(t *testing.T) {
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "`rta gitlab mr list` reads one project's",
		plugin.SurfaceTUI: "`gitlab.mr.list` reads one project's",
		plugin.SurfaceMCP: "the `gitlab_mr_list` tool reads one project's",
	} {
		if got := withoutYours(sf, "it said no").Hint; !strings.Contains(got, want) {
			t.Errorf("on surface %v the note says %q, want %q", sf, got, want)
		}
	}
}

// enter on a row opens its page, in the project the row is in: the lists
// about you cross projects, and nothing but the row says which one.
func TestEveryListOnThePageOpensItsRow(t *testing.T) {
	show := func(target, section string, seed map[string]string) plugin.Action {
		return plugin.Action{Key: "enter", Label: "show", Target: target, Source: plugin.ActionRow, Bare: true,
			Seed: seed, Section: section}
	}
	want := []plugin.Action{
		show("gitlab.pipeline.show", "branch", nil),
		// No key to cancel it: the row of this list is a pipeline that ended.
		{Key: "R", Label: "retry pipeline", Target: "gitlab.pipeline.retry", Source: plugin.ActionRow, Section: "branch", Confirm: true},
		show("gitlab.mr.show", "review", map[string]string{"number": "!"}),
		show("gitlab.mr.show", "yours", map[string]string{"number": "!"}),
		show("gitlab.issue.show", "incidents", map[string]string{"number": "#"}),
		show("gitlab.issue.show", "assigned", map[string]string{"number": "#"}),
		show("gitlab.mr.show", "mrs", map[string]string{"number": "!"}),
		show("gitlab.issue.show", "issues", map[string]string{"number": "#"}),
	}
	c := overviewCapability()
	if !reflect.DeepEqual(c.Actions, want) {
		t.Fatalf("actions = %+v\nwant      %+v", c.Actions, want)
	}
	page := newMorningGitLab(t).page(nil)
	projects := map[string][]string{"review": {"g/p", "x/y"}, "yours": {"x/y"}, "assigned": {"x/y"}, "branch": {"g/p"},
		"incidents": {"g/p"}, "mrs": {"g/p", "g/p"}, "issues": {"g/p", "g/p"}}
	for _, a := range c.Actions {
		tbl := listOf(t, page, a.Section)
		if got := cells(t, tbl, "Project"); !slices.Equal(got, projects[a.Section]) {
			t.Errorf("%s: Project = %v, want %v", a.Section, got, projects[a.Section])
		}
		key := "ID"
		if column, seeded := a.Seed["number"]; seeded {
			key = column
		}
		if len(cells(t, tbl, key)) == 0 {
			t.Errorf("%s: no %s to open a row by", a.Section, key)
		}
	}
}

// A reference's full form is the project's path and the number after its own
// mark; a path holds neither mark, so the last one is the reference's.
func TestTheProjectColumnReadsTheReference(t *testing.T) {
	for in, want := range map[string]string{
		"group/sub/proj!12": "group/sub/proj",
		"g/p#3":             "g/p",
		"g/p":               "",
		"#3":                "",
		"":                  "",
	} {
		if got := projectOfReference(in); got != want {
			t.Errorf("projectOfReference(%q) = %q, want %q", in, got, want)
		}
	}
}

// The project's counts are GitLab's own, and one it does not have is said to be
// past ten thousand.
func TestTheProjectsCountsAreGitLabs(t *testing.T) {
	for _, tc := range []struct{ issues, mrs, want string }{
		{"1", "1", "1 merge request, 1 issue"},
		{"0", "12", "12 merge requests, 0 issues"},
		{"", "3", "3 merge requests, more than 10000 issues"},
		{"2", "", "more than 10000 merge requests, 2 issues"},
	} {
		g := newMorningGitLab(t)
		g.routes[openIssuesKey] = reply{body: `[]`, total: tc.issues}
		g.routes[openMRsKey] = reply{body: listBody(glMR(7, "g/p", "fix the probe", false)), total: tc.mrs, next: true}
		if got := factsOf(t, g.page(nil), "repository")["open"]; got != tc.want {
			t.Errorf("open = %q, want %q", got, tc.want)
		}
	}
}

func TestANewerGreenPipelineClearsTheBranch(t *testing.T) {
	g := newMorningGitLab(t)
	g.routes[pipelinesKey] = reply{body: pipelinesBody(
		glPipeline(43, "success", "2026-12-18T09:00:00Z"),
		glPipeline(42, "failed", "2026-12-18T08:00:00Z"))}
	page := g.page(nil)
	branch := listOf(t, page, "branch")
	if len(branch.Rows) != 0 || branch.Empty == "" {
		t.Errorf("branch = %v, empty %q: want no rows and a sentence saying main passed", branch.Rows, branch.Empty)
	}
	if status := statusOf(t, page); status != "warn — 1 open incident" {
		t.Errorf("status = %q: an incident, and main no longer red", status)
	}
}

// Only a finished pipeline says whether the branch works: one still going,
// canceled, skipped or waiting on a person says nothing yet, and read as the
// newest it hid a red branch until the next one finished. The project's
// facts still name the newest, led by its number: a fact is coloured by the
// word it begins with, and "pending" drew the tile amber over a pipeline
// waiting its turn.
func TestAPipelineWithoutAVerdictKeepsTheLastOne(t *testing.T) {
	for _, status := range []string{"running", "pending", "canceled", "skipped", "manual"} {
		g := newMorningGitLab(t)
		g.routes[pipelinesKey] = reply{body: pipelinesBody(
			glPipeline(43, status, "2026-12-18T09:00:00Z"),
			glPipeline(42, "failed", "2026-12-18T08:00:00Z"))}
		page := g.page(nil)
		if got := cells(t, listOf(t, page, "branch"), "ID"); !slices.Equal(got, []string{"42"}) {
			t.Errorf("newest %s: branch IDs = %v, want the failed pipeline 42", status, got)
		}
		if latest := factsOf(t, page, "repository")["latest pipeline"]; !strings.HasPrefix(latest, "#43 "+status+", ") {
			t.Errorf("newest %s: latest pipeline = %q, want the newest itself, led by its number", status, latest)
		}
	}
}

// A branch is red since the first of the failures its newest verdict ends, and the
// commit to look at is that pipeline's: the ones after it failed on a branch that
// was broken already. A pipeline with no verdict between two failures ends
// nothing.
func TestARedBranchSaysSinceWhenAndAtWhichCommit(t *testing.T) {
	g := newMorningGitLab(t)
	g.routes[pipelinesKey] = reply{body: pipelinesBody(
		glPipeline(45, "running", "2026-12-18T09:00:00Z"),
		glPipeline(44, "failed", "2026-12-18T08:00:00Z"),
		glPipeline(43, "canceled", "2026-12-18T07:00:00Z"),
		glPipeline(42, "failed", "2026-12-17T08:00:00Z"),
		glPipeline(41, "success", "2026-12-16T08:00:00Z"),
		glPipeline(40, "failed", "2026-12-15T08:00:00Z")), next: true}
	branch := listOf(t, g.page(nil), "branch")
	for column, want := range map[string]string{"ID": "44", "Commit": "00000042"} {
		if got := cells(t, branch, column); !slices.Equal(got, []string{want}) {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
	for column, want := range map[string]string{"Red since": "2026-12-17T08:00:00Z", "Started": "2026-12-18T08:00:00Z"} {
		if got := moments(t, branch, column); !slices.Equal(got, []string{want}) {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
}

// Twenty pipelines may not reach back to the one that broke a branch. Then the
// time told is the oldest failure read, as a bound, and no commit is named: that
// one failed on a branch that may have been broken already. A branch whose every
// pipeline was read has no older one, and its first failure is the first it had.
func TestAStreakLongerThanThePipelinesReadIsABound(t *testing.T) {
	for _, tc := range []struct {
		next   bool
		commit string
	}{{false, "00000032"}, {true, "before the ones read"}} {
		g := newMorningGitLab(t)
		g.routes[pipelinesKey] = reply{body: pipelinesBody(
			glPipeline(34, "failed", "2026-12-18T08:00:00Z"),
			glPipeline(32, "failed", "2026-12-17T08:00:00Z")), next: tc.next}
		branch := listOf(t, g.page(nil), "branch")
		if got := cells(t, branch, "Red since")[0]; strings.HasPrefix(got, "at least ") != tc.next {
			t.Errorf("more to read %v: Red since = %q", tc.next, got)
		}
		if got := moments(t, branch, "Red since"); !slices.Equal(got, []string{"2026-12-17T08:00:00Z"}) {
			t.Errorf("more to read %v: Red since = %q", tc.next, got)
		}
		if got := cells(t, branch, "Commit"); !slices.Equal(got, []string{tc.commit}) {
			t.Errorf("more to read %v: Commit = %q, want %q", tc.next, got, tc.commit)
		}
	}
}

// One list refused while the rest answer: the page stands, the refused list
// keeps its place with the error and what to change, and the line says it
// could not be read. The review list is refused by both of the APIs it asks,
// and carries the REST listing's refusal alone: a note on what a list it
// never read holds would describe nothing.
func TestAListThatCouldNotBeReadKeepsItsPlace(t *testing.T) {
	g := newMorningGitLab(t)
	g.refused[graphqlKey] = http.StatusForbidden
	g.refused[reviewKey] = http.StatusForbidden
	page := g.page(nil)
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "branch", "review", "yours", "incidents", "assigned", "mrs", "issues", "repository"}) {
		t.Fatalf("sections = %v", got)
	}
	review := listOf(t, page, "review")
	if len(review.Rows) != 0 || len(review.Warnings) != 1 || review.Warnings[0].Advisory || review.Warnings[0].Code != "gitlab.denied" {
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

// Without a token, GitLab cannot say who you are: the lists about you are left
// out, and a note says a token shows them. Advisory, so the tile keeps its
// colour over a page missing nothing it could have read. The merge requests
// open in the project are about nobody, and are all there.
func TestWithoutATokenTheListsAboutYouAreLeftOut(t *testing.T) {
	g := newMorningGitLab(t)
	g.token = ""
	page := g.page(map[string]any{"token": ""})
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "branch", "incidents", "mrs", "issues", "repository"}) {
		t.Errorf("sections = %v", got)
	}
	if got := cells(t, listOf(t, page, "mrs"), "!"); !slices.Equal(got, []string{"7", "5"}) {
		t.Errorf("mrs = %v, want every open one", got)
	}
	if got := g.requested(); len(got) != 6 {
		t.Errorf("%d requests without a token, want six: %q", len(got), got)
	}
	if len(page.Warnings) != 1 || !page.Warnings[0].Advisory || page.Warnings[0].Hint == "" {
		t.Errorf("warnings = %+v, want one advisory note saying where a token goes", page.Warnings)
	}
	if got := g.requested(); slices.Contains(got, graphqlKey) || slices.Contains(got, reviewKey) ||
		slices.Contains(got, assignedKey) || slices.Contains(got, "/user") {
		t.Errorf("requested %q without a token", got)
	}
	if account := factsOf(t, page, "summary")["account"]; !strings.HasPrefix(account, "anonymous") {
		t.Errorf("account = %q", account)
	}
}

func TestWithoutAProjectOnlyTheListsAboutYouAreShown(t *testing.T) {
	g := newMorningGitLab(t)
	page := g.page(map[string]any{"project": ""})
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "review", "yours", "assigned"}) {
		t.Errorf("sections = %v", got)
	}
	if got := g.requested(); !slices.Equal(got, []string{graphqlKey, assignedKey, "/version"}) {
		t.Errorf("requested %q", got)
	}
	if status := statusOf(t, page); status != "ok" {
		t.Errorf("status = %q", status)
	}
}

// A project the token cannot read, as the checkout's can be: the lists about
// you still stand, and the page says what it could not read and why.
func TestAProjectThatCouldNotBeReadLeavesTheListsAboutYou(t *testing.T) {
	g := newMorningGitLab(t)
	g.refused["/projects/g%2Fp"] = http.StatusNotFound
	page := g.page(nil)
	if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "review", "yours", "assigned"}) {
		t.Errorf("sections = %v", got)
	}
	if len(page.Warnings) != 1 || page.Warnings[0].Advisory || page.Warnings[0].Code != "gitlab.notfound" {
		t.Errorf("warnings = %+v, want the project's 404, not advisory", page.Warnings)
	}
	if got := g.requested(); !slices.Equal(got, sorted(graphqlKey, "/projects/g%2Fp", assignedKey, "/version")) {
		t.Errorf("requested %q: nothing about a project it could not read", got)
	}
	if status := statusOf(t, page); status != "warn — project could not be read" {
		t.Errorf("status = %q", status)
	}
}

// Incidents filed in a project of their own are read from it, whether or not
// a project is in view.
func TestIncidentsAreReadFromTheTrackerWhenOneIsNamed(t *testing.T) {
	tracker := "/projects/g%2Fincidents/issues?state=opened&issue_type=incident"
	for _, project := range []string{"g/p", ""} {
		g := newMorningGitLab(t)
		g.routes[tracker] = reply{body: listBody(glIssue(2, "g/incidents", "the queue is stuck")), total: "1"}
		page := g.page(map[string]any{"project": project, "incident-project": "g/incidents"})
		if asked := g.requested(); !slices.Contains(asked, tracker) || slices.Contains(asked, incidentsKey) {
			t.Errorf("project %q: requested %q, want the tracker's incidents and not the project's", project, asked)
		}
		if got := cells(t, listOf(t, page, "incidents"), "Project"); !slices.Equal(got, []string{"g/incidents"}) {
			t.Errorf("project %q: incidents in %v", project, got)
		}
	}
}

func TestAnIncidentProjectThatIsNotAPathIsRefused(t *testing.T) {
	for _, tracker := range []string{"just-a-name", "g//p", "g/../p"} {
		_, err := run(t, "gitlab.overview", map[string]any{"url": "http://127.0.0.1:1", "token": fakeToken,
			"incident-project": tracker})
		if verr, ok := err.(*view.Error); !ok || verr.Code != "gitlab.project.invalid" || verr.Input != "incident-project" {
			t.Errorf("incident-project %q: err = %v, want gitlab.project.invalid on incident-project", tracker, err)
		}
	}
}

// Past ten thousand rows GitLab counts no further and leaves X-Total out: the
// list says there are more without a number, and since that is a fact about
// a list missing nothing it claims, the note grades nothing.
func TestAListPastTenThousandSaysSoWithoutGrading(t *testing.T) {
	g := newMorningGitLab(t)
	g.routes[issuesKey] = reply{body: listBody(glIssue(4, "g/p", "a typo")), next: true}
	issues := listOf(t, g.page(nil), "issues")
	if len(issues.Warnings) != 1 || !issues.Warnings[0].Advisory || !strings.Contains(issues.Warnings[0].Message, "10000") {
		t.Errorf("issues warnings = %+v, want one advisory note that the list goes past 10000", issues.Warnings)
	}
	// A total of the rows sent would say they are all of them.
	if !issues.More || issues.Total != 0 {
		t.Errorf("issues more = %v, total = %d, want a list that goes on, uncounted", issues.More, issues.Total)
	}
}

// With neither, the page was one line saying who was not asking, green on a dashboard
// that everybody who installed the plugin sees. There is nothing to ask GitLab about,
// so nothing is asked, and the tile says what fills it in. A tracker of incidents is
// read without a token and without a project, so a tile that names one has something to
// show.
func TestWithNeitherATokenNorAProjectThereIsNothingToRead(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	for _, detail := range []bool{false, true} {
		_, err := run(t, "gitlab.overview", map[string]any{"url": srv.URL, "detail": detail})
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "gitlab.overview.empty" {
			t.Fatalf("detail %v: err = %v, want gitlab.overview.empty", detail, err)
		}
		if !strings.Contains(verr.Absent, "token") || !strings.Contains(verr.Absent, "project") {
			t.Errorf("detail %v: a tile says %q, want what is not there", detail, verr.Absent)
		}
		if !strings.Contains(verr.Hint, "$RTA_GITLAB_TOKEN") || !strings.Contains(verr.Hint, "--project group/name") {
			t.Errorf("detail %v: hint = %q, want both ways to fill it in", detail, verr.Hint)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("GitLab was asked %d times", n)
	}
	if _, err := run(t, "gitlab.overview", map[string]any{"url": srv.URL, "incident-project": "g/incidents"}); err != nil || asked.Load() == 0 {
		t.Errorf("a tracker alone: err = %v after %d requests, want its incidents", err, asked.Load())
	}
}
