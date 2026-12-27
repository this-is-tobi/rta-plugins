package family

import (
	"database/sql/driver"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// past32Bits is a number of a statement on a server that has answered many.
const past32Bits = 7_000_000_123

// numbered is the session at work, at a statement with that number.
func numbered() thread {
	t := running()
	t.statement = past32Bits
	return t
}

// thatStatement is the call its row hands over.
var thatStatement = map[string]any{"id": 4242, "client": "10.42.3.17:51324", "statement": past32Bits}

func TestACancelNamesTheStatementThatWasRead(t *testing.T) {
	useEngine(t, MariaDB)
	s := threadsOf(numbered()).obeys()
	v, verr := actOn(t, s, "cancel", dryRunSession(t, "cancel", thatStatement))
	if verr != nil {
		t.Fatal(verr)
	}
	const which = "statement 7000000123 of session 4242 (app on shop)"
	if got := linesOf(t, v)["would cancel"]; got != which || len(s.killed) > 0 {
		t.Errorf("the preview is of %q and sent %q, want %q and nothing", got, s.killed, which)
	}
	if v, verr = actOn(t, s, "cancel", sessionReq(t, "cancel", thatStatement)); verr != nil {
		t.Fatal(verr)
	}
	if got := linesOf(t, v); got["cancelled"] != which || got["now"] != "Sleep, still connected" {
		t.Errorf("the answer is %v, want %q cancelled", got, which)
	}
	if want := []string{"KILL QUERY ID 7000000123"}; !slices.Equal(s.killed, want) {
		t.Errorf("sent %q, want %q", s.killed, want)
	}
}

func TestACancelIsRefusedOnceTheSessionIsAtAnotherStatement(t *testing.T) {
	useEngine(t, MariaDB)
	next := numbered()
	next.statement++
	// What the server has of a session whose statement ended as it was told to stop.
	ended := numbered()
	ended.command, ended.statement = "Killed", 0
	between := threadsOf(numbered())
	between.before = func(s *threadServer) { s.threads[0].statement++ }
	for name, s := range map[string]*threadServer{
		"another statement": threadsOf(next), "none": threadsOf(ended), "another one by the time of the KILL": between,
	} {
		_, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", thatStatement))
		if verr == nil || verr.Code != "mariadb.session.statement.changed" || verr.Input != "statement" || len(s.killed) > 0 {
			t.Errorf("%s: %+v, stopped %q; want session.statement.changed", name, verr, s.killed)
			continue
		}
		for _, says := range []string{"Without --statement", "stored procedure",
			"rta mariadb session cancel 4242 --client 10.42.3.17:51324 "} {
			if !strings.Contains(verr.Hint, says) {
				t.Errorf("%s: the hint does not say %q: %s", name, says, verr.Hint)
			}
		}
	}

	if _, verr := actOn(t, threadsOf(stuck()), "cancel", sessionReq(t, "cancel", thatStatement)); verr == nil ||
		verr.Code != "mariadb.session.idle" || !strings.Contains(verr.Hint, "session end 4242") {
		t.Errorf("a session that is asleep: %+v, want session.idle that names what ends it", verr)
	}
	busy := numbered()
	busy.command = notLookedAt
	if _, verr := actOn(t, threadsOf(busy), "cancel", sessionReq(t, "cancel", thatStatement)); verr == nil ||
		verr.Code != "mariadb.session.busy" {
		t.Errorf("a session the server could not look at: %+v, want session.busy", verr)
	}
	applier := numbered()
	applier.user, applier.statement = "system user", 0
	if _, verr := actOn(t, threadsOf(applier), "cancel", sessionReq(t, "cancel", thatStatement)); verr == nil ||
		verr.Code == "mariadb.session.statement.changed" {
		t.Errorf("a thread of the server's own: %+v, want what it is", verr)
	}
}

// The time a session has been at it says nothing where its statement has a number.
func TestAStatementWithANumberIsOverWhenTheSessionIsAtAnother(t *testing.T) {
	useEngine(t, MariaDB)
	for name, tc := range map[string]struct {
		then func(*thread)
		now  string
	}{
		"the next statement":            {func(b *thread) { b.statement++ }, "Query, still connected"},
		"told to stop when it was done": {func(b *thread) { b.command, b.statement = "Killed", 0 }, "Sleep, still connected"},
		"the same one, its time reset":  {func(b *thread) { b.seconds = 0 }, ""},
		"the same one, told to stop":    {func(b *thread) { b.command = "Killed" }, ""},
	} {
		s := threadsOf(numbered())
		s.after = func(s *threadServer) { tc.then(&s.threads[0]) }
		v, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", thatStatement))
		if verr != nil {
			t.Fatalf("%s: %+v", name, verr)
		}
		page := v.(view.KeyValue)
		if got := linesOf(t, v)["now"]; got != tc.now {
			t.Errorf("%s: now %q, want %q", name, got, tc.now)
		}
		pending := len(page.Warnings) == 1 && page.Warnings[0].Code == "mariadb.session.pending"
		if pending != (tc.now == "") {
			t.Errorf("%s: warnings %+v", name, page.Warnings)
		}
	}
}

func TestARefusedKillOfAStatementNamesWhatTakesItsNumber(t *testing.T) {
	useEngine(t, MariaDB)
	s := threadsOf(numbered())
	s.refuses = &mysql.MySQLError{Number: 1979, Message: "You are not owner of query 7000000123"}
	_, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", thatStatement))
	if verr == nil || verr.Code != "mariadb.denied" || !strings.Contains(verr.Hint, "CONNECTION ADMIN") ||
		!strings.Contains(verr.Hint, "`CALL mysql.rds_kill_query_id(7000000123)`") {
		t.Errorf("%+v, want mariadb.denied naming the privilege and Amazon's procedure for one statement", verr)
	}
}

// A call that names no statement asks for no number, on the server that has them as on the
// other.
func TestACallWithoutAStatementAsksForNoNumber(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for verb, session := range bothVerbs {
			s := threadsOf(session()).obeys()
			if _, verr := actOn(t, s, verb, sessionReq(t, verb, theStuckOne)); verr != nil {
				t.Fatalf("%s: %+v", verb, verr)
			}
			for _, q := range append(s.read, s.killed...) {
				if strings.Contains(q, "QUERY_ID") || strings.Contains(q, "QUERY ID") {
					t.Errorf("%s: sent %s", verb, q)
				}
			}
		}
	})
}

