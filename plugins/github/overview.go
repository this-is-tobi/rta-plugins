package main

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func overviewCapability() plugin.Capability {
	// enter on a row opens its own page, in the repository its Repo column
	// names: the lists about you cross repositories, and nothing but the row
	// says which one it is in.
	show := func(target, section string, seed map[string]string) plugin.Action {
		return plugin.Action{Key: "enter", Label: "show", Target: target, Source: plugin.ActionRow, Bare: true,
			Seed: seed, Section: section}
	}
	number := map[string]string{"number": "#"}
	// A row of `branch` is a workflow's latest run that ended, and it failed: there
	// is something to run again and nothing to cancel.
	retry := retryRun(plugin.ActionRow)
	retry.Section = "branch"
	return cap(plugin.Capability{
		ID:       "github.overview",
		Title:    "Reviews and issues",
		Summary:  "Whether your default branch is red, what waits on your review, and which of your pull requests need you",
		Keywords: []string{"summary", "status", "ratelimit", "whoami", "ci"},
		Detailed: true,
		Refresh:  5 * time.Minute,
		Description: "What a maintainer opens the day with, a line each. `status` is the worst of it: fail when a " +
			"workflow's latest finished run on the default branch failed, warn for an open incident, a line that " +
			"could not be read or under a tenth of the hour's request budget left. What waits on you changes no " +
			"colour. A line with nothing to say is left out, and the budget is said only when it is nearly spent.\n\n" +
			"With `repo`, a line named for its default branch, `ok` or each red workflow and since when (`at " +
			"least` where no run that passed is among the fifty read), and `incidents`, its open issues carrying " +
			"`incident-label`, read from `incident-repo` when they are filed there. With a token, across every " +
			"repository it sees: `reviews` waiting on you and how long ago the oldest was opened, `my PRs` in " +
			"conflict, red or ready to merge, of the thirty last updated, and the issues `assigned` to you. " +
			"With neither there is nothing to read, and a tile says what would fill it in.\n\n" +
			"`detail` is the page: those lines, the account, then the list behind each, `limit` rows of it and how " +
			"many there are in all, the five most recently updated other issues, and the repository's facts. A red " +
			"workflow names the commit that broke it, a pull request of yours its checks, review and merge, and " +
			"enter opens a row; R on a red workflow runs its failed jobs again, once you have said so. A fine-grained token cannot be given the checks of a private repository, and that " +
			"column says so.\n\n" +
			"A refresh of the tile spends two requests of the hour's budget, one point of GraphQL's and three of the " +
			"thirty searches a minute a token has; the page spends five searches. A server that refuses the " +
			"GraphQL query costs one request more, and leaves out only your own pull requests.",
		Agent: "Lines: `status` (fail: the default branch is red; warn: an open incident, a line that could not be " +
			"read, the request budget nearly spent), a line named for `repo`'s default branch (`ok`, or each red " +
			"workflow and since when), `reviews` waiting on the token's user, `my PRs` in conflict, red or ready to " +
			"merge, `incidents` (open issues labelled `incident-label`, in `incident-repo` when set), `assigned`. " +
			"None of the user's work is graded. `detail` adds the lists behind them, up to `limit` rows each: " +
			"`branch`, `review`, `yours`, `incidents`, `assigned`, `issues` (recent), and `repository`'s facts.",
		Run: runOverview,
		Actions: []plugin.Action{
			show("github.run.show", "branch", nil),
			retry,
			show("github.pr.show", "review", number),
			show("github.pr.show", "yours", number),
			show("github.issue.show", "incidents", number),
			show("github.issue.show", "assigned", number),
			show("github.issue.show", "issues", number),
		},
	},
		repoField(),
		limitField("overview.limit", 10, "how many rows each list shows"),
		plugin.Field{Name: "incident-label", Type: plugin.String, Config: "overview.incident-label", Default: "incident",
			Help: "the label an incident carries"},
		plugin.Field{Name: "incident-repo", Type: plugin.String, Config: "overview.incident-repo", Default: "",
			Help: "the repository incidents are filed in, as owner/name; the overview's own when empty"},
	)
}

