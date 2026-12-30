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

// ownedBy is the metadata of an object of shop that the object of uid made.
func ownedBy(name, uid, owner string, made time.Duration) obj {
	return obj{"name": name, "namespace": "shop", "uid": uid, "creationTimestamp": ago(made),
		"ownerReferences": []obj{{"kind": "Any", "name": "any", "uid": owner, "controller": true}, {"kind": "Any", "name": "other", "uid": "u-other"}}}
}

// workloadPodFx is a pod of shop that owner made: one that serves, or one that waits for reason.
func workloadPodFx(t *testing.T, name, owner, waits string) string {
	t.Helper()
	status, ready, state := "True", true, obj{"running": obj{}}
	if waits != "" {
		status, ready, state = "False", false, obj{"waiting": obj{"reason": waits, "message": "said of " + name}}
	}
	return jsonOf(t, obj{"metadata": ownedBy(name, "u-"+name, owner, time.Hour),
		"spec": obj{"nodeName": "n1", "containers": []obj{{"name": "app"}}},
		"status": obj{"phase": "Running", "conditions": []obj{{"type": "Ready", "status": status, "lastTransitionTime": ago(10 * time.Minute)}},
			"containerStatuses": []obj{{"name": "app", "ready": ready, "state": state}}}})
}

func setFx(t *testing.T, name, uid, owner, revision, image string, ready, want int, made time.Duration) string {
	t.Helper()
	of := ownedBy(name, uid, owner, made)
	of["annotations"] = obj{"deployment.kubernetes.io/revision": revision}
	return jsonOf(t, obj{"metadata": of, "spec": obj{"replicas": want, "template": obj{"spec": obj{"containers": []obj{{"name": "app", "image": image}}}}},
		"status": obj{"replicas": want, "readyReplicas": ready}})
}

func workloadEventFx(t *testing.T, uid, object, reason string, seen time.Duration) string {
	t.Helper()
	return jsonOf(t, obj{"metadata": obj{"namespace": "shop"}, "type": "Warning", "reason": reason, "message": "said by " + reason,
		"involvedObject": obj{"kind": "Pod", "name": object, "namespace": "shop", "uid": uid}, "lastTimestamp": ago(seen)})
}

// theWorkload sets the object that `get <resource> <name>` finds in shop: of three days, with
// the identity u-w and what spec and status hold.
func (c *scriptedCluster) theWorkload(t *testing.T, kind, name string, spec, status obj) {
	t.Helper()
	whole := obj{"selector": obj{"matchLabels": obj{"app": name}}, "template": obj{"metadata": obj{"labels": obj{"app": name}},
		"spec": obj{"containers": []obj{{"name": "app", "image": "registry.example.com/" + name + ":2"}}}}}
	maps.Copy(whole, spec)
	c.write(t, "list-"+resourceOf(t, kind)+".shop.json", jsonOf(t, obj{
		"metadata": obj{"name": name, "namespace": "shop", "uid": "u-w", "creationTimestamp": threeDaysAgo(), "generation": 4,
			"annotations": obj{"deployment.kubernetes.io/revision": "7"}},
		"spec": whole, "status": status}))
}

// oneOf makes the one object listed of a resource the answer to a read of it by its name.
func (c *scriptedCluster) oneOf(t *testing.T, resource, ns string) {
	t.Helper()
	var all struct {
		Items []json.RawMessage `json:"items"`
	}
	if verr := getJSON(t.Context(), selection{Namespace: ns}, resource, &all); verr != nil || len(all.Items) != 1 {
		t.Fatalf("%s holds %d objects: %v", resource, len(all.Items), verr)
	}
	c.write(t, "list-"+resource+"."+ns+".json", string(all.Items[0]))
}

func workloadShown(t *testing.T, sf plugin.Surface, kind, name string) view.Sections {
	t.Helper()
	v, err := runWorkloadShow(context.Background(), saReq(sf, false, map[string]any{"name": name, "kind": kind, "namespace": "shop"}))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

func sectionIDs(page view.Sections) []string {
	var ids []string
	for _, s := range page.Items {
		ids = append(ids, s.ID)
	}
	return ids
}

func gradeOn(t *testing.T, page view.Sections, key string) view.Grade {
	t.Helper()
	kv := page.Items[0].View.(view.KeyValue)
	return kv.Grade(slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == key }))
}

func podsOn(t *testing.T, page view.Sections) []string {
	t.Helper()
	table := sectionTable(t, page, "pods")
	var out []string
	for i := range table.Rows {
		out = append(out, cellOf(t, table, i, "pod"))
	}
	return out
}

// aStuckRollout is a Deployment of three whose fourth pod, of a new image, does not start.
func aStuckRollout(t *testing.T) *scriptedCluster {
	t.Helper()
	c := newScriptedCluster(t)
	c.theWorkload(t, "deployment", "web", obj{"replicas": 3,
		"strategy": obj{"type": "RollingUpdate", "rollingUpdate": obj{"maxUnavailable": "25%", "maxSurge": 1}},
		"template": obj{"metadata": obj{"labels": obj{"app": "web", "tier": "front"}}, "spec": obj{
			"initContainers": []obj{{"name": "migrate", "image": "registry.example.com/migrate:1"}, {"name": "proxy", "image": "registry.example.com/proxy:2", "restartPolicy": "Always"}},
			"containers": []obj{{"name": "app", "image": "registry.example.com/web:2",
				"resources": obj{"requests": obj{"memory": "128Mi", "cpu": "100m"}, "limits": obj{"memory": "256Mi"}}}}}}},
		obj{"readyReplicas": 3, "updatedReplicas": 1, "availableReplicas": 3, "conditions": []obj{
			{"type": "Available", "status": "True", "reason": "MinimumReplicasAvailable", "lastTransitionTime": threeDaysAgo()},
			{"type": "Progressing", "status": "False", "reason": "ProgressDeadlineExceeded", "message": "ReplicaSet \"web-new\" has timed out progressing.", "lastTransitionTime": ago(2 * time.Hour)}}})
	c.listIn(t, "replicasets.apps", "shop",
		setFx(t, "web-old", "u-old", "u-w", "6", "registry.example.com/web:1", 3, 3, 72*time.Hour),
		setFx(t, "web-older", "u-older", "u-w", "5", "registry.example.com/web:0", 0, 0, 96*time.Hour),
		setFx(t, "web-new", "u-new", "u-w", "7", "registry.example.com/web:2", 0, 1, 3*time.Hour),
		setFx(t, "web-api", "u-api", "u-another", "1", "registry.example.com/api:1", 1, 1, time.Hour))
	c.listIn(t, "pods", "shop",
		workloadPodFx(t, "web-old-1", "u-old", ""), workloadPodFx(t, "web-old-2", "u-old", ""), workloadPodFx(t, "web-old-3", "u-old", ""),
		workloadPodFx(t, "web-new-1", "u-new", "ImagePullBackOff"), workloadPodFx(t, "web-api-1", "u-api", "CrashLoopBackOff"))
	c.listIn(t, "events", "shop",
		workloadEventFx(t, "u-web-new-1", "web-new-1", "OnAPod", 2*time.Minute), workloadEventFx(t, "u-new", "web-new", "OnAReplicaSet", time.Minute),
		workloadEventFx(t, "u-w", "web", "OnTheWorkload", 3*time.Minute), workloadEventFx(t, "u-web-api-1", "web-api-1", "OnAnother", 0))
	return c
}