func TestOnlyACancelOnAServerThatNumbersStatementsTakesOne(t *testing.T) {
	want := map[string][]string{
		"mysql.session.cancel": {"id", "client"}, "mysql.session.end": {"id", "client"},
		"mariadb.session.cancel": {"id", "client", "statement"}, "mariadb.session.end": {"id", "client"},
	}
	forEachEngine(t, func(t *testing.T) {
		for _, c := range Plugin(engine, "dev").Capabilities {
			names, isOne := want[c.ID]
			if !isOne {
				continue
			}
			var own []string
			for _, f := range c.Inputs {
				if slices.Contains([]string{"id", "client", "statement"}, f.Name) {
					own = append(own, f.Name)
				}
				if f.Name == "statement" && (f.Required || f.Type != plugin.Int || f.Min != 1 || f.Max != nil) {
					t.Errorf("%s: statement is %+v, want an optional number from 1 up", c.ID, f)
				}
			}
			if !slices.Equal(own, names) {
				t.Errorf("%s takes %v, want %v", c.ID, own, names)
			}
			said := strings.Contains(c.Description+c.Agent, "KILL QUERY ID") && strings.Contains(c.Agent, "`statement`")
			if said != slices.Contains(names, "statement") {
				t.Errorf("%s: a text on `statement` is there: %v\n%s\n%s", c.ID, said, c.Description, c.Agent)
			}
		}
	})
}

