package main

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What is yours on the page: who the token belongs to, the merge requests waiting
// on your review and the ones you opened, with what each of those waits for. The
// GraphQL API answers all of it in one request. The REST API cannot leave out the
// reviews you finished, and has the pipeline of a merge request nowhere but on its
// own address, a request for each.

// mineRead is how many of your open merge requests are read, and so counted. A
// page of more rows than that reads as many as it shows.
const mineRead = 30

// youQuery is that request. Every name in it is in GitLab's GraphQL reference
// since the version that introduced reviewStates, 17.0; an instance that does not
// know one refuses the query whole (readYou). An instance also refuses a query
// over the complexity it allows, which gitlab.com sets at 200 for a caller without
// a token: this one scores under 90 at a hundred rows of each list.
//
// The review list is the open merge requests waiting on the token user's review:
// asked and not yet reviewed, a review started and not submitted, or an approval
// taken back. One the reviewer approved, commented on or asked changes of has gone
// back to its author until they ask again — as GitHub drops a review request once
// the review is in, and as GitLab's own merge requests page moves it to the
// reviewer's inactive list. The REST listing cannot leave those out: its reviewer
// is whoever is assigned, whatever they did since, and its not[] takes no
// approver.
//
// The releases are those of the project in view, as many as gitlab.release.show looks
// through for the latest (lastReleases): the ones dated ahead come first.
const youQuery = `query($first: Int!, $mine: Int!, $project: ID!, $named: Boolean!) {
  currentUser {
    username
    reviewRequestedMergeRequests(state: opened, reviewStates: [UNREVIEWED, REVIEW_STARTED, UNAPPROVED], sort: CREATED_ASC, first: $first) {
      count
      nodes { iid title draft createdAt updatedAt author { username } reference(full: true) }
    }
    authoredMergeRequests(state: opened, sort: UPDATED_DESC, first: $mine) {
      count
      nodes {
        iid
        title
        draft
        updatedAt
        reference(full: true)
        conflicts
        detailedMergeStatus
        approved
        approvedBy(first: 1) { nodes { username } }
        reviewers(first: 10) { nodes { mergeRequestInteraction { reviewState } } }
        headPipeline { status }
        project { archived }
      }
    }
  }
  project(fullPath: $project) @include(if: $named) {
    releases(first: 30, sort: RELEASED_AT_DESC) { nodes { tagName releasedAt upcomingRelease } }
  }
}`

// youAnswer is youQuery's data. CurrentUser is null to a caller GitLab does not
// know, and a list null where GitLab declined it: an empty list read off either
// would say nothing waits on a review nobody looked up.
type youAnswer struct {
	CurrentUser *struct {
		Username string `json:"username"`
		Reviews  *struct {
			Count int          `json:"count"`
			Nodes []*reviewRep `json:"nodes"`
		} `json:"reviewRequestedMergeRequests"`
		Mine *struct {
			Count int       `json:"count"`
			Nodes []*ownRep `json:"nodes"`
		} `json:"authoredMergeRequests"`
	} `json:"currentUser"`
	Project *struct {
		Releases *struct {
			Nodes []*releasedRep `json:"nodes"`
		} `json:"releases"`
	} `json:"project"`
}

// releasedRep is one release. Its tag is null to whoever may not read the project's
// code.
type releasedRep struct {
	TagName    string    `json:"tagName"`
	ReleasedAt time.Time `json:"releasedAt"`
	Upcoming   bool      `json:"upcomingRelease"`
}

