package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A refused token is answered by Vault as one error holding a go-multierror's
// text: "2 errors occurred:", then each reason on a line behind a tab and an
// asterisk. It went into the message as it came, so the first thing an agent
// read of a refusal was a list with newlines in it, in a field that is a line.
func TestARefusalIsOneLineWhateverShapeVaultAnswersIn(t *testing.T) {
	r := req(t, "vault.kv.list", map[string]any{"url": "http://vault.internal:8200"})
	for name, errs := range map[string][]string{
		"a multierror":    {"2 errors occurred:\n\t* permission denied\n\t* invalid token\n\n"},
		"one reason":      {"1 error occurred:\n\t* permission denied\n\n"},
		"plain reasons":   {"permission denied", "invalid token"},
		"mixed":           {"permission denied", "2 errors occurred:\n\t* a\n\t* b\n\n"},
		"an empty answer": nil,
	} {
		t.Run(name, func(t *testing.T) {
			verr := classify(&vaultapi.ResponseError{StatusCode: 403, Errors: errs}, r)
			if strings.ContainsAny(verr.Message, "\n\t") {
				t.Errorf("message = %q, want one line", verr.Message)
			}
			if name == "a multierror" && !strings.HasSuffix(verr.Message, "refused: permission denied; invalid token") {
				t.Errorf("message = %q, want the reasons joined", verr.Message)
			}
		})
	}
}

// What answers at the address may be no Vault: the web pages of one, a proxy
// that signs somebody in, or one whose own page says the Vault behind it is
// down. A page answered as if all went well was "could not reach", with the
// decoder's words about its first character, on an address that had answered. A
// page answered as an error was repeated whole, line after line, in a field that
// is a line.
func TestAnAddressThatAnswersWithAPageIsNotVaults(t *testing.T) {
	page := "<html>\r\n<head><title>Sign in</title></head>\r\n<body>" + strings.Repeat("<p>corp</p>\r\n", 200) + "</body></html>"
	at := func(status int) string {
		srv, _ := recordingVaultWith(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(page))
		})
		return srv.URL
	}
	answered, down := at(http.StatusOK), at(http.StatusBadGateway)
	for id, values := range map[string]map[string]any{
		"vault.seal.status": {}, "vault.kv.get": {"path": "app/db"}, "vault.policy.list": {}, "vault.overview": {},
		"vault.kv.set": {"path": "app/db", "data": []string{"user=app"}},
	} {
		_, err := capabilityByID(t, id).Run(context.Background(), mountReq(t, id, answered, values))
		verr := view.AsError(err, "")
		if verr == nil || verr.Code != "vault.response.malformed" || !strings.Contains(verr.Message, answered) ||
			!strings.Contains(verr.Hint, "--url") || strings.Contains(verr.Message, "could not reach") {
			t.Errorf("%s: %+v, want vault.response.malformed naming the address and the setting", id, verr)
		}
		_, err = capabilityByID(t, id).Run(context.Background(), mountReq(t, id, down, values))
		verr = view.AsError(err, "")
		if verr == nil || verr.Code != "vault.request.failed" || strings.ContainsAny(verr.Message, "\r\n") ||
			!strings.Contains(verr.Message, "<title>Sign in</title>") || len(verr.Message) > 500 {
			t.Errorf("%s: %+v, want vault.request.failed and the start of the page on one line", id, verr)
		}
	}
}
