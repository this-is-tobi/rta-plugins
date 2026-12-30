package main

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// states is a resource in its two states, given as what Argo CD answers for it.
func managedAs(t *testing.T, kind, name string, live, desired any) map[string]any {
	t.Helper()
	return map[string]any{"kind": kind, "namespace": "shop", "name": name, "normalizedLiveState": quoted(t, live),
		"predictedLiveState": quoted(t, desired), "targetState": quoted(t, desired)}
}

func diffOf(t *testing.T, inputs map[string]any, managed ...map[string]any) (view.Text, *fakeArgo) {
	t.Helper()
	answers := driftedAnswers()
	body := quoted(t, map[string]any{"items": managed})
	for _, q := range []string{"", "?kind=Deployment", "?kind=Deployment&name=web", "?name=web"} {
		answers["/v1/applications/shop/managed-resources"+q] = body
	}
	srv := argo(t, answers)
	in := map[string]any{"app": "shop"}
	for k, v := range inputs {
		in[k] = v
	}
	v, verr := srv.run(t, "argocd.app.diff", in)
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	return v.(view.Text), srv
}

// The states are as Argo CD v3.6 answers them, down to what the cluster keeps for
// itself; the file in a ConfigMap changes by the line.
func TestADiffIsWhatASyncChanges(t *testing.T) {
	config := func(color, file string) map[string]any {
		return map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "data": map[string]any{"color": color, "app.conf": file, "new": "yes"},
			"metadata": map[string]any{"name": "web", "resourceVersion": "1435", "uid": "27b12780", "generation": 4,
				"managedFields": []any{map[string]any{"manager": "argocd-controller"}},
				"annotations":   map[string]any{"kubectl.kubernetes.io/last-applied-configuration": `{"data":{}}`}}}
	}
	got, _ := diffOf(t, nil, managedAs(t, "ConfigMap", "web", config("blue", "one = 1\ntwo = 2\n"), config("green", "one = 1\ntwo = 3\n")),
		managedAs(t, "ConfigMap", "same", config("a", "b"), config("a", "b")),
		managedAs(t, "ConfigMap", "added", nil, map[string]any{"kind": "ConfigMap"}))
	want := `--- live/shop/ConfigMap/web
+++ desired/shop/ConfigMap/web
@@ -2,8 +2,8 @@
 data:
   app.conf: |
     one = 1
-    two = 2
-  color: blue
+    two = 3
+  color: green
   new: "yes"
 kind: ConfigMap
 metadata:
--- /dev/null
+++ desired/shop/ConfigMap/added
@@ -0,0 +1,1 @@
+kind: ConfigMap`
	if got.Body != want || got.Syntax != "diff" {
		t.Errorf("diff =\n%s\nwant\n%s", got.Body, want)
	}
	if len(got.Warnings) > 0 {
		t.Errorf("warnings = %v", got.Warnings)
	}
}

// Argo CD masks a Secret before it answers. This server does not, and the diff
// says which value a sync changes all the same.
func TestASecretIsMaskedWhateverTheServerDid(t *testing.T) {
	secret := func(password, other string) map[string]any {
		return map[string]any{"kind": "Secret", "data": map[string]any{"password": password, "user": "someone"},
			"stringData": map[string]any{"other": other}, "metadata": map[string]any{"name": "auth", "annotations": map[string]any{
				"kubectl.kubernetes.io/last-applied-configuration": password}}}
	}
	got, _ := diffOf(t, nil, managedAs(t, "Secret", "auth", secret(inSecret, inSecret), secret(inSecretToBe, inSecret)),
		managedAs(t, "Secret", "bare", map[string]any{"kind": "Secret", "data": inSecret}, map[string]any{"kind": "Secret", "data": inSecretToBe}))
	for _, value := range []string{inSecret, inSecretToBe, "someone", "last-applied"} {
		if strings.Contains(got.Body, value) {
			t.Errorf("the diff shows %q:\n%s", value, got.Body)
		}
	}
	for _, line := range []string{"-  password: <hidden>\n+  password: <hidden>, another one\n   user: <hidden>\n",
		"-data: <hidden>\n+data: <hidden>, another one\n"} {
		if !strings.Contains(got.Body, line) {
			t.Errorf("no %q in\n%s", line, got.Body)
		}
	}
	if strings.Contains(got.Body, "other: <hidden>, another one") {
		t.Errorf("a value that stays is said to change:\n%s", got.Body)
	}
}

