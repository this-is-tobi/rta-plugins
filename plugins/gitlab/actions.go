package main

import (
	"context"
	"net/url"
	"strconv"
	"strings"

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
			"passed keep their result. A manual job is not started by it, and a pipeline with no failed or " +
			"cancelled job is refused.\n\n" +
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
		Flash:      true,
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
			"result, and `gitlab.pipeline.retry` runs the cancelled ones again. A pipeline that has finished is " +
			"refused: there is nothing left to cancel.",
		Agent: "Cancels the pending and running jobs of a pipeline by `id` (from gitlab.pipeline.list); a finished one is refused. Needs a grant naming the project.",
		// Idempotent: a second cancel finds nothing left running.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "project",
		Flash:      true,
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
		Flash:      true,
		Run:        runJobRetry,
	}, idField("the job to retry, from gitlab.pipeline.show"), projectField())
}

// retryPipeline and cancelPipeline are the keys on a pipeline: a row's in a list of them,
// and the pipeline's own on the page that is about it. Each asks first, in one line, since
// a job run again runs with the project's CI variables and a pipeline cancelled has to be
// started again. The retry's key is given, R being the job's on the page of its jobs.
func retryPipeline(key string, source plugin.ActionSource) plugin.Action {
	return plugin.Action{Key: key, Label: "retry pipeline", Target: "gitlab.pipeline.retry", Source: source, Confirm: true}
}

func cancelPipeline(source plugin.ActionSource) plugin.Action {
	return plugin.Action{Key: "X", Label: "cancel pipeline", Target: "gitlab.pipeline.cancel", Source: source, Confirm: true}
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
	item := path + "/" + kind + "/" + id
	if kind == "pipelines" {
		if verr := s.nothingToDo(ctx, item, action); verr != nil {
			return nil, verr
		}
	}
	var acted actedRep
	if verr := s.post(ctx, item+"/"+action, &acted); verr != nil {
		if kind == "jobs" && strings.Contains(verr.Message, notRetryable) {
			verr = s.whyNotRetried(ctx, item, verr)
		}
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

// nothingToDo refuses an action GitLab would take, do nothing about and answer with a
// success. A cancel of a pipeline that has finished is a 200 with the pipeline as it was
// (gitlab-org/gitlab issue 519143, held back as a breaking change), and a retry of one with
// no failed or cancelled job "has no effect" (docs.gitlab.com/api/pipelines) and is a 201.
// Neither answer can be told from one that did something: a pipeline whose jobs were just
// cancelled may well read as failed. So what the action would act on is read first.
//
// A token may be allowed to act on a pipeline and not to read it, so a read that is refused
// stops nothing. Any other failure is one the action would meet too, and is the answer.
func (s *session) nothingToDo(ctx context.Context, pipeline, action string) *view.Error {
	name := "pipeline " + strconv.Itoa(s.req.Int("id"))
	show := s.req.Surface().CapabilityName("gitlab.pipeline.show")
	if action == "cancel" {
		var p pipelineRep
		if verr := s.get(ctx, pipeline, nil, &p); verr != nil {
			return unlessDenied(verr)
		}
		switch p.Status {
		case "success", "failed", "canceled", "skipped":
			return view.Errorf("gitlab.pipeline.finished", "%s has finished (%s): there is nothing left to cancel", name, p.Status).
				WithHint(show + " says how each of its jobs ended").WithInput("id")
		}
		return nil
	}
	var jobs []pipelineJobRep
	q := url.Values{"scope[]": {"failed", "canceled"}, "per_page": {"1"}}
	if verr := s.get(ctx, pipeline+"/jobs", q, &jobs); verr != nil {
		return unlessDenied(verr)
	}
	if len(jobs) == 0 {
		return view.Errorf("gitlab.pipeline.nothing", "%s has no job that failed or was cancelled: there is nothing to run again", name).
			WithHint(show + " says how far each of its jobs is; a pipeline one of them started is another one, retried by an id of its own").
			WithInput("id")
	}
	return nil
}

func unlessDenied(verr *view.Error) *view.Error {
	if verr.Code == "gitlab.denied" {
		return nil
	}
	return verr
}

// notRetryable is what GitLab says, under a 403, of a job it does not run again.
const notRetryable = "not retryable"

// whyNotRetried words the refusal of a job GitLab does not run again by what the job is
// doing. One of GitLab's sentences stands for every state it cannot be run again from, and
// what a person does next is not the same for a job still running, one nobody started and
// one that already has a newer try. The job is asked only once it was refused.
func (s *session) whyNotRetried(ctx context.Context, job string, refused *view.Error) *view.Error {
	sf := s.req.Surface()
	show, name := sf.CapabilityName("gitlab.pipeline.show"), "job "+strconv.Itoa(s.req.Int("id"))
	var j pipelineJobRep
	if s.get(ctx, job, nil, &j) != nil || j.Status == "" {
		return refused.WithHint(show + " says how far each job of a pipeline is")
	}
	status := strings.ReplaceAll(j.Status, "_", " ")
	switch j.Status {
	case "manual":
		return view.Errorf("gitlab.job.unstarted", "%s waits for somebody to start it: it has no run to do again", name).
			WithHint("starting a manual job is done in GitLab; this plugin starts none").WithInput("id")
	case "skipped":
		return view.Errorf("gitlab.job.skipped", "%s was skipped: it has no run to do again", name).
			WithHint("it runs once the jobs before it pass, and " + sf.CapabilityName("gitlab.pipeline.retry") +
				" runs again those that failed").WithInput("id")
	case "success", "failed", "canceled":
		return view.Errorf("gitlab.job.unretriable", "%s has ended (%s) and GitLab does not run it again", name, status).
			WithHint("it has a newer try, or its pipeline is archived: " + show + " lists the newest try of each job").WithInput("id")
	}
	return view.Errorf("gitlab.job.unfinished", "%s has not finished (%s): it can be run again once it has", name, status).
		WithHint(show + " says how far each job of a pipeline is").WithInput("id")
}
