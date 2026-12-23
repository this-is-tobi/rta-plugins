package family

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The compact form of mysql.overview is what a dashboard tile shows (its first
// eight lines) and what an agent reads by default, so what these hold is its
// order and its number of rows: the verdict first, how the server is doing
// before what it is called, and no more rows than a tile has lines. Each is run
// against the answers real servers gave in each state (testdata/replication),
// with the overview's own statements answered by the test.

func TestTheCompactFormOfAHealthyReplicaLeadsWithItsVerdict(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("replica"))
		f.counters["Threads_running"] = "4"
		f.counters["Slow_queries"] = "12"
		rows := f.compact(t)
		if got, want := keysOf(rows), "status,up since,replication,connections,lock waits,running,server"; got != want {
			t.Fatalf("rows = %s, want %s", got, want)
		}
		for key, want := range map[string]string{
			"status":      "ok",
			"up since":    "2026-10-04 21:55 UTC (14d 2h)",
			"replication": "replica of " + captured().source + ", 0s behind",
			"connections": "12 of 151, peak 40",
			"lock waits":  "none",
			"running":     "3 threads running, 12 slow queries since start",
			"server":      "localhost:3306 · " + captured().server,
		} {
			if got := valueOf(rows, key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
	})
}

// The aggregation over INFORMATION_SCHEMA totals every table of every database
// for a table the compact form does not show, so it is the detail's alone.
func TestTheCompactFormDoesNotRunTheDatabasesAggregationAndTheDetailDoes(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("replica"))
		f.compact(t)
		if f.askedFor("INFORMATION_SCHEMA.SCHEMATA") || f.askedFor("INFORMATION_SCHEMA.PROCESSLIST") {
			t.Errorf("the compact form asked for what only the detail shows:\n%s", strings.Join(f.asked, "\n--\n"))
		}
		compact := len(f.asked)

		d := newOverviewFake(t, scenario("replica"))
		fixedClock(t)
		if _, err := detailedOverview(t.Context(), d.open(t), req(t, engine.NS+".overview", nil)); err != nil {
			t.Fatal(err)
		}
		if !d.askedFor("INFORMATION_SCHEMA.SCHEMATA") || !d.askedFor("INFORMATION_SCHEMA.PROCESSLIST") {
			t.Errorf("the detail left out the databases or the sessions:\n%s", strings.Join(d.asked, "\n--\n"))
		}
		if len(d.asked) <= compact {
			t.Errorf("the detail asked %d statements and the compact form %d, want the detail's own on top", len(d.asked), compact)
		}
	})
}

// The lock waits and the slow queries are names in the statement that already
// read the uptime and the threads, not a statement of their own.
func TestTheLockWaitsAndTheSlowQueriesRideOnTheStatementThatWasThere(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("standalone"))
		f.compact(t)
		var counters []string
		for _, q := range f.asked {
			if strings.Contains(q, "SHOW GLOBAL STATUS WHERE") {
				counters = append(counters, q)
			}
		}
		if len(counters) != 1 {
			t.Fatalf("%d statements read the status variables, want the one there was:\n%s", len(counters), strings.Join(counters, "\n"))
		}
		for _, name := range []string{"Uptime", "Threads_connected", "Threads_running", "Innodb_row_lock_current_waits", "Slow_queries",
			"Max_used_connections", "Connection_errors_max_connections"} {
			if !strings.Contains(counters[0], "'"+name+"'") {
				t.Errorf("the statement does not ask for %s: %s", name, counters[0])
			}
		}
	})
}

func TestAStoppedSQLThreadIsTheVerdictAndTheReplicationRowSaysWhichThread(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		rows := newOverviewFake(t, scenario("sql-error")).compact(t)
		if got, want := valueOf(rows, "status"), "fail — replication: SQL thread stopped"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if got, want := valueOf(rows, "replication"), "SQL thread stopped; SQL errno 1062"; got != want {
			t.Errorf("replication = %q, want %q", got, want)
		}
	})
}

