package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The overview's page asks one forge an SRE's morning question: what is
// waiting on me, and is the project I work on healthy. The lists about you
// come first, across every project the token sees; then the lists about the
// project in view; then its facts — under one line, status, that answers the
// question on a tile too small to show a list.

// morning is what the page found, for the line that sums it up.
type morning struct {
	// branch is the default branch of the project in view, and red whether
	// its newest finished pipeline failed.
	branch string
	red    bool
	// incidents is the open incidents, waiting the merge requests waiting on
	// your review, and assigned the issues assigned to you.
	incidents, waiting, assigned int
	// unfiltered is whether waiting counts every open merge request naming you
	// as a reviewer, the reviews you finished among them: the REST listing's
	// count, on an instance whose GraphQL API could not tell them apart.
	unfiltered bool
	// unread names each list that could not be read, as the line says it.
	unread []string
	// warns is anything else a person should act on: an archived project.
	warns []string
}

// status leads with what grades it — fail for a red branch; warn for an open
// incident, a list it could not read or another warning — and counts what is
// waiting on you after, which grades nothing: a review waiting is the day's
// work, not something wrong, and a tile amber every morning somebody asked
// for one is a tile nobody reads.
func (m morning) status() string {
	var parts []string
	if m.red {
		parts = append(parts, m.branch+" is red")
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
	case m.red:
		grade = "fail"
	case len(parts) > 0:
		grade = "warn"
	}
	if m.waiting > 0 {
		verb, what := "wait", "on your review"
		if m.unfiltered {
			verb, what = "name", "you as a reviewer"
		}
		if m.waiting == 1 {
			verb += "s"
		}
		parts = append(parts, format.CountOf(m.waiting, "merge request")+" "+verb+" "+what)
	}
	if m.assigned > 0 {
		parts = append(parts, format.CountOf(m.assigned, "issue")+" assigned to you")
	}
	if len(parts) == 0 {
		return grade
	}
	return grade + " — " + strings.Join(parts, " · ")
}

// list is one of the page's lists, as a GitLab listing answers it.
type list struct {
	id, title string
	// unread is how the status line names the list when it could not be read.
	unread string
	path   string
	query  url.Values
	cols   []view.Column
	empty  string
}

