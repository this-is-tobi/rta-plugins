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
	// names: a bare action runs with what the row holds and nothing else.
	show := func(target, section string, seed map[string]string) plugin.Action {
		return plugin.Action{Key: "enter", Label: "show", Target: target, Source: plugin.ActionRow, Bare: true,
			Seed: seed, Section: section}
	}
	number := map[string]string{"number": "#"}
	return cap(plugin.Capability{
		ID:       "github.overview",
		Title:    "Reviews and issues",
		Summary:  "Reviews waiting on you, issues assigned to you, and the repository's red workflows, incidents and recent issues",
		Keywords: []string{"summary", "status", "ratelimit", "whoami", "ci"},
		Refresh:  5 * time.Minute,
		Description: "A page of short lists under one line. `status` is the verdict: fail when a workflow's latest " +
			"finished run on the default branch failed; warn for an open incident, a list that could not be read, " +
			"under a tenth of the hour's request budget left or an archived repository; ok otherwise. It also " +
			"counts the pull requests waiting on your review and the issues assigned to you, which change no " +
			"colour. Then the account the token belongs to and its budget. With a token, across every " +
			"repository it sees: the pull requests waiting on your review, the ones you opened with where " +
			"their checks, review and merge stand (the ones in conflict, failed or ready first, of the thirty " +
			"last updated), and the issues assigned to you. With " +
			"`repo`, the workflows failing on its default branch, each with since when and the commit that broke " +
			"it (a streak older than the fifty runs read says `at least`), its open incidents — issues carrying " +
			"`incident-label`, read from `incident-repo` when incidents are filed there — its five most " +
			"recently updated other issues, and its facts. Each list shows `limit` rows, says how many there " +
			"are in all, and opens a row's own page. A refresh spends at most three requests of the hour's " +
			"budget, one point of the hour's GraphQL budget and five searches of the thirty a minute a token has.",
		Agent: "A page: `summary` (`status`: fail for a red default branch, warn for an open incident or a list " +
			"it could not read, counting the reviews waiting on the token's user and the issues assigned to them; " +
			"the account; the request budget), then lists of up to `limit` rows: `review`, `yours` (the user's own " +
			"open pull requests) and `assigned` across repositories, with a token; `branch` (workflows whose latest " +
			"finished run on the default branch failed, since when, the commit that broke it), `incidents` (open " +
			"issues labelled `incident-label`, in `incident-repo` when set) and `issues` (the five most recently " +
			"updated) for `repo`; `repository` (its facts). Every row names its Repo.",
		Run: runOverview,
		Actions: []plugin.Action{
			show("github.pr.show", "review", number),
			show("github.pr.show", "yours", number),
			show("github.issue.show", "assigned", number),
			show("github.run.show", "branch", nil),
			show("github.issue.show", "incidents", number),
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

// runOverview reads the page one request after another: the repository and its
// runs from the hour's budget, one query of GraphQL's, and a search for each of
// four lists and for the count of open pull requests. What is left of the budget
// is asked for nothing, and the account costs a request only where the query was
// refused (readMine).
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
		limit := req.Int("limit")

		var m morning
		// A token refused here fails the whole page: every list after would be
		// refused the same.
		var yours mine
		if s.token != "" {
			m, verr := s.readMine(ctx, max(limit, mineRead))
			if verr != nil {
				return nil, verr
			}
			yours = m
		}
		summary := s.summary(ctx, yours.login, &m)
		page := plugin.NewPage(ctx, req)
		var lists []view.Section
		if s.token != "" {
			review, waiting := s.read(ctx, reviewList(limit), &m)
			assigned, onMe := s.read(ctx, assignedList(limit), &m)
			m.waiting, m.assigned = waiting, onMe
			lists = append(lists, review, yours.section(limit), assigned)
		} else {
			note := view.Errorf("github.overview.anonymous",
				"without a token, GitHub cannot say who you are: the pull requests waiting on your review "+
					"and the issues assigned to you are left out").
				WithHint("a token shows them; it is read from " + tokenSources(req))
			note.Advisory = true
			page.Warn(note)
		}

		var facts view.View
		var repo string
		if path != "" {
			// A repository that cannot be read — a fine-grained token scoped to
			// others, in a checkout of one it does not cover — costs the page
			// what is about it, and not the lists about you: the page stands
			// and says why.
			var r repoRep
			if verr := s.get(ctx, path, nil, &r); verr != nil {
				m.unread = append(m.unread, listedRepo(path))
				page.Warn(verr)
			} else {
				repo = listedRepo(path)
				m.branch = r.DefaultBranch
				lists = append(lists, s.branchSection(ctx, path, r.DefaultBranch, &m))
				facts = s.repositoryFacts(ctx, path, r, &m)
			}
		}
		// Incidents filed in a tracker of their own are read from it whether or
		// not a repository is in view: the tracker is named outright, and an
		// on-call's incidents do not depend on the checkout they stand in.
		if tracker == "" {
			tracker = repo
		}
		if tracker != "" && label != "" {
			incidents, open := s.read(ctx, incidentList(tracker, label, limit), &m)
			m.incidents = open
			lists = append(lists, incidents)
		}
		if repo != "" {
			recent, _ := s.read(ctx, recentList(repo, label, limit), &m)
			lists = append(lists, recent)
		}

		page.PutAs("summary", "Summary", view.KeyValue{Pairs: append([]view.Pair{{Key: "status", Value: m.status()}}, summary...)})
		for _, l := range lists {
			page.PutAs(l.ID, l.Title, l.View)
		}
		page.PutAs("repository", "Repository", facts)
		return page.View(), nil
	})
}

