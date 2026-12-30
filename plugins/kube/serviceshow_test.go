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

// theService sets the one object that `get services web` finds in shop, of the ordinary sort
// but for what spec says.
func (c *scriptedCluster) theService(t *testing.T, spec obj) {
	t.Helper()
	whole := obj{"type": "ClusterIP", "clusterIP": "10.0.0.10", "selector": obj{"app": "web"}, "sessionAffinity": "None", "internalTrafficPolicy": "Cluster",
		"ports": []obj{{"name": "http", "port": 80, "targetPort": 8080, "protocol": "TCP"}}}
	for k, v := range spec {
		whole[k] = v
	}
	c.write(t, "list-services.shop.json", jsonOf(t, obj{
		"metadata": obj{"name": "web", "namespace": "shop", "uid": "u-s", "creationTimestamp": threeDaysAgo(), "annotations": obj{"note": "hunter2"}},
		"spec":     whole, "status": obj{}}))
}

func serviceShown(t *testing.T, sf plugin.Surface, values map[string]any) view.Sections {
	t.Helper()
	if values == nil {
		values = map[string]any{"name": "web", "namespace": "shop"}
	}
	v, err := runServiceShow(context.Background(), saReq(sf, false, values))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

// webPodFx is a pod of the Service with a port named http: one that serves, or one that waits.
func webPodFx(t *testing.T, name, waits string) string {
	t.Helper()
	p := workloadPodFx(t, name, "u-w", waits)
	return strings.Replace(p, `"containers":[{"name":"app"}]`, `"containers":[{"name":"app","ports":[{"name":"http","containerPort":8080,"protocol":"TCP"}]}]`, 1)
}

func named(target string) obj {
	return obj{"ports": []obj{{"port": 80, "targetPort": target, "protocol": "TCP"}}}
}

// What a request to the Service meets is what the page is opened for, and is its first line.
func TestAServiceSaysWhetherItReachesAPodThatIsReady(t *testing.T) {
	up, late := endpointFx("10.1.0.1", "web-1", isReady), endpointFx("10.1.0.2", "web-2", notYet)
	sidecar := strings.NewReplacer(`"name":"http"`, `"name":"proxy"`).Replace(webPodFx(t, "web-1", ""))
	sidecar = strings.Replace(sidecar, `"containers":[`, `"initContainers":[{"name":"mesh","restartPolicy":"Always","ports":[{"name":"http"}]},{"name":"init","ports":[{"name":"gone"}]}],"containers":[`, 1)
	for name, tc := range map[string]struct {
		spec      obj
		endpoints []obj
		pods      []string
		fails     string
		want      string
		grade     view.Grade
	}{
		"every one ready":           {nil, []obj{up}, []string{webPodFx(t, "web-1", "")}, "", "1/1 endpoints ready", view.GradeOK},
		"some of them":              {nil, []obj{up, late}, []string{webPodFx(t, "web-1", ""), webPodFx(t, "web-2", "CrashLoopBackOff")}, "", "1/2 endpoints ready", view.GradePlain},
		"none of them":              {nil, []obj{late}, []string{webPodFx(t, "web-2", "CrashLoopBackOff")}, "", "0/1 endpoints ready", view.GradeFail},
		"a selector of nothing":     {nil, nil, nil, "", "no pod matches its selector, app=web", view.GradeFail},
		"a pod with no address":     {nil, nil, []string{webPodFx(t, "web-1", "ImagePullBackOff")}, "", "no endpoint yet for 1 pod that matches its selector, app=web", view.GradeFail},
		"pods with no address":      {nil, nil, []string{webPodFx(t, "web-1", "X"), webPodFx(t, "web-2", "X")}, "", "no endpoint yet for 2 pods that match its selector, app=web", view.GradeFail},
		"a name outside":            {obj{"type": "ExternalName", "externalName": "db.example.com"}, []obj{up}, nil, "", "no pods to find: it is another name for db.example.com", view.GradePlain},
		"no selector":               {obj{"selector": nil}, []obj{endpointFx("192.0.2.1", "", isReady)}, nil, "", "1/1 endpoints ready, which it has from somebody else: it has no selector to find pods by", view.GradeOK},
		"no selector and nothing":   {obj{"selector": nil}, nil, nil, "", "no selector to find pods by, and no endpoint that somebody else gave it", view.GradeWarn},
		"no selector, unread":       {obj{"selector": nil}, nil, nil, endpointSlices, "no selector to find pods by, and its endpoints could not be read", view.GradeWarn},
		"a named target":            {named("http"), []obj{up}, []string{webPodFx(t, "web-1", "")}, "", "1/1 endpoints ready", view.GradeOK},
		"one that some declare":     {named("http"), []obj{up, late}, []string{webPodFx(t, "web-1", ""), workloadPodFx(t, "web-2", "u-w", "")}, "", "1/2 endpoints ready", view.GradePlain},
		"one of a sidecar":          {named("http"), []obj{up}, []string{sidecar}, "", "1/1 endpoints ready", view.GradeOK},
		"one of an init container":  {named("gone"), []obj{up}, []string{sidecar}, "", "1/1 endpoints ready, and port 80 leads nowhere: no pod has a port named gone", view.GradeFail},
		"one that no pod declares":  {named("web"), []obj{up}, []string{webPodFx(t, "web-1", "")}, "", "1/1 endpoints ready, and port 80 leads nowhere: no pod has a port named web", view.GradeFail},
		"one of another protocol":   {obj{"ports": []obj{{"port": 53, "targetPort": "http", "protocol": "UDP"}}}, []obj{up}, []string{webPodFx(t, "web-1", "")}, "", "1/1 endpoints ready, and port 53 leads nowhere: no pod has a port named http", view.GradeFail},
		"a named target, no pods":   {named("web"), []obj{up}, nil, "pods", "1/1 endpoints ready", view.GradeOK},
		"the endpoints are refused": {nil, nil, []string{webPodFx(t, "web-1", ""), webPodFx(t, "web-2", "X")}, endpointSlices, "1/2 pods of its selector ready, its endpoints could not be read", view.GradePlain},
		"both are":                  {nil, nil, nil, endpointSlices + " pods", "not known: neither its endpoints nor its pods could be read", view.GradeWarn},
		"none, and the pods are":    {nil, nil, nil, "pods", "no endpoint behind its selector, app=web", view.GradeFail},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.theService(t, tc.spec)
			c.listIn(t, endpointSlices, "shop", sliceFx(t, "shop", "web", tc.endpoints...))
			c.listIn(t, "pods", "shop", tc.pods...)
			for _, resource := range strings.Fields(tc.fails) {
				c.failIn(t, resource, "shop")
			}
			page := serviceShown(t, plugin.SurfaceCLI, nil)
			if got := cardOf(t, page)["status"]; got != tc.want || gradeOn(t, page, "status") != tc.grade {
				t.Errorf("status = %q graded %q, want %q graded %q", got, gradeOn(t, page, "status"), tc.want, tc.grade)
			}
		})
	}
}

