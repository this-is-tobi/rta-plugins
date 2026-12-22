package family

import (
	"database/sql/driver"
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

// kept is what a line too short for t still shows of row, whatever its width:
// the cells of the columns that are given up neither for the room nor as an id.
func kept(t view.Table, row []string) string {
	var cells []string
	for i, c := range t.Columns {
		if i == t.TitleColumn() || c.Priority == 0 && c.Role != view.RoleID {
			cells = append(cells, row[i])
		}
	}
	return strings.Join(cells, " | ")
}

// A session has no name but its id, which is what KILL takes: one account runs
// many, several run the same statement, and the server's own threads run none.
// So the id stays and names the row, beside who runs it, how long it has run and
// what it waits for, and what goes is where it came from, its command and its
// database.
func TestASessionKeepsItsIDAndNeverHasABlankForAName(t *testing.T) {
	session := func(id int64, user, command, state, statement string) []driver.Value {
		return []driver.Value{id, []byte(user), []byte("10.0.0.9:51000"), []byte("shop"), []byte(command), int64(730),
			[]byte(state), []byte(statement)}
	}
	rows := [][]driver.Value{
		session(5, "event_scheduler", "Daemon", "Waiting on empty queue", ""),
		session(11, "system user", "Connect", "Waiting for an event from Coordinator", ""),
		session(12, "system user", "Connect", "Waiting for an event from Coordinator", ""),
		session(4210, "checkout", "Query", "Waiting for table metadata lock", "UPDATE orders SET status = 1"),
		session(4211, "checkout", "Query", "Waiting for table metadata lock", "UPDATE orders SET status = 1"),
	}
	for name, withStatements := range map[string]bool{"the activity": true, "the overview": false} {
		v, err := activityView(t.Context(), fakeDB(t, processlistColumns, rows), req(t, "mysql.activity", nil), withStatements, true)
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		if got, want := hintsOf(tbl), (hints{title: "ID", spare: "Host, Command, DB"}); got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
		seen := map[string]bool{}
		for _, row := range tbl.Rows {
			if row[tbl.TitleColumn()] == "" {
				t.Errorf("%s: session %s is named by its %s, which is blank", name, row[0], tbl.Columns[tbl.TitleColumn()].Name)
			}
			line := kept(tbl, row)
			if seen[line] {
				t.Errorf("%s: on a short line two sessions both read %q", name, line)
			}
			seen[line] = true
		}
	}
}

// A channel's two positions are what its lag and its backlog are worked out
// from, and go before the source is cut, and before the status that says why it
// has stopped. A replica is known by its host, and by two ids of which the
// server's is the one its operator gave it. That host is what the replica was
// told to report, often nothing: the server id then names every row.
func TestAReplicationTableKeepsWhatSaysItIsBehind(t *testing.T) {
	gtid, _ := gtidTable(nil)
	for name, tc := range map[string]struct {
		table view.Table
		want  hints
	}{
		"sources":     {sourcesTable(nil), hints{title: "Channel", spare: "Read, Applied"}},
		"transaction": {gtid, hints{title: "Channel", spare: "Mode"}},
		"replicas": {hostsTable([]map[string]string{{"host": "db-2", "replica_uuid": "3e11fa47"}}),
			hints{title: "Host", ids: "Server id, UUID"}},
		"replicas with no UUID": {hostsTable([]map[string]string{{"host": "db-2"}}), hints{title: "Host", ids: "Server id"}},
		"replicas, one reporting no host": {hostsTable([]map[string]string{{"host": "db-2"}, {"server_id": "3", "replica_uuid": "4f22fa47"}}),
			hints{title: "Server id", ids: "UUID"}},
	} {
		if got := hintsOf(tc.table); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}
