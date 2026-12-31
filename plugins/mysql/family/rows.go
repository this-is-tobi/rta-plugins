package family

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ErrTooManyRows and ErrTooLarge are the two ways a result set refuses to
// become a table.
//
// Both are refusals rather than truncations, and that is the decision worth
// stating: a shortened result set is a different answer wearing the right
// shape. Somebody who asked for every row in a table and silently got the
// first fifty has been told something false about their data, and nothing in
// the output says so. Refusing names the bound and names the flag.
var (
	ErrTooManyRows = errors.New("too many rows")
	ErrTooLarge    = errors.New("result too large")
)

// maxBytes bounds a result by size as well as by count, because a row bound
// is not a size bound. One wide TEXT column is what actually exhausts
// memory here — fifty rows of it is not fifty rows of anything else.
//
// **One mebibyte, as plugins/pg's, and well under what the host receives.** Over
// MCP the host refuses an answer of more than 8 MiB while it is still being
// received (core.result.toolarge), under a hint that names no column, and what
// it counts is the answer on the wire: the text of every cell and two bytes more
// for each, a tag and a length. This bound counted the text alone and stood at
// that same 8 MiB, so a result of between about 7.8 MiB of text and the limit
// passed here and was refused there, and the sentence below that says to select
// fewer columns, which is the one that helps, was not the one read. A mebibyte of
// text weighs at most about three on the wire, in cells of one byte, so a result
// this lets through is always one the host receives and the refusal here is
// always the one that is read. The bridge cuts what a model is shown to its
// first rows long before either, so the bytes between are cost, not content.
// The SQL plugins answer to one number because the rows a caller's own
// statement returns are one concept.
const maxBytes = 1 << 20

// resultOf runs query in tx, and has what it returns as a table of at most limit rows.
//
// **A result that is refused is given up, and not read to its end.** Closed as it is, the driver
// receives the rest of it first, so a query of a table of millions of rows was told that it has
// more than ten once all of them had arrived. With its context over the driver closes the
// connection in place of that, and the server finds out with the next rows it sends.
func resultOf(ctx context.Context, tx *sql.Tx, query string, limit int) (view.Table, error) {
	ctx, giveUp := context.WithCancel(ctx)
	defer giveUp()
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return view.Table{}, err
	}
	defer func() { _ = rows.Close() }()
	t, err := rowsToTable(rows, limit)
	if err != nil {
		giveUp()
	}
	return t, err
}

