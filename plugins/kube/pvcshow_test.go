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

const (
	claimResource  = "persistentvolumeclaims"
	volumeResource = "persistentvolumes"
	claimNode      = "raw_api_v1_nodes_n1_proxy_stats_summary"
)

// theClaim sets the one object that `get persistentvolumeclaims data` finds in shop: bound to
// pv-1, but for what spec and status say.
func (c *scriptedCluster) theClaim(t *testing.T, meta, spec, status obj) {
	t.Helper()
	whole := obj{
		"metadata": obj{"name": "data", "namespace": "shop", "uid": "u-c", "creationTimestamp": threeDaysAgo(), "annotations": obj{"note": "hunter2"}},
		"spec": obj{"storageClassName": "fast", "volumeName": "pv-1", "volumeMode": "Filesystem", "accessModes": []string{"ReadWriteOnce"},
			"resources": obj{"requests": obj{"storage": "10Gi"}}},
		"status": obj{"phase": "Bound", "capacity": obj{"storage": "10Gi"}},
	}
	for part, over := range map[string]obj{"metadata": meta, "spec": spec, "status": status} {
		for k, v := range over {
			whole[part].(obj)[k] = v
		}
	}
	c.write(t, "list-"+claimResource+".shop.json", jsonOf(t, whole))
}

func (c *scriptedCluster) theVolume(t *testing.T, policy, claim string) {
	t.Helper()
	c.write(t, "list-"+volumeResource+".json", jsonOf(t, obj{"metadata": obj{"name": "pv-1"}, "spec": obj{"persistentVolumeReclaimPolicy": policy,
		"claimRef": obj{"namespace": "shop", "name": "data", "uid": claim}, "csi": obj{"volumeAttributes": obj{"token": "hunter2"}}}}))
}

// mounterFx is a pod of shop on n1 that has volumes.
func mounterFx(t *testing.T, name, phase string, volumes ...obj) string {
	t.Helper()
	return jsonOf(t, obj{"metadata": obj{"name": name, "namespace": "shop", "creationTimestamp": threeDaysAgo()},
		"spec": obj{"nodeName": "n1", "containers": []obj{{"name": "app"}}, "volumes": volumes}, "status": obj{"phase": phase}})
}

func claimVolume(claim string) obj {
	return obj{"name": "v", "persistentVolumeClaim": obj{"claimName": claim}}
}

// measures sets what the kubelet of n1 says of claims of shop, in GiB used of ten.
func (c *scriptedCluster) measures(t *testing.T, used map[string]int) {
	t.Helper()
	var volumes []obj
	for claim, n := range used {
		for ns, more := range map[string]int{"shop": 0, "blog": -1} {
			volumes = append(volumes, obj{"name": "v", "usedBytes": (n + more) << 30, "capacityBytes": 10 << 30, "pvcRef": obj{"name": claim, "namespace": ns}})
		}
	}
	c.write(t, claimNode+".json", jsonOf(t, obj{"pods": []obj{{"volume": volumes}}}))
}

