package family

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Cancelling what a session runs, and ending the session.
//
// **An id is one session's until the server restarts.** The server counts its connections up
// and gives no number twice while it runs, short of the four billion the count holds, so
// unlike a process id an id read a minute ago is still that session's or nobody's. The count
// begins again when the server does, though, and a name can lead to another server after a
// failover, whose count is its own. What tells the sessions apart then is where the client
// connected from, its address and port, which both lists show beside the id, a key hands over
// and a call is held to. A client on the server's own socket has no port, and reads
// "localhost" as every other one does: there the id is all there is. A person may give the id
// alone, since it is nobody else's until the server has restarted.
//
// **A cancel stops what the session runs when it arrives**, which can be the statement after
// the one that was read. KILL QUERY has no condition to say otherwise, and the texts say so.
// MariaDB numbers its statements, no two alike until it restarts, and takes such a number in
// place of the id (KILL QUERY ID). There a call can name the statement that was read, as the
// key does, and stops that one or none.
//
// **The reading and the KILL are on one connection**, held for both. KILL takes a number and
// no condition, so what was read has to be true when it is sent: it is, of the id, for as
// long as the server that was read is the one that is told, and a connection that broke in
// between is an error and not another server.
//
// The number is written into the statement and not bound to it. It is an integer that was
// parsed as one, formatted again, and MaxScale documents that it ignores a KILL that comes as
// a prepared statement; the driver sends a statement with no arguments as plain text.

// sessionSQL is the session an id names now, with the number the server has for the
// connection that asks.
//
// The text of its statement is not among the columns: it is what makes activity Write, and
// neither a preview nor a receipt is where anybody agreed to see it.
const sessionSQL = sessionColumns + ofOneSession

const sessionColumns = `
	SELECT COALESCE(USER,''), COALESCE(HOST,''), COALESCE(DB,''), COALESCE(COMMAND,''),
	       COALESCE(TIME,0), COALESCE(STATE,''), CONNECTION_ID()`

const ofOneSession = `
	  FROM INFORMATION_SCHEMA.PROCESSLIST
	 WHERE ID = ?`

// sessionAndStatementSQL is sessionSQL with the number of what the session runs, for a call
// that names one.
const sessionAndStatementSQL = sessionColumns + ", " + runningNumberSQL + ofOneSession

// statementNumberSQL is the number of the last statement a session began, 0 where there is none.
//
// The comment is one that MariaDB runs, from the version that has the column on, and that
// MySQL skips: the plugin of the one lists the sessions of the other too, and a column that is
// not there would cost the list.
const statementNumberSQL = `/*M!100005 COALESCE(QUERY_ID,0) + */ 0`

// runningNumberSQL is the number of the statement a session runs, 0 where it runs none.
//
// **The server keeps the number of a statement that has ended**, until the session's next one,
// and answers a KILL that names it as done. It stops nothing then, and the next statement runs,
// but the session is listed as Killed until that one comes. What tells it from a session that
// is slow to stop is that it has no statement: whether there is one is asked, never its text.
// Where another thread held the session (notLookedAt) the server does not say.
const runningNumberSQL = `IF(INFO IS NULL AND COMMAND <> '` + notLookedAt + `', 0, ` + statementNumberSQL + `)`

// sessionThreadSQL is what the server started the session's thread for.
//
// **The account of a row does not say that it is a client's.** A replica that applies under
// PRIVILEGE_CHECKS_USER is listed as that account while it does, at a Query and with no port
// of a client's, and as "system user" in between. Its thread is a replica's all along.
const sessionThreadSQL = `SELECT NAME FROM performance_schema.threads WHERE PROCESSLIST_ID = ?`

// sessionTransactionSQL is what a session loses by ending: InnoDB's transaction, how long it
// has been open and how many rows it changed, which is also how long the rollback takes.
const sessionTransactionSQL = `
	SELECT TIMESTAMPDIFF(SECOND, trx_started, ` + innodbNow + `), trx_rows_modified
	  FROM INFORMATION_SCHEMA.INNODB_TRX
	 WHERE trx_mysql_thread_id = ?`

// sessionLeftSQL is what is left of a session once it was told to stop.
const sessionLeftSQL = `
	SELECT COALESCE(COMMAND,''), COALESCE(TIME,0), INFO IS NULL FROM INFORMATION_SCHEMA.PROCESSLIST WHERE ID = ?`

