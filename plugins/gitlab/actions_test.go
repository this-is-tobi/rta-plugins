package main

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// answer is what the fake says to one request, by its method and path.
type answer struct {
	status int
	body   string
	header map[string]string
}

// asked runs one write against a GitLab that answers what routes holds, keyed by method
// and escaped path, and returns the answer with the requests that were made for it.
func asked(t *testing.T, id string, number int, routes map[string]answer) (view.View, *view.Error, []string) {
	t.Helper()
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.EscapedPath(), "/projects/g%2Fp")
		sent = append(sent, key)
		a, ok := routes[key]
		if !ok {
			a = answer{status: http.StatusNotFound, body: `{"message":"404 Not Found"}`}
		}
		for name, value := range a.header {
			w.Header().Set(name, value)
		}
		if scope := r.URL.Query()["scope[]"]; strings.HasSuffix(key, "/jobs") && !slices.Equal(scope, []string{"failed", "canceled"}) {
			t.Errorf("%s asked for the jobs in %q, want the failed and the cancelled ones", id, scope)
		}
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	t.Cleanup(srv.Close)
	v, err := run(t, id, map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p", "id": number})
	var verr *view.Error
	if err != nil && !errors.As(err, &verr) {
		t.Fatalf("%s: %v", id, err)
	}
	return v, verr, sent
}

// GitLab answers a cancel of a pipeline that has finished with 200 and the pipeline as it
// was, and "cancelled pipeline 5" over a pipeline that passed an hour ago is a lie a person
// acts on. The pipeline is read first, and one that has ended is said to have.
func TestACancelOfAFinishedPipelineSaysThereIsNothingToCancel(t *testing.T) {
	for _, status := range []string{"success", "failed", "canceled", "skipped"} {
		_, verr, sent := asked(t, "gitlab.pipeline.cancel", 5, map[string]answer{
			"GET /pipelines/5":         {status: http.StatusOK, body: `{"id":5,"status":"` + status + `"}`},
			"POST /pipelines/5/cancel": {status: http.StatusOK, body: `{"id":5,"status":"` + status + `"}`},
		})
		if verr == nil || verr.Code != "gitlab.pipeline.finished" ||
			!strings.Contains(verr.Message, "pipeline 5 has finished ("+status+")") {
			t.Errorf("%s: refused with %+v, want it to say the pipeline has finished", status, verr)
		}
		if !slices.Equal(sent, []string{"GET /pipelines/5"}) {
			t.Errorf("%s: asked %q, want the pipeline alone", status, sent)
		}
	}
}

// Every other state is one GitLab cancels from, one waiting for somebody to start its
// manual job included.
func TestACancelOfAPipelineStillGoingIsSent(t *testing.T) {
	for _, status := range []string{"running", "pending", "created", "manual", "scheduled", "waiting_for_resource"} {
		v, verr, sent := asked(t, "gitlab.pipeline.cancel", 5, map[string]answer{
			"GET /pipelines/5":         {status: http.StatusOK, body: `{"id":5,"status":"` + status + `"}`},
			"POST /pipelines/5/cancel": {status: http.StatusOK, body: `{"id":5,"status":"canceled"}`},
		})
		if verr != nil {
			t.Fatalf("%s: %v", status, verr)
		}
		if got := lineOf(t, v.(view.KeyValue), "status"); got.Value != "canceled" {
			t.Errorf("%s: status = %+v", status, got)
		}
		if !slices.Equal(sent, []string{"GET /pipelines/5", "POST /pipelines/5/cancel"}) {
			t.Errorf("%s: asked %q", status, sent)
		}
	}
}

// "If there are no failed or canceled jobs in the pipeline, calling this endpoint has no
// effect", and answers 201 all the same. A pipeline that passed may still have a job to
// run again, one that is allowed to fail, so what is asked is whether there is such a job
// and not how the pipeline ended.
func TestARetryWithNoFailedJobSaysThereIsNothingToRunAgain(t *testing.T) {
	routes := map[string]answer{
		"GET /pipelines/5/jobs":   {status: http.StatusOK, body: `[]`},
		"POST /pipelines/5/retry": {status: http.StatusCreated, body: `{"id":5,"status":"success"}`},
	}
	_, verr, sent := asked(t, "gitlab.pipeline.retry", 5, routes)
	if verr == nil || verr.Code != "gitlab.pipeline.nothing" || !strings.Contains(verr.Message, "pipeline 5 has no job that failed") {
		t.Errorf("refused with %+v, want it to say no job failed", verr)
	}
	if !slices.Equal(sent, []string{"GET /pipelines/5/jobs"}) {
		t.Errorf("asked %q, want the jobs alone", sent)
	}
	routes["GET /pipelines/5/jobs"] = answer{status: http.StatusOK, body: `[{"id":7,"status":"failed","allow_failure":true}]`}
	v, verr, sent := asked(t, "gitlab.pipeline.retry", 5, routes)
	if verr != nil || lineOf(t, v.(view.KeyValue), "retried pipeline").Value != "5" || len(sent) != 2 {
		t.Errorf("a pipeline with a failed job: %v, asked %q", verr, sent)
	}
}