func TestAReplicaBehindItsSourceWarnsWithHowFarBehind(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, tc := range []struct {
			behind, status, replication string
		}{
			{"42", "ok", "replica of " + captured().source + ", 42s behind"},
			{"90", "warn — replication: 1m30s behind", "1m30s behind"},
			{"3600", "fail — replication: 1h behind", "1h behind"},
		} {
			f := newOverviewFake(t, scenario("replica"))
			f.setCell(t, captured().replicaStatus, captured().lagColumn, tc.behind)
			rows := f.compact(t)
			if got := valueOf(rows, "status"); got != tc.status {
				t.Errorf("%ss behind: status = %q, want %q", tc.behind, got, tc.status)
			}
			if got := valueOf(rows, "replication"); got != tc.replication {
				t.Errorf("%ss behind: replication = %q, want %q", tc.behind, got, tc.replication)
			}
		}
	})
}

// gradedRows is the rows a renderer colours for trouble, by their key: the word a row
// declares, or the one its text begins with.
func gradedRows(rows []view.Pair) string {
	var graded []string
	for i := range rows {
		if rows[i].Key == view.StatusKey {
			continue
		}
		word := view.KeyValue{Pairs: rows}.GradeWord(i)
		for _, trouble := range []string{gradeWarn, gradeFail, "could not be read"} {
			if strings.HasPrefix(word, trouble) {
				graded = append(graded, rows[i].Key+" "+trouble)
			}
		}
	}
	return strings.Join(graded, ", ")
}

// A tile colours a row by its grade and counts the ones that have one, so the row that
// is the cause declares the grade the verdict has, and no other row does.
func TestTheRowThatIsTheCauseCarriesTheGradeAndNoOtherDoes(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, tc := range []struct{ state, threads, want string }{
			{"replica", "12", ""},
			{"standalone", "12", ""},
			{"source", "12", ""},
			{"sql-error", "12", "replication fail"},
			{"replica", "130", "connections warn"},
			{"replica", "150", "connections fail"},
			{"sql-error", "130", "replication fail, connections warn"},
		} {
			f := newOverviewFake(t, scenario(tc.state))
			f.counters["Threads_connected"] = tc.threads
			if got := gradedRows(f.compact(t)); got != tc.want {
				t.Errorf("%s with %s connections: graded rows = %q, want %q", tc.state, tc.threads, got, tc.want)
			}
		}
	})
}

// The address and the database are names somebody chose, and one that begins with
// failover is not a failure.
func TestAServerIsNotGradedByTheWordItsNameBeginsWith(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("standalone"))
		fixedClock(t)
		in := map[string]any{"host": "failover-db.internal", "database": "warnings"}
		v, err := compactOverview(t.Context(), f.open(t), req(t, engine.NS+".overview", in))
		rows := pairRows(t, v, err)
		if got := valueOf(rows, "server"); !strings.HasPrefix(got, "failover-db.internal") {
			t.Fatalf("server = %q", got)
		}
		if got := gradedRows(rows); got != "" {
			t.Errorf("graded rows of the overview = %q, want none", got)
		}
		v, err = statusView(t.Context(), f.open(t), req(t, engine.NS+".status", in))
		if got := gradedRows(pairRows(t, v, err)); got != "" {
			t.Errorf("graded rows of the status = %q, want none", got)
		}
	})
}

func TestTheOtherReplicationRolesEachReadAsOneLine(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for state, want := range map[string]string{
			"source":     "source of 1 replica",
			"standalone": "standalone",
			"monitor":    "not a replica, binary log on",
		} {
			if got := valueOf(newOverviewFake(t, scenario(state)).compact(t), "replication"); got != want {
				t.Errorf("%s: replication = %q, want %q", state, got, want)
			}
		}
	})
}

func TestAccountWithoutTheReplicationGrantIsToldWhatItNeedsAndTheStatusSaysSo(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		rows := newOverviewFake(t, scenario("denied")).compact(t)
		if got, want := valueOf(rows, "replication"), "hidden from this account (needs "+captured().grant+")"; got != want {
			t.Errorf("replication = %q, want %q", got, want)
		}
		if got, want := valueOf(rows, "status"), "partial — replication hidden from this account"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if got := gradedRows(rows); got != "" {
			t.Errorf("graded rows = %q, want none: an ordinary account has nothing to repair", got)
		}
		if got := valueOf(rows, "connections"); got != "12 of 151, peak 40" {
			t.Errorf("connections = %q, a refused replication read took the other rows with it", got)
		}
	})
}

