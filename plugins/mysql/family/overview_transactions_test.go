package family

import (
	"database/sql/driver"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers are the columns the two statements ask for, as MySQL 8.0.46, 8.4.13 and
// 9.7.4 and MariaDB 10.6.28 and 11.8.10 gave them for a session that updated a row and
// went quiet, two that wanted the same row, and one that opened a consistent snapshot
// and went quiet. The ages are the test's.

func rowOf(t *testing.T, rows []view.Pair, key string) view.Pair {
	t.Helper()
	for _, r := range rows {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("no row %q in %s", key, keysOf(rows))
	return view.Pair{}
}

func TestATransactionWarnsOnceItIsPastWhatAHealthyServerDoes(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for name, tc := range map[string]struct {
			trx         []string
			old         [][]string
			status, row string
			graded      bool
		}{
			"none open": {
				trx: []string{"0", "0", "0", "0"}, status: "ok", row: "none open",
			},
			"at work": {
				trx: []string{"3", "0", "0", "4"}, status: "ok", row: "3 open, the oldest for 4s",
			},
			"waiting for less than half a minute": {
				trx: []string{"3", "1", "29", "31"}, status: "ok", row: "3 open, the oldest for 31s, 1 waiting on a row lock",
			},
			"waiting for half a minute": {
				trx:    []string{"3", "1", "30", "31"},
				status: "warn — 1 waiting 30s on a row lock", row: "1 waiting 30s on a row lock, 3 open", graded: true,
			},
			"idle with locks for just under ten minutes": {
				trx: []string{"1", "0", "0", "700"}, old: [][]string{{"4121", "700", "1", "599"}},
				status: "ok", row: "1 open, the oldest for 11m40s",
			},
			"idle with locks for ten minutes": {
				trx: []string{"1", "0", "0", "700"}, old: [][]string{{"4121", "700", "1", "600"}},
				status: "warn — session 4121 idle 10m holding locks",
				row:    "session 4121 idle 10m holding locks, 1 open", graded: true,
			},
			"a dump's snapshot, idle and holding nothing": {
				trx: []string{"4", "0", "0", "25200"}, old: [][]string{{"9", "25200", "0", "25200"}},
				status: "ok", row: "4 open, the oldest for 7h",
			},
			"at work for just under eight hours": {
				trx: []string{"1", "0", "0", "28799"}, old: [][]string{{"77", "28799", "0", "3"}},
				status: "ok", row: "1 open, the oldest for 7h59m",
			},
			"at work for eight hours": {
				trx: []string{"1", "0", "0", "28800"}, old: [][]string{{"77", "28800", "0", "3"}},
				status: "warn — session 77 in one transaction for 8h",
				row:    "session 77 in one transaction for 8h, 1 open", graded: true,
			},
			// The two that wait are why the one that forgot matters, and it is named first.
			"idle, and others wait for it": {
				trx: []string{"5", "2", "45", "10200"}, old: [][]string{{"4121", "10200", "1", "10200"}},
				status: "warn — session 4121 idle 2h50m holding locks",
				row:    "session 4121 idle 2h50m holding locks, 2 waiting 45s on a row lock", graded: true,
			},
			"one session is not two findings": {
				trx: []string{"1", "0", "0", "36000"}, old: [][]string{{"4121", "36000", "1", "35000"}},
				status: "warn — session 4121 idle 9h43m holding locks",
				row:    "session 4121 idle 9h43m holding locks, 1 open", graded: true,
			},
			"the longest idle of several": {
				trx: []string{"2", "0", "0", "3600"}, old: [][]string{{"8", "3600", "1", "660"}, {"9", "3000", "1", "2400"}},
				status: "warn — session 9 idle 40m holding locks",
				row:    "session 9 idle 40m holding locks, 2 open", graded: true,
			},
		} {
			t.Run(name, func(t *testing.T) {
				f := newOverviewFake(t, scenario("standalone"))
				f.trx, f.oldTrx = tc.trx, tc.old
				rows := f.compact(t)
				if got := valueOf(rows, "status"); got != tc.status {
					t.Errorf("status = %q, want %q", got, tc.status)
				}
				row := rowOf(t, rows, "transactions")
				if row.Value != tc.row {
					t.Errorf("transactions = %q, want %q", row.Value, tc.row)
				}
				if got := row.Status == gradeWarn; got != tc.graded || (row.Status != "" && !tc.graded) {
					t.Errorf("transactions is declared %q, want graded = %t", row.Status, tc.graded)
				}
			})
		}
	})
}

