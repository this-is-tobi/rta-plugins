package main

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Cancelling what a session runs, and ending the session.
//
// **A process id is not a session.** The system gives the id of a process that ended to one
// that starts, and PostgreSQL starts a process for every connection, so a list that has been
// on a screen for a minute can name somebody else by the time a key is pressed on it. What
// tells the two apart is the moment the process started, which the server keeps to the
// microsecond: both lists show it beside the id, a key hands both over, and the statement
// that signals asks for both. Nothing here signals by a process id alone. Where a person
// types one and no moment, a cancel takes the moment it just read, and an end answers with it
// (refusal).
//
// **The condition is in the statement that signals, not only in front of it.** Reading and
// signalling are two moments, and behind a pooler they can be two server connections, so the
// whole of what may be signalled is asked again there: the session read, a client's, and not
// the process that answers. A cancel asks for the statement that was read as well, by when it
// began: the session can be at its next one by then, which nobody asked about, and which
// would be stopped while the answer said that the first one was. What the reading adds is the
// words, since a statement that found no row says nothing of why.

// hiddenSession is what both lists say of a session this role is not shown, in the columns
// PostgreSQL leaves empty for it. A key hands it over as it hands over a moment, and is
// refused for it in words: left empty, the cell would have been left out of the call, which
// would then have gone by the process id.
const hiddenSession = "not visible to this role"

// connectedText is when a session connected as the lists show it: the instant to the
// microsecond the server holds, since anything shorter is another moment, and in UTC so that
// one session is written in one way whatever the connection's own zone is.
const connectedText = `coalesce(to_char(backend_start at time zone 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'), '` +
	hiddenSession + `')`

const connectedLayout = "2006-01-02T15:04:05.000000Z"

// sessionSQL is the session a process id names now, whoever's it is.
//
// The text of its statement is not among the columns: it is what makes pg.activity Write,
// and neither a preview nor a receipt is where anybody agreed to see it.
const sessionSQL = `
	select s.usename, s.datname, s.application_name, host(s.client_addr), s.client_port,
	       s.backend_type, s.state, s.wait_event_type, s.wait_event, s.backend_start, s.query_start,
	       extract(epoch from now() - s.xact_start)::bigint,
	       extract(epoch from now() - s.state_change)::bigint,
	       s.pid = pg_backend_pid(), coalesce(r.rolsuper, false)
	from pg_stat_activity s left join pg_roles r on r.oid = s.usesysid
	where s.pid = $1`

// signalled is who a signal may go to, asked by the statement that sends it.
const signalled = `
	from pg_stat_activity
	where pid = $1 and backend_start = $2 and backend_type = 'client backend' and pid <> pg_backend_pid()`

// sessionLeftSQL is what is left of a session once it was signalled.
const sessionLeftSQL = `
	select state, query_start from pg_stat_activity where pid = $1 and backend_start = $2`

// waitersAsked is how many of the sessions that wait for a lock are asked who is in their way.
const waitersAsked = 20

// heldUpSQL counts the sessions one is in the way of, and says whether that is all of them.
//
// Only the ones that wait for a lock are asked, and no more than a few: each
// pg_blocking_pids takes the lock manager for itself, and the documentation warns of calling
// it often. A role that is not shown every session counts the ones it is shown, which is
// said as at least.
const heldUpSQL = `
	select count(*) filter (where $1 = any(pg_blocking_pids(w.pid))),
	       count(*) < $2 and pg_has_role(current_user, 'pg_read_all_stats', 'USAGE')
	from (select pid from pg_stat_activity where wait_event_type = 'Lock' and pid <> $1 limit $2) w`

// session is one row of pg_stat_activity, as the page of it and the refusals need it.
type session struct {
	pid                                 int
	user, database, application, client *string
	port                                *int32
	kind, state, waitType, waitEvent    *string
	connected, queryStart               *time.Time
	transactionOpen, inState            *int64
	own, super                          bool
	// heldUp is how many sessions wait for a lock this one is in the way of, and allOfThem
	// that no other can.
	heldUp    int64
	allOfThem bool
}

