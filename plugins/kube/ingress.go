package main

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.ingress.list: which host and path leads to which Service.
//
// `kubectl get ingress` is a row for each Ingress, with its hosts in one cell and what is
// behind them nowhere, and the question an Ingress is looked up for is the other way round:
// this URL, where does it go. So a row here is a path of a rule.

func ingressListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.ingress.list",
		Title:    "Ingresses",
		Summary:  "Which host and path leads to which Service, one row for each path of each Ingress",
		Keywords: []string{"routes", "hosts", "url", "tls", "domain"},
		Examples: []plugin.Example{
			{Title: "every host the cluster answers for", Inputs: map[string]any{"all-namespaces": true}},
			{Title: "the Ingresses of one namespace", Inputs: map[string]any{"namespace": []string{"production"}}},
		},
		Description: "The host is `*` where the rule names none, and a backend that takes what no rule does is a row of its " +
			"own, `default backend`. The path has its type beside it: Prefix, Exact, or what the controller makes of it. " +
			"`tls` is whether an entry of the Ingress covers the host, by its name, a wildcard or an entry for every host; " +
			"whether the certificate is good is kube.cert.list's to say, and whether the Service has anything behind it " +
			"kube.service.list's. " + namespaceWords,
		Agent: "One row for each host and path: the Service it leads to, the class, the address, and whether `tls` covers the " +
			"host. " + agentNamespaceWords,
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

// route is one way in: a path of a rule, or what is left when no rule takes a request.
type route struct{ host, path, backend, tls string }

func (i ingressItem) routes() []route {
	var out []route
	for _, r := range i.Spec.Rules {
		to := route{host: cmp.Or(r.Host, "*"), tls: yesNo(i.covers(r.Host))}
		if len(r.HTTP.Paths) == 0 {
			// The API sends all of such a host to the default backend.
			to.backend = i.Spec.DefaultBackend.String()
			out = append(out, to)
		}
		for _, p := range r.HTTP.Paths {
			to.path, to.backend = strings.TrimSpace(oneLine(p.Path)+" "+p.PathType), p.Backend.String()
			out = append(out, to)
		}
	}
	if i.Spec.DefaultBackend != nil {
		out = append(out, route{"*", "default backend", i.Spec.DefaultBackend.String(), yesNo(i.covers(""))})
	}
	if len(out) == 0 {
		// It leads nowhere, which is what there is to see of it.
		out = append(out, route{})
	}
	return out
}

func fetchIngresses(ctx context.Context, s selection) ([]ingressItem, *view.Error) {
	var out list[ingressItem]
	if verr := getJSON(ctx, s, "ingresses.networking.k8s.io", &out); verr != nil {
		return nil, verr
	}
	slices.SortFunc(out.Items, func(a, b ingressItem) int {
		return cmp.Or(strings.Compare(a.Metadata.Namespace, b.Metadata.Namespace), strings.Compare(a.Metadata.Name, b.Metadata.Name))
	})
	return out.Items, nil
}

func runIngressList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	items, unread, verr := readListing(ctx, l, fetchIngresses)
	if verr != nil {
		return nil, verr
	}
	t := withEmpty(ingressTable(items, l.wide()), "no Ingresses in "+l.scopeWords())
	return withUnread(t, unread, 1), nil
}

func ingressTable(items []ingressItem, withNS bool) view.Table {
	cols := []view.Column{}
	if withNS {
		cols = append(cols, view.Column{Name: "namespace"})
	}
	t := view.Table{Columns: append(cols,
		view.Column{Name: "ingress", Role: view.RoleTitle},
		view.Column{Name: "host"},
		view.Column{Name: "path"},
		view.Column{Name: "backend"},
		view.Column{Name: "class", Priority: 2},
		view.Column{Name: "address", Priority: 3},
		view.Column{Name: "tls", Priority: 1},
	)}
	for _, i := range items {
		class := oneLine(cmp.Or(i.Spec.Class, i.Metadata.Annotations.Class))
		address := strings.Join(i.Status.LoadBalancer.addresses(), ", ")
		for _, r := range i.routes() {
			var row []view.Cell
			if withNS {
				row = append(row, view.Plain(i.Metadata.Namespace))
			}
			t.Add(append(row, view.Plain(i.Metadata.Name), view.Plain(r.host), view.Plain(r.path), view.Plain(r.backend),
				view.Plain(class), view.Plain(address), view.Plain(r.tls))...)
		}
	}
	t.Total = len(t.Rows)
	return t
}
