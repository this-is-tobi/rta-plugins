package main

import (
	"cmp"
	"context"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The overview asks one forge what a maintainer opens the day with: is the
// branch everybody builds on broken, what waits on me, and is anything on fire.
// A dashboard shows it as a tile, some thirty-six columns wide and cut from the
// bottom, so the answer is a line for each question, in the order a person would
// act on them, with what is wrong at the start of the line. The page behind the
// tile opens with the same lines, from the same requests, and has the lists they
// were counted from.

// morning is what the overview has found so far.
type morning struct {
	s *session
	// rows is how many rows each list is asked for: a page's limit, and one for a
	// tile, which needs the count that comes with any answer and the one row the
	// line names.
	rows int
	// What is wrong, in the order it was found, for the line that says the worst of
	// it: what is broken, what to look at, and the lines that could not be read.
	broken, amber, missed []string
	lines                 []view.Pair
	numbers               map[string]float64
	lists                 []view.Section
}

func newMorning(s *session, rows int) *morning {
	return &morning{s: s, rows: rows, numbers: map[string]float64{}}
}

// together runs reads at the same time, each on a morning of its own, and puts what
// they found in m in the order they are given: the page is the same whichever was
// answered first.
//
// GitHub takes a hundred requests at a time from one caller before it refuses any
// (docs.github.com, "Rate limits for the REST API"), and a page is under twenty.
func (m *morning) together(reads ...func(*morning)) {
	parts := make([]*morning, len(reads))
	var wg sync.WaitGroup
	for i, read := range reads {
		parts[i] = newMorning(m.s, m.rows)
		wg.Go(func() { read(parts[i]) })
	}
	wg.Wait()
	for _, p := range parts {
		m.broken = append(m.broken, p.broken...)
		m.amber = append(m.amber, p.amber...)
		m.missed = append(m.missed, p.missed...)
		m.lines = append(m.lines, p.lines...)
		m.lists = append(m.lists, p.lists...)
		maps.Copy(m.numbers, p.numbers)
	}
}

func (m *morning) say(p view.Pair) { m.lines = append(m.lines, p) }

func (m *morning) fail(why string) { m.broken = append(m.broken, why) }

func (m *morning) warn(why string) { m.amber = append(m.amber, why) }

// count is a number of the page for a program to read. A count of none is one
// too: its line is left out, and without the number a script could not tell none
// from a list that could not be read.
func (m *morning) count(name string, n int) { m.numbers[name] = float64(n) }

// unread keeps the place of a line that could not be read, with why. It counts
// against the page, and never where a person has nothing to repair: that is the
// line's own to say.
func (m *morning) unread(key string, verr *view.Error) {
	m.missed = append(m.missed, key)
	m.say(view.Pair{Key: key, Value: view.CouldNotRead(verr.Message)})
}

// status is the line that says the worst of what was found.
func (m *morning) status() view.Pair {
	var found view.Verdict
	for _, why := range m.broken {
		found.Fail(why)
	}
	for _, why := range m.amber {
		found.Warn(why)
	}
	found.Unread(m.missed...)
	return found.Line()
}

// summary is the lines under the one that says the worst of them.
func (m *morning) summary(more ...view.Pair) view.KeyValue {
	return view.KeyValue{Pairs: slices.Concat([]view.Pair{m.status()}, m.lines, more), Numbers: m.numbers}
}

// age is how long ago t was, as a line says it: "3d". This machine's clock may
// be behind the server's, and nothing here is yet to happen.
func age(t time.Time) string {
	return strings.TrimSuffix(format.Ago(time.Now().Add(-since(t))), " ago")
}

func since(t time.Time) time.Duration { return max(time.Since(t).Truncate(time.Second), time.Second) }

// searchList is one of the page's lists a search answers.
type searchList struct {
	id, title string
	// line is the key of the line the list is counted on.
	line           string
	q, sort, order string
	limit          int
	cols           []view.Column
	row            func(issueRep) []view.Cell
	empty          string
}

// list runs a list's search and keeps its section. It answers the rows, and how
// many the search found in all; or false, when the list could not be read, its
// place kept with why and a line saying so.
func (m *morning) list(ctx context.Context, l searchList) ([]issueRep, int, bool) {
	issues, total, verr := m.s.search(ctx, l.q, l.sort, l.order, l.limit)
	if verr != nil {
		m.unread(l.line, verr)
		m.lists = append(m.lists, unreadSection(l.id, l.title, l.cols, verr))
		return nil, 0, false
	}
	t := view.Table{Columns: l.cols}
	for _, i := range issues {
		t.Add(l.row(i)...)
	}
	m.lists = append(m.lists, listSection(l.id, l.title, t, total, l.empty))
	return issues, total, true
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
// token without Actions read is told to add it.
func unreadSection(id, title string, cols []view.Column, verr *view.Error) view.Section {
	return view.Section{ID: id, Title: title, View: view.Table{Columns: cols, Empty: view.CouldNotRead(""),
		Warnings: []view.Error{*verr}}}
}

// The lists a search answers. Each names the repository its rows are in, from
// the search's own answer: enter on a row runs with what the row holds, and a
// list about you crosses repositories.

// readReviews is what waits on your review, the one opened first on top: it has
// waited longest, and the line has its age, so a list cut at its limit must not
// be the one that leaves it out.
func (m *morning) readReviews(ctx context.Context) {
	issues, total, read := m.list(ctx, searchList{id: "review", title: "Waiting on your review", line: "reviews",
		// review-requested counts a request to a team you are on, as GitHub's
		// own page of review requests does.
		q: "is:pr is:open review-requested:@me archived:false", sort: "created", order: "asc", limit: m.rows,
		// Draft goes after the two before it: it says whether the review is wanted
		// yet. How long it has waited goes last of all.
		cols: []view.Column{col("Repo"), {Name: "#", Kind: view.KindNumber}, titleCol(), {Name: "Author", Priority: 3},
			{Name: "Draft", Priority: 2}, {Name: "Opened", Kind: view.KindTimestamp, Priority: 1},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 4}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(oneLine(i.Title)),
				view.Plain(i.User.Login), view.Plain(yesNo(i.Draft)), view.Ago(i.CreatedAt), view.Ago(i.UpdatedAt)}
		},
		empty: "no pull request waits on your review"})
	if !read {
		return
	}
	m.count("reviews", total)
	line := view.Pair{Key: "reviews", Value: "none"}
	if total > 0 {
		line.Value = strconv.Itoa(total)
	}
	if len(issues) > 0 {
		oldest := issues[0].CreatedAt
		m.numbers["oldest_review_age_seconds"] = since(oldest).Seconds()
		if total == 1 {
			line.Value += ", " + age(oldest) + " old"
		} else {
			line.Value += ", oldest " + age(oldest)
		}
	}
	m.say(line)
}