func TestAServiceSaysWhereItIsReachedAndWhatItChangesOfARequest(t *testing.T) {
	c := newScriptedCluster(t)
	c.theService(t, nil)
	want := map[string]string{"status": "no pod matches its selector, app=web", "name": "web", "namespace": "shop", "type": "ClusterIP",
		"address": "10.0.0.10", "selector": "app=web", "ports": "http 80→8080/TCP", "age": "3d"}
	if got := cardOf(t, serviceShown(t, plugin.SurfaceCLI, nil)); !reflect.DeepEqual(got, want) {
		t.Errorf("an ordinary Service says %v, want %v", got, want)
	}
	c.theService(t, obj{"type": "LoadBalancer", "sessionAffinity": "ClientIP", "externalTrafficPolicy": "Local", "internalTrafficPolicy": "Local", "publishNotReadyAddresses": true})
	got := cardOf(t, serviceShown(t, plugin.SurfaceCLI, nil))
	for key, value := range map[string]string{"external": "pending", "session affinity": "ClientIP",
		"traffic policy": "Local: a request from outside and inside reaches only the pods of the node it comes to",
		"not ready pods": "are sent requests like the others, and are ready among its endpoints"} {
		if got[key] != value {
			t.Errorf("%s = %q, want %q", key, got[key], value)
		}
	}
}

