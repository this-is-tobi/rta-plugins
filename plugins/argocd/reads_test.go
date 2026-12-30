package main

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// listed is one application as Argo CD v3.6 answers the fields the list asks for.
func listed(name, namespace, sync, health, phase string) string {
	state := ""
	if phase != "" {
		state = `,"operationState":{"finishedAt":"2026-12-29T22:48:57Z","phase":"` + phase + `"}`
	}
	return `{"metadata":{"name":"` + name + `","namespace":"` + namespace + `"},"spec":{"destination":{"server":"https://kubernetes.default.svc",
		"namespace":"d"},"project":"default"},"status":{"health":{"status":"` + health + `"},"sync":{"revision":
		"5262a6d1f5d5d4e12aae324f6ad45e11c7682609","status":"` + sync + `"}` + state + `}}`
}

func listAnswers(apps ...string) map[string]string {
	return map[string]string{
		"/v1/applications": `{"metadata":{"resourceVersion":"1537"},"items":[` + strings.Join(apps, ",") + `]}`,
		"/v1/settings":     `{"controllerNamespace":"argocd","appsInAnyNamespaceEnabled":true}`,
		"/v1/clusters": `{"items":[{"name":"far","server":"https://far.example.com","connectionState":{"status":"Unknown",
			"message":"Cluster has no applications and is not being monitored."},"info":{"applicationsCount":0}},
			{"name":"in-cluster","server":"https://kubernetes.default.svc","serverVersion":"v1.36.1",
			"connectionState":{"status":"Successful"},"info":{"serverVersion":"v1.36.1","applicationsCount":10}}]}`,
		"/v1/repositories": `{"items":[{"repo":"https://git.example.com/a.git","type":"git","connectionState":{"status":"Successful"}},
			{"repo":"https://git.example.com/b.git","connectionState":{"status":"Failed","message":"authentication required"}}]}`,
		"/version": `{"Version":"v3.6.7","BuildDate":"2026-12-15T17:16:43Z"}`,
	}
}

func everyState() []string {
	return []string{listed("fine", "argocd", "Synced", "Healthy", "Succeeded"), listed("behind", "argocd", "OutOfSync", "Healthy", "Succeeded"),
		listed("absent", "team-a", "OutOfSync", "Missing", ""), listed("rolling", "argocd", "Synced", "Progressing", "Running"),
		listed("undeployed", "argocd", "OutOfSync", "Healthy", "Failed"), listed("unread", "argocd", "Unknown", "Healthy", ""),
		listed("broken", "argocd", "Synced", "Degraded", "Succeeded")}
}

func TestApplicationsAreListedWorstFirstAndNamedAsTheyAreTaken(t *testing.T) {
	srv := argo(t, listAnswers(everyState()...))
	v, verr := srv.run(t, "argocd.app.list", nil)
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := column(t, v, "App"); !slices.Equal(got, []string{"broken", "unread", "undeployed", "team-a/absent", "behind", "rolling", "fine"}) {
		t.Errorf("apps = %q", got)
	}
	if got := column(t, v, "Revision")[0]; got != "5262a6d1" {
		t.Errorf("revision = %q", got)
	}
	if got := v.(view.Table).Total; got != 7 {
		t.Errorf("total = %d", got)
	}
	v, verr = srv.run(t, "argocd.app.list", map[string]any{"unhealthy": true, "limit": 2})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 2 || tbl.Total != 6 || len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "argocd.list.partial" {
		t.Errorf("%d rows of %d, warnings %v", len(tbl.Rows), tbl.Total, tbl.Warnings)
	}
}

// Where the server does not say which namespace is its own, a bare name could be
// another application's: every one is said whole.
func TestAnApplicationIsNamedWholeWhereItsNamespaceIsNotKnown(t *testing.T) {
	for _, settings := range []string{`{}`, refusedPlainly} {
		answers := listAnswers(everyState()...)
		answers["/v1/settings"] = settings
		v, verr := argo(t, answers).run(t, "argocd.app.list", nil)
		if verr != nil {
			t.Fatal(told(t, nil, verr))
		}
		if got := column(t, v, "App")[0]; got != "argocd/broken" {
			t.Errorf("app = %q", got)
		}
	}
}

func TestProjectsAreAskedOfTheServer(t *testing.T) {
	answers := listAnswers()
	answers["/v1/applications?projects=a&projects=b"] = `{"items":null}`
	v, verr := argo(t, answers).run(t, "argocd.app.list", map[string]any{"project": []string{"a", "b"}})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := v.(view.Table).Empty; got != "no application the token may read in projects a, b" {
		t.Errorf("empty = %q", got)
	}
}

// One Argo CD could not compare has no resource it knows of, and is Healthy for
// having none. v3.6 answers it so.
func TestTheHealthOfAnUncomparedApplicationIsNoGoodNews(t *testing.T) {
	v, verr := argo(t, listAnswers(listed("unread", "argocd", "Unknown", "Healthy", ""), listed("fine", "argocd", "Synced", "Healthy", ""))).
		run(t, "argocd.app.list", nil)
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	values := v.(view.Table).Values
	if values[0][2] == values[1][2] {
		t.Errorf("both are graded %v", values[0][2])
	}
}

