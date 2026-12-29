package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// podNamed sets the one pod the cluster answers `get pod <name>` with in a namespace, or in
// the context's own when none is given.
func (c *scriptedCluster) podNamed(t *testing.T, ns, pod string) {
	t.Helper()
	name := "list-pod.json"
	if ns != "" {
		name = "list-pod." + ns + ".json"
	}
	c.write(t, name, pod)
}

func podShown(t *testing.T, sf plugin.Surface, values map[string]any) view.Sections {
	t.Helper()
	v, err := runPodShow(context.Background(), saReq(sf, false, values))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

func cardOf(t *testing.T, page view.Sections) map[string]string {
	t.Helper()
	return keyValues(t, page.Items[0].View)
}

// aCrashingPod has a container that was killed and waits to be started again, a sidecar that
// runs, and an init container that did its work.
func aCrashingPod(t *testing.T) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": "web-1", "namespace": "shop", "uid": "3f0c-77", "creationTimestamp": threeDaysAgo(),
			"ownerReferences": []obj{{"kind": "ReplicaSet", "name": "web-abc", "controller": true}, {"kind": "Node", "name": "n9"}}},
		"spec": obj{
			"nodeName": "n1", "serviceAccountName": "shop-web",
			"initContainers": []obj{
				{"name": "migrate", "image": "registry.example.com/migrate:1"},
				{"name": "proxy", "image": "registry.example.com/proxy:2", "restartPolicy": "Always"}},
			"containers": []obj{{"name": "app", "image": "registry.example.com/web:1.4.2",
				"resources": obj{"requests": obj{"memory": "128Mi", "cpu": "100m"}, "limits": obj{"memory": "256Mi"}}}},
			"volumes": []obj{
				{"name": "settings", "configMap": obj{"name": "web-settings", "items": []obj{{"key": "a", "path": "b"}}}},
				{"name": "tls", "secret": obj{"secretName": "web-tls"}},
				{"name": "data", "persistentVolumeClaim": obj{"claimName": "web-data"}},
				{"name": "tmp", "emptyDir": obj{}},
				{"name": "access", "projected": obj{"sources": []obj{{"serviceAccountToken": obj{"path": "token"}}, {"configMap": obj{"name": "kube-root-ca.crt"}}, {"secret": obj{"name": "extra"}}}}}},
		},
		"status": obj{
			"phase": "Running", "podIP": "10.1.0.7", "qosClass": "Burstable",
			"conditions": []obj{
				{"type": "Initialized", "status": "True"}, {"type": "PodScheduled", "status": "True"},
				{"type": "Ready", "status": "False", "reason": "ContainersNotReady", "message": "containers with unready status: [app]", "lastTransitionTime": ago(5 * time.Minute)},
				{"type": "DisruptionTarget", "status": "False"}},
			"initContainerStatuses": []obj{
				{"name": "migrate", "ready": true, "state": obj{"terminated": obj{"reason": "Completed", "exitCode": 0, "finishedAt": ago(72 * time.Hour)}}},
				{"name": "proxy", "ready": true, "started": true, "state": obj{"running": obj{}}}},
			"containerStatuses": []obj{{
				"name": "app", "restartCount": 12, "state": obj{"waiting": obj{"reason": "CrashLoopBackOff", "message": "back-off 5m0s"}},
				"lastState": obj{"terminated": obj{"reason": "OOMKilled", "exitCode": 137, "finishedAt": ago(5 * time.Minute)}}}},
		},
	})
}

