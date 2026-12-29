package main

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

var webDeployment = map[string]any{"name": "web", "namespace": "shop"}

func restart(t *testing.T, sf plugin.Surface, dryRun bool, values map[string]any) (view.View, error) {
	t.Helper()
	return runRolloutRestart(context.Background(), asked(t, "kube.rollout.restart", sf, dryRun, values))
}

const (
	webServing = `{"metadata":{"name":"web","namespace":"shop"},"spec":{"replicas":3,"strategy":{"type":"RollingUpdate",` +
		`"rollingUpdate":{"maxUnavailable":"25%","maxSurge":1}}},"status":{"readyReplicas":2}}`
	dbServing = `{"spec":{"replicas":3,"updateStrategy":{"type":"RollingUpdate","rollingUpdate":{"partition":0}}},"status":{"readyReplicas":3}}`
)

// A restart is a write for which an agent needs a grant, and what the grant names is the
// namespace: the same workload in staging and in production has one name. It is no call a client
// may repeat on its own, since each one replaces every pod again.
func TestARestartIsBehindAGrantOnItsNamespace(t *testing.T) {
	c := capabilityNamed(t, "kube.rollout.restart")
	if c.Safety != plugin.Write || !c.NeedsGrant || c.Idempotent || c.Scope != "namespace" || !c.Flash {
		t.Errorf("safety %v, needs a grant %v, idempotent %v, scope %q, flash %v, want a write behind a grant on the namespace that may not be repeated",
			c.Safety, c.NeedsGrant, c.Idempotent, c.Scope, c.Flash)
	}
	namesItsOneNamespace(t, c, map[string]any{"name": "web"})
	if kind := inputOf(c, "kind"); kind.Default != "deployment" || !slices.Equal(kind.Options, []string{"deployment", "statefulset", "daemonset"}) {
		t.Errorf("the kind is %+v, want a deployment, or one of the two others that have a rollout", kind)
	}
	if len(c.Agent) > 350 {
		t.Errorf("every agent is sent %d characters of it at each session: %s", len(c.Agent), c.Agent)
	}
}

func TestARestartIsOfANameAlone(t *testing.T) {
	for _, tc := range []struct {
		input, value, code string
	}{
		{"name", "--all", "kube.name.invalid"},
		{"name", "-l", "kube.name.invalid"},
		{"name", "statefulset/db", "kube.name.invalid"},
		{"name", "web db", "kube.name.invalid"},
		{"name", " ", "kube.name.empty"},
		{"kind", "--kubeconfig=/tmp/theirs", "kube.rollout.kind"},
		{"kind", "pod", "kube.rollout.kind"},
		{"namespace", "-A", "kube.name.invalid"},
		{"namespace", "\t", "kube.namespace.empty"},
	} {
		k := newVerbKubectl(t)
		for _, dryRun := range []bool{false, true} {
			_, err := restart(t, plugin.SurfaceMCP, dryRun, with(webDeployment, tc.input, tc.value))
			if err == nil {
				t.Fatalf("%s %q was taken", tc.input, tc.value)
			}
			if verr := asViewError(t, err); verr.Code != tc.code || verr.Input != tc.input {
				t.Errorf("%s %q: %s on %q, want %s", tc.input, tc.value, verr.Code, verr.Input, tc.code)
			}
		}
		if calls := k.calls(t); len(calls) != 0 {
			t.Errorf("%s %q reached kubectl: %q", tc.input, tc.value, calls)
		}
	}
}

