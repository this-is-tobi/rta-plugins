package main

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// backend is one row of the pg_stat_activity a fake server answers from. A nil is a column
// the server left empty.
type backend struct {
	pid                              int32
	user, database, app, client      *string
	port                             *int32
	kind, state, waitType, waitEvent *string
	connected, queryStart            *time.Time
	transactionOpen, inState         *int64
	super                            bool
}

// activityServer is a server that holds sessions and ends or cancels the ones a statement
// finds.
//
// It applies a condition only where the statement it was sent has it, so a condition that is
// dropped from the SQL finds the row it was there to keep out, as it would on a server.
type activityServer struct {
	sessions []backend
	// own is the process that answers, which is rta's session.
	own int32
	// blind is a role that is not shown the sessions of others whole.
	blind bool
	// held is how many sessions wait for a lock of the one asked about, and heldErr what the
	// server says when that cannot be read.
	held    int64
	heldErr error
	// refuses is what the server answers a signal with, and finds none is a process that was
	// gone by the time the signal was sent, which the functions answer with false.
	refuses   error
	findsNone bool
	// before runs between the reading of a session and the signal to it, and after when a
	// signal has arrived, with the row it went to.
	before func(*activityServer)
	after  func(*activityServer, int)
	// lost is what every read answers once a signal has been sent.
	lost error

	signalled []string
	looked    int
}

func (s *activityServer) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("a session is one row")
}

func (s *activityServer) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	switch {
	case strings.Contains(sql, "pg_blocking_pids"):
		if s.heldErr != nil {
			return valueRow{err: s.heldErr}
		}
		return valueRow{vals: []any{s.held, !s.blind && s.held < waitersAsked}}
	case strings.Contains(sql, "pg_terminate_backend("):
		return s.signal("end", sql, args)
	case strings.Contains(sql, "pg_cancel_backend("):
		return s.signal("cancel", sql, args)
	}
	if len(s.signalled) > 0 {
		s.looked++
		if s.lost != nil {
			return valueRow{err: s.lost}
		}
	}
	i := s.find(sql, args)
	if i < 0 {
		return valueRow{err: pgx.ErrNoRows}
	}
	b := s.sessions[i]
	if strings.Contains(sql, "rolsuper") {
		return columns(b.user, b.database, b.app, b.client, b.port, b.kind, b.state, b.waitType,
			b.waitEvent, b.connected, b.queryStart, b.transactionOpen, b.inState, b.pid == s.own, b.super)
	}
	return columns(b.state, b.queryStart)
}

func (s *activityServer) signal(verb, sql string, args []any) pgx.Row {
	if s.before != nil {
		s.before(s)
	}
	i := s.find(sql, args)
	if i < 0 {
		return valueRow{err: pgx.ErrNoRows}
	}
	if s.refuses != nil {
		return valueRow{err: s.refuses}
	}
	if s.findsNone {
		return valueRow{vals: []any{false}}
	}
	s.signalled = append(s.signalled, verb+" "+*orNone(s.sessions[i].user))
	if s.after != nil {
		s.after(s, i)
	}
	return valueRow{vals: []any{true}}
}

// find is the index of the session the conditions of sql keep, and -1 for none.
func (s *activityServer) find(sql string, args []any) int {
	return slices.IndexFunc(s.sessions, func(b backend) bool {
		if strings.Contains(sql, "pid = $1") && int(b.pid) != args[0].(int) {
			return false
		}
		if strings.Contains(sql, "backend_start = $2") && (b.connected == nil || !b.connected.Equal(args[1].(time.Time))) {
			return false
		}
		if strings.Contains(sql, "backend_type = 'client backend'") && *orNone(b.kind) != "client backend" {
			return false
		}
		if strings.Contains(sql, "pid <> pg_backend_pid()") && b.pid == s.own {
			return false
		}
		if strings.Contains(sql, "query_start is not distinct from $3") {
			if began, _ := args[2].(*time.Time); !sameMoment(b.queryStart, began) {
				return false
			}
		}
		if strings.Contains(sql, "state in ('active'") &&
			!slices.Contains([]string{"active", "fastpath function call", "disabled"}, *orNone(b.state)) {
			return false
		}
		return true
	})
}

// columns is a row of what the pointers among vals point at, and a NULL for one that is nil.
func columns(vals ...any) pgx.Row {
	for i, v := range vals {
		if p := reflect.ValueOf(v); p.Kind() == reflect.Pointer {
			vals[i] = nil
			if !p.IsNil() {
				vals[i] = p.Elem().Interface()
			}
		}
	}
	return valueRow{vals: vals}
}

func orNone(s *string) *string {
	if s == nil {
		return new("")
	}
	return s
}

var sessionSince = time.Date(2026, 12, 24, 9, 58, 3, 120456000, time.UTC)