func TestAWorkloadIsShownWithWhyItIsNotWellAndWhatIsItsOwn(t *testing.T) {
	c := aStuckRollout(t)
	page := workloadShown(t, plugin.SurfaceCLI, "deployment", "web")
	if ids, want := sectionIDs(page), []string{"workload", "pods", "replicasets", "containers", "events"}; !slices.Equal(ids, want) {
		t.Fatalf("sections = %v, want %v", ids, want)
	}
	card := cardOf(t, page)
	want := map[string]string{
		"status": "Rollout stuck", "since": "2h", "name": "web", "kind": "deployment", "namespace": "shop", "ready": "3/3", "updated": "1 of 3", "available": "3 of 3",
		"why":      `1 pod ImagePullBackOff: said of web-new-1; ProgressDeadlineExceeded: ReplicaSet "web-new" has timed out progressing`,
		"strategy": "a few at a time (RollingUpdate, maxUnavailable 25%, maxSurge 1)", "revision": "7", "age": "3d",
	}
	if !maps.Equal(card, want) {
		t.Errorf("the card is %q, want %q", card, want)
	}
	if first := page.Items[0].View.(view.KeyValue).Pairs[0]; first.Key != view.StatusKey || gradeOn(t, page, "status") != view.GradeWarn {
		t.Errorf("the page opens on %+v, want the verdict, graded as the list grades it", first)
	}

	containers := sectionTable(t, page, "containers")
	for row, want := range []string{"migrate|init|registry.example.com/migrate:1||", "proxy|sidecar|registry.example.com/proxy:2||",
		"app||registry.example.com/web:2|cpu 100m, memory 128Mi|memory 256Mi"} {
		if got := strings.Join(containers.Rows[row], "|"); got != want {
			t.Errorf("container %d is %q, want %q", row, got, want)
		}
	}
	sets := sectionTable(t, page, "replicasets")
	if len(sets.Rows) != 2 || strings.Join(sets.Rows[0], "|") != "web-new|7|0/1|registry.example.com/web:2|3h" ||
		strings.Join(sets.Rows[1], "|") != "web-old|6|3/3|registry.example.com/web:1|3d" {
		t.Errorf("the replica sets are %q, want its own that have pods, the last made first", sets.Rows)
	}
	if got, want := podsOn(t, page), []string{"web-new-1", "web-old-1", "web-old-2", "web-old-3"}; !slices.Equal(got, want) {
		t.Errorf("the pods are %v, want its own %v, the one that explains it first", got, want)
	}
	events := sectionTable(t, page, "events")
	var said []string
	for i := range events.Rows {
		said = append(said, cellOf(t, events, i, "reason"))
	}
	if want := []string{"OnAReplicaSet", "OnAPod", "OnTheWorkload"}; !slices.Equal(said, want) {
		t.Errorf("the events are %v, want its own %v, the last one first", said, want)
	}
	if !events.Columns[columnNamed(events.Columns, "message")].Whole {
		t.Error("the message of an event is cut to the width, and it is what the page is read for")
	}

	calls := kubectlCalls(t, c)
	if len(calls) != 6 {
		t.Errorf("%d calls, want six: %q", len(calls), calls)
	}
	for resource, rest := range map[string]string{
		"deployments.apps -o json web": "", "replicasets.apps": "--selector=app=web ", "pods": "--selector=app=web ", "events": "--field-selector=type=Warning ",
		"horizontalpodautoscalers.autoscaling": "", "poddisruptionbudgets.policy": "",
	} {
		if !slices.ContainsFunc(calls, func(call string) bool {
			return strings.HasPrefix(call, "get "+resource+" ") && strings.Contains(call, rest) && strings.HasSuffix(call, "--namespace=shop")
		}) {
			t.Errorf("no call for the %s with %q in the namespace: %q", resource, rest, calls)
		}
	}
}