// An application that deploys applications: what one is rendered with is no more
// to be shown for being in a manifest, in a list that grew or shrank too.
func TestTheParametersOfADeployedApplicationAreMasked(t *testing.T) {
	source := func(value, path string) map[string]any {
		return map[string]any{"repoURL": "https://someone:" + inAddress + "@git.example.com/a.git", "path": path,
			"helm": map[string]any{"releaseName": "kept", "parameters": []any{map[string]any{"name": "p", "value": value}}}}
	}
	app := func(sources ...any) map[string]any {
		return map[string]any{"kind": "Application", "spec": map[string]any{"sources": sources}}
	}
	for name, c := range map[string][2]map[string]any{
		"changed": {app(source(inParameter, "a")), app(source(inValues, "b"))},
		"grown":   {app(source(inParameter, "a")), app(source(inParameter, "a"), source(inValues, "b"))},
		"shrunk":  {app(source(inParameter, "a"), source(inValues, "b")), app(source(inParameter, "a"))},
		"added":   {nil, app(source(inParameter, "a"))},
		"retyped": {app(source(inParameter, "a")), {"kind": "Application", "spec": "none"}},
	} {
		m := managedAs(t, "Application", "child", c[0], c[1])
		m["group"] = "argoproj.io"
		got, _ := diffOf(t, nil, m)
		wantNoSecret(t, name, got.Body)
		if !strings.Contains(got.Body, "releaseName: kept") && name != "changed" || !strings.Contains(got.Body, "path:") {
			t.Errorf("%s: more is gone than what is to be hidden:\n%s", name, got.Body)
		}
	}
}

// shownOf is what a diff shows of one resource, from both states of it.
func shownOf(t *testing.T, group, kind string, live, desired any) string {
	t.Helper()
	m := managedAs(t, kind, "child", live, desired)
	m["group"] = group
	got, _ := diffOf(t, nil, m)
	if got.Body == "" && len(got.Warnings) == 0 {
		t.Errorf("nothing is said to change of %s", kind)
	}
	return got.Body
}

func wantHidden(t *testing.T, group, kind string, live, desired any, secret string) {
	t.Helper()
	if text := shownOf(t, group, kind, live, desired); repeats(text, secret) {
		t.Errorf("the diff shows %q:\n%s", secret, text)
	}
}

// filled is a value of this shape: a word under each key that is known, and
// beside them a key that is not, and under each known key an object where a word
// is meant.
func filled(sh shape, word, secret string, deep int) fields {
	out := fields{"somethingNew": fields{"name": secret, "list": list{secret, fields{"path": secret}}}}
	for key, below := range sh {
		switch {
		case below == nil && key != anyKey:
			out[key] = word
			out[key+"New"] = secret
		case below != nil && deep > 0:
			out[key] = list{filled(below, word, secret, deep-1)}
		}
	}
	return out
}

// The list is of what may be shown: whatever is not in it is hidden, at any depth
// and in each kind.
func TestWhatIsNotKnownOfArgoCDsOwnKindsIsHidden(t *testing.T) {
	pass := made("hunt", "er2x9")
	for kind, sh := range shapes {
		live, desired := filled(sh, "old", pass, 10), filled(sh, "new", pass+"!", 10)
		conceal(managedRep{Group: "argoproj.io", Kind: kind}, live, desired)
		text := strings.Join(append(document(live), document(desired)...), "\n")
		if strings.Contains(text, pass) {
			t.Errorf("%s: a key nobody listed is shown", kind)
		}
		if !strings.Contains(text, "\n    namespace: new\n") || !strings.Contains(text, hidden+", another one") {
			t.Errorf("%s: more is gone than what is to be hidden", kind)
		}
	}
	wantHidden(t, "argoproj.io", "SomethingNew", nil, fields{"kind": "SomethingNew", "spec": fields{"name": pass}}, pass)
}

