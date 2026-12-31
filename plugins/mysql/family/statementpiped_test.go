package family

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The statement is what a file or a program ends in as often as it is typed, so a pipe
// gives it, and every surface that has none requires it.
func TestTheStatementCanBePipedAndIsRequiredWhereThereIsNoPipe(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		c := capabilityByID(t, engine.NS+".query")
		f, _ := fieldNamed(c, "sql")
		if !f.Piped || f.Type != plugin.Text {
			t.Errorf("sql is a %s, piped %v, want a text of several lines a pipe can give", f.Type, f.Piped)
		}
		if !f.RequiredOn(plugin.SurfaceMCP) || !f.RequiredOn(plugin.SurfaceTUI) {
			t.Error("a call with no statement would run where no pipe could have given one")
		}
	})
}

func fieldNamed(c plugin.Capability, name string) (plugin.Field, bool) {
	for _, f := range c.Inputs {
		if f.Name == name {
			return f, true
		}
	}
	return plugin.Field{}, false
}

// What a pipe gives is sent as it came, the comments and the line break it ends with
// included: the server reads past those, and a statement cut or joined here would not be
// the one that was judged.
func TestAStatementOfSeveralLinesIsSentAsItCame(t *testing.T) {
	db := fakeDB(t, []string{"n"}, [][]driver.Value{{int64(1)}})
	sql := "-- the report of the week\nselect n -- a count\n  from orders\n where shop = 'a;b';\n-- done\n"
	const mark = "/* the call's */ "
	if _, err := queryView(context.Background(), db, req(t, "mysql.query", map[string]any{"sql": sql}), mark); err != nil {
		t.Fatal(err)
	}
	if lastStatement != mark+sql {
		t.Errorf("sent %q, want %q", lastStatement, mark+sql)
	}
}

// The server runs what stands behind a semicolon only for a client that says it takes the
// answers of several statements, and one saying so would carry `select 1; delete ...` past
// what was read of it.
func TestTheServerIsNeverOfferedSeveralStatementsInOneText(t *testing.T) {
	cfg, verr := driverConfig(req(t, "mysql.query", map[string]any{"sql": "select 1"}))
	if verr != nil {
		t.Fatal(verr)
	}
	if cfg.MultiStatements {
		t.Error("the driver tells the server it takes several statements in one text")
	}
}

func TestASecondStatementIsSaidToBeOneTooMany(t *testing.T) {
	r := req(t, "mysql.query", map[string]any{"sql": "select 1; select 2"})
	for number, want := range map[uint16]bool{1064: true, 1054: false} {
		hint := statementFailure(&mysql.MySQLError{Number: number, Message: "server text"}, r).Hint
		if strings.Contains(hint, "one statement") != want {
			t.Errorf("%d: hint = %q, says one statement a call: want %v", number, hint, want)
		}
	}
}