// Each kind is read with the calls its page is made of, and has the words its row has.
func TestEachKindOfWorkloadHasItsOwnPage(t *testing.T) {
	replacing := func(kind string, rolling obj) obj {
		return obj{"replicas": 2, "updateStrategy": obj{"type": kind, "rollingUpdate": rolling}}
	}
	for _, tc := range []struct {
		why, kind    string
		spec, status obj
		card         map[string]string
		calls        int
	}{
		{"a set that waits for its pods to be deleted", "statefulset", replacing("OnDelete", nil),
			obj{"readyReplicas": 2, "updatedReplicas": 1, "availableReplicas": 2, "currentRevision": "a", "updateRevision": "b", "observedGeneration": 4},
			map[string]string{"status": "Ready", "ready": "2/2", "updated": "1 of 2", "available": "2 of 2", "strategy": "each once it is deleted (OnDelete)"}, 5},
		{"a set whose update is held back", "statefulset", replacing("RollingUpdate", obj{"partition": 2}), obj{"readyReplicas": 2, "observedGeneration": 4},
			map[string]string{"updated": "0 of 2", "strategy": "none of them (RollingUpdate, partition 2)"}, 5},
		{"a daemonset", "daemonset", replacing("RollingUpdate", obj{"maxUnavailable": 1}),
			obj{"desiredNumberScheduled": 5, "numberReady": 4, "updatedNumberScheduled": 3, "numberAvailable": 4, "observedGeneration": 4},
			map[string]string{"status": "Rolling out", "ready": "4/5", "updated": "3 of 5", "available": "4 of 5", "strategy": "a few at a time (RollingUpdate, maxUnavailable 1)"}, 3},
		{"a deployment that stops everything first", "deployment", obj{"replicas": 1, "strategy": obj{"type": "Recreate"}}, obj{"readyReplicas": 1, "updatedReplicas": 1},
			map[string]string{"status": "Ready", "strategy": "every one of them stops before a new one starts (Recreate)"}, 6},
		{"a deployment of none", "deployment", obj{"replicas": 0}, obj{}, map[string]string{"status": "Scaled to 0", "ready": "0/0", "updated": "", "available": "", "why": ""}, 6},
		{"a paused deployment that runs", "deployment", obj{"replicas": 2, "paused": true}, obj{"readyReplicas": 2, "updatedReplicas": 1},
			map[string]string{"status": "Paused", "updated": "1 of 2", "why": "paused: no pod is replaced until it is resumed"}, 6},
		{"a job", "job", obj{"completions": 1, "backoffLimit": 0}, obj{"failed": 1, "startTime": ago(2 * time.Hour), "conditions": []obj{
			{"type": "FailureTarget", "status": "True", "reason": "BackoffLimitExceeded", "message": "Job has reached the specified backoff limit"},
			{"type": "Failed", "status": "True", "reason": "BackoffLimitExceeded", "message": "Job has reached the specified backoff limit", "lastTransitionTime": ago(time.Hour)}}},
			map[string]string{"status": "Failed", "ready": "0/1", "run": "BackoffLimitExceeded after 1h, 1 pod failed", "backoff limit": "0", "since": "", "strategy": "", "updated": "",
				"why": "BackoffLimitExceeded: Job has reached the specified backoff limit"}, 3},
		{"a cronjob", "cronjob", obj{"schedule": "@daily", "timeZone": "Etc/UTC", "concurrencyPolicy": "Forbid"},
			obj{"lastScheduleTime": ago(2 * time.Hour), "lastSuccessfulTime": ago(time.Hour)},
			map[string]string{"status": "Scheduled", "ready": "", "schedule": "@daily Etc/UTC, last run 2h ago", "last success": "1h ago", "concurrency": "Forbid", "strategy": ""}, 3},
	} {
		t.Run(tc.why, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.theWorkload(t, tc.kind, "it", tc.spec, tc.status)
			page := workloadShown(t, plugin.SurfaceCLI, tc.kind, "it")
			card := cardOf(t, page)
			for key, want := range tc.card {
				if card[key] != want {
					t.Errorf("%s = %q, want %q", key, card[key], want)
				}
			}
			if calls := kubectlCalls(t, c); len(calls) != tc.calls {
				t.Errorf("%d calls, want %d: %q", len(calls), tc.calls, calls)
			}
			if ids := sectionIDs(page); tc.kind != "cronjob" && !slices.Equal(ids, []string{"workload", "containers"}) {
				t.Errorf("sections = %v, want none for what there is none of", ids)
			}
		})
	}
}

// What a controller says of pods it could not make is the whole of the reason: there is no pod
// to ask, and where it says nothing the page does.
func TestAWorkloadWithNoPodSaysWhy(t *testing.T) {
	c := newScriptedCluster(t)
	c.theWorkload(t, "deployment", "web", obj{"replicas": 2}, obj{"conditions": []obj{
		{"type": "Available", "status": "False", "reason": "MinimumReplicasUnavailable", "message": "no", "lastTransitionTime": ago(3 * time.Hour)},
		{"type": "ReplicaFailure", "status": "True", "reason": "FailedCreate", "lastTransitionTime": ago(time.Hour),
			"message": `failed calling webhook "policy": Post "https://policy.ops.svc/check?token=` + "in-the-query" + `": refused`}}})
	card := cardOf(t, workloadShown(t, plugin.SurfaceCLI, "deployment", "web"))
	if want := `FailedCreate: failed calling webhook "policy": Post "https://policy.ops.svc/check": refused`; card["why"] != want || card["status"] != "Down" || card["since"] != "3h" {
		t.Errorf("why = %q, status = %q, since = %q, want %q, Down for 3h", card["why"], card["status"], card["since"], want)
	}
	c.theWorkload(t, "statefulset", "db", obj{"replicas": 2}, obj{"observedGeneration": 4})
	if card := cardOf(t, workloadShown(t, plugin.SurfaceCLI, "statefulset", "db")); card["why"] != "it has no pod" {
		t.Errorf("why = %q, want that it has no pod", card["why"])
	}
	c.failIn(t, "pods", "shop")
	if card := cardOf(t, workloadShown(t, plugin.SurfaceCLI, "statefulset", "db")); card["why"] != "" {
		t.Errorf("why = %q of a workload whose pods could not be read", card["why"])
	}
}

// A workload that is as it is meant to be has nothing to explain, whatever one of its pods is
// at, and one replica set is what the card has said. Nor has a CronJob a pod to miss.
func TestAWorkloadThatRunsAsItIsMeantToHasNoReason(t *testing.T) {
	c := newScriptedCluster(t)
	c.theWorkload(t, "deployment", "web", obj{"replicas": 2}, obj{"readyReplicas": 2, "updatedReplicas": 2, "conditions": []obj{
		{"type": "Available", "status": "True", "lastTransitionTime": threeDaysAgo()}}})
	c.listIn(t, "replicasets.apps", "shop", setFx(t, "web-new", "u-new", "u-w", "7", "web:2", 2, 2, time.Hour), setFx(t, "web-old", "u-old", "u-w", "6", "web:1", 0, 0, 2*time.Hour))
	c.listIn(t, "pods", "shop", workloadPodFx(t, "web-1", "u-new", ""), workloadPodFx(t, "web-2", "u-new", ""), workloadPodFx(t, "web-3", "u-new", "ContainerCreating"))
	page := workloadShown(t, plugin.SurfaceCLI, "deployment", "web")
	if card := cardOf(t, page); card["status"] != "Ready" || card["why"] != "" || card["since"] != "3d" {
		t.Errorf("status = %q, why = %q, since = %q, want Ready for 3d and no reason", card["status"], card["why"], card["since"])
	}
	if ids, want := sectionIDs(page), []string{"workload", "pods", "containers"}; !slices.Equal(ids, want) {
		t.Errorf("sections = %v, want %v", ids, want)
	}
	c.theWorkload(t, "cronjob", "backup", obj{"schedule": "@hourly"}, obj{"lastScheduleTime": ago(time.Hour)})
	if card := cardOf(t, workloadShown(t, plugin.SurfaceCLI, "cronjob", "backup")); card["status"] != "Last run failed" || card["why"] != "" {
		t.Errorf("status = %q, why = %q of a run whose Job is gone", card["status"], card["why"])
	}
}

