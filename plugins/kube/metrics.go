package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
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
		Name  string `json:"name"`
		Usage struct {
			CPU    string `json:"cpu"`
			Memory string `json:"memory"`
		} `json:"usage"`
	} `json:"containers"`
}

// podSpecItem reads only what pressure needs: every container's limits.
// Requests are not read — a limit is the number that gets a container
// OOMKilled or CPU-throttled, which is the failure mode this view exists to
// give a head start on; a request is a scheduling input, a different question.
type podSpecItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Containers     []limitedContainer `json:"containers"`
		InitContainers []limitedContainer `json:"initContainers"`
	} `json:"spec"`
}

type limitedContainer struct {
	Name      string `json:"name"`
	Resources struct {
		Limits map[string]string `json:"limits"`
	} `json:"resources"`
}

// podUsage is one pod's usage, and how close its closest container is to its
// limit, as a row of the table.
type podUsage struct {
	ns, name       string
	cpu            float64
	mem            uint64
	cpuPct, memPct string
	cpuPctN        float64
	memPctN        float64
	// limitsErr is why the limits of its namespace could not be read.
	limitsErr *view.Error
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
	limits := make(map[string]map[string]containerLimit, len(specs.Items))
	if specErr == nil {
		for _, p := range specs.Items {
			limits[p.Metadata.Namespace+"/"+p.Metadata.Name] = limitsOf(p)
		}
	}

	rows := make([]podUsage, 0, len(metrics.Items))
	for _, m := range metrics.Items {
		r := podUsage{ns: m.Metadata.Namespace, name: m.Metadata.Name, limitsErr: specErr}
		own := limits[m.Metadata.Namespace+"/"+m.Metadata.Name]
		for _, c := range m.Containers {
			if v, ok := format.ParseQuantity(c.Usage.CPU); ok {
				r.cpu += v
				r.cpuPct, r.cpuPctN = closer(r.cpuPct, r.cpuPctN, v, own[c.Name].cpu)
			}
			if v, ok := parseBytes(c.Usage.Memory); ok {
				r.mem += v
				r.memPct, r.memPctN = closer(r.memPct, r.memPctN, float64(v), own[c.Name].mem)
			}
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
	blind, why := 0, (*view.Error)(nil)
	for _, r := range rows {
		if r.limitsErr != nil {
			blind, why = blind+1, r.limitsErr
		}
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
	if blind > 0 {
		out.Warnings = append(out.Warnings, withoutShares("kube.limits.unreadable", "the limits of ", blind, "pod", why))
	}
	t := withEmpty(out,
		"no pod metrics in "+l.scopeWords())
	return withUnread(t, unread, 1), nil
}

// withoutShares is the warning of a page that shows the use of n objects and no
// percentage of it: what it is a percentage of could not be read. A blank column
// alone says that there is nothing to measure against.
func withoutShares(code, of string, n int, noun string, why *view.Error) view.Error {
	return view.Error{Code: code, Hint: why.Hint,
		Message: of + format.CountOf(n, noun) + " could not be read, so no percentage is shown for " +
			format.Plural(n, "it", "them") + ": " + oneLine(why.Message)}
}

// containerLimit is what one container may use, 0 where it has no limit.
type containerLimit struct {
	cpu, mem float64
}

// limitsOf is the limit of each container of a pod by its name, the init
// containers among them: one that keeps running beside the others, a native
// sidecar, is written there and measured with them.
func limitsOf(p podSpecItem) map[string]containerLimit {
	limits := map[string]containerLimit{}
	for _, c := range slices.Concat(p.Spec.InitContainers, p.Spec.Containers) {
		var l containerLimit
		if v, ok := format.ParseQuantity(c.Resources.Limits["cpu"]); ok {
			l.cpu = v
		}
		if v, ok := parseBytes(c.Resources.Limits["memory"]); ok {
			l.mem = float64(v)
		}
		limits[c.Name] = l
	}
	return limits
}

// closer is the share of a limit that is nearer to it: the one a pod has so far,
// or used of limit. A container without a limit has no share.
func closer(text string, fraction, used, limit float64) (string, float64) {
	if limit <= 0 || text != "" && used/limit <= fraction {
		return text, fraction
	}
	return percentOf(used, limit), used / limit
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
	if nodeErr != nil && len(t.Rows) > 0 {
		t.Warnings = append(t.Warnings,
			withoutShares("kube.allocatable.unreadable", "what can be allocated on ", len(t.Rows), "node", nodeErr))
	}
	return withEmpty(t, "no node metrics"), nil
}
