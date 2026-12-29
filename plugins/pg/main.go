// Command rta-plugin-pg is the first external rta plugin.
//
// It exists to prove the contract rather than to be a database client: if the
// declaration model survives a plugin that needs a connection, a credential,
// operator-supplied configuration, arbitrary result shapes and a dozen
// distinct failure modes, it survives anything.
//
// Build it and put it on your $PATH as `rta-plugin-pg`. Note the cd: this is
// its own module (that is the point — it consumes the SDK the way a stranger
// does), so `go build ./plugins/pg` from the repository root fails with
// "main module does not contain package", which is what the first person to
// follow these instructions hit.
//
//	cd plugins/pg && go build -o ~/.local/bin/rta-plugin-pg .
//
// Then state the connection once, in rta's config, under the artifact's own
// section — `rta explain pg.status` prints the exact heading including the
// digest:
//
//	plugins:
//	  pg@<digest>:
//	    host: db.internal
//	    database: app
//
// and export RTA_PG_PASSWORD. After that `rta pg status` is the whole command,
// and `rta pg overview --detail` is the one worth reaching for first: status,
// replication, cache hit ratio, largest tables and current activity in one
// screen, through one connection. It stays off the automatic dashboard on
// purpose — every capability here reaches off the box, and an unattended
// timer opening a real connection every few seconds is a cost nothing here
// may decide on its own. Put it there yourself once you have looked:
//
//	dashboard:
//	  tiles:
//	    - id: pg.overview
//
// A server that asks for a client certificate (pg_hba.conf's `clientcert`) is
// reached with `cert-file` and `key-file`, and one whose certificate a CA of its
// own issued with `ca-file`. Those are the files used and the only ones:
// nothing is looked up under `~/.postgresql`, where libpq looks unasked and
// pgx and libpq find different files, so that a pre-flight could pass on one
// pair and the pg_dump behind it connect with another, or none. `ssl-home` asks
// for libpq's search by name; rta then does it once and hands the driver and
// every tool the same paths. The trade is that a file you did not name is a
// file that can change what a connection proves — a `root.crt` there turns
// `tls: require` into a verifying one, a `postgresql.crt` presents a
// certificate to every server — and a revocation list there is refused, since
// the driver has no way to read one and a tool that did would refuse a
// connection the pre-flight had made, so nothing could honour it.
//
// Through `kubectl port-forward`, leave TLS off, which is what the host does
// for a forward. PostgreSQL TLS kills a forward on the first clean disconnect
// — the trailing close_notify reaches a socket PostgreSQL has already closed,
// kubectl reads the reset as `lost connection to pod`, and exits.
// `psql "sslmode=require"` does it too, so it is the transport rather than
// this plugin, and nothing is lost by turning it off: that hop is already
// inside the API server's TLS.
//
// A server that insists on TLS is the exception, and a CA (`ca-file`) or a
// name to check (`tls-server-name`) in the profile turns it on over the
// forward, at verify-full, with the certificate checked for that name: a
// forward ends at 127.0.0.1, which a service's certificate does not name. A
// call that makes one connection (a query, a status) is fine; a dump or a
// restore connects twice, and a kube: forward does not survive the first.

package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/view"
)

func main() { sdk.Serve(Plugin()) }

// withConn is the shape every capability here has: connect, or return the
// classified error; run; close.
func withConn(ctx context.Context, req plugin.Request,
	fn func(context.Context, *pgx.Conn) (view.View, error)) (view.View, error) {
	conn, verr := connect(ctx, req)
	if verr != nil {
		return nil, verr
	}
	defer func() { _ = conn.Close(ctx) }()
	return fn(ctx, conn)
}

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	// Every capability here reaches off the box, so none of them belong on the
	// dashboard, which runs Read capabilities unasked every few seconds. That
	// is not what Safety expresses: the question is not whether the caller may
	// run it but whether the host may run it without being asked.
	//
	// pg.overview included, on purpose, despite existing so an operator has
	// something worth glancing at: what makes a glance safe on the automatic
	// timer is that nothing about it costs anything off the box, and every
	// capability here fails that by one call. An operator who has examined
	// their own connection and decided it is fine to poll can still put it on
	// their dashboard explicitly — `dashboard.tiles` runs whatever is named
	// there regardless of NoPreview, because naming a capability in a config
	// file is the asking (pkg/plugin's own doc for the field says so). What
	// this refuses is the guess: rta choosing, on its own, to open a
	// connection every five seconds to a database it was never told it may
	// poll — and a database reached through a `kubectl port-forward` under
	// TLS is not a hypothetical cost; it was measured killing the
	// forward on every clean disconnect.
	c.NoPreview = true
	return c
}

// statusView answers "can I reach it, as whom, and what is it" — pg.status,
// with where the server's WAL stands as its last line when that can be read.
//
// **The position is a bonus on a call whose job is to say the server answers,
// and it never costs that answer.** It is left out, with no warning and no
// error row, on a server older than the 14 that pg.replication.status refuses, on a
// role the server refuses the functions to, and on a standby that has neither
// received nor replayed anything; a connection that fails here has already
// failed the query above, and says so there. A line that sometimes appears
// would be a reason to ask why it is missing, and the answer — this server
// cannot say — is not something this call was asked.
func statusView(ctx context.Context, conn querier, req plugin.Request) (view.View, error) {
	kv, err := serverStatus(ctx, conn, req)
	if err != nil {
		return nil, err
	}
	if f, err := readPosition(ctx, conn); err == nil {
		if line := positionText(f); line != "" {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "WAL position", Value: line})
		}
	}
	return kv, nil
}

// serverStatus is the part of the status every caller wants. The detailed
// overview takes this and not statusView because the replication section it
// carries next opens with the same position, with the standby's timeline and
// upstream beside it, and a page that said it twice would be one the reader
// checks for a difference.
func serverStatus(ctx context.Context, conn querier, req plugin.Request) (view.KeyValue, error) {
	// server, not version: this is PostgreSQL's own banner, and the package
	// now has a `version` of its own that this would shadow.
	var server, db, user, size string
	// pg_size_pretty rather than a raw count. Every producer formats its own
	// numbers — view.ColumnKind aligns and does not render — so the only
	// question is whose vocabulary, and PostgreSQL's own is the one an
	// operator already reads in psql. pkg/format is the answer when the
	// number does not come from a server that can name it.
	err := conn.QueryRow(ctx,
		`select version(), current_database(), current_user,
		        pg_size_pretty(pg_database_size(current_database()))`).
		Scan(&server, &db, &user, &size)
	if err != nil {
		return view.KeyValue{}, classify(err, req)
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "server", Value: server},
		{Key: "database", Value: plugin.ListedName(db), Status: view.GradePlain},
		{Key: "connected as", Value: plugin.ListedName(user), Status: view.GradePlain},
		{Key: "size", Value: size},
	}}, nil
}

