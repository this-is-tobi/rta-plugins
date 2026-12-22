package main

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, and the ones a line too short gives up, first to go first.
type hints struct{ title, spare string }

func hintsOf(tbl view.Table) hints {
	var spare []string
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	return hints{title: tbl.Columns[tbl.TitleColumn()].Name, spare: strings.Join(spare, ", ")}
}

// A peer's raft figures say how consensus is going to whoever compares them,
// and its health says it to everybody. Its label is already the host of its
// address. So a line too short keeps the peer, its role and its health.
func TestAPeerKeepsItsNameItsRoleAndItsHealth(t *testing.T) {
	got := hintsOf(peersTable(stateOf(t, fxClusterFollower), time.Now()))
	if want := (hints{title: "Peer", spare: "Commit, Term, Pending, URI, Version"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// A collection that is not green, one that is not indexed and one that is
// missing a replica all say so in a column of their own, and none of those is
// given up. The number of segments says nothing is wrong with any of them.
func TestACollectionGivesUpOnlyItsSegments(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{"/collections": envelope(`{"collections":[]}`)})
	tbl, verr := collectionTable(t.Context(), reqAt(t, f, "qdrant.collection.list", map[string]any{}))
	if verr != nil {
		t.Fatal(verr)
	}
	if got, want := hintsOf(tbl), (hints{title: "Collection", spare: "Segments"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
