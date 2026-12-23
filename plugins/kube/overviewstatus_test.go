package main

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

func statusesOf(pairs []view.Pair) map[string]string {
	out := map[string]string{}
	for _, p := range pairs {
		out[p.Key] = p.Status
	}
	return out
}

// A row is graded by the worst thing it says and not by the word its text begins
// with, which is a count, a context's name, or the cluster's own sentence.
func TestEveryRowOfTheTileDeclaresHowItStands(t *testing.T) {
	anUnwellCluster(t)
	got := statusesOf(compactOf(t, map[string]any{}))
	for key, want := range map[string]string{
		"status": "fail", "nodes": "fail", "pods": "fail", "deployments": "fail", "certs": "fail", "quotas": "warn",
		"pod slots": view.StatusPlain, "context": view.StatusPlain,
	} {
		if got[key] != want {
			t.Errorf("%s is graded %q, want %q", key, got[key], want)
		}
	}

	aHealthyCluster(t)
	for key, status := range statusesOf(compactOf(t, map[string]any{})) {
		want := view.StatusPlain
		if key == view.StatusKey {
			want = "ok"
		}
		if status != want {
			t.Errorf("%s of a healthy cluster is graded %q, want %q", key, status, want)
		}
	}
}

// A context named like a verdict is a name.
func TestAContextNamedLikeAVerdictHasNoColour(t *testing.T) {
	c := aHealthyCluster(t)
	c.currentContext("failover", "")
	for name, pairs := range map[string][]view.Pair{
		"the tile": compactOf(t, map[string]any{}),
		"the page": detailOf(t, nil).Items[0].View.(view.KeyValue).Pairs,
	} {
		if got := statusesOf(pairs)["context"]; got != view.StatusPlain {
			t.Errorf("%s: the context is graded %q", name, got)
		}
	}
}

// The nodes belong to the cluster and the TLS Secrets to nobody's read-only role
// (Kubernetes' own `view` leaves both out), so a credential refused them is the
// ordinary one: what is missing is said, on its row and in the verdict, and is no
// trouble of the cluster's. What such a credential does read is, when it is refused.
func TestARefusalAnOrdinaryCredentialGetsIsSaidAndNotGraded(t *testing.T) {
	forbidden := func(resource string) string {
		return `Error from server (Forbidden): ` + resource + ` is forbidden: User "u" cannot list resource "` + resource + `" in API group "" at the cluster scope`
	}
	for _, tc := range []struct{ resource, stderr, key, status, grade string }{
		{"nodes", forbidden("nodes"), "nodes", "ok — nodes could not be read", view.StatusPlain},
		{"secrets", forbidden("secrets"), "certs", "ok — certs could not be read", view.StatusPlain},
		{"pods", forbidden("pods"), "pods", "warn — pods could not be read", "warn"},
		{"deployments", forbidden("deployments"), "deployments", "warn — deployments could not be read", "warn"},
		// Not a refusal: the read that is allowed did not come back.
		{"nodes", `Error from server (InternalError): etcdserver: request timed out`, "nodes", "warn — nodes could not be read", "warn"},
	} {
		t.Run(tc.resource+" "+tc.grade, func(t *testing.T) {
			c := aHealthyCluster(t)
			scriptRefusing(t, c, tc.resource, tc.stderr)
			pairs := compactOf(t, map[string]any{})
			if got := rowsOf(pairs)["status"]; got != tc.status {
				t.Errorf("status = %q, want %q", got, tc.status)
			}
			if got := rowsOf(pairs)[tc.key]; !strings.HasPrefix(got, "could not be read — ") {
				t.Errorf("%s = %q, want the refusal said", tc.key, got)
			}
			if got := statusesOf(pairs)[tc.key]; got != tc.grade {
				t.Errorf("%s is graded %q, want %q", tc.key, got, tc.grade)
			}
		})
	}
}

