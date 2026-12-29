package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// unschedulable is a pod the scheduler found no node for, as it says so itself
// (https://kubernetes.io/docs/tasks/debug/debug-application/debug-running-pod/,
// the FailedScheduling example): kubectl calls it Pending, the word of a pod that
// is only waiting its turn.
func unschedulable(message string, since time.Duration) obj {
	return obj{"phase": "Pending", "conditions": []obj{{"type": "PodScheduled", "status": "False",
		"reason": "Unschedulable", "message": message, "lastTransitionTime": ago(since)}}}
}

const noNode = "0/2 nodes are available: 2 Insufficient cpu. preemption: 0/2 nodes are available: 2 No preemption victims found for incoming pod."

// crashLooping is a container the kubelet waits to start again, with what its last
// run left. The message of that run is the last lines of the program's own output
// (terminationMessagePolicy), which may be anything a program prints.
func crashLooping(code int, reason, output string, since time.Duration) obj {
	return obj{"phase": "Running",
		"conditions": []obj{{"type": "PodScheduled", "status": "True"},
			{"type": "Ready", "status": "False", "message": "containers with unready status: [app]", "lastTransitionTime": ago(since)}},
		"containerStatuses": []obj{{"name": "app", "ready": false, "restartCount": 41,
			"state": obj{"waiting": obj{"reason": "CrashLoopBackOff", "message": "back-off 5m0s restarting failed container=app"}},
			"lastState": obj{"terminated": obj{"reason": reason, "exitCode": code, "message": output,
				"finishedAt": ago(2 * time.Minute)}}}}}
}