func TestADiffHidesWhatAnApplicationIsMadeOf(t *testing.T) {
	pass := made("hunt", "er2x9")
	value := list{fields{"name": "p", "value": pass}}
	source := func(s fields) fields { return fields{"source": s} }
	generator := func(g fields) fields { return fields{"generators": list{g}} }
	for name, c := range map[string]struct {
		kind string
		spec fields
	}{
		"a jsonnet variable":             {"Application", source(fields{"directory": fields{"jsonnet": fields{"extVars": value}}})},
		"a jsonnet argument":             {"Application", source(fields{"directory": fields{"jsonnet": fields{"tlas": value}}})},
		"the address of a values file":   {"Application", source(fields{"helm": fields{"valueFiles": list{"https://u:" + pass + "@files.example.com/v.yaml"}}})},
		"the address of a component":     {"Application", source(fields{"kustomize": fields{"components": list{"https://u:" + pass + "@git.example.com/c.git?ref=1"}}})},
		"an annotation for all":          {"Application", source(fields{"kustomize": fields{"commonAnnotations": fields{"path": pass}}})},
		"a value under a harmless name":  {"Application", source(fields{"helm": fields{"valuesObject": fields{"path": pass}}})},
		"an object where a word belongs": {"Application", source(fields{"path": fields{"name": pass}, "chart": list{fields{"name": pass}}})},
		"info":                           {"Application", fields{"info": list{fields{"name": "admin", "value": "https://u:" + pass + "@admin.example.com"}}}},
		"what a source hydrates":         {"Application", fields{"sourceHydrator": fields{"drySource": fields{"helm": fields{"parameters": value}}}}},
		"a source of a project":          {"AppProject", fields{"sourceRepos": list{"https://u:" + pass + "@git.example.com/*"}}},
		"an address in a description":    {"AppProject", fields{"description": "see https://u:" + pass + "@wiki.example.com/x for more"}},
		"a list, as YAML":                {"ApplicationSet", generator(fields{"list": fields{"elementsYaml": "- password: " + pass + "\n"}})},
		"the elements of a list":         {"ApplicationSet", generator(fields{"list": fields{"elements": list{fields{"path": pass}}}})},
		"the values of clusters":         {"ApplicationSet", generator(fields{"clusters": fields{"values": fields{"name": pass}}})},
		"the values of git, in a matrix": {"ApplicationSet", generator(fields{"matrix": fields{"generators": list{fields{"git": fields{"values": fields{"path": pass}}}}}})},
		"a plugin's input":               {"ApplicationSet", generator(fields{"plugin": fields{"input": fields{"parameters": fields{"name": pass}}}})},
		"a plugin's values":              {"ApplicationSet", generator(fields{"plugin": fields{"values": fields{"name": pass}}})},
		"a patch of the template":        {"ApplicationSet", fields{"templatePatch": "spec:\n  source: {helm: {parameters: [{name: p, value: " + pass + "}]}}\n"}},
		"a template's source":            {"ApplicationSet", fields{"template": fields{"spec": source(fields{"helm": fields{"values": "p: " + pass}})}}},
		"a copy in the template": {"ApplicationSet", fields{"template": fields{"metadata": fields{"annotations": fields{
			"kubectl.kubernetes.io/last-applied-configuration": `{"spec":{"source":{"helm":{"values":"p: ` + pass + `"}}}}`}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			wantHidden(t, "argoproj.io", c.kind, nil, fields{"kind": c.kind, "spec": c.spec}, pass)
		})
	}
	t.Run("the operation of a live one", func(t *testing.T) {
		live := func(namespace string) fields {
			return fields{"kind": "Application", "spec": fields{"destination": fields{"namespace": namespace}},
				"operation": fields{"sync": fields{"manifests": list{`{"kind":"Secret","stringData":{"p":"` + pass + `"}}`}}},
				"status":    fields{"conditions": list{fields{"message": "the password " + pass}}}}
		}
		wantHidden(t, "argoproj.io", "Application", live("a"), live("b"), pass)
	})
}

// Two states of another shape have nothing beside each other to be compared with,
// and entries that changed places have somebody else's.
func TestAShapeThatChangedIsHiddenOnBothSides(t *testing.T) {
	a, b := made("hunt", "er2x9"), made("swor", "dfish7")
	src := func(value string) fields {
		return fields{"path": "same", "helm": fields{"values": "p: " + value, "valuesObject": fields{"items": list{fields{"kind": "Secret", "data": fields{"p": value}}}}}}
	}
	app := func(sources any) fields { return fields{"kind": "Application", "spec": fields{"sources": sources}} }
	secret := func(data any) fields { return fields{"kind": "Secret", "data": data} }
	for name, c := range map[string]struct {
		group, kind   string
		live, desired any
	}{
		"a list, then one":        {"argoproj.io", "Application", app(list{src(a)}), app(src(b))},
		"one, then a list":        {"argoproj.io", "Application", app(src(a)), app(list{src(b)})},
		"a list, then a word":     {"argoproj.io", "Application", app(list{src(a), src(b)}), app("x")},
		"a list, then nothing":    {"argoproj.io", "Application", app(list{src(a), src(b)}), app(nil)},
		"two that changed places": {"argoproj.io", "Application", app(list{src(a), src(b)}), app(list{src(b), src(a)})},
		"data, then none":         {"", "Secret", secret(fields{"p": a, "q": b}), secret(nil)},
		"no data, then some":      {"", "Secret", secret(nil), secret(fields{"p": a, "q": b})},
		"data, then a list":       {"", "Secret", secret(fields{"p": a}), secret(list{a, b})},
	} {
		t.Run(name, func(t *testing.T) {
			text := shownOf(t, c.group, c.kind, c.live, c.desired)
			for _, value := range []string{a, b} {
				if repeats(text, value) {
					t.Errorf("the diff shows %q:\n%s", value, text)
				}
			}
		})
	}
}

// A tool keeps what it applied in an annotation of its own, a Secret's values and
// all, and masks it nowhere.
func TestTheCopyOfAManifestInAnAnnotationIsHidden(t *testing.T) {
	pass := made("aHVudGVy", "Mng5")
	copied := `{"kind":"Secret","data":{"p":"` + pass + `"}}`
	for note, value := range map[string]string{"kapp.k14s.io/original": copied, "objectset.rio.cattle.io/applied": "H4sIAAAA" + pass,
		"example.com/quoted": quoted(t, copied), "example.com/yaml": "kind: Secret\ndata:\n  p: " + pass, "example.com/encoded": "eyJr" + pass,
		"example.com/list": "[" + copied + "]"} {
		in := func(label string) fields {
			return fields{"metadata": fields{"name": "a", "labels": fields{"l": label}, "annotations": fields{note: value, "example.com/kept": "a word"}}}
		}
		for _, kind := range []string{"Secret", "ConfigMap"} {
			wantHidden(t, "", kind, in("a"), in("b"), pass)
		}
		pod := func(label string) fields { return fields{"spec": fields{"template": in(label)}} }
		text := shownOf(t, "apps", "Deployment", pod("a"), pod("b"))
		if repeats(text, pass) || !strings.Contains(text, "example.com/kept: a word") {
			t.Errorf("a pod's annotation %s:\n%s", note, text)
		}
	}
	// A Secret's say what they like of it.
	wantHidden(t, "", "Secret", nil, fields{"kind": "Secret", "metadata": fields{"annotations": fields{"example.com/was": pass}}}, pass)
}

func TestASecretInsideAnotherKindIsMasked(t *testing.T) {
	pass := made("aHVudGVy", "Mng5")
	inside := fields{"kind": "Secret", "metadata": fields{"name": "kept", "annotations": fields{"was": pass}}, "data": fields{"p": pass},
		"stringData": fields{"p": pass}}
	text := shownOf(t, "template.openshift.io", "Template", nil, fields{"kind": "Template", "objects": list{inside}})
	if repeats(text, pass) || !strings.Contains(text, "name: kept") {
		t.Errorf("diff =\n%s", text)
	}
}

// There is nothing to see of a credential that is another one, and a sync changes
// it all the same.
func TestAManifestInsideAnotherIsHiddenAsItWouldBe(t *testing.T) {
	pass := made("hunt", "er2x9")
	app := fields{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application", "spec": fields{"source": fields{
		"repoURL": "https://u:" + pass + "@git.example.com/a", "helm": fields{"parameters": list{fields{"name": "p", "value": pass}}}}}}
	yaml := "apiVersion: v1\nkind: Secret\nstringData:\n  p: " + pass + "\n"
	inJSON := quoted(t, fields{"kind": "Secret", "data": fields{"p": pass}})
	for name, c := range map[string]struct {
		group, kind   string
		live, desired any
	}{
		"an application in a Sensor": {"argoproj.io", "Sensor", nil, fields{"kind": "Sensor", "spec": fields{"triggers": list{fields{
			"template": fields{"k8s": fields{"source": fields{"resource": app}}}}}}}},
		"an application in a ManifestWork": {"work.open-cluster-management.io", "ManifestWork", nil, fields{"kind": "ManifestWork",
			"spec": fields{"workload": fields{"manifests": list{app}}}}},
		"an unknown kind of Argo CD's in a List": {"", "List", nil, fields{"kind": "List", "items": list{
			fields{"apiVersion": "argoproj.io/v1", "kind": "SomethingNew", "spec": fields{"name": pass}}}}},
		"an application that says no version": {"", "List", nil, fields{"kind": "List", "items": list{
			fields{"kind": "Application", "spec": app["spec"]}}}},
		"a Secret that becomes something else": {"", "List", fields{"kind": "List", "items": list{fields{"kind": "Secret", "data": fields{"p": pass}}}},
			fields{"kind": "List", "items": list{fields{"kind": "ConfigMap", "data": fields{"p": "x"}}}}},
		"a Secret where an application was": {"", "List", fields{"kind": "List", "items": list{app}}, fields{"kind": "List", "items": list{
			fields{"kind": "Secret", "data": fields{"p": pass}}}}},
		"a Secret as YAML in a Workflow": {"argoproj.io", "Workflow", nil, fields{"kind": "Workflow", "spec": fields{"templates": list{
			fields{"resource": fields{"action": "create", "manifest": yaml}}}}}},
		"a Secret as YAML in a ConfigMap":  {"", "ConfigMap", nil, fields{"kind": "ConfigMap", "data": fields{"s.yaml": "# all of it\n---\n" + yaml}}},
		"a Secret as JSON in a ConfigMap":  {"", "ConfigMap", nil, fields{"kind": "ConfigMap", "data": fields{"s.json": inJSON}}},
		"a Secret as JSON, quoted twice":   {"", "ConfigMap", nil, fields{"kind": "ConfigMap", "data": fields{"s.json": quoted(t, inJSON)}}},
		"a Secret as YAML, with a tag":     {"", "ConfigMap", nil, fields{"kind": "ConfigMap", "data": fields{"s.yaml": strings.Replace(yaml, "Secret", "!!str Secret", 1)}}},
		"a Secret as YAML, with an anchor": {"", "ConfigMap", nil, fields{"kind": "ConfigMap", "data": fields{"s.yaml": strings.Replace(yaml, "Secret", "&k !<tag:yaml.org,2002:str> 'Secret'", 1)}}},
		"a Secret as YAML, in a block":     {"", "ConfigMap", nil, fields{"kind": "ConfigMap", "data": fields{"s.yaml": strings.Replace(yaml, "Secret", "!!str >-\n  Secret", 1)}}},
		"a SecretList": {"example.com", "Bundle", nil, fields{"kind": "Bundle", "spec": fields{"objects": fields{"kind": "SecretList",
			"items": list{fields{"data": fields{"p": pass}}}}}}},
		"a Secret's misspelled key":  {"", "Secret", nil, fields{"kind": "Secret", "stringdata": fields{"p": pass}}},
		"a Secret's label misplaced": {"", "Secret", nil, fields{"kind": "Secret", "metadata": fields{"p": pass}}},
		"a copy, where annotations become a list": {"example.com", "Thing", fields{"kind": "Thing", "spec": fields{"annotations": fields{
			"c": inJSON}}}, fields{"kind": "Thing", "spec": fields{"annotations": list{"a"}}}},
		"a copy that is all the annotations are": {"example.com", "Thing", nil, fields{"kind": "Thing", "spec": fields{"annotations": inJSON}}},
	} {
		t.Run(name, func(t *testing.T) { wantHidden(t, c.group, c.kind, c.live, c.desired, pass) })
	}
}

