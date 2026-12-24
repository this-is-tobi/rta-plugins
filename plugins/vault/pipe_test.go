package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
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

// The fields of a secret are given in one entry when they are piped, as every entry given on
// the command line is in the shell's history. One field is a pair and several are a JSON
// object: lines of pairs would cut a certificate at the "=" its base64 ends with.
func TestTheFieldsOfASecretAreReadOutOfOnePipe(t *testing.T) {
	const lost = "\ufffd"
	const cert = "-----BEGIN CERTIFICATE-----\nMIIB==\nQ==\n-----END CERTIFICATE-----"
	for name, tc := range map[string]struct {
		given []string
		sf    plugin.Surface
		want  map[string]any
	}{
		"what echo prints":      {[]string{"password=made-up\n"}, plugin.SurfaceCLI, map[string]any{"password": "made-up"}},
		"from another system":   {[]string{"password=made-up\r\n"}, plugin.SurfaceCLI, map[string]any{"password": "made-up"}},
		"a file's last line":    {[]string{"key=" + cert + "\n"}, plugin.SurfaceCLI, map[string]any{"key": cert + "\n"}},
		"a file under a name":   {[]string{".env=A=1\nB=2\n"}, plugin.SurfaceCLI, map[string]any{".env": "A=1\nB=2\n"}},
		"the same, unhidden":    {[]string{"env=A=1\nB=2"}, plugin.SurfaceCLI, map[string]any{"env": "A=1\nB=2"}},
		"base64 cut to a width": {[]string{"key=bWFk\nZS11cA=="}, plugin.SurfaceCLI, map[string]any{"key": "bWFk\nZS11cA=="}},
		"an empty field":        {[]string{"note="}, plugin.SurfaceCLI, map[string]any{"note": ""}},
		"an agent's own":        {[]string{"password=made-up\n"}, plugin.SurfaceMCP, map[string]any{"password": "made-up\n"}},
		"one of several":        {[]string{"a=b\n", "c=d"}, plugin.SurfaceCLI, map[string]any{"a": "b\n", "c": "d"}},
		"a value of many line":  {[]string{"cert=" + cert}, plugin.SurfaceCLI, map[string]any{"cert": cert}},
		"the lost character":    {[]string{`{"note":"` + lost + `"}`}, plugin.SurfaceCLI, map[string]any{"note": lost}},
		"the same, spelled out": {[]string{`{"note":"\uFFFD"}`}, plugin.SurfaceCLI, map[string]any{"note": lost}},
		"a document": {[]string{" {\"user\": \"app\", \"port\": 5432, \"tls\": {\"cert\": \"a\\n\"}}\n"}, plugin.SurfaceCLI,
			map[string]any{"user": "app", "port": json.Number("5432"), "tls": map[string]any{"cert": "a\n"}}},
	} {
		got, verr := dataFields(tc.sf, tc.given)
		if verr != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: read as %q (%v), want %q", name, got, verr, tc.want)
		}
	}
}

// What is not a secret's fields is refused, never stored under what looked like a name in it
// and never repeated: a name is masked nowhere.
func TestWhatIsNotFieldsIsRefusedAndNotRepeated(t *testing.T) {
	const secret = "bWFkZS11cA"
	document := `{"password":"` + secret + `=="}`
	for name, tc := range map[string]struct {
		given []string
		said  string
	}{
		"cut short":               {[]string{`{"password": "` + secret + `"`}, "opens as a JSON object and is not one"},
		"two documents":           {[]string{document + document}, "opens as a JSON object and is not one"},
		"with more after it":      {[]string{document + " " + secret}, "opens as a JSON object and is not one"},
		"with nothing in it":      {[]string{"{}"}, "no field in it"},
		"a field with no name":    {[]string{`{"":"` + secret + `"}`}, "a field that has no name"},
		"half of a character":     {[]string{`{"password":"` + secret + `\ud8e9"}`}, "an escape in it that is no character"},
		"a list":                  {[]string{"[" + document + "]"}, "not a field's name"},
		"after a byte order mark": {[]string{string(rune(0xfeff)) + document}, "not a field's name"},
		"quoted twice":            {[]string{"'" + document + "'"}, "not a field's name"},
		"split at a comma":        {[]string{`{"password":"` + secret + `=`, `y=z"}`}, "not a field's name"},
		"no name":                 {[]string{"=" + secret}, "not a field's name"},
		"a document in one line":  {[]string{"data: {password: " + secret + "==}"}, "not a field's name"},
		"a quoted value":          {[]string{`password: "` + secret + `=="`}, "not a field's name"},
		"a document over lines":   {[]string{"password:\n  " + secret + "==x"}, "not a field's name"},
		"a pair after such mark":  {[]string{string(rune(0xfeff)) + "password=" + secret}, "not a field's name"},
		"a value alone":           {[]string{secret + "=="}, "is not key=value"},
		"a file of settings":      {[]string{"DB_USER=app\nDB_PASSWORD=" + secret + "\n"}, "is lines of key=value"},
		"one with comments":       {[]string{"\nexport DB_USER=app\n\n# the owner's\nDB_NOTE=\nexport DB_PASSWORD=" + secret}, "is lines of key=value"},
	} {
		for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP, plugin.SurfaceTUI} {
			got, verr := dataFields(sf, tc.given)
			if verr == nil || verr.Code != "vault.data.invalid" || verr.Input != "data" || !strings.Contains(verr.Message, tc.said) {
				t.Errorf("%s, %s: read as %v (%+v), want it refused as %q", name, sf, got, verr, tc.said)
			} else if strings.Contains(verr.Message+verr.Hint, secret) {
				t.Errorf("%s, %s: the refusal repeats what it was given: %q", name, sf, verr.Message)
			}
			if verr != nil && strings.Contains(verr.Hint, "JSON") == (sf == plugin.SurfaceTUI) {
				t.Errorf("%s, %s: a box splits a document at its commas, and the hint says %q", name, sf, verr.Hint)
			}
		}
	}
}

// What takes a secret's fields takes them from a pipe, hidden, and is not refused before the
// pipe is read.
func TestWhatTakesASecretsFieldsReadsAPipe(t *testing.T) {
	for _, id := range []string{"vault.kv.set", "vault.wrap.set"} {
		for _, f := range capabilityByID(t, id).Inputs {
			if f.Name == "data" && (!f.Piped || f.Required || f.Type != plugin.SecretSlice) {
				t.Errorf("%s: data is piped=%v required=%v %s", id, f.Piped, f.Required, f.Type)
			}
		}
	}
}
