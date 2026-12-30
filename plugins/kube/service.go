package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.service.list: the Services, and whether anything answers behind each.
//
// The second half is what a Service does not say. It is an address and a selector, both of
// which are as they should be when the selector matches nothing, and `kubectl get services`
// prints the same line for one that serves and one that refuses every connection. What is
// behind it is in the EndpointSlices, which are read beside it.

func serviceListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.service.list",
		Title:    "Services",
		Summary:  "Services in one namespace or several, with their ports and how many endpoints are ready behind each",
		Keywords: []string{"endpoints", "loadbalancer", "clusterip", "nodeport", "selector"},
		Examples: []plugin.Example{
			{Title: "the Services with nothing behind them, anywhere", Inputs: map[string]any{"all-namespaces": true, "unhealthy": true}},
			{Title: "the Services of one namespace", Inputs: map[string]any{"namespace": []string{"production"}}},
		},
		Description: "The address is the cluster IP, None for a headless Service and the name an ExternalName stands for; the " +
			"external one is what a load balancer was given and the external IPs, or `pending` while there is neither. A port reads " +
			"`443→8443/TCP`: the Service's, then the pods' where it is another, and a node port in brackets.\n\nThe endpoints are those ready over " +
			"all of them, a pod counted once where it has an IPv4 and an IPv6 address, and one that is terminating not at " +
			"all. None ready behind a selector is a fault, and what `unhealthy` keeps. A Service with no selector, and an " +
			"ExternalName, have none to count.\n\nTwo calls for each namespace: the Services and the EndpointSlices, whose " +
			"column is empty, and said to be, where a credential may not read them. " + namespaceWords,
		Agent: "Type, addresses, ports and ready endpoints of each. `unhealthy` keeps those with a selector and nothing ready " +
			"behind it. " + agentNamespaceWords,
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "namespace",
		Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "kube.service.show", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"name": "service", "namespace": "namespace"}}},
		Run: runServiceList,
	}, append(nsFields(), plugin.Field{Name: "unhealthy", Type: plugin.Bool,
		Help: "only Services with a selector and no endpoint ready behind it"})...)
}

type serviceItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Type         string            `json:"type"`
		ClusterIP    string            `json:"clusterIP"`
		ExternalName string            `json:"externalName"`
		ExternalIPs  []string          `json:"externalIPs"`
		Selector     map[string]string `json:"selector"`
		Ports        []servicePort     `json:"ports"`

		SessionAffinity       string `json:"sessionAffinity"`
		ExternalTrafficPolicy string `json:"externalTrafficPolicy"`
		InternalTrafficPolicy string `json:"internalTrafficPolicy"`
		PublishNotReady       bool   `json:"publishNotReadyAddresses"`
	} `json:"spec"`
	Status struct {
		LoadBalancer balancer `json:"loadBalancer"`
	} `json:"status"`
}

type servicePort struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	NodePort int    `json:"nodePort"`
	// A number, or the name of a port of the pods.
	TargetPort any `json:"targetPort"`
}

// balancer is where a load balancer, or an ingress controller, is reached.
type balancer struct {
	Ingress []struct {
		IP       string `json:"ip"`
		Hostname string `json:"hostname"`
	} `json:"ingress"`
}

func (b balancer) addresses() []string {
	var out []string
	for _, in := range b.Ingress {
		if at := cmp.Or(in.IP, in.Hostname); at != "" {
			out = append(out, oneLine(at))
		}
	}
	return out
}

const externalName = "ExternalName"

// selects is whether the cluster looks for what is behind the Service. It does not for an
// ExternalName, whose selector nothing reads.
func (s serviceItem) selects() bool { return len(s.Spec.Selector) > 0 && s.Spec.Type != externalName }

// address is the cluster IP, or the name an ExternalName stands for, which kubectl prints
// under EXTERNAL-IP: the way in from outside for every other Service, and for this one
// the way out.
func (s serviceItem) address() string {
	if s.Spec.Type == externalName {
		return oneLine(s.Spec.ExternalName)
	}
	return s.Spec.ClusterIP
}

func (s serviceItem) external() string {
	at := append(s.Status.LoadBalancer.addresses(), s.Spec.ExternalIPs...)
	if len(at) == 0 && s.Spec.Type == "LoadBalancer" {
		return "pending"
	}
	return strings.Join(at, ", ")
}

