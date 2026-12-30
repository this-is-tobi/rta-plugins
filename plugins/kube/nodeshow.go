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

// kube.node.show: one node, whether it is well, and what it has left to give.
//
// kube.node.list says that a node is not Ready or that somebody cordoned it. What is asked
// next is why and since when, what keeps pods off it, and why one does not fit: the last is
// what its pods request against what it can allocate, which is no figure of the node, and
// which `kubectl describe node` adds up.
//
// It asks nobody, and holds to what kube.pod.show discloses. The labels and the annotations
// of a node are whatever a cloud, an installer or an operator put there, and only the labels
// the page names are on it.

// nodePodsShown is how many pods the page has in a table: the ones that take the most of a
// node are few, and a node that is gone has every one of its pods not ready for the same reason.
const nodePodsShown = 10

// onPods is the keys on the pods that a section of a page lists, which are those of the list
// of pods.
func onPods(section string) []plugin.Action {
	pod := map[string]string{"pod": "pod", "namespace": "namespace"}
	return []plugin.Action{
		{Key: "enter", Label: "show", Target: "kube.pod.show", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: section},
		{Key: "L", Label: "log", Target: "kube.log.get", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: section},
	}
}

func nodeShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.node.show",
		Title:    "Node",
		Summary:  "One node in detail: why it is not well, its taints, what its pods request of it, and its warning events",
		Keywords: []string{"describe", "allocatable", "capacity", "drain", "cordon", "notready"},
		Examples: []plugin.Example{
			{Title: "why a pod does not fit on a node", Inputs: map[string]any{"name": "worker-1"}},
		},
		Description: "What `kubectl describe node` has that explains a node. The status, `since` and the pressures are those of " +
			"kube.node.list, and `why` is what the cluster says of a node that is not Ready. Then its versions, runtime and " +
			"addresses, the conditions it reports besides Ready, its taints, and for cpu, memory and pods what it has, what can be " +
			"allocated, what the pods on it request and, where metrics-server answers, what is used. A pod that is over requests " +
			"nothing. The " + strconv.Itoa(nodePodsShown) + " pods that request the most are listed by their larger share of the " +
			"node, since metrics-server has no usage by node to give of them, the ones that are not ready with why, and the last " +
			strconv.Itoa(eventsShown) + " warning events of the node.\n\nThe annotations, the labels but its roles, zone and " +
			"instance type, and the images it holds are left out. Four calls: the node, then at once its pods, its warning events " +
			"and its usage. A part that may not be read says so in its place. What is requested is of every pod on the node, " +
			"whatever namespaces are named.\n\n" + filterNamespaceWords,
		Agent: "One node: status and why, versions, addresses, conditions, taints, cpu, memory and pods (capacity, allocatable, " +
			"requested, used with metrics-server), the pods requesting most, the pods not ready, last warning events. " +
			agentFilterNamespaceWords,
		Safety:     plugin.Read,
		Idempotent: true,
		Actions:    slices.Concat(onPods("pods"), onPods("notready")),
		Run:        runNodeShow,
	}, append([]plugin.Field{{Name: "name", Type: plugin.String, Required: true, Positional: true, Help: "the node to show",
		Live: true, Suggest: suggestNodes}}, filterFields()...)...)
}

// nodeDetail is what the page takes of a node beside what its row does.
type nodeDetail struct {
	Spec struct {
		Taints []nodeTaint `json:"taints"`
	} `json:"spec"`
	Status struct {
		Capacity    map[string]string `json:"capacity"`
		Allocatable map[string]string `json:"allocatable"`
		Addresses   []struct {
			Type    string `json:"type"`
			Address string `json:"address"`
		} `json:"addresses"`
		NodeInfo struct {
			ContainerRuntimeVersion string `json:"containerRuntimeVersion"`
			OSImage                 string `json:"osImage"`
			KernelVersion           string `json:"kernelVersion"`
			Architecture            string `json:"architecture"`
		} `json:"nodeInfo"`
	} `json:"status"`
}

type nodeTaint struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	Effect    string    `json:"effect"`
	TimeAdded time.Time `json:"timeAdded"`
}

