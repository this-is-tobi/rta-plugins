package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// ghPull is one of the viewer's pull requests as GitHub's GraphQL API answers
// it. The field names and the words are the reference's
// (docs.github.com/en/graphql/reference: PullRequest, MergeableState,
// MergeStateStatus, PullRequestReviewDecision, StatusState); checks and review
// are "" for the null both may be.
func ghPull(number int, repo, title, checks, review, mergeable, state string) map[string]any {
	pull := map[string]any{"id": fmt.Sprintf("PR_%s_%d", repo, number), "number": number, "title": title, "isDraft": false,
		"updatedAt": "2026-12-18T09:00:00Z",
		"mergeable": mergeable, "mergeStateStatus": state, "reviewDecision": nil, "statusCheckRollup": nil,
		"repository": map[string]any{"nameWithOwner": repo, "isArchived": false}}
	if checks != "" {
		pull["statusCheckRollup"] = map[string]any{"state": checks}
	}
	if review != "" {
		pull["reviewDecision"] = review
	}
	return pull
}

// standingFields are what of a pull request the page asks for by its id.
var standingFields = []string{"mergeable", "mergeStateStatus", "reviewDecision", "latestOpinionatedReviews",
	"reviewRequests", "statusCheckRollup"}

// answerTo is the share of whole that answers one query: which pull requests there are,
// without a word of how they stand, or how the ones called ids do, in that order. An
// error goes with the field it is about, under the path the field has in that answer.
// A body that is no such answer is answered as it is.
func answerTo(t *testing.T, whole string, ids []any) string {
	t.Helper()
	var body struct {
		Data map[string]any `json:"data"`
		// Errors are GitHub's own words, but for a path.
		Errors []map[string]any `json:"errors"`
	}
	if json.Unmarshal([]byte(whole), &body) != nil {
		return whole
	}
	viewer, _ := body.Data["viewer"].(map[string]any)
	pulls, _ := viewer["pullRequests"].(map[string]any)
	nodes, ok := pulls["nodes"].([]any)
	if !ok {
		return whole
	}
	about := func(e map[string]any) (at int, field string) {
		path, _ := e["path"].([]any)
		if len(path) < 5 || path[2] != any("nodes") {
			return -1, ""
		}
		n, _ := path[3].(float64)
		field, _ = path[4].(string)
		return int(n), field
	}
	if ids == nil {
		for _, n := range nodes {
			if pull, shown := n.(map[string]any); shown {
				for _, f := range standingFields {
					delete(pull, f)
				}
			}
		}
		body.Errors = slices.DeleteFunc(body.Errors, func(e map[string]any) bool {
			_, field := about(e)
			return slices.Contains(standingFields, field)
		})
		return mustJSON(map[string]any{"data": body.Data, "errors": body.Errors})
	}
	stands, withheld := []any{}, []any{}
	for _, id := range ids {
		at := slices.IndexFunc(nodes, func(n any) bool {
			pull, _ := n.(map[string]any)
			return pull["id"] == id
		})
		if at < 0 {
			t.Errorf("asked how %v stands, which is no pull request of ann's", id)
			return whole
		}
		stand := map[string]any{}
		for _, f := range standingFields {
			if v, has := nodes[at].(map[string]any)[f]; has {
				stand[f] = v
			}
		}
		for _, e := range body.Errors {
			if n, field := about(e); n == at && slices.Contains(standingFields, field) {
				withheld = append(withheld, map[string]any{"type": e["type"], "message": e["message"],
					"path": []any{"nodes", len(stands), field}})
			}
		}
		stands = append(stands, stand)
	}
	return mustJSON(map[string]any{"data": map[string]any{"nodes": stands}, "errors": withheld})
}

func pullsBody(total int, pulls ...map[string]any) string {
	return mustJSON(map[string]any{"data": viewerWith(total, pulls...)})
}

// releasesOf is what the query says of a repository's releases: the one GitHub calls the
// latest, null where there is none, and the list, the newest first.
func releasesOf(latest map[string]any, list ...map[string]any) map[string]any {
	if list == nil {
		list = []map[string]any{}
	}
	var is any
	if latest != nil {
		is = latest
	}
	return map[string]any{"latestRelease": is, "releases": map[string]any{"nodes": list}}
}

