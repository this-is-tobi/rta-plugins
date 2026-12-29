package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const nodeUsagePath = metricsRoot + "/nodes/n1"

// aNode sets the node n1, Ready for three days with 4 cores and 8 GiB to give, but for what
// spec and status say.
func (c *scriptedCluster) aNode(t *testing.T, spec, status obj) {
	t.Helper()
	whole := obj{
		"capacity": obj{"cpu": "4", "memory": "16Gi", "pods": "110"}, "allocatable": obj{"cpu": "4", "memory": "8Gi", "pods": "20"},
		"conditions": []obj{{"type": "MemoryPressure", "status": "False", "message": "kubelet has sufficient memory available"},
			{"type": "Ready", "status": "True", "reason": "KubeletReady", "message": "kubelet is posting ready status", "lastTransitionTime": threeDaysAgo()}},
		"addresses": []obj{{"type": "InternalIP", "address": "10.0.0.1"}, {"type": "Hostname", "address": "n1"}},
		"nodeInfo":  obj{"kubeletVersion": "v1.33.1", "containerRuntimeVersion": "containerd://2.1.0", "osImage": "Debian 13", "kernelVersion": "6.12", "architecture": "arm64"},
	}
	maps.Copy(whole, status)
	c.write(t, "list-node.json", jsonOf(t, obj{
		"metadata": obj{"name": "n1", "creationTimestamp": threeDaysAgo(), "annotations": obj{"note": "hunter2"},
			"labels": obj{"node-role.kubernetes.io/worker": "", "node-role.kubernetes.io/etcd": "", "topology.kubernetes.io/zone": "eu-1a", "node.kubernetes.io/instance-type": "m7", "join": "hunter2"}},
		"spec": spec, "status": whole}))
}

// nodePodFx is a pod that serves and asks for this much of its node.
func nodePodFx(t *testing.T, ns, name, cpu, memory string) string {
	t.Helper()
	requests := obj{}
	for resource, amount := range map[string]string{"cpu": cpu, "memory": memory} {
		if amount != "" {
			requests[resource] = amount
		}
	}
	return jsonOf(t, obj{"metadata": obj{"name": name, "namespace": ns, "creationTimestamp": threeDaysAgo()},
		"spec":   obj{"nodeName": "n1", "containers": []obj{{"name": "app", "resources": obj{"requests": requests}}}},
		"status": obj{"phase": "Running", "containerStatuses": []obj{{"name": "app", "ready": true, "state": obj{"running": obj{}}}}}})
}

