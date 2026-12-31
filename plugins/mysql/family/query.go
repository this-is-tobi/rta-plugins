package family

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func queryCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       engine.NS + ".query",
		Summary:  "Run a read-only query",
		Keywords: []string{"sql", "select", "statement", "rows"},
		Examples: []plugin.Example{
			{Title: "count the rows of a table", Inputs: map[string]any{"sql": "select count(*) from orders"}},
			{Title: "the latest rows of a table", Inputs: map[string]any{"sql": "select * from orders order by created_at desc", "limit": 20}},
		},
		// **Write, because it returns rows.** Nothing here mutates: the
		// statement has to begin as one that reads does (checkStatement), and
		// the transaction below is opened READ ONLY, so the server refuses the
		// write in it. That is true, and it is the wrong axis.
		//
		// Almost every table in a database can hold something sensitive, not
		// only the one called `users`. Once that is taken seriously there is no
		// table this may read by default, because there is no table known to be
		// safe: orders carry addresses, events carry payloads, application logs
		// carry tokens.
		//
		// What the split buys is a read tier that means something. With the
		// read tier alone this plugin describes the database — what server it
		// is, what is in it, what shape it has, what is stuck — and returns no
		// value anybody stored in it. The write tier is where rows live.
		Safety:     plugin.Write,
		Idempotent: true,
		Description: "Runs one statement inside a READ ONLY transaction, so " + engine.Product + " refuses a write " +
			"to a table however it is spelled, a DELETE behind a WITH included. The statement begins as one that " +
			"reads does: with SELECT, WITH, TABLE, VALUES, SHOW, DESCRIBE or EXPLAIN. What the transaction would " +
			"not hold is refused before it is sent: a procedure, which may commit and write after, and what " +
			"changes the server and no table, a KILL or a SET GLOBAL.\n\n" +
			"A statement may run over several lines, with its comments. A semicolon and a line break after it change " +
			"nothing, and a second statement behind it is refused.\n\n" +
			"So is one that holds the word OUTFILE or DUMPFILE, in a string too: a SELECT ... INTO OUTFILE writes a " +
			"file on the server, for an account with the FILE privilege. The rest is the account's: a SELECT can " +
			"call any function it was given, and with that privilege one that reads a file there, so connect as " +
			"one that only reads.\n\n" +
			"A call that is stopped has the server stop its statement too, which would run to its end there otherwise. The " +
			"comment before it in the server's process list, `/* rta … */`, is how it is found. Through a `kube:` or " +
			"`ssh:` forward it runs on: the forward ends with the call.\n\n" +
			"**Classified write for what it discloses, not what it changes.** It returns rows, and " +
			"there is no table it may read by default because there is no table known to be safe. " +
			"So it needs a grant a person issued, which is the " +
			"operator saying that this agent may read this database's contents; the read tier below " +
			"it describes the database and hands back nothing stored in it. Where the connection is " +
			"a named profile, every call in this namespace needs one, the read tier included.\n\n" +
			"Over `limit` rows it is refused rather than shortened: a truncated result set is a " +
			"different answer wearing the right shape.\n\n" +
			"Name a table as `database.table` unless the operator's connection selects a database — " +
			"without one the server answers an unqualified name with \"No database selected\".",
		Agent: "Runs one statement that reads, in a READ ONLY transaction: it begins with SELECT, WITH, TABLE, " +
			"VALUES, SHOW, DESCRIBE or EXPLAIN, and anything else is refused, a CALL, a SET and a KILL as a write is. " +
			"Returns the rows as a table. Over `limit` rows (default 200, at most 10000) it is refused " +
			"rather than shortened, and so is a result over the size bound, so select fewer columns or add a " +
			"LIMIT; an answer too big for one tool result is cut to its first rows, with the true total and a " +
			"warning. Name a table as `database.table` unless the connection selects a " +
			"database, or the server answers \"No database selected\". It returns what the database " +
			"stores, so it needs a grant from the operator.",
		Run: runQuery,
	},
		// Text, as pg.query's is: a statement worth running is one of several
		// lines as often as not, and a form's one-line box is no place to read
		// one back. Piped, since it is kept in a file or written by a program as
		// often as it is typed. The text goes to the server as it came, behind a
		// comment of rta's (callMark), the line break `echo` ends with included:
		// the server drops that, its comments and a semicolon at its end, and
		// refuses a second statement, since the driver never says it can take the
		// answers of several.
		plugin.Field{Name: "sql", Type: plugin.Text, Positional: true, Piped: true,
			Help: "the statement to run, one a call"},
		// The rows a caller's own statement may return, which is one concept
		// in every SQL plugin and so has one default, one ceiling and one
		// sentence: plugins/pg's. It said 50, at most 1000, and "how many rows
		// to allow before refusing" here, so a statement over 51 rows that ran
		// on PostgreSQL was refused at the defaults here, and the sentence
		// never said that the call fails rather than cuts. The size of what
		// comes back is bounded by maxBytes whatever this is raised to.
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "query.limit", Default: 200, Min: 1, Max: 10000,
			Help: "maximum rows to return; a larger result set is refused, not shortened"})
}

