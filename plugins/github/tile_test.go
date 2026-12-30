package main

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The overview without `detail` is a dashboard tile, about thirty-six columns
// wide and cut from the bottom: every line of it is held here, on the morning
// that needs somebody and on the one that does not.

const (
	day  = 24 * time.Hour
	hour = time.Hour + 5*time.Minute
)

// before is a moment d ago as GitHub writes one. The tile says how far a thing
// is and never when, so its fixtures are set from now.
func before(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }

func openedBefore(issue map[string]any, d time.Duration) map[string]any {
	issue["created_at"] = before(d)
	return issue
}

// tile is the overview of o/r as a dashboard shows it, the inputs given laid
// over ann's token and the repository.
func (g *morningGitHub) tile(inputs map[string]any) view.KeyValue {
	g.t.Helper()
	in := map[string]any{"url": g.serve().URL, "token": g.token, "repo": "o/r"}
	maps.Copy(in, inputs)
	v, err := run(g.t, "github.overview", in)
	if err != nil {
		g.t.Fatal(err)
	}
	kv, ok := v.(view.KeyValue)
	if !ok {
		g.t.Fatalf("the tile is a %T, want lines", v)
	}
	return kv
}

// lines is a tile as a person reads it, each line with the word it declares.
func lines(kv view.KeyValue) []string {
	out := make([]string, 0, len(kv.Pairs))
	for _, p := range kv.Pairs {
		out = append(out, strings.TrimSuffix(p.Key+": "+p.Value+" ["+string(p.Status)+"]", " []"))
	}
	return out
}

func lineOf(t *testing.T, kv view.KeyValue, key string) view.Pair {
	t.Helper()
	at := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == key })
	if at < 0 {
		t.Fatalf("no line %q in %q", key, lines(kv))
	}
	return kv.Pairs[at]
}

func has(kv view.KeyValue, key string) bool {
	return slices.ContainsFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == key })
}

