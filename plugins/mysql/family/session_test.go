package family

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	stdnet "net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// thread is one row of the process list a fake server answers from.
type thread struct {
	id                       int64
	user, host, db           string
	command                  string
	seconds                  int64
	state                    string
	transaction, rowsChanged int64
	// statement is the number of what it runs, on a server that numbers them, and
	// runsNothing one that is at none.
	statement   int64
	runsNothing bool
	// inTransaction is a transaction InnoDB has open for it.
	inTransaction bool
	// started is what the performance schema says its thread was started for.
	started string
}

// threadServer is a server that has threads and kills the ones it is told to.
type threadServer struct {
	threads []thread
	// own is the connection id the server has for rta's connection.
	own int64
	// refuses is what the server answers a KILL with, and trxErr what it says when the
	// transactions cannot be read.
	refuses, trxErr error
	// startedErr is what it says when the threads of the performance schema cannot be read.
	startedErr error
	// cut is what a KILL that was carried out is answered with, silent a server that answers
	// no read once one has been, and silentAfter how many it answers first.
	cut         error
	silent      bool
	silentAfter int
	// before runs between the reading of a session and the KILL, and after behind it.
	before, after func(*threadServer)
	// lost is what every read answers once a KILL has been sent.
	lost error

	mu     sync.Mutex
	killed []string
	read   []string
	looked int
}

var (
	threadServersMu sync.Mutex
	threadServers   = map[string]*threadServer{}
)

func init() { sql.Register("mysql-threads", threadDriver{}) }

type threadDriver struct{}

func (threadDriver) Open(name string) (driver.Conn, error) {
	threadServersMu.Lock()
	defer threadServersMu.Unlock()
	return threadConn{threadServers[name]}, nil
}

type threadConn struct{ s *threadServer }

func (c threadConn) Prepare(q string) (driver.Stmt, error) { return threadStmt{c.s, q}, nil }
func (threadConn) Close() error                            { return nil }
func (threadConn) Begin() (driver.Tx, error)               { return nil, errors.New("not used") }

type threadStmt struct {
	s *threadServer
	q string
}

func (threadStmt) Close() error  { return nil }
func (threadStmt) NumInput() int { return -1 }

func (t threadStmt) Exec(args []driver.Value) (driver.Result, error) {
	s := t.s
	s.mu.Lock()
	defer s.mu.Unlock()
	verb, number, found := "", "", false
	for _, v := range []string{"KILL CONNECTION ", "KILL QUERY ID ", "KILL QUERY "} {
		if number, found = strings.CutPrefix(t.q, v); found {
			verb = v
			break
		}
	}
	id, err := strconv.ParseInt(number, 10, 64)
	if verb == "" || err != nil || len(args) > 0 {
		return nil, fmt.Errorf("no statement of this plugin's: %q with %v", t.q, args)
	}
	if s.before != nil {
		s.before(s)
	}
	i := slices.IndexFunc(s.threads, func(t thread) bool {
		if verb == "KILL QUERY ID " {
			return t.statement == id
		}
		return t.id == id
	})
	if i < 0 && verb == "KILL QUERY ID " {
		return nil, &mysql.MySQLError{Number: 1957, Message: "Unknown query id: " + number}
	}
	if i < 0 {
		return nil, &mysql.MySQLError{Number: 1094, Message: "Unknown thread id: " + number}
	}
	if s.refuses != nil {
		return nil, s.refuses
	}
	s.killed = append(s.killed, t.q)
	if s.after != nil {
		s.after(s)
	}
	return driver.RowsAffected(0), s.cut
}

