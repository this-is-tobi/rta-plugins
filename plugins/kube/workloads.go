package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The half that contacts the cluster: namespaces, pods, deployments.

type namespaceItem struct {
	Metadata meta `json:"metadata"`
	Status   struct {
		Phase string `json:"phase"`
	} `json:"status"`
}

type podItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		NodeName       string     `json:"nodeName"`
		Containers     []struct{} `json:"containers"`
		InitContainers []struct {
			Name          string `json:"name"`
			RestartPolicy string `json:"restartPolicy"`
		} `json:"initContainers"`
	} `json:"spec"`
	Status struct {
		Phase                 string            `json:"phase"`
		Reason                string            `json:"reason"`
		Message               string            `json:"message"`
		Conditions            []podCondition    `json:"conditions"`
		InitContainerStatuses []containerStatus `json:"initContainerStatuses"`
		ContainerStatuses     []containerStatus `json:"containerStatuses"`
	} `json:"status"`
}

type podCondition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason"`
	Message            string    `json:"message"`
	LastTransitionTime time.Time `json:"lastTransitionTime"`
}

type containerStatus struct {
	Name         string `json:"name"`
	Ready        bool   `json:"ready"`
	Started      *bool  `json:"started"`
	RestartCount int    `json:"restartCount"`
	State        state  `json:"state"`
	LastState    state  `json:"lastState"`
}

// state is a container's current state, of which exactly one field is set, or how
// its last run ended.
type state struct {
	Waiting    *wait        `json:"waiting,omitempty"`
	Running    *struct{}    `json:"running,omitempty"`
	Terminated *termination `json:"terminated,omitempty"`
}

// wait is why a container has not started, without what it was given to run (UnmarshalJSON).
type wait struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// UnmarshalJSON drops here, before anything words a reason from it (whyOf), what the message of
// any other wait can quote of what the pod was given: the runtime says which command it could not
// run, and the kubelet which hook failed and what that printed. Both hold a password as easily as
// the environment does, and the pages that show a wait are reads that ask for no grant.
func (w *wait) UnmarshalJSON(raw []byte) error {
	type plain wait
	if err := json.Unmarshal(raw, (*plain)(w)); err != nil {
		return err
	}
	w.Message = waitWords(w.Reason, w.Message)
	return nil
}

// termination is how a container ended, without its message: that is the end of
// what the program printed, which only kube.log.get shows, behind a grant, so it is
// dropped where the answer is decoded.
type termination struct {
	Reason     string    `json:"reason"`
	ExitCode   int       `json:"exitCode"`
	Signal     int       `json:"signal"`
	FinishedAt time.Time `json:"finishedAt"`
}

