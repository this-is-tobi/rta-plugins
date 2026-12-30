package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.service.show: one Service, and whether a request to it reaches a pod that is ready.
//
// Its row counts what is behind it, and a count of none has three causes that look alike
// there: a selector that matches nothing, pods that match and are not ready, and a port that
// is no port of theirs. The pods are read beside the endpoints to tell them apart, since the
// one that waits for a node or for its image has no address and is in no EndpointSlice.
//
// It asks nobody, and holds to what kube.pod.show discloses.

func serviceShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.service.show",
		Title:    "Service",
		Summary:  "One Service in detail: whether it reaches pods that are ready and why not, its endpoints, and what leads to it",
		Keywords: []string{"describe", "selector", "loadbalancer", "unreachable"},
		Examples: []plugin.Example{
			{Title: "why nothing answers behind a service", Inputs: map[string]any{"name": "web", "namespace": "production"}},
		},
		Description: "`status` says what a request meets: how many of its endpoints are ready, a selector that no pod " +
			"matches, pods that match and have no endpoint yet, a port whose target none of them declares, or a Service with no " +
			"pods to find, having no selector or being another name (ExternalName). Then where it is reached, its selector and " +
			"its ports, and what it changes of how a request is sent on: a traffic policy, a session affinity, addresses " +
			"published before they are ready.\n\nThe endpoints are those of kube.service.list, at most " +
			strconv.Itoa(podsShown) + " of them, not ready first, each with its pod, the status and the reason that " +
			"kube.pod.show has for it; a pod that matches and has no address yet is among them. What leads here are the rows of " +
			"kube.ingress.list that have it for a backend, of its own namespace alone. The events are the last " +
			strconv.Itoa(eventsShown) + " of this very Service, shown as kube.pod.show shows them. The annotations are left " +
			"out.\n\nWithout `namespace` it is the context's own. Six calls: the Service, then at once its EndpointSlices, its " +
			"pods, its events, and the Ingresses and HTTPRoutes of the namespace. A part that may not be read says so in its place.",
		Agent: "One Service: `status` says whether a request reaches a ready pod and why not (no pod matches the selector, none " +
			"is ready, a port no pod declares), then addresses, selector, ports, its endpoints with the pod of each, the " +
			"Ingresses and HTTPRoutes of its namespace that lead to it, last events. Annotations are never shown. Without " +
			"`namespace` it is the context's own.",
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "namespace",
		Actions:    onPods("endpoints"),
		Run:        runServiceShow,
	},
		plugin.Field{Name: "name", Type: plugin.String, Required: true, Positional: true, Help: "the service to show",
			Live: true, Suggest: suggestShownServices},
		plugin.Field{Name: "namespace", Short: "n", Type: plugin.String, Config: "namespace",
			Help: "namespace the service is in — the context's own when omitted",
			Live: true, Suggest: suggestNamespaces})
}

// selectedPod is a pod behind a Service, with the ports it gives a name to.
type selectedPod struct {
	podItem
	ports []podPort
}

type podPort struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
}

// UnmarshalJSON takes the ports of the containers a Service is resolved against, which are those
// that run beside each other: an init container is one of them when it is always restarted.
func (p *selectedPod) UnmarshalJSON(raw []byte) error {
	type container struct {
		RestartPolicy string    `json:"restartPolicy"`
		Ports         []podPort `json:"ports"`
	}
	var of struct {
		Spec struct {
			Containers     []container `json:"containers"`
			InitContainers []container `json:"initContainers"`
		} `json:"spec"`
	}
	if err := errors.Join(json.Unmarshal(raw, &p.podItem), json.Unmarshal(raw, &of)); err != nil {
		return err
	}
	for _, c := range of.Spec.Containers {
		p.ports = append(p.ports, c.Ports...)
	}
	for _, c := range of.Spec.InitContainers {
		if c.RestartPolicy == "Always" {
			p.ports = append(p.ports, c.Ports...)
		}
	}
	return nil
}