const sessionSinceText = "2026-12-24T09:58:03.120456Z"

// stuck is a session of an application that has been idle in a transaction for an hour.
func stuck() backend {
	return backend{pid: 4242, user: new("app"), database: new("orders"), app: new("billing-worker"),
		client: new("10.42.3.17"), port: new(int32(51324)), kind: new("client backend"),
		state: new("idle in transaction"), waitType: new("Client"), waitEvent: new("ClientRead"),
		connected: new(sessionSince), queryStart: new(sessionSince.Add(time.Hour)),
		transactionOpen: new(int64(4980)), inState: new(int64(3720))}
}

// running is the same session at work.
func running() backend {
	b := stuck()
	b.state, b.waitType, b.waitEvent, b.inState = new("active"), new("IO"), new("DataFileRead"), new(int64(720))
	return b
}

func server(sessions ...backend) *activityServer {
	return &activityServer{sessions: sessions, own: 9999, held: 3}
}

// obeys ends or cancels as a server does that acts on a signal at once.
func (s *activityServer) obeys() *activityServer {
	s.after = func(s *activityServer, i int) {
		if strings.HasPrefix(s.signalled[len(s.signalled)-1], "end") {
			s.sessions = slices.Delete(s.sessions, i, i+1)
			return
		}
		s.sessions[i].state = new("idle in transaction (aborted)")
	}
	return s
}

// atOnce is how long a test waits for what a signal did.
var atOnce = patience{every: time.Millisecond, limit: 100 * time.Millisecond}

func actOn(t *testing.T, s *activityServer, id string, req plugin.Request) (view.View, *view.Error) {
	t.Helper()
	asked, verr := askedSession(req)
	if verr != nil {
		return nil, verr
	}
	act := endSession
	if id == "pg.session.cancel" {
		act = cancelSession
	}
	v, err := act.run(context.Background(), s, req, asked, atOnce)
	if err != nil {
		if !errors.As(err, &verr) {
			t.Fatalf("%s: %T is no *view.Error: %v", id, err, err)
		}
		return nil, verr
	}
	return v, nil
}

var theStuckOne = map[string]any{"pid": 4242, "connected": sessionSinceText}

// Who it was is said before and after alike, since the preview is what a person agrees to and
// the answer is what they tell the owner of the application.
func TestTheEndOfASessionSaysWhoItWas(t *testing.T) {
	s := server(stuck()).obeys()
	v, verr := actOn(t, s, "pg.session.end", reqFor(t, "pg.session.end", theStuckOne))
	if verr != nil {
		t.Fatal(verr)
	}
	got := v.(view.KeyValue)
	if first := got.Pairs[0]; first.Key != "ended" || first.Value != "pid 4242 (app on orders)" {
		t.Errorf("the answer opens with %+v, want what was ended and whose it was", first)
	}
	want := map[string]string{
		"ended":       "pid 4242 (app on orders)",
		"user":        "app",
		"database":    "orders",
		"application": "billing-worker",
		"client":      "10.42.3.17:51324",
		"state":       "idle in transaction for 1h2m",
		"transaction": "open for 1h23m, rolled back with the session",
		"holds up":    "3 sessions waiting for a lock",
		"connected":   sessionSinceText,
	}
	if pairs := pairsOf(t, v, nil); !reflect.DeepEqual(pairs, want) {
		t.Errorf("got  %v\nwant %v", pairs, want)
	}
	if len(got.Warnings) > 0 {
		t.Errorf("a session that is gone warns: %+v", got.Warnings)
	}
	if want := []string{"end app"}; !slices.Equal(s.signalled, want) {
		t.Errorf("signalled %q, want %q", s.signalled, want)
	}
}

func TestACancelledStatementLeavesItsSession(t *testing.T) {
	s := server(running()).obeys()
	v, verr := actOn(t, s, "pg.session.cancel", reqFor(t, "pg.session.cancel", theStuckOne))
	if verr != nil {
		t.Fatal(verr)
	}
	pairs := pairsOf(t, v, nil)
	for key, want := range map[string]string{
		"cancelled":   "what pid 4242 ran (app on orders)",
		"state":       "active for 12m",
		"transaction": "open for 1h23m",
		"now":         "idle in transaction (aborted), still connected",
	} {
		if pairs[key] != want {
			t.Errorf("%s is %q, want %q", key, pairs[key], want)
		}
	}
	if want := []string{"cancel app"}; !slices.Equal(s.signalled, want) {
		t.Errorf("signalled %q, want %q", s.signalled, want)
	}
}