func readSession(ctx context.Context, conn querier, pid int) (session, error) {
	s := session{pid: pid}
	err := conn.QueryRow(ctx, sessionSQL, pid).Scan(&s.user, &s.database, &s.application, &s.client, &s.port,
		&s.kind, &s.state, &s.waitType, &s.waitEvent, &s.connected, &s.queryStart,
		&s.transactionOpen, &s.inState, &s.own, &s.super)
	return s, err
}

// readHeldUp is a line of the page and never costs the page.
func (s *session) readHeldUp(ctx context.Context, conn querier) {
	if err := conn.QueryRow(ctx, heldUpSQL, s.pid, waitersAsked).Scan(&s.heldUp, &s.allOfThem); err != nil {
		s.heldUp = 0
	}
}

// patience is how long a call waits for what its signal does, and how often it looks.
type patience struct{ every, limit time.Duration }

// settling is long enough for a session that only has to notice, and short enough that a
// person is not left before a page that says nothing. The function's own timeout, which
// PostgreSQL 14 brought, is not used: it is the same wait, for one of the two signals and on
// some of the servers.
var settling = patience{every: 100 * time.Millisecond, limit: 2 * time.Second}

// sessionAct is one of the two things done to a session.
type sessionAct struct {
	// sql signals the session if it is still the one that was read, and finds no row if not.
	sql string
	// would and done head the preview and the answer.
	would, done string
	// stopsRunning is an act on what the session runs, which it has to be running.
	stopsRunning bool
}

var (
	cancelSession = sessionAct{
		sql: `select pg_cancel_backend(pid)` + signalled +
			` and state in ('active', 'fastpath function call', 'disabled') and query_start is not distinct from $3`,
		would: "would cancel", done: "cancelled", stopsRunning: true,
	}
	endSession = sessionAct{
		sql:   `select pg_terminate_backend(pid)` + signalled,
		would: "would end", done: "ended",
	}
)

// sessionAsked is the session a call names: a process id, and when it connected.
type sessionAsked struct {
	pid int
	// connected is the moment, where given says that the call had one. Its zero value is a
	// moment that can be written, so it is no sign that none was.
	connected time.Time
	given     bool
}

// askedSession reads what a call names before anything is connected to.
//
// **An agent gives the moment too.** A grant is held to the values a call gives, and a value
// left out is not one the gate asks a person about, so a call by the process id alone would
// go ahead on a grant for that id, to whichever session has it by then. A person who leaves it
// out of an end is refused too, once it is known who has the id (refusal).
func askedSession(req plugin.Request) (sessionAsked, *view.Error) {
	asked := sessionAsked{pid: req.Int("pid")}
	text := strings.TrimSpace(req.String("connected"))
	switch {
	case text == hiddenSession:
		return asked, hidden(asked.pid, req)
	case text == "" && req.Surface() == plugin.SurfaceMCP:
		return asked, view.Refusef("pg.session.connected.missing",
			"process id %d names a session only with the moment it connected: PostgreSQL gives the id to another "+
				"session once this one is gone", asked.pid).
			WithHint("the Connected column of " + req.Surface().CapabilityName("pg.overview") + " with `detail`, or of " +
				req.Surface().CapabilityName("pg.activity") + ", has it").WithInput("connected")
	case text == "":
		return asked, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05Z07", "2006-01-02 15:04:05Z07:00"} {
		if at, err := time.Parse(layout, text); err == nil {
			asked.connected, asked.given = at, true
			return asked, nil
		}
	}
	return asked, view.Errorf("pg.session.connected.invalid", "%q is not a moment a session connected at",
		format.Clip(text, 60)).
		WithHint("the whole of it as the Connected column has it, zone included, such as 2026-10-31T14:02:05.123456Z").
		WithInput("connected")
}

