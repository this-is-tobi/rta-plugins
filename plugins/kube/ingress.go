package main

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.ingress.list: which host and path leads to which Service.
//
// `kubectl get ingress` is a row for each Ingress, with its hosts in one cell and what is
// behind them nowhere, and the question an Ingress is looked up for is the other way round:
// this URL, where does it go. So a row here is a path of a rule. The HTTPRoutes of the
// Gateway API answer the same question and are in the same table (httproute.go).

func ingressListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.ingress.list",
		Title:    "Ingresses",
		Summary:  "Which host and path leads to which Service, one row for each path of each Ingress and HTTPRoute",
		Keywords: []string{"routes", "hosts", "url", "tls", "domain", "gateway", "httproute"},
		Examples: []plugin.Example{
			{Title: "every host the cluster answers for", Inputs: map[string]any{"all-namespaces": true}},
			{Title: "the Ingresses and HTTPRoutes of one namespace", Inputs: map[string]any{"namespace": []string{"production"}}},
		},
		Description: "The Ingresses, and the HTTPRoutes of the Gateway API where the cluster serves it, which `kind` tells " +
			"apart. No other route of that API is read.\n\nThe host is `*` where the rule names none, which for an HTTPRoute is " +
			"whatever the listener takes, and a backend that takes what no rule does is a row of its own, `default backend`. " +
			"The path has its type beside it: Prefix, Exact, or what the controller makes of it, and then the method, headers " +
			"and query parameters an HTTPRoute asks for, by their names and never their values. Several backends of a rule " +
			"have the weight of each, and a rule that redirects says where to, without the query.\n\n`class` is the class of an Ingress and the " +
			"Gateways of an HTTPRoute. `status` is what those made of it: `not accepted`, `unresolved` where a backend cannot " +
			"be found or may not be used, `waiting` where one has not answered, with the reason in `detail`. `tls` is whether " +
			"an entry of the Ingress covers the host, by its name, a wildcard or an entry for every host; whether the " +
			"certificate is good is kube.cert.list's to say, and whether the Service has anything behind it " +
			"kube.service.list's. An HTTPRoute has neither `tls` nor an address, which are its Gateway's.\n\nTwo calls for each " +
			"namespace. " + namespaceWords,
		Agent: "One row for each host and path of the Ingresses and HTTPRoutes: the Service it leads to, the class or the " +
			"Gateways, and an Ingress's address and whether its `tls` covers the host. `status` is whether the Gateways " +
			"accepted an HTTPRoute, `detail` why not. " + agentNamespaceWords,
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "namespace",
		Run:        runIngressList,
	}, nsFields()...)
}

type ingressItem struct {
	Metadata struct {
		meta
		// The one annotation that is read: what the class was called before it had a
		// field of its own, which many a chart still sets. The others are not decoded.
		Annotations struct {
			Class string `json:"kubernetes.io/ingress.class"`
		} `json:"annotations"`
	} `json:"metadata"`
	Spec struct {
		Class          string          `json:"ingressClassName"`
		DefaultBackend *ingressBackend `json:"defaultBackend"`
		TLS            []struct {
			Hosts []string `json:"hosts"`
		} `json:"tls"`
		Rules []struct {
			Host string `json:"host"`
			HTTP struct {
				Paths []struct {
					Path     string         `json:"path"`
					PathType string         `json:"pathType"`
					Backend  ingressBackend `json:"backend"`
				} `json:"paths"`
			} `json:"http"`
		} `json:"rules"`
	} `json:"spec"`
	Status struct {
		LoadBalancer balancer `json:"loadBalancer"`
	} `json:"status"`
}

