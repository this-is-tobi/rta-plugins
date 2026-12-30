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

const routeResource = "httproutes.gateway.networking.k8s.io"

// routeFx is an HTTPRoute of shop with what its Gateways answered.
func routeFx(t *testing.T, name string, spec obj, parents ...obj) string {
	t.Helper()
	return jsonOf(t, obj{
		"metadata": obj{"name": name, "namespace": "shop", "creationTimestamp": threeDaysAgo(), "annotations": obj{"example.com/token": "hunter2"}},
		"spec":     spec, "status": obj{"parents": parents},
	})
}

// answerFx is what a Gateway answered: its conditions, each `type status reason message`.
func answerFx(gateway obj, conditions ...string) obj {
	all := make([]obj, len(conditions))
	for i, c := range conditions {
		f := strings.SplitN(c, " ", 4)
		all[i] = obj{"type": f[0], "status": f[1], "reason": f[2], "message": f[3]}
	}
	return obj{"parentRef": gateway, "controllerName": "gateway.example.com/controller", "conditions": all}
}

const (
	accepted = "Accepted True Accepted Route is accepted"
	resolved = "ResolvedRefs True ResolvedRefs All references are resolved"
)

func toFx(service string, port int, extra ...any) obj {
	ref := obj{"name": service, "port": port, "weight": 1}
	for i := 0; i < len(extra); i += 2 {
		ref[extra[i].(string)] = extra[i+1]
	}
	return ref
}

func onPath(kind, value string) obj { return obj{"path": obj{"type": kind, "value": value}} }

// cellsOf is each row of a table as the cells of the columns named.
func cellsOf(t *testing.T, table view.Table, columns ...string) []string {
	t.Helper()
	var out []string
	for i := range table.Rows {
		var cells []string
		for _, column := range columns {
			cells = append(cells, cellOf(t, table, i, column))
		}
		out = append(out, strings.Join(cells, " | "))
	}
	return out
}

