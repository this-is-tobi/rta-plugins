package main

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The overview's page asks one forge an SRE's morning question: what is
// waiting on me, and is the repository I work on healthy. The lists about you
// come first, across every repository the token sees; then the lists about
// the repository in view; then its facts — under one line, status, that
// answers the question on a tile too small to show a list.

// morning is what the page found, for the line that sums it up.
type morning struct {
	// branch is the default branch of the repository in view, and red the
	// workflows whose latest verdict on it is a failure.
	branch string
	red    int
	// incidents is the open incidents, waiting the pull requests waiting on
	// your review, and assigned the issues assigned to you.
	incidents, waiting, assigned int
	// unread names each list that could not be read, as the line says it.
	unread []string
	// warns is anything else a person should act on: the budget running out,
	// an archived repository.
	warns []string
}

// status leads with what grades it — fail for a red branch; warn for an open
// incident, a list it could not read or another warning — and counts what is
// waiting on you after, which grades nothing: a review waiting is the day's
// work, not something wrong, and a tile amber every morning somebody asked
// for one is a tile nobody reads.
func (m morning) status() string {
	var parts []string
	if m.red > 0 {
		parts = append(parts, m.branch+" is red in "+format.CountOf(m.red, "workflow"))
	}
	if m.incidents > 0 {
		parts = append(parts, format.CountOf(m.incidents, "open incident"))
	}
	if len(m.unread) > 0 {
		parts = append(parts, "could not read "+format.And(m.unread))
	}
	parts = append(parts, m.warns...)
	grade := "ok"
	switch {
	case m.red > 0:
		grade = "fail"
	case len(parts) > 0:
		grade = "warn"
	}
	if m.waiting > 0 {
		verb := "wait"
		if m.waiting == 1 {
			verb = "waits"
		}
		parts = append(parts, format.CountOf(m.waiting, "pull request")+" "+verb+" on your review")
	}
	if m.assigned > 0 {
		parts = append(parts, format.CountOf(m.assigned, "issue")+" assigned to you")
	}
	if len(parts) == 0 {
		return grade
	}
	return grade + " — " + strings.Join(parts, " · ")
}

// searchList is one of the page's lists a search answers.
type searchList struct {
	id, title string
	// unread is how the status line names the list when it could not be read.
	unread  string
	q, sort string
	limit   int
	cols    []view.Column
	row     func(issueRep) []view.Cell
	empty   string
}

// read runs a list's search: its section, and how many the search found in
// all; or, when it could not be read, its place kept with why, and the line
// told so.
func (s *session) read(ctx context.Context, l searchList, m *morning) (view.Section, int) {
	issues, total, verr := s.search(ctx, l.q, l.sort, l.limit)
	if verr != nil {
		m.unread = append(m.unread, l.unread)
		return unreadSection(l.id, l.title, l.cols, verr), 0
	}
	t := view.Table{Columns: l.cols}
	for _, i := range issues {
		t.Add(l.row(i)...)
	}
	return listSection(l.id, l.title, t, total, l.empty), total
}

// listSection is a list as the page shows it. Total is the search's, so a list
// cut at its limit says how many there are in all; the partial warning the
// listings carry would turn the tile amber over nothing a person can act on,
// since a list of the ten newest is the whole of what it claims to be.
func listSection(id, title string, t view.Table, total int, empty string) view.Section {
	t.Total = max(total, len(t.Rows))
	if len(t.Rows) == 0 {
		t.Empty = empty
	}
	return view.Section{ID: id, Title: title, View: t}
}

// unreadSection keeps the place of a list that could not be read: its columns
// over nothing, saying so, and the error with what to change — a fine-grained
// token without Actions read is told to add it. The warning turns the tile
// amber, which is what the page is for: something a person can act on.
func unreadSection(id, title string, cols []view.Column, verr *view.Error) view.Section {
	return view.Section{ID: id, Title: title, View: view.Table{Columns: cols, Empty: view.CouldNotRead(""),
		Warnings: []view.Error{*verr}}}
}

// The lists a search answers. Each names the repository its rows are in, from
// the search's own answer: enter on a row runs with what the row holds, and a
// list about you crosses repositories.

