package main

import (
	"cmp"
	"context"
	"encoding/json"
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

// kube.workload.list: what is meant to run in a namespace, and whether it does.
//
// One list and not one for each kind. The question is the namespace's, and somebody who
// asks it does not know yet which kind has the answer; and a capability is a description
// every AI client loads at each session, whether or not it is called.
//
// `kubectl get` has no word for how any of them stands, a Job excepted: it prints the
// numbers a controller reports and leaves the reading of them to a person, who has to
// know that 2/3 is a deploy in one row and a dead node in the next. What is made of them
// here is what kube.overview makes of a Deployment (shortfall, rollingOut), for each
// kind from what its own controller says.

func workloadListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.workload.list",
		Title:    "Workloads",
		Summary:  "Deployments, StatefulSets, DaemonSets, Jobs and CronJobs, and whether each runs as it is meant to",
		Keywords: []string{"deployment", "statefulset", "daemonset", "cronjob", "rollout", "scale", "unhealthy", "broken"},
		Examples: []plugin.Example{
			{Title: "what does not run anywhere in the cluster", Inputs: map[string]any{"all-namespaces": true, "unhealthy": true}},
			{Title: "the deployments of one namespace", Inputs: map[string]any{"namespace": []string{"production"}, "kind": []string{"deployment"}}},
			{Title: "the batch work of one namespace", Inputs: map[string]any{"namespace": []string{"production"}, "kind": []string{"cronjob", "job"}}},
		},
		Description: "Ready is ready pods over the pods wanted, for a Job its completions and for a CronJob its runs under " +
			"way. The status is Down with no pod ready and Short with some missing; a Deployment whose controller gave up " +
			"on a rollout says Rollout stuck, and a CronJob how its last run ended. The detail has the reason, how far a rollout " +
			"is, how long a Job took and the schedule of a CronJob.\n\n" +
			"`unhealthy` keeps what is down, short, stuck or failed. A finished or suspended Job, a CronJob that is suspended " +
			"or has not run yet, a workload scaled to 0 and a rollout under way are no fault. A StatefulSet and a DaemonSet " +
			"never give up on a rollout, so one stuck on its first pod still says Rolling out, with how many are updated: the " +
			"pod is in kube.pod.list.\n\nOne call for each kind and namespace, so a credential that may not read one kind " +
			"gets the others, and is told which is missing. " + namespaceWords,
		Agent: "Ready against wanted, and a status, for each. `unhealthy` keeps what is down, short, stuck or failed; a rollout " +
			"under way is not. " + agentNamespaceWords,
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "namespace",
		// Asked in a line and not run at the press: every pod of the workload is
		// replaced, and the row beside the one meant is another workload. A Job and a
		// CronJob have no rollout, and are told so.
		Actions: []plugin.Action{
			{Key: "enter", Label: "show", Target: "kube.workload.show", Source: plugin.ActionRow, Bare: true,
				Seed: map[string]string{"name": "name", "namespace": "namespace", "kind": "kind"}},
			{Key: "R", Label: "restart", Target: "kube.rollout.restart", Source: plugin.ActionRow,
				Seed: map[string]string{"name": "name", "namespace": "namespace", "kind": "kind"}, Confirm: true}},
		Run: runWorkloadList,
	}, append(nsFields(),
		plugin.Field{Name: "kind", Type: plugin.StringSlice, Options: workloadOptions(), Help: "only these kinds — every one when omitted"},
		plugin.Field{Name: "unhealthy", Type: plugin.Bool,
			Help: "only what does not run as it is meant to — down, short of pods, stuck in a rollout or failed"})...)
}

// workload is one object as its row says it.
type workload struct {
	kind   workloadKind
	meta   meta
	ready  string
	state  runState
	detail string
}

// runState is how a workload stands, in a word and as a grade.
type runState struct {
	word  string
	grade view.Grade
}

// fault is whether somebody has to look, and it is the grade that says so: what
// `unhealthy` keeps is what the list draws amber or red, and nothing else.
func (s runState) fault() bool { return s.grade == view.GradeWarn || s.grade == view.GradeFail }

var (
	runsAsMeant  = runState{"Ready", view.GradeOK}
	rollsOut     = runState{"Rolling out", view.GradeRunning}
	rolloutStuck = runState{"Rollout stuck", view.GradeWarn}
	scaledToNone = runState{"Scaled to 0", view.GradeInfo}
)