// The binary log is another privilege than the replica's threads on MariaDB. What was
// read of the replica is the row, and only a thread that is not doing its work grades it.
func TestAnAccountShownTheThreadsAndNotTheBinaryLogIsNotWarned(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		refuseTheBinaryLog := func(state string) *overviewFake {
			f := newOverviewFake(t, scenario(state))
			refused := 0
			for q, a := range f.fixture.Statements {
				// A server with no binary log is not asked about it.
				for _, row := range a.Rows {
					if len(row) == 2 && row[0] != nil && *row[0] == "log_bin" {
						on := "ON"
						row[1] = &on
					}
				}
				if strings.Contains(q, "BINARY LOG STATUS") || strings.Contains(q, "BINLOG STATUS") || strings.Contains(q, "MASTER STATUS") {
					f.fixture.Statements[q] = refusedAnswer(1227, "Access denied; you need (at least one of) the BINLOG MONITOR privilege(s)")
					refused++
				}
			}
			if refused == 0 {
				t.Fatalf("scenario %s asks no binary log to refuse", state)
			}
			return f
		}
		rows := refuseTheBinaryLog("replica").compact(t)
		if got, want := valueOf(rows, "status"), "partial — binary log status hidden from this account"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if got := valueOf(rows, "replication"); !strings.HasPrefix(got, "replica of ") || gradedRows(rows) != "" {
			t.Errorf("replication = %q, graded %q", got, gradedRows(rows))
		}
		rows = refuseTheBinaryLog("sql-error").compact(t)
		if got, want := valueOf(rows, "status"), "fail — replication: SQL thread stopped"; got != want {
			t.Errorf("status = %q, want the thread before what is hidden: %q", got, want)
		}
	})
}

// A refusal that is not a missing privilege is something to look at.
func TestAReplicationReadThatFailsIsAWarning(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("replica"))
		f.fixture.Statements[captured().replicaStatus] = refusedAnswer(1105, "Unknown error")
		rows := f.compact(t)
		if got, want := valueOf(rows, "status"), "warn — replication could not be read"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if got := gradedRows(rows); got != "replication could not be read" {
			t.Errorf("graded rows = %q", got)
		}
	})
}

func TestConnectionsAreGradedWhereTheShareIsWorthAWord(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, tc := range []struct {
			threads, status, connections string
		}{
			{"12", "ok", "12 of 151, peak 151"},
			{"128", "ok", "128 of 151, peak 151"},
			{"129", "warn — 85% of max_connections", "129 of 151, 85%, peak 151"},
			{"143", "warn — 94% of max_connections", "143 of 151, 94%, peak 151"},
			{"144", "fail — 95% of max_connections", "144 of 151, 95%, peak 151"},
			{"151", "fail — 100% of max_connections", "151 of 151, 100%, peak 151"},
		} {
			f := newOverviewFake(t, scenario("standalone"))
			f.counters["Threads_connected"], f.counters["Max_used_connections"] = tc.threads, "151"
			rows := f.compact(t)
			if got := valueOf(rows, "connections"); got != tc.connections {
				t.Errorf("%s threads: connections = %q, want %q", tc.threads, got, tc.connections)
			}
			if got := valueOf(rows, "status"); got != tc.status {
				t.Errorf("%s threads: status = %q, want %q", tc.threads, got, tc.status)
			}
		}
	})
}

// The names are the two servers' own: "Connection_errors_max_connections: the number of
// connections refused because the server max_connections limit was reached" and
// "Max_used_connections: the maximum number of connections that have been in use
// simultaneously since the server started" (MySQL 8.0, 8.4 and 9 reference manuals,
// Server Status Variables; MariaDB's page of the same name has both, for 10.6 on).
func TestAQuietServerSaysThatItOnceRanOutOfConnectionsAndIsNotGradedForIt(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("standalone"))
		f.counters["Max_used_connections"], f.counters["Connection_errors_max_connections"] = "152", "212"
		kv := f.compactView(t)
		if got, want := valueOf(kv.Pairs, "connections"), "12 of 151, 212 refused since start, peak 152"; got != want {
			t.Errorf("connections = %q, want %q", got, want)
		}
		if got := valueOf(kv.Pairs, "status"); got != "ok" || gradedRows(kv.Pairs) != "" {
			t.Errorf("status = %q, graded rows = %q: a burst with no date is not today's trouble", got, gradedRows(kv.Pairs))
		}
		for name, want := range map[string]float64{"connections": 12, "max_connections": 151, "connections_used_percent": 7,
			"peak_connections": 152, "refused_connections": 212} {
			if got, ok := kv.Numbers[name]; !ok || got != want {
				t.Errorf("%s = %v, want %v", name, got, want)
			}
		}
		// A fork that has neither says nothing about them.
		f = newOverviewFake(t, scenario("standalone"))
		delete(f.counters, "Max_used_connections")
		delete(f.counters, "Connection_errors_max_connections")
		if got, want := valueOf(f.compact(t), "connections"), "12 of 151"; got != want {
			t.Errorf("connections = %q, want %q", got, want)
		}
	})
}

