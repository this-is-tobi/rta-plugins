package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// podMetricColumns and nodeMetricColumns are named rather than inline because
// the kinds they declare are the whole of what makes a figure graded: KindUsage
// is a percentage of something with a ceiling — a container's limit, a node's
// allocatable — where nearing 100 is nearing the throttle or the OOM kill.
// TestOnlyTheColumnsWithACapacityBehindThemAreGraded is what holds that apart
// from the percentages in this same package that have no bad end.
func podMetricColumns(allNamespaces bool) []view.Column {
	cols := []view.Column{}
	if allNamespaces {
		cols = append(cols, view.Column{Name: "namespace"})
	}
	return append(cols,
		view.Column{Name: "pod", Role: view.RoleTitle},
		view.Column{Name: "cpu", Kind: view.KindNumber},
		view.Column{Name: "cpu %", Kind: view.KindUsage},
		view.Column{Name: "memory", Kind: view.KindBytes},
		view.Column{Name: "memory %", Kind: view.KindUsage},
	)
}

func nodeMetricColumns() []view.Column {
	return []view.Column{
		{Name: "node"},
		{Name: "cpu", Kind: view.KindNumber},
		{Name: "cpu %", Kind: view.KindUsage},
		{Name: "memory", Kind: view.KindBytes},
		{Name: "memory %", Kind: view.KindUsage},
	}
}

// kube.metrics.pod / kube.metrics.node: usage against what was actually
// asked for, not a `kubectl top` clone.
//
// Raw usage numbers answer "how busy is this pod" for one pod somebody
// already suspects; the SRE question is "which pods are close enough to
// their own limit to be the next OOMKilled or throttled one", which needs
// the limit joined in. Both come from the same `kubectl get -o json` shape
// this plugin already reads (pods, nodes) plus one more source: the
// metrics.k8s.io aggregation API, reached through `kubectl get --raw`
// because `kubectl top` has never had reliable `-o json` support across
// versions, and this plugin's own error classification (kubectl.go) already
// exists to turn a raw API response into something readable — `--raw`
// composes with that for free, `top`'s own text output would not.
//
// metrics.k8s.io is the metrics-server add-on, not a given: a cluster
// without it answers this with "the server could not find the requested
// resource", which classify() already turns into kube.notfound. That code is
// generic across every "not found" this plugin can hit, so the specific,
// actionable hint is added here rather than in the shared classifier.

// rawArgs builds `kubectl get --raw <path>` arguments. Deliberately not
// selection.args(): --namespace and --all-namespaces are flags of the
// resource-listing machinery `--raw` bypasses entirely, and passing them
// would be an error kubectl reports about the wrong thing, the same class of
// bug selection.args' own doc comment already describes for --all-namespaces
// placed before the verb. The namespace, when there is one, is already
// embedded in path by the caller.
func rawArgs(s selection, path string) []string {
	out := []string{"get", "--raw", path, "--request-timeout=" + requestTimeout}
	if s.Context != "" {
		out = append(out, "--context="+s.Context)
	}
	return out
}

// namespaceLabelRe is a Kubernetes namespace name and nothing wider: an
// RFC 1123 label. checkName's own char class allows dots, colons and
// slashes — needed for context names shaped like "arn:aws:eks:..." or
// "kind-rta-lab" — and a namespace inherits that permissiveness for free
// the moment it is concatenated into a raw API path rather than escaped:
// "x/../../../../../api/v1/nodes/<node>/proxy" is a namespace checkName
// accepts, and it reaches the whole kubelet API, the exact subresource
// rbac.go refuses to grant.
var namespaceLabelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func checkNamespaceLabel(v string) *view.Error {
	if v == "" {
		return nil
	}
	if !namespaceLabelRe.MatchString(v) {
		return view.Errorf("kube.name.invalid", "%q is not a usable namespace name", v).
			WithHint("namespace names are lowercase letters, digits and dashes, 63 at most, and begin " +
				"and end with a letter or a digit")
	}
	return nil
}

func getRawJSON(ctx context.Context, s selection, path string, out any) *view.Error {
	verr := rawJSON(ctx, s, path, out)
	if verr != nil && verr.Code == "kube.notfound" {
		return verr.WithHint("the metrics-server add-on is not installed on this cluster, " +
			"or metrics.k8s.io is not yet ready — `" + s.kubectlLine("get", "apiservices") + "` shows whether it is registered")
	}
	return verr
}