// shortOf is a workload with fewer pods ready than it wants. None at all is an outage
// and some is not, which is where kube.overview draws the line between its two grades.
func shortOf(ready int) runState {
	if ready == 0 {
		return runState{"Down", view.GradeFail}
	}
	return runState{"Short", view.GradeWarn}
}

// workloadKind is a kind the list reads: as the input names it, as Kubernetes writes it,
// and as kubectl is asked for it.
//
// Asked for with its API group, since a plural is not one resource's own: Volcano has
// Jobs as well, and which of two kubectl answers for a bare word is the cluster's order
// of its groups.
type workloadKind struct {
	option, name, resource string
	read                   func(ctx context.Context, s selection, k workloadKind) ([]workload, *view.Error)
	one                    func(raw []byte) (workload, error)
}

func (k workloadKind) plural() string { return k.name + "s" }

// workloadKinds in the order the rows are in. A CronJob goes before the Jobs, most of
// which are its own.
var workloadKinds = []workloadKind{
	{"deployment", "Deployment", "deployments.apps", readWorkloads(deploymentRow), oneWorkload(deploymentRow)},
	{"statefulset", "StatefulSet", "statefulsets.apps", readWorkloads(statefulSetRow), oneWorkload(statefulSetRow)},
	{"daemonset", "DaemonSet", "daemonsets.apps", readWorkloads(daemonSetRow), oneWorkload(daemonSetRow)},
	{"cronjob", "CronJob", "cronjobs.batch", readWorkloads(cronJobRow), oneWorkload(cronJobRow)},
	{"job", "Job", "jobs.batch", readWorkloads(jobRow), oneWorkload(jobRow)},
}

func workloadOptions() []string {
	out := make([]string, len(workloadKinds))
	for i, k := range workloadKinds {
		out[i] = k.option
	}
	return out
}

func readWorkloads[T any](row func(T) workload) func(context.Context, selection, workloadKind) ([]workload, *view.Error) {
	return func(ctx context.Context, s selection, k workloadKind) ([]workload, *view.Error) {
		var out list[T]
		if verr := getJSON(ctx, s, k.resource, &out); verr != nil {
			return nil, verr
		}
		rows := make([]workload, len(out.Items))
		for i, item := range out.Items {
			rows[i] = row(item)
			rows[i].kind = k
		}
		return rows, nil
	}
}

// oneWorkload is row of an object that was read by its name.
func oneWorkload[T any](row func(T) workload) func([]byte) (workload, error) {
	return func(raw []byte) (workload, error) {
		var item T
		err := json.Unmarshal(raw, &item)
		return row(item), err
	}
}

// deploymentRow is a Deployment as kube.overview reads one, said for every one of them
// and not for the ones in trouble alone: so one that has all its replicas while it
// replaces them is rolling out too, which is no news on a page of what is wrong.
func deploymentRow(d deploymentItem) workload {
	ready, want, updated := d.Status.ReadyReplicas, desired(d), d.Status.UpdatedReplicas
	w := workload{meta: d.Metadata, ready: fmt.Sprintf("%d/%d", ready, want), state: runsAsMeant}
	switch lacks := shortfall(d); {
	case lacks != "" && rollingOut(d):
		w.state = rollsOut
	case ready < want:
		w.state = shortOf(ready)
	case lacks != "":
		w.state = rolloutStuck
	case want == 0:
		w.state = scaledToNone
	case d.Spec.Paused:
		w.state = runState{"Paused", view.GradeInfo}
	case updated < want:
		w.state = rollsOut
	}
	var said []string
	if updated < want {
		said = append(said, updatedOf(updated, want))
	}
	for _, c := range d.Status.Conditions {
		if c.Type == "Progressing" && c.Status == "False" || c.Type == "ReplicaFailure" && c.Status == "True" {
			said = append(said, oneLine(c.Reason))
		}
	}
	w.detail = strings.Join(said, ", ")
	return w
}

func updatedOf(updated, want int) string { return fmt.Sprintf("%d of %d updated", updated, want) }

// replacement is how a StatefulSet or a DaemonSet replaces its pods.
type replacement struct {
	Type          string `json:"type"`
	RollingUpdate struct {
		Partition int `json:"partition"`
		// A number or a percentage.
		MaxUnavailable any `json:"maxUnavailable"`
	} `json:"rollingUpdate"`
}

