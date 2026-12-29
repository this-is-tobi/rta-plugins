package main

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxLogHeld is what is held of a log, from its end. `--tail` bounds its lines and nothing
// bounds the length of one: a program that prints a request body on a line prints megabytes.
// `--limit-bytes` is no answer to that, since it keeps the beginning, and a log says why the
// program stopped at its end.
var maxLogHeld = 4 << 20

func podLogCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.log.get",
		Summary:  "The last lines of one container's log, or of its run before the last restart",
		Keywords: []string{"logs", "output", "stdout", "crash", "tail"},
		Examples: []plugin.Example{
			{Title: "the end of a pod's log", Inputs: map[string]any{"pod": "web-7c9f6d5b8-x2x4p", "namespace": "production"}},
			{Title: "what a container said before it crashed", Inputs: map[string]any{
				"pod": "web-7c9f6d5b8-x2x4p", "namespace": "production", "container": "web", "previous": true}},
			{Title: "the last quarter of an hour", Inputs: map[string]any{
				"pod": "web-7c9f6d5b8-x2x4p", "namespace": "production", "since": "15m", "lines": 1000}},
		},
		Description: "The end of what one container of one pod printed: its last `lines` lines, and no line " +
			"older than `since` when that is given. `previous` reads the run before the last restart, which is where a " +
			"container that keeps crashing said why.\n\n" +
			"Without `container` it is the one the pod names as its default " +
			"(`kubectl.kubernetes.io/default-container`), or else its first, and the answer of a pod that has " +
			"several says which was read and names the others. An init container and an ephemeral one are read by " +
			"their name. The log is read once and never followed, and the last " + format.Bytes(maxLogHeld) + " is held of " +
			"one. The kubelet serves only the newest file of a log it has rotated, so just after a rotation there may be " +
			"fewer lines than were asked for, or none.\n\n" +
			"**Behind a grant naming the namespace, for what it discloses**: a log holds whatever the program " +
			"printed. It names the namespace and not the pod, whose name changes at every rollout.",
		Agent: "The last `lines` lines of one container's log, by `pod` and `namespace`. `previous` reads the run " +
			"before the last restart, where a crash loop says why. Without `container` it is the pod's default " +
			"one, and the answer names the others. `since` (15m) narrows it. Needs a grant naming the namespace.",
		// Write for what it discloses and not for what it changes, as github.log.get is.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		// The namespace and not the pod. A pod's name is made up again at every rollout, so a
		// grant on one covers nothing an hour later and the grant that works is the one on
		// every pod of the cluster. A namespace is the unit Kubernetes itself gives
		// authority over: a Role that may read logs may read all of a namespace's.
		Scope: "namespace",
		Run:   runLogGet,
	},
		plugin.Field{Name: "pod", Type: plugin.String, Required: true, Positional: true,
			Help: "the pod whose log to read",
			// Live for nsFields' reason: a cluster read answers a press, not a keystroke.
			Live: true, Suggest: suggestPods},
		oneNamespaceField("namespace the pod is in"),
		plugin.Field{Name: "container", Short: "c", Type: plugin.String,
			Help: "which of the pod's containers — its default one, or else its first, when omitted"},
		plugin.Field{Name: "previous", Short: "p", Type: plugin.Bool,
			Help: "the run before the container's last restart"},
		// kubectl counts it in whole seconds, and the API server refuses none.
		plugin.Field{Name: "since", Type: plugin.Duration, Min: "1s",
			Help: "only what was printed in the last while, such as 10m or 2h"},
		plugin.Field{Name: "lines", Short: "l", Type: plugin.Int, Config: "log.get.lines", Default: 100, Min: 1, Max: 5000,
			Help: "how many lines from the end"},
	)
}