// A dry run answers with the page the act answers with, and signals nothing.
func TestAPreviewSaysWhoAndSignalsNobody(t *testing.T) {
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		s := server(session).obeys()
		v, verr := actOn(t, s, id, dryRunReqFor(t, id, theStuckOne))
		if verr != nil {
			t.Fatalf("%s: %v", id, verr)
		}
		if len(s.signalled) > 0 {
			t.Errorf("%s: a dry run signalled %q", id, s.signalled)
		}
		first := v.(view.KeyValue).Pairs[0]
		if !strings.HasPrefix(first.Key, "would ") || !strings.Contains(first.Value, "pid 4242") {
			t.Errorf("%s: the preview opens with %+v", id, first)
		}
		pairs := pairsOf(t, v, nil)
		for _, key := range []string{"user", "database", "application", "client", "state", "transaction", "holds up", "connected"} {
			if pairs[key] == "" {
				t.Errorf("%s: the preview does not say the %s: %v", id, key, pairs)
			}
		}
	}
}

// The process id is given again to another session, so a row that has been on a screen for a
// minute may name somebody else's.
func TestAProcessIDThatWasGivenAgainIsNotSignalled(t *testing.T) {
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		session.connected = new(sessionSince.Add(time.Microsecond))
		s := server(session).obeys()
		_, verr := actOn(t, s, id, reqFor(t, id, theStuckOne))
		if verr == nil || verr.Code != "pg.session.changed" || len(s.signalled) > 0 {
			t.Errorf("%s: %+v, signalled %q; want pg.session.changed and nobody signalled", id, verr, s.signalled)
			continue
		}
		if !strings.Contains(verr.Message, "2026-12-24T09:58:03.120457Z") {
			t.Errorf("%s: %q does not say when the session there now connected", id, verr.Message)
		}
	}
}

// The same between the reading and the signal, which are two moments: the statement that
// signals asks for the session that was read, with a time given and without one.
func TestASessionReplacedWhileItWasReadIsNotSignalled(t *testing.T) {
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		for name, given := range map[string]map[string]any{"with its time": theStuckOne, "by its pid alone": {"pid": 4242}} {
			s := server(session).obeys()
			s.before = func(s *activityServer) { s.sessions[0].connected = new(sessionSince.Add(time.Minute)) }
			_, verr := actOn(t, s, id, reqFor(t, id, given))
			if verr == nil || len(s.signalled) > 0 {
				t.Errorf("%s %s: %+v, signalled %q; want a refusal and nobody signalled", id, name, verr, s.signalled)
			}
		}
		s := server(session).obeys()
		s.before = func(s *activityServer) { s.sessions[0].kind = new("walsender") }
		if _, verr := actOn(t, s, id, reqFor(t, id, theStuckOne)); verr == nil || len(s.signalled) > 0 {
			t.Errorf("%s: the statement that signals takes a server process: %+v, signalled %q", id, verr, s.signalled)
		}
	}
}

// The first moment there is parses as the zero time, which is a moment like any other one and
// not the sign that none was given.
func TestTheZeroTimeIsAMomentThatWasGiven(t *testing.T) {
	for _, text := range []string{"0001-01-01T00:00:00Z", "0001-01-01 00:00:00Z", "0001-01-01T05:00:00+05:00"} {
		for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
			given := map[string]any{"pid": 4242, "connected": text}
			for name, req := range map[string]plugin.Request{"an agent": mcpReqFor(t, id, given), "a person": reqFor(t, id, given)} {
				s := server(session).obeys()
				if _, verr := actOn(t, s, id, req); verr == nil || verr.Code != "pg.session.changed" || len(s.signalled) > 0 {
					t.Errorf("%s by %s, connected %s: %+v, signalled %q; want pg.session.changed", id, name, text, verr, s.signalled)
				}
			}
		}
	}
}

// The command line runs a call twice, for the preview and after the yes, with the same
// inputs: by a process id alone the yes to one session would end the one that has the id by
// then. The refusal says who that is, and is the call to make.
func TestEndingByTheProcessIDAloneIsAnsweredWithTheCallThatNamesTheSession(t *testing.T) {
	alone := map[string]any{"pid": 4242, "host": "db.internal"}
	for name, req := range map[string]plugin.Request{
		"a dry run": dryRunReqFor(t, "pg.session.end", alone), "the call": reqFor(t, "pg.session.end", alone),
	} {
		s := server(stuck()).obeys()
		_, verr := actOn(t, s, "pg.session.end", req)
		if verr == nil || verr.Code != "pg.session.connected.missing" || verr.Input != "connected" || len(s.signalled) > 0 {
			t.Errorf("%s: %+v, signalled %q; want pg.session.connected.missing", name, verr, s.signalled)
			continue
		}
		for _, said := range []string{"4242", "app on orders", sessionSinceText} {
			if !strings.Contains(verr.Message, said) {
				t.Errorf("%s: %q does not say %s", name, verr.Message, said)
			}
		}
		if want := "`rta pg session end 4242 --connected " + sessionSinceText + " --host db.internal --port 5432 --user postgres --database postgres`"; !strings.Contains(verr.Hint, want) {
			t.Errorf("%s: %q is not the call to copy, %s", name, verr.Hint, want)
		}
	}
	// What a process is comes first: there is no call that ends the server's own.
	walsender := stuck()
	walsender.kind = new("walsender")
	if _, verr := actOn(t, server(walsender), "pg.session.end", reqFor(t, "pg.session.end", alone)); verr == nil ||
		verr.Code != "pg.session.server" {
		t.Errorf("a walsender: %+v, want pg.session.server", verr)
	}
	// A cancel asks nothing first, and what it stops can be run again.
	s := server(running()).obeys()
	if _, verr := actOn(t, s, "pg.session.cancel", reqFor(t, "pg.session.cancel", alone)); verr != nil || len(s.signalled) != 1 {
		t.Errorf("a cancel by the pid alone: %+v, signalled %q", verr, s.signalled)
	}
}

