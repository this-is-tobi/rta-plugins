package main

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// endless is a server whose statements end when they are cancelled and not before. began has
// one word for each that was sent to it, and told one for each it was asked to cancel.
//
// It is slow to take the request, as a server a network away is: one that has it before the
// driver is through with sending says nothing about whether anybody waited.
type endless struct {
	port        int
	began, told chan struct{}
}

// manner is how an endless server behaves with a statement.
type manner int

const (
	// polite ends it when it is asked to, and then the connection that asked.
	polite manner = iota
	// lingering ends it, and is not heard to close a connection: one behind a forward, which
	// passes on what a server says at once and that it has closed a second late.
	lingering
	// broken drops the connection of the statement, and never comes to a request to cancel.
	broken
)

// serveEndless is that server.
func serveEndless(t *testing.T, how manner) endless {
	t.Helper()
	const slow = 100 * time.Millisecond
	key := []byte{1, 2, 3, 4}
	s := endless{began: make(chan struct{}, 8), told: make(chan struct{}, 8)}
	stop, over := make(chan struct{}, 8), make(chan struct{})
	t.Cleanup(func() { close(over) })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	s.port = l.Addr().(*net.TCPAddr).Port

	session := func(backend *pgproto3.Backend) {
		backend.Send(&pgproto3.AuthenticationOk{})
		backend.Send(&pgproto3.BackendKeyData{ProcessID: 4242, SecretKey: key})
		backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		for backend.Flush() == nil {
			message, err := backend.Receive()
			if err != nil {
				return
			}
			switch message.(type) {
			case *pgproto3.Query, *pgproto3.Parse:
				s.began <- struct{}{}
				if how == broken {
					return
				}
				<-stop
				backend.Send(&pgproto3.ErrorResponse{Severity: "ERROR", Code: "57014",
					Message: "canceling statement due to user request"})
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			case *pgproto3.Terminate:
				return
			}
		}
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				if how == lingering {
					defer func() { <-over }()
				}
				backend := pgproto3.NewBackend(conn, conn)
				asked, err := backend.ReceiveStartupMessage()
				if err != nil {
					return
				}
				if c, ok := asked.(*pgproto3.CancelRequest); ok {
					if how == broken {
						<-over
					}
					time.Sleep(slow)
					if c.ProcessID == 4242 && bytes.Equal(c.SecretKey, key) {
						s.told <- struct{}{}
						stop <- struct{}{}
					}
					return
				}
				session(backend)
			}()
		}
	}()
	return s
}

// A query somebody gave up on went on in the server for as long as it took: the driver asks for
// it to be cancelled in the background, and the plugin's process had ended by then.
func TestAStoppedCallStopsItsStatementOnTheServer(t *testing.T) {
	server := serveEndless(t, polite)
	asked := func(id string, own map[string]any) plugin.Request {
		at := map[string]any{"host": "127.0.0.1", "port": server.port, "tls": "disable"}
		maps.Copy(at, own)
		return reqFor(t, id, at)
	}
	query, forQuery := findCapability(t, "pg.query").Run, asked("pg.query", map[string]any{"sql": "select pg_sleep(3600)"})
	forDump, forRestore := asked("pg.dump", nil), asked("pg.restore", map[string]any{"file": "dump"})
	for name, run := range map[string]func(context.Context) bool{
		"a query":                    func(ctx context.Context) bool { _, err := query(ctx, forQuery); return err != nil },
		"what a dump asks before it": func(ctx context.Context) bool { _, verr := describeSource(ctx, forDump); return verr != nil },
		"what a restore asks before it": func(ctx context.Context) bool {
			_, verr := checkTarget(ctx, forRestore, formatPlain)
			return verr != nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			failed := make(chan bool, 1)
			go func() { failed <- run(ctx) }()
			select {
			case <-server.began:
			case <-failed:
				t.Fatal("the call came back before its statement was sent")
			}
			stop()
			if !<-failed {
				t.Error("a call that was stopped came back with an answer")
			}
			select {
			case <-server.told:
			default:
				t.Error("the call was over before the server had been asked to cancel")
			}
		})
	}
}

