package main

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.pvc.show: one claim, who uses it, whether it is full, and why it is not bound.
//
// Its row says what was provisioned and kube.pvc.usage how full that is, from every node of the
// cluster. The page asks the one node that runs a pod with the claim mounted, and what is lost
// when the claim is deleted, which only the volume says.
//
// It asks nobody, and holds to what kube.pod.show discloses. What a driver was given to make the
// volume is on the volume, and is not decoded: that is whatever the driver asks for.

func pvcShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.pvc.show",
		Title:    "Volume claim",
		Summary:  "One PersistentVolumeClaim in detail: the pods that mount it, how full it is, and why it is not bound",
		Keywords: []string{"describe", "storage", "disk", "pending", "reclaim", "resize"},
		Examples: []plugin.Example{
			{Title: "why a claim is pending", Inputs: map[string]any{"name": "data-db-0", "namespace": "production"}},
		},
		Description: "The status of the claim, its capacity and what was requested where the two differ, its access modes, its " +
			"class, and its volume with what becomes of the data when the claim is deleted. `used` is the figure of " +
			"kube.pvc.usage from the one node that runs a pod with the claim mounted: a claim that no running pod mounts has " +
			"none, and neither has a raw block device. `resize` is what a change of size waits for. Then the pods that mount " +
			"it, at most " + strconv.Itoa(podsShown) + ", and the last " + strconv.Itoa(eventsShown) + " events of this very " +
			"claim, shown as kube.pod.show shows them, which hold the reason of one that is Pending. The annotations are left " +
			"out.\n\nWithout `namespace` it is the context's own. Five calls at most: the claim, then at once its volume, its " +
			"events and the pods of the namespace, which no selector narrows to those that mount it, and then the kubelet of " +
			"that node. The volume is the cluster's and the kubelet is behind the nodes/proxy permission: without either the " +
			"page is shown and says so.",
		Agent: "One claim: status, capacity, requested, access modes, class, volume, what deleting the claim does to the data, " +
			"used space, a resize that waits, the pods that mount it, last events (the reason of a Pending one). Used is " +
			"measured only while a running pod mounts it. Annotations are never shown. Without `namespace` it is the " +
			"context's own.",
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "namespace",
		Actions:    onPods("pods"),
		Run:        runPVCShow,
	},
		plugin.Field{Name: "name", Type: plugin.String, Required: true, Positional: true, Help: "the claim to show",
			Live: true, Suggest: suggestShownClaims},
		plugin.Field{Name: "namespace", Short: "n", Type: plugin.String, Config: "namespace",
			Help: "namespace the claim is in — the context's own when omitted",
			Live: true, Suggest: suggestNamespaces})
}

// onClaims is the key on a row that names a claim under column.
func onClaims(column string) []plugin.Action {
	return []plugin.Action{{Key: "enter", Label: "show", Target: "kube.pvc.show", Source: plugin.ActionRow, Bare: true,
		Seed: map[string]string{"name": column, "namespace": "namespace"}}}
}

// volumeItem is what the page takes of a PersistentVolume.
type volumeItem struct {
	Spec struct {
		ReclaimPolicy string `json:"persistentVolumeReclaimPolicy"`
		ClaimRef      struct {
			UID string `json:"uid"`
		} `json:"claimRef"`
	} `json:"spec"`
}

// claimPage is what the page is drawn from, and why a part of it could not be.
type claimPage struct {
	claim  pvcItem
	volume volumeItem
	pods   []podItem
	events []eventItem
	// node runs a pod that mounts the claim, and used is what its kubelet says of it.
	node string
	used *claimUsage

	volumeErr, podsErr, usedErr, eventsErr *view.Error
}

func runPVCShow(ctx context.Context, req plugin.Request) (view.View, error) {
	name, verr := objectName(req, "name", "claim")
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
	p := &claimPage{}
	if verr := getJSON(ctx, s, "persistentvolumeclaims", &p.claim, name); verr != nil {
		if verr.Code == "kube.notfound" {
			return nil, view.Errorf("kube.pvc.notfound", "no volume claim called %q in %s", name, s.scopeWords()).
				WithHint(s.lists("kube.pvc.list", " lists the ones there are")).WithInput("name")
		}
		return nil, verr
	}
	// What mounts it is in its namespace, which a call that names none has only now learnt.
	s.Namespace = p.claim.Metadata.Namespace
	p.read(ctx, s)
	if refusal := rejected(p.volumeErr, p.podsErr, p.usedErr, p.eventsErr); refusal != nil {
		return nil, refusal
	}
	return p.page(req.Surface()), nil
}

