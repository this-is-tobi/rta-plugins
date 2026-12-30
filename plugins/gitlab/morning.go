package main

import (
	"context"
	"maps"
	"net/http"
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

// tally is how many a listing holds in all.
type tally struct {
	n int
	// uncounted is a listing past ten thousand rows, where GitLab counts no
	// further: n is then the rows it answered, and no number of anything.
	uncounted bool
}

const uncountedRows = "more than 10000"

func (t tally) String() string {
	if t.uncounted {
		return uncountedRows
	}
	return strconv.Itoa(t.n)
}

func (t tally) of(noun string) string {
	if t.uncounted {
		return uncountedRows + " " + noun + "s"
	}
	return format.CountOf(t.n, noun)
}

// count is a number of the page for a program to read. A count of none is one
// too: its line is left out, and without the number a script could not tell none
// from a list that could not be read.
func (m *morning) count(name string, t tally) {
	if !t.uncounted {
		m.numbers[name] = float64(t.n)
	}
}

// list is one of the page's lists, as a GitLab listing answers it.
type list struct {
	id, title string
	// line is the key of the line the list is counted on.
	line  string
	path  string
	query url.Values
	cols  []view.Column
	empty string
	// membersOnly leaves the list out, with no line, where it is refused to a
	// caller for want of a token.
	membersOnly bool
}

// readList reads one list and keeps its section. It answers the rows, and how
// many the listing holds in all; or false, when the list could not be read, its
// place kept with why and a line saying so. notes go on the list as read, and
// nowhere when it could not be.
func readList[T any](ctx context.Context, m *morning, l list, row func(T) []view.Cell, notes ...view.Error) ([]T, tally, bool) {
	var items []T
	h, verr := m.s.do(ctx, http.MethodGet, l.path, l.query, &items)
	if verr != nil && l.membersOnly && keptToMembers(verr) {
		return nil, tally{}, false
	}
	if verr != nil {
		m.unread(l.line, verr)
		m.lists = append(m.lists, unreadSection(l.id, l.title, l.cols, verr))
		return nil, tally{}, false
	}
	t := view.Table{Columns: l.cols, Warnings: notes}
	for _, it := range items {
		t.Add(row(it)...)
	}
	// X-Total is the count; GitLab leaves it out past ten thousand rows, and a
	// list cut at its limit without one read as the whole of it. A count it
	// does not have is a fact about a list missing nothing it claims, so the
	// note grades nothing.
	total, err := strconv.Atoi(h.Get("X-Total"))
	all := tally{n: max(total, len(items))}
	if err != nil && (h.Get("X-Next-Page") != "" || strings.Contains(h.Get("Link"), `rel="next"`)) {
		all.uncounted = true
		t.More = true
		note := view.Errorf("gitlab.list.uncounted", uncountedRows+" in all; GitLab counts no further")
		note.Advisory = true
		t.Warnings = append(t.Warnings, *note)
	}
	m.lists = append(m.lists, listSection(l.id, l.title, t, total, l.empty))
	return items, all, true
}

// listSection is a list as the page shows it. Total is the listing's, so a
// list cut at its limit says how many there are in all; the partial warning
// the listings carry would turn the tile amber over nothing a person can act
// on, since a list of the ten newest is the whole of what it claims to be. One
// that goes on uncounted has no Total: the rows would read as all of them.
func listSection(id, title string, t view.Table, total int, empty string) view.Section {
	if !t.More {
		t.Total = max(total, len(t.Rows))
	}
	if len(t.Rows) == 0 {
		t.Empty = empty
	}
	return view.Section{ID: id, Title: title, View: t}
}

// unreadSection keeps the place of a list that could not be read: its columns
// over nothing, saying so, and the error with what to change.
func unreadSection(id, title string, cols []view.Column, verr *view.Error) view.Section {
	return view.Section{ID: id, Title: title, View: view.Table{Columns: cols, Empty: view.CouldNotRead(""),
		Warnings: []view.Error{*verr}}}
}

// The lists the page reads. Each names the project its rows are in, from the
// row's own reference: enter on a row runs with what the row holds, and a
// list about you crosses projects.

// readReviews is what waits on your review, as readYou found it, the one opened
// first on top: it has waited longest, and the line has its age, so a list cut at
// its limit must not be the one that leaves it out.
//
// An instance whose GraphQL API could not say still answers the REST listing of
// every open merge request naming you as a reviewer, which the list then holds,
// saying so in a note that grades nothing: the list is all there, with more in it
// than its title claims. The line then says how many wait at most, and neither an
// age nor a number, which would be of a review that may be done.
func (m *morning) readReviews(ctx context.Context, y you) {
	l := reviewList(y.login, m.rows)
	line := view.Pair{Key: l.line, Value: "none"}
	if y.unfiltered != "" {
		note := view.Errorf("gitlab.review.unfiltered",
			"every open merge request naming you as a reviewer, the ones you already reviewed among them").
			WithHint("the GraphQL API leaves those out, and this page could not use it: " + y.unfiltered)
		note.Advisory = true
		_, named, read := readList(ctx, m, l, reviewRow, *note)
		if !read {
			return
		}
		if named.n > 0 {
			line.Value = "at most " + named.String()
		}
		m.say(line)
		return
	}
	t := view.Table{Columns: l.cols}
	for _, n := range y.waiting {
		t.Add(reviewRow(mrRep{IID: n.IID, Title: n.Title, Draft: n.Draft, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
			Author: n.Author, References: refsRep{Full: n.Reference}})...)
	}
	m.lists = append(m.lists, listSection(l.id, l.title, t, y.reviews, l.empty))
	m.count("reviews", tally{n: y.reviews})
	if y.reviews > 0 {
		line.Value = strconv.Itoa(y.reviews)
	}
	if len(y.waiting) > 0 {
		oldest := y.waiting[0].CreatedAt
		m.numbers["oldest_review_age_seconds"] = since(oldest).Seconds()
		if y.reviews == 1 {
			line.Value += ", " + age(oldest) + " old"
		} else {
			line.Value += ", oldest " + age(oldest)
		}
	}
	m.say(line)
}

// reviewList is the REST listing readReviews falls back to: the open merge
// requests naming you as a reviewer, in the order of the query's own.
func reviewList(me string, limit int) list {
	return list{id: "review", title: "Waiting on your review", line: "reviews",
		path: "merge_requests",
		query: url.Values{"scope": {"all"}, "state": {"opened"}, "reviewer_username": {me},
			"order_by": {"created_at"}, "sort": {"asc"}, "per_page": {strconv.Itoa(limit)}},
		// Draft goes after the two before it: it says whether the review is wanted
		// yet. How long it has waited goes last of all.
		cols: []view.Column{col("Project"), {Name: "!", Kind: view.KindNumber}, titleCol(), {Name: "Author", Priority: 3},
			{Name: "Draft", Priority: 2}, {Name: "Opened", Kind: view.KindTimestamp, Priority: 1},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 4}},
		empty: "no merge request waits on your review"}
}