// run cancels or ends the session asked for, or answers with what it would, and with who it
// is in both.
func (a sessionAct) run(ctx context.Context, conn querier, req plugin.Request, asked sessionAsked,
	wait patience) (view.View, error) {
	s, err := readSession(ctx, conn, asked.pid)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, gone(asked.pid, req)
	case err != nil:
		return nil, classify(err, req)
	}
	if verr := a.refusal(s, asked, req); verr != nil {
		return nil, verr
	}
	s.readHeldUp(ctx, conn)
	if req.DryRun {
		return view.KeyValue{Pairs: a.page(a.would, a.named(s, "runs"), s)}, nil
	}
	which := []any{s.pid, *s.connected}
	if a.stopsRunning {
		which = append(which, s.queryStart)
	}
	var sent bool
	err = conn.QueryRow(ctx, a.sql, which...).Scan(&sent)
	var refused *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows) && a.stopsRunning:
		return nil, view.Errorf("pg.session.idle", "%s finished what it ran before it could be cancelled", s.name()).
			WithHint("nothing was signalled").WithInput("pid")
	case errors.Is(err, pgx.ErrNoRows), err == nil && !sent:
		return nil, gone(s.pid, req)
	case errors.As(err, &refused) && refused.Code == "42501":
		return nil, s.denied(refused, req)
	case err != nil && unanswered(err):
		return nil, view.Errorf("pg.session.unanswered", "the signal to %s may have arrived: the call ended before the "+
			"server answered it", s.name()+s.owner()).
			WithHint(nextCall(req, "pg.activity") + " shows whether it did")
	case err != nil:
		return nil, classify(err, req)
	}
	return a.answer(ctx, conn, req, s, wait), nil
}

// unanswered is whether err leaves it open that a statement was carried out: the connection
// or the wait for it ended with no word from the server, or the server ended either, which it
// can do once the signal is out (class 57, operator intervention). Another error of the
// server's is its no to the statement, and one the driver vouches for sent nothing.
func unanswered(err error) bool {
	var said *pgconn.PgError
	if errors.As(err, &said) {
		return strings.HasPrefix(said.Code, "57")
	}
	return !pgconn.SafeToRetry(err)
}

// refusal is why a session is not one to signal, in the order that says the most: which
// session this is comes before what kind of process it is and what it does.
//
// **An end that names no moment is refused, by a person too, and with the call to make.** The
// command line runs a call twice, once for the preview it asks about and once after the yes,
// on the same inputs: by the process id alone that yes would be for the session on the screen
// and would end the one that has the id by then. So the refusal says what the preview would
// have, and its call holds the moment.
func (a sessionAct) refusal(s session, asked sessionAsked, req plugin.Request) *view.Error {
	switch {
	case s.own:
		return view.Errorf("pg.session.own", "process %d is the connection rta asks through", s.pid).
			WithHint("it closes when this call ends").WithInput("pid")
	case s.connected == nil || s.kind == nil:
		return hidden(s.pid, req)
	case asked.given && !s.connected.Equal(asked.connected):
		return view.Errorf("pg.session.changed", "process %d is another session now, which connected at %s", s.pid,
			s.connected.UTC().Format(connectedLayout)).
			WithHint("the one that connected at " + asked.connected.UTC().Format(connectedLayout) + " is gone, and " +
				"nothing was signalled; " + nextCall(req, "pg.activity") + " shows the sessions there are").
			WithInput("connected")
	case *s.kind != "client backend":
		return view.Errorf("pg.session.server", "process %d is the server's own (%s), not a client's session", s.pid,
			plugin.ListedName(*s.kind)).WithHint(serverProcessHint(*s.kind)).WithInput("pid")
	case !asked.given && !a.stopsRunning:
		return view.Errorf("pg.session.connected.missing", "%s connected at %s, and the process id is another session's "+
			"once this one is gone: which one is meant has to be said", s.name()+s.owner(),
			s.connected.UTC().Format(connectedLayout)).
			WithHint("to end this one: " + s.endCall(req)).WithInput("connected")
	case a.stopsRunning && !runsSomething(textOf(s.state)):
		verr := view.Errorf("pg.session.idle", "%s runs nothing to cancel: it is %s", s.name(), textOf(s.state)).
			WithInput("pid")
		if s.transactionOpen == nil {
			return verr.WithHint("it has no transaction open either: a connection that waits for its next statement")
		}
		return verr.WithHint("what its open transaction holds is let go when the session ends: " + s.endCall(req))
	}
	return nil
}