func viewerWith(total int, pulls ...map[string]any) map[string]any {
	if pulls == nil {
		pulls = []map[string]any{}
	}
	return map[string]any{"viewer": map[string]any{"login": "ann",
		"pullRequests": map[string]any{"totalCount": total, "nodes": pulls}}, "repository": releasesOf(nil)}
}

// Three things make a pull request of yours yours to act on, and the page says
// which: it conflicts, its checks failed, or nothing is left but to merge it.
// Those rows come first; the others keep GitHub's order, the last updated first.
func TestYourPullRequestsSayWhereEachStands(t *testing.T) {
	g := newMorningGitHub(t)
	draft := ghPull(20, "o/r", "a draft", "FAILURE", "", "MERGEABLE", "DRAFT")
	draft["isDraft"] = true
	g.graphql = pullsBody(8,
		ghPull(13, "x/y", "wait for it", "PENDING", "CHANGES_REQUESTED", "MERGEABLE", "BLOCKED"),
		ghPull(14, "x/y", "nobody looked", "SUCCESS", "REVIEW_REQUIRED", "MERGEABLE", "BLOCKED"),
		ghPull(15, "x/y", "just pushed", "EXPECTED", "", "UNKNOWN", "UNKNOWN"),
		ghPull(16, "x/y", "far behind", "", "APPROVED", "MERGEABLE", "BEHIND"),
		ghPull(44, "o/r", "a newer linter", "SUCCESS", "APPROVED", "MERGEABLE", "CLEAN"),
		ghPull(41, "o/r", "retry the upload", "FAILURE", "APPROVED", "MERGEABLE", "UNSTABLE"),
		draft,
		ghPull(12, "x/y", "tabs", "ERROR", "REVIEW_REQUIRED", "CONFLICTING", "DIRTY"))
	yours := listOf(t, g.page(nil), "yours")
	for column, want := range map[string][]string{
		"#":      {"12", "41", "20", "44", "13", "14", "15", "16"},
		"Repo":   {"x/y", "o/r", "o/r", "o/r", "x/y", "x/y", "x/y", "x/y"},
		"Checks": {"failed", "failed", "failed", "passed", "pending", "passed", "pending", "none"},
		"Review": {"waiting", "approved", "none", "approved", "changes", "waiting", "none", "approved"},
		"Merge":  {"conflict", "mergeable", "draft", "ready", "blocked", "blocked", "unknown", "behind"},
	} {
		if got := cells(t, yours, column); !slices.Equal(got, want) {
			t.Errorf("%s = %q\nwant %q", column, got, want)
		}
	}
	// Your own work is never drawn as something broken: a column that grades
	// nothing has no status in it.
	for _, c := range yours.Columns {
		if c.Kind == view.KindStatus {
			t.Errorf("%s is graded", c.Name)
		}
	}
	if len(yours.Warnings) != 0 || yours.Total != 8 {
		t.Errorf("total = %d, warnings = %v", yours.Total, yours.Warnings)
	}
}

// GitHub calls a pull request clean when nothing stops the merge, which on a
// branch nothing protects is so of one somebody asked for changes on, and of a
// draft. Neither is ready.
func TestReadyIsWhatNothingAndNobodyHolds(t *testing.T) {
	for _, tc := range []struct {
		review, state string
		draft, ready  bool
	}{
		{review: "APPROVED", state: "CLEAN", ready: true},
		{review: "", state: "CLEAN", ready: true},
		{review: "", state: "HAS_HOOKS", ready: true},
		{review: "CHANGES_REQUESTED", state: "CLEAN"},
		{review: "APPROVED", state: "CLEAN", draft: true},
		{review: "APPROVED", state: "BLOCKED"},
		{review: "APPROVED", state: "UNSTABLE"},
		{review: "APPROVED", state: "BEHIND"},
		{review: "APPROVED", state: "UNKNOWN"},
	} {
		p := pullRep{IsDraft: tc.draft, Mergeable: "MERGEABLE", MergeStateStatus: tc.state, ReviewDecision: tc.review}
		if got := p.needs() == toMerge; got != tc.ready || (p.merge() == "ready") != tc.ready {
			t.Errorf("%+v: ready = %v, merge = %q, want ready %v", tc, got, p.merge(), tc.ready)
		}
	}
}

