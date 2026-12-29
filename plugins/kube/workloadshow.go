package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.workload.show: one workload, why it is not well and what belongs to it.
//
// It is what somebody types one after the other behind a row of kube.workload.list that is
// amber: describe, get rs, get pods with the selector copied by hand, get events, and an
// autoscaler and a disruption budget when they think of them.
//
// It asks nobody, so it holds to the line kube.pod.show draws, and in the same way: what is
// left out is not decoded (workloadDetail). The template of the pods has the environment, the
// command and the arguments of every container, and `kubectl apply` keeps all of it a second
// time in an annotation.

func workloadShowCapability() plugin.Capability {
	pod := map[string]string{"pod": "pod", "namespace": "namespace"}
	self := map[string]string{"name": "name", "kind": "kind", "namespace": "namespace"}
	return cap(plugin.Capability{
		ID:       "kube.workload.show",
		Title:    "Workload",
		Summary:  "One workload in detail: why it is not well, its containers, pods, warning events, autoscaler and disruption budget",
		Keywords: []string{"describe", "rollout", "replicaset", "hpa", "pdb", "deployment", "cronjob"},
		Examples: []plugin.Example{
			{Title: "what is wrong with a deployment", Inputs: map[string]any{"name": "web", "namespace": "production"}},
			{Title: "how the last runs of a cronjob ended", Inputs: map[string]any{"name": "backup", "kind": "cronjob", "namespace": "production"}},
		},
		Description: "What `kubectl describe` and the reads that follow it say of one workload. The status is that of " +
			"kube.workload.list, and `why` is the reason most of its pods give and the one its controller does. Then how many pods " +
			"are ready, updated and available, how they are replaced, the autoscaler that targets it with what keeps it from " +
			"scaling, and the disruption budget over its pods with whether it allows a disruption now. Each container of its " +
			"template has its image and what it requests and is limited to. The replica sets are there while more than one has " +
			"pods, a CronJob has its last " + strconv.Itoa(runsShown) + " runs in place of pods, and at most " +
			strconv.Itoa(podsShown) + " pods are shown, those that are not serving first. The events are the last " +
			strconv.Itoa(eventsShown) + " warnings of the workload, its replica sets, its pods and its runs.\n\nThe environment of a " +
			"container, its command and arguments, and the annotations, the last applied configuration among them, are left out: " +
			"they hold passwords often enough, and this read asks for no grant. An event is shown as kube.pod.show shows it.\n\n" +
			"Without `namespace` it is the context's own. Six calls for a Deployment, five for a StatefulSet and three for the " +
			"others: the workload, then at once its replica sets and its pods by its own selector, and the warning events, " +
			"autoscalers and disruption budgets of its namespace, which no selector narrows to one workload; for a CronJob, the " +
			"Jobs of its namespace. A part that may not be read says so in its place.",
		Agent: "One workload: status and why, pods ready, updated and available, containers (image, requests, limits), its pods, " +
			"last warning events, and the autoscaler and disruption budget over it. A CronJob has its last runs in place of " +
			"pods. `kind` is deployment when omitted. Environment, commands and annotations are never shown. Without " +
			"`namespace` it is the context's own.",
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "namespace",
		Actions: []plugin.Action{
			{Key: "enter", Label: "show", Target: "kube.pod.show", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: "pods"},
			{Key: "L", Label: "log", Target: "kube.log.get", Source: plugin.ActionRow, Bare: true, Seed: pod, Section: "pods"},
			{Key: "enter", Label: "show", Target: "kube.workload.show", Source: plugin.ActionRow, Bare: true, Seed: self, Section: "jobs"},
			{Key: "R", Label: "restart", Target: "kube.rollout.restart", Source: plugin.ActionSelf, Seed: self, Confirm: true},
		},
		Run: runWorkloadShow,
	},
		plugin.Field{Name: "name", Type: plugin.String, Required: true, Positional: true, Help: "the workload to show",
			Live: true, Suggest: suggestShownWorkloads},
		plugin.Field{Name: "namespace", Short: "n", Type: plugin.String, Config: "namespace",
			Help: "namespace the workload is in — the context's own when omitted",
			Live: true, Suggest: suggestNamespaces},
		plugin.Field{Name: "kind", Type: plugin.String, Default: workloadKinds[0].option, Options: workloadOptions(),
			Help: "what the workload is"})
}