// A token can be given the right to act on a pipeline and not to read one, so a read that
// is refused stops nothing: the action goes out, and GitLab says whether it is allowed.
// Any other failure is the answer, said about the pipeline and once.
func TestAWriteGoesOutWhereItsPipelineMayNotBeRead(t *testing.T) {
	routes := map[string]answer{
		"GET /pipelines/5":         {status: http.StatusForbidden, body: `{"message":"403 Forbidden"}`},
		"GET /pipelines/5/jobs":    {status: http.StatusForbidden, body: `{"message":"403 Forbidden"}`},
		"POST /pipelines/5/cancel": {status: http.StatusOK, body: `{"id":5,"status":"canceled"}`},
		"POST /pipelines/5/retry":  {status: http.StatusCreated, body: `{"id":5,"status":"running"}`},
	}
	for _, action := range []string{"cancel", "retry"} {
		if _, verr, sent := asked(t, "gitlab.pipeline."+action, 5, routes); verr != nil || len(sent) != 2 {
			t.Errorf("%s: %v, asked %q", action, verr, sent)
		}
		_, verr, sent := asked(t, "gitlab.pipeline."+action, 6, routes)
		if verr == nil || verr.Code != "gitlab.notfound" || len(sent) != 1 {
			t.Errorf("%s of a pipeline that is not there: %v, asked %q", action, verr, sent)
		}
	}
}

// GitLab says "Job is not retryable" of a job still running, of one waiting for somebody to
// start it and of one that has been run again already, and three different things follow.
func TestAJobThatCannotBeRunAgainSaysWhy(t *testing.T) {
	refused := answer{status: http.StatusForbidden, body: `{"message":"403 Forbidden  - Job is not retryable"}`}
	for _, tc := range []struct{ status, code, says string }{
		{"running", "gitlab.job.unfinished", "job 7 has not finished (running)"},
		{"waiting_for_resource", "gitlab.job.unfinished", "job 7 has not finished (waiting for resource)"},
		{"scheduled", "gitlab.job.unfinished", "job 7 has not finished (scheduled)"},
		{"manual", "gitlab.job.unstarted", "job 7 waits for somebody to start it"},
		{"skipped", "gitlab.job.skipped", "job 7 was skipped"},
		{"failed", "gitlab.job.unretriable", "job 7 has ended (failed) and GitLab does not run it again"},
	} {
		_, verr, sent := asked(t, "gitlab.job.retry", 7, map[string]answer{
			"POST /jobs/7/retry": refused,
			"GET /jobs/7":        {status: http.StatusOK, body: `{"id":7,"status":"` + tc.status + `"}`},
		})
		if verr == nil || verr.Code != tc.code || !strings.Contains(verr.Message, tc.says) || verr.Hint == "" {
			t.Errorf("%s: refused with %+v, want %s saying %q", tc.status, verr, tc.code, tc.says)
		}
		if !slices.Equal(sent, []string{"POST /jobs/7/retry", "GET /jobs/7"}) {
			t.Errorf("%s: asked %q", tc.status, sent)
		}
	}
	for _, job := range []answer{{status: http.StatusNotFound, body: `{}`}, {status: http.StatusOK, body: `{"id":7}`}} {
		_, verr, _ := asked(t, "gitlab.job.retry", 7, map[string]answer{"POST /jobs/7/retry": refused, "GET /jobs/7": job})
		if verr == nil || verr.Code != "gitlab.refused" || !strings.Contains(verr.Message, "not retryable") ||
			strings.Contains(verr.Hint, "scope") {
			t.Errorf("a job that says nothing (%d): %+v, want GitLab's own refusal and nothing on the token", job.status, verr)
		}
	}
}

// What the token or its user may not do is about them, and what the job is doing is not
// asked. A pipeline somebody else is retrying is about neither.
func TestARefusedWriteSaysWhoseTheReasonIs(t *testing.T) {
	_, verr, sent := asked(t, "gitlab.job.retry", 7, map[string]answer{
		"POST /jobs/7/retry": {status: http.StatusForbidden, body: `{"message":"403 Forbidden"}`}})
	if verr == nil || verr.Code != "gitlab.refused" || !strings.Contains(verr.Hint, "api scope") ||
		!strings.Contains(verr.Hint, "protected branch") || len(sent) != 1 {
		t.Errorf("a token without the right: %+v, asked %q", verr, sent)
	}
	_, verr, _ = asked(t, "gitlab.pipeline.retry", 5, map[string]answer{
		"GET /pipelines/5/jobs":   {status: http.StatusOK, body: `[{"id":7,"status":"failed"}]`},
		"POST /pipelines/5/retry": {status: http.StatusConflict, body: `{"message":"Pipeline is already being retried"}`}})
	if verr == nil || verr.Code != "gitlab.conflict" || !strings.Contains(verr.Message, "already being retried") ||
		strings.Contains(verr.Hint, "scope") {
		t.Errorf("a pipeline being retried: %+v, want it said without a word on the token", verr)
	}
}