// cordonTaint is the one the cluster adds to a node somebody cordoned, and takes away with it.
const cordonTaint = "node.kubernetes.io/unschedulable"

type shownNode struct {
	nodeItem
	detail nodeDetail
}

func (n *shownNode) UnmarshalJSON(raw []byte) error {
	return errors.Join(json.Unmarshal(raw, &n.nodeItem), json.Unmarshal(raw, &n.detail))
}

// placedPod is a pod as the lists read it and what it requests of the node it is on.
type placedPod struct {
	podItem
	spec struct {
		Spec struct {
			InitContainers []podContainer `json:"initContainers"`
			Containers     []podContainer `json:"containers"`
			// What the pod asks for as a whole, which stands for what its containers do.
			Resources struct {
				Requests map[string]string `json:"requests"`
			} `json:"resources"`
			Overhead map[string]string `json:"overhead"`
		} `json:"spec"`
	}
}

func (p *placedPod) UnmarshalJSON(raw []byte) error {
	return errors.Join(json.Unmarshal(raw, &p.podItem), json.Unmarshal(raw, &p.spec))
}

// requested is what the scheduler counts of a resource for the pod, as PodRequests from
// k8s.io/component-helpers/resource has it: what its containers ask for together, or what one
// init container does if that is more, since those run one at a time and before the others. A
// sidecar runs beside all that starts after it.
func (p placedPod) requested(resource string) float64 {
	of := func(amounts map[string]string) float64 {
		n, _ := format.ParseQuantity(amounts[resource])
		return n
	}
	spec := p.spec.Spec
	var beside, starting, running float64
	for _, c := range spec.InitContainers {
		asked := of(c.Resources.Requests)
		if c.RestartPolicy == "Always" {
			beside += asked
			asked = 0
		}
		starting = max(starting, beside+asked)
	}
	for _, c := range spec.Containers {
		running += of(c.Resources.Requests)
	}
	total := max(starting, beside+running)
	if _, whole := spec.Resources.Requests[resource]; whole {
		total = of(spec.Resources.Requests)
	}
	return total + of(spec.Overhead)
}

// nodePage is one node and what was read beside it.
type nodePage struct {
	node   shownNode
	health nodeHealth
	now    time.Time
	// names is the namespaces whose pods may be named, every one when there is none. What the
	// node has left is of all of its pods.
	names  []string
	pods   []placedPod
	events []eventItem
	usage  nodeMetricsItem

	podsErr, eventsErr, usageErr *view.Error
}

func runNodeShow(ctx context.Context, req plugin.Request) (view.View, error) {
	name, verr := objectName(req, "name", "node")
	if verr != nil {
		return nil, verr
	}
	names, verr := namespaceNames(req)
	if verr != nil {
		return nil, verr
	}
	s, verr := selectionFor(req, nil)
	if verr != nil {
		return nil, verr
	}
	p := &nodePage{now: time.Now(), names: names}
	if verr := getJSON(ctx, s, "node", &p.node, name); verr != nil {
		if verr.Code == "kube.notfound" {
			return nil, noSuchNode(s, name, "name")
		}
		return nil, verr
	}
	p.health = healthOfNode(p.node.nodeItem)
	p.read(ctx, s, name)
	if refusal := rejected(p.podsErr, p.eventsErr, p.usageErr); refusal != nil {
		return nil, refusal
	}
	return p.page(req.Surface()), nil
}

func noSuchNode(s selection, name, input string) *view.Error {
	return view.Errorf("kube.node.unknown", "%s has no node called %q", s.where(), name).
		WithHint(s.sf.CapabilityName("kube.node.list") + " shows the nodes this cluster has").WithInput(input)
}