func runQuery(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := checkStatement(req); verr != nil {
		return nil, verr
	}
	cfg, verr := driverConfig(req)
	if verr != nil {
		return nil, verr
	}
	db, hello, verr := openGreeted(ctx, req, cfg)
	if verr != nil {
		return nil, verr
	}
	defer func() { _ = db.Close() }()
	mark := callMark()
	v, err := queryView(ctx, db, req, mark)
	if err != nil && ctx.Err() != nil {
		stopRunning(ctx, req, cfg, hello, mark)
	}
	return v, err
}

// queryView is split from runQuery so the read-only transaction can be
// asserted against a driver rather than only against a live server. The
// enforcement here is the server's, not rta's, which makes "was the option
// actually set" the only thing worth testing — and untestable while the
// connection was opened inside the same function.
//
// mark is what stopRunning knows the statement by, and goes before it: behind it, a statement
// that ends in a comment would take it in.
func queryView(ctx context.Context, db *sql.DB, req plugin.Request, mark string) (view.View, error) {
	limit := req.Int("limit")

	// READ ONLY at the transaction level, which is what makes this safe
	// against statements that do not look like writes — a SELECT calling a
	// function that mutates, for one. Looking for the write in the SQL would
	// be a blocklist, and a blocklist against a language with this many ways
	// to spell a write is a promise nobody can keep. What the transaction
	// does not hold never gets here (checkStatement).
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, classify(err, req)
	}
	// Always rolled back. There is nothing to commit and a rollback of a
	// read-only transaction cannot fail in a way that matters, so this is
	// the one path rather than a branch that has to be got right twice.
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, mark+req.String("sql"))
	if err != nil {
		return nil, statementFailure(err, req)
	}
	defer func() { _ = rows.Close() }()

	t, err := rowsToTable(rows, limit)
	switch {
	case errors.Is(err, ErrTooManyRows):
		return nil, view.Errorf(engine.NS+".query.toomany",
			"the query returned more than %s", format.CountOf(limit, "row")).
			WithHint("add a LIMIT to the query, or raise " + req.Surface().InputName("limit") + " — refused rather than " +
				"shortened, because a truncated result set is a different answer wearing " +
				"the right shape")
	case errors.Is(err, ErrTooLarge):
		return nil, view.Errorf(engine.NS+".query.toolarge",
			"the query returned more than %s", format.Bytes(maxBytes)).
			WithHint("select fewer columns, or fewer rows — a row bound is not a size bound, " +
				"and one wide TEXT column is usually what does this").WithInput("sql")
	case err != nil:
		return nil, statementFailure(err, req)
	}
	return t, nil
}

