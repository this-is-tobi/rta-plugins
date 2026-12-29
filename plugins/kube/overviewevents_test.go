package main

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// warningFx is a Warning event as core/v1 has one
// (https://kubernetes.io/docs/reference/kubernetes-api/cluster-resources/event-v1/).
func warningFx(t *testing.T, ns, object, reason, message string, seen time.Duration) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": object + "." + reason, "namespace": ns}, "type": "Warning", "reason": reason, "message": message,
		"involvedObject": obj{"kind": "Pod", "name": object, "namespace": ns}, "count": 3,
		"firstTimestamp": ago(seen + time.Hour), "lastTimestamp": ago(seen),
	})
}

func (c *scriptedCluster) warnings(t *testing.T, namespace string, events ...string) {
	t.Helper()
	c.rawAt(t, warningsPath(namespace), events...)
}

func detailOf(t *testing.T, values map[string]any) view.Sections {
	t.Helper()
	all := map[string]any{"detail": true}
	for k, v := range values {
		all[k] = v
	}
	v, err := overviewOf(t, all)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

func pairNamed(t *testing.T, v view.View, key string) view.Pair {
	t.Helper()
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("no %q in %+v", key, v)
	return view.Pair{}
}

func TestTheDetailedPageHasTheLastWarningsNewestFirst(t *testing.T) {
	c := aHealthyCluster(t)
	events := []string{}
	for i := range 14 {
		events = append(events, warningFx(t, "apps", fmt.Sprintf("web-%02d", i), "FailedScheduling", noNode, time.Duration(20-i)*time.Minute))
	}
	c.warnings(t, "", events...)
	secs := detailOf(t, nil)
	table := sectionTable(t, secs, "events")
	if len(table.Rows) != warningsShown || table.Total != 14 {
		t.Fatalf("%d rows of %d, want the last %d of 14", len(table.Rows), table.Total, warningsShown)
	}
	if got := cellOf(t, table, 0, "object"); got != "Pod/web-13" {
		t.Errorf("the first is %q, want the one last seen", got)
	}
	if got := cellOf(t, table, 0, "message"); got != noNode || !table.Columns[columnNamed(table.Columns, "message")].Whole {
		t.Errorf("message = %q, want it whole, and drawn whole on a narrow screen", got)
	}
	if i := columnNamed(table.Columns, "type"); i >= 0 {
		t.Error("every row of a table of warnings says that it is one, and is drawn amber for it")
	}
	if got := pairNamed(t, secs.Items[0].View, "warning events"); got.Value != "14, last 7m ago" {
		t.Errorf("warning events = %q", got.Value)
	}
	if len(table.Warnings) != 0 {
		t.Errorf("a list read to its end is said to be cut: %v", table.Warnings)
	}
}

// A tile asks every minute, and the events of a cluster in trouble are the longest
// list it has: only the page asks for them, once for the cluster, filtered and cut
// by the server.
func TestOnlyTheDetailedPageAsksForTheEventsAndInOneBoundedRead(t *testing.T) {
	c := aHealthyCluster(t)
	compactOf(t, map[string]any{})
	if got := c.rawCalls(t); len(got) != 0 {
		t.Errorf("the compact page asked for %v", got)
	}
	c.warnings(t, "")
	detailOf(t, nil)
	got := c.rawCalls(t)
	if len(got) != 1 || !strings.Contains(got[0], "/api/v1/events?fieldSelector=type%3DWarning&limit=500") {
		t.Errorf("the detailed page asked for %v, want one read of 500 warnings", got)
	}
}

func TestTheEventsOfNamedNamespacesAreReadInEachOfThem(t *testing.T) {
	c := aHomelab(t)
	c.forbidClusterWide(t)
	c.warnings(t, "gitea", warningFx(t, "gitea", "gitea-0", "BackOff", "Back-off restarting failed container", time.Minute))
	c.warnings(t, "rustfs")
	secs := detailOf(t, map[string]any{"namespace": []string{"gitea", "rustfs"}})
	if got := cellOf(t, sectionTable(t, secs, "events"), 0, "object"); got != "Pod/gitea-0" {
		t.Errorf("the event is about %q, want gitea-0", got)
	}
	for _, line := range c.rawCalls(t) {
		if !strings.Contains(line, "/namespaces/") {
			t.Errorf("a read across namespaces was asked for: %q", line)
		}
	}
}

// Events are a permission of their own. A credential without it gets the page it
// got, with what is not on it said, and the refusal is no fault of the cluster's.
func TestARefusalOfTheEventsIsSaidAndNotGraded(t *testing.T) {
	c := aHealthyCluster(t)
	c.write(t, "list---raw.fail", `Error from server (Forbidden): events is forbidden: User "u" cannot list resource "events" in API group "" at the cluster scope`)
	secs := detailOf(t, nil)
	row := pairNamed(t, secs.Items[0].View, "warning events")
	if !strings.HasPrefix(row.Value, "could not be read — ") || !strings.Contains(row.Value, `cannot list resource "events"`) {
		t.Errorf("warning events = %q, want the refusal in full", row.Value)
	}
	if row.Status != view.GradePlain {
		t.Errorf("the refusal is graded %q", row.Status)
	}
	if got := pairNamed(t, secs.Items[0].View, "status").Value; got != "ok" {
		t.Errorf("status = %q, want the cluster's own", got)
	}
	for _, s := range secs.Items {
		if s.ID == "events" {
			t.Error("a table of events that could not be read")
		}
	}
}

// The server gives a list in the order of its names, so what a cut one leaves out
// may be the newest.
func TestACutListOfEventsIsNotCalledTheLastOnes(t *testing.T) {
	c := aHealthyCluster(t)
	c.write(t, "raw"+strings.ReplaceAll(warningsPath(""), "/", "_")+".json",
		`{"metadata":{"continue":"abc"},"items":[`+warningFx(t, "apps", "web-0", "BackOff", "x", time.Minute)+`]}`)
	secs := detailOf(t, nil)
	table := sectionTable(t, secs, "events")
	if len(table.Warnings) != 1 || !strings.Contains(table.Warnings[0].Message, "more warning events") {
		t.Errorf("warnings = %v, want it said that the read was cut", table.Warnings)
	}
	// The events read are not all there are, and the page has no limit to raise.
	if table.Total != 0 || table.More {
		t.Errorf("total = %d, more = %v, want neither", table.Total, table.More)
	}
	if got := pairNamed(t, secs.Items[0].View, "warning events").Value; !strings.HasPrefix(got, "over 1, ") {
		t.Errorf("warning events = %q, want it said that there are more", got)
	}
}

// The server counts what it read and not what it kept, so a page of a filtered list may
// be empty with more to come
// (https://kubernetes.io/docs/reference/kubernetes-api/common-parameters/common-parameters/#limit).
func TestACutListWithNoEventInItIsNotNone(t *testing.T) {
	c := aHealthyCluster(t)
	c.write(t, "raw"+strings.ReplaceAll(warningsPath(""), "/", "_")+".json", `{"metadata":{"continue":"abc"},"items":[]}`)
	secs := detailOf(t, nil)
	if got := pairNamed(t, secs.Items[0].View, "warning events"); !strings.HasPrefix(got.Value, "none in the part that was read") || got.Status != view.GradePlain {
		t.Errorf("warning events = %+v, want it said that the read was cut, and no grade", got)
	}
}

// What a page leaves out is one call away, and it is the call for what this page read. The
// list of events alone reads the context's own namespace, where the page read them all, or
// those it was asked for, in the cluster it was pointed at.
func TestACutListOfEventsNamesTheCallThatReadsTheRest(t *testing.T) {
	cut := func(item string) string { return `{"metadata":{"continue":"abc"},"items":[` + item + `]}` }
	event := warningFx(t, "gitea", "gitea-0", "BackOff", "x", time.Minute)
	for _, tc := range []struct {
		sf     plugin.Surface
		values map[string]any
		in     []string
		want   string
	}{
		{plugin.SurfaceCLI, nil, []string{""}, "`rta kube event list --all-namespaces` reads them all"},
		{plugin.SurfaceTUI, nil, []string{""}, "`kube.event.list all-namespaces` reads them all"},
		{plugin.SurfaceMCP, nil, []string{""}, "`kube_event_list {\"all-namespaces\":true}` reads them all"},
		{plugin.SurfaceCLI, map[string]any{"namespace": []string{"gitea", "rustfs"}, "context": "homelab"}, []string{"gitea", "rustfs"},
			"`rta kube event list --namespace gitea --namespace rustfs --context homelab` reads them all"},
	} {
		for _, item := range []string{event, ""} {
			c := aHomelab(t)
			for _, ns := range tc.in {
				c.write(t, "raw"+strings.ReplaceAll(warningsPath(ns), "/", "_")+".json", cut(item))
			}
			values := map[string]any{"detail": true}
			maps.Copy(values, tc.values)
			v, err := runOverview(context.Background(), saReq(tc.sf, false, values))
			if err != nil {
				t.Fatal(err)
			}
			secs := v.(view.Sections)
			said := pairNamed(t, secs.Items[0].View, "warning events").Value
			if item != "" {
				said = sectionTable(t, secs, "events").Warnings[0].Hint
			}
			if !strings.Contains(said, tc.want) {
				t.Errorf("on %v: %q, want %q", tc.sf, said, tc.want)
			}
		}
	}
}

// A probe that runs a command and a lifecycle hook put what the program printed in
// the event. The probes over the network say what the kubelet was answered
// (https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/).
func TestAnEventDoesNotCarryWhatAProgramPrinted(t *testing.T) {
	for name, tc := range map[string]struct{ reason, message, want string }{
		"a command": {"Unhealthy", "Liveness probe failed: cat: can't open '/tmp/healthy': No such file or directory", "Liveness probe failed"},
		"an HTTP answer": {"Unhealthy", "Readiness probe failed: HTTP probe failed with statuscode: 503",
			"Readiness probe failed: HTTP probe failed with statuscode: 503"},
		"a refused connection": {"Unhealthy", "Readiness probe failed: dial tcp 10.0.0.7:8080: connect: connection refused",
			"Readiness probe failed: dial tcp 10.0.0.7:8080: connect: connection refused"},
		"a redirect the probe did not follow": {"ProbeWarning", "Readiness probe warning: Probe terminated redirects, Response body: signed in as admin",
			"Readiness probe warning"},
		"a gRPC answer": {"Unhealthy", `Readiness probe failed: service unhealthy (responded with "NOT_SERVING")`,
			`Readiness probe failed: service unhealthy (responded with "NOT_SERVING")`},
		"a gRPC server that is not there": {"Unhealthy", `Startup probe failed: error: failed to connect service at "10.0.0.7:9000": refused`,
			`Startup probe failed: error: failed to connect service at "10.0.0.7:9000": refused`},
		"a command that hangs": {"Unhealthy", `Liveness probe failed: command timed out: "mysqladmin ping -phunter2" timed out after 1s`,
			"Liveness probe failed: command timed out"},
		"a runtime's error": {"Unhealthy", "Liveness probe errored and resulted in Unknown state: rpc error: code = Unknown desc = command error: exit status 1, stdout: hunter2, stderr: , exit code -1",
			"Liveness probe errored and resulted in Unknown state: rpc error: code = Unknown"},
		"a runtime's error, as older ones say it": {"Unhealthy", "Readiness probe errored: rpc error: code = NotFound desc = failed to exec in container: hunter2",
			"Readiness probe errored: rpc error: code = NotFound"},
		"an error with no code": {"Unhealthy", "Readiness probe errored and resulted in Failure state: hunter2 is not a port",
			"Readiness probe errored and resulted in Failure state"},
		"an error that only looks like a runtime's": {"Unhealthy", "Readiness probe errored: hunter2 desc = printed", "Readiness probe errored"},
		"a hook": {"FailedPostStartHook", `PostStartHook failed: command 'x' exited with 1: printed`, "the hook's command failed"},
		"a command that could not be run": {"Failed", `Error: failed to start container "app": OCI runtime create failed: unable to start container process: exec: "app -phunter2": stat app -phunter2: no such file or directory: unknown`,
			`Error: failed to start container "app": OCI runtime create failed: unable to start container process: the container's command could not be run`},
		"a command that could not be run, as crun says it": {"Failed", "Error: container create failed: executable file `app -phunter2` not found in $PATH: No such file or directory",
			"Error: container create failed: the container's command could not be run"},
		"an image that is not there": {"Failed", `Failed to pull image "web:2": not found`, `Failed to pull image "web:2": not found`},
		"any other":                  {"BackOff", "Back-off restarting failed container", "Back-off restarting failed container"},
	} {
		if got := withoutOutput(eventItem{Reason: tc.reason, Message: tc.message}); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// Two lines of one page had the same key, so a program that read "not ready" had
// the nodes or the pods, and could not tell which.
func TestNoTwoLinesOfTheDetailedPageHaveTheSameKey(t *testing.T) {
	c := anUnwellCluster(t)
	c.warnings(t, "", warningFx(t, "apps", "web-0", "BackOff", "x", time.Minute))
	seen := map[string]bool{}
	for _, p := range detailOf(t, nil).Items[0].View.(view.KeyValue).Pairs {
		if seen[p.Key] {
			t.Errorf("two lines are called %q", p.Key)
		}
		seen[p.Key] = true
	}
	for _, key := range []string{"nodes not ready", "pods not ready"} {
		if !seen[key] {
			t.Errorf("no line is called %q", key)
		}
	}
}