// read makes the reads beside the node's own, all at once and each narrowed to the node by the
// API server. name is one it has just answered to, and held to the characters of one before that
// (objectName): it goes into two selectors, where a comma would add to what is selected, and a
// path.
func (p *nodePage) read(ctx context.Context, s selection, name string) {
	var pods list[placedPod]
	var events list[eventItem]
	everywhere, inDefault := s, s
	everywhere.AllNS = true
	// Where an event goes whose object is in no namespace.
	inDefault.Namespace = "default"
	var wg sync.WaitGroup
	for _, read := range []func(){
		func() {
			p.podsErr = getJSON(ctx, everywhere, "pods", &pods,
				"--field-selector=spec.nodeName="+name+",status.phase!=Succeeded,status.phase!=Failed")
		},
		func() {
			p.eventsErr = getJSON(ctx, inDefault, "events", &events,
				"--field-selector=involvedObject.kind=Node,involvedObject.name="+name+",type=Warning")
		},
		func() { p.usageErr = getRawJSON(ctx, s, "/apis/metrics.k8s.io/v1beta1/nodes/"+name, &p.usage) },
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			read()
		}()
	}
	wg.Wait()
	p.pods, p.events = pods.Items, events.Items
}

func (p *nodePage) page(sf plugin.Surface) view.View {
	page := partsOf(view.Section{ID: "node", Title: "Node", View: p.card()})
	page.add("resources", "Resources", p.resourceTable())
	page.add("conditions", "Conditions besides Ready", p.conditionTable())
	page.add("taints", "Taints", p.taintTable())
	of := ""
	if len(p.names) > 0 {
		of = " in " + keptWords(p.names)
	}
	page.add("notready", "Pods that are not ready"+of, p.notReadyTable())
	page.addRead("pods", "Pods that request the most"+of, p.podTable(), "the pods on the node", p.podsErr)
	page.addRead("events", "Last warning events", newestEvents(sf, p.events, false, plugin.AskOperator("kube node show")), "the events", p.eventsErr)
	return page.Sections
}

// card is the verdict first, and then what the node is.
func (p *nodePage) card() view.KeyValue {
	n, h := p.node, p.health
	status := nodeStatusCell(h)
	pairs := []view.Pair{{Key: view.StatusKey, Value: status.Text, Status: cmp.Or(view.Grade(status.Value), view.GradeOf(status.Text))}}
	add := func(key, value string) {
		if value = oneLine(value); value != "" {
			pairs = append(pairs, plainRow(key, value))
		}
	}
	if !h.ready {
		add("why", h.why)
	}
	add("since", age(h.since))
	if len(h.pressures) > 0 {
		pairs = append(pairs, view.Pair{Key: "pressure", Value: truncate(h.pressures, 3), Status: view.GradeWarn})
	}
	if h.cordoned {
		since := ""
		for _, t := range n.detail.Spec.Taints {
			if t.Key == cordonTaint && !t.TimeAdded.IsZero() {
				since = "since " + age(t.TimeAdded) + ", "
			}
		}
		add("cordoned", since+"no new pod is put on it")
	}
	add("node", n.Metadata.Name)
	if p.podsErr == nil {
		pods := strconv.Itoa(len(p.pods))
		if down := len(p.notReady()); down > 0 {
			pods += fmt.Sprintf(", %d not ready", down)
		}
		add("pods", pods)
	}
	var roles []string
	for label := range n.Metadata.Labels {
		if role, ok := strings.CutPrefix(label, "node-role.kubernetes.io/"); ok && role != "" {
			roles = append(roles, role)
		}
	}
	slices.Sort(roles)
	add("roles", strings.Join(roles, ", "))
	add("zone", n.Metadata.Labels["topology.kubernetes.io/zone"])
	add("instance type", n.Metadata.Labels["node.kubernetes.io/instance-type"])
	info := n.detail.Status.NodeInfo
	add("version", n.Status.NodeInfo.KubeletVersion)
	add("runtime", info.ContainerRuntimeVersion)
	add("os", strings.Join(slices.DeleteFunc([]string{info.OSImage, info.KernelVersion, info.Architecture}, func(s string) bool { return s == "" }), ", "))
	addresses := make([]string, len(n.detail.Status.Addresses))
	for i, a := range n.detail.Status.Addresses {
		addresses[i] = a.Type + " " + a.Address
	}
	add("addresses", strings.Join(addresses, ", "))
	add("age", age(n.Metadata.CreationTimestamp))
	return view.KeyValue{Pairs: pairs}
}