// What was read and is wrong says more than what could not be read.
func TestTroubleThatWasReadComesBeforeWhatWasNot(t *testing.T) {
	c := aHealthyCluster(t)
	c.list(t, "deployments", depFx(t, "apps", "web", 3, 2))
	scriptRefusing(t, c, "pods", `Error from server (Forbidden): pods is forbidden: User "u" cannot list resource "pods"`)
	if got, want := rowsOf(compactOf(t, map[string]any{}))["status"], "warn — 1 deployment short +1"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// A page that says what a cluster that did not answer said has one trouble, and the
// advice under it is no second one.
func TestAClusterThatDoesNotAnswerIsGradedAsOneTrouble(t *testing.T) {
	refusingKubectl(t, "Unable to connect to the server: dial tcp 10.0.0.1:6443: i/o timeout")
	got := statusesOf(compactOf(t, map[string]any{}))
	for key, want := range map[string]string{
		"status": "fail", "cluster": "fail", "what to check": view.StatusPlain, "context": view.StatusPlain,
	} {
		if got[key] != want {
			t.Errorf("%s is graded %q, want %q", key, got[key], want)
		}
	}
}

// On the page the count of what is down and the names of it are two lines for one
// trouble, and the names are the one that is graded.
func TestTheDetailedPageGradesTheNamesAndNotTheirCount(t *testing.T) {
	anUnwellCluster(t)
	got := statusesOf(detailOf(t, nil).Items[0].View.(view.KeyValue).Pairs)
	for key, want := range map[string]string{
		"status": "fail", "nodes": view.StatusPlain, "nodes not ready": "fail", "cordoned": view.StatusPlain, "under pressure": "warn",
		"pods": view.StatusPlain, "pods not ready": "fail", "deployments short": "fail", "quotas over 80%": "warn",
		"cert expired": "fail", "cert expiring soon": "warn", "pods over 10 restarts": "warn", "server": view.StatusPlain,
	} {
		if got[key] != want {
			t.Errorf("%s is graded %q, want %q", key, got[key], want)
		}
	}
}

// The counts a program would take the sentences apart for, on the tile and on the
// page, and the share of the pod slots as the one number its line is the sentence
// of, which a tile draws the trend of.
func TestTheOverviewHasItsCountsAsNumbers(t *testing.T) {
	c := anUnwellCluster(t)
	c.list(t, "pods",
		podAged(t, "a", 2*day, unschedulable(noNode, time.Hour)), podAged(t, "b", 9*day, evicted(day)),
		podAged(t, "c", time.Minute, waitingFor("Pending", "ContainerCreating", "")), podFx(t, "apps", "d", "Running", true, 0, "", "n1"))
	want := map[string]float64{
		"nodes": 5, "nodes_not_ready": 1, "pods": 4, "pods_not_ready": 1, "pods_failed": 1, "pods_starting": 1,
		"deployments": 3, "deployments_short": 2, "certs": 3, "certs_expired": 1, "certs_expiring": 1, "quotas_over_80_percent": 2,
		"pod_slots": 330, "pod_slots_used_percent": 100 * 3.0 / 330,
	}
	tile, err := overviewOf(t, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	for name, kv := range map[string]view.KeyValue{"the tile": tile.(view.KeyValue), "the page": detailOf(t, nil).Items[0].View.(view.KeyValue)} {
		for number, n := range want {
			if got, ok := kv.Numbers[number]; !ok || got != n {
				t.Errorf("%s: %s = %v (%v), want %v", name, number, got, ok, n)
			}
		}
		if got := pairNamed(t, kv, "pod slots").Figure; got != "pod_slots_used_percent" {
			t.Errorf("%s: the figure of the pod slots is %q", name, got)
		}
	}
}

// A number that was not read is not zero.
func TestWhatCouldNotBeReadHasNoNumber(t *testing.T) {
	c := aHealthyCluster(t)
	scriptRefusing(t, c, "nodes", `Error from server (Forbidden): nodes is forbidden: User "u" cannot list resource "nodes"`)
	v, err := overviewOf(t, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	for _, name := range []string{"nodes", "nodes_not_ready", "pod_slots", "pod_slots_used_percent"} {
		if n, ok := kv.Numbers[name]; ok {
			t.Errorf("%s = %v of nodes nobody read", name, n)
		}
	}
	if kv.Numbers["pods"] != 3 {
		t.Errorf("pods = %v, want the three that were read", kv.Numbers["pods"])
	}
	if got := pairNamed(t, kv, "pod slots").Figure; got != "" {
		t.Errorf("a line with no number names the figure %q", got)
	}
}