func reviewRow(mr mrRep) []view.Cell {
	return []view.Cell{view.Plain(projectOfReference(mr.References.Full)), view.Count(mr.IID),
		view.Plain(oneLine(mr.Title)), view.Plain(mr.Author.Username), view.Plain(yesNo(mr.Draft)),
		view.Ago(mr.CreatedAt), view.Ago(mr.UpdatedAt)}
}

func (m *morning) readAssigned(ctx context.Context) {
	_, all, read := readList(ctx, m, list{id: "assigned", title: "Assigned to you", line: "assigned",
		path: "issues",
		query: url.Values{"scope": {"assigned_to_me"}, "state": {"opened"}, "order_by": {"updated_at"},
			"sort": {"desc"}, "per_page": {strconv.Itoa(m.rows)}},
		cols: []view.Column{col("Project"), {Name: "#", Kind: view.KindNumber}, titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		empty: "no open issue is assigned to you"}, issueRow)
	if !read {
		return
	}
	m.count("assigned", all)
	if all.n == 0 {
		return
	}
	line := view.Pair{Key: "assigned", Value: all.of("issue")}
	if !all.uncounted {
		line.Figure = "assigned"
	}
	m.say(line)
}

// readIncidents is the open incidents of the project at path, the newest opened
// first: an incident's age is how long it has been open, and the newest is the
// one nobody may be on yet.
func (m *morning) readIncidents(ctx context.Context, path string) {
	incidents, all, read := readList(ctx, m, list{id: "incidents", title: "Open incidents", line: "incidents",
		path: path + "/issues",
		query: url.Values{"issue_type": {"incident"}, "state": {"opened"}, "order_by": {"created_at"},
			"sort": {"desc"}, "per_page": {strconv.Itoa(m.rows)}},
		cols: []view.Column{projectCol(), numberCol("#"), titleCol(), {Name: "Author", Priority: 2},
			{Name: "Opened", Kind: view.KindTimestamp, Priority: 1}, {Name: "Comments", Kind: view.KindNumber, Priority: 3}},
		empty: "no open incidents"}, incidentRow)
	if !read {
		return
	}
	m.count("incidents", all)
	if all.n == 0 {
		return
	}
	m.warn(all.of("open incident"))
	line := view.Pair{Key: "incidents", Value: all.String() + " open", Status: view.GradeWarn}
	if len(incidents) > 0 {
		newest := incidents[0]
		opened := age(newest.CreatedAt)
		if all.uncounted || all.n > 1 {
			opened = "newest " + opened
		}
		// Said before the title, as the lists say it: a tile cuts the end of the line.
		title := clean(newest.Title, 80)
		if newest.Confidential {
			title = "confidential: " + title
		}
		line.Value += ", " + opened + " — " + title
	}
	m.say(line)
}

// keptToMembers reports whether a read was refused for want of a token: of a
// public project, what its owner keeps to its members.
func keptToMembers(verr *view.Error) bool { return verr.Code == "gitlab.token.required" }

// readOpen is the project's open merge requests, the last updated first, and the
// line of how much is open in it. The merge requests are everybody's, yours too:
// the list answers what is open here, and its rows are the ones the line counts.
// It answers the line as the project's facts have it, which say none where the
// summary leaves the line out.
//
// The issues are counted from their listing too: open_issues_count is left out of
// the project for a caller who may not read its issues, anonymous on gitlab.com
// among them, and decodes as a confident zero. A project with its merge requests
// switched off answers 403 to their listing, which would be a warning at every
// refresh over nothing anybody can repair, so it is not asked for them. Nor can
// a caller without a token repair what the project keeps to its members, which is
// left out: a line with nothing in it is no line of a page.
func (m *morning) readOpen(ctx context.Context, path string, p projectRep) view.Pair {
	line := view.Pair{Key: "open"}
	var open []string
	var mrs, issues tally
	var verr *view.Error
	var counted sync.WaitGroup
	counted.Go(func() { issues, verr = m.s.count(ctx, path+"/issues", url.Values{"state": {"opened"}}) })
	defer counted.Wait()
	if p.MergeRequests == nil || *p.MergeRequests {
		said, read := len(m.lines), false
		_, mrs, read = readList(ctx, m, list{id: "mrs", title: "Open merge requests", line: line.Key,
			path: path + "/merge_requests",
			query: url.Values{"state": {"opened"}, "order_by": {"updated_at"}, "sort": {"desc"},
				"per_page": {strconv.Itoa(m.rows)}},
			cols: []view.Column{projectCol(), numberCol("!"), titleCol(), {Name: "Author", Priority: 3},
				{Name: "Draft", Priority: 2}, {Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
			empty: "no open merge requests", membersOnly: true}, openMRRow)
		switch {
		case read:
			m.count("open_mrs", mrs)
			open = append(open, mrs.of("merge request"))
		case len(m.lines) > said:
			// The line readList left in its place, which says why.
			return m.lines[len(m.lines)-1]
		}
	}
	counted.Wait()
	switch {
	case verr == nil:
		m.count("open_issues", issues)
		open = append(open, issues.of("issue"))
	case !keptToMembers(verr):
		m.unread(line.Key, verr)
		return m.lines[len(m.lines)-1]
	}
	line.Value = strings.Join(open, ", ")
	if none := (tally{}); mrs != none || issues != none {
		m.say(line)
	}
	return line
}

func openMRRow(mr mrRep) []view.Cell {
	return []view.Cell{view.Plain(projectOfReference(mr.References.Full)), view.Count(mr.IID),
		view.Plain(oneLine(mr.Title)), view.Plain(mr.Author.Username), view.Plain(yesNo(mr.Draft)), view.Ago(mr.UpdatedAt)}
}

// readRecent is the project's most recently updated open issues, the incidents
// left to their own list; five at most, as many as limit allows. The page's
// alone: it is something to read, and no line of the tile is about it.
func (m *morning) readRecent(ctx context.Context, path string) {
	readList(ctx, m, list{id: "issues", title: "Recent issues", line: "recent issues",
		path: path + "/issues",
		query: url.Values{"issue_type": {"issue"}, "state": {"opened"}, "order_by": {"updated_at"},
			"sort": {"desc"}, "per_page": {strconv.Itoa(min(m.rows, 5))}},
		cols: []view.Column{projectCol(), numberCol("#"), titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		empty: "no open issues"}, issueRow)
}

// issueRow is an issue as the lists about you and the recent issues show it.
func issueRow(i issueRep) []view.Cell {
	return []view.Cell{view.Plain(projectOfReference(i.References.Full)), view.Count(i.IID), view.Plain(issueTitle(i)),
		view.Plain(strings.Join(i.Labels, ", ")), view.Ago(i.UpdatedAt)}
}

func incidentRow(i issueRep) []view.Cell {
	return []view.Cell{view.Plain(projectOfReference(i.References.Full)), view.Count(i.IID), view.Plain(issueTitle(i)),
		view.Plain(i.Author.Username), view.Ago(i.CreatedAt), view.Count(i.UserNotesCount)}
}

// issueTitle is an issue's title in a list, whole. A confidential issue's title is often the
// part that matters, and a list reaches wherever its reader pastes it, so the word goes in
// front, where no width cuts it off.
func issueTitle(i issueRep) string {
	title := oneLine(i.Title)
	if i.Confidential {
		title = "(confidential) " + title
	}
	return title
}

// projectOfReference is the project a reference's full form names: the path
// before its last ! or #. A path holds neither, so the last one is the
// reference's own.
func projectOfReference(full string) string {
	if at := strings.LastIndexAny(full, "!#"); at > 0 {
		return full[:at]
	}
	return ""
}

// branchPipelines is the newest twenty pipelines of the default branch: the
// newest for the project's facts, and among them the ones that finished, for the
// branch's verdict and since when it holds. older is whether the branch has more.
func (s *session) branchPipelines(ctx context.Context, path, branch string) (pipelines []pipelineRep, older bool, verr *view.Error) {
	older, _, verr = s.page(ctx, path+"/pipelines", url.Values{"ref": {branch}, "per_page": {"20"}}, &pipelines)
	if verr != nil {
		return nil, false, verr
	}
	return pipelines, older, nil
}

// redBranch is a branch whose newest finished pipeline failed.
type redBranch struct {
	// latest is that pipeline, the one to open, and first the oldest failure read
	// with no success between the two.
	latest, first pipelineRep
	// bound is whether the branch may have been broken before first: no success
	// was read under it, and the branch has pipelines older than the ones read.
	bound bool
}

// verdict is what the finished ones among pipelines, newest first, say of their
// branch: red, or nil, and whether any of them finished at all.
//
// Only a finished pipeline says whether the branch works. One still going,
// canceled, skipped or waiting on a person says nothing yet: read as the
// newest, it hid a red branch until the next one finished, or for good on a
// branch whose pipelines cancel each other.
func verdict(pipelines []pipelineRep, older bool) (red *redBranch, judged bool) {
	for _, p := range pipelines {
		switch {
		case p.Status == "success":
			if red != nil {
				red.bound = false
			}
			return red, true
		case p.Status != "failed":
		case red == nil:
			red = &redBranch{latest: p, first: p, bound: older}
		default:
			red.first = p
		}
	}
	return red, red != nil
}

func (r redBranch) sinceCell() view.Cell {
	if r.bound {
		return view.Time("at least "+format.Ago(r.first.CreatedAt), r.first.CreatedAt)
	}
	return view.Ago(r.first.CreatedAt)
}

// brokenAt is the commit of the pipeline that broke the branch, by the sha the
// listing has: its title and who wrote it are a request of their own. It is not
// known of a streak that starts before the pipelines read: the oldest of them ran
// on a branch that was red already, and naming its commit would send a person to
// a change that broke nothing.
func (r redBranch) brokenAt() string {
	if r.bound {
		return "before the ones read"
	}
	return r.first.SHA[:min(len(r.first.SHA), shortSHA)]
}

// shortSHA is how much of a commit's sha GitLab's own pages show.
const shortSHA = 8

// sayBranch is the default branch's line and its newest finished pipeline, as a
// row when it failed: what is about to ship broken, deploys being Argo CD's and
// not the forge's to see.
func (m *morning) sayBranch(path, branch string, pipelines []pipelineRep, older bool, verr *view.Error) {
	id, title, key := "branch", "Failing on "+branch, branchKey(branch)
	// The id names the row, there being nothing else to: every pipeline here is
	// of one project and one branch. Red since is never given up: a branch broken
	// an hour ago and one broken a month ago are two different mornings.
	cols := []view.Column{projectCol(), {Name: "ID", Role: view.RoleTitle}, {Name: "Result", Kind: view.KindStatus},
		{Name: "Red since", Kind: view.KindTimestamp}, {Name: "Commit", Priority: 1}, {Name: "Source", Priority: 2},
		{Name: "Started", Kind: view.KindTimestamp, Priority: 3}}
	if verr != nil {
		m.unread(key, verr)
		m.lists = append(m.lists, unreadSection(id, title, cols, verr))
		return
	}
	t := view.Table{Columns: cols}
	line, empty := view.Pair{Key: key, Value: "no finished pipeline", Status: view.GradePlain}, "no finished pipelines on "+branch
	red, judged := verdict(pipelines, older)
	switch {
	case red != nil:
		m.fail(branch + " is red")
		m.numbers["red_age_seconds"] = since(red.first.CreatedAt).Seconds()
		line.Value, line.Status = red.String(), view.GradeFail
		t.Add(view.Plain(listedProject(path)), view.Plain(strconv.FormatInt(red.latest.ID, 10)), pipelineCell(red.latest.Status),
			red.sinceCell(), view.Plain(red.brokenAt()), view.Plain(red.latest.Source), view.Ago(red.latest.CreatedAt))
	case judged:
		line.Value, line.Status = "ok", view.GradeOK
		empty = "the newest finished pipeline on " + branch + " passed"
	}
	m.say(line)
	m.lists = append(m.lists, listSection(id, title, t, len(t.Rows), empty))
}

// String is the branch's line: since when, and the pipeline to look at first, the
// one that broke it. Where that one is not known, the bound alone.
func (r redBranch) String() string {
	if r.bound {
		return "red at least " + age(r.first.CreatedAt)
	}
	return "red " + age(r.first.CreatedAt) + ", since #" + strconv.FormatInt(r.first.ID, 10)
}

// branchKey is what the branch's line is keyed by: its name, unless another line
// of the page has that one, and no more of a long one than leaves the values
// their room.
func branchKey(branch string) string {
	switch strings.ToLower(branch) {
	case view.StatusKey, "project", "reviews", "my mrs", "incidents", "assigned", "recent issues", "account", "version":
		return "branch"
	}
	return format.Clip(branch, 12)
}

// latestPipeline is the newest pipeline as the project's facts name it, led by
// its number: a fact is coloured by the word it begins with, and "pending"
// drew the tile amber over a pipeline waiting its turn. The status line and
// the branch's list carry the verdict.
func latestPipeline(p pipelineRep) string {
	return "#" + strconv.FormatInt(p.ID, 10) + " " + strings.ReplaceAll(p.Status, "_", " ") + ", " +
		p.CreatedAt.UTC().Format(time.RFC3339)
}
