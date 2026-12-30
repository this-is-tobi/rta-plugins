package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// restartKinds are the workloads that have a rollout to restart, by the word kubectl takes for
// one. A ReplicaSet and a Job have none, and a pod is replaced by what owns it.
var restartKinds = []string{"deployment", "statefulset", "daemonset"}

func rolloutRestartCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "kube.rollout.restart",
		Summary:  "Replace the pods of one Deployment, StatefulSet or DaemonSet by its own rolling update",
		Keywords: []string{"redeploy", "bounce", "reload", "recreate"},
		Examples: []plugin.Example{
			{Title: "replace the pods of a deployment", Inputs: map[string]any{"name": "web", "namespace": "production"}},
			{Title: "replace those of a statefulset", Inputs: map[string]any{"name": "queue", "namespace": "production", "kind": "statefulset"}},
		},
		Description: "What `kubectl rollout restart` does: the workload is marked, and its controller replaces the " +
			"pods as its own update strategy says to, from the template it already has. Nothing else about it " +
			"changes, its image included. A Deployment whose strategy is Recreate stops every pod before a new " +
			"one starts, and the dry run says so.\n\n" +
			"It answers when the rollout begins and does not wait for its end: the receipt names the call that " +
			"shows how far it is. Refused where no pod would be replaced: a Deployment that is paused, a " +
			"workload that updates a pod only once it is deleted (OnDelete), a StatefulSet whose partition " +
			"covers every replica. A workload of 0 replicas is left as it is, and the answer says so.\n\n" +
			"An agent needs a grant naming the namespace: one workload's name often stands in a staging and a " +
			"production namespace of the same cluster.",
		Agent: "Replaces the pods of one workload, by `name` and `namespace`, as its own update strategy says to. " +
			"`kind` is deployment when omitted. Not idempotent: each call replaces every pod again. Answers " +
			"when the rollout begins; the receipt names the call that shows its progress. Needs a grant naming " +
			"the namespace.",
		// Write and not Destructive: the pods that go are replaced by the same ones, and what is
		// lost is what a pod may lose at any time, its memory and its own disk.
		Safety: plugin.Write,
		// Not Idempotent, as docker.container.restart is not: a client may repeat a call marked
		// so freely, and here each one replaces every pod again.
		Idempotent: false,
		NeedsGrant: true,
		// The namespace, where cnpg.backup.request took the name of its cluster and accepted that
		// it does not tell two namespaces apart. A backup of the wrong one is a backup too many. A
		// restart of the wrong one is production's connections dropped by a grant somebody gave
		// for staging, and `web` in both is how a cluster with both is laid out. What it costs is
		// that the grant covers the other workloads beside the one it was given for.
		Scope: "namespace",
		Flash: true,
		Run:   runRolloutRestart,
	},
		plugin.Field{Name: "name", Type: plugin.String, Required: true, Positional: true,
			Help: "the workload whose pods to replace",
			// Live for nsFields' reason: a cluster read answers a press, not a keystroke.
			Live: true, Suggest: suggestRestartable},
		oneNamespaceField("namespace the workload is in"),
		plugin.Field{Name: "kind", Type: plugin.String, Default: restartKinds[0], Options: restartKinds,
			Help: "what the workload is"},
	)
}

// restartable is what a restart is decided and described by: how many pods the workload has, and
// how it replaces them.
type restartable struct {
	Spec struct {
		Replicas *int `json:"replicas"`
		Paused   bool `json:"paused"`
		// A Deployment calls it one thing and the two others another.
		Strategy       updateStrategy `json:"strategy"`
		UpdateStrategy updateStrategy `json:"updateStrategy"`
	} `json:"spec"`
	Status struct {
		ReadyReplicas int `json:"readyReplicas"`
		// A DaemonSet asks for no number of replicas: it has the nodes it is to run on.
		DesiredNumberScheduled int `json:"desiredNumberScheduled"`
		NumberReady            int `json:"numberReady"`
	} `json:"status"`
}

type updateStrategy struct {
	Type          string `json:"type"`
	RollingUpdate struct {
		MaxUnavailable countOrShare `json:"maxUnavailable"`
		MaxSurge       countOrShare `json:"maxSurge"`
		Partition      int          `json:"partition"`
	} `json:"rollingUpdate"`
}

// countOrShare is a number of pods or a percentage of them, as the API writes either: 1, "25%".
type countOrShare string

