package main

import (
	"strings"
	"testing"

	"go.etcd.io/etcd/api/v3/etcdserverpb"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, the ones a program keys the row on, and the ones a line too short gives
// up, first to go first.
type hints struct{ title, ids, spare string }

func hintsOf(tbl view.Table) hints {
	var ids, spare []string
	for _, c := range tbl.Columns {
		if c.Role == view.RoleID {
			ids = append(ids, c.Name)
		}
	}
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	return hints{tbl.Columns[tbl.TitleColumn()].Name, strings.Join(ids, ", "), strings.Join(spare, ", ")}
}

// A member is known by its name; its id is what etcdctl takes. A line too short
// for the eleven columns of the overview keeps the name, the role, how far
// behind it is and its health, which are what the raft figures add up to. One
// that has been added and has not joined has no name yet, those started without
// --name are all called default, and the id is what removes any of them: a table
// with such a row is named by the ids, and keeps them.
func TestAMemberIsNamedByItsNameAndNotItsIDUnlessTheNameIsNotItsOwn(t *testing.T) {
	named := &etcdserverpb.Member{ID: 0x8e9e05c52164694d, Name: "default"}
	alike := &etcdserverpb.Member{ID: 0x91bc3c398fb3c146, Name: "default"}
	joining := &etcdserverpb.Member{ID: 0xfd422379fda50e48}
	figures := "Revision, Applied, Index, Term, Version, DB"
	for what, tc := range map[string]struct {
		table view.Table
		want  hints
	}{
		"the overview": {membersTable([]memberRow{{id: named.ID, name: named.Name}}, leaderView{}),
			hints{"Name", "Member", figures}},
		"the overview, one joining": {membersTable([]memberRow{{id: named.ID, name: named.Name}, {id: joining.ID}}, leaderView{}),
			hints{"Member", "", figures}},
		"the overview, two of one name": {membersTable([]memberRow{{id: named.ID, name: named.Name}, {id: alike.ID, name: alike.Name}}, leaderView{}),
			hints{"Member", "", figures}},
		"the listing": {memberListTable([]*etcdserverpb.Member{named}), hints{"Name", "ID", "Peer URLs"}},
		"the listing, one joining": {memberListTable([]*etcdserverpb.Member{named, joining}),
			hints{"ID", "", "Peer URLs"}},
		"the listing, two of one name": {memberListTable([]*etcdserverpb.Member{named, alike}),
			hints{"ID", "", "Peer URLs"}},
	} {
		if got := hintsOf(tc.table); got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", what, got, tc.want)
		}
	}
}

// The lease beside a key is the key's lease and not the key: declared as an id,
// it would stand for the row, and many keys share one.
func TestALeaseIsNoOtherRowsID(t *testing.T) {
	if got, want := hintsOf(kvListTable(nil, 10, plugin.SurfaceCLI)), (hints{title: "Key"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// What the list says of a member is graded, but for "started": the list says so of
// one that once joined, whether or not it is up.
func TestTheMemberListGradesWhatItSaysOfAMember(t *testing.T) {
	table := memberListTable([]*etcdserverpb.Member{{ID: 1, Name: "a"}, {ID: 2}, {ID: 3, Name: "c", IsLearner: true}})
	col := len(table.Columns) - 1
	for i, want := range []view.Grade{view.GradePlain, view.GradeWarn, view.GradeRunning} {
		if got := table.Declared(i, col); got != want {
			t.Errorf("%q is graded %q, want %q", table.Rows[i][col], got, want)
		}
	}
}
