package main

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/this-is-tobi/rta/pkg/view"
)

type (
	fields = map[string]any
	list   = []any
)

// made is a value put together here, so that no scanner takes it for a leak.
func made(parts ...string) string { return strings.Join(parts, "") }

// saying is an application whose every sentence is this one, with a source.
func saying(message string, source fields) fields {
	spec := fields{"project": "default"}
	if source != nil {
		spec["source"] = source
	}
	return fields{"metadata": fields{"name": "shop", "namespace": "argocd"}, "spec": spec, "status": fields{"controllerNamespace": "argocd",
		"sync": fields{"status": "OutOfSync"}, "health": fields{"status": "Degraded", "message": message},
		"conditions":     list{fields{"type": "SyncError", "message": message}},
		"operationState": fields{"phase": "Failed", "message": message},
		"resources": list{fields{"kind": "ConfigMap", "name": "a", "status": "OutOfSync",
			"health": fields{"status": "Degraded", "message": message}}}}}
}

func parametersOf(values ...string) fields {
	parameters := make(list, len(values))
	for i, v := range values {
		parameters[i] = fields{"name": "auth.p" + strconv.Itoa(i), "value": v}
	}
	return fields{"helm": fields{"parameters": parameters}}
}

// answersOf is an Argo CD with this application alone, which every capability
// that takes one can be asked of.
func answersOf(t *testing.T, app fields) map[string]string {
	t.Helper()
	one := quoted(t, app)
	begun := strings.Replace(one, `"status":{`, `"operation":{"sync":{}},"status":{`, 1)
	return map[string]string{"/v1/applications/shop": one, "/v1/applications/shop?refresh=normal": one,
		"/v1/applications/shop/syncwindows": `{"canSync":true}`, "/v1/applications/shop/managed-resources": `{}`,
		"/v1/account/can-i/applications/sync/default/shop": `{"value":"yes"}`, "POST /v1/applications/shop/sync": begun}
}

// everyWord is all that is said of an application by the capabilities that take
// one, run and as a dry run.
func everyWord(t *testing.T, app fields) string {
	t.Helper()
	srv := argo(t, answersOf(t, app))
	var all strings.Builder
	for _, c := range Plugin().Capabilities {
		if !hasInput(c.ID, "app") {
			continue
		}
		for _, dry := range []bool{false, true} {
			v, verr := outcome(t, c.ID, srv.inputs(fields{"app": "shop"}), dry)
			if verr != nil {
				t.Fatalf("%s: %s", c.ID, told(t, nil, verr))
			}
			all.WriteString(c.ID + ": " + told(t, v, verr) + "\n")
		}
	}
	return all.String()
}