func nodeShown(t *testing.T, sf plugin.Surface, values map[string]any) view.Sections {
	t.Helper()
	all := map[string]any{"name": "n1"}
	maps.Copy(all, values)
	v, err := runNodeShow(context.Background(), saReq(sf, false, all))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

func linesOf(table view.Table) []string {
	var out []string
	for _, row := range table.Rows {
		out = append(out, strings.Join(row, "|"))
	}
	return out
}

func TestANodeIsShownWithWhatItHasLeftToGive(t *testing.T) {
	c := newScriptedCluster(t)
	c.aNode(t, obj{}, obj{})
	down := jsonOf(t, obj{"metadata": obj{"name": "web-1", "namespace": "shop", "creationTimestamp": threeDaysAgo()}, "spec": obj{"nodeName": "n1", "containers": []obj{{"name": "app"}}},
		"status": obj{"phase": "Running", "conditions": []obj{{"type": "Ready", "status": "False", "lastTransitionTime": ago(5 * time.Minute)}},
			"containerStatuses": []obj{{"name": "app", "restartCount": 7, "state": obj{"waiting": obj{"reason": "ErrImagePull", "message": "no such image"}}}}}})
	c.list(t, "pods", nodePodFx(t, "shop", "api", "500m", "1Gi"), nodePodFx(t, "lab", "cache", "100m", "4Gi"), nodePodFx(t, "lab", "bare", "", ""), nodePodFx(t, "lab", "burst", "250m", ""), down)
	c.write(t, "raw"+strings.ReplaceAll(nodeUsagePath, "/", "_")+".json", `{"usage":{"cpu":"3600m","memory":"2Gi"}}`)
	c.listIn(t, "events", "default",
		jsonOf(t, obj{"type": "Warning", "reason": "FreeDiskSpaceFailed", "message": "no room", "lastTimestamp": ago(time.Hour), "involvedObject": obj{"kind": "Node", "name": "n1"}}),
		jsonOf(t, obj{"type": "Warning", "reason": "SystemOOM", "message": "victim process: java", "lastTimestamp": ago(time.Minute), "involvedObject": obj{"kind": "Node", "name": "n1"}}))
	page := nodeShown(t, plugin.SurfaceCLI, nil)
	if ids, want := sectionIDs(page), []string{"node", "resources", "notready", "pods", "events"}; !slices.Equal(ids, want) {
		t.Fatalf("sections = %v, want %v", ids, want)
	}
	want := map[string]string{"status": "Ready", "since": "3d", "node": "n1", "pods": "5, 1 not ready", "roles": "etcd, worker", "zone": "eu-1a", "instance type": "m7",
		"version": "v1.33.1", "runtime": "containerd://2.1.0", "os": "Debian 13, 6.12, arm64", "addresses": "InternalIP 10.0.0.1, Hostname n1", "age": "3d"}
	if card := cardOf(t, page); !maps.Equal(card, want) {
		t.Errorf("the card is %q, want %q", card, want)
	}
	if first := page.Items[0].View.(view.KeyValue).Pairs[0]; first.Key != view.StatusKey || gradeOn(t, page, "status") != view.GradeOK {
		t.Errorf("the page opens on %+v, want the verdict", first)
	}
	resources := sectionTable(t, page, "resources")
	if got, want := linesOf(resources), []string{"cpu|4.00|4.00|850m|21%|3.60|90%", "memory|16.0 GiB|8.0 GiB|5.0 GiB|62%|2.0 GiB|25%", "pods|110|20|5|25%||"}; !slices.Equal(got, want) {
		t.Errorf("the resources are %q, want %q", got, want)
	}
	if len(resources.Warnings) != 0 {
		t.Errorf("a page that is whole warns of %+v", resources.Warnings)
	}
	if got, want := linesOf(sectionTable(t, page, "pods")), []string{"lab|cache|Running|100m|2%|4.0 GiB|50%", "shop|api|Running|500m|12%|1.0 GiB|12%", "lab|burst|Running|250m|6%||"}; !slices.Equal(got, want) {
		t.Errorf("the pods are %q, want the ones that ask for something, by their larger share: %q", got, want)
	}
	notReady := sectionTable(t, page, "notready")
	if len(notReady.Rows) != 1 || cellOf(t, notReady, 0, "pod") != "web-1" || cellOf(t, notReady, 0, "why") != "no such image" || cellOf(t, notReady, 0, "since") != "5m" {
		t.Errorf("the pods not ready are %q, want web-1 and why", linesOf(notReady))
	}
	if events := sectionTable(t, page, "events"); len(events.Rows) != 2 || cellOf(t, events, 0, "reason") != "SystemOOM" {
		t.Errorf("the events are %q, want both, the last one first", linesOf(events))
	}
	calls := kubectlCalls(t, c)
	if len(calls) != 4 {
		t.Errorf("%d calls, want four: %q", len(calls), calls)
	}
	for _, want := range []string{"get node -o json n1 --request-timeout=15s",
		"get pods -o json --field-selector=spec.nodeName=n1,status.phase!=Succeeded,status.phase!=Failed --request-timeout=15s --all-namespaces",
		"get events -o json --field-selector=involvedObject.kind=Node,involvedObject.name=n1,type=Warning --request-timeout=15s --namespace=default",
		"get --raw " + nodeUsagePath + " --request-timeout=15s"} {
		if !slices.Contains(calls, want) {
			t.Errorf("%q was not asked: %q", want, calls)
		}
	}
}

// What the scheduler counts for a pod, by the cases it tells apart.
func TestAPodIsCountedForWhatTheSchedulerHoldsForIt(t *testing.T) {
	asks := func(cpu string) string { return `"resources":{"requests":{"cpu":"` + cpu + `"}}` }
	for _, tc := range []struct {
		why, spec string
		want      float64
	}{
		{"its containers together", `"containers":[{` + asks("100m") + `},{` + asks("1") + `},{}]`, 1.1},
		{"an init container that asks for more", `"initContainers":[{` + asks("2") + `},{` + asks("1500m") + `}],"containers":[{` + asks("1") + `}]`, 2},
		{"one that asks for less", `"initContainers":[{` + asks("500m") + `}],"containers":[{` + asks("1") + `}]`, 1},
		{"a sidecar that asks for more than its containers", `"initContainers":[{"restartPolicy":"Always",` + asks("1") + `}],"containers":[{` + asks("100m") + `}]`, 1.1},
		{"a sidecar beside its containers", `"initContainers":[{"restartPolicy":"Always",` + asks("500m") + `}],"containers":[{` + asks("1") + `}]`, 1.5},
		{"a sidecar beside the init container after it", `"initContainers":[{"restartPolicy":"Always",` + asks("500m") + `},{` + asks("2") + `}],"containers":[{` + asks("1") + `}]`, 2.5},
		{"the pod as a whole", asks("3") + `,"containers":[{` + asks("1") + `}]`, 3},
		{"what its runtime takes", `"overhead":{"cpu":"250m"},"containers":[{` + asks("1") + `}]`, 1.25},
		{"nothing", `"containers":[{}]`, 0},
	} {
		var pod placedPod
		if err := json.Unmarshal([]byte(`{"spec":{`+tc.spec+`}}`), &pod); err != nil {
			t.Fatal(err)
		}
		if got := pod.requested("cpu"); got-tc.want > 1e-9 || tc.want-got > 1e-9 {
			t.Errorf("%s: %v cores, want %v", tc.why, got, tc.want)
		}
	}
}

func TestANodeThatIsNotWellSaysWhyAndSinceWhen(t *testing.T) {
	ready := func(status, message string) obj {
		return obj{"type": "Ready", "status": status, "reason": "R", "message": message, "lastTransitionTime": ago(20 * time.Minute)}
	}
	cordon := []obj{{"key": cordonTaint, "effect": "NoSchedule", "timeAdded": ago(2 * time.Hour)}, {"key": "gpu", "value": "a100", "effect": "NoExecute", "timeAdded": ago(5 * time.Hour)}}
	pressed := obj{"type": "DiskPressure", "status": "True", "reason": "KubeletHasDiskPressure", "message": "kubelet has disk pressure", "lastTransitionTime": ago(time.Hour)}
	for _, tc := range []struct {
		why        string
		spec       obj
		conditions []obj
		card       map[string]string
		grades     map[string]view.Grade
		conds      []string
		taints     []string
	}{
		{"its kubelet is silent", nil, []obj{ready("Unknown", "Kubelet stopped posting node status."), {"type": "MemoryPressure", "status": "Unknown", "message": "Kubelet stopped posting node status."}},
			map[string]string{"status": "Unknown", "why": "Kubelet stopped posting node status.", "since": "20m", "pressure": ""}, map[string]view.Grade{"status": view.GradeOf("Unknown")}, nil, nil},
		{"its kubelet has a fault", nil, []obj{ready("False", "container runtime is down")},
			map[string]string{"status": "NotReady", "why": "container runtime is down"}, map[string]view.Grade{"status": view.GradeFail}, nil, nil},
		{"it is Ready and out of disk", nil, []obj{ready("True", "kubelet is posting ready status"), pressed, {"type": "KernelDeadlock", "status": "False"}},
			map[string]string{"status": "Ready", "why": "", "pressure": "DiskPressure"}, map[string]view.Grade{"status": view.GradeOK, "pressure": view.GradeWarn},
			[]string{"DiskPressure|1h|KubeletHasDiskPressure|kubelet has disk pressure"}, nil},
		{"somebody cordoned it", obj{"unschedulable": true, "taints": cordon}, []obj{ready("True", "")},
			map[string]string{"status": "Ready,SchedulingDisabled", "cordoned": "since 2h, no new pod is put on it"}, map[string]view.Grade{"status": view.GradePlain}, nil,
			[]string{cordonTaint + "|NoSchedule|2h", "gpu=a100|NoExecute|5h"}},
		{"it is gone after somebody cordoned it", obj{"unschedulable": true}, []obj{ready("Unknown", "silent")},
			map[string]string{"status": "Unknown,SchedulingDisabled", "why": "silent", "cordoned": "no new pod is put on it"}, map[string]view.Grade{"status": view.GradeWarn}, nil, nil},
	} {
		t.Run(tc.why, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.aNode(t, tc.spec, obj{"conditions": tc.conditions})
			page := nodeShown(t, plugin.SurfaceCLI, nil)
			card := cardOf(t, page)
			for key, want := range tc.card {
				if card[key] != want {
					t.Errorf("%s = %q, want %q", key, card[key], want)
				}
			}
			for key, want := range tc.grades {
				if got := gradeOn(t, page, key); got != want {
					t.Errorf("%s is graded %q, want %q", key, got, want)
				}
			}
			for id, want := range map[string][]string{"conditions": tc.conds, "taints": tc.taints} {
				if has := slices.Contains(sectionIDs(page), id); has != (want != nil) {
					t.Errorf("sections = %v, want %s: %v", sectionIDs(page), id, want != nil)
				} else if has && !slices.Equal(linesOf(sectionTable(t, page, id)), want) {
					t.Errorf("the %s are %q, want %q", id, linesOf(sectionTable(t, page, id)), want)
				}
			}
		})
	}
}