// readList reads one list: its section, and how many the listing holds in
// all; or, when it could not be read, its place kept with why, and the line
// told so. notes go on the list as read, and nowhere when it could not be.
func readList[T any](ctx context.Context, s *session, l list, m *morning, row func(T) []view.Cell,
	notes ...view.Error) (view.Section, int) {
	var items []T
	h, verr := s.do(ctx, http.MethodGet, l.path, l.query, &items)
	if verr != nil {
		m.unread = append(m.unread, l.unread)
		return unreadSection(l.id, l.title, l.cols, verr), 0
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
	if err != nil && (h.Get("X-Next-Page") != "" || strings.Contains(h.Get("Link"), `rel="next"`)) {
		note := view.Errorf("gitlab.list.uncounted", "more than 10000 in all; GitLab counts no further")
		note.Advisory = true
		t.Warnings = append(t.Warnings, *note)
	}
	return listSection(l.id, l.title, t, total, l.empty), max(total, len(t.Rows))
}

// listSection is a list as the page shows it. Total is the listing's, so a
// list cut at its limit says how many there are in all; the partial warning
// the listings carry would turn the tile amber over nothing a person can act
// on, since a list of the ten newest is the whole of what it claims to be.
func listSection(id, title string, t view.Table, total int, empty string) view.Section {
	t.Total = max(total, len(t.Rows))
	if len(t.Rows) == 0 {
		t.Empty = empty
	}
	return view.Section{ID: id, Title: title, View: t}
}

// unreadSection keeps the place of a list that could not be read: its columns
// over nothing, saying so, and the error with what to change. The warning
// turns the tile amber, which is what the page is for: something a person can
// act on.
func unreadSection(id, title string, cols []view.Column, verr *view.Error) view.Section {
	return view.Section{ID: id, Title: title, View: view.Table{Columns: cols, Empty: view.CouldNotRead(""),
		Warnings: []view.Error{*verr}}}
}

// The lists the page reads. Each names the project its rows are in, from the
// row's own reference: enter on a row runs with what the row holds, and a
// list about you crosses projects.

// reviewQuery is the open merge requests waiting on the token user's review:
// asked and not yet reviewed, a review started and not submitted, or an
// approval taken back. One the reviewer approved, commented on or asked
// changes of has gone back to its author until they ask again — as GitHub
// drops a review request once the review is in, and as GitLab's own merge
// requests page moves it to the reviewer's inactive list. The REST listing
// cannot leave those out: its reviewer is whoever is assigned, whatever they
// did since, and its not[] takes no approver.
const reviewQuery = `query($first: Int!) { currentUser { reviewRequestedMergeRequests(state: opened, ` +
	`reviewStates: [UNREVIEWED, REVIEW_STARTED, UNAPPROVED], sort: UPDATED_DESC, first: $first) { ` +
	`count nodes { iid title draft updatedAt author { username } reference(full: true) } } } }`

// reviewAnswer is reviewQuery's data. CurrentUser is null to a caller GitLab
// does not know, and Reviews null where GitLab declined the list: an empty
// list read off either would say nothing waits on a review nobody looked up.
type reviewAnswer struct {
	CurrentUser *struct {
		Reviews *struct {
			Count int `json:"count"`
			Nodes []struct {
				IID       int       `json:"iid,string"`
				Title     string    `json:"title"`
				Draft     bool      `json:"draft"`
				UpdatedAt time.Time `json:"updatedAt"`
				Author    userRep   `json:"author"`
				Reference string    `json:"reference"`
			} `json:"nodes"`
		} `json:"reviewRequestedMergeRequests"`
	} `json:"currentUser"`
}

// readReviews is the review list: what waits on your review, from the GraphQL
// API. An instance whose GraphQL API cannot say — older than the review state
// filter, or not where the url input places it — still answers the REST
// listing of every open merge request naming you as a reviewer, which the list
// then holds, saying so in a note that grades nothing: the list is all there,
// with more in it than its title claims.
func (s *session) readReviews(ctx context.Context, me string, limit int, m *morning) (view.Section, int) {
	l := reviewList(me, limit)
	var a reviewAnswer
	verr := s.graphql(ctx, reviewQuery, map[string]any{"first": limit}, &a)
	if verr == nil && a.CurrentUser != nil && a.CurrentUser.Reviews != nil {
		t := view.Table{Columns: l.cols}
		for _, n := range a.CurrentUser.Reviews.Nodes {
			t.Add(reviewRow(mrRep{IID: n.IID, Title: n.Title, Draft: n.Draft, UpdatedAt: n.UpdatedAt, Author: n.Author,
				References: refsRep{Full: n.Reference}})...)
		}
		total := a.CurrentUser.Reviews.Count
		return listSection(l.id, l.title, t, total, l.empty), max(total, len(t.Rows))
	}
	why := "it answered no list"
	if verr != nil {
		why = verr.Message
	}
	m.unfiltered = true
	note := view.Errorf("gitlab.review.unfiltered",
		"every open merge request naming you as a reviewer, the ones you already reviewed among them").
		WithHint("the GraphQL API leaves those out, and this page could not use it: " + why)
	note.Advisory = true
	return readList(ctx, s, l, m, reviewRow, *note)
}

// reviewList is the REST listing readReviews falls back to: the open merge
// requests naming you as a reviewer, newest first.
func reviewList(me string, limit int) list {
	return list{id: "review", title: "Waiting on your review", unread: "the reviews waiting on you",
		path: "merge_requests",
		query: url.Values{"scope": {"all"}, "state": {"opened"}, "reviewer_username": {me},
			"order_by": {"updated_at"}, "sort": {"desc"}, "per_page": {strconv.Itoa(limit)}},
		// Draft is the last of the three to go: it says whether the review is
		// wanted yet.
		cols: []view.Column{col("Project"), {Name: "!", Kind: view.KindNumber}, titleCol(), {Name: "Author", Priority: 2},
			{Name: "Draft", Priority: 1}, {Name: "Updated", Kind: view.KindTimestamp, Priority: 3}},
		empty: "no merge request waits on your review"}
}

func reviewRow(mr mrRep) []view.Cell {
	return []view.Cell{view.Plain(projectOfReference(mr.References.Full)), view.Count(mr.IID),
		view.Plain(format.Clip(mr.Title, 80)), view.Plain(mr.Author.Username), view.Plain(yesNo(mr.Draft)),
		stampCell(mr.UpdatedAt)}
}

func assignedList(limit int) list {
	return list{id: "assigned", title: "Assigned to you", unread: "the issues assigned to you",
		path: "issues",
		query: url.Values{"scope": {"assigned_to_me"}, "state": {"opened"}, "order_by": {"updated_at"},
			"sort": {"desc"}, "per_page": {strconv.Itoa(limit)}},
		cols: []view.Column{col("Project"), {Name: "#", Kind: view.KindNumber}, titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		empty: "no open issue is assigned to you"}
}

// incidentList is the open incidents of the project at path, the newest
// opened first: an incident's age is how long it has been open.
func incidentList(path string, limit int) list {
	return list{id: "incidents", title: "Open incidents", unread: "the incidents",
		path: path + "/issues",
		query: url.Values{"issue_type": {"incident"}, "state": {"opened"}, "order_by": {"created_at"},
			"sort": {"desc"}, "per_page": {strconv.Itoa(limit)}},
		cols: []view.Column{projectCol(), numberCol("#"), titleCol(), {Name: "Author", Priority: 2},
			{Name: "Opened", Kind: view.KindTimestamp, Priority: 1}, {Name: "Comments", Kind: view.KindNumber, Priority: 3}},
		empty: "no open incidents"}
}

// recentList is the project's most recently updated open issues, the
// incidents left to their own list; five at most, as many as limit allows.
func recentList(path string, limit int) list {
	return list{id: "issues", title: "Recent issues", unread: "the recent issues",
		path: path + "/issues",
		query: url.Values{"issue_type": {"issue"}, "state": {"opened"}, "order_by": {"updated_at"},
			"sort": {"desc"}, "per_page": {strconv.Itoa(min(limit, 5))}},
		cols: []view.Column{projectCol(), numberCol("#"), titleCol(), {Name: "Labels", Priority: 2},
			{Name: "Updated", Kind: view.KindTimestamp, Priority: 1}},
		empty: "no open issues"}
}

// issueRow is an issue as the lists about you and the recent issues show it.
// A confidential issue's title is often the part that matters, and a list
// reaches wherever its reader pastes it.
func issueRow(i issueRep) []view.Cell {
	return []view.Cell{view.Plain(projectOfReference(i.References.Full)), view.Count(i.IID), view.Plain(issueTitle(i)),
		view.Plain(format.Clip(strings.Join(i.Labels, ", "), 60)), stampCell(i.UpdatedAt)}
}

func incidentRow(i issueRep) []view.Cell {
	return []view.Cell{view.Plain(projectOfReference(i.References.Full)), view.Count(i.IID), view.Plain(issueTitle(i)),
		view.Plain(i.Author.Username), stampCell(i.CreatedAt), view.Count(i.UserNotesCount)}
}

func issueTitle(i issueRep) string {
	title := format.Clip(i.Title, 80)
	if i.Confidential {
		title += " (confidential)"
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
	older, verr = s.page(ctx, path+"/pipelines", url.Values{"ref": {branch}, "per_page": {"20"}}, &pipelines)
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

// branchSection is the default branch's newest finished pipeline, as a row
// when it failed: what is about to ship broken, deploys being Argo CD's and
// not the forge's to see.
func branchSection(path, branch string, pipelines []pipelineRep, older bool, verr *view.Error, m *morning) view.Section {
	id, title := "branch", "Failing on "+branch
	// The id names the row, there being nothing else to: every pipeline here is
	// of one project and one branch. Red since is never given up: a branch broken
	// an hour ago and one broken a month ago are two different mornings.
	cols := []view.Column{projectCol(), {Name: "ID", Role: view.RoleTitle}, {Name: "Result", Kind: view.KindStatus},
		{Name: "Red since", Kind: view.KindTimestamp}, {Name: "Commit", Priority: 1}, {Name: "Source", Priority: 2},
		{Name: "Started", Kind: view.KindTimestamp, Priority: 3}}
	if verr != nil {
		m.unread = append(m.unread, branch+"'s pipelines")
		return unreadSection(id, title, cols, verr)
	}
	t := view.Table{Columns: cols}
	empty := "no finished pipelines on " + branch
	red, judged := verdict(pipelines, older)
	if judged {
		empty = "the newest finished pipeline on " + branch + " passed"
	}
	if red != nil {
		m.red = true
		t.Add(view.Plain(listedProject(path)), view.Plain(strconv.FormatInt(red.latest.ID, 10)), pipelineCell(red.latest.Status),
			red.sinceCell(), view.Plain(red.brokenAt()), view.Plain(red.latest.Source), view.Ago(red.latest.CreatedAt))
	}
	return listSection(id, title, t, len(t.Rows), empty)
}

// latestPipeline is the newest pipeline as the project's facts name it, led by
// its number: a fact is coloured by the word it begins with, and "pending"
// drew the tile amber over a pipeline waiting its turn. The status line and
// the branch's list carry the verdict.
func latestPipeline(p pipelineRep) string {
	return "#" + strconv.FormatInt(p.ID, 10) + " " + strings.ReplaceAll(p.Status, "_", " ") + ", " +
		p.CreatedAt.UTC().Format(time.RFC3339)
}
