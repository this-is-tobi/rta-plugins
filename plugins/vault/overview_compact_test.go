package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The compact form is what a dashboard tile shows and what an agent reads by
// default: the verdict first, then whether this node serves, the cluster, the
// token, and what the Vault is last. A tile is the first eight
// lines of it, and the page that used to be the default opened with the state
// and ended with a token's lifetime in seconds.

const (
	compactRaftRows   = "status,node,raft,token,policies,state"
	compactSingleRows = "status,node,token,policies,state"
	detailRows        = compactRaftRows + ",mounts,policies defined"
)

// vaultRoutes is a healthy three-node raft Vault as the node asked, the active
// one, answers it. A test changes the routes it needs to.
func vaultRoutes(t *testing.T) map[string]string {
	t.Helper()
	since := time.Now().Add(-(26*time.Hour + 10*time.Minute)).UTC().Format(time.RFC3339)
	return map[string]string{
		"/v1/sys/seal-status": `{"sealed":false,"initialized":true,"version":"1.14.4","storage_type":"raft"}`,
		"/v1/sys/leader": `{"ha_enabled":true,"is_self":true,"active_time":"` + since +
			`","leader_address":"http://10.0.0.1:8200"}`,
		"/v1/auth/token/lookup-self": `{"data":{"policies":["default","ops"],"ttl":5400}}`,
		"/v1/sys/storage/raft/autopilot/state": `{"data":{"healthy":true,"failure_tolerance":1,"leader":"node1",` +
			`"voters":["node1","node2","node3"],"servers":{"node1":{"name":"node1","healthy":true},` +
			`"node2":{"name":"node2","healthy":true},"node3":{"name":"node3","healthy":true}}}}`,
		"/v1/sys/mounts": `{"data":{"secret/":{"type":"kv"},"transit/":{"type":"transit"},` +
			`"cubbyhole/":{"type":"cubbyhole"},"sys/":{"type":"system"}}}`,
		"/v1/sys/auth":         `{"data":{"token/":{"type":"token"},"userpass/":{"type":"userpass"}}}`,
		"/v1/sys/policies/acl": `{"data":{"keys":["default","ops","root"]}}`,
	}
}

const denied, broken, refusedFor = "denied", "broken", "refused: "

// vaultAnswering serves the routes; a path whose body is the word "denied"
// answers 403 the way a token without the policy is, one that opens with
// refusedFor 403 with the reason that follows, one that is "broken" 500, and an
// unknown one 404.
func vaultAnswering(t *testing.T, routes map[string]string) (*httptest.Server, func() []string) {
	t.Helper()
	return recordingVaultWith(t, func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			body, ok = routes[strings.TrimSuffix(r.URL.Path, "/")]
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[]}`))
		case body == denied:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
		case strings.HasPrefix(body, refusedFor):
			w.WriteHeader(http.StatusForbidden)
			reasons, _ := json.Marshal(map[string][]string{"errors": {strings.TrimPrefix(body, refusedFor)}})
			_, _ = w.Write(reasons)
		case body == broken:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"errors":["internal error"]}`))
		default:
			_, _ = w.Write([]byte(body))
		}
	})
}

func compactOf(t *testing.T, routes map[string]string) (view.KeyValue, []string) {
	t.Helper()
	srv, asked := vaultAnswering(t, routes)
	v, err := overviewOf(t, srv, false)
	if err != nil {
		t.Fatal(err)
	}
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("the compact overview is a %s, want the rows alone", view.TypeOf(v))
	}
	return kv, asked()
}

func detailOf(t *testing.T, routes map[string]string) view.Sections {
	t.Helper()
	srv, _ := vaultAnswering(t, routes)
	v, err := overviewOf(t, srv, true)
	if err != nil {
		t.Fatal(err)
	}
	page, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("the detail is a %s, want a page", view.TypeOf(v))
	}
	return page
}

func keysOf(kv view.KeyValue) string {
	keys := make([]string, 0, len(kv.Pairs))
	for _, p := range kv.Pairs {
		keys = append(keys, p.Key)
	}
	return strings.Join(keys, ",")
}

func pairOf(kv view.KeyValue, key string) view.Pair {
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p
		}
	}
	return view.Pair{}
}

