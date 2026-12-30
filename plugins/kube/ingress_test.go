package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const ingressResource = "ingresses.networking.k8s.io"

func ingressFx(t *testing.T, ns, name string, spec obj) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name, "namespace": ns, "creationTimestamp": threeDaysAgo()},
		"spec":     spec, "status": obj{"loadBalancer": obj{"ingress": []obj{{"ip": "203.0.113.4"}}}},
	})
}

// backendFx is a Service and one of its ports, by number or by name.
func backendFx(service string, port any) obj {
	by := "number"
	if _, named := port.(string); named {
		by = "name"
	}
	return obj{"service": obj{"name": service, "port": obj{by: port}}}
}

func pathFx(path, pathType string, backend obj) obj {
	return obj{"path": path, "pathType": pathType, "backend": backend}
}

func ruleFx(host string, paths ...obj) obj {
	r := obj{"host": host}
	if len(paths) > 0 {
		r["http"] = obj{"paths": paths}
	}
	return r
}

func ingressesRead(t *testing.T, values map[string]any) view.Table {
	t.Helper()
	v, err := runIngressList(context.Background(), saReq(plugin.SurfaceCLI, false, values))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Table)
}

func TestAnIngressIsARowForEachHostAndPathItLeadsSomewhere(t *testing.T) {
	web := backendFx("web", 80)
	for name, tc := range map[string]struct {
		spec obj
		want []string
	}{
		"two hosts and their paths": {
			obj{"ingressClassName": "nginx", "rules": []obj{
				ruleFx("shop.example.com", pathFx("/", "Prefix", web), pathFx("/api", "Exact", backendFx("api", "http"))),
				ruleFx("blog.example.com", pathFx("/", "ImplementationSpecific", backendFx("blog", 8080)))}},
			[]string{
				"shop.example.com | / Prefix | web:80 | nginx | no",
				"shop.example.com | /api Exact | api:http | nginx | no",
				"blog.example.com | / ImplementationSpecific | blog:8080 | nginx | no"}},
		"every host":  {obj{"rules": []obj{ruleFx("", pathFx("/", "Prefix", web))}}, []string{"* | / Prefix | web:80 |  | no"}},
		"no path set": {obj{"rules": []obj{ruleFx("a.example.com", pathFx("", "ImplementationSpecific", web))}}, []string{"a.example.com | ImplementationSpecific | web:80 |  | no"}},
		"a backend for what no rule takes": {
			obj{"defaultBackend": backendFx("fallback", 80), "rules": []obj{ruleFx("a.example.com", pathFx("/", "Prefix", web))}},
			[]string{"a.example.com | / Prefix | web:80 |  | no", "* | default backend | fallback:80 |  | no"}},
		"a backend and no rule": {obj{"defaultBackend": backendFx("web", 80)}, []string{"* | default backend | web:80 |  | no"}},
		"a host with no path of its own": {
			obj{"defaultBackend": backendFx("fallback", 80), "rules": []obj{ruleFx("a.example.com")}},
			[]string{"a.example.com |  | fallback:80 |  | no", "* | default backend | fallback:80 |  | no"}},
		"a backend that is no Service": {
			obj{"defaultBackend": obj{"resource": obj{"apiGroup": "k8s.example.com", "kind": "StorageBucket", "name": "static"}}},
			[]string{"* | default backend | StorageBucket/static |  | no"}},
		"nothing at all": {obj{"ingressClassName": "nginx"}, []string{" |  |  | nginx | "}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.list(t, ingressResource, ingressFx(t, "shop", "front", tc.spec))
			table := ingressesRead(t, nil)
			var got []string
			for i := range table.Rows {
				var cells []string
				for _, column := range []string{"host", "path", "backend", "class", "tls"} {
					cells = append(cells, cellOf(t, table, i, column))
				}
				got = append(got, strings.Join(cells, " | "))
				if cellOf(t, table, i, "ingress") != "front" || cellOf(t, table, i, "address") != "203.0.113.4" {
					t.Errorf("row %v does not say which Ingress it is of, or where that is reached", table.Rows[i])
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestAHostIsUnderTLSWhenAnEntryCoversIt(t *testing.T) {
	for name, tc := range map[string]struct {
		host string
		tls  []obj
		want string
	}{
		"no entry":                          {"a.example.com", nil, "no"},
		"its own name":                      {"a.example.com", []obj{{"hosts": []string{"b.example.com", "a.example.com"}}}, "yes"},
		"another's":                         {"a.example.com", []obj{{"hosts": []string{"b.example.com"}}}, "no"},
		"the second entry":                  {"a.example.com", []obj{{"hosts": []string{"b.example.com"}}, {"hosts": []string{"a.example.com"}}}, "yes"},
		"a wildcard":                        {"a.example.com", []obj{{"hosts": []string{"*.example.com"}}}, "yes"},
		"a wildcard two labels up":          {"a.b.example.com", []obj{{"hosts": []string{"*.example.com"}}}, "no"},
		"a wildcard for the name above":     {"example.com", []obj{{"hosts": []string{"*.example.com"}}}, "no"},
		"a wildcard host and its wildcard":  {"*.example.com", []obj{{"hosts": []string{"*.example.com"}}}, "yes"},
		"an entry that names no host":       {"a.example.com", []obj{{"secretName": "default"}}, "yes"},
		"every host, with one named":        {"", []obj{{"hosts": []string{"a.example.com"}}}, "no"},
		"every host, with an entry for any": {"", []obj{{"secretName": "default"}}, "yes"},
	} {
		c := newScriptedCluster(t)
		c.list(t, ingressResource, ingressFx(t, "shop", "front", obj{"tls": tc.tls, "rules": []obj{ruleFx(tc.host, pathFx("/", "Prefix", backendFx("web", 80)))}}))
		if got := cellOf(t, ingressesRead(t, nil), 0, "tls"); got != tc.want {
			t.Errorf("%s: tls = %q, want %q", name, got, tc.want)
		}
	}
}

// The annotation is what the class was before it had a field, and many a chart still sets it:
// an Ingress that has one and no field is not one that no controller was named for.
func TestTheClassOfAnOldIngressIsItsAnnotation(t *testing.T) {
	c := newScriptedCluster(t)
	old := obj{"metadata": obj{"name": "old", "namespace": "shop", "annotations": obj{"kubernetes.io/ingress.class": "traefik", "example.com/token": "hunter2"}}}
	both := obj{"metadata": obj{"name": "new", "namespace": "shop", "annotations": obj{"kubernetes.io/ingress.class": "traefik"}}, "spec": obj{"ingressClassName": "nginx"}}
	c.list(t, ingressResource, jsonOf(t, old), jsonOf(t, both))
	table := ingressesRead(t, nil)
	if got := cellOf(t, table, 0, "ingress") + " " + cellOf(t, table, 0, "class") + ", " + cellOf(t, table, 1, "ingress") + " " + cellOf(t, table, 1, "class"); got != "new nginx, old traefik" {
		t.Errorf("classes = %s, want the field where there is one and the annotation where there is none", got)
	}
	if strings.Contains(jsonOf(t, table), "hunter2") {
		t.Errorf("another annotation is on the page: %v", table.Rows)
	}
}

func TestAnEmptyListOfIngressesSaysWhereItLooked(t *testing.T) {
	c := newScriptedCluster(t)
	if got := emptyOf(t, runIngressList, map[string]any{"namespace": "demo"}); got != "no Ingresses or HTTPRoutes in namespace demo" {
		t.Errorf("empty = %q", got)
	}
	c.write(t, "list-"+routeResource+".fail", `error: the server doesn't have a resource type "httproutes"`)
	if got := emptyOf(t, runIngressList, map[string]any{"all-namespaces": true}); got != "no Ingresses in any namespace" {
		t.Errorf("empty = %q, on a cluster that serves no HTTPRoute", got)
	}
}

func TestAtEightyColumnsAnIngressKeepsWhereItLeadsAndFromWhere(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, ingressResource, ingressFx(t, "shop-web", "storefront", obj{"ingressClassName": "nginx-internal",
		"rules": []obj{ruleFx("shop.example.com", pathFx("/", "Prefix", backendFx("storefront", 8080)))}}))
	kept := keptAtItsNarrowest(ingressesRead(t, map[string]any{"all-namespaces": true}))
	if want := []string{"namespace", "ingress", "host", "path", "backend"}; !slices.Equal(kept.names, want) || kept.width > 80 {
		t.Errorf("a short line keeps %v in %d columns, want %v in 80", kept.names, kept.width, want)
	}
}

func TestAnIngressGrantCoversTheRead(t *testing.T) {
	var granted []string
	for _, rule := range provisionable["kube.ingress.list"] {
		granted = append(granted, rule.Resources[0]+"."+rule.APIGroups[0]+" "+strings.Join(rule.Verbs, " "))
	}
	if want := []string{ingressResource + " get list", routeResource + " get list"}; !slices.Equal(granted, want) {
		t.Errorf("granted %q, want what is read: %q", granted, want)
	}
}
