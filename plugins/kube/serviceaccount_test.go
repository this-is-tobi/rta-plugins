package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func saReq(surface plugin.Surface, dryRun bool, values map[string]any) plugin.Request {
	r := plugin.NewRequest(values, dryRun, false)
	return r.WithSurface(surface)
}

// failIfInvoked stands in for kubectl and fails the test the moment it is
// actually run — the property under test for provision's dry run is not
// "the output looks like a dry run" but "the cluster was never touched",
// and this is what makes that concrete instead of inferred from the result.
func failIfInvoked(t *testing.T) {
	t.Helper()
	script := filepath.Join(t.TempDir(), "kubectl")
	body := "#!/bin/sh\necho 'kubectl invoked during a dry run' >&2\nexit 1\n"
	if err := writeKubectl(script, body); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })
}

// fakeRevokeCluster fakes `get`/`delete` for one ServiceAccount name across
// all three kinds, logging every invocation so the test can assert on what
// was and was not deleted — `role`/`roleLabelled` and
// `roleBinding`/`roleBindingLabelled` let a test simulate a Role or
// RoleBinding that exists under the target name but was NOT created by this
// plugin (no provisionedByLabel), the exact shape a security review found
// unprotected: revoke used to delete both by bare name with no ownership
// check of their own, unlike the ServiceAccount it does check.
func fakeRevokeCluster(t *testing.T, name string, roleExists, roleLabelled, bindingExists, bindingLabelled bool) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "kubectl")
	logFile := filepath.Join(dir, "log")

	// One line of JSON per response, single-quoted for the shell — safe
	// because this test controls every byte of it and it never contains a
	// single quote.
	labelsJSON := func(labelled bool) string {
		if labelled {
			return `{"labels":{"` + provisionedByLabel + `":"` + provisionedByValue + `"}}`
		}
		return `{"labels":{}}`
	}
	getCase := func(kind string, exists, labelled bool) string {
		if !exists {
			return "*\"get " + kind + " " + name + "\"*) exit 1 ;;\n"
		}
		return "*\"get " + kind + " " + name + "\"*) printf '%s\\n' '{\"metadata\":" +
			labelsJSON(labelled) + "}' ;;\n"
	}

	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("echo \"$@\" >> '" + logFile + "'\n")
	b.WriteString("case \"$*\" in\n")
	b.WriteString("\"config view\"*) echo '{}' ;;\n")
	b.WriteString(getCase("serviceaccount", true, true))
	b.WriteString(getCase("role", roleExists, roleLabelled))
	b.WriteString(getCase("rolebinding", bindingExists, bindingLabelled))
	b.WriteString("*\"delete \"*) exit 0 ;;\n")
	b.WriteString("*) exit 1 ;;\n")
	b.WriteString("esac\n")

	if err := writeKubectl(script, b.String()); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })
	return logFile
}

// The regression test for the fix: a Role and RoleBinding exist under the
// target name but were never created by kube.serviceaccount.provision (no
// label) — revoke must leave both alone while still deleting the
// ServiceAccount it did verify, and must say so rather than silently doing
// nothing to them.
func TestRevokeNeverDeletesARoleOrRoleBindingItDoesNotOwn(t *testing.T) {
	logPath := fakeRevokeCluster(t, "agent-collision", true, false, true, false)

	v, err := runServiceAccountRevoke(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{
		"name": "agent-collision", "namespace": "team-prod",
	}))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	if !strings.Contains(body, "Left alone") || !strings.Contains(body, "role") {
		t.Errorf("result did not report the skipped objects: %q", body)
	}

	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"delete role agent-collision", "delete rolebinding agent-collision"} {
		if strings.Contains(string(log), forbidden) {
			t.Errorf("revoke issued %q against an object it does not own:\n%s", forbidden, log)
		}
	}
	if !strings.Contains(string(log), "delete serviceaccount agent-collision") {
		t.Errorf("revoke did not delete the ServiceAccount it does own:\n%s", log)
	}
}

