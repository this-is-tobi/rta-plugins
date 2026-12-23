package main

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }

// podAged is a pod as the API gives one, created that long ago, with the status it
// is given.
func podAged(t *testing.T, name string, old time.Duration, status obj) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name, "namespace": "apps", "creationTimestamp": ago(old)},
		"spec":     obj{"nodeName": "n1", "containers": []obj{{"name": "app"}}},
		"status":   status,
	})
}

// waitingFor is the status of a pod whose container the kubelet has not started,
// as the API documents it (ContainerStateWaiting: a reason and a message).
func waitingFor(phase, reason, message string) obj {
	return obj{"phase": phase,
		"conditions": []obj{{"type": "PodScheduled", "status": "True"}, {"type": "Ready", "status": "False", "reason": "ContainersNotReady"}},
		"containerStatuses": []obj{{"name": "app", "ready": false,
			"state": obj{"waiting": obj{"reason": reason, "message": message}}}}}
}

// evicted is what the kubelet leaves of a pod it evicted, which has no container
// status of its own (https://kubernetes.io/docs/concepts/scheduling-eviction/node-pressure-eviction/).
func evicted(when time.Duration) obj {
	return obj{"phase": "Failed", "reason": "Evicted", "message": "The node was low on resource: memory.",
		"conditions": []obj{{"type": "DisruptionTarget", "status": "True", "reason": "TerminationByKubelet",
			"lastTransitionTime": ago(when)}}}
}

func exited(code int, when time.Duration) obj {
	return obj{"phase": "Failed", "containerStatuses": []obj{{"name": "app", "ready": false,
		"state": obj{"terminated": obj{"reason": "Error", "exitCode": code, "finishedAt": ago(when)}}}}}
}

func TestAPodThatIsNotServingIsNotAlwaysAFault(t *testing.T) {
	pulling := waitingFor("Pending", "ContainerCreating", "")
	for name, tc := range map[string]struct {
		pod  string
		want standing
	}{
		"starting, just inside the wait": {podAged(t, "a", 14*time.Minute, pulling), podStarting},
		"starting, just past it":         {podAged(t, "a", 15*time.Minute, pulling), podDown},
		"crash-looping since a minute": {podAged(t, "a", time.Minute,
			waitingFor("Running", "CrashLoopBackOff", "back-off 40s restarting failed container")), podStarting},
		"unknown, however young": {podAged(t, "a", time.Minute, obj{"phase": "Unknown"}), podDown},
		"on a node that is lost": {podAged(t, "a", time.Minute, obj{"phase": "Running", "reason": podNodeLost}), podDown},
		"held by a scheduling gate for a week": {podAged(t, "a", 7*day, obj{"phase": "Pending",
			"conditions": []obj{{"type": "PodScheduled", "status": "False", "reason": podSchedulingGated}}}), podGated},
		"evicted a month ago": {podAged(t, "a", 40*day, evicted(30*day)), podFailed},
		"ended a minute ago":  {podAged(t, "a", 2*time.Minute, exited(1, time.Minute)), podFailed},
		"a Job that finished": {podFx(t, "apps", "a", "Succeeded", false, 0, "", "n1"), podFine},
		"no age to go by":     {podFx(t, "apps", "a", "Pending", false, 0, "ContainerCreating", ""), podDown},
	} {
		if got := standingOf(podFrom(t, tc.pod), time.Now()); got != tc.want {
			t.Errorf("%s: standing %d, want %d", name, got, tc.want)
		}
	}
}

// A pod being removed is leaving as it was asked to, containers stopped or not,
// until the time it was given is over.
func TestAPodLeavingInsideItsGraceIsNotAFault(t *testing.T) {
	leaving := func(gone time.Duration) podItem {
		p := podFrom(t, podAged(t, "a", 30*day, waitingFor("Running", "", "")))
		at := time.Now().Add(gone)
		p.Metadata.DeletionTimestamp = &at
		return p
	}
	if got := standingOf(leaving(20*time.Second), time.Now()); got != podFine {
		t.Errorf("inside its grace: standing %d, want %d", got, podFine)
	}
	if got := standingOf(leaving(-time.Minute), time.Now()); got != podDown {
		t.Errorf("past it: standing %d, want %d", got, podDown)
	}
}

// A rollout in progress is a page that says so and grades nothing: a tile that goes
// red at every deploy is one nobody reads the day a deploy fails.
func TestARolloutInProgressIsSaidAndNotGraded(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "pods",
		podFx(t, "apps", "web-1", "Running", true, 0, "", "n1"),
		podAged(t, "web-2", 2*time.Minute, waitingFor("Pending", "ContainerCreating", "")))
	c.list(t, "deployments", rollingFx(t, "web", 2, 1, "ReplicaSetUpdated"))
	rows := rowsOf(compactOf(t, map[string]any{}))
	for key, want := range map[string]string{
		"status": "ok", "pods": "2 · 1 starting", "deployments": "1 · 1 rolling out: apps/web 1/2",
	} {
		if rows[key] != want {
			t.Errorf("%s = %q, want %q", key, rows[key], want)
		}
	}

	detail, err := overviewOf(t, map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	secs := detail.(view.Sections)
	if got := cellOf(t, sectionTable(t, secs, "starting"), 0, "pod"); got != "web-2" {
		t.Errorf("the pods that are starting are led by %q, want web-2", got)
	}
	if got := cellOf(t, sectionTable(t, secs, "rollouts"), 0, "deployment"); got != "web" {
		t.Errorf("the deployments rolling out are led by %q, want web", got)
	}
	for _, s := range secs.Items {
		if text, ok := s.View.(view.Text); ok && s.ID == "deployments" {
			t.Errorf("the page says %q of a deployment that is rolling out", text.Body)
		}
	}
}