// read makes the reads beside the claim's own, all at once but for the kubelet's, which waits for
// the pods to say which node it is.
func (p *claimPage) read(ctx context.Context, s selection) {
	var wg sync.WaitGroup
	if volume := p.claim.Spec.VolumeName; volume != "" {
		wg.Go(func() {
			// Whoever made the claim wrote it, and kubectl would read a leading dash.
			if p.volumeErr = checkObjectName("", "volume", volume); p.volumeErr == nil {
				p.volumeErr = getJSON(ctx, s, "persistentvolumes", &p.volume, volume)
			}
		})
	}
	wg.Go(func() {
		var all list[shownPod]
		p.podsErr = getJSON(ctx, s, "pods", &all)
		for _, pod := range all.Items {
			if !pod.mounts(p.claim.Metadata.Name) {
				continue
			}
			p.pods = append(p.pods, pod.podItem)
			if p.node == "" && pod.Status.Phase == "Running" {
				p.node = pod.Spec.NodeName
			}
		}
		if p.node == "" || p.claim.isBlock() {
			return
		}
		stats, verr := fetchSummary(ctx, s, p.node)
		p.usedErr = verr
		measured, _ := worstByClaim([]nodeSummary{{node: p.node, stats: stats, err: verr}})
		for _, u := range measured {
			if u.ns == p.claim.Metadata.Namespace && u.name == p.claim.Metadata.Name {
				p.used = &u
			}
		}
	})
	wg.Go(func() {
		var found list[eventItem]
		p.eventsErr = getJSON(ctx, s, "events", &found, "--field-selector=involvedObject.uid="+p.claim.Metadata.UID)
		p.events = found.Items
	})
	wg.Wait()
}

// mounts is whether a volume of the pod is of claim. A pod that has the cluster make one for as
// long as it runs names no claim, which is called by the pod and the volume.
func (p shownPod) mounts(claim string) bool {
	return slices.ContainsFunc(p.detail.Spec.Volumes, func(v podVolume) bool {
		return v.kind == "PersistentVolumeClaim" && v.object == claim || v.kind == "ephemeral" && p.Metadata.Name+"-"+v.name == claim
	})
}

func (c pvcItem) isBlock() bool { return c.Spec.VolumeMode == "Block" }

func (p *claimPage) page(sf plugin.Surface) view.View {
	page := partsOf(view.Section{ID: "claim", Title: "Volume claim", View: p.card()})
	if p.volumeErr != nil && p.volumeErr.Code != "kube.notfound" {
		page.Warnings = append(page.Warnings, unreadPart("the volume", p.volumeErr))
	}
	// Those that are over use it no more, and are last.
	slices.SortStableFunc(p.pods, func(a, b podItem) int {
		return cmp.Or(strings.Compare(yesNo(finished(a.Status.Phase)), yesNo(finished(b.Status.Phase))), strings.Compare(a.Metadata.Name, b.Metadata.Name))
	})
	pods := podTable(p.pods[:min(len(p.pods), podsShown)], false)
	pods.Total = len(p.pods)
	page.addRead("pods", "Pods that mount it", pods, "the pods", p.podsErr)
	page.addRead("events", "Last events", eventsOfOne(sf, p.events, plugin.AskOperator("kube pvc show")), "the events", p.eventsErr)
	return page.Sections
}

