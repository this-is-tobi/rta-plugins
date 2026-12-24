package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// minio-go answers a bucket with no policy as an empty string and no error,
// so that is the path a real call takes — and it returned the refusal with no
// hint, where the classified error that nothing reaches carried one. A bucket
// "has no bucket policy set" says nothing about who may reach it, and an agent
// read the silence as one answer or the other.
func TestABucketWithNoPolicyIsToldWhatThatDoesNotMean(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><Error><Code>NoSuchBucketPolicy</Code>` +
			`<Message>The bucket policy does not exist</Message><BucketName>shop</BucketName></Error>`))
	}))
	defer srv.Close()

	_, err := runPolicyGet(t.Context(), reqFor(t, "s3.policy.get", endpointOf(t, srv), map[string]any{"bucket": "shop"}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "s3.policy.notfound" {
		t.Fatalf("err = %v, want s3.policy.notfound", err)
	}
	if !strings.Contains(verr.Hint, "not the same as a deny-all one") {
		t.Errorf("hint = %q, want it to say what an absent policy does not mean", verr.Hint)
	}
}

// The policy is what the bucket keeps, to the byte, and is said to be JSON: a screen
// lays it out over lines, and a pipe is given the document to compare with another or
// to send back, which a layout made here was in the way of.
func TestAPolicyIsTheOneTheBucketKeeps(t *testing.T) {
	for _, kept := range []string{
		`{"Statement":[{"Effect":"Allow","Principal":"*","Condition":{"NumericLessThan":{"s3:max-keys":10.0}}}]}`,
		"{\n \"Statement\": []\n}\n",
		`{"Statement":`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(kept)) }))
		v, err := runPolicyGet(t.Context(), reqFor(t, "s3.policy.get", endpointOf(t, srv), map[string]any{"bucket": "shop"}))
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Text); got.Body != kept || got.Syntax != "json" {
			t.Errorf("the page is %+v, want %q as json", got, kept)
		}
	}
}
