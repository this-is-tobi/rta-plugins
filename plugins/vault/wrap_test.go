package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// wrapFor asks a Vault for data to be wrapped for ttl, and returns the answer with the
// header each request asked for the wrapping by.
func wrapFor(t *testing.T, ttl string, dryRun bool) (view.View, []string, error) {
	t.Helper()
	var wanted []string
	srv, _ := recordingVaultWith(t, func(w http.ResponseWriter, r *http.Request) {
		wanted = append(wanted, r.Header.Get("X-Vault-Wrap-TTL"))
		_, _ = w.Write([]byte(`{"wrap_info":{"token":"wrapped","ttl":5400,"creation_time":"2026-01-01T00:00:00Z"}}`))
	})
	v, err := sdktest.Run(context.Background(), Plugin(), "vault.wrap.set",
		map[string]any{"url": srv.URL, "token": "test", "data": []string{"a=b"}, "ttl": ttl}, dryRun)
	return v, wanted, err
}

// A ttl is written the way a person says it, and what Vault reads in the header is not all
// of that: its parser takes "2d" and refuses "2d12h", and has no week. So it is read here
// and handed over in the one spelling every version of it takes.
func TestAWrapIsAskedForInTheOneSpellingVaultReads(t *testing.T) {
	for ttl, want := range map[string]string{
		"60s": "1m0s", "1h30m": "1h30m0s", "2d": "48h0m0s", "2d12h": "60h0m0s", "1w": "168h0m0s",
	} {
		v, wanted, err := wrapFor(t, ttl, false)
		if err != nil {
			t.Fatalf("%s: %v", ttl, err)
		}
		if len(wanted) != 1 || wanted[0] != want {
			t.Errorf("%s reached Vault as %q, want %q", ttl, wanted, want)
		}
		// How long it is good for is the server's answer, which a policy may have made
		// shorter than what was asked, written as a ttl is given.
		if got := pairsOf(t, v)["ttl"]; got != "1h30m" {
			t.Errorf("%s: the receipt says the token lasts %q, want 1h30m", ttl, got)
		}
	}
}

// A typo is found before the data has left, and a ttl of nothing is too: Vault reads zero as
// no wrapping asked for.
func TestATTLThatIsNoneIsRefusedBeforeAnythingIsSent(t *testing.T) {
	for _, ttl := range []string{"5 minutes", "300", "0s", "500ms", "-5m"} {
		_, wanted, err := wrapFor(t, ttl, false)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Input != "ttl" {
			t.Errorf("%q: %v, want a refusal of ttl", ttl, err)
		}
		if len(wanted) != 0 {
			t.Errorf("%q reached Vault", ttl)
		}
	}
}

func TestAPreviewOfAWrapSaysHowLongItLastsAsAPersonWritesIt(t *testing.T) {
	v, wanted, err := wrapFor(t, "90m", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Text).Body; !strings.HasSuffix(got, "valid for 1h30m") || len(wanted) != 0 {
		t.Errorf("the preview says %q, and sent %q", got, wanted)
	}
}