func (m *morning) readAssigned(ctx context.Context) {
	_, total, read := m.list(ctx, searchList{id: "assigned", title: "Assigned to you", line: "assigned",
		q: "is:issue is:open assignee:@me archived:false", sort: "updated", order: "desc", limit: m.rows,
		cols: []view.Column{col("Repo"), {Name: "#", Kind: view.KindNumber}, titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(oneLine(i.Title)),
				view.Plain(labels(i.Labels)), view.Ago(i.UpdatedAt)}
		},
		empty: "no open issue is assigned to you"})
	if !read {
		return
	}
	m.count("assigned", total)
	if total > 0 {
		m.say(view.Pair{Key: "assigned", Value: format.CountOf(total, "issue"), Figure: "assigned"})
	}
}

// readIncidents is the open issues of tracker carrying the incident label, the
// newest opened first: an incident's age is how long it has been open, and the
// newest is the one nobody may be on yet.
func (m *morning) readIncidents(ctx context.Context, tracker, label string) {
	issues, total, read := m.list(ctx, searchList{id: "incidents", title: "Open incidents", line: "incidents",
		q: "repo:" + tracker + " is:issue is:open " + labelQualifier(label), sort: "created", order: "desc", limit: m.rows,
		cols: []view.Column{repoCol(), numberCol(), titleCol(), {Name: "Author", Priority: 2},
			{Name: "Opened", Kind: view.KindTimestamp, Priority: 1}, {Name: "Comments", Kind: view.KindNumber, Priority: 3}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(oneLine(i.Title)),
				view.Plain(i.User.Login), view.Ago(i.CreatedAt), view.Count(i.Comments)}
		},
		empty: "no open incidents"})
	if !read {
		return
	}
	m.count("incidents", total)
	if total == 0 {
		return
	}
	m.warn(format.CountOf(total, "open incident"))
	line := view.Pair{Key: "incidents", Value: strconv.Itoa(total) + " open", Status: view.GradeWarn}
	if len(issues) > 0 {
		newest := age(issues[0].CreatedAt)
		if total > 1 {
			newest = "newest " + newest
		}
		line.Value += ", " + newest + " — " + clean(issues[0].Title, 80)
	}
	m.say(line)
}

// readOpen is the repository's open pull requests, the last updated first, and
// the line of how much is open in it. The pull requests are everybody's, yours
// too: the list answers what is open here, and its rows are the ones the line
// counts. It answers the line as the repository's facts have it, which say none
// where the summary leaves the line out.
//
// The search and not the repository's own listing, for its count: that listing
// has none, and would take pages to count.
func (m *morning) readOpen(ctx context.Context, repo string, r repoRep) view.Pair {
	_, pulls, read := m.list(ctx, searchList{id: "pulls", title: "Open pull requests", line: "open",
		q: "repo:" + repo + " is:pr is:open", sort: "updated", order: "desc", limit: m.rows,
		cols: []view.Column{repoCol(), numberCol(), titleCol(), {Name: "Author", Priority: 3},
			{Name: "Draft", Priority: 2}, {Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(oneLine(i.Title)),
				view.Plain(i.User.Login), view.Plain(yesNo(i.Draft)), view.Ago(i.UpdatedAt)}
		},
		empty: "no open pull requests"})
	if !read {
		// The line list left in its place, which says why.
		return m.lines[len(m.lines)-1]
	}
	// open_issues_count counts pull requests too, and the difference is the
	// issues. The search is an index that lags behind it, so it can still hold
	// a pull request the count has lost.
	issues := max(r.OpenIssues-pulls, 0)
	m.count("open_pulls", pulls)
	m.count("open_issues", issues)
	line := view.Pair{Key: "open", Value: format.CountOf(pulls, "pull request") + ", " + format.CountOf(issues, "issue")}
	if pulls+issues > 0 {
		m.say(line)
	}
	return line
}