func (t threadStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	t.s.mu.Lock()
	silent := t.s.silent && len(t.s.killed) > 0 && t.s.looked >= t.s.silentAfter
	t.s.mu.Unlock()
	if silent {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	values := make([]driver.Value, len(args))
	for i := range args {
		values[i] = args[i].Value
	}
	return t.Query(values)
}

func (t threadStmt) Query(args []driver.Value) (driver.Rows, error) {
	s := t.s
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read = append(s.read, t.q)
	if len(s.killed) > 0 {
		s.looked++
		if s.lost != nil {
			return nil, s.lost
		}
	}
	i := slices.IndexFunc(s.threads, func(t thread) bool { return t.id == args[0].(int64) })
	var row []string
	columns := 0
	switch {
	case strings.Contains(t.q, "performance_schema.threads"):
		if s.startedErr != nil {
			return nil, s.startedErr
		}
		columns = 1
		if i >= 0 && s.threads[i].started != "" {
			row = []string{s.threads[i].started}
		}
	case strings.Contains(t.q, "INNODB_TRX"):
		if s.trxErr != nil {
			return nil, s.trxErr
		}
		columns = 2
		if i >= 0 && s.threads[i].inTransaction {
			row = []string{strconv.FormatInt(s.threads[i].transaction, 10), strconv.FormatInt(s.threads[i].rowsChanged, 10)}
		}
	case strings.Contains(t.q, "CONNECTION_ID()"):
		columns = 7
		if i >= 0 {
			b := s.threads[i]
			row = []string{b.user, b.host, b.db, b.command, strconv.FormatInt(b.seconds, 10), b.state, strconv.FormatInt(s.own, 10)}
		}
		if strings.Contains(t.q, "QUERY_ID") {
			columns++
			if i >= 0 {
				row = append(row, strconv.FormatInt(s.threads[i].statement, 10))
			}
		}
	case strings.Contains(t.q, "QUERY_ID"):
		columns = 2
		if i >= 0 {
			row = []string{s.threads[i].command, strconv.FormatInt(s.threads[i].statement, 10)}
		}
	default:
		columns = 3
		if i >= 0 {
			row = []string{s.threads[i].command, strconv.FormatInt(s.threads[i].seconds, 10), strconv.FormatBool(s.threads[i].runsNothing)}
		}
	}
	if row == nil {
		return &fixtureRows{a: answerOf(make([]string, columns))}, nil
	}
	return &fixtureRows{a: answerOf(make([]string, columns), row)}, nil
}

// stuck is a session of an application that has been asleep in a transaction for an hour.
func stuck() thread {
	return thread{id: 4242, user: "app", host: "10.42.3.17:51324", db: "shop", command: "Sleep", seconds: 3720,
		inTransaction: true, transaction: 4980, rowsChanged: 12}
}

// running is the same session at work.
func running() thread {
	t := stuck()
	t.command, t.seconds, t.state = "Query", 720, "Sending data"
	return t
}

func threadsOf(threads ...thread) *threadServer { return &threadServer{threads: threads, own: 9999} }

// obeys ends or cancels as a server does whose thread looks at its flag at once.
func (s *threadServer) obeys() *threadServer {
	s.after = func(s *threadServer) {
		if strings.HasPrefix(s.killed[len(s.killed)-1], "KILL CONNECTION") {
			s.threads = nil
			return
		}
		s.threads[0].command, s.threads[0].seconds, s.threads[0].state, s.threads[0].statement = "Sleep", 0, "", 0
	}
	return s
}

// atOnce is how long a test waits for what a KILL did.
var atOnce = patience{every: time.Millisecond, limit: 100 * time.Millisecond}

// greeted is what the server's first packet said the connection is called.
func greeted(id uint32) func() (uint32, bool) { return func() (uint32, bool) { return id, true } }

func actOn(t *testing.T, s *threadServer, verb string, r plugin.Request) (view.View, *view.Error) {
	t.Helper()
	return actGreeted(t, s, verb, r, greeted(9999))
}

func actGreeted(t *testing.T, s *threadServer, verb string, r plugin.Request, greeting func() (uint32, bool)) (view.View, *view.Error) {
	t.Helper()
	asked, verr := askedSession(r)
	if verr != nil {
		return nil, verr
	}
	threadServersMu.Lock()
	threadServers[t.Name()] = s
	threadServersMu.Unlock()
	db, err := sql.Open("mysql-threads", t.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	act := endSession
	if verb == "cancel" {
		act = cancelSession
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	v, err := act.run(ctx, db, r, asked, greeting, atOnce)
	if err != nil {
		if !errors.As(err, &verr) {
			t.Fatalf("%s: %T is no *view.Error: %v", verb, err, err)
		}
		return nil, verr
	}
	return v, nil
}

func sessionReq(t *testing.T, verb string, values map[string]any) plugin.Request {
	t.Helper()
	return req(t, engine.NS+".session."+verb, values)
}

func dryRunSession(t *testing.T, verb string, values map[string]any) plugin.Request {
	t.Helper()
	for _, c := range Plugin(engine, "dev").Capabilities {
		if c.ID == engine.NS+".session."+verb {
			return plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), true, false)
		}
	}
	t.Fatalf("no capability session.%s", verb)
	return plugin.Request{}
}

func linesOf(t *testing.T, v view.View) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		out[p.Key] = p.Value
	}
	return out
}

var (
	theStuckOne = map[string]any{"id": 4242, "client": "10.42.3.17:51324"}
	bothVerbs   = map[string]func() thread{"end": stuck, "cancel": running}
)

func TestTheEndOfASessionSaysWhoItWas(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		s := threadsOf(stuck()).obeys()
		v, verr := actOn(t, s, "end", sessionReq(t, "end", theStuckOne))
		if verr != nil {
			t.Fatal(verr)
		}
		if first := v.(view.KeyValue).Pairs[0]; first.Key != "ended" {
			t.Errorf("the answer opens with %+v", first)
		}
		want := map[string]string{
			"ended":       "session 4242 (app on shop)",
			"user":        "app",
			"database":    "shop",
			"client":      "10.42.3.17:51324",
			"command":     "Sleep for 1h2m",
			"transaction": "open for 1h23m with 12 rows changed, rolled back with the session",
		}
		if got := linesOf(t, v); !reflect.DeepEqual(got, want) {
			t.Errorf("got  %v\nwant %v", got, want)
		}
		if want := []string{"KILL CONNECTION 4242"}; !slices.Equal(s.killed, want) {
			t.Errorf("sent %q, want %q", s.killed, want)
		}
	})
}

