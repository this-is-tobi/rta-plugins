package main

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The pull requests you opened, and what each waits for. The REST API has the
// mergeability, the review and the checks of a pull request on three addresses
// of its own, which for thirty of them is ninety requests a refresh. GraphQL
// answers all of it, and whose the token is, in one, which costs a point of the
// five thousand an hour a user has there, apart from the REST budget. The latest
// release of the repository in view comes with it for the same point.

// mineRead is how many of your open pull requests are read, and so counted:
// GitHub works out whether each one merges as it answers, so a query for more is
// a slow one. A page of more rows than that reads as many as it shows.
const mineRead = 30

// mineQuery asks who the token belongs to and what they have open, and what the
// repository in view last released. Every name in it is in GitHub's reference and
// in the schema of the Enterprise Servers it still supports; one that does not
// know a name refuses the query whole (readMine).
//
// latestRelease is what GitHub calls the latest, never a pre-release, and the list
// is for a repository that has had nothing else: its first may be drafts, which are
// shown to who may push.
const mineQuery = `query($first: Int!, $owner: String!, $name: String!, $named: Boolean!) {
  viewer {
    login
    pullRequests(states: OPEN, first: $first, orderBy: {field: UPDATED_AT, direction: DESC}) {
      totalCount
      nodes {
        number
        title
        isDraft
        updatedAt
        mergeable
        mergeStateStatus
        reviewDecision
        latestOpinionatedReviews(first: 10) { nodes { state } }
        reviewRequests(first: 1) { totalCount }
        statusCheckRollup { state }
        repository { nameWithOwner isArchived }
      }
    }
  }
  repository(owner: $owner, name: $name) @include(if: $named) {
    latestRelease { ...released }
    releases(first: 10, orderBy: {field: CREATED_AT, direction: DESC}) { nodes { ...released } }
  }
}
fragment released on Release { tagName publishedAt isPrerelease isDraft }`

type pullRep struct {
	Number           int       `json:"number"`
	Title            string    `json:"title"`
	IsDraft          bool      `json:"isDraft"`
	UpdatedAt        time.Time `json:"updatedAt"`
	Mergeable        string    `json:"mergeable"`
	MergeStateStatus string    `json:"mergeStateStatus"`
	// ReviewDecision may be null, and where no rule of the repository asks for a
	// review it is: the reviews and the requests for one then say it themselves.
	ReviewDecision string `json:"reviewDecision"`
	Reviews        struct {
		Nodes []*struct {
			State string `json:"state"`
		} `json:"nodes"`
	} `json:"latestOpinionatedReviews"`
	Requests struct {
		Total int `json:"totalCount"`
	} `json:"reviewRequests"`
	// Checks is null for a commit nothing checked, and for checks the token may
	// not read: only the error beside the answer tells the two apart.
	Checks struct {
		State string `json:"state"`
	} `json:"statusCheckRollup"`
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
		IsArchived    bool   `json:"isArchived"`
	} `json:"repository"`

	checksUnread bool
}

type releasedRep struct {
	TagName      string    `json:"tagName"`
	PublishedAt  time.Time `json:"publishedAt"`
	IsPrerelease bool      `json:"isPrerelease"`
	IsDraft      bool      `json:"isDraft"`
}

// releasesRep is the repository in view, null where the token may not read it, as
// is each of its fields the token may not.
type releasesRep struct {
	Latest *releasedRep `json:"latestRelease"`
	List   struct {
		Nodes []*releasedRep `json:"nodes"`
	} `json:"releases"`
}

// mine is who the token belongs to, the pull requests they have open and the latest
// release of the repository in view.
type mine struct {
	login string
	// release is nil where nothing was released, and unreleased why it is not known
	// that anything was. Advisory: nothing waits on it.
	release    *releasedRep
	unreleased *view.Error
	prs        []pullRep
	// total is how many are open in all, read how many of them this knows of, and
	// checksUnread of how many of those it does not know the checks.
	total, read, checksUnread int
	// unread is why the list could not be read, and notes what is missing of one
	// that was. Both are advisory: the lists beside it do not depend on it, and
	// what a token or a server cannot answer is not a person's to repair.
	unread *view.Error
	notes  []view.Error
}