func TestAPodThatIsDownSaysWhy(t *testing.T) {
	stuck := func(finalizers ...string) string {
		return jsonOf(t, obj{
			"metadata": obj{"name": "a", "namespace": "apps", "creationTimestamp": ago(5 * day),
				"deletionTimestamp": ago(3 * time.Hour), "finalizers": finalizers},
			"spec": obj{"containers": []obj{{"name": "app"}}}, "status": obj{"phase": "Running"},
		})
	}
	two := strings.Replace(podAged(t, "a", 5*day, crashLooping(1, "Error", "", time.Hour)),
		`"containers":[{"name":"app"}]`, `"containers":[{"name":"app"},{"name":"proxy"}]`, 1)
	for name, tc := range map[string]struct{ pod, want string }{
		"no node fits":              {podAged(t, "a", 5*day, unschedulable(noNode, time.Hour)), noNode},
		"a crash loop":              {podAged(t, "a", 5*day, crashLooping(137, "OOMKilled", "", time.Hour)), "last exit 137 OOMKilled, 2m ago"},
		"a crash loop, plain error": {podAged(t, "a", 5*day, crashLooping(1, "Error", "", time.Hour)), "last exit 1, 2m ago"},
		"one container of two":      {two, "app: last exit 1, 2m ago"},
		"an image that cannot be pulled": {podAged(t, "a", 5*day,
			waitingFor("Pending", "ImagePullBackOff", `Back-off pulling image "registry.example.com/cart:1.4"`)),
			`Back-off pulling image "registry.example.com/cart:1.4"`},
		// What a runtime could not run is the command line whole, where it was written as one.
		"a command that is not there": {podAged(t, "a", 5*day, waitingFor("Pending", "RunContainerError",
			`failed to create containerd task: OCI runtime create failed: runc create failed: unable to start container process: exec: "app -phunter2": executable file not found in $PATH: unknown`)),
			"the container could not be started: its command is not in its image"},
		"a hook that failed": {podAged(t, "a", 5*day, waitingFor("Running", "PostStartHookError", `command 'login -phunter2' exited with 1: hunter2`)), ""},
		// The kubelet names the hook's command first, and the runtime after it the program alone.
		"a hook that is not there": {podAged(t, "a", 5*day, waitingFor("Running", "PostStartHookError",
			`Exec lifecycle hook ([warmup --password=hunter2]) for Container "app" in Pod "a" failed - error: failed to exec in container: exec: "warmup": executable file not found in $PATH`)), ""},
		"a wait in words that are not known": {podAged(t, "a", 5*day, waitingFor("Pending", "SomethingNew", `it said hunter2`)), ""},
		"evicted":                            {podAged(t, "a", 5*day, evicted(time.Hour)), "The node was low on resource: memory."},
		"ended with an error":                {podAged(t, "a", 5*day, exited(2, time.Hour)), "exit 2"},
		"stuck on a finalizer":               {stuck("example.com/cleanup"), "waits on the finalizer example.com/cleanup"},
		"stuck on its node":                  {stuck(), "its node has not said it stopped"},
		"running and not ready": {podAged(t, "a", 5*day, obj{"phase": "Running", "conditions": []obj{{"type": "Ready",
			"status": "False", "message": "containers with unready status: [app]"}}}), "containers with unready status: [app]"},
	} {
		if got := whyOf(podFrom(t, tc.pod), time.Now()); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// What a program printed before it died is its own output, a password it was
// started with as likely as a stack trace, and is on no page: not in a table, not
// in a sentence, not in what a program reads. Nor is the command it was to be run with,
// or that of a hook, which a wait quotes.
func TestWhatAProgramPrintedBeforeItDiedIsOnNoPage(t *testing.T) {
	output := "MARKER-" + strings.ToUpper("output-of-the-program")
	c := aHealthyCluster(t)
	ended := exited(1, time.Hour)
	ended["containerStatuses"].([]obj)[0]["state"].(obj)["terminated"].(obj)["message"] = output
	c.list(t, "pods",
		podAged(t, "crash", 5*day, crashLooping(1, "Error", output, time.Hour)),
		podAged(t, "young", time.Minute, crashLooping(1, "Error", output, time.Minute)),
		podAged(t, "unstarted", 5*day, waitingFor("Pending", "RunContainerError", `unable to start container process: exec: "app `+output+`": not found`)),
		podAged(t, "hooked", 5*day, waitingFor("Pending", "PostStartHookError", "command 'x' exited with 1: "+output)),
		podAged(t, "ended", 5*day, ended))
	for _, values := range []map[string]any{{}, {"detail": true}} {
		v, err := overviewOf(t, values)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "failed") {
			t.Fatalf("the page does not name the pod that ended: %s", raw)
		}
		if strings.Contains(string(raw), output) {
			t.Errorf("the page %v holds what the program printed: %s", values, raw)
		}
	}
}

// The scheduler's word for a pod no node fits, in place of the phase, which it
// shares with one that is only being created.
func TestAPodNoNodeFitsIsUnschedulableAndNotPending(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "pods",
		podFx(t, "apps", "web-1", "Running", true, 0, "", "n1"),
		podAged(t, "web-2", 2*day, unschedulable(noNode, 50*time.Minute)))
	pairs := compactOf(t, map[string]any{})
	assertTileShape(t, pairs)
	rows := rowsOf(pairs)
	if want := "2 · Unschedulable 1 · apps/web-2"; rows["pods"] != want {
		t.Errorf("pods = %q, want %q", rows["pods"], want)
	}
	if want := "fail — 1 pod Unschedulable 50m"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	for _, p := range pairs {
		if strings.Contains(p.Value, "nodes are available") {
			t.Errorf("the tile carries the scheduler's sentence: %q", p.Value)
		}
	}

	detail, err := overviewOf(t, map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	table := sectionTable(t, detail.(view.Sections), "pods")
	for column, want := range map[string]string{"pod": "web-2", "status": "Unschedulable", "since": "50m", "why": noNode} {
		if got := cellOf(t, table, 0, column); got != want {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
	if !table.Columns[columnNamed(table.Columns, "why")].Whole {
		t.Error("a page of 80 columns cuts the reason, and the end of it is which resource is short")
	}
}

// The verdict's second fact is worth more than the time of its first, which the row
// under it says.
func TestTheVerdictGivesUpATimeBeforeItGivesUpAFact(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "nodes", nodeFx(t, "n1", "True", false, "", "v1.30.2"), lostNode(t, "worker-2", 14*time.Minute))
	c.list(t, "pods", podAged(t, "a", 2*day, unschedulable(noNode, time.Hour)), podAged(t, "b", 2*day, crashLooping(1, "Error", "", time.Hour)))
	rows := rowsOf(compactOf(t, map[string]any{}))
	if want := "fail — 1 node Unknown, 2 pods not ready"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	if !strings.Contains(rows["nodes"], "worker-2 Unknown 14m") {
		t.Errorf("nodes = %q, want since when", rows["nodes"])
	}
}

// Several pods down for one reason are named by it, and for more than one by what
// they share, which is that they are not ready.
func TestThePodsThatAreDownAreNamedByTheReasonTheyShare(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "pods", podAged(t, "a", 2*day, unschedulable(noNode, time.Hour)), podAged(t, "b", 2*day, unschedulable(noNode, time.Hour)))
	if got, want := rowsOf(compactOf(t, map[string]any{}))["status"], "fail — 2 pods Unschedulable"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	c.list(t, "pods", podAged(t, "a", 2*day, unschedulable(noNode, time.Hour)), podAged(t, "b", 2*day, crashLooping(1, "Error", "", time.Hour)))
	if got, want := rowsOf(compactOf(t, map[string]any{}))["status"], "fail — 2 pods not ready"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// lostNode is a node the control plane stopped hearing from, in the words its
// controller writes (https://kubernetes.io/docs/reference/node/node-status/#condition,
// and pkg/controller/nodelifecycle: NodeStatusUnknown).
func lostNode(t *testing.T, name string, since time.Duration) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name},
		"status": obj{"allocatable": obj{"pods": "110"}, "nodeInfo": obj{"kubeletVersion": "v1.30.2"},
			"conditions": []obj{{"type": "Ready", "status": "Unknown", "reason": "NodeStatusUnknown",
				"message": "Kubelet stopped posting node status.", "lastTransitionTime": ago(since)}}},
	})
}