func TestACancelledStatementLeavesItsSession(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		s := threadsOf(running()).obeys()
		v, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", theStuckOne))
		if verr != nil {
			t.Fatal(verr)
		}
		got := linesOf(t, v)
		for key, want := range map[string]string{
			"cancelled":   "what session 4242 ran (app on shop)",
			"command":     "Query for 12m",
			"state":       "Sending data",
			"transaction": "open for 1h23m with 12 rows changed",
			"now":         "Sleep, still connected",
		} {
			if got[key] != want {
				t.Errorf("%s is %q, want %q", key, got[key], want)
			}
		}
		if want := []string{"KILL QUERY 4242"}; !slices.Equal(s.killed, want) {
			t.Errorf("sent %q, want %q", s.killed, want)
		}
	})
}

func TestAPreviewSaysWhoAndKillsNobody(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			s := threadsOf(session()).obeys()
			v, verr := actOn(t, s, verb, dryRunSession(t, verb, theStuckOne))
			if verr != nil {
				t.Fatalf("%s: %v", verb, verr)
			}
			if len(s.killed) > 0 {
				t.Errorf("%s: a dry run sent %q", verb, s.killed)
			}
			got := linesOf(t, v)
			if first := v.(view.KeyValue).Pairs[0]; !strings.HasPrefix(first.Key, "would ") || !strings.Contains(first.Value, "4242") {
				t.Errorf("%s: the preview opens with %+v", verb, first)
			}
			for _, key := range []string{"user", "database", "client", "command", "transaction"} {
				if got[key] == "" {
					t.Errorf("%s: the preview does not say the %s: %v", verb, key, got)
				}
			}
		}
	})
}

// An id is a session's until the server restarts, and a list read before that, or from
// another server behind the same name, can name somebody else.
func TestAnIDThatIsAnotherClientsIsNotKilled(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			other := session()
			other.host = "10.42.3.17:51325"
			s := threadsOf(other).obeys()
			_, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne))
			if verr == nil || verr.Code != engine.NS+".session.changed" || verr.Input != "client" || len(s.killed) > 0 {
				t.Errorf("%s: %+v, sent %q; want session.changed and nothing sent", verb, verr, s.killed)
				continue
			}
			if !strings.Contains(verr.Message, "10.42.3.17:51325") {
				t.Errorf("%s: %q does not say whose it is", verb, verr.Message)
			}
		}
	})
}

func TestASessionThatIsGoneIsSaidToBe(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			_, verr := actOn(t, threadsOf(), verb, sessionReq(t, verb, theStuckOne))
			if verr == nil || verr.Code != engine.NS+".session.missing" || !strings.Contains(verr.Hint, "finished") ||
				!strings.Contains(verr.Hint, "PROCESS") {
				t.Errorf("%s: %+v, want session.missing that says it may have finished or be hidden", verb, verr)
			}
			// 1094 is the server's own word for it, between the reading and the KILL.
			s := threadsOf(session())
			s.before = func(s *threadServer) { s.threads = nil }
			if _, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne)); verr == nil || verr.Code != engine.NS+".session.missing" {
				t.Errorf("%s: gone before the KILL: %+v, want session.missing", verb, verr)
			}
		}
	})
}

func TestTheSessionThatAsksIsNotItsOwnTarget(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			s := threadsOf(session()).obeys()
			s.own = 4242
			_, verr := actGreeted(t, s, verb, sessionReq(t, verb, theStuckOne), greeted(4242))
			if verr == nil || verr.Code != engine.NS+".session.own" || len(s.killed) > 0 {
				t.Errorf("%s: %+v, sent %q; want session.own", verb, verr, s.killed)
			}
		}
	})
}

// ProxySQL and MaxScale answer a KILL themselves and take the number for one of their own
// sessions, which is somebody else's. What tells them from a server is that the number they
// greeted rta with is not the one the server has for the connection.
func TestAKillIsNotSentThroughAProxyThatNumbersItsOwnSessions(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			for name, greeting := range map[string]func() (uint32, bool){
				"another number": greeted(12), "none that was read": func() (uint32, bool) { return 0, false },
			} {
				s := threadsOf(session()).obeys()
				_, verr := actGreeted(t, s, verb, sessionReq(t, verb, theStuckOne), greeting)
				if verr == nil || verr.Code != engine.NS+".session.proxied" || !strings.Contains(verr.Hint, "ProxySQL") ||
					len(s.killed) > 0 {
					t.Errorf("%s, %s: %+v, sent %q; want session.proxied", verb, name, verr, s.killed)
				}
			}
		}
	})
}