// statementLeftSQL is the same of a session that was told to stop one statement.
const statementLeftSQL = `
	SELECT COALESCE(COMMAND,''), ` + runningNumberSQL + ofOneSession

// session is one row of the process list, as the page of it and the refusals need it.
type session struct {
	id                               int64
	user, client, db, command, state string
	inState                          time.Duration
	// server is the number the server has for the connection that asks.
	server int64
	// statement is the number of what it runs, read for a call that names one and 0 for any
	// other.
	statement int64
	// thread is what the server started its thread for, and unread why that is not known.
	thread, unread  string
	inTransaction   bool
	transactionOpen time.Duration
	rowsChanged     int64
}

const (
	// asleep is the command of a session that waits for its client.
	asleep = "Sleep"
	// toldToStop is the one of a session that a KILL already reached and that has not done as
	// it was told, in the servers' source and in no list of their manuals. MySQL writes it from
	// a KILL CONNECTION on. MariaDB writes it from a KILL QUERY on, and there a KILL CONNECTION
	// behind that one still raises what the session was told, and never lowers it.
	toldToStop = "Killed"
	// notLookedAt is the one MariaDB writes where another thread held the session just then.
	notLookedAt = "Busy"
)

// serverThreads open the names of the threads a server works for itself with, and runs
// statements in: a replica's, by both of its names, and the event scheduler's.
var serverThreads = []string{"thread/sql/replica_", "thread/sql/slave_", "thread/sql/event_"}

// servers is whether the thread is the server's own by its account or by what it was started
// for, whatever its command is.
func (s session) servers() bool {
	return s.user == "system user" || s.user == "event_scheduler" ||
		slices.ContainsFunc(serverThreads, func(kind string) bool { return strings.HasPrefix(s.thread, kind) })
}

// unclear is a session that may be a replica's applier: one of an account, with nothing in its
// row of a client that connected from somewhere, whose thread could not be looked up.
//
// The look-up takes a privilege on performance_schema.threads that no KILL does, and the
// table is empty where the performance schema is off, so an account that may end sessions is
// as likely as not to be one that cannot tell.
func (s session) unclear() bool {
	return engine.appliesAsAnAccount && s.unread != "" && !connectedFrom(s.client)
}

// connectedFrom is whether host is the address and the port of a client, as the server joins
// them. An applier has no port, and in place of an address the host of its account, which can
// be a pattern or an IPv6 address that ends as a port does: what reads both ways is not taken
// for a client's.
func connectedFrom(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	i := strings.LastIndexByte(host, ':')
	if i <= 0 {
		return false
	}
	if _, err := strconv.ParseUint(host[i+1:], 10, 16); err != nil {
		return false
	}
	if address := host[:i]; strings.Contains(address, ":") {
		_, err := netip.ParseAddr(address)
		return err == nil
	}
	return !strings.Contains(host, "%")
}

// clientCommands are what a thread that serves a client is doing or waiting to do.
//
// **A list of the ones a client has, and not of the ones it has not.** A replica's dump, a
// clone and a group's stream are connections somebody opened too, under names each version
// adds to, and what is not known here is refused with its name said. Connect is not among
// them: it is a login under way, a replication thread, or an event of the scheduler's.
var clientCommands = map[string]bool{
	asleep: true, "Query": true, "Execute": true, "Fetch": true, "Prepare": true, "Long Data": true,
	"Close stmt": true, "Reset stmt": true, "Reset Connection": true, "Bulk_execute": true, "Set option": true,
	"Init DB": true, "Field List": true, "Change user": true, "Create DB": true, "Drop DB": true, "Ping": true,
	"Statistics": true, "Processlist": true, "Refresh": true, "Debug": true, "Kill": true, "Quit": true,
}

// patience is how long a call waits for what its KILL does, and how often it looks.
type patience struct{ every, limit time.Duration }

// settling is long enough for a thread that only has to look at its flag, and short enough
// that a person is not left before a page that says nothing.
var settling = patience{every: 100 * time.Millisecond, limit: 2 * time.Second}

// sessionAct is one of the two things done to a session.
type sessionAct struct {
	// statement is what does it, before the id.
	statement string
	// onRDS is the procedure Amazon has for it on RDS and Aurora, in place of the statement.
	onRDS string
	// would and done head the preview and the answer.
	would, done string
	// stopsRunning is an act on what the session runs, which it has to be running.
	stopsRunning bool
}

