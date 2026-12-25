package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, the ones a program keys the row on, and the ones a line too short gives
// up, first to go first.
type hints struct{ title, ids, spare string }

func hintsOf(t view.Table) hints {
	var ids, spare []string
	for _, c := range t.Columns {
		if c.Role == view.RoleID {
			ids = append(ids, c.Name)
		}
	}
	for _, i := range t.DropOrder() {
		spare = append(spare, t.Columns[i].Name)
	}
	return hints{t.Columns[t.TitleColumn()].Name, strings.Join(ids, ", "), strings.Join(spare, ", ")}
}

// A client and a node are keyed on an id and read by their address, and a slow
// command by what it was. How long it took, how long a client has been idle, and
// what says that a node or a link is not well are never given up. A node its
// cluster has lost the address of is ":0", as every other such one is, and
// CLUSTER FORGET takes its id: a table with one is named by the ids.
func TestARowIsNamedByWhatItIsAndNotByItsID(t *testing.T) {
	srv := newFakeServer(t, map[string]string{"SLOWLOG GET 26": array()})
	slow, err := run(t, "redis.slowlog", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		table view.Table
		want  hints
	}{
		"slow commands": {slow.(view.Table), hints{"Command", "ID", "Client"}},
		"clients":       {clientTable(""), hints{"Address", "ID", "DB, Age"}},
		"cluster nodes": {nodesTable("07c37dfe 10.0.0.4:6379@16379 myself,master - 0 0 1 connected 0-5460", nil),
			hints{"Address", "ID", "Offset, Slots, Replica of"}},
		"cluster nodes, one with no address": {nodesTable("07c37dfe 10.0.0.4:6379@16379 myself,master - 0 0 1 connected 0-5460\n"+
			"17c37dfe :0@0 slave,fail,noaddr 07c37dfe 0 1426238317239 4 disconnected", nil),
			hints{"ID", "", "Offset, Slots, Replica of"}},
	} {
		if got := hintsOf(tc.table); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}

// A primary says it is one on every row, one a replica. A replica says it once,
// and it is what tells its reader which end of the link the row is about.
func TestALinkIsNamedByItsPeerAndAReplicaKeepsItsRole(t *testing.T) {
	for name, tc := range map[string]struct {
		info string
		want hints
	}{
		"a primary": {infoPrimaryThreeReplicas, hints{title: "Peer", spare: "Offset, Role"}},
		"a replica": {infoReplicaUp, hints{title: "Peer", spare: "Offset"}},
	} {
		if got := hintsOf(replicationTable(parseInfo(tc.info))); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}