// Of twenty-five, the page has the twenty that say the most: the one that is down is the last by
// its name, and the pods that an eviction left behind are no part of what is wrong.
func TestThePodsThatExplainAWorkloadComeFirstAndTheRestIsCounted(t *testing.T) {
	c := newScriptedCluster(t)
	c.theWorkload(t, "statefulset", "db", obj{"replicas": 23}, obj{"readyReplicas": 21, "observedGeneration": 4})
	evicted := jsonOf(t, obj{"metadata": ownedBy("a-evicted", "u-e", "u-w", 2*time.Hour), "status": obj{"phase": "Failed", "reason": "Evicted", "message": "low on disk"}})
	leaving := ownedBy("a-leaving", "u-l", "u-w", 2*time.Hour)
	leaving["deletionTimestamp"] = time.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	pods := []string{evicted, jsonOf(t, obj{"metadata": leaving, "status": obj{"phase": "Running"}}), workloadPodFx(t, "z-down", "u-w", "CrashLoopBackOff"), workloadPodFx(t, "z-down-too", "u-w", "CrashLoopBackOff")}
	for i := range 21 {
		pods = append(pods, workloadPodFx(t, fmt.Sprintf("db-%02d", i), "u-w", ""))
	}
	c.listIn(t, "pods", "shop", pods...)
	page := workloadShown(t, plugin.SurfaceCLI, "statefulset", "db")
	got, table := podsOn(t, page), sectionTable(t, page, "pods")
	if len(got) != 20 || table.Total != 25 || got[0] != "z-down" || got[1] != "z-down-too" || slices.Contains(got, "a-evicted") {
		t.Errorf("%d rows of %d: %v, want twenty of twenty-five, the ones that are down first and what is over last", len(got), table.Total, got)
	}
	card := cardOf(t, page)
	if want := "2 pods CrashLoopBackOff: said of z-down"; card["why"] != want || card["since"] != "10m" {
		t.Errorf("why = %q since %q, want %q since 10m", card["why"], card["since"], want)
	}
	if want := podTable(nil, false).Columns; !reflect.DeepEqual(table.Columns, want) {
		t.Errorf("the columns are %+v, want those of kube.pod.list", table.Columns)
	}
}

func TestACronJobHasItsLastRunsAndWhyTheLastOneFailed(t *testing.T) {
	c := newScriptedCluster(t)
	c.theWorkload(t, "cronjob", "backup", obj{"schedule": "@hourly", "jobTemplate": obj{"spec": obj{"template": obj{"spec": obj{"containers": []obj{{"name": "dump", "image": "registry.example.com/dump:3"}}}}}}},
		obj{"lastScheduleTime": ago(time.Hour)})
	run := func(name, owner string, made time.Duration, status obj) string {
		return jsonOf(t, obj{"metadata": ownedBy(name, "u-"+name, owner, made), "spec": obj{"completions": 1}, "status": status})
	}
	jobs := []string{run("a-manual", "u-another", time.Minute, obj{})}
	for i := range 12 {
		jobs = append(jobs, run(fmt.Sprintf("backup-%02d", 12-i), "u-w", time.Duration(12-i)*time.Hour, obj{"failed": 1, "conditions": []obj{
			{"type": "Failed", "status": "True", "reason": "DeadlineExceeded", "message": fmt.Sprintf("said of run %d", 12-i)}}}))
	}
	c.listIn(t, "jobs.batch", "shop", jobs...)
	c.listIn(t, "events", "shop", workloadEventFx(t, "u-backup-01", "backup-01", "OnARun", time.Minute))
	page := workloadShown(t, plugin.SurfaceCLI, "cronjob", "backup")
	if ids, want := sectionIDs(page), []string{"workload", "jobs", "containers", "events"}; !slices.Equal(ids, want) {
		t.Fatalf("sections = %v, want %v", ids, want)
	}
	if card := cardOf(t, page); card["status"] != "Last run failed" || card["why"] != "backup-01: DeadlineExceeded: said of run 1" {
		t.Errorf("status = %q, why = %q, want what the last run failed of", card["status"], card["why"])
	}
	table := sectionTable(t, page, "jobs")
	if len(table.Rows) != 10 || table.Total != 12 || cellOf(t, table, 0, "name") != "backup-01" || cellOf(t, table, 9, "name") != "backup-10" ||
		cellOf(t, table, 0, "kind") != "job" || cellOf(t, table, 0, "status") != "Failed" {
		t.Errorf("%d runs of %d: %v, want ten of its twelve, the last one first", len(table.Rows), table.Total, table.Rows)
	}
	if got := cellOf(t, sectionTable(t, page, "containers"), 0, "image"); got != "registry.example.com/dump:3" {
		t.Errorf("the image is %q, want the one its runs are made of", got)
	}
	c.theWorkload(t, "job", "backup-01", obj{}, obj{"failed": 1, "conditions": []obj{conditionFx("Failed", "True", "DeadlineExceeded")}})
	c.listIn(t, "pods", "shop", jsonOf(t, obj{"metadata": ownedBy("backup-01-x", "u-x", "u-w", time.Hour), "status": obj{"phase": "Failed", "reason": "DeadlineExceeded",
		"conditions": []obj{{"type": "Ready", "status": "False", "lastTransitionTime": ago(time.Minute)}}}}))
	if card := cardOf(t, workloadShown(t, plugin.SurfaceCLI, "job", "backup-01")); card["why"] != "1 pod DeadlineExceeded; DeadlineExceeded" || card["since"] != "" {
		t.Errorf("why = %q, since = %q, want its own pod's reason though the pod is over", card["why"], card["since"])
	}
}