type deploymentItem struct {
	Metadata meta `json:"metadata"`
	Spec     struct {
		Replicas *int `json:"replicas"`
		Paused   bool `json:"paused"`
	} `json:"spec"`
	Status struct {
		ReadyReplicas     int `json:"readyReplicas"`
		UpdatedReplicas   int `json:"updatedReplicas"`
		AvailableReplicas int `json:"availableReplicas"`
		Conditions        []struct {
			Type   string `json:"type"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"conditions"`
	} `json:"status"`
}

// shortfall is what a deployment lacks of what it was asked for, or nothing: its
// ready replicas against the ones it wants, or where those are all there, that
// they are the old ones and the new will not come. The controller keeps a pod it
// was to replace until the new one is ready, so a rollout on an image that does
// not start has every replica, and one whose pods a quota refuses has not even a
// pod that is not ready. Its conditions are what says so: it stopped waiting for
// the rollout, or it cannot create the pods of it. A rollout under way has neither.
// One a person paused is not asked for them: they still say what they said before
// the pause.
func shortfall(d deploymentItem) string {
	ready, want := d.Status.ReadyReplicas, desired(d)
	if ready < want {
		return fmt.Sprintf("%d/%d", ready, want)
	}
	if want == 0 || d.Spec.Paused {
		return ""
	}
	for _, c := range d.Status.Conditions {
		if c.Type == "Progressing" && c.Status == "False" || c.Type == "ReplicaFailure" && c.Status == "True" {
			return "rollout stuck"
		}
	}
	return ""
}

// rollingOut is whether a deployment short of its replicas is short because a
// rollout is under way, which is what a deploy looks like from the first pod it
// replaces to the last. Its controller says so itself, with a reason for the
// progress it reports, and says when it is over: the rollout is done
// (NewReplicaSetAvailable), it stopped waiting for it, or it cannot create the
// pods. Short in any of those is short.
func rollingOut(d deploymentItem) bool {
	if d.Status.ReadyReplicas >= desired(d) {
		return false
	}
	progressing := false
	for _, c := range d.Status.Conditions {
		switch {
		case c.Type == "ReplicaFailure" && c.Status == "True":
			return false
		case c.Type == "Progressing" && c.Status == "True":
			progressing = c.Reason != "NewReplicaSetAvailable"
		}
	}
	return progressing
}

// runNamespaceList lists the namespaces, or those of them a call names.
//
// **`namespace` keeps rows here; it is not a place to read.** Namespaces are
// cluster-scoped, so kubectl has no namespace to be asked in and the answer is the
// cluster's list whichever are wanted; what is not wanted is dropped here, before
// anything is returned. That is the honest minimum, and it is what a fence needs:
// this capability declared no namespace, so a profile that fenced the namespace
// did not bind it, and it printed every namespace of the cluster, those outside
// the fence among them.
func runNamespaceList(ctx context.Context, req plugin.Request) (view.View, error) {
	names, verr := namespaceNames(req)
	if verr != nil {
		return nil, verr
	}
	s, verr := selectionFor(req, nil)
	if verr != nil {
		return nil, verr
	}
	var out list[namespaceItem]
	if verr := getJSON(ctx, s, "namespaces", &out); verr != nil {
		return nil, verr
	}
	named := make(map[string]bool, len(names))
	for _, name := range names {
		named[name] = true
	}
	exists := make(map[string]bool, len(out.Items))
	rows := make([][]view.Cell, 0, len(out.Items))
	for _, n := range out.Items {
		exists[n.Metadata.Name] = true
		if len(names) > 0 && !named[n.Metadata.Name] {
			continue
		}
		rows = append(rows, []view.Cell{view.Plain(n.Metadata.Name), view.Plain(n.Status.Phase), ageCell(n.Metadata.CreationTimestamp)})
	}
	// Sorted before the table is filled, since a value is kept beside the row
	// it was added with.
	sort.Slice(rows, func(i, j int) bool { return rows[i][0].Text < rows[j][0].Text })
	t := view.Table{
		Columns: []view.Column{
			{Name: "namespace"}, {Name: "status", Kind: view.KindStatus}, {Name: "age", Kind: view.KindDuration},
		},
	}
	for _, row := range rows {
		t.Add(row...)
	}
	t.Total = len(t.Rows)
	empty := "no namespaces"
	if len(names) > 0 {
		empty = "no namespace called " + truncate(names, 4)
	}
	t = withEmpty(t, empty)

	// A name the cluster has no namespace of is said, because an empty table that
	// is the answer to a misspelling reads as a cluster with nothing in it, and
	// Table.Empty never reaches an agent. Not a gap in the page: nothing is missing
	// from it that exists.
	var missing []string
	for _, name := range names {
		if !exists[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		t.Warnings = append(t.Warnings, view.Error{
			Code:     "kube.namespace.missing",
			Message:  s.where() + " has no namespace called " + truncate(missing, 4),
			Hint:     "check the name against the cluster's namespaces",
			Advisory: true,
		})
	}
	return t, nil
}

// podHealth is what a pod's row says about it, and whether it is serving.
type podHealth struct {
	ready    string
	restarts int
	status   string
	healthy  bool
}

// The words of a pod's status that the code below has to recognise rather
// than pass through.
const (
	podCompleted       = "Completed"
	podNodeLost        = "NodeLost"
	podSchedulingGated = "SchedulingGated"
	podInitializing    = "PodInitializing"
)

// podView is the READY, STATUS and RESTARTS cells of a pod, computed the way
// `kubectl get pods` computes them.
type podView struct {
	ready, total, restarts int
	status                 string
}

// viewOf is printPod from kubernetes/pkg/printers/internalversion/printers.go
// without the cells this table does not print, and it is a port rather than a
// reading of the phase because the two disagree in exactly the states a
// person opens this table to look at. The phase says Failed for a pod the
// kubelet evicted, Running for one that is being deleted, Pending for one
// whose init container has restarted seven times; the status column kubectl
// prints says Evicted, Terminating and Init:CrashLoopBackOff, and a table
// read next to `kubectl get pods` that says otherwise is one nobody trusts.
//
// The order of the steps is the algorithm and is kept as upstream has it:
// a later step overwrites the word an earlier one chose, the init loop stops
// at the first init container that has not finished, and the regular
// containers are walked last to first so that the first one in the spec has
// the final word. READY is over the containers the spec declares, plus the
// init containers that keep running beside them (restartPolicy: Always), and
// not over the statuses the kubelet has reported: a pod nothing has started
// has no statuses, and 0/0 for it is a claim that it asks for nothing.
func viewOf(p podItem) podView {
	st := p.Status
	reason := st.Phase
	if st.Reason != "" {
		reason = st.Reason
	}
	for _, c := range st.Conditions {
		if c.Type == "PodScheduled" && c.Reason == podSchedulingGated {
			reason = podSchedulingGated
		}
	}

	total := len(p.Spec.Containers)
	sidecars := map[string]bool{}
	for _, c := range p.Spec.InitContainers {
		if c.RestartPolicy == "Always" {
			sidecars[c.Name] = true
			total++
		}
	}

	ready, restarts, sidecarRestarts := 0, 0, 0
	initializing := false
	for i, c := range st.InitContainerStatuses {
		restarts += c.RestartCount
		if sidecars[c.Name] {
			sidecarRestarts += c.RestartCount
		}
		switch {
		case c.State.Terminated != nil && c.State.Terminated.ExitCode == 0:
			continue
		case sidecars[c.Name] && c.Started != nil && *c.Started:
			if c.Ready {
				ready++
			}
			continue
		case c.State.Terminated != nil:
			reason = "Init:" + terminationWord(c.State.Terminated.Reason, c.State.Terminated.Signal, c.State.Terminated.ExitCode)
			initializing = true
		case c.State.Waiting != nil && c.State.Waiting.Reason != "" && c.State.Waiting.Reason != podInitializing:
			reason = "Init:" + c.State.Waiting.Reason
			initializing = true
		default:
			reason = fmt.Sprintf("Init:%d/%d", i, len(p.Spec.InitContainers))
			initializing = true
		}
		break
	}

	if !initializing || conditionIsTrue(p, "Initialized") {
		// What is still being counted is the containers that are running now:
		// an init container that finished and restarted twice on the way is
		// history, and the sidecars are running and counted with the rest.
		restarts = sidecarRestarts
		hasRunning := false
		errorReason := ""
		for i := len(st.ContainerStatuses) - 1; i >= 0; i-- {
			c := st.ContainerStatuses[i]
			restarts += c.RestartCount
			switch {
			case c.State.Waiting != nil && c.State.Waiting.Reason != "":
				reason = c.State.Waiting.Reason
			case c.State.Terminated != nil:
				reason = terminationWord(c.State.Terminated.Reason, c.State.Terminated.Signal, c.State.Terminated.ExitCode)
				if c.State.Terminated.ExitCode != 0 {
					errorReason = reason
				}
			case c.Ready && c.State.Running != nil:
				hasRunning = true
				ready++
			}
		}
		// A container that finished beside others that are running is not the
		// pod's word: Completed is what the last container to exit said, and
		// the pod is as ready as its Ready condition says.
		if reason == podCompleted {
			switch {
			case hasRunning && conditionIsTrue(p, "Ready"):
				reason = "Running"
			case errorReason != "":
				reason = errorReason
			case hasRunning:
				reason = "NotReady"
			}
		}
	}

	switch {
	case p.Metadata.DeletionTimestamp != nil && st.Reason == podNodeLost:
		reason = "Unknown"
	case p.Metadata.DeletionTimestamp != nil && !finished(st.Phase):
		reason = "Terminating"
	}

	// Every word above may be one the cluster supplied: status.reason is
	// writable by anything that can update pods/status, and a container's
	// reasons come from a runtime. A cell is not where a stranger writes an
	// escape sequence or a second row, so the word is shown the way a name is.
	if reason != "" {
		reason = plugin.ListedName(reason)
	}
	return podView{ready: ready, total: total, restarts: restarts, status: reason}
}

// terminationWord is how a container's end is worded when kubectl words it:
// the runtime's reason when there is one, else the signal that killed it, else
// the exit code.
func terminationWord(reason string, signal, exitCode int) string {
	switch {
	case reason != "":
		return reason
	case signal != 0:
		return fmt.Sprintf("Signal:%d", signal)
	default:
		return fmt.Sprintf("ExitCode:%d", exitCode)
	}
}

func conditionIsTrue(p podItem, condition string) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == condition {
			return c.Status == "True"
		}
	}
	return false
}

