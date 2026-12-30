package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// gqlOwn is one of the token user's own merge requests as GitLab's GraphQL API
// answers it. The field names and the words are the reference's
// (docs.gitlab.com/api/graphql/reference: MergeRequest, DetailedMergeStatus,
// PipelineStatusEnum, MergeRequestReviewState). pipeline is "" for the null of a
// merge request without one, and approved what it is where none is required;
// reviewers are the state of each reviewer's review.
func gqlOwn(iid int, project, title, pipeline, status string, reviewers ...string) map[string]any {
	nodes := []any{}
	approvedBy := []any{}
	for _, state := range reviewers {
		nodes = append(nodes, map[string]any{"mergeRequestInteraction": map[string]any{"reviewState": state}})
		if state == "APPROVED" {
			approvedBy = []any{map[string]any{"username": "zoe"}}
		}
	}
	own := map[string]any{"iid": strconv.Itoa(iid), "title": title, "draft": false, "updatedAt": "2026-12-18T09:00:00Z",
		"reference": project + "!" + strconv.Itoa(iid), "conflicts": status == "CONFLICT", "detailedMergeStatus": status,
		"approved": status != "NOT_APPROVED", "approvedBy": map[string]any{"nodes": approvedBy},
		"reviewers": map[string]any{"nodes": nodes}, "headPipeline": nil, "project": map[string]any{"archived": false}}
	if pipeline != "" {
		own["headPipeline"] = map[string]any{"status": pipeline}
	}
	return own
}