func TestAPodIsShownWithWhatExplainsItsFault(t *testing.T) {
	c := newScriptedCluster(t)
	c.podNamed(t, "shop", aCrashingPod(t))
	c.listIn(t, "events", "shop",
		jsonOf(t, obj{"type": "Normal", "reason": "Pulled", "message": "image present", "lastTimestamp": ago(time.Hour), "involvedObject": obj{"kind": "Pod", "name": "web-1"}}),
		eventFx(t, "shop", "web-1"))
	page := podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "web-1", "namespace": "shop"})
	var ids []string
	for _, s := range page.Items {
		ids = append(ids, s.ID)
	}
	if want := []string{"pod", "containers", "conditions", "volumes", "events"}; !slices.Equal(ids, want) {
		t.Fatalf("sections = %v, want %v", ids, want)
	}
	card := cardOf(t, page)
	for key, want := range map[string]string{
		"pod": "web-1", "namespace": "shop", "status": "CrashLoopBackOff", "why": "app: last exit 137 OOMKilled, 5m ago", "ready": "1/2", "restarts": "12",
		"age": "3d", "node": "n1", "ip": "10.1.0.7", "controller": "ReplicaSet/web-abc", "service account": "shop-web", "qos": "Burstable",
	} {
		if card[key] != want {
			t.Errorf("%s = %q, want %q", key, card[key], want)
		}
	}
	kv := page.Items[0].View.(view.KeyValue)
	if got := kv.Grade(slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "status" })); got != view.GradeFail {
		t.Errorf("the status is graded %q, want fail", got)
	}

	containers := sectionTable(t, page, "containers")
	for row, want := range []map[string]string{
		{"container": "migrate", "kind": "init", "image": "registry.example.com/migrate:1", "ready": "yes", "state": "Completed", "restarts": "0", "last run": "exit 0 Completed, 3d ago", "requests": "", "limits": ""},
		{"container": "proxy", "kind": "sidecar", "ready": "yes", "state": "Running", "last run": ""},
		{"container": "app", "kind": "", "image": "registry.example.com/web:1.4.2", "ready": "no", "state": "CrashLoopBackOff", "restarts": "12",
			"last run": "exit 137 OOMKilled, 5m ago", "requests": "cpu 100m, memory 128Mi", "limits": "memory 256Mi"},
	} {
		for column, w := range want {
			if got := cellOf(t, containers, row, column); got != w {
				t.Errorf("container %d: %s = %q, want %q", row, column, got, w)
			}
		}
	}
	at := columnNamed(containers.Columns, "state")
	if a, b, c := containers.Grade(0, at), containers.Grade(1, at), containers.Grade(2, at); a != view.GradeInfo || b != view.GradeOK || c != view.GradeFail {
		t.Errorf("the states are graded %q, %q and %q, want info, ok and fail", a, b, c)
	}

	conditions := sectionTable(t, page, "conditions")
	if len(conditions.Rows) != 1 || cellOf(t, conditions, 0, "condition") != "Ready" || cellOf(t, conditions, 0, "message") != "containers with unready status: [app]" ||
		cellOf(t, conditions, 0, "since") != "5m" {
		t.Errorf("conditions = %v, want the one that does not hold", conditions.Rows)
	}

	var volumes []string
	for _, row := range sectionTable(t, page, "volumes").Rows {
		volumes = append(volumes, strings.Join(row, " "))
	}
	if want := []string{"settings ConfigMap web-settings", "tls Secret web-tls", "data PersistentVolumeClaim web-data", "tmp emptyDir ",
		"access projected ConfigMap/kube-root-ca.crt, Secret/extra"}; !slices.Equal(volumes, want) {
		t.Errorf("volumes = %q, want %q", volumes, want)
	}

	events := sectionTable(t, page, "events")
	if len(events.Rows) != 2 || cellOf(t, events, 0, "reason") != "BackOff" || cellOf(t, events, 1, "reason") != "Pulled" {
		t.Errorf("events = %v, want both, the last one first", events.Rows)
	}
	if !events.Columns[columnNamed(events.Columns, "message")].Whole {
		t.Error("the message of an event is cut to the width, and it is what the page is read for")
	}
	calls := kubectlCalls(t, c)
	if len(calls) != 2 || !strings.Contains(calls[1], "--field-selector=involvedObject.uid=3f0c-77 ") || !strings.Contains(calls[1], "--namespace=shop") {
		t.Errorf("kubectl was asked %q, want the pod and the events of that very pod", calls)
	}
}