// finished is a phase a pod does not leave.
func finished(phase string) bool { return phase == "Succeeded" || phase == "Failed" }

func healthOf(p podItem) podHealth {
	v := viewOf(p)
	phase := p.Status.Phase
	return podHealth{
		ready:    fmt.Sprintf("%d/%d", v.ready, v.total),
		restarts: v.restarts,
		status:   v.status,
		// Two conditions, and the second one was originally missing.
		//
		// Running is not enough on its own: a pod whose containers are not
		// all ready is not serving, and that is the case an overview exists
		// to surface.
		//
		// But "not Running" is not enough either, because Succeeded is not a
		// failure — it is a Job that finished, a CronJob between runs, an init
		// task that did its work. Those pods are *supposed* to be sitting in a
		// terminal phase, and counting them as unhealthy made kube.overview
		// cry wolf on a cluster where nothing was wrong: every completed Job
		// ever run showed up in "not ready" until something reaped it. Failed,
		// Pending and Unknown stay unhealthy, which is the distinction that
		// matters — a pod that stopped because it was done is not a pod that
		// stopped because it broke.
		//
		// Two facts about a pod veto both, because its containers cannot say
		// them. A pod on a node the control plane gave up on carries the
		// reason NodeLost, and its containers' statuses are whatever the
		// kubelet last reported before it went quiet. And a pod still listed
		// after the time it was to be gone is stuck on a finalizer or on a
		// node that never answered. That time is when the API says the pod is
		// expected to be gone, so a pod inside its grace period is not
		// flagged: every rollout would otherwise flap this list for as long
		// as the old pods take to stop.
		healthy: p.Status.Reason != podNodeLost && !stuckDeleting(p) &&
			(phase == "Succeeded" || (phase == "Running" && v.total > 0 && v.ready == v.total)),
	}
}

