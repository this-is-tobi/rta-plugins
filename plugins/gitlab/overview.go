package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func overviewCapability() plugin.Capability {
	// enter on a row opens its own page, in the project its Project column
	// names: the lists about you cross projects, and nothing but the row says
	// which one it is in.
	show := func(target, section string, seed map[string]string) plugin.Action {
		return plugin.Action{Key: "enter", Label: "show", Target: target, Source: plugin.ActionRow, Bare: true,
			Seed: seed, Section: section}
	}
	// The row of `branch` is the newest pipeline that ended, and it failed: there is
	// something to run again and nothing to cancel.
	retry := retryPipeline("R", plugin.ActionRow)
	retry.Section = "branch"
	return cap(plugin.Capability{
		ID:       "gitlab.overview",
		Title:    "Reviews and issues",
		Summary:  "Whether your default branch is red, what waits on your review, and which of your merge requests need you",
		Keywords: []string{"summary", "status", "whoami", "ci"},
		Detailed: true,
		Refresh:  5 * time.Minute,
		Description: "What a maintainer opens the day with, a line each. `status` is the worst of it: fail when the " +
			"newest finished pipeline on the default branch failed, warn for an open incident or a line that could " +
			"not be read. What waits on you changes no colour, and a line with nothing to say is left out.\n\n" +
			"With `project`, a line named for its default branch, `ok` or since when it is red and at which " +
			"pipeline (`at least` where none that passed is among the twenty read), its open `incidents`, read " +
			"from `incident-project` when they are filed there, and `open`, how many merge requests and issues it " +
			"has. With a token, across every project it sees: `reviews` waiting on you and how long ago the oldest " +
			"was opened, `my MRs` in conflict, red or ready to merge, of the thirty last updated, and the issues " +
			"`assigned` to you. One you approved, commented on or asked changes of waits on its author until they " +
			"ask again. With both, `release` is the latest one that is out. With neither there is nothing to read, " +
			"and a tile says what would fill it in.\n\n" +
			"`detail` is the page: those lines, the account and the instance's version, then the list behind each, " +
			"`limit` rows of it and how many there are in all, the five most recently updated issues, and the " +
			"project's facts. The list behind `open` is the project's merge requests, whoever opened them, the last " +
			"updated first. A red branch names the commit that broke it, a merge request of yours its pipeline, " +
			"review and merge, and enter opens a row; R on a red pipeline runs its failed jobs again, once you have " +
			"said so. A pipeline the token may not see reads as none.\n\n" +
			"A refresh of the tile is seven requests and the page nine; without a token, five and six. An instance " +
			"older than GitLab 17.0 refuses the GraphQL query, which costs two more: it leaves out your own merge " +
			"requests and the release, and lists every one naming you as a reviewer.",
		Agent: "Lines: `status` (fail: the default branch is red; warn: an open incident, a line that could not be " +
			"read), a line named for `project`'s default branch (`ok`, or since when it is red), `reviews` waiting " +
			"on the token's user, `my MRs` in conflict, red or ready to merge, `incidents` (in `incident-project` " +
			"when set), `assigned`, `open` (how many merge requests and issues `project` has), `release` " +
			"(the latest). None of the user's work is graded. `detail` adds the lists behind them, `limit` rows each: `branch`, `review` (every " +
			"one naming the user as a reviewer where a note says so), `yours`, `incidents`, `assigned`, `mrs` (open " +
			"in `project`, anyone's), `issues` (recent), `repository` (facts).",
		Run: runOverview,
		Actions: []plugin.Action{
			show("gitlab.pipeline.show", "branch", nil),
			retry,
			show("gitlab.mr.show", "review", map[string]string{"number": "!"}),
			show("gitlab.mr.show", "yours", map[string]string{"number": "!"}),
			show("gitlab.issue.show", "incidents", map[string]string{"number": "#"}),
			show("gitlab.issue.show", "assigned", map[string]string{"number": "#"}),
			show("gitlab.mr.show", "mrs", map[string]string{"number": "!"}),
			show("gitlab.issue.show", "issues", map[string]string{"number": "#"}),
		},
	},
		projectField(),
		limitField("overview.limit", 10, "how many rows each list shows"),
		plugin.Field{Name: "incident-project", Type: plugin.String, Config: "overview.incident-project", Default: "",
			Help: "the project incidents are filed in, by its full path; the overview's own when empty"},
	)
}