// What a pod is run with and what its programs print hold a password often enough, and this
// read asks nobody. None of it is on the page, whoever reads it and wherever in the pod it is.
func TestAPodShowsNothingItWasGivenNorAnythingItPrinted(t *testing.T) {
	planted := 0
	secret := func(where string) string {
		planted++
		return fmt.Sprintf("hidden%d-%s", planted, strings.ReplaceAll(where, " ", "-"))
	}
	run := func(name string) obj {
		return obj{
			"name": name, "image": "registry.example.com/web:1", "command": []string{"/bin/app", secret(name + " command")}, "args": []string{secret(name + " argument")},
			"env":             []obj{{"name": "PASSWORD", "value": secret(name + " environment")}},
			"livenessProbe":   obj{"exec": obj{"command": []string{secret(name + " probe")}}, "httpGet": obj{"httpHeaders": []obj{{"name": "Authorization", "value": secret(name + " header")}}}},
			"lifecycle":       obj{"postStart": obj{"exec": obj{"command": []string{secret(name + " hook")}}}},
			"workingDir":      secret(name + " folder"),
			"resources":       obj{"requests": obj{"cpu": "1"}},
			"restartPolicy":   "Always",
			"securityContext": obj{"seLinuxOptions": obj{"user": secret(name + " context")}},
		}
	}
	ended := func(where string) obj {
		return obj{"terminated": obj{"reason": "Error", "exitCode": 1, "message": secret(where + " last words"), "finishedAt": ago(time.Minute)}}
	}
	waits := func(reason string) obj {
		return obj{"waiting": obj{"reason": reason, "message": secret("what the runtime says of " + reason)}}
	}
	pod := func(setup, app obj) string {
		return jsonOf(t, obj{
			"metadata": obj{"name": "web-1", "namespace": "shop", "uid": "3f0c-77", "labels": obj{"token": secret("label")},
				"annotations": obj{"example.com/token": secret("annotation"), "kubernetes.io/config.mirror": secret("mirror")}},
			"spec": obj{
				"nodeName": "n1", "containers": []obj{run("app"), run("side")}, "initContainers": []obj{run("setup")},
				"volumes": []obj{
					{"name": "store", "csi": obj{"driver": "secrets.example.com", "volumeAttributes": obj{"token": secret("volume attribute")}}},
					{"name": "folder", "hostPath": obj{"path": secret("host path")}},
					{"name": "settings", "configMap": obj{"name": "web-settings", "items": []obj{{"key": secret("key"), "path": "x"}}}}},
			},
			"status": obj{"phase": "Running",
				"initContainerStatuses": []obj{{"name": "setup", "state": setup, "lastState": ended("setup before")}},
				"containerStatuses": []obj{
					{"name": "app", "state": app, "lastState": ended("app")}, {"name": "side", "state": ended("side")}}},
		})
	}
	done := obj{"terminated": obj{"reason": "Completed", "exitCode": 0, "message": secret("setup last words")}}
	printed, quoted := secret("what a probe printed"), secret("what the runtime could not run")
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		for at, waiting := range []string{"RunContainerError", "CreateContainerError", "PostStartHookError", "SomethingNew",
			"CrashLoopBackOff", "RunContainerError", "CreateContainerError", "PostStartHookError", "SomethingNew"} {
			// The first four in the init container, which is the one a pod is worded from
			// while it has not done its work.
			row, setup, app := 0, waits(waiting), waits("PodInitializing")
			if at >= 4 {
				row, setup, app = 1, done, waits(waiting)
			}
			c := newScriptedCluster(t)
			c.podNamed(t, "", pod(setup, app))
			c.listIn(t, "events", "shop", jsonOf(t, obj{"type": "Warning", "reason": "Unhealthy", "message": "Liveness probe failed: " + printed, "lastTimestamp": ago(time.Minute)}),
				jsonOf(t, obj{"type": "Warning", "reason": "Failed", "message": "Error: unable to start container process: exec: \"" + quoted + "\": not found", "lastTimestamp": ago(time.Minute)}))
			page := podShown(t, sf, map[string]any{"pod": "web-1"})
			answered := jsonOf(t, page)
			if got := cellOf(t, sectionTable(t, page, "containers"), row, "state"); got != waiting {
				t.Fatalf("the container is %q, so the page proves nothing of %s", got, waiting)
			}
			if sf != plugin.SurfaceMCP {
				// A person has the terminal it was printed on, or can have, as in kube.event.list.
				if !strings.Contains(answered, printed) {
					t.Errorf("%v: a person is not shown why the probe failed", sf)
				}
				answered = strings.NewReplacer(printed, "", quoted, "").Replace(answered)
			}
			if at := strings.Index(answered, "hidden"); at >= 0 {
				t.Errorf("%v, %s: the page has %q", sf, waiting, answered[at:min(len(answered), at+60)])
			}
			warned := slices.ContainsFunc(sectionTable(t, page, "events").Warnings, func(w view.Error) bool {
				return w.Code == "kube.events.output" && strings.Contains(w.Hint, "rta kube pod show")
			})
			if warned != (sf == plugin.SurfaceMCP) {
				t.Errorf("%v: the page says that something of an event was left out: %v", sf, warned)
			}
		}
	}
	if planted < 30 {
		t.Errorf("%d values planted, which leaves some of the pod out", planted)
	}
	for _, text := range []string{capabilityNamed(t, "kube.pod.show").Description, capabilityNamed(t, "kube.pod.show").Agent} {
		for _, word := range []string{"nvironment", "ommand", "nnotations"} {
			if !strings.Contains(text, word) {
				t.Errorf("the text never says that %q is not shown: %s", word, text)
			}
		}
	}
}

