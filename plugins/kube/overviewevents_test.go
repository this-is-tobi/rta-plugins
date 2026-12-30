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
//
// The other half is what a pod or a volume was given, quoted by whatever failed on it: a container
// runtime, the mount command, the client of a probe. There are several runtimes and each has words
// of its own, so what is let through is what is known to be the kubelet's.
func TestAnEventDoesNotCarryWhatAProgramPrintedOrWasGiven(t *testing.T) {
	const notThere, notStarted = "the container could not be started: its command is not in its image", "the container could not be started"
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
			notThere},
		"a command that could not be run, as crun says it": {"Failed", "Error: container create failed: executable file `app -phunter2` not found in $PATH: No such file or directory",
			notThere},
		"as an older runc says it": {"Failed", `Error: failed to start container "app": Error response from daemon: OCI runtime create failed: container_linux.go:348: starting container process caused "exec: \"app -phunter2\": executable file not found in $PATH": unknown`,
			notThere},
		"as Kata says it": {"Failed", `Error: failed to create containerd task: failed to create shim task: the file app -phunter2 was not found: unknown`,
			notStarted},
		"as gVisor says it": {"Failed", `Error: failed to create containerd task: OCI runtime create failed: creating container: error finding executable "app -phunter2" in PATH [/usr/bin]: no such file or directory`,
			notThere},
		"as Windows says it, with the environment": {"Failed", `Error: failed to start container "app": container app encountered an error during hcs::System::CreateProcess: failure in a Windows system call: The system cannot find the file specified. (0x2) extra info: {"CommandLine":"app.exe","Environment":{"DB":"hunter2"}}`,
			notStarted},
		"a command that may not be run": {"Failed", `Error: failed to create containerd task: OCI runtime create failed: exec: "app": permission denied: unknown`,
			"the container could not be started: permission denied"},
		"a runtime that is slow":     {"Failed", "Error: context deadline exceeded", "Error: context deadline exceeded"},
		"a Secret that is not there": {"Failed", `Error: secret "db" not found`, `Error: secret "db" not found`},
		"a key that is not there":    {"Failed", "Error: couldn't find key url in Secret shop/db", "Error: couldn't find key url in Secret shop/db"},
		"an image run as root": {"Failed", `Error: container has runAsNonRoot and image will run as root (pod: "web-1_shop(u)", container: app)`,
			`Error: container has runAsNonRoot and image will run as root (pod: "web-1_shop(u)", container: app)`},
		"a layer behind a signed address": {"Failed", `Failed to pull image "web:2": httpReadSeeker: failed open: Get "https://cdn.example.com/blob?X-Amz-Signature=hunter2": EOF`,
			`Failed to pull image "web:2": httpReadSeeker: failed open: Get "https://cdn.example.com/blob": EOF`},
		"the address of a probe": {"Unhealthy", `Readiness probe failed: Get "http://10.0.0.5:8080/health?token=hunter2": dial tcp 10.0.0.5:8080: connect: connection refused`,
			`Readiness probe failed: Get "http://10.0.0.5:8080/health": dial tcp 10.0.0.5:8080: connect: connection refused`},
		"an answer that is no HTTP": {"Unhealthy", `Liveness probe failed: Get "http://10.0.0.5:6379/": net/http: HTTP/1.x transport connection broken: malformed HTTP response "-ERR hunter2"`,
			`Liveness probe failed: Get "http://10.0.0.5:6379/": net/http: HTTP/1.x transport connection broken: malformed HTTP response`},
		"a probe with no answer": {"Unhealthy", `Liveness probe failed: Get "https://10.0.0.5:8443/live": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`,
			`Liveness probe failed: Get "https://10.0.0.5:8443/live": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`},
		"a command that says it as the kubelet does": {"Unhealthy", "Liveness probe failed: dial tcp 10.0.0.9:5432: connect: connection refused (dsn postgres://app:hunter2@db/app)",
			"Liveness probe failed: dial tcp 10.0.0.9:5432: connect: connection refused"},
		"a command that goes on for a line more": {"Unhealthy", "Liveness probe failed: Get \"http://localhost/\": EOF\nlogin hunter2", "Liveness probe failed"},
		"a probe in words that are not known":    {"Unhealthy", "the probe of app said hunter2", "a probe failed"},
		"a share that is not mounted": {"FailedMount", "MountVolume.MountDevice failed for volume \"pv1\" : mount failed: exit status 32\nMounting command: mount\nMounting arguments: -t cifs -o username=u,password=hunter2 //nas/share /var/lib/kubelet/x\nOutput: mount error(13): Permission denied\nRefer to the mount.cifs(8) manual page",
			`MountVolume.MountDevice failed for volume "pv1" : mount failed: exit status 32: mount error(13): Permission denied`},
		"a mount in words that are not known": {"FailedMount", "MountVolume.SetUp failed for volume \"pv1\" : rpc error: Mounting command: sshfs Mounting arguments: -o password=hunter2 Output: read hunter2",
			`MountVolume.SetUp failed for volume "pv1" : rpc error`},
		"an address with an account in it": {"Synced", "could not reach postgres://app:hunter2@db:5432/app?sslpassword=hunter2 yet", "could not reach postgres://db:5432/app yet"},
		"a command quoted by a controller": {"TaskRunFailed", `step build: exec: "app -phunter2": executable file not found in $PATH`, notThere},
		"an image that is not there":       {"Failed", `Failed to pull image "web:2": not found`, `Failed to pull image "web:2": not found`},
		"any other":                        {"BackOff", "Back-off restarting failed container", "Back-off restarting failed container"},
	} {
		if got := withoutOutput(eventItem{Reason: tc.reason, Message: tc.message}); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// What the API server refuses of a manifest it quotes, and whatever applied the manifest repeats
// it in an event, about a kind of its own as often as about a pod.
func TestAnEventDoesNotCarryAValueThatWasRefused(t *testing.T) {
	const db = `Database.db.example.com "db" is invalid: `
	for message, want := range map[string]string{
		db + `spec.password: Invalid value: "hunter2": should be at least 12 chars long`: db + `spec.password: Invalid value: <hidden>: should be at least 12 chars long`,
		db + `spec.mode: Unsupported value: "hunter2": supported values: "a", "b"`:       db + `spec.mode: Unsupported value: <hidden>: supported values: "a", "b"`,
		// Several errors of one apply, a value with a quote in it, and one with an error in it.
		db + `[spec.keys[1]: Duplicate value: "hun\"ter2", spec.pin: Invalid value: 2222: too short, spec.key: Required value]`:         db + `[spec.keys[1]: Duplicate value: <hidden>, spec.pin: Invalid value: <hidden>: too short, spec.key: Required value]`,
		db + `spec.a: Invalid value: "hunter2\\": no, spec.b: Invalid value: "x spec.c: Invalid value: \"hunter2\" y": no`:              db + `spec.a: Invalid value: <hidden>: no, spec.b: Invalid value: <hidden>: no`,
		`apply failed: "db is invalid: spec.a: Invalid value: \"hun\\\"ter2\\\\\": too short"`:                                          `apply failed: "db is invalid: spec.a: Invalid value: <hidden>: too short"`,
		db + `spec.ip: Invalid value: "hunter2": spec.ip in body must be of type ipv4: "hunter2"`:                                       db + `spec.ip: Invalid value: <hidden>: spec.ip in body must be of type ipv4: <hidden>`,
		`Database "admin" is invalid: spec.user: Invalid value: "admin": is taken`:                                                      `Database "admin" is invalid: spec.user: Invalid value: <hidden>: is taken`,
		db + `spec.password: Invalid value: "hunter2 and the mess`:                                                                      db + `spec.password: Invalid value: <hidden>`,
		db + `spec.password: Invalid value: hunter2 is too short`:                                                                       db + `spec.password: Invalid value: <hidden>`,
		db + `spec.password: Duplicate value: 2222`:                                                                                     db + `spec.password: Duplicate value: <hidden>`,
		db + `spec.auth: Invalid value: v1.Auth{Password:"hunter2"}: field is immutable`:                                                db + `spec.auth: Invalid value: <hidden>: field is immutable`,
		`failed to create typed patch object: .spec.containers[name="a"].env[name="P"].value: expected string, got &value.any{Value:2}`: `failed to create typed patch object: .spec.containers[name="a"].env[name="P"].value: expected string, got &<hidden>`,
		// A name is no secret, and an annotation is whatever somebody put in it.
		`[metadata.name: Invalid value: "Web": a lowercase RFC 1123 label is expected, metadata.labels: Invalid value: "a b": no]`: `[metadata.name: Invalid value: "Web": a lowercase RFC 1123 label is expected, metadata.labels: Invalid value: "a b": no]`,
		`metadata.annotations[example.com/login]: Invalid value: "hunter2": no`:                                                    `metadata.annotations[example.com/login]: Invalid value: <hidden>: no`,
		// These say nothing of what is stored.
		db + `spec: Invalid value: "object": one of a and b is needed`:                                                                                              db + `spec: Invalid value: "object": one of a and b is needed`,
		db + `spec.a: Invalid value: "string": spec.a in body must be of type integer: "string"`:                                                                    db + `spec.a: Invalid value: "string": spec.a in body must be of type integer: "string"`,
		db + `spec.a: Invalid value: "": may not be empty, spec.b: Invalid value: true: may not yet`:                                                                db + `spec.a: Invalid value: "": may not be empty, spec.b: Invalid value: true: may not yet`,
		`an error (exit status 32) occurred while running mount args: [-t cifs -o username=a,password=hunter2 //s/x /m] Output: mount error(13): Permission denied`: `an error (exit status 32): mount error(13): Permission denied`,
		// Whose words these are is not known, and the reason is among them.
		`admission webhook "p.example.com" denied the request: no team label`: `admission webhook "p.example.com" denied the request: no team label`,
	} {
		for _, kind := range []string{"Pod", "Database", ""} {
			e := eventItem{Reason: "ReconcileError", Message: message}
			e.InvolvedObject.Kind = kind
			if got := withoutOutput(e); got != want {
				t.Errorf("about a %q:\n%s\nis said as\n%s\nwant\n%s", kind, message, got, want)
			}
		}
	}
}

// The page leaves the value out for everybody, and says which call has it.
func TestTheDetailedPageSaysWhereAValueThatWasRefusedIs(t *testing.T) {
	c := aHealthyCluster(t)
	c.warnings(t, "", warningFx(t, "apps", "db", "Failed", `Error: spec.a: Invalid value: "hunter2": no`, time.Minute),
		warningFx(t, "apps", "db", "FailedCreate", `spec.a: Invalid value: "hunter2": no`, time.Minute))
	table := sectionTable(t, detailOf(t, nil), "events")
	if strings.Contains(jsonOf(t, table), "hunter2") {
		t.Errorf("the page has the value: %s", jsonOf(t, table))
	}
	if len(table.Warnings) != 1 || !table.Warnings[0].Advisory || !strings.HasPrefix(table.Warnings[0].Message, "1 event shown without ") ||
		!strings.Contains(table.Warnings[0].Hint, "rta kube event list --all-namespaces` shows it") {
		t.Errorf("warnings = %+v", table.Warnings)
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