// GitHub gives a decision only where a rule of the repository asks for a review.
// Without one the reviews are read themselves: a pull request somebody approved,
// asked for changes on or was asked to look at said "none" for all three, and the
// last two were ready to merge.
func TestAReviewNoRuleAsksForIsReadFromTheReviews(t *testing.T) {
	for _, tc := range []struct {
		decision string
		reviews  []any
		asked    int
		want     string
		ready    bool
	}{
		{want: "none", ready: true},
		{reviews: []any{"APPROVED"}, want: "approved", ready: true},
		{reviews: []any{"APPROVED"}, asked: 1, want: "approved", ready: true},
		{reviews: []any{"APPROVED", nil, "CHANGES_REQUESTED"}, asked: 1, want: "changes"},
		{reviews: []any{"DISMISSED"}, want: "none", ready: true},
		{asked: 2, want: "waiting"},
		// The decision is GitHub's, over every rule it knows of.
		{decision: "REVIEW_REQUIRED", reviews: []any{"APPROVED"}, want: "waiting"},
		{decision: "APPROVED", asked: 1, want: "approved", ready: true},
	} {
		pull := ghPull(1, "o/r", "a", "SUCCESS", tc.decision, "MERGEABLE", "CLEAN")
		var nodes []any
		for _, state := range tc.reviews {
			if state != nil {
				state = map[string]any{"state": state}
			}
			nodes = append(nodes, state)
		}
		pull["latestOpinionatedReviews"] = map[string]any{"nodes": nodes}
		pull["reviewRequests"] = map[string]any{"totalCount": tc.asked}
		g := newMorningGitHub(t)
		g.graphql = pullsBody(1, pull)
		yours := listOf(t, g.page(nil), "yours")
		if got := cells(t, yours, "Review")[0]; got != tc.want {
			t.Errorf("%+v: Review = %q", tc, got)
		}
		if got := cells(t, yours, "Merge")[0]; (got == "ready") != tc.ready {
			t.Errorf("%+v: Merge = %q", tc, got)
		}
	}
}

// The list is cut at limit after the rows that need you are put first, and the
// query reads thirty whatever the limit, or one waiting on you would be past
// the end of a list of three.
func TestARowThatNeedsYouIsNotCutByTheLimit(t *testing.T) {
	g := newMorningGitHub(t)
	g.graphql = pullsBody(4,
		ghPull(1, "o/r", "a", "PENDING", "", "MERGEABLE", "BLOCKED"),
		ghPull(2, "o/r", "b", "PENDING", "", "MERGEABLE", "BLOCKED"),
		ghPull(3, "o/r", "c", "PENDING", "", "MERGEABLE", "BLOCKED"),
		ghPull(4, "o/r", "d", "FAILURE", "", "MERGEABLE", "BLOCKED"))
	yours := listOf(t, g.page(map[string]any{"limit": 2}), "yours")
	if got := cells(t, yours, "#"); !slices.Equal(got, []string{"4", "1"}) || yours.Total != 4 {
		t.Errorf("rows = %v of %d, want the red one first and four in all", got, yours.Total)
	}
	if got := g.query["first"]; got != 30.0 {
		t.Errorf("asked for %v, want 30", got)
	}
	g = newMorningGitHub(t)
	if g.page(map[string]any{"limit": 80}); g.query["first"] != 80.0 {
		t.Errorf("asked for %v, want a page of 80 to be read whole", g.query["first"])
	}
}

// An archived repository's pull request can be neither merged nor pushed to, as
// the searches of the page leave archived ones out.
func TestAPullRequestOfAnArchivedRepositoryIsLeftOut(t *testing.T) {
	g := newMorningGitHub(t)
	archived := ghPull(5, "x/old", "never merged", "FAILURE", "", "CONFLICTING", "DIRTY")
	archived["repository"] = map[string]any{"nameWithOwner": "x/old", "isArchived": true}
	g.graphql = pullsBody(2, archived, ghPull(1, "o/r", "a", "PENDING", "", "MERGEABLE", "BLOCKED"))
	if yours := listOf(t, g.page(nil), "yours"); !slices.Equal(cells(t, yours, "#"), []string{"1"}) || yours.Total != 1 {
		t.Errorf("rows = %v of %d", cells(t, yours, "#"), yours.Total)
	}
}