// readRecent is the repository's most recently updated open issues, the
// incidents left to their own list; five at most, as many as limit allows. The
// page's alone: it is something to read, and no line of the tile is about it.
func (m *morning) readRecent(ctx context.Context, repo, label string) {
	q := "repo:" + repo + " is:issue is:open"
	if label != "" {
		q += " -" + labelQualifier(label)
	}
	m.list(ctx, searchList{id: "issues", title: "Recent issues", line: "recent issues",
		q: q, sort: "updated", order: "desc", limit: min(m.rows, 5),
		cols: []view.Column{repoCol(), numberCol(), titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		row: func(i issueRep) []view.Cell {
			return []view.Cell{repoCell(i), view.Count(i.Number), view.Plain(oneLine(i.Title)),
				view.Plain(labels(i.Labels)), view.Ago(i.UpdatedAt)}
		},
		empty: "no open issues"})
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

// readBranch is the workflows whose latest verdict on the default branch is a
// failure: what is about to ship broken, deploys being Argo CD's and not the
// forge's to see.
func (m *morning) readBranch(ctx context.Context, path, branch string) {
	id, title, key := "branch", "Failing on "+branch, branchKey(branch)
	// Red since is never given up: a branch broken an hour ago and one broken a
	// month ago are two different mornings.
	cols := []view.Column{repoCol(), {Name: "Workflow", Role: view.RoleTitle}, {Name: "Result", Kind: view.KindStatus},
		{Name: "Red since", Kind: view.KindTimestamp}, {Name: "Commit", Priority: 1}, {Name: "By", Priority: 2},
		{Name: "Started", Kind: view.KindTimestamp, Priority: 3}, runIDCol()}
	red, judged, verr := m.s.failing(ctx, path, branch)
	if verr != nil {
		m.unread(key, verr)
		m.lists = append(m.lists, unreadSection(id, title, cols, verr))
		return
	}
	t := view.Table{Columns: cols}
	repo := listedRepo(path)
	for _, w := range red {
		commit, by := w.brokenBy()
		t.Add(view.Plain(repo), view.Plain(w.latest.Name), runCell(w.latest), w.sinceCell(), view.Plain(commit), view.Plain(by),
			view.Ago(w.latest.CreatedAt), view.Plain(strconv.FormatInt(w.latest.ID, 10)))
		m.numbers["red_age_seconds"] = max(m.numbers["red_age_seconds"], since(w.first.CreatedAt).Seconds())
	}
	empty := "no finished workflow runs on " + branch
	if judged {
		empty = "every workflow's latest run on " + branch + " passed"
	}
	m.lists = append(m.lists, listSection(id, title, t, len(t.Rows), empty))

	m.count("red_workflows", len(red))
	line := view.Pair{Key: key, Value: "no finished run", Status: view.GradePlain}
	switch {
	case len(red) > 0:
		m.fail(branch + " is red")
		line.Value, line.Status = redNames(red), view.GradeFail
	case judged:
		line.Value, line.Status = "ok", view.GradeOK
	}
	m.say(line)
}

// namedRed is how many red workflows the branch's line names, and nameRoom how
// much of each name: a tile's line is cut at its end, and since when is worth
// more than the last words of a long name.
const (
	namedRed = 3
	nameRoom = 16
)

func redNames(red []redWorkflow) string {
	var names []string
	for _, w := range red[:min(len(red), namedRed)] {
		at := age(w.first.CreatedAt)
		if w.bound {
			at = "at least " + at
		}
		names = append(names, clean(w.latest.Name, nameRoom)+" red "+at)
	}
	if more := len(red) - namedRed; more > 0 {
		names = append(names, strconv.Itoa(more)+" more")
	}
	return strings.Join(names, ", ")
}

// branchKey is what the branch's line is keyed by: its name, unless another line
// of the page has that one, and no more of a long one than leaves the values
// their room.
func branchKey(branch string) string {
	switch strings.ToLower(branch) {
	case "", view.StatusKey, "reviews", "my prs", "incidents", "assigned", "requests", "recent issues", "account", "repository":
		return "branch"
	}
	return format.Clip(branch, 12)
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
