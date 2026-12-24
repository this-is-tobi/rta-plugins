package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// activityAnswer is the page's activity as the server gives it: one row a session, its
// age in seconds, and the ones in its way already put in words.
func activityAnswer(rows ...[]any) answer {
	return answer{match: "pg_blocking_pids", rows: rows,
		cols: []string{"pid", "datname", "usename", "application_name", "state", "age", "waiting", "blocked", "connected"}}
}

func activityOf(t *testing.T, rows ...[]any) view.Table {
	t.Helper()
	return section(t, page(t, pageScript(activityAnswer(rows...))), "activity").(view.Table)
}

func TestThePageSaysWhoIsWaitingForWhom(t *testing.T) {
	got := activityOf(t,
		[]any{int32(4121), "orders", "checkout", "worker", "idle in transaction", int64(10200), "Client ClientRead", nil, sessionSinceText},
		[]any{int32(4200), "orders", "checkout", "worker", "active", int64(240), "Lock transactionid", "4121", sessionSinceText},
		[]any{int32(4300), "billing", "report", "", "active", int64(4), "", nil, sessionSinceText},
		[]any{int32(4400), "billing", "app", "", "not visible to this role", nil, "", nil, hiddenSession},
	)
	want := [][]string{
		{"4121", "orders", "checkout", "worker", "idle in transaction", "2h50m", "Client ClientRead", "", sessionSinceText},
		{"4200", "orders", "checkout", "worker", "active", "4m", "Lock transactionid", "4121", sessionSinceText},
		{"4300", "billing", "report", "", "active", "4s", "", "", sessionSinceText},
		{"4400", "billing", "app", "", "not visible to this role", "", "", "", hiddenSession},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("rows = %q, want %q", got.Rows, want)
	}
	if v := got.Values[0][5]; v != "10200" {
		t.Errorf("a program reads the age as %q, want the seconds", v)
	}
}

// What a short line keeps is what a person acts on.
func TestAShortLineKeepsTheProcessItsStateItsAgeAndWhatBlocksIt(t *testing.T) {
	got := activityOf(t)
	for _, c := range got.Columns {
		_, spare := map[string]bool{"Connected": true, "Application": true, "Database": true, "User": true}[c.Name]
		if spare != (c.Priority > 0) {
			t.Errorf("%s has priority %d", c.Name, c.Priority)
		}
	}
}

// The rows are the server's, as the counts above them are, less the ones that hold
// nothing; and the lock manager is asked about a session only where it waits on it.
func TestTheActivityReadIsTheSessionsThatHoldSomething(t *testing.T) {
	for want, why := range map[string]string{
		"state is distinct from 'idle'":                               "idle sessions are listed",
		"coalesce(backend_type, 'client backend') = 'client backend'": "a session the role cannot see into is left out, or a walsender is listed",
		"order by xact_start nulls last, pid\n\t\tlimit $1":           "the ones kept are not the longest transactions",
		"case when s.wait_event_type = 'Lock' then (":                 "every session is asked for what blocks it",
		"when p.pid = 0 then 'a prepared transaction'":                "a prepared transaction is named by a pid nobody has",
		"e.wait_event_type is not distinct from 'Lock', e.xact_start": "a session that waits itself is named before the one that holds the lock",
	} {
		if !strings.Contains(overviewActivitySQL, want) {
			t.Errorf("%s: no %q in\n%s", why, want, overviewActivitySQL)
		}
	}
	if strings.Contains(overviewActivitySQL, "current_database()") {
		t.Error("only the sessions of one database are listed, under counts that are the server's")
	}
}
