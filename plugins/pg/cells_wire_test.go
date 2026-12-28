package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/this-is-tobi/rta/pkg/view"
)

// wireColumn is one column of the row a server answers with: its type, and its
// value as PostgreSQL writes it, nil for NULL.
type wireColumn struct {
	oid  uint32
	text *string
	// sent is what goes out in place of the value, whatever was asked for.
	sent []byte
}

// rowOnTheWire is a server a connection can be made to, which answers a read of
// anything but the catalogue with one row of the columns given, each in the
// format it was asked for in: which that is, and what a value then looks like,
// are the driver's, and no script has either. The table it holds has one column
// and no primary key.
func rowOnTheWire(t *testing.T, columns []wireColumn) (port int) {
	t.Helper()
	name := "c"
	port, _ = fakePGServing(t, nil, func(backend *pgproto3.Backend) {
		types := pgtype.NewMap()
		var answer []wireColumn
		var parameters []uint32
		var formats []int16
		status := byte('I')
		for backend.Flush() == nil {
			message, err := backend.Receive()
			if err != nil {
				return
			}
			switch m := message.(type) {
			case *pgproto3.Query:
				status = 'T'
				if m.String == "rollback" {
					status = 'I'
				}
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("OK")})
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: status})
			case *pgproto3.Parse:
				answer, parameters = columns, nil
				if strings.Contains(m.Query, "pg_index") {
					answer = nil
				} else if strings.Contains(m.Query, "pg_attribute") {
					answer = []wireColumn{{oid: pgtype.TextOID, text: &name}}
				}
				if strings.Contains(m.Query, "$1") {
					parameters = []uint32{pgtype.Int8OID}
				}
				backend.Send(&pgproto3.ParseComplete{})
			case *pgproto3.Describe:
				if m.ObjectType == 'S' {
					backend.Send(&pgproto3.ParameterDescription{ParameterOIDs: parameters})
				}
				fields := make([]pgproto3.FieldDescription, len(answer))
				for i, c := range answer {
					fields[i] = pgproto3.FieldDescription{Name: []byte("c"), DataTypeOID: c.oid}
				}
				backend.Send(&pgproto3.RowDescription{Fields: fields})
			case *pgproto3.Bind:
				formats = m.ResultFormatCodes
				backend.Send(&pgproto3.BindComplete{})
			case *pgproto3.Execute:
				if answer != nil {
					values := make([][]byte, len(answer))
					for i, c := range answer {
						values[i] = sentAs(t, types, c, formats[i])
					}
					backend.Send(&pgproto3.DataRow{Values: values})
				}
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte("SELECT 1")})
			case *pgproto3.Close:
				backend.Send(&pgproto3.CloseComplete{})
			case *pgproto3.Sync:
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: status})
			case *pgproto3.Terminate:
				return
			}
		}
	})
	return port
}

// sentAs is a column's value in the format asked for, by the driver's own codecs.
func sentAs(t *testing.T, types *pgtype.Map, c wireColumn, format int16) []byte {
	if c.sent != nil {
		return c.sent
	}
	if c.text == nil {
		return nil
	}
	if format == pgtype.TextFormatCode {
		return []byte(*c.text)
	}
	var held any
	switch c.oid {
	case pgtype.TimestamptzOID:
		held = &pgtype.Timestamptz{}
	case pgtype.TimestampOID:
		held = &pgtype.Timestamp{}
	case pgtype.DateOID:
		held = &pgtype.Date{}
	case pgtype.ByteaOID:
		held = &[]byte{}
	default:
		held = new(any)
	}
	if err := types.Scan(c.oid, pgtype.TextFormatCode, []byte(*c.text), held); err != nil {
		t.Errorf("type %d, %s: %v", c.oid, *c.text, err)
		return nil
	}
	if decoded, ok := held.(*any); ok {
		held = *decoded
	}
	sent, err := types.Encode(c.oid, format, held, []byte{})
	if err != nil {
		t.Errorf("type %d, %s: %v", c.oid, *c.text, err)
	}
	return sent
}