func TestAFailBeatsAWarnWhicheverCameFirst(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("sql-error"))
		f.counters["Threads_connected"] = "140"
		if got, want := valueOf(f.compact(t), "status"), "fail — replication: SQL thread stopped"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		g := newOverviewFake(t, scenario("replica"))
		g.counters["Threads_connected"] = "150"
		g.setCell(t, captured().replicaStatus, captured().lagColumn, "90")
		if got, want := valueOf(g.compact(t), "status"), "fail — 99% of max_connections"; got != want {
			t.Errorf("status = %q, want the fail of the connections over the warn of the lag: %q", got, want)
		}
	})
}

func TestLockWaitsAreCountedAndLeftOutWhereTheServerHasNone(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("standalone"))
		f.counters["Innodb_row_lock_current_waits"] = "1"
		if got, want := valueOf(f.compact(t), "lock waits"), "1 transaction waiting on a row lock"; got != want {
			t.Errorf("lock waits = %q, want %q", got, want)
		}
		f = newOverviewFake(t, scenario("standalone"))
		f.counters["Innodb_row_lock_current_waits"] = "7"
		if got, want := valueOf(f.compact(t), "lock waits"), "7 transactions waiting on a row lock"; got != want {
			t.Errorf("lock waits = %q, want %q", got, want)
		}
		f = newOverviewFake(t, scenario("standalone"))
		delete(f.counters, "Innodb_row_lock_current_waits")
		if got := valueOf(f.compact(t), "lock waits"); got != "<no such row>" {
			t.Errorf("lock waits = %q on a server that does not report them, want no row", got)
		}
	})
}

// Threads_running counts the session that is counting it, so an idle server
// said 1; the row is for the other threads and the slow queries, and is not
// there when there are none.
func TestTheRunningRowLeavesOutTheCountingThreadAndIsThereOnlyWhenThereIsSomething(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, tc := range []struct {
			running, slow, want string
		}{
			{"1", "0", "<no such row>"},
			{"0", "0", "<no such row>"},
			{"2", "0", "1 thread running"},
			{"5", "0", "4 threads running"},
			{"1", "1", "1 slow query since start"},
			{"3", "250", "2 threads running, 250 slow queries since start"},
		} {
			f := newOverviewFake(t, scenario("standalone"))
			f.counters["Threads_running"], f.counters["Slow_queries"] = tc.running, tc.slow
			if got := valueOf(f.compact(t), "running"); got != tc.want {
				t.Errorf("running %s, slow %s: row = %q, want %q", tc.running, tc.slow, got, tc.want)
			}
		}
	})
}

// Read from MySQL 8.0.46, 8.4.13 and 9.7.4 and from MariaDB 10.6.28 and 11.8.10 with
// nothing connected but the reader: Threads_running is 2 with the event scheduler on
// and 1 with it off.
func TestTheEventSchedulerIsNotAThreadRunningAStatement(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, tc := range []struct{ scheduler, running, want string }{
			{"ON", "2", "<no such row>"},
			{"ON", "3", "1 thread running"},
			{"OFF", "1", "<no such row>"},
			{"DISABLED", "2", "1 thread running"},
		} {
			f := newOverviewFake(t, scenario("standalone"))
			f.scheduler, f.counters["Threads_running"] = tc.scheduler, tc.running
			if got := valueOf(f.compact(t), "running"); got != tc.want {
				t.Errorf("scheduler %s, %s running: row = %q, want %q", tc.scheduler, tc.running, got, tc.want)
			}
		}
	})
}