func rowOf(kv view.KeyValue, key string) string { return pairOf(kv, key).Value }

// A tile a third of a screen wide still reads: no row is longer than a line of
// an 80-column terminal, and there are no more rows than a tile holds.
func assertFitsATile(t *testing.T, kv view.KeyValue) {
	t.Helper()
	if len(kv.Pairs) > 8 {
		t.Errorf("%d rows, a tile holds eight: %v", len(kv.Pairs), kv.Pairs)
	}
	for _, p := range kv.Pairs {
		if n := utf8.RuneCountInString(p.Key) + 2 + utf8.RuneCountInString(p.Value); n > 80 || strings.Contains(p.Value, "\n") {
			t.Errorf("row %q is %d columns or wraps: %q", p.Key, n, p.Value)
		}
	}
}

func TestAHealthyVaultIsOkFirstAndWhatItIsLast(t *testing.T) {
	kv, asked := compactOf(t, vaultRoutes(t))
	if got := keysOf(kv); got != compactRaftRows {
		t.Fatalf("rows = %s, want %s", got, compactRaftRows)
	}
	for key, want := range map[string]string{
		"status":   "ok",
		"node":     "active for 1d 2h",
		"raft":     "healthy, tolerates 1 failure",
		"token":    "expires in 1h30m",
		"policies": "default, ops",
		"state":    "unsealed · 1.14.4 · raft storage",
	} {
		if got := rowOf(kv, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	assertFitsATile(t, kv)
	// Four requests, two of them authenticated and so two lines of an audit
	// device a refresh: the seal status, the leader, the token and the raft state.
	if len(asked) != 4 {
		t.Errorf("%d requests %v, want 4", len(asked), asked)
	}
	for _, line := range asked {
		if strings.Contains(line, "/sys/mounts") || strings.Contains(line, "/sys/auth") || strings.Contains(line, "/sys/policies") {
			t.Errorf("the tile asked %q, which decides nothing it shows", line)
		}
	}
}

func TestAVaultWithoutRaftIsNotAskedForIt(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/seal-status"] = `{"sealed":false,"initialized":true,"version":"1.14.4","storage_type":"file"}`
	routes["/v1/sys/leader"] = `{"ha_enabled":false,"is_self":false,"leader_address":""}`
	kv, asked := compactOf(t, routes)
	if got := keysOf(kv); got != compactSingleRows {
		t.Fatalf("rows = %s, want %s", got, compactSingleRows)
	}
	if got := rowOf(kv, "node"); got != "single node, HA is off" {
		t.Errorf("node = %q", got)
	}
	if got := rowOf(kv, "state"); got != "unsealed · 1.14.4 · file storage" {
		t.Errorf("state = %q", got)
	}
	for _, line := range asked {
		if strings.Contains(line, "raft") {
			t.Errorf("asked %q of a Vault whose storage is not raft", line)
		}
	}
}

func TestAStandbyNamesItsLeader(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/leader"] = `{"ha_enabled":true,"is_self":false,"leader_address":"http://10.0.0.2:8200"}`
	kv, _ := compactOf(t, routes)
	if got, want := rowOf(kv, "node"), "standby (leader http://10.0.0.2:8200)"; got != want {
		t.Errorf("node = %q, want %q", got, want)
	}
	if got := rowOf(kv, "status"); got != "ok" {
		t.Errorf("status = %q, want a standby asked directly not to be a fault", got)
	}
}

// A cluster of standbys with nobody active takes no request at all.
func TestANodeWithNoActiveNodeToFollowIsAFailure(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/leader"] = `{"ha_enabled":true,"is_self":false,"leader_address":""}`
	kv, _ := compactOf(t, routes)
	if got, want := pairOf(kv, "node"), (view.Pair{Key: "node", Value: "standby, no active node", Status: "fail"}); got != want {
		t.Errorf("node = %+v, want %+v", got, want)
	}
	if got, want := rowOf(kv, "status"), "fail — no active node"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

func TestAnUnhealthyRaftNamesTheNodeAndWhatItTolerates(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/storage/raft/autopilot/state"] = `{"data":{"healthy":false,"failure_tolerance":0,"leader":"node1",` +
		`"servers":{"node1":{"name":"node1","healthy":true},"node2":{"name":"node2","healthy":true},` +
		`"node3":{"name":"node3","healthy":false}}}}`
	kv, _ := compactOf(t, routes)
	if got, want := pairOf(kv, "raft"), (view.Pair{Key: "raft", Value: "node3 not healthy, tolerates 0 failures", Status: "warn"}); got != want {
		t.Errorf("raft = %+v, want %+v", got, want)
	}
	if got, want := rowOf(kv, "status"), "warn — raft: node3 not healthy"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	assertFitsATile(t, kv)
}

// A policy is named by whoever wrote it, and a line is graded by the word it
// begins with: a token holding one called `failover` was drawn as a failure.
func TestThePoliciesOfATokenAreNotGradedByTheirNames(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/auth/token/lookup-self"] = `{"data":{"policies":["failover","warnings"],"ttl":5400}}`
	kv, _ := compactOf(t, routes)
	if got := pairOf(kv, "policies"); got.Value != "failover, warnings" || got.Status != view.StatusPlain {
		t.Errorf("policies = %+v, want the names and no grade", got)
	}
	if got := rowOf(kv, "status"); got != "ok" {
		t.Errorf("status = %q", got)
	}
}

// A page of a healthy Vault with a token that may read little more than itself:
// the refusals Vault gives it are the token's rights and nobody's to fix.
func TestALeastPrivilegeTokenIsToldWhatItMayNotReadAndNotWarned(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/storage/raft/autopilot/state"] = denied
	kv, _ := compactOf(t, routes)
	if got, want := pairOf(kv, "raft"), (view.Pair{Key: "raft", Value: "could not be read — permission denied", Status: view.StatusPlain}); got != want {
		t.Errorf("raft = %+v, want it said and not graded: %+v", got, want)
	}
	if got := rowOf(kv, "status"); got != "ok" {
		t.Errorf("status = %q, want ok: the refusal is of a permission the token was never given", got)
	}
	for key, want := range map[string]string{"token": "expires in 1h30m", "node": "active for 1d 2h"} {
		if got := rowOf(kv, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	assertFitsATile(t, kv)
}

// A raft state that failed is not one that was refused: the token may read it, and
// what the page is for went unanswered.
func TestARaftThatCouldNotBeReadForAnotherReasonIsAWarning(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/storage/raft/autopilot/state"] = broken
	kv, _ := compactOf(t, routes)
	if got := pairOf(kv, "raft"); !strings.HasPrefix(got.Value, "could not be read — ") || got.Status != "" {
		t.Errorf("raft = %+v, want it graded by its words", got)
	}
	if got, want := rowOf(kv, "status"), "warn — raft could not be read"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// The detail asks what the tile does not, and holds a refusal to the same rule.
func TestTheDetailSaysWhichOfWhatTheVaultHoldsTheTokenMayNotRead(t *testing.T) {
	routes := vaultRoutes(t)
	for _, path := range []string{"/v1/sys/storage/raft/autopilot/state", "/v1/sys/mounts", "/v1/sys/auth", "/v1/sys/policies/acl"} {
		routes[path] = denied
	}
	page := detailOf(t, routes)
	kv := page.Items[0].View.(view.KeyValue)
	if got := rowOf(kv, "status"); got != "ok" {
		t.Errorf("status = %q, want ok", got)
	}
	for _, key := range []string{"raft", "mounts", "policies defined"} {
		if got, want := pairOf(kv, key), (view.Pair{Key: key, Value: "could not be read — permission denied", Status: view.StatusPlain}); got != want {
			t.Errorf("%s = %+v, want %+v", key, got, want)
		}
	}
	if len(page.Items) != 1 || len(page.Warnings) != 0 {
		t.Errorf("%d sections and warnings %+v, want the rows alone, which say it", len(page.Items), page.Warnings)
	}

	routes = vaultRoutes(t)
	routes["/v1/sys/auth"] = denied
	kv = detailOf(t, routes).Items[0].View.(view.KeyValue)
	if got, want := rowOf(kv, "mounts"), "4 secret engines; auth methods could not be read — permission denied"; got != want {
		t.Errorf("mounts = %q, want %q", got, want)
	}
	if got := rowOf(kv, "status"); got != "ok" {
		t.Errorf("status = %q, want ok", got)
	}

	routes = vaultRoutes(t)
	routes["/v1/sys/mounts"], routes["/v1/sys/policies/acl"] = broken, broken
	page = detailOf(t, routes)
	kv = page.Items[0].View.(view.KeyValue)
	if got, want := rowOf(kv, "status"), "warn — mounts, policies defined could not be read"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got := pairOf(kv, "mounts"); !strings.HasPrefix(got.Value, "2 auth methods; secret engines could not be read — ") || got.Status != "warn" {
		t.Errorf("mounts = %+v, want what answered, what did not, and a warning", got)
	}
	if len(page.Warnings) != 1 {
		t.Errorf("warnings = %+v, want the list that failed", page.Warnings)
	}
}

func TestATokenThatNeverExpiresAndOneWithAUseLimit(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/auth/token/lookup-self"] = `{"data":{"policies":["root"],"ttl":0,"renewable":false}}`
	kv, _ := compactOf(t, routes)
	if got, want := rowOf(kv, "token"), "does not expire"; got != want {
		t.Errorf("token = %q, want %q", got, want)
	}

	routes["/v1/auth/token/lookup-self"] = `{"data":{"policies":["default"],"ttl":600,"num_uses":3}}`
	kv, _ = compactOf(t, routes)
	if got, want := rowOf(kv, "token"), "expires in 10m, has 3 uses left; this page spends one"; got != want {
		t.Errorf("token = %q, want %q", got, want)
	}
	assertFitsATile(t, kv)
}

// Every authenticated read spends a use of a token that has a limit, and the
// overview makes two, and five with detail: a token made with -use-limit=3 would
// be gone before the page was. It is read for itself, which is the one use the
// page has always spent and says so, and for nothing else; the rows that would
// have cost the rest say why they were not read, which is no fault either.
func TestATokenWithAUseLimitIsReadForNothingElse(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/auth/token/lookup-self"] = `{"data":{"policies":["default"],"ttl":600,"num_uses":2}}`
	kv, asked := compactOf(t, routes)
	if got, want := rowOf(kv, "token"), "expires in 10m, has 2 uses left; this page spends one"; got != want {
		t.Errorf("token = %q, want %q", got, want)
	}
	const why = "could not be read — the token has 2 uses left, each read spends one"
	if got, want := pairOf(kv, "raft"), (view.Pair{Key: "raft", Value: why, Status: view.StatusPlain}); got != want {
		t.Errorf("raft = %+v, want %+v", got, want)
	}
	if got := rowOf(kv, "status"); got != "ok" {
		t.Errorf("status = %q, want ok: the page chose not to ask", got)
	}
	if got := rowOf(kv, "node"); !strings.HasPrefix(got, "active") {
		t.Errorf("node = %q, want the unauthenticated rows to stand", got)
	}
	if len(asked) != 3 {
		t.Errorf("%d requests %v, want the seal status, the leader and the token", len(asked), asked)
	}
	assertFitsATile(t, kv)

	detail := detailOf(t, routes)
	for _, key := range []string{"raft", "mounts", "policies defined"} {
		if got := rowOf(detail.Items[0].View.(view.KeyValue), key); got != why {
			t.Errorf("detail: %s = %q, want %q", key, got, why)
		}
	}

	routes["/v1/auth/token/lookup-self"] = `{"data":{"policies":["default"],"ttl":600,"num_uses":-1}}`
	kv, asked = compactOf(t, routes)
	if got := rowOf(kv, "raft"); got != "could not be read — the token has no uses left" {
		t.Errorf("raft = %q", got)
	}
	if len(asked) != 3 {
		t.Errorf("%d requests %v, want three", len(asked), asked)
	}
}

func TestATokenTheVaultRefusesIsARowAndAWarning(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/auth/token/lookup-self"] = denied
	kv, _ := compactOf(t, routes)
	if got, want := rowOf(kv, "token"), "could not be read — permission denied"; got != want {
		t.Errorf("token = %q, want %q", got, want)
	}
	if got, want := rowOf(kv, "status"), "warn — token could not be read"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got := rowOf(kv, "policies"); got != "" {
		t.Errorf("policies = %q: the row of a token that was not read says nothing twice", got)
	}
}

func TestAnEmptyVaultHasNothingDefinedButWhatItShipsWith(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/mounts"] = `{"data":{"cubbyhole/":{"type":"cubbyhole"},"sys/":{"type":"system"}}}`
	routes["/v1/sys/auth"] = `{"data":{"token/":{"type":"token"}}}`
	routes["/v1/sys/policies/acl"] = `{"data":{"keys":["default","root"]}}`
	kv := detailOf(t, routes).Items[0].View.(view.KeyValue)
	if got, want := rowOf(kv, "mounts"), "2 secret engines, 1 auth method"; got != want {
		t.Errorf("mounts = %q, want %q", got, want)
	}
	if got, want := rowOf(kv, "policies defined"), "2"; got != want {
		t.Errorf("policies defined = %q, want %q", got, want)
	}
}

// Vault answers its seal status without a token, so a refusal is of a proxy in
// front of it, and not the policy of a token that has little.
func TestASealStatusThatWasRefusedIsARowAndTheRestStands(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/seal-status"] = denied
	kv, _ := compactOf(t, routes)
	if got, want := rowOf(kv, "state"), "could not be read — permission denied"; got != want {
		t.Errorf("state = %q, want %q", got, want)
	}
	if got := rowOf(kv, "status"); !strings.HasPrefix(got, "warn — ") || !strings.Contains(got, "state") {
		t.Errorf("status = %q, want a warning that names the state", got)
	}
	if got := rowOf(kv, "token"); got != "expires in 1h30m" {
		t.Errorf("token = %q, want the token that was read to stand", got)
	}
	if got := rowOf(kv, "raft"); got != "" {
		t.Errorf("raft = %q: whether the storage is raft is in the seal status, which was not read", got)
	}
}

// The detail is the compact rows, what the Vault holds, and the names of the
// policies: the request that counts them is the one that names them.
func TestTheDetailIsTheRowsAndThePolicyNames(t *testing.T) {
	srv, asked := vaultAnswering(t, vaultRoutes(t))
	v, err := overviewOf(t, srv, true)
	if err != nil {
		t.Fatal(err)
	}
	page, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detail is a %s, want a page", view.TypeOf(v))
	}
	var titles []string
	for _, it := range page.Items {
		titles = append(titles, it.Title)
	}
	if got, want := strings.Join(titles, ","), "summary,policies"; got != want {
		t.Errorf("sections = %s, want %s", got, want)
	}
	kv := page.Items[0].View.(view.KeyValue)
	if got := keysOf(kv); got != detailRows {
		t.Errorf("summary rows = %s, want %s", got, detailRows)
	}
	for key, want := range map[string]string{"mounts": "4 secret engines, 2 auth methods", "policies defined": "3"} {
		if got := rowOf(kv, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	sameSet(t, "policy names", firstColumn(t, page.Items[1].View), []string{"default", "ops", "root"})
	if len(asked()) != 7 {
		t.Errorf("%d requests, want the 4 of the compact form and three for what the Vault holds", len(asked()))
	}
}

func TestTheOverviewTileCannotBeRefreshedFasterThanAMinute(t *testing.T) {
	var found bool
	for _, c := range Plugin().Capabilities {
		if c.ID != "vault.overview" {
			continue
		}
		found = true
		if got := c.Pace(); got != time.Minute {
			t.Errorf("vault.overview is re-run every %s, want a minute", got)
		}
		if pace, cut := plugin.ClampPace(c, 5*time.Second); pace != time.Minute || !cut {
			t.Errorf("a configured 5s pace came to %s (cut %v), want the minute it cannot go below", pace, cut)
		}
	}
	if !found {
		t.Fatal("no vault.overview")
	}
}

func TestTheOverviewDeclaresADetailedPageAndSaysSoToAgents(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID != "vault.overview" {
			continue
		}
		if !c.Detailed {
			t.Error("vault.overview is not Detailed")
		}
		for name, text := range map[string]string{"description": c.Description, "agent": c.AgentText()} {
			if !strings.Contains(text, "`detail`") || !strings.Contains(text, "status") {
				t.Errorf("the %s text does not say what the default answer is and what `detail` adds: %q", name, text)
			}
		}
		return
	}
	t.Fatal("no vault.overview")
}