// A cluster without metrics-server is an ordinary one, and a credential that may not ask it is
// not: neither has a column of figures nobody read.
func TestANodeWithoutItsUsageSaysWhyAndHasNoColumnForIt(t *testing.T) {
	for _, tc := range []struct {
		why, stderr, code, hint string
		advisory                bool
	}{
		{"metrics-server is not there", "Error from server (NotFound): the server could not find the requested resource", "kube.node.usage", "metrics-server add-on is not installed", true},
		{"it has no figure of the node", `Error from server (NotFound): nodes.metrics.k8s.io "n1" not found`, "kube.node.usage", "has no figure of this node", true},
		{"the credential may not", `Error from server (Forbidden): nodes.metrics.k8s.io "n1" is forbidden: User "u" cannot get resource "nodes" in API group "metrics.k8s.io" at the cluster scope`,
			"kube.part.unreadable", "the rest of the page is whole", false},
	} {
		c := newScriptedCluster(t)
		c.aNode(t, obj{}, obj{})
		c.list(t, "pods", nodePodFx(t, "shop", "api", "2", "1Gi"))
		c.write(t, "raw"+strings.ReplaceAll(nodeUsagePath, "/", "_")+".fail", tc.stderr)
		page := nodeShown(t, plugin.SurfaceCLI, nil)
		table := sectionTable(t, page, "resources")
		if columnNamed(table.Columns, "used") >= 0 || columnNamed(table.Columns, "used %") >= 0 || cellOf(t, table, 0, "requested %") != "50%" {
			t.Errorf("%s: %+v, want what is requested and no column of what is used", tc.why, table)
		}
		if len(table.Warnings) != 1 || table.Warnings[0].Code != tc.code || !strings.Contains(table.Warnings[0].Hint, tc.hint) || table.Warnings[0].Advisory != tc.advisory {
			t.Errorf("%s: warnings = %+v, want %s with %q, advisory %v", tc.why, table.Warnings, tc.code, tc.hint, tc.advisory)
		}
	}
}