const onDelete = "OnDelete"

// atOnce is how many of want pods a rolling update takes down at a time: one unless the
// object says otherwise, and a share of them rounded up, as both controllers' API has it.
func (r replacement) atOnce(want int) int {
	switch v := r.RollingUpdate.MaxUnavailable.(type) {
	case float64:
		return int(v)
	case string:
		if percent, err := strconv.Atoi(strings.TrimSuffix(v, "%")); err == nil {
			return (want*percent + 99) / 100
		}
	}
	return 1
}

// replacing is the state of a StatefulSet or a DaemonSet that wants pods.
//
// **Neither has a deadline.** A Deployment stops waiting for a rollout and says so, and
// until then being short is no fault of it (rollingOut). These two wait for a pod that
// will never be ready for as long as it takes, and nothing in the object tells that from
// a rollout of a minute ago. So a rollout accounts for as many pods as it takes down at a
// time and for no more, and for none where nothing is left that is ready: a database of
// one replica stuck on an image that does not start is down, whatever is being done to
// it. One of several stuck on its first pod still reads as rolling out, with how many are
// updated beside it, and that pod is in kube.pod.list.
func replacing(ready, want, atOnce int, underWay bool) runState {
	switch missing := want - ready; {
	case missing > 0 && (!underWay || ready == 0 || missing > atOnce):
		return shortOf(ready)
	case underWay:
		return rollsOut
	}
	return runsAsMeant
}

type statefulSetItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Replicas       *int        `json:"replicas"`
		UpdateStrategy replacement `json:"updateStrategy"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration int64  `json:"observedGeneration"`
		ReadyReplicas      int    `json:"readyReplicas"`
		UpdatedReplicas    int    `json:"updatedReplicas"`
		CurrentRevision    string `json:"currentRevision"`
		UpdateRevision     string `json:"updateRevision"`
	} `json:"status"`
}

// statefulSetRow reads the revisions, which are the same once every pod is of the newest
// one and ready. They stay apart for good where somebody holds the update: under a
// partition, which leaves the pods below it as they are, and with OnDelete, which
// replaces a pod when it is deleted. `kubectl rollout status` counts the partition the
// same way, and refuses OnDelete, of which there is no rollout to follow; it calls a
// StatefulSet that is short a rollout still going on, whatever it is short for.
func statefulSetRow(s statefulSetItem) workload {
	ready, want, updated := s.Status.ReadyReplicas, 1, s.Status.UpdatedReplicas
	if s.Spec.Replicas != nil {
		want = *s.Spec.Replicas
	}
	w := workload{meta: s.Metadata, ready: fmt.Sprintf("%d/%d", ready, want)}
	if want == 0 {
		w.state = scaledToNone
		return w
	}
	strategy, partition := s.Spec.UpdateStrategy, s.Spec.UpdateStrategy.RollingUpdate.Partition
	apart := s.Status.CurrentRevision != s.Status.UpdateRevision
	underWay := apart
	if partition > 0 {
		underWay = updated < want-partition
	}
	if s.Metadata.Generation > s.Status.ObservedGeneration {
		underWay = true
	}
	if strategy.Type == onDelete {
		underWay = false
	}
	w.state = replacing(ready, want, strategy.atOnce(want), underWay)
	if apart && updated < want {
		w.detail = updatedOf(updated, want)
		switch {
		case strategy.Type == onDelete:
			w.detail += ", " + onDelete
		case partition > 0:
			w.detail += ", partition " + strconv.Itoa(partition)
		}
	}
	return w
}

type daemonSetItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		UpdateStrategy replacement `json:"updateStrategy"`
	} `json:"spec"`
	Status struct {
		ObservedGeneration     int64 `json:"observedGeneration"`
		DesiredNumberScheduled int   `json:"desiredNumberScheduled"`
		NumberReady            int   `json:"numberReady"`
		UpdatedNumberScheduled int   `json:"updatedNumberScheduled"`
	} `json:"status"`
}

// daemonSetRow counts nodes, of which there may be none that it is for: that is a
// selector no node matches yet, and no more a fault than a Deployment scaled to 0. The
// last pod of a rollout is updated before it is ready, and from then on nothing says that
// it is a rollout the DaemonSet is short for: it is short, for as long as that pod takes.
func daemonSetRow(d daemonSetItem) workload {
	ready, want, updated := d.Status.NumberReady, d.Status.DesiredNumberScheduled, d.Status.UpdatedNumberScheduled
	w := workload{meta: d.Metadata, ready: fmt.Sprintf("%d/%d", ready, want)}
	if want == 0 {
		w.state = runState{"No nodes", view.GradeInfo}
		return w
	}
	strategy := d.Spec.UpdateStrategy
	underWay := strategy.Type != onDelete && (updated < want || d.Metadata.Generation > d.Status.ObservedGeneration)
	w.state = replacing(ready, want, strategy.atOnce(want), underWay)
	if updated < want {
		w.detail = updatedOf(updated, want)
		if strategy.Type == onDelete {
			w.detail += ", " + onDelete
		}
	}
	return w
}

type jobItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Completions *int `json:"completions"`
		Parallelism int  `json:"parallelism"`
	} `json:"spec"`
	Status struct {
		Succeeded      int            `json:"succeeded"`
		Failed         int            `json:"failed"`
		StartTime      time.Time      `json:"startTime"`
		CompletionTime time.Time      `json:"completionTime"`
		Conditions     []jobCondition `json:"conditions"`
	} `json:"status"`
}

type jobCondition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason"`
	Message            string    `json:"message"`
	LastTransitionTime time.Time `json:"lastTransitionTime"`
}