// oneNamespaceField is the namespace of a call that acts in one, behind a grant that names it.
//
// **Required, on every surface, where the lists read the context's own when none is named.** A
// call that names none names no record, so no grant on a namespace covers it: the gate refuses
// it and asks the operator for the grant that would, which is the one on every namespace of the
// cluster. Refused for the input that is missing, the same call is made again with its namespace
// and costs the grant it is for. A person at a terminal is asked for it too, since what is meant
// here is one object, and the namespace the kubeconfig was left on is how the one of the same
// name next door is taken for it. The `namespace` of the config is a default all the same.
func oneNamespaceField(help string) plugin.Field {
	return plugin.Field{Name: "namespace", Short: "n", Type: plugin.String, Required: true, Config: "namespace",
		Help: help, Live: true, Suggest: suggestNamespaces}
}

// oneNamespaceOf is the selection of such a call. The host refuses a namespace that is not
// given and not one of white space, which selectionOf reads as none: kubectl would answer it
// from the context's own, a namespace the call does not name.
func oneNamespaceOf(req plugin.Request) (selection, *view.Error) {
	s, verr := selectionOf(req)
	if verr != nil {
		return selection{}, verr
	}
	if s.Namespace == "" {
		return selection{}, view.Errorf("kube.namespace.empty", "name the namespace").
			WithHint(s.sf.CapabilityName("kube.namespace.list") + " shows the ones there are").WithInput("namespace")
	}
	return s, nil
}

// onOneCluster is s held to the context that is current as the call begins, where the call names
// none. kubectl finds the current one again each time it is run, and a `kubectl config use-context`
// between two of those has the object of one cluster looked at and another's acted on. The hints
// name it too, so a reader who makes the call one of them gives is on the cluster it was said of.
//
// With no context current there is no name to hold it to: kubectl reaches the cluster of the pod it
// runs in, as that pod's own ServiceAccount, or none at all, and is left to say which.
func onOneCluster(ctx context.Context, req plugin.Request, s selection) (selection, *view.Error) {
	if s.Context != "" {
		return s, nil
	}
	cfg, verr := readConfig(ctx, s.sf)
	if verr != nil {
		return selection{}, verr
	}
	if cfg.CurrentContext == "" {
		return s, nil
	}
	if _, _, _, ok := cfg.find(cfg.CurrentContext); !ok {
		return selection{}, unknownContext(s, cfg.CurrentContext)
	}
	return s.heldTo(req, cfg.CurrentContext), nil
}

// heldTo is s on the context name, where the call names none.
func (s selection) heldTo(req plugin.Request, name string) selection {
	if s.Context != "" {
		return s
	}
	s.Context = name
	// An agent can give no context. Nor is one put in a call the reader is told to make where this
	// plugin would refuse it there, as it does a name with a space in it that kubectl takes.
	if s.sf != plugin.SurfaceMCP && checkName("context", s.Context) == nil {
		s.reach = req.ReachArgs(plugin.Arg{Name: "context", Value: s.Context})
	}
	return s
}

// cluster is which cluster a call acts on, for whoever says yes to it and reads what it did.
func (s selection) cluster() string {
	if s.Context == "" {
		return "the cluster kubectl reaches with no context current"
	}
	return "context " + plugin.ListedName(s.Context)
}

// objectName is the input of a call that names the one object it is about, held to what
// Kubernetes names an object and not to checkName's wider set. kubectl reads what stands before
// a `/` as a kind, so a pod of `deployment/web` is the log of whichever pod of it kubectl picks,
// and a context may have one in its name where an object cannot.
func objectName(req plugin.Request, input, kind string) (string, *view.Error) {
	name := strings.TrimSpace(req.String(input))
	if name == "" {
		return "", view.Errorf("kube.name.empty", "name the %s", kind).WithInput(input)
	}
	return name, checkObjectName(input, kind, name)
}

func checkObjectName(input, kind, name string) *view.Error {
	if nodeNameRe.MatchString(name) {
		return nil
	}
	return view.Errorf("kube.name.invalid", "%q is not a usable %s name", name, kind).
		WithHint("it is the name alone, with no kind in front: lowercase letters, digits, dots and dashes, and no dash first").
		WithInput(input)
}

// callIn is the call of id, a list of objects, for the namespace and the cluster s reads.
func callIn(s selection, id string) string {
	return "`" + s.sf.Call(id, append([]plugin.Arg{{Name: "namespace", Value: []string{s.Namespace}}}, s.reach...)...) + "`"
}