// rollingFx is a deployment with ready of its replicas and the condition its
// controller reports progress with: NewReplicaSetAvailable once a rollout is done,
// and any other reason while it is under way
// (https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#deployment-status).
func rollingFx(t *testing.T, name string, want, ready int, reason string) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name, "namespace": "apps", "creationTimestamp": ago(3 * day)},
		"spec":     obj{"replicas": want},
		"status": obj{"readyReplicas": ready, "updatedReplicas": ready, "availableReplicas": ready,
			"conditions": []obj{{"type": "Progressing", "status": "True", "reason": reason}}},
	})
}

// A deployment that finished its rollout and has lost replicas since is short, and
// so is one whose controller cannot create its pods or has given the rollout up.
func TestOnlyARolloutUnderWayExcusesMissingReplicas(t *testing.T) {
	refused := func(dep string) string {
		return strings.Replace(dep, `"conditions":[`, `"conditions":[{"type":"ReplicaFailure","status":"True","reason":"FailedCreate"},`, 1)
	}
	for name, tc := range map[string]struct{ dep, status, row string }{
		"finished and short since": {rollingFx(t, "web", 2, 1, "NewReplicaSetAvailable"),
			"warn — 1 deployment short", "1 · 1 short: apps/web 1/2"},
		"finished and none left": {rollingFx(t, "web", 2, 0, "NewReplicaSetAvailable"),
			"fail — 1 deployment down", "1 · 1 short: apps/web 0/2"},
		"pods refused": {refused(rollingFx(t, "web", 2, 1, "ReplicaSetUpdated")),
			"warn — 1 deployment short", "1 · 1 short: apps/web 1/2"},
	} {
		t.Run(name, func(t *testing.T) {
			c := aHealthyCluster(t)
			c.list(t, "deployments", tc.dep)
			rows := rowsOf(compactOf(t, map[string]any{}))
			if rows["status"] != tc.status || rows["deployments"] != tc.row {
				t.Errorf("status = %q, deployments = %q, want %q and %q", rows["status"], rows["deployments"], tc.status, tc.row)
			}
		})
	}
}

// A pod left over from a failure is something to read and to remove, and not an
// outage: it is said with how long ago it ended, which is what tells last night's
// from last month's.
func TestAPodLeftOverFromAFailureIsAWarningWithItsAge(t *testing.T) {
	for name, tc := range map[string]struct {
		pods        []string
		status, row string
	}{
		"one evicted": {[]string{podAged(t, "web-0", 60*day, evicted(41*day))},
			"warn — 1 pod failed 6w ago", "2 · 1 failed 6w ago · apps/web-0"},
		"one that does not say when": {[]string{podAged(t, "web-0", 41*day, obj{"phase": "Failed", "reason": "Evicted"})},
			"warn — 1 pod failed 41d old", "2 · 1 failed 41d old · apps/web-0"},
		"several, the last named first": {[]string{
			podAged(t, "job-1", 9*day, exited(1, 9*day)), podAged(t, "job-2", 3*time.Hour, exited(1, 2*time.Hour))},
			"warn — 2 pods failed (last 2h ago)", "3 · 2 failed, last 2h ago · apps/job-2"},
	} {
		t.Run(name, func(t *testing.T) {
			c := aHealthyCluster(t)
			c.list(t, "pods", append(tc.pods, podFx(t, "apps", "web-1", "Running", true, 0, "", "n1"))...)
			pairs := compactOf(t, map[string]any{})
			assertTileShape(t, pairs)
			rows := rowsOf(pairs)
			if rows["status"] != tc.status {
				t.Errorf("status = %q, want %q", rows["status"], tc.status)
			}
			if rows["pods"] != tc.row {
				t.Errorf("pods = %q, want %q", rows["pods"], tc.row)
			}
			detail, err := overviewOf(t, map[string]any{"detail": true})
			if err != nil {
				t.Fatal(err)
			}
			if table := sectionTable(t, detail.(view.Sections), "failed"); len(table.Rows) != len(tc.pods) {
				t.Errorf("the pods left over are %v, want %d", table.Rows, len(tc.pods))
			}
		})
	}
}

// Everything a pod can be at once still fits a line, with what is down in front.
func TestThePodsRowFitsALineWithEveryKindOfTrouble(t *testing.T) {
	c := aHealthyCluster(t)
	pods := []string{}
	for i, reason := range []string{"CrashLoopBackOff", "ImagePullBackOff", "CreateContainerConfigError", "Unknown"} {
		for range i + 1 {
			pods = append(pods, podFx(t, "payments-production", "ledger-7d9f", "Running", false, 41, reason, "n1"))
		}
	}
	for range 12 {
		pods = append(pods, podAged(t, "old", 60*day, evicted(41*day)),
			podAged(t, "new", time.Minute, waitingFor("Pending", "ContainerCreating", "")),
			podFx(t, "apps", "storm", "Running", true, restartStorm+1, "", "n1"))
	}
	c.list(t, "pods", pods...)
	pairs := compactOf(t, map[string]any{})
	assertTileShape(t, pairs)
	row := rowsOf(pairs)["pods"]
	if !strings.HasPrefix(row, "46 · Unknown 4") {
		t.Errorf("pods = %q, want the pods that are down first", row)
	}
	for _, want := range []string{"12 failed", "12 over 10 restarts"} {
		if !strings.Contains(row, want) {
			t.Errorf("pods = %q, want %q said", row, want)
		}
	}
}
