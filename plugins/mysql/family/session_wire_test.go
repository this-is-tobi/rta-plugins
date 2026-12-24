package family

import (
	"context"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"io"
	stdnet "net"
	"slices"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The number a connection is greeted with is read on the driver's own connection, which no
// fake driver has: these run the capabilities over a socket, against a server that greets
// every client as the first one.

// serveThreads answers the statements of this plugin's from s, and is reached at the port.
func serveThreads(t *testing.T, s *threadServer) int {
	t.Helper()
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				s.serve(c)
			}()
		}
	}()
	return ln.Addr().(*stdnet.TCPAddr).Port
}

func (s *threadServer) serve(c io.ReadWriter) {
	const auth = "mysql_native_password"
	if writePacket(c, 0, greeting(auth, false)) != nil {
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
	const query, ping, prepare, execute, closed = 0x03, 0x0e, 0x16, 0x17, 0x19
	prepared := ""
	for {
		var payload []byte
		if payload, seq, err = readPacket(c); err != nil {
			return
		}
		switch payload[0] {
		case ping:
			send(ok)
		case closed:
		case query:
			if _, err := (threadStmt{s, string(payload[1:])}).Exec(nil); err != nil {
				send(refusedOverTheWire(err))
				continue
			}
			send(ok)
		case prepare:
			prepared = string(payload[1:])
			send([]byte{0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0}) // statement 1, no column yet, one parameter
			send(stringColumn)
			send(eof)
		case execute:
			id := int64(binary.LittleEndian.Uint64(payload[len(payload)-8:])) //nolint:gosec // a test's own id
			rows, err := threadStmt{s, prepared}.Query([]driver.Value{id})
			if err != nil {
				send(refusedOverTheWire(err))
				continue
			}
			columns := len(rows.Columns())
			send([]byte{byte(columns)})
			for range columns {
				send(stringColumn)
			}
			send(eof)
			for row := make([]driver.Value, columns); rows.Next(row) == nil; {
				answer := append([]byte{0}, make([]byte, (columns+7+2)/8)...)
				for _, cell := range row {
					answer = append(append(answer, byte(len(cell.([]byte)))), cell.([]byte)...)
				}
				send(answer)
			}
			send(eof)
		default:
			return
		}
	}
}

// stringColumn is the definition of a column of text, with no name to it.
var stringColumn = append([]byte{3, 'd', 'e', 'f', 0, 0, 0, 0, 0}, 0x0c, 0x21, 0, 0xff, 0, 0, 0, 0xfd, 0, 0, 0, 0, 0)

func refusedOverTheWire(err error) []byte {
	number, message := uint16(1105), err.Error()
	var refused *mysql.MySQLError
	if errors.As(err, &refused) {
		number, message = refused.Number, refused.Message
	}
	return append(append([]byte{0xff, byte(number), byte(number >> 8)}, "#HY000"...), message...)
}

// overTheWire runs the capability itself against s.
func overTheWire(t *testing.T, s *threadServer, verb string, dryRun bool) (view.View, *view.Error) {
	t.Helper()
	port := serveThreads(t, s)
	for _, c := range Plugin(engine, "dev").Capabilities {
		if c.ID != engine.NS+".session."+verb {
			continue
		}
		v, err := c.Run(context.Background(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{
			"id": 4242, "client": "10.42.3.17:51324", "host": "127.0.0.1", "port": port, "tls": "disable",
		}}), dryRun, false))
		var verr *view.Error
		if err != nil && !errors.As(err, &verr) {
			t.Fatalf("%T is no *view.Error: %v", err, err)
		}
		return v, verr
	}
	t.Fatalf("no capability session.%s", verb)
	return nil, nil
}

func TestASessionIsStoppedOverAConnection(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, tc := range map[string]struct{ sent, preview, answer string }{
			"end":    {"KILL CONNECTION 4242", "would end", "ended"},
			"cancel": {"KILL QUERY 4242", "would cancel", "cancelled"},
		} {
			s := threadsOf(bothVerbs[verb]()).obeys()
			s.own = 1
			v, verr := overTheWire(t, s, verb, true)
			if verr != nil {
				t.Fatalf("%s: the preview: %+v", verb, verr)
			}
			if got := v.(view.KeyValue).Pairs[0].Key; got != tc.preview || len(s.killed) > 0 {
				t.Errorf("%s: the preview opens with %q and sent %q", verb, got, s.killed)
			}
			if v, verr = overTheWire(t, s, verb, false); verr != nil {
				t.Fatalf("%s: %+v", verb, verr)
			}
			if got := v.(view.KeyValue).Pairs[0].Key; got != tc.answer || !slices.Equal(s.killed, []string{tc.sent}) {
				t.Errorf("%s: the answer opens with %q and sent %q, want %q", verb, got, s.killed, tc.sent)
			}
		}
	})
}

// The same socket, answered for by a server that has another number for the connection.
func TestAProxyIsToldApartOverAConnection(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			for _, dryRun := range []bool{true, false} {
				s := threadsOf(session()).obeys()
				s.own = 88
				if _, verr := overTheWire(t, s, verb, dryRun); verr == nil || verr.Code != engine.NS+".session.proxied" || len(s.killed) > 0 {
					t.Errorf("%s, dry run %v: %+v, sent %q; want session.proxied", verb, dryRun, verr, s.killed)
				}
			}
		}
	})
}