// The pod that explains it is the first row, and has a page of its own a key away.
func TestTheEndpointsThatAreNotReadyComeFirstWithTheirPod(t *testing.T) {
	c := newScriptedCluster(t)
	c.theService(t, nil)
	on := func(node string, e obj) obj { e["nodeName"] = node; return e }
	c.listIn(t, endpointSlices, "shop",
		sliceFx(t, "shop", "web", on("n1", endpointFx("10.1.0.1", "web-1", isReady)), on("n2", endpointFx("10.1.0.2", "web-2", notYet)), endpointFx("10.1.0.9", "web-9", leaving)),
		sliceFx(t, "shop", "web", on("n1", endpointFx("fd00::1", "web-1", isReady))))
	done := strings.Replace(webPodFx(t, "web-4", "X"), `"phase":"Running"`, `"phase":"Succeeded"`, 1)
	left := strings.Replace(webPodFx(t, "web-5", "X"), `"metadata":{`, `"metadata":{"deletionTimestamp":"`+ago(time.Second)+`",`, 1)
	c.listIn(t, "pods", "shop", webPodFx(t, "web-1", ""), webPodFx(t, "web-2", "CrashLoopBackOff"), webPodFx(t, "web-3", "ImagePullBackOff"), done, left)
	table := sectionTable(t, serviceShown(t, plugin.SurfaceCLI, nil), "endpoints")
	want := []string{
		"shop | web-2 | 10.1.0.2 | no | CrashLoopBackOff | n2",
		"shop | web-3 |  | no | ImagePullBackOff | n1",
		"shop | web-1 | 10.1.0.1, fd00::1 | yes | Running | n1"}
	if got := cellsOf(t, table, "namespace", "pod", "address", "ready", "status", "node"); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if why := cellsOf(t, table, "detail"); why[0] == "" || why[2] != "" {
		t.Errorf("the reasons are %q, want one of the pods that are not ready", why)
	}
	if got, want := capabilityNamed(t, "kube.service.show").Actions, onPods("endpoints"); !reflect.DeepEqual(got, want) {
		t.Errorf("the keys are %+v, want %+v", got, want)
	}

	var many []obj
	for i := range 30 {
		many = append(many, endpointFx(fmt.Sprintf("10.1.1.%d", i), fmt.Sprintf("web-%02d", i), isReady))
	}
	c.listIn(t, endpointSlices, "shop", sliceFx(t, "shop", "web", many...))
	c.listIn(t, "pods", "shop")
	if table := sectionTable(t, serviceShown(t, plugin.SurfaceCLI, nil), "endpoints"); len(table.Rows) != podsShown || table.Total != 30 {
		t.Errorf("%d rows of %d, want %d of 30", len(table.Rows), table.Total, podsShown)
	}
}

func TestEndpointsOfNoPodAreNamedByTheirAddress(t *testing.T) {
	c := newScriptedCluster(t)
	c.theService(t, obj{"selector": nil})
	c.listIn(t, endpointSlices, "shop", sliceFx(t, "shop", "web", endpointFx("192.0.2.1", "", isReady)))
	table := sectionTable(t, serviceShown(t, plugin.SurfaceCLI, nil), "endpoints")
	if title := table.Columns[table.TitleColumn()].Name; title != "address" || len(table.Rows) != 1 {
		t.Errorf("%v is named by its %s, want its address", table.Rows, title)
	}
}

func TestAServiceSaysWhatLeadsToIt(t *testing.T) {
	c := newScriptedCluster(t)
	c.theService(t, nil)
	c.listIn(t, ingressResource, "shop", ingressFx(t, "shop", "front", obj{"defaultBackend": backendFx("web", 80), "rules": []obj{
		ruleFx("shop.example.com", pathFx("/", "Prefix", backendFx("web", "http")), pathFx("/api", "Prefix", backendFx("api", 80))), ruleFx("bare.example.com")}}),
		ingressFx(t, "shop", "other", obj{"defaultBackend": backendFx("api", 80)}))
	c.listIn(t, routeResource, "shop", routeFx(t, "split", obj{"parentRefs": []obj{{"name": "public"}}, "hostnames": []string{"new.example.com"}, "rules": []obj{
		{"backendRefs": []obj{toFx("api", 80), toFx("web", 80)}}, {"backendRefs": []obj{toFx("web", 80, "namespace", "blog")}},
		{"backendRefs": []obj{{"group": "s.example.com", "kind": "Bucket", "name": "web"}}}}}))
	page := serviceShown(t, plugin.SurfaceCLI, nil)
	want := []string{
		"ingress | front | shop.example.com | / Prefix | web:http",
		"ingress | front | bare.example.com |  | web:80",
		"ingress | front | * | default backend | web:80",
		"httproute | split | new.example.com | / Prefix | api:80 (weight 1), web:80 (weight 1)"}
	if got := cellsOf(t, sectionTable(t, page, "routes"), "kind", "ingress", "host", "path", "backend"); !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	c.listIn(t, ingressResource, "shop")
	c.listIn(t, routeResource, "shop")
	if ids := sectionIDs(serviceShown(t, plugin.SurfaceCLI, nil)); slices.Contains(ids, "routes") {
		t.Errorf("nothing leads here, and the sections are %v", ids)
	}
	c.failInWith(t, routeResource, "shop", `error: the server doesn't have a resource type "httproutes"`)
	if ids := sectionIDs(serviceShown(t, plugin.SurfaceCLI, nil)); slices.Contains(ids, "routes") {
		t.Errorf("the cluster serves no HTTPRoute, and the sections are %v", ids)
	}
}

