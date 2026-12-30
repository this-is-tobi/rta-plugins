package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleRedaction, "argocd.app.diff",
			"a text, in which the values of a Secret are replaced before it is written; what is left is why it is behind a grant"),
		sdktest.Skip(sdktest.RuleDryRunOffline, "argocd.app.refresh", readsFirst),
		sdktest.Skip(sdktest.RuleDryRunOffline, "argocd.app.sync", readsFirst))
}

const readsFirst = "it reads the application to say what the call would do; TestADryRunChangesNothing holds it to sending nothing else"

func conformanceInputs(dir string) map[string]map[string]any {
	conn := func(m map[string]any) map[string]any {
		m["url"] = "http://" + sdktest.Nowhere(dir)
		m["token"] = "conformance"
		return m
	}
	return map[string]map[string]any{
		"argocd.overview":      conn(map[string]any{}),
		"argocd.app.list":      conn(map[string]any{}),
		"argocd.app.show":      conn(map[string]any{"app": "shop"}),
		"argocd.resource.list": conn(map[string]any{"app": "shop"}),
		"argocd.cluster.list":  conn(map[string]any{}),
		"argocd.repo.list":     conn(map[string]any{}),
		"argocd.app.diff":      conn(map[string]any{"app": "shop"}),
		"argocd.app.refresh":   conn(map[string]any{"app": "shop"}),
		"argocd.app.sync":      conn(map[string]any{"app": "shop"}),
	}
}

// fakeToken is built here, since a scanner takes one written whole for a leak.
var fakeToken = strings.Join([]string{"made", "up", "token"}, "-")

// fakeArgo answers what these tests read as Argo CD v3.6 does, and keeps what it
// was asked: a dry run is held to that and not to what the plugin says it did.
type fakeArgo struct {
	*httptest.Server
	mu     sync.Mutex
	asked  []string
	bodies []string
}

// argo is a server with these answers, by the path under /api and the query, the
// method before it when that is not GET. An answer that begins with a status, as
// `403 {…}`, is given with it. What there is no answer for is what Argo CD says of
// an application that is not there.
func argo(t *testing.T, answers map[string]string) *fakeArgo {
	t.Helper()
	f := &fakeArgo{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+fakeToken {
			t.Errorf("%s arrived with Authorization %q", r.URL.Path, got)
		}
		q := r.URL.Query()
		fields := q.Get("fields")
		q.Del("fields")
		key := strings.TrimPrefix(r.URL.EscapedPath(), "/api")
		if len(q) > 0 {
			key += "?" + q.Encode()
		}
		if r.Method != http.MethodGet {
			key = r.Method + " " + key
		}
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.asked = append(f.asked, key)
		if len(body) > 0 {
			f.bodies = append(f.bodies, string(body))
		}
		f.mu.Unlock()
		if key == "/v1/applications" && !strings.Contains(fields, "items.metadata.name") {
			t.Errorf("the list was asked for every field there is: %q", fields)
		}
		answer, ok := answers[key]
		if !ok {
			answer = refusedPlainly
		}
		w.Header().Set("Content-Type", "application/json")
		if status, rest, ok := strings.Cut(answer, " "); ok && len(status) == 3 {
			if n, err := strconv.Atoi(status); err == nil {
				w.WriteHeader(n)
				answer = rest
			}
		}
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(f.Close)
	return f
}

// changes is what it was asked that changes something: a refresh is a GET.
func (f *fakeArgo) changes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(f.asked), func(s string) bool {
		return strings.HasPrefix(s, "/") && !strings.Contains(s, "refresh=")
	})
}

const refusedPlainly = `403 {"error":"permission denied","code":7,"message":"permission denied"}`

func (f *fakeArgo) inputs(more map[string]any) map[string]any {
	in := map[string]any{"url": f.URL, "token": fakeToken}
	for k, v := range more {
		in[k] = v
	}
	return in
}

func (f *fakeArgo) run(t *testing.T, id string, inputs map[string]any) (view.View, *view.Error) {
	t.Helper()
	return outcome(t, id, f.inputs(inputs), false)
}

func (f *fakeArgo) dryRun(t *testing.T, id string, inputs map[string]any) (view.View, *view.Error) {
	t.Helper()
	return outcome(t, id, f.inputs(inputs), true)
}

func outcome(t *testing.T, id string, inputs map[string]any, dry bool) (view.View, *view.Error) {
	t.Helper()
	v, err := sdktest.Run(context.Background(), Plugin(), id, inputs, dry)
	if err == nil {
		return v, nil
	}
	verr, ok := err.(*view.Error)
	if !ok {
		t.Fatalf("%s: %v is no coded refusal", id, err)
	}
	return v, verr
}

// told is an answer or a refusal, whole, as a reader of the JSON has it.
func told(t *testing.T, v view.View, verr *view.Error) string {
	t.Helper()
	out, err := json.Marshal([]any{v, verr})
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(string(out))
}

func pairs(t *testing.T, v view.View) map[string]string {
	t.Helper()
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("%T is no page of lines", v)
	}
	out := map[string]string{}
	for _, p := range kv.Pairs {
		out[p.Key] = p.Value
	}
	return out
}