func TestAPartOfANodeThatMayNotBeReadSaysSoInItsPlace(t *testing.T) {
	for resource, ns := range map[string]string{"pods": "", "events": "default"} {
		c := newScriptedCluster(t)
		c.aNode(t, obj{}, obj{})
		c.list(t, "pods", nodePodFx(t, "shop", "api", "2", "1Gi"))
		name := "list-" + strings.TrimSuffix(resource+"."+ns, ".") + ".fail"
		c.write(t, name, forbiddenIn(resource, "default"))
		page := nodeShown(t, plugin.SurfaceCLI, nil)
		table := sectionTable(t, page, resource)
		if len(table.Rows) != 0 || len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.part.unreadable" || !strings.Contains(table.Warnings[0].Message, "forbidden") {
			t.Errorf("%s = %+v, want that it could not be read", resource, table)
		}
		requested := columnNamed(sectionTable(t, page, "resources").Columns, "requested")
		if said := cardOf(t, page)["pods"]; (requested >= 0) != (resource != "pods") || (said != "") != (resource != "pods") {
			t.Errorf("with the %s refused the pods are %q and what they request is column %d", resource, said, requested)
		}
		c.write(t, name, serverUnauthorized)
		_, err := runNodeShow(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"name": "n1"}))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kube.auth.failed" {
			t.Errorf("%s: err = %v, want the credential refused", resource, err)
		}
	}
}