func TestAServerThreadIsNotASession(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for name, own := range map[string]thread{
			"a replication applier":    {user: "system user", command: "Query", state: "Replica has read all relay log"},
			"a replication receiver":   {user: "system user", host: "connecting host", command: "Connect"},
			"MariaDB's applier":        {user: "system user", command: "Slave_SQL"},
			"the event scheduler":      {user: "event_scheduler", host: "localhost", command: "Daemon"},
			"a daemon":                 {user: "app", host: "localhost", command: "Daemon"},
			"a replica's dump":         {user: "repl", host: "10.0.0.8:40112", command: "Binlog Dump"},
			"a replica's dump by GTID": {user: "repl", host: "10.0.0.8:40112", command: "Binlog Dump GTID"},
			"a replica registering":    {user: "repl", host: "10.0.0.8:40112", command: "Register Slave"},
			"an old replica's copy":    {user: "repl", host: "10.0.0.8:40112", command: "Table Dump"},
			"an applier under PRIVILEGE_CHECKS_USER": {user: "applier", host: "localhost", command: "Query",
				started: "thread/sql/replica_worker"},
			"the same, on MySQL 5.7's names": {user: "applier", host: "localhost", command: "Query",
				started: "thread/sql/slave_sql"},
			"a clone":                     {user: "clone", host: "10.0.0.8:40112", command: "Clone"},
			"an event, or a login":        {user: "app", host: "localhost", command: "Connect"},
			"a command of a later server": {user: "app", host: "10.0.0.8:40112", command: "Teleport"},
		} {
			for verb := range bothVerbs {
				own.id = 4242
				s := threadsOf(own).obeys()
				_, verr := actOn(t, s, verb, sessionReq(t, verb, map[string]any{"id": 4242}))
				if verr == nil || verr.Code != engine.NS+".session.server" || !strings.Contains(verr.Message, own.command) || len(s.killed) > 0 {
					t.Errorf("%s on %s: %+v, sent %q; want session.server naming its command", verb, name, verr, s.killed)
				}
			}
		}
	})
}

// MySQL lists a session as Killed once a KILL CONNECTION reached it, and there is nothing to
// add. MariaDB lists it so from a KILL QUERY on, and there the harder one still raises what it
// was told: it is how to end a session whose statement does not stop.
func TestASessionToldToStopIsToldAgainOnlyWhereThatAddsSomething(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		told := func() *threadServer {
			told := running()
			told.command = "Killed"
			return threadsOf(told)
		}
		s := told()
		_, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", theStuckOne))
		if verr == nil || verr.Code != engine.NS+".session.stopping" || len(s.killed) > 0 {
			t.Errorf("cancel: %+v, sent %q; want session.stopping", verr, s.killed)
		} else if names := strings.Contains(verr.Hint, "session end 4242"); names != (engine.NS == "mariadb") {
			t.Errorf("cancel: the hint is %q; ending is named where it still adds something", verr.Hint)
		}

		s = told().obeys()
		v, verr := actOn(t, s, "end", sessionReq(t, "end", theStuckOne))
		if engine.NS == "mysql" {
			if verr == nil || verr.Code != "mysql.session.stopping" || !strings.Contains(verr.Hint, "rolling") || len(s.killed) > 0 {
				t.Errorf("end: %+v, sent %q; want session.stopping", verr, s.killed)
			}
			return
		}
		if verr != nil || !slices.Equal(s.killed, []string{"KILL CONNECTION 4242"}) {
			t.Fatalf("end after a cancel that is pending: %+v, sent %q", verr, s.killed)
		}
		if first := v.(view.KeyValue).Pairs[0]; first.Key != "ended" {
			t.Errorf("the answer opens with %+v", first)
		}
		// The account is still read: a thread of the server's own is not a session for having
		// been told to stop.
		own := told()
		own.threads[0].user, own.threads[0].host = "system user", ""
		if _, verr := actOn(t, own, "end", sessionReq(t, "end", map[string]any{"id": 4242})); verr == nil ||
			verr.Code != "mariadb.session.server" || len(own.killed) > 0 {
			t.Errorf("an applier that was told to stop: %+v, sent %q; want session.server", verr, own.killed)
		}
	})
}

