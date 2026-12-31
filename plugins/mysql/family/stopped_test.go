package family

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	stdnet "net"
	"regexp"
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

// stubborn is a server whose statement runs until it is told to stop, whatever becomes of the
// client. It numbers its connections from 11.
type stubborn struct {
	// proxied has it give a connection another number than it was greeted with, as the server
	// behind a proxy does.
	proxied bool
	// lists is what the process list has as the statement of the session, "" for what it was sent.
	lists string
	// refuses has it answer the statement with an error of its own.
	refuses bool
	// pours has it answer the statement with rows, for as long as there is somebody to take them.
	pours bool

	began chan struct{}
	over  chan struct{}

	mu        sync.Mutex
	greeted   int
	statement string
	asked     []string
	killed    []string
}

func (s *stubborn) serve(t *testing.T) (port int) {
	t.Helper()
	s.began, s.over = make(chan struct{}, 1), make(chan struct{})
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close(); close(s.over) })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				s.session(c)
			}()
		}
	}()
	return ln.Addr().(*stdnet.TCPAddr).Port
}

func (s *stubborn) session(c io.ReadWriter) {
	s.mu.Lock()
	id := 11 + s.greeted
	s.greeted++
	s.mu.Unlock()
	hello := greeting("mysql_native_password", false)
	binary.LittleEndian.PutUint32(hello[strings.IndexByte(string(hello), 0)+1:], uint32(id)) //nolint:gosec // a test's own number
	if writePacket(c, 0, hello) != nil {
		return
	}
	_, seq, err := readPacket(c)
	if err != nil {
		return
	}
	ok, eof := []byte{0, 0, 0, 2, 0, 0, 0}, []byte{0xfe, 0, 0, 2, 0}
	send := func(payload []byte) {
		seq++
		_ = writePacket(c, seq, payload)
	}
	send(ok)
	for {
		var payload []byte
		if payload, seq, err = readPacket(c); err != nil {
			return
		}
		switch text := string(payload[1:]); {
		case strings.Contains(text, "PROCESSLIST"):
			own := id
			if s.proxied {
				own += 1000
			}
			send([]byte{2})
			send(stringColumn)
			send(stringColumn)
			send(eof)
			row := []byte{}
			for _, cell := range []string{strconv.Itoa(own), s.answers(text)} {
				row = append(append(row, byte(len(cell))), cell...)
			}
			send(row)
			send(eof)
		case strings.Contains(text, "SLEEP"):
			if s.refuses {
				send(refusedOverTheWire(&mysql.MySQLError{Number: 1064, Message: "You have an error in your SQL syntax"}))
				continue
			}
			if s.pours {
				send([]byte{1})
				send(stringColumn)
				send(eof)
				for err == nil {
					seq++
					err = writePacket(c, seq, []byte("\x08one more"))
				}
				return
			}
			s.mu.Lock()
			s.statement = text
			s.mu.Unlock()
			s.began <- struct{}{}
			<-s.over
			return
		case strings.HasPrefix(text, "KILL"):
			// As a server a network away is: one that has it at once says nothing about whether
			// the call waited for it.
			time.Sleep(50 * time.Millisecond)
			s.mu.Lock()
			s.killed = append(s.killed, text)
			s.mu.Unlock()
			send(ok)
		default:
			send(ok)
		}
	}
}

var asksForASession = regexp.MustCompile(` WHERE ID = (\d+) AND INFO LIKE '([^'%_\\]+)%'$`)

// answers is whether the session asked about is the one at the statement.
func (s *stubborn) answers(question string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, question)
	listed := s.lists
	if listed == "" {
		listed = s.statement
	}
	if about := asksForASession.FindStringSubmatch(question); about != nil && about[1] == "11" && strings.HasPrefix(listed, about[2]) {
		return "1"
	}
	return "0"
}

// endless is the statement of the calls below.
const endless = "\n SELECT SLEEP(3600), 'it''s' ;\n"

// stoppedQuery runs endless on s, reached by way of through, stops the call once the server has
// it, and returns what the server had been asked and sent by the time the call was back.
func stoppedQuery(t *testing.T, s *stubborn, through plugin.Tunnel) (asked, killed []string) {
	t.Helper()
	run, query := capabilityByID(t, engine.NS+".query").Run, req(t, engine.NS+".query", map[string]any{
		"host": "127.0.0.1", "port": s.serve(t), "tls": "disable", "sql": endless}).WithProfile("prod", through)
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	back := make(chan error, 1)
	go func() { _, err := run(ctx, query); back <- err }()
	select {
	case <-s.began:
	case err := <-back:
		t.Fatalf("the call came back before its statement was sent: %v", err)
	}
	stop()
	if err := <-back; err == nil {
		t.Error("a call that was stopped came back with an answer")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked), slices.Clone(s.killed)
}