func TestTheOverviewOpensWithTheWorst(t *testing.T) {
	v, verr := argo(t, listAnswers(everyState()...)).run(t, "argocd.overview", nil)
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	facts := pairs(t, v)
	for key, want := range map[string]string{"status": "fail — 1 degraded", "applications": "7 applications", "degraded": "1", "not comparable": "1",
		"failed operations": "1", "out of sync": "3", "missing": "1", "clusters": "2", "repositories": "1 of 2 not connected", "version": "v3.6.7"} {
		if facts[key] != want {
			t.Errorf("%s = %q, want %q", key, facts[key], want)
		}
	}
	numbers := v.(view.KeyValue).Numbers
	for key, want := range map[string]float64{"applications": 7, "comparison_errors": 1, "clusters_failed": 0, "repositories_failed": 1} {
		if numbers[key] != want {
			t.Errorf("numbers[%s] = %v, want %v", key, numbers[key], want)
		}
	}
}

// Argo CD answers a token with no permission with empty lists, and refuses
// nothing: that is not an Argo CD where all is well.
func TestAnOverviewOfNothingIsNoGoodNews(t *testing.T) {
	answers := listAnswers()
	answers["/v1/applications"] = `{"metadata":{"resourceVersion":"1537"},"items":null}`
	answers["/v1/clusters"], answers["/v1/repositories"] = `{"metadata":{},"items":null}`, `{"metadata":{},"items":null}`
	v, verr := argo(t, answers).run(t, "argocd.overview", nil)
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := pairs(t, v)["status"]; got != "warn — no application the token may read" {
		t.Errorf("status = %q", got)
	}
}

func TestAnOverviewStandsOnWhatItCanRead(t *testing.T) {
	answers := listAnswers(listed("fine", "argocd", "Synced", "Healthy", ""))
	answers["/v1/clusters"] = `500 {"message":"cache is gone"}`
	delete(answers, "/version")
	v, verr := argo(t, answers).run(t, "argocd.overview", nil)
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	facts := pairs(t, v)
	if !strings.Contains(facts["clusters"], "cache is gone") || facts["version"] != "" || !strings.HasPrefix(facts["status"], "warn") {
		t.Errorf("facts = %v", facts)
	}
}

func TestClustersAndRepositoriesSayWhatDoesNotConnect(t *testing.T) {
	srv := argo(t, listAnswers())
	v, verr := srv.run(t, "argocd.cluster.list", nil)
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := v.(view.Table).Rows[1]; !slices.Equal(got, []string{"in-cluster", "https://kubernetes.default.svc", "v1.36.1", "Successful", "", "10"}) {
		t.Errorf("cluster = %q", got)
	}
	if v, verr = srv.run(t, "argocd.repo.list", nil); verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := v.(view.Table).Rows[0]; !slices.Equal(got, []string{"https://git.example.com/b.git", "git", "", "Failed", "authentication required"}) {
		t.Errorf("repository = %q", got)
	}
}

