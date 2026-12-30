package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const endpointSlices = "endpointslices.discovery.k8s.io"

func serviceFx(t *testing.T, ns, name string, spec obj, ingress ...obj) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name, "namespace": ns, "creationTimestamp": threeDaysAgo()},
		"spec":     spec, "status": obj{"loadBalancer": obj{"ingress": ingress}},
	})
}

// clusterService is a Service of the ordinary sort, with a selector.
func clusterService(t *testing.T, ns, name string) string {
	t.Helper()
	return serviceFx(t, ns, name, obj{"type": "ClusterIP", "clusterIP": "10.0.0.10", "selector": obj{"app": name},
		"ports": []obj{{"port": 80, "targetPort": 8080, "protocol": "TCP"}}})
}

// sliceFx is an EndpointSlice of a Service; endpointFx is one of its endpoints, of a pod or,
// with no name, of an address somebody wrote.
func sliceFx(t *testing.T, ns, service string, endpoints ...obj) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata":  obj{"name": service + "-x7k2p", "namespace": ns, "labels": obj{"kubernetes.io/service-name": service}},
		"endpoints": endpoints,
	})
}

func endpointFx(address, pod string, conditions obj) obj {
	e := obj{"addresses": []string{address}, "conditions": conditions}
	if pod != "" {
		e["targetRef"] = obj{"kind": "Pod", "namespace": "shop", "name": pod}
	}
	return e
}

var (
	isReady = obj{"ready": true, "serving": true, "terminating": false}
	notYet  = obj{"ready": false, "serving": false, "terminating": false}
	leaving = obj{"ready": false, "serving": true, "terminating": true}
)

func servicesRead(t *testing.T, sf plugin.Surface, values map[string]any) view.Table {
	t.Helper()
	v, err := runServiceList(context.Background(), saReq(sf, false, values))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Table)
}

