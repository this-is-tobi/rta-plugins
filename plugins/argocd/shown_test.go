package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestAnAddressIsWrittenWithoutWhatItCarries(t *testing.T) {
	pass := made("p", "4ss")
	hex := strings.Repeat("ab", 32)
	for raw, want := range map[string]string{
		"https://git.example.com/team/app.git":                                 "https://git.example.com/team/app.git",
		"https://someone:" + pass + "@git.example.com/team/app.git":            "https://git.example.com/team/app.git",
		"https://" + pass + "@git.example.com/team/app.git":                    "https://git.example.com/team/app.git",
		"https://git.example.com/app.git?sig=" + pass:                          "https://git.example.com/app.git",
		"https://git.example.com/app.git#" + pass:                              "https://git.example.com/app.git",
		"https://someone:a@" + pass + "@git.example.com/app.git":               "https://git.example.com/app.git",
		"https://10.0.0.1:6443":                                                "https://10.0.0.1:6443",
		"https://[fd00::1]:6443":                                               "https://[fd00::1]:6443",
		"https://kubernetes.default.svc":                                       "https://kubernetes.default.svc",
		"!https://someone:" + pass + "@git.example.com/*":                      "!https://git.example.com/*",
		"ssh://git@git.example.com:team/app.git":                               "ssh://git.example.com:team/app.git",
		"git@git.example.com:team/app.git":                                     "git.example.com:team/app.git",
		"someone:" + pass + "@git.example.com/app.git":                         "git.example.com/app.git",
		"registry.example.com/charts":                                          "registry.example.com/charts",
		"oci://registry.example.com/web@sha256:" + hex:                         "oci://registry.example.com/web@sha256:" + hex,
		"https://git.example.com/\x1b[31mred\x1b[0m\u202e/app.git":             "https://git.example.com/[31mred[0m/app.git",
		"  https://" + pass + ":x@git.example.com/app.git?token=" + pass + " ": "https://git.example.com/app.git",
		"*": "*",
		"":  "",
	} {
		if got := address(raw); got != want {
			t.Errorf("address(%q) = %q, want %q", raw, got, want)
		}
	}
}

// A password may hold any of the characters that end the part it is in, and then
// nobody can say where it ends.
func TestAnAddressThatCannotBeToldFromItsUserIsHidden(t *testing.T) {
	pass := made("p", "4ss")
	for _, raw := range []string{"https://someone:a/" + pass + "@git.example.com/app.git", "https://someone:a?" + pass + "@git.example.com/app.git",
		"https://someone:123/" + pass + "@git.example.com/app.git", "https://token/" + pass + "@git.example.com/app.git",
		"https://someone:a@b/" + pass + "@git.example.com/app.git", "https://someone:a@b?" + pass + "@git.example.com/app.git",
		"https://mirror.example.com/https://someone:" + pass + "@two.example.com/y", "https://mirror.example.com/https%3A%2F%2Fu%3A" + pass + "%40two",
		"https://git.example.com/app.git?sig=a@" + pass, "https://someone:" + pass} {
		if got := address(raw); got != "https://"+hidden {
			t.Errorf("address(%q) = %q", raw, got)
		}
	}
	for _, raw := range []string{"someone:123/" + pass + "@git.example.com", "://" + pass, "an address " + pass + "://x"} {
		if got := address(raw); got != hidden {
			t.Errorf("address(%q) = %q", raw, got)
		}
	}
}

func heldAs(values ...string) []*withheld {
	c := newCollector()
	for _, v := range values {
		c.add("", v)
	}
	return []*withheld{c.withheld()}
}

// The message Argo CD v3.6 gave of a chart that refused its values, word for word
// but for the value: the helm command quoted whole, the value with its spaces and
// no quotes, and once more in the chart's own words.
const chartRefused = "Failed to load target state: failed to generate manifest for source 1 of 1: rpc error: code = Unknown desc = failed to " +
	"execute helm template command: failed running helm: `helm template shop . --namespace shop --kube-version 1.36.1 --set password=VALUE --set " +
	"boom=true <api versions removed> --include-crds` failed exit status 1: Error: execution error at (chart/templates/s.yaml:1:25): the " +
	"password VALUE is too short\n\nUse --debug flag to render out invalid YAML"