// repeats reports whether text has the secret in it, quoted or not.
func repeats(text, secret string) bool {
	return strings.Contains(text, secret) || strings.Contains(strings.ReplaceAll(text, `\`, ""), secret)
}

func wantUnsaid(t *testing.T, app fields, secret string) {
	t.Helper()
	if text := everyWord(t, app); repeats(text, secret) {
		t.Errorf("%q is said:\n%s", secret, text)
	}
}

const tooShort = "execution error at (chart/templates/s.yaml:1:25): the password VALUE is too short"

// A value is one wherever an application can hold it and however that is written.
func TestAMessageRepeatsNothingAnApplicationIsRenderedWith(t *testing.T) {
	pass := made("hunt", "er2x9")
	message := strings.ReplaceAll(tooShort, "VALUE", pass)
	for name, source := range map[string]fields{
		"values, a comment behind it":         {"helm": fields{"values": "db:\n  password: " + pass + " # rotate me\n"}},
		"values, in a comment":                {"helm": fields{"values": "db:\n  # password: " + pass + "\n"}},
		"values, a comment alone":             {"helm": fields{"values": "a: b # " + pass + "\n"}},
		"values, in braces":                   {"helm": fields{"values": "db: {password: " + pass + "}\n"}},
		"values, as JSON":                     {"helm": fields{"values": `{"db":{"password":"` + pass + `"}}`}},
		"values, in brackets":                 {"helm": fields{"values": "passwords: [" + pass + ", other]\n"}},
		"values, anchored":                    {"helm": fields{"values": "password: &pw " + pass + "\n"}},
		"values, a tab behind the colon":      {"helm": fields{"values": "password:\t" + pass + "\n"}},
		"values, tagged":                      {"helm": fields{"values": "password: !!str " + pass + "\n"}},
		"values, a properties file":           {"helm": fields{"values": "conf: |\n  user=x\n  password=" + pass + "\n"}},
		"values, YAML in it":                  {"helm": fields{"values": "conf: |\n  a:\n    - {b: " + pass + "}\n"}},
		"values, a connection string":         {"helm": fields{"values": "dsn: host=db password=" + pass + " user=x\n"}},
		"values, an address":                  {"helm": fields{"values": "url: postgres://u:" + pass + "@db/x\n"}},
		"values, the second of two addresses": {"helm": fields{"values": "urls: https://a:b@one.example.com/x https://u:" + pass + "@two.example.com/x\n"}},
		"values, no YAML":                     {"helm": fields{"values": "\"unfinished\n{ " + pass + ", }\n"}},
		"values, an object":                   {"helm": fields{"valuesObject": fields{"name": pass}}},
		"a parameter":                         parametersOf(pass),
		"a field of a later version":          {"helm": fields{"fromSomewhere": fields{"name": pass}}},
		"an object where a word belongs":      {"name": fields{"x": pass}},
		"a JSON patch":                        {"kustomize": fields{"patches": list{fields{"patch": `[{"op":"replace","path":"/data/p","value":"` + pass + `"}]`}}}},
		"an annotation for every one":         {"kustomize": fields{"commonAnnotations": fields{"p": pass}}},
		"a jsonnet variable":                  {"directory": fields{"jsonnet": fields{"extVars": list{fields{"name": "p", "value": pass}}}}},
		"a jsonnet argument":                  {"directory": fields{"jsonnet": fields{"tlas": list{fields{"name": "p", "value": pass}}}}},
		"a plugin's variable":                 {"plugin": fields{"env": list{fields{"name": "P", "value": pass}}}},
		"a plugin's parameter":                {"plugin": fields{"parameters": list{fields{"name": "p", "map": fields{"name": pass}}}}},
		"the user of the repository":          {"repoURL": "https://" + pass + "@git.example.com/a.git"},
		"the password of a values file":       {"helm": fields{"valueFiles": list{"https://u:" + pass + "@files.example.com/v.yaml"}}},
		"a password, encoded":                 {"repoURL": "https://u:" + strings.Replace(pass, "h", "%68", 1) + "@git.example.com/a.git"},
		"the signature of the repository":     {"repoURL": "https://git.example.com/a.git?sig=" + pass},
	} {
		t.Run(name, func(t *testing.T) { wantUnsaid(t, saying(message, source), pass) })
	}
}

// What an application is made of is in more places than its source.
func TestAMessageRepeatsNothingHeldBesideTheSource(t *testing.T) {
	pass := made("old-", "hunter2")
	message := strings.ReplaceAll(tooShort, "VALUE", pass)
	was := parametersOf(pass)
	for name, put := range map[string]func(app, spec, status fields){
		"a source that is hydrated": func(_, spec, _ fields) {
			spec["sourceHydrator"] = fields{"drySource": was, "syncSource": fields{"path": "a"}}
		},
		"one of several sources": func(_, spec, _ fields) { spec["sources"] = list{fields{"path": "a"}, was} },
		"the info of the application": func(_, spec, _ fields) {
			spec["info"] = list{fields{"name": "admin", "value": pass}}
		},
		"the last operation": func(_, _, status fields) {
			status["operationState"].(fields)["operation"] = fields{"sync": fields{"source": was}}
		},
		"what the last operation used": func(_, _, status fields) {
			status["operationState"].(fields)["syncResult"] = fields{"source": was}
		},
		"manifests given with an operation": func(_, _, status fields) {
			status["operationState"].(fields)["operation"] = fields{"sync": fields{"manifests": list{`{"stringData":{"p":"` + pass + `"}}`}}}
		},
		"an earlier deployment": func(_, _, status fields) { status["history"] = list{fields{"id": 0, "source": was}} },
		"what it was compared to": func(_, _, status fields) {
			status["sync"].(fields)["comparedTo"] = fields{"source": was}
		},
		"the copy kubectl keeps": func(app, _, _ fields) {
			app["metadata"].(fields)["annotations"] = fields{"kubectl.kubernetes.io/last-applied-configuration": quoted(t, fields{"spec": fields{"source": was}})}
		},
	} {
		t.Run(name, func(t *testing.T) {
			app := saying(message, parametersOf("brand-new"))
			put(app, app["spec"].(fields), app["status"].(fields))
			wantUnsaid(t, app, pass)
		})
	}
}

// kubectl's copy of an application is one more application, and not a value from
// its first word to its last.
func TestTheCopyKubectlKeepsHidesNoOrdinaryWord(t *testing.T) {
	pass := made("hunt", "er2x9")
	source := parametersOf(pass)
	source["repoURL"], source["path"] = "https://git.example.com/a.git", "chart"
	app := saying(strings.ReplaceAll(tooShort, "VALUE", pass)+", of https://git.example.com/a.git/info", source)
	app["metadata"].(fields)["annotations"] = fields{lastApplied: quoted(t, fields{"kind": "Application", "metadata": fields{"name": "shop"}, "spec": app["spec"]})}
	want := "execution error at (chart/templates/s.yaml:1:25): the password <hidden> is too short, of https://git.example.com/a.git/info"
	if got := pairs(t, section(t, pageOf(t, app), "summary"))["message"]; got != want {
		t.Errorf("the message is %q, want %q", got, want)
	}
}

// Helm has every number of its values as a float64, which Go writes a long one of
// with an exponent.
func TestANumberIsTakenOutAsATemplateWritesIt(t *testing.T) {
	for name, source := range map[string]fields{
		"an object": {"helm": fields{"valuesObject": fields{"pin": 73519284}}},
		"YAML":      {"helm": fields{"values": "pin: 73519284\n"}},
	} {
		for _, written := range []string{"73519284", "7.3519284e+07"} {
			t.Run(name+", "+written, func(t *testing.T) {
				wantUnsaid(t, saying("the pin "+written+" is too short", source), written)
			})
		}
	}
}

// A value of a few letters is one behind its key, and nothing to miss anywhere
// else.
func TestAShortValueGoesWhereItsKeyIsSaid(t *testing.T) {
	source := fields{"helm": fields{"values": "pin: 123\nport: 80\nenv: [{name: tok, value: 5z}]\n", "valuesObject": fields{"code": "x9"},
		"parameters": list{fields{"name": "auth.key", "value": "7q"}}}}
	for said, want := range map[string]string{
		"no: pin 123 is taken":                     "no: pin <hidden> is taken",
		"tok=5z is no token":                       "tok=<hidden> is no token",
		`{pin="123"}`:                              `{pin="<hidden>"}`,
		"spec.pin: Invalid value: 123: must be":    "spec.pin: Invalid value: <hidden>: must be",
		`spec.code: Invalid value: "x9": must be`:  `spec.code: Invalid value: "<hidden>": must be`,
		"the key 7q is no key":                     "the key <hidden> is no key",
		"the pin 1234, 123 of 80, exit status 1":   "the pin 1234, 123 of 80, exit status 1",
		"dial tcp 10.0.0.1:80: connection refused": "dial tcp 10.0.0.1:80: connection refused",
	} {
		got := pairs(t, section(t, pageOf(t, saying(said, source)), "summary"))["message"]
		if got != want {
			t.Errorf("%q is said as %q, want %q", said, got, want)
		}
	}
}

// What is no YAML has no values to be told apart, so its words are.
func TestTheWordsOfWhatIsNoYAMLAreValues(t *testing.T) {
	for _, value := range []string{made("hunt}", "er2x9"), made("hunt[", "er2x9")} {
		for _, text := range []string{"{a: " + value + ", b: c}", "{a: [" + value + ", b: c}", "[" + value + "\n", "x: @" + value + " }",
			"{a: {b: " + value + ", c: d"} {
			page := pageOf(t, saying("no "+value+" here", fields{"helm": fields{"values": text}}))
			if got := pairs(t, section(t, page, "summary"))["message"]; got != "no <hidden> here" {
				t.Errorf("of %q the message is %q", text, got)
			}
		}
	}
}

// A message is written on one line, and a value need not be.
func TestAValueIsFoundWhateverWhiteSpaceIsInIt(t *testing.T) {
	for name, source := range map[string]fields{
		"a parameter":                  parametersOf(made("hunt", " \n  er2x9")),
		"a tab, which the lexer drops": {"helm": fields{"values": made("{p: hunt", "\ter2x9, q: r}\n")}},
	} {
		t.Run(name, func(t *testing.T) { wantUnsaid(t, saying("the password hunt er2x9 is too short", source), "er2x9") })
	}
	if got := said("it was hu nt.", heldAs("hu \n\t nt")...); got != "it was <hidden>." {
		t.Errorf("of a value of two lines is left %q", got)
	}
	if got := said("it was ababab.", heldAs("abab")...); got != "it was <hidden>." {
		t.Errorf("of a value that begins inside itself is left %q", got)
	}
}

// The address in a message need not be one the application holds, and a value may
// be a word of it: taken out first, it would leave the rest with nothing to be
// known by.
func TestAnAddressLosesItsCredentialWhateverTheValuesAre(t *testing.T) {
	pass := made("hunt", "er2x9")
	message := "Get \"https://deploy:" + pass + "@git.example.com/a.git?sig=" + pass + "\": dial tcp: timeout"
	for _, value := range []string{"https", "deploy", "git.example.com", "a.git", "//deploy", "?sig"} {
		wantUnsaid(t, saying(message, parametersOf(value)), pass)
		if got := said(message, heldAs(value)...); strings.Contains(got, pass) {
			t.Errorf("without %q the message is %q", value, got)
		}
	}
}

// true and https say nothing, and a sentence has them often.
func TestAnOrdinaryWordStaysInASentence(t *testing.T) {
	source := fields{"helm": fields{"values": "a: true\nb: \"true\"\nc: https\nd: null\n"}}
	const said = "true: https is no scheme, null and void"
	if got := pairs(t, section(t, pageOf(t, saying(said, source)), "summary"))["message"]; got != said {
		t.Errorf("said = %q", got)
	}
}

func pageOf(t *testing.T, app fields) view.View {
	t.Helper()
	v, verr := argo(t, answersOf(t, app)).run(t, "argocd.app.show", fields{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	return v
}

// Whatever a value is made of, wherever it is written and however a message quotes
// it, what is left of the message has not its letters in their order.
func TestNoValueIsLeftWhateverQuotesIt(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	odd := []rune("\"'\\`#:{}[],&*!|>%@=;?/~ \t\n-$<\u00e9")
	random := func() string {
		var b strings.Builder
		for i := range 8 + r.IntN(8) {
			if i > 0 && r.IntN(3) == 0 {
				b.WriteRune(odd[r.IntN(len(odd))])
				continue
			}
			b.WriteByte(byte('a' + r.IntN(26)))
		}
		return b.String()
	}
	letters := func(text string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) {
				return r
			}
			return -1
		}, text)
	}
	inGo := func(v string) string { return strings.Trim(strconv.Quote(v), `"`) }
	inJSON := func(v string) string { return strings.Trim(quoted(t, v), `"`) }
	for range 300 {
		value := random()
		if len(letters(value)) < 6 {
			continue
		}
		q := quoted(t, value)
		for where, source := range map[string]fields{
			"a parameter":  parametersOf(value),
			"an object":    {"helm": fields{"valuesObject": fields{"db": fields{"password": value}}}},
			"JSON":         {"helm": fields{"values": `{"db":{"password":` + q + `}}`}},
			"YAML":         {"helm": fields{"values": "db: {user: x, password: " + q + "} # why\n"}},
			"YAML in YAML": {"helm": fields{"values": "file: " + quoted(t, "db:\n  password: "+q+"\n") + "\n"}},
		} {
			held, err := decode([]byte(quoted(t, fields{"spec": fields{"source": source}})), &struct{}{}, answered)
			if err != nil {
				t.Fatal(err)
			}
			for how, says := range map[string]string{"nothing": value, "Go": inGo(value), "JSON": inJSON(value),
				"YAML": strings.ReplaceAll(value, "'", "''"), "Go, and JSON before": inGo(inJSON(value))} {
				if got := said("password "+says+" is refused", held...); strings.Contains(letters(got), letters(value)) {
					t.Errorf("%q held in %s and quoted by %s is in %q", value, where, how, got)
				}
			}
		}
	}
}
