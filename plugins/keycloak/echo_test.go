package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// An error page that prints the request back, as a proxy's debugging page does,
// holds the client secret the token request carried and the token every later
// request carries. A refusal is printed, sent to an agent and recorded, so
// neither is repeated in one.
func TestARefusalNeverRepeatsWhatTheServerWasSent(t *testing.T) {
	// Characters a form encodes, so that the echoed body is checked in the
	// spelling it was sent in as well as in the one it was typed in.
	secret := strings.Repeat("s3+cr/t=", 4)
	token := strings.Repeat("tok3n", 6)

	for _, failing := range []string{"the token endpoint", "the Admin API"} {
		t.Run(failing, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				form, _ := url.ParseQuery(string(body))
				atToken := strings.HasSuffix(r.URL.Path, "/token")
				if atToken && failing == "the Admin API" {
					_, _ = w.Write([]byte(`{"access_token":"` + token + `"}`))
					return
				}
				w.WriteHeader(http.StatusBadGateway)
				echo := "sent " + string(body) + " or " + form.Get("client_secret") + " " + r.Header.Get("Authorization")
				// Keycloak's error shapes, which is where a refusal reads its
				// detail from: the OAuth one and the Admin API's.
				enc := json.NewEncoder(w)
				enc.SetEscapeHTML(false)
				_ = enc.Encode(map[string]string{"error": "server_error",
					"error_description": echo, "errorMessage": echo})
			}))
			defer srv.Close()

			s, verr := connect(context.Background(), req(t, "keycloak.overview",
				map[string]any{"url": srv.URL, "client-secret": secret}))
			if failing == "the Admin API" {
				if verr != nil {
					t.Fatalf("no token: %v", verr)
				}
				verr = s.get(context.Background(), "clients", nil, nil)
			}
			if verr == nil {
				t.Fatal("the server failed every request and nothing was refused")
			}
			told := verr.Message + " " + verr.Hint
			for _, held := range []string{secret, url.QueryEscape(secret), token} {
				if strings.Contains(told, held) {
					t.Errorf("the refusal repeats what was sent: %q", told)
				}
			}
			if !strings.Contains(told, "[redacted]") {
				t.Errorf("the refusal %q does not show where the value was taken out", told)
			}
		})
	}
}