func (c *countOrShare) UnmarshalJSON(raw []byte) error {
	var share string
	if json.Unmarshal(raw, &share) != nil {
		share = string(raw)
	}
	*c = countOrShare(share)
	return nil
}

// restartCall is one call of kube.rollout.restart, its names checked, and the workload it found.
type restartCall struct {
	selection
	kind, name string
	found      restartable
}

// words is the workload as a sentence names it.
func (c restartCall) words() string { return c.kind + " " + c.Namespace + "/" + c.name }

// object is the workload as kubectl takes it.
func (c restartCall) object() string { return c.kind + "/" + c.name }

func (c restartCall) pods() (ready, desired int) {
	switch {
	case c.kind == "daemonset":
		return c.found.Status.NumberReady, c.found.Status.DesiredNumberScheduled
	case c.found.Spec.Replicas == nil:
		return c.found.Status.ReadyReplicas, 1
	}
	return c.found.Status.ReadyReplicas, *c.found.Spec.Replicas
}

func (c restartCall) strategy() updateStrategy {
	if c.kind == "deployment" {
		return c.found.Spec.Strategy
	}
	return c.found.Spec.UpdateStrategy
}

func restartCallOf(req plugin.Request) (restartCall, *view.Error) {
	s, verr := oneNamespaceOf(req)
	if verr != nil {
		return restartCall{}, verr
	}
	c := restartCall{selection: s, kind: req.String("kind")}
	// The host holds the call to the options too. This one goes in front of the name in what
	// kubectl is given, where it says what is acted on and may not open with a dash.
	if !slices.Contains(restartKinds, c.kind) {
		return restartCall{}, view.Errorf("kube.rollout.kind", "%q is no workload with a rollout to restart", c.kind).
			WithHint("one of " + format.Or(restartKinds)).WithInput("kind")
	}
	c.name, verr = objectName(req, "name", c.kind)
	return c, verr
}

func runRolloutRestart(ctx context.Context, req plugin.Request) (view.View, error) {
	c, verr := restartCallOf(req)
	if verr != nil {
		return nil, verr
	}
	if c.selection, verr = onOneCluster(ctx, req, c.selection); verr != nil {
		return nil, verr
	}
	if verr := getJSON(ctx, c.selection, c.object(), &c.found); verr != nil {
		return nil, c.unread(verr)
	}
	ready, desired := c.pods()
	if desired == 0 {
		return view.Text{Body: c.words() + " has no pod to replace: it asks for none, and was left as it is"}, nil
	}
	if verr := c.idle(desired); verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would replace the pods of %s on %s, %d/%d ready: %s",
			c.words(), c.cluster(), ready, desired, c.how(desired))}, nil
	}
	if _, verr := run(ctx, c.sf, c.args("rollout", "restart", c.object())...); verr != nil {
		return nil, c.unwritten(verr)
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "restarted", Value: c.words()},
		{Key: "on", Value: c.cluster()},
		{Key: "pods", Value: fmt.Sprintf("%d/%d ready before it", ready, desired)},
		{Key: "how", Value: c.how(desired)},
		{Key: "watch it", Value: c.progress()},
	}}, nil
}

// idle refuses a restart that would replace no pod. kubectl refuses the first of them, and takes
// the two others with "restarted", which is then true of nothing: the workload is marked, its
// pods are the ones it had, and the reader waits for what is not coming.
func (c restartCall) idle(desired int) *view.Error {
	strategy := c.strategy()
	switch partition := strategy.RollingUpdate.Partition; {
	case c.found.Spec.Paused:
		return view.Errorf("kube.rollout.paused", "%s is paused, and replaces no pod until it is resumed", c.words()).
			WithHint("`" + c.kubectlLine("rollout", "resume", c.object(), "--namespace="+c.Namespace) +
				"` resumes it, and rolls out what was changed since it was paused: whoever paused it knows whether that may go")
	case strategy.Type == "OnDelete":
		return view.Errorf("kube.rollout.ondelete", "%s replaces a pod only once it is deleted (its strategy is OnDelete), so a restart replaces none",
			c.words()).
			WithHint("delete its pods with kubectl, one at a time: each comes back from the template the workload has now")
	case partition >= desired:
		return view.Errorf("kube.rollout.partition", "%s holds the first %s back from an update and has %s, so a restart replaces none",
			c.words(), format.CountOf(partition, "pod"), format.CountOf(desired, "pod")).
			WithHint("that is `spec.updateStrategy.rollingUpdate.partition`, which is lowered where the workload is declared")
	}
	return nil
}