func stuckDeleting(p podItem) bool {
	t := p.Metadata.DeletionTimestamp
	return t != nil && !finished(p.Status.Phase) && time.Now().After(*t)
}

func fetchPods(ctx context.Context, s selection) ([]podItem, *view.Error) {
	var out list[podItem]
	if verr := getJSON(ctx, s, "pods", &out); verr != nil {
		return nil, verr
	}
	sort.Slice(out.Items, func(i, j int) bool {
		if out.Items[i].Metadata.Namespace != out.Items[j].Metadata.Namespace {
			return out.Items[i].Metadata.Namespace < out.Items[j].Metadata.Namespace
		}
		return out.Items[i].Metadata.Name < out.Items[j].Metadata.Name
	})
	return out.Items, nil
}

func runPodList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	pods, unread, verr := readListing(ctx, l, fetchPods)
	if verr != nil {
		return nil, verr
	}
	checked := len(pods)
	if req.Bool("unhealthy") {
		kept := pods[:0]
		for _, p := range pods {
			if !healthOf(p).healthy {
				kept = append(kept, p)
			}
		}
		pods = kept
	}
	// "Every pod is serving" is the answer to a question, and a bare header is
	// not; but it is only true of pods that exist, so a namespace with none
	// says that instead.
	empty := "no pods in " + l.scopeWords()
	if checked > 0 {
		empty = fmt.Sprintf("every pod in %s is serving (%d checked)", l.scopeWords(), checked)
	}
	return withUnread(withEmpty(podTable(pods, l.wide()), empty), unread, 1), nil
}

// whereColumn is the column that says where the object of a row is. It is on the rows of
// one namespace too, where it says nothing a reader does not know and is the first to go: a key
// on a row acts in it, and has nowhere else to read it.
func whereColumn(several bool) view.Column {
	if several {
		return view.Column{Name: "namespace"}
	}
	return view.Column{Name: "namespace", Priority: 2}
}