// What a server says of a statement it gave up is there long before it is heard to close the
// connections, and that was waited for, with the forward.
func TestAStoppedCallIsOverWhenTheServerSaysItsStatementIs(t *testing.T) {
	server := serveEndless(t, lingering)
	run, asked := findCapability(t, "pg.query").Run, reqFor(t, "pg.query", map[string]any{
		"host": "127.0.0.1", "port": server.port, "tls": "disable", "sql": "select pg_sleep(3600)"})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	back := make(chan error, 1)
	go func() { _, err := run(ctx, asked); back <- err }()
	<-server.began
	stop()
	select {
	case err := <-back:
		if err == nil {
			t.Error("a call that was stopped came back with an answer")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call waited for the server to close its connections")
	}
	select {
	case <-server.told:
	default:
		t.Error("the call was over before the server had been asked to cancel")
	}
}

// piped is a connection to a server on a pipe, for a test on a clock of its own. It has a word
// for "begin", and none for another statement: one that gives a key to cancel with ends it when
// it is asked to, and any other says nothing more. asked counts the requests to cancel.
func piped(ctx context.Context, t *testing.T, key []byte) (conn *pgx.Conn, asked *atomic.Int32) {
	t.Helper()
	cfg, err := pgx.ParseConfig("host=127.0.0.1 port=5432 user=u dbname=d sslmode=disable passfile=''")
	if err != nil {
		t.Fatal(err)
	}
	asked, stop := new(atomic.Int32), make(chan struct{}, 8)
	session := func(backend *pgproto3.Backend) {
		backend.Send(&pgproto3.AuthenticationOk{})
		if key != nil {
			backend.Send(&pgproto3.BackendKeyData{ProcessID: 4242, SecretKey: key})
		}
		backend.Send(&pgproto3.ParameterStatus{Name: "standard_conforming_strings", Value: "on"})
		backend.Send(&pgproto3.ParameterStatus{Name: "client_encoding", Value: "UTF8"})
		backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
		for backend.Flush() == nil {
			message, err := backend.Receive()
			if err != nil {
				return
			}
			query, ok := message.(*pgproto3.Query)
			switch {
			case ok && strings.HasPrefix(query.String, "begin"):
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("BEGIN")})
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'T'})
			case ok && key != nil:
				<-stop
				backend.Send(&pgproto3.ErrorResponse{Severity: "ERROR", Code: "57014",
					Message: "canceling statement due to user request"})
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'E'})
			}
		}
	}
	cfg.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		ours, theirs := net.Pipe()
		go func() {
			defer func() { _ = theirs.Close() }()
			backend := pgproto3.NewBackend(theirs, theirs)
			switch message, err := backend.ReceiveStartupMessage(); message.(type) {
			case *pgproto3.CancelRequest:
				asked.Add(1)
				stop <- struct{}{}
			case *pgproto3.StartupMessage:
				session(backend)
			default:
				t.Errorf("the server was sent %T: %v", message, err)
			}
		}()
		return ours, nil
	}
	if conn, err = open(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	return conn, asked
}

// Once a statement has ended the connection has nothing more to stop, and closing it with the
// context of the call asked the server again. By chance, so it is done more than once here.
func TestAStoppedCallAsksTheServerOnce(t *testing.T) {
	const driver = 100 * time.Millisecond // what pgx gives a request to have its effect
	synctest.Test(t, func(t *testing.T) {
		for range 30 {
			call, stop := context.WithCancel(t.Context())
			conn, asked := piped(call, t, []byte{1, 2, 3, 4})
			var stopped time.Time
			time.AfterFunc(time.Minute, func() { stopped = time.Now(); stop() })
			err := readOnly(call, conn, func(tx pgx.Tx) error {
				_, err := tx.Exec(call, "select pg_sleep(3600)")
				return err
			})
			hangUp(call, conn)
			if err == nil {
				t.Fatal("the statement was answered")
			}
			if took := time.Since(stopped); took > driver || asked.Load() != 1 {
				t.Fatalf("the call was held for %v, and the server asked %d times", took, asked.Load())
			}
		}
	})
}

// What a stopped call waits for is bounded, and what a call gives up by itself is not waited for.
func TestHowLongAServerThatSaysNothingIsWaitedFor(t *testing.T) {
	for name, c := range map[string]struct {
		stopped bool
		want    time.Duration
	}{
		"by a call that was stopped":              {true, connectTimeout},
		"by one whose read reached its own limit": {false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				call, stop := context.WithCancel(t.Context())
				defer stop()
				conn, _ := piped(call, t, nil)
				read, giveUp := context.WithCancel(call)
				defer giveUp()
				end := giveUp
				if c.stopped {
					end = stop
				}
				var ended time.Time
				time.AfterFunc(time.Minute, func() { ended = time.Now(); end() })
				if _, err := conn.Exec(read, "select pg_sleep(3600)"); err == nil {
					t.Fatal("the statement was answered")
				}
				hangUp(call, conn)
				if took := time.Since(ended); took != c.want {
					t.Errorf("the call was held for %v, want %v", took, c.want)
				}
				<-conn.PgConn().CleanupDone()
			})
		})
	}
}