func TestAWorkloadSaysWhatScalesItAndWhatKeepsItFromScaling(t *testing.T) {
	scaler := func(name, kind, target string, status obj) string {
		return jsonOf(t, obj{"metadata": obj{"name": name}, "spec": obj{"scaleTargetRef": obj{"kind": kind, "name": target}, "maxReplicas": 9}, "status": status})
	}
	for _, tc := range []struct {
		why    string
		status obj
		want   string
		grade  view.Grade
	}{
		{"it follows the load", obj{"currentReplicas": 3, "desiredReplicas": 5, "conditions": []obj{conditionFx("ScalingLimited", "False", "DesiredWithinRange")}},
			"web: 1 to 9 pods, 3 now, going to 5", view.GradePlain},
		{"it is at its end", obj{"currentReplicas": 9, "desiredReplicas": 9, "conditions": []obj{conditionFx("ScalingLimited", "True", "TooManyReplicas")}},
			"web: 1 to 9 pods, 9 now, held at its maximum", view.GradePlain},
		{"it reads no figure", obj{"currentReplicas": 3, "desiredReplicas": 0, "conditions": []obj{
			{"type": "ScalingActive", "status": "False", "reason": "FailedGetResourceMetric", "message": "missing request for cpu"}}},
			"web: 1 to 9 pods, 3 now, cannot scale: FailedGetResourceMetric: missing request for cpu", view.GradeWarn},
		{"it is off for what was scaled to 0", obj{"conditions": []obj{conditionFx("ScalingActive", "False", "ScalingDisabled")}},
			"web: 1 to 9 pods, 0 now, cannot scale: ScalingDisabled", view.GradePlain},
	} {
		c := newScriptedCluster(t)
		c.theWorkload(t, "deployment", "web", obj{"replicas": 3}, obj{"readyReplicas": 3, "updatedReplicas": 3})
		c.listIn(t, "horizontalpodautoscalers.autoscaling", "shop", scaler("other", "Deployment", "api", nil), scaler("set", "StatefulSet", "web", nil), scaler("web", "Deployment", "web", tc.status))
		page := workloadShown(t, plugin.SurfaceCLI, "deployment", "web")
		if got := cardOf(t, page)["autoscaler"]; got != tc.want || gradeOn(t, page, "autoscaler") != tc.grade {
			t.Errorf("%s: %q graded %q, want %q graded %q", tc.why, got, gradeOn(t, page, "autoscaler"), tc.want, tc.grade)
		}
	}
}

func TestAWorkloadSaysWhetherADisruptionGetsThrough(t *testing.T) {
	budget := func(name string, spec, status obj) string {
		return jsonOf(t, obj{"metadata": obj{"name": name}, "spec": spec, "status": status})
	}
	labelled := func(app string) obj { return obj{"selector": obj{"matchLabels": obj{"app": app}}} }
	full := obj{"disruptionsAllowed": 0, "currentHealthy": 3, "desiredHealthy": 3}
	for _, tc := range []struct {
		why     string
		budgets []string
		want    string
		grade   view.Grade
	}{
		{"none is over it", []string{budget("api", labelled("api"), full), budget("nothing", obj{}, full)}, "", view.GradePlain},
		{"it holds a drain up", []string{budget("web", labelled("web"), full)}, "web: allows no disruption now, 3 healthy and 3 needed", view.GradePlain},
		{"it lets one through", []string{budget("web", obj{"selector": obj{}}, obj{"disruptionsAllowed": 1, "currentHealthy": 3, "desiredHealthy": 2})},
			"web: allows 1 disruption now, 3 healthy and 2 needed", view.GradePlain},
		{"it could not be worked out", []string{budget("web", labelled("web"), obj{"conditions": []obj{{"type": "DisruptionAllowed", "status": "False", "reason": "SyncFailed", "message": "no controller"}}})},
			"web: allows no disruption now, 0 healthy and 0 needed, SyncFailed: no controller", view.GradePlain},
		{"two are over it", []string{budget("web", labelled("web"), full), budget("all", obj{"selector": obj{}}, full)},
			"web, all: more than one covers its pods, so none of them can be evicted", view.GradeWarn},
	} {
		c := newScriptedCluster(t)
		c.theWorkload(t, "statefulset", "web", obj{"replicas": 3}, obj{"readyReplicas": 3, "observedGeneration": 4})
		c.listIn(t, "poddisruptionbudgets.policy", "shop", tc.budgets...)
		page := workloadShown(t, plugin.SurfaceCLI, "statefulset", "web")
		if got := cardOf(t, page)["disruption budget"]; got != tc.want || got != "" && gradeOn(t, page, "disruption budget") != tc.grade {
			t.Errorf("%s: %q, want %q graded %q", tc.why, got, tc.want, tc.grade)
		}
	}
}

// Of a selector, kubectl is given all it asks for, and a budget is held to all of it.
func TestASelectorIsGivenAndMatchedWhole(t *testing.T) {
	var s labelSelector
	if err := json.Unmarshal([]byte(`{"matchLabels":{"tier":"front","app":"web"},"matchExpressions":[{"key":"env","operator":"In","values":["a","b"]},`+
		`{"key":"zone","operator":"NotIn","values":["x"]},{"key":"live","operator":"Exists"},{"key":"old","operator":"DoesNotExist"}]}`), &s); err != nil {
		t.Fatal(err)
	}
	if got, want := s.String(), "app=web,tier=front,env in (a,b),zone notin (x),live,!old"; got != want {
		t.Errorf("the selector is %q, want %q", got, want)
	}
	all := map[string]string{"app": "web", "tier": "front", "env": "b", "live": ""}
	if !s.matches(all) {
		t.Errorf("%v is not matched", all)
	}
	for key, value := range map[string]string{"app": "api", "env": "c", "zone": "x", "old": ""} {
		other := maps.Clone(all)
		other[key] = value
		if s.matches(other) {
			t.Errorf("%v is matched", other)
		}
	}
	for _, gone := range []string{"tier", "env", "live"} {
		other := maps.Clone(all)
		delete(other, gone)
		if s.matches(other) {
			t.Errorf("%v is matched without %s", other, gone)
		}
	}
	s.MatchExpressions[0].Operator = "Newer"
	if s.matches(all) {
		t.Error("an operator nobody knows here matches")
	}
}