func TestAnIdleStandaloneServerHasTheFewestRows(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		rows := newOverviewFake(t, scenario("standalone")).compact(t)
		if got, want := keysOf(rows), "status,up since,replication,connections,lock waits,server"; got != want {
			t.Errorf("rows = %s, want %s", got, want)
		}
		if got := valueOf(rows, "status"); got != "ok" {
			t.Errorf("status = %q, want ok", got)
		}
	})
}

func TestAGroupReplicationMemberHasARowOfItsOwnAndStandaloneIsNotItsReplicationRow(t *testing.T) {
	rows := newOverviewFake(t, scenario("group-primary")).compact(t)
	if got, want := valueOf(rows, "cluster"), "online, and all 2 members are online"; got != want {
		t.Errorf("cluster = %q, want %q", got, want)
	}
	if got, want := valueOf(rows, "replication"), "not a replica"; got != want {
		t.Errorf("replication = %q, want %q", got, want)
	}
	if got, want := keysOf(rows), "status,up since,replication,connections,lock waits,cluster,server"; got != want {
		t.Errorf("rows = %s, want %s", got, want)
	}

	rows = newOverviewFake(t, scenario("group-minority")).compact(t)
	if got := valueOf(rows, "cluster"); !strings.HasPrefix(got, "sees 1 member of 2") {
		t.Errorf("cluster = %q, want the lost majority first", got)
	}
	if got, want := valueOf(rows, "status"), "fail — cluster: sees 1 member of 2"; got != want {
		t.Errorf("status = %q, want the lost majority as the verdict: %q", got, want)
	}

	rows = newOverviewFake(t, scenario("group-nogrant")).compact(t)
	if got, want := valueOf(rows, "cluster"), "hidden from this account (needs SELECT)"; got != want {
		t.Errorf("cluster = %q, want %q", got, want)
	}
	if got, want := valueOf(rows, "status"), "partial — cluster hidden from this account"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// MariaDB's own clustering layer, beside MySQL's Group Replication above.
func TestAGaleraNodeHasARowOfItsOwnAndOnlyWhereWsrepIsOn(t *testing.T) {
	rows := newOverviewFake(t, "mariadb-11.4-galera-synced").compact(t)
	if got, want := valueOf(rows, "cluster"), "in the primary component and synced with 3 members"; got != want {
		t.Errorf("cluster = %q, want %q", got, want)
	}
	if got, want := valueOf(rows, "replication"), "not a replica"; got != want {
		t.Errorf("replication = %q, want %q: a node of a cluster is not a standalone server", got, want)
	}
	if got, want := keysOf(rows), "status,up since,replication,connections,lock waits,cluster,server"; got != want {
		t.Errorf("rows = %s, want %s", got, want)
	}

	rows = newOverviewFake(t, "mariadb-11.4-standalone").compact(t)
	if got := valueOf(rows, "cluster"); got != "<no such row>" {
		t.Errorf("cluster = %q on a server without wsrep, want no row", got)
	}

	rows = newOverviewFake(t, "mariadb-11.4-galera-split").compact(t)
	if got := valueOf(rows, "cluster"); !strings.HasPrefix(got, "not in the primary component") {
		t.Errorf("cluster = %q, want the split first", got)
	}
	if got, want := valueOf(rows, "status"), "fail — cluster: not in the primary component"; got != want {
		t.Errorf("status = %q, want the split as the verdict: %q", got, want)
	}

	rows = newOverviewFake(t, "mariadb-11.4-galera-desynced").compact(t)
	if got, want := valueOf(rows, "status"), "warn — cluster: state Donor/Desynced"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// The counters and the replication are separate reads: one that cannot be made
// costs its rows, says why, and is named in the verdict, and the others stay.
func TestARowTheServerRefusesSaysSoAndTheOthersAreStillThere(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		denied := &mysql.MySQLError{Number: 1227, Message: "Access denied; you need the PROCESS privilege"}
		f := newOverviewFake(t, scenario("replica"))
		f.cErr = denied
		rows := f.compact(t)
		if got, want := keysOf(rows), "status,up since,replication,connections,server"; got != want {
			t.Fatalf("rows = %s, want %s", got, want)
		}
		for _, key := range []string{"up since", "connections"} {
			if got := valueOf(rows, key); !strings.HasPrefix(got, "could not be read — ") {
				t.Errorf("%s = %q, want it to say it could not be read", key, got)
			}
		}
		if got, want := valueOf(rows, "status"), "warn — status variables could not be read"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if got := valueOf(rows, "replication"); !strings.HasPrefix(got, "replica of ") {
			t.Errorf("replication = %q, a refused counter read took the replication row with it", got)
		}

		g := newOverviewFake(t, scenario("replica"))
		g.idErr = errors.New("connection reset by peer")
		rows = g.compact(t)
		if got := valueOf(rows, "connections"); !strings.HasPrefix(got, "could not be read — ") {
			t.Errorf("connections = %q without max_connections", got)
		}
		if got := valueOf(rows, "server"); !strings.HasSuffix(got, "version could not be read") {
			t.Errorf("server = %q, want the address and that the version could not be read", got)
		}
		if got, want := valueOf(rows, "status"), "warn — max_connections, version could not be read"; got != want {
			t.Errorf("status = %q, want %q", got, want)
		}
		if got := valueOf(rows, "up since"); got == "<no such row>" || strings.HasPrefix(got, "could not") {
			t.Errorf("up since = %q, the counters were readable", got)
		}
	})
}