var (
	cancelSession = sessionAct{statement: "KILL QUERY ", onRDS: "mysql.rds_kill_query", would: "would cancel",
		done: "cancelled", stopsRunning: true}
	endSession = sessionAct{statement: "KILL CONNECTION ", onRDS: "mysql.rds_kill", would: "would end", done: "ended"}
)

// sessionAsked is the session a call names: an id, and the client it is one of, "" where the
// call gave none. statement is the one statement to cancel, 0 for whatever the session runs.
type sessionAsked struct {
	id, statement int64
	client        string
}

// askedSession reads what a call names before anything is connected to.
//
// **An agent gives the client too.** A grant is held to the values a call gives, and a value
// left out is not one the gate asks a person about, so a call by the id alone would go ahead
// on a grant for that id, against whichever server answers to the name by then.
func askedSession(req plugin.Request) (sessionAsked, *view.Error) {
	asked := sessionAsked{id: int64(req.Int("id")), statement: int64(req.Int("statement")),
		client: strings.TrimSpace(req.String("client"))}
	if asked.client == "" && req.Surface() == plugin.SurfaceMCP {
		sf := req.Surface()
		return asked, view.Refusef(engine.NS+".session.client.missing",
			"id %d names a session only with the client it is one of: a server counts again from its start", asked.id).
			WithHint("the Host column of " + sf.CapabilityName(engine.NS+".overview") + " with `detail`, or of " +
				sf.CapabilityName(engine.NS+".activity") + ", has it").WithInput("client")
	}
	return asked, nil
}

// run cancels or ends the session asked for, or answers with what it would, and with who it
// is in both.
func (a sessionAct) run(ctx context.Context, db *sql.DB, req plugin.Request, asked sessionAsked,
	greeted func() (uint32, bool), wait patience) (view.View, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, classify(err, req)
	}
	defer func() { _ = conn.Close() }()
	s, err := readSession(ctx, conn, asked)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, gone(asked.id, req)
	case err != nil:
		return nil, classify(err, req)
	}
	if number, known := greeted(); !known || int64(number) != s.server {
		return nil, view.Errorf(engine.NS+".session.proxied",
			"%s is a proxy that numbers its own sessions, and would take %d for one of them", req.Reached(address(req)), s.id).
			WithHint("ProxySQL and MaxScale answer a KILL themselves, for another client than the one listed: connect " +
				"to the server itself to end a session of it")
	}
	if verr := a.refusal(s, asked, req); verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.KeyValue{Pairs: a.page(a.would, a.named(s, "runs"), s)}, nil
	}
	kill, onRDS := a.kill(s)
	_, err = conn.ExecContext(ctx, kill)
	var refused *mysql.MySQLError
	switch {
	case errors.As(err, &refused) && refused.Number == 1094: // ER_NO_SUCH_THREAD
		return nil, gone(s.id, req)
	case errors.As(err, &refused) && refused.Number == 1957: // ER_NO_SUCH_QUERY
		return nil, s.movedOn(asked.statement, req)
	case errors.As(err, &refused) && (refused.Number == 1095 || refused.Number == 1227 || refused.Number == 1979):
		// ER_KILL_DENIED_ERROR, ER_SPECIFIC_ACCESS_DENIED_ERROR, ER_KILL_QUERY_DENIED_ERROR
		return nil, view.Errorf(engine.NS+".denied", "%q may not stop a session of %s: %s", req.String("user"),
			listed(s.user), refused.Message).
			WithHint("this is the server refusing: another account's session takes " + engine.killPrivilege + ". On Amazon " +
				"RDS and Aurora an administrator runs `CALL " + onRDS + "` for it")
	case err != nil && unanswered(err):
		return nil, view.Errorf(engine.NS+".session.unanswered", "the KILL of %s may have arrived: the call ended before "+
			"the server answered it", s.name()+s.owner()).
			WithHint(nextCall(req, engine.NS+".activity") + " shows whether it did")
	case err != nil:
		return nil, classify(err, req)
	}
	return a.answer(ctx, conn, req, s, wait), nil
}

