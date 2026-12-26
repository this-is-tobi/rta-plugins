package main

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The states and the wait events are the ones "The Cumulative Statistics System" lists
// for pg_stat_activity, and the columns those of pg_stat_activity and pg_locks.

func seconds(d time.Duration) int64 { return int64(d / time.Second) }

func openFor(pid int32, d time.Duration, state string, holds bool) xactRow {
	return xactRow{pid, seconds(d), state, holds}
}

// calm is a server with work on it and nothing wrong.
var calm = sessionRow{total: 12, active: 3, max: 40, seesAll: true,
	oldest: xactRow{int32(700), int64(4), "active", true}}

func TestASessionLeftOpenOrWaitingLongIsGradedAndNamed(t *testing.T) {
	const idle = "idle in transaction"
	for _, tc := range []struct {
		name                            string
		change                          func(*sessionRow)
		status, sessions, oldest, grade string
	}{
		{"nothing", func(*sessionRow) {},
			"ok", "12 of 40 (3 active)", "4s, active", ""},
		{"idle for less than ten minutes", func(s *sessionRow) {
			s.idleInTx, s.oldest, s.idle = 1, openFor(4121, 40*time.Minute, idle, true), openFor(4121, 10*time.Minute-time.Second, idle, true)
		}, "ok", "12 of 40 (3 active, 1 idle in transaction)", "40m, idle in transaction", ""},
		{"idle for ten", func(s *sessionRow) {
			s.idleInTx, s.oldest, s.idle = 1, openFor(4121, 40*time.Minute, idle, true), openFor(4121, 10*time.Minute, idle, true)
		}, "warn — pid 4121 idle in transaction for 10m, holding back vacuum",
			"12 of 40 (3 active, 1 idle in transaction)", "idle 10m in a transaction (pid 4121), open for 40m", "oldest xact warn"},
		{"idle and holding nothing back", func(s *sessionRow) {
			s.idleInTx, s.oldest, s.idle = 1, openFor(4121, 40*time.Minute, idle, false), openFor(4121, 30*time.Minute, idle, false)
		}, "warn — pid 4121 idle in transaction for 30m",
			"12 of 40 (3 active, 1 idle in transaction)", "idle 30m in a transaction (pid 4121), open for 40m", "oldest xact warn"},
		{"idle beside an older report", func(s *sessionRow) {
			s.idleInTx, s.oldest, s.idle = 1, openFor(99, 5*time.Hour, "active", true), openFor(4121, 30*time.Minute, idle, true)
		}, "warn — pid 4121 idle in transaction for 30m, holding back vacuum",
			"12 of 40 (3 active, 1 idle in transaction)", "idle 30m in a transaction (pid 4121); the oldest is 5h, active", "oldest xact warn"},
		{"a report through the night", func(s *sessionRow) {
			s.oldest = openFor(99, 8*time.Hour-time.Second, "active", true)
		}, "ok", "12 of 40 (3 active)", "7h59m, active", ""},
		{"a transaction through the night and on", func(s *sessionRow) {
			s.oldest = openFor(99, 8*time.Hour, "active", true)
		}, "warn — pid 99 has had a transaction open for 8h, holding back vacuum",
			"12 of 40 (3 active)", "8h, active (pid 99)", "oldest xact warn"},
		{"waiting for less than a minute", func(s *sessionRow) {
			s.waiting, s.longestWait = 6, seconds(59*time.Second)
		}, "ok", "12 of 40 (3 active, 6 waiting on a lock)", "4s, active", ""},
		{"waiting for one", func(s *sessionRow) {
			s.waiting, s.longestWait = 1, seconds(time.Minute)
		}, "warn — 1 session waiting on a lock for 1m", "1 waiting 1m on a lock, 12 of 40 (3 active)", "4s, active", "sessions warn"},
		{"several waiting", func(s *sessionRow) {
			s.waiting, s.longestWait = 6, seconds(4*time.Minute)
		}, "warn — 6 sessions waiting on a lock, the longest for 4m", "6 waiting 4m on a lock, 12 of 40 (3 active)", "4s, active", "sessions warn"},
		{"waiting on the one that went quiet", func(s *sessionRow) {
			s.idleInTx, s.oldest, s.idle = 1, openFor(4121, 40*time.Minute, idle, true), openFor(4121, 30*time.Minute, idle, true)
			s.waiting, s.longestWait = 6, seconds(4*time.Minute)
		}, "warn — pid 4121 idle in transaction for 30m, holding back vacuum",
			"6 waiting 4m on a lock, 12 of 40 (3 active, 1 idle in transaction)",
			"idle 30m in a transaction (pid 4121), open for 40m", "sessions warn, oldest xact warn"},
		{"connections before all of it", func(s *sessionRow) {
			s.total, s.waiting, s.longestWait = 39, 6, seconds(4*time.Minute)
		}, "fail — 97% of max_connections", "39 of 40, 97% (3 active, 6 waiting 4m on a lock)", "4s, active", "sessions fail"},
	} {
		s := calm
		tc.change(&s)
		rows := glance(t, primaryScriptWith(s.answer()))
		for key, want := range map[string]string{"status": tc.status, "sessions": tc.sessions, "oldest xact": tc.oldest} {
			if got := valueOf(rows, key); got != want {
				t.Errorf("%s: %s = %q, want %q", tc.name, key, got, want)
			}
		}
		if got := gradedRows(rows); got != tc.grade {
			t.Errorf("%s: graded rows = %q, want %q", tc.name, got, tc.grade)
		}
	}
}