// A fine-grained token cannot be given access to checks, so on a private
// repository GitHub answers null for them, with an error naming the field, and
// everything else about the pull request. The column says it, and the note why;
// neither changes the page's colour, since no setting of the token would.
func TestChecksTheTokenMayNotReadCostTheirColumnAlone(t *testing.T) {
	g := newMorningGitHub(t)
	body := map[string]any{
		"data": viewerWith(2,
			ghPull(41, "o/r", "retry the upload", "", "APPROVED", "MERGEABLE", "UNSTABLE"),
			ghPull(44, "x/y", "a newer linter", "SUCCESS", "APPROVED", "MERGEABLE", "CLEAN")),
		// The shape GitHub gives a field it withholds: the null's own path, and a
		// type (docs.github.com/en/graphql/guides/forming-calls-with-graphql, and
		// github.com/orgs/community/discussions/111324 for this field).
		"errors": []any{map[string]any{"type": "FORBIDDEN",
			"path":    []any{"viewer", "pullRequests", "nodes", 0, "statusCheckRollup"},
			"message": "Resource not accessible by personal access token"}},
	}
	g.graphql = mustJSON(body)
	page := g.page(nil)
	yours := listOf(t, page, "yours")
	if got := cells(t, yours, "Checks"); !slices.Equal(got, []string{"passed", "could not be read"}) {
		t.Errorf("Checks = %q", got)
	}
	if got := cells(t, yours, "Merge"); !slices.Equal(got, []string{"ready", "mergeable"}) {
		t.Errorf("Merge = %q: the rest of the row was read", got)
	}
	if len(yours.Warnings) != 1 || !yours.Warnings[0].Advisory || yours.Warnings[0].Hint == "" ||
		!strings.Contains(yours.Warnings[0].Message, "Resource not accessible by personal access token") {
		t.Errorf("warnings = %+v, want one advisory note with GitHub's reason", yours.Warnings)
	}
	if status := statusOf(t, page); strings.Contains(status, "could not") {
		t.Errorf("status = %q: a permission nobody can give the token is no warning", status)
	}
	summary := sectionOf(t, page, "summary").View.(view.KeyValue)
	if line := lineOf(t, summary, "my PRs"); line.Value != "1 ready (checks of 1 unread)" {
		t.Errorf("my PRs = %q: one that may be red is in no count, and the line says so", line.Value)
	}
	if red, counted := summary.Numbers["my_red"]; counted {
		t.Errorf("my_red = %v of checks that were not read", red)
	}
}

// An organization that wants its single sign-on hides a pull request whole: the
// node is null. The rest is read, and how many are missing is said.
func TestAPullRequestGitHubHidesIsCounted(t *testing.T) {
	g := newMorningGitHub(t)
	body := map[string]any{"data": viewerWith(2, nil, ghPull(44, "x/y", "a newer linter", "SUCCESS", "", "MERGEABLE", "CLEAN")),
		"errors": []any{map[string]any{"type": "FORBIDDEN", "path": []any{"viewer", "pullRequests", "nodes", 0},
			"message": "Resource protected by organization SAML enforcement."}}}
	g.graphql = mustJSON(body)
	page := g.page(nil)
	yours := listOf(t, page, "yours")
	if got := cells(t, yours, "#"); !slices.Equal(got, []string{"44"}) {
		t.Errorf("rows = %v", got)
	}
	if line := lineOf(t, sectionOf(t, page, "summary").View.(view.KeyValue), "my PRs"); line.Value != "1 ready (1 of 2 read)" {
		t.Errorf("my PRs = %q", line.Value)
	}
	if len(yours.Warnings) != 1 || !yours.Warnings[0].Advisory ||
		!strings.HasPrefix(yours.Warnings[0].Message, "1 of your pull requests could not be read: Resource protected") {
		t.Errorf("warnings = %+v", yours.Warnings)
	}
}