// kill is the statement that does a to s, and the call Amazon has in its place.
func (a sessionAct) kill(s session) (command, onRDS string) {
	if s.statement != 0 {
		number := strconv.FormatInt(s.statement, 10)
		return a.statement + "ID " + number, a.onRDS + "_id(" + number + ")"
	}
	id := strconv.FormatInt(s.id, 10)
	return a.statement + id, a.onRDS + "(" + id + ")"
}

// unanswered is whether err leaves it open that a KILL was carried out: the connection or the
// wait for it ended with no word from the server, or the server ended either, which it can do
// once the KILL is through. Another error of the server's is its no to the statement, and
// ErrBadConn is the driver's word that nothing was sent.
func unanswered(err error) bool {
	var said *mysql.MySQLError
	if errors.As(err, &said) {
		// ER_SERVER_SHUTDOWN, ER_QUERY_INTERRUPTED, ER_CONNECTION_KILLED
		return said.Number == 1053 || said.Number == 1317 || said.Number == 1927
	}
	return !errors.Is(err, driver.ErrBadConn)
}

func readSession(ctx context.Context, conn *sql.Conn, asked sessionAsked) (session, error) {
	id := asked.id
	s := session{id: id}
	var seconds int64
	q, into := sessionSQL, []any{&s.user, &s.client, &s.db, &s.command, &seconds, &s.state, &s.server}
	if asked.statement != 0 {
		q, into = sessionAndStatementSQL, append(into, &s.statement)
	}
	if err := conn.QueryRowContext(ctx, q, id).Scan(into...); err != nil {
		return s, err
	}
	s.inState = lasting(seconds)
	switch err := conn.QueryRowContext(ctx, sessionThreadSQL, id).Scan(&s.thread); {
	case errors.Is(err, sql.ErrNoRows):
		s.unread = noThread
	case err != nil:
		s.unread = format.Clip(err.Error(), 200)
	}
	// A line of the page, which takes PROCESS, and never the page's cost.
	var open int64
	if err := conn.QueryRowContext(ctx, sessionTransactionSQL, id).Scan(&open, &s.rowsChanged); err == nil {
		s.inTransaction, s.transactionOpen = true, lasting(open)
	}
	return s, nil
}

// noThread is why a thread is not known where the performance schema answers and has no row.
const noThread = "performance_schema.threads has no row for it"

// lasting is a time the server counted in seconds. A session that set its own TIMESTAMP ahead
// of the clock has one below zero, for as long as it is at one statement.
func lasting(seconds int64) time.Duration { return time.Duration(max(seconds, 0)) * time.Second }

// refusal is why a session is not one to stop, in the order that says the most: which session
// this is comes before what kind of thread it is and what it does.
func (a sessionAct) refusal(s session, asked sessionAsked, req plugin.Request) *view.Error {
	switch {
	case s.id == s.server:
		return view.Errorf(engine.NS+".session.own", "session %d is the connection rta asks through", s.id).
			WithHint("it closes when this call ends").WithInput("id")
	case asked.client != "" && asked.client != listed(s.client):
		return view.Errorf(engine.NS+".session.changed", "session %d is another client's now, %s", s.id,
			orElse(s.client, "with no address")).
			WithHint("the one from " + asked.client + " is gone, and nothing was sent; " +
				nextCall(req, engine.NS+".activity") + " shows the sessions there are").WithInput("client")
	case s.servers():
		return s.notAClients()
	// One that is asleep is said to be, below, with what its transaction holds.
	case s.statement != asked.statement && s.command != asleep:
		return s.movedOn(asked.statement, req)
	case s.command == toldToStop && engine.killedMayBeAStatement && a.stopsRunning:
		return view.Errorf(engine.NS+".session.stopping", "session %d was told to stop already, what it runs or the whole "+
			"of it, and has not yet", s.id).
			WithHint("it stops when it next looks, and a second cancel does not hurry it; this closes its connection " +
				"too: " + s.call(req, "end")).WithInput("id")
	case s.command == toldToStop && !engine.killedMayBeAStatement:
		return view.Errorf(engine.NS+".session.stopping", "session %d was told to end already, and has not yet", s.id).
			WithHint("it stops when it next looks, and a transaction that changed many rows is as long in rolling them " +
				"back: a second KILL does not hurry it").WithInput("id")
	case s.command == notLookedAt:
		verr := view.Errorf(engine.NS+".session.busy", "the server could not look at session %d just then", s.id).
			WithHint("the same call again shows what it does").WithInput("id")
		verr.Retryable = true
		return verr
	// One that was told to stop has no command left to read it by, and is stopping whatever it is.
	case s.command != toldToStop && !clientCommands[s.command]:
		return s.notAClients()
	case s.unclear():
		return s.maybeAReplicas()
	case a.stopsRunning && s.command == asleep:
		verr := view.Errorf(engine.NS+".session.idle", "session %d runs nothing to cancel: it is asleep", s.id).WithInput("id")
		if !s.inTransaction {
			return verr.WithHint("no transaction of it is known to be open: a connection that waits for its next statement")
		}
		return verr.WithHint("what its open transaction holds is let go when the session ends: " + s.call(req, "end"))
	}
	return nil
}

