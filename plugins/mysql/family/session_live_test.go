package family

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Against a real server: what no fake can say, that it runs these statements, that it greets
// a connection with the number it has for it, and what it does with a KILL. Run by hand, per
// engine: RTA_TEST_MYSQL_PORT is its port on this machine and RTA_TEST_MYSQL_PASSWORD the
// root password, RTA_TEST_MARIADB_* for a MariaDB server. Skipped otherwise.
//
// Every session stopped here is one the test opened.
func TestLiveSessionsAreStopped(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		ctx := context.Background()
		victim, run, _ := liveSessions(t)
		conn, id, client := victim()
		which := map[string]any{"id": id, "client": client}
		if _, verr := run("end", false, map[string]any{"id": id, "client": "192.0.2.7:1"}); verr == nil ||
			verr.Code != engine.NS+".session.changed" {
			t.Errorf("another client's address: %v, want session.changed", verr)
		}
		if _, verr := run("cancel", false, which); verr == nil || verr.Code != engine.NS+".session.idle" {
			t.Errorf("a session that is asleep: %v, want session.idle", verr)
		}

		stopped := make(chan error, 1)
		go func() { _, err := conn.ExecContext(ctx, "DO SLEEP(60)"); stopped <- err }()
		time.Sleep(1500 * time.Millisecond)
		if v, verr := run("cancel", false, which); verr != nil || v.Pairs[0].Key != "cancelled" {
			t.Errorf("cancelling: %+v %v", v, verr)
		}
		select {
		case err := <-stopped:
			// SLEEP answers 1 when it is interrupted, or the statement is refused with 1317.
			var refused *mysql.MySQLError
			if err != nil && (!errors.As(err, &refused) || refused.Number != 1317) {
				t.Errorf("the statement ended with %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the statement still runs")
		}
		if err := conn.PingContext(ctx); err != nil {
			t.Errorf("the session went with its statement: %v", err)
		}

		if v, verr := run("end", true, which); verr != nil || v.Pairs[0].Key != "would end" {
			t.Errorf("the preview: %+v %v", v, verr)
		}
		if err := conn.PingContext(ctx); err != nil {
			t.Fatalf("the preview ended the session: %v", err)
		}
		if v, verr := run("end", false, which); verr != nil || v.Pairs[0].Key != "ended" {
			t.Errorf("ending: %+v %v", v, verr)
		}
		if err := conn.PingContext(ctx); err == nil {
			t.Error("the session that was ended still answers")
		}
		if _, verr := run("end", false, which); verr == nil || verr.Code != engine.NS+".session.missing" {
			t.Errorf("a session that is gone: %v, want session.missing", verr)
		}
	})
}

// What only the server says of a query that was stopped: that it lists the statement as this
// looks for it, whatever it cannot list of the rest, and has given it up once told. BENCHMARK
// never looks for its client, as SLEEP does on MySQL every few seconds.
func TestLiveAStoppedQueryIsStopped(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		victim, _, _ := liveSessions(t)
		watch, _, _ := victim()
		running := func() (n int) {
			t.Helper()
			if err := watch.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM INFORMATION_SCHEMA.PROCESSLIST "+
				"WHERE COMMAND <> 'Sleep' AND INFO LIKE '%a query that is stopped%' AND ID <> CONNECTION_ID()").Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		until := func(want int, within time.Duration) bool {
			t.Helper()
			for end := time.Now().Add(within); running() != want; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					return false
				}
			}
			return true
		}
		run := capabilityByID(t, engine.NS+".query").Run
		for name, behind := range map[string]string{
			"a statement":                           " ; \n",
			"one with a character of four bytes":    " /* \U0001F600 */",
			"one longer than what the server keeps": " /* " + strings.Repeat("x", 70_000) + " */",
		} {
			query := req(t, engine.NS+".query", liveValues(t, map[string]any{
				"sql": "\n/* it's */ SELECT BENCHMARK(1000000000, SHA2('a query that is stopped', 512))" + behind}))
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			back := make(chan error, 1)
			go func() { _, err := run(ctx, query); back <- err }()
			if !until(1, 10*time.Second) {
				t.Fatalf("%s: the query never ran", name)
			}
			stop()
			if err := <-back; err == nil {
				t.Errorf("%s: a call that was stopped came back with an answer", name)
			}
			if !until(0, time.Second) {
				t.Errorf("%s: the query still runs, with nobody to read it", name)
			}
		}
	})
}