// A GitHub Enterprise Server older than a field the query names refuses it
// whole, one behind a proxy may have no GraphQL API to reach, and a budget may
// be spent. The page is then what it is without the query, account included, and
// says what is missing without a colour: none of it is a person's to repair.
func TestAPageWhoseQueryIsRefusedKeepsTheRest(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		body    string
		remains string
		message string
	}{
		// What api.github.com answers a field it does not have.
		"an unknown field": {status: 200, message: "Field 'mergeStateStatus' doesn't exist on type 'PullRequest'",
			body: `{"errors":[{"path":["query","viewer","pullRequests","nodes","mergeStateStatus"],` +
				`"extensions":{"code":"undefinedField","typeName":"PullRequest","fieldName":"mergeStateStatus"},` +
				`"locations":[{"line":7,"column":9}],"message":"Field 'mergeStateStatus' doesn't exist on type 'PullRequest'"}]}`},
		"no such API":     {status: 404, body: `{"message":"Not Found"}`, message: "has no GraphQL API at /graphql"},
		"refused":         {status: 403, body: `{"message":"no GraphQL here"}`, message: "may not read this: no GraphQL here"},
		"a spent budget":  {status: 200, body: `{"errors":[{"message":"API rate limit exceeded"}]}`, remains: "0", message: "has spent this hour's GraphQL budget"},
		"nothing at all":  {status: 200, body: `{}`, message: "did not answer the query: no detail given"},
		"a login page":    {status: 200, body: `<html>`, message: "did not answer with the JSON expected"},
		"data that is no": {status: 200, body: `{"data":{"viewer":null}}`, message: "did not answer the query"},
	} {
		g := newMorningGitHub(t)
		g.graphqlStatus, g.graphql, g.graphqlRemains = tc.status, tc.body, tc.remains
		page := g.page(nil)
		if got := sectionIDs(page); !slices.Equal(got, []string{"summary", "branch", "review", "yours", "incidents", "assigned", "pulls", "issues", "repository"}) {
			t.Errorf("%s: sections = %v", name, got)
		}
		if account := factsOf(t, page, "summary")["account"]; account != "ann" {
			t.Errorf("%s: account = %q, want it read from the account itself", name, account)
		}
		yours := listOf(t, page, "yours")
		if len(yours.Rows) != 0 || yours.Empty != "could not be read" || len(yours.Warnings) != 1 {
			t.Fatalf("%s: yours = %+v", name, yours)
		}
		note := yours.Warnings[0]
		if !note.Advisory || !strings.Contains(note.Message, tc.message) || note.Hint == "" ||
			strings.Contains(note.Hint, "read and write") || strings.Contains(note.Hint, "re-run") {
			t.Errorf("%s: note = %+v, want it advisory and saying %q", name, note, tc.message)
		}
		if status := statusOf(t, page); strings.Contains(status, "pull requests of yours") || strings.Contains(status, "your own") {
			t.Errorf("%s: status = %q", name, status)
		}
	}
}

// A token GitHub refuses is refused for every list after, so it fails the page
// once, as it did when the account was read by itself.
func TestATokenTheQueryRefusesFailsThePage(t *testing.T) {
	g := newMorningGitHub(t)
	g.graphqlStatus, g.graphql = http.StatusUnauthorized, `{"message":"Bad credentials"}`
	_, err := run(t, "github.overview", map[string]any{"url": g.serve().URL, "token": g.token, "repo": "o/r"})
	if verr, ok := err.(*view.Error); !ok || verr.Code != "github.auth.failed" {
		t.Errorf("err = %v, want github.auth.failed", err)
	}
	if got := sorted(g.read()...); !slices.Equal(got, []string{"/graphql", "/repos/o/r"}) {
		t.Errorf("asked %v: nothing more once the token was refused", got)
	}
}