// movedOn is the no to a call for one statement that the session does not run any more, which
// the reading shows or the server answers the KILL with.
func (s session) movedOn(statement int64, req plugin.Request) *view.Error {
	return view.Errorf(engine.NS+".session.statement.changed", "session %d is not at statement %d any more", s.id, statement).
		WithHint("it went on to another one or has none, and nothing was cancelled. Without " +
			req.Surface().InputName("statement") + " a cancel stops whatever the session runs, which is how to stop a stored " +
			"procedure, whose statements each have a number of their own: " + s.call(req, "cancel")).WithInput("statement")
}

// call is the call that ends this session or cancels what it runs, for a hint.
func (s session) call(req plugin.Request, verb string) string {
	args := []plugin.Arg{{Name: "id", Value: s.id, Positional: true}}
	if s.client != "" {
		args = append(args, plugin.Arg{Name: "client", Value: listed(s.client)})
	}
	return nextCall(req, engine.NS+".session."+verb, args...)
}

func (s session) notAClients() *view.Error {
	return view.Errorf(engine.NS+".session.server", "session %d is no client's at work or at rest: %s, its command is %s",
		s.id, orElse(s.user, "no account"), orElse(s.command, "not given")).
		WithHint(serverThreadHint(s)).WithInput("id")
}

func (s session) maybeAReplicas() *view.Error {
	settles := "`GRANT SELECT ON performance_schema.threads` to the account rta connects as lets it look that up"
	if s.unread == noThread {
		settles = "It is looked up where the performance schema is on (performance_schema) and has room for every thread"
	}
	return view.Errorf(engine.NS+".session.unclear", "session %d of %s may be a replica's: its client (%s) is no address with a "+
		"port, and what its thread is for is not known (%s)", s.id, orElse(s.user, "no account"), orElse(s.client, "not given"),
		s.unread).
		WithHint("a replica that applies under PRIVILEGE_CHECKS_USER is listed as that account, and ending it stops " +
			"replication. " + settles).WithInput("id")
}

func orElse(name, none string) string {
	if name == "" {
		return none
	}
	return listed(name)
}

// serverThreadHint is what to know of a thread in place of ending it.
func serverThreadHint(s session) string {
	switch {
	case s.user == "system user", strings.Contains(s.thread, "/replica_"), strings.Contains(s.thread, "/slave_"):
		return "it applies or fetches what another server sends, or is one of the server's own: " +
			"stop replication, and not the thread"
	case strings.HasPrefix(s.command, "Binlog Dump"), strings.HasPrefix(s.command, "Register"), s.command == "Table Dump":
		return "it sends the binary log to a replica, which is where to stop it"
	case s.command == "Connect":
		return "it is a login under way, a replication thread or an event of the scheduler's"
	}
	return "only the sessions of clients are cancelled or ended here"
}

func gone(id int64, req plugin.Request) *view.Error {
	return view.Errorf(engine.NS+".session.missing", "no session has the id %d", id).
		WithHint("it may simply have finished, and an account without PROCESS is shown no session but its own; " +
			nextCall(req, engine.NS+".activity") + " shows the ones there are").WithInput("id")
}

// owner is whose session it is, in the brackets behind its id.
func (s session) owner() string {
	switch {
	case s.user == "":
		return ""
	case s.db == "":
		return " (" + listed(s.user) + ")"
	}
	return " (" + listed(s.user) + " on " + listed(s.db) + ")"
}

func (s session) name() string { return "session " + strconv.FormatInt(s.id, 10) }

