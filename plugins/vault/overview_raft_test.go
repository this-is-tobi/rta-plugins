package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// serverSeen is a server as autopilot answers it, from the sample of
// https://developer.hashicorp.com/vault/api-docs/system/storage/raftautopilot#get-cluster-state.
// stable_since is when its health last changed, whichever way.
func serverSeen(name, status string, stable time.Duration, changed map[string]any) map[string]any {
	server := map[string]any{
		"address": "127.0.0.1:8201", "healthy": true, "id": name, "last_contact": "1.514s", "last_index": 459, "last_term": 3,
		"name": name, "node_status": "alive", "node_type": "voter", "status": status, "version": "1.17.3",
		"stable_since": time.Now().Add(-stable).Format(time.RFC3339Nano),
	}
	for k, v := range changed {
		server[k] = v
	}
	return server
}

func raftOf(t *testing.T, healthy bool, tolerates int, servers ...map[string]any) string {
	t.Helper()
	byID := map[string]any{}
	for _, s := range servers {
		byID[s["id"].(string)] = s
	}
	body, err := json.Marshal(map[string]any{"data": map[string]any{
		"healthy": healthy, "failure_tolerance": tolerates, "leader": "raft1", "servers": byID}})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func raftRoutes(t *testing.T, raft string) map[string]string {
	t.Helper()
	routes := vaultRoutes(t)
	routes["/v1/sys/storage/raft/autopilot/state"] = raft
	return routes
}

var failedServer = map[string]any{"healthy": false, "node_status": "failed", "last_contact": "12m41.2s"}

// Trouble names itself: which server, and since when it is down, on the line a tile
// draws and in the word above it. Two are named without a time, since each has its
// own and the table says them.
func TestARaftThatIsNotHealthySaysWhichServerAndSinceWhen(t *testing.T) {
	leader, second := serverSeen("raft1", "leader", 12*24*time.Hour, map[string]any{"last_contact": "0s"}), serverSeen("raft2", "voter", time.Hour, nil)
	for name, tc := range map[string]struct {
		raft string
		line view.Pair
		warn string
		down float64
	}{
		"healthy": {raftOf(t, true, 1, leader, second, serverSeen("raft3", "voter", time.Minute, nil)),
			view.Pair{Key: "raft", Value: "healthy, tolerates 1 failure"}, "", 0},
		"one down": {raftOf(t, false, 0, leader, second, serverSeen("raft3", "voter", 12*time.Minute, failedServer)),
			view.Pair{Key: "raft", Value: "raft3 not healthy for 12m, tolerates 0 failures", Status: view.GradeWarn},
			"raft: raft3 not healthy for 12m", 1},
		"two down": {raftOf(t, false, 0, leader, serverSeen("raft3", "voter", 12*time.Minute, failedServer), serverSeen("raft2", "voter", time.Hour, failedServer)),
			view.Pair{Key: "raft", Value: "raft2, raft3 not healthy, tolerates 0 failures", Status: view.GradeWarn},
			"raft: raft2, raft3 not healthy", 2},
		"one down since a time that was not told": {raftOf(t, false, 0, leader, serverSeen("raft3", "voter", 0,
			map[string]any{"healthy": false, "stable_since": "0001-01-01T00:00:00Z"})),
			view.Pair{Key: "raft", Value: "raft3 not healthy, tolerates 0 failures", Status: view.GradeWarn},
			"raft: raft3 not healthy", 1},
	} {
		t.Run(name, func(t *testing.T) {
			kv, _ := compactOf(t, raftRoutes(t, tc.raft))
			if got := pairOf(kv, "raft"); got != tc.line {
				t.Errorf("raft = %+v, want %+v", got, tc.line)
			}
			want := view.StatusLine(view.GradeOK, "")
			if tc.warn != "" {
				want = view.StatusLine(view.GradeWarn, tc.warn)
			}
			if got := pairOf(kv, "status"); got != want {
				t.Errorf("status = %+v, want %+v", got, want)
			}
			if got := kv.Numbers["raft_unhealthy_servers"]; got != tc.down {
				t.Errorf("raft_unhealthy_servers = %v, want %v", got, tc.down)
			}
			if _, there := kv.Numbers["raft_failure_tolerance"]; !there {
				t.Errorf("numbers = %v, want the failure tolerance", kv.Numbers)
			}
			assertFitsATile(t, kv)
		})
	}
}

// The servers are the answer the line was read from, so the table costs nothing:
// what is wrong first, then who leads.
func TestTheDetailListsTheRaftServersWorstFirst(t *testing.T) {
	routes := raftRoutes(t, raftOf(t, false, 0,
		serverSeen("raft1", "voter", time.Hour, nil),
		serverSeen("raft2", "leader", 12*24*time.Hour, map[string]any{"last_contact": "0s"}),
		serverSeen("raft3", "voter", 12*time.Minute, failedServer),
		serverSeen("raft4", "non-voter", 3*time.Minute, map[string]any{"healthy": false, "last_contact": "soon", "version": ""}),
	))
	srv, asked := vaultAnswering(t, routes)
	v, err := overviewOf(t, srv, true)
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections)
	if len(page.Items) != 3 || page.Items[1].Key() != "raft" || page.Items[2].Key() != "policies" {
		t.Fatalf("page = %d sections, want the summary, the raft servers and the policies", len(page.Items))
	}
	table := page.Items[1].View.(view.Table)
	var columns []string
	for _, c := range table.Columns {
		columns = append(columns, c.Name)
	}
	if got, want := strings.Join(columns, ","), "Server,Health,Role,Last contact,Version"; got != want {
		t.Errorf("columns = %s, want %s", got, want)
	}
	want := [][]string{
		{"raft3", "not healthy for 12m, failed", "voter", "12m41s", "1.17.3"},
		{"raft4", "not healthy for 3m", "non-voter", "soon", ""},
		{"raft2", "healthy", "leader", "0s", "1.17.3"},
		{"raft1", "healthy", "voter", "1.5s", "1.17.3"},
	}
	if fmt.Sprint(table.Rows) != fmt.Sprint(want) {
		t.Errorf("rows = %q\nwant   %q", table.Rows, want)
	}
	for row, word := range []view.Grade{view.GradeWarn, view.GradeWarn, view.GradeOK, view.GradeOK} {
		if got := table.Grade(row, 1); got != word {
			t.Errorf("health of row %d is graded %q, want %q", row, got, word)
		}
	}
	if got := len(asked()); got != 7 {
		t.Errorf("%d requests, want the detail's seven: the servers are in the answer already read", got)
	}
}