type reviewRep struct {
	IID       int       `json:"iid,string"`
	Title     string    `json:"title"`
	Draft     bool      `json:"draft"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Author    userRep   `json:"author"`
	Reference string    `json:"reference"`
}

// ownRep is one of your own merge requests.
type ownRep struct {
	IID         int       `json:"iid,string"`
	Title       string    `json:"title"`
	Draft       bool      `json:"draft"`
	UpdatedAt   time.Time `json:"updatedAt"`
	Reference   string    `json:"reference"`
	Conflicts   bool      `json:"conflicts"`
	MergeStatus string    `json:"detailedMergeStatus"`
	// Approved is true as well where no approval is asked for, so it takes
	// ApprovedBy to say that somebody approved.
	Approved   bool `json:"approved"`
	ApprovedBy struct {
		Nodes []userRep `json:"nodes"`
	} `json:"approvedBy"`
	Reviewers struct {
		Nodes []struct {
			Interaction struct {
				ReviewState string `json:"reviewState"`
			} `json:"mergeRequestInteraction"`
		} `json:"nodes"`
	} `json:"reviewers"`
	// Pipeline is null for a merge request without one, and for one whose
	// pipelines the token's user may not see: GitLab does not tell the two apart.
	Pipeline struct {
		Status string `json:"status"`
	} `json:"headPipeline"`
	Project struct {
		Archived bool `json:"archived"`
	} `json:"project"`
}

// you is who the token belongs to and what the one request says of them.
type you struct {
	login string
	// waiting is the merge requests waiting on your review, as far as they were
	// asked for, and reviews how many there are in all. Where unfiltered is set
	// they could not be read this way, for the reason it gives.
	waiting    []reviewRep
	reviews    int
	unfiltered string
	// own is your open merge requests, mine how many there are in all and read how
	// many of them this knows of.
	own        []ownRep
	mine, read int
	// release is the latest release of the project in view that is out, nil where
	// there is none, and unreleased says that it is not known whether there is.
	release    *releasedRep
	unreleased bool
	// unread is why they could not be read. Advisory: the lists beside it do not
	// depend on it, and what an instance cannot answer is not its reader's to
	// repair.
	unread *view.Error
}

// readYou asks for all of that. A query the instance refuses, being older than
// the review states, or cannot be asked where the url input places it, costs the
// page your own merge requests and the filter on the reviews, and nothing else:
// the account is then read by itself, one request more, and the reviews from the
// REST listing (readReviews). A token that is refused fails the page here, since
// every list after it would be refused the same.
//
// project is the full path of the one in view, and "" for none.
func (s *session) readYou(ctx context.Context, reviews, own int, project string) (you, *view.Error) {
	var a youAnswer
	verr := s.graphql(ctx, youQuery, map[string]any{"first": reviews, "mine": own, "project": project, "named": project != ""}, &a)
	if verr != nil && verr.Code == "gitlab.auth.failed" {
		return you{}, verr
	}
	if verr == nil && a.CurrentUser == nil {
		verr = view.Errorf("gitlab.graphql.failed", "it named no account for the token")
	}
	if verr != nil {
		var me userRep
		if uerr := s.get(ctx, "user", nil, &me); uerr != nil {
			return you{}, uerr
		}
		return you{login: me.Username, unreleased: true, unfiltered: verr.Message, unread: withoutYours(s.req.Surface(), verr.Message)}, nil
	}

	y := you{login: a.CurrentUser.Username}
	y.release, y.unreleased = a.latest()
	if r := a.CurrentUser.Reviews; r == nil {
		y.unfiltered = noList
	} else {
		y.reviews = r.Count
		for _, n := range r.Nodes {
			if n != nil {
				y.waiting = append(y.waiting, *n)
			}
		}
	}
	m := a.CurrentUser.Mine
	if m == nil {
		y.unread = withoutYours(s.req.Surface(), noList)
		return y, nil
	}
	y.mine = m.Count
	for _, n := range m.Nodes {
		switch {
		case n == nil:
		// One in an archived project can be neither merged nor pushed to.
		case n.Project.Archived:
			y.mine--
		default:
			y.read++
			y.own = append(y.own, *n)
		}
	}
	return y, nil
}

const noList = "it answered no list"

func withoutYours(sf plugin.Surface, why string) *view.Error {
	verr := view.Errorf("gitlab.overview.yours", "your own merge requests could not be read: the GraphQL API has them, and %s", why).
		WithHint("an instance has every field this asks for since GitLab 17.0; " + sf.CapabilityName("gitlab.mr.list") +
			" reads one project's without it")
	verr.Advisory = true
	return verr
}

// latest is the project's latest release that is out, and whether it is not known. One
// that is still to come is not the latest, as it is not to gitlab.release.show.
func (a youAnswer) latest() (*releasedRep, bool) {
	if a.Project == nil || a.Project.Releases == nil {
		return nil, true
	}
	for _, r := range a.Project.Releases.Nodes {
		if r != nil && !r.Upcoming {
			return r, r.TagName == ""
		}
	}
	return nil, false
}

// sayRelease is the line of what the project last released, left out where that is
// nothing. GitLab has no pre-release. One it does not tell the token is said, in no
// colour: it is a fact of the project's, and nothing waits on it.
func (m *morning) sayRelease(y you) {
	switch {
	case y.unreleased:
		m.say(named("release", view.CouldNotRead("")))
	case y.release != nil:
		m.say(named("release", clean(y.release.TagName, 60)+", "+format.Ago(y.release.ReleasedAt)))
	}
}

// need is what a merge request of yours waits on you for, in the order the page
// puts them: one that conflicts cannot be merged whatever its pipeline says.
type need int

const (
	toRebase need = iota
	toFix
	toMerge
	// notYou is a merge request waiting on a reviewer, on a pipeline still
	// running, or on nobody yet.
	notYou
)

func (o ownRep) needs() need {
	switch {
	case o.Conflicts, o.MergeStatus == "CONFLICT":
		return toRebase
	case o.pipeline() == "failed":
		return toFix
	case o.ready():
		return toMerge
	}
	return notYou
}

// ready is whether nothing is left but to merge it. GitLab says mergeable of one
// no rule of the project stops, and without such rules that is so of a merge
// request a reviewer asked for changes on or has yet to look at, and of one whose
// pipeline is still running.
func (o ownRep) ready() bool {
	if o.Draft || o.MergeStatus != "MERGEABLE" {
		return false
	}
	switch o.pipeline() {
	case "none", "passed", "skipped":
	default:
		return false
	}
	switch o.review() {
	case "changes", "waiting":
		return false
	}
	return true
}

func (o ownRep) pipeline() string {
	switch o.Pipeline.Status {
	case "":
		return "none"
	case "SUCCESS":
		return "passed"
	case "FAILED", "SKIPPED", "MANUAL", "CANCELED":
		return strings.ToLower(o.Pipeline.Status)
	case "CANCELING":
		return "canceled"
	}
	return "pending"
}

// review is where the review stands. The merge status names the first thing that
// holds a merge request and nothing of what does not, so it says neither that
// somebody asked for changes nor that nobody looked yet on a project that makes
// no rule of it: that is read from the reviewers.
func (o ownRep) review() string {
	awaited, answered := false, false
	for _, r := range o.Reviewers.Nodes {
		switch r.Interaction.ReviewState {
		case "REQUESTED_CHANGES":
			return "changes"
		case "APPROVED", "REVIEWED":
			answered = true
		default:
			awaited = true
		}
	}
	switch {
	case o.Approved && len(o.ApprovedBy.Nodes) > 0:
		return "approved"
	case awaited:
		return "waiting"
	case answered:
		return "reviewed"
	case !o.Approved:
		return "waiting"
	}
	return "none"
}

// merge is what GitLab says of merging it. A draft is said first, since GitLab
// will not merge one, and mergeable is one that merges although its pipeline
// failed or is still running. It is unknown while GitLab works it out.
func (o ownRep) merge() string {
	switch {
	case o.needs() == toRebase:
		return "conflict"
	case o.Draft:
		return "draft"
	case o.ready():
		return "ready"
	}
	switch o.MergeStatus {
	case "MERGEABLE":
		return "mergeable"
	case "NEED_REBASE":
		return "behind"
	case "", "CHECKING", "UNCHECKED", "PREPARING", "APPROVALS_SYNCING":
		return "unknown"
	}
	return "blocked"
}

// sayYours is the line and the list of your own merge requests. The line counts
// the ones that need you, each once, and is left out when you have none open. It
// says of how many it does not know: a red one among those is in no count, and
// "1 ready" alone would read as the whole of it.
func (m *morning) sayYours(y you) {
	m.lists = append(m.lists, y.ownSection(m.rows))
	line := view.Pair{Key: "my MRs", Status: view.GradePlain}
	if y.unread != nil {
		line.Value = view.CouldNotRead("")
		m.say(line)
		return
	}
	var needs [notYou + 1]int
	for _, o := range y.own {
		needs[o.needs()]++
	}
	for name, n := range map[string]int{"my_open": y.mine, "my_conflicts": needs[toRebase], "my_red": needs[toFix], "my_ready": needs[toMerge]} {
		m.count(name, tally{n: n})
	}
	if y.mine == 0 {
		return
	}
	var parts []string
	for n, words := range []string{
		toRebase: format.CountOf(needs[toRebase], "conflict"),
		toFix:    strconv.Itoa(needs[toFix]) + " red",
		toMerge:  strconv.Itoa(needs[toMerge]) + " ready",
	} {
		if needs[n] > 0 {
			parts = append(parts, words)
		}
	}
	line.Value = cmp.Or(strings.Join(parts, ", "), strconv.Itoa(y.mine)+" open")
	if y.read < y.mine {
		line.Value += " (" + strconv.Itoa(y.read) + " of " + strconv.Itoa(y.mine) + " read)"
	}
	m.say(line)
}

// ownSection is the list of your own merge requests, the ones that need you
// first. Its cells are drawn plain: a pipeline that failed on a branch of yours is
// your day's work, not something broken, and the page grades only what is.
func (y you) ownSection(limit int) view.Section {
	id, title := "yours", "Your merge requests"
	cols := []view.Column{col("Project"), {Name: "!", Kind: view.KindNumber}, titleCol(), col("Pipeline"), col("Review"),
		col("Merge"), {Name: "Updated", Kind: view.KindTimestamp, Priority: 1}}
	if y.unread != nil {
		return unreadSection(id, title, cols, y.unread)
	}
	own := slices.Clone(y.own)
	slices.SortStableFunc(own, func(a, b ownRep) int { return cmp.Compare(a.needs(), b.needs()) })
	t := view.Table{Columns: cols}
	for _, o := range own[:min(len(own), limit)] {
		t.Add(view.Plain(projectOfReference(o.Reference)), view.Count(o.IID), view.Plain(oneLine(o.Title)),
			view.Plain(o.pipeline()), view.Plain(o.review()), view.Plain(o.merge()), view.Ago(o.UpdatedAt))
	}
	return listSection(id, title, t, y.mine, "you have no merge request open")
}

// clean is a sentence somebody wrote, on one line and no longer than n characters.
func clean(text string, n int) string { return format.Clip(oneLine(text), n) }

// oneLine is text for a cell of a list, whole: how much of it fits is the width's to say, and
// the drawing cuts it there. Cut here, it was cut in json, in csv and for an agent too.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