func TestANodeOfManyPodsHasTheTenThatAskForTheMost(t *testing.T) {
	c := newScriptedCluster(t)
	c.aNode(t, obj{}, obj{"conditions": []obj{{"type": "Ready", "status": "Unknown"}}})
	var pods []string
	for i := range 14 {
		pods = append(pods, nodePodFx(t, "shop", fmt.Sprintf("web-%02d", i), fmt.Sprintf("%dm", 100+i), ""))
		pods = append(pods, jsonOf(t, obj{"metadata": obj{"name": fmt.Sprintf("lost-%02d", i), "namespace": "shop", "creationTimestamp": threeDaysAgo()},
			"status": obj{"phase": "Running", "reason": podNodeLost}}))
	}
	// One made a minute ago is starting, and is no fault.
	pods = append(pods, jsonOf(t, obj{"metadata": obj{"name": "a-new", "namespace": "shop", "creationTimestamp": ago(time.Minute)}, "status": obj{"phase": "Pending"}}))
	c.list(t, "pods", pods...)
	page := nodeShown(t, plugin.SurfaceCLI, nil)
	table, lost := sectionTable(t, page, "pods"), sectionTable(t, page, "notready")
	if len(table.Rows) != 10 || table.Total != 14 || cellOf(t, table, 0, "pod") != "web-13" {
		t.Errorf("%d rows of %d: %q", len(table.Rows), table.Total, linesOf(table))
	}
	if len(lost.Rows) != 10 || lost.Total != 14 || cardOf(t, page)["pods"] != "29, 14 not ready" {
		t.Errorf("%d rows of %d not ready, and the card says %q", len(lost.Rows), lost.Total, cardOf(t, page)["pods"])
	}
}