// A query somebody gave up on went on in the server for as long as it took.
func TestAStoppedQueryIsStoppedOnTheServer(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		asked, killed := stoppedQuery(t, &stubborn{}, plugin.TunnelNone)
		if want := []string{"KILL QUERY 11"}; !slices.Equal(killed, want) {
			t.Errorf("the server was sent %q, want %q; it was asked %q", killed, want, asked)
		}
	})
}

// The number is somebody else's on another server, and a proxy takes it for one of its own.
func TestAStoppedQueryStopsNoOtherSession(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for name, s := range map[string]*stubborn{
			"the session is at another call of the statement": {lists: callMark() + endless},
			"the server is behind a proxy":                    {proxied: true},
		} {
			if asked, killed := stoppedQuery(t, s, plugin.TunnelNone); len(killed) > 0 || len(asked) != 1 {
				t.Errorf("%s: the server was sent %q and asked %q", name, killed, asked)
			}
		}
	})
}

// The connection that asks is in no READ ONLY transaction, and a caller's text that is quoted in
// what it sends ends the quotes itself where the server reads another character set.
func TestAStoppedQueryIsNotSentAgain(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		s := &stubborn{}
		asked, killed := stoppedQuery(t, s, plugin.TunnelNone)
		mark, found := strings.CutSuffix(s.statement, endless)
		if !found || !regexp.MustCompile(`^/\* rta [A-Z2-7]{26} \*/ $`).MatchString(mark) {
			t.Fatalf("the statement was sent as %q, want it as it came behind a comment", s.statement)
		}
		for _, sent := range append(asked, killed...) {
			if strings.Contains(sent, "SLEEP") || strings.Contains(sent, "it's") {
				t.Errorf("the text of the call was sent once more, in %q", sent)
			}
		}
		if len(asked) != 1 || !strings.Contains(asked[0], "'"+mark+"%'") {
			t.Errorf("the server was asked %q, want one question about %q", asked, mark)
		}
		if next := callMark(); next == mark {
			t.Errorf("another call has the same mark %q", next)
		}
	})
}

// A forward ends with the call, and its port is anybody's: what listens there next would be
// sent the password.
func TestAStoppedQueryIsLeftAloneBehindAForward(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for _, through := range []plugin.Tunnel{plugin.TunnelKube, plugin.TunnelSSH} {
			s := &stubborn{}
			stoppedQuery(t, s, through)
			s.mu.Lock()
			if s.greeted != 1 {
				t.Errorf("%s: the port was dialed %d times, want once", through, s.greeted)
			}
			s.mu.Unlock()
		}
	})
}

// A name can lead to another server the next time.
func TestASecondConnectionGoesWhereTheFirstOneEnded(t *testing.T) {
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	first := &serverHello{}
	for _, dial := range []func(address string) (stdnet.Conn, error){
		func(string) (stdnet.Conn, error) { return first.dial(t.Context(), "tcp", ln.Addr().String()) },
		func(address string) (stdnet.Conn, error) { return first.again().dial(t.Context(), "tcp", address) },
	} {
		conn, err := dial("db.invalid:3306")
		if err != nil {
			t.Fatal(err)
		}
		if got := conn.RemoteAddr().String(); got != ln.Addr().String() {
			t.Errorf("connected to %s, want %s", got, ln.Addr())
		}
		_ = conn.Close()
	}
}

// A result over its bound was refused once all of it had arrived, which this one never has.
func TestAResultOverItsBoundIsNotReadToItsEnd(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		run, query := capabilityByID(t, engine.NS+".query").Run, req(t, engine.NS+".query", map[string]any{
			"host": "127.0.0.1", "port": (&stubborn{pours: true}).serve(t), "tls": "disable", "sql": endless, "limit": 10})
		back := make(chan error, 1)
		go func() { _, err := run(t.Context(), query); back <- err }()
		select {
		case err := <-back:
			var verr *view.Error
			if !errors.As(err, &verr) || verr.Code != engine.NS+".query.toomany" {
				t.Errorf("err = %v, want the refusal of its rows", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the rest of the result was read before it was refused")
		}
	})
}

// Nothing is left running behind an error of the server's own, and nobody is asked about it.
func TestAQueryThatFailedHasNothingToStop(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		s := &stubborn{refuses: true}
		_, err := capabilityByID(t, engine.NS+".query").Run(t.Context(), req(t, engine.NS+".query", map[string]any{
			"host": "127.0.0.1", "port": s.serve(t), "tls": "disable", "sql": "SELECT SLEEP(1) FORM t"}))
		s.mu.Lock()
		defer s.mu.Unlock()
		if err == nil || s.greeted != 1 {
			t.Errorf("%v, over %d connections; want the server's no, over one", err, s.greeted)
		}
	})
}