// The list of sessions takes a lock that every new connection wants, so a server with
// nothing old open is not asked for it.
func TestTheSessionsAreReadOnlyWhereATransactionIsOldEnoughToLookFor(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for oldest, want := range map[string]bool{"0": false, "599": false, "600": true} {
			f := newOverviewFake(t, scenario("standalone"))
			f.trx = []string{"2", "0", "0", oldest}
			f.compact(t)
			if got := f.askedFor("INFORMATION_SCHEMA.PROCESSLIST"); got != want {
				t.Errorf("oldest %ss: the list of sessions was asked for = %t, want %t", oldest, got, want)
			}
		}
	})
}

// What the statements ask is a contract with the reader: never the text of a statement,
// the reader's own transaction and the server's own threads left out, and every age
// taken in the zone InnoDB writes its moments in.
func TestTheTransactionsAreAskedForWithoutStatementsAndInTheServersZone(t *testing.T) {
	for name, q := range map[string]string{"open": openTransactionsSQL, "old": oldTransactionsSQL} {
		upper := strings.ToUpper(q)
		for _, never := range []string{"TRX_QUERY", "INFO", "*"} {
			if strings.Contains(strings.ReplaceAll(strings.ReplaceAll(upper, "INFORMATION_SCHEMA", ""), "COUNT(*)", ""), never) {
				t.Errorf("%s: the statement asks for %s:\n%s", name, never, q)
			}
		}
		if !strings.Contains(q, "CONNECTION_ID()") {
			t.Errorf("%s: the statement counts the reader's own transaction:\n%s", name, q)
		}
		if strings.Count(q, "TIMESTAMPDIFF(") != strings.Count(q, "CONVERT_TZ(NOW(), @@session.time_zone, 'SYSTEM')") {
			t.Errorf("%s: an age is not taken in the server's zone:\n%s", name, q)
		}
	}
	for _, own := range []string{"'system user'", "'event_scheduler'"} {
		if !strings.Contains(oldTransactionsSQL, own) {
			t.Errorf("the threads of %s are taken for a session somebody left open:\n%s", own, oldTransactionsSQL)
		}
	}
}

// INNODB_TRX takes PROCESS (error 1227 on every server above), which an application's
// account has not and should not: said, with what a counter any account may read still
// tells, and not graded.
func TestTransactionsHiddenFromAnOrdinaryAccountAreSaidAndNotGraded(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for waits, want := range map[string]string{
			"0": "hidden from this account (needs PROCESS)",
			"3": "3 waiting on a row lock, the rest needs PROCESS",
		} {
			f := newOverviewFake(t, scenario("standalone"))
			f.trxErr = &mysql.MySQLError{Number: 1227, Message: "Access denied; you need (at least one of) the PROCESS privilege(s) for this operation"}
			f.counters["Innodb_row_lock_current_waits"] = waits
			v := f.compactView(t)
			if got, want := valueOf(v.Pairs, "status"), "partial — transactions hidden from this account"; got != want {
				t.Errorf("status = %q, want %q", got, want)
			}
			row := rowOf(t, v.Pairs, "transactions")
			if row.Value != want || row.Status != "" {
				t.Errorf("transactions = %q declared %q, want %q and no grade", row.Value, row.Status, want)
			}
			if _, ok := v.Numbers["open_transactions"]; ok {
				t.Error("a number is given for transactions nobody could count")
			}
			// What is hidden never hides what was read.
			f.counters["Threads_connected"] = "130"
			if got, want := valueOf(f.compact(t), "status"), "warn — 86% of max_connections"; got != want {
				t.Errorf("status = %q, want %q", got, want)
			}
		}
	})
}

