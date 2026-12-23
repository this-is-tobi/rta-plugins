package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The settings are PostgreSQL's defaults (autovacuum_freeze_max_age 200 million and
// autovacuum_multixact_freeze_max_age 400 million), and the ages the ones its
// documentation names in "Preventing Transaction ID Wraparound Failures": a vacuum is
// forced at the first, the server warns near two billion, and refuses three million
// short of 2^31-1.

type agesRow struct {
	xidDB          string
	xids, xidMax   int64
	multiDB        string
	multi, multMax int64
}

func (a agesRow) answer() answer {
	return answer{match: "datminmxid", rows: [][]any{{a.xidDB, a.xids, a.xidMax, a.multiDB, a.multi, a.multMax}}}
}

func aged(xids, multi int64) agesRow {
	return agesRow{xidDB: "orders", xids: xids, xidMax: 200_000_000, multiDB: "app", multi: multi, multMax: 400_000_000}
}

func TestAServerWaitingForItsForcedVacuumIsOk(t *testing.T) {
	raised := aged(1_670_000_000, 0)
	raised.xidMax = 1_600_000_000
	for name, a := range map[string]agesRow{
		"new":                     aged(9, 0),
		"at the forced vacuum":    aged(200_000_000, 400_000_000),
		"well past it":            aged(900_000_000, 1_200_000_000),
		"one short of the last":   aged(1_599_999_999, 1_599_999_999),
		"forced later than usual": raised,
	} {
		rows := glance(t, primaryScriptWith(a.answer()))
		if got := valueOf(rows, "status"); got != "ok" {
			t.Errorf("%s: status = %q, want ok", name, got)
		}
		if got := gradedRows(rows); got != "" {
			t.Errorf("%s: graded rows = %q, want none", name, got)
		}
	}
}

func TestAnAgePastTheLastResortWarnsAndOneNearTheRefusalFails(t *testing.T) {
	raised := aged(1_680_000_000, 0)
	raised.xidMax = 1_600_000_000
	for _, tc := range []struct {
		name               string
		a                  agesRow
		status, row, grade string
	}{
		{"the last resort", aged(1_600_000_000, 0),
			"warn — 74% of transaction ids used in orders, vacuum is not keeping up",
			"xids 74% used (orders), multixacts 0%", "warn"},
		{"5% past a vacuum forced later", raised,
			"warn — 78% of transaction ids used in orders, vacuum is not keeping up",
			"xids 78% used (orders), multixacts 0%", "warn"},
		{"one short of a hundred million left", aged(2_047_483_646, 0),
			"warn — 95% of transaction ids used in orders, vacuum is not keeping up",
			"xids 95% used (orders), multixacts 0%", "warn"},
		{"a hundred million left", aged(2_047_483_647, 0),
			"fail — 95% of transaction ids used in orders, writes are refused at 100%",
			"xids 95% used (orders), multixacts 0%", "fail"},
		{"stopped, as old as an id can be", aged(1<<31-1, 0),
			"fail — 100% of transaction ids used in orders, writes are refused at 100%",
			"xids 100% used (orders), multixacts 0%", "fail"},
		{"multixacts first, where they are further", aged(300_000_000, 1_700_000_000),
			"warn — 79% of multixacts used in app, vacuum is not keeping up",
			"multixacts 79% used (app), xids 13% (orders)", "warn"},
		{"and they stop something else", aged(1_700_000_000, 2_100_000_000),
			"fail — 97% of multixacts used in app, shared row locks are refused at 100%",
			"multixacts 97% used (app), xids 79% (orders)", "fail"},
	} {
		rows := glance(t, primaryScriptWith(tc.a.answer()))
		if got := valueOf(rows, "status"); got != tc.status {
			t.Errorf("%s: status = %q, want %q", tc.name, got, tc.status)
		}
		if got := valueOf(rows, "wraparound"); got != tc.row {
			t.Errorf("%s: wraparound = %q, want %q", tc.name, got, tc.row)
		}
		if got, want := gradedRows(rows), "wraparound "+tc.grade; got != want {
			t.Errorf("%s: graded rows = %q, want %q", tc.name, got, want)
		}
	}
}