// lacks is how the API server says that an identity may not do something, which it always says
// with the verb and the resource.
var lacks = regexp.MustCompile(`cannot (\w+) resource "([^"]+)"`)

// deniedHint is who can act on a refusal. Where it is the identity of the kubeconfig that lacks a
// permission, that is given in the cluster, and not by the grant the reader has just been given.
// There are other reasons to be refused, and the same hint would send its reader to ask for what
// they have: a kubelet that turns the API server away names the API server's identity, and a proxy
// in front of the cluster names nobody.
func deniedHint(s selection, verr *view.Error) string {
	missing := lacks.FindStringSubmatch(verr.Message)
	if missing == nil {
		return "that is not said to be for want of a permission of the identity this context uses: " +
			"whoever administers the cluster can tell what refused it"
	}
	return "that identity needs `" + missing[1] + "` on `" + missing[2] + "` in namespace " + s.Namespace +
		", which whoever administers the cluster gives it: a grant in rta opens the call and gives nothing there"
}

// loggedPod is what choosing a container takes from a pod. The rest of its spec is dropped where
// the answer is decoded, and the environment of its containers with it, which holds a password
// as readily as a log does.
type loggedPod struct {
	Metadata struct {
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	Spec struct {
		NodeName            string       `json:"nodeName"`
		Containers          []loggedName `json:"containers"`
		InitContainers      []loggedName `json:"initContainers"`
		EphemeralContainers []loggedName `json:"ephemeralContainers"`
	} `json:"spec"`
	Status struct {
		Phase                      string            `json:"phase"`
		Reason                     string            `json:"reason"`
		ContainerStatuses          []containerStatus `json:"containerStatuses"`
		InitContainerStatuses      []containerStatus `json:"initContainerStatuses"`
		EphemeralContainerStatuses []containerStatus `json:"ephemeralContainerStatuses"`
	} `json:"status"`
}

type loggedName struct {
	Name string `json:"name"`
}

// loggedContainer is a container that may be read, and how it stands. One the kubelet has said
// nothing of has the status of none, which reads as one that has not started.
type loggedContainer struct {
	name string
	// kind is "init" or "ephemeral", and nothing for the containers a pod is for.
	kind   string
	status containerStatus
}

func (k loggedContainer) String() string {
	if k.kind == "" {
		return plugin.ListedName(k.name)
	}
	return plugin.ListedName(k.name) + " (" + k.kind + ")"
}

// containers is every container of the pod, those it is for ahead of the rest.
func (p loggedPod) containers() []loggedContainer {
	var out []loggedContainer
	for _, of := range []struct {
		kind     string
		declared []loggedName
		reported []containerStatus
	}{
		{"", p.Spec.Containers, p.Status.ContainerStatuses},
		{"init", p.Spec.InitContainers, p.Status.InitContainerStatuses},
		{"ephemeral", p.Spec.EphemeralContainers, p.Status.EphemeralContainerStatuses},
	} {
		for _, declared := range of.declared {
			k := loggedContainer{name: declared.Name, kind: of.kind}
			for _, reported := range of.reported {
				if reported.Name == declared.Name {
					k.status = reported
				}
			}
			out = append(out, k)
		}
	}
	return out
}

// containerWords names containers in a sentence, the init ones marked as such.
func containerWords(all []loggedContainer) string {
	names := make([]string, len(all))
	for i, k := range all {
		names[i] = k.String()
	}
	return truncate(names, 10)
}

// logCall is one call of kube.log.get, its names checked.
type logCall struct {
	selection
	pod, container string
	previous       bool
	since          time.Duration
	lines          int
}

func logCallOf(req plugin.Request) (logCall, *view.Error) {
	s, verr := oneNamespaceOf(req)
	if verr != nil {
		return logCall{}, verr
	}
	c := logCall{selection: s, container: strings.TrimSpace(req.String("container")), previous: req.Bool("previous"),
		since: req.Duration("since"), lines: req.Int("lines")}
	if c.pod, verr = objectName(req, "pod", "pod"); verr != nil {
		return logCall{}, verr
	}
	if c.container != "" {
		if verr := checkObjectName("container", "container", c.container); verr != nil {
			return logCall{}, verr
		}
	}
	return c, nil
}

// podWords is the pod with the namespace it is in, for the sentences about it.
func (c logCall) podWords() string { return c.Namespace + "/" + c.pod }

// empty says of a log that nothing was read of it, as far back as the call looked.
func (c logCall) empty() string {
	if c.since == 0 {
		return "is empty"
	}
	return "holds nothing from the last " + format.FormatDuration(c.since)
}

func runLogGet(ctx context.Context, req plugin.Request) (view.View, error) {
	c, verr := logCallOf(req)
	if verr != nil {
		return nil, verr
	}
	if c.selection, verr = onOneCluster(ctx, req, c.selection); verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.Text{Body: c.preview()}, nil
	}
	var pod loggedPod
	if verr := getJSON(ctx, c.selection, "pod/"+c.pod, &pod); verr != nil {
		return nil, c.refused(verr, "pods", "", false)
	}
	k, verr := c.choose(pod)
	if verr != nil {
		return nil, verr
	}
	if verr := c.unreadable(pod, k); verr != nil {
		return nil, verr
	}
	var end logEnd
	if verr := runInto(ctx, c.sf, nil, &end, c.args(c.logArgs(k.name)...)...); verr != nil {
		return nil, c.refused(verr, "pods/log", pod.Spec.NodeName, end.held.Len() > 0)
	}
	body := end.text()
	return view.Text{Body: body, Syntax: "log", Empty: c.emptyWords(k), Warnings: c.warnings(pod, k, body, end.cut)}, nil
}

