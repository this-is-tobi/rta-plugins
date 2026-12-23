package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Why a pod is not serving, and since when, from what the pod itself says: the two
// questions after its name, and each was a `kubectl describe` away.

const (
	podUnschedulable = "Unschedulable"
	podCrashLoop     = "CrashLoopBackOff"
)

func podConditionOf(p podItem, kind string) (podCondition, bool) {
	i := slices.IndexFunc(p.Status.Conditions, func(c podCondition) bool { return c.Type == kind })
	if i < 0 {
		return podCondition{}, false
	}
	return p.Status.Conditions[i], true
}

// noNodeFits is a pod the scheduler tried to place and could not, which kubectl's
// status calls Pending like one it has not come to yet.
func noNodeFits(p podItem) (podCondition, bool) {
	c, ok := podConditionOf(p, "PodScheduled")
	return c, ok && c.Status == "False" && c.Reason == podUnschedulable
}

// notReadyReason is the word a pod that is not serving is grouped under: the
// reason its status gives, the scheduler's for one that fits no node, and NotReady
// for a pod that is Running with a container that is not, whose status says only
// Running.
func notReadyReason(p podItem) string {
	status := viewOf(p).status
	if _, stuck := noNodeFits(p); stuck && status == "Pending" {
		return podUnschedulable
	}
	if status == "" || status == "Running" {
		return "NotReady"
	}
	return status
}

// downSince is since when a pod has not been serving: when it was to be gone, when
// the scheduler gave up on it, or when it last stopped being ready. Zero when it
// does not say.
//
// Of a crash loop that gets as far as ready between two crashes it is the last
// crash, which the restarts beside it say is not the first.
func downSince(p podItem) time.Time {
	if stuckDeleting(p) {
		return *p.Metadata.DeletionTimestamp
	}
	if c, stuck := noNodeFits(p); stuck {
		return c.LastTransitionTime
	}
	if c, ok := podConditionOf(p, "Ready"); ok && c.Status != "True" {
		return c.LastTransitionTime
	}
	return time.Time{}
}

// whyOf is the reason in a sentence, or nothing for a pod that gives none.
//
// It is the cluster's own text and never a program's. The kubelet keeps the end of
// what a container printed in the message of its termination, and that is whatever
// the program wrote, the settings it was started with included: it is not decoded
// (state), and what is said of a container that ended is its code and the runtime's
// word for it.
func whyOf(p podItem, now time.Time) string {
	st := p.Status
	switch {
	case stuckDeleting(p):
		if f := p.Metadata.Finalizers; len(f) > 0 {
			return oneLine("waits on the " + plural(len(f), "finalizer ", "finalizers ") + truncate(f, 3))
		}
		return "its node has not said it stopped"
	case st.Reason == podNodeLost && st.Message == "":
		return "its node stopped reporting"
	case st.Message != "":
		return oneLine(st.Message)
	}
	if c, stuck := noNodeFits(p); stuck {
		return oneLine(c.Message)
	}
	for _, c := range slices.Concat(st.InitContainerStatuses, st.ContainerStatuses) {
		if why := containerWhy(c, now); why != "" {
			if len(p.Spec.Containers)+len(p.Spec.InitContainers) > 1 {
				why = c.Name + ": " + why
			}
			return oneLine(why)
		}
	}
	c, _ := podConditionOf(p, "Ready")
	return oneLine(c.Message)
}

// containerWhy is what holds one container back, or nothing for one that is
// running, that ended well, or that only waits its turn.
func containerWhy(c containerStatus, now time.Time) string {
	waiting, ended, last := c.State.Waiting, c.State.Terminated, c.LastState.Terminated
	switch {
	case waiting != nil && waiting.Reason == podCrashLoop && last != nil:
		// The kubelet's message says how long it waits, and not why it has to.
		return joinWhen("last "+last.words(), last.FinishedAt, now)
	case waiting != nil:
		return waiting.Message
	case ended != nil && ended.ExitCode != 0:
		return ended.words()
	}
	return ""
}

func joinWhen(what string, at, now time.Time) string {
	if at.IsZero() {
		return what
	}
	return what + ", " + format.RelativeAt(at, now)
}

// words is how a container ended: its exit code, and the runtime's word where it
// says more than that there was an error.
func (t termination) words() string {
	out := fmt.Sprintf("exit %d", t.ExitCode)
	if t.Reason != "" && t.Reason != "Error" {
		out += " " + t.Reason
	}
	return out
}

// podTrouble is the pods a page explains, where podTable is the ones it lists: why
// each is as it is and since when, in place of its age. grade is what the page makes
// of all of them, which the word of each does not say: an eviction of last month is
// red by its word.
func podTrouble(pods []podItem, grade string, now time.Time) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "namespace"},
		{Name: "pod", Role: view.RoleTitle},
		{Name: "status", Kind: view.KindStatus},
		{Name: "since", Kind: view.KindDuration},
		// The end of the reason is as often the half that says what to do: which of
		// the nodes have no room and for what, which image was not found.
		{Name: "why", Whole: true},
		{Name: "restarts", Kind: view.KindNumber, Priority: 1},
		{Name: "ready", Priority: 3},
		{Name: "node", Priority: 2},
	}}
	for _, p := range pods {
		h, reason := healthOf(p), notReadyReason(p)
		word := grade
		if grade != view.StatusPlain {
			word = grade + " " + stateWord(reason)
		}
		since := downSince(p)
		if finished(p.Status.Phase) {
			since = endedAt(p)
		}
		t.Add(view.Plain(p.Metadata.Namespace), view.Plain(p.Metadata.Name), view.Status(reason, word), ageCell(since),
			view.Plain(whyOf(p, now)), view.Plain(fmt.Sprintf("%d", h.restarts)), view.Plain(h.ready), view.Plain(p.Spec.NodeName))
	}
	t.Total = len(t.Rows)
	return t
}

// stateWord is the state a pod's status names, in the one lower-case word a program
// compares.
func stateWord(status string) string {
	word := podStatusCell(status).Value
	if word == "" {
		word, _, _ = strings.Cut(strings.ToLower(status), ":")
	}
	if strings.Trim(word, "abcdefghijklmnopqrstuvwxyz") != "" {
		return "other"
	}
	return word
}