// rawJSON is getRawJSON for a path the API server itself serves, of which an add-on
// that is missing explains nothing.
func rawJSON(ctx context.Context, s selection, path string, out any) *view.Error {
	// A second, independent check on the path itself rather than trusting
	// every caller to have validated its own inputs before building one —
	// the same belt-and-suspenders fetchSummary's checkNodeName and this
	// file's checkNamespaceLabel already are individually, closed here so
	// a future raw path assembled from a field neither of them covers
	// cannot reopen the same traversal.
	if strings.Contains(path, "..") {
		return view.Errorf("kube.path.invalid", "%q is not a safe API path", path)
	}
	raw, verr := run(ctx, s.sf, rawArgs(s, path)...)
	if verr != nil {
		return verr
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return view.Errorf("kube.unreadable", "kubectl's answer for %s could not be read: %v", path, err)
	}
	return nil
}

type podMetricsItem struct {
	Metadata   meta `json:"metadata"`
	Containers []struct {
		Usage struct {
			CPU    string `json:"cpu"`
			Memory string `json:"memory"`
		} `json:"usage"`
	} `json:"containers"`
}

// podSpecItem reads only what pressure needs: every container's limits,
// summed per pod the same way the kubelet sums them for eviction. Requests
// are not read — a limit is the number that gets a container OOMKilled or
// CPU-throttled, which is the failure mode this view exists to give a head
// start on; a request is a scheduling input, a different question.
type podSpecItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Containers []struct {
			Resources struct {
				Limits map[string]string `json:"limits"`
			} `json:"resources"`
		} `json:"containers"`
	} `json:"spec"`
}

// podUsage is one pod's usage against its own limits, as a row of the table.
type podUsage struct {
	ns, name       string
	cpu            float64
	mem            uint64
	cpuPct, memPct string
	cpuPctN        float64
	memPctN        float64
}

// fetchPodUsage reads the usage of the pods of one scope and the limits it is
// measured against: two calls, which is what a namespace of a list costs.
func fetchPodUsage(ctx context.Context, s selection) ([]podUsage, *view.Error) {
	path := "/apis/metrics.k8s.io/v1beta1/pods"
	if !s.AllNS && s.Namespace != "" {
		// Re-validated here, at the point the path is built, rather than
		// trusted from selectionOf's own checkName call — the same reason
		// fetchSummary re-checks node: a later caller reaching this
		// function by another route must not be able to skip it by not
		// knowing it was needed, and checkName's wider char class (it
		// must also accept context names) does not catch a namespace
		// shaped like a traversal.
		if verr := checkNamespaceLabel(s.Namespace); verr != nil {
			return nil, verr
		}
		path = "/apis/metrics.k8s.io/v1beta1/namespaces/" + s.Namespace + "/pods"
	}
	var metrics list[podMetricsItem]
	if verr := getRawJSON(ctx, s, path, &metrics); verr != nil {
		return nil, verr
	}
	var specs list[podSpecItem]
	specErr := getJSON(ctx, s, "pods", &specs)
	requests := make(map[string]podBudget, len(specs.Items))
	if specErr == nil {
		for _, p := range specs.Items {
			requests[p.Metadata.Namespace+"/"+p.Metadata.Name] = budgetOf(p)
		}
	}

	rows := make([]podUsage, 0, len(metrics.Items))
	for _, m := range metrics.Items {
		var cpu float64
		var mem uint64
		for _, c := range m.Containers {
			if v, ok := format.ParseQuantity(c.Usage.CPU); ok {
				cpu += v
			}
			if v, ok := parseBytes(c.Usage.Memory); ok {
				mem += v
			}
		}
		b := requests[m.Metadata.Namespace+"/"+m.Metadata.Name]
		r := podUsage{ns: m.Metadata.Namespace, name: m.Metadata.Name, cpu: cpu, mem: mem}
		if b.memLimit > 0 {
			r.memPct, r.memPctN = percentOf(float64(mem), b.memLimit), float64(mem)/b.memLimit
		}
		if b.cpuLimit > 0 {
			r.cpuPct, r.cpuPctN = percentOf(cpu, b.cpuLimit), cpu/b.cpuLimit
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func runMetricsPod(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	// A call that names no namespace is the context's own, as it is for every
	// list here. `get --raw` is not kubectl resolving one for us: the path is the
	// cluster's list unless a namespace is in it, and the limits are read from the
	// namespace kubectl does resolve, so the usage of every pod of the cluster was
	// set beside the limits of one namespace's. The namespace is resolved from the
	// kubeconfig once and passed to both reads.
	if len(l.names) == 0 && !l.s.AllNS {
		cfg, verr := readConfig(ctx, l.s.sf)
		if verr != nil {
			return nil, verr
		}
		l.s.Namespace = cfg.namespaceOf(l.s.Context)
	}
	rows, unread, verr := readListing(ctx, l, fetchPodUsage)
	if verr != nil {
		return nil, verr
	}
	// Worst memory pressure first — OOMKilled is the failure mode this view
	// exists to give an SRE a head start on, so the pod closest to it leads.
	// CPU pressure as the tiebreaker for pods with no memory limit set at
	// all, rather than falling back to an arbitrary name sort. A pod that ties
	// on both is put where its namespace and name say, so that the page of
	// several namespaces is the same page whichever way the list was written.
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].memPctN != rows[j].memPctN {
			return rows[i].memPctN > rows[j].memPctN
		}
		if rows[i].cpuPctN != rows[j].cpuPctN {
			return rows[i].cpuPctN > rows[j].cpuPctN
		}
		if rows[i].ns != rows[j].ns {
			return rows[i].ns < rows[j].ns
		}
		return rows[i].name < rows[j].name
	})

	cols := podMetricColumns(l.wide())
	out := view.Table{Columns: cols}
	for _, r := range rows {
		var line []view.Cell
		if l.wide() {
			line = append(line, view.Plain(r.ns))
		}
		// The cores valued as cores whichever way they are written: 250m and
		// 1.25 are a quarter of a core and a core and a quarter.
		out.Add(append(line, view.Plain(r.name), view.Number(cpuCores(r.cpu), r.cpu), shareCell(r.cpuPct, r.cpuPctN),
			view.Bytes(r.mem), shareCell(r.memPct, r.memPctN))...)
	}
	out.Total = len(out.Rows)
	t := withEmpty(out,
		"no pod metrics in "+l.scopeWords())
	return withUnread(t, unread, 1), nil
}