// A replica that applies under PRIVILEGE_CHECKS_USER reads as that account at a Query, and
// what it was started for is in one table, which takes a privilege no KILL does. With no port
// of a client's in the row either, it could be the applier.
func TestASessionThatMayBeAReplicasIsNotKilled(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		denied := &mysql.MySQLError{Number: 1142, Message: "SELECT command denied to user 'ops'@'%' for table 'threads'"}
		act := func(verb, host, started string, startedErr error) (*threadServer, *view.Error) {
			t.Helper()
			session := bothVerbs[verb]()
			session.host, session.started = host, started
			s := threadsOf(session).obeys()
			s.startedErr = startedErr
			values := map[string]any{"id": 4242}
			if host != "" {
				values["client"] = listed(host)
			}
			_, verr := actOn(t, s, verb, sessionReq(t, verb, values))
			return s, verr
		}
		for verb := range bothVerbs {
			for _, host := range []string{"", "%", "localhost", "%.example.com", "db.example.com", "10.0.0.%", "::1", "::1:4000",
				"2001:db8::%:12", "2001:db8:%:1:12", "198.51.100.0/255.255.255.0"} {
				for why, tc := range map[string]struct {
					err  error
					hint string
				}{
					"it may not be read":     {denied, "GRANT SELECT ON performance_schema.threads"},
					"it has no row":          {nil, "performance schema"},
					"the read itself failed": {errors.New("packets out of order"), "performance_schema.threads"},
				} {
					s, verr := act(verb, host, "", tc.err)
					if engine.NS == "mariadb" {
						// Whose appliers are "system user" whatever they apply as.
						if verr != nil || len(s.killed) != 1 {
							t.Errorf("%s, client %q, %s: %+v, sent %q; want it done", verb, host, why, verr, s.killed)
						}
						continue
					}
					if verr == nil || verr.Code != "mysql.session.unclear" || !strings.Contains(verr.Hint, tc.hint) || len(s.killed) > 0 {
						t.Errorf("%s, client %q, %s: %+v, sent %q; want session.unclear with %q", verb, host, why, verr, s.killed, tc.hint)
					}
				}
				if s, verr := act(verb, host, "thread/sql/one_connection", nil); verr != nil || len(s.killed) != 1 {
					t.Errorf("%s, client %q that is known to be one: %+v, sent %q", verb, host, verr, s.killed)
				}
			}
			// An address with a port is where a client connected from.
			for _, host := range []string{"10.42.3.17:51324", "app_1.example.com:51324", "::1:51324", "2001:db8::1:51324"} {
				if s, verr := act(verb, host, "", denied); verr != nil || len(s.killed) != 1 {
					t.Errorf("%s, client %q: %+v, sent %q", verb, host, verr, s.killed)
				}
			}
		}
	})
}

// MariaDB writes Busy where it could not look at a thread just then.
func TestASessionTheServerCouldNotLookAtIsNotCalledAnything(t *testing.T) {
	for verb := range bothVerbs {
		useEngine(t, MariaDB)
		busy := running()
		busy.command = "Busy"
		s := threadsOf(busy).obeys()
		if _, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne)); verr == nil || verr.Code != "mariadb.session.busy" ||
			!verr.Retryable || len(s.killed) > 0 {
			t.Errorf("%s: %+v, sent %q; want session.busy, to try again", verb, verr, s.killed)
		}
	}
}

// SET TIMESTAMP can put the beginning of a statement ahead of the clock, and TIME below zero.
func TestATimeBelowZeroIsNotAnotherStatement(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		ahead := running()
		ahead.seconds = -500
		s := threadsOf(ahead)
		v, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", theStuckOne))
		if verr != nil {
			t.Fatal(verr)
		}
		if first := v.(view.KeyValue).Pairs[0]; first.Key != "told to stop" {
			t.Errorf("a statement that still runs is answered %+v at look %d", first, s.looked)
		}
		if got := linesOf(t, v)["command"]; got != "Query for 0s" {
			t.Errorf("command = %q for a time below zero", got)
		}
	})
}

// An error reads as nothing done, and here the session may be ending.
func TestAKillWhoseAnswerIsLostMayHaveArrived(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			for name, tc := range map[string]struct {
				with error
				code string
			}{
				"the connection broke":        {mysql.ErrInvalidConn, ".session.unanswered"},
				"the caller waited no longer": {context.DeadlineExceeded, ".session.unanswered"},
				"rta's statement was stopped": {&mysql.MySQLError{Number: 1317, Message: "Query execution was interrupted"}, ".session.unanswered"},
				"the server went down":        {&mysql.MySQLError{Number: 1053, Message: "Server shutdown in progress"}, ".session.unanswered"},
				"rta's session was ended":     {&mysql.MySQLError{Number: 1927, Message: "Connection was killed"}, ".session.unanswered"},
				"the server refused it":       {&mysql.MySQLError{Number: 1064, Message: "You have an error in your SQL syntax"}, ".query.failed"},
			} {
				s := threadsOf(session()).obeys()
				s.cut = tc.with
				_, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne))
				if verr == nil || verr.Code != engine.NS+tc.code {
					t.Errorf("%s, %s: %+v, want %s", verb, name, verr, tc.code)
					continue
				}
				if tc.code == ".session.unanswered" && (!strings.Contains(verr.Message, "may have arrived") ||
					!strings.Contains(verr.Message, "4242") || !strings.Contains(verr.Hint, engine.NS+" activity")) {
					t.Errorf("%s, %s: %q, %q; want that it may have arrived and what shows it", verb, name, verr.Message, verr.Hint)
				}
			}
			// The driver answers so only where nothing left this machine.
			s := threadsOf(session()).obeys()
			s.cut = driver.ErrBadConn
			if _, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne)); verr == nil || verr.Code == engine.NS+".session.unanswered" {
				t.Errorf("%s: a KILL that was never sent is answered %+v", verb, verr)
			}
		}
	})
}