// logArgs is the kubectl command that reads the log, which is never followed: this answers
// once, with what there is.
func (c logCall) logArgs(container string) []string {
	args := []string{"logs", c.pod, "--container=" + container, "--tail=" + strconv.Itoa(c.lines)}
	if c.previous {
		args = append(args, "--previous")
	}
	if c.since > 0 {
		args = append(args, "--since="+c.since.String())
	}
	return args
}

func (c logCall) preview() string {
	container := "container " + c.container
	if c.container == "" {
		container = "the pod's default container, or else its first,"
	}
	run := ""
	if c.previous {
		run = ", from the run before its last restart"
	}
	when := ""
	if c.since > 0 {
		when = " in the last " + format.FormatDuration(c.since)
	}
	return "would read the last " + format.CountOf(c.lines, "line") + " printed" + when + " by " + container +
		" of pod " + c.podWords() + " on " + c.cluster() + run
}

// choose is the container to read: the one the call names, or else the one the pod says is its
// default, or its first, which is what kubectl does with the same pod.
func (c logCall) choose(pod loggedPod) (loggedContainer, *view.Error) {
	all := pod.containers()
	if len(all) == 0 {
		return loggedContainer{}, view.Errorf("kube.unreadable", "kubectl's answer for pod %s names no container", c.podWords())
	}
	named := func(name string) int {
		return slices.IndexFunc(all, func(k loggedContainer) bool { return k.name == name })
	}
	if c.container == "" {
		return all[max(named(pod.Metadata.Annotations["kubectl.kubernetes.io/default-container"]), 0)], nil
	}
	at := named(c.container)
	if at < 0 {
		return loggedContainer{}, view.Errorf("kube.log.container.unknown", "pod %s has no container named %q", c.podWords(), c.container).
			WithHint("it has " + containerWords(all)).WithInput("container")
	}
	return all[at], nil
}

