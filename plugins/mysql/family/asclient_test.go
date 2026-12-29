package family

import (
	"context"
	"database/sql/driver"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers here are held to the server's own client: each of these was
// another one when both were asked the same question.

// INFORMATION_SCHEMA has no row estimate and no size for a view. Both were
// filled in with a 0, which is an answer about the view and a wrong one.
func TestAViewHasNoRowsToEstimate(t *testing.T) {
	columns := []string{"TABLE_NAME", "TABLE_TYPE", "ENGINE", "TABLE_ROWS", "SIZE"}
	db := fakeDB(t, columns, nil)
	// Matched on the two as they are asked, with nothing in the place of a NULL.
	fakeRoutes = []struct {
		match  string
		result fakeResult
	}{route(`TABLE_ROWS,
		       DATA_LENGTH + `, columns, [][]driver.Value{
		{"orders", "BASE TABLE", "InnoDB", int64(5000), int64(16384)},
		{"empty_one", "BASE TABLE", "InnoDB", []byte("0"), []byte("16384")},
		{"recent", "VIEW", "", nil, nil},
	})}
	t.Cleanup(func() { fakeRoutes = nil })
	v, err := tableTable(context.Background(), db, req(t, "mysql.table.list", map[string]any{"schema": "app"}))
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := v.(view.Sections); ok {
		v = s.Items[0].View
	}
	rows := v.(view.Table).Rows
	if len(rows) != 3 {
		t.Fatalf("rows = %v, want the three tables as INFORMATION_SCHEMA has them", rows)
	}
	for i, want := range [][2]string{{"5000", "16.0 KiB"}, {"0", "16.0 KiB"}, {"", ""}} {
		if got := [2]string{rows[i][3], rows[i][4]}; got != want {
			t.Errorf("%s has %q, want %q", rows[i][0], got, want)
		}
	}
}

func TestADoubleIsWrittenAsTheClientWritesIt(t *testing.T) {
	for value, want := range map[float64]string{
		0: "0", 0.1: "0.1", -1.5: "-1.5", 1e14: "100000000000000", 1e15: "1e+15", -1e300: "-1e+300",
		123456789012345678: "1.2345678901234568e+17", 1e-15: "0.000000000000001", 1e-16: "1e-16",
	} {
		if got := cell(value); got != want {
			t.Errorf("%v is written %q, want %q", value, got, want)
		}
	}
}
