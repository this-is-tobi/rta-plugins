//go:build livepg

// What the listings and the description answer, against a real server. The setup
// is listednames_live_test.go's.
package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// pg_stat_reset leaves the counters as a crash does, and as a standby has them.
func TestATableKeepsItsRowsWhenTheCountersAreLost(t *testing.T) {
	const db = "rta_counted"
	drop := func() { admin(t, "postgres", "drop database if exists "+db) }
	drop()
	admin(t, "postgres", "create database "+db)
	t.Cleanup(drop)
	for _, sql := range []string{
		"create table full_of as select g from generate_series(1, 5000) g",
		"create table uncounted with (autovacuum_enabled = false) as select g from generate_series(1, 5000) g",
		"create table empty_one (id int)",
		"create table parts (id int) partition by range (id)",
		"create table parts_1 partition of parts for values from (0) to (10)",
		"analyze full_of", "select pg_stat_reset()",
	} {
		admin(t, db, sql)
	}
	got := map[string]string{}
	for _, row := range runLive(t, "pg.table.list", map[string]any{"database": db}).(view.Table).Rows {
		got[row[1]] = row[2]
	}
	want := map[string]string{"full_of": "5000", "uncounted": "", "empty_one": "0", "parts": "", "parts_1": "0"}
	for table, rows := range want {
		if got[table] != rows {
			t.Errorf("%s has %q rows, want %q", table, got[table], rows)
		}
	}
}

func TestTheDescriptionHoldsWhatPsqlShows(t *testing.T) {
	const db = "rta_described"
	drop := func() { admin(t, "postgres", "drop database if exists "+db) }
	drop()
	admin(t, "postgres", "create database "+db)
	t.Cleanup(drop)
	for _, sql := range []string{
		"create table users (id int primary key, email text)",
		"create unique index users_email on users (email)",
		"create schema billing",
		"create table billing.users (id int primary key)",
		"create table billing.orders (email text references public.users (email), during tstzrange, exclude using gist (during with &&))",
	} {
		admin(t, db, sql)
	}
	describe := func(schema string) string {
		return runLive(t, "pg.schema", map[string]any{"database": db, "schema": schema}).(view.Text).Body
	}
	if body := describe("public"); !strings.Contains(body, "CREATE UNIQUE INDEX users_email") {
		t.Errorf("the index a foreign key points at is missing:\n%s", body)
	}
	body := describe("billing")
	for _, want := range []string{"REFERENCES public.users(email)", "1 exclusion constraint"} {
		if !strings.Contains(body, want) {
			t.Errorf("the description does not say %q:\n%s", want, body)
		}
	}
}
