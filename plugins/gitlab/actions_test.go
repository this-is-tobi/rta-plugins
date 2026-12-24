package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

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