// The counter that warns is the one named, though the other has more of it gone and is
// only waiting for a vacuum its server forces late.
func TestTheCounterThatIsLateIsNamedBeforeOneThatIsOnlyOlder(t *testing.T) {
	a := aged(1_900_000_000, 1_650_000_000)
	a.xidMax = 2_000_000_000
	rows := glance(t, primaryScriptWith(a.answer()))
	if got, want := valueOf(rows, "status"), "warn — 76% of multixacts used in app, vacuum is not keeping up"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

func TestTheGlanceHasTheSharesAsNumbers(t *testing.T) {
	kv := glanceView(t, primaryScriptWith(aged(1_700_000_000, 300_000_000).answer()))
	for name, want := range map[string]float64{
		"wraparound_used_percent": 79, "xids_used_percent": 79, "multixacts_used_percent": 13,
	} {
		if got, ok := kv.Numbers[name]; !ok || got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	for _, p := range kv.Pairs {
		if _, ok := kv.Numbers[p.Figure]; p.Figure != "" && !ok {
			t.Errorf("%s names the figure %s, which the page does not have", p.Key, p.Figure)
		}
	}
}

func TestThePageGivesTheIdsAndOnlyWhereOneIsLateWhatToDo(t *testing.T) {
	pairs := section(t, page(t, pageScript(aged(210_000_000, 1000).answer())), "wraparound").(view.KeyValue).Pairs
	if got, want := valueOf(pairs, "transaction ids"),
		"210,000,000 of 2,144,483,647 used, 9% (orders); a vacuum is forced at 200,000,000"; got != want {
		t.Errorf("transaction ids = %q, want %q", got, want)
	}
	if got, want := valueOf(pairs, "multixacts"),
		"1,000 of 2,144,483,647 used, 0% (app); a vacuum is forced at 400,000,000"; got != want {
		t.Errorf("multixacts = %q, want %q", got, want)
	}
	if got := valueOf(pairs, "to do"); got != "<no such row>" {
		t.Errorf("a healthy server is told to %q", got)
	}

	pairs = section(t, page(t, pageScript(aged(1_700_000_000, 1000).answer())), "wraparound").(view.KeyValue).Pairs
	if got := valueOf(pairs, "to do"); !strings.Contains(got, "replication slots") || !strings.HasSuffix(got, "VACUUM in orders") {
		t.Errorf("to do = %q, want the slots and the database", got)
	}
	if got := gradedRows(pairs); got != "transaction ids warn" {
		t.Errorf("graded rows = %q, want the late counter alone", got)
	}
	// A slot holds back no multixact, and a vacuum is the primary's to run.
	late := newWraparound()
	late.multixacts.age, late.multixacts.database = 1_700_000_000, "app"
	if got := valueOf(late.section(true).Pairs, "to do"); strings.Contains(got, "slot") || !strings.HasSuffix(got, "VACUUM in app, all of it on the primary") {
		t.Errorf("to do on a standby = %q", got)
	}
}

// A database whose DROP was interrupted can never be vacuumed and holds nothing back,
// and the server leaves it out of its own reckoning (vac_truncate_clog).
func TestTheAgesLeaveOutADatabaseThatWasHalfDropped(t *testing.T) {
	q := primaryScript()
	glance(t, q)
	if !q.askedFor("where datconnlimit <> -2") {
		t.Errorf("a database that cannot be vacuumed is counted: %v", *q.asked)
	}
}

func TestAnAgeThatCannotBeReadIsSaidAndNamed(t *testing.T) {
	q := primaryScript()
	q.refuse, q.err = "datminmxid", errors.New("connection reset")
	rows := glance(t, q)
	if got, want := valueOf(rows, "status"), "warn — wraparound could not be read"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got := valueOf(rows, "wraparound"); !strings.HasPrefix(got, "could not be read — ") {
		t.Errorf("wraparound = %q", got)
	}
}