// A read that is refused is said where its part would be, and the rest of the page is as it was.
func TestAPartOfAWorkloadThatMayNotBeReadSaysSoInItsPlace(t *testing.T) {
	for resource, part := range map[string]string{"replicasets.apps": "replicasets", "pods": "pods", "events": "events",
		"horizontalpodautoscalers.autoscaling": "autoscaler", "poddisruptionbudgets.policy": "disruption budget"} {
		t.Run(resource, func(t *testing.T) {
			c := aStuckRollout(t)
			whole := workloadShown(t, plugin.SurfaceCLI, "deployment", "web")
			c.failIn(t, resource, "shop")
			page := workloadShown(t, plugin.SurfaceCLI, "deployment", "web")
			if !slices.Equal(sectionIDs(page), sectionIDs(whole)) {
				t.Errorf("sections = %v, want %v", sectionIDs(page), sectionIDs(whole))
			}
			if said := cardOf(t, page)[part]; strings.Contains(resource, "auto") || strings.Contains(resource, "policy") {
				if !strings.HasPrefix(said, "could not be read — ") || !strings.Contains(said, "forbidden") {
					t.Errorf("%s = %q, want that it could not be read", part, said)
				}
				return
			}
			table := sectionTable(t, page, part)
			if len(table.Rows) != 0 || len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.part.unreadable" || !strings.Contains(table.Warnings[0].Message, "forbidden") {
				t.Errorf("%s = %+v, want that it could not be read", part, table)
			}
			if resource == "replicasets.apps" {
				if got := podsOn(t, page); len(got) != 5 {
					t.Errorf("the pods are %v, want every one of the selector, with nothing to tell whose they are", got)
				}
			}
			c.failInWith(t, resource, "shop", serverUnauthorized)
			_, err := runWorkloadShow(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"name": "web", "kind": "deployment", "namespace": "shop"}))
			var verr *view.Error
			if !errors.As(err, &verr) || verr.Code != "kube.auth.failed" {
				t.Errorf("err = %v, want the credential refused", err)
			}
		})
	}
	c := newScriptedCluster(t)
	c.theWorkload(t, "cronjob", "backup", obj{}, obj{})
	c.failIn(t, "jobs.batch", "shop")
	if runs := sectionTable(t, workloadShown(t, plugin.SurfaceCLI, "cronjob", "backup"), "jobs"); len(runs.Warnings) != 1 {
		t.Errorf("the runs are %+v, want that they could not be read", runs)
	}
}

// What the template gives a container to run and what the annotations keep of it are nowhere on
// the page, on any surface, and what an event quotes of it is told to a person alone.
func TestAWorkloadShowsNothingItsPodsAreGiven(t *testing.T) {
	const kept = "hunter2"
	c := aStuckRollout(t)
	template := obj{"metadata": obj{"labels": obj{"app": "web"}, "annotations": obj{"token": kept}}, "spec": obj{"containers": []obj{{"name": "app", "image": "web:2",
		"command": []string{"run", kept}, "args": []string{kept}, "env": []obj{{"name": "PASSWORD", "value": kept}},
		"livenessProbe": obj{"exec": obj{"command": []string{kept}}}, "lifecycle": obj{"preStop": obj{"exec": obj{"command": []string{kept}}}}}},
		"volumes": []obj{{"name": "v", "csi": obj{"volumeAttributes": obj{"token": kept}}}}}}
	of := func(name, uid, owner string) obj {
		m := ownedBy(name, uid, owner, time.Hour)
		m["annotations"] = obj{"kubectl.kubernetes.io/last-applied-configuration": kept, "note": kept}
		return m
	}
	whole := jsonOf(t, obj{"metadata": of("web", "u-w", "u-none"), "spec": obj{"replicas": 2, "template": template, "jobTemplate": obj{"spec": obj{"template": template}}}, "status": obj{}})
	c.write(t, "list-deployments.apps.shop.json", whole)
	c.write(t, "list-cronjobs.batch.shop.json", whole)
	var sets, jobs []string
	for i := range 2 {
		id := fmt.Sprintf("u-%d", i)
		sets = append(sets, jsonOf(t, obj{"metadata": of(id, id, "u-w"), "spec": obj{"replicas": 1, "template": template}, "status": obj{"replicas": 1}}))
		jobs = append(jobs, jsonOf(t, obj{"metadata": of(id, id, "u-w"), "spec": obj{"template": template}}))
	}
	c.listIn(t, "replicasets.apps", "shop", sets...)
	c.listIn(t, "jobs.batch", "shop", jobs...)
	c.listIn(t, "pods", "shop", jsonOf(t, obj{"metadata": of("web-1", "u-p", "u-0"), "spec": template["spec"], "status": obj{"phase": "Running", "containerStatuses": []obj{
		{"name": "app", "state": obj{"terminated": obj{"exitCode": 1, "message": kept}}}}}}))
	event := func(of string) string {
		return jsonOf(t, obj{"type": "Warning", "reason": "Unhealthy", "message": "Liveness probe failed: " + kept, "lastTimestamp": ago(0), "involvedObject": obj{"kind": "Pod", "name": "web-1", "uid": of}})
	}
	c.listIn(t, "events", "shop", event("u-p"), event("u-1"))
	for _, kind := range []string{"deployment", "cronjob"} {
		for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
			page := workloadShown(t, sf, kind, "web")
			events := sectionTable(t, page, "events")
			if quoted := strings.Contains(jsonOf(t, events), kept); quoted != (sf != plugin.SurfaceMCP) {
				t.Errorf("%s on %v: what the probe printed is in the event: %v", kind, sf, quoted)
			}
			if sf == plugin.SurfaceMCP && (len(events.Warnings) != 1 || events.Warnings[0].Code != "kube.events.output") {
				t.Errorf("%s: an agent is not told that an event is shown in part: %+v", kind, events.Warnings)
			}
			for _, s := range page.Items {
				if s.ID != "events" && strings.Contains(jsonOf(t, s), kept) {
					t.Errorf("%s on %v: %s holds what was given to a container: %s", kind, sf, s.ID, jsonOf(t, s))
				}
			}
		}
	}
}

