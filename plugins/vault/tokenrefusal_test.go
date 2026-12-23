package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// vault.token.status is where every other refusal sends its reader, so its
// own refusal cannot send the reader to itself: told to run the call that had
// just failed, an agent ran it again.
func TestTheRefusalOfTheTokenLookupDoesNotSendTheReaderBackToIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
	}))
	t.Cleanup(srv.Close)
	for _, c := range Plugin().Capabilities {
		if c.ID != "vault.token.status" {
			continue
		}
		_, err := c.Run(t.Context(), plugin.NewRequest(
			plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"url": srv.URL, "token": "t"}}), false, false))
		verr := view.AsError(err, "")
		if verr == nil || verr.Code != "vault.denied" {
			t.Fatalf("err = %v, want vault.denied", err)
		}
		if strings.Contains(verr.Hint, "token_status") || strings.Contains(verr.Hint, "token status") ||
			strings.Contains(verr.Hint, "token.status") {
			t.Errorf("hint = %q sends the reader to the call that was refused", verr.Hint)
		}
		return
	}
	t.Fatal("vault.token.status is not declared")
}

// A token read from a file or a command most often ends in a line break, which
// no request header can hold. The library refuses it before it dials, and in its
// words it came out as a Vault that could not be reached.
func TestATokenThatCannotBeSentIsNamedAndNotTheAddress(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	t.Cleanup(srv.Close)
	r := req(t, "vault.seal.status", map[string]any{"url": srv.URL, "token": "s.hunter2\n"})
	_, err := runSealStatus(t.Context(), r)
	verr := view.AsError(err, "")
	if verr == nil || verr.Code != "vault.token.invalid" || verr.Input != "token" || asked.Load() != 0 {
		t.Fatalf("err = %+v after %d requests, want vault.token.invalid on token before any", verr, asked.Load())
	}
	if strings.Contains(verr.Message+verr.Hint, "hunter2") || !strings.Contains(verr.Hint, "line break") {
		t.Errorf("%q, %q: want the line break named and the token not repeated", verr.Message, verr.Hint)
	}
}