// A row somebody asked for reads as psql writes it. The driver decoded each
// value into a Go one, and that was printed: a uuid came out as sixteen numbers,
// a jsonb document as a Go map whose long number had lost its digits, a range
// and an array of numerics as the fields of structs, and a bytea as its bytes.
func TestARowReadsAsPsqlWritesIt(t *testing.T) {
	const mood, order = 90001, 90002 // an enum and a composite type of the database's own
	inUTC := time.Date(2026, 10, 31, 14, 2, 5, 25e7, time.UTC)
	long := strings.Repeat("ab", 64)
	for _, tc := range []struct {
		name string
		oid  uint32
		text string
		want string // text, where it is empty
		kind view.ColumnKind
	}{
		{name: "uuid", oid: pgtype.UUIDOID, text: "550e8400-e29b-41d4-a716-446655440000"},
		{name: "uuids", oid: pgtype.UUIDArrayOID, text: "{550e8400-e29b-41d4-a716-446655440000,NULL}"},
		{name: "json", oid: pgtype.JSONOID, text: `{"b":1,  "a":2, "b":3}`},
		{name: "json null", oid: pgtype.JSONOID, text: `null`},
		{name: "jsonb", oid: pgtype.JSONBOID, text: `{"id": 12345678901234567890, "tags": ["a b", 1.10], "x": null}`},
		{name: "a jsonb number no float holds", oid: pgtype.JSONBOID, text: `1` + strings.Repeat("0", 400)},
		{name: "numeric", oid: pgtype.NumericOID, text: "12345678901234567.890", kind: view.KindNumber},
		{name: "numeric NaN", oid: pgtype.NumericOID, text: "NaN", kind: view.KindNumber},
		{name: "numerics", oid: pgtype.NumericArrayOID, text: "{1.50,NULL,2.25}"},
		{name: "float8", oid: pgtype.Float8OID, text: "123456789", kind: view.KindNumber},
		{name: "int8", oid: pgtype.Int8OID, text: "-42", kind: view.KindNumber},
		{name: "texts", oid: pgtype.TextArrayOID, text: `{"a b",c,NULL,""}`},
		{name: "int4range", oid: pgtype.Int4rangeOID, text: "[1,10)"},
		{name: "int4multirange", oid: pgtype.Int4multirangeOID, text: "{[1,3),[5,)}"},
		{name: "tstzrange", oid: pgtype.TstzrangeOID, text: `["2026-10-31 14:02:05+00",)`},
		{name: "interval", oid: pgtype.IntervalOID, text: "1 mon 2 days 03:04:05"},
		{name: "interval in another style", oid: pgtype.IntervalOID, text: "P1M2DT3H4M5S"},
		{name: "inet", oid: pgtype.InetOID, text: "10.0.0.1"},
		{name: "cidr", oid: pgtype.CIDROID, text: "10.0.0.0/8"},
		{name: "bool", oid: pgtype.BoolOID, text: "t"},
		{name: "point", oid: pgtype.PointOID, text: "(1,2)"},
		{name: "enum", oid: mood, text: "happy"},
		{name: "composite", oid: order, text: `(1,"a b",)`},
		{name: "timestamptz", oid: pgtype.TimestamptzOID, text: "2026-10-31 14:02:05.25+00",
			want: inUTC.Local().Format(time.RFC3339Nano), kind: view.KindTimestamp},
		{name: "timestamptz infinity", oid: pgtype.TimestamptzOID, text: "infinity", kind: view.KindTimestamp},
		{name: "timestamp", oid: pgtype.TimestampOID, text: "2026-10-31 14:02:05.25", kind: view.KindTimestamp},
		{name: "date", oid: pgtype.DateOID, text: "2026-10-31", kind: view.KindTimestamp},
		{name: "bytea", oid: pgtype.ByteaOID, text: `\xff00fe`},
		{name: "empty bytea", oid: pgtype.ByteaOID, text: `\x`},
		{name: "a digest", oid: pgtype.ByteaOID, text: `\x` + long},
		{name: "a long bytea", oid: pgtype.ByteaOID, text: `\x` + long + "cd", want: `\x` + long + "… (65 bytes)"},
	} {
		if tc.want == "" {
			tc.want = tc.text
		}
		t.Run(tc.name, func(t *testing.T) {
			port := rowOnTheWire(t, []wireColumn{{oid: tc.oid, text: &tc.text}, {oid: tc.oid}})
			for source, tbl := range readsOnTheWire(t, port) {
				if tbl.Rows[0][0] != tc.want {
					t.Errorf("%s shows %q, want %q", source, tbl.Rows[0][0], tc.want)
				}
				if tbl.Rows[0][1] != "" {
					t.Errorf("%s shows a NULL as %q", source, tbl.Rows[0][1])
				}
				if tbl.Columns[0].Kind != tc.kind {
					t.Errorf("%s has a column of kind %q, want %q", source, tbl.Columns[0].Kind, tc.kind)
				}
			}
		})
	}
}

// A value the driver cannot read came over a connection that works: said to be one
// that could not be made, it sent its reader to the settings of the server that had
// just answered.
func TestAValueThatCannotBeReadIsNoFailedConnection(t *testing.T) {
	port := rowOnTheWire(t, []wireColumn{{oid: pgtype.TimestamptzOID, sent: []byte("2026-10-31")}})
	at := map[string]any{"host": "127.0.0.1", "port": port, "tls": "disable"}
	table := reqFor(t, "pg.table.rows", map[string]any{"host": "127.0.0.1", "port": port, "tls": "disable", "table": "t"})
	conn, verr := connect(t.Context(), table)
	if verr != nil {
		t.Fatal(verr)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	_, ofTable := readRows(t.Context(), conn, table, relation{schema: "public", name: "t", oid: 1})
	at["sql"] = "select c from t"
	_, ofQuery := findCapability(t, "pg.query").Run(t.Context(), reqFor(t, "pg.query", at))
	for source, err := range map[string]error{"pg.table.rows": ofTable, "pg.query": ofQuery} {
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "pg.value.unreadable" || !strings.Contains(verr.Message, "column c ") ||
			!strings.Contains(verr.Hint, "::text") {
			t.Errorf("%s: %+v, want pg.value.unreadable naming the column c", source, err)
		}
	}
}

// readsOnTheWire is what each of the two capabilities that return rows makes of
// the server's, by the capability's name.
func readsOnTheWire(t *testing.T, port int) map[string]view.Table {
	t.Helper()
	ctx := context.Background()
	at := map[string]any{"host": "127.0.0.1", "port": port, "tls": "disable", "sql": "select c from t"}
	queried, err := findCapability(t, "pg.query").Run(ctx, reqFor(t, "pg.query", at))
	if err != nil {
		t.Fatal(err)
	}
	at["table"] = "t"
	delete(at, "sql")
	req := reqFor(t, "pg.table.rows", at)
	conn, verr := connect(ctx, req)
	if verr != nil {
		t.Fatal(verr)
	}
	defer func() { _ = conn.Close(ctx) }()
	read, verr := readRows(ctx, conn, req, relation{schema: "public", name: "t", oid: 1})
	if verr != nil {
		t.Fatal(verr)
	}
	return map[string]view.Table{"pg.query": queried.(view.Table), "pg.table.rows": read.(view.Table)}
}