// mostListed is the most one call lists, the bound of each listing's limit.
const mostListed = 1000

// listed reads a listing's rows and cuts them back to the bound it was asked
// for. The queries ask one row past it, which is what tells a listing that
// ends on its bound from one that was cut off — the difference between "that
// is all of them" and "there are more" cannot be guessed from a count. A
// listing that quietly ended at its bound reads exactly like a database with
// that many tables in it, which is the answer an agent would act on.
//
// The sentence is for a person. A program is told by More (view.Table.More), the
// query having read one row past the bound and counted no further, and the key
// that asks for more rows goes by it.
//
// say is false where the cut is the point: the overview's five largest tables
// are five on purpose, and a warning or More there would send its reader to a
// `limit` the overview does not take.
func listed(rows pgx.Rows, limit int, noun string, say bool, sf plugin.Surface) (view.Table, error) {
	t, err := rowsToTable(rows, limit+1)
	if err != nil {
		return t, err
	}
	if len(t.Rows) > limit {
		t.Rows = t.Rows[:limit]
		if say {
			t.More = true
			hint := "raise " + sf.InputName("limit") + ", up to " + strconv.Itoa(mostListed)
			if limit >= mostListed {
				hint = strconv.Itoa(mostListed) + " is the most one call lists"
			}
			t.Warnings = append(t.Warnings, view.Error{
				Code:    "pg.list.partial",
				Message: "stopped at " + format.CountOf(limit, noun) + "; there are more",
				Hint:    hint,
			})
		}
	}
	return t, nil
}

// typed fills t's values by the kind of each column, once its columns are
// declared, rebuilding every row through Table.Add: a size is the byte count
// the query returned, shown as rta shows one, a duration the seconds it did, a
// status is graded, and a name is drawn as a list draws one and valued
// as the name itself (names.go). A cell the server left empty — a NULL — has
// no value, rather than reading as zero to a program, and a NULL name stays an
// empty cell rather than the pair of quotes a name written as nothing draws.
//
// A count is left to rta, which values one written as a number from its text.
// A status is graded here (statusWord): "idle", "idle in transaction" and "idle
// in transaction (aborted)" all lead with the same word and do not stand the
// same.
func typed(t *view.Table) {
	rows := t.Rows
	t.Rows, t.Values = nil, nil
	for _, row := range rows {
		cells := make([]view.Cell, len(row))
		for i, text := range row {
			cells[i] = typedCell(t.Columns[i].Kind, text)
		}
		t.Add(cells...)
	}
}

func typedCell(kind view.ColumnKind, text string) view.Cell {
	switch kind {
	case view.KindBytes:
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return view.Bytes(n)
		}
	case view.KindStatus:
		return view.Status(text, statusWord(text))
	case view.KindName:
		if text != "" {
			return view.Name(text)
		}
	case view.KindDuration:
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			d := time.Duration(n) * time.Second
			return view.Duration(format.Duration(d), d)
		}
	}
	return view.Plain(text)
}

// statusWord is how a status the server words as it likes stands. A transaction
// that failed and was left open is worth a look, and a fast-path call is a
// session at work, as "active" is. An idle session and a wait grade nothing by
// themselves: how long one has lasted is what does, and pg.overview says it.
func statusWord(text string) view.Grade {
	switch text {
	case "idle in transaction (aborted)":
		return view.GradeWarn
	case "fastpath function call":
		return view.GradeOK
	}
	return view.GradeOf(text)
}

// tableListSQL is every table with an estimate of its rows and its size on disk.
//
// **n_live_tup alone answers 0 for a table full of rows.** It counts what this
// server saw written since its counters began, and those begin again at zero
// after a crash, after pg_stat_reset, after an upgrade, and on a standby, which
// replays writes and never counts them: there every table of the database read
// "0 rows". reltuples is the catalogue's own estimate and outlives all four. So
// the counter is taken where a vacuum or an analyze has set it here, and
// otherwise the larger of the two, reltuples being the older one where rows
// arrived since.
//
// Where neither knows, on a table that has pages, the cell is left empty: 0
// would be a statement about it. It is empty for a partitioned table as well,
// which holds no rows of its own: its partitions are listed with theirs.
const tableListSQL = `
	select s.schemaname, s.relname,
	       case
	         when c.relkind = 'p' then null
	         when coalesce(s.last_vacuum, s.last_autovacuum, s.last_analyze, s.last_autoanalyze) is not null
	           then s.n_live_tup
	         when c.reltuples <= 0 and s.n_live_tup = 0 and s.n_tup_ins = 0 and pg_relation_size(s.relid) > 0
	           then null
	         else greatest(s.n_live_tup, c.reltuples::bigint)
	       end,
	       case when c.relkind <> 'p' then pg_total_relation_size(s.relid) end
	from pg_stat_user_tables s join pg_class c on c.oid = s.relid
	where ($1 = '' or s.schemaname = $1)
	order by pg_total_relation_size(s.relid) desc
	limit $2`

// tableListView lists tables with their row estimates and sizes — pg.table.list
// and a "largest tables" section of pg.overview at a tighter limit, which is
// why say is a parameter: see listed.
func tableListView(ctx context.Context, conn querier, req plugin.Request, say bool) (view.View, error) {
	// The raw count, which typed shows as rta shows a size and carries as the
	// size's value; pg_size_pretty's "16 kB" was one more spelling of a size
	// beside rta's own, and a program reading it had a string to parse.
	rows, err := conn.Query(ctx, tableListSQL, req.String("schema"), req.Int("limit")+1)
	if err != nil {
		return nil, classify(err, req)
	}
	defer rows.Close()
	t, err := listed(rows, req.Int("limit"), "table", say, req.Surface())
	if err != nil {
		return nil, classify(err, req)
	}
	// No rows under a schema nobody has is not "no tables": an empty listing
	// for a misspelt schema reads as a schema with nothing in it, and sends
	// somebody looking for a permissions problem that is not there.
	if schema := strings.TrimSpace(req.String("schema")); len(t.Rows) == 0 && schema != "" {
		rows.Close()
		if verr := unknownSchema(ctx, conn, req, schema); verr != nil {
			return nil, verr
		}
	}
	inSchema := view.Column{Name: "Schema", Kind: view.KindName}
	if strings.TrimSpace(req.String("schema")) != "" {
		inSchema.Priority = 1
	}
	t.Columns = []view.Column{
		inSchema, {Name: "Table", Kind: view.KindName, Role: view.RoleTitle},
		{Name: "Rows", Kind: view.KindNumber},
		{Name: "Size", Kind: view.KindBytes},
	}
	typed(&t)
	t.Empty = "no tables"
	if schema := strings.TrimSpace(req.String("schema")); schema != "" {
		t.Empty += " in " + plugin.ListedName(schema)
	}
	return t, nil
}

