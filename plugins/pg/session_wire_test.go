package main

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/this-is-tobi/rta/pkg/view"
)

// sessionsOnTheWire is a server a connection can be made to, which holds s and answers the
// statements about sessions in the protocol: what a parameter is sent as, and what a column
// is read into, are the driver's to refuse and no script's.
func sessionsOnTheWire(t *testing.T, s *activityServer) (port int) {
	t.Helper()
	var mu sync.Mutex
	port, _ = fakePGServing(t, nil, func(backend *pgproto3.Backend) {
		types := pgtype.NewMap()
		var statement string
		var row []any
		var formats []int16
		for backend.Flush() == nil {
			message, err := backend.Receive()
			if err != nil {
				return
			}
			switch m := message.(type) {
			case *pgproto3.Parse:
				statement = m.Query
				backend.Send(&pgproto3.ParseComplete{})
			case *pgproto3.Describe:
				if m.ObjectType == 'S' {
					backend.Send(&pgproto3.ParameterDescription{ParameterOIDs: parameterTypes(statement)})
				}
				fields := make([]pgproto3.FieldDescription, 0, len(columnTypes(statement)))
				for _, oid := range columnTypes(statement) {
					fields = append(fields, pgproto3.FieldDescription{Name: []byte("c"), DataTypeOID: oid})
				}
				backend.Send(&pgproto3.RowDescription{Fields: fields})
			case *pgproto3.Bind:
				given := make([]any, len(m.Parameters))
				for i, oid := range parameterTypes(statement) {
					if err := types.Scan(oid, m.ParameterFormatCodes[i], m.Parameters[i], &given[i]); err != nil {
						t.Errorf("parameter %d of %s: %v", i+1, statement, err)
					}
				}
				args := slices.Clone(given)
				if pid, ok := args[0].(int32); ok {
					args[0] = int(pid)
				}
				if len(args) == 3 {
					args[2] = nil
					if began, ok := given[2].(time.Time); ok {
						args[2] = &began
					}
				}
				mu.Lock()
				answered := s.QueryRow(context.Background(), statement, args...).(valueRow)
				mu.Unlock()
				row, formats = answered.vals, m.ResultFormatCodes
				if answered.err != nil && !errors.Is(answered.err, pgx.ErrNoRows) {
					t.Errorf("%s: %v", statement, answered.err)
				}
				backend.Send(&pgproto3.BindComplete{})
			case *pgproto3.Execute:
				if row != nil {
					values := make([][]byte, len(row))
					for i, oid := range columnTypes(statement) {
						if row[i] == nil {
							continue
						}
						if values[i], err = types.Encode(oid, formats[i], row[i], nil); err != nil {
							t.Errorf("column %d of %s: %v", i+1, statement, err)
						}
					}
					backend.Send(&pgproto3.DataRow{Values: values})
				}
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
			case *pgproto3.Close:
				backend.Send(&pgproto3.CloseComplete{})
			case *pgproto3.Sync:
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
			case *pgproto3.Terminate:
				return
			}
		}
	})
	return port
}

func parameterTypes(statement string) []uint32 {
	switch {
	case strings.Contains(statement, "pg_blocking_pids"):
		return []uint32{pgtype.Int4OID, pgtype.Int8OID}
	case strings.Contains(statement, "$3"):
		return []uint32{pgtype.Int4OID, pgtype.TimestamptzOID, pgtype.TimestamptzOID}
	case strings.Contains(statement, "$2"):
		return []uint32{pgtype.Int4OID, pgtype.TimestamptzOID}
	}
	return []uint32{pgtype.Int4OID}
}

func columnTypes(statement string) []uint32 {
	const text, name, number, big, moment, yes = pgtype.TextOID, pgtype.NameOID, pgtype.Int4OID, pgtype.Int8OID,
		pgtype.TimestamptzOID, pgtype.BoolOID
	switch {
	case strings.Contains(statement, "pg_blocking_pids"):
		return []uint32{big, yes}
	case strings.Contains(statement, "_backend(pid)"):
		return []uint32{yes}
	case strings.Contains(statement, "rolsuper"):
		return []uint32{name, name, text, text, number, text, text, text, text, moment, moment, big, big, yes, yes}
	}
	return []uint32{text, moment}
}

// The whole of a call, from its inputs to the signal, through the driver and a connection.
func TestASessionIsEndedOverAConnection(t *testing.T) {
	s := server(stuck()).obeys()
	port := sessionsOnTheWire(t, s)
	at := map[string]any{"host": "127.0.0.1", "port": port, "tls": "disable", "pid": 4242, "connected": sessionSinceText}
	run := findCapability(t, "pg.session.end").Run

	preview, err := run(context.Background(), dryRunReqFor(t, "pg.session.end", at))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.signalled) > 0 {
		t.Fatalf("a dry run signalled %q", s.signalled)
	}
	done, err := run(context.Background(), reqFor(t, "pg.session.end", at))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.signalled, []string{"end app"}) {
		t.Errorf("signalled %q", s.signalled)
	}
	before, after := preview.(view.KeyValue).Pairs, done.(view.KeyValue).Pairs
	if before[0].Key != "would end" || after[0].Key != "ended" || !reflect.DeepEqual(before[1:], after[1:]) {
		t.Errorf("the preview is\n%+v\nand the answer\n%+v", before, after)
	}
	if _, err = run(context.Background(), reqFor(t, "pg.session.end", at)); err == nil ||
		err.(*view.Error).Code != "pg.session.missing" {
		t.Errorf("ended twice: %v, want pg.session.missing", err)
	}

	// The moment is compared as the server holds it, to the microsecond.
	again := stuck()
	again.connected = new(sessionSince.Add(time.Microsecond))
	s.sessions = []backend{again}
	if _, err = run(context.Background(), reqFor(t, "pg.session.end", at)); err == nil ||
		err.(*view.Error).Code != "pg.session.changed" {
		t.Errorf("the next session of that process id: %v, want pg.session.changed", err)
	}
}

func TestAStatementIsCancelledOverAConnection(t *testing.T) {
	at := map[string]any{"host": "127.0.0.1", "tls": "disable", "pid": 4242, "connected": sessionSinceText}
	run := findCapability(t, "pg.session.cancel").Run

	untracked := running()
	untracked.state, untracked.queryStart = new("disabled"), nil
	for name, session := range map[string]backend{"one with a moment": running(), "one the server does not track": untracked} {
		s := server(session).obeys()
		at["port"] = sessionsOnTheWire(t, s)
		if _, err := run(context.Background(), reqFor(t, "pg.session.cancel", at)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Equal(s.signalled, []string{"cancel app"}) {
			t.Errorf("%s: signalled %q", name, s.signalled)
		}
	}
	s := server(running()).obeys()
	s.before = func(s *activityServer) {
		s.sessions[0].queryStart = new(s.sessions[0].queryStart.Add(time.Microsecond))
	}
	at["port"] = sessionsOnTheWire(t, s)
	if _, err := run(context.Background(), reqFor(t, "pg.session.cancel", at)); err == nil ||
		err.(*view.Error).Code != "pg.session.idle" || len(s.signalled) > 0 {
		t.Errorf("the next statement of the session: %v, signalled %q; want pg.session.idle", err, s.signalled)
	}
}