// endCall is the call that ends this session and no other, for a hint.
func (s session) endCall(req plugin.Request) string {
	return nextCall(req, "pg.session.end", plugin.Arg{Name: "pid", Value: s.pid, Positional: true},
		plugin.Arg{Name: "connected", Value: s.connected.UTC().Format(connectedLayout)})
}

// runsSomething is whether a session in state has a statement a signal could stop. With
// track_activities off the server does not know, and the signal is how to find out.
func runsSomething(state string) bool {
	return state == "active" || state == "fastpath function call" || state == "disabled"
}

// serverProcessHint is what to know of a process of the server's in place of ending it.
//
// An autovacuum worker is refused with the others. It gives way by itself to a statement that
// waits for its lock, unless it runs to prevent transaction ID wraparound, and then it is the
// one that has to finish.
func serverProcessHint(kind string) string {
	switch kind {
	case "autovacuum worker":
		return "autovacuum gives way by itself to a statement that waits for its lock, except where it runs to " +
			"prevent transaction ID wraparound, and there it has to finish"
	case "walsender":
		return "it streams the server's WAL to a standby, a subscriber or a backup, which is where to stop it"
	case "parallel worker":
		return "it works for the session that leads it, which is the one to cancel or end"
	}
	return "only the sessions of clients are cancelled or ended here"
}

func gone(pid int, req plugin.Request) *view.Error {
	return view.Errorf("pg.session.missing", "no session has the process id %d", pid).
		WithHint("it may simply have finished; " + nextCall(req, "pg.activity") + " shows the sessions there are").
		WithInput("pid")
}

func hidden(pid int, req plugin.Request) *view.Error {
	return view.Errorf("pg.session.hidden", "%q is not shown what process %d is, nor when it connected",
		req.String("user"), pid).
		WithHint("a role that has pg_read_all_stats is shown both. Nothing is signalled that could not be told apart first").
		WithInput("pid")
}

// denied is the server's no to a signal, with who may send it, which depends on whose the
// session is.
func (s session) denied(refused *pgconn.PgError, req plugin.Request) *view.Error {
	verr := view.Errorf("pg.denied", "%q may not signal a session of %s: %s", req.String("user"),
		quotedName(textOf(s.user)), refused.Message)
	if s.super {
		return verr.WithHint("this is the database refusing: a superuser's session is for a superuser to signal")
	}
	return verr.WithHint("this is the database refusing: a role signals the sessions of the roles it is a member of, " +
		"and with pg_signal_backend those of every other role but a superuser. An administrator grants either")
}

func (s session) name() string { return "pid " + strconv.Itoa(s.pid) }

// owner is whose session it is, in the brackets behind its process id.
func (s session) owner() string {
	switch {
	case s.user == nil:
		return ""
	case s.database == nil:
		return " (" + plugin.ListedName(*s.user) + ")"
	}
	return " (" + plugin.ListedName(*s.user) + " on " + plugin.ListedName(*s.database) + ")"
}

// named is what an act is done to: the session, or what it runs.
func (a sessionAct) named(s session, verb string) string {
	if a.stopsRunning {
		return "what " + s.name() + " " + verb + s.owner()
	}
	return s.name() + s.owner()
}

