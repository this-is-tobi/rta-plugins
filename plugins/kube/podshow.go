package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.pod.show: one pod, and the parts of it that explain a fault.
//
// It is `kubectl describe pod` with a line drawn through it. A describe prints the
// environment, the command and the arguments of every container, the annotations and the end
// of what a container printed, and any of them holds a password often enough. This is a
// read that asks nobody, so it describes the pod and shows nothing somebody stored in it or
// that it said: none of those is decoded (podDetail, termination), which no change to the
// page can undo by drawing one more field. An event is the one thing here that can quote any
// of it, and is held to what kube.event.list gives whoever asks (eventsFor).

func podShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.pod.show",
		Title:    "Pod",
		Summary:  "One pod in detail: why it is not serving, its containers, conditions, volumes and last events",
		Keywords: []string{"describe", "crashloop", "oomkilled", "pending"},
		Examples: []plugin.Example{
			{Title: "what is wrong with a pod", Inputs: map[string]any{"pod": "web-7c9f6d5b8-x2x4p", "namespace": "production"}},
		},
		Description: "What `kubectl describe pod` has that explains a fault. The status, ready and restarts are those of " +
			"kube.pod.list, and `why` is the reason in a sentence. For each container, init ones first: its image, its state, " +
			"how and when its last run ended with the exit code, and what it requests and is limited to. Then the conditions " +
			"that do not hold, the volumes by the name of the ConfigMap, Secret or claim they are of, and the last " +
			strconv.Itoa(podEventsShown) + " events of this very pod and of no earlier one of its name.\n\nThe environment of a " +
			"container, its command and arguments, the annotations and what it printed as it ended are left out: they hold " +
			"passwords often enough, and this read asks for no grant. An event can still quote a command, or what one a probe " +
			"ran printed: a person is shown it whole, and an agent without either, and told so.\n\nWithout `namespace` it is the " +
			"context's own. Two calls: the pod and its events, without which the page is shown and says so.",
		Agent: "One pod: status and why, containers (state, restarts, how the last run ended, requests, limits), conditions that " +
			"do not hold, volumes by name, last events. Environment, commands, annotations and container output are never " +
			"shown. Without `namespace` it is the context's own.",
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "namespace",
		Actions: []plugin.Action{{Key: "L", Label: "log", Target: "kube.log.get", Source: plugin.ActionSelf, Bare: true,
			Seed: map[string]string{"pod": "pod", "namespace": "namespace"}}},
		Run: runPodShow,
	},
		plugin.Field{Name: "pod", Type: plugin.String, Required: true, Positional: true, Help: "the pod to show",
			Live: true, Suggest: suggestShownPods},
		plugin.Field{Name: "namespace", Short: "n", Type: plugin.String, Config: "namespace",
			Help: "namespace the pod is in — the context's own when omitted",
			Live: true, Suggest: suggestNamespaces})
}

// podDetail is what the page takes of a pod beside what the lists do (podItem). What is not
// here is not on the page because it is not here: the environment, the command, the probes
// and the hooks of a container, and the pod's annotations but the one that eventsOf reads.
type podDetail struct {
	Metadata struct {
		UID         string `json:"uid"`
		Annotations struct {
			Mirror string `json:"kubernetes.io/config.mirror"`
		} `json:"annotations"`
		OwnerReferences []struct {
			Kind       string `json:"kind"`
			Name       string `json:"name"`
			Controller bool   `json:"controller"`
		} `json:"ownerReferences"`
	} `json:"metadata"`
	Spec struct {
		ServiceAccountName string         `json:"serviceAccountName"`
		InitContainers     []podContainer `json:"initContainers"`
		Containers         []podContainer `json:"containers"`
		Volumes            []podVolume    `json:"volumes"`
	} `json:"spec"`
	Status struct {
		PodIP    string `json:"podIP"`
		QOSClass string `json:"qosClass"`
	} `json:"status"`
}

type podContainer struct {
	Name          string `json:"name"`
	Image         string `json:"image"`
	RestartPolicy string `json:"restartPolicy"`
	Resources     struct {
		Requests map[string]string `json:"requests"`
		Limits   map[string]string `json:"limits"`
	} `json:"resources"`
}

// podVolume is a volume by its name, what kind it is and the object it is of. The rest of
// it stays undecoded: what a CSI driver is given is whatever that driver asks for, a token
// among other things.
type podVolume struct{ name, kind, object string }