// The companion case: when the Role/RoleBinding genuinely are this plugin's
// own (labelled), revoke deletes them same as before.
func TestRevokeDeletesARoleAndRoleBindingItDoesOwn(t *testing.T) {
	logPath := fakeRevokeCluster(t, "agent-owned", true, true, true, true)

	v, err := runServiceAccountRevoke(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{
		"name": "agent-owned", "namespace": "team-prod",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(v.(view.Text).Body, "Left alone") {
		t.Errorf("reported objects left alone when both were owned: %q", v.(view.Text).Body)
	}

	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"delete role agent-owned", "delete rolebinding agent-owned", "delete serviceaccount agent-owned"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("missing %q in log:\n%s", want, log)
		}
	}
}

// A provision that stopped part way leaves an account with one of the two, or
// neither, and its own hint is to revoke it. What was never made is not said to
// exist and to be somebody else's.
func TestRevokeSaysWhatWasNotThere(t *testing.T) {
	ours := `{"metadata":{"labels":{"` + provisionedByLabel + `":"` + provisionedByValue + `"}}}`
	missing := func(kind string) string {
		return `Error from server (NotFound): ` + kind + `s.rbac.authorization.k8s.io "agent-a" not found`
	}
	for name, tc := range map[string]struct {
		answers    map[string]string
		want, also string
		not        []string
	}{
		"neither was made": {map[string]string{"list-role.fail": missing("role"), "list-rolebinding.fail": missing("rolebinding")},
			"; there was no RoleBinding or Role of its name", "", []string{"Left alone", "gone too"}},
		"the binding was not made": {map[string]string{"list-role.json": ours, "list-rolebinding.fail": missing("rolebinding")},
			"; its Role is gone too", "; there was no RoleBinding of its name", []string{"Left alone"}},
		"the role is another's": {map[string]string{"list-role.json": `{"metadata":{}}`, "list-rolebinding.fail": missing("rolebinding")},
			"; there was no RoleBinding of its name", "Left alone: role named agent-a exists but was not created by", []string{"gone too"}},
		"both are another's": {map[string]string{"list-role.json": `{"metadata":{}}`, "list-rolebinding.json": `{"metadata":{}}`},
			"Left alone: rolebinding and role named agent-a exist but were not created by", "", []string{"gone too", "there was no"}},
		"both were made": {map[string]string{"list-role.json": ours, "list-rolebinding.json": ours},
			"; its RoleBinding and Role are gone too", "", []string{"Left alone", "there was no"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.write(t, "list-serviceaccount.json", ours)
			for file, answer := range tc.answers {
				c.write(t, file, answer)
			}
			v, err := runServiceAccountRevoke(context.Background(), saReq(plugin.SurfaceCLI, false,
				map[string]any{"name": "agent-a", "namespace": "prod"}))
			if err != nil {
				t.Fatal(err)
			}
			body := v.(view.Text).Body
			for _, want := range []string{"its ServiceAccount is gone", tc.want, tc.also} {
				if !strings.Contains(body, want) {
					t.Errorf("%q does not say %q", body, want)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(body, not) {
					t.Errorf("%q says %q", body, not)
				}
			}
		})
	}
}

func TestProvisionDryRunNeverTouchesTheCluster(t *testing.T) {
	k := newVerbKubectl(t)
	v, err := runServiceAccountProvision(context.Background(), saReq(plugin.SurfaceCLI, true, map[string]any{
		"name": "agent-a", "namespace": "team-prod",
		"grant": []string{"kube.pod.list", "kube.deployment.list"},
		"ttl":   "15m",
	}))
	if err != nil {
		t.Fatalf("dry run itself failed: %v", err)
	}
	body := v.(view.Text).Body
	for _, want := range []string{"agent-a", "team-prod", "15m", "pods", "deployments"} {
		if !strings.Contains(body, want) {
			t.Errorf("dry run output missing %q:\n%s", want, body)
		}
	}
	if calls := k.onTheCluster(t); len(calls) != 0 {
		t.Errorf("the dry run asked the cluster %q", calls)
	}
}

// An identity is made, and taken back, on the cluster that was current as the call began, every
// object of it, and which that is can be read before and after. kubectl finds the current one
// again each time it is run: somebody who made another current in between had the account on one
// cluster, its Role on another, and a revoke that looked at the label of one and deleted the other.
func TestAnIdentityIsOfOneClusterAndNamesIt(t *testing.T) {
	const ours = `{"metadata":{"labels":{"` + provisionedByLabel + `":"` + provisionedByValue + `"}}}`
	identity := map[string]any{"name": "agent-a", "namespace": "shop"}
	for _, tc := range []struct {
		name  string
		run   func(context.Context, plugin.Request) (view.View, error)
		calls int
	}{
		{"kube.serviceaccount.provision", runServiceAccountProvision, 4},
		{"kube.serviceaccount.revoke", runServiceAccountRevoke, 6},
	} {
		values := maps.Clone(identity)
		if tc.name == "kube.serviceaccount.provision" {
			values["grant"], values["ttl"] = []string{"kube.pod.list"}, "1h"
		}
		k := newVerbKubectl(t).current(t, "prod").says(t, "create", "made-up\n").says(t, "get", ours).says(t, "delete", "")
		v, err := tc.run(context.Background(), asked(t, tc.name, plugin.SurfaceCLI, true, values))
		if err != nil {
			t.Fatalf("%s, a dry run: %v", tc.name, err)
		}
		if got := v.(view.Text).Body; !strings.Contains(got, "in namespace shop on context prod") {
			t.Errorf("%s: the dry run says %q, want the cluster it is on", tc.name, got)
		}
		if err := os.Remove(filepath.Join(k.dir, "calls")); err != nil {
			t.Fatal(err)
		}
		v, err = tc.run(context.Background(), asked(t, tc.name, plugin.SurfaceCLI, false, values))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		calls := k.onTheCluster(t)
		if len(calls) != tc.calls {
			t.Errorf("%s asked the cluster %q, want %d calls", tc.name, calls, tc.calls)
		}
		for _, call := range calls {
			if !strings.Contains(call+" ", " --context=prod ") {
				t.Errorf("%s asked kubectl %q, want it held to prod", tc.name, call)
			}
		}
		switch v := v.(type) {
		case view.Text:
			if !strings.Contains(v.Body, "revoked agent-a in namespace shop on context prod") {
				t.Errorf("the revoke says %q, want the cluster it was on", v.Body)
			}
		case view.Sections:
			if got := rowsOf(v.Items[0].View.(view.KeyValue).Pairs); got["on"] != "context prod" {
				t.Errorf("the receipt is %q, want the cluster it was on", got)
			}
			if got := v.Items[1].View.(view.Text).Body; !strings.Contains(got, "https://prod.test:6443") {
				t.Errorf("the kubeconfig does not reach prod:\n%s", got)
			}
		}
	}
}

// A kubeconfig is assembled last and out of what this machine's own says of the cluster, so
// where that says nothing the identity would be made, its token minted and then thrown away.
func TestAClusterNoKubeconfigCanBeMadeForIsRefusedBeforeAnythingIsMade(t *testing.T) {
	for current, want := range map[string]string{"": "kube.context.none", "gone": "kube.context.unknown", "adrift": "kube.unreadable"} {
		k := newVerbKubectl(t).current(t, current).says(t, "create", "made-up\n")
		_, err := runServiceAccountProvision(context.Background(), asked(t, "kube.serviceaccount.provision", plugin.SurfaceCLI, false,
			map[string]any{"name": "agent-a", "namespace": "shop", "grant": []string{"kube.pod.list"}, "ttl": "1h"}))
		if verr := asViewError(t, err); verr.Code != want || len(k.onTheCluster(t)) != 0 {
			t.Errorf("with %q current: %+v after %q, want %s and nothing made", current, verr, k.calls(t), want)
		}
	}
}

// The context, the address handed over and every call are of one reading of the kubeconfig: with a
// second one, a context made current between the two had the objects made on whichever was current
// by then, and the kubeconfig of another handed over with the receipt of neither.
func TestAnIdentityIsMadeOutOfOneReadingOfTheKubeconfig(t *testing.T) {
	k := newVerbKubectl(t).says(t, "create", "made-up\n")
	if _, err := runServiceAccountProvision(context.Background(), asked(t, "kube.serviceaccount.provision", plugin.SurfaceCLI, false,
		map[string]any{"name": "agent-a", "namespace": "shop", "grant": []string{"kube.pod.list"}, "ttl": "1h"})); err != nil {
		t.Fatal(err)
	}
	if calls := k.called(t, "config"); len(calls) != 1 {
		t.Errorf("the kubeconfig was read by %q, want once", calls)
	}
}

func TestProvisionRefusesOverMCP(t *testing.T) {
	_, err := runServiceAccountProvision(context.Background(), saReq(plugin.SurfaceMCP, false, map[string]any{
		"name": "agent-a", "namespace": "team-prod",
		"grant": []string{"kube.pod.list"}, "ttl": "15m",
	}))
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "kube.serviceaccount.mcp" || !ve.Refusal {
		t.Errorf("want kube.serviceaccount.mcp marked a refusal, got %v", err)
	}
}

// The asymmetry is the point: provision mints a credential and must never be
// reachable by an agent; revoke only takes access away and is meant to be
// usable over MCP under the ordinary Destructive consent gate. Getting this
// backwards in either direction is the one regression this whole feature
// cannot afford, so both halves are pinned in the same test.
func TestRevokeIsReachableOverMCPUnlikeProvision(t *testing.T) {
	failIfInvoked(t) // no real cluster reachable here either way; the point is which error comes back
	_, err := runServiceAccountRevoke(context.Background(), saReq(plugin.SurfaceMCP, false, map[string]any{
		"name": "agent-a", "namespace": "team-prod",
	}))
	ve := view.AsError(err, "x")
	if ve != nil && ve.Code == "kube.serviceaccount.mcp" {
		t.Error("revoke refused SurfaceMCP the same way provision does — it must not")
	}
}

// revoke scopes its grant on "name" alone, so its namespace must be Local —
// see conn_guard_test.go's TestEveryGatedCapabilityBindsItsNamespace for the
// general form of this check, which covers this capability along with every
// other gated one that adds the same shape of container field.

// The API server refuses a token that lasts under ten minutes, or over 2^32 seconds, and it is
// asked for one last: a ttl that got that far left a ServiceAccount, a Role and a RoleBinding
// behind it. Every one of these is refused before the cluster is touched, a typo among them.
func TestProvisionRefusesATTLNoTokenIsMintedForBeforeAnyClusterCall(t *testing.T) {
	failIfInvoked(t)
	for _, ttl := range []string{"not-a-duration", "15", "0s", "-15m", "1m", "9m59s", "49711d"} {
		_, err := sdktest.Run(context.Background(), Plugin(), "kube.serviceaccount.provision", map[string]any{
			"name": "agent-a", "namespace": "team-prod", "grant": []string{"kube.pod.list"}, "ttl": ttl}, false)
		if ve := view.AsError(err, "x"); ve == nil || ve.Input != "ttl" || ve.Hint == "" {
			t.Errorf("ttl %q: want a refusal of ttl that says what one is, got %v", ttl, err)
		}
	}
}

// A ttl is written the way a person says it, a day or a week with it, and kubectl reads Go's
// own durations, which have neither. What is stamped on the ServiceAccount is Go's too: an
// older version of this plugin may be the one that lists it.
func TestATTLReachesTheClusterInTheSpellingItReads(t *testing.T) {
	logPath := mintingCluster(t)
	for ttl, want := range map[string]struct{ goes, shown string }{
		"15m": {"15m0s", "15m"}, "1h30m": {"1h30m0s", "1h30m"}, "2d": {"48h0m0s", "2d"}, "1w": {"168h0m0s", "7d"},
	} {
		if err := os.WriteFile(logPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		v, err := sdktest.Run(context.Background(), Plugin(), "kube.serviceaccount.provision", map[string]any{
			"name": "agent-a", "namespace": "team-prod", "grant": []string{"kube.pod.list"}, "ttl": ttl}, false)
		if err != nil {
			t.Fatalf("%s: %v", ttl, err)
		}
		log, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, sent := range []string{"create token agent-a --duration=" + want.goes, `"rta.dev/ttl":"` + want.goes + `"`} {
			if !strings.Contains(string(log), sent) {
				t.Errorf("%s: kubectl was not given %q:\n%s", ttl, sent, log)
			}
		}
		said := ""
		for _, p := range v.(view.Sections).Items[0].View.(view.KeyValue).Pairs {
			if p.Key == "requested ttl" {
				said = p.Value
			}
		}
		if said != want.shown {
			t.Errorf("%s: the receipt says %q was asked for, want %q", ttl, said, want.shown)
		}
	}
}

// mintingCluster is a kubectl that creates whatever it is handed and mints a token, and the
// path of its log: each command line, and the manifest it came with.
func mintingCluster(t *testing.T) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	logPath = filepath.Join(dir, "log")
	config := filepath.Join(dir, "config")
	if err := os.WriteFile(config, []byte(rawConfigFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "kubectl")
	if err := writeKubectl(script, "#!/bin/sh\necho \"$*\" >> '"+logPath+"'\ncase \"$*\" in\n"+
		"*\"create token\"*) echo made-up ;;\n"+
		"*\"config view\"*) cat '"+config+"' ;;\n"+
		"*) cat >> '"+logPath+"' ;;\nesac\n"); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })
	return logPath
}