// runOverview reads one request after another, in the order of the lines. A tile
// is read again at every refresh for as long as a dashboard is open, so it asks
// for no more than it shows: the repository and its runs from the hour's budget,
// one query of GraphQL's, and three searches, for what waits on your review, the
// incidents and what is assigned to you. The page is two searches more, the
// recent issues and the count of open pull requests. What is left of the budget
// is answered for nothing, and the account costs a request only where the query
// was refused (readMine).
func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		var path string
		if strings.TrimSpace(req.String("repo")) != "" {
			p, verr := s.repo()
			if verr != nil {
				return nil, verr
			}
			path = p
		}
		// The tracker reaches the search's query, where a space or a colon starts
		// a qualifier of its own, so it is held to owner/name as repo is.
		tracker := strings.Trim(strings.TrimSpace(req.String("incident-repo")), "/")
		if tracker != "" {
			if _, verr := repoPath(tracker, "incident-repo"); verr != nil {
				return nil, verr
			}
		}
		// A label with nothing in it marks nothing as an incident: there is no
		// list of them then, and no issue is left out of the recent ones.
		label := strings.TrimSpace(strings.ReplaceAll(req.String("incident-label"), `"`, ""))
		if s.token == "" && path == "" && (tracker == "" || label == "") {
			return nil, nothingToRead(req)
		}

		m := &morning{s: s, rows: 1, numbers: map[string]float64{}}
		if req.Bool("detail") {
			m.rows = req.Int("limit")
		}
		// A token refused here fails the whole page: every list after would be
		// refused the same.
		var yours mine
		if s.token != "" {
			read, verr := s.readMine(ctx, max(m.rows, mineRead))
			if verr != nil {
				return nil, verr
			}
			yours = read
		}
		// A repository that cannot be read — a fine-grained token scoped to
		// others, in a checkout of one it does not cover — costs the page
		// what is about it, and not the lists about you: the page stands
		// and says why.
		var repo *repoRep
		var refused *view.Error
		if path != "" {
			var r repoRep
			if refused = s.get(ctx, path, nil, &r); refused != nil {
				m.unread("repository", refused)
			} else {
				repo = &r
				m.readBranch(ctx, path, r.DefaultBranch)
				// A state somebody chose, and nothing to act on.
				if r.Archived {
					m.say(view.Pair{Key: "repository", Value: "archived", Status: view.GradePlain})
				}
			}
		}
		if s.token != "" {
			m.readReviews(ctx)
			m.sayMine(yours)
		}
		// Incidents filed in a tracker of their own are read from it whether or
		// not a repository is in view: the tracker is named outright, and an
		// on-call's incidents do not depend on the checkout they stand in.
		if tracker == "" && repo != nil {
			tracker = listedRepo(path)
		}
		if tracker != "" && label != "" {
			m.readIncidents(ctx, tracker, label)
		}
		if s.token != "" {
			m.readAssigned(ctx)
		}
		if !req.Bool("detail") {
			m.readBudget(ctx)
			if s.token == "" {
				return m.summary(view.Pair{Key: "account", Value: "anonymous, a token shows what waits on you",
					Status: view.GradePlain}), nil
			}
			return m.summary(), nil
		}

		page := plugin.NewPage(ctx, req)
		page.Warn(refused)
		var facts view.View
		if repo != nil {
			m.readRecent(ctx, listedRepo(path), label)
			facts = s.repositoryFacts(ctx, path, *repo)
		}
		m.readBudget(ctx)
		if s.token == "" {
			note := view.Errorf("github.overview.anonymous",
				"without a token, GitHub cannot say who you are: the pull requests waiting on your review, "+
					"the ones you opened and the issues assigned to you are left out").
				WithHint("a token shows them; it is read from " + tokenSources(req))
			note.Advisory = true
			page.Warn(note)
		}
		page.PutAs("summary", "Summary", m.summary(named("account", orElse(yours.login, "anonymous — public repositories only"))))
		for _, l := range m.lists {
			page.PutAs(l.ID, l.Title, l.View)
		}
		page.PutAs("repository", "Repository", facts)
		return page.View(), nil
	})
}