// tablesSection is the overview's list of tables, which a key on its rows names.
const tablesSection = "tables"

// describeRow is the key on a table's row, in the listing and in the overview's: what the
// table is made of. Not its rows, which pg.table.rows refuses to shorten and so refuses for
// most of what is on a list of the largest tables.
func describeRow(section string) plugin.Action {
	return plugin.Action{Key: "enter", Label: "show", Target: "pg.schema", Source: plugin.ActionRow,
		Bare: true, Section: section}
}

// databaseListSQL asks a size only of a database this role may measure, by the
// two rights pg_database_size itself checks. It raises an error for any other,
// so one database closed to the role refused the whole list, and a managed
// server always has one: the provider's own.
const databaseListSQL = `
	select datname,
	       case when has_database_privilege(oid, 'CONNECT')
	              or pg_has_role(current_user, 'pg_read_all_stats', 'USAGE')
	            then pg_database_size(oid) end as size,
	       pg_get_userbyid(datdba)
	from pg_database
	where not datistemplate
	order by size desc nulls last, datname
	limit $1`

// databaseListView lists databases on this server, with their sizes.
func databaseListView(ctx context.Context, conn querier, req plugin.Request) (view.View, error) {
	rows, err := conn.Query(ctx, databaseListSQL, req.Int("limit")+1)
	if err != nil {
		return nil, classify(err, req)
	}
	defer rows.Close()
	t, err := listed(rows, req.Int("limit"), "database", true, req.Surface())
	if err != nil {
		return nil, classify(err, req)
	}
	t.Columns = []view.Column{
		{Name: "Database", Kind: view.KindName}, {Name: "Size", Kind: view.KindBytes}, {Name: "Owner", Kind: view.KindName},
	}
	typed(&t)
	t.Empty = "no databases"
	return t, nil
}

// activitySQL is what every other session of this database is doing right now.
//
// Excludes this call's own backend. Every query against pg_stat_activity
// sees itself mid-execution — psql does too — but here it is not a person
// reading a live terminal, it is a fixed capability whose whole contract is
// "what is running", and its own introspection query showing up as the
// newest active row on every single call is not a session an operator asked
// to see.
//
// It has the text of each statement, which is what makes pg.activity Write
// (overviewActivitySQL, which is Read, says why).
//
// **A session this role may not see into is said so, not reported as
// zero seconds.** pg_stat_activity restricts query_start, state and
// wait_event to sessions the caller owns, unless the role holds
// pg_read_all_stats or better — which an application credential handed
// to rta will not. Wrapping the duration in coalesce(..., 0) turned a
// session stuck in a lock wait for six hours into `Seconds: 0` beside a
// blank State: a row that reads as a query which started this instant,
// on the screen somebody opened to find what is stuck.
//
// The duration is now left NULL, which renders as an empty cell — "absent
// rather than a value", the rule conn.go's cell already states — and
// State carries the reason, since it is the column PostgreSQL blanks for
// exactly the same reason and has room for a word.
const activitySQL = `
	select pid, usename, application_name,
	       coalesce(state, '` + hiddenSession + `'),
	       extract(epoch from now() - query_start)::int,
	       ` + connectedText + `,
	       left(coalesce(query, ''), 80)
	from pg_stat_activity
	where datname = current_database() and pid <> pg_backend_pid()
	order by query_start nulls last
	limit $1`

func activityView(ctx context.Context, conn querier, req plugin.Request) (view.View, error) {
	rows, err := conn.Query(ctx, activitySQL, req.Int("limit")+1)
	if err != nil {
		return nil, classify(err, req)
	}
	defer rows.Close()
	t, err := listed(rows, req.Int("limit"), "session", true, req.Surface())
	if err != nil {
		return nil, classify(err, req)
	}
	// The process id is the one name a session has, and declares nothing: as an
	// id it would be given up before a state is cut, and it is what
	// pg_terminate_backend takes. The query heads nothing either: a pool's idle
	// sessions all ran COMMIT last, and one this role may not see into reads
	// "<insufficient privilege>", beside which who runs it is all there is to
	// know. So a short line gives up the application, and before it the moment
	// the session connected: that is there for a key to hand over with the
	// process id (session.go), which it does from a row that does not draw it.
	t.Columns = []view.Column{
		{Name: "PID", Kind: view.KindNumber}, {Name: "User", Kind: view.KindName},
		{Name: "Application", Priority: 1}, {Name: "State", Kind: view.KindStatus},
		{Name: "Seconds", Kind: view.KindNumber},
		{Name: "Connected", Kind: view.KindTimestamp, Priority: 2}, {Name: "Query"},
	}
	typed(&t)
	t.Empty = "no other sessions"
	return t, nil
}