// The workload is read and then restarted, both in the namespace and on the context the call
// names, and the answer says what was asked for, how the pods go, and which call shows it.
func TestARestartIsAskedForAndSaysWhereToWatchIt(t *testing.T) {
	const at = " --request-timeout=15s --context=homelab --namespace=shop"
	for _, tc := range []struct {
		kind, found    string
		pods, how, see string
	}{
		{"deployment", webServing, "2/3 ready", "a few at a time (RollingUpdate, maxUnavailable 25%, maxSurge 1)",
			"`rta kube deployment list --namespace shop --context homelab` shows how many of its pods are up to date"},
		{"statefulset", dbServing, "3/3 ready", "one at a time, from the last (RollingUpdate)",
			"`rta kube pod list --namespace shop --context homelab` shows how old each of its pods is"},
		{"daemonset", `{"spec":{"updateStrategy":{"type":"RollingUpdate","rollingUpdate":{"maxUnavailable":1,"maxSurge":0}}},` +
			`"status":{"desiredNumberScheduled":5,"numberReady":4}}`, "4/5 ready", "a few at a time (RollingUpdate, maxUnavailable 1, maxSurge 0)",
			"`rta kube pod list --namespace shop --context homelab` shows"},
	} {
		k := newVerbKubectl(t).says(t, "get", tc.found).says(t, "rollout", "restarted\n")
		v, err := restart(t, plugin.SurfaceCLI, false, with(webDeployment, "kind", tc.kind, "context", "homelab"))
		if err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
		calls := k.onTheCluster(t)
		if want := []string{"get " + tc.kind + "/web -o json" + at, "rollout restart " + tc.kind + "/web" + at}; !slices.Equal(calls, want) {
			t.Errorf("%s: kubectl was asked\n%s\nwant\n%s", tc.kind, strings.Join(calls, "\n"), strings.Join(want, "\n"))
		}
		got := rowsOf(v.(view.KeyValue).Pairs)
		if got["restarted"] != tc.kind+" shop/web" || got["on"] != "context homelab" || !strings.HasPrefix(got["pods"], tc.pods) || got["how"] != tc.how || !strings.Contains(got["watch it"], tc.see) {
			t.Errorf("%s: the receipt is %q", tc.kind, got)
		}
	}
}

// The dry run is what a person says yes to: which workload, on which cluster, how it stands and
// how its pods go. It reads the workload and changes nothing.
func TestTheDryRunOfARestartSaysHowThePodsGo(t *testing.T) {
	for _, tc := range []struct {
		name, kind, found, want string
	}{
		{"a rolling update", "deployment", webServing,
			"would replace the pods of deployment shop/web on context lab, 2/3 ready: a few at a time (RollingUpdate, maxUnavailable 25%, maxSurge 1)"},
		{"all at once", "deployment", `{"spec":{"replicas":2,"strategy":{"type":"Recreate"}},"status":{"readyReplicas":2}}`,
			"2/2 ready: every one of them stops before a new one starts (Recreate)"},
		{"a part of them", "statefulset", `{"spec":{"replicas":3,"updateStrategy":{"type":"RollingUpdate","rollingUpdate":{"partition":2}}},"status":{"readyReplicas":3}}`,
			"3/3 ready: only the last 1 of them, one at a time, from the last (RollingUpdate, partition 2)"},
		{"one replica nobody wrote down", "deployment", `{"spec":{"strategy":{"type":"RollingUpdate"}},"status":{"readyReplicas":1}}`,
			"1/1 ready: a few at a time (RollingUpdate)"},
	} {
		k := newVerbKubectl(t).says(t, "get", tc.found)
		v, err := restart(t, plugin.SurfaceCLI, true, with(webDeployment, "kind", tc.kind))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := v.(view.Text).Body; !strings.HasSuffix(got, tc.want) {
			t.Errorf("%s: got\n%s\nwant\n%s", tc.name, got, tc.want)
		}
		if calls := k.called(t, "rollout"); len(calls) != 0 {
			t.Errorf("%s: a dry run restarted it: %q", tc.name, calls)
		}
	}
}

// The workload that is looked at is the one that is restarted, on the cluster that was current as
// the call began, and which that is can be read before it and after it: somebody who made another
// context current in between, or since the dry run, has two workloads of one name.
func TestARestartIsOfOneClusterAndNamesIt(t *testing.T) {
	for current, want := range map[string]struct{ on, flag string }{
		"prod": {"context prod", " --context=prod "},
		"":     {"the cluster kubectl reaches with no context current", ""},
	} {
		k := newVerbKubectl(t).current(t, current).says(t, "get", webServing).says(t, "rollout", "restarted\n")
		v, err := restart(t, plugin.SurfaceMCP, true, webDeployment)
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Text).Body; !strings.Contains(got, "deployment shop/web on "+want.on+", 2/3 ready") {
			t.Errorf("with %q current the dry run says %q, want it on %s", current, got, want.on)
		}
		v, err = restart(t, plugin.SurfaceMCP, false, webDeployment)
		if err != nil {
			t.Fatal(err)
		}
		if got := rowsOf(v.(view.KeyValue).Pairs); got["on"] != want.on {
			t.Errorf("with %q current the receipt is %q, want it on %s", current, got, want.on)
		}
		calls := k.onTheCluster(t)
		if len(calls) != 3 {
			t.Errorf("the cluster was asked %q, want the workload twice and the restart", calls)
		}
		for _, call := range calls {
			if want.flag == "" && strings.Contains(call, "--context") || !strings.Contains(call+" ", want.flag) {
				t.Errorf("with %q current kubectl was asked %q", current, call)
			}
		}
	}

	k := newVerbKubectl(t).current(t, "gone").says(t, "get", webServing)
	_, err := restart(t, plugin.SurfaceCLI, false, webDeployment)
	if verr := asViewError(t, err); verr.Code != "kube.context.unknown" || len(k.onTheCluster(t)) != 0 {
		t.Errorf("a current context that is not there: %+v after %q", verr, k.calls(t))
	}
}