// statementFailure is classify for the one place the SQL is the caller's own.
//
// What classify cannot place falls to a hint that sends the reader to the
// connection's settings, which is right for a server that answered oddly and
// wrong for a statement the server understood and refused: a typo in the SQL
// told an agent to ask the operator which settings exist. Whatever the number,
// an error that came back for the caller's own statement is about that
// statement.
//
// So it names sql (view.Error.Input), where the server's refusal is of what
// the statement says: one it could not run as written, one that would write,
// a table or a database it names that is not there, a table it leaves
// unqualified with no database selected. Here and not in classify, which
// every capability shares and where only this one has a statement to name.
// What the server refuses the account, and what the connection does, names
// none: no other statement in that box would cure either.
func statementFailure(err error, req plugin.Request) *view.Error {
	verr := classify(err, req)
	// A statement's 1049 is about a database the statement names, as SHOW
	// TABLES FROM nope does, and classify words 1049 as the connection's: "has
	// no database <the connection's>", which was there. The server's own words
	// name the one that is not.
	var myErr *mysql.MySQLError
	if verr.Code == engine.NS+".database.notfound" && errors.As(err, &myErr) {
		verr = view.Errorf(verr.Code, "%s", myErr.Message).WithHint(verr.Hint)
	}
	if verr.Code == engine.NS+".query.failed" {
		verr.Hint = "the server rejected the statement as written, not the connection — what it says above is " +
			"what to fix, and then the statement can be run again"
		// What a file of several statements is answered with: a syntax error at
		// the second, which reads as if that one were wrong.
		if errors.As(err, &myErr) && myErr.Number == 1064 {
			verr.Hint += ". A call runs one statement: another one behind a semicolon is a syntax error too"
		}
	}
	switch verr.Code {
	case engine.NS + ".query.failed", engine.NS + ".query.readonly", engine.NS + ".table.notfound",
		engine.NS + ".database.notfound", engine.NS + ".schema.unset":
		return verr.WithInput("sql")
	}
	return verr
}

func activityCapability() plugin.Capability {
	numbered := ""
	if engine.numbersStatements {
		numbered = " The Query ID is the number of what it runs, blank where it runs nothing, and holds a cancel to that " +
			"one statement."
	}
	return cap(plugin.Capability{
		ID:       engine.NS + ".activity",
		Title:    "Activity",
		Summary:  "What every connected session is doing right now",
		Keywords: []string{"processlist", "processes", "locks", "blocking", "connections", "queries"},
		Examples: []plugin.Example{
			{Title: "the ten busiest sessions", Inputs: map[string]any{"limit": 10}},
		},
		// Write, and nothing here mutates: **a running query is a place a
		// value hides.** `select * from patients where mrn = '...'` is a row of
		// somebody's data wearing a WHERE clause, and this returns the
		// statement text of everything on the server.
		//
		// mysql.overview --detail keeps the same rows without that column —
		// state, time and command, which answers "is anything stuck" and is a
		// value nobody stored — so the glanceable form stays in the read tier
		// and this one does not.
		Safety:     plugin.Write,
		Idempotent: true,
		Description: "Classified write for what it discloses rather than what it changes: the info " +
			"column carries whatever literals are in the statements currently running.\n\n" +
			"`" + engine.NS + ".overview` with `detail` keeps the same rows without that column — state, time and " +
			"command — which answers \"is anything stuck\" without handing back anything anybody " +
			"stored, so the glanceable form stays in the read tier.\n\n" +
			"`" + engine.NS + ".session.cancel` stops what a session runs and `" + engine.NS + ".session.end` ends it, by " +
			"its id and its client's address, the ID and the Host of the row." + numbered,
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withDB(ctx, req, func(ctx context.Context, db *sql.DB) (view.View, error) {
				return activityView(ctx, db, req, true, true)
			})
		},
		Actions: sessionKeys(""),
	}, plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "activity.limit", Default: 50, Min: 1, Max: mostListed,
		Help: "how many sessions to show"})
}