// A read that is refused is said where its part would be, and the rest of the page is as it was.
func TestAPartOfAServiceThatMayNotBeReadSaysSoInItsPlace(t *testing.T) {
	const missing = "kube.part.unreadable"
	for refused, part := range map[string]string{endpointSlices: "endpoints", "pods": "endpoints", ingressResource: "routes", routeResource: "routes", "events": "events"} {
		c := newScriptedCluster(t)
		c.theService(t, nil)
		c.listIn(t, endpointSlices, "shop", sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", isReady)))
		c.listIn(t, "pods", "shop", webPodFx(t, "web-1", ""))
		c.failIn(t, refused, "shop")
		page := serviceShown(t, plugin.SurfaceCLI, nil)
		table := sectionTable(t, page, part)
		if len(table.Warnings) != 1 || table.Warnings[0].Code != missing || !strings.Contains(table.Warnings[0].Message, "forbidden") {
			t.Errorf("%s: the warnings of %s are %+v, want that it could not be read", refused, part, table.Warnings)
		}
		want := 1
		if refused == endpointSlices {
			want = 0
		}
		if rows := sectionTable(t, page, "endpoints").Rows; len(rows) != want {
			t.Errorf("%s: the endpoints are %v, want the %d there are to be read", refused, rows, want)
		}
		c.failInWith(t, refused, "shop", serverUnauthorized)
		_, err := runServiceShow(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"name": "web", "namespace": "shop"}))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kube.auth.failed" {
			t.Errorf("%s: err = %v, want the credential refused", refused, err)
		}
	}
}

func TestAServiceShowsItsOwnEventsAndNothingOfItsAnnotations(t *testing.T) {
	c := newScriptedCluster(t)
	c.theService(t, nil)
	c.listIn(t, "events", "shop", jsonOf(t, obj{"metadata": obj{"namespace": "shop"}, "type": "Warning", "reason": "SyncLoadBalancerFailed",
		"message": "asked https://lb.example.com/v1?token=hunter2\x1b[2J", "involvedObject": obj{"kind": "Service", "name": "web", "uid": "u-s"}, "lastTimestamp": ago(time.Minute)}))
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
		page := serviceShown(t, sf, nil)
		events := sectionTable(t, page, "events")
		if len(events.Rows) != 1 || strings.Contains(cellOf(t, events, 0, "message"), "\x1b") {
			t.Fatalf("events = %v, want the one of the Service, as text", events.Rows)
		}
		if told := strings.Contains(jsonOf(t, page), "hunter2"); told != (sf == plugin.SurfaceCLI) {
			t.Errorf("%v is told the query of an address: %v", sf, told)
		}
		if sf == plugin.SurfaceMCP && (len(events.Warnings) != 1 || !strings.Contains(events.Warnings[0].Hint, "rta kube service show")) {
			t.Errorf("warnings = %+v, want whom to ask for the rest", events.Warnings)
		}
		if strings.Contains(jsonOf(t, page.Items[0]), "hunter2") {
			t.Error("an annotation is on the card")
		}
	}
}

