package main

import (
	"fmt"
	"slices"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
)

// What kube.overview makes of a pod that is not serving. kubectl has a word for
// its state and healthOf a yes or no, and neither says whether anybody has to look:
// every rollout has pods that are not ready yet, and a pod that ended weeks ago is
// not an outage, and both of them made the page of a cluster with nothing wrong a
// failure.

// standing is a pod's place on the page.
type standing int

const (
	// podFine is serving, finished, or leaving inside the time it was given to.
	podFine standing = iota
	// podStarting is not serving yet, and is too young for that to mean anything.
	podStarting
	// podGated is held back by a scheduling gate, which somebody set on purpose and
	// a controller lifts: a queue that admits a job when there is room for it.
	podGated
	// podFailed ended and will not be started again. It serves nothing and holds
	// nothing: something went wrong at a time, and what is left is to read why and
	// to remove it.
	podFailed
	// podDown is meant to be serving and is not.
	podDown
)

// startingFor is how long a pod has to become ready before not being ready is a
// fault. It is what kubernetes-mixin's KubePodNotReady waits, and
// KubePodCrashLooping and KubeDeploymentReplicasMismatch with it: long enough for an
// image to be pulled, a node to be added and a dependency to come up. Until then the
// page says how many there are and what they are waiting for, and grades nothing.
const startingFor = 15 * time.Minute

// standingOf reads a pod's place at now. The age is the pod's own: one that has
// served for a month and stopped a minute ago is down, and says since when.
func standingOf(p podItem, now time.Time) standing {
	switch phase := p.Status.Phase; {
	case healthOf(p).healthy:
		return podFine
	case p.Status.Reason == podNodeLost, stuckDeleting(p), phase == "Unknown":
		return podDown
	case phase == "Failed":
		return podFailed
	case p.Metadata.DeletionTimestamp != nil:
		return podFine
	case gated(p):
		return podGated
	case !p.Metadata.CreationTimestamp.IsZero() && now.Sub(p.Metadata.CreationTimestamp) < startingFor:
		return podStarting
	}
	return podDown
}

func gated(p podItem) bool {
	return slices.ContainsFunc(p.Status.Conditions, func(c podCondition) bool {
		return c.Type == "PodScheduled" && c.Reason == podSchedulingGated
	})
}

// endedAt is when a pod in phase Failed ended: when the last of its containers did,
// or the last its conditions changed for one the kubelet evicted before it had any.
// Zero when it says neither.
func endedAt(p podItem) time.Time {
	var last time.Time
	latest := func(t time.Time) {
		if t.After(last) {
			last = t
		}
	}
	for _, c := range slices.Concat(p.Status.InitContainerStatuses, p.Status.ContainerStatuses) {
		if c.State.Terminated != nil {
			latest(c.State.Terminated.FinishedAt)
		}
	}
	if last.IsZero() {
		for _, c := range p.Status.Conditions {
			latest(c.LastTransitionTime)
		}
	}
	return last
}

// endedWords is how long ago a failed pod ended, or its age for one that does not
// say when it did, which is the most it can be.
func endedWords(p podItem, now time.Time) string {
	if t := endedAt(p); !t.IsZero() {
		return format.RelativeAt(t, now)
	}
	if t := p.Metadata.CreationTimestamp; !t.IsZero() {
		return age(t) + " old"
	}
	return ""
}

// lastEnded is the order failed pods are named in, the one that ended last first:
// it is the one that may still be going on.
func lastEnded(a, b podItem) int {
	at := func(p podItem) time.Time {
		if t := endedAt(p); !t.IsZero() {
			return t
		}
		return p.Metadata.CreationTimestamp
	}
	return at(b).Compare(at(a))
}

// failedWords is the pods left over from a failure, counted, with how long ago the
// last of them ended: "1 failed 41d ago", "3 failed, last 2h ago".
func (p *overviewPage) failedWords() string {
	switch n := len(p.failed); n {
	case 0:
		return ""
	case 1:
		return joinWords("1 failed", endedWords(p.failed[0], p.now))
	default:
		return joinWords(fmt.Sprintf("%d failed, last", n), endedWords(p.failed[0], p.now))
	}
}

func joinWords(a, b string) string {
	if b == "" {
		return a
	}
	return a + " " + b
}