func TestAnHTTPRouteIsARowForEachHostAndMatchItLeadsSomewhere(t *testing.T) {
	inside, web := []obj{{"name": "public"}}, []obj{toFx("web", 80)}
	all := []obj{onPath("PathPrefix", "/")}
	for name, tc := range map[string]struct {
		spec obj
		want []string
	}{
		"two hosts, two rules and two matches of one": {
			obj{"parentRefs": inside, "hostnames": []string{"shop.example.com", "www.example.com"}, "rules": []obj{
				{"matches": []obj{onPath("PathPrefix", "/api"), onPath("Exact", "/health")}, "backendRefs": []obj{toFx("api", 8080)}},
				{"matches": all, "backendRefs": web}}},
			[]string{
				"shop.example.com | /api Prefix | api:8080 | public",
				"shop.example.com | /health Exact | api:8080 | public",
				"shop.example.com | / Prefix | web:80 | public",
				"www.example.com | /api Prefix | api:8080 | public",
				"www.example.com | /health Exact | api:8080 | public",
				"www.example.com | / Prefix | web:80 | public"}},
		"no hostname, and no match": {
			obj{"parentRefs": inside, "rules": []obj{{"backendRefs": web}}}, []string{"* | / Prefix | web:80 | public"}},
		"what else a request has to be": {
			obj{"parentRefs": inside, "rules": []obj{{"backendRefs": web, "matches": []obj{{
				"path": obj{"type": "RegularExpression", "value": "/v[12]"}, "method": "POST",
				"headers":     []obj{{"name": "x-canary", "value": "hunter2"}, {"name": "x-team", "value": "a"}},
				"queryParams": []obj{{"name": "debug", "value": "hunter2"}}}}}}},
			[]string{"* | /v[12] RegularExpression, POST, header x-canary, header x-team, query debug | web:80 | public"}},
		"several backends and their weights": {
			obj{"parentRefs": inside, "rules": []obj{{"matches": all, "backendRefs": []obj{
				toFx("web", 80, "weight", 9), toFx("canary", 80), toFx("old", 80, "weight", 0)}}}},
			[]string{"* | / Prefix | web:80 (weight 9), canary:80 (weight 1), old:80 (weight 0) | public"}},
		"a backend of another namespace, and one that is no Service": {
			obj{"parentRefs": inside, "rules": []obj{
				{"matches": all, "backendRefs": []obj{toFx("web", 80, "namespace", "media")}},
				{"matches": all, "backendRefs": []obj{toFx("web", 80, "namespace", "shop", "kind", "Service")}},
				{"matches": all, "backendRefs": []obj{{"group": "s.example.com", "kind": "Bucket", "name": "static"}}}}},
			[]string{"* | / Prefix | media/web:80 | public", "* | / Prefix | web:80 | public", "* | / Prefix | Bucket/static | public"}},
		"a redirect": {
			obj{"parentRefs": inside, "hostnames": []string{"shop.example.com"}, "rules": []obj{
				{"matches": all, "filters": []obj{{"type": "RequestHeaderModifier"}, {"type": "RequestRedirect", "requestRedirect": obj{"scheme": "https", "statusCode": 301}}}},
				{"matches": all, "filters": []obj{{"type": "RequestRedirect", "requestRedirect": obj{"scheme": "https", "hostname": "www.example.com", "port": 8443,
					"path": obj{"type": "ReplaceFullPath", "replaceFullPath": "/new"}}}}},
				{"matches": all, "filters": []obj{{"type": "RequestRedirect", "requestRedirect": obj{"path": obj{"type": "ReplacePrefixMatch", "replacePrefixMatch": "/v2"}}}}}}},
			[]string{
				"shop.example.com | / Prefix | redirect to https://shop.example.com | public",
				"shop.example.com | / Prefix | redirect to https://www.example.com:8443/new | public",
				"shop.example.com | / Prefix | redirect to shop.example.com/v2 | public"}},
		"a redirect with a query": {
			obj{"parentRefs": inside, "hostnames": []string{"shop.example.com"}, "rules": []obj{
				{"matches": all, "filters": []obj{{"type": "RequestRedirect", "requestRedirect": obj{"scheme": "https", "hostname": "sso.example.com",
					"path": obj{"type": "ReplaceFullPath", "replaceFullPath": "/login?token=hunter2"}}}}},
				{"matches": all, "filters": []obj{{"type": "RequestRedirect", "requestRedirect": obj{
					"path": obj{"type": "ReplacePrefixMatch", "replacePrefixMatch": "/v2#hunter2"}}}}}}},
			[]string{
				"shop.example.com | / Prefix | redirect to https://sso.example.com/login | public",
				"shop.example.com | / Prefix | redirect to shop.example.com/v2 | public"}},
		"text that would move the display": {
			obj{"parentRefs": inside, "rules": []obj{{"matches": []obj{onPath("RegularExpression", "/a\x1b[2J.*")},
				"filters": []obj{{"type": "RequestRedirect", "requestRedirect": obj{"path": obj{"replaceFullPath": "/b\x1b[2J"}}}}}}},
			[]string{"* | /a[2J.* RegularExpression | redirect to */b[2J | public"}},
		"no rule": {
			obj{"parentRefs": inside, "hostnames": []string{"shop.example.com"}}, []string{"shop.example.com |  |  | public"}},
		"a rule that leads nowhere": {
			obj{"parentRefs": inside, "rules": []obj{{"matches": all}}}, []string{"* | / Prefix |  | public"}},
		"its Gateways": {
			obj{"rules": []obj{{"matches": all, "backendRefs": web}}, "parentRefs": []obj{
				{"name": "public", "sectionName": "http"}, {"name": "public", "sectionName": "https"}, {"name": "edge", "namespace": "infra"},
				{"name": "near", "namespace": "shop", "kind": "Gateway"}, {"name": "web", "kind": "Service", "group": ""}}},
			[]string{"* | / Prefix | web:80 | public, infra/edge, near, Service/web"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.list(t, routeResource, routeFx(t, "front", tc.spec))
			table := ingressesRead(t, nil)
			if got := cellsOf(t, table, "host", "path", "backend", "class"); !slices.Equal(got, tc.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
			for i, of := range cellsOf(t, table, "kind", "ingress", "address", "tls") {
				if of != "httproute | front |  | " {
					t.Errorf("row %d is of %q, want the route, and neither an address nor a TLS that nothing read says", i, of)
				}
			}
			if strings.Contains(jsonOf(t, table), "hunter2") {
				t.Errorf("a value somebody stored is on the page: %v", table.Rows)
			}
		})
	}
}

// What a route is looked up for is most often that it does not work, and it is its Gateways that
// say so: one that did not take it, one that finds no backend, and one that never answered.
func TestAnHTTPRouteSaysWhatItsGatewaysMadeOfIt(t *testing.T) {
	public, edge := obj{"name": "public"}, obj{"name": "edge", "namespace": "infra"}
	const (
		refused = "Accepted False NotAllowedByListeners No listener takes a route of this namespace"
		missing = "ResolvedRefs False BackendNotFound Service shop/web not found"
		undone  = "Accepted Unknown Pending Waiting for controller"
	)
	for name, tc := range map[string]struct {
		gateways, answers []obj
		want              string
		grade             view.Grade
	}{
		"taken":                             {[]obj{public}, []obj{answerFx(public, accepted, resolved)}, "accepted | ", view.GradeOK},
		"taken, by one that says no more":   {[]obj{public}, []obj{answerFx(public, accepted)}, "accepted | ", view.GradeOK},
		"not taken":                         {[]obj{public}, []obj{answerFx(public, refused, resolved)}, "not accepted | NotAllowedByListeners: No listener takes a route of this namespace", view.GradeFail},
		"taken, and its backend not found":  {[]obj{public}, []obj{answerFx(public, accepted, missing)}, "unresolved | BackendNotFound: Service shop/web not found", view.GradeFail},
		"neither":                           {[]obj{public}, []obj{answerFx(public, refused, missing)}, "not accepted | NotAllowedByListeners: No listener takes a route of this namespace; BackendNotFound: Service shop/web not found", view.GradeFail},
		"nothing answered":                  {[]obj{public}, nil, "waiting | public has not answered for it", view.GradeWarn},
		"an answer that is not one yet":     {[]obj{public}, []obj{answerFx(public, undone)}, "waiting | Pending: Waiting for controller", view.GradeWarn},
		"an answer that does not say":       {[]obj{public}, []obj{answerFx(public, resolved)}, "waiting | public has not answered for it", view.GradeWarn},
		"one of two Gateways never answers": {[]obj{public, edge}, []obj{answerFx(public, accepted, resolved)}, "waiting | infra/edge has not answered for it", view.GradeWarn},
		"one of two does not take it": {[]obj{public, edge}, []obj{answerFx(public, accepted, resolved), answerFx(edge, refused)},
			"not accepted | infra/edge: NotAllowedByListeners: No listener takes a route of this namespace", view.GradeFail},
		"two listeners of one say the same": {[]obj{public}, []obj{answerFx(public, refused), answerFx(public, refused)},
			"not accepted | NotAllowedByListeners: No listener takes a route of this namespace", view.GradeFail},
		"the answer of a Gateway it left":       {[]obj{public}, []obj{answerFx(edge, refused), answerFx(public, accepted)}, "accepted | ", view.GradeOK},
		"a condition of the controller's own":   {[]obj{public}, []obj{answerFx(public, accepted, "Degraded False AsExpected fine")}, "accepted | ", view.GradeOK},
		"no Gateway named":                      {nil, nil, "waiting | it names no Gateway", view.GradeWarn},
		"a message that would move the display": {[]obj{public}, []obj{answerFx(public, "Accepted False Bad a\x1b[31m\nb")}, "not accepted | Bad: a[31m b", view.GradeFail},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			c.list(t, routeResource, routeFx(t, "front", obj{"parentRefs": tc.gateways, "rules": []obj{{"backendRefs": []obj{toFx("web", 80)}}}}, tc.answers...))
			table := ingressesRead(t, nil)
			got := cellsOf(t, table, "status", "detail")
			if !slices.Equal(got, []string{tc.want}) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if grade := table.Values[0][columnNamed(table.Columns, "status")]; grade != string(tc.grade) {
				t.Errorf("graded %q, want %q", grade, tc.grade)
			}
		})
	}
}