// Everything beside the Service is asked for by what is the Service's own, in its namespace.
func TestAServiceReadsNoMoreThanWhatIsBehindIt(t *testing.T) {
	c := newScriptedCluster(t)
	c.currentContext("prod-eu", "shop")
	c.write(t, "list-services.json", `{"metadata":{"name":"web","namespace":"shop","uid":"u-s"},"spec":{"selector":{"tier":"front","app":"web"}}}`)
	serviceShown(t, plugin.SurfaceCLI, map[string]any{"name": "web"})
	calls := strings.ReplaceAll(strings.Join(kubectlCalls(t, c), "\n"), " --request-timeout=15s", "")
	for _, want := range []string{
		"get " + endpointSlices + " -o json --selector=kubernetes.io/service-name=web --namespace=shop",
		"get pods -o json --selector=app=web,tier=front --namespace=shop",
		"get events -o json --field-selector=involvedObject.uid=u-s --namespace=shop",
		"get " + ingressResource + " -o json --namespace=shop", "get " + routeResource + " -o json --namespace=shop"} {
		if !strings.Contains(calls, want) {
			t.Errorf("kubectl was not asked %q:\n%s", want, calls)
		}
	}
	if n := strings.Count(calls, "\n") + 1; n != 6 {
		t.Errorf("kubectl was run %d times, want 6:\n%s", n, calls)
	}
	for spec, reads := range map[string]int{`{"selector":null}`: 5, `{"type":"ExternalName","externalName":"db.example.com","selector":{"app":"web"}}`: 4} {
		c := newScriptedCluster(t)
		c.write(t, "list-services.json", `{"metadata":{"name":"web","namespace":"shop","uid":"u-s"},"spec":`+spec+`}`)
		serviceShown(t, plugin.SurfaceCLI, map[string]any{"name": "web"})
		if calls := kubectlCalls(t, c); len(calls) != reads {
			t.Errorf("%s: kubectl was run %d times, want %d: %q", spec, len(calls), reads, calls)
		}
	}
}

func TestAServiceThatIsNotThereNamesTheListOfThoseThatAre(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "list-services.fail", `Error from server (NotFound): services "wep" not found`)
	for _, tc := range []struct {
		sf            plugin.Surface
		values        map[string]any
		message, hint string
	}{
		{plugin.SurfaceCLI, map[string]any{"name": "wep", "namespace": "shop"}, `no service called "wep" in namespace shop`, "`rta kube service list --namespace shop` lists"},
		{plugin.SurfaceMCP, map[string]any{"name": "wep"}, `no service called "wep" in the current namespace`, `the "namespace" argument`},
	} {
		_, err := runServiceShow(context.Background(), saReq(tc.sf, false, tc.values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "kube.service.notfound" || verr.Input != "name" || verr.Message != tc.message || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%v %v: %+v, want %q and a hint with %s", tc.sf, tc.values, verr, tc.message, tc.hint)
		}
	}
}

func TestAServiceIsAskedForByNothingButAName(t *testing.T) {
	c := newScriptedCluster(t)
	for _, tc := range []struct {
		values map[string]any
		code   string
		input  string
	}{
		{map[string]any{"name": "--kubeconfig=/tmp/mine"}, "kube.name.invalid", "name"},
		{map[string]any{"name": "secret/web-tls"}, "kube.name.invalid", "name"},
		{map[string]any{"name": "web,other"}, "kube.name.invalid", "name"},
		{map[string]any{"name": " "}, "kube.name.empty", "name"},
		{map[string]any{"name": "web", "namespace": "x/../../nodes"}, "kube.name.invalid", "namespace"},
		{map[string]any{"name": "web", "context": "--as=admin"}, "kube.name.invalid", "context"},
	} {
		_, err := runServiceShow(context.Background(), saReq(plugin.SurfaceMCP, false, tc.values))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != tc.code || verr.Input != tc.input {
			t.Errorf("%v: err = %+v, want %s on %s", tc.values, verr, tc.code, tc.input)
		}
	}
	if calls := c.calls(t); len(calls) != 0 {
		t.Errorf("kubectl was run for a name that was refused: %q", calls)
	}
}

