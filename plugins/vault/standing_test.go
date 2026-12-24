package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// wrote is the requests among asked that change something.
func wrote(asked []string) []string {
	return slices.DeleteFunc(asked, func(line string) bool { return strings.HasPrefix(line, "GET ") })
}

// Vault answers a delete, an undelete and a destroy of a version that is not
// there, or that is destroyed, as it answers one that did something, and so did
// rta: "brought back version 1" of a version nothing brings back, "deleted
// version 9" of a secret with three. The chain is read first, and a version the
// call cannot act on is refused with nothing written.
func TestAVersionThatIsNotThereToActOnIsRefused(t *testing.T) {
	srv, asked := recordingVault(t, map[string]string{
		"/v1/secret/metadata/app/db":   metadataBody,
		"/v1/secret/metadata/app/gone": `{"data":{"current_version":1,"versions":{"1":{"deletion_time":"","destroyed":true}}}}`,
		"/v1/secret/metadata/app/bare": `{"data":{"current_version":0,"versions":{}}}`,
		"/v1/secret/data/app/bare":     `{}`, "/v1/secret/data/app/db": `{}`, "/v1/secret/data/app/gone": `{}`,
		"/v1/secret/delete/app/db": `{}`, "/v1/secret/undelete/app/db": `{}`, "/v1/secret/destroy/app/db": `{}`,
	})
	const absent, destroyed = "vault.kv.version.notfound", "vault.kv.version.destroyed"
	for _, tc := range []struct {
		id, path string
		versions []string
		code     string
		says     string
	}{
		{"vault.kv.delete", "app/db", []string{"9"}, absent, "secret/app/db has no version 9"},
		{"vault.kv.undelete", "app/db", []string{"2", "9", "12"}, absent, "secret/app/db has no versions 9, 12"},
		{"vault.kv.destroy", "app/db", []string{"9"}, absent, "secret/app/db has no version 9"},
		{"vault.kv.delete", "app/db", []string{"1"}, destroyed, "version 1 of secret/app/db is destroyed"},
		{"vault.kv.undelete", "app/db", []string{"1,2"}, destroyed, "version 1 of secret/app/db is destroyed"},
		{"vault.kv.delete", "app/gone", nil, destroyed, "version 1 of secret/app/gone is destroyed"},
		{"vault.kv.delete", "app/bare", nil, absent, "secret/app/bare has no version yet"},
		// What the call would leave is what is there already.
		{"vault.kv.destroy", "app/db", []string{"1"}, "", ""},
		{"vault.kv.delete", "app/db", []string{"2"}, "", ""},
		{"vault.kv.undelete", "app/db", []string{"3"}, "", ""},
		{"vault.kv.delete", "app/db", nil, "", ""},
	} {
		before := len(asked())
		values := map[string]any{"path": tc.path, "versions": tc.versions}
		_, err := capabilityByID(t, tc.id).Run(context.Background(), vaultReq(t, tc.id, srv.URL, values))
		sent := wrote(asked()[before:])
		if tc.code == "" {
			if err != nil || len(sent) != 1 {
				t.Errorf("%s %v: %v, having sent %v, want it done", tc.id, tc.versions, err, sent)
			}
			continue
		}
		ve := view.AsError(err, "")
		if err == nil || ve.Code != tc.code || ve.Message != tc.says {
			t.Errorf("%s %v: %+v, want %s: %s", tc.id, tc.versions, err, tc.code, tc.says)
			continue
		}
		if !strings.Contains(ve.Hint, "vault kv history") || !strings.Contains(ve.Hint, tc.path) {
			t.Errorf("%s: the hint %q does not hand over the versions there are", tc.id, ve.Hint)
		}
		if want := map[bool]string{true: "path", false: "versions"}[len(tc.versions) == 0]; ve.Input != want {
			t.Errorf("%s %v names the input %q, want %q", tc.id, tc.versions, ve.Input, want)
		}
		if len(sent) != 0 {
			t.Errorf("%s %v was refused, having sent %v", tc.id, tc.versions, sent)
		}
	}
}

// The same three on a path that holds nothing answered as if they had acted, and
// the path is the likeliest thing to be wrong in the call. One that is a list's
// drawing of a path the mount holds is answered with the call on that path, its
// versions with it.
func TestAVersionOfNoSecretIsRefusedNamingThePath(t *testing.T) {
	srv, asked := recordingVault(t, map[string]string{"/v1/secret/metadata/app/" + oddName: metadataBody})
	for _, id := range []string{"vault.kv.delete", "vault.kv.undelete", "vault.kv.destroy"} {
		call := func(path string, sf plugin.Surface) *view.Error {
			t.Helper()
			_, err := capabilityByID(t, id).Run(context.Background(),
				vaultReq(t, id, srv.URL, map[string]any{"path": path, "versions": []string{"2", "3"}}).WithSurface(sf))
			return view.AsError(err, "")
		}
		if ve := call("app/nope", plugin.SurfaceCLI); ve == nil || ve.Code != "vault.notfound" || ve.Input != "path" {
			t.Errorf("%s of a path that holds nothing: %+v, want the refusal that names the path", id, ve)
		}
		if id == "vault.kv.destroy" {
			continue
		}
		ve := call("app/"+wantOdd, plugin.SurfaceMCP)
		if ve == nil || !strings.Contains(ve.Hint, `"path":`+asJSON(t, "app/"+oddName)) || !strings.Contains(ve.Hint, `"versions":["2","3"]`) {
			t.Errorf("%s of a path's drawing: %+v, want the call on the path with its versions", id, ve)
		}
	}
	if sent := wrote(asked()); len(sent) != 0 {
		t.Errorf("a refused call sent %v", sent)
	}
}

// A policy may let a token bring a version back and not read the metadata, which
// is an ordinary way to write one. The look is there to refuse what does
// nothing, so a look that is itself refused refuses nothing: the call is made,
// and Vault says what it says of it.
func TestAChainThatMayNotBeReadStopsNothing(t *testing.T) {
	srv, asked := recordingVaultWith(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	for _, id := range []string{"vault.kv.delete", "vault.kv.undelete", "vault.kv.destroy"} {
		before := len(asked())
		_, err := capabilityByID(t, id).Run(context.Background(),
			vaultReq(t, id, srv.URL, map[string]any{"path": "app/db", "versions": []string{"2"}}))
		if sent := wrote(asked()[before:]); err != nil || len(sent) != 1 {
			t.Errorf("%s: %v, having sent %v, want the call made", id, err, sent)
		}
	}
}