// resourceTable is what the node has of the three things that keep a pod off it when they run
// out: what the machine has, what of it pods may be given, what those on it asked for, and what
// is used. Requested is no usage and has no bad end: a node at 100% of it does its work, and
// takes no pod that asks for more. A figure that was not read has no column, since an empty one
// reads as nothing asked for.
func (p *nodePage) resourceTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "resource", Role: view.RoleTitle},
		{Name: "capacity", Priority: 2},
		{Name: "allocatable"},
	}}
	if p.podsErr == nil {
		t.Columns = append(t.Columns, view.Column{Name: "requested"}, view.Column{Name: "requested %", Kind: view.KindPercent})
	}
	if p.usageErr == nil {
		t.Columns = append(t.Columns, view.Column{Name: "used"}, view.Column{Name: "used %", Kind: view.KindUsage})
	}
	for _, r := range []struct {
		name, used string
		words      func(float64) string
	}{
		{"cpu", p.usage.Usage.CPU, cpuCores},
		{"memory", p.usage.Usage.Memory, func(n float64) string { return format.Bytes(uint64(n)) }},
		{"pods", "", func(n float64) string { return strconv.Itoa(int(n)) }},
	} {
		amount := func(quantity string) (view.Cell, float64) {
			n, ok := format.ParseQuantity(quantity)
			if !ok {
				return view.Plain(""), 0
			}
			return view.Plain(r.words(n)), n
		}
		has, _ := amount(p.node.detail.Status.Capacity[r.name])
		gives, allocatable := amount(p.node.detail.Status.Allocatable[r.name])
		row := []view.Cell{view.Plain(r.name), has, gives}
		if p.podsErr == nil {
			asked := p.requested(r.name)
			row = append(row, view.Plain(r.words(asked)), shareCell(percentOf(asked, allocatable), asked/allocatable))
		}
		if p.usageErr == nil {
			used, n := amount(r.used)
			share := view.Plain("")
			if used.Text != "" {
				share = shareCell(percentOf(n, allocatable), n/allocatable)
			}
			row = append(row, used, share)
		}
		t.Add(row...)
	}
	t.Total = len(t.Rows)
	if p.usageErr != nil {
		t.Warnings = []view.Error{p.usageUnread()}
	}
	return t
}

// requested is what the pods on the node ask for together, of pods one each.
func (p *nodePage) requested(resource string) float64 {
	if resource == "pods" {
		return float64(len(p.pods))
	}
	total := 0.0
	for _, pod := range p.pods {
		total += pod.requested(resource)
	}
	return total
}

// usageUnread is why there is no usage. A cluster without metrics-server is an ordinary one, and
// so is a node it has no figure of yet, so that is said and is no gap in the page.
func (p *nodePage) usageUnread() view.Error {
	out := view.Error{Code: "kube.part.unreadable", Message: "what is used of the node could not be read: " + oneLine(p.usageErr.Message),
		Hint: "the rest of the page is whole"}
	if p.usageErr.Code == "kube.notfound" {
		out.Code, out.Hint, out.Advisory = "kube.node.usage", p.usageErr.Hint, true
		if strings.Contains(p.usageErr.Message, "nodes.metrics.k8s.io") {
			out.Hint = "metrics-server answers and has no figure of this node, which is so for a minute after it joined and for as long as its kubelet does not answer"
		}
	}
	return out
}

// conditionTable is what the node reports besides Ready, which the card has: the pressures, a
// network that was not set up, and what a detector of the operator's own adds. Unknown is left
// out, being the silence of the kubelet that the card has said.
func (p *nodePage) conditionTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "condition", Role: view.RoleTitle},
		{Name: "since", Kind: view.KindDuration},
		{Name: "reason", Priority: 1},
		{Name: "message", Whole: true},
	}}
	for _, c := range p.node.Status.Conditions {
		if c.Type != "Ready" && c.Status == "True" {
			t.Add(view.Plain(oneLine(c.Type)), ageCell(c.LastTransitionTime), view.Plain(oneLine(c.Reason)), view.Plain(oneLine(c.Message)))
		}
	}
	t.Total = len(t.Rows)
	return t
}

func (p *nodePage) taintTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "taint", Role: view.RoleTitle},
		{Name: "effect"},
		{Name: "since", Kind: view.KindDuration},
	}}
	for _, taint := range p.node.detail.Spec.Taints {
		name := taint.Key
		if taint.Value != "" {
			name += "=" + taint.Value
		}
		t.Add(view.Plain(oneLine(name)), view.Plain(oneLine(taint.Effect)), ageCell(taint.TimeAdded))
	}
	t.Total = len(t.Rows)
	return t
}