// The page opens from the row, in the namespace of the row, however the Services were listed.
func TestAServiceIsShownFromItsRow(t *testing.T) {
	want := []plugin.Action{{Key: "enter", Label: "show", Target: "kube.service.show", Source: plugin.ActionRow, Bare: true,
		Seed: map[string]string{"name": "service", "namespace": "namespace"}}}
	if got := capabilityNamed(t, "kube.service.list").Actions; !reflect.DeepEqual(got, want) {
		t.Fatalf("the keys of the list are %+v, want %+v", got, want)
	}
	c := newScriptedCluster(t)
	c.list(t, "services", clusterService(t, "shop", "web"))
	c.theService(t, nil)
	for _, values := range []map[string]any{nil, {"all-namespaces": true}, {"namespace": []string{"lab"}}} {
		table, given := servicesRead(t, plugin.SurfaceTUI, values), map[string]any{}
		for input, column := range want[0].Seed {
			given[input] = cellOf(t, table, 0, column)
		}
		if card := cardOf(t, serviceShown(t, plugin.SurfaceTUI, given)); card["name"] != "web" || card["namespace"] != "shop" {
			t.Errorf("%v: the row opens %v, want the Service of the row", values, card)
		}
	}
}

func TestAServiceIsCompletedFromTheNamespaceItWillBeReadIn(t *testing.T) {
	c := newScriptedCluster(t)
	c.listIn(t, "services", "shop", clusterService(t, "shop", "web"), serviceFx(t, "shop", "db", obj{"type": "ExternalName", "externalName": "db.example.com"}))
	c.listIn(t, endpointSlices, "shop", sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", isReady)))
	name := inputOf(capabilityNamed(t, "kube.service.show"), "name")
	if !name.Live || !name.Required || !name.Positional {
		t.Errorf("the name is %+v, want it given by its place and completed at a press alone", name)
	}
	offers := func(values map[string]any) []string {
		return name.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, values))
	}
	if got, want := offers(map[string]any{"namespace": "shop"}), []string{"db\tExternalName", "web\t1/1"}; !slices.Equal(got, want) {
		t.Errorf("offers %q, want %q", got, want)
	}
	for _, values := range []map[string]any{nil, {"namespace": "-x"}, {"context": "-x"}} {
		if got := offers(values); len(got) != 0 {
			t.Errorf("%v offers %q", values, got)
		}
	}
	c.failIn(t, "services", "shop")
	if got := offers(map[string]any{"namespace": "shop"}); len(got) != 0 {
		t.Errorf("a cluster that refuses the list offers %q", got)
	}
}

// grantCovers holds the identity minted for a page to the calls it made: each may be made with
// it, and it lists nothing that is not read.
func grantCovers(t *testing.T, id string, calls []string, name string) {
	t.Helper()
	verbs, read := map[string][]string{}, map[string]bool{}
	for _, rule := range provisionable[id] {
		for _, resource := range rule.Resources {
			verbs[strings.TrimSuffix(resource+"."+rule.APIGroups[0], ".")] = rule.Verbs
		}
	}
	for _, call := range calls {
		words, need := strings.Fields(call), "list"
		if words[4] == name {
			need = "get"
		}
		read[words[1]] = true
		if !slices.Contains(verbs[words[1]], need) {
			t.Errorf("%s makes %q, and the grant gives %v on it", id, call, verbs[words[1]])
		}
	}
	for resource := range verbs {
		if !read[resource] {
			t.Errorf("%s is granted %s, which it does not read", id, resource)
		}
	}
}

func TestAServiceShowGrantCoversEveryReadOfThePage(t *testing.T) {
	c := newScriptedCluster(t)
	c.theService(t, nil)
	serviceShown(t, plugin.SurfaceCLI, nil)
	grantCovers(t, "kube.service.show", kubectlCalls(t, c), "web")
}

func TestAtEightyColumnsAnEndpointKeepsItsPodAndWhetherItIsReady(t *testing.T) {
	c := newScriptedCluster(t)
	c.theService(t, nil)
	c.listIn(t, endpointSlices, "shop", sliceFx(t, "shop", "web", endpointFx("10.244.118.201", "storefront-7c9f6d5b8-x2x4p", notYet)))
	kept := keptAtItsNarrowest(sectionTable(t, serviceShown(t, plugin.SurfaceCLI, nil), "endpoints"))
	if want := []string{"pod", "address", "ready", "status"}; !slices.Equal(kept.names, want) || kept.width > 80 {
		t.Errorf("a short line keeps %v in %d columns, want %v in 80", kept.names, kept.width, want)
	}
}
