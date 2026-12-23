package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// secret is a password as an operator might type one into the address, built at
// run time so the source holds nothing that reads as a credential.
func secret() string { return strings.Repeat("hush", 3) }

// The address is the one setting every refusal, hint and dry run repeats, so a
// password typed into it was printed, sent to an agent and recorded with them:
// by a refusal of a host:port that did not parse, and, behind https://, on
// every answer of a call that connected, etcd's client ignoring the user info.
func TestACredentialInTheAddressIsRefusedAndNeverRepeated(t *testing.T) {
	password := secret()
	for _, address := range []string{
		"root:" + password + "@127.0.0.1:2379",
		"http://root:" + password + "@127.0.0.1:2379",
		"https://root:" + password + "@127.0.0.1:2379",
		"https://root:" + password + "/x@127.0.0.1:2379",
		password + "@127.0.0.1",
	} {
		for _, sf := range verdictSurfaces {
			values := map[string]any{"address": address, "out": t.TempDir() + "/etcd.snap"}
			r := req(t, "etcd.overview", values).WithSurface(sf)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			c, verr := connectWithin(ctx, r, time.Second)
			cancel()
			if verr == nil {
				_ = c.Close()
				t.Fatalf("%s: connected", sf)
			}
			assertSilentRefusal(t, verr, password)

			if sf == plugin.SurfaceMCP {
				continue
			}
			dry := plugin.NewRequest(plugin.Resolve(capabilityOf(t, "etcd.snapshot"), plugin.Inputs{Caller: values}),
				true, false).WithSurface(sf)
			v, err := runSnapshot(context.Background(), dry)
			if err == nil {
				t.Fatalf("%s: the dry run answered %v", sf, v)
			}
			assertSilentRefusal(t, view.AsError(err, "etcd.test"), password)
		}
	}
}

func assertSilentRefusal(t *testing.T, verr *view.Error, password string) {
	t.Helper()
	if verr.Code != "etcd.address.invalid" || verr.Input != "address" {
		t.Errorf("got %s (input %q) %q, want etcd.address.invalid on address", verr.Code, verr.Input, verr.Message)
	}
	if said := verr.Message + "\n" + verr.Hint; strings.Contains(said, password) {
		t.Errorf("the refusal repeats the password: %q", said)
	}
}