func claimShown(t *testing.T, sf plugin.Surface, values map[string]any) view.Sections {
	t.Helper()
	if values == nil {
		values = map[string]any{"name": "data", "namespace": "shop"}
	}
	v, err := runPVCShow(context.Background(), saReq(sf, false, values))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

func TestAClaimSaysWhatItIsWhoUsesItAndHowFullItIs(t *testing.T) {
	c := newScriptedCluster(t)
	c.theClaim(t, nil, nil, nil)
	c.theVolume(t, "Delete", "u-c")
	c.measures(t, map[string]int{"data": 8, "other": 1})
	c.listIn(t, "pods", "shop", mounterFx(t, "a-job", "Succeeded", claimVolume("data")), mounterFx(t, "db-0", "Running", claimVolume("data")),
		mounterFx(t, "web-0", "Running", claimVolume("other")), mounterFx(t, "web-1", "Running", obj{"name": "data", "secret": obj{"secretName": "data"}}))
	page := claimShown(t, plugin.SurfaceCLI, nil)
	want := map[string]string{"status": "Bound", "name": "data", "namespace": "shop", "used": "8.0 GiB of 10.0 GiB, 80%", "capacity": "10.0 GiB",
		"access modes": "ReadWriteOnce", "class": "fast", "volume": "pv-1", "reclaim policy": "Delete: deleting the claim deletes the volume and its data", "age": "3d"}
	if got := cardOf(t, page); !reflect.DeepEqual(got, want) {
		t.Errorf("the card is\n%v\nwant\n%v", got, want)
	}
	if status, used := gradeOn(t, page, "status"), gradeOn(t, page, "used"); status != view.GradeOK || used != view.GradeWarn {
		t.Errorf("graded %q and %q, want a claim that is well and a volume that fills", status, used)
	}
	if got := cellsOf(t, sectionTable(t, page, "pods"), "namespace", "pod"); !slices.Equal(got, []string{"shop | db-0", "shop | a-job"}) {
		t.Errorf("the pods are %q, want those that mount it, and the one that is over last", got)
	}
	if ids := sectionIDs(page); !slices.Equal(ids, []string{"claim", "pods"}) {
		t.Errorf("sections = %v, want no part there is nothing of", ids)
	}
	if strings.Contains(jsonOf(t, page), "hunter2") {
		t.Error("a value somebody stored is on the page")
	}
	if calls := kubectlCalls(t, c); len(calls) != 5 {
		t.Errorf("kubectl was run %d times, want 5: %q", len(calls), calls)
	}
}

func TestAClaimSaysWhyItHasNoFigure(t *testing.T) {
	running := mounterFx(t, "db-0", "Running", claimVolume("data"))
	for name, tc := range map[string]struct {
		spec  obj
		pods  []string
		fails string
		want  string
		asks  bool
	}{
		"no pod":             {nil, nil, "", "not measured: no running pod mounts it", false},
		"a pod that is over": {nil, []string{mounterFx(t, "a-job", "Failed", claimVolume("data"))}, "", "not measured: no running pod mounts it", false},
		"a raw device":       {obj{"volumeMode": "Block"}, []string{running}, "", "not measured: a raw block device has no filesystem", false},
		"none of it yet":     {nil, []string{running}, "", "not measured yet by the kubelet of n1", true},
		"no pod may be read": {nil, []string{running}, "list-pods.shop.fail", "not known: which pods mount it could not be read", false},
		"nor any kubelet":    {nil, []string{running}, claimNode + ".fail", "could not be read — ", true},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.theClaim(t, nil, tc.spec, nil)
			c.measures(t, map[string]int{"other": 1})
			c.listIn(t, "pods", "shop", tc.pods...)
			if tc.fails != "" {
				c.write(t, tc.fails, forbiddenIn("it", "shop"))
			}
			page := claimShown(t, plugin.SurfaceCLI, nil)
			if got := cardOf(t, page)["used"]; !strings.HasPrefix(got, tc.want) {
				t.Errorf("used = %q, want %q", got, tc.want)
			}
			if asked := len(c.rawCalls(t)) > 0; asked != tc.asks {
				t.Errorf("a kubelet was asked: %v, want %v", asked, tc.asks)
			}
		})
	}
	// The claim of an ephemeral volume is called by its pod and the volume.
	c := newScriptedCluster(t)
	c.theClaim(t, obj{"name": "db-0-scratch"}, nil, nil)
	c.measures(t, map[string]int{"db-0-scratch": 1})
	for kind, want := range map[string]string{"ephemeral": "1.0 GiB of 10.0 GiB, 10%", "emptyDir": "not measured: no running pod mounts it"} {
		c.listIn(t, "pods", "shop", mounterFx(t, "db-0", "Running", obj{"name": "scratch", kind: obj{}}))
		if got := cardOf(t, claimShown(t, plugin.SurfaceCLI, map[string]any{"name": "db-0-scratch", "namespace": "shop"}))["used"]; got != want {
			t.Errorf("used = %q beside a pod with an %s, want %q", got, kind, want)
		}
	}
}

func TestAClaimSaysWhatWaitsAndWhatBecomesOfItsData(t *testing.T) {
	c := newScriptedCluster(t)
	c.theClaim(t, obj{"deletionTimestamp": ago(2 * time.Hour)}, obj{"resources": obj{"requests": obj{"storage": "20Gi"}}}, obj{"conditions": []obj{
		{"type": "FileSystemResizePending", "status": "True", "message": "Waiting for user to (re-)start a pod\x1b[2J"}, {"type": "Resizing", "status": "True"},
		{"type": "ControllerResizeError", "status": "False", "message": "no"}, {"type": "ModifyingVolume", "status": "True"}}})
	c.theVolume(t, "Retain", "u-c")
	page := claimShown(t, plugin.SurfaceCLI, nil)
	card := cardOf(t, page)
	for key, want := range map[string]string{"capacity": "10.0 GiB", "requested": "20.0 GiB",
		"resize":         "FileSystemResizePending: Waiting for user to (re-)start a pod[2J; Resizing",
		"deletion":       "asked for 2h ago: it goes once no pod mounts it",
		"reclaim policy": "Retain: deleting the claim leaves the volume and its data"} {
		if card[key] != want {
			t.Errorf("%s = %q, want %q", key, card[key], want)
		}
	}
	for policy, want := range map[string]string{"Recycle": "Recycle: deleting the claim erases the data and leaves the volume", "Other": "Other", "": ""} {
		c.theVolume(t, policy, "u-c")
		if got := cardOf(t, claimShown(t, plugin.SurfaceCLI, nil))["reclaim policy"]; got != want {
			t.Errorf("reclaim policy = %q, want %q", got, want)
		}
	}
}