func (j jobItem) has(kind string) (jobCondition, bool) {
	i := slices.IndexFunc(j.Status.Conditions, func(c jobCondition) bool { return c.Type == kind && c.Status == "True" })
	if i < 0 {
		return jobCondition{}, false
	}
	return j.Status.Conditions[i], true
}

// jobRow is printJob from kubernetes/pkg/printers/internalversion/printers.go in the
// order it reads the conditions and in how it words the completions, and parts from it in
// three places. A Job that failed says for what, which kubectl leaves to a describe: in
// the detail and not after the word, where a line of 80 columns cut every one of them to
// "Failed:…". One whose end is decided and whose last pods have not stopped, which kubectl
// calls FailureTarget or SuccessCriteriaMet, is failing or still running. And a Job that
// failed took until it failed: kubectl counts on, there being no completion of it.
func jobRow(j jobItem) workload {
	w := workload{meta: j.Metadata, state: runState{"Running", view.GradeRunning}}
	switch {
	case j.Spec.Completions != nil:
		w.ready = fmt.Sprintf("%d/%d", j.Status.Succeeded, *j.Spec.Completions)
	case j.Spec.Parallelism > 1:
		w.ready = fmt.Sprintf("%d/1 of %d", j.Status.Succeeded, j.Spec.Parallelism)
	default:
		w.ready = fmt.Sprintf("%d/1", j.Status.Succeeded)
	}

	lasted := ""
	if start := j.Status.StartTime; !start.IsZero() {
		lasted = "for " + age(start)
	}
	complete, isComplete := j.has("Complete")
	failed, isFailed := j.has("Failed")
	failing, isFailing := j.has("FailureTarget")
	_, isSuspended := j.has("Suspended")
	switch {
	case isComplete:
		w.state = runState{"Complete", view.GradeInfo}
		lasted = j.until("took ", cmp.Or(j.Status.CompletionTime, complete.LastTransitionTime))
	case isFailed:
		w.state = runState{"Failed", view.GradeFail}
		lasted = joinWords(oneLine(failed.Reason), j.until("after ", failed.LastTransitionTime))
	case j.Metadata.DeletionTimestamp != nil:
		w.state = runState{"Terminating", view.GradeRunning}
	case isSuspended:
		w.state = runState{"Suspended", view.GradeInfo}
	case isFailing:
		w.state = runState{"Failing", view.GradeFail}
		lasted = oneLine(failing.Reason)
	}
	var said []string
	if lasted != "" {
		said = append(said, lasted)
	}
	if n := j.Status.Failed; n > 0 {
		said = append(said, format.CountOf(n, "pod")+" failed")
	}
	w.detail = strings.Join(said, ", ")
	return w
}