// how is the way the pods are replaced, in the words of the update strategy the workload has.
func (c restartCall) how(desired int) string {
	strategy := c.strategy()
	switch strategy.Type {
	case "Recreate":
		return "every one of them stops before a new one starts (Recreate)"
	case onDelete:
		return "each once it is deleted (OnDelete)"
	}
	rolling, details := strategy.RollingUpdate, []string{"RollingUpdate"}
	for _, bound := range []struct {
		name  string
		value countOrShare
	}{{"maxUnavailable", rolling.MaxUnavailable}, {"maxSurge", rolling.MaxSurge}} {
		if bound.value != "" {
			details = append(details, bound.name+" "+plugin.ListedName(string(bound.value)))
		}
	}
	pace := "a few at a time"
	if c.kind == "statefulset" && rolling.MaxUnavailable == "" {
		pace = "one at a time, from the last"
	}
	if rolling.Partition > 0 {
		details = append(details, fmt.Sprintf("partition %d", rolling.Partition))
		pace = fmt.Sprintf("only the last %d of them, %s", desired-rolling.Partition, pace)
		if rolling.Partition >= desired {
			pace = "none of them"
		}
	}
	return pace + " (" + strings.Join(details, ", ") + ")"
}

// progress is the call that shows how far the rollout is.
func (c restartCall) progress() string {
	args := append([]plugin.Arg{{Name: "name", Value: c.name, Positional: true}, {Name: "kind", Value: c.kind},
		{Name: "namespace", Value: c.Namespace}}, c.reach...)
	return "`" + c.sf.Call("kube.workload.show", args...) + "` shows how many of its pods are updated"
}

// unread is the failure of reading the workload, for whoever can act on it.
func (c restartCall) unread(verr *view.Error) *view.Error {
	switch verr.Code {
	case "kube.denied":
		return verr.WithHint(deniedHint(c.selection, verr))
	case "kube.notfound":
		return view.Errorf("kube.rollout.notfound", "no %s named %q in namespace %q", c.kind, c.name, c.Namespace).
			WithHint(callIn(c.selection, "kube.workload.list") + " lists the ones there are, each with the kind that " +
				c.sf.InputName("kind") + " takes").WithInput("name")
	}
	return verr
}

// unwritten is the failure of the restart itself, which is one of two things. The API server
// answered no, and nothing was restarted; or its answer never came or says that it gave up waiting
// for its own store, and the restart may have been taken. Made again it replaces every pod a second
// time, so the reader of that one is told to look first.
//
// What is not known for a no is held to be the other, since there are more ways to lose an answer
// than there are words here to know them by: a time that ran out at either end, a connection that
// was closed on the way.
func (c restartCall) unwritten(verr *view.Error) *view.Error {
	said := verr.Message
	switch {
	// A webhook that did not answer is said with the words of a connection that was refused, and
	// is a no: the API server asks it first and changes nothing without its answer.
	case strings.Contains(said, "failed calling webhook"):
		return view.Errorf("kube.rollout.policy", "the cluster could not ask one of its admission webhooks, so it refused to restart %s: %s",
			c.words(), said).
			WithHint("nothing was restarted: the webhook has to answer before the cluster takes a change, and whoever runs it can tell why it does not")
	case strings.Contains(said, "denied the request"), strings.Contains(said, "denied request"):
		return view.Errorf("kube.rollout.policy", "the cluster's own policy refused to restart %s: %s", c.words(), said).
			WithHint("nothing was restarted: whoever keeps that policy in the cluster knows when it lets a restart through")
	case verr.Code == "kube.denied":
		return verr.WithHint("nothing was restarted — " + deniedHint(c.selection, verr))
	case verr.Code == "kube.failed" && !strings.Contains(said, " is invalid: "), verr.Code == "kube.unreachable", verr.Code == "kube.cancelled":
		return verr.WithHint("that does not say the restart was refused, and it may have been taken: look before asking again — " + c.progress())
	}
	return verr
}

// suggestRestartable completes a workload with those of the kind chosen.
func suggestRestartable(ctx context.Context, req plugin.Request) []string {
	kind := req.String("kind")
	if !slices.Contains(restartKinds, kind) {
		kind = restartKinds[0]
	}
	return suggestObjects(ctx, req, kind+"s")
}
