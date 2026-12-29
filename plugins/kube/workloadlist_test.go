package main

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// objectFx is an object of three days with its own spec, status and generation.
func objectFx(t *testing.T, ns, name string, spec, status obj) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name, "namespace": ns, "creationTimestamp": threeDaysAgo(), "generation": 4},
		"spec":     spec, "status": status,
	})
}

func conditionFx(kind, status, reason string) obj {
	return obj{"type": kind, "status": status, "reason": reason, "lastTransitionTime": ago(2 * time.Hour)}
}

func workloadsRead(t *testing.T, sf plugin.Surface, values map[string]any) view.Table {
	t.Helper()
	v, err := runWorkloadList(context.Background(), saReq(sf, false, values))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Table)
}

// resourceOf is what kubectl is asked for a kind the input names.
func resourceOf(t *testing.T, kind string) string {
	t.Helper()
	at := slices.IndexFunc(workloadKinds, func(k workloadKind) bool { return k.option == kind })
	if at < 0 {
		t.Fatalf("no kind %q", kind)
	}
	return workloadKinds[at].resource
}

// Each rule, on an object that is in that state and no other. What `unhealthy` keeps is
// what is graded as something to look at, and nothing else is.
func TestAWorkloadSaysWhetherItRunsAsItIsMeantTo(t *testing.T) {
	rolling := func(extra obj) obj {
		return obj{"type": "RollingUpdate", "rollingUpdate": extra}
	}
	newRevision := func(status obj) obj {
		out := obj{"observedGeneration": 4, "currentRevision": "db-1", "updateRevision": "db-2"}
		maps.Copy(out, status)
		return out
	}
	const ok, info, running, plain, warn, fail = view.GradeOK, view.GradeInfo, view.GradeRunning, view.GradePlain, view.GradeWarn, view.GradeFail
	progressing := func(status, reason string) []obj { return []obj{conditionFx("Progressing", status, reason)} }
	for _, tc := range []struct {
		name, kind   string
		spec, status obj
		ready, said  string
		grade        view.Grade
		detail       string
	}{
		{"every replica ready", "deployment", obj{"replicas": 3}, obj{"readyReplicas": 3, "updatedReplicas": 3}, "3/3", "Ready", ok, ""},
		{"some replicas missing", "deployment", obj{"replicas": 3}, obj{"readyReplicas": 2, "updatedReplicas": 3}, "2/3", "Short", warn, ""},
		{"no replica", "deployment", obj{"replicas": 3}, obj{"updatedReplicas": 3}, "0/3", "Down", fail, ""},
		{"replaced and short for it", "deployment", obj{"replicas": 3},
			obj{"readyReplicas": 2, "updatedReplicas": 1, "conditions": progressing("True", "ReplicaSetUpdated")}, "2/3", "Rolling out", running, "1 of 3 updated"},
		{"replaced with every old pod kept", "deployment", obj{"replicas": 3},
			obj{"readyReplicas": 3, "updatedReplicas": 1, "conditions": progressing("True", "ReplicaSetUpdated")}, "3/3", "Rolling out", running, "1 of 3 updated"},
		{"a rollout given up on, with every old pod", "deployment", obj{"replicas": 3},
			obj{"readyReplicas": 3, "updatedReplicas": 1, "conditions": progressing("False", "ProgressDeadlineExceeded")},
			"3/3", "Rollout stuck", warn, "1 of 3 updated, ProgressDeadlineExceeded"},
		{"a quota refuses its pods", "deployment", obj{"replicas": 3},
			obj{"readyReplicas": 1, "updatedReplicas": 3, "conditions": []obj{conditionFx("ReplicaFailure", "True", "FailedCreate")}}, "1/3", "Short", warn, "FailedCreate"},
		{"paused on purpose", "deployment", obj{"replicas": 3, "paused": true},
			obj{"readyReplicas": 3, "updatedReplicas": 1, "conditions": progressing("Unknown", "DeploymentPaused")}, "3/3", "Paused", info, "1 of 3 updated"},
		{"scaled to nothing", "deployment", obj{"replicas": 0}, obj{}, "0/0", "Scaled to 0", info, ""},

		{"every replica ready", "statefulset", obj{"replicas": 3},
			obj{"readyReplicas": 3, "updatedReplicas": 3, "currentRevision": "db-1", "updateRevision": "db-1", "observedGeneration": 4}, "3/3", "Ready", ok, ""},
		{"a count nobody gave is one", "statefulset", obj{}, obj{"readyReplicas": 1, "observedGeneration": 4}, "1/1", "Ready", ok, ""},
		{"some replicas missing", "statefulset", obj{"replicas": 3},
			obj{"readyReplicas": 2, "currentRevision": "db-1", "updateRevision": "db-1", "observedGeneration": 4}, "2/3", "Short", warn, ""},
		{"no replica", "statefulset", obj{"replicas": 1}, obj{"observedGeneration": 4}, "0/1", "Down", fail, ""},
		{"a pod replaced", "statefulset", obj{"replicas": 3, "updateStrategy": rolling(obj{"partition": 0})},
			newRevision(obj{"readyReplicas": 2, "updatedReplicas": 1}), "2/3", "Rolling out", running, "1 of 3 updated"},
		{"between two pods", "statefulset", obj{"replicas": 3}, newRevision(obj{"readyReplicas": 3, "updatedReplicas": 1}), "3/3", "Rolling out", running, "1 of 3 updated"},
		{"a change its controller has not read", "statefulset", obj{"replicas": 3},
			obj{"readyReplicas": 3, "currentRevision": "db-1", "updateRevision": "db-1", "observedGeneration": 3}, "3/3", "Rolling out", running, ""},
		{"more down than a rollout takes", "statefulset", obj{"replicas": 3},
			newRevision(obj{"readyReplicas": 1, "updatedReplicas": 1}), "1/3", "Short", warn, "1 of 3 updated"},
		{"as many down as it lets a rollout take", "statefulset", obj{"replicas": 4, "updateStrategy": rolling(obj{"maxUnavailable": "50%"})},
			newRevision(obj{"readyReplicas": 2, "updatedReplicas": 1}), "2/4", "Rolling out", running, "1 of 4 updated"},
		// Its controller waits for the pod for good, and gives up on nothing.
		{"the one pod down in a rollout", "statefulset", obj{"replicas": 1}, newRevision(obj{"updatedReplicas": 1}), "0/1", "Down", fail, ""},
		{"held by its partition", "statefulset", obj{"replicas": 3, "updateStrategy": rolling(obj{"partition": 2})},
			newRevision(obj{"readyReplicas": 3, "updatedReplicas": 1}), "3/3", "Ready", ok, "1 of 3 updated, partition 2"},
		{"short above its partition", "statefulset", obj{"replicas": 3, "updateStrategy": rolling(obj{"partition": 1})},
			newRevision(obj{"readyReplicas": 2, "updatedReplicas": 1}), "2/3", "Rolling out", running, "1 of 3 updated, partition 1"},
		{"short with its partition reached", "statefulset", obj{"replicas": 3, "updateStrategy": rolling(obj{"partition": 2})},
			newRevision(obj{"readyReplicas": 2, "updatedReplicas": 1}), "2/3", "Short", warn, "1 of 3 updated, partition 2"},
		{"updated by hand", "statefulset", obj{"replicas": 3, "updateStrategy": obj{"type": "OnDelete"}},
			newRevision(obj{"readyReplicas": 3}), "3/3", "Ready", ok, "0 of 3 updated, OnDelete"},
		{"updated by hand and short", "statefulset", obj{"replicas": 3, "updateStrategy": obj{"type": "OnDelete"}},
			newRevision(obj{"readyReplicas": 2}), "2/3", "Short", warn, "0 of 3 updated, OnDelete"},
		{"scaled to nothing", "statefulset", obj{"replicas": 0}, newRevision(obj{}), "0/0", "Scaled to 0", info, ""},

		{"a pod on every node", "daemonset", obj{},
			obj{"desiredNumberScheduled": 5, "numberReady": 5, "updatedNumberScheduled": 5, "observedGeneration": 4}, "5/5", "Ready", ok, ""},
		{"a node without its pod", "daemonset", obj{},
			obj{"desiredNumberScheduled": 5, "numberReady": 4, "updatedNumberScheduled": 5, "observedGeneration": 4}, "4/5", "Short", warn, ""},
		{"no node with its pod", "daemonset", obj{},
			obj{"desiredNumberScheduled": 5, "updatedNumberScheduled": 5, "observedGeneration": 4}, "0/5", "Down", fail, ""},
		{"a node at a time", "daemonset", obj{"updateStrategy": rolling(obj{"maxUnavailable": 1, "maxSurge": 0})},
			obj{"desiredNumberScheduled": 5, "numberReady": 4, "updatedNumberScheduled": 2, "observedGeneration": 4}, "4/5", "Rolling out", running, "2 of 5 updated"},
		{"a share of the nodes at a time", "daemonset", obj{"updateStrategy": rolling(obj{"maxUnavailable": "30%"})},
			obj{"desiredNumberScheduled": 5, "numberReady": 3, "updatedNumberScheduled": 2, "observedGeneration": 4}, "3/5", "Rolling out", running, "2 of 5 updated"},
		{"more nodes down than that", "daemonset", obj{"updateStrategy": rolling(obj{"maxUnavailable": 1})},
			obj{"desiredNumberScheduled": 5, "numberReady": 2, "updatedNumberScheduled": 2, "observedGeneration": 4}, "2/5", "Short", warn, "2 of 5 updated"},
		{"a change its controller has not read", "daemonset", obj{},
			obj{"desiredNumberScheduled": 5, "numberReady": 5, "updatedNumberScheduled": 5, "observedGeneration": 3}, "5/5", "Rolling out", running, ""},
		{"updated by hand", "daemonset", obj{"updateStrategy": obj{"type": "OnDelete"}},
			obj{"desiredNumberScheduled": 5, "numberReady": 5, "updatedNumberScheduled": 1, "observedGeneration": 4}, "5/5", "Ready", ok, "1 of 5 updated, OnDelete"},
		{"no node it is for", "daemonset", obj{}, obj{"observedGeneration": 4}, "0/0", "No nodes", info, ""},

		{"done", "job", obj{"completions": 1},
			obj{"succeeded": 1, "startTime": ago(3 * time.Hour), "completionTime": ago(3*time.Hour - 3*time.Minute), "conditions": []obj{conditionFx("Complete", "True", "")}},
			"1/1", "Complete", info, "took 3m"},
		{"given up on", "job", obj{"completions": 1},
			obj{"failed": 7, "startTime": ago(3 * time.Hour), "conditions": []obj{conditionFx("FailureTarget", "True", "BackoffLimitExceeded"), conditionFx("Failed", "True", "BackoffLimitExceeded")}},
			"0/1", "Failed", fail, "BackoffLimitExceeded after 1h, 7 pods failed"},
		{"about to be given up on", "job", obj{"completions": 1},
			obj{"failed": 1, "conditions": []obj{conditionFx("FailureTarget", "True", "DeadlineExceeded")}}, "0/1", "Failing", fail, "DeadlineExceeded, 1 pod failed"},
		{"at work", "job", obj{"completions": 5}, obj{"active": 2, "succeeded": 3, "startTime": ago(3*time.Hour + time.Minute)}, "3/5", "Running", running, "for 3h"},
		{"done but for its last pods", "job", obj{"completions": 5}, obj{"succeeded": 5, "conditions": []obj{conditionFx("SuccessCriteriaMet", "True", "CompletionsReached")}}, "5/5", "Running", running, ""},
		{"held back", "job", obj{"completions": 1, "suspend": true}, obj{"conditions": []obj{conditionFx("Suspended", "True", "JobSuspended")}}, "0/1", "Suspended", info, ""},
		{"let go", "job", obj{"completions": 1}, obj{"active": 1, "conditions": []obj{conditionFx("Suspended", "False", "JobResumed")}}, "0/1", "Running", running, ""},
		{"a queue of work", "job", obj{"parallelism": 3}, obj{"active": 3}, "0/1 of 3", "Running", running, ""},
		{"no count given", "job", obj{"parallelism": 1}, obj{"active": 1}, "0/1", "Running", running, ""},

		{"the last run succeeded", "cronjob", obj{"schedule": "0 3 * * *", "timeZone": "Europe/Paris"},
			obj{"lastScheduleTime": ago(5 * time.Hour), "lastSuccessfulTime": ago(4 * time.Hour)}, "", "Scheduled", ok, "0 3 * * * Europe/Paris, last run 5h ago"},
		{"the last run failed", "cronjob", obj{"schedule": "@hourly"},
			obj{"lastScheduleTime": ago(5 * time.Hour), "lastSuccessfulTime": ago(29 * time.Hour)}, "", "Last run failed", fail, "@hourly, last run 5h ago"},
		{"no run ever succeeded", "cronjob", obj{"schedule": "@hourly"}, obj{"lastScheduleTime": ago(5 * time.Hour)}, "", "Last run failed", fail, "@hourly, last run 5h ago"},
		{"at work after a run that failed", "cronjob", obj{"schedule": "@hourly"},
			obj{"active": []obj{{"name": "backup-1"}}, "lastScheduleTime": ago(5 * time.Hour)}, "1 active", "Running", running, "@hourly, last run 5h ago"},
		{"its time has not come", "cronjob", obj{"schedule": "@yearly"}, obj{}, "", "Never ran", plain, "@yearly"},
		{"switched off after a run that failed", "cronjob", obj{"schedule": "@hourly", "suspend": true},
			obj{"lastScheduleTime": ago(5 * time.Hour)}, "", "Suspended", info, "@hourly, last run 5h ago"},
	} {
		t.Run(tc.kind+" "+tc.name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.list(t, resourceOf(t, tc.kind), objectFx(t, "apps", "db", tc.spec, tc.status))
			table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"kind": []string{tc.kind}})
			if len(table.Rows) != 1 {
				t.Fatalf("rows = %v, want the one object", table.Rows)
			}
			for column, want := range map[string]string{"name": "db", "ready": tc.ready, "status": tc.said, "age": "3d", "detail": tc.detail, "namespace": "apps"} {
				if got := cellOf(t, table, 0, column); got != want {
					t.Errorf("%s = %q, want %q", column, got, want)
				}
			}
			if got := table.Declared(0, columnNamed(table.Columns, "status")); got != tc.grade {
				t.Errorf("%q is declared %q, want %q", tc.said, got, tc.grade)
			}
			kept := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"kind": []string{tc.kind}, "unhealthy": true})
			if want := tc.grade == warn || tc.grade == fail; (len(kept.Rows) == 1) != want {
				t.Errorf("unhealthy keeps it: %v, want %v for %q", !want, want, tc.said)
			}
		})
	}
}