// A result over its bound was refused once all of it had been received.
func TestAResultOverItsBoundIsNotReadToItsEnd(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				backend := pgproto3.NewBackend(conn, conn)
				if asked, err := backend.ReceiveStartupMessage(); err != nil || asked == nil {
					return
				}
				backend.Send(&pgproto3.AuthenticationOk{})
				backend.Send(&pgproto3.BackendKeyData{ProcessID: 4242, SecretKey: []byte{1, 2, 3, 4}})
				// What the driver asks for before it sends a statement as it is.
				backend.Send(&pgproto3.ParameterStatus{Name: "standard_conforming_strings", Value: "on"})
				backend.Send(&pgproto3.ParameterStatus{Name: "client_encoding", Value: "UTF8"})
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
				if backend.Flush() != nil {
					return
				}
				if _, err := backend.Receive(); err != nil {
					return
				}
				backend.Send(&pgproto3.RowDescription{Fields: []pgproto3.FieldDescription{{Name: []byte("n"), DataTypeOID: 25}}})
				for backend.Flush() == nil {
					backend.Send(&pgproto3.DataRow{Values: [][]byte{[]byte("one more")}})
				}
			}()
		}
	}()
	cfg, err := pgx.ParseConfig("host=127.0.0.1 user=u dbname=d sslmode=disable passfile=''")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Port = uint16(l.Addr().(*net.TCPAddr).Port) //nolint:gosec // a port
	conn, err := open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer hangUp(t.Context(), conn)
	refused := make(chan error, 1)
	go func() {
		_, err := resultOf(t.Context(), conn, 10, "select 'one more' from endless", pgx.QueryExecModeSimpleProtocol)
		refused <- err
	}()
	select {
	case err := <-refused:
		if !errors.Is(err, ErrTooManyRows) {
			t.Errorf("err = %v, want ErrTooManyRows", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the rest of the result was read before it was refused")
	}
}

// A client that is killed leaves the server at the statement it had sent.
func TestAStoppedCallInterruptsTheClientItRuns(t *testing.T) {
	dir := t.TempDir()
	client, up, asked := filepath.Join(dir, "client"), filepath.Join(dir, "up"), filepath.Join(dir, "asked")
	script := "#!/bin/sh\ntrap 'echo cancel > \"$2\"; exit 3' INT\necho up > \"$1\"\nwhile :; do sleep 0.02; done\n"
	if err := os.WriteFile(client, []byte(script), 0o700); err != nil { //nolint:gosec // it is run
		t.Fatal(err)
	}
	req := reqFor(t, "pg.restore", map[string]any{"file": "dump"})
	for name, run := range map[string]func(context.Context) bool{
		"a dump": func(ctx context.Context) bool { return runDumpTool(ctx, client, []string{up, asked}, req, nil) != nil },
		"a restore": func(ctx context.Context) bool {
			return runRestoreTool(ctx, client, []string{up, asked}, req, formatPlain, "dump", source{}) != nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, _ = os.Remove(up), os.Remove(asked)
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			failed := make(chan bool, 1)
			go func() { failed <- run(ctx) }()
			for began := time.Now(); ; time.Sleep(10 * time.Millisecond) {
				if _, err := os.Stat(up); err == nil {
					break
				}
				if time.Since(began) > 20*time.Second {
					t.Fatal("the client never started")
				}
			}
			stop()
			if !<-failed {
				t.Error("a call that was stopped came back with an answer")
			}
			if _, err := os.Stat(asked); err != nil {
				t.Error("the client had no time to ask the server to cancel")
			}
		})
	}
	if cmd := asAtCtrlC(exec.Command(client)); cmd.WaitDelay != connectTimeout {
		t.Errorf("a client that takes no notice is waited for for %v, want %v", cmd.WaitDelay, connectTimeout)
	}
}

// The driver asks for a cancel there too, and what the call has to say is not held back for it.
func TestAConnectionThatBrokeIsAnsweredAtOnce(t *testing.T) {
	server := serveEndless(t, broken)
	run, asked := findCapability(t, "pg.query").Run, reqFor(t, "pg.query", map[string]any{
		"host": "127.0.0.1", "port": server.port, "tls": "disable", "sql": "select 1"})
	back := make(chan error, 1)
	go func() { _, err := run(t.Context(), asked); back <- err }()
	select {
	case err := <-back:
		if err == nil {
			t.Error("a query whose connection broke came back with an answer")
		}
	case <-time.After(5 * time.Second):
		t.Error("the error waited for the request to cancel")
	}
}
