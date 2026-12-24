package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pipedInputs is the input of each capability that a pipe hands over, and what
// is asked of Vault with it.
var pipedInputs = map[string]struct {
	input    string
	typ      plugin.FieldType
	others   map[string]any
	path     string
	sentAs   string
	answered string
}{
	"vault.transit.encrypt": {"plaintext", plugin.Secret, map[string]any{"key": "app"},
		"/v1/transit/encrypt/app", "plaintext", `{"data":{"ciphertext":"vault:v1:made-up"}}`},
	"vault.transit.decrypt": {"ciphertext", plugin.Text, map[string]any{"key": "app"},
		"/v1/transit/decrypt/app", "ciphertext", `{"data":{"plaintext":"aGVsbG8="}}`},
	"vault.wrap.get": {"wrapping-token", plugin.Secret, nil,
		"/v1/sys/wrapping/unwrap", "token", `{"data":{"password":"made-up"}}`},
}

// sentFor is what a call of id sent Vault for its piped input, which holds
// text, and the call's error. None for a call that asked Vault nothing.
func sentFor(t *testing.T, id, text string, dry bool) (sent []string, err error) {
	t.Helper()
	p := pipedInputs[id]
	srv, _ := recordingVaultWith(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("%s: %v", r.URL.Path, err)
		}
		sent = append(sent, body[p.sentAs])
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(p.answered))
	})
	values := map[string]any{p.input: text}
	for k, v := range p.others {
		values[k] = v
	}
	request := vaultReq
	if dry {
		request = dryReq
	}
	_, err = capabilityByID(t, id).Run(context.Background(), request(t, id, srv.URL, values))
	return sent, err
}

// A plaintext worth encrypting, a ciphertext out of a file and a single-use
// token are what a command hands to the next one, and on a command line each is
// in the shell's history and in the process table while the call runs. The token
// is the worst of them: whoever reads it there first is the one it works for.
func TestWhatTransitAndTheUnwrapTakeCanBePiped(t *testing.T) {
	for id, p := range pipedInputs {
		for _, f := range capabilityByID(t, id).Inputs {
			if f.Name == p.input && (!f.Piped || f.Required || f.Type != p.typ) {
				t.Errorf("%s: %s is piped=%v required=%v %s, want a piped %s that is not declared required, "+
					"which would refuse the call before the pipe is read", id, f.Name, f.Piped, f.Required, f.Type, p.typ)
			}
		}
	}
}

// Transit encrypts what it is handed and nothing says what it is: a file that
// ends in a line break has to come back as that file. So the break `echo` ends
// with is encrypted too, and the help says so.
func TestAPipedPlaintextIsEncryptedToTheByte(t *testing.T) {
	const text = " made-up\n"
	sent, err := sentFor(t, "vault.transit.encrypt", text, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := base64.StdEncoding.EncodeToString([]byte(text)); !slices.Equal(sent, []string{want}) {
		t.Errorf("sent %q, want %q in base64", sent, text)
	}
}

// A ciphertext and a token hold no white space, so what is round one is what
// printed it: the line break of an echo, the indent of a file it was copied
// from. Vault refused either as malformed, naming a value that looked right.
func TestTheWhiteSpaceRoundACiphertextOrATokenIsDropped(t *testing.T) {
	for _, tc := range []struct {
		id  string
		dry bool
	}{{"vault.transit.decrypt", false}, {"vault.wrap.get", false}, {"vault.wrap.get", true}} {
		sent, err := sentFor(t, tc.id, "\t vault:v1:made-up \r\n", tc.dry)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(sent, []string{"vault:v1:made-up"}) {
			t.Errorf("%s (dry run: %v) sent %q, want the value with nothing round it", tc.id, tc.dry, sent)
		}
	}
}

// A command that printed nothing but a line break handed over no token. Sent on,
// an empty one is worse than none: the library unwraps the token rta logged in
// with in its place. The refusal is the one for an input left out, in the words
// of the surface that left it out, and Vault is asked nothing.
func TestAPipeThatHeldOnlyWhiteSpaceIsAnInputLeftOut(t *testing.T) {
	for _, tc := range []struct {
		id  string
		dry bool
	}{{"vault.transit.decrypt", false}, {"vault.wrap.get", false}, {"vault.wrap.get", true}} {
		sent, err := sentFor(t, tc.id, " \n", tc.dry)
		verr := view.AsError(err, "")
		if err == nil || verr.Code != "core.input.missing" || verr.Input != pipedInputs[tc.id].input {
			t.Errorf("%s (dry run: %v): %+v, want the refusal of an input left out", tc.id, tc.dry, err)
		}
		if len(sent) != 0 {
			t.Errorf("%s (dry run: %v) asked Vault with %q", tc.id, tc.dry, sent)
		}
	}
}