// mixedWorkloads is a namespace with one of each kind, two of them in trouble.
func mixedWorkloads(t *testing.T, c *scriptedCluster, ns string) {
	t.Helper()
	for resource, item := range map[string]string{
		"deployments.apps":  objectFx(t, ns, "web", obj{"replicas": 2}, obj{"readyReplicas": 2, "updatedReplicas": 2}),
		"statefulsets.apps": objectFx(t, ns, "db", obj{"replicas": 3}, obj{"readyReplicas": 1, "observedGeneration": 4}),
		"daemonsets.apps":   objectFx(t, ns, "agent", obj{}, obj{"desiredNumberScheduled": 2, "numberReady": 2, "updatedNumberScheduled": 2, "observedGeneration": 4}),
		"jobs.batch":        objectFx(t, ns, "migrate", obj{"completions": 1}, obj{"failed": 1, "conditions": []obj{conditionFx("Failed", "True", "DeadlineExceeded")}}),
		"cronjobs.batch":    objectFx(t, ns, "backup", obj{"schedule": "@daily"}, obj{}),
	} {
		c.listIn(t, resource, ns, item)
	}
}

func namesOn(t *testing.T, table view.Table) string {
	t.Helper()
	var out []string
	for i := range table.Rows {
		out = append(out, cellOf(t, table, i, "namespace")+"/"+cellOf(t, table, i, "kind")+"/"+cellOf(t, table, i, "name"))
	}
	return strings.Join(out, " ")
}