// Three things make a merge request of yours yours to act on, and the page says
// which: it conflicts, its pipeline failed, or nothing is left but to merge it.
// Those rows come first; the others keep GitLab's order, the last updated first.
func TestYourMergeRequestsSayWhereEachStands(t *testing.T) {
	g := newMorningGitLab(t)
	draft := gqlOwn(20, "g/p", "a draft", "FAILED", "DRAFT_STATUS")
	draft["draft"] = true
	g.routes[graphqlKey] = reply{body: youBody(0, nil, 8,
		gqlOwn(13, "x/y", "wait for it", "RUNNING", "CI_STILL_RUNNING", "REVIEWED", "REQUESTED_CHANGES"),
		gqlOwn(14, "x/y", "nobody looked", "SUCCESS", "NOT_APPROVED"),
		gqlOwn(15, "x/y", "just pushed", "CREATED", "CHECKING", "REVIEWED"),
		gqlOwn(16, "x/y", "far behind", "", "NEED_REBASE", "APPROVED"),
		gqlOwn(44, "g/p", "a newer linter", "SUCCESS", "MERGEABLE", "APPROVED", "UNREVIEWED"),
		gqlOwn(41, "g/p", "retry the\nupload", "FAILED", "MERGEABLE", "APPROVED"),
		draft,
		gqlOwn(12, "x/y", "tabs", "SUCCESS", "CONFLICT", "UNREVIEWED"))}
	yours := listOf(t, g.page(nil), "yours")
	for column, want := range map[string][]string{
		"!":        {"12", "41", "20", "44", "13", "14", "15", "16"},
		"Project":  {"x/y", "g/p", "g/p", "g/p", "x/y", "x/y", "x/y", "x/y"},
		"Title":    {"tabs", "retry the upload", "a draft", "a newer linter", "wait for it", "nobody looked", "just pushed", "far behind"},
		"Pipeline": {"passed", "failed", "failed", "passed", "pending", "passed", "pending", "none"},
		"Review":   {"waiting", "approved", "none", "approved", "changes", "waiting", "reviewed", "approved"},
		"Merge":    {"conflict", "mergeable", "draft", "ready", "blocked", "blocked", "unknown", "behind"},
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

// GitLab calls a merge request mergeable when no rule of the project stops it. A
// project without rules says so of one a reviewer asked for changes on, of one
// they have yet to open and of one whose pipeline is still running: none is ready.
func TestReadyIsWhatNothingAndNobodyHolds(t *testing.T) {
	for _, tc := range []struct {
		pipeline, status, reviewer string
		draft, ready               bool
	}{
		{pipeline: "SUCCESS", status: "MERGEABLE", ready: true},
		{pipeline: "SUCCESS", status: "MERGEABLE", reviewer: "APPROVED", ready: true},
		{pipeline: "SUCCESS", status: "MERGEABLE", reviewer: "REVIEWED", ready: true},
		{pipeline: "", status: "MERGEABLE", ready: true},
		{pipeline: "SKIPPED", status: "MERGEABLE", ready: true},
		{pipeline: "RUNNING", status: "MERGEABLE"},
		{pipeline: "MANUAL", status: "MERGEABLE"},
		{pipeline: "CANCELED", status: "MERGEABLE"},
		{pipeline: "FAILED", status: "MERGEABLE"},
		{pipeline: "SUCCESS", status: "MERGEABLE", reviewer: "REQUESTED_CHANGES"},
		{pipeline: "SUCCESS", status: "MERGEABLE", reviewer: "UNREVIEWED"},
		{pipeline: "SUCCESS", status: "MERGEABLE", draft: true},
		{pipeline: "SUCCESS", status: "NEED_REBASE", reviewer: "APPROVED"},
		{pipeline: "SUCCESS", status: "DISCUSSIONS_NOT_RESOLVED"},
		{pipeline: "SUCCESS", status: "CHECKING"},
	} {
		g := healthyMorning(t)
		var reviewers []string
		if tc.reviewer != "" {
			reviewers = []string{tc.reviewer}
		}
		own := gqlOwn(1, "g/p", "a", tc.pipeline, tc.status, reviewers...)
		own["draft"] = tc.draft
		g.routes[graphqlKey] = reply{body: youBody(0, nil, 1, own)}
		page := g.page(nil)
		if got := cells(t, listOf(t, page, "yours"), "Merge")[0]; (got == "ready") != tc.ready {
			t.Errorf("%+v: merge = %q, want ready %v", tc, got, tc.ready)
		}
		if got := factsOf(t, page, "summary")["my MRs"]; (got == "1 ready") != tc.ready {
			t.Errorf("%+v: my MRs = %q, want ready %v", tc, got, tc.ready)
		}
	}
}

// The list is cut at limit after the rows that need you are put first, and the
// query reads thirty whatever the limit, or one waiting on you would be past the
// end of a list of three.
func TestARowThatNeedsYouIsNotCutByTheLimit(t *testing.T) {
	g := newMorningGitLab(t)
	g.routes[graphqlKey] = reply{body: youBody(0, nil, 4,
		gqlOwn(1, "g/p", "a", "RUNNING", "CI_STILL_RUNNING"),
		gqlOwn(2, "g/p", "b", "RUNNING", "CI_STILL_RUNNING"),
		gqlOwn(3, "g/p", "c", "RUNNING", "CI_STILL_RUNNING"),
		gqlOwn(4, "g/p", "d", "FAILED", "CI_MUST_PASS"))}
	yours := listOf(t, g.page(map[string]any{"limit": 2}), "yours")
	if got := cells(t, yours, "!"); !slices.Equal(got, []string{"4", "1"}) || yours.Total != 4 {
		t.Errorf("rows = %v of %d, want the failed one first and four in all", got, yours.Total)
	}
	if got := g.query(graphqlKey).Get("variables"); got != `{"first":2,"mine":30,"named":true,"project":"g/p"}` {
		t.Errorf("variables = %s", got)
	}
	g = newMorningGitLab(t)
	g.page(map[string]any{"limit": 80})
	if got := g.query(graphqlKey).Get("variables"); got != `{"first":80,"mine":80,"named":true,"project":"g/p"}` {
		t.Errorf("variables = %s, want a page of 80 to be read whole", got)
	}
}

// One in an archived project can be neither merged nor pushed to, and one GitLab
// answers as null is not a row of nothing.
func TestAMergeRequestNobodyCanMergeIsLeftOut(t *testing.T) {
	g := newMorningGitLab(t)
	archived := gqlOwn(5, "x/old", "never merged", "FAILED", "CONFLICT")
	archived["project"] = map[string]any{"archived": true}
	g.routes[graphqlKey] = reply{body: youBody(1, []map[string]any{nil}, 3, archived, nil,
		gqlOwn(1, "g/p", "a", "RUNNING", "CI_STILL_RUNNING"))}
	page := g.page(nil)
	if yours := listOf(t, page, "yours"); !slices.Equal(cells(t, yours, "!"), []string{"1"}) || yours.Total != 2 {
		t.Errorf("rows = %v of %d, want 1 of 2", cells(t, yours, "!"), yours.Total)
	}
	if review := listOf(t, page, "review"); len(review.Rows) != 0 || review.Total != 1 {
		t.Errorf("review = %v of %d, want no row of nothing", review.Rows, review.Total)
	}
}

// A token GitLab refuses is refused for every list after, so it fails the page
// once, as it did when the account was read by itself.
func TestATokenTheQueryRefusesFailsThePage(t *testing.T) {
	g := newMorningGitLab(t)
	g.refused[graphqlKey] = http.StatusUnauthorized
	_, err := run(t, "gitlab.overview", map[string]any{"url": g.serve().URL + "/api/v4", "token": g.token, "project": "g/p"})
	if verr, ok := err.(*view.Error); !ok || verr.Code != "gitlab.auth.failed" {
		t.Errorf("err = %v, want gitlab.auth.failed", err)
	}
	if got := g.requested(); !slices.Equal(got, sorted(graphqlKey, "/projects/g%2Fp")) {
		t.Errorf("asked %v: nothing more once the token was refused", got)
	}
	// Beside a base that is not /api/v4 there is no query, and the account is what
	// says it.
	g = newMorningGitLab(t)
	g.refused["/user"] = http.StatusUnauthorized
	_, err = run(t, "gitlab.overview", map[string]any{"url": g.serve().URL, "token": g.token, "project": "g/p"})
	if verr, ok := err.(*view.Error); !ok || verr.Code != "gitlab.auth.failed" {
		t.Errorf("err = %v, want gitlab.auth.failed", err)
	}
}

// Who the token is comes with the query, so the account costs no request of its
// own, and without a token there is nobody to ask about.
func TestTheQueryIsOneRequestAndNoneWithoutAToken(t *testing.T) {
	g := newMorningGitLab(t)
	if account := factsOf(t, g.page(nil), "summary")["account"]; account != "ann" {
		t.Errorf("account = %q", account)
	}
	if got := g.requested(); slices.Contains(got, "/user") || !slices.Contains(got, graphqlKey) {
		t.Errorf("asked %v, want the query and no account by itself", got)
	}
	if query := g.query(graphqlKey).Get("query"); strings.Contains(query, "mutation") {
		t.Errorf("query = %q", query)
	}
	g = newMorningGitLab(t)
	g.token = ""
	if page := g.page(map[string]any{"token": ""}); slices.Contains(sectionIDs(page), "yours") {
		t.Errorf("sections = %v: nobody's merge requests", sectionIDs(page))
	}
}

// releasing is a morning in a project whose releases the query answers with that.
func releasing(t *testing.T, project any) *morningGitLab {
	t.Helper()
	g := healthyMorning(t)
	body, err := json.Marshal(map[string]any{"data": map[string]any{"project": project, "currentUser": map[string]any{"username": "ann",
		"reviewRequestedMergeRequests": map[string]any{"count": 0, "nodes": []any{}},
		"authoredMergeRequests":        map[string]any{"count": 0, "nodes": []any{}}}}})
	if err != nil {
		t.Fatal(err)
	}
	g.routes[graphqlKey] = reply{body: string(body)}
	return g
}

// The latest release is the newest that is out, as gitlab.release.show has it, and comes
// with the one query. A tag GitLab does not tell is no release that is not there: the
// line says it is not known, and nothing turns yellow for a fact nothing waits on.
func TestTheLatestReleaseIsOnTheTile(t *testing.T) {
	released := func(tag any, ago time.Duration) map[string]any {
		return map[string]any{"tagName": tag, "releasedAt": time.Now().Add(-ago).UTC().Format(time.RFC3339), "upcomingRelease": ago < 0}
	}
	of := func(list ...any) any {
		return map[string]any{"releases": map[string]any{"nodes": append([]any{}, list...)}}
	}
	const unknown = "could not be read"
	for name, tc := range map[string]struct {
		project any
		want    string
	}{
		"a release":           {of(released("v2.1.0", 50*time.Hour), released("v2.0.0", 90*time.Hour)), "v2.1.0, 2d ago"},
		"one still to come":   {of(released("v3.0.0", -50*time.Hour), released("failed\n1", 50*time.Hour)), "failed 1, 2d ago"},
		"a tag it keeps":      {of(released(nil, 50*time.Hour)), unknown},
		"releases it keeps":   {map[string]any{"releases": nil}, unknown},
		"a project it hides":  {nil, unknown},
		"nothing released":    {of(), ""},
		"nothing that is out": {of(released("v3.0.0", -50*time.Hour)), ""},
	} {
		g := releasing(t, tc.project)
		kv := g.tile(nil)
		at := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "release" })
		if (at >= 0) != (tc.want != "") || at >= 0 && (kv.Pairs[at].Value != tc.want || kv.Pairs[at].Status != view.GradePlain) {
			t.Errorf("%s: %+v, want %q", name, kv.Pairs, tc.want)
		}
		if kv.Pairs[0].Value != "ok" {
			t.Errorf("%s: status = %q", name, kv.Pairs[0].Value)
		}
		if got := g.requested(); slices.ContainsFunc(got, func(key string) bool { return strings.Contains(key, "releases") }) {
			t.Errorf("%s: asked %v, want the release in the one query", name, got)
		}
	}
	if !strings.Contains(youQuery, "releases(first: "+strconv.Itoa(lastReleases)+",") {
		t.Error("the overview looks for the latest release through another number of them than gitlab.release.show")
	}
}

// Without a project there is none whose release to ask for, and without a token there is
// no query to ask it in.
func TestTheReleaseIsOfAProjectAndNeedsAToken(t *testing.T) {
	g := releasing(t, nil)
	if kv := g.tile(map[string]any{"project": ""}); slices.ContainsFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "release" }) {
		t.Errorf("no project: %+v", kv.Pairs)
	}
	if got := g.query(graphqlKey).Get("variables"); !strings.Contains(got, `"named":false`) {
		t.Errorf("no project: asked with %s", got)
	}
	g = healthyMorning(t)
	g.token = ""
	if kv := g.tile(map[string]any{"token": ""}); slices.ContainsFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "release" }) {
		t.Errorf("no token: %+v", kv.Pairs)
	}
}