// The waits whose message is the kubelet's own, about the image or a thing the pod names, are
// the ones a person came to read.
func TestAPodSaysWhichImageOrWhichSecretItWaitsFor(t *testing.T) {
	for reason, message := range map[string]string{
		"ImagePullBackOff":           `Back-off pulling image "registry.example.com/web:9"`,
		"ErrImagePull":               "registry.example.com/web:9: not found",
		"InvalidImageName":           "couldn't parse image name",
		"CreateContainerConfigError": `secret "web-tls" not found`,
	} {
		c := newScriptedCluster(t)
		c.podNamed(t, "", jsonOf(t, obj{"metadata": obj{"name": "web-1", "namespace": "shop", "uid": "u"}, "spec": obj{"containers": []obj{{"name": "app"}}},
			"status": obj{"phase": "Pending", "containerStatuses": []obj{{"name": "app", "state": obj{"waiting": obj{"reason": reason, "message": message}}}}}}))
		card := cardOf(t, podShown(t, plugin.SurfaceMCP, map[string]any{"pod": "web-1"}))
		if card["status"] != reason || card["why"] != message {
			t.Errorf("%s: status %q, why %q, want the reason and %q", reason, card["status"], card["why"], message)
		}
	}
}

// A pod nothing has started yet has containers and no word on them, and a condition that holds
// and is a fault for it is shown beside the ones that do not.
func TestAPodThatHasNotStartedAndOneThatIsMadeToLeave(t *testing.T) {
	c := newScriptedCluster(t)
	c.podNamed(t, "", jsonOf(t, obj{"metadata": obj{"name": "web-1", "namespace": "shop", "uid": "u"}, "spec": obj{"containers": []obj{{"name": "app", "image": "web:1"}}},
		"status": obj{"phase": "Pending", "conditions": []obj{
			{"type": "PodScheduled", "status": "False", "reason": "Unschedulable", "message": noNode},
			{"type": "DisruptionTarget", "status": "True", "reason": "PreemptionByScheduler", "message": "preempting to accommodate a higher priority pod"}}}}))
	page := podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "web-1"})
	card := cardOf(t, page)
	if card["status"] != "Pending" || card["why"] != noNode || card["node"] != "" || card["controller"] != "" || card["ready"] != "0/1" {
		t.Errorf("card = %v", card)
	}
	containers := sectionTable(t, page, "containers")
	for _, column := range []string{"ready", "state", "restarts", "last run"} {
		if got := cellOf(t, containers, 0, column); got != "" {
			t.Errorf("%s = %q of a container nothing was said of", column, got)
		}
	}
	conditions := sectionTable(t, page, "conditions")
	if len(conditions.Rows) != 2 || cellOf(t, conditions, 1, "condition") != "DisruptionTarget" {
		t.Errorf("conditions = %v, want the disruption among them", conditions.Rows)
	}
	for _, s := range page.Items {
		if s.ID == "volumes" {
			t.Error("a pod with no volume has a section for them")
		}
	}
	if got := sectionTable(t, page, "events").Empty; got != "no events, which a cluster keeps for an hour unless it is told otherwise" {
		t.Errorf("events: %q", got)
	}
}

