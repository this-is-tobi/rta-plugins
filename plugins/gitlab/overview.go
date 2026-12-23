package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func overviewCapability() plugin.Capability {
	// enter on a row opens its own page, in the project its Project column
	// names: a bare action runs with what the row holds and nothing else.
	show := func(target, section string, seed map[string]string) plugin.Action {
		return plugin.Action{Key: "enter", Label: "show", Target: target, Source: plugin.ActionRow, Bare: true,
			Seed: seed, Section: section}
	}
	return cap(plugin.Capability{
		ID:       "gitlab.overview",
		Title:    "Reviews and issues",
		Summary:  "Reviews waiting on you, issues assigned to you, and the project's red pipeline, incidents and recent issues",
		Keywords: []string{"summary", "status", "whoami", "ci"},
		Refresh:  5 * time.Minute,
		Description: "A page of short lists under one line. `status` is the verdict: fail when the newest finished " +
			"pipeline on the default branch failed; warn for an open incident, a list that could not be read or " +
			"an archived project; ok otherwise. It also counts the merge requests waiting on your review and the " +
			"issues assigned to you, which change no colour. Then the account the token belongs to and the " +
			"instance's version. With a token, the open merge requests waiting on your review — one you " +
			"approved, commented on or asked changes of leaves the list until its author asks again, as on " +
			"GitLab's own merge requests page; an instance whose GraphQL API cannot tell them apart lists every " +
			"one naming you as a reviewer, and says so — the ones you opened, with where their pipeline, review " +
			"and merge stand (the ones in conflict, failed or ready first, of the thirty last updated), and the " +
			"issues assigned to you, across every project it sees. With `project`, the default branch's newest finished pipeline " +
			"when it failed, since when the branch is red (`at least` when no pipeline that passed is among the " +
			"twenty read) and the commit that broke it, the open incidents — read from `incident-project` when incidents are filed there — " +
			"the five most recently updated issues, and the project's facts. Each list shows `limit` rows, says " +
			"how many there are in all, and opens a row's own page.",
		Agent: "A page: `summary` (`status`: fail for a red default branch, warn for an open incident or a list " +
			"it could not read, with counts; the account, the version), then lists of up to `limit` rows: `review` " +
			"(merge requests waiting on the token user's review; every one naming them as a reviewer where a note " +
			"says so), `yours` (their own open merge requests) and " +
			"`assigned` across projects, with a token; `branch` (the default branch's newest finished " +
			"pipeline, when it failed, and since when), `incidents` (in `incident-project` when set) and `issues` (the five most " +
			"recently updated) for `project`; `repository` (its facts). Every row names its Project.",
		Run: runOverview,
		Actions: []plugin.Action{
			show("gitlab.mr.show", "review", map[string]string{"number": "!"}),
			show("gitlab.mr.show", "yours", map[string]string{"number": "!"}),
			show("gitlab.issue.show", "assigned", map[string]string{"number": "#"}),
			show("gitlab.pipeline.show", "branch", nil),
			show("gitlab.issue.show", "incidents", map[string]string{"number": "#"}),
			show("gitlab.issue.show", "issues", map[string]string{"number": "#"}),
		},
	},
		projectField(),
		limitField("overview.limit", 10, "how many rows each list shows"),
		plugin.Field{Name: "incident-project", Type: plugin.String, Config: "overview.incident-project", Default: "",
			Help: "the project incidents are filed in, by its full path; the overview's own when empty"},
	)
}

// runOverview reads the page one request after another: what is yours in one,
// then a request for the version, the assigned issues, the incidents and the
// recent issues each, and four for the project, itself, its pipelines, and the
// counts of its open issues and merge requests. The account costs one more where
// the GraphQL API was of no use, and the reviews then another (readYou).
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
		limit := req.Int("limit")

		var m morning
		// A token refused here fails the whole page: every list after would be
		// refused the same.
		var y you
		if s.token != "" {
			read, verr := s.readYou(ctx, limit, max(limit, mineRead))
			if verr != nil {
				return nil, verr
			}
			y = read
		}
		summary := s.summary(ctx, y.login)
		page := plugin.NewPage(ctx, req)
		var lists []view.Section
		if s.token != "" {
			review, waiting := s.readReviews(ctx, y, limit, &m)
			assigned, onMe := readList(ctx, s, assignedList(limit), &m, issueRow)
			m.waiting, m.assigned = waiting, onMe
			lists = append(lists, review, y.ownSection(limit), assigned)
		} else {
			note := view.Errorf("gitlab.overview.anonymous",
				"without a token, GitLab cannot say who you are: the merge requests waiting on your review, "+
					"the ones you opened and the issues assigned to you are left out").
				WithHint("a token shows them; it is read from " + tokenSources(req))
			note.Advisory = true
			page.Warn(note)
		}

		var facts view.View
		var readable string
		if path != "" {
			// A project that cannot be read — a token without access to it, in a
			// checkout of one it does not cover — costs the page what is about
			// it, and not the lists about you: the page stands and says why.
			var p projectRep
			if verr := s.get(ctx, path, nil, &p); verr != nil {
				m.unread = append(m.unread, listedProject(path))
				page.Warn(verr)
			} else {
				readable = path
				m.branch = p.DefaultBranch
				var pipelines []pipelineRep
				var pverr *view.Error
				if p.DefaultBranch != "" {
					var older bool
					pipelines, older, pverr = s.branchPipelines(ctx, path, p.DefaultBranch)
					lists = append(lists, branchSection(path, p.DefaultBranch, pipelines, older, pverr, &m))
				}
				facts = s.projectFacts(ctx, path, p, pipelines, pverr, &m)
			}
		}
		// Incidents filed in a project of their own are read from it whether or
		// not a project is in view: the tracker is named outright, and an
		// on-call's incidents do not depend on the checkout they stand in.
		if tracker == "" {
			tracker = readable
		}
		if tracker != "" {
			incidents, open := readList(ctx, s, incidentList(tracker, limit), &m, incidentRow)
			m.incidents = open
			lists = append(lists, incidents)
		}
		if readable != "" {
			recent, _ := readList(ctx, s, recentList(readable, limit), &m, issueRow)
			lists = append(lists, recent)
		}

		page.PutAs("summary", "Summary", view.KeyValue{Pairs: append([]view.Pair{{Key: "status", Value: m.status()}}, summary...)})
		for _, l := range lists {
			page.PutAs(l.ID, l.Title, l.View)
		}
		page.PutAs("repository", "Project", facts)
		return page.View(), nil
	})
}

// summary is who the token is, login being "" for no token, and the instance's
// version, where the token may read it.
func (s *session) summary(ctx context.Context, login string) []view.Pair {
	if s.token == "" {
		return []view.Pair{{Key: "account", Value: "anonymous — public projects only"}}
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
	pverr *view.Error, m *morning) view.KeyValue {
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
		rows = append(rows, view.Pair{Key: "open", Value: issues + " issues, " + mrs + " merge requests"})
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
		m.warns = append(m.warns, "archived")
	}
	return view.KeyValue{Pairs: rows}
}

// count is a listing's total from its X-Total header, read off a one-row page.
// GitLab leaves the header out past ten thousand rows, which reads as "more
// than 10000" rather than a number it does not have.
func (s *session) count(ctx context.Context, path string, q url.Values) (string, *view.Error) {
	q.Set("per_page", "1")
	h, verr := s.do(ctx, http.MethodGet, path, q, nil)
	if verr != nil {
		return "", verr
	}
	if total := h.Get("X-Total"); total != "" {
		return total, nil
	}
	return "more than 10000", nil
}