// summary is who the token is, login being "" for no token, and what is left of
// the hour's request budget, which GitHub answers for nothing.
func (s *session) summary(ctx context.Context, login string, m *morning) []view.Pair {
	rows := []view.Pair{{Key: "account", Value: orElse(login, "anonymous — public repositories only")}}

	var limits struct {
		Resources struct {
			Core struct {
				Limit     int   `json:"limit"`
				Remaining int   `json:"remaining"`
				Reset     int64 `json:"reset"`
			} `json:"core"`
		} `json:"resources"`
	}
	if verr := s.get(ctx, "rate_limit", nil, &limits); verr != nil {
		// A GitHub Enterprise Server with rate limiting off answers 404 here,
		// which is a server without a budget rather than a failure.
		if verr.Code != "github.notfound" {
			rows = append(rows, view.Pair{Key: "requests left", Value: view.CouldNotRead(verr.Message)})
		}
	} else if core := limits.Resources.Core; core.Limit > 0 {
		rows = append(rows, view.Pair{Key: "requests left", Value: strconv.Itoa(core.Remaining) + " of " +
			strconv.Itoa(core.Limit) + ", back to full at " + time.Unix(core.Reset, 0).UTC().Format(time.RFC3339)})
		if core.Remaining*10 < core.Limit {
			m.warns = append(m.warns, "under a tenth of the request budget left")
		}
	}
	return rows
}

// repositoryFacts is the repository at a glance: its name, visibility,
// default branch, open issues and pull requests, and last push.
func (s *session) repositoryFacts(ctx context.Context, path string, r repoRep, m *morning) view.KeyValue {
	rows := []view.Pair{
		{Key: "repository", Value: r.FullName},
		{Key: "visibility", Value: visibility(r)},
		{Key: "default branch", Value: r.DefaultBranch},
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
		m.warns = append(m.warns, "archived")
	}
	return view.KeyValue{Pairs: rows}
}

// openPRs counts a repository's open pull requests from the search API's
// total, which answers in one request what listing them would take pages for.
func (s *session) openPRs(ctx context.Context, path string) (int, *view.Error) {
	_, total, verr := s.search(ctx, "repo:"+listedRepo(path)+" is:pr is:open", "", 1)
	return total, verr
}

func unescape(p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		return u
	}
	return p
}
