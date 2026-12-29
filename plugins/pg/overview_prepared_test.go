package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func preparedFor(gid string, d time.Duration) preparedRow {
	return preparedRow{gid, "shop", seconds(d)}
}

// A prepared transaction has no session, so a server with one left behind for a
// month answered that its oldest transaction was none.
func TestAPreparedTransactionIsATransactionLeftOpen(t *testing.T) {
	const idle = "idle in transaction"
	const hour = time.Hour
	const none = "<no such row>"
	for _, tc := range []struct {
		name                         string
		change                       func(*sessionRow)
		status, oldest, ended, grade string
	}{
		{"none", func(*sessionRow) {}, "ok", "4s, active", none, ""},
		{"beside nothing else", func(s *sessionRow) {
			s.oldest, s.prepared = xactRow{}, preparedFor("x1", 5*time.Minute)
		}, "ok", "5m, prepared (x1 in shop)", none, ""},
		{"younger than a session's", func(s *sessionRow) { s.prepared = preparedFor("x1", 3*time.Second) },
			"ok", "4s, active", none, ""},
		{"older than a session's", func(s *sessionRow) { s.prepared = preparedFor("x1", 8*hour-time.Second) },
			"ok", "7h59m, prepared (x1 in shop)", none, ""},
		{"through the night and on", func(s *sessionRow) { s.prepared = preparedFor("x1", 8*hour) },
			"warn — transaction x1 has been prepared in shop for 8h, holding back vacuum",
			"8h, prepared (x1 in shop)",
			"COMMIT PREPARED 'x1' or ROLLBACK PREPARED 'x1', in shop, by its owner or a superuser", "oldest xact warn"},
		{"beside a session gone idle", func(s *sessionRow) {
			s.idleInTx, s.oldest, s.idle = 1, openFor(4121, 40*time.Minute, idle, true), openFor(4121, 30*time.Minute, idle, true)
			s.prepared = preparedFor("x1", 72*hour)
		}, "warn — pid 4121 idle in transaction for 30m, holding back vacuum",
			"idle 30m in a transaction (pid 4121); the oldest is 72h, prepared (x1 in shop)",
			"COMMIT PREPARED 'x1' or ROLLBACK PREPARED 'x1', in shop, by its owner or a superuser", "oldest xact warn"},
		{"beside an older session", func(s *sessionRow) {
			s.oldest, s.prepared = openFor(99, 72*hour, "active", true), preparedFor("x1", 24*hour)
		}, "warn — pid 99 has had a transaction open for 72h, holding back vacuum",
			"72h, active (pid 99); 24h, prepared (x1 in shop)",
			"COMMIT PREPARED 'x1' or ROLLBACK PREPARED 'x1', in shop, by its owner or a superuser", "oldest xact warn"},
		{"beside a younger session, both too long", func(s *sessionRow) {
			s.oldest, s.prepared = openFor(99, 24*hour, "active", true), preparedFor("x1", 72*hour)
		}, "warn — pid 99 has had a transaction open for 24h, holding back vacuum",
			"72h, prepared (x1 in shop); 24h, active (pid 99)",
			"COMMIT PREPARED 'x1' or ROLLBACK PREPARED 'x1', in shop, by its owner or a superuser", "oldest xact warn"},
		{"seen by a role that sees no session", func(s *sessionRow) {
			s.seesAll, s.oldest, s.prepared = false, xactRow{}, preparedFor("x1", 8*hour)
		}, "warn — transaction x1 has been prepared in shop for 8h, holding back vacuum",
			"8h, prepared (x1 in shop); sessions " + noStatsRole,
			"COMMIT PREPARED 'x1' or ROLLBACK PREPARED 'x1', in shop, by its owner or a superuser", "oldest xact warn"},
	} {
		s := calm
		tc.change(&s)
		rows := glance(t, primaryScriptWith(s.answer()))
		for key, want := range map[string]string{"status": tc.status, "oldest xact": tc.oldest, "to end it": tc.ended} {
			if got := valueOf(rows, key); got != want {
				t.Errorf("%s: %s = %q, want %q", tc.name, key, got, want)
			}
		}
		if got := gradedRows(rows); got != tc.grade {
			t.Errorf("%s: graded rows = %q, want %q", tc.name, got, tc.grade)
		}
	}
}

// The name is whatever the client that prepared it chose, a quote and an escape
// sequence included, and the statement that ends it is there to be pasted.
func TestThePreparedTransactionsNameIsWrittenOut(t *testing.T) {
	s := calm
	s.prepared = preparedRow{"it's " + oddName, oddName, seconds(9 * time.Hour)}
	rows := glance(t, primaryScriptWith(s.answer()))
	for _, key := range []string{"status", "oldest xact", "to end it"} {
		bare(t, key, valueOf(rows, key))
	}
	if got, want := valueOf(rows, "to end it"), "ROLLBACK PREPARED "+sqlLiteral("it's "+oddName)+", in "+plugin.ListedName(oddName); !strings.Contains(got, want) {
		t.Errorf("to end it = %q, want it to say %q", got, want)
	}
}

func TestTheOldestTransactionsFigureCountsAPreparedOne(t *testing.T) {
	s := calm
	s.prepared = preparedFor("x1", time.Hour)
	if got := glanceView(t, primaryScriptWith(s.answer())).Numbers["oldest_xact_seconds"]; got != 3600 {
		t.Errorf("oldest_xact_seconds = %v, want the prepared one's 3600", got)
	}
}

// The row holds the name a client chose, so no word in it is one of the plugin's.
func TestAPreparedTransactionsNameGradesNothing(t *testing.T) {
	s := calm
	s.prepared = preparedFor("failed", time.Hour)
	for _, row := range glance(t, primaryScriptWith(s.answer())) {
		if row.Key == "oldest xact" && row.Status != view.GradePlain {
			t.Errorf("the row is graded %q, want none given to it", row.Status)
		}
	}
}

// The page lists them, and asks for the list only of a server that has one.
func TestThePageListsThePreparedTransactions(t *testing.T) {
	page := func(s sessionRow) (view.Sections, asking) {
		t.Helper()
		q := asking{script: append(script{{match: "pg_blocking_pids"}, {match: "select gid, database, owner",
			cols: []string{"gid", "database", "owner", "seconds"},
			rows: [][]any{{"it's", "shop", "app", seconds(9 * time.Hour)}, {"x2", "crm", "app", int64(5)}}}},
			primaryScriptWith(s.answer()).script...), asked: new([]string)}
		v, err := detailedOverview(context.Background(), q, reqFor(t, "pg.overview", map[string]any{"detail": true}))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Sections), q
	}
	find := func(p view.Sections) *view.Table {
		for _, s := range p.Items {
			if tbl, ok := s.View.(view.Table); ok && strings.EqualFold(s.Title, "prepared transactions") {
				return &tbl
			}
		}
		return nil
	}

	s := calm
	s.prepared = preparedFor("it's", 9*time.Hour)
	with, _ := page(s)
	tbl := find(with)
	if tbl == nil {
		t.Fatal("the page of a server with prepared transactions does not list them")
	}
	if want := []string{"it's", "shop", "app", "9h", "COMMIT PREPARED 'it''s' or ROLLBACK PREPARED 'it''s'"}; strings.Join(tbl.Rows[0], "|") != strings.Join(want, "|") {
		t.Errorf("the first is %q, want %q", tbl.Rows[0], want)
	}

	without, q := page(calm)
	if find(without) != nil || q.askedFor("select gid, database, owner") {
		t.Error("a server with none is asked for the list, or shown an empty one")
	}
}