// How your pull requests stand is asked by their ids, a few to a query so that GitHub
// works on them at the same time, and every one of them once.
func TestHowYourPullRequestsStandIsAskedInAFewQueries(t *testing.T) {
	for n, want := range map[int]int{0: 0, 1: 1, 8: 8, 9: 5, 22: 8, 30: 8} {
		g := newMorningGitHub(t)
		var pulls []map[string]any
		for i := range n {
			state := "BLOCKED"
			if i%3 == 0 {
				state = "CLEAN"
			}
			pulls = append(pulls, ghPull(i+1, "o/r", "one of many", "SUCCESS", "APPROVED", "MERGEABLE", state))
		}
		g.graphql = pullsBody(n, pulls...)
		yours := listOf(t, g.page(map[string]any{"limit": 30}), "yours")
		if got := countOf(g.read(), "/graphql") - 1; got != want {
			t.Errorf("%d pull requests in %d queries, want %d", n, got, want)
		}
		if len(yours.Rows) != n {
			t.Fatalf("%d rows of %d", len(yours.Rows), n)
		}
		numbers, merge := cells(t, yours, "#"), cells(t, yours, "Merge")
		for i, number := range numbers {
			k, _ := strconv.Atoi(number)
			if ready := (k-1)%3 == 0; ready != (merge[i] == "ready") {
				t.Errorf("%d of %d: #%s is %q", i, n, number, merge[i])
			}
		}
	}
}

// A server that has the first query and refuses the second, being older than one of
// its fields, costs the page the list and nothing the first one answered. Nor is the
// page made of the pull requests of the queries that were answered: the counts would
// read as all of them.
func TestHowTheyStandBeingRefusedCostsTheListAlone(t *testing.T) {
	g := newMorningGitHub(t)
	g.standing = `{"errors":[{"message":"Field 'mergeStateStatus' doesn't exist on type 'PullRequest'"}]}`
	page := g.page(nil)
	summary := sectionOf(t, page, "summary").View.(view.KeyValue)
	if line := lineOf(t, summary, "my PRs"); line.Value != "could not be read" || line.Status != view.GradePlain {
		t.Errorf("my PRs = %+v", line)
	}
	if account := factsOf(t, page, "summary")["account"]; account != "ann" || slices.Contains(g.read(), "/user") {
		t.Errorf("account = %q, asked %v", account, g.read())
	}
	yours := listOf(t, page, "yours")
	if len(yours.Rows) != 0 || len(yours.Warnings) != 1 || !yours.Warnings[0].Advisory ||
		!strings.Contains(yours.Warnings[0].Message, "Field 'mergeStateStatus' doesn't exist") {
		t.Errorf("yours = %+v", yours)
	}
	if status := statusOf(t, page); strings.Contains(status, "could not") {
		t.Errorf("status = %q", status)
	}

	// Fewer answers than were asked for say which is which of none of them.
	g = newMorningGitHub(t)
	g.standing = `{"data":{"nodes":[]}}`
	if yours := listOf(t, g.page(nil), "yours"); len(yours.Rows) != 0 || len(yours.Warnings) != 1 {
		t.Errorf("yours = %+v", yours)
	}

	// One that is gone, or hidden, between the two is counted as one never shown.
	g = newMorningGitHub(t)
	g.standing = `{"data":{"nodes":[null]},"errors":[{"path":["nodes",0],"message":"Could not resolve to a node"}]}`
	yours = listOf(t, g.page(nil), "yours")
	if len(yours.Rows) != 0 || len(yours.Warnings) != 1 ||
		!strings.HasPrefix(yours.Warnings[0].Message, "3 of your pull requests could not be read: Could not resolve") {
		t.Errorf("yours = %+v", yours)
	}
}

// Who the token is comes with the first query, so the account costs no request of its
// own, and without a token there is nobody to ask about.
func TestTheAccountCostsNoRequestAndNobodyIsAskedAboutWithoutAToken(t *testing.T) {
	g := newMorningGitHub(t)
	if account := factsOf(t, g.page(nil), "summary")["account"]; account != "ann" {
		t.Errorf("account = %q", account)
	}
	if got := g.read(); slices.Contains(got, "/user") {
		t.Errorf("asked %v, want no account by itself", got)
	}
	g = newMorningGitHub(t)
	g.token = ""
	if page := g.page(map[string]any{"token": ""}); slices.Contains(sectionIDs(page), "yours") || slices.Contains(g.read(), "/graphql") {
		t.Errorf("sections = %v, asked %v: nobody's pull requests", sectionIDs(page), g.read())
	}
}

func countOf(paths []string, path string) int {
	n := 0
	for _, p := range paths {
		if p == path {
			n++
		}
	}
	return n
}

