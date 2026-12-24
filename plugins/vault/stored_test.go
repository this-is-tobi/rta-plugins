package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// revealedAs is the lines of the page of each capability that hands a stored
// value back, with the field `held` holding value.
func revealedAs(t *testing.T, value any) map[string]view.Pair {
	t.Helper()
	fields := asJSON(t, map[string]any{"held": value})
	plaintext, _ := value.(string)
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/data/app/db":  `{"data":{"data":` + fields + `,"metadata":{"version":1}}}`,
		"/v1/sys/wrapping/unwrap": `{"data":` + fields + `}`,
		"/v1/transit/decrypt/app": `{"data":{"plaintext":"` + base64.StdEncoding.EncodeToString([]byte(plaintext)) + `"}}`,
	})
	out := map[string]view.Pair{}
	for id, call := range map[string]struct {
		line string
		in   map[string]any
	}{
		"vault.kv.get":          {"held", map[string]any{"path": "app/db"}},
		"vault.wrap.get":        {"held", map[string]any{"wrapping-token": "made-up"}},
		"vault.transit.decrypt": {"plaintext", map[string]any{"key": "app", "ciphertext": "vault:v1:made-up"}},
	} {
		v, err := capabilityByID(t, id).Run(context.Background(), vaultReq(t, id, srv.URL, call.in))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		page := v.(view.KeyValue)
		if len(page.Pairs) != 1 || page.Pairs[0].Key != call.line || len(page.Redacted) != 0 {
			t.Fatalf("%s: %+v, want the one line %q and no mask", id, page, call.line)
		}
		out[id] = page.Pairs[0]
	}
	return out
}

// What a secret holds was written by somebody else, and so were the names of its
// fields. A host grades a line by its words, so a field holding "expired" was
// drawn as a failure of the page's, and a service account's key kept as JSON was
// one long line of text: the page says the value is nobody's verdict, and names
// the language it is written in. The value itself is what a pipe and an agent
// get, so it is the one Vault holds, to the byte.
func TestAStoredValueIsGradedByNothingAndDrawnInItsLanguage(t *testing.T) {
	for value, syntax := range map[string]string{
		"failed":                       "",
		"expired 3 days ago":           "",
		`{"type":"service","id":"a1"}`: "json",
		"user: app\nhost: db.test\n":   "yaml",
	} {
		for id, p := range revealedAs(t, value) {
			if p.Value != value {
				t.Errorf("%s: %q came back as %q", id, value, p.Value)
			}
			if p.Status != view.StatusPlain {
				t.Errorf("%s: %q is graded %q by the page, want a line nothing grades", id, value, p.Status)
			}
			if p.Syntax != syntax {
				t.Errorf("%s: %q is drawn as %q, want %q", id, value, p.Syntax, syntax)
			}
		}
	}
}

// A field holds any JSON, and one that holds an object was shown as Go prints a
// map, which no program reads and a person misreads. It is the JSON somebody
// wrote: every name and every value of it, a character HTML would escape
// included, and a number as it was given. A list is the same document, not its
// items run together, where one holding a comma was two.
func TestAFieldThatHoldsAnObjectIsItsJSON(t *testing.T) {
	for want, value := range map[string]any{
		`{"hosts":["a&b","c"],"port":9007199254740993,"tls":true}`: map[string]any{
			"port": json.Number("9007199254740993"), "tls": true, "hosts": []string{"a&b", "c"}},
		`["one, two","three"]`: []string{"one, two", "three"},
	} {
		shown := revealedAs(t, value)
		for _, id := range []string{"vault.kv.get", "vault.wrap.get"} {
			if p := shown[id]; p.Value != want || p.Syntax != "json" {
				t.Errorf("%s: %s, drawn as %q, want %s", id, p.Value, p.Syntax, want)
			}
		}
	}
	for want, value := range map[string]any{"true": true, "300": 300, "": nil} {
		if p := revealedAs(t, value)["vault.kv.get"]; p.Value != want {
			t.Errorf("%v is shown as %q, want %q", value, p.Value, want)
		}
	}
}

// Transit encrypts bytes, a data key as often as a text, and an answer carries
// text: a plaintext that is not one failed the whole call, with an error about
// the plugin's transport. It comes back in base64, which is how Vault hands a
// plaintext over, on a line that says so and not on the one a program reads a
// text from.
func TestAPlaintextThatIsNotTextComesBackInBase64(t *testing.T) {
	for _, raw := range []string{"\x00\xff\x10key", "caf\xe9"} {
		encoded := base64.StdEncoding.EncodeToString([]byte(raw))
		srv, _ := recordingVault(t, map[string]string{"/v1/transit/decrypt/app": `{"data":{"plaintext":"` + encoded + `"}}`})
		v, err := runTransitDecrypt(context.Background(), vaultReq(t, "vault.transit.decrypt", srv.URL,
			map[string]any{"key": "app", "ciphertext": "vault:v1:made-up"}))
		if err != nil {
			t.Fatal(err)
		}
		want := view.Pair{Key: "plaintext (base64)", Value: encoded, Status: view.StatusPlain}
		if page := v.(view.KeyValue); len(page.Pairs) != 1 || page.Pairs[0] != want {
			t.Errorf("%q: %+v, want %+v", raw, page.Pairs, want)
		}
	}
}
