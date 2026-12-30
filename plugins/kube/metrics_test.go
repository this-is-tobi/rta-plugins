package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// checkName's own char class — needed for context names shaped like
// "arn:aws:eks:..." — allows the dots and slashes a namespace embedded
// directly into a raw API path must not: this is the exact string that
// reaches nodes/proxy, the subresource rbac.go refuses to grant, if
// namespace were trusted at face value.
func TestCheckNamespaceLabelRejectsTraversal(t *testing.T) {
	bad := []string{
		"x/../../../../../api/v1/nodes/some-node/proxy",
		"../secrets",
		"prod/../../nodes",
		"prod.staging",
		"prod:staging",
	}
	for _, v := range bad {
		if verr := checkNamespaceLabel(v); verr == nil {
			t.Errorf("checkNamespaceLabel(%q) = nil, want a refusal", v)
		}
	}

	good := []string{"", "default", "prod", "kube-system", "team-a-staging"}
	for _, v := range good {
		if verr := checkNamespaceLabel(v); verr != nil {
			t.Errorf("checkNamespaceLabel(%q) = %v, want nil", v, verr)
		}
	}
}

// The second, independent layer inside getRawJSON itself: even a path
// built from a field neither checkName nor checkNamespaceLabel happened to
// validate must not reach kubectl carrying a traversal segment. Refused
// before run() is ever called, so this needs no kubectl binary on PATH.
func TestGetRawJSONRejectsPathTraversal(t *testing.T) {
	verr := getRawJSON(context.Background(), selection{},
		"/apis/metrics.k8s.io/v1beta1/namespaces/x/../../../../../api/v1/nodes/n/proxy", &struct{}{})
	if verr == nil {
		t.Fatal("a path containing .. was accepted")
	}
	if verr.Code != "kube.path.invalid" {
		t.Errorf("code = %q, want kube.path.invalid", verr.Code)
	}
}

// The end-to-end shape of the bug: an MCP-settable namespace reaching
// runMetricsPod must be refused before any path is built from it, not
// merely logged or silently truncated.
func TestMetricsPodRefusesATraversalNamespace(t *testing.T) {
	req := plugin.NewRequest(map[string]any{"namespace": "x/../../../../../api/v1/nodes/n/proxy"}, false, false)
	_, err := runMetricsPod(context.Background(), req)
	ve := view.AsError(err, "x")
	if ve == nil || ve.Code != "kube.name.invalid" {
		t.Fatalf("err = %v, want kube.name.invalid", err)
	}
}

