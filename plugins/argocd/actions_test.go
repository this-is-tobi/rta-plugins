package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestADryRunChangesNothing(t *testing.T) {
	srv := argo(t, driftedAnswers())
	for _, id := range []string{"argocd.app.sync", "argocd.app.refresh", "argocd.app.diff"} {
		if v, verr := srv.dryRun(t, id, map[string]any{"app": "shop"}); verr != nil {
			t.Errorf("%s --dry-run: %s", id, told(t, v, verr))
		}
	}
	if got := srv.changes(); len(got) > 0 {
		t.Errorf("a dry run asked for %q", got)
	}
	if len(srv.asked) == 0 {
		t.Error("nothing was read")
	}
}

func TestThePreviewNamesWhatASyncTouches(t *testing.T) {
	srv := argo(t, driftedAnswers())
	v, verr := srv.dryRun(t, "argocd.app.sync", map[string]any{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	rows := section(t, v, "resources")
	got := map[string]string{}
	names, would := column(t, rows, "Name"), column(t, rows, "Would be")
	for i, kind := range column(t, rows, "Kind") {
		got[kind+"/"+names[i]] = would[i]
	}
	want := map[string]string{
		"ConfigMap/before":   "run: a hook",
		"ConfigMap/leftover": "left: git no longer has it",
		"Deployment/web":     "changed",
		"ConfigMap/added":    "created",
		// In sync, and still replaced by every sync there is.
		"Job/migrate": "replaced: it states Force=true",
	}
	if !maps.Equal(got, want) {
		t.Errorf("resources = %v\nwant %v", got, want)
	}
	facts := pairs(t, section(t, v, "summary"))
	if !strings.HasPrefix(facts["revision"], "5262a6d1, compared ") || facts["changes"] != "2 resources" ||
		facts["applied again"] != "1 resource in sync already" || facts["left"] != "1 resource git no longer has; nothing is removed" ||
		facts["replaces"] != "every resource: the application states Replace=true" {
		t.Errorf("summary = %v", facts)
	}
}

// The request is the whole of what is asked: the name, and that nothing is pruned.
// An option in it would take the place of the application's own.
func previewOf(t *testing.T, spec fields) string {
	t.Helper()
	app := saying("", nil)
	for key, value := range spec {
		app["spec"].(fields)[key] = value
	}
	srv := argo(t, answersOf(t, app))
	v, verr := srv.dryRun(t, "argocd.app.sync", fields{"app": "shop"})
	return told(t, v, verr)
}

// The namespace is no resource of the application, and it is made and labelled all
// the same.
func TestThePreviewNamesTheNamespaceASyncMakes(t *testing.T) {
	to := fields{"namespace": "fresh", "server": "https://kubernetes.default.svc"}
	meta := fields{"labels": fields{"pod-security.kubernetes.io/enforce": "privileged"}, "annotations": fields{"note": "a private word"}}
	made := previewOf(t, fields{"destination": to, "syncPolicy": fields{"syncOptions": list{"CreateNamespace=true"}, "managedNamespaceMetadata": meta}})
	const want = `"fresh, where it is missing; labelled pod-security.kubernetes.io/enforce=privileged in any case; given 1 annotation"`
	if !strings.Contains(made, want) || strings.Contains(made, "a private word") {
		t.Errorf("the preview does not say %s: %s", want, made)
	}
	if left := previewOf(t, fields{"destination": to, "syncPolicy": fields{"managedNamespaceMetadata": meta}}); strings.Contains(left, "creates namespace") {
		t.Errorf("a namespace nobody asked for is said to be made: %s", left)
	}
}

func TestThePreviewNamesTheBranchAHydratedApplicationIsDeployedFrom(t *testing.T) {
	text := previewOf(t, fields{"sourceHydrator": fields{"drySource": fields{"repoURL": "https://u:p@git.example.com/dry", "path": "charts"},
		"syncSource": fields{"path": "rendered", "targetBranch": "env/prod"}}})
	if !strings.Contains(text, "https://git.example.com/dry · rendered · at env/prod") {
		t.Errorf("the source is not named: %s", text)
	}
}

func TestASyncAsksForNothingButTheApplication(t *testing.T) {
	srv := argo(t, driftedAnswers())
	v, verr := srv.run(t, "argocd.app.sync", map[string]any{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := srv.changes(); !slices.Equal(got, []string{"POST /v1/applications/shop/sync"}) {
		t.Errorf("it asked for %q", got)
	}
	if !slices.Equal(srv.bodies, []string{`{"name":"shop","prune":false}`}) {
		t.Errorf("it sent %q", srv.bodies)
	}
	facts := pairs(t, v)
	if facts["revision"] != "86904532" || facts["changes"] != "2 resources" ||
		facts["left"] != "shop/ConfigMap/leftover: git no longer has it, and nothing is removed" ||
		!strings.HasPrefix(facts["follow"], "rta argocd app show shop --url "+srv.URL) {
		t.Errorf("receipt = %v", facts)
	}
}

func TestAnApplicationElsewhereIsAskedForInItsNamespace(t *testing.T) {
	answers := map[string]string{}
	for key, answer := range driftedAnswers() {
		if strings.HasPrefix(key, "/v1/applications/") {
			key += "?appNamespace=team-a"
		}
		answers[key] = strings.Replace(answer, `"namespace":"argocd"`, `"namespace":"team-a"`, 1)
	}
	answers["/v1/account/can-i/applications/sync/default/team-a/shop"] = `{"value":"yes"}`
	srv := argo(t, answers)
	if v, verr := srv.dryRun(t, "argocd.app.sync", map[string]any{"app": "team-a/shop"}); verr != nil {
		t.Errorf("preview: %s", told(t, v, verr))
	}
	if !slices.Contains(srv.asked, "/v1/account/can-i/applications/sync/default/team-a/shop") {
		t.Errorf("whether the token may sync was asked of another application: %q", srv.asked)
	}
	if _, verr := srv.run(t, "argocd.app.sync", map[string]any{"app": "team-a/shop"}); verr != nil {
		t.Error(told(t, nil, verr))
	}
	if !slices.Equal(srv.bodies, []string{`{"name":"shop","appNamespace":"team-a","prune":false}`}) {
		t.Errorf("it sent %q", srv.bodies)
	}
}

// Each of these is refused the same with --dry-run, which is what tells it before
// anybody is asked for a grant, and none is asked of Argo CD, which would answer
// most of them as if the sync had begun.
func TestASyncIsRefusedBeforeItIsAskedFor(t *testing.T) {
	synced := strings.Replace(drifted, `"sync":{"status":"OutOfSync"`, `"sync":{"status":"Synced"`, 1)
	for name, c := range map[string]struct {
		change map[string]string
		code   string
		says   string
	}{
		"already in sync": {map[string]string{"/v1/applications/shop": synced}, "argocd.sync.nothing", "in sync with git already"},
		"an operation running": {map[string]string{"/v1/applications/shop": strings.Replace(drifted, `"status":{"controllerNamespace"`,
			`"status":{"operationState":{"phase":"Running"},"controllerNamespace"`, 1)}, "argocd.sync.running", "under way"},
		"an operation not begun": {map[string]string{"/v1/applications/shop": strings.Replace(drifted, `"spec":`,
			`"operation":{"sync":{}},"spec":`, 1)}, "argocd.sync.running", "under way"},
		"a closed window": {map[string]string{"/v1/applications/shop/syncwindows": `{"canSync":false}`}, "argocd.sync.window", "sync window"},
		"not compared": {map[string]string{"/v1/applications/shop": strings.Replace(drifted, `"sync":{"status":"OutOfSync"`,
			`"conditions":[{"type":"ComparisonError","message":"web: app path does not exist"}],"sync":{"status":"Unknown"`, 1)},
			"argocd.app.uncompared", "app path does not exist"},
		"nothing but a leftover": {map[string]string{"/v1/applications/shop": strings.NewReplacer(`"name":"web","status":"OutOfSync"`,
			`"name":"web","status":"Synced"`, `"name":"added","status":"OutOfSync"`, `"name":"added","status":"Synced"`).Replace(drifted)},
			"argocd.sync.leftover", "shop/ConfigMap/leftover"},
	} {
		answers := driftedAnswers()
		maps.Copy(answers, c.change)
		srv := argo(t, answers)
		for _, dry := range []bool{false, true} {
			_, verr := outcome(t, "argocd.app.sync", srv.inputs(map[string]any{"app": "shop"}), dry)
			wantCode(t, verr, c.code)
			if verr != nil && (!strings.Contains(verr.Message, c.says) || verr.Hint == "") {
				t.Errorf("%s: %s", name, told(t, nil, verr))
			}
		}
		if got := srv.changes(); len(got) > 0 {
			t.Errorf("%s: it asked for %q", name, got)
		}
	}
}

// Argo CD's own words for each, of v3.6, where it changed its mind between the
// reads and the sync.
func TestWhatArgoCDRefusesASyncForIsSaid(t *testing.T) {
	for answer, want := range map[string]struct{ code, says string }{
		`403 {"code":7,"message":"cannot sync: blocked by sync window"}`:      {"argocd.sync.window", "sync window"},
		`400 {"code":9,"message":"another operation is already in progress"}`: {"argocd.sync.running", "under way"},
		`403 {"code":7,"message":"permission denied: applications, sync, default/shop, sub: reader, iat: 2026-12-29T22:49:36Z"}`: {
			"argocd.denied", "applications, sync, default/shop"},
		`403 {"code":7,"message":"error setting app operation: applications.argoproj.io \"shop\" is forbidden: User \"system:serviceaccount:argocd:argocd-server\" cannot update resource"}`: {
			"argocd.request.failed", "argocd-server"},
	} {
		answers := driftedAnswers()
		answers["POST /v1/applications/shop/sync"] = answer
		_, verr := argo(t, answers).run(t, "argocd.app.sync", map[string]any{"app": "shop"})
		wantCode(t, verr, want.code)
		if verr != nil && !strings.Contains(verr.Message, want.says) {
			t.Error(told(t, nil, verr))
		}
	}
}

func TestATokenThatMayNotSyncIsToldByThePreview(t *testing.T) {
	answers := driftedAnswers()
	answers["/v1/account/can-i/applications/sync/default/shop"] = `{"value":"no"}`
	_, verr := argo(t, answers).dryRun(t, "argocd.app.sync", map[string]any{"app": "shop"})
	wantCode(t, verr, "argocd.denied")
}

func TestARefreshAsksForTheOneItWasTold(t *testing.T) {
	for _, hard := range []bool{false, true} {
		srv := argo(t, driftedAnswers())
		v, verr := srv.run(t, "argocd.app.refresh", map[string]any{"app": "shop", "hard": hard})
		if verr != nil {
			t.Fatal(told(t, nil, verr))
		}
		want := "/v1/applications/shop?refresh=normal"
		if hard {
			want = "/v1/applications/shop?refresh=hard"
		}
		if got := srv.changes(); !slices.Equal(got, []string{want}) {
			t.Errorf("hard %v asked %q", hard, got)
		}
		if facts := pairs(t, v); facts["sync"] != "OutOfSync" || facts["revision"] != "5262a6d1" || facts["then"] != "" {
			t.Errorf("receipt = %v", facts)
		}
	}
}

func TestARefreshSaysThatWhatDiffersIsDeployed(t *testing.T) {
	for policy, automated := range map[string]bool{`{"automated":{}}`: true, `{"automated":{"enabled":false}}`: false,
		`{"automated":{"enabled":true}}`: true, `{}`: false} {
		answers := driftedAnswers()
		for _, key := range []string{"/v1/applications/shop", "/v1/applications/shop?refresh=normal"} {
			answers[key] = strings.Replace(drifted, `{"syncOptions":["CreateNamespace=true","Replace=true"]}`, policy, 1)
		}
		srv := argo(t, answers)
		for _, dry := range []bool{true, false} {
			v, verr := outcome(t, "argocd.app.refresh", srv.inputs(map[string]any{"app": "shop"}), dry)
			if verr != nil {
				t.Fatal(told(t, nil, verr))
			}
			if got := pairs(t, v)["then"] != ""; got != automated {
				t.Errorf("policy %s, dry run %v: says it deploys %v", policy, dry, got)
			}
		}
	}
}

// Where the policy prunes, a refresh removes, and what a sync leaves is not said to
// stay.
func TestAPolicyThatPrunesIsSaidWithWhatItRemoves(t *testing.T) {
	for policy, prunes := range map[string]bool{`"automated":{"prune":true},`: true, `"automated":{"prune":true,"enabled":false},`: false,
		`"automated":{},`: false} {
		answers := driftedAnswers()
		for _, key := range []string{"/v1/applications/shop", "/v1/applications/shop?refresh=normal"} {
			answers[key] = strings.Replace(drifted, `"syncPolicy":{`, `"syncPolicy":{`+policy, 1)
		}
		srv := argo(t, answers)
		const removes = "removes what git no longer has: shop/ConfigMap/leftover"
		for _, dry := range []bool{true, false} {
			v, verr := outcome(t, "argocd.app.refresh", srv.inputs(map[string]any{"app": "shop"}), dry)
			if verr != nil {
				t.Fatal(told(t, nil, verr))
			}
			if got := strings.Contains(pairs(t, v)["then"], removes); got != prunes {
				t.Errorf("%s dry run %v: a refresh says it removes: %v", policy, dry, got)
			}
			v, verr = outcome(t, "argocd.app.sync", srv.inputs(map[string]any{"app": "shop"}), dry)
			if verr != nil {
				t.Fatal(told(t, nil, verr))
			}
			text := told(t, v, nil)
			if dry {
				rows := column(t, section(t, v, "resources"), "Would be")
				if slices.Contains(rows, "left: git no longer has it; the automated policy may remove it afterwards") != prunes {
					t.Errorf("%s: resources = %q", policy, rows)
				}
			}
			if strings.Contains(text, "may remove it afterwards") != prunes || strings.Contains(text, "nothing is removed") == prunes {
				t.Errorf("%s dry run %v: a sync says %s", policy, dry, text)
			}
		}
		answers["/v1/applications/shop/managed-resources"] = `{"items":[{"kind":"ConfigMap","name":"leftover","normalizedLiveState":"{}"}]}`
		v, verr := argo(t, answers).run(t, "argocd.app.diff", map[string]any{"app": "shop"})
		if text := told(t, v, verr); strings.Contains(text, "Argo CD may remove") != prunes {
			t.Errorf("%s: of what is left the diff says %s", policy, text)
		}
	}
}

// A Service of the core and one of Knative have the same kind, name and namespace.
func TestAnOptionIsOfTheResourceThatStatesIt(t *testing.T) {
	answers := driftedAnswers()
	answers["/v1/applications/shop"] = `{"metadata":{"name":"shop","namespace":"argocd"},"spec":{"project":"default"},"status":{
		"sync":{"status":"OutOfSync"},"resources":[
		{"kind":"Service","namespace":"shop","name":"web","status":"OutOfSync"},
		{"group":"serving.knative.dev","kind":"Service","namespace":"shop","name":"web","status":"OutOfSync"}]}}`
	answers["/v1/applications/shop/managed-resources"] = `{"items":[
		{"kind":"Service","namespace":"shop","name":"web","targetState":"{\"metadata\":{\"annotations\":{\"argocd.argoproj.io/sync-options\":\"Force=true\"}}}"},
		{"group":"serving.knative.dev","kind":"Service","namespace":"shop","name":"web","targetState":"{\"metadata\":{}}"}]}`
	v, verr := argo(t, answers).dryRun(t, "argocd.app.sync", map[string]any{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := column(t, section(t, v, "resources"), "Would be"); !slices.Equal(got, []string{"replaced: it states Force=true", "changed"}) {
		t.Errorf("resources = %q", got)
	}
}

func TestWhatIsInSyncIsLeftAloneWhereTheApplicationSaysSo(t *testing.T) {
	answers := driftedAnswers()
	answers["/v1/applications/shop"] = strings.Replace(drifted, `"CreateNamespace=true"`, `"ApplyOutOfSyncOnly=true"`, 1)
	v, verr := argo(t, answers).dryRun(t, "argocd.app.sync", map[string]any{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	facts := pairs(t, section(t, v, "summary"))
	if facts["applied again"] != "" || facts["untouched"] == "" || !strings.HasPrefix(facts["replaces"], "every resource that differs:") {
		t.Errorf("summary = %v", facts)
	}
	if names := column(t, section(t, v, "resources"), "Name"); slices.Contains(names, "migrate") {
		t.Errorf("in sync, and among what is touched: %q", names)
	}
}

// What is asked next, and what a receipt says, would be the other one's.
func TestARefreshOfAnotherApplicationIsNone(t *testing.T) {
	other := strings.Replace(drifted, `"name":"shop"`, `"name":"other"`, 1)
	for before, asked := range map[string]int{drifted: 1, other: 0} {
		answers := driftedAnswers()
		answers["/v1/applications/shop"], answers["/v1/applications/shop?refresh=normal"] = before, other
		srv := argo(t, answers)
		_, verr := srv.run(t, "argocd.app.refresh", map[string]any{"app": "shop"})
		wantCode(t, verr, "argocd.response.mismatch")
		if got := srv.changes(); len(got) != asked {
			t.Errorf("it asked %q", got)
		}
	}
}

// The project is the server's word, in the address of the next request.
func TestAProjectThatIsNoNameIsNotAskedAbout(t *testing.T) {
	for _, project := range []string{"..", "a/b", "../../../applications/other?refresh=hard"} {
		answers := driftedAnswers()
		answers["/v1/applications/shop"] = strings.Replace(drifted, `"project":"default"`, `"project":`+strconv.Quote(project), 1)
		srv := argo(t, answers)
		if _, verr := srv.dryRun(t, "argocd.app.sync", map[string]any{"app": "shop"}); verr != nil {
			t.Error(told(t, nil, verr))
		}
		for _, asked := range srv.asked {
			if strings.Contains(asked, "can-i") {
				t.Errorf("of project %q it asked %q", project, asked)
			}
		}
	}
}

func TestASyncNobodyConfirmedIsNotSaidToHaveBegun(t *testing.T) {
	begun := driftedAnswers()["POST /v1/applications/shop/sync"]
	for _, answer := range []string{`{}`, `null`, drifted, strings.Replace(begun, `"name":"shop"`, `"name":"other"`, 1)} {
		answers := driftedAnswers()
		answers["POST /v1/applications/shop/sync"] = answer
		_, verr := argo(t, answers).run(t, "argocd.app.sync", map[string]any{"app": "shop"})
		wantCode(t, verr, "argocd.sync.unconfirmed")
	}
}

func TestDrasticOptionsAreReadAsArgoCDWritesThem(t *testing.T) {
	got := drastic([]string{"Prune=false", " Force=true", "Replace=true", "Replace=false", "ServerSideApply=true"})
	if !slices.Equal(got, []string{"Force=true", "Replace=true"}) {
		t.Errorf("drastic = %q", got)
	}
}