func reviewList(limit int) searchList {
	return searchList{id: "review", title: "Waiting on your review", unread: "the reviews waiting on you",
		// review-requested counts a request to a team you are on, as GitHub's
		// own page of review requests does.
		q: "is:pr is:open review-requested:@me archived:false", sort: "updated", limit: limit,
		// Draft is the last of the three to go: it says whether the review is
		// wanted yet.
		cols: []view.Column{col("Repo"), {Name: "#", Kind: view.KindNumber}, titleCol(), {Name: "Author", Priority: 2},
			{Name: "Draft", Priority: 1}, {Name: "Updated", Kind: view.KindTimestamp, Priority: 3}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(format.Clip(i.Title, 80)),
				view.Plain(i.User.Login), view.Plain(yesNo(i.Draft)), stampCell(i.UpdatedAt)}
		},
		empty: "no pull request waits on your review"}
}

func assignedList(limit int) searchList {
	return searchList{id: "assigned", title: "Assigned to you", unread: "the issues assigned to you",
		q: "is:issue is:open assignee:@me archived:false", sort: "updated", limit: limit,
		cols: []view.Column{col("Repo"), {Name: "#", Kind: view.KindNumber}, titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(format.Clip(i.Title, 80)),
				view.Plain(format.Clip(labels(i.Labels), 60)), stampCell(i.UpdatedAt)}
		},
		empty: "no open issue is assigned to you"}
}

// incidentList is the open issues of tracker carrying the incident label, the
// newest opened first: an incident's age is how long it has been open.
func incidentList(tracker, label string, limit int) searchList {
	return searchList{id: "incidents", title: "Open incidents", unread: "the incidents",
		q: "repo:" + tracker + " is:issue is:open " + labelQualifier(label), sort: "created", limit: limit,
		cols: []view.Column{repoCol(), numberCol(), titleCol(), {Name: "Author", Priority: 2},
			{Name: "Opened", Kind: view.KindTimestamp, Priority: 1}, {Name: "Comments", Kind: view.KindNumber, Priority: 3}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(format.Clip(i.Title, 80)),
				view.Plain(i.User.Login), stampCell(i.CreatedAt), view.Count(i.Comments)}
		},
		empty: "no open incidents"}
}

// recentList is the repository's most recently updated open issues, the
// incidents left to their own list; five at most, as many as limit allows.
func recentList(repo, label string, limit int) searchList {
	q := "repo:" + repo + " is:issue is:open"
	if label != "" {
		q += " -" + labelQualifier(label)
	}
	return searchList{id: "issues", title: "Recent issues", unread: "the recent issues",
		q: q, sort: "updated", limit: min(limit, 5),
		cols: []view.Column{repoCol(), numberCol(), titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(format.Clip(i.Title, 80)),
				view.Plain(format.Clip(labels(i.Labels), 60)), stampCell(i.UpdatedAt)}
		},
		empty: "no open issues"}
}

func repoCell(i issueRep) view.Cell { return view.Plain(repoFromAPIURL(i.RepositoryURL)) }

// repoFromAPIURL is the owner/name an issue's repository_url names: its last
// two segments, after /repos/. A GitHub Enterprise Server answers with its own
// address and the API under /api/v3, and an owner may be named repos, so
// neither a fixed prefix nor the last "/repos/" in the address finds it.
func repoFromAPIURL(u string) string {
	parts := strings.Split(strings.TrimRight(u, "/"), "/")
	if n := len(parts); n >= 3 && parts[n-3] == "repos" {
		return unescape(parts[n-2]) + "/" + unescape(parts[n-1])
	}
	return ""
}

// branchSection is the workflows whose latest verdict on the default branch
// is a failure: what is about to ship broken, deploys being Argo CD's and not
// the forge's to see.
func (s *session) branchSection(ctx context.Context, path, branch string, m *morning) view.Section {
	id, title := "branch", "Failing on "+branch
	// Red since is never given up: a branch broken an hour ago and one broken a
	// month ago are two different mornings.
	cols := []view.Column{repoCol(), {Name: "Workflow", Role: view.RoleTitle}, {Name: "Result", Kind: view.KindStatus},
		{Name: "Red since", Kind: view.KindTimestamp}, {Name: "Commit", Priority: 1}, {Name: "By", Priority: 2},
		{Name: "Started", Kind: view.KindTimestamp, Priority: 3}, runIDCol()}
	red, judged, verr := s.failing(ctx, path, branch)
	if verr != nil {
		m.unread = append(m.unread, branch+"'s runs")
		return unreadSection(id, title, cols, verr)
	}
	m.red = len(red)
	t := view.Table{Columns: cols}
	repo := listedRepo(path)
	for _, w := range red {
		commit, by := w.brokenBy()
		t.Add(view.Plain(repo), view.Plain(w.latest.Name), runCell(w.latest), w.sinceCell(), view.Plain(commit), view.Plain(by),
			view.Ago(w.latest.CreatedAt), view.Plain(strconv.FormatInt(w.latest.ID, 10)))
	}
	empty := "no finished workflow runs on " + branch
	if judged {
		empty = "every workflow's latest run on " + branch + " passed"
	}
	return listSection(id, title, t, len(t.Rows), empty)
}