// Running is the word for a container whose readiness probe fails too, and green beside it
// would say that it serves.
func TestAContainerThatRunsAndIsNotReadyIsNotDrawnAsServing(t *testing.T) {
	c := newScriptedCluster(t)
	c.podNamed(t, "", jsonOf(t, obj{"metadata": obj{"name": "web-1", "namespace": "shop", "uid": "u"}, "spec": obj{"containers": []obj{{"name": "app"}, {"name": "side"}}},
		"status": obj{"phase": "Running", "containerStatuses": []obj{
			{"name": "app", "ready": false, "state": obj{"running": obj{}}}, {"name": "side", "ready": true, "state": obj{"running": obj{}}}}}}))
	containers := sectionTable(t, podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "web-1"}), "containers")
	at := columnNamed(containers.Columns, "state")
	if app, side := containers.Grade(0, at), containers.Grade(1, at); app == view.GradeOK || side != view.GradeOK {
		t.Errorf("the one not ready is graded %q and the one ready %q", app, side)
	}
}

func TestAPodOfAKubeletsOwnHasItsEventsUnderItsHash(t *testing.T) {
	for mirror, want := range map[string]string{
		"0f3c9a":                                 "=involvedObject.uid=0f3c9a ",
		"0f3c9a,involvedObject.name=payments-db": "=involvedObject.uid=u ",
	} {
		c := newScriptedCluster(t)
		c.podNamed(t, "kube-system", jsonOf(t, obj{"metadata": obj{"name": "etcd-cp-1", "namespace": "kube-system", "uid": "u",
			"annotations": obj{"kubernetes.io/config.mirror": mirror}}}))
		page := podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "etcd-cp-1", "namespace": "kube-system"})
		if slices.ContainsFunc(page.Items, func(s view.Section) bool { return s.ID == "conditions" }) {
			t.Error("a pod whose every condition holds has a section for those that do not")
		}
		if calls := c.listed(t, "events"); len(calls) != 1 || !strings.Contains(calls[0], want) {
			t.Errorf("mirror %q: the events were asked for as %q, want %q", mirror, calls, want)
		}
	}
}

func TestAPodIsShownWithoutTheEventsItsReaderMayNotHave(t *testing.T) {
	c := newScriptedCluster(t)
	c.podNamed(t, "shop", aCrashingPod(t))
	c.failIn(t, "events", "shop")
	page := podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "web-1", "namespace": "shop"})
	if len(page.Warnings) != 1 || page.Warnings[0].Code != "kube.pod.events.unreadable" || !strings.Contains(page.Warnings[0].Message, "forbidden") {
		t.Errorf("warnings = %+v, want the events said not to be read", page.Warnings)
	}
	for _, s := range page.Items {
		if s.ID == "events" {
			t.Error("a section says there are no events, which nobody knows")
		}
	}
	c.failInWith(t, "events", "shop", serverUnauthorized)
	_, err := runPodShow(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"pod": "web-1", "namespace": "shop"}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "kube.auth.failed" {
		t.Errorf("err = %v, want the credential refused", err)
	}
}

func TestTheLastEventsOfAPodAreTheLastTenAndSayHowManyThereAre(t *testing.T) {
	c := newScriptedCluster(t)
	c.podNamed(t, "", aCrashingPod(t))
	var events []string
	for i := range 14 {
		events = append(events, jsonOf(t, obj{"type": "Normal", "reason": fmt.Sprintf("R%d", i), "lastTimestamp": ago(time.Duration(i) * time.Hour)}))
	}
	c.listIn(t, "events", "shop", events...)
	table := sectionTable(t, podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "web-1"}), "events")
	if len(table.Rows) != 10 || table.Total != 14 || cellOf(t, table, 0, "reason") != "R0" || cellOf(t, table, 9, "reason") != "R9" {
		t.Errorf("%d rows of %d: %v", len(table.Rows), table.Total, table.Rows)
	}
}