func TestEveryKindOfWorkloadIsInOneTableAndTheKindsNamedAreTheOnesRead(t *testing.T) {
	c := newScriptedCluster(t)
	mixedWorkloads(t, c, "shop")
	table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"namespace": "shop"})
	if got, want := namesOn(t, table), "shop/deployment/web shop/statefulset/db shop/daemonset/agent shop/cronjob/backup shop/job/migrate"; got != want {
		t.Errorf("the table holds %s, want %s", got, want)
	}
	if n := len(kubectlCalls(t, c)); n != 5 {
		t.Errorf("%d lists, want one for each kind", n)
	}
	c.write(t, "calls", "")
	table = workloadsRead(t, plugin.SurfaceMCP, map[string]any{"namespace": "shop", "kind": []any{"job", "statefulset"}})
	if got, want := namesOn(t, table), "shop/statefulset/db shop/job/migrate"; got != want {
		t.Errorf("the two kinds named give %s, want %s", got, want)
	}
	if calls := kubectlCalls(t, c); len(calls) != 2 {
		t.Errorf("two kinds were read with %q", calls)
	}
}

// The key gives the restart the row's own words, so a kind is said as that call takes it.
func TestAWorkloadIsRestartedFromItsRow(t *testing.T) {
	want := []plugin.Action{{Key: "R", Label: "restart", Target: "kube.rollout.restart", Source: plugin.ActionRow, Confirm: true,
		Seed: map[string]string{"name": "name", "namespace": "namespace", "kind": "kind"}}}
	if got := capabilityNamed(t, "kube.workload.list").Actions; !reflect.DeepEqual(got, want) {
		t.Errorf("the keys of a workload's row are %+v, want %+v", got, want)
	}
	c := newScriptedCluster(t)
	mixedWorkloads(t, c, "shop")
	table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"namespace": "shop"})
	var said []string
	for i := range table.Rows {
		said = append(said, cellOf(t, table, i, "kind"))
	}
	for _, kind := range restartKinds {
		if !slices.Contains(said, kind) {
			t.Errorf("the rows say %q, and a restart takes %q", said, kind)
		}
	}
}

