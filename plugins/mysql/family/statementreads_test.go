package family

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// asked runs the query capability whole, as the host does, against a server that turns
// every login away. So a statement that is let through is a login refused, and one that is
// refused for what it says never got as far as the server.
func asked(t *testing.T, port int, sql string) *view.Error {
	t.Helper()
	id := engine.NS + ".query"
	_, err := capabilityByID(t, id).Run(context.Background(),
		req(t, id, map[string]any{"host": "127.0.0.1", "port": port, "sql": sql}))
	verr := view.AsError(err, "")
	if verr == nil {
		t.Fatalf("%q was answered by a server that lets nobody in", sql)
	}
	return verr
}

func closedServer(t *testing.T) int {
	t.Helper()
	return refusingServer(t, 1045, "Access denied for user 'root'@'localhost'")
}

// The READ ONLY transaction refuses a write to a table and nothing else, so what ends the
// transaction and what changes the server without a table are refused by the word they
// begin with: a compound statement of MariaDB's holds a commit and the write behind it in
// one statement, and KILL is refused by no transaction.
func TestAStatementThatIsOutOfTheTransactionsReachIsRefusedBeforeItIsSent(t *testing.T) {
	port := closedServer(t)
	forEachEngine(t, func(t *testing.T) {
		for name, sql := range map[string]string{
			"a compound statement":              "BEGIN NOT ATOMIC COMMIT; DELETE FROM orders; END",
			"a compound statement that asks":    "if 1 then commit; delete from orders; end if",
			"a procedure":                       "CALL purge_orders()",
			"a statement run from a text":       "EXECUTE IMMEDIATE 'BEGIN NOT ATOMIC COMMIT; DELETE FROM orders; END'",
			"a session ended":                   "KILL 42",
			"a setting of the server":           "SET GLOBAL read_only = 0",
			"the binary logs":                   "RESET BINARY LOGS AND GTIDS",
			"the server stopped":                "SHUTDOWN",
			"the statistics of a table":         "ANALYZE TABLE orders",
			"the same, kept out of the log":     "analyze no_write_to_binlog table orders",
			"a write":                           "DELETE FROM orders",
			"after blanks and comments":         "\n\t-- tidy up\n# really\n/* now */ KILL 42",
			"inside a comment that is run":      "/*! KILL 42 */",
			"inside one MariaDB runs":           "/*M!100000 KILL 42 */ select 1",
			"after a comment of another shape":  "--KILL\nselect 1",
			"behind a zero byte in a comment":   "-- \x00KILL 42\nselect 1",
			"behind a comment left open":        "/* select 1",
			"behind a letter that is not ASCII": "\u017felect: begin not atomic commit; end",
			"a name that begins as a keyword":   "SELECT\u00e9 1",
		} {
			verr := asked(t, port, sql)
			if verr.Code != engine.NS+".query.readonly" || verr.Input != "sql" {
				t.Errorf("%s: %q is %s naming %q, want %s.query.readonly naming sql", name, sql, verr.Code, verr.Input, engine.NS)
			}
			if !strings.Contains(verr.Hint, "SELECT, WITH, TABLE") {
				t.Errorf("%s: hint = %q, want what a statement may begin with", name, verr.Hint)
			}
		}
	})
}

// A SELECT that writes its rows to a file on the server is a write no transaction refuses,
// and it is one by a word that comes last, so the word is looked for in the whole text.
func TestAStatementThatWritesAFileOnTheServerIsRefusedBeforeItIsSent(t *testing.T) {
	port := closedServer(t)
	forEachEngine(t, func(t *testing.T) {
		for _, sql := range []string{
			"SELECT '<?php' INTO OUTFILE '/var/www/x.php'",
			"select body from orders into dumpfile '/tmp/x'",
			"select 1 into/**/outfile'/tmp/x'",
			"select 1 into\nOutFile\n'/tmp/x' from orders",
			"select 1 into /*!50000outfile '/tmp/x' */",
			"select 1 into /*!outfile*/ '/tmp/x'",
			"(select 1) union (select 2) into outfile '/tmp/x'",
			"with a as (select 1) select * from a into outfile '/tmp/x'",
			"table orders into outfile '/tmp/x'",
			"values row(1) into outfile '/tmp/x'",
			"analyze select 1 into outfile '/tmp/x'",
			"select outfiles, my_outfile from orders into outfile '/tmp/x'",
		} {
			verr := asked(t, port, sql)
			if verr.Code != engine.NS+".query.readonly" || verr.Input != "sql" {
				t.Errorf("%q is %s naming %q, want %s.query.readonly naming sql", sql, verr.Code, verr.Input, engine.NS)
			}
			if !strings.Contains(verr.Message, "OUTFILE") || !strings.Contains(verr.Hint, "a file on the server") {
				t.Errorf("%q: %s / %s, want what it would have written", sql, verr.Message, verr.Hint)
			}
		}
	})
}

func TestAStatementThatReadsReachesTheServer(t *testing.T) {
	port := closedServer(t)
	forEachEngine(t, func(t *testing.T) {
		for _, sql := range []string{
			"select 1",
			"SELECT*FROM orders",
			"(select 1) union (select 2)",
			"with recent as (select 1) select * from recent",
			"TABLE orders", "VALUES (1), (2)",
			"show tables", "describe orders", "DESC orders",
			"explain select 1", "EXPLAIN ANALYZE SELECT 1",
			"analyze select 1", "ANALYZE FORMAT=JSON SELECT 1", "analyze /* how it went */ (select 1)",
			"select my_outfile, outfiles, dumpfile_id from orders",
			"\r\n-- the report of the week\r\n--\n/* by day */\n# and by shop\nselect day,\n  shop\nfrom orders;\n",
		} {
			if verr := asked(t, port, sql); verr.Code != engine.NS+".auth.failed" {
				t.Errorf("%q did not reach the server: %s: %s", sql, verr.Code, verr.Message)
			}
		}
	})
}

func TestATextWithNoStatementInItSaysSo(t *testing.T) {
	port := closedServer(t)
	forEachEngine(t, func(t *testing.T) {
		for _, sql := range []string{"\n", " \t\n", ";\n", "-- nothing yet\n", "/* nothing yet */", "--"} {
			if verr := asked(t, port, sql); verr.Code != engine.NS+".query.empty" || verr.Input != "sql" {
				t.Errorf("%q is %s naming %q, want %s.query.empty naming sql", sql, verr.Code, verr.Input, engine.NS)
			}
		}
	})
}
