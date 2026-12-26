package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// oauthRefusal is the token endpoint's answer in the shape Keycloak gives it.
func oauthRefusal(t *testing.T, code, description string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]string{"error": code, "error_description": description})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// Keycloak answers a client with no service account and a wrong secret with
// the same status and the same error code, so the first was told to look at a
// secret the server had just accepted. The description tells them apart, at
// either status; one nobody knows says nothing of the client's settings and
// stays the refusal of the credentials.
func TestAClientWithNoServiceAccountIsToldFromAWrongSecretByWhatTheServerSays(t *testing.T) {
	s := &session{base: "http://kc", realm: "demo", req: plugin.NewRequest(
		map[string]any{"client-id": "rta-audit", "realm": "demo"}, false, false).WithSurface(plugin.SurfaceCLI)}
	for _, tc := range []struct {
		oauth, description, code, message string
	}{
		{"unauthorized_client", "Client not enabled to retrieve service account",
			"keycloak.grant.denied", "as a client whose service account is off"},
		{"unauthorized_client", "Public client not allowed to retrieve service account",
			"keycloak.grant.denied", "as a public client, which has no service account"},
		{"unauthorized_client", "Bearer-only client not allowed to retrieve service account",
			"keycloak.grant.denied", "as a bearer-only client, which has no service account"},
		{"invalid_client", "Bearer-only not allowed",
			"keycloak.grant.denied", "as a bearer-only client, which has no service account"},

		{"unauthorized_client", "Invalid client secret", "keycloak.auth.failed", "refused the client credentials"},
		{"unauthorized_client", "Invalid client or Invalid client credentials", "keycloak.auth.failed", "refused the client credentials"},
		{"invalid_client", "Invalid client or Invalid client credentials", "keycloak.auth.failed", "refused the client credentials"},
		{"unauthorized_client", "words no version has said yet", "keycloak.auth.failed", "refused the client credentials"},
		{"unauthorized_client", "", "keycloak.auth.failed", "refused the client credentials"},
	} {
		for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized} {
			t.Run(fmt.Sprintf("%d %s %s", status, tc.oauth, tc.description), func(t *testing.T) {
				verr := s.classifyToken(status, oauthRefusal(t, tc.oauth, tc.description))
				if verr.Code != tc.code || !verr.CredentialRefused() {
					t.Fatalf("code = %s (credential refused: %v), want %s refused", verr.Code, verr.CredentialRefused(), tc.code)
				}
				if !strings.Contains(verr.Message, tc.message) || !strings.Contains(verr.Message, tc.description) {
					t.Errorf("message = %q, want %q and the server's own words", verr.Message, tc.message)
				}
				if strings.Contains(verr.Hint, "SECRET") != (tc.code == "keycloak.auth.failed") {
					t.Errorf("hint = %q: where the secret is read from is for a refused secret alone", verr.Hint)
				}
			})
		}
	}
}

// A server that failed is no judgement of the client, whatever it says.
func TestAFailedServerThatSaysAServiceAccountIsOffIsStillAFailedServer(t *testing.T) {
	s := &session{req: plugin.NewRequest(nil, false, false), base: "http://kc", realm: "demo"}
	verr := s.classifyToken(http.StatusBadGateway,
		oauthRefusal(t, "unauthorized_client", "Client not enabled to retrieve service account"))
	if verr.Code != "keycloak.request.failed" || verr.CredentialRefused() {
		t.Errorf("error = %v, want keycloak.request.failed", verr)
	}
}

// The client lives in auth-realm when there is one, and in the realm read
// otherwise, and the roles it needs are on another client in each: the reader
// is about to look for all three in the admin console.
func TestTheClientWithNoServiceAccountIsNamedWithItsRealmAndTheRolesItWillNeed(t *testing.T) {
	const roles = "its service account then needs the roles view-users, view-clients, view-realm, view-events and view-authorization of the client "
	for name, tc := range map[string]struct {
		realm, authRealm, description string
		sf                            plugin.Surface
		message                       string
		hint                          []string
		not                           string
	}{
		"in the realm it reads": {"demo", "", "Client not enabled to retrieve service account", plugin.SurfaceCLI,
			`knows "rta-audit" in realm "demo" as`,
			[]string{`realm "demo", Clients, "rta-audit", Capability config, "Client authentication" and "Service account roles" both have to be on`,
				roles + `"realm-management"`}, "demo-realm"},
		"in master, reading another realm": {"demo", "master", "Client not enabled to retrieve service account", plugin.SurfaceCLI,
			`knows "rta-audit" in realm "master" as`,
			[]string{`realm "master", Clients, "rta-audit", Capability config`, roles + `"demo-realm"`}, "realm-management"},
		"in master, reading master": {"master", "", "Public client not allowed to retrieve service account", plugin.SurfaceCLI,
			`knows "rta-audit" in realm "master" as`,
			[]string{`realm "master", Clients, "rta-audit", Capability config`, roles + `"master-realm"`}, "realm-management"},
		// The console hides Capability config for a bearer-only client.
		"bearer-only, at a terminal": {"demo", "", "Bearer-only not allowed", plugin.SurfaceCLI,
			`knows "rta-audit" in realm "demo" as`,
			[]string{`--client-id names a client of realm "demo" with "Client authentication" and "Service account roles" both on`,
				roles + `"realm-management"`}, "Capability config"},
		"bearer-only, to an agent": {"demo", "", "Bearer-only not allowed", plugin.SurfaceMCP,
			`knows "rta-audit" in realm "demo" as`,
			[]string{"the operator's `client-id` setting names a client of realm \"demo\""}, "--client-id"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write(oauthRefusal(t, "unauthorized_client", tc.description))
			}))
			t.Cleanup(srv.Close)
			_, err := capability(t, "keycloak.overview").Run(context.Background(), req(t, "keycloak.overview", map[string]any{
				"url": srv.URL, "realm": tc.realm, "auth-realm": tc.authRealm,
				"client-id": "rta-audit", "client-secret": fakeSecret}).WithSurface(tc.sf))
			verr := view.AsError(err, "")
			if verr == nil || verr.Code != "keycloak.grant.denied" {
				t.Fatalf("error = %v, want keycloak.grant.denied", err)
			}
			if !strings.Contains(verr.Message, tc.message) {
				t.Errorf("message = %q, want %q in it", verr.Message, tc.message)
			}
			for _, want := range tc.hint {
				if !strings.Contains(verr.Hint, want) {
					t.Errorf("hint = %q, want %q in it", verr.Hint, want)
				}
			}
			// Without it a realm that has this scope refuses the client's token
			// at the Admin API, whatever its roles.
			if !strings.Contains(verr.Hint, `the default client scope "kc-admin-api" where its realm has one`) {
				t.Errorf("hint = %q, want the scope the Admin API asks for", verr.Hint)
			}
			if strings.Contains(verr.Hint, tc.not) {
				t.Errorf("hint = %q, want no %q", verr.Hint, tc.not)
			}
			if strings.Contains(verr.Message+verr.Hint, fakeSecret) {
				t.Error("the refusal holds the secret")
			}
		})
	}
}