func TestTheRowsOfWorkloadsAreInTheOrderOfNamespaceKindAndName(t *testing.T) {
	c := newScriptedCluster(t)
	fx := func(ns, name string) string {
		return objectFx(t, ns, name, obj{"replicas": 1}, obj{"readyReplicas": 1})
	}
	c.list(t, "deployments.apps", fx("shop", "web"), fx("shop", "api"), fx("blog", "web"))
	c.list(t, "statefulsets.apps", fx("shop", "api"), fx("blog", "db"))
	table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"all-namespaces": true})
	want := "blog/deployment/web blog/statefulset/db shop/deployment/api shop/deployment/web shop/statefulset/api"
	if got := namesOn(t, table); got != want {
		t.Errorf("rows = %s, want %s", got, want)
	}
}

// A credential that may read the Deployments and not the CronJobs is the ordinary
// restricted identity: the rest is on the page, and what is missing from it is named.
func TestAKindThatIsRefusedIsNamedAndTheOthersAreRead(t *testing.T) {
	c := newScriptedCluster(t)
	for _, ns := range []string{"blog", "shop"} {
		mixedWorkloads(t, c, ns)
	}
	c.failIn(t, "cronjobs.batch", "shop")
	for name, tc := range map[string]struct {
		values map[string]any
		rows   int
		says   string
	}{
		"one namespace": {map[string]any{"namespace": "shop"}, 4, "the CronJobs could not be read: "},
		"several":       {map[string]any{"namespace": []string{"shop", "blog"}}, 9, "the CronJobs of shop could not be read: "},
	} {
		table := workloadsRead(t, plugin.SurfaceMCP, tc.values)
		if len(table.Rows) != tc.rows || table.Total != tc.rows {
			t.Errorf("%s: %d rows and a total of %d, want %d", name, len(table.Rows), table.Total, tc.rows)
		}
		if len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.workload.unreadable" || table.Warnings[0].Advisory ||
			!strings.HasPrefix(table.Warnings[0].Message, tc.says) || !strings.Contains(table.Warnings[0].Message, "forbidden") ||
			!strings.Contains(table.Warnings[0].Hint, `the "kind" argument`) {
			t.Errorf("%s: warnings = %+v, want one that says %q and why", name, table.Warnings, tc.says)
		}
	}

	// Nothing is wrong in what was read, and that is no word on what was not.
	c.list(t, "jobs.batch")
	table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"namespace": "shop", "kind": []string{"job", "deployment", "cronjob"}, "unhealthy": true})
	if len(table.Rows) != 1 || table.Empty != "" {
		t.Errorf("rows = %v, empty = %q", table.Rows, table.Empty)
	}
	table = workloadsRead(t, plugin.SurfaceCLI, map[string]any{"namespace": "shop", "kind": []string{"deployment", "cronjob"}, "unhealthy": true})
	if len(table.Rows) != 0 || table.Empty != "" || len(table.Warnings) != 1 {
		t.Errorf("a page with a kind it could not read says %q (warnings %+v)", table.Empty, table.Warnings)
	}
}