func TestAServerThatFallsSilentAfterTheKillDoesNotKeepTheCall(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			s := threadsOf(session())
			s.silent = true
			began := time.Now()
			v, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne))
			if verr != nil {
				t.Fatalf("%s: a KILL that was sent is answered as a failure: %v", verb, verr)
			}
			if time.Since(began) > 10*time.Second {
				t.Errorf("%s: the look lasted as long as the caller waits", verb)
			}
			if got := v.(view.KeyValue); got.Pairs[0].Key != "told to stop" || len(got.Warnings) != 1 ||
				got.Warnings[0].Code != engine.NS+".session.unread" {
				t.Errorf("%s: %+v %+v, want what was sent and session.unread", verb, got.Pairs[0], got.Warnings)
			}
		}
	})
}

// The time to look runs out in the middle of a read as often as between two, and what the
// read before it saw is known all the same.
func TestASessionSeenBeforeTheTimeToLookRanOutIsSaidToBeThere(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			s := threadsOf(session())
			s.silent, s.silentAfter = true, 1
			v, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne))
			if verr != nil {
				t.Fatalf("%s: a KILL that was sent is answered as a failure: %v", verb, verr)
			}
			if got := v.(view.KeyValue); got.Pairs[0].Key != "told to stop" || len(got.Warnings) != 1 ||
				got.Warnings[0].Code != engine.NS+".session.pending" {
				t.Errorf("%s: %+v %+v, want what was sent and session.pending", verb, got.Pairs[0], got.Warnings)
			}
		}
	})
}

func TestAClientsThreadIsAClients(t *testing.T) {
	for _, started := range []string{"thread/sql/one_connection", "thread/thread_pool/tp_one_connection", "thread/mysqlx/worker"} {
		mine := stuck()
		mine.started = started
		s := threadsOf(mine).obeys()
		if _, verr := actOn(t, s, "end", sessionReq(t, "end", theStuckOne)); verr != nil {
			t.Errorf("%s: %v", started, verr)
		}
	}
}

func TestThereIsNothingToCancelInASessionThatIsAsleep(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		s := threadsOf(stuck()).obeys()
		_, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", theStuckOne))
		if verr == nil || verr.Code != engine.NS+".session.idle" || len(s.killed) > 0 ||
			!strings.Contains(verr.Hint, engine.NS+" session end 4242 --client 10.42.3.17:51324") {
			t.Errorf("%+v, sent %q; want session.idle that names what ends it", verr, s.killed)
		}
		quiet := stuck()
		quiet.inTransaction = false
		if _, verr := actOn(t, threadsOf(quiet), "cancel", sessionReq(t, "cancel", theStuckOne)); verr == nil ||
			verr.Code != engine.NS+".session.idle" || strings.Contains(verr.Hint, "session end") {
			t.Errorf("one with no transaction: %+v, want session.idle with nothing to end it for", verr)
		}
	})
}

// KILL sets a flag, and the thread looks at it when it next does.
func TestAKillSentIsNotASessionEnded(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			s := threadsOf(session())
			v, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne))
			if verr != nil {
				t.Fatalf("%s: %v", verb, verr)
			}
			got := v.(view.KeyValue)
			if got.Pairs[0].Key != "told to stop" || len(got.Warnings) != 1 || got.Warnings[0].Code != engine.NS+".session.pending" {
				t.Errorf("%s: %+v %+v, want what was sent and session.pending", verb, got.Pairs[0], got.Warnings)
			}
			if s.looked < 2 {
				t.Errorf("%s: looked %d times, want again after a moment", verb, s.looked)
			}
			s = threadsOf(session())
			s.lost = errors.New("invalid connection")
			v, verr = actOn(t, s, verb, sessionReq(t, verb, theStuckOne))
			if verr != nil {
				t.Fatalf("%s: a KILL that was sent is answered as a failure: %v", verb, verr)
			}
			if got := v.(view.KeyValue); got.Pairs[0].Key != "told to stop" || len(got.Warnings) != 1 ||
				got.Warnings[0].Code != engine.NS+".session.unread" {
				t.Errorf("%s: %+v %+v, want what was sent and session.unread", verb, got.Pairs[0], got.Warnings)
			}
		}
		// The next statement of the same session is not the one that was cancelled.
		s := threadsOf(running())
		s.after = func(s *threadServer) { s.threads[0].seconds = 0 }
		v, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", theStuckOne))
		if verr != nil {
			t.Fatal(verr)
		}
		if first := v.(view.KeyValue).Pairs[0]; first.Key != "cancelled" {
			t.Errorf("a session that went on to its next statement is answered %+v", first)
		}
	})
}