// The reasons, the names and the images of a workload are written by whoever may write it, and
// are text on the page.
func TestWhatAStrangerWroteOfAWorkloadIsText(t *testing.T) {
	const esc = "\x1b[2J\n"
	c := newScriptedCluster(t)
	odd := obj{"spec": obj{"containers": []obj{{"name": "app", "image": "web:1" + esc, "resources": obj{"limits": obj{"cpu" + esc: "1"}}}}}}
	of := ownedBy("web", "u-w", "u-x", time.Hour)
	of["annotations"] = obj{"deployment.kubernetes.io/revision": "7" + esc}
	of["ownerReferences"] = []obj{{"kind": "Thing", "name": "a" + esc, "uid": "u-x", "controller": true}}
	c.write(t, "list-deployments.apps.shop.json", jsonOf(t, obj{"metadata": of, "spec": obj{"replicas": 2, "template": odd, "strategy": obj{"rollingUpdate": obj{"maxSurge": "1" + esc}}},
		"status": obj{"conditions": []obj{{"type": "Progressing", "status": "False", "reason": "R" + esc, "message": "m" + esc}}}}))
	var sets []string
	for i := range 2 {
		id := fmt.Sprintf("u-%d", i)
		set := ownedBy(id, id, "u-w", time.Hour)
		set["annotations"] = obj{"deployment.kubernetes.io/revision": esc}
		sets = append(sets, jsonOf(t, obj{"metadata": set, "spec": obj{"replicas": 1, "template": odd}}))
	}
	c.listIn(t, "replicasets.apps", "shop", sets...)
	c.listIn(t, "pods", "shop", workloadPodFx(t, "web-1", "u-0", "Odd"+esc))
	c.listIn(t, "horizontalpodautoscalers.autoscaling", "shop", jsonOf(t, obj{"metadata": obj{"name": "web"}, "spec": obj{"scaleTargetRef": obj{"kind": "Deployment", "name": "web"}},
		"status": obj{"conditions": []obj{{"type": "ScalingActive", "status": "False", "reason": "R" + esc, "message": "m" + esc}}}}))
	c.listIn(t, "poddisruptionbudgets.policy", "shop", jsonOf(t, obj{"metadata": obj{"name": "web"}, "spec": obj{"selector": obj{}},
		"status": obj{"conditions": []obj{{"type": "DisruptionAllowed", "reason": "SyncFailed", "message": "m" + esc}}}}))
	page := workloadShown(t, plugin.SurfaceCLI, "deployment", "web")
	check := func(where, text string) {
		if strings.ContainsAny(text, "\x1b\n") {
			t.Errorf("%s = %q, which the terminal would act on", where, text)
		}
	}
	for _, p := range page.Items[0].View.(view.KeyValue).Pairs {
		check(p.Key, p.Value)
	}
	if ids, want := sectionIDs(page), []string{"workload", "pods", "replicasets", "containers"}; !slices.Equal(ids, want) {
		t.Fatalf("sections = %v, want %v", ids, want)
	}
	for _, s := range page.Items[1:] {
		table := s.View.(view.Table)
		for _, row := range table.Rows {
			for i, cell := range row {
				check(s.ID+" "+table.Columns[i].Name, cell)
			}
		}
	}
}

func TestAWorkloadThatIsNotThereNamesTheListOfThoseThatAre(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "list-statefulsets.apps.fail", `Error from server (NotFound): statefulsets.apps "web" not found`)
	for _, tc := range []struct {
		sf            plugin.Surface
		values        map[string]any
		message, hint string
	}{
		{plugin.SurfaceCLI, map[string]any{"namespace": "shop"}, `no statefulset called "web" in namespace shop`, "`rta kube workload list --namespace shop` lists the ones there are, each with the kind that --kind takes"},
		{plugin.SurfaceMCP, map[string]any{"namespace": "shop"}, `no statefulset called "web" in namespace shop`, "`kube_workload_list {\"namespace\":[\"shop\"]}`"},
		{plugin.SurfaceMCP, nil, `no statefulset called "web" in the current namespace`, `the "namespace" argument`},
	} {
		values := map[string]any{"name": "web", "kind": "statefulset"}
		maps.Copy(values, tc.values)
		_, err := runWorkloadShow(context.Background(), saReq(tc.sf, false, values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kube.workload.notfound" || verr.Input != "name" || verr.Message != tc.message || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%v %v: %+v, want %q and a hint with %s", tc.sf, tc.values, verr, tc.message, tc.hint)
		}
	}
	if calls := kubectlCalls(t, c); len(calls) != 3 {
		t.Errorf("a workload that is not there was asked about further: %q", calls)
	}
}