// A restart that would replace no pod is not made, and the dry run says the same: kubectl marks
// an OnDelete workload and one behind its partition and says "restarted", and nothing comes.
func TestARestartThatReplacesNothingIsNotMade(t *testing.T) {
	for _, tc := range []struct {
		name, kind, found   string
		code, message, hint string
	}{
		{"a paused deployment", "deployment", `{"spec":{"replicas":2,"paused":true,"strategy":{"type":"RollingUpdate"}}}`,
			"kube.rollout.paused", "deployment shop/web is paused", "`kubectl --context=homelab rollout resume deployment/web --namespace=shop` resumes it"},
		{"pods that are replaced when they are deleted", "statefulset", `{"spec":{"replicas":2,"updateStrategy":{"type":"OnDelete"}}}`,
			"kube.rollout.ondelete", "replaces a pod only once it is deleted (its strategy is OnDelete)", "delete its pods with kubectl, one at a time"},
		{"and those of a daemonset", "daemonset", `{"spec":{"updateStrategy":{"type":"OnDelete"}},"status":{"desiredNumberScheduled":2}}`,
			"kube.rollout.ondelete", "daemonset shop/web replaces a pod only once it is deleted", "delete its pods with kubectl, one at a time"},
		{"a partition in front of every pod", "statefulset", `{"spec":{"replicas":2,"updateStrategy":{"type":"RollingUpdate","rollingUpdate":{"partition":2}}}}`,
			"kube.rollout.partition", "holds the first 2 pods back from an update and has 2 pods", "spec.updateStrategy.rollingUpdate.partition"},
	} {
		for _, dryRun := range []bool{false, true} {
			k := newVerbKubectl(t).says(t, "get", tc.found)
			_, err := restart(t, plugin.SurfaceCLI, dryRun, with(webDeployment, "kind", tc.kind, "context", "homelab"))
			if err == nil {
				t.Fatalf("%s: it was restarted", tc.name)
			}
			if verr := asViewError(t, err); verr.Code != tc.code || !strings.Contains(verr.Message, tc.message) || !strings.Contains(verr.Hint, tc.hint) {
				t.Errorf("%s: %s\n  %s\n  %s", tc.name, verr.Code, verr.Message, verr.Hint)
			}
			if calls := k.called(t, "rollout"); len(calls) != 0 {
				t.Errorf("%s: kubectl was asked to restart it: %q", tc.name, calls)
			}
		}
	}

	// No pods is no failure: what was asked of them holds of none.
	for kind, found := range map[string]string{
		"deployment":  `{"spec":{"replicas":0,"paused":true}}`,
		"statefulset": `{"spec":{"replicas":0,"updateStrategy":{"type":"OnDelete"}}}`,
		"daemonset":   `{"spec":{"updateStrategy":{"type":"RollingUpdate"}},"status":{"desiredNumberScheduled":0}}`,
	} {
		k := newVerbKubectl(t).says(t, "get", found)
		v, err := restart(t, plugin.SurfaceCLI, false, with(webDeployment, "kind", kind))
		if err != nil {
			t.Fatalf("%s of none: %v", kind, err)
		}
		if got, want := v.(view.Text).Body, kind+" shop/web has no pod to replace: it asks for none, and was left as it is"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if calls := k.called(t, "rollout"); len(calls) != 0 {
			t.Errorf("%s of none was restarted: %q", kind, calls)
		}
	}
}

