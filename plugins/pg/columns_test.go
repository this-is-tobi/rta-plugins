package main

import (
	"context"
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

// A session has no name but its process id, which is what pg_terminate_backend
// takes: a pool holds twenty that all ran COMMIT last, and to a role without
// pg_read_all_stats every session of another one reads "<insufficient
// privilege>". So the process id stays and names the row, beside who runs it,
// its state and how long it has been in it, and only the application goes.
func TestASessionKeepsItsProcessIDAndWhoRunsIt(t *testing.T) {
	session := func(pid int32, user, state string, seconds any, query string) []any {
		return []any{pid, user, "app", state, seconds, query}
	}
	q := script{{match: "pg_stat_activity", cols: []string{"pid", "usename", "application_name", "state", "seconds", "tail"},
		rows: [][]any{
			session(4713, "checkout", "idle", int32(10), "COMMIT"),
			session(4714, "checkout", "idle", int32(10), "COMMIT"),
			session(4715, "analytics", "not visible to this role", nil, "<insufficient privilege>"),
			session(4716, "backup", "not visible to this role", nil, "<insufficient privilege>"),
		}}}
	for name, withQuery := range map[string]bool{"the activity": true, "the overview": false} {
		v, err := activityView(context.Background(), q, reqFor(t, "pg.activity", nil), withQuery, true)
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		if got, want := hintsOf(tbl), (hints{title: "PID", spare: "Application"}); got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
		seen := map[string]bool{}
		for _, row := range tbl.Rows {
			line := kept(tbl, row)
			if seen[line] {
				t.Errorf("%s: on a short line two sessions both read %q", name, line)
			}
			seen[line] = true
		}
	}
}

// Every table of a schema that was asked for is in it.
func TestATableIsNamedByItsNameAndNotByItsSchema(t *testing.T) {
	q := script{
		{match: "pg_stat_user_tables", cols: []string{"schemaname", "relname", "n", "size"}},
		{match: "pg_namespace", cols: []string{"nspname"}, rows: [][]any{{"app"}}},
	}
	for schema, want := range map[string]hints{
		"":    {title: "Table"},
		"app": {title: "Table", spare: "Schema"},
	} {
		v, err := tableListView(context.Background(), q, reqFor(t, "pg.table.list", map[string]any{"schema": schema}), true)
		if err != nil {
			t.Fatal(err)
		}
		if got := hintsOf(v.(view.Table)); got != want {
			t.Errorf("tables of schema %q: got %+v, want %+v", schema, got, want)
		}
	}
}

// The positions are what a standby's distance and a slot's retained WAL are
// worked out from, so they go first, and the grade, the distance and what is
// left before a slot is lost are never given up. Neither is the client where two
// standbys share a name, as all do that were left with the default one.
func TestReplicationKeepsWhatSaysItIsBehind(t *testing.T) {
	facts := primaryFacts(nil, nil)
	if got, want := hintsOf(standbysTable(facts)),
		(hints{title: "Standby", spare: "Flush, Write, Sent, Replay, Write lag, Flush lag, Slot, Client, Sync"}); got != want {
		t.Errorf("standbys: got %+v, want %+v", got, want)
	}
	client := func(address string) *string { return &address }
	for name, want := range map[string]hints{
		"db-2":        {title: "Standby", spare: "Flush, Write, Sent, Replay, Write lag, Flush lag, Slot, Client, Sync"},
		"walreceiver": {title: "Standby", spare: "Flush, Write, Sent, Replay, Write lag, Flush lag, Slot, Sync"},
	} {
		two := primaryFacts([]standbyRow{
			{name: "walreceiver", client: client("10.42.3.17")}, {name: name, client: client("10.42.3.18")},
		}, nil)
		if got := hintsOf(standbysTable(two)); got != want {
			t.Errorf("walreceiver beside %s: got %+v, want %+v", name, got, want)
		}
	}
	if got, want := hintsOf(slotsTable(facts)),
		(hints{title: "Slot", spare: "Restart LSN, Database, Type, Used by"}); got != want {
		t.Errorf("slots: got %+v, want %+v", got, want)
	}
}
