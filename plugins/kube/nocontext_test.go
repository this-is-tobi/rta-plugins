package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A kubeconfig that exists and names no current context made every call fail
// as kube.failed with kubectl's own sentence and no hint, when the two calls
// that fix it are this plugin's own: the listing of the contexts there are,
// and the switch that makes one current. An agent is told whose the fix is
// instead, since the listing needs a grant of its own for it
// (TestAnAgentIsNeitherToldTheContextsNorSentToTheListThatNeedsAGrant).
func TestAKubeconfigWithNoCurrentContextNamesTheCallsThatFixIt(t *testing.T) {
	for _, tc := range []struct {
		surface plugin.Surface
		want    string
	}{
		{plugin.SurfaceCLI, "`rta kube context list` shows the contexts this machine has, and `rta kube context set` makes one current"},
		{plugin.SurfaceTUI, "`kube.context.list` shows the contexts this machine has, and `kube.context.set` makes one current"},
		{plugin.SurfaceMCP, "ask the operator which context to use"},
	} {
		verr := classify(context.Background(), errors.New("exit status 1"), "error: current-context is not set\n",
			[]string{"get", "nodes"}, tc.surface)
		if verr.Code != "kube.context.none" {
			t.Errorf("%s: code = %q, want kube.context.none", tc.surface, verr.Code)
		}
		if !strings.Contains(verr.Hint, tc.want) {
			t.Errorf("%s: hint = %q, want %q in it", tc.surface, verr.Hint, tc.want)
		}
	}
}

// The switch to a context leaves the name for its reader to type, bare as a
// usage line spells it, rather than quoted as a name somebody gave.
func TestTheSwitchToAContextLeavesItsNameForTheReader(t *testing.T) {
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "`rta kube context set <name>` picks one",
		plugin.SurfaceTUI: "`kube.context.set name=<name>` picks one",
	} {
		if got := pickContext(sf); got != want {
			t.Errorf("%s: %q, want %q", sf, got, want)
		}
	}
}

// With no kubeconfig at all, a current kubectl does not say so: it tries
// localhost:8080 and answers with a client-go log line about a connection
// refused. The overview put that line in its cluster row as "did not answer",
// with a hint to check the VPN, for a machine that has no cluster to be on a VPN
// for. `config view` has already answered, and lists no context: nothing is asked
// of any cluster.
func TestAnOverviewOfAMachineWithNoKubeconfigContextSaysNothingWasContacted(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "config.json", `{"kind":"Config","apiVersion":"v1","preferences":{},"clusters":null,"users":null,"contexts":null,"current-context":""}`)
	c.write(t, "get.fail", `E1018 23:21:40.718598   43556 memcache.go:381] "Couldn't get current server API group list" `+
		`err="Get \"http://localhost:8080/api?timeout=15s\": dial tcp [::1]:8080: connect: connection refused"`)

	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
		v, err := runOverview(context.Background(), saReq(sf, false, map[string]any{}))
		if err != nil {
			t.Fatal(err)
		}
		rows := keyValues(t, v)
		if want := "was never contacted — no kubeconfig context"; rows["cluster"] != want {
			t.Errorf("%s: cluster = %q, want %q", sf, rows["cluster"], want)
		}
		for _, bad := range []string{"VPN", "localhost", "memcache"} {
			if strings.Contains(rows["what to check"], bad) || strings.Contains(rows["cluster"], bad) {
				t.Errorf("%s: the page mentions %q: %v", sf, bad, rows)
			}
		}
		if sf == plugin.SurfaceMCP && !strings.Contains(rows["what to check"], "ask the operator") {
			t.Errorf("an agent is not told it is the operator's to fix: %q", rows["what to check"])
		}
		if sf == plugin.SurfaceCLI && !strings.Contains(rows["what to check"], "kubectl config get-contexts") {
			t.Errorf("a person is not told how to see the contexts: %q", rows["what to check"])
		}
	}
	if len(c.listed(t, "namespaces"))+len(c.listed(t, "pods"))+len(c.listed(t, "nodes")) != 0 {
		t.Errorf("a cluster was asked although the kubeconfig names none:\n%s", strings.Join(c.calls(t), "\n"))
	}
}

// What kubectl says when it has no cluster to ask, which is that the one it tried in its
// place, on this machine, is not there.
const nothingOnLocalhost = `E1018 23:21:40.718598   43556 memcache.go:381] "Couldn't get current server API group list" ` +
	`err="Get \"http://localhost:8080/api?timeout=15s\": dial tcp [::1]:8080: connect: connection refused"
The connection to the server localhost:8080 was refused - did you specify the right host or port?`

const twoContexts = `{"current-context":"","contexts":[{"name":"prod","context":{"cluster":"prod"}},{"name":"staging","context":{"cluster":"staging"}}],` +
	`"clusters":[{"name":"prod","cluster":{"server":"https://prod.example:6443"}},{"name":"staging","cluster":{"server":"https://staging.example:6443"}}]}`