func TestWhatOnlyNamesASecretIsShown(t *testing.T) {
	for _, shown := range []fields{
		{"valuesFrom": list{fields{"kind": "Secret", "name": "shop-values", "valuesKey": "prod.yaml"}}},
		{"secretStoreRef": fields{"kind": "SecretStore", "name": "shop-values", "key": "prod.yaml"}},
		{"script": "echo kind: SecretStore shop-values prod.yaml\n"},
		{"script": "echo kind: !!str SecretStore shop-values prod.yaml\n"},
		// The values of another tool's kind are what the grant is asked for, and no list of the kinds
		// that hold one would be whole.
		{"template": fields{"kind": "ClusterSecret", "data": fields{"shop-values": "prod.yaml"}}},
	} {
		text := shownOf(t, "example.com", "Thing", nil, fields{"kind": "Thing", "spec": shown})
		if !strings.Contains(text, "shop-values") || !strings.Contains(text, "prod.yaml") {
			t.Errorf("a reference is hidden:\n%s", text)
		}
	}
}

func TestAManifestLongerThanKubernetesTakesIsNamedAndNotCompared(t *testing.T) {
	got, _ := diffOf(t, nil, managedAs(t, "ConfigMap", "huge", nil, fields{"kind": "ConfigMap", "data": fields{"a": strings.Repeat("a", longestManifest)}}))
	if got.Body != "" || len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0].Message, "ConfigMap/huge") {
		t.Errorf("%d bytes and %v", len(got.Body), got.Warnings)
	}
}