// The statement that was read can be finished, and the next one of the same session at work,
// by the time the signal is sent.
func TestACancelIsForTheStatementThatWasRead(t *testing.T) {
	for name, next := range map[string]*time.Time{"another one": new(sessionSince.Add(2 * time.Hour)), "none the server tracks": nil} {
		s := server(running()).obeys()
		s.before = func(s *activityServer) { s.sessions[0].queryStart = next }
		_, verr := actOn(t, s, "pg.session.cancel", reqFor(t, "pg.session.cancel", theStuckOne))
		if verr == nil || verr.Code != "pg.session.idle" || !strings.Contains(verr.Message, "finished what it ran") || len(s.signalled) > 0 {
			t.Errorf("%s: %+v, signalled %q; want it said that the statement finished", name, verr, s.signalled)
		}
	}
	// With track_activities off the server has no moment for either, and that is the same.
	untracked := running()
	untracked.state, untracked.queryStart = new("disabled"), nil
	s := server(untracked)
	if _, verr := actOn(t, s, "pg.session.cancel", reqFor(t, "pg.session.cancel", theStuckOne)); verr != nil || len(s.signalled) != 1 {
		t.Errorf("a session that is not tracked: %+v, signalled %q", verr, s.signalled)
	}
}

func TestASessionThatIsGoneIsSaidToBe(t *testing.T) {
	for _, id := range []string{"pg.session.end", "pg.session.cancel"} {
		_, verr := actOn(t, server(), id, reqFor(t, id, theStuckOne))
		if verr == nil || verr.Code != "pg.session.missing" || !strings.Contains(verr.Message, "4242") ||
			!strings.Contains(verr.Hint, "finished") {
			t.Errorf("%s: %+v, want pg.session.missing that says it may have finished", id, verr)
		}
	}
	s := server(stuck()).obeys()
	s.before = func(s *activityServer) { s.sessions = nil }
	if _, verr := actOn(t, s, "pg.session.end", reqFor(t, "pg.session.end", theStuckOne)); verr == nil ||
		verr.Code != "pg.session.missing" {
		t.Errorf("gone between the reading and the signal: %+v, want pg.session.missing", verr)
	}
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		s := server(session)
		s.findsNone = true
		if _, verr := actOn(t, s, id, reqFor(t, id, theStuckOne)); verr == nil || verr.Code != "pg.session.missing" {
			t.Errorf("%s: a signal the server could not send: %+v, want pg.session.missing", id, verr)
		}
	}
}

func TestTheSessionThatAsksIsNotItsOwnTarget(t *testing.T) {
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		s := server(session).obeys()
		s.own = 4242
		_, verr := actOn(t, s, id, reqFor(t, id, theStuckOne))
		if verr == nil || verr.Code != "pg.session.own" || len(s.signalled) > 0 {
			t.Errorf("%s: %+v, signalled %q; want pg.session.own", id, verr, s.signalled)
		}
		// Behind a pooler the statement that signals can run on another server connection than
		// the one that read, and that one can be the target.
		s = server(session).obeys()
		s.before = func(s *activityServer) { s.own = 4242 }
		if _, verr := actOn(t, s, id, reqFor(t, id, theStuckOne)); verr == nil || len(s.signalled) > 0 {
			t.Errorf("%s: the process that signals became the target and was signalled", id)
		}
	}
}