// A raft that was not read, or that has no autopilot to ask, has no table: the line
// says which.
func TestTheDetailHasNoServersToListWhereTheRaftWasNotRead(t *testing.T) {
	routes := vaultRoutes(t)
	routes["/v1/sys/storage/raft/autopilot/state"] = denied
	if page := detailOf(t, routes); len(page.Items) != 2 || page.Items[1].Key() != "policies" {
		t.Errorf("page = %+v, want no raft section", page.Items)
	}
	delete(routes, "/v1/sys/storage/raft/autopilot/state")
	page := detailOf(t, routes)
	if len(page.Items) != 2 {
		t.Errorf("page = %+v, want no raft section", page.Items)
	}
	if got, want := rowOf(page.Items[0].View.(view.KeyValue), "raft"), "autopilot is not available on this Vault"; got != want {
		t.Errorf("raft = %q, want %q", got, want)
	}
}

// A node's id is whatever its configuration says, and one that does not draw as
// itself is drawn quoted, once, in the line and in the table alike.
func TestARaftServerIsNamedAsItIsCalled(t *testing.T) {
	const odd, drawn = "raft\nthree", `"raft\nthree"`
	routes := raftRoutes(t, raftOf(t, false, 0, serverSeen("raft1", "leader", time.Hour, nil), serverSeen(odd, "voter", time.Hour, failedServer)))
	page := detailOf(t, routes)
	if got, want := rowOf(page.Items[0].View.(view.KeyValue), "raft"), drawn+" not healthy for 1h 0m, tolerates 0 failures"; got != want {
		t.Errorf("raft = %q, want %q", got, want)
	}
	table := page.Items[1].View.(view.Table)
	if table.Rows[0][0] != drawn || table.Value(0, 0) != odd {
		t.Errorf("server = %q standing for %q, want %q and %q", table.Rows[0][0], table.Value(0, 0), drawn, odd)
	}
}