// runOverview reads in two rounds, each of them all at once: what is yours and the
// project in view, then everything that needs one of the two. In turn, the page took the
// sum of what the instance takes over each request.
//
// A tile is read again at every refresh for as long as a dashboard is open, so it asks
// for no more than it shows, seven requests: what is yours, the project, its pipelines, the incidents,
// what is assigned to you, and the project's open merge requests and issues. The
// page is two more: the instance's version and the recent issues. Where the
// GraphQL API was of no use, the account and the reviews are a request each on
// top (readYou).
func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		var path string
		if strings.TrimSpace(req.String("project")) != "" {
			p, verr := s.project()
			if verr != nil {
				return nil, verr
			}
			path = p
		}
		var tracker string
		if named := strings.Trim(strings.TrimSpace(req.String("incident-project")), "/"); named != "" {
			p, verr := projectPath(named, "incident-project")
			if verr != nil {
				return nil, verr
			}
			tracker = p
		}
		if s.token == "" && path == "" && tracker == "" {
			return nil, nothingToRead(req)
		}

		detail := req.Bool("detail")
		m := newMorning(s, 1)
		if detail {
			m.rows = req.Int("limit")
		}
		var y you
		var project projectRep
		var denied, refused *view.Error
		var first sync.WaitGroup
		if s.token != "" {
			first.Go(func() { y, denied = s.readYou(ctx, m.rows, max(m.rows, mineRead), listedProject(path)) })
		}
		if path != "" {
			first.Go(func() { refused = s.get(ctx, path, nil, &project) })
		}
		first.Wait()
		// A token refused here fails the whole page, before the lists are asked for:
		// every one of them would be refused the same.
		if denied != nil {
			return nil, denied
		}
		// A project that cannot be read — a token without access to it, in a
		// checkout of one it does not cover — costs the page what is about it, and
		// not the lists about you: the page stands and says why.
		inView := path != "" && refused == nil
		// Incidents filed in a project of their own are read from it whether or
		// not a project is in view: the tracker is named outright, and an
		// on-call's incidents do not depend on the checkout they stand in.
		if tracker == "" && inView {
			tracker = path
		}

		// In the order of the lines.
		var reads []func(*morning)
		var pipelines []pipelineRep
		var unread *view.Error
		var open view.Pair
		var account []view.Pair
		switch {
		case refused != nil:
			reads = append(reads, func(m *morning) { m.unread("project", refused) })
		case inView:
			reads = append(reads, func(m *morning) {
				if project.DefaultBranch != "" {
					var older bool
					pipelines, older, unread = s.branchPipelines(ctx, path, project.DefaultBranch)
					m.sayBranch(path, project.DefaultBranch, pipelines, older, unread)
				}
				// A state somebody chose, and nothing to act on.
				if project.Archived {
					m.say(view.Pair{Key: "project", Value: "archived", Status: view.GradePlain})
				}
			})
		}
		if s.token != "" {
			reads = append(reads, func(m *morning) {
				m.readReviews(ctx, y)
				m.sayYours(y)
			})
		}
		if tracker != "" {
			reads = append(reads, func(m *morning) { m.readIncidents(ctx, tracker) })
		}
		if s.token != "" {
			reads = append(reads, func(m *morning) { m.readAssigned(ctx) })
		}
		if inView {
			reads = append(reads, func(m *morning) {
				open = m.readOpen(ctx, path, project)
				if s.token != "" {
					m.sayRelease(y)
				}
			})
		}
		if detail {
			if inView {
				reads = append(reads, func(m *morning) { m.readRecent(ctx, path) })
			}
			reads = append(reads, func(*morning) { account = s.account(ctx, y.login) })
		}
		m.together(reads...)

		if !detail {
			if s.token == "" {
				return m.summary(view.Pair{Key: "account", Value: "anonymous, sign in to see what waits on you",
					Status: view.GradePlain}), nil
			}
			return m.summary(), nil
		}

		page := plugin.NewPage(ctx, req)
		page.Warn(refused)
		var facts view.View
		if inView {
			facts = projectFacts(project, open, pipelines, unread)
		}
		if s.token == "" {
			note := view.Errorf("gitlab.overview.anonymous",
				"without a token, GitLab cannot say who you are: the merge requests waiting on your review, "+
					"the ones you opened and the issues assigned to you are left out").
				WithHint("a token shows them; it is read from " + tokenSources(req))
			note.Advisory = true
			page.Warn(note)
		}
		page.PutAs("summary", "Summary", m.summary(account...))
		for _, l := range m.lists {
			page.PutAs(l.ID, l.Title, l.View)
		}
		page.PutAs("repository", "Project", facts)
		return page.View(), nil
	})
}