// Every process that is not a client's is refused by what it is, whatever its state.
func TestAServerProcessIsNotASession(t *testing.T) {
	for _, kind := range []string{"walsender", "checkpointer", "autovacuum launcher", "autovacuum worker",
		"logical replication worker", "logical replication launcher", "parallel worker", "background writer",
		"walwriter", "walreceiver", "startup", "archiver", "walsummarizer", "pg_cron launcher"} {
		for _, id := range []string{"pg.session.end", "pg.session.cancel"} {
			session := running()
			session.kind = &kind
			s := server(session).obeys()
			_, verr := actOn(t, s, id, reqFor(t, id, theStuckOne))
			if verr == nil || verr.Code != "pg.session.server" || !strings.Contains(verr.Message, kind) || len(s.signalled) > 0 {
				t.Errorf("%s on a %s: %+v, signalled %q; want pg.session.server naming it", id, kind, verr, s.signalled)
			}
		}
	}
}

// What the server hides from a role is not guessed: with neither its type nor its start, a
// process could be anybody's, and a row the list shows without them hands the word it shows.
func TestASessionTheRoleMayNotSeeIsNotSignalledBlind(t *testing.T) {
	hidden := backend{pid: 4242, user: new("app"), database: new("orders")}
	for id := range map[string]bool{"pg.session.end": true, "pg.session.cancel": true} {
		for _, given := range []map[string]any{{"pid": 4242}, theStuckOne, {"pid": 4242, "connected": hiddenSession}} {
			s := server(hidden).obeys()
			_, verr := actOn(t, s, id, reqFor(t, id, given))
			if verr == nil || verr.Code != "pg.session.hidden" || !strings.Contains(verr.Hint, "pg_read_all_stats") ||
				len(s.signalled) > 0 {
				t.Errorf("%s with %v: %+v, signalled %q; want pg.session.hidden", id, given, verr, s.signalled)
			}
		}
	}
}

// PostgreSQL takes the signal to cancel for a session that runs nothing, answers true, and
// does nothing with it.
func TestThereIsNothingToCancelInASessionThatRunsNothing(t *testing.T) {
	for _, state := range []string{"idle", "idle in transaction", "idle in transaction (aborted)"} {
		session := stuck()
		session.state = &state
		if state == "idle" {
			session.transactionOpen = nil
		}
		s := server(session).obeys()
		_, verr := actOn(t, s, "pg.session.cancel", reqFor(t, "pg.session.cancel", theStuckOne))
		if verr == nil || verr.Code != "pg.session.idle" || !strings.Contains(verr.Message, state) || len(s.signalled) > 0 {
			t.Errorf("%s: %+v, signalled %q; want pg.session.idle naming the state", state, verr, s.signalled)
			continue
		}
		if holds := strings.Contains(verr.Hint, "pg session end"); holds != (state != "idle") {
			t.Errorf("%s: the hint is %q; ending is named only where a transaction is held open", state, verr.Hint)
		}
	}
	s := server(running()).obeys()
	s.before = func(s *activityServer) { s.sessions[0].state = new("idle") }
	if _, verr := actOn(t, s, "pg.session.cancel", reqFor(t, "pg.session.cancel", theStuckOne)); verr == nil ||
		verr.Code != "pg.session.idle" || len(s.signalled) > 0 {
		t.Errorf("a statement that finished meanwhile: %+v, signalled %q; want pg.session.idle", verr, s.signalled)
	}
	// With track_activities off the server does not know the state, and the signal is the
	// only way to find out.
	session := running()
	session.state = new("disabled")
	if _, verr := actOn(t, server(session).obeys(), "pg.session.cancel",
		reqFor(t, "pg.session.cancel", theStuckOne)); verr != nil {
		t.Errorf("a session whose state is not tracked: %v", verr)
	}
}

// true says that the signal was sent. What came of it is looked for, for a moment.
func TestASignalSentIsNotASessionEnded(t *testing.T) {
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		s := server(session)
		v, verr := actOn(t, s, id, reqFor(t, id, theStuckOne))
		if verr != nil {
			t.Fatalf("%s: %v", id, verr)
		}
		got := v.(view.KeyValue)
		if first := got.Pairs[0]; first.Key != "signalled" {
			t.Errorf("%s: a session that did not obey is answered %+v", id, first)
		}
		if len(got.Warnings) != 1 || got.Warnings[0].Code != "pg.session.pending" {
			t.Errorf("%s: warnings %+v, want pg.session.pending", id, got.Warnings)
		}
		if s.looked < 2 {
			t.Errorf("%s: looked %d times, want again after a moment", id, s.looked)
		}
	}
	// One that obeys late is seen to have.
	s := server(stuck())
	s.after = func(s *activityServer, _ int) {}
	slow := &lateServer{activityServer: s, goneAfter: 3}
	req := reqFor(t, "pg.session.end", theStuckOne)
	asked, _ := askedSession(req)
	v, err := endSession.run(context.Background(), slow, req, asked, patience{every: time.Millisecond, limit: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if first := v.(view.KeyValue).Pairs[0]; first.Key != "ended" {
		t.Errorf("a session that went a moment later is answered %+v", first)
	}
}

// lateServer lets a session go at the read numbered goneAfter.
type lateServer struct {
	*activityServer
	goneAfter int
}

func (s *lateServer) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if s.looked >= s.goneAfter {
		s.sessions = nil
	}
	return s.activityServer.QueryRow(ctx, sql, args...)
}