func TestAClaimThatIsNotBoundSaysWhatItHas(t *testing.T) {
	c := newScriptedCluster(t)
	c.theClaim(t, nil, obj{"volumeName": "", "storageClassName": nil}, obj{"phase": "Pending", "capacity": nil})
	c.listIn(t, "events", "shop", jsonOf(t, obj{"metadata": obj{"namespace": "shop"}, "type": "Normal", "reason": "FailedBinding",
		"message": "no persistent volumes available for this claim and no storage class is set", "involvedObject": obj{"kind": "PersistentVolumeClaim", "name": "data", "uid": "u-c"}, "lastTimestamp": ago(time.Minute)}))
	page := claimShown(t, plugin.SurfaceCLI, nil)
	card := cardOf(t, page)
	if _, has := card["volume"]; has || card["status"] != "Pending" || card["requested"] != "10.0 GiB" || card["class"] != "none" || card["capacity"] != "" {
		t.Errorf("the card is %v, want what was asked for and no volume", card)
	}
	if events := sectionTable(t, page, "events"); len(events.Rows) != 1 || !strings.HasPrefix(cellOf(t, events, 0, "message"), "no persistent volumes") {
		t.Errorf("events = %v, want the reason", events.Rows)
	}
	if got := c.listed(t, volumeResource); len(got) != 0 {
		t.Errorf("a volume was asked for with none named: %q", got)
	}

	c.theClaim(t, nil, nil, obj{"phase": "Lost"})
	c.write(t, "list-"+volumeResource+".fail", `Error from server (NotFound): persistentvolumes "pv-1" not found`)
	page = claimShown(t, plugin.SurfaceCLI, nil)
	if got := cardOf(t, page)["volume"]; got != "pv-1, which is not there" || len(page.Warnings) != 0 || gradeOn(t, page, "status") != view.GradeFail {
		t.Errorf("volume = %q with %+v, want that it is gone", got, page.Warnings)
	}
}

func TestAVolumeOfAnotherClaimIsSaidToBeAndNoMore(t *testing.T) {
	c := newScriptedCluster(t)
	c.theClaim(t, nil, nil, obj{"phase": "Pending"})
	c.theVolume(t, "Delete", "u-other")
	card := cardOf(t, claimShown(t, plugin.SurfaceCLI, nil))
	if _, has := card["reclaim policy"]; has || card["volume"] != "pv-1, which is another claim's" {
		t.Errorf("the card is %v, want the volume said to be another's", card)
	}
}

// Whoever writes a claim writes the name of its volume, which kubectl is given as an argument.
func TestTheVolumeOfAClaimIsAskedForByNothingButAName(t *testing.T) {
	for _, name := range []string{"--kubeconfig=/tmp/mine", "-A", "secrets/x", "pv 1"} {
		c := newScriptedCluster(t)
		c.theClaim(t, nil, obj{"volumeName": name}, nil)
		page := claimShown(t, plugin.SurfaceCLI, nil)
		if got := c.listed(t, volumeResource); len(got) != 0 {
			t.Errorf("kubectl was asked %q", got)
		}
		if len(page.Warnings) != 1 || !strings.HasPrefix(page.Warnings[0].Message, "the volume could not be read: ") {
			t.Errorf("%q: warnings = %+v, want that the volume was not read", name, page.Warnings)
		}
	}
}