// nothingToRead is the overview of a machine that has given it nothing to be about: no
// project to say how it stands, and no token to say whose reviews and issues. With
// either one the page stands on what it can read.
func nothingToRead(req plugin.Request) *view.Error {
	return view.Errorf("gitlab.overview.empty", "no project named and no token: there is nothing here to say").
		WithHint(req.Surface().InputName("project") + " group/name, or a run inside a clone of a project on this instance, says how " +
			"that one stands; a token says what waits on you, and is read from " + tokenSources(req)).
		WithInput("project").
		WithAbsent("No GitLab token, and no project here — either one fills this tile in.")
}

// account is who the token is, login being "" for no token, and the instance's
// version, where the token may read it.
func (s *session) account(ctx context.Context, login string) []view.Pair {
	if s.token == "" {
		return []view.Pair{named("account", "anonymous — public projects only")}
	}
	rows := []view.Pair{named("account", login)}
	var v struct {
		Version string `json:"version"`
	}
	if verr := s.get(ctx, "version", nil, &v); verr == nil && v.Version != "" {
		rows = append(rows, view.Pair{Key: "version", Value: v.Version})
	}
	return rows
}

// projectFacts is the project at a glance: its path, visibility, default
// branch, what is open in it as readOpen counted it, newest pipeline and last
// activity.
func projectFacts(p projectRep, open view.Pair, pipelines []pipelineRep, pverr *view.Error) view.KeyValue {
	rows := []view.Pair{
		named("project", p.PathWithNamespace),
		{Key: "visibility", Value: p.Visibility},
		named("default branch", p.DefaultBranch),
		open,
	}
	switch {
	case pverr != nil:
		rows = append(rows, view.Pair{Key: "latest pipeline", Value: view.CouldNotRead(pverr.Message)})
	case len(pipelines) > 0:
		rows = append(rows, view.Pair{Key: "latest pipeline", Value: latestPipeline(pipelines[0])})
	}
	if !p.LastActivityAt.IsZero() {
		rows = append(rows, view.Pair{Key: "last activity", Value: p.LastActivityAt.UTC().Format(time.RFC3339)})
	}
	if p.Archived {
		rows = append(rows, view.Pair{Key: "archived", Value: "yes"})
	}
	return view.KeyValue{Pairs: rows}
}

// count is a listing's total from its X-Total header, read off a one-row page.
// GitLab leaves the header out past ten thousand rows, which is then said rather
// than a number it does not have.
func (s *session) count(ctx context.Context, path string, q url.Values) (tally, *view.Error) {
	q.Set("per_page", "1")
	h, verr := s.do(ctx, http.MethodGet, path, q, nil)
	if verr != nil {
		return tally{}, verr
	}
	n, err := strconv.Atoi(h.Get("X-Total"))
	return tally{n: n, uncounted: err != nil}, nil
}
