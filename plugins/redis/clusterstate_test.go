package main

import (
	"fmt"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// clusterReply is CLUSTER INFO as redis.io/docs/latest/commands/cluster-info
// documents it.
func clusterReply(state string, assigned, pfail, fail int) string {
	return bulk(fmt.Sprintf("cluster_state:%s\r\ncluster_slots_assigned:%d\r\ncluster_slots_ok:%d\r\n"+
		"cluster_slots_pfail:%d\r\ncluster_slots_fail:%d\r\ncluster_known_nodes:6\r\ncluster_size:3\r\n",
		state, assigned, assigned-pfail-fail, pfail, fail))
}

func clusterOverview(t *testing.T, reply string) view.KeyValue {
	t.Helper()
	srv := newFakeServer(t, map[string]string{
		"INFO": bulk(healthyInfo(nil, "# Cluster", "cluster_enabled:1")), "SLOWLOG LEN": ":0\r\n", "CLUSTER INFO": reply,
	})
	v, err := run(t, "redis.overview", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.KeyValue)
}

func TestTheClusterThisNodeBelongsToIsGraded(t *testing.T) {
	for name, tc := range map[string]struct {
		reply, row, status string
		grade              view.Grade
	}{
		"healthy": {clusterReply("ok", 16384, 0, 0), "ok, 16384 of 16384 slots, 6 nodes", "ok", ""},
		"a failed primary with no replica": {clusterReply("fail", 16384, 0, 5461),
			"fail — 5461 of 16384 slots failing", "fail — cluster down, 5461 of 16384 slots failing", view.GradeFail},
		"slots nobody serves": {clusterReply("fail", 11000, 0, 0),
			"fail — 5384 of 16384 slots unassigned", "fail — cluster down, 5384 of 16384 slots unassigned", view.GradeFail},
		"the minority side of a partition": {clusterReply("fail", 16384, 10000, 0),
			"fail — this node sees the cluster as down", "fail — cluster down, this node sees the cluster as down", view.GradeFail},
		// cluster-require-full-coverage no: the state stays ok and those slots
		// still refuse their writes.
		"failing slots behind an ok state": {clusterReply("ok", 16384, 0, 5461),
			"fail — 5461 of 16384 slots failing", "fail — cluster down, 5461 of 16384 slots failing", view.GradeFail},
		"a suspicion is not a failure": {clusterReply("ok", 16384, 5461, 0),
			"ok, 16384 of 16384 slots, 6 nodes, 5461 suspected failing", "ok", ""},
	} {
		t.Run(name, func(t *testing.T) {
			kv := clusterOverview(t, tc.reply)
			if got := pairValue(kv, "cluster"); got != tc.row {
				t.Errorf("cluster = %q, want %q", got, tc.row)
			}
			if got := pairValue(kv, "status"); got != tc.status {
				t.Errorf("status = %q, want %q", got, tc.status)
			}
			if tc.grade != "" {
				if gradeOfRow(kv, "cluster") != tc.grade || kv.Pairs[1].Key != "cluster" {
					t.Errorf("want the cluster row first and graded %q: %v", tc.grade, kv.Pairs)
				}
			}
			assertFitsATile(t, kv)
		})
	}
}

func TestAClusterStateTheUserMayNotReadIsSaidAndNotGraded(t *testing.T) {
	kv := clusterOverview(t, "-NOPERM this user has no permissions to run the 'cluster|info' command\r\n")
	if got, want := pairValue(kv, "cluster"), "could not be read — the ACL user may not run CLUSTER INFO"; got != want {
		t.Errorf("cluster = %q, want %q", got, want)
	}
	if got := pairValue(kv, "status"); got != "ok" {
		t.Errorf("status = %q", got)
	}
	if got := gradeOfRow(kv, "cluster"); got != view.GradePlain {
		t.Errorf("cluster is graded %q, want a refusal said without a colour", got)
	}
}

func TestAClusterStateThatFailedOtherwiseIsAWarning(t *testing.T) {
	kv := clusterOverview(t, "-ERR something else\r\n")
	if got := pairValue(kv, "status"); got != "warn — cluster could not be read" {
		t.Errorf("status = %q", got)
	}
}

func TestAServerThatIsNotInAClusterIsNotAskedForOne(t *testing.T) {
	kv, srv := compactOf(t, healthyInfo(nil, "# Cluster", "cluster_enabled:0"), ":0\r\n")
	if pairValue(kv, "cluster") != "" {
		t.Errorf("rows = %v", kv.Pairs)
	}
	for _, c := range srv.seen {
		if c == "CLUSTER INFO" {
			t.Errorf("CLUSTER INFO asked of a standalone server")
		}
	}
}