func TestAServerThatAnswersNothingIsAnErrorAndNotAPageOfRefusals(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("replica"))
		gone := errors.New("connection reset by peer")
		f.idErr, f.cErr, f.databasesErr, f.processesErr = gone, gone, gone, gone
		f.fixture.Statements = map[string]fixtureAnswer{}
		fixedClock(t)
		for name, form := range map[string]func(context.Context, *sql.DB, plugin.Request) (view.View, error){
			"compact": compactOverview, "detail": detailedOverview,
		} {
			_, err := form(t.Context(), f.open(t), req(t, engine.NS+".overview", nil))
			var verr *view.Error
			if !errors.As(err, &verr) || !strings.HasPrefix(verr.Code, engine.NS+".conn.") {
				t.Errorf("%s: err = %v, want a mysql.conn error", name, err)
			}
		}
	})
}

// Whatever the server's state, the compact form is at most eight rows, led by
// the status, and none is wider than the 80 columns of a terminal: the sweep is
// every state a real server was captured in.
func TestEveryCapturedStateFitsATileOfEightLinesAtEightyColumns(t *testing.T) {
	all, err := filepath.Glob(filepath.Join("testdata", "replication", "*.json"))
	if err != nil || len(all) == 0 {
		t.Fatalf("no scenarios (%v)", err)
	}
	for _, p := range all {
		name := strings.TrimSuffix(filepath.Base(p), ".json")
		f := newOverviewFake(t, name)
		f.counters["Threads_connected"] = "150"
		f.counters["Threads_running"] = "9"
		f.counters["Slow_queries"] = "1234567"
		f.counters["Innodb_row_lock_current_waits"] = "12"
		f.counters["Max_used_connections"], f.counters["Connection_errors_max_connections"] = "151", "1234567"
		rows := f.compact(t)
		if len(rows) > 8 {
			t.Errorf("%s: %d rows, want at most eight: %s", name, len(rows), keysOf(rows))
		}
		if rows[0].Key != "status" {
			t.Errorf("%s: first row is %s, want the status", name, rows[0].Key)
		}
		for _, r := range rows {
			if line := r.Key + strings.Repeat(" ", max(13-len(r.Key), 2)) + r.Value; len([]rune(line)) > 80 {
				t.Errorf("%s: %s is %d columns: %q", name, r.Key, len([]rune(line)), line)
			}
		}
	}
}

// A row that does not fit a line is shortened where a reader loses least: the
// parentheses that explain a number first, then the end of the sentence, at a
// word and not through one.
func TestAWordyRowIsShortenedWithoutItsParenthesesThenAtAWord(t *testing.T) {
	for _, tc := range []struct {
		text  string
		width int
		want  string
	}{
		{"SQL thread stopped", 59, "SQL thread stopped"},
		{"SQL thread stopped; SQL errno 1062 (a duplicate key on the replica)", 59, "SQL thread stopped; SQL errno 1062"},
		{"not in the primary component — a split-brain risk: it must not be written to", 59, "not in the primary component — a split-brain risk: it must…"},
		{"averyveryverylongwordwithnospacesatalltobecutbythenumberofcolumns", 20, "averyveryverylongwo…"},
	} {
		got := fit(tc.text, tc.width)
		if got != tc.want {
			t.Errorf("fit(%q, %d) = %q, want %q", tc.text, tc.width, got, tc.want)
		}
		if n := len([]rune(got)); n > tc.width {
			t.Errorf("fit(%q, %d) is %d columns", tc.text, tc.width, n)
		}
	}
}