// until is how long the Job ran until end, or nothing where it does not say both.
func (j jobItem) until(lead string, end time.Time) string {
	if j.Status.StartTime.IsZero() || end.Before(j.Status.StartTime) {
		return ""
	}
	return lead + format.Duration(end.Sub(j.Status.StartTime))
}

type cronJobItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Schedule string `json:"schedule"`
		TimeZone string `json:"timeZone"`
		Suspend  bool   `json:"suspend"`
	} `json:"spec"`
	Status struct {
		Active             []struct{} `json:"active"`
		LastScheduleTime   time.Time  `json:"lastScheduleTime"`
		LastSuccessfulTime time.Time  `json:"lastSuccessfulTime"`
	} `json:"status"`
}

// cronJobRow is a CronJob by its last run, of which kubectl prints when it was and not
// how it ended. The CronJob does not say it either: it says when a run was last started
// and when one last succeeded, so with none going on a start after the last success is a
// run that did not. A run somebody started by hand from the CronJob and that succeeded
// counts as one, which is what makes up for a failed night.
//
// Ready has nothing to say of one, there being no number it wants. That the last run was
// long ago is not judged: how long is too long is in the schedule, which is given beside
// it.
func cronJobRow(c cronJobItem) workload {
	st := c.Status
	w := workload{meta: c.Metadata}
	if n := len(st.Active); n > 0 {
		w.ready = strconv.Itoa(n) + " active"
	}
	switch {
	case c.Spec.Suspend:
		w.state = runState{"Suspended", view.GradeInfo}
	case len(st.Active) > 0:
		w.state = runState{"Running", view.GradeRunning}
	case st.LastScheduleTime.IsZero():
		w.state = runState{"Never ran", view.GradePlain}
	case st.LastScheduleTime.After(st.LastSuccessfulTime):
		w.state = runState{"Last run failed", view.GradeFail}
	default:
		w.state = runState{"Scheduled", view.GradeOK}
	}
	w.detail = joinWords(oneLine(c.Spec.Schedule), oneLine(c.Spec.TimeZone))
	if !st.LastScheduleTime.IsZero() {
		w.detail += ", last run " + format.Ago(st.LastScheduleTime)
	}
	return w
}

// scopeWorkloads is what one namespace, or all of them in one read, gave: what was read
// and, of what was not, the kinds refused and the kinds the cluster has none of.
type scopeWorkloads struct {
	rows     []workload
	unread   []unreadKind
	unserved []workloadKind
}

type unreadKind struct {
	kind      workloadKind
	namespace string
	err       *view.Error
}

// readKinds reads each kind of a scope with a call of its own. One `kubectl get` takes
// several and is refused as a whole for the one of them that a Role leaves out.
//
// The scope is an error when nothing of it was read, and when the API server did not
// accept the credential for any one of them (rejected says why that is no gap in a page).
func readKinds(ctx context.Context, s selection, kinds []workloadKind) (scopeWorkloads, *view.Error) {
	rows, errs := make([][]workload, len(kinds)), make([]*view.Error, len(kinds))
	var wg sync.WaitGroup
	for i, k := range kinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows[i], errs[i] = k.read(ctx, s, k)
		}()
	}
	wg.Wait()
	if refusal := rejected(errs...); refusal != nil {
		return scopeWorkloads{}, refusal
	}
	var out scopeWorkloads
	for i, k := range kinds {
		switch err := errs[i]; {
		case err == nil:
			out.rows = append(out.rows, rows[i]...)
		case err.Code == kindUnserved:
			out.unserved = append(out.unserved, k)
		default:
			out.unread = append(out.unread, unreadKind{k, s.Namespace, err})
		}
	}
	if n := len(out.unread); n > 0 && n+len(out.unserved) == len(kinds) {
		return scopeWorkloads{}, out.unread[0].err
	}
	return out, nil
}