// page is who a session is, under what is done to it.
//
// Every line a client or a server words is plain, so that none of them grades the page by the
// word it opens with: whether a session is in anybody's way is for the reader to say.
func (a sessionAct) page(head, named string, s session) []view.Pair {
	pairs := []view.Pair{{Key: head, Value: named, Status: view.StatusPlain}}
	add := func(key, value string) {
		if value != "" {
			pairs = append(pairs, view.Pair{Key: key, Value: value, Status: view.StatusPlain})
		}
	}
	if s.user != nil {
		add("user", plugin.ListedName(*s.user))
	}
	if s.database != nil {
		add("database", plugin.ListedName(*s.database))
	}
	add("application", textOf(s.application))
	add("client", s.address())
	add("state", textOf(s.state)+lasting(" for ", s.inState))
	if runsSomething(textOf(s.state)) {
		add("waiting on", strings.TrimSpace(textOf(s.waitType)+" "+textOf(s.waitEvent)))
	}
	if s.transactionOpen != nil {
		open := lasting("open for ", s.transactionOpen)
		if !a.stopsRunning {
			open += ", rolled back with the session"
		}
		add("transaction", open)
	}
	add("holds up", s.waiters())
	add("connected", s.connected.UTC().Format(connectedLayout))
	return pairs
}

// address is where the client connected from, as the server sees it.
func (s session) address() string {
	if s.client == nil {
		return "a Unix socket on the server's machine"
	}
	if s.port == nil {
		return *s.client
	}
	return net.JoinHostPort(*s.client, strconv.Itoa(int(*s.port)))
}

func (s session) waiters() string {
	if s.heldUp == 0 {
		return ""
	}
	said := format.CountOf(int(s.heldUp), "session") + " waiting for a lock"
	if !s.allOfThem {
		said = "at least " + said
	}
	return said
}

func lasting(before string, seconds *int64) string {
	if seconds == nil {
		return ""
	}
	return before + format.Duration(time.Duration(*seconds)*time.Second)
}

func textOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// answer looks at what the signal did and says which of the two is known: that the session or
// its statement is gone, or that the signal was sent.
//
// **Once a signal is out, nothing that fails after it is a failure of the call**: an error
// would read as nothing done, about a session that is ending.
func (a sessionAct) answer(ctx context.Context, conn querier, req plugin.Request, s session, wait patience) view.View {
	now, came := a.settle(ctx, conn, s, wait)
	if came == nil {
		page := view.KeyValue{Pairs: a.page(a.done, a.named(s, "ran"), s)}
		if now != "" {
			page.Pairs = append(page.Pairs, view.Pair{Key: "now", Value: now, Status: view.StatusPlain})
		}
		return page
	}
	came.Hint = nextCall(req, "pg.activity") + " shows whether it still is"
	return view.KeyValue{
		Pairs:    a.page("signalled", s.name()+s.owner(), s),
		Warnings: []view.Error{*came},
	}
}