// The query is a read sent the way GraphQL takes one: a POST whose body is the
// plugin's own words, with the repository beside them and never in them. A GitHub Enterprise Server has it beside the
// REST API and not under it.
func TestTheQueryIsAskedWhereTheServerHasIt(t *testing.T) {
	for base, want := range map[string]string{"": "/graphql", "/api/v3": "/api/graphql", "/ghe/api/v3": "/ghe/api/graphql"} {
		var method, path, kind string
		var sent struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "graphql") {
				http.NotFound(w, r)
				return
			}
			method, path, kind = r.Method, r.URL.Path, r.Header.Get("Content-Type")
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &sent); err != nil {
				t.Errorf("sent %q: %v", body, err)
			}
			_, _ = w.Write([]byte(pullsBody(0)))
		}))
		if _, err := run(t, "github.overview", map[string]any{"url": srv.URL + base, "token": fakeToken}); err != nil {
			t.Errorf("%q: %v", base, err)
		}
		srv.Close()
		if method != http.MethodPost || path != want || kind != "application/json" {
			t.Errorf("%q: asked %s %s as %q, want POST %s", base, method, path, kind, want)
		}
		if !strings.HasPrefix(sent.Query, "query(") || strings.Contains(sent.Query, "mutation") || len(sent.Variables) != 4 || sent.Variables["named"] != false {
			t.Errorf("%q: sent %q with %v", base, sent.Query, sent.Variables)
		}
	}
}

// ghRelease is a release published that long ago, and a draft for none.
func ghRelease(tag string, ago time.Duration, pre bool) map[string]any {
	r := map[string]any{"tagName": tag, "isPrerelease": pre, "isDraft": ago == 0, "publishedAt": nil}
	if ago > 0 {
		r["publishedAt"] = before(ago)
	}
	return r
}

// releasing is a morning in a repository with those releases, and what of them GitHub
// withheld.
func releasing(t *testing.T, repository any, withheld ...map[string]any) *morningGitHub {
	g := healthyMorning(t)
	data := viewerWith(0)
	data["repository"] = repository
	g.graphql = mustJSON(map[string]any{"data": data, "errors": withheld})
	return g
}

// The latest is what GitHub calls so, and not the last thing published: a fix to an old
// line comes after the release everybody is on. A repository that has had only
// pre-releases has one of those for its latest, and the line says it is.
func TestTheLatestReleaseIsOnTheTile(t *testing.T) {
	for name, tc := range map[string]struct {
		repository any
		want       string
	}{
		"a release": {releasesOf(ghRelease("v2.1.0", 3*day+hour, false), ghRelease("v1.9.5", hour, false)), "v2.1.0, 3d ago"},
		"only pre-releases": {releasesOf(nil, ghRelease("v3", 0, false), ghRelease("v3.0.0-rc.2", 2*hour, true), ghRelease("v3.0.0-rc.1", day, true)),
			"v3.0.0-rc.2, 2h ago, pre-release"},
		"a name that is a verdict": {releasesOf(ghRelease("failed\n1", hour, false)), "failed 1, 1h ago"},
	} {
		g := releasing(t, tc.repository)
		kv := g.tile(nil)
		if line := lineOf(t, kv, "release"); line.Value != tc.want || line.Status != view.GradePlain {
			t.Errorf("%s: %+v, want %q", name, line, tc.want)
		}
		if got := g.read(); countOf(got, "/graphql") != 1 || slices.ContainsFunc(got, func(p string) bool { return strings.Contains(p, "releases") }) {
			t.Errorf("%s: asked %v, want the release in the one query", name, got)
		}
		if want := map[string]any{"first": 30.0, "owner": "o", "name": "r", "named": true}; !maps.Equal(g.query, want) {
			t.Errorf("%s: asked with %v, want %v", name, g.query, want)
		}
	}
	for name, repository := range map[string]any{"nothing released": releasesOf(nil), "a draft alone": releasesOf(nil, ghRelease("v1", 0, false))} {
		if kv := releasing(t, repository).tile(nil); has(kv, "release") {
			t.Errorf("%s has a line: %q", name, lines(kv))
		}
	}
}