// named is what an act is done to: the session, or what it runs.
func (a sessionAct) named(s session, verb string) string {
	switch {
	case s.statement != 0:
		return "statement " + strconv.FormatInt(s.statement, 10) + " of " + s.name() + s.owner()
	case a.stopsRunning:
		return "what " + s.name() + " " + verb + s.owner()
	}
	return s.name() + s.owner()
}

// page is who a session is, under what is done to it. Every line is plain, so that none of
// them grades the page by the word a client or the server put at its head.
//
// How many sessions it holds up is not among them: the lock tables that know have another
// name in each fork and version, and the one of MySQL 8 is not cheap to read.
func (a sessionAct) page(head, named string, s session) []view.Pair {
	pairs := []view.Pair{{Key: head, Value: named, Status: view.GradePlain}}
	add := func(key, value string) {
		if value != "" {
			pairs = append(pairs, view.Pair{Key: key, Value: value, Status: view.GradePlain})
		}
	}
	add("user", listed(s.user))
	add("database", listed(s.db))
	add("client", listed(s.client))
	add("command", s.command+" for "+format.Duration(s.inState))
	add("state", s.state)
	if s.inTransaction {
		open := "open for " + format.Duration(s.transactionOpen) + " with " + format.CountOf(int(s.rowsChanged), "row") + " changed"
		if !a.stopsRunning {
			open += ", rolled back with the session"
		}
		add("transaction", open)
	}
	return pairs
}

// answer looks at what the KILL did and says which of the two is known: that the session or
// its statement is gone, or that it was told to stop.
//
// **Once a KILL is out, nothing that fails after it is a failure of the call**: an error would
// read as nothing done, about a session that is ending.
func (a sessionAct) answer(ctx context.Context, conn *sql.Conn, req plugin.Request, s session, wait patience) view.View {
	now, came := a.settle(ctx, conn, s, wait)
	if came == nil {
		page := view.KeyValue{Pairs: a.page(a.done, a.named(s, "ran"), s)}
		if now != "" {
			page.Pairs = append(page.Pairs, view.Pair{Key: "now", Value: now, Status: view.GradePlain})
		}
		return page
	}
	came.Hint = "it stops when it next looks, and a transaction that changed many rows is as long in rolling them back; " +
		nextCall(req, engine.NS+".activity") + " shows whether it still is there"
	return view.KeyValue{
		Pairs:    a.page("told to stop", a.named(s, "runs"), s),
		Warnings: []view.Error{*came},
	}
}

// settle waits until the session, or the statement it ran, is gone, and says what the session
// does then; or it says what is known in place of that.
//
// The limit is on the reads as well as between them: a server that says nothing any more would
// hold the call for as long as its caller waits, over a KILL that is out. So it runs out in the
// middle of a read as often as between two, and the read before that one saw the session.
func (a sessionAct) settle(ctx context.Context, conn *sql.Conn, s session, wait patience) (now string, came *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, wait.limit)
	defer cancel()
	pending := func() *view.Error {
		what := "was still connected"
		if a.stopsRunning {
			what = "still ran a statement"
		}
		return view.Errorf(engine.NS+".session.pending", "%s was told to stop, and %s %s later", s.name(), what,
			format.Duration(wait.limit))
	}
	for seen := false; ; seen = true {
		command, over, err := s.left(ctx, conn)
		switch {
		case errors.Is(err, sql.ErrNoRows) && a.stopsRunning:
			return "gone, its session too", nil
		case errors.Is(err, sql.ErrNoRows):
			return "", nil
		case err != nil && seen && errors.Is(ctx.Err(), context.DeadlineExceeded):
			return "", pending()
		case err != nil:
			return "", view.Errorf(engine.NS+".session.unread", "%s was told to stop, and what that did could not be read", s.name())
		case a.stopsRunning && over:
			return listed(command) + ", still connected", nil
		}
		select {
		case <-ctx.Done():
			return "", pending()
		case <-time.After(wait.every):
		}
	}
}