func TestACredentialThatChangesIsSaidToChange(t *testing.T) {
	app := func(pass string) fields {
		return fields{"kind": "Application", "spec": fields{"source": fields{"repoURL": "https://u:" + pass + "@git.example.com/a.git"}}}
	}
	text := shownOf(t, "argoproj.io", "Application", app(inAddress), app(inSignature))
	if want := "+    repoURL: https://git.example.com/a.git <hidden>, another one"; !strings.Contains(text, want) {
		t.Errorf("no %q in\n%s", want, text)
	}
	wantNoSecret(t, "the diff", text)
}

// argoproj.io has the kinds of other projects as well, which are what somebody
// runs.
func TestARolloutIsShownAsADeploymentIs(t *testing.T) {
	rollout := func(image string) fields {
		return fields{"kind": "Rollout", "spec": fields{"template": fields{"image": image}}}
	}
	if text := shownOf(t, "argoproj.io", "Rollout", rollout("web:1"), rollout("web:2")); !strings.Contains(text, "+    image: web:2") {
		t.Errorf("diff =\n%s", text)
	}
}

func TestWhatGitNoLongerHasIsNamedAndNotDrawn(t *testing.T) {
	hook := managedAs(t, "Job", "hook", map[string]any{"kind": "Job"}, nil)
	hook["hook"] = true
	got, _ := diffOf(t, nil, managedAs(t, "ConfigMap", "leftover", map[string]any{"kind": "ConfigMap"}, nil), hook)
	if got.Body != "" || len(got.Warnings) != 1 || !got.Warnings[0].Advisory ||
		!strings.HasSuffix(got.Warnings[0].Message, "left in the cluster: shop/ConfigMap/leftover") {
		t.Errorf("diff = %+v", got)
	}
}