// What only the server knows of its statements: that a number stops the one it is of and no
// other, and what it makes of one that has ended.
func TestLiveACancelStopsTheStatementItNamesAlone(t *testing.T) {
	useEngine(t, MariaDB)
	ctx := context.Background()
	victim, run, numberOf := liveSessions(t)
	conn, id, client := victim()
	cancelling := func(number string) map[string]any {
		statement, err := strconv.Atoi(number)
		if err != nil {
			t.Fatalf("the Query ID of session %d is %q", id, number)
		}
		return map[string]any{"id": id, "client": client, "statement": statement}
	}
	type answer struct {
		interrupted bool
		err         error
		took        time.Duration
	}
	sleeps := func(seconds int) chan answer {
		ended := make(chan answer, 1)
		go func() {
			var a answer
			since := time.Now()
			// As text: closing a prepared one takes a number too.
			a.err = conn.QueryRowContext(ctx, "SELECT SLEEP("+strconv.Itoa(seconds)+")").Scan(&a.interrupted)
			a.took = time.Since(since)
			ended <- a
		}()
		time.Sleep(700 * time.Millisecond)
		return ended
	}

	first := sleeps(60)
	old := numberOf(id)
	if v, verr := run("cancel", false, cancelling(old)); verr != nil || v.Pairs[0].Key != "cancelled" ||
		!strings.HasPrefix(v.Pairs[0].Value, "statement "+old+" of session ") || len(v.Warnings) > 0 {
		t.Fatalf("cancelling statement %s: %+v %v", old, v, verr)
	}
	select {
	case a := <-first:
		var refused *mysql.MySQLError
		if !a.interrupted && (!errors.As(a.err, &refused) || refused.Number != 1317) {
			t.Errorf("the statement ended with %+v", a)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the statement still runs")
	}
	if err := conn.PingContext(ctx); err != nil {
		t.Errorf("the session went with its statement: %v", err)
	}

	second := sleeps(3)
	if now := numberOf(id); now == old {
		t.Fatalf("both statements are number %s", now)
	}
	if v, verr := run("cancel", false, cancelling(old)); verr == nil || verr.Code != "mariadb.session.statement.changed" {
		t.Errorf("cancelling the statement before: %+v %v, want session.statement.changed", v, verr)
	}
	// Sent all the same, as where the statement ends between the reading and the KILL.
	other, _, _ := victim()
	var refused *mysql.MySQLError
	if _, err := other.ExecContext(ctx, "KILL QUERY ID "+old); !errors.As(err, &refused) || refused.Number != 1957 {
		t.Errorf("a KILL of the statement before: %v, want 1957", err)
	}
	current := numberOf(id)
	if a := <-second; a.interrupted || a.err != nil || a.took < 3*time.Second {
		t.Errorf("the statement after the one that was named ended with %+v", a)
	}

	// The session is asleep behind it, and still has its number.
	if _, err := other.ExecContext(ctx, "KILL QUERY ID "+current); err != nil {
		t.Errorf("a KILL of a statement that has just ended: %v", err)
	}
	s := session{id: int64(id)}
	s.statement, _ = strconv.ParseInt(current, 10, 64)
	if command, over, err := s.left(ctx, other); command != asleep || !over || err != nil {
		t.Errorf("the session is at %q then, its statement over: %v, %v", command, over, err)
	}
	if a := <-sleeps(1); a.interrupted || a.err != nil {
		t.Errorf("the next statement of that session ended with %+v", a)
	}

	// The same of a KILL that names the session, which is asleep by then.
	if _, err := other.ExecContext(ctx, "KILL QUERY "+strconv.Itoa(id)); err != nil {
		t.Errorf("a KILL of what a session runs that is asleep: %v", err)
	}
	s = session{id: int64(id)}
	if command, over, err := s.left(ctx, other); command != asleep || !over || err != nil {
		t.Errorf("the session is at %q then, what it ran over: %v, %v", command, over, err)
	}
	if a := <-sleeps(1); a.interrupted || a.err != nil {
		t.Errorf("the statement after that ended with %+v", a)
	}
}

// liveValues reach the engine's server, for a test that is skipped where there is none.
func liveValues(t *testing.T, more map[string]any) map[string]any {
	t.Helper()
	env := func(name string) string { return os.Getenv("RTA_TEST_" + strings.ToUpper(engine.NS) + "_" + name) }
	port, err := strconv.Atoi(env("PORT"))
	if err != nil {
		t.Skipf("no %s server: RTA_TEST_%s_PORT names none", engine.Product, strings.ToUpper(engine.NS))
	}
	values := map[string]any{"host": "127.0.0.1", "port": port, "user": "root", "password": env("PASSWORD")}
	maps.Copy(values, more)
	return values
}

// liveSessions opens sessions on that server and cancels and ends them: victim is one of the
// test's, with its id and what the Host column has for it, and numberOf what the list has for
// the number of its statement.
func liveSessions(t *testing.T) (victim func() (conn *sql.Conn, id int, client string),
	run func(verb string, dry bool, values map[string]any) (view.KeyValue, *view.Error), numberOf func(id int) string) {
	t.Helper()
	ctx := context.Background()
	with := func(more map[string]any) map[string]any { t.Helper(); return liveValues(t, more) }
	victim = func() (conn *sql.Conn, id int, client string) {
		t.Helper()
		db, verr := connect(ctx, req(t, engine.NS+".status", with(nil)))
		if verr != nil {
			t.Fatal(verr)
		}
		t.Cleanup(func() { _ = db.Close() })
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.QueryRowContext(ctx, "SELECT ID, HOST FROM INFORMATION_SCHEMA.PROCESSLIST WHERE ID = CONNECTION_ID()").
			Scan(&id, &client); err != nil {
			t.Fatal(err)
		}
		return conn, id, listed(client)
	}
	run = func(verb string, dry bool, values map[string]any) (view.KeyValue, *view.Error) {
		t.Helper()
		r := sessionReq(t, verb, with(values))
		act := endSession
		if verb == "cancel" {
			act = cancelSession
		}
		if dry {
			r = dryRunSession(t, verb, with(values))
		}
		v, err := act.onSession(ctx, r)
		var verr *view.Error
		if errors.As(err, &verr) {
			return view.KeyValue{}, verr
		} else if err != nil {
			t.Fatal(err)
		}
		return v.(view.KeyValue), nil
	}
	numberOf = func(id int) string {
		t.Helper()
		v, err := activityCapability().Run(ctx, req(t, engine.NS+".activity", with(nil)))
		if err != nil {
			t.Fatal(err)
		}
		list := v.(view.Table)
		statement := slices.IndexFunc(list.Columns, func(c view.Column) bool { return c.Name == "Statement" })
		for _, row := range list.Rows {
			if strings.Contains(row[statement], "INFORMATION_SCHEMA.PROCESSLIST") {
				t.Errorf("the list holds the connection that asks for it: %q", row)
			}
			if row[1] == "event_scheduler" {
				t.Errorf("the list holds the event scheduler: %q", row)
			}
			if row[0] == strconv.Itoa(id) {
				return row[slices.IndexFunc(list.Columns, func(c view.Column) bool { return c.Name == "Query ID" })]
			}
		}
		t.Fatalf("session %d is not on the list", id)
		return ""
	}
	return victim, run, numberOf
}