func podTable(pods []podItem, several bool) view.Table {
	t := view.Table{Columns: []view.Column{
		whereColumn(several),
		{Name: "pod", Role: view.RoleTitle},
		{Name: "ready"},
		{Name: "status", Kind: view.KindStatus},
		{Name: "restarts", Kind: view.KindNumber},
		{Name: "age", Kind: view.KindDuration},
		{Name: "node", Priority: 1},
	}}
	for _, p := range pods {
		h := healthOf(p)
		t.Add(view.Plain(p.Metadata.Namespace), view.Plain(p.Metadata.Name), view.Plain(h.ready), podCell(h),
			view.Plain(fmt.Sprintf("%d", h.restarts)), ageCell(p.Metadata.CreationTimestamp), view.Plain(p.Spec.NodeName))
	}
	t.Total = len(t.Rows)
	return t
}

// podStates is how a pod stands in the states rta has no grade for by their
// words, which would be drawn plain however bad they are.
var podStates = map[string]view.Grade{
	"containercreating":          view.GradeRunning,
	"podinitializing":            view.GradeRunning,
	"schedulinggated":            view.GradeRunning,
	"completed":                  view.GradeInfo,
	"succeeded":                  view.GradeInfo,
	"nodelost":                   view.GradeWarn,
	"createcontainerconfigerror": view.GradeFail,
	"createcontainererror":       view.GradeFail,
	"runcontainererror":          view.GradeFail,
	"containercannotrun":         view.GradeFail,
	"starterror":                 view.GradeFail,
	"deadlineexceeded":           view.GradeFail,
	"exitcode":                   view.GradeFail,
	"signal":                     view.GradeFail,
}

// podCell is a pod's status. One that runs with every container ready is as it
// should be, which "Running" does not say: by itself the word is of something
// under way, and a pod still waiting for a container keeps it.
func podCell(h podHealth) view.Cell {
	if h.healthy && h.status == "Running" {
		return view.Status(h.status, view.GradeOK)
	}
	return podStatusCell(h.status)
}

// podStatusCell is a pod's status, graded by the state it names. kubectl puts
// the stage of a pod stuck in an init container in front of that state,
// Init:CrashLoopBackOff, which rta reads past. The ordinary wait, Init:0/1, has
// no state to name and is under way.
//
// A reason that is in no list is not drawn as if nothing were wrong. The kubelet
// and the runtime have dozens (ImageInspectError, OutOfcpu, NodeAffinity,
// UnexpectedAdmissionError) and add to them, and what a pod says when all is well
// is known.
func podStatusCell(status string) view.Cell {
	stage, inInit := strings.CutPrefix(status, "Init:")
	// Up to a colon of its own: the runtime writes ExitCode:1 or Signal:9 for a
	// container that ended without a reason, the exit code the detail and the
	// state the word before it.
	word, _, _ := strings.Cut(strings.ToLower(stage), ":")
	if grade, ok := podStates[word]; ok {
		return view.Status(status, grade)
	}
	if inInit && strings.Trim(word, "abcdefghijklmnopqrstuvwxyz") != "" {
		return view.Status(status, view.GradeRunning)
	}
	switch {
	case view.GradeOf(status) != view.GradePlain:
		return view.Plain(status)
	case strings.HasSuffix(word, "error"), strings.HasPrefix(word, "outof"):
		return view.Status(status, view.GradeFail)
	}
	return view.Status(status, view.GradeWarn)
}

func fetchDeployments(ctx context.Context, s selection) ([]deploymentItem, *view.Error) {
	var out list[deploymentItem]
	if verr := getJSON(ctx, s, "deployments", &out); verr != nil {
		return nil, verr
	}
	sort.Slice(out.Items, func(i, j int) bool {
		if out.Items[i].Metadata.Namespace != out.Items[j].Metadata.Namespace {
			return out.Items[i].Metadata.Namespace < out.Items[j].Metadata.Namespace
		}
		return out.Items[i].Metadata.Name < out.Items[j].Metadata.Name
	})
	return out.Items, nil
}

// desired reads spec.replicas, which is a pointer because zero and unset are
// different: a deployment scaled to zero on purpose is not the same as one
// whose replica count the API server is filling in.
func desired(d deploymentItem) int {
	if d.Spec.Replicas == nil {
		return 1
	}
	return *d.Spec.Replicas
}