func TestAnApplicationsPageSaysWhyAndWhatIsLeft(t *testing.T) {
	page := strings.NewReplacer(
		`"metadata":{"name":"shop"`, `"metadata":{"ownerReferences":[{"kind":"ApplicationSet","name":"fleet"}],"name":"shop"`,
		`"source":{"repoURL":"https://git.example.com/shop.git","path":"web","targetRevision":"main"}`,
		`"sources":[{"repoURL":"https://git.example.com/shop.git","path":"web","targetRevision":"main","helm":{"parameters":[{"name":"a","value":"b"}]}},
			{"repoURL":"https://charts.example.com","chart":"cache","targetRevision":"1.2.3"}]`,
		`"revision":"5262a6d1f5d5d4e12aae324f6ad45e11c7682609"`, `"revisions":["5262a6d1f5d5d4e12aae324f6ad45e11c7682609","1.2.3"]`,
		`"resources":[`, `"operationState":{"phase":"Succeeded","message":"successfully synced (all tasks run)","finishedAt":"2026-12-29T22:51:12Z",
			"operation":{"initiatedBy":{"username":"someone"}}},"history":[`+history(7)+`],"resources":[`).Replace(drifted)
	v, verr := argo(t, map[string]string{"/v1/applications/shop": page}).run(t, "argocd.app.show", map[string]any{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	facts := pairs(t, section(t, v, "summary"))
	for key, want := range map[string]string{
		"source 1":     "https://git.example.com/shop.git · web · at main (5262a6d1) · 1 Helm parameter",
		"source 2":     "https://charts.example.com · chart cache · at 1.2.3",
		"generated by": "ApplicationSet fleet", "sync policy": "by hand", "sync options": "CreateNamespace=true, Replace=true",
		"message": "successfully synced (all tasks run)", "destination": "https://kubernetes.default.svc shop"} {
		if facts[key] != want {
			t.Errorf("%s = %q, want %q", key, facts[key], want)
		}
	}
	if !strings.HasSuffix(facts["operation"], ", by someone") {
		t.Errorf("operation = %q", facts["operation"])
	}
	// The hook that ran is not among them, for all that Argo CD says it needs pruning.
	resources := section(t, v, "resources")
	if got := column(t, resources, "Name"); !slices.Equal(got, []string{"added", "leftover", "web"}) {
		t.Errorf("resources = %q", got)
	}
	if got := column(t, resources, "Sync")[1]; got != "OutOfSync, not in git" {
		t.Errorf("the leftover is %q", got)
	}
	if got := column(t, section(t, v, "deployments"), "ID"); !slices.Equal(got, []string{"6", "5", "4", "3", "2"}) {
		t.Errorf("deployments = %q", got)
	}
}

func history(n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = `{"id":` + strconv.Itoa(i) + `,"revision":"5262a6d1f5d5d4e12aae324f6ad45e11c7682609","deployedAt":"2026-12-29T22:48:58Z","initiatedBy":{"automated":true}}`
	}
	return strings.Join(out, ",")
}

func TestEveryResourceIsListedAndAHookIsCalledOne(t *testing.T) {
	srv := argo(t, driftedAnswers())
	v, verr := srv.run(t, "argocd.resource.list", map[string]any{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := column(t, v, "Name"); !slices.Equal(got, []string{"added", "leftover", "web", "before", "migrate", "web"}) {
		t.Errorf("resources = %q", got)
	}
	if got := column(t, v, "Sync")[3]; got != "hook" {
		t.Errorf("the hook is %q", got)
	}
	if v, verr = srv.run(t, "argocd.resource.list", map[string]any{"app": "shop", "unhealthy": true}); verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if got := len(v.(view.Table).Rows); got != 3 {
		t.Errorf("%d ask for a look", got)
	}
}

func TestAnUncomparedApplicationSaysItsResourcesAreNotKnown(t *testing.T) {
	v, verr := argo(t, map[string]string{"/v1/applications/shop": `{"metadata":{"name":"shop"},"status":{"sync":{"status":"Unknown"},
		"conditions":[{"type":"ComparisonError","message":"web: app path does not exist"}]}}`}).
		run(t, "argocd.resource.list", map[string]any{"app": "shop"})
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	if w := v.(view.Table).Warnings; len(w) != 1 || !strings.Contains(w[0].Message, "app path does not exist") {
		t.Errorf("warnings = %v", w)
	}
}

// What a server says is a stranger's text: none of it reaches a terminal as more
// than text, wherever it is drawn.
func TestAServersTextHasNoEscapes(t *testing.T) {
	const bad = `\u001b[2J\u202e\u0007\r\nx`
	answers := listAnswers(strings.NewReplacer(`"default"`, `"p`+bad+`"`, `"d"`, `"d`+bad+`"`).Replace(listed("a"+bad, "argocd", "Synced"+bad, "Healthy"+bad, "Failed"+bad)))
	answers["/v1/applications/shop"] = `{"metadata":{"name":"shop"},"spec":{"project":"p` + bad + `","source":{"repoURL":"https://a/` + bad + `","path":"` + bad +
		`","targetRevision":"` + bad + `"}},"status":{"sync":{"status":"OutOfSync","revision":"` + bad + `"},"health":{"status":"Degraded","message":"` + bad + `"},
		"conditions":[{"type":"X` + bad + `","message":"` + bad + `"}],"operationState":{"phase":"Failed","message":"` + bad + `"},
		"resources":[{"kind":"K` + bad + `","name":"n` + bad + `","namespace":"s` + bad + `","status":"OutOfSync","health":{"status":"Degraded","message":"` + bad + `"}}]}}`
	answers["/v1/applications/shop/managed-resources"] = `{"items":[{"kind":"K` + bad + `","name":"n` + bad + `","normalizedLiveState":"null",
		"predictedLiveState":"{\"a\\u001b[2J\":\"b\\u001b[2J\\u202e\\u0007\\r\\nx\"}"}]}`
	answers["/v1/clusters"] = `{"items":[{"name":"c` + bad + `","server":"https://c` + bad + `","connectionState":{"status":"Failed","message":"` + bad + `"}}]}`
	answers["/v1/repositories"] = `{"items":[{"repo":"https://r` + bad + `","type":"t` + bad + `","connectionState":{"status":"Failed","message":"` + bad + `"}}]}`
	answers["/version"] = `{"Version":"v` + bad + `"}`
	srv := argo(t, answers)
	for _, c := range Plugin().Capabilities {
		in := map[string]any{}
		if hasInput(c.ID, "app") {
			in["app"] = "shop"
		}
		v, verr := srv.run(t, c.ID, in)
		text := told(t, v, verr)
		for _, escape := range []string{`\u001b`, `\u202e`, "\u202e", `\u0007`, `\r`} {
			if strings.Contains(strings.ReplaceAll(text, `\\`, ""), escape) {
				t.Errorf("%s hands on %q: %s", c.ID, escape, text)
			}
		}
	}
}