// A read that failed for any other reason is a warning, whichever of the two it was.
func TestTransactionsThatCouldNotBeReadAreNotCalledNone(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		gone := errors.New("connection reset by peer")
		for name, fail := range map[string]func(f *overviewFake){
			"the count":    func(f *overviewFake) { f.trxErr = gone },
			"the sessions": func(f *overviewFake) { f.trx, f.oldTrxErr = []string{"1", "0", "0", "9000"}, gone },
		} {
			f := newOverviewFake(t, scenario("standalone"))
			fail(f)
			rows := f.compact(t)
			if got, want := valueOf(rows, "status"), "warn — transactions could not be read"; got != want {
				t.Errorf("%s: status = %q, want %q", name, got, want)
			}
			if got := valueOf(rows, "transactions"); !strings.HasPrefix(got, "could not be read — ") {
				t.Errorf("%s: transactions = %q, want it to say it could not be read", name, got)
			}
		}
	})
}

func TestAServerWithoutInnoDBHasNoTransactionsRowAndIsNotAskedForThem(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("standalone"))
		delete(f.counters, "Innodb_row_lock_current_waits")
		rows := f.compact(t)
		if got := valueOf(rows, "transactions"); got != "<no such row>" {
			t.Errorf("transactions = %q on a server without InnoDB, want no row", got)
		}
		if f.askedFor("INNODB_TRX") {
			t.Error("a server without InnoDB was asked for its transactions")
		}
	})
}

func TestTheTransactionsAreNumbersATileMayDraw(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("standalone"))
		f.trx = []string{"5", "2", "45", "300"}
		v := f.compactView(t)
		for name, want := range map[string]float64{"open_transactions": 5, "lock_waits": 2, "oldest_transaction_seconds": 300} {
			if got, ok := v.Numbers[name]; !ok || got != want {
				t.Errorf("%s = %v (%t), want %v", name, got, ok, want)
			}
		}
		if got, want := rowOf(t, v.Pairs, "transactions").Figure, "oldest_transaction_seconds"; got != want {
			t.Errorf("the row's figure is %q, want %q", got, want)
		}
	})
}

// A session that forgot its transaction is asleep, and the page lists the ones that are
// not: the one the summary names is listed with them, or the page a reader opens to see
// whose it is would not say.
func TestThePageListsTheSessionsItsSummaryNames(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for name, tc := range map[string]struct {
			old  [][]string
			want []driver.Value
		}{
			"nothing wrong":     {want: []driver.Value{int64(51)}},
			"one asleep":        {[][]string{{"4121", "3600", "1", "3600"}}, []driver.Value{int64(4121), int64(51)}},
			"asleep and oldest": {[][]string{{"4121", "36000", "1", "3600"}}, []driver.Value{int64(4121), int64(51)}},
			"two":               {[][]string{{"77", "36000", "0", "3"}, {"4121", "3600", "1", "3600"}}, []driver.Value{int64(4121), int64(77), int64(51)}},
		} {
			f := newOverviewFake(t, scenario("standalone"))
			f.trx, f.oldTrx = []string{"2", "0", "0", "36000"}, tc.old
			f.page(t)
			found := false
			for i, q := range f.asked {
				if !strings.Contains(q, "COMMAND NOT IN ('Sleep'") {
					continue
				}
				found = true
				if got := strings.Count(q, "OR ID = ?"); got != len(tc.want)-1 || !reflect.DeepEqual(f.args[i], tc.want) {
					t.Errorf("%s: the sessions were asked for with %v (%d named), want %v", name, f.args[i], got, tc.want)
				}
			}
			if !found {
				t.Errorf("%s: the page did not ask for the sessions", name)
			}
		}
	})
}
