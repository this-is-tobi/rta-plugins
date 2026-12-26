package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// issuingThenRefusing is a Keycloak that issues a token for the scope given
// and refuses it at the Admin API, in the words it has for every token it
// refuses. An answer with no scope at all is one with a nil scope.
func issuingThenRefusing(t *testing.T, scope *string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"HTTP 401 Unauthorized"}`))
			return
		}
		answer := map[string]any{"access_token": fakeToken, "expires_in": 300, "token_type": "Bearer"}
		if scope != nil {
			answer["scope"] = *scope
		}
		if err := json.NewEncoder(w).Encode(answer); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// A client without the kc-admin-api client scope is issued a token and refused
// with it, in the same words as one whose token is past its time, and the
// reader was sent to compare two clocks that agreed. What the token was issued
// for tells them apart; with the scope in it the clock is what is left, and
// without it the scope comes first, an older Keycloak having none to give.
func TestAFreshTokenThatIsRefusedSaysWhetherItsScopeIsWhatIsMissing(t *testing.T) {
	const clock = "a clock far off the server's makes a fresh token look expired"
	scope := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		scope            *string
		realm, authRealm string
		where            string // the realm and the client the scope belongs on, or "" when it is there
	}{
		"without the scope, in the realm it reads": {scope("email profile"), "demo", "",
			`realm "demo", Clients, "rta-audit", Client scopes`},
		"without the scope, in master reading another realm": {scope("profile email"), "demo", "master",
			`realm "master", Clients, "rta-audit", Client scopes`},
		"with a scope whose name only begins like it": {scope("email kc-admin-api-v2"), "demo", "",
			`realm "demo", Clients, "rta-audit", Client scopes`},
		"with no scope at all": {scope(""), "demo", "", `realm "demo", Clients, "rta-audit", Client scopes`},
		"with none named":      {nil, "demo", "", `realm "demo", Clients, "rta-audit", Client scopes`},
		"with it last":         {scope("email profile kc-admin-api"), "demo", "", ""},
		"with it first":        {scope("kc-admin-api profile email"), "demo", "master", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := capability(t, "keycloak.overview").Run(context.Background(), req(t, "keycloak.overview", map[string]any{
				"url": issuingThenRefusing(t, tc.scope), "realm": tc.realm, "auth-realm": tc.authRealm,
				"client-id": "rta-audit", "client-secret": fakeSecret}).WithSurface(plugin.SurfaceCLI))
			verr := view.AsError(err, "")
			if verr == nil || verr.Code != "keycloak.token.auth.failed" || !verr.CredentialRefused() {
				t.Fatalf("error = %v, want keycloak.token.auth.failed refused", err)
			}
			if strings.Contains(verr.Message+verr.Hint, fakeToken) || strings.Contains(verr.Message+verr.Hint, fakeSecret) {
				t.Error("the refusal holds the token or the secret")
			}
			if tc.where == "" {
				if verr.Hint != clock || strings.Contains(verr.Message, "scope") {
					t.Errorf("refusal = %q, %q: the scope is there, and only the clock is left", verr.Message, verr.Hint)
				}
				return
			}
			if !strings.Contains(verr.Message, `came without the scope "kc-admin-api"`) {
				t.Errorf("message = %q, want the scope that is missing", verr.Message)
			}
			// As Default: this plugin asks for no scope by name, and a token
			// holds an Optional one only when it is asked for.
			for _, want := range []string{tc.where, "as Default", "where the realm has none, " + clock} {
				if !strings.Contains(verr.Hint, want) {
					t.Errorf("hint = %q, want %q in it", verr.Hint, want)
				}
			}
			if strings.Index(verr.Hint, "kc-admin-api") > strings.Index(verr.Hint, clock) {
				t.Errorf("hint = %q, want the scope before the clock", verr.Hint)
			}
		})
	}
}