// unreadable says why the container has no log to give for this call, from how the pod stands.
// kubectl asks the kubelet, which answers in its own words ("previous terminated container "web"
// in pod "web-1" not found", "is waiting to start: ContainerCreating") and says neither which
// input asked for it nor where the reason is.
//
// The cases are the kubelet's. The log of a container that is waiting to start again is the one
// of its last run, so one that has run at all has a log.
func (c logCall) unreadable(pod loggedPod, k loggedContainer) *view.Error {
	who := fmt.Sprintf("container %s of %s", k, c.podWords())
	now, last := k.status.State, k.status.LastState.Terminated
	switch {
	case c.previous && last != nil:
		return nil
	case c.previous:
		refused := view.Errorf("kube.log.previous.none", "%s has not restarted, so there is no run before this one", who)
		if n := k.status.RestartCount; n > 0 {
			refused = view.Errorf("kube.log.previous.none", "%s has restarted %s, and its node no longer holds the run before this one",
				who, format.CountOf(n, "time"))
		}
		return refused.WithHint("leave " + c.sf.InputName("previous") + " out to read what this run printed").WithInput("previous")
	case now.Running != nil, now.Terminated != nil, last != nil:
		return nil
	}

	// The pod's own state where the kubelet has not come to the container: a pod no node has
	// taken, or one that was evicted before it began.
	reason := pod.Status.Phase
	if pod.Status.Reason != "" {
		reason = pod.Status.Reason
	}
	if now.Waiting != nil && now.Waiting.Reason != "" {
		reason = now.Waiting.Reason
	}
	hint := callIn(c.selection, "kube.event.list") + " shows what the cluster says of it"
	first := slices.DeleteFunc(pod.containers(), func(other loggedContainer) bool { return other.kind != "init" })
	if reason == podInitializing && k.kind == "" && len(first) > 0 {
		hint = "its init containers run first, and each has a log of its own, by its name in " +
			c.sf.InputName("container") + ": " + containerWords(first)
	}
	return view.Errorf("kube.log.unstarted", "%s has not started, so it has no log: %s", who, plugin.ListedName(reason)).WithHint(hint)
}

// refused is the failure of one of the two calls, for whoever can act on it. resource is what
// was read, and began whether any of the log had come.
func (c logCall) refused(verr *view.Error, resource, node string, began bool) *view.Error {
	switch {
	case verr.Code == "kube.denied":
		return verr.WithHint(deniedHint(c.selection, verr))
	// Of the first call only: the second says it of a run that has gone since as well.
	case verr.Code == "kube.notfound" && resource == "pods":
		return view.Errorf("kube.pod.notfound", "no pod named %q in namespace %q", c.pod, c.Namespace).
			WithHint(callIn(c.selection, "kube.pod.list") + " lists the ones there are: a rollout gives every pod a new name").
			WithInput("pod")
	// The API server asks the kubelet of the pod's node for a log, and says what became of it
	// with the address it asked. That reads as the API server itself not answering, which has
	// just answered with the pod.
	case strings.Contains(verr.Message, "/containerLogs/"):
		_, why, _ := strings.Cut(verr.Message, `": `)
		return view.Errorf("kube.log.node", "the kubelet of node %s did not give the log of %s: %s",
			plugin.ListedName(node), c.podWords(), oneLine(why)).
			WithHint("the API server answered and that node did not — `" + c.sf.Call("kube.node.list", c.reach...) +
				"` shows whether it is ready")
	case verr.Code == "kube.unreachable" && began:
		return view.Errorf("kube.log.slow", "the log of %s was still coming after %s", c.podWords(), timeout).
			WithHint("ask for fewer lines of it, or for a shorter " + c.sf.InputName("since"))
	}
	return verr
}

// emptyWords is of the log and not of what the container printed, which is another thing just
// after the kubelet has rotated it: only the newest file is served.
func (c logCall) emptyWords(k loggedContainer) string {
	whose := "container " + k.String()
	if c.previous {
		whose = "the run of container " + k.String() + " before its last restart"
	}
	return "the log of " + whose + " " + c.empty()
}

// warnings is what a reader of the log has to know beside it. They are not in the body, which a
// pipe writes to a file, nor only in the sentence for an empty one, which an agent is not sent.
func (c logCall) warnings(pod loggedPod, k loggedContainer, body string, cut bool) []view.Error {
	var out []view.Error
	if cut {
		out = append(out, view.Error{Code: "kube.log.partial",
			Message: "the last " + format.Bytes(maxLogHeld) + " of the log, which is what is held of one, are fewer than the " +
				format.CountOf(c.lines, "line") + " asked for",
			Hint: "the lines here are the last ones, and what is missing is before them"})
	}
	others := slices.DeleteFunc(pod.containers(), func(other loggedContainer) bool { return other.name == k.name })
	if c.container == "" && len(others) > 0 {
		out = append(out, view.Error{Code: "kube.log.container", Advisory: true,
			Message: "this is the log of container " + k.String() + ": the pod also has " + containerWords(others),
			Hint:    "name one in " + c.sf.InputName("container") + " to read its log"})
	}
	if last := k.status.LastState.Terminated; body == "" && !c.previous && last != nil {
		out = append(out, c.silent(k, last))
	}
	return out
}