// Every kind refused is the refusal, as it is for the one kind of the other lists, and a
// credential the cluster did not accept is the error of the call whichever read met it.
func TestNothingReadIsTheErrorAndSoIsARefusedCredential(t *testing.T) {
	c := newScriptedCluster(t)
	for _, resource := range []string{"jobs.batch", "cronjobs.batch"} {
		c.failIn(t, resource, "shop")
	}
	_, err := runWorkloadList(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": "shop", "kind": []string{"job", "cronjob"}}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "kube.denied" {
		t.Errorf("err = %v, want the refusal", err)
	}
	mixedWorkloads(t, c, "shop")
	c.failInWith(t, "statefulsets.apps", "shop", serverUnauthorized)
	_, err = runWorkloadList(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": "shop"}))
	if !errors.As(err, &verr) || verr.Code != "kube.auth.failed" {
		t.Errorf("err = %v, want the credential refused", err)
	}
}

// A cluster from before CronJobs has none of them, which is an answer. It is said all the
// same: kubectl says it as well of a credential that may not ask what is served, and a
// page with nothing on it would then be read as a cluster where nothing runs.
func TestAKindTheClusterDoesNotServeIsNoErrorAndIsSaid(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, "deployments.apps", objectFx(t, "shop", "web", obj{"replicas": 1}, obj{"readyReplicas": 1}))
	c.write(t, "list-cronjobs.batch.fail", `error: the server doesn't have a resource type "cronjobs"`)
	table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"namespace": []string{"blog", "shop"}, "kind": []string{"deployment", "cronjob"}})
	if len(table.Rows) != 2 || len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.kind.unserved" || !table.Warnings[0].Advisory ||
		!strings.Contains(table.Warnings[0].Message, "CronJobs") {
		t.Errorf("rows = %v, warnings = %+v, want the deployments and one word on the CronJobs", table.Rows, table.Warnings)
	}
	if table = workloadsRead(t, plugin.SurfaceCLI, map[string]any{"kind": []string{"cronjob"}}); len(table.Rows) != 0 || len(table.Warnings) != 1 {
		t.Errorf("asked for alone: rows = %v, warnings = %+v", table.Rows, table.Warnings)
	}
}

