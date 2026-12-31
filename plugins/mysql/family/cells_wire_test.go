package family

import (
	"io"
	stdnet "net"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The two charsets a column of text and a column of bytes come with. Sorting by
// its bytes makes a text column binary by collation and leaves it text.
const (
	utf8mb4Bin = 46
	binary63   = 63
)

// wireCell is one column of the row a server answers with, as the protocol
// describes it, and its value as the server writes it.
type wireCell struct {
	kind    byte
	charset byte
	value   string
}

// serveCells answers every SELECT with two rows of the one column given, its
// value and then a NULL, and is reached at the port. Which type a column has is
// the driver's to read off its definition, and no fake driver does.
func serveCells(t *testing.T, cell wireCell) int {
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
				cell.serve(c)
			}()
		}
	}()
	return ln.Addr().(*stdnet.TCPAddr).Port
}

func (cell wireCell) serve(c io.ReadWriter) {
	if writePacket(c, 0, greeting("mysql_native_password", false)) != nil {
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
		if !strings.HasSuffix(string(payload[1:]), "SELECT c FROM t") {
			send(ok)
			continue
		}
		send([]byte{1})
		send(append([]byte{3, 'd', 'e', 'f', 0, 0, 0, 1, 'c', 0},
			0x0c, cell.charset, 0, 0xff, 0, 0, 0, cell.kind, 0, 0, 0, 0, 0))
		send(eof)
		send(append([]byte{byte(len(cell.value))}, cell.value...))
		send([]byte{0xfb})
		send(eof)
	}
}

// A time is written as the server holds it. Read into a Go time, a zero date came
// out as the first day of year 1, one whose month is zero as a day of the year
// before, and a DATE as midnight of its day. None of them carries a zone, and each
// is valued with none; a date no calendar has is no moment, and has no value.
func TestATimeIsWrittenAsTheServerHoldsIt(t *testing.T) {
	const date, datetime, timestamp = 0x0a, 0x0c, 0x07
	forEachEngine(t, func(t *testing.T) {
		for _, tc := range []struct {
			kind        byte
			text, value string
		}{
			{date, "2026-10-31", "2026-10-31"},
			{datetime, "2026-10-31 14:02:05", "2026-10-31T14:02:05"},
			{timestamp, "2026-10-31 14:02:05", "2026-10-31T14:02:05"},
			{datetime, "2026-10-31 14:02:05.250000", "2026-10-31T14:02:05.25"},
			{date, "0000-00-00", ""},
			{datetime, "0000-00-00 00:00:00", ""},
			{timestamp, "0000-00-00 00:00:00.000000", ""},
			{date, "2026-00-15", ""},
			{datetime, "2026-00-00 00:00:00", ""},
		} {
			tbl := cellsOnTheWire(t, wireCell{tc.kind, binary63, tc.text})
			if got := tbl.Rows[0][0]; got != tc.text || tbl.Value(0, 0) != tc.value || tbl.Columns[0].Kind != view.KindTimestamp {
				t.Errorf("%s is written %q and valued %q as a %q, want it as it is, valued %q", tc.text, got, tbl.Value(0, 0),
					tbl.Columns[0].Kind, tc.value)
			}
			if tbl.Rows[1][0] != "" {
				t.Errorf("a NULL beside %s is %q", tc.text, tbl.Rows[1][0])
			}
		}
	})
}

// cellsOnTheWire is what the query capability makes of the column.
func cellsOnTheWire(t *testing.T, cell wireCell) view.Table {
	t.Helper()
	v, err := capabilityByID(t, engine.NS+".query").Run(t.Context(), req(t, engine.NS+".query", map[string]any{
		"host": "127.0.0.1", "port": serveCells(t, cell), "tls": "disable", "sql": "SELECT c FROM t"}))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Table)
}

// A column of bytes reads as the mysql client writes one, and a column of text as
// itself, one whose collation compares bytes among them. Shown as they are, the
// bytes of a BLOB were no text: a terminal acts on them, and an answer in JSON
// replaced the ones it cannot hold.
func TestAColumnOfBytesIsWrittenInHexadecimal(t *testing.T) {
	const (
		varString, blob, char, bit, jsonDoc, geometry, decimal, datetime = 0xfd, 0xfc, 0xfe, 0x10, 0xf5, 0xff, 0xf6, 0x0c
	)
	raw := "\xde\xad\x00\xbe\xef"
	digest := strings.Repeat("\xab", 64)
	forEachEngine(t, func(t *testing.T) {
		for _, tc := range []struct {
			name string
			cell wireCell
			want string
		}{
			{"BLOB", wireCell{blob, binary63, raw}, "0xDEAD00BEEF"},
			{"an empty BLOB", wireCell{blob, binary63, ""}, "0x"},
			{"VARBINARY", wireCell{varString, binary63, raw}, "0xDEAD00BEEF"},
			{"BINARY", wireCell{char, binary63, raw}, "0xDEAD00BEEF"},
			{"BIT", wireCell{bit, binary63, "\x05"}, "0x05"},
			{"GEOMETRY", wireCell{geometry, binary63, raw}, "0xDEAD00BEEF"},
			{"a digest", wireCell{blob, binary63, digest}, "0x" + strings.Repeat("AB", 64)},
			{"a long BLOB", wireCell{blob, binary63, digest + "\xcd"}, "0x" + strings.Repeat("AB", 64) + "… (65 bytes)"},
			{"TEXT that sorts by its bytes", wireCell{blob, utf8mb4Bin, "café"}, "café"},
			{"VARCHAR that sorts by its bytes", wireCell{varString, utf8mb4Bin, "café"}, "café"},
			{"CHAR that sorts by its bytes", wireCell{char, utf8mb4Bin, "café"}, "café"},
			{"JSON", wireCell{jsonDoc, binary63, `{"id": 12345678901234567890}`}, `{"id": 12345678901234567890}`},
			{"DECIMAL", wireCell{decimal, binary63, "1.10"}, "1.10"},
			{"DATETIME", wireCell{datetime, binary63, "2026-10-31 14:02:05"}, "2026-10-31 14:02:05"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rows := cellsOnTheWire(t, tc.cell).Rows
				if rows[0][0] != tc.want || rows[1][0] != "" {
					t.Errorf("the value and the NULL are %q, want %q and an empty cell", rows, tc.want)
				}
			})
		}
	})
}