func TestTheListOfSessionsHasTheNumberACancelNames(t *testing.T) {
	columns := map[string][]string{
		"mysql":   {"ID", "User", "Host", "DB", "Command", "Time", "State"},
		"mariadb": {"ID", "User", "Host", "DB", "Command", "Time", "State", "Query ID"},
	}
	given := map[string]string{"mysql": "Host, Command, DB", "mariadb": "Query ID, Host, Command, DB"}
	forEachEngine(t, func(t *testing.T) {
		session := func(command string, number int64) []driver.Value {
			row := processlistRow("SELECT 1")
			row[4] = []byte(command)
			if engine.NS == "mariadb" {
				row = append(row, number)
			}
			return row
		}
		from := processlistColumns
		if engine.NS == "mariadb" {
			from = append(slices.Clone(from), "QUERY_ID")
		}
		// One at work, one that is asleep behind its last statement, and a thread that has had none.
		rows := [][]driver.Value{session("Query", past32Bits), session("Sleep", past32Bits), session("Daemon", 0)}
		for name, withStatements := range map[string]bool{"the activity": true, "the overview": false} {
			v, err := activityView(t.Context(), fakeDB(t, from, rows), req(t, engine.NS+".activity", nil), withStatements, true)
			if err != nil {
				t.Fatal(err)
			}
			list := v.(view.Table)
			var got []string
			for _, c := range list.Columns {
				got = append(got, c.Name)
			}
			want := columns[engine.NS]
			if withStatements {
				want = append(slices.Clone(want), "Statement")
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: columns %v, want %v", name, got, want)
			}
			if spare := hintsOf(list).spare; spare != given[engine.NS] {
				t.Errorf("%s: a short line gives up %q, want %q", name, spare, given[engine.NS])
			}
			if engine.NS != "mariadb" {
				continue
			}
			for i, number := range []string{"7000000123", "", ""} {
				if cell := list.Rows[i][7]; cell != number {
					t.Errorf("%s: the Query ID of row %d is %q, want %q", name, i, cell, number)
				}
			}
		}
	})
}

// Asked outside of the comment, the column costs the list on a server that does not have it.
func TestTheNumberOfAStatementIsAskedOnlyOfAServerThatHasIt(t *testing.T) {
	for name, q := range map[string]string{"the list": statementNumberSQL, "the reading": sessionAndStatementSQL,
		"looking again": statementLeftSQL} {
		before, rest, found := strings.Cut(q, "/*M!100005 ")
		_, after, closed := strings.Cut(rest, "*/ 0")
		if !found || !closed || strings.Contains(before+after, "QUERY_ID") {
			t.Errorf("%s asks every server for the number:\n%s", name, q)
		}
		// A row the server could not look into has no statement in it either.
		if name != "the list" && !strings.Contains(q, "INFO IS NULL AND COMMAND <> 'Busy'") {
			t.Errorf("%s takes a session it could not look at for one that runs nothing:\n%s", name, q)
		}
	}
}

// A cancel that comes as the statement ends has the session listed as Killed until its next
// one, by MariaDB: it was said not to have stopped, and the cancel after it advised to end
// the session. MySQL lists one as Killed whose connection is being closed.
func TestACancelThatComesAsTheStatementEndsHasNothingLeftToStop(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		for name, runsNothing := range map[string]bool{"at none": true, "still at it": false} {
			s := threadsOf(running())
			s.after = func(s *threadServer) { s.threads[0].command, s.threads[0].runsNothing = "Killed", runsNothing }
			v, verr := actOn(t, s, "cancel", sessionReq(t, "cancel", theStuckOne))
			if verr != nil {
				t.Fatalf("%s: %+v", name, verr)
			}
			want := ""
			if runsNothing && engine.NS == "mariadb" {
				want = "Sleep, still connected"
			}
			if got := linesOf(t, v)["now"]; got != want || (len(v.(view.KeyValue).Warnings) == 0) != (want != "") {
				t.Errorf("%s: now %q with %+v, want %q", name, got, v.(view.KeyValue).Warnings, want)
			}
		}
	})
}
