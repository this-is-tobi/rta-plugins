package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// under is a Keycloak serving the realm demo below prefix and nothing
// anywhere else, and what it was asked, the client secret marked where one
// came.
func under(t *testing.T, prefix string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		line := r.Method + " " + r.URL.Path
		if strings.Contains(string(body), "client_secret") {
			line += " +secret"
		}
		mu.Lock()
		asked = append(asked, line)
		mu.Unlock()
		switch r.URL.Path {
		case prefix + "/realms/demo/.well-known/openid-configuration":
			_, _ = w.Write([]byte(`{"issuer":"http://sso.internal` + prefix + `/realms/demo"}`))
		case prefix + "/realms/demo/protocol/openid-connect/token":
			_, _ = w.Write([]byte(`{"access_token":"t"}`))
		case prefix + "/admin/realms/demo/clients":
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"Realm does not exist"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

func dial(t *testing.T, url, realm string, tunnel plugin.Tunnel) (*session, string) {
	t.Helper()
	s, verr := connect(context.Background(), req(t, "keycloak.overview",
		map[string]any{"url": url, "realm": realm, "client-secret": "s3cret-value"}).WithProfile("lab", tunnel))
	if verr != nil {
		return nil, verr.Code + ": " + verr.Hint
	}
	return s, ""
}

// The host fills url with a forward's end and no path, so the /auth a
// Keycloak before 17 serves under, and one since told to keep, is gone with the
// address it was written in. It is looked for there, with a request that
// carries no credential, and the Admin API is read under it too.
func TestAKeycloakUnderAuthIsReachedThroughAForward(t *testing.T) {
	srv, asked := under(t, "/auth")
	s, refusal := dial(t, srv.URL, "demo", plugin.TunnelKube)
	if refusal != "" {
		t.Fatalf("refused: %s", refusal)
	}
	if verr := s.get(context.Background(), "clients", nil, nil); verr != nil {
		t.Fatalf("the Admin API was not read under /auth: %v", verr)
	}
	want := []string{
		"POST /realms/demo/protocol/openid-connect/token +secret",
		"GET /auth/realms/demo/.well-known/openid-configuration",
		"POST /auth/realms/demo/protocol/openid-connect/token +secret",
		"GET /auth/admin/realms/demo/clients",
	}
	if got := asked(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("asked:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A realm that does not exist, at the root or under /auth, is still that, and
// nothing is looked for where the operator wrote the address whole: url holds
// its own path, and is taken as written.
func TestAuthIsNotGuessedWhereItIsNotTheAnswer(t *testing.T) {
	root, _ := under(t, "")
	_, refusal := dial(t, root.URL, "nope", plugin.TunnelKube)
	if !strings.HasPrefix(refusal, "keycloak.realm.unknown") || !strings.Contains(refusal, "under /auth") {
		t.Errorf("a realm that does not exist: %q, want keycloak.realm.unknown saying what a forward looks for", refusal)
	}

	old, asked := under(t, "/auth")
	_, refusal = dial(t, old.URL, "demo", plugin.TunnelNone)
	if !strings.HasPrefix(refusal, "keycloak.realm.unknown") || strings.Contains(refusal, "forward") {
		t.Errorf("reached directly with no path: %q, want keycloak.realm.unknown and no word of a forward", refusal)
	}
	if got := asked(); len(got) != 1 {
		t.Errorf("reached directly, %v was asked, want the token request alone", got)
	}

	// A path that is there is never built upon, forward or not.
	below, asked := under(t, "/auth")
	_, refusal = dial(t, below.URL+"/sso", "demo", plugin.TunnelKube)
	if got := asked(); refusal == "" || len(got) != 1 {
		t.Errorf("a url holding a path: %q after %v, want the token request alone", refusal, got)
	}

	if _, refusal := dial(t, old.URL+"/auth/", "demo", plugin.TunnelNone); refusal != "" {
		t.Errorf("a url holding /auth was refused: %s", refusal)
	}
	proxied, _ := under(t, "/sso/keycloak")
	if _, refusal := dial(t, proxied.URL+"/sso/keycloak", "demo", plugin.TunnelNone); refusal != "" {
		t.Errorf("a url holding a proxy's path was refused: %s", refusal)
	}
}