// Each failure is said for whoever can act on it.
func TestARestartThatFailsSaysWhoCanActOnIt(t *testing.T) {
	forbidden := func(verb string) string {
		return `deployments.apps "web" is forbidden: User "system:serviceaccount:ops:rta" cannot ` + verb +
			` resource "deployments" in API group "apps" in the namespace "shop"`
	}
	for _, tc := range []struct {
		name          string
		k             func() verbKubectl
		kind          string
		code, input   string
		message, hint string
	}{
		{name: "may not read it", kind: "deployment", k: func() verbKubectl {
			return newVerbKubectl(t).fails(t, "get", "Error from server (Forbidden): "+forbidden("get"))
		}, code: "kube.denied", message: `cannot get resource "deployments"`, hint: "needs `get` on `deployments` in namespace shop"},
		{name: "may not change it", kind: "deployment", k: func() verbKubectl {
			return newVerbKubectl(t).says(t, "get", webServing).fails(t, "rollout", "error: failed to patch: "+forbidden("patch"))
		}, code: "kube.denied", message: `cannot patch resource "deployments"`, hint: "needs `patch` on `deployments` in namespace shop, which whoever administers the cluster"},
		{name: "a deployment that is not there", kind: "deployment", k: func() verbKubectl {
			return newVerbKubectl(t).fails(t, "get", `Error from server (NotFound): deployments.apps "web" not found`)
		}, code: "kube.rollout.notfound", input: "name", message: `no deployment named "web" in namespace "shop"`,
			hint: `kube_deployment_list {"namespace":["shop"]}` + "` lists the ones there are, and the \"kind\" argument says it is a statefulset or a daemonset"},
		{name: "a daemonset that is not there", kind: "daemonset", k: func() verbKubectl {
			return newVerbKubectl(t).fails(t, "get", `Error from server (NotFound): daemonsets.apps "web" not found`)
		}, code: "kube.rollout.notfound", input: "name", message: `no daemonset named "web" in namespace "shop"`, hint: "kube_pod_list"},
	} {
		tc.k()
		_, err := restart(t, plugin.SurfaceMCP, false, with(webDeployment, "kind", tc.kind))
		if err == nil {
			t.Fatalf("%s: it was restarted", tc.name)
		}
		if verr := asViewError(t, err); verr.Code != tc.code || verr.Input != tc.input || !strings.Contains(verr.Message, tc.message) || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %s on %q\n  %s\n  %s", tc.name, verr.Code, verr.Input, verr.Message, verr.Hint)
		}
	}
}

// A restart whose answer is lost may have been taken, and made again it is a second one. The API
// server and the transport have many words for that, so whatever is not known for a refusal is
// held to be it, a word nobody here has seen among them.
func TestARestartWithNoAnswerIsLookedAtBeforeItIsMadeAgain(t *testing.T) {
	const patch = `error: failed to patch: Patch "https://10.0.0.1:6443/apis/apps/v1/namespaces/shop/deployments/web?fieldManager=kubectl-rollout": `
	for name, stderr := range map[string]string{
		"the API server ran out of time": "error: failed to patch: the server was unable to return a response in the time allotted, but may still be processing the request (patch deployments.apps web)",
		"and says it with its reason":    "Error from server (Timeout): the server was unable to return a response in the time allotted, but may still be processing the request (patch deployments.apps web)",
		"its store did":                  "error: failed to patch: etcdserver: request timed out",
		"kubectl did":                    patch + "context deadline exceeded (Client.Timeout exceeded while awaiting headers)",
		"a closed connection":            patch + "EOF",
		"one closed half way":            patch + "unexpected EOF",
		"one that was lost":              patch + "http2: client connection lost",
		"one that was reset":             patch + "read tcp 10.0.0.2:51234->10.0.0.1:6443: read: connection reset by peer",
		"no connection":                  "Unable to connect to the server: net/http: TLS handshake timeout",
		"words of a server to come":      "error: failed to patch: the frobnicator went away",
	} {
		newVerbKubectl(t).says(t, "get", webServing).fails(t, "rollout", stderr)
		_, err := restart(t, plugin.SurfaceMCP, false, webDeployment)
		if err == nil {
			t.Fatalf("%s: it was restarted", name)
		}
		if verr := asViewError(t, err); !strings.Contains(verr.Hint, "it may have been taken: look before asking again — `kube_deployment_list {\"namespace\":[\"shop\"]}`") {
			t.Errorf("%s: %s: %s\n  %s", name, verr.Code, verr.Message, verr.Hint)
		}
	}
}