// A role that sees only its own sessions is told so. What it does see is not the
// server, and one of its own left open is no reason to grade a page that says it
// cannot see the rest.
func TestARoleThatCannotSeeTheSessionsIsGivenNoGradeAndNoFigure(t *testing.T) {
	s := calm
	s.seesAll, s.total = false, 39
	s.idle, s.oldest = openFor(1, 20*time.Hour, "idle in transaction", true), openFor(1, 20*time.Hour, "idle in transaction", true)
	s.waiting, s.longestWait = 1, seconds(time.Hour)
	kv := glanceView(t, primaryScriptWith(s.answer()))
	if got, want := valueOf(kv.Pairs, "status"), "partial — sessions hidden from this role"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got := kv.Grade(0); got != view.GradePlain {
		t.Errorf("status is graded %q, want none: a limited account is not a fault", got)
	}
	if got := gradedRows(kv.Pairs); got != "" {
		t.Errorf("graded rows = %q, want none", got)
	}
	for _, name := range []string{"connections", "connections_used_percent", "lock_waits", "oldest_xact_seconds"} {
		if n, ok := kv.Numbers[name]; ok {
			t.Errorf("%s = %v is given for sessions the role cannot see", name, n)
		}
	}
	for _, p := range kv.Pairs {
		if _, ok := kv.Numbers[p.Figure]; p.Figure != "" && !ok {
			t.Errorf("%s names the figure %s, which the page does not have", p.Key, p.Figure)
		}
	}
}

func TestTheSessionsAreGivenAsNumbers(t *testing.T) {
	s := calm
	s.waiting, s.longestWait = 2, int64(1)
	kv := glanceView(t, primaryScriptWith(s.answer()))
	for name, want := range map[string]float64{
		"connections": 12, "max_connections": 40, "connections_used_percent": 30, "lock_waits": 2, "oldest_xact_seconds": 4,
	} {
		if got, ok := kv.Numbers[name]; !ok || got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
}

// What is counted is what somebody left open. A standby's walsender, autovacuum and
// the workers of logical replication have a backend_type of their own; the leader of a
// parallel dump waits in its transaction by design; and an advisory lock is waited for
// by one.
func TestTheSessionsReadAreTheOnesSomebodyOpened(t *testing.T) {
	sql := sessionsSQL(170006)
	for want, why := range map[string]string{
		"where backend_type = 'client backend'":                      "a walsender or an autovacuum worker is read as a session left open",
		"application_name is distinct from 'pg_dump'":                "the leader of a parallel dump is read as a session that forgot its transaction",
		"wait_event_type = 'Lock' and wait_event <> 'advisory'":      "a wait on an advisory lock is graded as one on a lock",
		"case when exists (select from waiting) then":                "the lock manager is asked though nobody waits",
		"extract(epoch from now() - state_change)":                   "how long a session has been idle is measured from something else than when it went idle",
		"not pg_is_in_recovery() and (backend_xid is not null or ba": "a session on a standby is said to hold back vacuum there",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("%s: no %q in\n%s", why, want, sql)
		}
	}
	if strings.Contains(sql, "query") {
		t.Errorf("the glance asks for the text of a statement:\n%s", sql)
	}
}

// pg_locks has said since when a lock is waited for from PostgreSQL 14, and asking an
// older server for the column would lose the whole reading. The wait is then counted
// and not timed, so it is not graded either.
func TestHowLongALockIsWaitedForIsAskedOnlyWhereTheServerKnows(t *testing.T) {
	for version, want := range map[int]bool{0: false, 130023: false, 140000: true, 190000: true} {
		if got := strings.Contains(sessionsSQL(version), "waitstart"); got != want {
			t.Errorf("PostgreSQL %d: asked for waitstart %v, want %v", version, got, want)
		}
	}
	s := calm
	s.waiting, s.longestWait = 6, nil
	rows := glance(t, primaryScriptWith(serverAnswer("130023", false), s.answer()))
	if got, want := valueOf(rows, "sessions"), "12 of 40 (3 active, 6 waiting on a lock)"; got != want {
		t.Errorf("sessions = %q, want %q", got, want)
	}
	if got := gradedRows(rows); got != "" {
		t.Errorf("graded rows = %q, want none", got)
	}
}