func TestAMessageLosesTheHelmCommandAndTheValuesItRepeats(t *testing.T) {
	value := made("hunter ", "two and more")
	text := strings.ReplaceAll(chartRefused, "VALUE", value)
	got := said(text, heldAs(value)...)
	for _, part := range []string{"hunter", "two and more", "--set", "\n"} {
		if strings.Contains(got, part) {
			t.Errorf("%q is still in %q", part, got)
		}
	}
	for _, part := range []string{"helm failed exit status 1", "the password <hidden> is too short", "Failed to load target state"} {
		if !strings.Contains(got, part) {
			t.Errorf("%q is gone from %q", part, got)
		}
	}
}

// A value may hold the end of the command that quotes it, and a message may be
// cut before its end: neither leaves the rest of the command to be read.
func TestTheHelmCommandGoesWhateverIsInIt(t *testing.T) {
	for text, want := range map[string]string{
		"a: `helm template . --set a=x` failed b --set c=d` failed exit status 1: why": "a: helm failed exit status 1: why",
		"a: `helm template . --set a=secret":                                           "a: helm",
		"a: `helm pull oci://x --set a=secret` timed out":                              "a: helm timed out",
		"nothing of it": "nothing of it",
	} {
		if got := withoutCommand(text); got != want {
			t.Errorf("withoutCommand(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestAnAddressInAMessageLosesItsCredential(t *testing.T) {
	pass := made("p", "4ss")
	for text, want := range map[string]string{
		"unable to list refs of 'https://someone:" + pass + "@git.example.com/app.git?sig=" + pass + "': https://a:" + pass + "@b.example.com refused it": "unable to list refs of 'https://git.example.com/app.git': https://b.example.com refused it",
		"unable to access https://u:x'" + pass + "@git.example.com/a.git: 403":                                                                            "unable to access https://git.example.com/a.git: 403",
		`{"url":"https:\/\/u:` + pass + `@git.example.com"}: 403`:                                                                                         `<hidden>`,
		`Get "https://10.0.0.1:443/version?timeout=32s": EOF`:                                                                                             `Get "https://10.0.0.1:443/version": EOF`,
		"cannot reach https://10.0.0.1:443, https://b.example.com: EOF":                                                                                   "cannot reach https://10.0.0.1:443, https://b.example.com: EOF",
		"see https://docs.example.com/a.":                                                                                                                 "see https://docs.example.com/a.",
		// Nobody can say where the password ends, so all of the word goes.
		"tried https://a:b@one.example.com/x,https://u:" + pass + "@two.example.com/y: 502": "tried https://<hidden> 502",
		"GET https://mirror.example.com/https://u:" + pass + "@two.example.com/y: 502":      "GET https://<hidden> 502",
		// Nor whether there was more to come.
		"unable to access https://u:" + pass:                       "unable to access https://<hidden>",
		"unable to access https://" + pass:                         "unable to access https://<hidden>",
		"unable to access https://" + pass + "/" + pass:            "unable to access https://<hidden>",
		"unable to access 'https://u:1'" + pass + " ...":           "unable to access 'https://<hidden>",
		"unable to access https://u:" + pass + " " + pass + "@b/c": "unable to access https://<hidden>",
	} {
		if got := said(text); got != want {
			t.Errorf("said(%q) = %q, want %q", text, got, want)
		}
	}
}

// Of two values one of which begins the other, the longer goes first: the shorter
// one would leave its end.
// What is said behind an address that a message quotes is said still, though the
// message is where the address was learnt from.
func TestAnAddressAMessageQuotesHidesNothingBehindIt(t *testing.T) {
	const message = `Get "https://user@git.example.com/shop.git/info/refs?service=git-upload-pack": connection reset`
	held, err := decode([]byte(quoted(t, saying(message, nil))), &struct{}{}, answered)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := said(message, held...), `Get "https://git.example.com/shop.git/info/refs": connection reset`; got != want {
		t.Errorf("said %q, want %q", got, want)
	}
}

func TestACredentialThatIsAValueTooLeavesNoMarkInAnAddress(t *testing.T) {
	pass := made("hunt", "er2x9")
	if got, want := said("see https://u:"+pass+"@h.example.com/x now", heldAs(pass)...), "see https://h.example.com/x now"; got != want {
		t.Errorf("said %q, want %q", got, want)
	}
}

func TestTheLongestValueIsTakenOutFirst(t *testing.T) {
	short := "abcd"
	long := short + "efgh"
	if got := said("it was "+long, heldAs(short, long)...); got != "it was <hidden>" {
		t.Errorf("said = %q", got)
	}
}

// An older server writes the patch it could not apply, a Secret's as any other. A person is
// not shown an object either, and is shown a value alone, which is no Secret's.
func TestASentenceEndsWhereAnObjectBegins(t *testing.T) {
	pass := made("not base64 ", "hunter2")
	for text, want := range map[string]string{
		`error when patching "/dev/shm/1": "" is invalid: patch: Invalid value: "map[data:map[password:` + pass + `] metadata:map[]]": illegal base64 data`: `error when patching "/dev/shm/1": "" is invalid: patch: Invalid value: "<hidden>`,
		`Invalid value: {password: ` + pass + `}: no`:                                 "Invalid value: <hidden>",
		`spec: Invalid value: []v1.EnvVar{v1.EnvVar{Value:` + pass + `}}: no`:         "spec: Invalid value: <hidden>",
		`Object 'Kind' is missing in '{"data":{"password":"` + pass + `"}}'`:          "Object 'Kind' is missing in '<hidden>",
		`last applied: "{\"data\":{\"password\":\"` + pass + `\"}}"`:                  `last applied: "<hidden>`,
		"cannot unmarshal !!str `" + pass[:7] + "...` into a map":                     "cannot unmarshal !!str <hidden> into a map",
		`spec.selector: Invalid value: {"a":"` + pass + `"}: field is immutable`:      "spec.selector: Invalid value: <hidden>: field is immutable",
		`spec.ports[0].port: Invalid value: 80800: must be between 1 and 65535`:       "spec.ports[0].port: Invalid value: 80800: must be between 1 and 65535",
		`metadata.name: Invalid value: "Web": a lowercase RFC 1123 label is expected`: `metadata.name: Invalid value: "Web": a lowercase RFC 1123 label is expected`,
	} {
		if got := saidWhole(text); got != want {
			t.Errorf("saidWhole(%q) = %q, want %q", text, got, want)
		}
		if got := said(text); strings.Contains(got, "hunter2") || strings.Contains(got, "80800") {
			t.Errorf("said(%q) = %q", text, got)
		}
	}
}

// What the API server refuses of a manifest it quotes, and Argo CD repeats it to whoever may
// read the application.
func TestAValueOfAManifestThatWasRefusedIsNotSaid(t *testing.T) {
	const db = `one or more objects failed to apply, reason: Database.db.example.com "db" is invalid: `
	pass := made("hunt", "er2x9")
	for text, want := range map[string]string{
		db + `spec.password: Invalid value: "PASS": should be at least 12 chars long`: db + `spec.password: Invalid value: <hidden>: should be at least 12 chars long`,
		db + `spec.mode: Unsupported value: "PASS": supported values: "a", "b"`:       db + `spec.mode: Unsupported value: <hidden>: supported values: "a", "b"`,
		db + `spec.ports[0].port: Invalid value: 80800: must be between 1 and 65535`:  db + `spec.ports[0].port: Invalid value: <hidden>: must be between 1 and 65535`,
		// Several errors of one apply, a value with a quote in it, and one with an error in it.
		db + `[spec.keys[1]: Duplicate value: "a\"PASS", spec.pin: Duplicate value: 2222, spec.key: Required value]`: db + `[spec.keys[1]: Duplicate value: <hidden>, spec.pin: Duplicate value: <hidden>, spec.key: Required value]`,
		db + `spec.a: Invalid value: "PASS\\": no, spec.b: Invalid value: "x spec.c: Invalid value: \"PASS\" y": no`: db + `spec.a: Invalid value: <hidden>: no, spec.b: Invalid value: <hidden>: no`,
		`apply failed: "db is invalid: spec.a: Invalid value: \"a\\\"PASS\\\\\": too short"`:                         `apply failed: "db is invalid: spec.a: Invalid value: <hidden>: too short"`,
		db + `spec.ip: Invalid value: "PASS": spec.ip in body must be of type ipv4: "PASS"`:                          db + `spec.ip: Invalid value: <hidden>: spec.ip in body must be of type ipv4: <hidden>`,
		`Database "admin" is invalid: spec.user: Invalid value: "admin": is taken`:                                   `Database "admin" is invalid: spec.user: Invalid value: <hidden>: is taken`,
		db + `spec.password: Invalid value: "PASS and the mess`:                                                      db + `spec.password: Invalid value: <hidden>`,
		db + `spec.password: Invalid value: PASS is too short`:                                                       db + `spec.password: Invalid value: <hidden>`,
		db + `spec.password: Duplicate value: 2222`:                                                                  db + `spec.password: Duplicate value: <hidden>`,
		db + `spec.a: Invalid value: "` + strings.Repeat("PASS", longestSaid) + `": no`:                              db + `spec.a: Invalid value: <hidden>: no`,
		`.spec.containers[name="a"].env[name="P"].value: expected string, got &value.valueUnstructured{Value:2}`:     `.spec.containers[name="a"].env[name="P"].value: expected string, got &<hidden>`,
		`patch: Invalid value: "map[data:map[password:PASS] metadata:map[]]": illegal base64 data`:                   `patch: Invalid value: <hidden>: illegal base64 data`,
		// A name is no secret, and an annotation is whatever somebody put in it.
		`[metadata.name: Invalid value: "Web": a lowercase label is expected, metadata.labels: Invalid value: "a b": no]`: `[metadata.name: Invalid value: "Web": a lowercase label is expected, metadata.labels: Invalid value: "a b": no]`,
		`metadata.annotations[example.com/login]: Invalid value: "PASS": no`:                                              `metadata.annotations[example.com/login]: Invalid value: <hidden>: no`,
		// These say nothing of what is stored.
		db + `spec: Invalid value: "object": one of a and b is needed`:                               db + `spec: Invalid value: "object": one of a and b is needed`,
		db + `spec.a: Invalid value: "string": spec.a in body must be of type integer: "string"`:     db + `spec.a: Invalid value: "string": spec.a in body must be of type integer: "string"`,
		db + `spec.a: Invalid value: "": may not be empty, spec.b: Invalid value: true: may not yet`: db + `spec.a: Invalid value: "": may not be empty, spec.b: Invalid value: true: may not yet`,
	} {
		text = strings.ReplaceAll(text, "PASS", pass)
		if got := said(text); got != want {
			t.Errorf("said(%q) =\n%s\nwant\n%s", text, got, want)
		}
	}
}

// An agent reads an application with no grant, and is told how many of its messages lack a value
// and which call has it. A person needs no grant for that call, and reads the message as it is.
func TestAnAgentIsNotGivenAValueOfAManifestThatWasRefused(t *testing.T) {
	pass := made("hunt", "er2x9")
	refused := `Database.db.example.com "db" is invalid: spec.password: Invalid value: "` + pass + `": should be at least 12 chars long`
	message := quoted(t, refused)
	page := strings.NewReplacer(`"resources":[`, `"conditions":[{"type":"SyncError","message":`+message+`}],
		"operationState":{"phase":"Failed","message":`+message+`},"resources":[`,
		`"name":"web","status":"OutOfSync","health":{"status":"Healthy"}`,
		`"name":"web","status":"OutOfSync","health":{"status":"Degraded","message":`+message+`}`).Replace(drifted)
	srv := argo(t, map[string]string{"/v1/applications/shop": page, "/v1/applications/shop?refresh=normal": page})
	for id, messages := range map[string]string{"argocd.app.show": "3 messages ", "argocd.resource.list": "1 message ", "argocd.app.refresh": "1 message "} {
		for _, surface := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
			agent := surface == plugin.SurfaceMCP
			v, verr := ask(t, id, plugin.Inputs{Caller: srv.inputs(map[string]any{"app": "shop"})}, surface)
			text := told(t, v, verr)
			if strings.Contains(text, pass) == agent || strings.Contains(text, "Invalid value: "+hidden+": should be") != agent {
				t.Errorf("%s on %s: %s", id, surface, text)
			}
			var warnings []view.Error
			switch v := v.(type) {
			case view.Sections:
				warnings = v.Warnings
			case view.Table:
				warnings = v.Warnings
			case view.KeyValue:
				warnings = v.Warnings
			}
			if !agent {
				if len(warnings) != 0 {
					t.Errorf("%s on %s: %+v", id, surface, warnings)
				}
				continue
			}
			if len(warnings) != 1 || warnings[0].Code != "argocd.message.partial" || !strings.HasPrefix(warnings[0].Message, messages) ||
				!strings.Contains(warnings[0].Hint, "argocd_app_diff") {
				t.Errorf("%s: an agent is told %+v", id, warnings)
			}
		}
	}
}

// The values go before the object is looked for: one may begin it.
func TestAValueThatHoldsAnObjectGoesWhole(t *testing.T) {
	value := made("hunt", `er2{"a":1}`)
	if got := said("it was "+value+" then", heldAs(value)...); got != "it was <hidden> then" {
		t.Errorf("said = %q", got)
	}
}
