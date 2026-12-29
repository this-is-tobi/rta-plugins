package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers here are held to psql's: each of these was another one, or none,
// to a question psql answered.

// An offset with seconds in it does not fit RFC 3339's hours and minutes, and
// was cut to them: the cell then named an instant 21 seconds from the row's. A
// year before the first came out in Go's count, which has a year 0.
func TestATimeIsTheOneTheDatabaseHolds(t *testing.T) {
	paris := time.FixedZone("LMT", 9*60+21)
	for _, tc := range []struct {
		name string
		at   time.Time
		oid  uint32
		want string
	}{
		{"an offset with seconds", time.Date(1900, 1, 1, 0, 9, 21, 0, paris), pgtype.TimestamptzOID, "1900-01-01T00:00:00Z"},
		{"an offset of whole minutes", time.Date(2026, 1, 1, 5, 30, 0, 0, time.FixedZone("", 330*60)), pgtype.TimestamptzOID, "2026-01-01T05:30:00+05:30"},
		{"an instant before year 1", time.Date(-43, 3, 15, 12, 0, 0, 0, time.UTC), pgtype.TimestamptzOID, "0044-03-15T12:00:00Z BC"},
		{"a timestamp before year 1", time.Date(-43, 3, 15, 12, 0, 0, 5e8, time.UTC), pgtype.TimestampOID, "0044-03-15 12:00:00.5 BC"},
		{"a leap day of 1 BC", time.Date(0, 2, 29, 0, 0, 0, 0, time.UTC), pgtype.DateOID, "0001-02-29 BC"},
		{"the first year", time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), pgtype.DateOID, "0001-01-01"},
	} {
		if got := timeCell(tc.at, tc.oid); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// One database closed to the role made pg_database_size raise an error, and the
// whole list was that refusal. Its size is not asked, and its row says none.
func TestADatabaseThisRoleMayNotMeasureIsListedWithoutASize(t *testing.T) {
	q := asking{script: script{{match: "from pg_database", cols: []string{"datname", "size", "owner"},
		rows: [][]any{{"app", int64(8 << 20), "app"}, {"provider", nil, "admin"}}}}, asked: new([]string)}
	v, err := databaseListView(context.Background(), q, reqFor(t, "pg.database.list", nil))
	if err != nil {
		t.Fatal(err)
	}
	if rows := v.(view.Table).Rows; len(rows) != 2 || rows[1][0] != "provider" || rows[1][1] != "" {
		t.Errorf("rows = %v, want the closed database with an empty size", rows)
	}
	for _, want := range []string{"has_database_privilege(oid, 'CONNECT')",
		"pg_has_role(current_user, 'pg_read_all_stats', 'USAGE')", "nulls last"} {
		if !q.askedFor(want) {
			t.Errorf("the listing does not ask %s: %v", want, *q.asked)
		}
	}
}

// The counters behind n_live_tup start again at zero after a crash and never
// move on a standby, and a table full of rows was listed with 0 of them.
// aspsql_live_test.go asks a server; this holds what is asked, and that a table
// nobody has counted is not one with no rows.
func TestTheRowsOfATableAreNotReadFromACounterThatForgot(t *testing.T) {
	q := asking{script: script{{match: "from pg_stat_user_tables", cols: []string{"schemaname", "relname", "rows", "size"},
		rows: [][]any{{"public", "orders", int64(5000), int64(8 << 20)}, {"public", "events", nil, nil}}}}, asked: new([]string)}
	v, err := tableListView(context.Background(), q, reqFor(t, "pg.table.list", nil), true)
	if err != nil {
		t.Fatal(err)
	}
	if rows := v.(view.Table).Rows; len(rows) != 2 || rows[1][2] != "" || rows[1][3] != "" {
		t.Errorf("rows = %v, want the second with neither rows nor a size", rows)
	}
	for _, want := range []string{"greatest(s.n_live_tup, c.reltuples::bigint)", "when c.relkind = 'p' then null"} {
		if !q.askedFor(want) {
			t.Errorf("the listing does not ask %s: %v", want, *q.asked)
		}
	}
}

// What a description leaves out is counted, or it reads as a schema that does
// not have it. An exclusion constraint and a foreign table were neither drawn
// nor counted, and nor was a unique index a foreign key points at.
func TestADescriptionLeavesNothingOutUnsaid(t *testing.T) {
	q := asking{script: script{
		{match: "select nspname from pg_namespace", cols: []string{"nspname"}, rows: [][]any{{"public"}}},
		{match: "select c.relname, c.relkind = 'p'", cols: []string{"relname", "partitioned"}, rows: [][]any{{"rooms", false}}},
		{match: "format_type(a.atttypid", rows: [][]any{{"rooms", "id", "integer", true, false}}},
		{match: "pg_get_constraintdef", rows: [][]any{
			{"rooms", "p", "PRIMARY KEY (id)"}, {"rooms", "x", "EXCLUDE USING gist (during WITH &&)"}}},
		{match: "pg_get_indexdef", rows: [][]any{
			{"rooms", "CREATE UNIQUE INDEX a ON public.rooms USING btree (id)", false, false},
			{"rooms", "CREATE UNIQUE INDEX b ON public.rooms USING btree (id)", false, true}}},
		{match: "from pg_proc p", rows: [][]any{{int64(0), int64(0), int64(3), int64(0), int64(0)}}},
	}, asked: new([]string)}
	v, err := schemaDDL(context.Background(), q, reqFor(t, "pg.schema", map[string]any{"schema": "public"}))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	if want := "-- Not shown: 1 exclusion constraint, 3 foreign tables."; !strings.Contains(body, want) {
		t.Errorf("the header does not say %q:\n%s", want, body)
	}
	if strings.Contains(body, "EXCLUDE") {
		t.Errorf("the expressions of an exclusion constraint crossed:\n%s", body)
	}
	if line := lineContaining(t, body, "INDEX a "); strings.Contains(line, "invalid") {
		t.Errorf("a valid index is called invalid: %s", line)
	}
	if line := lineContaining(t, body, "INDEX b "); !strings.Contains(line, "; -- invalid") {
		t.Errorf("an invalid index reads like any other: %s", line)
	}
	if !q.askedFor("pc.conindid = ix.indexrelid and pc.contype in ('p', 'u', 'x')") {
		t.Error("an index a foreign key points at is taken for one its table's constraint declared")
	}
}

// A name PostgreSQL writes without its schema means whatever the search path
// reaches, which no reader of the description knows: a key to public.users read
// as one to the users of the schema described. The path is emptied before the
// catalogue is asked anything.
func TestTheDescriptionIsAskedWithNoSearchPath(t *testing.T) {
	var asked []string
	done := make(chan struct{})
	port, _ := fakePGServing(t, nil, func(backend *pgproto3.Backend) {
		defer close(done)
		for backend.Flush() == nil {
			message, err := backend.Receive()
			if err != nil {
				return
			}
			switch m := message.(type) {
			case *pgproto3.Query:
				asked = append(asked, m.String)
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("OK")})
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'T'})
			case *pgproto3.Parse:
				asked = append(asked, m.Query)
				return
			}
		}
	})
	_, err := runSchema(context.Background(), reqFor(t, "pg.schema", map[string]any{"host": "127.0.0.1", "port": port, "tls": "disable"}))
	if err == nil {
		t.Fatal("a server that hung up was described")
	}
	<-done
	path := slices.Index(asked, "set local search_path = ''")
	first := slices.IndexFunc(asked, func(sql string) bool { return strings.Contains(sql, "pg_namespace") })
	if path < 0 || first < path {
		t.Errorf("asked %q, want the search path emptied before the catalogue", asked)
	}
}
