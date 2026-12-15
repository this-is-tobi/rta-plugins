package main

import (
	"context"
	"strconv"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The writes here act on a run and carry nothing an agent wrote: the run's id
// is the whole of the request. That is the line these were drawn at. A
// comment, an issue or a review would publish text an agent chose under the
// operator's name, on a repository that may be public, and a grant naming the
// repository says nothing about what the text holds; a workflow dispatch or a
// merge starts whatever the repository wired to it, a deploy as often as not.
// Neither is here, and neither is an oversight.

func runRetryCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "github.run.retry",
		Summary:  "Run an Actions run's failed jobs again",
		Keywords: []string{"rerun", "flaky", "ci"},
		Examples: []plugin.Example{{Title: "retry a flaky run", Inputs: map[string]any{"id": 1234567890}}},
		Description: "Re-runs the jobs of a finished run that failed or were cancelled, and the jobs that depend " +
			"on them, as a new attempt of the same run; the jobs that passed keep their result. The run's own " +
			"page then shows the new attempt, and `github.run.show` follows it.\n\n" +
			"**Behind a grant naming the repository**: a job run again runs with the repository's secrets, " +
			"and a job that deploys deploys again.",
		Agent: "Re-runs the failed and cancelled jobs of a finished Actions run by `id` (from github.run.list). Not idempotent: each call is another attempt. Needs a grant naming the repo.",
		// Not Idempotent: each call is another attempt, with the minutes and
		// whatever the jobs do spent again. An MCP client may repeat a call
		// marked idempotent freely.
		Safety:     plugin.Write,
		Idempotent: false,
		NeedsGrant: true,
		Scope:      "repo",
		Run:        runRunRetry,
	}, runIDField("the run to retry, from github.run.list"), repoField())
}

func runCancelCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "github.run.cancel",
		Summary:  "Cancel an Actions run that has not finished",
		Keywords: []string{"stop", "abort", "ci"},
		Examples: []plugin.Example{{Title: "cancel a run", Inputs: map[string]any{"id": 1234567890}}},
		Description: "Asks GitHub to cancel a queued or running run. Jobs that already finished keep their " +
			"result, and the run can be retried afterwards with `github.run.retry`.",
		Agent: "Cancels a queued or running Actions run by `id` (from github.run.list); a finished one is refused. Needs a grant naming the repo.",
		// Idempotent: a second cancel finds the run cancelled, and GitHub
		// refuses it without changing anything.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "repo",
		Run:        runRunCancel,
	}, runIDField("the run to cancel, from github.run.list"), repoField())
}

func runIDField(help string) plugin.Field {
	return plugin.Field{Name: "id", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: help}
}

func runRunRetry(ctx context.Context, req plugin.Request) (view.View, error) {
	return runAction(ctx, req, "rerun-failed-jobs", "re-run the failed and cancelled jobs of", "retried")
}

func runRunCancel(ctx context.Context, req plugin.Request) (view.View, error) {
	return runAction(ctx, req, "cancel", "cancel", "cancelled")
}

// runAction posts one action on one run. A dry run checks what it can without
// a connection — the address and the repository's shape — and says what the
// real one would ask.
func runAction(ctx context.Context, req plugin.Request, action, would, done string) (view.View, error) {
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	path, verr := s.repo()
	if verr != nil {
		return nil, verr
	}
	id := strconv.Itoa(req.Int("id"))
	repo := req.String("repo")
	if req.DryRun {
		return view.Text{Body: "would " + would + " run " + id + " in " + repo + " on " + s.reached()}, nil
	}
	if verr := s.post(ctx, path+"/actions/runs/"+id+"/"+action); verr != nil {
		return nil, verr
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: done, Value: "run " + id},
		{Key: "repository", Value: repo},
	}}, nil
}