// servicePage is what the page is drawn from, and why a part of it could not be.
type servicePage struct {
	service   serviceItem
	endpoints []endpoint
	pods      []selectedPod
	entries   scopeEntries
	events    []eventItem

	endpointsErr, podsErr, entriesErr, eventsErr *view.Error
}

func runServiceShow(ctx context.Context, req plugin.Request) (view.View, error) {
	name, verr := objectName(req, "name", "service")
	if verr != nil {
		return nil, verr
	}
	s, verr := selectionOf(req)
	if verr != nil {
		return nil, verr
	}
	if verr := checkNamespaceLabel(s.Namespace); verr != nil {
		return nil, verr.WithInput("namespace")
	}
	p := &servicePage{}
	if verr := getJSON(ctx, s, "services", &p.service, name); verr != nil {
		if verr.Code == "kube.notfound" {
			return nil, view.Errorf("kube.service.notfound", "no service called %q in %s", name, s.scopeWords()).
				WithHint(s.lists("kube.service.list", " lists the ones there are")).WithInput("name")
		}
		return nil, verr
	}
	// What is behind it is in its namespace, which a call that names none has only now learnt.
	s.Namespace = p.service.Metadata.Namespace
	p.read(ctx, s)
	if refusal := rejected(p.endpointsErr, p.podsErr, p.entriesErr, p.eventsErr); refusal != nil {
		return nil, refusal
	}
	return p.page(req.Surface()), nil
}

// read makes the reads beside the Service's own, all at once, and leaves out those whose answer
// nothing in the cluster looks at: the selector of an ExternalName, the pods of no selector.
func (p *servicePage) read(ctx context.Context, s selection) {
	var wg sync.WaitGroup
	if p.service.Spec.Type != externalName {
		wg.Go(func() {
			var found list[endpointSlice]
			p.endpointsErr = getJSON(ctx, s, "endpointslices.discovery.k8s.io", &found, "--selector="+serviceOf+"="+p.service.Metadata.Name)
			p.endpoints = endpointsOf(found.Items)
		})
	}
	if p.service.selects() {
		wg.Go(func() {
			var found list[selectedPod]
			p.podsErr = getJSON(ctx, s, "pods", &found, "--selector="+p.service.selector())
			// One on its way out is no more behind the Service, as in its endpoints.
			p.pods = slices.DeleteFunc(found.Items, func(pod selectedPod) bool { return pod.Metadata.DeletionTimestamp != nil })
		})
	}
	wg.Go(func() { p.entries, p.entriesErr = readEntries(ctx, s) })
	wg.Go(func() {
		var found list[eventItem]
		p.eventsErr = getJSON(ctx, s, "events", &found, "--field-selector=involvedObject.uid="+p.service.Metadata.UID)
		p.events = found.Items
	})
	wg.Wait()
}

func (p *servicePage) page(sf plugin.Surface) view.View {
	page := partsOf(view.Section{ID: "service", Title: "Service", View: p.card()})
	page.addRead("endpoints", "Endpoints", p.endpointTable(), "the endpoints", p.endpointsErr)
	page.addRead("routes", "What leads here", p.routeTable(), "the Ingresses and HTTPRoutes", p.entriesErr)
	page.addRead("events", "Last events", eventsOfOne(sf, p.events, plugin.AskOperator("kube service show")), "the events", p.eventsErr)
	return page.Sections
}

func (p *servicePage) card() view.KeyValue {
	s := p.service
	verdict, grade := p.verdict()
	pairs := []view.Pair{{Key: view.StatusKey, Value: verdict, Status: grade}}
	add := func(key, value string) {
		if value != "" {
			pairs = append(pairs, plainRow(key, value))
		}
	}
	add("name", s.Metadata.Name)
	add("namespace", s.Metadata.Namespace)
	add("type", s.Spec.Type)
	add("address", s.address())
	add("external", s.external())
	if s.selects() {
		add("selector", s.selector())
	}
	ports := make([]string, len(s.Spec.Ports))
	for i, port := range s.Spec.Ports {
		ports[i] = strings.TrimSpace(port.Name + " " + port.String())
	}
	add("ports", strings.Join(ports, ", "))
	add("traffic policy", s.trafficPolicy())
	if s.Spec.SessionAffinity != "None" {
		add("session affinity", s.Spec.SessionAffinity)
	}
	if s.Spec.PublishNotReady {
		add("not ready pods", "are sent requests like the others, and are ready among its endpoints")
	}
	add("age", age(s.Metadata.CreationTimestamp))
	return view.KeyValue{Pairs: pairs}
}