func TestAPodThatIsNotThereNamesTheListOfThoseThatAre(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "list-pod.fail", `Error from server (NotFound): pods "web-9" not found`)
	for _, tc := range []struct {
		sf            plugin.Surface
		values        map[string]any
		message, hint string
	}{
		{plugin.SurfaceCLI, map[string]any{"pod": "web-9", "namespace": "shop"}, `no pod called "web-9" in namespace shop`, "`rta kube pod list --namespace shop`"},
		{plugin.SurfaceMCP, map[string]any{"pod": "web-9", "namespace": "shop"}, `no pod called "web-9" in namespace shop`, "`kube_pod_list {\"namespace\":[\"shop\"]}`"},
		{plugin.SurfaceMCP, map[string]any{"pod": "web-9"}, `no pod called "web-9" in the current namespace`, `the "namespace" argument`},
	} {
		_, err := runPodShow(context.Background(), saReq(tc.sf, false, tc.values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kube.pod.notfound" || verr.Input != "pod" || verr.Message != tc.message || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%v %v: %+v, want %q and a hint with %s", tc.sf, tc.values, verr, tc.message, tc.hint)
		}
	}
}

// A name goes to kubectl as an argument of its own, where one that opens on a dash is a flag
// and one with a slash is a kind.
func TestAPodIsAskedForByNothingButAName(t *testing.T) {
	c := newScriptedCluster(t)
	for _, tc := range []struct {
		values map[string]any
		code   string
		input  string
	}{
		{map[string]any{"pod": "--kubeconfig=/tmp/mine"}, "kube.name.invalid", "pod"},
		{map[string]any{"pod": "-A"}, "kube.name.invalid", "pod"},
		{map[string]any{"pod": "secret/web-tls"}, "kube.name.invalid", "pod"},
		{map[string]any{"pod": "web-1 web-2"}, "kube.name.invalid", "pod"},
		{map[string]any{"pod": "could not be read — forbidden"}, "kube.name.invalid", "pod"},
		{map[string]any{"pod": "  "}, "kube.name.empty", "pod"},
		{map[string]any{"pod": "web-1", "namespace": "-A"}, "kube.name.invalid", "namespace"},
		{map[string]any{"pod": "web-1", "namespace": "x/../../nodes"}, "kube.name.invalid", "namespace"},
		{map[string]any{"pod": "web-1", "context": "--as=admin"}, "kube.name.invalid", "context"},
	} {
		_, err := runPodShow(context.Background(), saReq(plugin.SurfaceMCP, false, tc.values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != tc.code || verr.Input != tc.input {
			t.Errorf("%v: err = %+v, want %s on %s", tc.values, verr, tc.code, tc.input)
		}
	}
	if calls := c.calls(t); len(calls) != 0 {
		t.Errorf("kubectl was run for a name that was refused: %q", calls)
	}
}

// The reasons and the names a pod carries are written by whoever may write its status or
// its owner, and are text on the page.
func TestWhatAStrangerWroteOfAPodIsText(t *testing.T) {
	const esc = "\x1b[2J\n"
	c := newScriptedCluster(t)
	c.podNamed(t, "", jsonOf(t, obj{
		"metadata": obj{"name": "web-1", "namespace": "shop", "uid": "u", "ownerReferences": []obj{{"kind": "Thing", "name": "a" + esc, "controller": true}}},
		"spec":     obj{"containers": []obj{{"name": "app", "image": "web:1" + esc, "resources": obj{"limits": obj{"cpu" + esc: "1"}}}}, "volumes": []obj{{"name": "v", "odd" + esc: obj{}}}},
		"status": obj{"phase": "Running", "message": "gone" + esc, "conditions": []obj{{"type": "Odd" + esc, "status": "False", "reason": "R" + esc, "message": "m" + esc}},
			"containerStatuses": []obj{{"name": "app", "state": obj{"waiting": obj{"reason": "W" + esc}}, "lastState": obj{"terminated": obj{"reason": "T" + esc, "exitCode": 1}}}}}}))
	page := podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "web-1"})
	check := func(where, text string) {
		if strings.ContainsAny(text, "\x1b\n") {
			t.Errorf("%s = %q, which the terminal would act on", where, text)
		}
	}
	for _, p := range page.Items[0].View.(view.KeyValue).Pairs {
		check(p.Key, p.Value)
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

// Of the namespace the call would read, since a pod of another one would not be found by it.
func TestAPodIsCompletedFromTheNamespaceItWillBeReadIn(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, "pods", podFx(t, "default", "api-0", "Running", true, 0, "", "n1"))
	c.listIn(t, "pods", "shop", podFx(t, "shop", "web-2", "Running", false, 3, "CrashLoopBackOff", "n1"), podFx(t, "shop", "web-1", "Running", true, 0, "", "n1"))
	pod := inputOf(capabilityNamed(t, "kube.pod.show"), "pod")
	if !pod.Live || !pod.Required || !pod.Positional {
		t.Errorf("the pod is %+v, want it given by its place and completed at a press alone", pod)
	}
	for _, tc := range []struct {
		values map[string]any
		want   []string
	}{
		{map[string]any{"namespace": "shop"}, []string{"web-1\tRunning", "web-2\tCrashLoopBackOff"}},
		{nil, []string{"api-0\tRunning"}},
		{map[string]any{"namespace": "-x"}, nil},
		{map[string]any{"context": "-x"}, nil},
	} {
		if got := pod.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, tc.values)); !slices.Equal(got, tc.want) {
			t.Errorf("%v offers %q, want %q", tc.values, got, tc.want)
		}
	}
	for _, call := range c.calls(t) {
		if strings.Contains(call, "--all-namespaces") {
			t.Errorf("%q read every namespace for a call that reads one", call)
		}
	}
	c.failIn(t, "pods", "shop")
	if got := pod.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": "shop"})); len(got) != 0 {
		t.Errorf("a cluster that refuses the list offers %q", got)
	}
}