// GitLab counts retries and cancels apart from its other limits, and says when the next one
// is taken in Retry-After alone, in seconds.
func TestALimitedWriteSaysWhenItIsTakenAgain(t *testing.T) {
	_, verr, _ := asked(t, "gitlab.job.retry", 7, map[string]answer{"POST /jobs/7/retry": {status: http.StatusTooManyRequests,
		body: `{"message":"429 Too Many Requests"}`, header: map[string]string{"Retry-After": "60"}}})
	if verr == nil || verr.Code != "gitlab.rate.limited" {
		t.Fatalf("refused with %+v, want gitlab.rate.limited", verr)
	}
	_, when, _ := strings.Cut(verr.Hint, " at ")
	at, err := time.Parse(time.RFC3339, when)
	if err != nil || time.Until(at) < 30*time.Second || time.Until(at) > time.Minute {
		t.Errorf("hint = %q, want the moment a minute from now", verr.Hint)
	}
	// The limit on every request names the moment itself.
	_, verr, _ = asked(t, "gitlab.job.retry", 7, map[string]answer{"POST /jobs/7/retry": {status: http.StatusTooManyRequests,
		header: map[string]string{"Retry-After": "60", "RateLimit-Reset": "1800000000"}}})
	if verr == nil || !strings.HasSuffix(verr.Hint, "at 2027-01-15T08:00:00Z") {
		t.Errorf("refused with %+v, want the moment RateLimit-Reset names", verr)
	}
}

// The keys on a pipeline or a job are about the one of the row, in the project of the row.
// A write takes its project from no checkout, and a list read in one was given none to hand
// over, so nothing but the row says it: without the column the key would act in the one the
// configuration names, or be refused for naming none.
func TestTheKeysOnARowReachItInItsOwnProject(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			sent = append(sent, r.URL.EscapedPath())
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		switch r.URL.EscapedPath() {
		case "/projects/other%2Fx/pipelines":
			_, _ = w.Write([]byte(`[{"id":77,"ref":"main","status":"running"}]`))
		case "/projects/other%2Fx/pipelines/77":
			_, _ = w.Write([]byte(`{"id":77,"status":"running"}`))
		case "/projects/other%2Fx/pipelines/77/jobs":
			_, _ = w.Write([]byte(`[{"id":21,"name":"unit","stage":"test","status":"failed"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	in := func(more map[string]any) map[string]any {
		maps.Copy(more, map[string]any{"url": srv.URL, "token": fakeToken})
		return more
	}
	for _, page := range []struct {
		opens plugin.Capability
		with  map[string]any
		id    string
	}{
		{pipelineListCapability(), map[string]any{"project": "other/x"}, "ID"},
		{pipelineShowCapability(), map[string]any{"project": "other/x", "id": 77}, "Job ID"},
	} {
		v, err := run(t, page.opens.ID, in(page.with))
		if err != nil {
			t.Fatal(err)
		}
		id, err := strconv.Atoi(cells(t, v.(view.Table), page.id)[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range page.opens.Actions {
			if !a.Confirm || a.Source != plugin.ActionRow {
				continue
			}
			if _, err := run(t, a.Target, in(map[string]any{"id": id, "project": cells(t, v.(view.Table), "Project")[0]})); err != nil {
				t.Errorf("%s: %v", a.Target, err)
			}
		}
	}
	want := []string{"/projects/other%2Fx/pipelines/77/retry", "/projects/other%2Fx/pipelines/77/cancel", "/projects/other%2Fx/jobs/21/retry"}
	if !slices.Equal(sent, want) {
		t.Errorf("sent %q, want %q", sent, want)
	}
}

// What a key on a pipeline or a job did is a line over the list it was pressed on, and the
// list is read again under it: the pipeline of a job run again then lists the new try by an
// id of its own, so nothing the footer leaves out of the receipt is lost.
func TestAPipelineIsActedOnWithoutLeavingTheList(t *testing.T) {
	routes := map[string]answer{
		"GET /pipelines/5":         {status: http.StatusOK, body: `{"id":5,"status":"running"}`},
		"GET /pipelines/5/jobs":    {status: http.StatusOK, body: `[{"id":7,"status":"failed"}]`},
		"POST /pipelines/5/retry":  {status: http.StatusCreated, body: `{"id":5,"status":"running"}`},
		"POST /pipelines/5/cancel": {status: http.StatusOK, body: `{"id":5,"status":"canceled"}`},
		"POST /jobs/5/retry":       {status: http.StatusCreated, body: `{"id":8,"status":"pending"}`},
	}
	for id, want := range map[string]string{
		"gitlab.pipeline.retry":  "retried pipeline 5",
		"gitlab.pipeline.cancel": "cancelled pipeline 5",
		"gitlab.job.retry":       "retried job 5",
	} {
		if !declared(t, id).Flash {
			t.Errorf("%s opens its receipt as a page over the list it was run from", id)
		}
		v, verr, _ := asked(t, id, 5, routes)
		if verr != nil {
			t.Fatal(verr)
		}
		if first := v.(view.KeyValue).Pairs[0]; first.Key+" "+first.Value != want {
			t.Errorf("%s says %q over the list, want %q", id, first.Key+" "+first.Value, want)
		}
	}
}