func (p servicePort) String() string {
	out, target := strconv.Itoa(p.Port), ""
	switch v := p.TargetPort.(type) {
	case float64:
		target = strconv.Itoa(int(v))
	case string:
		target = oneLine(v)
	}
	if target != "" && target != out {
		out += "→" + target
	}
	out += "/" + cmp.Or(p.Protocol, "TCP")
	if p.NodePort != 0 {
		out += " (node " + strconv.Itoa(p.NodePort) + ")"
	}
	return out
}

// serviceOf is the label a slice names its Service by.
const serviceOf = "kubernetes.io/service-name"

type endpointSlice struct {
	Metadata  meta `json:"metadata"`
	Endpoints []struct {
		Addresses  []string `json:"addresses"`
		Conditions struct {
			Ready       *bool `json:"ready"`
			Terminating bool  `json:"terminating"`
		} `json:"conditions"`
		NodeName  string `json:"nodeName"`
		TargetRef struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"targetRef"`
	} `json:"endpoints"`
}

// endpoint is one that answers behind a Service, or is to.
type endpoint struct {
	who, pod, node string
	addresses      []string
	ready          bool
}

// backing is what is behind a Service: how many endpoints, and how many of them are ready.
type backing struct{ ready, total int }

// grade is of what answers: nothing, or everything it could have. Some of them ready is a
// Service that answers, and whether the rest are late is the workload's to be judged for
// (kube.workload.list), or every rollout would be a trouble in two lists.
func (b backing) grade() view.Grade {
	switch b.ready {
	case 0:
		return view.GradeFail
	case b.total:
		return view.GradeOK
	}
	return view.GradePlain
}

func backingOf(endpoints []endpoint) backing {
	b := backing{total: len(endpoints)}
	for _, e := range endpoints {
		if e.ready {
			b.ready++
		}
	}
	return b
}

// backings counts the endpoints of each Service, by its namespace and name.
func backings(all []endpointSlice) map[string]backing {
	of := map[string][]endpointSlice{}
	for _, slice := range all {
		service := slice.Metadata.Namespace + "/" + slice.Metadata.Labels[serviceOf]
		of[service] = append(of[service], slice)
	}
	out := map[string]backing{}
	for service, slices := range of {
		out[service] = backingOf(endpointsOf(slices))
	}
	return out
}

// endpointsOf is what is behind one Service, from its slices.
//
// What is counted is what answers and not its addresses. A Service of both families has a
// slice for each, with every pod in both, and the API lets an endpoint be in two slices
// while one replaces the other, and leaves it to the reader to take it once. So a pod is
// one by its name whatever its addresses are, and only an endpoint that names nothing,
// which somebody wrote by hand, is one by its address.
//
// A readiness that is not said is to be taken for true, by the API's own word. A pod on its
// way out is in neither number: every rollout has some, and they made one that has all its
// pods read 3/4.
func endpointsOf(all []endpointSlice) []endpoint {
	var out []endpoint
	for _, slice := range all {
		for _, e := range slice.Endpoints {
			ready := e.Conditions.Ready == nil || *e.Conditions.Ready
			if e.Conditions.Terminating && !ready {
				continue
			}
			who := e.TargetRef.Kind + "/" + e.TargetRef.Name
			if e.TargetRef.Name == "" {
				who = strings.Join(e.Addresses, ",")
			}
			at := slices.IndexFunc(out, func(o endpoint) bool { return o.who == who })
			if at < 0 {
				at, out = len(out), append(out, endpoint{who: who, node: oneLine(e.NodeName)})
				if e.TargetRef.Kind == "Pod" {
					out[at].pod = oneLine(e.TargetRef.Name)
				}
			}
			out[at].ready = out[at].ready || ready
			for _, address := range e.Addresses {
				if !slices.Contains(out[at].addresses, address) {
					out[at].addresses = append(out[at].addresses, address)
				}
			}
		}
	}
	return out
}

// service is a Service and what is behind it, which is nil where there is nothing to count
// or it could not be read.
type service struct {
	serviceItem
	behind *backing
}

func (s service) endpointsCell() view.Cell {
	if s.behind == nil {
		return view.Plain("")
	}
	return view.Status(fmt.Sprintf("%d/%d", s.behind.ready, s.behind.total), s.behind.grade())
}

// scopeServices is the Services one scope gave, and why their endpoints could not be read.
type scopeServices struct {
	services []service
	unread   *unreadNS
}

// readServices reads a scope's Services and what is behind them. Without the second there
// is still a list of the first, except for a call that asks which of them do not answer:
// that one has no answer then, and an empty table would be one.
func readServices(ctx context.Context, s selection, needed bool) (scopeServices, *view.Error) {
	var items list[serviceItem]
	if verr := getJSON(ctx, s, "services", &items); verr != nil {
		return scopeServices{}, verr
	}
	var found list[endpointSlice]
	verr := getJSON(ctx, s, "endpointslices.discovery.k8s.io", &found)
	if verr != nil && (needed || rejected(verr) != nil) {
		return scopeServices{}, verr
	}
	out := scopeServices{services: make([]service, len(items.Items))}
	if verr != nil {
		out.unread = &unreadNS{s.Namespace, verr}
	}
	behind := backings(found.Items)
	for i, item := range items.Items {
		out.services[i].serviceItem = item
		if verr == nil && item.selects() {
			b := behind[item.Metadata.Namespace+"/"+item.Metadata.Name]
			out.services[i].behind = &b
		}
	}
	return out, nil
}

func runServiceList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	unhealthy := req.Bool("unhealthy")
	scopes, unread, verr := readListing(ctx, l, func(ctx context.Context, s selection) ([]scopeServices, *view.Error) {
		got, err := readServices(ctx, s, unhealthy)
		return []scopeServices{got}, err
	})
	if verr != nil {
		return nil, verr
	}
	var all []service
	var noEndpoints []unreadNS
	for _, s := range scopes {
		all = append(all, s.services...)
		if s.unread != nil {
			noEndpoints = append(noEndpoints, *s.unread)
		}
	}
	empty := "no Services in " + l.scopeWords()
	if unhealthy {
		all = slices.DeleteFunc(all, func(s service) bool { return s.behind == nil })
		empty = "no Services with a selector in " + l.scopeWords()
		if n := len(all); n > 0 {
			empty = fmt.Sprintf("every Service with a selector in %s has an endpoint ready (%d checked)", l.scopeWords(), n)
		}
		all = slices.DeleteFunc(all, func(s service) bool { return s.behind.ready > 0 })
	}
	t := withEmpty(serviceTable(all, l.wide()), empty)
	if len(noEndpoints) > 0 {
		what := "the endpoints"
		if len(l.names) > 1 {
			what += " of " + whereWords(noEndpoints)
		}
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "kube.service.endpoints.unreadable",
			Message: what + " could not be read: " + oneLine(noEndpoints[0].err.Message),
			Hint:    "whether anything answers behind those Services is not known, and the rest of each row is whole",
		})
	}
	return withUnread(t, unread, 1), nil
}

func serviceTable(all []service, withNS bool) view.Table {
	slices.SortFunc(all, func(a, b service) int {
		return cmp.Or(strings.Compare(a.Metadata.Namespace, b.Metadata.Namespace), strings.Compare(a.Metadata.Name, b.Metadata.Name))
	})
	// The cluster IP is seldom what is looked for and the first to go; the name a load
	// balancer was given is as long as the rest of the row.
	t := view.Table{Columns: []view.Column{
		whereColumn(withNS),
		{Name: "service", Role: view.RoleTitle},
		{Name: "type", Priority: 1},
		{Name: "address", Priority: 3},
		{Name: "external", Priority: 2},
		{Name: "ports"},
		{Name: "endpoints", Kind: view.KindStatus},
	}}
	for _, s := range all {
		ports := make([]string, len(s.Spec.Ports))
		for i, p := range s.Spec.Ports {
			ports[i] = p.String()
		}
		t.Add(view.Plain(s.Metadata.Namespace), view.Plain(s.Metadata.Name), view.Plain(s.Spec.Type), view.Plain(s.address()),
			view.Plain(s.external()), view.Plain(strings.Join(ports, ", ")), s.endpointsCell())
	}
	t.Total = len(t.Rows)
	return t
}