func runWorkloadList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	kinds, noun := workloadKinds, "workloads"
	if named := req.StringSlice("kind"); len(named) > 0 {
		kinds = slices.DeleteFunc(slices.Clone(workloadKinds), func(k workloadKind) bool { return !slices.Contains(named, k.option) })
		noun = format.Or(plurals(kinds))
	}
	scopes, unread, verr := readListing(ctx, l, func(ctx context.Context, s selection) ([]scopeWorkloads, *view.Error) {
		got, err := readKinds(ctx, s, kinds)
		return []scopeWorkloads{got}, err
	})
	if verr != nil {
		return nil, verr
	}
	var all scopeWorkloads
	for _, s := range scopes {
		all.rows = append(all.rows, s.rows...)
		all.unread = append(all.unread, s.unread...)
		all.unserved = append(all.unserved, s.unserved...)
	}
	checked := len(all.rows)
	if req.Bool("unhealthy") {
		all.rows = slices.DeleteFunc(all.rows, func(w workload) bool { return !w.state.fault() })
	}
	empty := "no " + noun + " in " + l.scopeWords()
	if checked > 0 {
		empty = fmt.Sprintf("every workload in %s runs as it is meant to (%d checked)", l.scopeWords(), checked)
	}
	t := withEmpty(workloadTable(all.rows, l.wide()), empty)
	if warnings := all.warnings(l, req.Surface()); len(warnings) > 0 {
		// What was read says nothing of what was not, and the sentence speaks of all of it.
		t.Empty = ""
		t.Warnings = append(t.Warnings, warnings...)
	}
	return withUnread(t, unread, columnOfName), nil
}

func plurals(kinds []workloadKind) []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = k.plural()
	}
	return out
}

// warnings is a warning for each kind that was not read somewhere, naming where when the
// call reads several namespaces, and one that is no gap for the kinds the cluster does
// not serve. That one is said though there is nothing to miss: kubectl says it as well of
// a credential that may not ask what is served, and a page that said nothing would be a
// cluster where nothing runs.
func (all scopeWorkloads) warnings(l listing, sf plugin.Surface) []view.Error {
	var out []view.Error
	var unserved []string
	for _, k := range workloadKinds {
		if slices.ContainsFunc(all.unserved, func(u workloadKind) bool { return u.option == k.option }) {
			unserved = append(unserved, k.plural())
		}
		var where []string
		var why *view.Error
		for _, u := range all.unread {
			if u.kind.option == k.option {
				where, why = append(where, u.namespace), cmp.Or(why, u.err)
			}
		}
		if why == nil {
			continue
		}
		what := "the " + k.plural()
		if len(l.names) > 1 {
			what += " of " + truncate(where, 4)
		}
		out = append(out, view.Error{
			Code:    "kube.workload.unreadable",
			Message: what + " could not be read: " + oneLine(why.Message),
			Hint:    "the other kinds are complete on this page, and " + sf.InputName("kind") + " reads the ones it names",
		})
	}
	if len(unserved) > 0 {
		out = append(out, view.Error{
			Code:    kindUnserved,
			Message: l.s.where() + " serves no " + format.Or(unserved),
			Hint: "a cluster from before they existed has none; one that has them says so to a credential that may not ask " +
				"what is served",
			Advisory: true,
		})
	}
	return out
}

// columnOfName is where a workload's name is, and the reason of a namespace that could
// not be read.
const columnOfName = 2

// workloadTable says the kind as the inputs take it, here and in kube.rollout.restart, so that
// what a row says can be given back.
func workloadTable(all []workload, withNS bool) view.Table {
	order := func(k workloadKind) int {
		return slices.IndexFunc(workloadKinds, func(o workloadKind) bool { return o.option == k.option })
	}
	slices.SortStableFunc(all, func(a, b workload) int {
		return cmp.Or(strings.Compare(a.meta.Namespace, b.meta.Namespace), cmp.Compare(order(a.kind), order(b.kind)),
			strings.Compare(a.meta.Name, b.meta.Name))
	})
	return workloadRows(all, withNS)
}

// workloadRows is workloadTable for rows that are in an order of their own.
func workloadRows(all []workload, withNS bool) view.Table {
	t := view.Table{Columns: []view.Column{
		whereColumn(withNS),
		{Name: "kind"},
		{Name: "name", Role: view.RoleTitle},
		{Name: "ready"},
		{Name: "status", Kind: view.KindStatus},
		{Name: "age", Kind: view.KindDuration},
		{Name: "detail", Priority: 1},
	}}
	for _, w := range all {
		t.Add(view.Plain(w.meta.Namespace), view.Plain(w.kind.option), view.Plain(w.meta.Name), view.Plain(w.ready),
			view.Status(w.state.word, w.state.grade), ageCell(w.meta.CreationTimestamp), view.Plain(w.detail))
	}
	t.Total = len(t.Rows)
	return t
}