// A refusal is an answer, and nothing was restarted. The one of a policy is not the identity
// lacking a permission, whatever the policy says, nor is a webhook that is down a restart that may
// have been taken, whose words are those of a connection that was refused.
func TestARestartTheClusterRefusesSaysWhatRefusedIt(t *testing.T) {
	for _, tc := range []struct {
		name, stderr        string
		code, message, hint string
	}{
		{"a policy of the API server", `error: failed to patch: deployments.apps "web" is forbidden: ValidatingAdmissionPolicy 'freeze' with binding 'freeze' denied request: you cannot patch resource "deployments" on a Friday`,
			"kube.rollout.policy", "the cluster's own policy refused to restart deployment shop/web: ", "nothing was restarted: whoever keeps that policy"},
		{"a webhook", `error: failed to patch: admission webhook "freeze.example.com" denied the request: a restart is not allowed during the freeze`,
			"kube.rollout.policy", "a restart is not allowed during the freeze", "nothing was restarted: whoever keeps that policy"},
		{"a webhook that is down", `error: failed to patch: Internal error occurred: failed calling webhook "freeze.example.com": failed to call webhook: Post "https://freeze.ops.svc:443/validate": dial tcp 10.0.0.9:443: connect: connection refused`,
			"kube.rollout.policy", "could not ask one of its admission webhooks, so it refused to restart deployment shop/web: ", "nothing was restarted: the webhook has to answer"},
		{"a webhook that is slow", `error: failed to patch: Internal error occurred: failed calling webhook "freeze.example.com": failed to call webhook: Post "https://freeze.ops.svc:443/validate?timeout=10s": context deadline exceeded`,
			"kube.rollout.policy", "could not ask one of its admission webhooks", "nothing was restarted: the webhook has to answer"},
		{"a proxy in front of the cluster", `Error from server (Forbidden): <html><title>403 Forbidden</title></html>`,
			"kube.denied", "403 Forbidden", "nothing was restarted — that is not said to be for want of a permission"},
		{"an object that is not valid", `error: failed to patch: Deployment.apps "web" is invalid: spec.template.spec.containers[0].image: Required value`,
			"kube.failed", "is invalid", ""},
	} {
		newVerbKubectl(t).says(t, "get", webServing).fails(t, "rollout", tc.stderr)
		_, err := restart(t, plugin.SurfaceMCP, false, webDeployment)
		if err == nil {
			t.Fatalf("%s: it was restarted", tc.name)
		}
		verr := asViewError(t, err)
		if verr.Code != tc.code || !strings.Contains(verr.Message, tc.message) || !strings.HasPrefix(verr.Hint, tc.hint) || tc.hint == "" && verr.Hint != "" {
			t.Errorf("%s: %s\n  %s\n  %s", tc.name, verr.Code, verr.Message, verr.Hint)
		}
	}
}

func TestAWorkloadIsCompletedByItsKind(t *testing.T) {
	c := newScriptedCluster(t)
	c.listIn(t, "deployments", "shop", depFx(t, "shop", "web", 2, 2))
	c.listIn(t, "statefulsets", "shop", depFx(t, "shop", "db", 2, 2))
	name := inputOf(capabilityNamed(t, "kube.rollout.restart"), "name")
	if !name.Live || !name.Required || !name.Positional {
		t.Errorf("the name is %+v, want it given by its place, and completed at a press alone", name)
	}
	for kind, want := range map[string]string{"": "web", "deployment": "web", "statefulset": "db", "--raw": "web"} {
		values := map[string]any{"namespace": "shop", "kind": kind}
		if got := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, values)); !slices.Equal(got, []string{want}) {
			t.Errorf("the kind %q offers %q, want %q", kind, got, want)
		}
	}
}

// A deployment is restarted from its row once the line that asks has been answered, in the
// namespace of the row, which is on it however the deployments were listed.
func TestADeploymentIsRestartedFromItsRow(t *testing.T) {
	want := []plugin.Action{{Key: "R", Label: "restart", Target: "kube.rollout.restart", Source: plugin.ActionRow, Confirm: true,
		Seed: map[string]string{"name": "deployment", "namespace": "namespace"}}}
	if got := capabilityNamed(t, "kube.deployment.list").Actions; !reflect.DeepEqual(got, want) {
		t.Fatalf("kube.deployment.list actions = %+v, want %+v", got, want)
	}
	c := newScriptedCluster(t)
	c.list(t, "deployments", depFx(t, "shop", "web", 2, 2))
	for _, values := range []map[string]any{{"namespace": []string{"shop"}}, nil, {"all-namespaces": true}} {
		v, err := runDeploymentList(context.Background(), saReq(plugin.SurfaceTUI, false, values))
		if err != nil {
			t.Fatal(err)
		}
		table := v.(view.Table)
		row := map[string]string{}
		for i, col := range table.Columns {
			row[col.Name] = table.Rows[0][i]
		}
		if row["deployment"] != "web" || row["namespace"] != "shop" || row["ready"] != "2/2" {
			t.Errorf("%v: the row is %v, want the deployment and its namespace", values, row)
		}
	}
}