func (v *podVolume) UnmarshalJSON(raw []byte) error {
	type named struct {
		Name string `json:"name"`
	}
	var of struct {
		named
		ConfigMap *named `json:"configMap"`
		Secret    *struct {
			Name string `json:"secretName"`
		} `json:"secret"`
		Claim *struct {
			Name string `json:"claimName"`
		} `json:"persistentVolumeClaim"`
		Projected struct {
			Sources []struct {
				ConfigMap *named `json:"configMap"`
				Secret    *named `json:"secret"`
			} `json:"sources"`
		} `json:"projected"`
	}
	kinds := map[string]json.RawMessage{}
	if err := errors.Join(json.Unmarshal(raw, &of), json.Unmarshal(raw, &kinds)); err != nil {
		return err
	}
	*v = podVolume{name: of.Name}
	switch {
	case of.ConfigMap != nil:
		v.kind, v.object = "ConfigMap", of.ConfigMap.Name
	case of.Secret != nil:
		v.kind, v.object = "Secret", of.Secret.Name
	case of.Claim != nil:
		v.kind, v.object = "PersistentVolumeClaim", of.Claim.Name
	default:
		delete(kinds, "name")
		v.kind = oneLine(strings.Join(slices.Sorted(maps.Keys(kinds)), ", "))
	}
	var sources []string
	for _, s := range of.Projected.Sources {
		if s.ConfigMap != nil {
			sources = append(sources, "ConfigMap/"+s.ConfigMap.Name)
		}
		if s.Secret != nil {
			sources = append(sources, "Secret/"+s.Secret.Name)
		}
	}
	if len(sources) > 0 {
		v.object = strings.Join(sources, ", ")
	}
	return nil
}

// shownPod is the pod as the lists read it, which is what its status, its health and the
// reason for both are worked out from, and what the page adds.
type shownPod struct {
	podItem
	detail podDetail
}

// ownWords are the waits whose message is the kubelet's own, about an image or about a
// thing the pod names. That of any other can quote what the pod was given: a container that
// could not be started is said with the command it was to run, and a hook that failed with
// its command and what that printed.
var ownWords = []string{
	"ErrImagePull", "ImagePullBackOff", "ErrImageNeverPull", "InvalidImageName", "ImageInspectError", "RegistryUnavailable",
	"SignatureValidationFailed", "CreateContainerConfigError",
}

// UnmarshalJSON reads both halves, and drops the message of a wait that is not in ownWords
// here, before anything words a reason from it (whyOf).
func (p *shownPod) UnmarshalJSON(raw []byte) error {
	if err := errors.Join(json.Unmarshal(raw, &p.podItem), json.Unmarshal(raw, &p.detail)); err != nil {
		return err
	}
	for _, statuses := range [][]containerStatus{p.Status.InitContainerStatuses, p.Status.ContainerStatuses} {
		for i := range statuses {
			if w := statuses[i].State.Waiting; w != nil && !slices.Contains(ownWords, w.Reason) {
				w.Message = ""
			}
		}
	}
	return nil
}

// staticHash is what a kubelet gives a pod it reads from a file for an identity.
var staticHash = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

// eventsOf is the identity the pod's events are under: its own, and never its name, which a
// StatefulSet gives to every pod it makes in that place. A pod a kubelet runs from a file, a
// control plane's, is in the API as a copy with an identity of its own, and the kubelet
// says what happens to it under the one the original has, which the copy carries as an
// annotation. Whoever makes a pod writes that, so it is taken for a hash or not at all:
// it goes into a selector, where a comma would add to what is selected.
func (d podDetail) eventsOf() string {
	if hash := d.Metadata.Annotations.Mirror; staticHash.MatchString(hash) {
		return hash
	}
	return d.Metadata.UID
}