// A signal that went out is not taken back by a read that failed after it.
func TestASignalWhoseEndCannotBeReadIsStillSaidToBeSent(t *testing.T) {
	s := server(stuck())
	s.lost = errors.New("unexpected EOF")
	v, verr := actOn(t, s, "pg.session.end", reqFor(t, "pg.session.end", theStuckOne))
	if verr != nil {
		t.Fatalf("a signal that was sent is answered as a failure: %v", verr)
	}
	got := v.(view.KeyValue)
	if got.Pairs[0].Key != "signalled" || len(got.Warnings) != 1 || got.Warnings[0].Code != "pg.session.unread" {
		t.Errorf("%+v %+v, want the signal and a warning that says what is not known", got.Pairs[0], got.Warnings)
	}
}

// lostAnswer takes a signal and loses the connection before it says so.
type lostAnswer struct {
	*activityServer
	with error
}

func (s lostAnswer) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := s.activityServer.QueryRow(ctx, sql, args...)
	if strings.Contains(sql, "_backend(pid)") {
		return valueRow{err: s.with}
	}
	return row
}

// unsent is the driver's word that nothing of a statement left this machine.
type unsent struct{ error }

func (unsent) SafeToRetry() bool { return true }

// An error reads as nothing done, and here the session may be ending.
func TestASignalWhoseAnswerIsLostMayHaveArrived(t *testing.T) {
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		act := map[string]sessionAct{"pg.session.end": endSession, "pg.session.cancel": cancelSession}[id]
		req := reqFor(t, id, theStuckOne)
		asked, _ := askedSession(req)
		for name, tc := range map[string]struct {
			with error
			code string
		}{
			"the connection broke":         {io.ErrUnexpectedEOF, "pg.session.unanswered"},
			"the caller waited no longer":  {context.DeadlineExceeded, "pg.session.unanswered"},
			"rta's own session was ended":  {&pgconn.PgError{Severity: "FATAL", Code: "57P01", Message: "terminating connection"}, "pg.session.unanswered"},
			"the statement was stopped":    {&pgconn.PgError{Severity: "ERROR", Code: "57014", Message: "canceling statement"}, "pg.session.unanswered"},
			"nothing left this machine":    {unsent{io.ErrClosedPipe}, "pg.conn.failed"},
			"the server refused the query": {&pgconn.PgError{Severity: "ERROR", Code: "42883", Message: "no such function"}, "pg.query.failed"},
		} {
			_, err := act.run(t.Context(), lostAnswer{server(session).obeys(), tc.with}, req, asked, atOnce)
			var verr *view.Error
			if !errors.As(err, &verr) || verr.Code != tc.code {
				t.Errorf("%s, %s: %+v, want %s", id, name, err, tc.code)
				continue
			}
			if tc.code == "pg.session.unanswered" && (!strings.Contains(verr.Message, "may have arrived") ||
				!strings.Contains(verr.Message, "4242") || !strings.Contains(verr.Hint, "pg activity")) {
				t.Errorf("%s, %s: %q, %q; want that it may have arrived and what shows it", id, name, verr.Message, verr.Hint)
			}
		}
	}
}

// silentAfter answers until a signal went out, and then the number of looks it is given and
// nothing after them.
type silentAfter struct {
	*activityServer
	looks int
}

func (s silentAfter) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if len(s.signalled) > 0 && s.looked >= s.looks && !strings.Contains(sql, "_backend(pid)") {
		<-ctx.Done()
		return valueRow{err: ctx.Err()}
	}
	return s.activityServer.QueryRow(ctx, sql, args...)
}

// The time to look runs out in the middle of a read as often as between two, and what the
// read before it saw is known all the same.
func TestAServerThatFallsSilentAfterTheSignalDoesNotKeepTheCall(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
		act := map[string]sessionAct{"pg.session.end": endSession, "pg.session.cancel": cancelSession}[id]
		for looks, want := range []string{"pg.session.unread", "pg.session.pending"} {
			req := reqFor(t, id, theStuckOne)
			asked, _ := askedSession(req)
			v, err := act.run(ctx, silentAfter{server(session), looks}, req, asked, atOnce)
			if ctx.Err() != nil {
				t.Fatalf("%s: the look lasted as long as the caller waits", id)
			}
			if err != nil {
				t.Fatalf("%s: a signal that was sent is answered as a failure: %v", id, err)
			}
			if got := v.(view.KeyValue); got.Pairs[0].Key != "signalled" || len(got.Warnings) != 1 || got.Warnings[0].Code != want {
				t.Errorf("%s, silent after %d looks: %+v %+v, want the signal and %s", id, looks, got.Pairs[0], got.Warnings, want)
			}
		}
	}
}