// Argo CD answers a kind in another case with an empty list, which would read as
// nothing to change.
func TestADiffIsNarrowedInArgoCDsOwnSpelling(t *testing.T) {
	_, srv := diffOf(t, map[string]any{"kind": "deployment", "name": "web"})
	if !slices.Contains(srv.asked, "/v1/applications/shop/managed-resources?kind=Deployment&name=web") {
		t.Errorf("it asked for %q", srv.asked)
	}
	for _, c := range []struct {
		in    map[string]any
		input string
	}{
		{map[string]any{"app": "shop", "kind": "Pod"}, "kind"},
		{map[string]any{"app": "shop", "name": "nobody"}, "name"},
		{map[string]any{"app": "shop", "kind": "Deployment", "name": "added"}, "name"},
	} {
		_, verr := argo(t, driftedAnswers()).run(t, "argocd.app.diff", c.in)
		wantCode(t, verr, "argocd.resource.notfound")
		if verr != nil && verr.Input != c.input {
			t.Errorf("%v marks %q", c.in, verr.Input)
		}
	}
}

func TestAnUncomparedApplicationHasNoDiff(t *testing.T) {
	answers := driftedAnswers()
	answers["/v1/applications/shop"] = strings.Replace(drifted, `"sync":{"status":"OutOfSync"`,
		`"conditions":[{"type":"ComparisonError","message":"web: app path does not exist"}],"sync":{"status":"Unknown"`, 1)
	answers["/v1/applications/shop/managed-resources"] = `{}`
	_, verr := argo(t, answers).run(t, "argocd.app.diff", map[string]any{"app": "shop"})
	wantCode(t, verr, "argocd.app.uncompared")
}

