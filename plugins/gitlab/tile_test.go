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

// before is a moment d ago as GitLab writes one. The tile says how far a thing is
// and never when, so its fixtures are set from now.
func before(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }

func openedBefore(issue map[string]any, d time.Duration) map[string]any {
	issue["created_at"] = before(d)
	return issue
}

func waitingFor(d time.Duration, iid int, title string) map[string]any {
	mr := gqlMR(iid, "g/p", title, false)
	mr["createdAt"] = before(d)
	return mr
}

// tile is the overview of g/p as a dashboard shows it, the inputs given laid over
// ann's token and the project.
func (g *morningGitLab) tile(inputs map[string]any) view.KeyValue {
	g.t.Helper()
	in := map[string]any{"url": g.serve().URL + "/api/v4", "token": g.token, "project": "g/p"}
	maps.Copy(in, inputs)
	v, err := run(g.t, "gitlab.overview", in)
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

func has(kv view.KeyValue, key string) bool {
	return slices.ContainsFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == key })
}

func wantLines(t *testing.T, name string, kv view.KeyValue, want ...string) {
	t.Helper()
	if got := lines(kv); !slices.Equal(got, want) {
		t.Errorf("%s:\n got %s\nwant %s", name, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

func brokenMorning(t *testing.T) *morningGitLab {
	g := newMorningGitLab(t)
	g.routes[pipelinesKey] = reply{body: pipelinesBody(
		glPipeline(44, "running", before(time.Minute)),
		glPipeline(43, "failed", before(3*hour)),
		glPipeline(42, "failed", before(2*day+hour)),
		glPipeline(41, "success", before(3*day))), next: true}
	g.routes[graphqlKey] = reply{body: youBody(2, []map[string]any{waitingFor(3*day+hour, 12, "bump the chart")}, 3,
		gqlOwn(41, "g/p", "retry the upload", "FAILED", "CI_MUST_PASS", "APPROVED"),
		gqlOwn(12, "x/y", "tabs", "SUCCESS", "CONFLICT", "UNREVIEWED"),
		gqlOwn(44, "g/p", "a newer linter", "SUCCESS", "MERGEABLE", "APPROVED"))}
	g.routes[incidentsKey] = reply{body: listBody(openedBefore(glIssue(9, "g/p", "Failover is\nstuck"), 2*day+hour)), total: "1"}
	return g
}

// What a maintainer opens the day with, in the order they would act on it.
func TestTheTileAnswersWhatToDoFirst(t *testing.T) {
	kv := brokenMorning(t).tile(nil)
	wantLines(t, "a broken morning", kv,
		"status: fail — main is red [fail]",
		"main: red 2d, since #42 [fail]",
		"reviews: 2, oldest 3d",
		"my MRs: 1 conflict, 1 red, 1 ready [plain]",
		"incidents: 1 open, 2d — Failover is stuck [warn]",
		"assigned: 1 issue",
		"open: 2 merge requests, 4 issues")
	if got := lineOf(t, kv, "assigned"); got.Figure != "assigned" {
		t.Errorf("assigned names the figure %q", got.Figure)
	}
	want := map[string]float64{"reviews": 2, "my_open": 3, "my_conflicts": 1, "my_red": 1, "my_ready": 1, "incidents": 1, "assigned": 1,
		"open_mrs": 2, "open_issues": 4}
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
// line with nothing to say is left out.
func TestAQuietMorningIsShortAndGreen(t *testing.T) {
	kv := healthyMorning(t).tile(nil)
	wantLines(t, "a quiet morning", kv, "status: ok [ok]", "main: ok [ok]", "reviews: none")
	for _, name := range []string{"reviews", "incidents", "assigned", "my_open", "open_mrs", "open_issues"} {
		if n, read := kv.Numbers[name]; !read || n != 0 {
			t.Errorf("%s = %v, %v: want a zero, which is not an answer that could not be read", name, n, read)
		}
	}
	if red, counted := kv.Numbers["red_age_seconds"]; counted {
		t.Errorf("red_age_seconds = %v of a branch that is not red", red)
	}
	if len(kv.Warnings) != 0 {
		t.Errorf("warnings = %v", kv.Warnings)
	}
}

// What waits on you is the day's work and not something broken: a tile that is
// amber every morning somebody asked for a review is one nobody reads.
func TestYourWorkNeverColoursTheTile(t *testing.T) {
	g := brokenMorning(t)
	g.routes[pipelinesKey] = reply{body: pipelinesBody(glPipeline(42, "success", before(3*hour)))}
	g.routes[incidentsKey] = reply{body: `[]`, total: "0"}
	kv := g.tile(nil)
	if status := lineOf(t, kv, "status"); status.Status != view.GradeOK || status.Value != "ok" {
		t.Errorf("status = %+v over reviews, your own merge requests and an issue", status)
	}
	for _, key := range []string{"reviews", "my MRs", "assigned"} {
		if got := lineOf(t, kv, key).Status; got != "" && got != view.GradePlain {
			t.Errorf("%s is graded %q", key, got)
		}
	}
}

// The branch's line says since when it is red and the pipeline that broke it, and
// a bound where the twenty read do not reach that one.
func TestTheBranchLineSaysSinceWhen(t *testing.T) {
	for name, tc := range map[string]struct {
		pipelines []map[string]any
		older     bool
		want      string
	}{
		"broken once":     {[]map[string]any{glPipeline(9, "failed", before(5*hour)), glPipeline(8, "success", before(day))}, true, "main: red 5h, since #9 [fail]"},
		"a streak":        {[]map[string]any{glPipeline(9, "failed", before(hour)), glPipeline(8, "failed", before(5*day+hour))}, true, "main: red at least 5d [fail]"},
		"never green":     {[]map[string]any{glPipeline(9, "failed", before(hour)), glPipeline(8, "failed", before(5*day+hour))}, false, "main: red 5d, since #8 [fail]"},
		"none finished":   {[]map[string]any{glPipeline(9, "running", before(hour))}, true, "main: no finished pipeline [plain]"},
		"none ran":        {nil, false, "main: no finished pipeline [plain]"},
		"green again":     {[]map[string]any{glPipeline(9, "success", before(hour)), glPipeline(8, "failed", before(day))}, true, "main: ok [ok]"},
		"green, building": {[]map[string]any{glPipeline(9, "running", before(hour)), glPipeline(8, "success", before(day))}, true, "main: ok [ok]"},
	} {
		g := healthyMorning(t)
		g.routes[pipelinesKey] = reply{body: pipelinesBody(tc.pipelines...), next: tc.older}
		if got := lines(g.tile(nil))[1]; got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// The branch's line is keyed by the branch, whose name is a person's to choose:
// one named as another line is would be read for it, and a long one would leave
// the values no room. A project nobody pushed to has no branch and no line.
func TestTheBranchLineIsNamedForTheBranch(t *testing.T) {
	for branch, want := range map[string]string{"main": "main", "trunk": "trunk", "status": "branch", "Reviews": "branch",
		"my MRs": "branch", "2026.12-lts-release": "2026.12-lts…", "": "reviews"} {
		g := healthyMorning(t)
		g.routes["/projects/g%2Fp"] = reply{body: `{"path_with_namespace":"g/p","default_branch":"` + branch + `"}`}
		g.routes["/projects/g%2Fp/pipelines?ref="+branch] = reply{body: `[]`}
		if got := g.tile(nil).Pairs[1].Key; got != want {
			t.Errorf("%q: the line is keyed %q, want %q", branch, got, want)
		}
	}
}

func TestTheReviewsLineSaysHowOldTheOldestIs(t *testing.T) {
	for _, tc := range []struct {
		body, want string
	}{
		{youBody(0, nil, 0), "reviews: none"},
		{youBody(1, []map[string]any{waitingFor(5*day+hour, 7, "a")}, 0), "reviews: 1, 5d old"},
		{youBody(40, []map[string]any{waitingFor(90*day, 7, "a")}, 0), "reviews: 40, oldest 13w"},
		// A clock behind GitLab's makes a review opened a moment ago one of the future.
		{youBody(1, []map[string]any{waitingFor(-time.Minute, 7, "a")}, 0), "reviews: 1, 1s old"},
	} {
		g := healthyMorning(t)
		g.routes[graphqlKey] = reply{body: tc.body}
		if got := lines(g.tile(nil))[2]; got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

// Of your own merge requests the tile counts the ones that need you, each once,
// and says how many are open where none does.
func TestTheLineOfYourMergeRequestsCountsWhatNeedsYou(t *testing.T) {
	waiting := gqlOwn(1, "g/p", "a", "RUNNING", "CI_STILL_RUNNING")
	red := gqlOwn(2, "g/p", "b", "FAILED", "CI_MUST_PASS")
	redConflict := gqlOwn(3, "g/p", "c", "FAILED", "CONFLICT")
	for name, tc := range map[string]struct {
		body, want string
	}{
		"none open":        {youBody(0, nil, 0), ""},
		"none needs you":   {youBody(0, nil, 1, waiting), "my MRs: 1 open [plain]"},
		"counted once":     {youBody(0, nil, 3, waiting, red, redConflict), "my MRs: 1 conflict, 1 red [plain]"},
		"two of a kind":    {youBody(0, nil, 2, redConflict, redConflict), "my MRs: 2 conflicts [plain]"},
		"more than read":   {youBody(0, nil, 42, waiting, red), "my MRs: 1 red (2 of 42 read) [plain]"},
		"none of the read": {youBody(0, nil, 42, waiting), "my MRs: 42 open (1 of 42 read) [plain]"},
	} {
		g := healthyMorning(t)
		g.routes[graphqlKey] = reply{body: tc.body}
		kv := g.tile(nil)
		got := ""
		if has(kv, "my MRs") {
			got = lines(view.KeyValue{Pairs: []view.Pair{lineOf(t, kv, "my MRs")}})[0]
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
// line has its age and what it is; of several, the newest. A confidential one says
// so before its title, since a tile cuts the end of a line and a line is pasted
// where the project's members are not alone.
func TestAnOpenIncidentWarnsAndNamesItself(t *testing.T) {
	g := healthyMorning(t)
	g.routes[incidentsKey] = reply{body: listBody(openedBefore(glIssue(9, "g/p", "ok so the database is down"), 2*hour)), total: "3"}
	wantLines(t, "three incidents", g.tile(nil), "status: warn — 3 open incidents [warn]", "main: ok [ok]", "reviews: none",
		"incidents: 3 open, newest 2h — ok so the database is down [warn]")
	g.routes[incidentsKey] = reply{body: listBody(confidential(openedBefore(glIssue(9, "g/p", "a leaked key"), 2*hour))), total: "1"}
	if got := lineOf(t, g.tile(nil), "incidents").Value; got != "1 open, 2h — confidential: a leaked key" {
		t.Errorf("incidents = %q", got)
	}
}

// Past ten thousand rows GitLab counts no further, and a tile asks for one: "1
// issue" would be the count of what it asked for. The line says there are more,
// and a program is told no number.
func TestACountGitLabDoesNotHaveIsNotTheRowsRead(t *testing.T) {
	g := healthyMorning(t)
	g.routes[assignedKey] = reply{body: listBody(glIssue(3, "x/y", "a flaky test")), next: true}
	g.routes[incidentsKey] = reply{body: listBody(openedBefore(glIssue(9, "g/p", "down"), 2*hour)), next: true}
	kv := g.tile(nil)
	wantLines(t, "uncounted", kv, "status: warn — more than 10000 open incidents [warn]", "main: ok [ok]", "reviews: none",
		"incidents: more than 10000 open, newest 2h — down [warn]", "assigned: more than 10000 issues")
	for _, name := range []string{"assigned", "incidents"} {
		if n, counted := kv.Numbers[name]; counted {
			t.Errorf("%s = %v", name, n)
		}
	}
	if figure := lineOf(t, kv, "assigned").Figure; figure != "" {
		t.Errorf("assigned names the figure %q, which it does not have", figure)
	}

	g = healthyMorning(t)
	g.routes[openIssuesKey] = reply{body: listBody(glIssue(4, "g/p", "a typo")), next: true}
	kv = g.tile(nil)
	wantLines(t, "uncounted issues", kv, "status: ok [ok]", "main: ok [ok]", "reviews: none", "open: 0 merge requests, more than 10000 issues")
	if n, counted := kv.Numbers["open_issues"]; counted {
		t.Errorf("open_issues = %v", n)
	}
}

// What could not be read is said on its own line with the reason, and the first
// line names every such line, never ok; trouble that was read still comes first.
func TestALineThatCouldNotBeReadIsNeverOK(t *testing.T) {
	refused := "could not be read — the token may not read this: 403 Forbidden"
	g := healthyMorning(t)
	g.refused[incidentsKey], g.refused[assignedKey] = http.StatusForbidden, http.StatusForbidden
	kv := g.tile(nil)
	wantLines(t, "two refused lists", kv, "status: warn — incidents, assigned could not be read [warn]", "main: ok [ok]",
		"reviews: none", "incidents: "+refused, "assigned: "+refused)
	if _, counted := kv.Numbers["assigned"]; counted {
		t.Errorf("numbers = %v: a count of what was not read", kv.Numbers)
	}

	g = brokenMorning(t)
	g.refused[assignedKey] = http.StatusForbidden
	if status := lineOf(t, g.tile(nil), "status"); status.Value != "fail — main is red" {
		t.Errorf("status = %q, want what is broken before what is missing", status.Value)
	}

	for key, line := range map[string]string{pipelinesKey: "main", "/projects/g%2Fp": "project", openMRsKey: "open",
		openIssuesKey: "open"} {
		g = healthyMorning(t)
		g.refused[key] = http.StatusForbidden
		if kv := g.tile(nil); lineOf(t, kv, line).Value != refused || lineOf(t, kv, "status").Value != "warn — "+line+" could not be read" {
			t.Errorf("%s refused: %q", line, lines(kv))
		}
	}
}

// An instance that refuses the query keeps a tile that is what it was without it.
// Your own merge requests are said to be missing in no colour, an older GitLab
// refusing at every refresh what nobody can repair, and the reviews are a bound:
// the listing has the ones already done among them.
func TestATileWhoseQueryIsRefusedStaysGreen(t *testing.T) {
	refusal := `{"errors":[{"message":"Field 'reviewRequestedMergeRequests' doesn't accept argument 'reviewStates'"}]}`
	for _, tc := range []struct {
		listed reply
		want   string
	}{
		{reply{body: listBody(glMR(7, "g/p", "fix the probe", false)), total: "3"}, "reviews: at most 3"},
		{reply{body: `[]`, total: "0"}, "reviews: none"},
	} {
		g := healthyMorning(t)
		g.routes[graphqlKey], g.routes[reviewKey] = reply{body: refusal}, tc.listed
		kv := g.tile(nil)
		wantLines(t, "a refused query", kv, "status: ok [ok]", "main: ok [ok]", tc.want, "my MRs: could not be read [plain]", "release: could not be read [plain]")
		for _, name := range []string{"oldest_review_age_seconds", "reviews", "my_open"} {
			if n, counted := kv.Numbers[name]; counted {
				t.Errorf("%s = %v of an instance that could not say", name, n)
			}
		}
	}
	g := healthyMorning(t)
	g.routes[graphqlKey], g.refused[reviewKey] = reply{body: refusal}, http.StatusForbidden
	if kv := g.tile(nil); lineOf(t, kv, "status").Value != "warn — reviews could not be read" {
		t.Errorf("reviews refused by both: %q", lines(kv))
	}
}

// An archived project is a state somebody chose: said, and nothing to act on.
func TestAnArchivedProjectIsSaidWithoutAColour(t *testing.T) {
	g := healthyMorning(t)
	g.routes["/projects/g%2Fp"] = reply{body: `{"path_with_namespace":"g/p","default_branch":"main","archived":true}`}
	wantLines(t, "archived", g.tile(nil), "status: ok [ok]", "main: ok [ok]", "project: archived [plain]", "reviews: none")
	if facts := factsOf(t, g.page(nil), "repository"); facts["archived"] != "yes" {
		t.Errorf("facts = %v", facts)
	}
}

// A tile is read again every five minutes for as long as a dashboard is open, so
// it asks for the counts and the one row each line names: seven requests, five
// of them without a token, and nothing of a project where none is in view.
func TestTheTileAsksForNoMoreThanItShows(t *testing.T) {
	g := newMorningGitLab(t)
	g.tile(nil)
	if got, want := g.requested(), sorted(graphqlKey, "/projects/g%2Fp", pipelinesKey, incidentsKey, assignedKey, openMRsKey, openIssuesKey); !slices.Equal(got, want) {
		t.Errorf("asked %v\nwant  %v", got, want)
	}
	for _, key := range []string{incidentsKey, assignedKey, openMRsKey, openIssuesKey} {
		if got := g.query(key).Get("per_page"); got != "1" {
			t.Errorf("%s asked for %s rows", key, got)
		}
	}
	if got := g.query(graphqlKey).Get("variables"); got != `{"first":1,"mine":30,"named":true,"project":"g/p"}` {
		t.Errorf("variables = %s", got)
	}

	g = newMorningGitLab(t)
	g.token = ""
	g.tile(nil)
	if got, want := g.requested(), sorted("/projects/g%2Fp", pipelinesKey, incidentsKey, openMRsKey, openIssuesKey); !slices.Equal(got, want) {
		t.Errorf("without a token: asked %v\nwant  %v", got, want)
	}

	g = newMorningGitLab(t)
	if kv := g.tile(map[string]any{"project": ""}); has(kv, "open") || !slices.Equal(g.requested(), sorted(graphqlKey, assignedKey)) {
		t.Errorf("without a project: %q, asked %v", lines(kv), g.requested())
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

// Nearly all a page takes is GitLab's time over each answer, so nothing waits for a
// request it does not need the answer of: the token's account and the project are one
// round, and everything else is the next. The lines are the same, in the same order,
// whichever is answered first.
func TestAPageIsReadInTwoRounds(t *testing.T) {
	want := newMorningGitLab(t)
	g := newMorningGitLab(t)
	// The pipelines, the incidents, the issues assigned, and the open merge requests
	// and issues.
	g.arrive = inRounds(t, 2, 5)
	if got := g.tile(nil); !slices.Equal(lines(got), lines(want.tile(nil))) {
		t.Errorf("read in rounds: %q", lines(got))
	}
	g = newMorningGitLab(t)
	// The recent issues and the version are the page's own.
	g.arrive = inRounds(t, 2, 7)
	if got := sectionIDs(g.page(nil)); !slices.Equal(got, sectionIDs(want.page(nil))) {
		t.Errorf("read in rounds: %q", got)
	}
}

// Without a token nobody is asked about, and the tile says what is open in the
// project and what a token would add.
func TestATileWithoutATokenSaysWhatOneAdds(t *testing.T) {
	g := healthyMorning(t)
	g.token = ""
	wantLines(t, "anonymous", g.tile(map[string]any{"token": ""}), "status: ok [ok]", "main: ok [ok]",
		"account: anonymous, sign in to see what waits on you [plain]")

	g.routes[openMRsKey] = reply{body: listBody(glMR(7, "g/p", "fix the probe", false)), total: "1"}
	wantLines(t, "anonymous, one open", g.tile(map[string]any{"token": ""}), "status: ok [ok]", "main: ok [ok]",
		"open: 1 merge request, 0 issues", "account: anonymous, sign in to see what waits on you [plain]")
}