// Contents is the code of a private repository, which nobody gives a dashboard's token
// to see one line. So the line says it is not known, which is not that there is none,
// and nothing turns yellow; the page says what it takes. The error is the release's and
// no reason for what is missing of the pull requests.
func TestAReleaseTheTokenMayNotReadIsSaidWithoutAColour(t *testing.T) {
	const why = "Resource not accessible by personal access token"
	refusal := func(path ...any) map[string]any {
		return map[string]any{"type": "FORBIDDEN", "path": path, "message": why}
	}
	for name, g := range map[string]*morningGitHub{
		"the releases":   releasing(t, map[string]any{"latestRelease": nil, "releases": nil}, refusal("repository", "latestRelease"), refusal("repository", "releases")),
		"the repository": releasing(t, nil, refusal("repository")),
	} {
		kv := g.tile(nil)
		if line := lineOf(t, kv, "release"); line.Value != "could not be read" || line.Status != view.GradePlain {
			t.Errorf("%s: %+v", name, line)
		}
		if status := lineOf(t, kv, "status").Value; status != "ok" {
			t.Errorf("%s: status = %q", name, status)
		}
		page := g.page(nil)
		if len(page.Warnings) != 1 || !page.Warnings[0].Advisory || !strings.Contains(page.Warnings[0].Message, why) || !strings.Contains(page.Warnings[0].Hint, "Contents") {
			t.Errorf("%s: warnings = %+v", name, page.Warnings)
		}
	}

	g := newMorningGitHub(t)
	data := viewerWith(1, nil)
	data["repository"] = nil
	g.graphql = mustJSON(map[string]any{"data": data, "errors": []any{refusal("repository"),
		map[string]any{"path": []any{"viewer", "pullRequests", "nodes", 0}, "message": "SAML enforcement"}}})
	if notes := listOf(t, g.page(nil), "yours").Warnings; len(notes) != 1 || !strings.HasSuffix(notes[0].Message, "SAML enforcement") {
		t.Errorf("notes on the pull requests = %+v", notes)
	}
}

// Without a repository there is none whose release to ask for, and without a token there
// is no query to ask it in.
func TestTheReleaseIsOfARepositoryAndNeedsAToken(t *testing.T) {
	g := releasing(t, nil)
	if kv := g.tile(map[string]any{"repo": ""}); has(kv, "release") || g.query["named"] != false {
		t.Errorf("no repository: %q, asked with %v", lines(kv), g.query)
	}
	g = healthyMorning(t)
	g.token = ""
	if kv := g.tile(map[string]any{"token": ""}); has(kv, "release") {
		t.Errorf("no token: %q", lines(kv))
	}
}

// What a token is told to be given is what GitHub's own table wants of that address. A
// repository may be called as one of its parts is.
func TestARefusalNamesThePermissionItsAddressNeeds(t *testing.T) {
	for path, want := range map[string]string{
		"/repos/o/r/releases":                 "Contents",
		"/repos/o/r/releases/latest":          "Contents",
		"/api/v3/repos/o/r/commits/tags%2Fv1": "Contents",
		"/repos/o/r/actions/runs/1/jobs":      "Actions",
		"/repos/o/r/issues/4/comments":        "Issues",
		"/repos/o/r/pulls/4/reviews":          "Pull requests",
		"/repos/releases/issues/pulls/1":      "Pull requests",
		"/repos/o/releases":                   "Metadata, Issues, Pull requests and Actions, and to Contents for the releases,",
		"/search/issues":                      "Metadata, Issues, Pull requests and Actions, and to Contents for the releases,",
		"/user/repos":                         "Metadata, Issues, Pull requests and Actions, and to Contents for the releases,",
	} {
		if got := permissionFor(path); got != want {
			t.Errorf("%s needs %q, want %q", path, got, want)
		}
	}
	g := newMorningGitHub(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Resource not accessible by personal access token"}`))
	}))
	t.Cleanup(srv.Close)
	_, err := run(t, "github.release.list", map[string]any{"url": srv.URL, "token": g.token, "repo": "o/r"})
	if ve := view.AsError(err, "x"); ve == nil || ve.Code != "github.denied" || !strings.Contains(ve.Hint, "read access to Contents on this repository") {
		t.Errorf("a refused list of releases: %+v", ve)
	}
}