func TestALongDiffIsCutAtALineAndSaysSo(t *testing.T) {
	long := map[string]any{"kind": "ConfigMap", "data": map[string]any{"file": strings.Repeat("a line of it\n", maxDiffBytes/8)}}
	got, _ := diffOf(t, nil, managedAs(t, "ConfigMap", "web", nil, long))
	if len(got.Body) > maxDiffBytes || !strings.HasSuffix(got.Body, "\n+    a line of it") {
		t.Errorf("%d bytes, ending in %q", len(got.Body), got.Body[len(got.Body)-20:])
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "argocd.diff.partial" {
		t.Errorf("warnings = %v", got.Warnings)
	}
}

// A manifest is somebody else's text: what a terminal would act on is written out,
// and what YAML would read as another type is quoted.
func TestADocumentIsReadAsItIsMeant(t *testing.T) {
	var manifest map[string]any
	dec := json.NewDecoder(strings.NewReader(`{"a":"true","b":true,"c":null,"d":"8080","e":8080,"f":"x: y","g":"","h":[],"i":{},
		"j":[["k"],{"l":1,"m":"two\nlines"}],"n":"\u001b[2Jgone","o":"red\nline\u001b[2J","p":"plain text","q":1234567890123456789,"r s: t":"-"}`))
	dec.UseNumber()
	if err := dec.Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	want := []string{`a: "true"`, `b: true`, `c: null`, `d: "8080"`, `e: 8080`, `f: "x: y"`, `g: ""`, `h: []`, `i: {}`, `j:`, `  - - k`, `  - l: 1`,
		`    m: |-`, `      two`, `      lines`, `"n": "\x1b[2Jgone"`, `o: "red\nline\x1b[2J"`, `p: plain text`, `q: 1234567890123456789`, `"r s: t": "-"`}
	if got := document(manifest); !slices.Equal(got, want) {
		t.Errorf("document =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestWhatIsFarInsideAManifestIsOnOneLine(t *testing.T) {
	const deep = 5000
	var value any = "<x>"
	for range deep {
		value = fields{"a": value}
	}
	got := document(value.(fields))
	if last := got[len(got)-1]; len(got) != deepestLine || !strings.HasSuffix(last, `"a":"<x>"`+strings.Repeat("}", deep-deepestLine)) {
		t.Errorf("%d lines, the last of %d bytes", len(got), len(last))
	}
}

// patched is what a diff makes of a text, read as patch reads one: a line that is
// not where the hunk says fails it.
func patched(t *testing.T, live []string, diff string) []string {
	t.Helper()
	var out []string
	at := 0
	for i, line := range strings.Split(strings.TrimSuffix(diff, "\n"), "\n") {
		if i < 2 {
			continue
		}
		if strings.HasPrefix(line, "@@ -") {
			start, count, _ := strings.Cut(strings.Fields(line)[1][1:], ",")
			from, err := strconv.Atoi(start)
			if err != nil {
				t.Fatal(err)
			}
			if count != "0" {
				from--
			}
			out = append(out, live[at:from]...)
			at = from
			continue
		}
		if line[0] != '+' {
			if live[at] != line[1:] {
				t.Fatalf("line %d is %q and the diff says %q", at+1, live[at], line[1:])
			}
			at++
		}
		if line[0] != '-' {
			out = append(out, line[1:])
		}
	}
	return append(out, live[at:]...)
}

func TestADiffTurnsTheOneTextIntoTheOther(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	text := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = string(rune('a' + r.IntN(4)))
		}
		return out
	}
	for range 500 {
		live, desired := text(1+r.IntN(30)), text(1+r.IntN(30))
		diff := (&differ{cells: maxDiffCells}).unified("x", live, desired)
		if slices.Equal(live, desired) {
			if diff != "" {
				t.Fatalf("two alike differ:\n%s", diff)
			}
			continue
		}
		if got := patched(t, live, diff); !slices.Equal(got, desired) {
			t.Fatalf("%q patched to %q, want %q, by\n%s", live, got, desired, diff)
		}
	}
	d := differ{cells: 9}
	for _, want := range []string{" same", "-same"} {
		if got := d.unified("x", []string{"a", "same", "b"}, []string{"c", "same", "d"}); !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("no line %q with %d left to compare:\n%s", want, d.cells, got)
		}
	}
	// Past what the comparison holds, the whole of it goes and the whole comes.
	live, desired := text(3000), text(3000)
	if got := patched(t, live, (&differ{cells: maxDiffCells}).unified("x", live, desired)); !slices.Equal(got, desired) {
		t.Error("two long texts are not patched into one another")
	}
}