func TestAnIngressAndAnHTTPRouteAreInOneTable(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, routeResource, routeFx(t, "a-route", obj{"parentRefs": []obj{{"name": "public"}}, "rules": []obj{{"backendRefs": []obj{toFx("web", 80)}}}}))
	c.list(t, ingressResource, ingressFx(t, "shop", "front", obj{"defaultBackend": backendFx("web", 80)}))
	want := []string{"shop | ingress | front | ", "shop | httproute | a-route | waiting"}
	if got := cellsOf(t, ingressesRead(t, map[string]any{"all-namespaces": true}), "namespace", "kind", "ingress", "status"); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for _, resource := range []string{ingressResource, routeResource} {
		if got := c.listed(t, resource); len(got) != 1 {
			t.Errorf("%s was read %d times: %v", resource, len(got), got)
		}
	}
	if calls := c.calls(t); len(calls) != 2 {
		t.Errorf("kubectl was asked %q, want the Ingresses and the HTTPRoutes and no Gateway", calls)
	}
}

func TestAReadOfRoutesThatFailsLeavesTheOthers(t *testing.T) {
	const noSuchType = `error: the server doesn't have a resource type "httproutes"`
	read := func(t *testing.T, ingresses, routes string) (view.Table, error) {
		c := newScriptedCluster(t)
		c.list(t, ingressResource, ingressFx(t, "shop", "front", obj{"defaultBackend": backendFx("web", 80)}))
		c.list(t, routeResource, routeFx(t, "a-route", obj{"rules": []obj{{"backendRefs": []obj{toFx("web", 80)}}}}))
		for resource, stderr := range map[string]string{ingressResource: ingresses, routeResource: routes} {
			if stderr != "" {
				c.failInWith(t, resource, "shop", stderr)
			}
		}
		v, err := runIngressList(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"namespace": "shop"}))
		table, _ := v.(view.Table)
		return table, err
	}
	for name, tc := range map[string]struct{ ingresses, routes, row, warning string }{
		"a cluster without the Gateway API":       {"", noSuchType, "ingress", ""},
		"a credential that may not read routes":   {"", forbiddenIn("httproutes", "shop"), "ingress", "the HTTPRoutes could not be read: "},
		"a credential that may read nothing else": {forbiddenIn("ingresses", "shop"), "", "httproute", "the Ingresses could not be read: "},
	} {
		table, err := read(t, tc.ingresses, tc.routes)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := cellsOf(t, table, "kind"); !slices.Equal(got, []string{tc.row}) {
			t.Errorf("%s: rows of %q, want %s", name, got, tc.row)
		}
		switch {
		case tc.warning == "":
			if len(table.Warnings) != 0 {
				t.Errorf("%s: %+v, want no word of it", name, table.Warnings)
			}
		case len(table.Warnings) != 1 || table.Warnings[0].Code != "kube.ingress.unreadable" || !strings.HasPrefix(table.Warnings[0].Message, tc.warning) || table.Warnings[0].Advisory:
			t.Errorf("%s: %+v, want one that begins with %q", name, table.Warnings, tc.warning)
		}
	}
	for name, tc := range map[string]struct{ ingresses, routes, code string }{
		"neither may be read":           {forbiddenIn("ingresses", "shop"), forbiddenIn("httproutes", "shop"), "kube.denied"},
		"one refused and the other not": {forbiddenIn("ingresses", "shop"), noSuchType, "kube.denied"},
		"a credential nobody accepts":   {"", serverUnauthorized, "kube.auth.failed"},
	} {
		_, err := read(t, tc.ingresses, tc.routes)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != tc.code || strings.Contains(verr.Message, "httproutes") {
			t.Errorf("%s: err = %v, want %s, in the words of the Ingresses where they were refused", name, err, tc.code)
		}
	}
}