// 42501 is the server's answer to a role that may not signal the session, and which role may
// depends on whose it is.
func TestARefusedSignalSaysWhichRoleMaySendIt(t *testing.T) {
	for name, tc := range map[string]struct {
		super      bool
		want, lack string
	}{
		"another role's": {false, "pg_signal_backend", "is for a superuser"},
		"a superuser's":  {true, "is for a superuser", "pg_signal_backend"},
	} {
		for id, session := range map[string]backend{"pg.session.end": stuck(), "pg.session.cancel": running()} {
			session.super = tc.super
			s := server(session)
			s.refuses = &pgconn.PgError{Code: "42501", Message: "permission denied to terminate process"}
			_, verr := actOn(t, s, id, reqFor(t, id, theStuckOne))
			if verr == nil || verr.Code != "pg.denied" || !strings.Contains(verr.Hint, tc.want) ||
				strings.Contains(verr.Hint, tc.lack) {
				t.Errorf("%s on %s session: %+v, want pg.denied with a hint naming %s", id, name, verr, tc.want)
			}
		}
	}
}

// How many it holds up is a bonus on the page, and says what it is where the role is not
// shown every session.
func TestWhatASessionHoldsUpIsSaidAsFarAsItIsKnown(t *testing.T) {
	for name, tc := range map[string]struct {
		server activityServer
		want   string
	}{
		"nobody":                          {activityServer{}, ""},
		"one":                             {activityServer{held: 1}, "1 session waiting for a lock"},
		"more than are asked":             {activityServer{held: waitersAsked}, "at least 20 sessions waiting for a lock"},
		"a role that sees few":            {activityServer{held: 2, blind: true}, "at least 2 sessions waiting for a lock"},
		"a role that sees none that wait": {activityServer{blind: true}, ""},
		"a server that will not say":      {activityServer{heldErr: errors.New("no")}, ""},
	} {
		s := tc.server
		s.sessions, s.own = []backend{stuck()}, 9999
		v, verr := actOn(t, &s, "pg.session.end", dryRunReqFor(t, "pg.session.end", theStuckOne))
		if verr != nil {
			t.Errorf("%s: %v", name, verr)
			continue
		}
		if got := pairsOf(t, v, nil)["holds up"]; got != tc.want {
			t.Errorf("%s: holds up %q, want %q", name, got, tc.want)
		}
	}
}

// A grant names a process and a moment, and a moment left out is one nobody was asked about:
// the gate holds a call to the values it gives. So an agent gives both, and a person at a
// terminal may give the process id alone.
func TestAnAgentNamesTheSessionAndNotOnlyItsProcessID(t *testing.T) {
	for _, id := range []string{"pg.session.end", "pg.session.cancel"} {
		if _, verr := askedSession(mcpReqFor(t, id, map[string]any{"pid": 4242})); verr == nil ||
			verr.Code != "pg.session.connected.missing" || verr.Input != "connected" || !verr.Refusal {
			t.Errorf("%s over MCP by the pid alone: %+v, want pg.session.connected.missing", id, verr)
		}
		if _, verr := askedSession(mcpReqFor(t, id, theStuckOne)); verr != nil {
			t.Errorf("%s over MCP with both: %v", id, verr)
		}
		if _, verr := askedSession(reqFor(t, id, map[string]any{"pid": 4242})); verr != nil {
			t.Errorf("%s at a terminal by the pid alone: %v", id, verr)
		}
		c := findCapability(t, id)
		if c.Scope != "pid" || !slices.Equal(c.ScopeAlso, []string{"connected"}) || !c.NeedsGrant {
			t.Errorf("%s: scope %q and %q, grant %v; a grant would not name one session", id, c.Scope, c.ScopeAlso, c.NeedsGrant)
		}
	}
	if c := findCapability(t, "pg.session.end"); c.Safety != plugin.Destructive {
		t.Errorf("ending a session is %v: a transaction is lost", c.Safety)
	}
	if c := findCapability(t, "pg.session.cancel"); c.Safety != plugin.Write {
		t.Errorf("cancelling a statement is %v: it can be run again", c.Safety)
	}
}