// left is the command a session that was told to stop is at, and whether what it ran is over.
//
// A statement that was named is, once the session is at another number or at none. Of any
// other nothing in the process list says which it is, and one that has been at it for less
// time than before is another one.
//
// A KILL can come as the statement ends, and a session that is at none is then listed as told
// to stop until its next one (runningNumberSQL).
func (s session) left(ctx context.Context, conn *sql.Conn) (command string, over bool, err error) {
	var seconds, number int64
	var atNone bool
	if s.statement == 0 {
		err = conn.QueryRowContext(ctx, sessionLeftSQL, s.id).Scan(&command, &seconds, &atNone)
	} else {
		err = conn.QueryRowContext(ctx, statementLeftSQL, s.id).Scan(&command, &number)
		atNone = number == 0
	}
	if command == toldToStop && atNone && engine.killedMayBeAStatement {
		command = asleep
	}
	if s.statement != 0 {
		return command, number != s.statement, err
	}
	return command, command == asleep || lasting(seconds) < s.inState, err
}

// onSession is a's Run.
func (a sessionAct) onSession(ctx context.Context, req plugin.Request) (view.View, error) {
	asked, verr := askedSession(req)
	if verr != nil {
		return nil, verr
	}
	cfg, verr := driverConfig(req)
	if verr != nil {
		return nil, verr
	}
	hello := &serverHello{}
	cfg.DialFunc = hello.dial
	db, verr := open(ctx, req, cfg)
	if verr != nil {
		return nil, verr
	}
	defer func() { _ = db.Close() }()
	return a.run(ctx, db, req, asked, hello.connectionID, settling)
}

// sessionInputs name one session, the id by the name the lists' column has and the client by
// what the Host column holds, which a key says (sessionKeys): host is the server's here.
func sessionInputs() []plugin.Field {
	return []plugin.Field{
		{Name: "id", Type: plugin.Int, Positional: true, Required: true, Min: 1,
			Max:  1<<32 - 1,
			Help: "the session's id, as the ID column has it"},
		{Name: "client", Type: plugin.String,
			Help: "where its client connected from, as the Host column has it: after a restart the id is somebody else's"},
	}
}

// sessionKeys cancel and end the session a row of section shows.
//
// The two letters are the ones the other plugins have for the gentler and the harder of a
// pair, X and x. Neither runs on the press: a line asks about the first, and the second opens
// the page every destructive target has, with no form before it: the row says which session,
// and the only other boxes a form had were where the server is, which the list was read with.
func sessionKeys(section string) []plugin.Action {
	from := map[string]string{"client": "Host"}
	cancels := from
	if engine.numbersStatements {
		cancels = map[string]string{"client": "Host", "statement": "Query ID"}
	}
	return []plugin.Action{
		{Key: "X", Label: "cancel statement", Target: engine.NS + ".session.cancel", Source: plugin.ActionRow, Seed: cancels,
			Confirm: true, Section: section},
		{Key: "x", Label: "end session", Target: engine.NS + ".session.end", Source: plugin.ActionRow, Seed: from,
			Bare: true, Section: section},
	}
}

// aboutSessions is what a person has to know of both acts, at the end of the description of
// id.
func aboutSessions(id string) string {
	applier := ""
	if engine.appliesAsAnAccount {
		applier = " A row with no client port, such as a socket's, can be a replica's that applies as an account " +
			"(PRIVILEGE_CHECKS_USER): it is looked up in performance_schema.threads, and refused where that cannot be read, " +
			"which takes SELECT."
	}
	return "An id is one session's until the server restarts and counts again. So `client`, where its client connected " +
		"from as the Host column of `" + engine.NS + ".activity` and of `" + engine.NS + ".overview` with `detail` has it, " +
		"says which one is meant: another one is refused, and the keys on both lists give it. Clients on the server's own " +
		"socket all read `localhost`, so there the id alone counts, and after a restart it can be another's.\n\n" +
		"An agent gives both. A grant covers one value, so this takes two on `" + id + "`, one for the id and one for the " +
		"client, or a person's approval of the one call, which shows both. The server is asked for the pair, whatever " +
		"values are granted. A grant that names none covers every session.\n\n" +
		"Only a client's session is stopped: no replication thread, binary log dump, event scheduler or other thread of " +
		"the server's, and not rta's own connection." + applier + " An account stops its own sessions, and another's takes " +
		engine.killPrivilege + ". A server that is read only takes it too.\n\n" +
		"Refused through ProxySQL or MaxScale, which answer a KILL for a session of their own with the same number. What " +
		"was written to a table that is not transactional stays, and a MyISAM table is left unusable by a REPAIR TABLE or " +
		"OPTIMIZE TABLE that is stopped, until it is repaired."
}