// A connection fenced to a namespace is shown the pods of that one, and what the node has left
// is of all of them all the same.
func TestThePodsOfANodeAreThoseOfTheNamespacesNamed(t *testing.T) {
	c := newScriptedCluster(t)
	c.aNode(t, obj{}, obj{})
	lost := func(ns string) string {
		return jsonOf(t, obj{"metadata": obj{"name": ns + "-lost", "namespace": ns, "creationTimestamp": threeDaysAgo()}, "status": obj{"phase": "Unknown"}})
	}
	c.list(t, "pods", nodePodFx(t, "shop", "shop-api", "1", ""), nodePodFx(t, "payments", "payments-api", "1", ""), lost("shop"), lost("payments"))
	page := nodeShown(t, plugin.SurfaceMCP, map[string]any{"namespace": []any{"shop"}})
	if said := jsonOf(t, page); strings.Contains(said, "payments") || !strings.Contains(said, "shop-api") || !strings.Contains(said, "shop-lost") {
		t.Errorf("the page is %s, want the pods of shop and no other", said)
	}
	for _, s := range page.Items {
		if (s.ID == "pods" || s.ID == "notready") && !strings.HasSuffix(s.Title, " in namespace shop") {
			t.Errorf("%q does not say whose pods they are", s.Title)
		}
	}
	if got := cellOf(t, sectionTable(t, page, "resources"), 0, "requested"); got != "2.00" {
		t.Errorf("%s cores requested, want what every pod asks for", got)
	}
}

func TestANodeShowsNothingSomebodyPutOnItNorItsPodsAreGiven(t *testing.T) {
	const kept, esc = "hunter2", "\x1b[2J\n"
	c := newScriptedCluster(t)
	c.aNode(t, obj{"taints": []obj{{"key": "k" + esc, "value": "v" + esc, "effect": "e" + esc}}}, obj{
		"conditions": []obj{{"type": "Ready", "status": "False", "message": "m" + esc}, {"type": "Odd" + esc, "status": "True", "reason": "r" + esc, "message": "m" + esc}},
		"nodeInfo":   obj{"osImage": "os" + esc, "containerRuntimeVersion": "r" + esc}, "addresses": []obj{{"type": "t" + esc, "address": "a" + esc}}})
	c.list(t, "pods", jsonOf(t, obj{"metadata": obj{"name": "web-1", "namespace": "shop", "annotations": obj{"note": kept}, "creationTimestamp": threeDaysAgo()},
		"spec":   obj{"containers": []obj{{"name": "app", "command": []string{kept}, "env": []obj{{"name": "PASSWORD", "value": kept}}, "resources": obj{"requests": obj{"cpu": "1"}}}}},
		"status": obj{"phase": "Running", "containerStatuses": []obj{{"name": "app", "state": obj{"terminated": obj{"exitCode": 1, "message": kept}}}}}}))
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
		page := nodeShown(t, sf, nil)
		if ids, want := sectionIDs(page), []string{"node", "resources", "conditions", "taints", "notready", "pods"}; !slices.Equal(ids, want) {
			t.Fatalf("sections = %v, want %v", ids, want)
		}
		said := jsonOf(t, page)
		if strings.Contains(said, kept) {
			t.Errorf("on %v the page holds what was put on the node or given to a pod: %s", sf, said)
		}
		if strings.Contains(said, `\u001b`) || strings.Contains(said, `\n`) {
			t.Errorf("on %v the page holds what the terminal would act on: %s", sf, said)
		}
	}
}

