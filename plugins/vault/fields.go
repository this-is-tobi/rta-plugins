package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// dataField is the input a secret's fields are given in, for each capability that takes
// them.
//
// Piped, since an argument is in the shell's history and in the process table while the call
// runs, and what this one holds is every credential of the secret. A SecretSlice, so that
// none of it is offered back on tab or written to the agents' record in the clear.
func dataField() plugin.Field {
	return plugin.Field{Name: "data", Type: plugin.SecretSlice, Piped: true,
		Help: "key=value, repeated per field, or one JSON object of them. " +
			"A single one-line value loses the line break that ends it, as echo writes one"}
}

// dataHint says how data carries a secret's fields: on the CLI a flag repeated
// once per field, and elsewhere a list with one field per value. A box splits what is typed
// at its commas, so it is not told of the object.
func dataHint(sf plugin.Surface) string {
	const whole = " — or give one alone that is a JSON object, whose members are the fields"
	switch sf {
	case plugin.SurfaceTUI:
		return "each value in " + sf.InputName("data") + " is one key=value pair, one per field"
	case plugin.SurfaceMCP:
		return "each value in " + sf.InputName("data") + " is one key=value pair, one per field" + whole
	}
	return "each " + sf.InputName("data") + " is one key=value pair, repeated for more than one" + whole
}

// dataFields parses a repeated key=value input into a map, the shape every
// KV-writing capability here needs — the same convention `kubectl create
// secret generic --from-literal` uses, chosen because a Vault secret is a
// small document (several fields), not the single value builtin/kv stores,
// and plugin.Field has no map type to ask for one directly.
//
// The only entry may be the whole document instead, a JSON object, which is how one text
// holds several fields: what is piped arrives as one entry. Never lines of key=value, which
// would take a field apart at the "=" a certificate's or a key's base64 ends with, and which
// are refused where they are told for what they are: stored, a file of settings was one field
// holding all the others, and the version it replaced held each.
//
// On the CLI the line break the only entry ends with is dropped from a value of one line:
// echo writes one, and a password stored with it is refused wherever it is used, by a reader
// who sees nothing wrong with it. A value of several lines is a file's, and a private key
// without its last line break is one ssh does not read.
//
// No refusal repeats what an entry holds: one with no "=" is most often a value given
// without its key, which is the secret itself, and a message is returned to the caller and
// written to the agents' record, which holds this input masked. What is before a "=" is no
// safer to quote, or to store as a field's name, which nothing masks: a document in a form
// this does not read was cut at the first "=" of a password in it.
func dataFields(sf plugin.Surface, pairs []string) (map[string]interface{}, *view.Error) {
	if len(pairs) == 1 {
		switch {
		case strings.HasPrefix(strings.TrimSpace(pairs[0]), "{"):
			return jsonFields(sf, pairs[0])
		case linesOfPairs(pairs[0]):
			return nil, notFields(sf, "%s is lines of key=value, and one entry is one field", sf.InputName("data"))
		}
		if line, ended := strings.CutSuffix(pairs[0], "\n"); ended && sf == plugin.SurfaceCLI && !strings.Contains(line, "\n") {
			pairs = []string{strings.TrimSuffix(line, "\r")}
		}
	}
	data := make(map[string]interface{}, len(pairs))
	for i, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		switch {
		// A value of "=" alone is what the padding of a base64 text leaves.
		case !ok, value == "=":
			return nil, notFields(sf, "entry %d of %s is not key=value", i+1, sf.InputName("data"))
		case !namesField(key):
			return nil, notFields(sf, "what is before the "+`"="`+" of entry %d of %s is not a field's name", i+1, sf.InputName("data"))
		}
		data[key] = value
	}
	return data, nil
}

func notFields(sf plugin.Surface, message string, about ...any) *view.Error {
	return view.Errorf("vault.data.invalid", message, about...).WithHint(dataHint(sf)).WithInput("data")
}

// namesField reports whether key can be a field's name: not what is left of a document cut
// at a "=", which a brace, a quotation mark or a character nothing shows gives away.
func namesField(key string) bool {
	return key != "" && !strings.ContainsFunc(key, func(r rune) bool {
		return r == '{' || r == '"' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}

// settingLine is how a line of a file of settings begins, a shell's or a container's.
var settingLine = regexp.MustCompile(`^(export[ \t]+)?[A-Za-z_][A-Za-z0-9_.-]*=`)

// linesOfPairs reports whether text is several lines of key=value and nothing else but the
// blank lines and the comments of such a file.
//
// Not where the first line gives the file a name of its own (.env=DB_USER=app), and not on
// the "=" a value's own lines may end with: base64 cut to a width is lines of letters, the
// last of them padded.
func linesOfPairs(text string) bool {
	first, others, _ := strings.Cut(strings.TrimLeft(text, "\r\n"), "\n")
	if _, value, _ := strings.Cut(first, "="); !settingLine.MatchString(first) || settingLine.MatchString(value) {
		return false
	}
	given := false
	for line := range strings.Lines(others) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !settingLine.MatchString(line) {
			return false
		}
		_, value, _ := strings.Cut(line, "=")
		given = given || strings.Trim(value, "=") != ""
	}
	return given
}

// jsonFields is the fields text holds as one JSON object, a number as it is written.
func jsonFields(sf plugin.Surface, text string) (map[string]interface{}, *view.Error) {
	var data map[string]interface{}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	err := dec.Decode(&data)
	if err == nil {
		_, err = dec.Token()
	}
	_, unnamed := data[""]
	switch {
	case !errors.Is(err, io.EOF):
		return nil, notFields(sf, "%s opens as a JSON object and is not one", sf.InputName("data"))
	case len(data) == 0:
		return nil, notFields(sf, "%s is a JSON object with no field in it", sf.InputName("data"))
	case unnamed:
		return nil, notFields(sf, "%s is a JSON object with a field that has no name", sf.InputName("data"))
	case lostInReading(text, data):
		return nil, notFields(sf, "%s is a JSON object with an escape in it that is no character", sf.InputName("data"))
	}
	return data, nil
}

// lostInReading reports whether data holds a U+FFFD that text does not spell: what the
// decoder leaves, without a word, for half of a character written as an escape.
func lostInReading(text string, data map[string]interface{}) bool {
	const lost = "\ufffd"
	return strings.Contains(fmt.Sprint(data), lost) && !strings.Contains(text, lost) &&
		!strings.Contains(strings.ToLower(text), `\ufffd`)
}