// readMine asks for the first of your open pull requests, the last updated
// first. A query GitHub refuses costs the page that list and nothing else: the
// account is then read by itself, one request more, and the page is what it was
// before there was a query. A token that is refused fails the page here, since
// every request after would end the same.
//
// repo is the repository in view, as owner/name, and "" for none.
func (s *session) readMine(ctx context.Context, first int, repo string) (mine, *view.Error) {
	var answer struct {
		Repository *releasesRep `json:"repository"`
		Viewer     *struct {
			Login        string `json:"login"`
			PullRequests struct {
				Total int        `json:"totalCount"`
				Nodes []*pullRep `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"viewer"`
	}
	owner, name, named := strings.Cut(repo, "/")
	withheld, verr := s.query(ctx, mineQuery, map[string]any{"first": first, "owner": owner, "name": name, "named": named}, &answer)
	if verr == nil && answer.Viewer == nil {
		verr = s.unanswered("")
	}
	if verr != nil {
		if verr.Code == "github.auth.failed" {
			return mine{}, verr
		}
		var me userRep
		if uerr := s.get(ctx, "user", nil, &me); uerr != nil {
			return mine{}, uerr
		}
		verr.Message, verr.Advisory = "your own pull requests could not be read: "+verr.Message, true
		return mine{login: me.Login, unread: verr}, nil
	}

	m := mine{login: answer.Viewer.Login, total: answer.Viewer.PullRequests.Total}
	// The errors about the repository say nothing of the pull requests, and the
	// first of a kind is what a note quotes (reason).
	ofRepo := func(e withheldRep) bool { return len(e.Path) > 0 && e.Path[0] == any("repository") }
	m.release, m.unreleased = answer.Repository.latest(slices.DeleteFunc(slices.Clone(withheld), func(e withheldRep) bool { return !ofRepo(e) }))
	withheld = slices.DeleteFunc(withheld, ofRepo)
	nodes := answer.Viewer.PullRequests.Nodes
	m.read = len(nodes)
	why := ""
	for _, e := range withheld {
		if at := e.checksOf(); at >= 0 && at < len(nodes) && nodes[at] != nil {
			nodes[at].checksUnread = true
			why = e.Message
		}
	}
	hidden := 0
	for _, p := range nodes {
		switch {
		case p == nil:
			hidden++
			m.read--
			continue
		case p.Repository.IsArchived:
			m.total--
			m.read--
			continue
		case p.checksUnread:
			m.checksUnread++
		}
		m.prs = append(m.prs, *p)
	}
	if hidden > 0 {
		note := view.Errorf("github.overview.hidden", "%d of your pull requests could not be read: %s", hidden, reason(withheld)).
			WithHint("GitHub hides one from a token its organization did not authorize, for single sign-on most often")
		note.Advisory = true
		m.notes = append(m.notes, *note)
	}
	if m.checksUnread > 0 {
		note := view.Errorf("github.overview.checks", "the checks of %s could not be read: %s",
			format.CountOf(m.checksUnread, "pull request"), clean(why, 300)).
			WithHint("a fine-grained token cannot be given access to checks on a private repository; " +
				"a classic one with the `repo` scope reads them, and `github.run.list` the Actions runs behind them")
		note.Advisory = true
		m.notes = append(m.notes, *note)
	}
	return m, nil
}

// latest is the release GitHub calls the latest, or the newest pre-release of a
// repository that has released nothing else, and nil for one with neither. withheld
// is what GitHub did not answer of it: nothing found is then no answer.
func (r *releasesRep) latest(withheld []withheldRep) (*releasedRep, *view.Error) {
	switch {
	case r != nil && r.Latest != nil:
		return r.Latest, nil
	case r != nil && len(withheld) == 0:
		for _, one := range r.List.Nodes {
			if one != nil && !one.IsDraft {
				return one, nil
			}
		}
		return nil, nil
	}
	verr := view.Errorf("github.overview.release", "the latest release could not be read: %s", reason(withheld)).
		WithHint("a fine-grained token needs read access to Contents for the releases of a private repository, " +
			"which is to its code as well")
	verr.Advisory = true
	return nil, verr
}

// sayRelease is the line of what the repository last released, left out where that is
// nothing. One that could not be read is said in no colour: nothing waits on it, and
// the permission it takes, to the code, is one a token for the rest of the page has no
// use for.
func (m *morning) sayRelease(yours mine) {
	line := named("release", "")
	switch r := yours.release; {
	case yours.unread != nil, yours.unreleased != nil:
		line.Value = view.CouldNotRead("")
	case r == nil:
		return
	default:
		line.Value = clean(r.TagName, 60) + ", " + format.Ago(r.PublishedAt)
		if r.IsPrerelease {
			line.Value += ", pre-release"
		}
	}
	m.say(line)
}

// need is what a pull request of yours waits on you for, in the order the page
// puts them: one that conflicts cannot be merged whatever its checks say.
type need int

const (
	toRebase need = iota
	toFix
	toMerge
	// notYou is a pull request waiting on a reviewer, on a check still running,
	// or on nobody yet.
	notYou
)

func (p pullRep) needs() need {
	switch {
	case p.Mergeable == "CONFLICTING", p.MergeStateStatus == "DIRTY":
		return toRebase
	case p.Checks.State == "FAILURE", p.Checks.State == "ERROR":
		return toFix
	case p.ready():
		return toMerge
	}
	return notYou
}

// ready is whether nothing is left but to merge it. GitHub says clean of one
// nothing stops, which on a branch no rule protects is so of a pull request
// somebody asked for changes on, or has yet to look at.
func (p pullRep) ready() bool {
	if p.IsDraft || p.MergeStateStatus != "CLEAN" && p.MergeStateStatus != "HAS_HOOKS" {
		return false
	}
	switch p.review() {
	case "changes", "waiting":
		return false
	}
	return true
}

func (p pullRep) checks() string {
	switch p.Checks.State {
	case "":
		if p.checksUnread {
			return view.CouldNotRead("")
		}
		return "none"
	case "SUCCESS":
		return "passed"
	case "FAILURE", "ERROR":
		return "failed"
	}
	return "pending"
}

func (p pullRep) review() string {
	switch p.ReviewDecision {
	case "APPROVED":
		return "approved"
	case "CHANGES_REQUESTED":
		return "changes"
	case "REVIEW_REQUIRED":
		return "waiting"
	}
	approved := false
	for _, r := range p.Reviews.Nodes {
		switch {
		case r == nil:
		case r.State == "CHANGES_REQUESTED":
			return "changes"
		case r.State == "APPROVED":
			approved = true
		}
	}
	switch {
	case approved:
		return "approved"
	case p.Requests.Total > 0:
		return "waiting"
	}
	return "none"
}

// merge is what GitHub says of merging it. A draft is said first, since GitHub
// will not merge one, and mergeable is one that merges although a check failed
// or is still running. It is unknown for the moment GitHub takes to work it out.
func (p pullRep) merge() string {
	switch {
	case p.needs() == toRebase:
		return "conflict"
	case p.IsDraft:
		return "draft"
	case p.ready():
		return "ready"
	case p.MergeStateStatus == "BLOCKED":
		return "blocked"
	case p.MergeStateStatus == "BEHIND":
		return "behind"
	case p.Mergeable == "MERGEABLE":
		return "mergeable"
	}
	return "unknown"
}

// sayMine is the line and the list of your own pull requests. The line counts
// the ones that need you, each once, and is left out when you have none open. It
// says of how many it does not know: a red one among those is in no count, and
// "1 ready" alone would read as the whole of it.
func (m *morning) sayMine(yours mine) {
	m.lists = append(m.lists, yours.section(m.rows))
	line := view.Pair{Key: "my PRs", Status: view.GradePlain}
	if yours.unread != nil {
		line.Value = view.CouldNotRead("")
		m.say(line)
		return
	}
	var needs [notYou + 1]int
	for _, p := range yours.prs {
		needs[p.needs()]++
	}
	m.count("my_open", yours.total)
	m.count("my_conflicts", needs[toRebase])
	m.count("my_ready", needs[toMerge])
	if yours.checksUnread == 0 {
		m.count("my_red", needs[toFix])
	}
	if yours.total == 0 {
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
	line.Value = cmp.Or(strings.Join(parts, ", "), strconv.Itoa(yours.total)+" open")
	var unknown []string
	if yours.read < yours.total {
		unknown = append(unknown, strconv.Itoa(yours.read)+" of "+strconv.Itoa(yours.total)+" read")
	}
	if yours.checksUnread > 0 {
		unknown = append(unknown, "checks of "+strconv.Itoa(yours.checksUnread)+" unread")
	}
	if len(unknown) > 0 {
		line.Value += " (" + strings.Join(unknown, ", ") + ")"
	}
	m.say(line)
}

// section is the list, the rows that need you first. Its cells are drawn plain:
// a check that failed on a branch of yours is your day's work, not something
// broken, and the page grades only what is.
func (m mine) section(limit int) view.Section {
	id, title := "yours", "Your pull requests"
	cols := []view.Column{col("Repo"), {Name: "#", Kind: view.KindNumber}, titleCol(), col("Checks"),
		col("Review"), col("Merge"), {Name: "Updated", Kind: view.KindTimestamp, Priority: 1}}
	if m.unread != nil {
		return unreadSection(id, title, cols, m.unread)
	}
	prs := slices.Clone(m.prs)
	slices.SortStableFunc(prs, func(a, b pullRep) int { return cmp.Compare(a.needs(), b.needs()) })
	t := view.Table{Columns: cols, Warnings: m.notes}
	for _, p := range prs[:min(len(prs), limit)] {
		t.Add(view.Plain(p.Repository.NameWithOwner), view.Count(p.Number), view.Plain(oneLine(p.Title)),
			view.Plain(p.checks()), view.Plain(p.review()), view.Plain(p.merge()), view.Ago(p.UpdatedAt))
	}
	return listSection(id, title, t, m.total, "you have no pull request open")
}

// clean is a sentence GitHub wrote, on one line and no longer than n characters.
func clean(text string, n int) string { return format.Clip(oneLine(text), n) }

// oneLine is text for a cell of a list, whole: how much of it fits is the width's to say, and
// the drawing cuts it there. Cut here, it was cut in json, in csv and for an agent too.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