func (f *overviewFake) page(t *testing.T) view.Sections {
	t.Helper()
	fixedClock(t)
	v, err := detailedOverview(t.Context(), f.open(t), req(t, engine.NS+".overview", nil))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

func titlesOf(s view.Sections) string {
	titles := make([]string, len(s.Items))
	for i, item := range s.Items {
		titles[i] = item.Title
	}
	return strings.Join(titles, ",")
}

func sectionOf(t *testing.T, s view.Sections, title string) view.View {
	t.Helper()
	for _, item := range s.Items {
		if item.Title == title {
			return item.View
		}
	}
	t.Fatalf("no section %q in %s", title, titlesOf(s))
	return nil
}

// The page a tile opens says what the tile said, first and in the same words, and then
// what it left out.
func TestThePageOpensWithTheCompactFormAndAddsWhatItLeavesOut(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, state := range []string{"replica", "sql-error"} {
			fake := func() *overviewFake {
				f := newOverviewFake(t, scenario(state))
				f.counters["Slow_queries"] = "12"
				return f
			}
			v := fake().page(t)
			if got, want := titlesOf(v), "summary,status,replication,databases,activity"; got != want {
				t.Fatalf("sections = %s, want %s", got, want)
			}
			if tile, whole := fake().compact(t), sectionOf(t, v, "summary").(view.KeyValue).Pairs; !reflect.DeepEqual(tile, whole) {
				t.Errorf("the page's summary is\n%v\nand the tile\n%v", whole, tile)
			}
			status := sectionOf(t, v, "status").(view.KeyValue).Pairs
			for key, want := range map[string]string{
				"uptime": "14d 2h", "connections": "12 of 151", "slow queries": "12 since start", "version": captured().version,
			} {
				if got := valueOf(status, key); got != want {
					t.Errorf("status %s = %q, want %q", key, got, want)
				}
			}
		}
	})
}

// One section that could not be read cost the whole page, the replication that had been
// read included. It is a line in its place now, with the reason.
func TestASectionThatCannotBeReadIsALineInItsPlace(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		gone := errors.New("connection reset by peer")
		for title, refuse := range map[string]func(*overviewFake){
			"status":    func(f *overviewFake) { f.cErr = gone },
			"databases": func(f *overviewFake) { f.databasesErr = gone },
			"activity":  func(f *overviewFake) { f.processesErr = gone },
			"replication": func(f *overviewFake) {
				f.fixture.Statements["SELECT VERSION()"] = refusedAnswer(1105, "connection reset by peer")
			},
		} {
			f := newOverviewFake(t, scenario("replica"))
			refuse(f)
			v := f.page(t)
			if got, want := titlesOf(v), "summary,status,replication,databases,activity"; got != want {
				t.Errorf("%s refused: sections = %s, want %s", title, got, want)
			}
			text, ok := sectionOf(t, v, title).(view.Text)
			if !ok || !strings.HasPrefix(text.Body, "could not be read — ") || !strings.Contains(text.Body, "connection reset by peer") {
				t.Errorf("%s = %#v, want a line that says it could not be read and why", title, sectionOf(t, v, title))
			}
			if len(v.Warnings) == 0 {
				t.Errorf("%s refused: no warning keeps the code and the hint", title)
			}
		}
	})
}

// What a statement says is a value somebody stored, and the overview is read by anybody:
// it is not asked for, which is more than leaving it out of the table.
func TestTheOverviewNeverAsksForTheTextOfAStatement(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		f := newOverviewFake(t, scenario("replica"))
		f.page(t)
		if !f.askedFor("INFORMATION_SCHEMA.PROCESSLIST") {
			t.Fatal("the sessions were not asked for, so nothing was held to anything")
		}
		for _, q := range f.asked {
			if regexp.MustCompile(`(?i)\bINFO\b|trx_query`).MatchString(q) {
				t.Errorf("the overview asks for the text of a statement:\n%s", q)
			}
		}
	})
}
