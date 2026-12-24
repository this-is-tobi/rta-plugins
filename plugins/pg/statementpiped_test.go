package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The statement is what a file or a program ends in as often as it is typed, so a pipe
// gives it, and every surface that has none requires it.
func TestTheStatementCanBePipedAndIsRequiredWhereThereIsNoPipe(t *testing.T) {
	for _, f := range findCapability(t, "pg.query").Inputs {
		if f.Name != "sql" {
			continue
		}
		if !f.Piped || f.Type != plugin.Text {
			t.Errorf("sql is a %s, piped %v, want a text of several lines a pipe can give", f.Type, f.Piped)
		}
		if !f.RequiredOn(plugin.SurfaceMCP) || !f.RequiredOn(plugin.SurfaceTUI) {
			t.Error("a call with no statement would run where no pipe could have given one")
		}
		return
	}
	t.Fatal("pg.query has no sql")
}

// What a pipe gives is sent as it came, in the one message that takes one statement: the
// server reads past the comments and the line break the text ends with, and it is the
// server that refuses a second statement.
func TestAStatementOfSeveralLinesIsSentAsItCame(t *testing.T) {
	for _, sql := range []string{
		"-- the report of the week\nselect v -- a count\n  from orders\n where shop = 'a;b';\n-- done\n",
		"select 1\n",
		"select 1;\n",
		"/* a note */ select 1",
	} {
		if err := runOn(t, "pg.query", at(serveStatements(t, "", "x"), map[string]any{"sql": sql})); err != nil {
			t.Fatalf("%q: %v", sql, err)
		}
		if got := parsedLast.Load(); got != sql {
			t.Errorf("sent %q, want %q", got, sql)
		}
	}
}

// A text with nothing in it to run is answered by the server with no rows and no
// complaint, which was drawn as a query that found nothing.
func TestATextWithNoStatementInItSaysSo(t *testing.T) {
	for _, sql := range []string{"\n", "  \n\t", "-- select 1\n", "-- one\n-- two"} {
		err := runOn(t, "pg.query", at(serveStatements(t, ""), map[string]any{"sql": sql}))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "pg.query.empty" || verr.Input != "sql" {
			t.Errorf("%q: %+v, want pg.query.empty on sql", sql, err)
		}
	}
	if err := runOn(t, "pg.query", at(serveStatements(t, ""), map[string]any{"sql": "select v where false"})); err != nil {
		t.Errorf("a query that found nothing was refused: %v", err)
	}
}

func TestASyntaxErrorSaysACallRunsOneStatement(t *testing.T) {
	for code, want := range map[string]bool{"42601": true, "42P01": false} {
		err := runOn(t, "pg.query", at(serveStatements(t, code), map[string]any{"sql": "select 1; select 2"}))
		var verr *view.Error
		if !errors.As(err, &verr) {
			t.Fatalf("%s: %v", code, err)
		}
		if strings.Contains(verr.Hint, "one statement") != want || !strings.Contains(verr.Hint, code) {
			t.Errorf("%s: hint = %q, says one statement a call: want %v", code, verr.Hint, want)
		}
	}
}