// silent is what to do with the empty log of a container that has restarted: its last run is
// another log. Unless the container is waiting to start again, when the one that was read is
// that run's already, and `previous` is no other one until it has started.
func (c logCall) silent(k loggedContainer, last *termination) view.Error {
	args := append([]plugin.Arg{{Name: "pod", Value: c.pod, Positional: true}, {Name: "namespace", Value: c.Namespace},
		{Name: "container", Value: k.name}, {Name: "previous", Value: true}}, c.reach...)
	before := "`" + c.sf.Call("kube.log.get", args...) + "`"
	ended := fmt.Sprintf("%s, exit code %d", plugin.ListedName(terminationWord(last.Reason, last.Signal, last.ExitCode)), last.ExitCode)
	silent := view.Error{Code: "kube.log.restarted", Advisory: true,
		Message: fmt.Sprintf("container %s has restarted %s and the log of this run %s: the run before it ended with %s",
			k, format.CountOf(k.status.RestartCount, "time"), c.empty(), ended),
		Hint: before + " reads the run that ended"}
	if waiting := k.status.State.Waiting; waiting != nil {
		silent.Message = fmt.Sprintf("container %s is waiting to start again (%s): this is the log of its last run, which ended with %s, and it %s",
			k, plugin.ListedName(waiting.Reason), ended, c.empty())
		silent.Hint = callIn(c.selection, "kube.event.list") + " shows what the cluster says of it, and " + before +
			" reads the same run once the container has started again"
	}
	return silent
}

// logEnd keeps the last maxLogHeld bytes of what is written to it.
type logEnd struct {
	held bytes.Buffer
	// cut is set when the log began before what is held does.
	cut bool
}

func (e *logEnd) Write(p []byte) (int, error) {
	kept := p[max(len(p)-maxLogHeld, 0):]
	over := max(e.held.Len()+len(kept)-maxLogHeld, 0)
	e.held.Next(over)
	e.cut = e.cut || over > 0 || len(kept) < len(p)
	e.held.Write(kept)
	return len(p), nil
}

// text is the log, without what is left of the line the cut went through, which is no line of
// it, unless that is all there is.
func (e *logEnd) text() string {
	text := strings.TrimRight(e.held.String(), "\n")
	if _, whole, ok := strings.Cut(text, "\n"); e.cut && ok {
		return whole
	}
	return text
}

// suggestPods completes a pod with those of the namespace given.
func suggestPods(ctx context.Context, req plugin.Request) []string {
	return suggestObjects(ctx, req, "pods")
}

// suggestObjects completes the name of an object of a resource, narrowed to the namespace when
// one is given. The box of the name comes before the one of the namespace, so without one it is
// those of every namespace with where each is beside it, as suggestProvisionedAccounts does, and
// it is as silent on any failure.
func suggestObjects(ctx context.Context, req plugin.Request, resource string) []string {
	s := selection{
		Context:   strings.TrimSpace(req.String("context")),
		Namespace: strings.TrimSpace(req.String("namespace")),
		sf:        req.Surface(),
	}
	if checkName("context", s.Context) != nil || checkName("namespace", s.Namespace) != nil {
		return nil
	}
	s.AllNS = s.Namespace == ""
	var out list[struct {
		Metadata meta `json:"metadata"`
	}]
	if verr := getJSON(ctx, s, resource, &out); verr != nil {
		return nil
	}
	names := make([]string, 0, len(out.Items))
	for _, item := range out.Items {
		if s.AllNS {
			names = append(names, item.Metadata.Name+"\t"+item.Metadata.Namespace)
		} else {
			names = append(names, item.Metadata.Name)
		}
	}
	sort.Strings(names)
	return names
}