func TestAServiceSaysWhereItIsReachedAndOnWhichPorts(t *testing.T) {
	port := func(p int, target any, extra obj) obj {
		out := obj{"port": p, "targetPort": target, "protocol": "TCP"}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	for name, tc := range map[string]struct {
		item string
		want map[string]string
	}{
		"inside the cluster": {
			serviceFx(t, "shop", "s", obj{"type": "ClusterIP", "clusterIP": "10.0.0.10", "ports": []obj{port(443, 8443, nil), port(53, 53, obj{"protocol": "UDP"})}}),
			map[string]string{"type": "ClusterIP", "address": "10.0.0.10", "external": "", "ports": "443→8443/TCP, 53/UDP"}},
		"a port of the pod by its name": {
			serviceFx(t, "shop", "s", obj{"type": "ClusterIP", "clusterIP": "10.0.0.10", "externalIPs": []string{"192.0.2.7"}, "ports": []obj{port(80, "http", nil)}}),
			map[string]string{"external": "192.0.2.7", "ports": "80→http/TCP"}},
		"headless": {
			serviceFx(t, "shop", "s", obj{"type": "ClusterIP", "clusterIP": "None", "ports": []obj{{"port": 5432}}}),
			map[string]string{"address": "None", "external": "", "ports": "5432/TCP"}},
		"on the nodes": {
			serviceFx(t, "shop", "s", obj{"type": "NodePort", "clusterIP": "10.0.0.10", "ports": []obj{port(443, 8443, obj{"nodePort": 30443})}}),
			map[string]string{"type": "NodePort", "ports": "443→8443/TCP (node 30443)"}},
		"behind a load balancer": {
			serviceFx(t, "shop", "s", obj{"type": "LoadBalancer", "clusterIP": "10.0.0.10", "externalIPs": []string{"192.0.2.7"}}, obj{"ip": "203.0.113.4"}, obj{"hostname": "lb.example.com"}),
			map[string]string{"type": "LoadBalancer", "external": "203.0.113.4, lb.example.com, 192.0.2.7"}},
		"still waiting for its load balancer": {
			serviceFx(t, "shop", "s", obj{"type": "LoadBalancer", "clusterIP": "10.0.0.10"}),
			map[string]string{"external": "pending"}},
		// Nothing gave the load balancer an address, and it is reached at the ones the operator wrote.
		"a load balancer reached at the addresses of the operator": {
			serviceFx(t, "shop", "s", obj{"type": "LoadBalancer", "clusterIP": "10.0.0.10", "externalIPs": []string{"192.0.2.7"}}),
			map[string]string{"external": "192.0.2.7"}},
		"a name outside": {
			serviceFx(t, "shop", "s", obj{"type": "ExternalName", "externalName": "db.example.com"}),
			map[string]string{"type": "ExternalName", "address": "db.example.com", "external": "", "ports": "", "endpoints": ""}},
	} {
		c := newScriptedCluster(t)
		c.list(t, "services", tc.item)
		table := servicesRead(t, plugin.SurfaceCLI, nil)
		for column, want := range tc.want {
			if got := cellOf(t, table, 0, column); got != want {
				t.Errorf("%s: %s = %q, want %q", name, column, got, want)
			}
		}
	}
}

// What answers behind a Service is its endpoints that are ready, each of them once however
// many slices have it, and a Service is broken when it asks for some and none is.
func TestAServiceCountsWhatIsReadyBehindItOnce(t *testing.T) {
	selected := clusterService(t, "shop", "web")
	for name, tc := range map[string]struct {
		service string
		slices  []string
		want    string
		grade   view.Grade
		kept    bool
	}{
		"all of them": {selected, []string{sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", isReady), endpointFx("10.1.0.2", "web-2", isReady))}, "2/2", view.GradeOK, false},
		// The pods that are not are the workload's to be judged for.
		"some of them":                  {selected, []string{sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", isReady), endpointFx("10.1.0.2", "web-2", notYet))}, "1/2", view.GradePlain, false},
		"none of them":                  {selected, []string{sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", notYet))}, "0/1", view.GradeFail, true},
		"a selector that finds nothing": {selected, []string{sliceFx(t, "shop", "web")}, "0/0", view.GradeFail, true},
		"no slice at all":               {selected, nil, "0/0", view.GradeFail, true},
		"a pod on both families": {selected, []string{
			sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", isReady), endpointFx("10.1.0.2", "web-2", notYet)),
			sliceFx(t, "shop", "web", endpointFx("fd00::1", "web-1", isReady), endpointFx("fd00::2", "web-2", notYet))}, "1/2", view.GradePlain, false},
		"an address in two slices": {selected, []string{
			sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "", isReady)), sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "", isReady), endpointFx("10.1.0.2", "", isReady))}, "2/2", view.GradeOK, false},
		// The API: a consumer takes a condition nobody set for true.
		"a readiness nobody said": {selected, []string{sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", obj{}))}, "1/1", view.GradeOK, false},
		"a pod on its way out":    {selected, []string{sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", isReady), endpointFx("10.1.0.2", "web-2", leaving))}, "1/1", view.GradeOK, false},
		"another Service's": {selected, []string{
			sliceFx(t, "shop", "api", endpointFx("10.1.0.1", "api-1", isReady)), sliceFx(t, "blog", "web", endpointFx("10.1.0.1", "web-1", isReady))}, "0/0", view.GradeFail, true},
		"no selector": {serviceFx(t, "shop", "web", obj{"type": "ClusterIP", "clusterIP": "10.0.0.10"}), []string{sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "", notYet))}, "", view.GradePlain, false},
		"a name outside with a selector nobody reads": {
			serviceFx(t, "shop", "web", obj{"type": "ExternalName", "externalName": "db.example.com", "selector": obj{"app": "web"}}), nil, "", view.GradePlain, false},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.list(t, "services", tc.service)
			c.list(t, endpointSlices, tc.slices...)
			table := servicesRead(t, plugin.SurfaceCLI, nil)
			at := columnNamed(table.Columns, "endpoints")
			if got := table.Rows[0][at]; got != tc.want || table.Grade(0, at) != tc.grade {
				t.Errorf("endpoints = %q graded %q, want %q graded %q", got, table.Grade(0, at), tc.want, tc.grade)
			}
			if kept := len(servicesRead(t, plugin.SurfaceCLI, map[string]any{"unhealthy": true}).Rows) == 1; kept != tc.kept {
				t.Errorf("unhealthy keeps it: %v, want %v", kept, tc.kept)
			}
		})
	}
}

// The Services are worth reading without what is behind them, and a column with nothing in
// it says nothing by itself: a warning says why, and of which namespace.
func TestServicesWhoseEndpointsAreRefusedAreListedAndSaidToBeIncomplete(t *testing.T) {
	c := newScriptedCluster(t)
	for _, ns := range []string{"blog", "shop"} {
		c.listIn(t, "services", ns, clusterService(t, ns, "web"))
		c.listIn(t, endpointSlices, ns, sliceFx(t, ns, "web", endpointFx("10.1.0.1", "web-1", isReady)))
	}
	c.failIn(t, endpointSlices, "shop")

	for name, tc := range map[string]struct {
		values map[string]any
		cells  []string
		says   string
	}{
		"one namespace": {map[string]any{"namespace": "shop"}, []string{""}, "the endpoints could not be read: "},
		"several":       {map[string]any{"namespace": []string{"shop", "blog"}}, []string{"1/1", ""}, "the endpoints of shop could not be read: "},
	} {
		table := servicesRead(t, plugin.SurfaceCLI, tc.values)
		var cells []string
		for i := range table.Rows {
			cells = append(cells, cellOf(t, table, i, "endpoints"))
		}
		if !slices.Equal(cells, tc.cells) {
			t.Errorf("%s: endpoints = %q, want %q", name, cells, tc.cells)
		}
		if len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.service.endpoints.unreadable" || table.Warnings[0].Advisory ||
			!strings.HasPrefix(table.Warnings[0].Message, tc.says) || !strings.Contains(table.Warnings[0].Message, "forbidden") {
			t.Errorf("%s: warnings = %+v, want one that says %q and why", name, table.Warnings, tc.says)
		}
	}

	// Which of them answer cannot be said, and no row at all would say that every one does.
	_, err := runServiceList(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": "shop", "unhealthy": true}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "kube.denied" {
		t.Errorf("unhealthy with no endpoints read: err = %v, want the refusal", err)
	}
	table := servicesRead(t, plugin.SurfaceCLI, map[string]any{"namespace": []string{"shop", "blog"}, "unhealthy": true})
	if rows := unreadRowsOf(table); len(table.Rows) != 1 || len(rows) != 1 || rows[0][0] != "shop" {
		t.Errorf("unhealthy with the endpoints of one namespace: rows = %v, want shop said not to be read", table.Rows)
	}

	c.failInWith(t, endpointSlices, "shop", serverUnauthorized)
	_, err = runServiceList(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": []string{"shop", "blog"}}))
	if !errors.As(err, &verr) || verr.Code != "kube.auth.failed" {
		t.Errorf("err = %v, want the credential refused", err)
	}
}

func TestAnEmptyListOfServicesSaysWhatItLookedFor(t *testing.T) {
	c := newScriptedCluster(t)
	c.listIn(t, "services", "shop", clusterService(t, "shop", "web"), serviceFx(t, "shop", "db", obj{"type": "ExternalName", "externalName": "db.example.com"}))
	c.listIn(t, endpointSlices, "shop", sliceFx(t, "shop", "web", endpointFx("10.1.0.1", "web-1", isReady)))
	c.listIn(t, "services", "blog", serviceFx(t, "blog", "db", obj{"type": "ExternalName", "externalName": "db.example.com"}))
	for name, tc := range map[string]struct {
		values map[string]any
		want   string
	}{
		"nothing there":         {map[string]any{"namespace": "demo"}, "no Services in namespace demo"},
		"every namespace":       {map[string]any{"all-namespaces": true}, "no Services in any namespace"},
		"every one answers":     {map[string]any{"namespace": "shop", "unhealthy": true}, "every Service with a selector in namespace shop has an endpoint ready (1 checked)"},
		"none that could be so": {map[string]any{"namespace": "blog", "unhealthy": true}, "no Services with a selector in namespace blog"},
	} {
		if got := emptyOf(t, runServiceList, tc.values); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestAtEightyColumnsAServiceKeepsItsNameAndItsEndpoints(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, "services", serviceFx(t, "keycloak-system", "keycloak-database-pooler", obj{"type": "LoadBalancer", "clusterIP": "10.96.100.100",
		"selector": obj{"app": "x"}, "ports": []obj{{"port": 443, "targetPort": 8443, "protocol": "TCP"}}}, obj{"hostname": "a1b2c3.elb.eu-west-3.example.com"}))
	kept := keptAtItsNarrowest(servicesRead(t, plugin.SurfaceCLI, map[string]any{"all-namespaces": true}))
	if want := []string{"namespace", "service", "ports", "endpoints"}; !slices.Equal(kept.names, want) || kept.width > 80 {
		t.Errorf("a short line keeps %v in %d columns, want %v in 80", kept.names, kept.width, want)
	}
}

func TestAServiceGrantCoversBothReads(t *testing.T) {
	var granted []string
	for _, rule := range provisionable["kube.service.list"] {
		for _, r := range rule.Resources {
			granted = append(granted, strings.TrimSuffix(r+"."+rule.APIGroups[0], "."))
		}
	}
	if want := []string{"services", endpointSlices}; !slices.Equal(granted, want) {
		t.Errorf("granted %v, want what is read: %v", granted, want)
	}
}