const (
	// podsShown is how many pods the page has. The ones that explain it come first, and the
	// rest of a hundred replicas are the same row a hundred times.
	podsShown = 20
	// runsShown is how many runs of a CronJob the page has. A cluster keeps three that ended
	// well and one that did not, unless the CronJob says otherwise.
	runsShown = 10
)

// labelSelector is a selector as an object holds one.
type labelSelector struct {
	MatchLabels      map[string]string `json:"matchLabels"`
	MatchExpressions []struct {
		Key      string   `json:"key"`
		Operator string   `json:"operator"`
		Values   []string `json:"values"`
	} `json:"matchExpressions"`
}

// String is the selector as `kubectl get` takes one. It is given in one argument with its flag,
// and the API server let no comma, space or bracket into a key or a value of it.
func (s labelSelector) String() string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(s.MatchLabels)) {
		out = append(out, key+"="+s.MatchLabels[key])
	}
	for _, e := range s.MatchExpressions {
		values := " (" + strings.Join(e.Values, ",") + ")"
		switch e.Operator {
		case "In":
			out = append(out, e.Key+" in"+values)
		case "NotIn":
			out = append(out, e.Key+" notin"+values)
		case "Exists":
			out = append(out, e.Key)
		case "DoesNotExist":
			out = append(out, "!"+e.Key)
		}
	}
	return strings.Join(out, ",")
}

// matches is whether labels are among what s selects. One that asks for nothing selects
// everything, and an operator that is not known here selects nothing.
func (s labelSelector) matches(labels map[string]string) bool {
	for key, value := range s.MatchLabels {
		if has, ok := labels[key]; !ok || has != value {
			return false
		}
	}
	for _, e := range s.MatchExpressions {
		value, has := labels[e.Key]
		in := has && slices.Contains(e.Values, value)
		if ok := map[string]bool{"In": in, "NotIn": !in, "Exists": has, "DoesNotExist": !has}[e.Operator]; !ok {
			return false
		}
	}
	return true
}

// owned is an object with what it is and what made it. A selector finds the pods of a second
// workload whose labels are more of the same, and only the owner tells them apart.
type owned[T any] struct {
	item                 T
	uid, owner, revision string
}

func (o *owned[T]) UnmarshalJSON(raw []byte) error {
	var of struct {
		Metadata objectIdentity `json:"metadata"`
	}
	err := errors.Join(json.Unmarshal(raw, &o.item), json.Unmarshal(raw, &of))
	o.uid, o.revision = of.Metadata.UID, of.Metadata.Annotations.Revision
	for _, by := range of.Metadata.OwnerReferences {
		if by.Controller {
			o.owner = by.UID
		}
	}
	return err
}

// objectIdentity is the identity of an object, and the one annotation that this page reads.
type objectIdentity struct {
	UID         string `json:"uid"`
	Annotations struct {
		Revision string `json:"deployment.kubernetes.io/revision"`
	} `json:"annotations"`
	OwnerReferences []struct {
		UID        string `json:"uid"`
		Kind       string `json:"kind"`
		Name       string `json:"name"`
		Controller bool   `json:"controller"`
	} `json:"ownerReferences"`
}

// podTemplate is what a workload makes its pods of, with nothing in it that they are given to run.
type podTemplate struct {
	Metadata struct {
		Labels map[string]string `json:"labels"`
	} `json:"metadata"`
	Spec struct {
		InitContainers []podContainer `json:"initContainers"`
		Containers     []podContainer `json:"containers"`
	} `json:"spec"`
}