// settle waits until the session, or the statement it ran, is gone, and says what the session
// does then; or it says what is known in place of that.
//
// The limit is on the reads as well as between them: a server that says nothing any more would
// hold the call for as long as its caller waits, over a signal that is out. So it runs out in
// the middle of a read as often as between two, and the read before that one saw the session.
func (a sessionAct) settle(ctx context.Context, conn querier, s session, wait patience) (now string, came *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, wait.limit)
	defer cancel()
	pending := func() *view.Error {
		what := "still connected"
		if a.stopsRunning {
			what = "still running the same statement"
		}
		return view.Errorf("pg.session.pending", "the signal was sent to %s, which was %s %s later", s.name(), what,
			format.Duration(wait.limit))
	}
	for seen := false; ; seen = true {
		var state *string
		var queryStart *time.Time
		err := conn.QueryRow(ctx, sessionLeftSQL, s.pid, *s.connected).Scan(&state, &queryStart)
		switch {
		case errors.Is(err, pgx.ErrNoRows) && a.stopsRunning:
			return "gone, its session too", nil
		case errors.Is(err, pgx.ErrNoRows):
			return "", nil
		case err != nil && seen && errors.Is(ctx.Err(), context.DeadlineExceeded):
			return "", pending()
		case err != nil:
			return "", view.Errorf("pg.session.unread", "the signal was sent to %s, and what it did could not be read",
				s.name())
		case a.stopsRunning && textOf(state) == "disabled":
			return "", view.Errorf("pg.session.unread", "the signal was sent to %s, and what it did is not known: "+
				"the server does not track what this session does (track_activities)", s.name())
		case a.stopsRunning && (!runsSomething(textOf(state)) || !sameMoment(queryStart, s.queryStart)):
			return textOf(state) + ", still connected", nil
		}
		select {
		case <-ctx.Done():
			return "", pending()
		case <-time.After(wait.every):
		}
	}
}

func sameMoment(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// onSession is a's Run.
func (a sessionAct) onSession(ctx context.Context, req plugin.Request) (view.View, error) {
	asked, verr := askedSession(req)
	if verr != nil {
		return nil, verr
	}
	return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
		return a.run(ctx, conn, req, asked, settling)
	})
}

// aboutSessions is what a person has to know of both acts, at the end of the description of
// id. alone is what comes of a call that names no moment.
func aboutSessions(id, alone string) string {
	return "PostgreSQL gives the process id of a session that ended to a new one, so `connected`, the moment the " +
		"session connected as `pg.activity` and `pg.overview` with `detail` list it, says which of them is meant: another " +
		"one is refused. The keys on both lists give it. " + alone + "\n\n" +
		"An agent gives both, and a grant covers one value, so letting it make this call takes two grants on `" + id +
		"`, one naming the process id and one the moment. Or a person approves the one call, which shows both, where the " +
		"server asks. Two sessions granted so are four values, and the server is asked for the pair whichever of them a " +
		"call puts together. A grant that names no value covers every session.\n\n" +
		"Only a client's session is signalled: not the server's own processes, a standby's walsender and autovacuum " +
		"among them, not the connection rta asks through, and not a session whose start this role is not shown, which " +
		"takes pg_read_all_stats. PostgreSQL lets a role signal the sessions of the roles it is a member of, with " +
		"pg_signal_backend those of any role but a superuser, and a superuser every one. It is no write to a table, so " +
		"a read-only connection and a standby take it too.\n\n" +
		"Behind a pooler such as PgBouncer a session is the pooler's connection to the server, its address the " +
		"pooler's, and the client it serves can change with every transaction: look at what it is doing now."
}

// sessionInputs name one session, by the names the lists' columns have, which is how a key
// fills them. without is what connected is for, to somebody who has only the process id.
func sessionInputs(without string) []plugin.Field {
	return []plugin.Field{
		{Name: "pid", Type: plugin.Int, Positional: true, Required: true, Min: 1, Max: 1<<31 - 1,
			Help: "the session's process id, as the PID column has it"},
		{Name: "connected", Type: plugin.String,
			Help: "when it connected, as the Connected column has it: " + without},
	}
}

// sessionKeys cancel and end the session a row of section shows.
//
// The two letters are the ones the other plugins have for the gentler and the harder of a
// pair, X and x. Neither runs on the press: a line asks about the first, and the second opens
// the page every destructive target has, with no form before it: the row says which session,
// and the only other boxes a form had were where the server is, which the list was read with.
func sessionKeys(section string) []plugin.Action {
	return []plugin.Action{
		{Key: "X", Label: "cancel statement", Target: "pg.session.cancel", Source: plugin.ActionRow, Confirm: true,
			Section: section},
		{Key: "x", Label: "end session", Target: "pg.session.end", Source: plugin.ActionRow, Bare: true, Section: section},
	}
}