func TestTheNamespacesWhoseRoutesWereNotReadAreNamed(t *testing.T) {
	c := newScriptedCluster(t)
	c.failIn(t, routeResource, "gitea")
	table := ingressesRead(t, map[string]any{"namespace": []string{"crowdsec", "gitea"}})
	if len(table.Warnings) != 1 || !strings.HasPrefix(table.Warnings[0].Message, "the HTTPRoutes of gitea could not be read: ") {
		t.Errorf("warnings = %+v, want gitea named", table.Warnings)
	}
	if table.Empty != "" {
		t.Errorf("a list with a part missing says %q", table.Empty)
	}
}

func TestAtEightyColumnsAnHTTPRouteKeepsWhereItLeadsAndThatItDoesNot(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, routeResource, routeFx(t, "storefront", obj{"hostnames": []string{"shop.example.com"}, "parentRefs": []obj{{"name": "public", "namespace": "infra"}},
		"rules": []obj{{"matches": []obj{onPath("PathPrefix", "/")}, "backendRefs": []obj{toFx("storefront", 8080)}}}}))
	kept := keptAtItsNarrowest(ingressesRead(t, map[string]any{"all-namespaces": true}))
	if want := []string{"namespace", "ingress", "host", "path", "backend", "status"}; !slices.Equal(kept.names, want) || kept.width > 80 {
		t.Errorf("a short line keeps %v in %d columns, want %v in 80", kept.names, kept.width, want)
	}
}