func TestTheMomentASessionConnectedIsReadAsItIsShown(t *testing.T) {
	for _, text := range []string{sessionSinceText, "2026-12-24T10:58:03.120456+01:00",
		"2026-12-24 09:58:03.120456+00", "2026-12-24 15:28:03.120456+05:30", " " + sessionSinceText + " "} {
		asked, verr := askedSession(reqFor(t, "pg.session.end", map[string]any{"pid": 4242, "connected": text}))
		if verr != nil || !asked.connected.Equal(sessionSince) {
			t.Errorf("%q: %v %v, want %s", text, asked.connected, verr, sessionSinceText)
		}
	}
	for _, text := range []string{"an hour ago", "2026-12-24 09:58:03", "09:58", "4242"} {
		if _, verr := askedSession(reqFor(t, "pg.session.end", map[string]any{"pid": 4242, "connected": text})); verr == nil ||
			verr.Code != "pg.session.connected.invalid" || verr.Input != "connected" {
			t.Errorf("%q: %+v, want pg.session.connected.invalid", text, verr)
		}
	}
}

// A statement holds values, and neither the page nor the answer is where somebody agreed to
// see them.
func TestTheTextOfAStatementIsNeverAskedFor(t *testing.T) {
	for name, sql := range map[string]string{"reading": sessionSQL, "what it holds up": heldUpSQL,
		"looking again": sessionLeftSQL, "ending": endSession.sql, "cancelling": cancelSession.sql} {
		for _, word := range strings.FieldsFunc(sql, func(r rune) bool { return !inWord(byte(r)) }) {
			if word == "query" {
				t.Errorf("%s asks for the text of a statement:\n%s", name, sql)
			}
		}
	}
}

// Both lists hand a key all that tells the session apart, on the row and by the names the
// inputs have. The key that ends one opens the page that asks, with no form before it.
func TestAKeyOnASessionHandsOverWhatTellsItApart(t *testing.T) {
	keys := func(section string) []plugin.Action {
		return []plugin.Action{
			{Key: "X", Label: "cancel statement", Target: "pg.session.cancel", Source: plugin.ActionRow, Confirm: true, Section: section},
			{Key: "x", Label: "end session", Target: "pg.session.end", Source: plugin.ActionRow, Bare: true, Section: section},
		}
	}
	if got := findCapability(t, "pg.activity").Actions; !reflect.DeepEqual(got, keys("")) {
		t.Errorf("pg.activity: actions = %+v\nwant      %+v", got, keys(""))
	}
	if got := findCapability(t, "pg.overview").Actions[1:]; !reflect.DeepEqual(got, keys("activity")) {
		t.Errorf("pg.overview: actions = %+v\nwant      %+v", got, keys("activity"))
	}
	if !slices.ContainsFunc(page(t, pageScript()).Items, func(s view.Section) bool { return s.ID == "activity" }) {
		t.Error("the overview has no section by the name its keys are on")
	}
	for _, id := range []string{"pg.session.end", "pg.session.cancel"} {
		for _, f := range findCapability(t, id).Inputs {
			if (f.Name == "pid" || f.Name == "connected") && !f.Seedable() {
				t.Errorf("%s: no row can fill %s", id, f.Name)
			}
		}
	}
	q := script{{match: "pg_stat_activity", cols: []string{"pid", "usename", "application_name", "state", "seconds", "connected", "tail"},
		rows: [][]any{
			{int32(4242), "app", "web", "active", int32(10), sessionSinceText, "select 1"},
			{int32(4243), "other", "web", hiddenSession, nil, hiddenSession, "<insufficient privilege>"},
		}}}
	list, err := activityView(context.Background(), q, reqFor(t, "pg.activity", nil))
	if err != nil {
		t.Fatal(err)
	}
	overview := activityOf(t,
		[]any{int32(4242), "orders", "app", "web", "active", int64(240), "Lock transactionid", "4121", sessionSinceText},
		[]any{int32(4243), "orders", "other", "web", hiddenSession, nil, "", nil, hiddenSession})
	for name, tbl := range map[string]view.Table{"the listing": list.(view.Table), "the overview": overview} {
		for i, want := range []string{sessionSinceText, hiddenSession} {
			given := map[string]any{}
			for c, column := range tbl.Columns {
				switch column.Name {
				case "PID":
					given["pid"] = map[string]int{"4242": 4242, "4243": 4243}[tbl.Rows[i][c]]
				case "Connected":
					given["connected"] = tbl.Rows[i][c]
				}
			}
			if given["connected"] != want {
				t.Errorf("%s: row %d hands over %v, want %q", name, i, given, want)
				continue
			}
			_, verr := askedSession(reqFor(t, "pg.session.end", given))
			if shown := i == 0; shown != (verr == nil) {
				t.Errorf("%s: row %d is answered %v", name, i, verr)
			}
		}
	}
	for name, sql := range map[string]string{"the listing": activitySQL, "the overview": overviewActivitySQL} {
		if !strings.Contains(sql, `'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'`) || !strings.Contains(sql, "at time zone 'UTC'") {
			t.Errorf("%s does not read when a session connected to the microsecond, in UTC:\n%s", name, sql)
		}
	}
}
