package main

import (
	"context"
	"strconv"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The writes here act on a pipeline or a job and carry nothing an agent
// wrote: the id is the whole of the request. That is the line these were drawn
// at. A note, an issue or an approval would publish text or a verdict under
// the operator's name, and a grant naming the project says nothing about what
// it holds; playing a manual job or creating a pipeline starts whatever the
// project wired to it, a deploy as often as not. Neither is here, and neither
// is an oversight.

func pipelineRetryCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.pipeline.retry",
		Summary:  "Run a pipeline's failed and cancelled jobs again",
		Keywords: []string{"rerun", "flaky", "ci"},
		Examples: []plugin.Example{{Title: "retry a flaky pipeline", Inputs: map[string]any{"id": 123456}}},
		Description: "Retries every failed or cancelled job of the pipeline, in the same pipeline; the jobs that " +
			"passed keep their result. A manual job is not started by it.\n\n" +
			"**Behind a grant naming the project**: a job run again runs with the project's CI variables, " +
			"and a job that deploys deploys again.",
		Agent: "Retries the failed and cancelled jobs of a pipeline by `id` (from gitlab.pipeline.list). Not idempotent: each call is another attempt. Needs a grant naming the project.",
		// Not Idempotent: each call starts the jobs again, with the minutes
		// and whatever they do spent again. An MCP client may repeat a call
		// marked idempotent freely.
		Safety:     plugin.Write,
		Idempotent: false,
		NeedsGrant: true,
		Scope:      "project",
		Run:        runPipelineRetry,
	}, idField("the pipeline to retry, from gitlab.pipeline.list"), projectField())
}

func pipelineCancelCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.pipeline.cancel",
		Summary:  "Cancel a pipeline's jobs that have not finished",
		Keywords: []string{"stop", "abort", "ci"},
		Examples: []plugin.Example{{Title: "cancel a pipeline", Inputs: map[string]any{"id": 123456}}},
		Description: "Cancels every pending or running job of the pipeline. Jobs that already finished keep their " +
			"result, and `gitlab.pipeline.retry` runs the cancelled ones again.",
		Agent: "Cancels the pending and running jobs of a pipeline by `id` (from gitlab.pipeline.list). Needs a grant naming the project.",
		// Idempotent: a second cancel finds nothing left running.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "project",
		Run:        runPipelineCancel,
	}, idField("the pipeline to cancel, from gitlab.pipeline.list"), projectField())
}

func jobRetryCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.job.retry",
		Summary:  "Run one CI job again",
		Keywords: []string{"rerun", "flaky", "build"},
		Examples: []plugin.Example{{Title: "retry one job", Inputs: map[string]any{"id": 123456}}},
		Description: "Starts a new run of one finished job in its pipeline, and answers with the new job's id — " +
			"what `gitlab.log.get` then reads. A manual job that never ran is refused: starting one is " +
			"playing it, which this plugin does not do.\n\n" +
			"**Behind a grant naming the project**: the job runs with the project's CI variables.",
		Agent: "Retries one finished CI job by `id` (from gitlab.pipeline.show) and returns the new job's id. Not idempotent. Needs a grant naming the project.",
		// Not Idempotent: each call is another job.
		Safety:     plugin.Write,
		Idempotent: false,
		NeedsGrant: true,
		Scope:      "project",
		Run:        runJobRetry,
	}, idField("the job to retry, from gitlab.pipeline.show"), projectField())
}

func idField(help string) plugin.Field {
	return plugin.Field{Name: "id", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: help}
}

type actedRep struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
	WebURL string `json:"web_url"`
}

func runPipelineRetry(ctx context.Context, req plugin.Request) (view.View, error) {
	return act(ctx, req, "pipelines", "retry", "retry the failed and cancelled jobs of pipeline", "retried pipeline")
}

func runPipelineCancel(ctx context.Context, req plugin.Request) (view.View, error) {
	return act(ctx, req, "pipelines", "cancel", "cancel the unfinished jobs of pipeline", "cancelled pipeline")
}

func runJobRetry(ctx context.Context, req plugin.Request) (view.View, error) {
	return act(ctx, req, "jobs", "retry", "retry job", "retried job")
}

// act posts one action on one pipeline or job. A dry run checks what it can
// without a connection — the address and the project's path — and says what
// the real one would ask.
func act(ctx context.Context, req plugin.Request, kind, action, would, done string) (view.View, error) {
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	path, verr := s.project()
	if verr != nil {
		return nil, verr
	}
	id := strconv.Itoa(req.Int("id"))
	project := req.String("project")
	if req.DryRun {
		return view.Text{Body: "would " + would + " " + id + " in " + project + " on " + s.reached()}, nil
	}
	var acted actedRep
	if verr := s.post(ctx, path+"/"+kind+"/"+id+"/"+action, &acted); verr != nil {
		return nil, verr
	}
	pairs := []view.Pair{{Key: done, Value: id}, named("project", project)}
	// A job retry is a new job with an id of its own, the one whose log is
	// worth reading next; a pipeline keeps its id.
	if kind == "jobs" && acted.ID != 0 {
		pairs = append(pairs, view.Pair{Key: "new job", Value: strconv.FormatInt(acted.ID, 10)})
	}
	// Where GitLab says it is a moment after it was asked, which is what was asked
	// for: a retried job is pending and a cancelled pipeline canceled, and neither
	// is anything to look at.
	if acted.Status != "" {
		pairs = append(pairs, view.Pair{Key: "status", Value: acted.Status, Status: view.StatusPlain})
	}
	if acted.WebURL != "" {
		pairs = append(pairs, view.Pair{Key: "url", Value: acted.WebURL})
	}
	return view.KeyValue{Pairs: pairs}, nil
}