func TestANodeIsAskedForByNothingButAName(t *testing.T) {
	c := newScriptedCluster(t)
	for _, tc := range []struct {
		values      map[string]any
		code, input string
	}{
		{map[string]any{"name": "--kubeconfig=/tmp/mine"}, "kube.name.invalid", "name"},
		{map[string]any{"name": "n1,metadata.namespace=x"}, "kube.name.invalid", "name"},
		{map[string]any{"name": "n1/proxy/logs"}, "kube.name.invalid", "name"},
		{map[string]any{"name": "secret/web-tls"}, "kube.name.invalid", "name"},
		{map[string]any{"name": ""}, "kube.name.empty", "name"},
		{map[string]any{"name": "n1", "namespace": []string{"-A"}}, "kube.name.invalid", "namespace"},
		{map[string]any{"name": "n1", "context": "--as=admin"}, "kube.name.invalid", "context"},
	} {
		_, err := runNodeShow(context.Background(), saReq(plugin.SurfaceMCP, false, tc.values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != tc.code || verr.Input != tc.input {
			t.Errorf("%v: err = %+v, want %s on %s", tc.values, verr, tc.code, tc.input)
		}
	}
	if calls := c.calls(t); len(calls) != 0 {
		t.Errorf("kubectl was run for a name that was refused: %q", calls)
	}
	c.write(t, "list-node.fail", `Error from server (NotFound): nodes "n9" not found`)
	_, err := runNodeShow(context.Background(), saReq(plugin.SurfaceMCP, false, map[string]any{"name": "n9"}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "kube.node.unknown" || verr.Input != "name" || !strings.Contains(verr.Hint, "kube_node_list") {
		t.Errorf("err = %+v, want that there is none and what lists them", verr)
	}
	if calls := kubectlCalls(t, c); len(calls) != 1 {
		t.Errorf("a node that is not there was asked about further: %q", calls)
	}
}

func TestANodeIsShownFromItsRowAndItsPodsFromTheirs(t *testing.T) {
	row := plugin.Action{Key: "enter", Label: "show", Target: "kube.node.show", Source: plugin.ActionRow, Bare: true, Seed: map[string]string{"name": "node"}}
	if got := capabilityNamed(t, "kube.node.list").Actions; !reflect.DeepEqual(got, []plugin.Action{row}) {
		t.Errorf("the keys of kube.node.list are %+v, want %+v", got, row)
	}
	row.Section = "nodes"
	if got := capabilityNamed(t, "kube.overview").Actions; !slices.ContainsFunc(got, func(a plugin.Action) bool { return reflect.DeepEqual(a, row) }) {
		t.Errorf("the keys of the overview are %+v, want %+v among them", got, row)
	}
	keys := capabilityNamed(t, "kube.node.show").Actions
	for _, section := range []string{"pods", "notready"} {
		for key, target := range map[string]string{"enter": "kube.pod.show", "L": "kube.log.get"} {
			if !slices.ContainsFunc(keys, func(a plugin.Action) bool {
				return a.Key == key && a.Target == target && a.Section == section && a.Source == plugin.ActionRow && a.Bare &&
					maps.Equal(a.Seed, map[string]string{"pod": "pod", "namespace": "namespace"})
			}) {
				t.Errorf("no key %s to %s on a row of %s: %+v", key, target, section, keys)
			}
		}
	}
	for name, columns := range map[string][]view.Column{"pods": (&nodePage{}).podTable().Columns, "notready": (&nodePage{}).notReadyTable().Columns} {
		if columnNamed(columns, "pod") < 0 || columnNamed(columns, "namespace") < 0 {
			t.Errorf("a row of %s does not say which pod it is: %+v", name, columns)
		}
	}
	if columnNamed(nodeTable(nil).Columns, "node") < 0 {
		t.Error("a row of the list does not say which node it is")
	}
}

func TestANodeIsCompletedWithItsStatus(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, "nodes", nodeFx(t, "n2", "True", false, "", "v1.33.1"), nodeFx(t, "n1", "Unknown", true, "", "v1.33.1"))
	name := inputOf(capabilityNamed(t, "kube.node.show"), "name")
	if !name.Live || !name.Required || !name.Positional {
		t.Errorf("the name is %+v, want it given by its place and completed at a press alone", name)
	}
	if got, want := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, nil)), []string{"n1\tUnknown,SchedulingDisabled", "n2\tReady"}; !slices.Equal(got, want) {
		t.Errorf("it offers %q, want %q", got, want)
	}
	if got := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, map[string]any{"context": "-x"})); len(got) != 0 {
		t.Errorf("a context that is none offers %q", got)
	}
	c.write(t, "list-nodes.fail", forbiddenIn("nodes", "x"))
	if got := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, nil)); len(got) != 0 {
		t.Errorf("a cluster that refuses the list offers %q", got)
	}
}