// The page of a pod opens from its row, in the namespace of the row: it is on the row
// however the pods were listed, and the first to go where every row says the same.
func TestAPodIsShownFromItsRow(t *testing.T) {
	want := plugin.Action{Key: "enter", Label: "show", Target: "kube.pod.show", Source: plugin.ActionRow, Bare: true,
		Seed: map[string]string{"pod": "pod", "namespace": "namespace"}}
	if got := capabilityNamed(t, "kube.pod.list").Actions; !slices.ContainsFunc(got, func(a plugin.Action) bool { return reflect.DeepEqual(a, want) }) {
		t.Fatalf("kube.pod.list actions = %+v, want %+v among them", got, want)
	}
	c := newScriptedCluster(t)
	c.list(t, "pods", podFx(t, "shop", "web-1", "Running", true, 0, "", "n1"))
	c.podNamed(t, "shop", aCrashingPod(t))
	for _, values := range []map[string]any{{"namespace": []string{"shop"}}, nil, {"all-namespaces": true}, {"namespace": []string{"shop", "lab"}}} {
		v, err := runPodList(context.Background(), saReq(plugin.SurfaceTUI, false, values))
		if err != nil {
			t.Fatal(err)
		}
		given := map[string]any{}
		for input, column := range want.Seed {
			given[input] = cellOf(t, v.(view.Table), 0, column)
		}
		if card := cardOf(t, podShown(t, plugin.SurfaceTUI, given)); card["pod"] != "web-1" || card["namespace"] != "shop" {
			t.Errorf("%v: the row opens %v, want the pod of the row", values, card)
		}
	}
}

func TestAtEightyColumnsAPodsContainersKeepTheirNameAndState(t *testing.T) {
	c := newScriptedCluster(t)
	c.podNamed(t, "", aCrashingPod(t))
	page := podShown(t, plugin.SurfaceCLI, map[string]any{"pod": "web-1"})
	kept := keptAtItsNarrowest(sectionTable(t, page, "containers"))
	if want := []string{"container", "ready", "state", "restarts", "last run"}; !slices.Equal(kept.names, want) || kept.width > 80 {
		t.Errorf("a short line keeps %v in %d columns, want %v in 80", kept.names, kept.width, want)
	}
}

func TestAPodShowGrantCoversThePodAndItsEvents(t *testing.T) {
	want := []policyRule{
		{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get"}},
		{APIGroups: []string{""}, Resources: []string{"events"}, Verbs: []string{"get", "list"}},
	}
	if got := provisionable["kube.pod.show"]; !reflect.DeepEqual(got, want) {
		t.Errorf("granted %+v, want %+v", got, want)
	}
}