// A credential of one namespace reads neither the volume nor a kubelet, and has the rest.
func TestAPartOfAClaimThatMayNotBeReadSaysSo(t *testing.T) {
	for refused, file := range map[string]string{"volume": "list-" + volumeResource + ".fail", "pods": "list-pods.shop.fail", "events": "list-events.shop.fail", "used": claimNode + ".fail"} {
		c := newScriptedCluster(t)
		c.theClaim(t, nil, nil, nil)
		c.theVolume(t, "Delete", "u-c")
		c.measures(t, map[string]int{"data": 1})
		c.listIn(t, "pods", "shop", mounterFx(t, "db-0", "Running", claimVolume("data")))
		c.write(t, file, forbiddenIn(refused, "shop"))
		page := claimShown(t, plugin.SurfaceCLI, nil)
		card, warnings := cardOf(t, page), page.Warnings
		switch refused {
		case "volume":
			if _, has := card["reclaim policy"]; has || card["volume"] != "pv-1" {
				t.Errorf("the card is %v, want the name of the volume alone", card)
			}
		case "used":
			if !strings.Contains(card["used"], "forbidden") {
				t.Errorf("used = %q, want that it could not be read", card["used"])
			}
			warnings = []view.Error{{Code: "kube.part.unreadable"}}
		default:
			warnings = sectionTable(t, page, refused).Warnings
		}
		if len(warnings) != 1 || warnings[0].Code != "kube.part.unreadable" || card["status"] != "Bound" {
			t.Errorf("%s: warnings = %+v, want that it could not be read, and the claim", refused, warnings)
		}
		c.write(t, file, serverUnauthorized)
		_, err := runPVCShow(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"name": "data", "namespace": "shop"}))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kube.auth.failed" {
			t.Errorf("%s: err = %v, want the credential refused", refused, err)
		}
	}
}

func TestAnAgentIsToldAClaimsEventsWithoutTheOptionsOfAMount(t *testing.T) {
	c := newScriptedCluster(t)
	c.theClaim(t, nil, nil, nil)
	c.listIn(t, "events", "shop", jsonOf(t, obj{"metadata": obj{"namespace": "shop"}, "type": "Warning", "reason": "ProvisioningFailed",
		"message": "asked https://storage.example.com/v1?token=hunter2", "involvedObject": obj{"kind": "PersistentVolumeClaim", "name": "data", "uid": "u-c"}, "lastTimestamp": ago(time.Minute)}))
	page := claimShown(t, plugin.SurfaceMCP, nil)
	if events := sectionTable(t, page, "events"); strings.Contains(jsonOf(t, page), "hunter2") || len(events.Warnings) != 1 || !strings.Contains(events.Warnings[0].Hint, "rta kube pvc show") {
		t.Errorf("events = %+v, want them without the query and whom to ask for the rest", events)
	}
}

func TestAClaimThatIsNotThereNamesTheListOfThoseThatAre(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "list-"+claimResource+".fail", `Error from server (NotFound): persistentvolumeclaims "dat" not found`)
	for _, tc := range []struct {
		values        map[string]any
		message, hint string
	}{
		{map[string]any{"name": "dat", "namespace": "shop"}, `no volume claim called "dat" in namespace shop`, "`rta kube pvc list --namespace shop` lists"},
		{map[string]any{"name": "dat"}, `no volume claim called "dat" in the current namespace`, "--namespace"},
	} {
		_, err := runPVCShow(context.Background(), saReq(plugin.SurfaceCLI, false, tc.values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kube.pvc.notfound" || verr.Input != "name" || verr.Message != tc.message || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%v: %+v, want %q and a hint with %s", tc.values, verr, tc.message, tc.hint)
		}
	}
	calls := len(c.calls(t))
	for _, values := range []map[string]any{{"name": "-A"}, {"name": "secrets/x"}, {"name": ""}, {"name": "data", "namespace": "x/../../nodes"}, {"name": "data", "context": "--as=admin"}} {
		var verr *view.Error
		if _, err := runPVCShow(context.Background(), saReq(plugin.SurfaceMCP, false, values)); !errors.As(err, &verr) || !strings.HasPrefix(verr.Code, "kube.name.") || verr.Input == "" {
			t.Errorf("%v: err = %+v, want the input refused", values, err)
		}
	}
	if got := c.calls(t); len(got) != calls {
		t.Errorf("kubectl was run for a name that was refused: %q", got[calls:])
	}
}