func TestARefusedKillSaysWhichPrivilegeItTakes(t *testing.T) {
	want := map[string]string{"mysql": "CONNECTION_ADMIN", "mariadb": "CONNECTION ADMIN"}
	forEachEngine(t, func(t *testing.T) {
		for verb, call := range map[string]string{"end": "CALL mysql.rds_kill(4242)", "cancel": "CALL mysql.rds_kill_query(4242)"} {
			for _, number := range []uint16{1095, 1227} {
				s := threadsOf(bothVerbs[verb]())
				s.refuses = &mysql.MySQLError{Number: number, Message: "You are not owner of thread 4242"}
				_, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne))
				if verr == nil || verr.Code != engine.NS+".denied" || !strings.Contains(verr.Hint, want[engine.NS]) ||
					!strings.Contains(verr.Hint, "SUPER") || !strings.Contains(verr.Hint, call) {
					t.Errorf("%s, %d: %+v, want %s.denied naming %s and %s", verb, number, verr, engine.NS, want[engine.NS], call)
				}
			}
		}
	})
}

// The transactions take PROCESS, and a page is a page without them.
func TestATransactionThatCannotBeReadCostsItsLineAlone(t *testing.T) {
	s := threadsOf(stuck()).obeys()
	s.trxErr = &mysql.MySQLError{Number: 1227, Message: "Access denied; you need (at least one of) the PROCESS privilege(s)"}
	v, verr := actOn(t, s, "end", dryRunSession(t, "end", theStuckOne))
	if verr != nil {
		t.Fatal(verr)
	}
	if got, said := linesOf(t, v)["transaction"]; said {
		t.Errorf("transaction = %q where it could not be read", got)
	}
}

func TestAnAgentNamesTheClientAndNotOnlyTheID(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb := range bothVerbs {
			overMCP := func(values map[string]any) plugin.Request {
				return sessionReq(t, verb, values).WithSurface(plugin.SurfaceMCP)
			}
			if _, verr := askedSession(overMCP(map[string]any{"id": 4242})); verr == nil ||
				verr.Code != engine.NS+".session.client.missing" || verr.Input != "client" || !verr.Refusal {
				t.Errorf("%s over MCP by the id alone: %+v, want session.client.missing", verb, verr)
			}
			if _, verr := askedSession(overMCP(theStuckOne)); verr != nil {
				t.Errorf("%s over MCP with both: %v", verb, verr)
			}
			if _, verr := askedSession(sessionReq(t, verb, map[string]any{"id": 4242})); verr != nil {
				t.Errorf("%s at a terminal by the id alone: %v", verb, verr)
			}
			for _, c := range Plugin(engine, "dev").Capabilities {
				if c.ID == engine.NS+".session."+verb &&
					(c.Scope != "id" || !slices.Equal(c.ScopeAlso, []string{"client"}) || !c.NeedsGrant) {
					t.Errorf("%s: scope %q and %q, grant %v; a grant would not name one session", c.ID, c.Scope, c.ScopeAlso, c.NeedsGrant)
				}
			}
		}
	})
}

func TestTheTextOfAStatementIsNeverAskedFor(t *testing.T) {
	for name, q := range map[string]string{"reading": sessionSQL, "its transaction": sessionTransactionSQL,
		"its thread": sessionThreadSQL, "looking again": sessionLeftSQL, "reading for one statement": sessionAndStatementSQL,
		"looking again at one statement": statementLeftSQL} {
		// Whether there is one is not what it says.
		asked := strings.ReplaceAll(q, "INFO IS NULL", "")
		for _, word := range strings.FieldsFunc(asked, func(r rune) bool { return (r < 'A' || r > 'z') && r != '_' }) {
			if word == "INFO" || word == "trx_query" || word == "PROCESSLIST_INFO" || word == "*" {
				t.Errorf("%s asks for the text of a statement:\n%s", name, q)
			}
		}
	}
}

