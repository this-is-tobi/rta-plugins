package family

import (
	"context"
	"database/sql"
	"errors"
	"os"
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
		env := func(name string) string { return os.Getenv("RTA_TEST_" + strings.ToUpper(engine.NS) + "_" + name) }
		port, err := strconv.Atoi(env("PORT"))
		if err != nil {
			t.Skipf("no %s server: RTA_TEST_%s_PORT names none", engine.Product, strings.ToUpper(engine.NS))
		}
		ctx := context.Background()
		with := func(more map[string]any) map[string]any {
			values := map[string]any{"host": "127.0.0.1", "port": port, "user": "root", "password": env("PASSWORD")}
			for k, v := range more {
				values[k] = v
			}
			return values
		}
		// victim is a session of the test's, with its id and what the Host column has for it.
		victim := func() (conn *sql.Conn, id int, client string) {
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
		run := func(verb string, dry bool, values map[string]any) (view.KeyValue, *view.Error) {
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