// agentNamesOne is how an agent names one session, what the two values are worth, and what it
// takes to be let.
func agentNamesOne() string {
	return "Give `id` and `client` exactly as " + engine.NS + ".overview with `detail` lists them (ID and Host): together " +
		"they name one session, except that every client on the server's own socket is `localhost`, and there the id can be " +
		"another's after a restart. A grant covers one value, so this takes two from the operator, or their approval of " +
		"the call. "
}

// cancelInputs name one session too, and the one statement of it on a server that numbers them.
//
// **The statement is not of the scope.** Every value of the scope takes a grant, and one for
// the session is to cover this call as well: beside the session the number only makes the call
// do less, and as a value to be granted it would be one more reason to leave it out.
func cancelInputs() []plugin.Field {
	if !engine.numbersStatements {
		return sessionInputs()
	}
	return append(sessionInputs(), plugin.Field{Name: "statement", Type: plugin.Int, Min: 1,
		Help: "the one statement to cancel, by its number as the Query ID column has it: any other is left to run"})
}

func sessionCancelCapability() plugin.Capability {
	held, heldAgent := "", ""
	if engine.numbersStatements {
		held = " `statement`, the Query ID of both lists, which their key gives, holds the call to that one (`KILL QUERY " +
			"ID`): once the session is at another, it is refused. A stored procedure's statements each have a number of " +
			"their own, so a procedure is cancelled without it."
		heldAgent = "Give `statement` too, the row's Query ID: no other one is stopped. Not for a stored procedure, whose " +
			"statements each have their own. "
	}
	return cap(plugin.Capability{
		ID:       engine.NS + ".session.cancel",
		Title:    "Cancel a statement",
		Summary:  "Cancel what one session runs, and leave it connected",
		Keywords: []string{"kill", "abort", "interrupt", "thread", "stuck", "slow"},
		Examples: []plugin.Example{
			{Title: "cancel what one session runs", Inputs: map[string]any{"id": 4242}},
		},
		// Write and not Destructive: the statement is answered with an error, and its client
		// can run it again.
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "id",
		ScopeAlso:  []string{"client"},
		Flash:      true,
		Description: "Stops the statement one session is running (`KILL QUERY`), says whose session it is, and looks for a " +
			"moment at whether it stopped. That is whatever it runs when the call is made, which can be the statement after " +
			"the one that was seen." + held + " The session stays connected, and a transaction it was in stays open. One " +
			"that is asleep is refused: `" + engine.NS + ".session.end` lets go of what its transaction holds.\n\n" +
			aboutSessions(engine.NS+".session.cancel"),
		Agent: "Stops whatever the session runs at that moment; its transaction stays open. " + agentNamesOne() + heldAgent +
			"Refused for a session that is asleep, one that is gone, a thread of the server's own, and through a proxy. " +
			"Answers with whose session it was and whether the statement stopped, never with its text.",
		Run: cancelSession.onSession,
	}, cancelInputs()...)
}

func sessionEndCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       engine.NS + ".session.end",
		Title:    "End a session",
		Summary:  "End one client's session: its connection closes and its open transaction is rolled back",
		Keywords: []string{"kill", "terminate", "disconnect", "thread", "stuck", "lock"},
		Examples: []plugin.Example{
			{Title: "end one session", Inputs: map[string]any{"id": 4242}},
		},
		// Destructive: what the transaction had written is gone, and an application sees its
		// connection close.
		Safety:     plugin.Destructive,
		NeedsGrant: true,
		Scope:      "id",
		ScopeAlso:  []string{"client"},
		Flash:      true,
		Description: "Ends the session of one client (`KILL CONNECTION`): its connection closes, what its transaction had " +
			"not committed is rolled back, and the locks it held are let go. Says whose session it is before and after, " +
			"with how many rows it had changed, and looks for a moment at whether it is gone.\n\n" + aboutSessions(engine.NS+".session.end"),
		Agent: agentNamesOne() + "Refused for a session that is gone, a thread of the server's own such as replication's " +
			"or the event scheduler's, and through a proxy. Answers with whose session it was and whether it is gone, never " +
			"with the text of a statement.",
		Run: endSession.onSession,
	}, sessionInputs()...)
}