// nothingToRead is the overview of a machine that has given it nothing to be about: no
// repository to say how it stands, and no token to say whose reviews and issues. With
// either one the page stands on what it can read.
func nothingToRead(req plugin.Request) *view.Error {
	return view.Errorf("github.overview.empty", "no repository named and no token: there is nothing here to say").
		WithHint(req.Surface().InputName("repo") + " owner/name, or a run inside a clone of a repository on this server, says how " +
			"that one stands; a token says what waits on you, and is read from " + tokenSources(req)).
		WithInput("repo").
		WithAbsent("No GitHub token, and no repository here — either one fills this tile in.")
}

// readBudget says what is left of the hour's request budget once under a tenth
// of it is, and nothing before: until then no reader does anything about it.
// GitHub answers it for nothing.
func (m *morning) readBudget(ctx context.Context) {
	var limits struct {
		Resources struct {
			Core struct {
				Limit     int   `json:"limit"`
				Remaining int   `json:"remaining"`
				Reset     int64 `json:"reset"`
			} `json:"core"`
		} `json:"resources"`
	}
	if verr := m.s.get(ctx, "rate_limit", nil, &limits); verr != nil {
		// A GitHub Enterprise Server with rate limiting off answers 404 here,
		// which is a server without a budget rather than a failure.
		if verr.Code != "github.notfound" {
			m.unread("requests", verr)
		}
		return
	}
	core := limits.Resources.Core
	if core.Remaining*10 >= core.Limit {
		return
	}
	m.found.Warn("the request budget is nearly spent")
	m.count("requests_left", core.Remaining)
	m.say(view.Pair{Key: "requests", Status: view.GradeWarn, Figure: "requests_left",
		Value: strconv.Itoa(core.Remaining) + " of " + strconv.Itoa(core.Limit) + " left, back to full at " +
			time.Unix(core.Reset, 0).UTC().Format(time.RFC3339)})
}

// repositoryFacts is the repository at a glance: its name, visibility,
// default branch, open issues and pull requests, and last push.
func (s *session) repositoryFacts(ctx context.Context, path string, r repoRep) view.KeyValue {
	rows := []view.Pair{
		named("repository", r.FullName),
		{Key: "visibility", Value: visibility(r)},
		named("default branch", r.DefaultBranch),
	}
	if prs, verr := s.openPRs(ctx, path); verr != nil {
		rows = append(rows, view.Pair{Key: "open", Value: view.CouldNotRead(verr.Message)})
	} else {
		// open_issues_count counts pull requests too; the difference is the issues.
		rows = append(rows, view.Pair{Key: "open", Value: format.CountOf(r.OpenIssues-prs, "issue") + ", " +
			format.CountOf(prs, "pull request")})
	}
	if !r.PushedAt.IsZero() {
		rows = append(rows, view.Pair{Key: "last push", Value: r.PushedAt.UTC().Format(time.RFC3339)})
	}
	if r.Archived {
		rows = append(rows, view.Pair{Key: "archived", Value: "yes"})
	}
	return view.KeyValue{Pairs: rows}
}

// openPRs counts a repository's open pull requests from the search API's
// total, which answers in one request what listing them would take pages for.
func (s *session) openPRs(ctx context.Context, path string) (int, *view.Error) {
	_, total, verr := s.search(ctx, "repo:"+listedRepo(path)+" is:pr is:open", "", "", 1)
	return total, verr
}

func unescape(p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		return u
	}
	return p
}