// rowsToTable renders a result set, bounded in both directions.
//
// The scan target is []any of *any, which is how database/sql hands back a
// value whose type is only known at runtime. The driver gives []byte for most
// string-ish columns, so cell below is where every type becomes text exactly
// once rather than at each of the seven call sites.
func rowsToTable(rows *sql.Rows, limit int) (view.Table, error) {
	names, err := rows.Columns()
	if err != nil {
		return view.Table{}, err
	}
	types, err := rows.ColumnTypes()
	if err != nil {
		return view.Table{}, err
	}

	t := view.Table{Columns: make([]view.Column, len(names))}
	for i, n := range names {
		t.Columns[i] = view.Column{Name: listed(n), Kind: kindOf(types[i])}
	}

	size := 0
	for rows.Next() {
		if len(t.Rows) == limit {
			return view.Table{}, ErrTooManyRows
		}
		scan := make([]any, len(names))
		holders := make([]any, len(names))
		for i := range scan {
			holders[i] = &scan[i]
		}
		if err := rows.Scan(holders...); err != nil {
			return view.Table{}, err
		}
		row := make([]string, len(names))
		for i, v := range scan {
			row[i] = cellOf(v, types[i].DatabaseTypeName())
			size += len(row[i])
		}
		if size > maxBytes {
			return view.Table{}, ErrTooLarge
		}
		t.Rows = append(t.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return view.Table{}, err
	}
	t.Total = len(t.Rows)
	return t, nil
}

// listed is a name the server handed back, as a row or a label shows it
// (plugin.ListedName): as it is when it reads as itself, and otherwise quoted,
// with each character a reader would not see written out.
//
// **A name here is somebody else's choice, and cleaning it would show another
// name.** A table, a column or an account is named by whoever created it, and
// the renderer strips an escape sequence from a cell on its way to a terminal:
// a table called `esc` ESC `[31mred` came out as `escred`, which is a table
// that may well exist beside it, and a newline in a name split its row in two.
// Quoted, the one place an odd name differs from an ordinary one is the quotes.
//
// Nothing stays nothing. An empty value here is a NULL — no database selected,
// no user, no host — and ListedName draws an empty name as "", which would
// show a session that selected no database as one whose database is called
// nothing.
func listed(name string) string {
	if name == "" {
		return ""
	}
	return plugin.ListedName(name)
}

// nameCell is a name in a table's column of names (view.KindName): drawn as
// listed draws it, and valued as the name itself, which is what a program
// reading the table takes — read back off the drawing, a quoted table was
// another one, or none. A NULL is an empty cell with no value, as listed
// leaves it.
func nameCell(name string) view.Cell {
	if name == "" {
		return view.Plain("")
	}
	return view.Name(name)
}

// cell turns one scanned value into text.
//
// NULL renders as an empty cell rather than the word "NULL", because a table
// somebody reads should not make them wonder whether a column literally holds
// that string — and the two are genuinely indistinguishable once printed.
func cell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		// With an exponent where the server's own client writes one. In digits
		// alone 1e300 filled a cell with 301 of them, and 1.2345678901234568e17
		// came out as 123456789012345680, whose last ones the value does not hold.
		if size := math.Abs(x); size >= 1e15 || size < 1e-15 && size > 0 {
			return strconv.FormatFloat(x, 'e', -1, 64)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// cellOf is cell for a result column whose type the server declared: bytes that
// are no text are written in hexadecimal.
func cellOf(v any, typeName string) string {
	if b, ok := v.([]byte); ok && holdsBytes[strings.ToUpper(typeName)] {
		return bytesInHex(b)
	}
	return cell(v)
}

// holdsBytes are the types whose value is no text, by the driver's names for
// them. It calls a column BLOB, BINARY or VARBINARY only when the server gave it
// the binary charset: one of text that sorts by its bytes, as utf8mb4_bin does,
// is a TEXT, a CHAR or a VARCHAR there.
var holdsBytes = map[string]bool{
	"TINYBLOB": true, "BLOB": true, "MEDIUMBLOB": true, "LONGBLOB": true,
	"BINARY": true, "VARBINARY": true, "BIT": true, "GEOMETRY": true, "VECTOR": true,
}

// bytesShown is how much of such a value a cell writes out, as plugins/pg's: a
// digest or a key whole, and of a file what tells which kind it is.
const bytesShown = 64

// bytesInHex writes bytes as the mysql client does and as a statement takes them
// back, and says how many there are where it stops short of them. As they are, a
// terminal acts on them, and an answer in JSON replaces the ones it cannot hold.
func bytesInHex(b []byte) string {
	if len(b) <= bytesShown {
		return fmt.Sprintf("0x%X", b)
	}
	return fmt.Sprintf("0x%X… (%s)", b[:bytesShown], format.CountOf(len(b), "byte"))
}

// kindOf maps a column's declared database type onto the view kind that
// decides alignment and formatting. Getting this from the driver rather than
// from the value means an all-NULL numeric column still right-aligns.
func kindOf(ct *sql.ColumnType) view.ColumnKind {
	switch name := strings.ToUpper(ct.DatabaseTypeName()); name {
	case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "INTEGER", "BIGINT",
		"UNSIGNED TINYINT", "UNSIGNED SMALLINT", "UNSIGNED MEDIUMINT", "UNSIGNED INT", "UNSIGNED BIGINT",
		"DECIMAL", "FLOAT", "DOUBLE", "NEWDECIMAL":
		return view.KindNumber
	case "DATE", "DATETIME", "TIMESTAMP":
		return view.KindTimestamp
	default:
		return ""
	}
}

// bytesCell is a byte count that arrived as an untyped scan value, which is
// what INFORMATION_SCHEMA size expressions produce, shown as format.Bytes
// writes one and valued as the count. A size column nobody can read at a
// glance is a column that gets piped into another tool instead of being looked
// at, and the count beside it is what that tool wanted. A NULL or a negative
// count is an empty cell.
func bytesCell(v any) view.Cell {
	switch x := v.(type) {
	case nil:
		return view.Cell{}
	case int64:
		if x < 0 {
			return view.Cell{}
		}
		return view.Bytes(x)
	case uint64:
		// An UNSIGNED BIGINT, such as DATA_LENGTH + INDEX_LENGTH, as the text
		// protocol hands it over. No size query here travels that way today:
		// each takes arguments, so the driver prepares it and the binary
		// protocol answers with an int64. A query written without them would,
		// and its sizes would print as bare digits.
		return view.Bytes(x)
	case []byte:
		n, err := strconv.ParseInt(string(x), 10, 64)
		if err != nil || n < 0 {
			return view.Cell{}
		}
		return view.Bytes(n)
	case float64:
		if x < 0 {
			return view.Cell{}
		}
		return view.Bytes(uint64(x))
	default:
		return view.Plain(fmt.Sprint(x))
	}
}
