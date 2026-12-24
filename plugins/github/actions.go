package main

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"time"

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
		Flash:      true,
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
		Flash:      true,
		Run:        runRunCancel,
	}, runIDField("the run to cancel, from github.run.list"), repoField())
}

// retryRun and cancelRun are the keys on a run: a row's in a list of runs, and the run's
// own on the page that is about it. Each asks first, in one line, since a job run again
// runs with the repository's secrets and a run cancelled has to be started again.
func retryRun(source plugin.ActionSource) plugin.Action {
	return plugin.Action{Key: "R", Label: "retry run", Target: "github.run.retry", Source: source, Confirm: true}
}

func cancelRun(source plugin.ActionSource) plugin.Action {
	return plugin.Action{Key: "X", Label: "cancel run", Target: "github.run.cancel", Source: source, Confirm: true}
}

func runIDField(help string) plugin.Field {
	return plugin.Field{Name: "id", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: help}
}

func runRunRetry(ctx context.Context, req plugin.Request) (view.View, error) {
	return runAction(ctx, req, "rerun-failed-jobs", "re-run the failed and cancelled jobs of", "retried")
}

func runRunCancel(ctx context.Context, req plugin.Request) (view.View, error) {
	return runAction(ctx, req, "cancel", "cancel", "cancelling")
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
	run := path + "/actions/runs/" + id
	if verr := s.post(ctx, run+"/"+action); verr != nil {
		return nil, s.whyRefused(ctx, run, action, verr)
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: done, Value: "run " + id},
		named("repository", repo),
	}}, nil
}

// retryWindow is how long GitHub runs a run again for: "up to 30 days after its initial
// run" (docs.github.com, "Re-running workflows and jobs").
const retryWindow = 30 * 24 * time.Hour

// whyRefused words a write GitHub refused by what the run is doing, where that is the
// reason. GitHub answers 409 to a cancel and 403 to a retry the run's state does not
// allow, and the same 403 to a token without the permission, so the status says little;
// and a key on a row acts on a run as a list last saw it, which is how most of these are
// met. The run is asked only once the write was refused: one that is allowed costs its
// one request, and what a run may be asked is GitHub's to decide, not this plugin's to
// guess beforehand. A run that cannot be read, or that explains nothing, leaves the
// refusal as it was.
func (s *session) whyRefused(ctx context.Context, path, action string, refused *view.Error) *view.Error {
	if refused.Code != "github.denied" && refused.Code != "github.conflict" || aboutTheCaller(refused.Message) {
		return refused
	}
	var r runRep
	if s.get(ctx, path, nil, &r) != nil {
		return refused
	}
	sf := s.req.Surface()
	_, said, _ := strings.Cut(refused.Message, ": ")
	because := func(code, message, hint string) *view.Error {
		return view.Errorf(code, "run %s %s", strconv.Itoa(s.req.Int("id")), message).
			WithHint(hint + " — GitHub said: " + said).WithInput("id")
	}
	ended := strings.ReplaceAll(cmp.Or(r.Conclusion, r.Status), "_", " ")
	switch finished := r.Status == "completed"; {
	case action == "cancel" && finished:
		return because("github.run.finished", "has finished ("+ended+"): there is nothing left to cancel",
			sf.CapabilityName("github.run.show")+" says how each of its jobs ended")
	case action == "cancel":
		return refused
	case !finished:
		return because("github.run.unfinished", "has not finished ("+ended+"): its failed jobs can be run again once it has",
			sf.CapabilityName("github.run.show")+" says how far it is, and "+sf.CapabilityName("github.run.cancel")+" stops it")
	case r.Conclusion == "success":
		return because("github.run.passed", "passed: it has no failed job to run again",
			"only the jobs that failed or were cancelled are run again")
	case !r.CreatedAt.IsZero() && time.Since(r.CreatedAt) > retryWindow:
		return because("github.run.expired", "first ran on "+r.CreatedAt.UTC().Format(time.DateOnly)+
			", and GitHub runs one again for 30 days", "a new run of its workflow is what is left")
	}
	return refused
}

// aboutTheCaller reports whether GitHub's reason for a refusal is who asked, and not what
// was asked of the run: "Resource not accessible by personal access token" (or "by
// integration") for a token without the permission, and "Must have admin rights to
// Repository." for an account that may not write there.
func aboutTheCaller(message string) bool {
	return strings.Contains(message, "not accessible") || strings.Contains(message, "admin rights")
}
