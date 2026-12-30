package main

import (
	"context"
	"strconv"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.overview",
		Title:    "Argo CD",
		Summary:  "How many applications are out of sync, degraded or failed to deploy, and which clusters or repositories do not connect",
		Keywords: []string{"gitops", "status", "health", "drift"},
		Refresh:  time.Minute,
		Description: "`status` is the worst of it: fail for an application that is degraded, that Argo CD could not compare with git, or whose " +
			"last operation failed, and for a cluster it does not reach; warn for one that is out of sync, has resources missing, or " +
			"for a repository it cannot read. A line with nothing to say is left out.\n\nArgo CD leaves out what the token may not " +
			"read and does not say so: the counts are of what it may. Four requests.",
		Agent: "Counts, graded: applications out of sync, degraded, missing resources, failed operations, not comparable with git; clusters " +
			"and repositories that do not connect; the server's version. Only of what the token may read. argocd.app.list with " +
			"`unhealthy` names the applications.",
		Actions: []plugin.Action{{Key: "o", Label: "applications", Target: "argocd.app.list"}},
		Run:     runOverview,
	})
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	// The one the page is about: refused, it refuses the page.
	apps, verr := s.apps(ctx, nil)
	if verr != nil {
		return nil, verr
	}
	var found view.Verdict
	var pairs []view.Pair
	numbers := map[string]float64{"applications": float64(len(apps))}

	total := format.CountOf(len(apps), "application")
	if len(apps) == 0 {
		// Argo CD's answer to a token with no permission, and to one with nothing to
		// read, are the same empty list.
		total = "none the token may read"
		found.Warn("no application the token may read")
	}
	pairs = append(pairs, view.Pair{Key: "applications", Value: total, Status: view.GradePlain, Figure: "applications"})
	for _, l := range []struct {
		key, figure string
		grade       view.Grade
		is          func(appRep) bool
	}{
		{"degraded", "degraded", view.GradeFail, func(a appRep) bool { return a.Status.Health.Status == degraded }},
		{"not comparable", "comparison_errors", view.GradeFail, func(a appRep) bool { return a.Status.Sync.Status == unknown }},
		{"failed operations", "failed_operations", view.GradeFail, func(a appRep) bool {
			return a.Status.OperationState != nil && operationGrade(a.Status.OperationState.Phase) == view.GradeFail
		}},
		{"out of sync", "out_of_sync", view.GradeWarn, func(a appRep) bool { return a.Status.Sync.Status == outOfSync }},
		{"missing", "missing", view.GradeWarn, func(a appRep) bool { return a.Status.Health.Status == missing }},
	} {
		n := 0
		for _, a := range apps {
			if l.is(a) {
				n++
			}
		}
		numbers[l.figure] = float64(n)
		if n == 0 {
			continue
		}
		pairs = append(pairs, view.Pair{Key: l.key, Value: strconv.Itoa(n), Status: l.grade, Figure: l.figure})
		say := strconv.Itoa(n) + " " + l.key
		if l.grade == view.GradeFail {
			found.Fail(say)
		} else {
			found.Warn(say)
		}
	}

	clusters, verr := s.clusters(ctx)
	states := make([]connectionRep, len(clusters))
	for i, c := range clusters {
		states[i] = c.ConnectionState
	}
	pairs = append(pairs, connections("clusters", states, verr, &found, found.Fail, view.GradeFail, numbers))
	repos, verr := s.repos(ctx)
	states = make([]connectionRep, len(repos))
	for i, r := range repos {
		states[i] = r.ConnectionState
	}
	pairs = append(pairs, connections("repositories", states, verr, &found, found.Warn, view.GradeWarn, numbers))

	// The one path that is not under /api/v1. Without it the page is whole.
	var v struct {
		Version string `json:"Version"`
	}
	if s.version(ctx, &v) == nil && v.Version != "" {
		pairs = append(pairs, named("version", plain(v.Version)))
	}
	return view.KeyValue{Pairs: append([]view.Pair{found.Line()}, pairs...), Numbers: numbers}, nil
}

func (s *session) version(ctx context.Context, out any) *view.Error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return s.send(ctx, "GET", "/api/version", nil, nil, out)
}

// connections is the line of what Argo CD connects to: how many, and how many of
// them it cannot. A repository it cannot read is a warning, since it tries HEAD
// where an application tracks a branch.
func connections(key string, states []connectionRep, verr *view.Error, found *view.Verdict, note func(string), grade view.Grade,
	numbers map[string]float64) view.Pair {
	if verr != nil {
		found.Unread(key)
		return view.Pair{Key: key, Value: view.CouldNotRead(verr.Message), Status: view.GradeWarn}
	}
	n := 0
	for _, c := range states {
		if c.Status == failed {
			n++
		}
	}
	numbers[key], numbers[key+"_failed"] = float64(len(states)), float64(n)
	if n == 0 {
		return named(key, strconv.Itoa(len(states)))
	}
	say := strconv.Itoa(n) + " of " + strconv.Itoa(len(states)) + " not connected"
	note(key + ": " + say)
	return view.Pair{Key: key, Value: say, Status: grade}
}