func TestANodeThatIsGoneSaysSinceWhenAndWhy(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "nodes", nodeFx(t, "n1", "True", false, "", "v1.30.2"), lostNode(t, "worker-2", 14*time.Minute))
	rows := rowsOf(compactOf(t, map[string]any{}))
	if want := "2 · worker-2 Unknown 14m"; rows["nodes"] != want {
		t.Errorf("nodes = %q, want %q", rows["nodes"], want)
	}
	if want := "fail — 1 node Unknown 14m"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	detail, err := overviewOf(t, map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	secs := detail.(view.Sections)
	raw, err := json.Marshal(secs.Items[0].View)
	if err != nil {
		t.Fatal(err)
	}
	if want := "worker-2 (Unknown) 14m — Kubelet stopped posting node status."; !strings.Contains(string(raw), want) {
		t.Errorf("the page does not say %q: %s", want, raw)
	}
	if got := cellOf(t, sectionTable(t, secs, "nodes"), 1, "since"); got != "14m" {
		t.Errorf("since = %q, want 14m", got)
	}
}

// A condition's message and a waiting container's are written by whoever may update
// the object's status, and are one line of plain text on every page they are on.
func TestTheClustersOwnSentencesAreOneLineOfPlainText(t *testing.T) {
	esc, bidi := string(rune(0x1b)), string(rune(0x202e))
	dirty := "0/2 nodes" + esc + "[31m are\n\tavailable" + bidi + ": none\r"
	want := "0/2 nodes[31m are available: none"
	if got := oneLine(dirty); got != want {
		t.Errorf("oneLine = %q, want %q", got, want)
	}
	for name, status := range map[string]obj{
		"a condition's":           unschedulable(dirty, time.Hour),
		"a waiting container's":   waitingFor("Pending", "ErrImagePull", dirty),
		"an evicted pod's":        {"phase": "Failed", "reason": "Evicted", "message": dirty},
		"a runtime's exit reason": crashLooping(1, dirty, "", time.Hour),
	} {
		got := whyOf(podFrom(t, podAged(t, "a", 5*day, status)), time.Now())
		if !strings.Contains(got, want) || strings.ContainsAny(got, esc+bidi+"\n\r\t") {
			t.Errorf("%s message = %q, want it as one plain line", name, got)
		}
	}
}

