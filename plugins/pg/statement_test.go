package main

import (
	"net"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// asked runs pg.query whole, as the host does, against a port nobody listens on. So a
// statement that is let through is a connection refused, and one that is refused for what
// it says never got as far as the network.
func asked(t *testing.T, sql string) *view.Error {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	verr := view.AsError(runOn(t, "pg.query", at(port, map[string]any{"sql": sql})), "")
	if verr == nil {
		t.Fatalf("%q was answered where there is no server", sql)
	}
	return verr
}

// A name with a letter outside ASCII is one word to the server, and no keyword.
var (
	longS   = string(rune(0x17f))
	eAcute  = string(rune(0xe9))
	program = "copy (select 1) to program 'id'"
)

// The READ ONLY transaction refuses a write to a table and nothing else, so what starts a
// program or writes a file on the server is refused by the word it begins with, and so is
// every other statement that is not a read.
func TestAStatementThatIsOutOfTheTransactionsReachIsRefusedBeforeItIsSent(t *testing.T) {
	for name, sql := range map[string]string{
		"a program started":                 program,
		"a file written":                    "COPY orders TO '/tmp/orders.csv'",
		"the same from inside a block":      "do $$ begin execute $c$" + program + "$c$; end $$",
		"a library loaded":                  "LOAD 'auto_explain'",
		"a procedure":                       "CALL purge_orders()",
		"a message to other sessions":       "NOTIFY orders, 'x'",
		"a checkpoint":                      "CHECKPOINT",
		"another role":                      "SET ROLE postgres",
		"the transaction ended":             "COMMIT",
		"a write":                           "DELETE FROM orders",
		"after blanks and comments":         "\n\t-- tidy up\n/* now */ " + program,
		"after statements with nothing":     " ; ;" + program,
		"after a comment in a comment":      "/* a /* b */ select 1 */ " + program,
		"after a comment a return ends":     "-- a\r" + program + "\nselect 1",
		"behind a comment left open":        "/* select 1",
		"behind one half closed":            "/* a /* b */ select 1",
		"behind a comment with a stray end": "/*/ select 1",
		"a letter that is not ASCII":        longS + "elect 1",
		"a name that begins as a keyword":   "SELECT" + eAcute + " 1",
	} {
		verr := asked(t, sql)
		if verr.Code != "pg.query.readonly" || verr.Input != "sql" {
			t.Errorf("%s: %q is %s naming %q, want pg.query.readonly naming sql", name, sql, verr.Code, verr.Input)
		}
		if !strings.Contains(verr.Hint, "SELECT, WITH, TABLE") {
			t.Errorf("%s: hint = %q, want what a statement may begin with", name, verr.Hint)
		}
	}
}

func TestAStatementThatReadsReachesTheServer(t *testing.T) {
	for _, sql := range []string{
		"select 1",
		"SELECT*FROM orders",
		"(select 1) union (select 2)",
		"with recent as (select 1) select * from recent",
		"TABLE orders", "VALUES (1), (2)", "show search_path",
		"explain select 1", "EXPLAIN (ANALYZE, BUFFERS) SELECT 1",
		"; select 1",
		"/**/select 1", "/***/ select 1", "/*/* a */*/ select 1", "/* a /* b */ copy */ select 1",
		"--copy\rselect 1",
		"\r\n-- the report of the week\r\n--\n/* by day */\nselect day,\n  shop\nfrom orders;\n",
	} {
		if verr := asked(t, sql); strings.HasPrefix(verr.Code, "pg.query.") {
			t.Errorf("%q did not get past its first word: %s: %s", sql, verr.Code, verr.Message)
		}
	}
}

func TestATextWithNoStatementInItSaysSo(t *testing.T) {
	for _, sql := range []string{"\n", "  \n\t", ";\n", "-- select 1\n", "-- one\n-- two", "/* nothing yet */ ;"} {
		if verr := asked(t, sql); verr.Code != "pg.query.empty" || verr.Input != "sql" {
			t.Errorf("%q is %s naming %q, want pg.query.empty naming sql", sql, verr.Code, verr.Input)
		}
	}
}

// A session is ended by the capability that says whose it is and asks for that one alone, and
// not in passing by a statement that reads: the transaction it runs in lets the function
// through, since a signal writes to no table.
func TestAStatementThatSignalsASessionIsSentToTheCapabilityForIt(t *testing.T) {
	for sql, instead := range map[string]string{
		"select pg_terminate_backend(4242)":                                              "pg session end",
		"SELECT PG_TERMINATE_BACKEND ( 4242 )":                                           "pg session end",
		`select pg_catalog."pg_terminate_backend"(4242, 1000)`:                           "pg session end",
		"select pg_terminate_backend/* now */\n-- it\n(pid) from pg_stat_activity":       "pg session end",
		"explain analyze select pg_terminate_backend(4242)":                              "pg session end",
		"with x as (select pg_cancel_backend(4242)) select * from x":                     "pg session cancel",
		"values (pg_cancel_backend(4242))":                                               "pg session cancel",
		"select 1 -- a comment'\n, pg_cancel_backend(4242)":                              "pg session cancel",
		"select pg_cancel_backend from t, lateral (select pg_terminate_backend(1)) as l": "pg session end",
	} {
		verr := asked(t, sql)
		if verr.Code != "pg.query.signal" || verr.Input != "sql" || !strings.Contains(verr.Hint, instead) {
			t.Errorf("%q is %s naming %q with the hint %q, want pg.query.signal and %s", sql, verr.Code, verr.Input,
				verr.Hint, instead)
		}
	}
	for _, sql := range []string{
		"select proname from pg_proc where proname = 'pg_terminate_backend'",
		"select my_pg_terminate_backend(1)", "select pg_terminate_backend" + eAcute + "(1)",
		"select has_function_privilege('pg_cancel_backend', 'execute')", "select pg_backend_pid()",
	} {
		if verr := asked(t, sql); strings.HasPrefix(verr.Code, "pg.query.") {
			t.Errorf("%q calls neither and is refused: %s: %s", sql, verr.Code, verr.Message)
		}
	}
}