func TestCPUCores(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0.5, "500m"},
		{0.05, "50m"},
		{1, "1.00"},
		{2.5, "2.50"},
	}
	for _, c := range cases {
		if got := cpuCores(c.in); got != c.want {
			t.Errorf("cpuCores(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

// The command a missing metrics-server is checked with is asked of the context
// the call read: bare it asks the context of the shell it is pasted into.
func TestTheApiservicesCheckAMissingMetricsServerOffersAsksTheContextTheCallRead(t *testing.T) {
	script := filepath.Join(t.TempDir(), "kubectl")
	if err := writeKubectl(script, "#!/bin/sh\necho 'Error from server (NotFound): not found' >&2\nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })

	const kubeContext = "arn:aws:eks:eu-west-3:1234:cluster/prod"
	verr := getRawJSON(context.Background(), selection{Context: kubeContext}, "/apis/metrics.k8s.io/v1beta1/nodes", &struct{}{})
	want := "`kubectl " + plugin.ShellWord("--context="+kubeContext) + " get apiservices`"
	if verr == nil || !strings.Contains(verr.Hint, want) {
		t.Errorf("error = %+v, want a hint naming %s", verr, want)
	}
}

func TestRawArgs(t *testing.T) {
	got := rawArgs(selection{Context: "kind-lab"}, "/apis/metrics.k8s.io/v1beta1/nodes")
	want := []string{"get", "--raw", "/apis/metrics.k8s.io/v1beta1/nodes",
		"--request-timeout=" + requestTimeout, "--context=kind-lab"}
	if len(got) != len(want) {
		t.Fatalf("rawArgs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("rawArgs[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	// No --namespace, no --all-namespaces, ever — --raw does not understand
	// them, and rawArgs' whole reason to exist rather than reusing
	// selection.args is not emitting them.
	//
	// Checked as two selections rather than one carrying both, because
	// selectionOf refuses that combination: a single case asserting about a
	// state no caller can produce would look like coverage and be none.
	for _, s := range []selection{{AllNS: true}, {Namespace: "prod"}} {
		got = rawArgs(s, "/apis/metrics.k8s.io/v1beta1/pods")
		for _, a := range got {
			if a == "--all-namespaces" || a == "--namespace=prod" {
				t.Errorf("rawArgs leaked a resource-listing flag into a --raw call: %v", got)
			}
		}
	}
}

// A limit is a container's own: it is throttled or killed at that one, whatever
// the others beside it have left. A pod's use is its containers' summed, and its
// percentage is that of the container closest to its limit. The use of the whole
// pod was read against the sum of the limits in spec.containers, so a native
// sidecar, which is written among the init containers, or a container without a
// limit added use that no limit answered for: 234% of a pod that was well.
func TestAPodIsAsCloseToItsLimitAsItsClosestContainer(t *testing.T) {
	c := newScriptedCluster(t)
	const app, proxy = "app", "proxy"
	used := func(name, appCPU, appMemory, proxyCPU, proxyMemory string) string {
		return jsonOf(t, obj{"metadata": obj{"name": name, "namespace": "prod"}, "containers": []obj{
			{"name": app, "usage": obj{"cpu": appCPU, "memory": appMemory}},
			{"name": proxy, "usage": obj{"cpu": proxyCPU, "memory": proxyMemory}}}})
	}
	limited := func(name string, limits obj) obj {
		return obj{"name": name, "resources": obj{"limits": limits}}
	}
	pod := func(name string, spec obj) string {
		return jsonOf(t, obj{"metadata": obj{"name": name, "namespace": "prod"}, "spec": spec})
	}
	sidecar := limited(proxy, obj{"memory": "1Gi"})
	sidecar["restartPolicy"] = "Always"
	c.rawAt(t, metricsRoot+"/namespaces/prod/pods",
		used("app-close", "450m", "96Mi", "10m", "32Mi"),
		used("native-sidecar", "570m", "400Mi", "0", "900Mi"),
		used("app-without-limit", "570m", "400Mi", "0", "512Mi"),
		used("no-limit", "100m", "10Mi", "0", "10Mi"),
		used("idle", "0", "0", "0", "0"))
	c.write(t, "list-pods.json", `{"items":[`+strings.Join([]string{
		pod("app-close", obj{"containers": []obj{limited(app, obj{"cpu": "500m", "memory": "192Mi"}), limited(proxy, obj{"cpu": "1", "memory": "1Gi"})}}),
		pod("native-sidecar", obj{"containers": []obj{limited(app, obj{"memory": "512Mi"})}, "initContainers": []obj{sidecar}}),
		pod("app-without-limit", obj{"containers": []obj{{"name": app}, limited(proxy, obj{"memory": "1Gi"})}}),
		pod("no-limit", obj{"containers": []obj{{"name": app}, {"name": proxy}}}),
		pod("idle", obj{"containers": []obj{limited(app, obj{"cpu": "1", "memory": "1Gi"})}}),
	}, ",")+`]}`)

	table := metricsPodOf(t, map[string]any{"namespace": "prod"})
	want := [][]string{
		{"native-sidecar", "570m", "", "1.3 GiB", "87%"},
		{"app-close", "460m", "90%", "128.0 MiB", "50%"},
		{"app-without-limit", "570m", "", "912.0 MiB", "50%"},
		{"idle", "0m", "0%", "0 B", "0%"},
		{"no-limit", "100m", "", "20.0 MiB", ""},
	}
	if !reflect.DeepEqual(table.Rows, want) {
		t.Errorf("rows =\n%q, want\n%q", table.Rows, want)
	}
	if len(table.Warnings) != 0 {
		t.Errorf("warnings = %+v, want none", table.Warnings)
	}
}

// Without the limits a pod has no percentage, and so has one that has no limit.
// The page says which it is: the column was blank for a role that may read the
// metrics and not the pods, as if nothing in the namespace had a limit.
func TestLimitsThatCouldNotBeReadAreSaid(t *testing.T) {
	c := newScriptedCluster(t)
	c.rawAt(t, metricsRoot+"/namespaces/prod/pods", podUsageFx(t, "prod", "api", "100m", "490Mi"), podUsageFx(t, "prod", "web", "1m", "1Mi"))
	c.write(t, "list-pods.fail", "Error from server (Forbidden): pods is forbidden")
	table := metricsPodOf(t, map[string]any{"namespace": "prod"})
	if len(table.Rows) != 2 || table.Rows[0][3] != "490.0 MiB" || table.Rows[0][4] != "" {
		t.Errorf("rows = %q, want the use of both pods and no percentage", table.Rows)
	}
	if len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.limits.unreadable" ||
		!strings.Contains(table.Warnings[0].Message, "2 pods") || !strings.Contains(table.Warnings[0].Message, "forbidden") {
		t.Errorf("warnings = %+v, want one that says the limits of 2 pods could not be read and why", table.Warnings)
	}
}

// A node's percentages are of what it can allocate, which is read from the node:
// a role that may read the metrics and not the nodes was shown two blank columns.
func TestNodesThatCouldNotBeReadAreSaid(t *testing.T) {
	c := newScriptedCluster(t)
	c.rawAt(t, metricsRoot+"/nodes", `{"metadata":{"name":"worker-1"},"usage":{"cpu":"250m","memory":"1Gi"}}`)
	c.write(t, "list-nodes.fail", "Error from server (Forbidden): nodes is forbidden")
	v, err := runMetricsNode(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	if want := [][]string{{"worker-1", "250m", "", "1.0 GiB", ""}}; !reflect.DeepEqual(table.Rows, want) {
		t.Errorf("rows = %q, want %q", table.Rows, want)
	}
	if len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.allocatable.unreadable" ||
		!strings.Contains(table.Warnings[0].Message, "1 node could not be read") || !strings.Contains(table.Warnings[0].Message, "forbidden") {
		t.Errorf("warnings = %+v, want one that says what the node can allocate could not be read and why", table.Warnings)
	}
}

// kubectl's real words for a cluster without metrics-server are the API
// server's 404, an answer: they are kube.notfound, which is what carries the
// metrics-server hint, and never a cluster that did not answer.
func TestTheServerCouldNotFindTheResourceIsNotFoundAndNotUnreachable(t *testing.T) {
	script := filepath.Join(t.TempDir(), "kubectl")
	if err := writeKubectl(script, "#!/bin/sh\necho 'Error from server (NotFound): the server could not find the requested resource' >&2\nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = script
	t.Cleanup(func() { kubectlBin = orig })
	verr := getRawJSON(context.Background(), selection{}, "/apis/metrics.k8s.io/v1beta1/nodes", &struct{}{})
	if verr == nil || verr.Code != "kube.notfound" || !strings.Contains(verr.Hint, "metrics-server") {
		t.Errorf("a cluster without metrics-server = %+v, want kube.notfound with the metrics-server hint", verr)
	}
}

// What kubectl starts, a credential helper of the kubeconfig, can outlive it and keep the pipe it was given. The
// answer is kubectl's, which has ended, and is not waited for past that.
func TestAHelperLeftRunningDoesNotHoldTheAnswer(t *testing.T) {
	script := filepath.Join(t.TempDir(), "kubectl")
	orig, delay := kubectlBin, waitDelay
	kubectlBin, waitDelay = script, 300*time.Millisecond
	t.Cleanup(func() { kubectlBin, waitDelay = orig, delay })
	for ends, want := range map[string]string{"echo '{\"kind\":\"NodeList\"}'": "", "echo 'Error from server (NotFound): not found' >&2; exit 1": "kube.notfound"} {
		if err := writeKubectl(script, "#!/bin/sh\n/bin/sleep 8 &\n"+ends+"\n"); err != nil {
			t.Fatal(err)
		}
		var got struct{ Kind string }
		began := time.Now()
		verr := getRawJSON(context.Background(), selection{}, "/api/v1/nodes", &got)
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%s: waited %s for what kubectl left running", ends, took)
		}
		if want == "" && (verr != nil || got.Kind != "NodeList") || want != "" && (verr == nil || verr.Code != want) {
			t.Errorf("%s: %+v, %+v", ends, got, verr)
		}
	}
}