// The page opens from a row of either list of claims, in the namespace of the row.
func TestAClaimIsShownFromItsRow(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, claimResource, pvcFx(t, "shop", "data"))
	c.list(t, "nodes", nodeFx(t, "n1", "True", false, "", "v1.31.4"))
	c.theClaim(t, nil, nil, nil)
	c.write(t, claimNode+".json", jsonOf(t, obj{"pods": []obj{{"volume": []obj{{"usedBytes": 1, "capacityBytes": 2, "pvcRef": obj{"name": "data", "namespace": "shop"}}}}}}))
	for id, tc := range map[string]struct {
		run    plugin.Handler
		column string
	}{"kube.pvc.list": {runPVCList, "pvc"}, "kube.pvc.usage": {runPVCUsage, "claim"}} {
		want := []plugin.Action{{Key: "enter", Label: "show", Target: "kube.pvc.show", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"name": tc.column, "namespace": "namespace"}}}
		if got := capabilityNamed(t, id).Actions; !reflect.DeepEqual(got, want) {
			t.Fatalf("the keys of %s are %+v, want %+v", id, got, want)
		}
		v, err := tc.run(context.Background(), saReq(plugin.SurfaceTUI, false, nil))
		if err != nil {
			t.Fatal(err)
		}
		given := map[string]any{}
		for input, column := range want[0].Seed {
			given[input] = cellOf(t, v.(view.Table), 0, column)
		}
		if card := cardOf(t, claimShown(t, plugin.SurfaceTUI, given)); card["name"] != "data" || card["namespace"] != "shop" {
			t.Errorf("%s: the row opens %v, want the claim of the row", id, card)
		}
	}
	if got, want := capabilityNamed(t, "kube.pvc.show").Actions, onPods("pods"); !reflect.DeepEqual(got, want) {
		t.Errorf("the keys of the page are %+v, want %+v", got, want)
	}
}

func TestTheReadsOfAClaimAreOfItsNamespaceAndNoMore(t *testing.T) {
	c := newScriptedCluster(t)
	c.currentContext("prod-eu", "shop")
	c.write(t, "list-"+claimResource+".json", `{"metadata":{"name":"data","namespace":"shop","uid":"u-c"},"spec":{"volumeName":"pv-1"}}`)
	var pods []string
	for i := range 30 {
		pods = append(pods, mounterFx(t, fmt.Sprintf("web-%02d", i), "Pending", claimVolume("data")))
	}
	c.listIn(t, "pods", "shop", pods...)
	page := claimShown(t, plugin.SurfaceCLI, map[string]any{"name": "data"})
	if table := sectionTable(t, page, "pods"); len(table.Rows) != podsShown || table.Total != 30 {
		t.Errorf("%d rows of %d, want %d of 30", len(table.Rows), table.Total, podsShown)
	}
	calls := strings.ReplaceAll(strings.Join(kubectlCalls(t, c), "\n"), " --request-timeout=15s", "")
	for _, want := range []string{"get " + volumeResource + " -o json pv-1", "get pods -o json --namespace=shop",
		"get events -o json --field-selector=involvedObject.uid=u-c --namespace=shop"} {
		if !strings.Contains(calls, want) {
			t.Errorf("kubectl was not asked %q:\n%s", want, calls)
		}
	}
	if strings.Contains(calls, "--all-namespaces") {
		t.Errorf("every namespace was read for one claim:\n%s", calls)
	}
}

func TestAClaimIsCompletedFromTheNamespaceItWillBeReadIn(t *testing.T) {
	c := newScriptedCluster(t)
	c.listIn(t, claimResource, "shop", pvcFx(t, "shop", "data"))
	name := inputOf(capabilityNamed(t, "kube.pvc.show"), "name")
	if !name.Live || !name.Required || !name.Positional {
		t.Errorf("the name is %+v, want it given by its place and completed at a press alone", name)
	}
	for _, tc := range []struct {
		values map[string]any
		want   []string
	}{{map[string]any{"namespace": "shop"}, []string{"data\tBound"}}, {nil, nil}, {map[string]any{"namespace": "-x"}, nil}} {
		if got := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, tc.values)); !slices.Equal(got, tc.want) {
			t.Errorf("%v offers %q, want %q", tc.values, got, tc.want)
		}
	}
	c.failIn(t, claimResource, "shop")
	if got := name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": "shop"})); len(got) != 0 {
		t.Errorf("a cluster that refuses the list offers %q", got)
	}
}

// A Role reaches neither the volume nor a kubelet, and a rule for either would be one that only
// looks like a grant, or one that is every pod of the cluster.
func TestAClaimShowGrantCoversWhatARoleCan(t *testing.T) {
	c := newScriptedCluster(t)
	c.theClaim(t, nil, nil, nil)
	c.listIn(t, "pods", "shop", mounterFx(t, "db-0", "Running", claimVolume("data")))
	claimShown(t, plugin.SurfaceCLI, nil)
	calls := slices.DeleteFunc(kubectlCalls(t, c), func(call string) bool {
		return strings.HasPrefix(call, "get --raw ") || strings.HasPrefix(call, "get "+volumeResource+" ")
	})
	if len(calls) != 3 {
		t.Fatalf("the reads of the namespace are %q, want the claim, the pods and the events", calls)
	}
	grantCovers(t, "kube.pvc.show", calls, "data")
}