// podBudget is one pod's summed container requests/limits — the ceiling
// usage is measured against, not the usage itself.
type podBudget struct {
	cpuLimit, memLimit float64
}

func budgetOf(p podSpecItem) podBudget {
	var b podBudget
	for _, c := range p.Spec.Containers {
		if v, ok := format.ParseQuantity(c.Resources.Limits["cpu"]); ok {
			b.cpuLimit += v
		}
		if v, ok := parseBytes(c.Resources.Limits["memory"]); ok {
			b.memLimit += float64(v)
		}
	}
	return b
}

// cpuCores renders a core count the way `kubectl top` does for anything
// under a whole core: millicores below 1, two decimal cores at and above it.
func cpuCores(cores float64) string {
	if cores < 1 {
		return fmt.Sprintf("%dm", int(cores*1000))
	}
	return fmt.Sprintf("%.2f", cores)
}

type nodeMetricsItem struct {
	Metadata meta `json:"metadata"`
	Usage    struct {
		CPU    string `json:"cpu"`
		Memory string `json:"memory"`
	} `json:"usage"`
}

func runMetricsNode(ctx context.Context, req plugin.Request) (view.View, error) {
	s, verr := selectionOf(req)
	if verr != nil {
		return nil, verr
	}
	var metrics list[nodeMetricsItem]
	if verr := getRawJSON(ctx, s, "/apis/metrics.k8s.io/v1beta1/nodes", &metrics); verr != nil {
		return nil, verr
	}
	var nodes list[nodeItem]
	nodeErr := getJSON(ctx, s, "nodes", &nodes)
	allocatable := make(map[string]nodeItem, len(nodes.Items))
	if nodeErr == nil {
		for _, n := range nodes.Items {
			allocatable[n.Metadata.Name] = n
		}
	}

	sort.Slice(metrics.Items, func(i, j int) bool {
		return metrics.Items[i].Metadata.Name < metrics.Items[j].Metadata.Name
	})
	cols := nodeMetricColumns()
	t := view.Table{Columns: cols}
	for _, m := range metrics.Items {
		cpu, _ := format.ParseQuantity(m.Usage.CPU)
		mem, _ := parseBytes(m.Usage.Memory)
		cpuPct, memPct := view.Plain(""), view.Plain("")
		if n, ok := allocatable[m.Metadata.Name]; ok {
			if allocCPU, ok := format.ParseQuantity(n.Status.Allocatable.CPU); ok {
				cpuPct = shareCell(percentOf(cpu, allocCPU), cpu/allocCPU)
			}
			if allocMem, ok := parseBytes(n.Status.Allocatable.Memory); ok {
				memPct = shareCell(percentOf(float64(mem), float64(allocMem)), float64(mem)/float64(allocMem))
			}
		}
		t.Add(view.Plain(m.Metadata.Name), view.Number(cpuCores(cpu), cpu), cpuPct, view.Bytes(mem), memPct)
	}
	t.Total = len(t.Rows)
	return withEmpty(t, "no node metrics"), nil
}