// The listing says how long each token was asked for as it is asked for, whichever spelling
// it was stamped in, and works out from it whether the token is past.
func TestTheListingReadsEveryTTLThatWasStamped(t *testing.T) {
	c := newScriptedCluster(t)
	stamped := func(name, ttl string, ago time.Duration) string {
		return jsonOf(t, obj{"metadata": obj{"name": name, "namespace": "team-prod", "creationTimestamp": threeDaysAgo(),
			"annotations": obj{"rta.dev/ttl": ttl, "rta.dev/issued-at": time.Now().Add(-ago).UTC().Format(time.RFC3339)}}})
	}
	c.listIn(t, "serviceaccounts", "team-prod", stamped("a", "48h0m0s", time.Hour), stamped("b", "24h", 25*time.Hour), stamped("c", "soon", 0))
	v, err := runServiceAccountList(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": []string{"team-prod"}}))
	if err != nil {
		t.Fatal(err)
	}
	var got [][]string
	for _, row := range v.(view.Table).Rows {
		got = append(got, []string{row[1], row[3], row[4]})
	}
	want := [][]string{{"a", "2d", "active (likely)"}, {"b", "1d", "expired (likely)"}, {"c", "soon", "unknown — not stamped at provision time"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
}

func TestProvisionRefusesAnUngrantableCapabilityBeforeAnyClusterCall(t *testing.T) {
	failIfInvoked(t)
	_, err := runServiceAccountProvision(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{
		"name": "agent-a", "namespace": "team-prod",
		"grant": []string{"kube.cert.list"}, "ttl": "15m",
	}))
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "kube.serviceaccount.ungrantable" {
		t.Errorf("want kube.serviceaccount.ungrantable, got %v", err)
	}
}

// Caught during review: provision and revoke were first built as raw
// literals, copying kube.context.set's shape without its reason — set omits
// --context because switching *is* the context argument; provision and
// revoke have no such overlap and, like every other capability here, need to
// say which cluster they mean. Pinned so it can't quietly regress again.
func TestProvisionAndRevokeDeclareAContextField(t *testing.T) {
	for _, id := range []string{"kube.serviceaccount.provision", "kube.serviceaccount.revoke"} {
		found := false
		for _, c := range Plugin().Capabilities {
			if c.ID != id {
				continue
			}
			for _, f := range c.Inputs {
				if f.Name == "context" && f.Local {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s declares no Local context field", id)
		}
	}
}

func TestRevokeRefusesAnInvalidName(t *testing.T) {
	failIfInvoked(t)
	_, err := runServiceAccountRevoke(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{
		"name": "-not-a-name", "namespace": "team-prod",
	}))
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "kube.name.invalid" {
		t.Errorf("want kube.name.invalid, got %v", err)
	}
}

// --out writes a bearer credential, and os.WriteFile - what this used to use,
// until internal/atomicfile's drift test caught it - truncates before writing.
// The path is often an existing kubeconfig, and by the time the write happens
// the ServiceAccount backing the new token already exists on the cluster, so a
// half-written file is not something re-running fixes.
// The O_EXCL at the write is the race-free guarantee, but on its own it fires
// only after the ServiceAccount, Role, RoleBinding and token have been
// created — so an existing --out would burn the name, orphan three objects and
// discard a token that cannot be recovered. Observed exactly that against a
// real cluster before the up-front check existed. failIfInvoked is what makes
// "cheaply" the property under test rather than just "refused".
func TestOutThatAlreadyExistsIsRefusedBeforeAnyClusterCall(t *testing.T) {
	failIfInvoked(t)
	path := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(path, []byte("A WORKING KUBECONFIG"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := runServiceAccountProvision(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{
		"name": "agent-a", "namespace": "team-prod",
		"grant": []string{"kube.pod.list"}, "ttl": "15m", "out": path,
	}))
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "kube.serviceaccount.out.exists" {
		t.Errorf("want kube.serviceaccount.out.exists before any cluster call, got %v", err)
	}
}

func TestOutRefusesAnExistingFileUnlessForced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kubeconfig")
	const previous = "A WORKING KUBECONFIG"
	if err := os.WriteFile(path, []byte(previous), 0o600); err != nil {
		t.Fatal(err)
	}

	verr := writeKubeconfig(plugin.SurfaceCLI, path, []byte("MINTED"), false)
	if verr == nil {
		t.Fatal("an existing credential file was silently replaced")
	}
	if verr.Code != "kube.serviceaccount.out.exists" || verr.Hint == "" {
		t.Errorf("want a coded, hinted refusal naming --force, got %+v", verr)
	}
	got, _ := os.ReadFile(path)
	if string(got) != previous {
		t.Errorf("the refused write still changed the file: %q", got)
	}

	if verr := writeKubeconfig(plugin.SurfaceCLI, path, []byte("MINTED"), true); verr != nil {
		t.Fatalf("--force did not replace the file: %v", verr)
	}
	got, _ = os.ReadFile(path)
	if string(got) != "MINTED" {
		t.Errorf("content after --force = %q, want the new credential", got)
	}
}

// A fresh path needs no --force, and lands at 0600 either way.
func TestOutWritesAFreshPathAt0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kubeconfig")
	if verr := writeKubeconfig(plugin.SurfaceCLI, path, []byte("MINTED"), false); verr != nil {
		t.Fatal(verr)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 — this is a bearer token", info.Mode().Perm())
	}
}

func TestTheMintedKubeconfigReplacesAnExistingFileWholly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kubeconfig")
	if err := os.WriteFile(path, []byte("PREVIOUS CREDENTIAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomically(path, []byte("MINTED"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "MINTED" {
		t.Errorf("content = %q, want the new credential and nothing of the old", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// 0644 was the mode going in: the replacement must impose its own, or a
	// credential inherits whatever the file it replaced happened to allow.
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 regardless of what the file had before", info.Mode().Perm())
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("a temporary file holding credential bytes was left behind: %s", e.Name())
		}
	}
}

// The other half of "wholly old or wholly new", and the half that is the
// reason for the change: when the write cannot happen at all, what was there
// before has to survive intact. os.WriteFile fails this by construction — it
// truncates first, so the previous credential is already gone by the time the
// error is returned.
//
// The failure is forced by making the *directory* unwritable, which is what
// stops CreateTemp rather than the write itself, so this exercises the
// earliest failure point rather than the most convenient one.
func TestAFailedWriteLeavesThePreviousCredentialIntact(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: nothing is permission-denied")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "kubeconfig")
	const previous = "PREVIOUS CREDENTIAL THAT MUST SURVIVE"
	if err := os.WriteFile(path, []byte(previous), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if err := writeAtomically(path, []byte("MINTED"), 0o600); err == nil {
		t.Fatal("writing into an unwritable directory reported success")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != previous {
		t.Errorf("content = %q, want the previous credential untouched", got)
	}
}

// A bare ~ is a home directory, asserted here against the SDK rather than
// against a copy of the rule — and kept when the other plugins' copies of this
// test went, because of what --out holds.
//
// The rule is tested where it lives, in rta's own suite. What this says is that
// the version of it this plugin is pinned to still resolves a bare ~: the copy
// it replaced was written against builtin/cert's, which handled "~/x" and not
// "~", and `--out ~` therefore wrote a bearer token to a file literally named
// "~" in whatever directory the operator was standing in, silently, at mode
// 0600. A regression in the pinned rule puts a credential back there, so kube
// checks rather than assumes.
func TestExpandHomeResolvesABareTildeAsWellAsAPrefix(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory in this environment")
	}
	for _, c := range []struct{ in, want string }{
		{"~", home},
		{"~/", home},
		{"~/kubeconfig", filepath.Join(home, "kubeconfig")},
		{"~notme/keys", "~notme/keys"},
		{"/already/absolute", "/already/absolute"},
		{"relative/path", "relative/path"},
		{"", ""},
	} {
		if got := plugin.ExpandHome(c.in); got != c.want {
			t.Errorf("plugin.ExpandHome(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A provision that fails partway leaves objects behind, and the hint names the
// revoke that cleans them up as a call its reader can make: on the CLI a
// command line rta takes, with the namespace as the --namespace flag revoke
// declares. It once read `kube.serviceaccount.revoke x -n ns`, a capability ID
// and kubectl's -n, which the CLI refuses as an unknown command and an
// unknown shorthand. And on the cluster the objects were made on, the context it
// was given or the one that was current: a revoke without one reads whichever is
// current as it is run, which may hold a provisioned identity of the same name.
func TestAPartialProvisionNamesTheRevokeItsReaderCanRun(t *testing.T) {
	newVerbKubectl(t).fails(t, "create", "error: the server is having a bad day\n")

	for _, tc := range []struct {
		sf      plugin.Surface
		context string
		profile string
		want    string
	}{
		{plugin.SurfaceCLI, "", "", "`rta kube serviceaccount revoke agent-x --namespace team-a --context lab` cleans up whatever it left behind"},
		{plugin.SurfaceTUI, "", "", "`kube.serviceaccount.revoke name=agent-x namespace=team-a context=lab` cleans up whatever it left behind"},
		{plugin.SurfaceCLI, "prod", "", "`rta kube serviceaccount revoke agent-x --namespace team-a --context prod` cleans up"},
		{plugin.SurfaceTUI, "prod", "", "`kube.serviceaccount.revoke name=agent-x namespace=team-a context=prod` cleans up"},
		{plugin.SurfaceCLI, "prod", "ops", "`rta kube serviceaccount revoke agent-x --namespace team-a --profile ops --context prod` cleans up"},
	} {
		r := plugin.NewRequest(map[string]any{
			"name": "agent-x", "namespace": "team-a", "ttl": "1h", "grant": []string{"kube.pod.list"},
			"context": tc.context,
		}, false, false).WithProfile(tc.profile, plugin.TunnelNone).WithSurface(tc.sf)
		_, err := runServiceAccountProvision(context.Background(), r)
		var verr *view.Error
		if !errors.As(err, &verr) {
			t.Fatalf("%s: err = %v, want a refusal", tc.sf, err)
		}
		if !strings.Contains(verr.Hint, tc.want) {
			t.Errorf("%s: hint = %q, want %q in it", tc.sf, verr.Hint, tc.want)
		}
	}
}

// kubectlRecording answers every call with stdout and writes each call's
// arguments, one line a call, to the returned file.
func kubectlRecording(t *testing.T, stdout string) (logPath string) {
	t.Helper()
	dir := t.TempDir()
	body := filepath.Join(dir, "answer.json")
	logFile := filepath.Join(dir, "log")
	if err := os.WriteFile(body, []byte(stdout), 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "kubectl")
	if err := writeKubectl(script, "#!/bin/sh\necho \"$@\" >> '"+logFile+"'\ncat '"+body+"'\n"); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })
	return logFile
}

func revokeSuggest(t *testing.T) func(context.Context, plugin.Request) []string {
	t.Helper()
	f := revokeNameField(t)
	if f.Suggest == nil {
		t.Fatal("kube.serviceaccount.revoke's name suggests nothing")
	}
	return f.Suggest
}

func revokeNameField(t *testing.T) plugin.Field {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID != "kube.serviceaccount.revoke" {
			continue
		}
		for _, f := range c.Inputs {
			if f.Name == "name" {
				return f
			}
		}
	}
	t.Fatal("kube.serviceaccount.revoke declares no name input")
	return plugin.Field{}
}

const provisionedAccounts = `{"items":[
	{"metadata":{"name":"agent-b","namespace":"team-b"}},
	{"metadata":{"name":"agent-a","namespace":"team-a"}},
	{"metadata":{"name":"agent-c","namespace":"team-a"}}]}`

// A revoke is the one place a person types the name of an identity this plugin
// made, and the only names it will act on are the ones carrying provision's
// label: offering anything else would offer targets that fail. The box lists
// those, from the cluster, on a press (Live) and not on a keystroke.
func TestRevokeNameCompletesFromTheServiceAccountsProvisionMade(t *testing.T) {
	f := revokeNameField(t)
	if f.Suggest == nil || !f.Live {
		t.Fatalf("name = Suggest %v, Live %v, want a live suggestion of the provisioned ServiceAccounts", f.Suggest != nil, f.Live)
	}

	logPath := kubectlRecording(t, provisionedAccounts)
	got := f.Suggest(context.Background(), plugin.NewRequest(map[string]any{}, false, false))
	want := []string{"agent-a\tteam-a", "agent-b\tteam-b", "agent-c\tteam-a"}
	if !slices.Equal(got, want) {
		t.Errorf("suggestions = %q, want %q", got, want)
	}

	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, need := range []string{"get serviceaccounts", "-l " + provisionedByLabel + "=" + provisionedByValue, "--all-namespaces"} {
		if !strings.Contains(string(log), need) {
			t.Errorf("the read was %q, want %q in it", log, need)
		}
	}
}

// The namespace box sits after the name, but a person who filled it first, or
// a config that holds one, has said which namespace the name is in: the list
// narrows to it rather than offering the same name from a namespace they did
// not mean.
func TestRevokeNameCompletionNarrowsToTheNamespaceGiven(t *testing.T) {
	logPath := kubectlRecording(t, `{"items":[
		{"metadata":{"name":"agent-a","namespace":"team-a"}},
		{"metadata":{"name":"agent-c","namespace":"team-a"}}]}`)

	got := revokeSuggest(t)(context.Background(), plugin.NewRequest(map[string]any{"namespace": "team-a"}, false, false))
	if want := []string{"agent-a", "agent-c"}; !slices.Equal(got, want) {
		t.Errorf("suggestions = %q, want %q", got, want)
	}

	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "--namespace=team-a") || strings.Contains(string(log), "--all-namespaces") {
		t.Errorf("the read was %q, want team-a alone", log)
	}
}

// A completion that cannot answer slows nobody down and says nothing: the
// cluster refusing, and a context kubectl would take for a flag, both come
// back as no suggestions, and the second never reaches kubectl.
func TestRevokeNameCompletionIsSilentWhenItCannotAnswer(t *testing.T) {
	suggest := revokeSuggest(t)

	refusingKubectl(t, `Error from server (Forbidden): serviceaccounts is forbidden: User "u" cannot list resource "serviceaccounts"`)
	if got := suggest(context.Background(), plugin.NewRequest(map[string]any{}, false, false)); got != nil {
		t.Errorf("a refused read suggested %q", got)
	}

	logPath := kubectlRecording(t, provisionedAccounts)
	if got := suggest(context.Background(), plugin.NewRequest(map[string]any{"context": "--kubeconfig=/tmp/theirs"}, false, false)); got != nil {
		t.Errorf("an injectable context suggested %q", got)
	}
	if _, err := os.Stat(logPath); err == nil {
		t.Error("kubectl was run with an injectable context")
	}
}