// activityView is shared by mysql.activity and mysql.overview --detail, and
// withStatements is the entire difference between them. Keeping it as one
// function means the two can never drift into disagreeing about what a
// session's state is called — and, more importantly, that the read-tier
// caller physically cannot produce the column it is not allowed to show.
//
// named are the sessions to list whatever they are doing: the one the overview's summary
// warns of is asleep, which is what is wrong with it.
func activityView(ctx context.Context, db *sql.DB, req plugin.Request, withStatements, say bool, named ...int64) (view.View, error) {
	limit := req.Int("limit")
	if limit == 0 {
		limit = 50
	}
	// The statement is asked for or not in SQL, and not read and left out of the
	// table: a text the overview may not show never crosses its connection.
	info := "''"
	if withStatements {
		info = "COALESCE(INFO,'')"
	}
	number := ""
	if engine.numbersStatements {
		number = ", " + statementNumberSQL
	}
	which := "COMMAND NOT IN ('Sleep', 'Daemon')"
	args := make([]any, 0, len(named)+1)
	for _, id := range named {
		which += " OR ID = ?"
		args = append(args, id)
	}
	// INFORMATION_SCHEMA.PROCESSLIST rather than SHOW PROCESSLIST, because it
	// can be filtered and ordered in SQL. Sleeping sessions are excluded: on
	// any real server they are most of the list and none of the answer. So are
	// the one that asks, which is always running this statement, and a daemon,
	// which is no session: the event scheduler, on by default in MySQL, waits
	// in that list for as long as the server is up. A server with nothing to do
	// answered with two busy sessions.
	rows, err := db.QueryContext(ctx, `
		SELECT ID, COALESCE(USER,''), COALESCE(HOST,''), COALESCE(DB,''),
		       COALESCE(COMMAND,''), TIME, COALESCE(STATE,''), `+info+number+`
		  FROM INFORMATION_SCHEMA.PROCESSLIST
		 WHERE ID <> CONNECTION_ID() AND (`+which+`)
		 ORDER BY TIME DESC
		 LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		return nil, classify(err, req)
	}
	defer func() { _ = rows.Close() }()

	// The id is the one name a session has, and declares nothing: as an id it
	// would be given up before a state is cut, and it is what KILL takes. The
	// statement heads nothing either, being blank for every thread of the server's
	// own and the same for all that wait on one row. What a short line gives up is
	// where a session is from and what it is connected to, never who runs it, nor
	// the time and the state that say it is stuck. The number of what it runs goes
	// before any of them: it is there for a cancel to name, and tells a reader nothing.
	cols := []view.Column{
		{Name: "ID", Kind: view.KindNumber},
		{Name: "User", Kind: view.KindName},
		{Name: "Host", Priority: 3},
		{Name: "DB", Kind: view.KindName, Priority: 1},
		{Name: "Command", Priority: 2},
		{Name: "Time", Kind: view.KindDuration},
		{Name: "State"},
	}
	if engine.numbersStatements {
		cols = append(cols, view.Column{Name: "Query ID", Kind: view.KindNumber, Priority: 4})
	}
	if withStatements {
		cols = append(cols, view.Column{Name: "Statement"})
	}
	t := view.Table{Columns: cols}

	for rows.Next() {
		var id, seconds, statement int64
		var user, host, dbName, command, state, info string
		into := []any{&id, &user, &host, &dbName, &command, &seconds, &state, &info}
		if engine.numbersStatements {
			into = append(into, &statement)
		}
		if err := rows.Scan(into...); err != nil {
			return nil, classify(err, req)
		}
		took := time.Duration(seconds) * time.Second
		row := []view.Cell{
			view.Plain(strconv.FormatInt(id, 10)), nameCell(user), view.Plain(listed(host)), nameCell(dbName),
			view.Plain(command), view.Duration(format.Duration(took), took), view.Plain(state),
		}
		if engine.numbersStatements {
			// Blank where there is none to cancel, since a key hands over what is here. The
			// server keeps the number of the last one for a session that is asleep.
			cell := ""
			if statement != 0 && command != asleep {
				cell = strconv.FormatInt(statement, 10)
			}
			row = append(row, view.Plain(cell))
		}
		if withStatements {
			row = append(row, view.Plain(truncateStatement(info)))
		}
		t.Add(row...)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, req)
	}
	t = cutAtLimit(t, limit, "session", say, req.Surface())
	t.Empty = "no active sessions"
	if hidden := hiddenSessions(ctx, db); hidden > 0 {
		t.Warnings = append(t.Warnings, view.Error{
			Code: engine.NS + ".activity.partial",
			Message: fmt.Sprintf("at least %s on this server are not visible to this account, "+
				"so they are missing from this table", format.CountOf(hidden, "session")),
			Hint: "INFORMATION_SCHEMA.PROCESSLIST shows only this connection's own thread to an " +
				"account without the PROCESS privilege — `GRANT PROCESS ON *.*` to see the rest",
		})
	}
	return t, nil
}

// mostListed is the most one call lists, the bound of each listing's limit.
const mostListed = 1000

// cutAtLimit cuts a listing back to the bound it was asked for. The queries
// ask one row past it, which is what tells a listing that ends on its bound
// from one that was cut off — the difference between "that is all of them" and
// "there are more" cannot be guessed from a count. A listing that quietly
// ended at its bound reads exactly like a server with that many databases, or
// tables, or sessions on it, which is the answer an agent would act on.
//
// It also stamps the Total: of the rows, where they are all there are, and none
// where the list goes on, since a Total of the rows sent would say it does not.
// The sentence of the warning is for a person. A program is told by More
// (view.Table.More), and the key that asks for more rows goes by it.
//
// say is false where the cut is the point: the overview's ten largest
// databases are ten on purpose, and a warning or More there would send its
// reader to a `limit` the overview does not take.
func cutAtLimit(t view.Table, limit int, noun string, say bool, sf plugin.Surface) view.Table {
	if len(t.Rows) <= limit {
		t.Total = len(t.Rows)
		return t
	}
	// The values with the rows they stand beside, or the one past the bound
	// would be a value with no row, which a program reads as the last row's.
	t.Rows = t.Rows[:limit]
	if len(t.Values) > limit {
		t.Values = t.Values[:limit]
	}
	if say {
		t.More = true
		hint := "raise " + sf.InputName("limit") + ", up to " + strconv.Itoa(mostListed)
		if limit >= mostListed {
			hint = strconv.Itoa(mostListed) + " is the most one call lists"
		}
		t.Warnings = append(t.Warnings, view.Error{
			Code:    engine.NS + ".list.partial",
			Message: "stopped at " + format.CountOf(limit, noun) + "; there are more",
			Hint:    hint,
		})
	}
	return t
}

// hiddenSessions reports how many of the server's connections this account
// was not allowed to see, or 0 when it can see them all.
//
// **INFORMATION_SCHEMA.PROCESSLIST is silently narrowed to this
// connection's own thread when the account lacks PROCESS**, which an
// application credential handed to rta generally does. There is no error and
// no marker: the listing simply comes back short, and leaves that thread out,
// so a server with fifty stuck sessions answered that none is active, on the
// screen somebody opened because something is stuck.
//
// Threads_connected is a global status variable any account may read, and it
// counts every connection the server holds. The gap between it and what the
// listing shows is therefore *measured*, rather than inferred from SHOW
// GRANTS — which roles make unreliable, since a privilege arriving through
// one is not expanded there.
//
// Either read failing gives 0: this explains a result already in hand, and a
// caveat that cannot be computed must not turn a working capability into an
// error.
func hiddenSessions(ctx context.Context, db *sql.DB) int {
	var visible int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM INFORMATION_SCHEMA.PROCESSLIST`).Scan(&visible); err != nil {
		return 0
	}
	var name string
	var connected int
	if err := db.QueryRowContext(ctx,
		`SHOW STATUS LIKE 'Threads_connected'`).Scan(&name, &connected); err != nil {
		return 0
	}
	// A connection can open or close between the two reads, so a gap of one
	// is noise rather than a finding. Reporting that would put a warning on
	// a busy server every time, which is how people learn to scroll past
	// warnings.
	if gap := connected - visible; gap > 1 {
		return gap
	}
	return 0
}

// statementWidth is how much of a running statement is shown. Enough to
// recognise which query this is, short of pasting a whole application's
// generated SQL into a terminal.
const statementWidth = 120

// truncateStatement also collapses whitespace, because a statement written
// across twelve lines in application source arrives with all of them and
// turns one table row into a page.
//
// Cut between characters: the width is bytes, and a cut at a byte offset
// ended halfway through an accented letter or an emoji, which is no longer
// valid UTF-8 and drew as a replacement glyph that was never in the statement.
func truncateStatement(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	head, rest := format.Head(s, statementWidth)
	if rest == 0 {
		return s
	}
	return head + "…"
}