func TestAWorkloadIsAskedForByNothingButAKindAndAName(t *testing.T) {
	c := newScriptedCluster(t)
	for _, tc := range []struct {
		values      map[string]any
		code, input string
	}{
		{map[string]any{"name": "--kubeconfig=/tmp/mine"}, "kube.name.invalid", "name"},
		{map[string]any{"name": "secret/web-tls"}, "kube.name.invalid", "name"},
		{map[string]any{"name": "web-1 web-2"}, "kube.name.invalid", "name"},
		{map[string]any{"name": " "}, "kube.name.empty", "name"},
		{map[string]any{"kind": "secret"}, "kube.workload.kind", "kind"},
		{map[string]any{"kind": "--raw=/x"}, "kube.workload.kind", "kind"},
		{map[string]any{"namespace": "-A"}, "kube.name.invalid", "namespace"},
		{map[string]any{"namespace": "x/../../nodes"}, "kube.name.invalid", "namespace"},
		{map[string]any{"context": "--as=admin"}, "kube.name.invalid", "context"},
	} {
		values := map[string]any{"name": "web", "kind": "deployment"}
		maps.Copy(values, tc.values)
		_, err := runWorkloadShow(context.Background(), saReq(plugin.SurfaceMCP, false, values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != tc.code || verr.Input != tc.input {
			t.Errorf("%v: err = %+v, want %s on %s", tc.values, verr, tc.code, tc.input)
		}
	}
	if calls := c.calls(t); len(calls) != 0 {
		t.Errorf("kubectl was run for a name that was refused: %q", calls)
	}
}

// The page opens from the row of each kind, and on a page of its own from what it lists.
func TestAWorkloadIsShownFromItsRow(t *testing.T) {
	seed := map[string]string{"name": "name", "namespace": "namespace", "kind": "kind"}
	row := plugin.Action{Key: "enter", Label: "show", Target: "kube.workload.show", Source: plugin.ActionRow, Bare: true, Seed: seed}
	pod := map[string]string{"pod": "pod", "namespace": "namespace"}
	run := row
	run.Section = "jobs"
	for id, want := range map[string][]plugin.Action{
		"kube.workload.list": {row, {Key: "R", Label: "restart", Target: "kube.rollout.restart", Source: plugin.ActionRow, Confirm: true, Seed: seed}},
		"kube.workload.show": {
			{Key: "enter", Label: "show", Target: "kube.pod.show", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: "pods"},
			{Key: "L", Label: "log", Target: "kube.log.get", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: "pods"}, run,
			{Key: "R", Label: "restart", Target: "kube.rollout.restart", Source: plugin.ActionSelf, Confirm: true, Seed: seed}},
	} {
		if got := capabilityNamed(t, id).Actions; !reflect.DeepEqual(got, want) {
			t.Errorf("the keys of %s are %+v, want %+v", id, got, want)
		}
	}
	c := newScriptedCluster(t)
	mixedWorkloads(t, c, "shop")
	table := workloadsRead(t, plugin.SurfaceTUI, map[string]any{"namespace": "shop"})
	for i := range table.Rows {
		kind, name, status := cellOf(t, table, i, "kind"), cellOf(t, table, i, "name"), cellOf(t, table, i, "status")
		c.oneOf(t, resourceOf(t, kind), "shop")
		page := workloadShown(t, plugin.SurfaceTUI, kind, name)
		card := cardOf(t, page)
		if card["name"] != name || card["kind"] != kind || card["status"] != status || card["ready"] != cellOf(t, table, i, "ready") {
			t.Errorf("the row of %s %s, %s, opens %v", kind, name, status, card)
		}
		if at := columnNamed(table.Columns, "status"); table.Grade(i, at) != gradeOn(t, page, "status") {
			t.Errorf("%s %s is graded %q on its row and %q on its page", kind, name, table.Grade(i, at), gradeOn(t, page, "status"))
		}
	}
}

// The rows of the overview are Deployments and have no kind to say.
func TestADeploymentIsShownFromTheOverview(t *testing.T) {
	kind := inputOf(capabilityNamed(t, "kube.workload.show"), "kind")
	if kind.Default != "deployment" || !slices.Equal(kind.Options, workloadOptions()) {
		t.Errorf("the kind is %+v, want a Deployment when nothing says", kind)
	}
	actions := capabilityNamed(t, "kube.overview").Actions
	for _, section := range []string{"deployments", "rollouts"} {
		want := plugin.Action{Key: "enter", Label: "show", Target: "kube.workload.show", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"name": "deployment", "namespace": "namespace"}, Section: section}
		if !slices.ContainsFunc(actions, func(a plugin.Action) bool { return reflect.DeepEqual(a, want) }) {
			t.Errorf("the keys of the overview are %+v, want %+v among them", actions, want)
		}
	}
	for _, column := range []string{"deployment", "namespace"} {
		if columnNamed(deploymentTable(nil).Columns, column) < 0 {
			t.Errorf("a row of the overview has no %s", column)
		}
	}
}

func TestAWorkloadIsCompletedFromTheKindAndTheNamespaceItWillBeReadIn(t *testing.T) {
	c := newScriptedCluster(t)
	mixedWorkloads(t, c, "shop")
	name := inputOf(capabilityNamed(t, "kube.workload.show"), "name")
	if !name.Live || !name.Required || !name.Positional {
		t.Errorf("the name is %+v, want it given by its place and completed at a press alone", name)
	}
	for _, tc := range []struct {
		values map[string]any
		want   []string
	}{
		{map[string]any{"namespace": "shop"}, []string{"web\tReady"}},
		{map[string]any{"namespace": "shop", "kind": "statefulset"}, []string{"db\tShort"}},
		{map[string]any{"kind": "statefulset"}, nil},
		{map[string]any{"namespace": "-x"}, nil},
		{map[string]any{"context": "-x"}, nil},
	} {
		if got := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, tc.values)); !slices.Equal(got, tc.want) {
			t.Errorf("%v offers %q, want %q", tc.values, got, tc.want)
		}
	}
	for _, call := range c.calls(t) {
		if strings.Contains(call, "--all-namespaces") {
			t.Errorf("%q read every namespace for a call that reads one", call)
		}
	}
	c.failIn(t, "deployments.apps", "shop")
	if got := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": "shop"})); len(got) != 0 {
		t.Errorf("a cluster that refuses the list offers %q", got)
	}
}

// The identity minted for the page may make every read of it, and lists nothing it does not read.
func TestAWorkloadShowGrantCoversEveryReadOfThePage(t *testing.T) {
	verbs := map[string][]string{}
	for _, rule := range provisionable["kube.workload.show"] {
		for _, resource := range rule.Resources {
			verbs[strings.TrimSuffix(resource+"."+rule.APIGroups[0], ".")] = rule.Verbs
		}
	}
	read := map[string]bool{}
	for _, k := range workloadKinds {
		c := newScriptedCluster(t)
		c.theWorkload(t, k.option, "it", nil, nil)
		workloadShown(t, plugin.SurfaceCLI, k.option, "it")
		for _, call := range kubectlCalls(t, c) {
			words := strings.Fields(call)
			read[words[1]] = true
			need := "list"
			if words[4] == "it" {
				need = "get"
			}
			if !slices.Contains(verbs[words[1]], need) {
				t.Errorf("the page of a %s makes %q, and the grant gives %v on it", k.option, call, verbs[words[1]])
			}
		}
	}
	for resource := range verbs {
		if !read[resource] {
			t.Errorf("the grant gives %s, which no page reads", resource)
		}
	}
}

// Every section of the overview that lists pods opens the page of one, as a list of them
// does: that is where the reason of the row is told in full.
func TestAPodIsShownFromEachSectionOfTheOverviewThatListsThem(t *testing.T) {
	actions := capabilityNamed(t, "kube.overview").Actions
	pod := map[string]string{"pod": "pod", "namespace": "namespace"}
	for _, section := range []string{"pods", "restarts", "failed", "starting"} {
		for _, want := range []plugin.Action{
			{Key: "enter", Label: "show", Target: "kube.pod.show", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: section},
			{Key: "L", Label: "log", Target: "kube.log.get", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: section},
		} {
			if !slices.ContainsFunc(actions, func(a plugin.Action) bool { return reflect.DeepEqual(a, want) }) {
				t.Errorf("the overview has no key %s on its section %s", want.Key, section)
			}
		}
	}
	for name, table := range map[string]view.Table{"why": podTrouble(nil, view.GradeFail, time.Now()), "restarts": podTable(nil, true)} {
		for _, column := range []string{"pod", "namespace"} {
			if columnNamed(table.Columns, column) < 0 {
				t.Errorf("a row of the table of %s has no %s", name, column)
			}
		}
	}
}