type ingressBackend struct {
	Service *struct {
		Name string `json:"name"`
		Port struct {
			Name   string `json:"name"`
			Number int    `json:"number"`
		} `json:"port"`
	} `json:"service"`
	Resource struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"resource"`
}

func (b *ingressBackend) String() string {
	switch {
	case b == nil:
		return ""
	case b.Service != nil:
		return b.Service.Name + ":" + cmp.Or(b.Service.Port.Name, strconv.Itoa(b.Service.Port.Number))
	}
	return plugin.ListedName(b.Resource.Kind + "/" + b.Resource.Name)
}

// services is the Service of the backend, an Ingress of namespace leading to its own alone.
func (b *ingressBackend) services(namespace string) []string {
	if b == nil || b.Service == nil {
		return nil
	}
	return []string{namespace + "/" + b.Service.Name}
}

// covers is whether an entry of tls is for host, "" being every host. A wildcard is for one
// label and no more, and an entry that names no host is for the wildcard host of the
// controller, by the API's word, which is any of them.
func (i ingressItem) covers(host string) bool {
	_, above, _ := strings.Cut(host, ".")
	for _, entry := range i.Spec.TLS {
		if len(entry.Hosts) == 0 {
			return true
		}
		for _, h := range entry.Hosts {
			if host != "" && (h == host || h == "*."+above) {
				return true
			}
		}
	}
	return false
}

// entry is an object that lets requests in, an Ingress or an HTTPRoute, as the table has it.
// Nothing an Ingress holds says whether it is served, so it has no status.
type entry struct {
	kind           string
	meta           meta
	class, address string
	status         view.Cell
	detail         string
	routes         []route
}

func (i ingressItem) entry() entry {
	return entry{kind: "ingress", meta: i.Metadata.meta, class: oneLine(cmp.Or(i.Spec.Class, i.Metadata.Annotations.Class)),
		address: strings.Join(i.Status.LoadBalancer.addresses(), ", "), routes: i.routes()}
}

// route is one way in: a path of a rule, or what is left when no rule takes a request.
// services is the Services of its backend, each with its namespace.
type route struct {
	host, path, backend, tls string
	services                 []string
}

func (i ingressItem) routes() []route {
	var out []route
	for _, r := range i.Spec.Rules {
		to := route{host: cmp.Or(r.Host, "*"), tls: yesNo(i.covers(r.Host))}
		if len(r.HTTP.Paths) == 0 {
			// The API sends all of such a host to the default backend.
			to.backend, to.services = i.Spec.DefaultBackend.String(), i.Spec.DefaultBackend.services(i.Metadata.Namespace)
			out = append(out, to)
		}
		for _, p := range r.HTTP.Paths {
			to.path, to.backend = strings.TrimSpace(oneLine(p.Path)+" "+p.PathType), p.Backend.String()
			to.services = p.Backend.services(i.Metadata.Namespace)
			out = append(out, to)
		}
	}
	if i.Spec.DefaultBackend != nil {
		out = append(out, route{"*", "default backend", i.Spec.DefaultBackend.String(), yesNo(i.covers("")),
			i.Spec.DefaultBackend.services(i.Metadata.Namespace)})
	}
	if len(out) == 0 {
		// It leads nowhere, which is what there is to see of it.
		out = append(out, route{})
	}
	return out
}

// scopeEntries is what one scope gave, and why it did not give the one or the other kind.
type scopeEntries struct {
	namespace             string
	entries               []entry
	noIngresses, noRoutes *view.Error
}

// readEntries reads the two kinds of a scope at once, each with a call of its own for the
// reason readKinds has. The scope is an error when neither was read, and that of the
// Ingresses, which every cluster serves.
func readEntries(ctx context.Context, s selection) (scopeEntries, *view.Error) {
	out := scopeEntries{namespace: s.Namespace}
	var ingresses list[ingressItem]
	var routes list[httpRouteItem]
	var wg sync.WaitGroup
	wg.Go(func() { out.noRoutes = getJSON(ctx, s, httpRouteResource, &routes) })
	out.noIngresses = getJSON(ctx, s, "ingresses.networking.k8s.io", &ingresses)
	wg.Wait()
	if refusal := rejected(out.noIngresses, out.noRoutes); refusal != nil {
		return scopeEntries{}, refusal
	}
	if out.noIngresses != nil && out.noRoutes != nil {
		return scopeEntries{}, out.noIngresses
	}
	if out.noIngresses == nil {
		for _, i := range ingresses.Items {
			out.entries = append(out.entries, i.entry())
		}
	}
	if out.noRoutes == nil {
		for _, r := range routes.Items {
			out.entries = append(out.entries, r.entry())
		}
	}
	return out, nil
}

func runIngressList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	scopes, unread, verr := readListing(ctx, l, func(ctx context.Context, s selection) ([]scopeEntries, *view.Error) {
		got, err := readEntries(ctx, s)
		return []scopeEntries{got}, err
	})
	if verr != nil {
		return nil, verr
	}
	var all []entry
	var noIngresses, noRoutes []unreadNS
	kinds := "Ingresses"
	for _, s := range scopes {
		all = append(all, s.entries...)
		if s.noIngresses != nil {
			noIngresses = append(noIngresses, unreadNS{s.namespace, s.noIngresses})
		}
		switch {
		case s.noRoutes == nil:
			kinds = "Ingresses or HTTPRoutes"
		// A cluster without the Gateway API has no routes to miss, and most have none of it.
		case s.noRoutes.Code != kindUnserved:
			noRoutes = append(noRoutes, unreadNS{s.namespace, s.noRoutes})
		}
	}
	t := withEmpty(ingressTable(all, l.wide()), "no "+kinds+" in "+l.scopeWords())
	missing := func(what string, where []unreadNS, others string) {
		if len(where) == 0 {
			return
		}
		if len(l.names) > 1 {
			what += " of " + whereWords(where)
		}
		// What was read says nothing of what was not, and the sentence speaks of both.
		t.Empty = ""
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "kube.ingress.unreadable",
			Message: "the " + what + " could not be read: " + oneLine(where[0].err.Message),
			Hint:    "the " + others + " are complete on this page",
		})
	}
	missing("Ingresses", noIngresses, "HTTPRoutes")
	missing("HTTPRoutes", noRoutes, "Ingresses")
	return withUnread(t, unread, columnOfIngress), nil
}

// columnOfIngress is where the name of an Ingress or an HTTPRoute is, and the reason of a
// namespace that could not be read.
const columnOfIngress = 2

func ingressTable(all []entry, withNS bool) view.Table {
	// The Ingresses first, whose kind sorts after the other's.
	slices.SortFunc(all, func(a, b entry) int {
		return cmp.Or(strings.Compare(a.meta.Namespace, b.meta.Namespace), strings.Compare(b.kind, a.kind), strings.Compare(a.meta.Name, b.meta.Name))
	})
	// That a route is not served is never given up for the width; with no route there is nothing
	// in the column, and a renderer leaves it off if it may.
	status := view.Column{Name: "status", Kind: view.KindStatus}
	if !slices.ContainsFunc(all, func(e entry) bool { return e.status.Text != "" }) {
		status.Priority = 4
	}
	cols := []view.Column{}
	if withNS {
		cols = append(cols, view.Column{Name: "namespace"})
	}
	t := view.Table{Columns: append(cols,
		view.Column{Name: "kind", Priority: 1},
		view.Column{Name: "ingress", Role: view.RoleTitle},
		view.Column{Name: "host"},
		view.Column{Name: "path"},
		view.Column{Name: "backend"},
		status,
		view.Column{Name: "class", Priority: 2},
		view.Column{Name: "address", Priority: 3},
		view.Column{Name: "tls", Priority: 1},
		view.Column{Name: "detail", Priority: 1},
	)}
	for _, e := range all {
		for _, r := range e.routes {
			var row []view.Cell
			if withNS {
				row = append(row, view.Plain(e.meta.Namespace))
			}
			t.Add(append(row, view.Plain(e.kind), view.Plain(e.meta.Name), view.Plain(r.host), view.Plain(r.path), view.Plain(r.backend),
				e.status, view.Plain(e.class), view.Plain(e.address), view.Plain(r.tls), view.Plain(e.detail))...)
		}
	}
	t.Total = len(t.Rows)
	return t
}