// selector is what the Service finds its pods by, as `kubectl get` takes it.
func (s serviceItem) selector() string { return labelSelector{MatchLabels: s.Spec.Selector}.String() }

// trafficPolicy is where a request may be sent on to, or nothing where that is anywhere.
func (s serviceItem) trafficPolicy() string {
	var from []string
	if s.Spec.ExternalTrafficPolicy == "Local" {
		from = append(from, "outside")
	}
	if s.Spec.InternalTrafficPolicy == "Local" {
		from = append(from, "inside")
	}
	if len(from) == 0 {
		return ""
	}
	return "Local: a request from " + format.And(from) + " reaches only the pods of the node it comes to"
}

// verdict is what a request to the Service meets, in a sentence.
func (p *servicePage) verdict() (string, view.Grade) {
	s := p.service
	if s.Spec.Type == externalName {
		return "no pods to find: it is another name for " + s.address(), view.GradePlain
	}
	b := backingOf(p.endpoints)
	count, grade := fmt.Sprintf("%d/%d endpoints ready", b.ready, b.total), b.grade()
	if !s.selects() {
		switch {
		case p.endpointsErr != nil:
			return "no selector to find pods by, and its endpoints could not be read", view.GradeWarn
		case b.total == 0:
			return "no selector to find pods by, and no endpoint that somebody else gave it", view.GradeWarn
		}
		return count + ", which it has from somebody else: it has no selector to find pods by", grade
	}
	switch {
	case p.podsErr == nil && len(p.pods) == 0 && b.total == 0:
		return "no pod matches its selector, " + s.selector(), view.GradeFail
	case p.endpointsErr != nil && p.podsErr != nil:
		return "not known: neither its endpoints nor its pods could be read", view.GradeWarn
	case p.endpointsErr != nil:
		b = backing{total: len(p.pods)}
		for _, pod := range p.pods {
			if conditionIsTrue(pod.podItem, "Ready") {
				b.ready++
			}
		}
		count, grade = fmt.Sprintf("%d/%d pods of its selector ready, its endpoints could not be read", b.ready, b.total), b.grade()
	case b.total == 0 && p.podsErr != nil:
		return "no endpoint behind its selector, " + s.selector(), view.GradeFail
	case b.total == 0:
		return "no endpoint yet for " + format.CountOf(len(p.pods), "pod") + " that " + plural(len(p.pods), "matches", "match") +
			" its selector, " + s.selector(), view.GradeFail
	}
	// The endpoints of a port that is no port of the pods are as ready as the others: what makes
	// one ready is its pod.
	if nowhere := p.undeclared(); len(nowhere) > 0 {
		return count + ", and " + strings.Join(nowhere, ", "), view.GradeFail
	}
	return count, grade
}

// undeclared is the ports of the Service whose target is a name that none of its pods gives to
// a port. One that some of them declare is a rollout from one name to another.
func (p *servicePage) undeclared() []string {
	if len(p.pods) == 0 {
		return nil
	}
	var out []string
	for _, port := range p.service.Spec.Ports {
		target, named := port.TargetPort.(string)
		if !named || slices.ContainsFunc(p.pods, func(pod selectedPod) bool {
			return slices.ContainsFunc(pod.ports, func(has podPort) bool {
				return has.Name == target && cmp.Or(has.Protocol, "TCP") == cmp.Or(port.Protocol, "TCP")
			})
		}) {
			continue
		}
		out = append(out, fmt.Sprintf("port %d leads nowhere: no pod has a port named %s", port.Port, oneLine(target)))
	}
	return out
}