// redWorkflow is a workflow whose latest verdict on the branch is a failure.
type redWorkflow struct {
	// latest is its newest run with a verdict, the one to open, and first the
	// oldest failure read with no success between the two.
	latest, first runRep
	// bound is whether the branch may have been broken before first: no success
	// was read under it, and the branch has runs older than the ones read.
	bound bool
}

func (w redWorkflow) sinceCell() view.Cell {
	if w.bound {
		return view.Time("at least "+format.Ago(w.first.CreatedAt), w.first.CreatedAt)
	}
	return view.Ago(w.first.CreatedAt)
}

// brokenBy is the commit of the run that broke the workflow, and who wrote it.
// Neither is known of a streak that starts before the runs read: the oldest of
// them ran on a branch that was red already, and naming its commit would send
// a person to somebody who broke nothing.
func (w redWorkflow) brokenBy() (commit, by string) {
	if w.bound {
		return "before the runs read", ""
	}
	subject, _, _ := strings.Cut(w.first.HeadCommit.Message, "\n")
	commit = w.first.HeadSHA[:min(len(w.first.HeadSHA), shortSHA)] + " " + format.Clip(subject, 60)
	return strings.TrimSpace(commit), w.first.HeadCommit.Author.Name
}

// shortSHA is how much of a commit's sha GitHub's own pages show.
const shortSHA = 7

// failing reads the branch's newest fifty runs and returns the workflows whose
// newest verdict is a failure, the one that broke last first, and whether any
// workflow had a verdict at all. exclude_pull_requests drops the list of pull
// requests the API puts in each run, which nothing here reads; it does not
// leave out the runs a pull request set off, which judges does.
func (s *session) failing(ctx context.Context, path, branch string) ([]redWorkflow, bool, *view.Error) {
	q := url.Values{"branch": {branch}, "per_page": {"50"}, "exclude_pull_requests": {"true"}}
	var runs struct {
		Total int      `json:"total_count"`
		Runs  []runRep `json:"workflow_runs"`
	}
	if verr := s.get(ctx, path+"/actions/runs", q, &runs); verr != nil {
		return nil, false, verr
	}
	repo := listedRepo(path)
	judged := map[int64][]runRep{}
	for _, r := range runs.Runs {
		if judges(r, repo) {
			judged[r.WorkflowID] = append(judged[r.WorkflowID], r)
		}
	}
	var red []redWorkflow
	for _, rs := range judged {
		slices.SortFunc(rs, newestFirst)
		passed := slices.IndexFunc(rs, func(r runRep) bool { return r.Conclusion == "success" })
		switch passed {
		case 0:
		case -1:
			red = append(red, redWorkflow{latest: rs[0], first: rs[len(rs)-1], bound: runs.Total > len(runs.Runs)})
		default:
			red = append(red, redWorkflow{latest: rs[0], first: rs[passed-1]})
		}
	}
	slices.SortFunc(red, func(a, b redWorkflow) int { return newestFirst(a.first, b.first) })
	return red, len(judged) > 0, nil
}

// judges reports whether r says how the branch itself is doing: a finished
// run, with a verdict, of a commit pushed to it.
//
// A run still going, cancelled or skipped has no verdict to give: read as the
// newest, it hid a red branch until the next run finished, or for good on a
// branch whose runs cancel each other. A run a pull request set off is about
// the pull request: a fork's from its own main has head_branch main, and so
// has the workflow_run that follows it in this repository.
func judges(r runRep, repo string) bool {
	if r.Status != "completed" || strings.HasPrefix(r.Event, "pull_request") {
		return false
	}
	if r.HeadRepository.FullName != "" && !strings.EqualFold(r.HeadRepository.FullName, repo) {
		return false
	}
	switch r.Conclusion {
	case "success", "failure", "timed_out", "startup_failure":
		return true
	}
	return false
}

// newestFirst orders runs by when they were created, the order commits reached
// the branch in; a re-run keeps its run's place, since it ran an older commit.
func newestFirst(a, b runRep) int {
	return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID, a.ID))
}