// notReady is the pods on the node that kube.overview counts as such.
func (p *nodePage) notReady() []podItem {
	var out []podItem
	for _, pod := range p.pods {
		if standingOf(pod.podItem, p.now) == podDown {
			out = append(out, pod.podItem)
		}
	}
	return out
}

// named is whether a pod of namespace may be on the page by its name.
func (p *nodePage) named(namespace string) bool {
	return len(p.names) == 0 || slices.Contains(p.names, namespace)
}

func (p *nodePage) notReadyTable() view.Table {
	pods := slices.DeleteFunc(p.notReady(), func(pod podItem) bool { return !p.named(pod.Metadata.Namespace) })
	t := podTrouble(pods[:min(len(pods), nodePodsShown)], view.GradeFail, p.now)
	// They are all on this one.
	t.Columns[columnOf(t, "node")].Priority = 4
	t.Total = len(pods)
	return t
}

// podTable is the pods that ask for the most of the node, by the larger of their two shares: a
// node is full when either runs out.
func (p *nodePage) podTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "namespace"},
		{Name: "pod", Role: view.RoleTitle},
		{Name: "status", Kind: view.KindStatus},
		{Name: "cpu", Kind: view.KindNumber},
		{Name: "cpu %", Kind: view.KindPercent, Priority: 1},
		{Name: "memory", Kind: view.KindBytes},
		{Name: "memory %", Kind: view.KindPercent, Priority: 1},
	}}
	allocatable := func(resource string) float64 {
		n, _ := format.ParseQuantity(p.node.detail.Status.Allocatable[resource])
		return n
	}
	share := func(pod placedPod, resource string) float64 {
		if of := allocatable(resource); of > 0 {
			return pod.requested(resource) / of
		}
		return 0
	}
	// The amount and the share of one that asks for none of it say nothing, and one that asks for
	// neither is no part of what fills the node.
	cells := func(pod placedPod, resource string, amount view.Cell) []view.Cell {
		asked := pod.requested(resource)
		if asked == 0 {
			return []view.Cell{view.Plain(""), view.Plain("")}
		}
		return []view.Cell{amount, shareCell(percentOf(asked, allocatable(resource)), share(pod, resource))}
	}
	pods := slices.DeleteFunc(slices.Clone(p.pods), func(pod placedPod) bool {
		return !p.named(pod.Metadata.Namespace) || pod.requested("cpu") == 0 && pod.requested("memory") == 0
	})
	slices.SortStableFunc(pods, func(a, b placedPod) int {
		return cmp.Or(cmp.Compare(max(share(b, "cpu"), share(b, "memory")), max(share(a, "cpu"), share(a, "memory"))),
			strings.Compare(a.Metadata.Namespace, b.Metadata.Namespace), strings.Compare(a.Metadata.Name, b.Metadata.Name))
	})
	for _, pod := range pods[:min(len(pods), nodePodsShown)] {
		cpu, memory := pod.requested("cpu"), pod.requested("memory")
		t.Add(slices.Concat([]view.Cell{view.Plain(pod.Metadata.Namespace), view.Plain(pod.Metadata.Name), podCell(healthOf(pod.podItem))},
			cells(pod, "cpu", view.Number(cpuCores(cpu), cpu)), cells(pod, "memory", view.Bytes(uint64(memory))))...)
	}
	t.Total = len(pods)
	return t
}

// suggestNodes completes a node with the cluster's, each with its status beside it, and is as
// silent on any failure as suggestShownPods is.
func suggestNodes(ctx context.Context, req plugin.Request) []string {
	s := selection{Context: strings.TrimSpace(req.String("context")), sf: req.Surface()}
	if checkName("context", s.Context) != nil {
		return nil
	}
	nodes, verr := fetchNodes(ctx, s)
	if verr != nil {
		return nil
	}
	names := make([]string, len(nodes.Items))
	for i, n := range nodes.Items {
		names[i] = n.Metadata.Name + "\t" + healthOfNode(n).status
	}
	return names
}