func runDeploymentList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	deps, unread, verr := readListing(ctx, l, fetchDeployments)
	if verr != nil {
		return nil, verr
	}
	t := withEmpty(deploymentTable(deps, l.wide()), "no deployments in "+l.scopeWords())
	return withUnread(t, unread, 1), nil
}

func deploymentTable(deps []deploymentItem, several bool) view.Table {
	// Up to date is never given up. A rollout of three stuck on an image that does
	// not start keeps the pods it was to replace, so ready says 3/3 and available
	// 3, and only this column says that the new ones never came. Of a single
	// replica it says nothing: the one new pod counts whether it starts or not, and
	// it is kube.overview, which reads the conditions, that names such a rollout.
	t := view.Table{Columns: []view.Column{
		whereColumn(several),
		{Name: "deployment", Role: view.RoleTitle},
		{Name: "ready"},
		{Name: "up to date", Kind: view.KindNumber},
		{Name: "available", Kind: view.KindNumber, Priority: 1},
		{Name: "age", Kind: view.KindDuration},
	}}
	for _, d := range deps {
		t.Add(view.Plain(d.Metadata.Namespace), view.Plain(d.Metadata.Name),
			view.Plain(fmt.Sprintf("%d/%d", d.Status.ReadyReplicas, desired(d))),
			view.Plain(fmt.Sprintf("%d", d.Status.UpdatedReplicas)),
			view.Plain(fmt.Sprintf("%d", d.Status.AvailableReplicas)),
			ageCell(d.Metadata.CreationTimestamp))
	}
	t.Total = len(t.Rows)
	return t
}

// suggestNamespaces completes a namespace name, or the one element of a list of
// them that is being typed.
//
// This one *does* contact the cluster, unlike suggestContexts, and that is
// the reason it is offered on the CLI's deliberate completion and nowhere
// speculative: the whole rule turns on a completion not being an
// action. A namespace list is a read the caller could have made anyway, and
// it is bounded by the same timeout as every other call here.
//
// A list box hands it the element being typed under `namespace`, as a string
// that is empty while the element is, and this does not read it, as it never read
// the box of a single name: the answer is every namespace the context sees, the
// box matches it against the text typed, and the host leaves out the namespaces
// the box already lists and those a profile's fence does not allow. So nothing
// here tracks what was chosen or what a fence holds, and nothing in the answer
// is anything but a name.
//
// The answer is not capped. The text typed is never sent to the cluster: the host
// narrows what the box offers by it after this has answered, so a cap here would cut
// the names by their place in the list, and no typing could bring a cut one back.
func suggestNamespaces(ctx context.Context, req plugin.Request) []string {
	// Only the context is read, and deliberately not through selectionOf.
	//
	// This lists every namespace, so the namespace and all-namespaces fields
	// are not inputs to it — the previous version validated both and then
	// immediately cleared them. That was harmless until selectionOf started
	// refusing the two together, at which point completion went silent in the
	// one situation it is most wanted: somebody tab-completing a namespace on
	// a line that already carries --all-namespaces. Refusing the *call* there
	// is right; refusing to *suggest* is just withholding the list that shows
	// them what they are choosing between.
	s := selection{Context: strings.TrimSpace(req.String("context")), sf: req.Surface()}
	if verr := checkName("context", s.Context); verr != nil {
		return nil
	}
	var out list[namespaceItem]
	if verr := getJSON(ctx, s, "namespaces", &out); verr != nil {
		return nil
	}
	names := make([]string, 0, len(out.Items))
	for _, n := range out.Items {
		names = append(names, n.Metadata.Name)
	}
	sort.Strings(names)
	return names
}

// plural is one word or two, for sentences the overview builds.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// truncate keeps a joined list readable when a cluster is very unhealthy.
func truncate(items []string, max int) string { return truncateBy(items, max, ", ") }

// truncateBy is truncate for items that have commas of their own.
func truncateBy(items []string, max int, sep string) string {
	if len(items) <= max {
		return strings.Join(items, sep)
	}
	return strings.Join(items[:max], sep) + fmt.Sprintf(" and %d more", len(items)-max)
}