// endpointTable is what is behind the Service, and the pods it selects that are not yet. A pod
// that is over will have no address, and is no part of the answer.
func (p *servicePage) endpointTable() view.Table {
	pods := map[string]selectedPod{}
	for _, pod := range p.pods {
		pods[pod.Metadata.Name] = pod
	}
	rows, behind := slices.Clone(p.endpoints), map[string]bool{}
	for _, e := range p.endpoints {
		behind[e.pod] = true
	}
	for _, pod := range p.pods {
		if p.endpointsErr == nil && !behind[pod.Metadata.Name] && !finished(pod.Status.Phase) {
			rows = append(rows, endpoint{pod: pod.Metadata.Name, node: pod.Spec.NodeName})
		}
	}
	slices.SortStableFunc(rows, func(a, b endpoint) int {
		return cmp.Or(strings.Compare(yesNo(a.ready), yesNo(b.ready)), strings.Compare(a.pod, b.pod), slices.Compare(a.addresses, b.addresses))
	})
	// Endpoints that are of no pod have their address for a name.
	pod, address := view.Column{Name: "pod", Role: view.RoleTitle}, view.Column{Name: "address"}
	if !slices.ContainsFunc(rows, func(e endpoint) bool { return e.pod != "" }) {
		pod, address = view.Column{Name: "pod", Priority: 1}, view.Column{Name: "address", Role: view.RoleTitle}
	}
	t := view.Table{Columns: []view.Column{
		whereColumn(false), pod, address,
		{Name: "ready", Kind: view.KindStatus},
		{Name: "status", Kind: view.KindStatus},
		{Name: "node", Priority: 1},
		{Name: "detail", Priority: 1},
	}}
	now := time.Now()
	for _, e := range rows[:min(len(rows), podsShown)] {
		ready, status, detail := view.Status("no", view.GradeWarn), view.Plain(""), ""
		if e.ready {
			ready = view.Status("yes", view.GradeOK)
		}
		if of, known := pods[e.pod]; known {
			status, detail = podCell(healthOf(of.podItem)), whyOf(of.podItem, now)
		}
		t.Add(view.Plain(p.service.Metadata.Namespace), view.Plain(e.pod), view.Plain(strings.Join(e.addresses, ", ")), ready, status,
			view.Plain(e.node), view.Plain(detail))
	}
	t.Total = len(rows)
	if p.podsErr != nil {
		t.Warnings = append(t.Warnings, unreadPart("the pods of its selector", p.podsErr))
	}
	return t
}

// routeTable is the rows of kube.ingress.list that lead to the Service.
func (p *servicePage) routeTable() view.Table {
	self := p.service.Metadata.Namespace + "/" + p.service.Metadata.Name
	var here []entry
	for _, e := range p.entries.entries {
		e.routes = slices.DeleteFunc(slices.Clone(e.routes), func(r route) bool { return !slices.Contains(r.services, self) })
		if len(e.routes) > 0 {
			here = append(here, e)
		}
	}
	t := ingressTable(here, false)
	if e := p.entries.noIngresses; e != nil {
		t.Warnings = append(t.Warnings, unreadPart("the Ingresses", e))
	}
	if e := p.entries.noRoutes; e != nil && e.Code != kindUnserved {
		t.Warnings = append(t.Warnings, unreadPart("the HTTPRoutes", e))
	}
	return t
}

// suggestShownServices completes a Service with those of the namespace the call would read, each
// with how many of its endpoints are ready, and as silent as suggestShownPods on any failure.
func suggestShownServices(ctx context.Context, req plugin.Request) []string {
	s, ok := completing(req)
	if !ok {
		return nil
	}
	found, verr := readServices(ctx, s, false)
	if verr != nil {
		return nil
	}
	names := make([]string, len(found.services))
	for i, of := range found.services {
		names[i] = of.Metadata.Name + "\t" + cmp.Or(of.endpointsCell().Text, of.Spec.Type)
	}
	slices.Sort(names)
	return names
}