// A pod left over is a warning on the tile and is no redder on the page, and one
// that is starting has no colour there either.
func TestThePageGradesAPodAsTheVerdictDoes(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "pods",
		podAged(t, "down", 5*day, unschedulable(noNode, time.Hour)),
		podAged(t, "left", 5*day, evicted(time.Hour)),
		podAged(t, "new", time.Minute, waitingFor("Pending", "ImagePullBackOff", "")))
	v, err := runOverview(t.Context(), saReq(plugin.SurfaceCLI, false, map[string]any{"detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]view.Grade{"pods": view.GradeFail, "failed": view.GradeWarn, "starting": view.GradePlain} {
		table := sectionTable(t, v.(view.Sections), id)
		if got := table.Grade(0, columnNamed(table.Columns, "status")); got != want {
			t.Errorf("the pod of %q is graded %q, want %q", id, got, want)
		}
	}
}

// drainedNode is a node somebody took out of use and the control plane then lost, which
// is what a machine rebooting for an upgrade is.
func drainedNode(t *testing.T, name string, since time.Duration) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name},
		"spec":     obj{"unschedulable": true},
		"status": obj{"allocatable": obj{"pods": "110"}, "nodeInfo": obj{"kubeletVersion": "v1.30.2"},
			"conditions": []obj{{"type": "Ready", "status": "Unknown", "reason": "NodeStatusUnknown",
				"message": "Kubelet stopped posting node status.", "lastTransitionTime": ago(since)}}},
	})
}

// A node cordoned before it went away is maintenance somebody is doing, or began and
// never finished: worth a look, and not a machine the cluster lost.
func TestACordonedNodeThatIsAwayIsAWarning(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "nodes", nodeFx(t, "n1", "True", false, "", "v1.30.2"), drainedNode(t, "worker-2", 14*time.Minute))
	pairs := compactOf(t, map[string]any{})
	if got, want := rowsOf(pairs)["status"], "warn — 1 cordoned node Unknown 14m"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got, want := rowsOf(pairs)["nodes"], "2 · worker-2 cordoned Unknown 14m"; got != want {
		t.Errorf("nodes = %q, want %q", got, want)
	}
	if got := statusesOf(pairs)["nodes"]; got != "warn" {
		t.Errorf("nodes is graded %q, want warn", got)
	}
	cluster := detailOf(t, nil).Items[0].View.(view.KeyValue)
	if got := pairNamed(t, cluster, "nodes not ready").Status; got != "warn" {
		t.Errorf("nodes not ready is graded %q, want warn", got)
	}
	if got := cluster.Numbers["nodes_not_ready"]; got != 1 {
		t.Errorf("nodes_not_ready = %v, want it counted all the same", got)
	}
}

// Beside one the cluster lost, it is the second thing said and the lost one is the
// first, whatever the names of the two are.
func TestANodeThatWasLostIsNamedBeforeOneThatWasCordoned(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "nodes", drainedNode(t, "a-1", time.Hour), lostNode(t, "b-1", 14*time.Minute))
	pairs := compactOf(t, map[string]any{})
	if got, want := rowsOf(pairs)["status"], "fail — 1 node Unknown 14m +1"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got, want := rowsOf(pairs)["nodes"], "2 · b-1 Unknown 14m and 1 more"; got != want {
		t.Errorf("nodes = %q, want %q", got, want)
	}
	row := pairNamed(t, detailOf(t, nil).Items[0].View, "nodes not ready")
	if row.Status != view.GradeFail || !strings.HasPrefix(row.Value, "b-1 (Unknown) 14m") {
		t.Errorf("nodes not ready = %q graded %q, want the lost one first and fail", row.Value, row.Status)
	}
}