func TestAKeyOnASessionHandsOverWhatTellsItApart(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		cancels := map[string]string{"client": "Host"}
		if engine.NS == "mariadb" {
			cancels["statement"] = "Query ID"
		}
		keys := func(section string) []plugin.Action {
			return []plugin.Action{
				{Key: "X", Label: "cancel statement", Target: engine.NS + ".session.cancel", Source: plugin.ActionRow,
					Seed: cancels, Confirm: true, Section: section},
				{Key: "x", Label: "end session", Target: engine.NS + ".session.end", Source: plugin.ActionRow,
					Seed: map[string]string{"client": "Host"}, Bare: true, Section: section},
			}
		}
		for _, c := range Plugin(engine, "dev").Capabilities {
			switch c.ID {
			case engine.NS + ".activity":
				if !reflect.DeepEqual(c.Actions, keys("")) {
					t.Errorf("%s: actions = %+v\nwant      %+v", c.ID, c.Actions, keys(""))
				}
			case engine.NS + ".overview":
				if !reflect.DeepEqual(c.Actions, keys("activity")) {
					t.Errorf("%s: actions = %+v\nwant      %+v", c.ID, c.Actions, keys("activity"))
				}
			case engine.NS + ".session.end", engine.NS + ".session.cancel":
				for _, f := range c.Inputs {
					if (f.Name == "id" || f.Name == "client" || f.Name == "statement") && !f.Seedable() {
						t.Errorf("%s: no row can fill %s", c.ID, f.Name)
					}
				}
			}
		}
	})
}

// The overview has several lists with a Host or an id in them, and the keys are for one.
func TestTheKeysOfTheOverviewAreOnItsListOfSessions(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, item := range newOverviewFake(t, scenario("replica")).page(t).Items {
			if item.Title != "activity" {
				continue
			}
			columns := []string{}
			for _, c := range item.View.(view.Table).Columns {
				columns = append(columns, c.Name)
			}
			if item.ID != "activity" || !slices.Contains(columns, "ID") || !slices.Contains(columns, "Host") {
				t.Errorf("the list is section %q with columns %v; the keys name \"activity\" and read ID and Host", item.ID, columns)
			}
			for _, key := range sessionKeys(activitySection) {
				for input, column := range key.Seed {
					if !slices.Contains(columns, column) {
						t.Errorf("%s reads %s from %q, and the columns are %v", key.Key, input, column, columns)
					}
				}
			}
			return
		}
		t.Error("no list of sessions")
	})
}

// The cell a key reads is what the session is asked for by, whatever name the client's host
// has: the column draws an odd one written out, and so does the comparison.
func TestTheHostAsItIsShownIsTheHostItIsComparedWith(t *testing.T) {
	odd := stuck()
	odd.host = "app\x1b[31m:51324"
	s := threadsOf(odd).obeys()
	if _, verr := actOn(t, s, "end", sessionReq(t, "end", map[string]any{"id": 4242, "client": listed(odd.host)})); verr != nil {
		t.Errorf("the row's own cell is refused: %v", verr)
	}
}

// greets listens as a server does that greets with that connection id, a byte at a time, and
// then says nothing.
func greets(t *testing.T, version string, id uint32) string {
	t.Helper()
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	body := append([]byte{10}, version...)
	body = append(body, 0, byte(id), byte(id>>8), byte(id>>16), byte(id>>24))
	body = append(body, make([]byte, 30)...)
	packet := append([]byte{byte(len(body)), 0, 0, 0}, body...)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		for i := range packet {
			if _, err := conn.Write(packet[i : i+1]); err != nil {
				return
			}
		}
		_ = conn.Close()
	}()
	return ln.Addr().String()
}

func TestTheConnectionIDIsReadFromTheGreeting(t *testing.T) {
	for name, tc := range map[string]struct {
		version string
		id      uint32
	}{
		"MySQL": {"8.4.3", 4711}, "MariaDB": {"5.5.5-11.4.2-MariaDB-log", 0x01020304}, "the largest": {"9.1.0", 1<<32 - 1},
	} {
		hello := &serverHello{}
		conn, err := hello.dial(context.Background(), "tcp", greets(t, tc.version, tc.id))
		if err != nil {
			t.Fatal(err)
		}
		if _, known := hello.connectionID(); known {
			t.Errorf("%s: an id was known before the server said anything", name)
		}
		var read []byte
		for {
			buf := make([]byte, 7)
			n, err := conn.Read(buf)
			read = append(read, buf[:n]...)
			if err != nil {
				break
			}
		}
		_ = conn.Close()
		if id, known := hello.connectionID(); !known || id != tc.id {
			t.Errorf("%s: read %d (%v), want %d", name, id, known, tc.id)
		}
		if want := 4 + 1 + len(tc.version) + 1 + 4 + 30; len(read) != want {
			t.Errorf("%s: %d bytes reached the driver, want all %d", name, len(read), want)
		}
	}
	// An error in place of a greeting has no id in it: too many connections, a host that is blocked.
	hello := &serverHello{}
	hello.read([]byte{23, 0, 0, 0, 0xff, 0x10, 0x04, 'T', 'o', 'o', ' ', 'm', 'a', 'n', 'y', 0, 1, 2, 3, 4})
	if id, known := hello.connectionID(); known {
		t.Errorf("an error was read as the greeting of connection %d", id)
	}
}
