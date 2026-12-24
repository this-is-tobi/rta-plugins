//go:build livepg

package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Against a real server, with the setup of the dump tests (the livepg tag, RTA_TEST_PG_PORT
// and RTA_TEST_PG_PASSWORD): what no fake can say, that the server runs these statements,
// that what a list shows is what they compare, and what it does with the signals.
//
// Every session signalled here is one the test opened.
func TestSessionsAgainstARealServer(t *testing.T) {
	ctx := context.Background()
	open := func(t *testing.T) (*pgx.Conn, int) {
		t.Helper()
		conn, verr := connect(ctx, reqFor(t, "pg.status", liveValues(t, nil)))
		if verr != nil {
			t.Fatal(verr)
		}
		t.Cleanup(func() { _ = conn.Close(ctx) })
		return conn, int(conn.PgConn().PID())
	}
	// listed is the Connected cell the overview has for a process.
	listed := func(t *testing.T, pid int) string {
		t.Helper()
		var text string
		conn, _ := open(t)
		if err := conn.QueryRow(ctx, "select "+connectedText+" from pg_stat_activity where pid = $1", pid).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	run := func(t *testing.T, id string, dry bool, values map[string]any) (view.KeyValue, *view.Error) {
		t.Helper()
		req := reqFor(t, id, liveValues(t, values))
		if dry {
			req = dryRunReqFor(t, id, liveValues(t, values))
		}
		v, err := findCapability(t, id).Run(ctx, req)
		var verr *view.Error
		if errors.As(err, &verr) {
			return view.KeyValue{}, verr
		} else if err != nil {
			t.Fatal(err)
		}
		return v.(view.KeyValue), nil
	}

	t.Run("a session idle in a transaction is previewed, then ended", func(t *testing.T) {
		victim, pid := open(t)
		if _, err := victim.Exec(ctx, "begin"); err != nil {
			t.Fatal(err)
		}
		which := map[string]any{"pid": pid, "connected": listed(t, pid)}
		preview, verr := run(t, "pg.session.end", true, which)
		if verr != nil || preview.Pairs[0].Key != "would end" {
			t.Fatalf("preview %+v %v", preview, verr)
		}
		if err := victim.Ping(ctx); err != nil {
			t.Fatalf("the preview ended the session: %v", err)
		}
		if _, verr := run(t, "pg.session.cancel", false, which); verr == nil || verr.Code != "pg.session.idle" {
			t.Errorf("cancelling a session that runs nothing: %v", verr)
		}
		done, verr := run(t, "pg.session.end", false, which)
		if verr != nil || done.Pairs[0].Key != "ended" {
			t.Fatalf("answer %+v %v", done, verr)
		}
		if err := victim.Ping(ctx); err == nil {
			t.Error("the session that was ended still answers")
		}
	})

	t.Run("a statement is cancelled and its session stays", func(t *testing.T) {
		victim, pid := open(t)
		stopped := make(chan error, 1)
		go func() { _, err := victim.Exec(ctx, "select pg_sleep(60)"); stopped <- err }()
		time.Sleep(500 * time.Millisecond)
		done, verr := run(t, "pg.session.cancel", false, map[string]any{"pid": pid, "connected": listed(t, pid)})
		if verr != nil || done.Pairs[0].Key != "cancelled" {
			t.Fatalf("answer %+v %v", done, verr)
		}
		if err := <-stopped; err == nil || !strings.Contains(err.Error(), "57014") {
			t.Errorf("the statement ended with %v, want 57014", err)
		}
		if err := victim.Ping(ctx); err != nil {
			t.Errorf("the session went with its statement: %v", err)
		}
	})

	t.Run("the pid alone is answered with the call that ends the session", func(t *testing.T) {
		victim, pid := open(t)
		_, verr := run(t, "pg.session.end", true, map[string]any{"pid": pid})
		if verr == nil || verr.Code != "pg.session.connected.missing" || !strings.Contains(verr.Hint, listed(t, pid)) {
			t.Errorf("%v, want pg.session.connected.missing with the moment in its hint", verr)
		}
		if err := victim.Ping(ctx); err != nil {
			t.Errorf("the session was signalled: %v", err)
		}
	})

	t.Run("a cancel is for the statement that was read", func(t *testing.T) {
		victim, pid := open(t)
		stopped := make(chan error, 1)
		go func() { _, err := victim.Exec(ctx, "select pg_sleep(2)"); stopped <- err }()
		time.Sleep(500 * time.Millisecond)
		conn, _ := open(t)
		s, err := readSession(ctx, conn, pid)
		if err != nil {
			t.Fatal(err)
		}
		earlier := s.queryStart.Add(-time.Microsecond)
		var sent bool
		if err := conn.QueryRow(ctx, cancelSession.sql, pid, *s.connected, &earlier).Scan(&sent); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("the statement answered %v %v, want no row", sent, err)
		}
		if err := <-stopped; err != nil {
			t.Errorf("another statement than the one named was cancelled: %v", err)
		}
	})

	t.Run("another moment is another session", func(t *testing.T) {
		victim, pid := open(t)
		_, verr := run(t, "pg.session.end", false, map[string]any{"pid": pid, "connected": "2026-01-01T00:00:00Z"})
		if verr == nil || verr.Code != "pg.session.changed" {
			t.Errorf("%v, want pg.session.changed", verr)
		}
		// And the statement that signals refuses it by itself.
		conn, _ := open(t)
		var sent bool
		err := conn.QueryRow(ctx, endSession.sql, pid, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).Scan(&sent)
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("the statement answered %v %v, want no row", sent, err)
		}
		if err := victim.Ping(ctx); err != nil {
			t.Errorf("the session was signalled: %v", err)
		}
	})

	t.Run("the server's processes and rta's own are left alone", func(t *testing.T) {
		conn, own := open(t)
		var checkpointer int
		if err := conn.QueryRow(ctx, "select pid from pg_stat_activity where backend_type = 'checkpointer'").
			Scan(&checkpointer); err != nil {
			t.Fatal(err)
		}
		if _, verr := run(t, "pg.session.end", false, map[string]any{"pid": checkpointer}); verr == nil ||
			verr.Code != "pg.session.server" {
			t.Errorf("the checkpointer: %v, want pg.session.server", verr)
		}
		req := reqFor(t, "pg.session.end", liveValues(t, map[string]any{"pid": own}))
		if _, err := endSession.run(ctx, conn, req, sessionAsked{pid: own}, settling); err == nil ||
			err.(*view.Error).Code != "pg.session.own" {
			t.Errorf("its own session: %v, want pg.session.own", err)
		}
	})

	t.Run("a role signals what the server lets it", func(t *testing.T) {
		admin(t, "postgres", "drop role if exists rta_watcher")
		admin(t, "postgres", "create role rta_watcher login password 'x'")
		t.Cleanup(func() { admin(t, "postgres", "drop role if exists rta_watcher") })
		_, pid := open(t)
		as := func(values map[string]any) map[string]any {
			values["user"], values["password"], values["database"], values["pid"] = "rta_watcher", "x", "postgres", pid
			return values
		}
		if _, verr := run(t, "pg.session.end", false, as(map[string]any{})); verr == nil || verr.Code != "pg.session.hidden" {
			t.Errorf("a role that may not see it: %v, want pg.session.hidden", verr)
		}
		admin(t, "postgres", "grant pg_read_all_stats, pg_signal_backend to rta_watcher")
		if _, verr := run(t, "pg.session.end", false, as(map[string]any{"connected": listed(t, pid)})); verr == nil || verr.Code != "pg.denied" ||
			!strings.Contains(verr.Hint, "superuser") {
			t.Errorf("a superuser's session: %v, want pg.denied", verr)
		}
	})

	t.Run("a read-only session may signal", func(t *testing.T) {
		victim, pid := open(t)
		conn, _ := open(t)
		if _, err := conn.Exec(ctx, "set default_transaction_read_only = on"); err != nil {
			t.Fatal(err)
		}
		req := reqFor(t, "pg.session.end", liveValues(t, map[string]any{"pid": pid, "connected": listed(t, pid)}))
		asked, verr := askedSession(req)
		if verr != nil {
			t.Fatal(verr)
		}
		if _, err := endSession.run(ctx, conn, req, asked, settling); err != nil {
			t.Errorf("a read-only session: %v", err)
		}
		if err := victim.Ping(ctx); err == nil {
			t.Error("the session that was ended still answers")
		}
	})

	t.Run("the list shows the moment a key hands over", func(t *testing.T) {
		_, pid := open(t)
		conn, _ := open(t)
		v, err := activityView(ctx, conn, reqFor(t, "pg.activity", liveValues(t, nil)))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range v.(view.Table).Rows {
			if row[0] == strconv.Itoa(pid) {
				if _, verr := run(t, "pg.session.end", true, map[string]any{"pid": pid, "connected": row[5]}); verr != nil {
					t.Errorf("the row's own moment %q is refused: %v", row[5], verr)
				}
				return
			}
		}
		t.Errorf("no row for process %d", pid)
	})
}