func wantLines(t *testing.T, name string, kv view.KeyValue, want ...string) {
	t.Helper()
	if got := lines(kv); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %s\nwant %s", name, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

func brokenMorning(t *testing.T) *morningGitHub {
	g := newMorningGitHub(t)
	g.routes["/repos/o/r/actions/runs"] = runsBody(
		ghRun(34, 1, "ci", "failure", before(3*hour)),
		ghRun(33, 2, "lint", "failure", before(3*hour)),
		ghRun(32, 1, "ci", "failure", before(2*day+hour)),
		ghRun(31, 1, "ci", "success", before(3*day)),
		ghRun(30, 2, "lint", "success", before(3*day)))
	g.searches[reviewQ] = searchBody(2, openedBefore(ghIssue(12, "x/y", "bump the chart"), 3*day+hour))
	g.searches[incidentsQ] = searchBody(1, openedBefore(ghIssue(9, "o/r", "Failover is\nstuck"), 2*day+hour))
	g.graphql = pullsBody(3,
		ghPull(41, "o/r", "retry the upload", "FAILURE", "APPROVED", "MERGEABLE", "UNSTABLE"),
		ghPull(12, "x/y", "tabs", "SUCCESS", "REVIEW_REQUIRED", "CONFLICTING", "DIRTY"),
		ghPull(44, "o/r", "a newer linter", "SUCCESS", "APPROVED", "MERGEABLE", "CLEAN"))
	return g
}

func healthyMorning(t *testing.T) *morningGitHub {
	g := newMorningGitHub(t)
	g.routes["/repos/o/r/actions/runs"] = runsBody(ghRun(34, 1, "ci", "success", before(3*hour)))
	g.routes["/repos/o/r"] = `{"full_name":"o/r","default_branch":"main","open_issues_count":0}`
	for _, q := range []string{reviewQ, assignedQ, incidentsQ, openPRsQ} {
		g.searches[q] = searchBody(0)
	}
	g.graphql = pullsBody(0)
	return g
}

// What a maintainer opens the day with, in the order they would act on it.
func TestTheTileAnswersWhatToDoFirst(t *testing.T) {
	kv := brokenMorning(t).tile(nil)
	wantLines(t, "a broken morning", kv,
		"status: fail — main is red [fail]",
		"main: lint red 3h, ci red 2d [fail]",
		"reviews: 2, oldest 3d",
		"my PRs: 1 conflict, 1 red, 1 ready [plain]",
		"incidents: 1 open, 2d — Failover is stuck [warn]",
		"assigned: 1 issue",
		"open: 3 pull requests, 2 issues")
	if got := lineOf(t, kv, "assigned"); got.Figure != "assigned" {
		t.Errorf("assigned names the figure %q", got.Figure)
	}
	want := map[string]float64{"red_workflows": 2, "reviews": 2, "my_open": 3, "my_conflicts": 1, "my_red": 1, "my_ready": 1,
		"incidents": 1, "assigned": 1, "open_pulls": 3, "open_issues": 2}
	for name, n := range want {
		if kv.Numbers[name] != n {
			t.Errorf("%s = %v, want %v", name, kv.Numbers[name], n)
		}
	}
	for name, d := range map[string]time.Duration{"red_age_seconds": 2*day + hour, "oldest_review_age_seconds": 3*day + hour} {
		if got := kv.Numbers[name]; got < d.Seconds() || got > d.Seconds()+60 {
			t.Errorf("%s = %v, want about %v", name, got, d.Seconds())
		}
	}
}

// A morning with nothing to do is three short lines and no colour but green: a
// line with nothing to say is left out, and the budget is one of them.
func TestAQuietMorningIsShortAndGreen(t *testing.T) {
	kv := healthyMorning(t).tile(nil)
	wantLines(t, "a quiet morning", kv, "status: ok [ok]", "main: ok [ok]", "reviews: none")
	for _, name := range []string{"red_workflows", "reviews", "incidents", "assigned", "my_open", "open_pulls", "open_issues"} {
		if n, read := kv.Numbers[name]; !read || n != 0 {
			t.Errorf("%s = %v, %v: want a zero, which is not an answer that could not be read", name, n, read)
		}
	}
	if len(kv.Warnings) != 0 {
		t.Errorf("warnings = %v", kv.Warnings)
	}
}

// What waits on you is the day's work and not something broken: a tile that is
// amber every morning somebody asked for a review is one nobody reads.
func TestYourWorkNeverColoursTheTile(t *testing.T) {
	g := brokenMorning(t)
	g.routes["/repos/o/r/actions/runs"] = runsBody(ghRun(34, 1, "ci", "success", before(3*hour)))
	g.searches[incidentsQ] = searchBody(0)
	kv := g.tile(nil)
	if status := lineOf(t, kv, "status"); status.Status != view.GradeOK || status.Value != "ok" {
		t.Errorf("status = %+v over reviews, your own pull requests and an issue", status)
	}
	for _, key := range []string{"reviews", "my PRs", "assigned"} {
		if got := lineOf(t, kv, key).Status; got != "" && got != view.GradePlain {
			t.Errorf("%s is graded %q", key, got)
		}
	}
}

// The branch's line says which workflow and since when, the one that broke last
// first, and stops at three: the page has them all.
func TestTheBranchLineNamesWhatIsRed(t *testing.T) {
	red := func(id, workflow int, name string, d time.Duration) map[string]any {
		return ghRun(id, workflow, name, "failure", before(d))
	}
	for name, tc := range map[string]struct {
		body string
		want string
	}{
		"one":      {runsBody(red(9, 1, "ci", 2*day+hour)), "main: ci red 2d [fail]"},
		"a streak": {mustJSON(map[string]any{"total_count": 80, "workflow_runs": []any{red(9, 1, "ci", 5*day+hour)}}), "main: ci red at least 5d [fail]"},
		"five": {runsBody(red(9, 1, "a", hour), red(8, 2, "b", 2*hour), red(7, 3, "c", 3*hour), red(6, 4, "d", 4*hour), red(5, 5, "e", 5*hour)),
			"main: a red 1h, b red 2h, c red 3h, 2 more [fail]"},
		"a long name": {runsBody(red(9, 1, "Continuous integration on every platform", 2*day+hour)), "main: Continuous inte… red 2d [fail]"},
		"none ran":    {runsBody(), "main: no finished run [plain]"},
		"all passed":  {runsBody(ghRun(9, 1, "ci", "success", before(hour))), "main: ok [ok]"},
	} {
		g := healthyMorning(t)
		g.routes["/repos/o/r/actions/runs"] = tc.body
		if got := lines(g.tile(nil))[1]; got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// The branch's line is keyed by the branch, whose name is a person's to choose:
// one named as another line is would be read for it, and a long one would leave
// the values no room.
func TestTheBranchLineIsNamedForTheBranch(t *testing.T) {
	for branch, want := range map[string]string{"main": "main", "trunk": "trunk", "status": "branch", "Reviews": "branch",
		"release/2026.12-lts": "release/202…"} {
		g := healthyMorning(t)
		g.routes["/repos/o/r"] = `{"full_name":"o/r","default_branch":"` + branch + `"}`
		if got := g.tile(nil).Pairs[1].Key; got != want {
			t.Errorf("%s: the line is keyed %q, want %q", branch, got, want)
		}
	}
}

func TestTheReviewsLineSaysHowOldTheOldestIs(t *testing.T) {
	for _, tc := range []struct {
		body, want string
	}{
		{searchBody(0), "reviews: none"},
		{searchBody(1, openedBefore(ghIssue(7, "o/r", "a"), 5*day+hour)), "reviews: 1, 5d old"},
		{searchBody(40, openedBefore(ghIssue(7, "o/r", "a"), 90*day)), "reviews: 40, oldest 13w"},
		// A clock behind GitHub's makes a review opened a moment ago one of the future.
		{searchBody(1, openedBefore(ghIssue(7, "o/r", "a"), -time.Minute)), "reviews: 1, 1s old"},
	} {
		g := healthyMorning(t)
		g.searches[reviewQ] = tc.body
		if got := lines(g.tile(nil))[2]; got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

// Of your own pull requests the tile counts the ones that need you, each once,
// and says how many are open where none does.
func TestTheLineOfYourPullRequestsCountsWhatNeedsYou(t *testing.T) {
	waiting := ghPull(1, "o/r", "a", "PENDING", "REVIEW_REQUIRED", "MERGEABLE", "BLOCKED")
	red := ghPull(2, "o/r", "b", "FAILURE", "", "MERGEABLE", "UNSTABLE")
	redConflict := ghPull(3, "o/r", "c", "FAILURE", "", "CONFLICTING", "DIRTY")
	for name, tc := range map[string]struct {
		body, want string
	}{
		"none open":        {pullsBody(0), ""},
		"none needs you":   {pullsBody(1, waiting), "my PRs: 1 open [plain]"},
		"counted once":     {pullsBody(3, waiting, red, redConflict), "my PRs: 1 conflict, 1 red [plain]"},
		"two of a kind":    {pullsBody(2, redConflict, redConflict), "my PRs: 2 conflicts [plain]"},
		"more than read":   {pullsBody(42, waiting, red), "my PRs: 1 red (2 of 42 read) [plain]"},
		"none of the read": {pullsBody(42, waiting), "my PRs: 42 open (1 of 42 read) [plain]"},
	} {
		g := healthyMorning(t)
		g.graphql = tc.body
		kv := g.tile(nil)
		got := ""
		if has(kv, "my PRs") {
			got = lines(view.KeyValue{Pairs: []view.Pair{lineOf(t, kv, "my PRs")}})[0]
		}
		if got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		if status := lineOf(t, kv, "status"); status.Value != "ok" {
			t.Errorf("%s: status = %q", name, status.Value)
		}
	}
}

// An open incident is something to act on wherever the branch stands, and the
// line has its age and what it is; of several, the newest.
func TestAnOpenIncidentWarnsAndNamesItself(t *testing.T) {
	g := healthyMorning(t)
	g.searches[incidentsQ] = searchBody(3, openedBefore(ghIssue(9, "o/r", "ok so the database is down"), 2*hour))
	kv := g.tile(nil)
	wantLines(t, "three incidents", kv, "status: warn — 3 open incidents [warn]", "main: ok [ok]", "reviews: none",
		"incidents: 3 open, newest 2h — ok so the database is down [warn]")
}

// What is left of the hour's budget changes nothing a person does until it is
// nearly spent: at a tenth it is left out, under it the line says it and warns.
func TestTheBudgetIsSaidOnlyWhenNearlySpent(t *testing.T) {
	budget := func(limit, left string) string {
		return `{"resources":{"core":{"limit":` + limit + `,"remaining":` + left + `,"reset":1800000000}}}`
	}
	for _, tc := range []struct {
		limit, left string
		said        bool
	}{{"5000", "4990", false}, {"5000", "500", false}, {"5000", "499", true}, {"60", "6", false}, {"60", "5", true}, {"0", "0", false}} {
		g := healthyMorning(t)
		g.routes["/rate_limit"] = budget(tc.limit, tc.left)
		for name, kv := range map[string]view.KeyValue{"tile": g.tile(nil),
			"page": sectionOf(t, g.page(nil), "summary").View.(view.KeyValue)} {
			if has(kv, "requests") != tc.said {
				t.Errorf("%s of %s left, %s: said = %v, want %v", tc.left, tc.limit, name, has(kv, "requests"), tc.said)
				continue
			}
			if !tc.said {
				if status := lineOf(t, kv, "status"); status.Status != view.GradeOK {
					t.Errorf("%s of %s left, %s: status = %q", tc.left, tc.limit, name, status.Value)
				}
				continue
			}
			line := lineOf(t, kv, "requests")
			if line.Status != view.GradeWarn || line.Value != tc.left+" of "+tc.limit+" left, back to full at 2027-01-15T08:00:00Z" ||
				line.Figure != "requests_left" || kv.Numbers["requests_left"] == 0 {
				t.Errorf("%s: requests = %+v, numbers %v", name, line, kv.Numbers)
			}
			if status := lineOf(t, kv, "status"); status.Value != "warn — the request budget is nearly spent" {
				t.Errorf("%s: status = %q", name, status.Value)
			}
		}
	}
}

// A GitHub Enterprise Server with rate limiting off has no budget to say; any
// other refusal is one, and is said.
func TestABudgetThatCouldNotBeReadIsSaid(t *testing.T) {
	g := healthyMorning(t)
	delete(g.routes, "/rate_limit")
	if kv := g.tile(nil); has(kv, "requests") || lineOf(t, kv, "status").Value != "ok" {
		t.Errorf("a server without a budget: %q", lines(kv))
	}
	g = healthyMorning(t)
	g.routes["/rate_limit"] = `<html>`
	if kv := g.tile(nil); !strings.HasPrefix(lineOf(t, kv, "requests").Value, "could not be read") ||
		lineOf(t, kv, "status").Value != "warn — requests could not be read" {
		t.Errorf("a budget that did not answer: %q", lines(kv))
	}
}

// What could not be read is said on its own line with the reason, and the first
// line names every such line, never ok; trouble that was read still comes first.
func TestALineThatCouldNotBeReadIsNeverOK(t *testing.T) {
	g := healthyMorning(t)
	g.refused[reviewQ], g.refused[assignedQ] = true, true
	kv := g.tile(nil)
	wantLines(t, "two refused lists", kv, "status: warn — reviews, assigned could not be read [warn]", "main: ok [ok]",
		"reviews: could not be read — the token may not read this: Resource not accessible by personal access token",
		"assigned: could not be read — the token may not read this: Resource not accessible by personal access token")
	if _, counted := kv.Numbers["reviews"]; counted {
		t.Errorf("numbers = %v: a count of what was not read", kv.Numbers)
	}

	g = brokenMorning(t)
	g.refused[reviewQ] = true
	if status := lineOf(t, g.tile(nil), "status"); status.Value != "fail — main is red" {
		t.Errorf("status = %q, want what is broken before what is missing", status.Value)
	}

	g = healthyMorning(t)
	g.refused[openPRsQ] = true
	wantLines(t, "pull requests refused", g.tile(nil), "status: warn — open could not be read [warn]", "main: ok [ok]", "reviews: none",
		"open: could not be read — the token may not read this: Resource not accessible by personal access token")

	g = healthyMorning(t)
	delete(g.routes, "/repos/o/r/actions/runs")
	if kv := g.tile(nil); !strings.HasPrefix(lineOf(t, kv, "main").Value, "could not be read — ") ||
		lineOf(t, kv, "status").Value != "warn — main could not be read" {
		t.Errorf("runs refused: %q", lines(kv))
	}

	g = healthyMorning(t)
	delete(g.routes, "/repos/o/r")
	if kv := g.tile(nil); !strings.HasPrefix(lineOf(t, kv, "repository").Value, "could not be read — ") ||
		lineOf(t, kv, "status").Value != "warn — repository could not be read" {
		t.Errorf("repository refused: %q", lines(kv))
	}
}

// A server that refuses the query keeps a tile that is what it was without it,
// and the lines of your pull requests and of the release say so in no colour: an
// older GitHub Enterprise Server refuses it at every refresh, and nobody can repair that.
func TestATileWhoseQueryIsRefusedStaysGreen(t *testing.T) {
	g := healthyMorning(t)
	g.graphql = `{"errors":[{"message":"Field 'mergeStateStatus' doesn't exist on type 'PullRequest'"}]}`
	wantLines(t, "a refused query", g.tile(nil), "status: ok [ok]", "main: ok [ok]", "reviews: none",
		"my PRs: could not be read [plain]", "release: could not be read [plain]")
}

// An archived repository is a state somebody chose: said, and nothing to act on.
func TestAnArchivedRepositoryIsSaidWithoutAColour(t *testing.T) {
	g := healthyMorning(t)
	g.routes["/repos/o/r"] = `{"full_name":"o/r","default_branch":"main","archived":true}`
	wantLines(t, "archived", g.tile(nil), "status: ok [ok]", "main: ok [ok]", "repository: archived [plain]", "reviews: none")
	if facts := factsOf(t, g.page(nil), "repository"); facts["archived"] != "yes" {
		t.Errorf("facts = %v", facts)
	}
}

// A tile is read again every five minutes for as long as a dashboard is open, so
// it asks for the counts and the one row each line names: two requests of the
// hour's budget, a query, and four of the thirty searches a minute. Without a
// token there are ten a minute, and two of them are spent; without a repository
// nothing is asked of one.
func TestTheTileAsksForNoMoreThanItShows(t *testing.T) {
	g := newMorningGitHub(t)
	g.tile(nil)
	if got := g.searched(); !slices.Equal(got, sorted(reviewQ, incidentsQ, assignedQ, openPRsQ)) {
		t.Errorf("searched %q", got)
	}
	for _, q := range g.queries() {
		if q.Get("per_page") != "1" {
			t.Errorf("%q asked for %s rows", q.Get("q"), q.Get("per_page"))
		}
	}
	// Four queries: which pull requests ann has open, and how each of the three stands.
	want := []string{"/graphql", "/graphql", "/graphql", "/graphql", "/rate_limit", "/repos/o/r", "/repos/o/r/actions/runs",
		"/search/issues", "/search/issues", "/search/issues", "/search/issues"}
	if got := sorted(g.read()...); !slices.Equal(got, want) {
		t.Errorf("asked %v\nwant  %v", got, want)
	}

	g = newMorningGitHub(t)
	g.token = ""
	g.tile(nil)
	want = []string{"/rate_limit", "/repos/o/r", "/repos/o/r/actions/runs", "/search/issues", "/search/issues"}
	if got := sorted(g.read()...); !slices.Equal(got, want) || !slices.Equal(g.searched(), sorted(incidentsQ, openPRsQ)) {
		t.Errorf("without a token: asked %v, searched %q", got, g.searched())
	}

	g = newMorningGitHub(t)
	if kv := g.tile(map[string]any{"repo": ""}); has(kv, "open") || !slices.Equal(g.searched(), sorted(reviewQ, assignedQ)) {
		t.Errorf("without a repository: %q, searched %q", lines(kv), g.searched())
	}
}

// inRounds is what each request of a page waits for when the page is to be read in
// rounds of these sizes: the last of its round. One request made after another, where
// the two could have been made together, would wait for good.
func inRounds(t *testing.T, sizes ...int) func() {
	t.Helper()
	var mu sync.Mutex
	arrived, full := 0, make([]chan struct{}, len(sizes))
	for i := range full {
		full[i] = make(chan struct{})
	}
	return func() {
		mu.Lock()
		arrived++
		round, upTo := 0, 0
		for ; round < len(sizes); round++ {
			if upTo += sizes[round]; arrived <= upTo {
				break
			}
		}
		if round == len(sizes) {
			mu.Unlock()
			t.Errorf("request %d of a page of %v", arrived, sizes)
			return
		}
		if arrived == upTo {
			close(full[round])
		}
		mu.Unlock()
		select {
		case <-full[round]:
		case <-time.After(20 * time.Second):
			t.Errorf("a request of round %d waited for one that was not made beside it", round+1)
		}
	}
}

// Nearly all a page takes is GitHub's time over each answer, so nothing waits for a
// request it does not need the answer of: the token's account and the repository are
// one round, and everything else is the next. The lines are the same, in the same
// order, whichever is answered first.
func TestAPageIsReadInTwoRounds(t *testing.T) {
	want := newMorningGitHub(t)
	g := newMorningGitHub(t)
	// The runs, four searches, three pull requests of ann's and the budget.
	g.arrive = inRounds(t, 2, 9)
	if got := g.tile(nil); !slices.Equal(lines(got), lines(want.tile(nil))) {
		t.Errorf("read in rounds: %q", lines(got))
	}
	g = newMorningGitHub(t)
	// The recent issues are the page's own.
	g.arrive = inRounds(t, 2, 10)
	if got := sectionIDs(g.page(nil)); !slices.Equal(got, sectionIDs(want.page(nil))) {
		t.Errorf("read in rounds: %q", got)
	}
}

// Without a token nobody is asked about, and the tile says what is open in the
// repository and what a token would add.
func TestATileWithoutATokenSaysWhatOneAdds(t *testing.T) {
	g := healthyMorning(t)
	g.token = ""
	wantLines(t, "anonymous", g.tile(map[string]any{"token": ""}), "status: ok [ok]", "main: ok [ok]",
		"account: anonymous, sign in to see what waits on you [plain]")

	g.searches[openPRsQ] = searchBody(1, ghIssue(7, "o/r", "fix the probe"))
	g.routes["/repos/o/r"] = `{"full_name":"o/r","default_branch":"main","open_issues_count":1}`
	wantLines(t, "anonymous, one open", g.tile(map[string]any{"token": ""}), "status: ok [ok]", "main: ok [ok]",
		"open: 1 pull request, 0 issues", "account: anonymous, sign in to see what waits on you [plain]")
}

// A name, a title and a branch are other people's text, and one that begins with
// a word rta grades by is still a name.
func TestAnAccountIsNotGradedByItsName(t *testing.T) {
	g := healthyMorning(t)
	g.graphqlStatus, g.graphql = http.StatusOK, strings.Replace(pullsBody(0), `"ann"`, `"failed-again"`, 1)
	account := lineOf(t, sectionOf(t, g.page(nil), "summary").View.(view.KeyValue), "account")
	if account.Value != "failed-again" || account.Status != view.GradePlain {
		t.Errorf("account = %+v, want it plain", account)
	}
}