// A kubeconfig with contexts and none of them current sends kubectl to localhost:8080 as
// one with no context does, and every list came back as a cluster that did not answer,
// with a VPN to check. What is missing is the choice of a context.
func TestAListWithNoCurrentContextSaysThatAndNotThatAClusterIsSilent(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		given        map[string]any
		code, hint   string
	}{
		{"contexts, none current", twoContexts, nil, "kube.context.none", "`rta kube context set` makes one current"},
		{"no context at all", `{"current-context":"","contexts":null}`, nil, "kube.noconfig", "KUBECONFIG names the files it reads"},
		{"a context that is there", `{"current-context":"proxy","contexts":[{"name":"proxy","context":{"cluster":"proxy"}}]}`, nil,
			"kube.unreachable", "the API server did not answer"},
		{"a context the call gives", twoContexts, map[string]any{"context": "prod"}, "kube.unreachable", "the API server did not answer"},
	} {
		c := newScriptedCluster(t)
		c.write(t, "config.json", tc.config)
		c.write(t, "get.fail", nothingOnLocalhost)
		_, err := runPodList(context.Background(), saReq(plugin.SurfaceCLI, false, tc.given))
		if verr := view.AsError(err, "kube.test.none"); err == nil || verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %+v, want %s with %q", tc.name, verr, tc.code, tc.hint)
		}
	}
}

// The page of the context in use says the same two things, where it sent the reader of a
// kubeconfig with no context at all to switch to one.
func TestTheContextInUseIsNotOneToPickWhereThereIsNone(t *testing.T) {
	for config, code := range map[string]string{
		twoContexts:                              "kube.context.none",
		`{"current-context":"","contexts":null}`: "kube.noconfig",
	} {
		c := newScriptedCluster(t)
		c.write(t, "config.json", config)
		_, err := runContextGet(context.Background(), saReq(plugin.SurfaceCLI, false, nil))
		verr := view.AsError(err, "kube.test.none")
		if err == nil || verr.Code != code {
			t.Errorf("%s: %+v, want %s", config, verr, code)
		}
		if sent := strings.Contains(verr.Hint, "rta kube context set"); sent != (code == "kube.context.none") {
			t.Errorf("%s: sent to switch to a context: %v (%q)", config, sent, verr.Hint)
		}
	}
}

// Only that address says kubectl had no cluster to ask. Any other that refused is a server
// the kubeconfig names, and the file is not read again to be told so.
func TestAServerThatRefusedIsNotPutDownToTheContext(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "config.json", twoContexts)
	c.write(t, "get.fail", "The connection to the server 10.0.0.1:6443 was refused - did you specify the right host or port?")
	_, err := runPodList(context.Background(), saReq(plugin.SurfaceCLI, false, nil))
	if verr := view.AsError(err, "kube.test.none"); err == nil || verr.Code != "kube.unreachable" {
		t.Errorf("%+v, want kube.unreachable", verr)
	}
	for _, call := range c.calls(t) {
		if strings.HasPrefix(call, "config view") {
			t.Errorf("the kubeconfig was read again: %q", c.calls(t))
		}
	}
}

// A kubectl that gives that answer to everything, reading its own file included, is asked
// for the file once: the failure of the question is not a reason to put it again.
func TestAKubectlThatFailsTheSameWayOnItsOwnFileIsNotAskedForever(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "config.fail", nothingOnLocalhost)
	c.write(t, "get.fail", nothingOnLocalhost)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := runPodList(ctx, saReq(plugin.SurfaceCLI, false, nil))
	if verr := view.AsError(err, "kube.test.none"); err == nil || verr.Code != "kube.unreachable" {
		t.Errorf("%+v, want kube.unreachable", verr)
	}
	if calls := c.calls(t); len(calls) != 2 {
		t.Errorf("kubectl was run %d times, want the list and one reading of its file", len(calls))
	}
}

func TestAnOverviewWithNoCurrentContextAsksNoCluster(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "config.json", twoContexts)
	c.write(t, "get.fail", nothingOnLocalhost)
	v, err := runOverview(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	rows := keyValues(t, v)
	if want := "was never contacted — no kubeconfig context is current"; rows["cluster"] != want {
		t.Errorf("cluster = %q, want %q", rows["cluster"], want)
	}
	if !strings.Contains(rows["what to check"], "`rta kube context set` makes one current") {
		t.Errorf("what to check = %q, want the call that makes a context current", rows["what to check"])
	}
	if n := len(c.listed(t, "namespaces")) + len(c.listed(t, "pods")) + len(c.listed(t, "nodes")); n != 0 {
		t.Errorf("a cluster was asked %d times although no context is current:\n%s", n, strings.Join(c.calls(t), "\n"))
	}

	// A context the call or the configuration names needs none to be current.
	if _, err := runOverview(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"context": "prod"})); err != nil {
		t.Fatal(err)
	}
	if n := len(c.listed(t, "namespaces")); n != 1 {
		t.Errorf("the cluster of a context that was given was asked for its namespaces %d times, want once", n)
	}
}