func TestAnEmptyListOfWorkloadsSaysWhatItLookedForAndWhetherAnythingRuns(t *testing.T) {
	c := newScriptedCluster(t)
	c.listIn(t, "deployments.apps", "shop",
		objectFx(t, "shop", "web", obj{"replicas": 1}, obj{"readyReplicas": 1}), objectFx(t, "shop", "api", obj{"replicas": 1}, obj{"readyReplicas": 1}))
	for name, tc := range map[string]struct {
		values map[string]any
		want   string
	}{
		"a namespace with nothing in it": {map[string]any{"namespace": "demo"}, "no workloads in namespace demo"},
		"every namespace":                {map[string]any{"all-namespaces": true}, "no workloads in any namespace"},
		"two kinds of it":                {map[string]any{"namespace": "shop", "kind": []string{"cronjob", "job"}}, "no CronJobs or Jobs in namespace shop"},
		"nothing wrong":                  {map[string]any{"namespace": "shop", "unhealthy": true}, "every workload in namespace shop runs as it is meant to (2 checked)"},
		"nothing wrong with nothing":     {map[string]any{"namespace": "demo", "unhealthy": true}, "no workloads in namespace demo"},
	} {
		if got := emptyOf(t, runWorkloadList, tc.values); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// A controller writes the reasons of its conditions, and whoever may write an object's
// status writes them too: they are text on the page and never an instruction to it.
func TestAReasonIsTextAndNotAnInstructionToTheTerminal(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, "jobs.batch", objectFx(t, "apps", "migrate", obj{}, obj{"conditions": []obj{conditionFx("Failed", "True", "Gone\x1b[2J\nhome")}}))
	table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{"kind": []string{"job"}})
	if got := cellOf(t, table, 0, "detail"); got != "Gone[2J home" {
		t.Errorf("detail = %q, want the reason on one line and nothing that does not print", got)
	}
}