// version is what this build claims to be, stamped by whatever built it:
// `-X main.version=`, which is the Makefile's flag and GoReleaser's own
// default. A build nobody stamped says "dev" rather than claiming a release
// number that was never cut — an index entry carries this verbatim, and a
// version is a fact about a release, not about the source it came from.
var version = "dev"

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "pg",
		Summary: "PostgreSQL: connection health, replication, schema, rows and activity",
		Version: version,
		Runs:    []plugin.Program{{Name: "pg_dump"}, {Name: "pg_restore"}, {Name: "psql"}},
		// libpq's own words for them, until the settings of a connection were
		// the ones every plugin has.
		Renamed: map[string]string{"sslmode": "tls", "sslrootcert": "ca-file", "sslcert": "cert-file", "sslkey": "key-file"},
		Capabilities: []plugin.Capability{
			cap(plugin.Capability{
				ID:         "pg.status",
				Title:      "Connection",
				Summary:    "Whether the database answers, and what it is",
				Keywords:   []string{"ping", "alive", "version", "connection"},
				Safety:     plugin.Read,
				Idempotent: true,
				Description: "The first thing to run. Answers \"can I reach it, as whom, and " +
					"what is it\" in one call, and every way of failing that question has its " +
					"own error code and a hint naming the next thing to try. Ends with where the " +
					"server's WAL stands, as the server writes it: a primary's write position with " +
					"its timeline and WAL file, a standby's received and replayed positions. That " +
					"line is left out, without an error, on a server older than PostgreSQL 14, for " +
					"a role the server will not answer it to, and for a standby that has received " +
					"and replayed nothing yet; `pg.replication.status` has every standby's positions and lags.",
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
						return statusView(ctx, conn, req)
					})
				},
			}),

			cap(plugin.Capability{
				ID:       "pg.table.list",
				Title:    "Tables",
				Summary:  "List tables with their row estimates and sizes",
				Keywords: []string{"relations", "disk", "space", "bloat"},
				Description: "Rows is an estimate, PostgreSQL's own: what a vacuum or an analyze counted, and " +
					"what was written since. It is empty for a table nothing has counted yet, and for a " +
					"partitioned table, whose rows and size are those of its partitions, listed beside it. " +
					"Size takes in the indexes and what is stored out of line.",
				Examples: []plugin.Example{
					{Title: "the tables of one schema", Inputs: map[string]any{"schema": "public", "limit": 20}},
				},
				Safety:     plugin.Read,
				Idempotent: true,
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
						return tableListView(ctx, conn, req, true)
					})
				},
				Actions: []plugin.Action{describeRow("")},
			},
				plugin.Field{Name: "schema", Short: "s", Type: plugin.String, Config: "schema", Default: "",
					Help: "only this schema; empty means all"},
				plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "table.list.limit", Default: 50, Min: 1, Max: mostListed,
					Help: "how many tables to show"}),

			cap(plugin.Capability{
				ID:       "pg.query",
				Summary:  "Run a read-only query",
				Keywords: []string{"sql", "select", "statement", "rows"},
				Examples: []plugin.Example{
					{Title: "count the rows of a table", Inputs: map[string]any{"sql": "select count(*) from orders"}},
					{Title: "the latest rows of a table", Inputs: map[string]any{"sql": "select * from orders order by created_at desc", "limit": 20}},
				},
				// **Write, because it returns rows.** It was Read, on the
				// reasoning that a READ ONLY transaction mutates nothing —
				// true, and the wrong axis, the one the safety model opens by
				// rejecting. From the user: *"almost every table could store
				// sensitive data in a db, not only user table"*. Once that is
				// taken seriously there is no table this may read by default,
				// because there is no table known to be safe: orders carry
				// addresses, events carry payloads, logs carry tokens.
				//
				// What it buys is a read tier that means something. With no
				// grant an agent gets this plugin's description of the
				// database — what server it is, what is in it, what shape it
				// has, what is stuck — and no value stored in it. A grant is
				// where rows live. That sentence was not true before and the
				// description claimed it anyway.
				Safety:     plugin.Write,
				Idempotent: true,
				Description: "Runs one statement inside a READ ONLY transaction, so the server refuses any " +
					"that would write to a table — including the ones that do not look like " +
					"writes, such as a SELECT over a data-modifying CTE. PostgreSQL enforces that; rta " +
					"reads the statement's first word alone, and refuses one that does not begin with " +
					"SELECT, WITH, TABLE, VALUES, SHOW or EXPLAIN: a COPY can write a file on the server or " +
					"start a program there, and a DO block can do the same, in a transaction that reads only.\n\n" +
					"A statement may run over several lines, with its comments. A semicolon and a line " +
					"break after it change nothing, and a second statement behind it is refused.\n\n" +
					"A statement that calls `pg_terminate_backend` or `pg_cancel_backend` by its name is refused too: " +
					"`pg.session.end` and `pg.session.cancel` do that, to one session, and say whose it is.\n\n" +
					"The rest is the role's: a SELECT can call any function the role was given, one of its own that " +
					"ends a session among them, or for a superuser one that reaches the server's own files. So connect " +
					"as a role that only reads.\n\n" +
					"**Classified write for what it discloses, not what it changes.** It returns rows, " +
					"and there is no table it may read by default because there is no table known to " +
					"be safe — orders carry addresses, events carry payloads, application logs carry " +
					"tokens. So it needs a grant a person issued, which " +
					"is the operator saying that this agent may read this database's contents; the read " +
					"tier below it describes the database and hands back nothing stored in it. Where the " +
					"connection is a named profile, every call in this namespace needs one, the read " +
					"tier included.",
				Agent: "Runs one SQL statement that reads, in a READ ONLY transaction: it begins with SELECT, " +
					"WITH, TABLE, VALUES, SHOW or EXPLAIN, and any other is refused. Returns the rows as a table, up to `limit` rows " +
					"(default 200, at most 10000); a larger result, or one over the size bound, is refused " +
					"rather than shortened, so add a LIMIT or select fewer columns; an answer too big for one tool " +
					"result is cut to its first rows, with the true total and a warning. It returns what the " +
					"database stores, so it needs a grant from the operator.",
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					if verr := checkStatement(req); verr != nil {
						return nil, verr
					}
					return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
						var out view.View
						err := readOnly(ctx, conn, func(tx pgx.Tx) error {
							rows, err := tx.Query(ctx, req.String("sql"), asPsql)
							if err != nil {
								return err
							}
							defer rows.Close()
							t, err := rowsToTable(rows, req.Int("limit"))
							if errors.Is(err, ErrTooManyRows) {
								return view.Errorf("pg.query.toomany",
									"the query returned more than %s", format.CountOf(req.Int("limit"), "row")).
									WithHint("add a LIMIT to the query, or raise " + req.Surface().InputName("limit") + " — refused rather " +
										"than shortened, because a truncated result set is a different " +
										"answer wearing the right shape")
							}
							if errors.Is(err, ErrTooLarge) {
								return view.Errorf("pg.query.toolarge",
									"the query returned more than %s", format.Bytes(maxBytes)).
									WithHint("select fewer columns, or fewer rows — a row bound is not a " +
										"size bound, and one wide text column is usually what " +
										"does this").WithInput("sql")
							}
							if err != nil {
								return err
							}
							out = t
							return nil
						})
						if err != nil {
							return nil, statementInput(classify(err, req), err)
						}
						return out, nil
					})
				},
			},
				// Piped, since a statement is kept in a file or written by a
				// program as often as it is typed. The text goes to the server as
				// it came, in the message that takes one statement: PostgreSQL
				// reads past its comments and what `echo` ends it with, as
				// checkStatement does, and refuses a second statement, so what a
				// pipe gives runs under the same rule as what a person typed.
				plugin.Field{Name: "sql", Type: plugin.Text, Positional: true, Piped: true,
					Help: "the query to run, one statement a call"},
				// **The one result set in this plugin whose size the caller
				// decides.** Every other listing here declares a limit and
				// applies it in SQL; this one is the caller's own text, and
				// without a bound `select * from users` streamed every row into
				// a slice in the plugin, through the host, and at a model's
				// context — an unbounded allocation driven by an argument, and
				// a bulk read of a table nobody consented to row by row.
				plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "query.limit", Default: 200, Min: 1, Max: 10000,
					Help: "maximum rows to return; a larger result set is refused, not shortened"}),

			cap(plugin.Capability{
				ID:       "pg.schema",
				Summary:  "Describe a schema's tables, columns and keys — no values",
				Keywords: []string{"ddl", "structure", "erd", "indexes"},
				Examples: []plugin.Example{
					{Title: "the tables of one schema", Inputs: map[string]any{"schema": "billing"}},
					{Title: "one table of it", Inputs: map[string]any{"schema": "billing", "table": "orders"}},
				},
				Safety:     plugin.Read,
				Idempotent: true,
				Description: "The shape of a schema in one call: tables, columns, types, nullability, " +
					"primary and unique keys, foreign keys and plain indexes, written the way pg_dump " +
					"writes them.\n\n" +
					"**Zero rows is not zero values, and the difference is where a schema leaks.** A " +
					"default can be an API key, a check constraint can enumerate customer tiers, and a " +
					"view or function body carries whatever WHERE clause and connection string somebody " +
					"wrote in it. So one mechanical rule decides what crosses: an expression is a place " +
					"a value can hide, and no expression crosses. No scanning for what looks sensitive, " +
					"which is the game nobody wins — the same reason pg.query leaves a write to the server " +
					"to refuse, and looks for none in the SQL.\n\n" +
					"What that costs is stated in the output rather than left to be discovered: this is " +
					"a description, not a restorable dump, everything omitted is counted in the header, " +
					"and `pg_dump --schema-only` is named for the person who needs the rest. Ungated " +
					"because anyone holding pg.query can already read information_schema.columns, so " +
					"refusing it would be theatre; what it changes is the record, one ledger line " +
					"instead of a dozen catalogue queries nobody will reconstruct.",
				Agent: "Describes one schema's tables: columns, types, nullability, primary and unique keys, " +
					"foreign keys and plain indexes, as pg_dump writes them. No expression crosses (defaults, " +
					"check constraints, view and function bodies are left out and counted in the header), so " +
					"this shows the shape and no stored value, and it is not a restorable dump. `schema` " +
					"defaults to public; `table` describes one table of it; `limit` bounds how many tables are " +
					"described (default 100).",
				Run: runSchema,
			},
				// The table by its place and the schema as a flag, as the scope and the
				// record of every listing are: a row of pg.table.list fills the one by its
				// place, and the other has a Config key, which an input given by its place
				// cannot carry and which is all a fence (only: schema:) has to hold. The
				// schema was the one given by its place, and a profile fenced to one schema
				// described any other.
				plugin.Field{Name: "table", Type: plugin.String, Positional: true, Default: "",
					Help: "describe only this table"},
				plugin.Field{Name: "schema", Short: "s", Type: plugin.String, Config: "schema", Default: "",
					Help: "schema to describe; empty means public"},
				plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "schema.limit", Default: 100, Min: 1, Max: maxSchemaTables,
					Help: "how many tables to describe"}),

			cap(plugin.Capability{
				ID:       "pg.table.rows",
				Summary:  "Read every row of one named table",
				Keywords: []string{"export", "copy", "csv"},
				Examples: []plugin.Example{
					{Title: "two columns of the first hundred rows", Inputs: map[string]any{"table": "public.orders", "select": []string{"id", "status"}, "limit": 100}},
				},
				// Write, and nothing here mutates: the transaction is READ
				// ONLY and the server enforces it. The class is about
				// disclosure, exactly as kv.get is read — and it is
				// what keeps the read-only MCP tier coherent, since without
				// a grant this plugin answers about health, shape and
				// activity and hands over no bulk rows.
				//
				// **A capability whose blast radius cannot be named in a grant
				// does not belong on the agent surface** — which is why
				// keys.backup and kv.copy refuse MCP outright, and why there is
				// no whole-database dump here: its single authorized use would
				// be "everything". One table has a radius a person can consent
				// to, so a grant (`grant.allow`, for `pg.table.rows` and
				// `public.orders`) authorizes that relation and nothing beside
				// it.
				//
				// That is not a claim the named table is the harmless one.
				// Almost any table holds something you would not hand over, so
				// the per-table scope is not sorting tables into safe and
				// unsafe. It exists because "this one, now, for the next
				// fifteen minutes" is the only thing a person can meaningfully
				// consent to about a database, and the mechanism's job is to
				// make sure that is the only table that moves.
				//
				// The grant gate matches the name byte-for-byte against the
				// scope a person wrote, before anything looks in the
				// catalogue, so a bare name would let one unexpired grant
				// follow whichever schema resolved first — drop public.orders,
				// create archive.orders, and the same grant reads a different
				// table. `select` is the caller minimising its own ask, not a
				// control the operator holds, since a grant names a record and
				// has no way to say "orders but not the email column".
				Safety:     plugin.Write,
				NeedsGrant: true,
				Scope:      "table",
				Idempotent: true,
				Description: "One table, named in the grant: a grant authorizes that relation and " +
					"nothing beside it, which is why there is no whole-database dump here — its single " +
					"authorized use would be \"everything\".\n\n" +
					"Over MCP the name must be qualified as schema.table: a grant is matched against it " +
					"byte-for-byte, so a bare name would follow whichever schema resolved first. A " +
					"person at a terminal keeps the short form.\n\n" +
					"Bounded on rows and on bytes, and over either bound it is refused rather than " +
					"shortened: a truncated table is a different answer wearing the right shape. Ordered " +
					"by primary key where there is one, so the first thousand rows are the same thousand " +
					"next time. `select` narrows what is read and can never widen it.",
				Agent: "Reads the rows of one table, in a READ ONLY transaction. `table` must be written " +
					"schema.table: the grant matches that name exactly, and the grant must name this table. " +
					"`select` narrows what is read and never widens it. Ordered by primary key when there is " +
					"one. At most `limit` rows (default 1000); a larger table, or one over the size bound, is " +
					"refused rather than shortened.",
				Run: runTableRows,
			},
				// No Config key, deliberately: a Scope input that config can
				// fill is checked as the empty scope when the caller omits it
				// and then runs against the configured value, so the string a
				// person granted and the object read would not be the same
				// string.
				plugin.Field{Name: "table", Type: plugin.String, Positional: true, Required: true,
					Help: "table to read, as schema.table (required over MCP; bare names are resolved for a person)"},
				// Named for the SELECT list it narrows, and not "columns", the word
				// for choosing which columns of a result are drawn: this one
				// changes what is read from the server, which the other never
				// does, and the two are kept apart so neither is taken for the
				// other.
				plugin.Field{Name: "select", Type: plugin.StringSlice,
					Help: "read only these columns; empty means all"},
				plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "table.rows.limit", Default: 1000, Min: 1, Max: maxTableRows,
					Help: "maximum rows to return; a larger table is refused, not shortened"}),

			cap(plugin.Capability{
				ID:        "pg.dump",
				HumanOnly: true,
				Summary:   "Back up the whole database to a file, for a person at a terminal",
				Keywords:  []string{"backup", "pgdump", "export", "snapshot"},
				Examples: []plugin.Example{
					{Title: "a parallel directory-format backup", Inputs: map[string]any{"format": "directory", "jobs": 4}},
				},
				Safety: plugin.Write,
				// Not idempotent, and the reason is the guarantee: running it
				// twice at the same --out refuses rather than overwriting.
				Idempotent: false,
				Description: "The whole database as a file you can restore. **Refuses MCP outright " +
					"rather than asking for a grant**, which is the same line keys.backup and kv.copy " +
					"draw: every control in rta bounds a call by what it names, and a full dump's one " +
					"authorized use is everything, so a grant covering it would be a rubber stamp with " +
					"an expiry date rather than consent. An agent that needs rows asks for pg.table.rows " +
					"and a person names the table in the grant.\n\n" +
					"Runs `pg_dump` rather than reimplementing it: a restorable dump has to get " +
					"sequences, extensions, ownership, row-level security and COPY escaping right, " +
					"and a file that will not restore is worse than no capability at all. The " +
					"password reaches it through the child's environment, never through argv, which " +
					"`ps` shows to everyone on the machine. Created with O_EXCL at 0600, so an " +
					"existing file is never written over; a failed run takes its half-written file " +
					"with it, because a partial dump is the one that gets restored six months " +
					"later.\n\n" +
					"The receipt says the file is unencrypted, names the restore command, states " +
					"which consistency guarantee it had, and reports whether the source was a " +
					"primary or a replica — a standby dump is only as current as its replay lag, " +
					"and a standby can cancel a long dump to keep up (that refusal names " +
					"hot_standby_feedback).\n\n" +
					"**For a big database, a `format` of directory with `jobs` set to N** dumps N tables at once, " +
					"measured at 7x on 834 MB. It stays consistent: the leader exports its snapshot " +
					"and every worker joins it. `pg_dump --no-synchronized-snapshots` is never run, not " +
					"even as a fallback — it turns a parallel dump into unrelated reads at different " +
					"times, producing a file that restores without complaint into a state the " +
					"database was never in. `jobs` where it cannot work is refused by name rather " +
					"than by changing the format under you, and carries into the printed " +
					"`pg_restore` command. The bytes never pass through rta: the destination " +
					"descriptor is handed to pg_dump directly.",
				Run: runFullDump,
			},
				// Local for the usual reason — a destination is a destination —
				// and so a caller can never choose which file on the host is
				// written. Belt and braces beside the MCP refusal, since the
				// two protect against different mistakes: the refusal is this
				// capability's, and Local is the contract's.
				plugin.Field{Name: "out", Short: "f", Type: plugin.Path, Local: true,
					Help: "file to write; refused if it already exists"},
				plugin.Field{Name: "format", Short: "F", Type: plugin.String, Config: "dump.format", Default: "plain",
					Options: []string{"plain", "custom", "directory"},
					Help: "plain is SQL for psql; custom is one compressed file for pg_restore; " +
						"directory is one compressed file per table, and the only one `jobs` can use"},
				plugin.Field{Name: "jobs", Short: "j", Type: plugin.Int, Config: "jobs", Default: 1, Min: 1, Max: 32,
					Help: "dump this many tables at once (needs a `format` of directory)"},
				plugin.Field{Name: "include", Type: plugin.String, Config: "dump.include", Default: "all",
					Options: []string{"all", "schema", "data"},
					Help:    "what to put in the file"}),

			cap(plugin.Capability{
				ID:        "pg.restore",
				HumanOnly: true,
				Summary:   "Restore a pg.dump backup into a database, for a person at a terminal",
				Keywords:  []string{"import", "recover", "pgrestore", "load"},
				// Destructive, because that is what it is: it writes a file's
				// whole contents into a live database, and with --clean it
				// drops objects on the way in. The class buys the --yes gate
				// a person should have to type through.
				Safety:     plugin.Destructive,
				Idempotent: false,
				Description: "The other half of pg.dump — the file back into a database. **Refuses MCP " +
					"outright** for the dump's reason run in reverse: the dump refuses because " +
					"everything would leave, and a restore is everything arriving, written into a live " +
					"database. Neither direction has a blast radius a grant could name, so both belong " +
					"to the person at the keyboard.\n\n" +
					"The format is read from the bytes, never the filename: a directory holding " +
					"toc.dat restores through `pg_restore --jobs`, a file beginning PGDMP is a custom " +
					"archive, anything else replays through psql — so a custom archive named " +
					"backup.sql cannot be handed to the wrong tool.\n\n" +
					"**A non-empty target is refused unless `clean` says that is the point**, which is " +
					"the dump's O_EXCL pointing the other way: the dump never writes over an existing " +
					"file, and the restore never lands on a database that already holds relations. A " +
					"replica is refused before anything runs — a standby cannot be written, and the " +
					"only path that keeps it matching its primary is restoring there.\n\n" +
					"All-or-nothing by default: one transaction that rolls back entirely on failure, " +
					"with ON_ERROR_STOP so psql cannot count errors quietly and commit the half that " +
					"worked. `jobs` above 1 trades that guarantee for speed — parallel workers cannot share " +
					"a transaction, the same reason a parallel dump needs pg_export_snapshot — and " +
					"the receipt says which guarantee the run actually had. rta does not create the " +
					"target database: a capability that invented a database on a typo'd name would " +
					"turn every misspelling into a new database, so `createdb` stays one command away.",
				Run: runRestore,
			},
				plugin.Field{Name: "file", Type: plugin.Path, Local: true, Positional: true,
					Required: true,
					Help: "the dump to restore — plain SQL, a custom-format file, or a " +
						"directory-format dump; the format is read from the bytes, not the name"},
				plugin.Field{Name: "jobs", Short: "j", Type: plugin.Int, Config: "jobs", Default: 1, Min: 1, Max: 32,
					Help: "restore this many objects at once (custom or directory format; trades " +
						"the single-transaction guarantee for speed)"},
				plugin.Field{Name: "clean", Short: "c", Type: plugin.Bool,
					Help: "drop existing objects before recreating them (custom or directory format)"},
				plugin.Field{Name: "no-owner", Short: "O", Type: plugin.Bool, Config: "restore.no-owner",
					Help: "skip ownership changes so restored objects belong to the connecting " +
						"role (custom or directory format)"}),

			cap(plugin.Capability{
				ID:         "pg.database.list",
				Title:      "Databases",
				Summary:    "List databases on this server, with their sizes",
				Keywords:   []string{"db", "catalog"},
				Safety:     plugin.Read,
				Idempotent: true,
				Description: "Exists because pg.status's \"no database named X\" hint promises it. " +
					"A hint naming a command that does not exist is worse than no hint: it sends " +
					"somebody to type something that fails differently.\n\n" +
					"The largest first, bounded by `limit`, and it says when it stopped. A database this role " +
					"may not connect to is last, with no size: PostgreSQL does not tell it.",
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
						return databaseListView(ctx, conn, req)
					})
				},
			},
				// One bound for every listing of what is on a server, in every SQL plugin: 50
				// by default and 1000 at most, which is what pg.table.list already said. A
				// model that leaves the limit out to see what there is pays in tokens for all
				// of what comes back, to read the first screen of it, so the default is a
				// screen; and a thousand rows is about what one answer holds before the MCP
				// bridge cuts it, so a ceiling of ten thousand bought no answer anything and
				// cost the server a query for that many. The largest come first, so what a
				// listing stops short of is the least of them, and it says when it stopped.
				plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "database.list.limit", Default: 50, Min: 1, Max: mostListed,
					Help: "how many databases to show"}),

			cap(plugin.Capability{
				ID:       "pg.activity",
				Title:    "Activity",
				Summary:  "What every other session of this database is doing right now",
				Keywords: []string{"processes", "locks", "blocking", "connections", "queries"},
				Examples: []plugin.Example{
					{Title: "the ten whose statement began first", Inputs: map[string]any{"limit": 10}},
				},
				// Write, and nothing here mutates: **a running query is a
				// place a value hides.** `select * from patients where mrn =
				// '...'` is a row of somebody's data wearing a WHERE clause,
				// and this returns eighty characters of every statement in
				// the database. The same rule pg.schema follows, applied
				// to the one other capability that hands back text somebody
				// else wrote.
				Safety:     plugin.Write,
				Idempotent: true,
				Description: "The sessions of the database it connects to, idle ones included, by when their " +
					"last statement began; `pg.overview` counts the sessions of the whole server. " +
					"Classified write for what it discloses rather than what it changes: the " +
					"query column carries whatever literals are in " +
					"the statements currently running. `pg.overview` with `detail` answers \"is anything " +
					"stuck\" without that column: the sessions of every database that are not idle, how long " +
					"their transaction has been open, what each is waiting on and which one is in its way, " +
					"none of it a value anybody stored — so the glanceable form stays in the read tier and " +
					"this one does not.\n\n" +
					"`pg.session.cancel` stops what a session runs and `pg.session.end` ends it, by the process id and " +
					"the moment it connected, which together are one session and no other.",
				Agent: "The sessions of the connected database, idle ones included: PID, user, application, state, how " +
					"many seconds ago the last statement began, when the session connected, and the first 80 characters " +
					"of that statement, which may hold values, so it needs a grant from the operator. pg.overview with " +
					"`detail` lists the sessions of every database that are not idle, with what blocks each, without the " +
					"statements and without a grant. PID and Connected together are what pg.session.cancel and " +
					"pg.session.end take.",
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
						return activityView(ctx, conn, req)
					})
				},
				Actions: sessionKeys(""),
			},
				plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "activity.limit", Default: 50, Min: 1, Max: mostListed,
					Help: "how many sessions to show"}),

			cap(plugin.Capability{
				ID:       "pg.session.cancel",
				Title:    "Cancel a statement",
				Summary:  "Cancel what one session runs, and leave it connected",
				Keywords: []string{"kill", "abort", "interrupt", "backend", "stuck", "slow"},
				Examples: []plugin.Example{
					{Title: "cancel what one session runs", Inputs: map[string]any{"pid": 4242}},
				},
				// Write and not Destructive: the statement is answered with an error, and its
				// client can run it again.
				Safety:     plugin.Write,
				NeedsGrant: true,
				Scope:      "pid",
				ScopeAlso:  []string{"connected"},
				Flash:      true,
				Description: "Sends the statement a session is running the signal to stop (`pg_cancel_backend`), says " +
					"whose session it is, and looks for a moment at whether it stopped. The session stays connected, " +
					"and a transaction it was in has failed. A session that runs nothing is refused: idle in a " +
					"transaction, it is `pg.session.end` that lets go of its locks. So is one that finished the statement " +
					"it was seen with: the next one is not stopped in its place.\n\n" + aboutSessions("pg.session.cancel",
					"Without it, the session that has the process id when the call is made is the one."),
				Agent: "The session's open transaction, if it has one, fails with the statement. Give `pid` and `connected` " +
					"exactly as pg.overview with `detail` lists them (PID and Connected): together they name one session. A " +
					"grant covers one value, so this takes two from the operator, or their approval of the call. Refused for " +
					"a session that runs nothing, one that is gone, a server process, and one this role is not shown. Answers " +
					"with whose session it was and whether the statement stopped, never with its text.",
				Run: cancelSession.onSession,
			}, sessionInputs("the process id of a session that ended is given to another")...),

			cap(plugin.Capability{
				ID:       "pg.session.end",
				Title:    "End a session",
				Summary:  "End one client's session: its connection closes and its open transaction is rolled back",
				Keywords: []string{"kill", "terminate", "disconnect", "backend", "stuck", "lock"},
				Examples: []plugin.Example{
					{Title: "end one session", Inputs: map[string]any{"pid": 4242, "connected": "2026-10-31T14:02:05.123456Z"}},
				},
				// Destructive: what the transaction had written is gone, and an application
				// sees its connection close.
				Safety:     plugin.Destructive,
				NeedsGrant: true,
				Scope:      "pid",
				ScopeAlso:  []string{"connected"},
				Flash:      true,
				Description: "Ends the session of one client (`pg_terminate_backend`): its connection closes, what its " +
					"transaction had not committed is rolled back, and the locks it held are let go. Says whose " +
					"session it is before and after, and how many others wait for a lock behind it, and looks for a " +
					"moment at whether it is gone.\n\n" + aboutSessions("pg.session.end", "Without it nothing is signalled: "+
					"the refusal says whose session has the process id now, and is the whole call that ends it."),
				Agent: "Give `pid` and `connected` exactly as pg.overview with `detail` lists them (PID and Connected): " +
					"together they name one session. A grant covers one value, so this takes two from the operator, or their " +
					"approval of the call. Refused for a session that is gone, a server process such as a walsender or " +
					"autovacuum, and one this role is not shown. Answers with whose session it was and whether it is gone, " +
					"never with the text of a statement.",
				Run: endSession.onSession,
			}, sessionInputs("without it, the refusal says whose session has the pid now, and the call to make")...),

			cap(plugin.Capability{
				ID:         "pg.replication.status",
				Title:      "Replication",
				Summary:    "Where every member of the replication is, and how far behind",
				Keywords:   []string{"lag", "standby", "wal", "streaming", "slots", "failover"},
				Safety:     plugin.Read,
				Idempotent: true,
				Description: "One page for the question a person asks of a replicated PostgreSQL: is it " +
					"healthy, where is every member, and how far behind is each one — without writing " +
					"a query. On a primary: its timeline, the WAL position it has reached and the file " +
					"it is writing, then a row per connected standby with its state, sync state and " +
					"priority, the sent, write, flush and replay positions, the three lags and the one " +
					"figure that makes drift obvious, how many bytes of the primary's WAL its replay has " +
					"not reached; then the replication slots with the WAL each holds back and how close " +
					"PostgreSQL is to giving up on it. On a standby: its upstream, received and replayed " +
					"positions, and how far behind its upstream it is. On a server that replicates to and " +
					"from nothing, one line that says so.\n\n" +
					"**Graded, and the grade is a reading rather than a verdict.** A standby that is not " +
					"streaming, behind by 64 MiB or 30 seconds (warn) or a gigabyte or five minutes " +
					"(fail), a slot nobody reads or that holds that much WAL, a slot PostgreSQL has " +
					"given up on, a paused replay, and synchronous commit with no synchronous standby " +
					"to commit to, are collected in an attention list; a healthy replication has none, " +
					"and the page says so by leaving it out.\n\n" +
					"Positions and states only, never a stored value, which is why it is in the read " +
					"tier. A role without `pg_monitor` sees a standby's row and nothing in it — state, " +
					"positions and lags are NULL to it — and is told that, naming the role that would " +
					"show them, rather than shown blanks that read as zero. A lag with no figure was not " +
					"measured: PostgreSQL clears one once a standby has been caught up and idle for a " +
					"while. Reads PostgreSQL 14 and newer. Through a profile it needs nothing the " +
					"other pg capabilities do not: the connection reaches one server, so it sees a " +
					"primary's whole replication from the primary and a standby's own position from " +
					"the standby.",
				Agent: "Replication state of the one server reached. On a primary: its timeline, WAL " +
					"position, each connected standby (state, sync state, sent, write, flush and replay " +
					"positions, lags, bytes of WAL not yet replayed) and the replication slots with the WAL " +
					"each holds back. On a standby: its upstream and its own received and replayed positions. " +
					"Positions and states only, never stored values; graded, with an attention list that is " +
					"left out when healthy. A role without pg_monitor sees standby rows with NULLs and is " +
					"told so; a lag shown as - was not measured. PostgreSQL 14 or newer.",
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
						return replicationView(ctx, conn, req)
					})
				},
			}),

			cap(plugin.Capability{
				ID:         "pg.overview",
				Title:      "Database server",
				Summary:    "Everything about this connection at a glance",
				Keywords:   []string{"summary", "health", "dashboard"},
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				Description: "The compact form is what a dashboard tile shows, ordered for five seconds: `status` (ok, or " +
					"warn or fail and the worst fact, or partial where the role is not shown enough to say ok), " +
					"`sessions` (of max_connections, with how many are active, idle in a transaction and waiting " +
					"on a lock), `oldest xact` (its age and what it is doing, or the name and database of a " +
					"prepared one, which has no session), `replication` (the role and how " +
					"far behind the standbys are), `archiver` (the last WAL archived, or that archiving is " +
					"failing), `wraparound` (how much of the way to the point where the server refuses new " +
					"transaction ids, and new multixacts, is gone, and in which database), `up since` and " +
					"`database`. A row that could not be read says so and the status names it.\n\n" +
					"A session idle in a transaction for ten minutes, one that has waited a minute for a lock (an " +
					"advisory lock apart) and a transaction open for eight hours each warn, with the process id, and so " +
					"does one prepared for eight hours, with what ends it; " +
					"a shorter report or dump, a standby's walsender and autovacuum do not. What PostgreSQL hides " +
					"from an ordinary role is said and not graded: the sessions need pg_read_all_stats.\n\n" +
					"The full page (`detail`) opens with the same rows and adds the server banner, the whole of " +
					"`pg.replication.status`, the archiver's counters, the ids behind `wraparound` with what to " +
					"do where a vacuum is late, the cache hit ratio, the largest tables, and the ten sessions " +
					"with the longest transactions in any database: what each is waiting on and which process " +
					"blocks it, never the text of a statement; and the ten oldest prepared transactions, where " +
					"there are any. A section that could not be read is a line that " +
					"says why. With a `schema`, or the one a profile fences with `only: schema:`, only its tables " +
					"are listed.",
				Agent: "A status row first: ok, warn or fail with the worst fact, or partial where nothing read is " +
					"wrong and some is hidden from this role. Then sessions of max_connections (active, " +
					"idle in transaction, waiting on a lock and how long) and the oldest transaction, with the " +
					"pid of one left idle or open too long (both need pg_read_all_stats) or a " +
					"prepared one's name. Then replication " +
					"(role, standbys, lag; PostgreSQL 14+), the last WAL archived or that archiving " +
					"fails, how near wraparound is, up since, database count and size. `detail` " +
					"adds the server banner, the replication page, the cache hit ratio, the largest tables " +
					"(`schema` narrows them) and the longest transactions with the pid that blocks each and when it " +
					"connected, never query text or values.",
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
						if req.Bool("detail") {
							return detailedOverview(ctx, conn, req)
						}
						return compactOverview(ctx, conn, req)
					})
				},
				Actions: append([]plugin.Action{describeRow(tablesSection)}, sessionKeys(activitySection)...),
			},
				// Declared so that a profile's `only: schema:` has something to hold
				// the largest tables to, the one thing here that names a schema: a
				// fence binds the inputs a capability declares, and without this the
				// detail listed the tables of every schema beside a fence written to
				// keep them out. The same input, with the Config key, pg.table.list
				// declares; the listing reads it from the request.
				plugin.Field{Name: "schema", Short: "s", Type: plugin.String, Config: "schema", Default: "",
					Help: "only this schema's tables in the detail; empty means all"}),
		},
	}
}