func (p *claimPage) card() view.KeyValue {
	c := p.claim
	status := claimCell(c.Status.Phase)
	pairs := []view.Pair{{Key: view.StatusKey, Value: status.Text, Status: cmp.Or(view.Grade(status.Value), view.GradeOf(status.Text))}}
	add := func(key, value string, grade view.Grade) {
		if value != "" {
			pairs = append(pairs, view.Pair{Key: key, Value: value, Status: grade})
		}
	}
	if c.Metadata.DeletionTimestamp != nil {
		add("deletion", "asked for "+age(*c.Metadata.DeletionTimestamp)+" ago: it goes once no pod mounts it", view.GradeWarn)
	}
	add("name", c.Metadata.Name, view.GradePlain)
	add("namespace", c.Metadata.Namespace, view.GradePlain)
	pairs = append(pairs, p.usedRow())
	capacity, requested := quantityBytes(c.Status.Capacity.Storage), quantityBytes(c.Spec.Resources.Requests.Storage)
	add("capacity", capacity, view.GradePlain)
	if requested != capacity {
		add("requested", requested, view.GradePlain)
	}
	add("resize", c.resize(), view.GradeWarn)
	add("access modes", oneLine(strings.Join(c.Spec.AccessModes, ", ")), view.GradePlain)
	add("class", cmp.Or(oneLine(c.Spec.StorageClassName), "none"), view.GradePlain)
	volume := plugin.ListedName(c.Spec.VolumeName)
	switch by := p.volume.Spec.ClaimRef.UID; {
	case c.Spec.VolumeName == "":
	case p.volumeErr != nil && p.volumeErr.Code == "kube.notfound":
		add("volume", volume+", which is not there", view.GradeFail)
	case by != "" && by != c.Metadata.UID:
		add("volume", volume+", which is another claim's", view.GradeWarn)
	default:
		add("volume", volume, view.GradePlain)
		add("reclaim policy", p.volume.reclaim(), view.GradePlain)
	}
	add("age", age(c.Metadata.CreationTimestamp), view.GradePlain)
	return view.KeyValue{Pairs: pairs}
}

// usedRow is how full the volume is, or why nothing says so: the figure is a kubelet's, which
// measures the filesystems its running pods have mounted and no other.
func (p *claimPage) usedRow() view.Pair {
	const key = "used"
	switch {
	case p.claim.isBlock():
		return plainRow(key, "not measured: a raw block device has no filesystem")
	case p.podsErr != nil:
		return plainRow(key, "not known: which pods mount it could not be read")
	case p.node == "":
		return plainRow(key, "not measured: no running pod mounts it")
	case p.usedErr != nil:
		return unreadRow(key, rowFacts{}, p.usedErr)
	case p.used == nil:
		return plainRow(key, "not measured yet by the kubelet of "+p.node)
	}
	return view.Pair{Key: key, Value: format.Bytes(p.used.used) + " of " + format.Bytes(p.used.capacity) + ", " +
		percentOf(float64(p.used.used), float64(p.used.capacity)), Status: view.UsageGrade(p.used.ratio * 100)}
}

// resize is what the claim says of a change of its size, each condition of which is there only
// while something waits or has failed.
func (c pvcItem) resize() string {
	var said []string
	for _, condition := range c.Status.Conditions {
		if condition.Status != "True" || !strings.Contains(condition.Type, "Resiz") {
			continue
		}
		words := oneLine(condition.Type)
		if why := conditionWords(condition); why != "" {
			words += ": " + why
		}
		said = append(said, words)
	}
	return strings.Join(said, "; ")
}

// reclaim is what becomes of the volume and what is stored on it when its claim is deleted.
func (v volumeItem) reclaim() string {
	switch policy := v.Spec.ReclaimPolicy; policy {
	case "Delete":
		return "Delete: deleting the claim deletes the volume and its data"
	case "Retain":
		return "Retain: deleting the claim leaves the volume and its data"
	case "Recycle":
		return "Recycle: deleting the claim erases the data and leaves the volume"
	default:
		return oneLine(policy)
	}
}

// suggestShownClaims completes a claim with those of the namespace the call would read, each with
// its status, and as silent as suggestShownPods on any failure.
func suggestShownClaims(ctx context.Context, req plugin.Request) []string {
	s, ok := completing(req)
	if !ok {
		return nil
	}
	claims, verr := fetchPVCs(ctx, s)
	if verr != nil {
		return nil
	}
	names := make([]string, len(claims))
	for i, c := range claims {
		names[i] = c.Metadata.Name + "\t" + c.Status.Phase
	}
	return names
}