func runPodShow(ctx context.Context, req plugin.Request) (view.View, error) {
	name, verr := objectName(req, "pod", "pod")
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
	var p shownPod
	if verr := getJSON(ctx, s, "pod", &p, name); verr != nil {
		if verr.Code == "kube.notfound" {
			return nil, noSuchPod(s, name)
		}
		return nil, verr
	}
	// The events are in the pod's namespace, which a call that names none has only now learnt.
	of := s
	of.Namespace = p.Metadata.Namespace
	var events list[eventItem]
	unread := getJSON(ctx, of, "events", &events, "--field-selector=involvedObject.uid="+p.detail.eventsOf())
	if refusal := rejected(unread); refusal != nil {
		return nil, refusal
	}

	now := time.Now()
	page := view.Sections{Items: []view.Section{
		{ID: "pod", Title: "Pod", View: p.card(now)},
		{ID: "containers", Title: "Containers", View: p.containerTable(now)},
	}}
	if t := p.conditionTable(); len(t.Rows) > 0 {
		page.Items = append(page.Items, view.Section{ID: "conditions", Title: "Conditions that do not hold", View: t})
	}
	if t := p.volumeTable(); len(t.Rows) > 0 {
		page.Items = append(page.Items, view.Section{ID: "volumes", Title: "Volumes", View: t})
	}
	if unread != nil {
		page.Warnings = append(page.Warnings, view.Error{
			Code:    "kube.pod.events.unreadable",
			Message: "the events of the pod could not be read: " + oneLine(unread.Message),
			Hint:    "the rest of the page is whole",
		})
	} else {
		page.Items = append(page.Items, view.Section{ID: "events", Title: "Last events", View: podEventTable(req.Surface(), events.Items)})
	}
	return page, nil
}

func noSuchPod(s selection, name string) *view.Error {
	args := s.reach
	hint := " lists the ones there are: a rollout gives every pod a new name"
	if s.Namespace != "" {
		args = append([]plugin.Arg{{Name: "namespace", Value: []string{s.Namespace}}}, args...)
	} else {
		hint += ", and " + s.sf.InputName("namespace") + " says which namespace is meant"
	}
	return view.Errorf("kube.pod.notfound", "no pod called %q in %s", name, s.scopeWords()).
		WithHint("`" + s.sf.Call("kube.pod.list", args...) + "`" + hint).WithInput("pod")
}

func (p shownPod) card(now time.Time) view.KeyValue {
	h, controller := healthOf(p.podItem), ""
	for _, o := range p.detail.Metadata.OwnerReferences {
		if o.Controller {
			controller = plugin.ListedName(o.Kind + "/" + o.Name)
		}
	}
	status := podCell(h)
	pairs := []view.Pair{
		{Key: "pod", Value: p.Metadata.Name},
		{Key: "namespace", Value: p.Metadata.Namespace},
		{Key: view.StatusKey, Value: status.Text, Status: cmp.Or(view.Grade(status.Value), view.GradeOf(status.Text))},
	}
	if why := whyOf(p.podItem, now); why != "" {
		pairs = append(pairs, plainRow("why", why))
	}
	return view.KeyValue{Pairs: append(pairs,
		plainRow("ready", h.ready),
		plainRow("restarts", strconv.Itoa(h.restarts)),
		plainRow("age", age(p.Metadata.CreationTimestamp)),
		plainRow("node", p.Spec.NodeName),
		plainRow("ip", p.detail.Status.PodIP),
		plainRow("controller", controller),
		plainRow("service account", p.detail.Spec.ServiceAccountName),
		plainRow("qos", p.detail.Status.QOSClass),
	)}
}

func (p shownPod) containerTable(now time.Time) view.Table {
	// How the last run ended is the longest cell that says why, and the image is in the
	// reason of a pod that waits for one.
	t := view.Table{Columns: []view.Column{
		{Name: "container", Role: view.RoleTitle},
		{Name: "kind", Priority: 2},
		{Name: "image", Priority: 1},
		{Name: "ready"},
		{Name: "state", Kind: view.KindStatus},
		{Name: "restarts", Kind: view.KindNumber},
		{Name: "last run"},
		{Name: "requests", Priority: 4},
		{Name: "limits", Priority: 3},
	}}
	add := func(kind string, c podContainer, statuses []containerStatus) {
		ready, restarts, lastRun, state := "", "", "", view.Plain("")
		// A container nothing was reported of has none of these, and a zero would be a claim.
		if i := slices.IndexFunc(statuses, func(s containerStatus) bool { return s.Name == c.Name }); i >= 0 {
			s := statuses[i]
			ready, restarts, state = yesNo(s.Ready), strconv.Itoa(s.RestartCount), containerCell(s)
			if ended := cmp.Or(s.State.Terminated, s.LastState.Terminated); ended != nil {
				lastRun = joinWhen(oneLine(ended.words()), ended.FinishedAt, now)
			}
		}
		t.Add(view.Plain(c.Name), view.Plain(kind), view.Plain(oneLine(c.Image)), view.Plain(ready), state, view.Plain(restarts),
			view.Plain(lastRun), view.Plain(resourceWords(c.Resources.Requests)), view.Plain(resourceWords(c.Resources.Limits)))
	}
	for _, c := range p.detail.Spec.InitContainers {
		kind := "init"
		if c.RestartPolicy == "Always" {
			kind = "sidecar"
		}
		add(kind, c, p.Status.InitContainerStatuses)
	}
	for _, c := range p.detail.Spec.Containers {
		add("", c, p.Status.ContainerStatuses)
	}
	t.Total = len(t.Rows)
	return t
}