func section(t *testing.T, v view.View, id string) view.View {
	t.Helper()
	page, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("%T is no page of sections", v)
	}
	for _, s := range page.Items {
		if s.ID == id {
			return s.View
		}
	}
	t.Fatalf("no section %s", id)
	return nil
}

// column is one column of a table, by its name.
func column(t *testing.T, v view.View, name string) []string {
	t.Helper()
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("%T is no table", v)
	}
	for i, c := range tbl.Columns {
		if c.Name == name {
			out := make([]string, len(tbl.Rows))
			for j, r := range tbl.Rows {
				out[j] = r[i]
			}
			return out
		}
	}
	t.Fatalf("no column %s", name)
	return nil
}

// drifted is an application out of sync as Argo CD v3.6 answers one: a changed
// resource, one that is not there yet, one of the same that states Force, one in
// sync, one git no longer has, and a hook that ran, which Argo CD says needs
// pruning as well.
const drifted = `{"metadata":{"name":"shop","namespace":"argocd"},
	"spec":{"project":"default","destination":{"server":"https://kubernetes.default.svc","namespace":"shop"},
		"source":{"repoURL":"https://git.example.com/shop.git","path":"web","targetRevision":"main"},
		"syncPolicy":{"syncOptions":["CreateNamespace=true","Replace=true"]}},
	"status":{"controllerNamespace":"argocd","reconciledAt":"2026-12-29T22:48:53Z",
		"sync":{"status":"OutOfSync","revision":"5262a6d1f5d5d4e12aae324f6ad45e11c7682609"},"health":{"status":"Healthy"},
		"resources":[
			{"version":"v1","kind":"ConfigMap","namespace":"shop","name":"before","hook":true,"requiresPruning":true},
			{"version":"v1","kind":"ConfigMap","namespace":"shop","name":"leftover","status":"OutOfSync","requiresPruning":true},
			{"group":"apps","version":"v1","kind":"Deployment","namespace":"shop","name":"web","status":"OutOfSync","health":{"status":"Healthy"}},
			{"version":"v1","kind":"ConfigMap","namespace":"shop","name":"added","status":"OutOfSync","health":{"status":"Missing"},"syncWave":2},
			{"group":"batch","version":"v1","kind":"Job","namespace":"shop","name":"migrate","status":"Synced","health":{"status":"Healthy"}},
			{"version":"v1","kind":"Service","namespace":"shop","name":"web","status":"Synced","health":{"status":"Healthy"}}]}}`

func driftedAnswers() map[string]string {
	return map[string]string{
		"/v1/applications/shop":                            drifted,
		"/v1/applications/shop/syncwindows":                `{"canSync":true}`,
		"/v1/account/can-i/applications/sync/default/shop": `{"value":"yes"}`,
		"/v1/applications/shop/managed-resources": `{"items":[{"group":"batch","kind":"Job","namespace":"shop","name":"migrate",
			"targetState":"{\"metadata\":{\"annotations\":{\"argocd.argoproj.io/sync-options\":\"Prune=false, Force=true\"}}}"},
			{"kind":"ConfigMap","namespace":"shop","name":"leftover","targetState":"null"}]}`,
		"POST /v1/applications/shop/sync": strings.Replace(drifted, `"spec":`,
			`"operation":{"sync":{"revision":"869045320293faaaae45890d2b0ee20b22087817"}},"spec":`, 1),
		"/v1/applications/shop?refresh=normal": drifted,
		"/v1/applications/shop?refresh=hard":   drifted,
	}
}

func wantCode(t *testing.T, verr *view.Error, code string) {
	t.Helper()
	if verr == nil || verr.Code != code {
		t.Errorf("refused as %s, want %s", told(t, nil, verr), code)
	}
}

func declared(t *testing.T, id string) plugin.Capability {
	t.Helper()
	c := Plugin().Capability(id)
	if c.Run == nil {
		t.Fatalf("no capability %s", id)
	}
	return c
}

// What changes something, and what opens a manifest, is held to a grant naming
// the one application.
func TestWhatChangesOrDisclosesNeedsAGrantNamingTheApplication(t *testing.T) {
	gated := map[string]bool{"argocd.app.diff": true, "argocd.app.refresh": true, "argocd.app.sync": true}
	for _, c := range Plugin().Capabilities {
		if gated[c.ID] != (c.Safety == plugin.Write && c.NeedsGrant && c.Scope == "app") {
			t.Errorf("%s is %s, with a grant %v on %q", c.ID, c.Safety, c.NeedsGrant, c.Scope)
		}
		if !c.NoPreview {
			t.Errorf("%s runs unasked on a dashboard", c.ID)
		}
	}
}

// Nothing a caller gives a sync says more than which application: a prune, a
// force or a revision would be one.
func TestASyncTakesNothingButTheApplication(t *testing.T) {
	var own []string
	for _, f := range declared(t, "argocd.app.sync").Inputs {
		if !f.Local {
			own = append(own, f.Name)
		}
	}
	if !slices.Equal(own, []string{"app"}) {
		t.Errorf("a caller can give a sync %v", own)
	}
}