// At 80 columns the columns that may go have gone, and the ones left are the name, what
// is ready and the status, for the longest words this list has beside a name of a usual
// length.
func TestAtEightyColumnsAWorkloadKeepsItsNameAndItsStatus(t *testing.T) {
	c := newScriptedCluster(t)
	const name = "keycloak-database"
	c.list(t, "statefulsets.apps", objectFx(t, "shop", name, obj{"replicas": 3}, obj{"readyReplicas": 2, "observedGeneration": 4}))
	c.list(t, "jobs.batch", objectFx(t, "shop", name, obj{}, obj{"conditions": []obj{conditionFx("Failed", "True", "BackoffLimitExceeded")}}))
	table := workloadsRead(t, plugin.SurfaceCLI, map[string]any{})
	kept := keptAtItsNarrowest(table)
	if want := []string{"kind", "name", "ready", "status", "age"}; !slices.Equal(kept.names, want) {
		t.Errorf("a short line keeps %v, want %v", kept.names, want)
	}
	if kept.width > 80 {
		t.Errorf("what a short line keeps is %d columns wide, want at most 80", kept.width)
	}
}

// narrowest is what is left of a table once a renderer has given up all it may, and how
// wide that is with two columns between two cells.
type narrowest struct {
	names []string
	width int
}

func keptAtItsNarrowest(table view.Table) narrowest {
	var out narrowest
	for i, c := range table.Columns {
		if slices.Contains(table.DropOrder(), i) {
			continue
		}
		wide := utf8.RuneCountInString(c.Name)
		for _, row := range table.Rows {
			wide = max(wide, utf8.RuneCountInString(row[i]))
		}
		out.names = append(out.names, c.Name)
		out.width += wide + 2
	}
	return out
}

// An agent that may read the Deployments of a namespace and nothing else is what the rules
// of a minted identity make: the capability's own are what it lists.
func TestAWorkloadGrantCoversEveryKindThatIsRead(t *testing.T) {
	granted := map[string]bool{}
	for _, rule := range provisionable["kube.workload.list"] {
		for _, resource := range rule.Resources {
			granted[resource+"."+rule.APIGroups[0]] = slices.Contains(rule.Verbs, "list")
		}
	}
	for _, k := range workloadKinds {
		if !granted[k.resource] {
			t.Errorf("the %s are read and %s is not granted: %v", k.plural(), k.resource, granted)
		}
	}
}

func TestTheKindsOfferedAreTheKindsRead(t *testing.T) {
	f := inputOf(capabilityNamed(t, "kube.workload.list"), "kind")
	if want := []string{"deployment", "statefulset", "daemonset", "job", "cronjob"}; f.Type != plugin.StringSlice || !slices.Equal(slices.Sorted(slices.Values(f.Options)), slices.Sorted(slices.Values(want))) {
		t.Errorf("kind is %+v, want a list of %v", f, want)
	}
}