// workloadDetail is what the page takes of a workload beside what its row does. What is not
// here is not on the page because it is not here: the environment, the command and the probes
// of a container, and every annotation but the revision.
type workloadDetail struct {
	Metadata objectIdentity `json:"metadata"`
	Spec     struct {
		Selector    labelSelector `json:"selector"`
		Template    podTemplate   `json:"template"`
		JobTemplate struct {
			Spec struct {
				Template podTemplate `json:"template"`
			} `json:"spec"`
		} `json:"jobTemplate"`
		BackoffLimit      *int   `json:"backoffLimit"`
		ConcurrencyPolicy string `json:"concurrencyPolicy"`
	} `json:"spec"`
	Status struct {
		UpdatedReplicas        int            `json:"updatedReplicas"`
		UpdatedNumberScheduled int            `json:"updatedNumberScheduled"`
		AvailableReplicas      int            `json:"availableReplicas"`
		NumberAvailable        int            `json:"numberAvailable"`
		LastSuccessfulTime     time.Time      `json:"lastSuccessfulTime"`
		Conditions             []podCondition `json:"conditions"`
	} `json:"status"`
}

type replicaSetItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Replicas int         `json:"replicas"`
		Template podTemplate `json:"template"`
	} `json:"spec"`
	Status struct {
		Replicas      int `json:"replicas"`
		ReadyReplicas int `json:"readyReplicas"`
	} `json:"status"`
}

type autoscalerItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Target struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"scaleTargetRef"`
		MinReplicas *int `json:"minReplicas"`
		MaxReplicas int  `json:"maxReplicas"`
	} `json:"spec"`
	Status struct {
		CurrentReplicas int            `json:"currentReplicas"`
		DesiredReplicas int            `json:"desiredReplicas"`
		Conditions      []podCondition `json:"conditions"`
	} `json:"status"`
}

type budgetItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		// Nil selects nothing, where one that asks for nothing selects every pod.
		Selector *labelSelector `json:"selector"`
	} `json:"spec"`
	Status struct {
		DisruptionsAllowed int            `json:"disruptionsAllowed"`
		CurrentHealthy     int            `json:"currentHealthy"`
		DesiredHealthy     int            `json:"desiredHealthy"`
		Conditions         []podCondition `json:"conditions"`
	} `json:"status"`
}

// workloadPage is one workload and what was read beside it.
type workloadPage struct {
	row    workload
	detail workloadDetail
	// call is the workload as kube.rollout.restart reads it, for the words of how its pods
	// are replaced. A Job and a CronJob replace none.
	call        restartCall
	job         jobItem
	now         time.Time
	sets        []owned[replicaSetItem]
	pods        []podItem
	jobs        []owned[jobItem]
	events      []eventItem
	autoscalers []autoscalerItem
	budgets     []budgetItem

	setsErr, podsErr, jobsErr, eventsErr, autoscalersErr, budgetsErr *view.Error
}

func runWorkloadShow(ctx context.Context, req plugin.Request) (view.View, error) {
	at := slices.IndexFunc(workloadKinds, func(k workloadKind) bool { return k.option == req.String("kind") })
	if at < 0 {
		return nil, view.Errorf("kube.workload.kind", "%q is no kind of workload", req.String("kind")).
			WithHint("one of " + format.Or(workloadOptions())).WithInput("kind")
	}
	kind := workloadKinds[at]
	name, verr := objectName(req, "name", kind.option)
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
	var raw json.RawMessage
	if verr := getJSON(ctx, s, kind.resource, &raw, name); verr != nil {
		if verr.Code == "kube.notfound" {
			return nil, noSuchWorkload(s, kind, name)
		}
		return nil, verr
	}
	p := &workloadPage{now: time.Now()}
	row, err := kind.one(raw)
	if err := errors.Join(err, json.Unmarshal(raw, &p.detail), json.Unmarshal(raw, &p.call.found), json.Unmarshal(raw, &p.job)); err != nil {
		return nil, view.Errorf("kube.unreadable", "kubectl's answer for the %s could not be read: %v", kind.option, err)
	}
	p.row, p.row.kind = row, kind
	p.call.kind, p.call.name = kind.option, name
	// What is its own is in its namespace, which a call that names none has only now learnt.
	s.Namespace = p.row.meta.Namespace
	p.read(ctx, s)
	if refusal := rejected(p.setsErr, p.podsErr, p.jobsErr, p.eventsErr, p.autoscalersErr, p.budgetsErr); refusal != nil {
		return nil, refusal
	}
	return p.page(req.Surface()), nil
}

func noSuchWorkload(s selection, kind workloadKind, name string) *view.Error {
	args := s.reach
	hint := " lists the ones there are, each with the kind that " + s.sf.InputName("kind") + " takes"
	if s.Namespace != "" {
		args = append([]plugin.Arg{{Name: "namespace", Value: []string{s.Namespace}}}, args...)
	} else {
		hint += ", and " + s.sf.InputName("namespace") + " says which namespace is meant"
	}
	return view.Errorf("kube.workload.notfound", "no %s called %q in %s", kind.option, name, s.scopeWords()).
		WithHint("`" + s.sf.Call("kube.workload.list", args...) + "`" + hint).WithInput("name")
}

// read makes the reads beside the workload's own, all at once: each that a selector narrows by
// the workload's, and by its namespace those that have none to narrow them. An event names one
// object and a selector takes one name, so the events of a workload with twenty pods would be
// twenty-two calls, where the warnings of its namespace are one.
func (p *workloadPage) read(ctx context.Context, s selection) {
	var wg sync.WaitGroup
	also := func(read func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			read()
		}()
	}
	var warnings list[eventItem]
	also(func() { p.eventsErr = getJSON(ctx, s, "events", &warnings, "--field-selector=type=Warning") })

	var sets list[owned[replicaSetItem]]
	var pods list[owned[podItem]]
	var jobs list[owned[jobItem]]
	selector := "--selector=" + p.detail.Spec.Selector.String()
	switch p.row.kind.option {
	case "cronjob":
		// A Job has no label that says which CronJob made it.
		also(func() { p.jobsErr = getJSON(ctx, s, "jobs.batch", &jobs) })
	case "deployment":
		also(func() { p.setsErr = getJSON(ctx, s, "replicasets.apps", &sets, selector) })
		fallthrough
	default:
		also(func() { p.podsErr = getJSON(ctx, s, "pods", &pods, selector) })
	}
	if p.scales() {
		var scalers list[autoscalerItem]
		var budgets list[budgetItem]
		also(func() {
			p.autoscalersErr = getJSON(ctx, s, "horizontalpodautoscalers.autoscaling", &scalers)
			p.autoscalers = slices.DeleteFunc(scalers.Items, func(a autoscalerItem) bool {
				return a.Spec.Target.Kind != p.row.kind.name || a.Spec.Target.Name != p.row.meta.Name
			})
		})
		also(func() {
			p.budgetsErr = getJSON(ctx, s, "poddisruptionbudgets.policy", &budgets)
			p.budgets = slices.DeleteFunc(budgets.Items, func(b budgetItem) bool {
				return b.Spec.Selector == nil || !b.Spec.Selector.matches(p.detail.Spec.Template.Metadata.Labels)
			})
		})
	}
	wg.Wait()
	p.keepOwn(sets.Items, pods.Items, jobs.Items, warnings.Items)
}

// scales is whether something else may change how many pods the workload has: an autoscaler sets
// no number on a DaemonSet or a Job, and a drain that a budget holds up leaves the first where
// it is.
func (p *workloadPage) scales() bool {
	return p.row.kind.option == "deployment" || p.row.kind.option == "statefulset"
}

// keepOwn keeps of what was read what the workload owns, and the events of those and of itself.
// Where the replica sets could not be read, nothing says whose a pod of a Deployment is but the
// selector it was found by, which is taken for it.
func (p *workloadPage) keepOwn(sets []owned[replicaSetItem], pods []owned[podItem], jobs []owned[jobItem], warnings []eventItem) {
	self := p.detail.Metadata.UID
	mine := map[string]bool{self: true}
	for _, set := range sets {
		if set.owner == self {
			mine[set.uid] = true
			p.sets = append(p.sets, set)
		}
	}
	for _, pod := range pods {
		if p.setsErr != nil || mine[pod.owner] {
			mine[pod.uid] = true
			p.pods = append(p.pods, pod.item)
		}
	}
	for _, job := range jobs {
		if job.owner == self {
			mine[job.uid] = true
			p.jobs = append(p.jobs, job)
		}
	}
	for _, e := range warnings {
		if mine[e.InvolvedObject.UID] {
			p.events = append(p.events, e)
		}
	}
	slices.SortStableFunc(p.sets, func(a, b owned[replicaSetItem]) int {
		return b.item.Metadata.CreationTimestamp.Compare(a.item.Metadata.CreationTimestamp)
	})
	slices.SortStableFunc(p.jobs, func(a, b owned[jobItem]) int {
		return b.item.Metadata.CreationTimestamp.Compare(a.item.Metadata.CreationTimestamp)
	})
	slices.SortStableFunc(p.pods, func(a, b podItem) int {
		return cmp.Or(cmp.Compare(p.rank(a), p.rank(b)), strings.Compare(a.Metadata.Name, b.Metadata.Name))
	})
}

// rank is where a pod is among the others: the ones that explain the workload, the ones that
// serve, and the ones that are over.
func (p *workloadPage) rank(pod podItem) int {
	switch {
	case p.explains(pod):
		return 0
	case !finished(pod.Status.Phase):
		return 1
	}
	return 2
}

// explains is whether a pod is part of what is wrong. One that is on its way out in time is not,
// and one that failed is a Job's alone: a controller that keeps a number of pods made another in
// its place, and an eviction of last week stays listed beside it.
func (p *workloadPage) explains(pod podItem) bool {
	switch {
	case healthOf(pod).healthy, pod.Metadata.DeletionTimestamp != nil && !stuckDeleting(pod):
		return false
	case finished(pod.Status.Phase):
		return p.row.kind.option == "job"
	}
	return true
}

func (p *workloadPage) page(sf plugin.Surface) view.View {
	page := partsOf(view.Section{ID: "workload", Title: "Workload", View: p.card()})
	// The rows a key opens come first, which is where the cursor of a list stands: the way down
	// from a workload that is not well is its pod, and the log of that.
	pods := podTable(p.pods[:min(len(p.pods), podsShown)], false)
	pods.Total = len(p.pods)
	page.addRead("pods", "Pods", pods, "the pods and their events", p.podsErr)
	page.addRead("jobs", "Last runs", p.runTable(), "the jobs and their events", p.jobsErr)
	page.addRead("replicasets", "Replica sets", p.setTable(), "the replica sets and their events", p.setsErr)
	page.add("containers", "Containers", p.containerTable())
	page.addRead("events", "Last warning events", newestEvents(sf, p.events, false, plugin.AskOperator("kube workload show")), "the events", p.eventsErr)
	return page.Sections
}

// partsPage is a page of parts, each of which is on it when it has something to say.
type partsPage struct{ view.Sections }

func partsOf(first view.Section) *partsPage {
	return &partsPage{view.Sections{Items: []view.Section{first}}}
}

func (p *partsPage) add(id, title string, t view.Table) {
	if len(t.Rows) > 0 || len(t.Warnings) > 0 {
		p.Items = append(p.Items, view.Section{ID: id, Title: title, View: t})
	}
}

// addRead is add for a part with a read of its own, which says so in its place where that read
// was refused: a part that is only missing reads as one there is nothing of.
func (p *partsPage) addRead(id, title string, t view.Table, what string, unread *view.Error) {
	if unread != nil {
		t.Warnings = append(t.Warnings, view.Error{Code: "kube.part.unreadable",
			Message: what + " could not be read: " + oneLine(unread.Message), Hint: "the rest of the page is whole"})
	}
	p.add(id, title, t)
}

// card is the workload as its row has it, the verdict first, and what the row has no room for.
func (p *workloadPage) card() view.KeyValue {
	w, st := p.row, p.detail.Status
	pairs := []view.Pair{{Key: view.StatusKey, Value: w.state.word, Status: w.state.grade}}
	add := func(key, value string) {
		if value != "" {
			pairs = append(pairs, plainRow(key, value))
		}
	}
	add("why", p.why())
	add("since", age(p.since()))
	add("name", w.meta.Name)
	add("kind", w.kind.option)
	add("namespace", w.meta.Namespace)
	add("ready", w.ready)
	switch w.kind.option {
	case "cronjob":
		add("schedule", w.detail)
		if last := st.LastSuccessfulTime; !last.IsZero() {
			add("last success", format.RelativeAt(last, p.now))
		}
		add("concurrency", oneLine(p.detail.Spec.ConcurrencyPolicy))
	case "job":
		add("run", w.detail)
		if limit := p.detail.Spec.BackoffLimit; limit != nil {
			add("backoff limit", strconv.Itoa(*limit))
		}
	default:
		_, want := p.call.pods()
		if want > 0 {
			// Each of the three kinds has a number under one of its two names.
			add("updated", fmt.Sprintf("%d of %d", st.UpdatedReplicas+st.UpdatedNumberScheduled, want))
			add("available", fmt.Sprintf("%d of %d", st.AvailableReplicas+st.NumberAvailable, want))
		}
		add("strategy", p.call.how(want))
	}
	add("revision", oneLine(p.detail.Metadata.Annotations.Revision))
	for _, by := range p.detail.Metadata.OwnerReferences {
		if by.Controller {
			add("controller", plugin.ListedName(by.Kind+"/"+by.Name))
		}
	}
	switch {
	case p.autoscalersErr != nil:
		pairs = append(pairs, unreadRow("autoscaler", rowFacts{}, p.autoscalersErr))
	case len(p.autoscalers) > 0:
		pairs = append(pairs, autoscalerRow(p.autoscalers))
	}
	switch {
	case p.budgetsErr != nil:
		pairs = append(pairs, unreadRow("disruption budget", rowFacts{}, p.budgetsErr))
	case len(p.budgets) > 0:
		pairs = append(pairs, budgetRow(p.budgets))
	}
	add("age", age(w.meta.CreationTimestamp))
	return view.KeyValue{Pairs: pairs}
}

// why is the reason in a sentence, or nothing for a workload that is as it is meant to be: what
// the pods it waits for say, and then what its controller does, which says that it gave up and
// not what on.
func (p *workloadPage) why() string {
	var said []string
	say := func(what string) {
		if what != "" && !slices.Contains(said, what) {
			said = append(said, what)
		}
	}
	if p.call.found.Spec.Paused {
		say("paused: no pod is replaced until it is resumed")
	}
	say(p.heldBack())
	for _, c := range p.detail.Status.Conditions {
		if gaveUp(c) {
			say(conditionWords(c))
		}
	}
	if len(p.jobs) > 0 && p.row.state.fault() {
		last := p.jobs[0].item
		for _, c := range last.Status.Conditions {
			if gaveUp(podCondition{Type: c.Type, Status: c.Status}) {
				say(last.Metadata.Name + ": " + conditionWords(podCondition{Reason: c.Reason, Message: c.Message}))
			}
		}
	}
	if len(said) == 0 && p.row.state.fault() && p.keepsPods() && p.podsErr == nil && len(p.pods) == 0 {
		say("it has no pod")
	}
	return strings.Join(said, "; ")
}

// keepsPods is whether the workload is one that keeps a number of pods, and replaces them by a
// rollout.
func (p *workloadPage) keepsPods() bool { return slices.Contains(restartKinds, p.row.kind.option) }

// gaveUp is whether a condition is a controller's word that it stopped trying, or cannot: that
// of a rollout, of the pods it may not make, and of a Job.
func gaveUp(c podCondition) bool {
	switch c.Type {
	case "Progressing":
		return c.Status == "False"
	case "ReplicaFailure", "Failed", "FailureTarget":
		return c.Status == "True"
	}
	return false
}

// conditionWords is a condition's reason and what is said of it. A webhook that did not answer is
// quoted with the address it was asked at, whose query is no business of a page that asks for no
// grant.
func conditionWords(c podCondition) string {
	reason, message := oneLine(c.Reason), strings.TrimSuffix(withoutQuery(oneLine(c.Message)), ".")
	if reason == "" || message == "" {
		return reason + message
	}
	return reason + ": " + message
}

// heldBack is what most of the pods that are part of what is wrong say of it, in the words
// kube.pod.show has for one, or nothing where all is well.
func (p *workloadPage) heldBack() string {
	if g := p.row.state.grade; g == view.GradeOK || g == view.GradeInfo {
		return ""
	}
	of := map[string][]podItem{}
	most := ""
	for _, pod := range p.pods {
		if p.explains(pod) {
			reason := notReadyReason(pod)
			of[reason] = append(of[reason], pod)
			if len(of[reason]) > len(of[most]) {
				most = reason
			}
		}
	}
	if most == "" {
		return ""
	}
	said := format.CountOf(len(of[most]), "pod") + " " + oneLine(most)
	if why := whyOf(of[most][0], p.now); why != "" {
		said += ": " + why
	}
	return said
}

// since is since when the workload is as its status says, or zero where nothing tells: only a
// Deployment dates it, and for a set it is when the first of the pods that explain it stopped
// serving. A Job says how long it ran, and a CronJob when.
func (p *workloadPage) since() time.Time {
	if !p.keepsPods() {
		return time.Time{}
	}
	ready, want := p.call.pods()
	dated := func(kind, status string) time.Time {
		for _, c := range p.detail.Status.Conditions {
			if c.Type == kind && c.Status == status {
				return c.LastTransitionTime
			}
		}
		return time.Time{}
	}
	var at time.Time
	switch {
	case p.row.state == rolloutStuck:
		at = cmp.Or(dated("ReplicaFailure", "True"), dated("Progressing", "False"))
	case p.row.state == runsAsMeant:
		return dated("Available", "True")
	case ready < want:
		at = dated("Available", "False")
	}
	if !at.IsZero() {
		return at
	}
	for _, pod := range p.pods {
		if down := downSince(pod); p.explains(pod) && !down.IsZero() && (at.IsZero() || down.Before(at)) {
			at = down
		}
	}
	return at
}

func (p *workloadPage) containerTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "container", Role: view.RoleTitle},
		{Name: "kind", Priority: 3},
		{Name: "image"},
		{Name: "requests", Priority: 2},
		{Name: "limits", Priority: 1},
	}}
	template := p.detail.Spec.Template
	if p.row.kind.option == "cronjob" {
		template = p.detail.Spec.JobTemplate.Spec.Template
	}
	add := func(kind string, c podContainer) {
		t.Add(view.Plain(c.Name), view.Plain(kind), view.Plain(oneLine(c.Image)), view.Plain(resourceWords(c.Resources.Requests)),
			view.Plain(resourceWords(c.Resources.Limits)))
	}
	for _, c := range template.Spec.InitContainers {
		add(c.initKind(), c)
	}
	for _, c := range template.Spec.Containers {
		add("", c)
	}
	t.Total = len(t.Rows)
	return t
}

// setTable is the replica sets that have pods or are to have some, the last made first, while
// there is more than one: what a rollout goes from and to, with the image of each. The ones at 0
// are the history of the Deployment, and a single one says what the card does.
func (p *workloadPage) setTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "replica set", Role: view.RoleTitle},
		{Name: "revision", Kind: view.KindNumber},
		{Name: "ready"},
		{Name: "images"},
		{Name: "age", Kind: view.KindDuration, Priority: 1},
	}}
	for _, set := range p.sets {
		rs := set.item
		if rs.Spec.Replicas == 0 && rs.Status.Replicas == 0 {
			continue
		}
		var images []string
		for _, c := range rs.Spec.Template.Spec.Containers {
			images = append(images, oneLine(c.Image))
		}
		t.Add(view.Plain(rs.Metadata.Name), view.Plain(oneLine(set.revision)), view.Plain(fmt.Sprintf("%d/%d", rs.Status.ReadyReplicas, rs.Spec.Replicas)),
			view.Plain(strings.Join(images, ", ")), ageCell(rs.Metadata.CreationTimestamp))
	}
	if len(t.Rows) == 1 {
		t.Rows, t.Values = nil, nil
	}
	t.Total = len(t.Rows)
	return t
}

// runTable is the last Jobs of a CronJob, the last made first, as kube.workload.list has them.
func (p *workloadPage) runTable() view.Table {
	runs := make([]workload, min(len(p.jobs), runsShown))
	for i := range runs {
		runs[i] = jobRow(p.jobs[i].item)
		runs[i].kind = workloadKinds[slices.IndexFunc(workloadKinds, func(k workloadKind) bool { return k.option == "job" })]
	}
	t := workloadRows(runs, false)
	t.Total = len(p.jobs)
	return t
}

// autoscalerRow is the autoscalers of the workload, which are one: between what they scale, where
// they stand, and what keeps them from scaling. An autoscaler that can read no figure leaves the
// workload at the size it is, whatever comes in, and nothing else on the page says so.
func autoscalerRow(all []autoscalerItem) view.Pair {
	out := plainRow("autoscaler", "")
	said := make([]string, len(all))
	for i, a := range all {
		least := 1
		if a.Spec.MinReplicas != nil {
			least = *a.Spec.MinReplicas
		}
		words := fmt.Sprintf("%s: %d to %s, %d now", a.Metadata.Name, least, format.CountOf(a.Spec.MaxReplicas, "pod"), a.Status.CurrentReplicas)
		if wanted := a.Status.DesiredReplicas; wanted > 0 && wanted != a.Status.CurrentReplicas {
			// It says 0 until it has once worked the number out, and never goes there by itself.
			words += fmt.Sprintf(", going to %d", wanted)
		}
		for _, c := range a.Status.Conditions {
			switch {
			case (c.Type == "AbleToScale" || c.Type == "ScalingActive") && c.Status == "False":
				words += ", cannot scale: " + conditionWords(c)
				// It is off for a workload somebody scaled to 0, which is what they asked for.
				if c.Reason != "ScalingDisabled" {
					out.Status = view.GradeWarn
				}
			case c.Type == "ScalingLimited" && c.Status == "True" && c.Reason == "TooManyReplicas":
				words += ", held at its maximum"
			}
		}
		said[i] = words
	}
	out.Value = strings.Join(said, "; ")
	return out
}

// budgetRow is the disruption budgets over the pods of the workload, and whether a drain or an
// eviction gets through them now. Two over one pod are a fault: the API server refuses to evict it
// whatever either allows.
func budgetRow(all []budgetItem) view.Pair {
	if len(all) > 1 {
		names := make([]string, len(all))
		for i, b := range all {
			names[i] = b.Metadata.Name
		}
		return view.Pair{Key: "disruption budget", Value: truncate(names, 4) + ": more than one covers its pods, so none of them can be evicted",
			Status: view.GradeWarn}
	}
	b := all[0]
	allows := "no disruption"
	if n := b.Status.DisruptionsAllowed; n > 0 {
		allows = format.CountOf(n, "disruption")
	}
	words := fmt.Sprintf("%s: allows %s now, %d healthy and %d needed", b.Metadata.Name, allows, b.Status.CurrentHealthy, b.Status.DesiredHealthy)
	for _, c := range b.Status.Conditions {
		if c.Type == "DisruptionAllowed" && c.Reason == "SyncFailed" {
			words += ", " + conditionWords(c)
		}
	}
	return plainRow("disruption budget", words)
}

// suggestShownWorkloads completes a workload with those of the kind chosen, each with its status
// beside it, from the namespace the call would read, for suggestShownPods' reasons and as silent
// as it is on any failure.
func suggestShownWorkloads(ctx context.Context, req plugin.Request) []string {
	s := selection{
		Context:   strings.TrimSpace(req.String("context")),
		Namespace: strings.TrimSpace(req.String("namespace")),
		sf:        req.Surface(),
	}
	if checkName("context", s.Context) != nil || checkNamespaceLabel(s.Namespace) != nil {
		return nil
	}
	kind := workloadKinds[max(slices.IndexFunc(workloadKinds, func(k workloadKind) bool { return k.option == req.String("kind") }), 0)]
	rows, verr := kind.read(ctx, s, kind)
	if verr != nil {
		return nil
	}
	names := make([]string, len(rows))
	for i, w := range rows {
		names[i] = w.meta.Name + "\t" + w.state.word
	}
	slices.Sort(names)
	return names
}
