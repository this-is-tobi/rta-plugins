package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
			"pipeline (`at least` where none that passed is among the twenty read), and its open `incidents`, read " +
			"from `incident-project` when they are filed there. With a token, across every project it sees: " +
			"`reviews` waiting on you and how long ago the oldest was opened, `my MRs` in conflict, red or ready to " +
			"merge, of the thirty last updated, and the issues `assigned` to you. One you approved, commented on or " +
			"asked changes of waits on its author until they ask again. With neither there is nothing to read, and a " +
			"tile says what would fill it in.\n\n" +
			"`detail` is the page: those lines, the account and the instance's version, then the list behind each, " +
			"`limit` rows of it and how many there are in all, the five most recently updated issues, and the " +
			"project's facts. A red branch names the commit that broke it, a merge request of yours its pipeline, " +
			"review and merge, and enter opens a row; R on a red pipeline runs its failed jobs again, once you have " +
			"said so. A pipeline the token may not see reads as none.\n\n" +
			"A refresh of the tile is five requests and the page nine. An instance older than GitLab 17.0 refuses " +
			"the GraphQL query, which costs two more: it leaves out your own merge requests, and lists every one " +
			"naming you as a reviewer.",
		Agent: "Lines: `status` (fail: the default branch is red; warn: an open incident, a line that could not be " +
			"read), a line named for `project`'s default branch (`ok`, or since when it is red), `reviews` waiting " +
			"on the token's user, `my MRs` in conflict, red or ready to merge, `incidents` (in `incident-project` " +
			"when set), `assigned`. None of the user's work is graded. `detail` adds the lists behind them, up to " +
			"`limit` rows each: `branch`, `review` (every one naming the user as a reviewer where a note says so), " +
			"`yours`, `incidents`, `assigned`, `issues` (recent), and `repository`, the project's facts.",
		Run: runOverview,
		Actions: []plugin.Action{
			show("gitlab.pipeline.show", "branch", nil),
			retry,
			show("gitlab.mr.show", "review", map[string]string{"number": "!"}),
			show("gitlab.mr.show", "yours", map[string]string{"number": "!"}),
			show("gitlab.issue.show", "incidents", map[string]string{"number": "#"}),
			show("gitlab.issue.show", "assigned", map[string]string{"number": "#"}),
			show("gitlab.issue.show", "issues", map[string]string{"number": "#"}),
		},
	},
		projectField(),
		limitField("overview.limit", 10, "how many rows each list shows"),
		plugin.Field{Name: "incident-project", Type: plugin.String, Config: "overview.incident-project", Default: "",
			Help: "the project incidents are filed in, by its full path; the overview's own when empty"},
	)
}

// runOverview reads one request after another. A tile is read again at every
// refresh for as long as a dashboard is open, so it asks for no more than it
// shows, five requests: what is yours, the project, its pipelines, the incidents
// and what is assigned to you. The page is four more: the instance's version, the
// recent issues, and the counts of the project's open issues and merge requests.
// Where the GraphQL API was of no use, the account and the reviews are a request
// each on top (readYou).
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

		m := &morning{s: s, rows: 1, numbers: map[string]float64{}}
		if req.Bool("detail") {
			m.rows = req.Int("limit")
		}
		// A token refused here fails the whole page: every list after would be
		// refused the same.
		var y you
		if s.token != "" {
			read, verr := s.readYou(ctx, m.rows, max(m.rows, mineRead))
			if verr != nil {
				return nil, verr
			}
			y = read
		}
		// A project that cannot be read — a token without access to it, in a
		// checkout of one it does not cover — costs the page what is about it, and
		// not the lists about you: the page stands and says why.
		var project *projectRep
		var pipelines []pipelineRep
		var refused, unread *view.Error
		if path != "" {
			var p projectRep
			if refused = s.get(ctx, path, nil, &p); refused != nil {
				m.unread("project", refused)
			} else {
				project = &p
				if p.DefaultBranch != "" {
					var older bool
					pipelines, older, unread = s.branchPipelines(ctx, path, p.DefaultBranch)
					m.sayBranch(path, p.DefaultBranch, pipelines, older, unread)
				}
				// A state somebody chose, and nothing to act on.
				if p.Archived {
					m.say(view.Pair{Key: "project", Value: "archived", Status: view.StatusPlain})
				}
			}
		}
		if s.token != "" {
			m.readReviews(ctx, y)
			m.sayYours(y)
		}
		// Incidents filed in a project of their own are read from it whether or
		// not a project is in view: the tracker is named outright, and an
		// on-call's incidents do not depend on the checkout they stand in.
		if tracker == "" && project != nil {
			tracker = path
		}
		if tracker != "" {
			m.readIncidents(ctx, tracker)
		}
		if s.token != "" {
			m.readAssigned(ctx)
		}
		if !req.Bool("detail") {
			if s.token == "" {
				return m.summary(view.Pair{Key: "account", Value: "anonymous, a token shows what waits on you",
					Status: view.StatusPlain}), nil
			}
			return m.summary(), nil
		}

		page := plugin.NewPage(ctx, req)
		page.Warn(refused)
		var facts view.View
		if project != nil {
			m.readRecent(ctx, path)
			facts = s.projectFacts(ctx, path, *project, pipelines, unread)
		}
		if s.token == "" {
			note := view.Errorf("gitlab.overview.anonymous",
				"without a token, GitLab cannot say who you are: the merge requests waiting on your review, "+
					"the ones you opened and the issues assigned to you are left out").
				WithHint("a token shows them; it is read from " + tokenSources(req))
			note.Advisory = true
			page.Warn(note)
		}
		page.PutAs("summary", "Summary", m.summary(s.account(ctx, y.login)...))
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
// branch, open issues and merge requests, newest pipeline and last activity.
func (s *session) projectFacts(ctx context.Context, path string, p projectRep, pipelines []pipelineRep,
	pverr *view.Error) view.KeyValue {
	rows := []view.Pair{
		named("project", p.PathWithNamespace),
		{Key: "visibility", Value: p.Visibility},
		named("default branch", p.DefaultBranch),
	}
	// Both counted from the listings: open_issues_count is left out of the
	// project for a caller who may not read its issues, anonymous on
	// gitlab.com among them, and decodes as a confident zero.
	issues, verr := s.count(ctx, path+"/issues", url.Values{"state": {"opened"}})
	mrs, verr2 := s.count(ctx, path+"/merge_requests", url.Values{"state": {"opened"}})
	switch {
	case verr != nil:
		rows = append(rows, view.Pair{Key: "open", Value: view.CouldNotRead(verr.Message)})
	case verr2 != nil:
		rows = append(rows, view.Pair{Key: "open", Value: view.CouldNotRead(verr2.Message)})
	default:
		rows = append(rows, view.Pair{Key: "open", Value: issues.of("issue") + ", " + mrs.of("merge request")})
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