// containerCell is the state of one container, in the words and the grades the status of its
// pod is made of (viewOf, podStatusCell).
func containerCell(c containerStatus) view.Cell {
	switch {
	case c.State.Waiting != nil:
		return podStatusCell(plugin.ListedName(cmp.Or(c.State.Waiting.Reason, "Waiting")))
	case c.State.Terminated != nil:
		e := c.State.Terminated
		return podStatusCell(plugin.ListedName(terminationWord(e.Reason, e.Signal, e.ExitCode)))
	case c.State.Running != nil:
		return podCell(podHealth{status: "Running", healthy: c.Ready})
	}
	return view.Plain("")
}

func resourceWords(amounts map[string]string) string {
	out := make([]string, 0, len(amounts))
	for _, name := range slices.Sorted(maps.Keys(amounts)) {
		out = append(out, oneLine(name+" "+amounts[name]))
	}
	return strings.Join(out, ", ")
}

// conditionTable is the conditions that do not hold. DisruptionTarget is the one that is a
// fault when it does: the pod was chosen to go, and its message says for whom.
func (p shownPod) conditionTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "condition", Role: view.RoleTitle},
		{Name: "status", Priority: 2},
		{Name: "since", Kind: view.KindDuration},
		{Name: "reason", Priority: 1},
		{Name: "message", Whole: true},
	}}
	for _, c := range p.Status.Conditions {
		if (c.Status == "True") == (c.Type == "DisruptionTarget") {
			t.Add(view.Plain(oneLine(c.Type)), view.Plain(oneLine(c.Status)), ageCell(c.LastTransitionTime), view.Plain(oneLine(c.Reason)), view.Plain(oneLine(c.Message)))
		}
	}
	t.Total = len(t.Rows)
	return t
}

func (p shownPod) volumeTable() view.Table {
	t := view.Table{Columns: []view.Column{{Name: "volume", Role: view.RoleTitle}, {Name: "kind"}, {Name: "object"}}}
	for _, v := range p.detail.Spec.Volumes {
		t.Add(view.Plain(v.name), view.Plain(v.kind), view.Plain(v.object))
	}
	t.Total = len(t.Rows)
	return t
}

// podEventsShown is how many events the page has, which a pod that has been failing for a
// week repeats rather than adds to (event.go).
const podEventsShown = 10

func podEventTable(sf plugin.Surface, events []eventItem) view.Table {
	slices.SortStableFunc(events, func(a, b eventItem) int { return b.lastAt().Compare(a.lastAt()) })
	shown, warnings := eventsFor(sf, events[:min(len(events), podEventsShown)], plugin.AskOperator("kube pod show"))
	t := eventTable(shown, false, true)
	// They are all of this pod, and the message is what the page is read for.
	t.Columns[columnOf(t, "object")].Priority = 3
	t.Columns[columnOf(t, "message")].Whole = true
	t.Total = len(events)
	t.Warnings = warnings
	return withEmpty(t, "no events, which a cluster keeps for an hour unless it is told otherwise")
}

func columnOf(t view.Table, name string) int {
	return slices.IndexFunc(t.Columns, func(c view.Column) bool { return c.Name == name })
}

// suggestShownPods completes a pod with those of the namespace the call would read, each
// with its status beside it: the one looked for is most often the one that is not Running.
// The context's own namespace when none is given, as the call reads, since a pod of another
// one is a name that would not be found. Silent on any failure, as suggestNamespaces is.
func suggestShownPods(ctx context.Context, req plugin.Request) []string {
	s := selection{
		Context:   strings.TrimSpace(req.String("context")),
		Namespace: strings.TrimSpace(req.String("namespace")),
		sf:        req.Surface(),
	}
	if checkName("context", s.Context) != nil || checkNamespaceLabel(s.Namespace) != nil {
		return nil
	}
	pods, verr := fetchPods(ctx, s)
	if verr != nil {
		return nil
	}
	names := make([]string, len(pods))
	for i, p := range pods {
		names[i] = p.Metadata.Name + "\t" + healthOf(p).status
	}
	return names
}
