package family

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func statusCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         engine.NS + ".status",
		Title:      "Connection",
		Summary:    "Whether the database answers, and what it is",
		Keywords:   []string{"ping", "alive", "version", "connection"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "The cheapest possible call: connect, ask the server what it is, disconnect. " +
			"Useful on its own as a reachability check, and it is the call whose failure carries " +
			"the classified hint for every connection problem the others would hit later.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withDB(ctx, req, func(ctx context.Context, db *sql.DB) (view.View, error) {
				return statusView(ctx, db, req)
			})
		},
	})
}

// serverInfo is the handful of scalars every glance here starts from. Read in
// one round trip rather than four, because a status call that costs four
// round trips against a loaded server is a status call people stop making.
type serverInfo struct {
	version  string
	flavour  string
	uptime   time.Duration
	threads  int64
	running  int64
	maxConns int64
	// scheduler is whether the event scheduler is on, whose thread the server counts
	// among the running ones for as long as it waits for its next event.
	scheduler bool
	// peak is the most connections there were at once since the server started, and
	// refused how many were turned away because max_connections was reached, which the
	// server counts and never says when.
	peak    int64
	refused int64
	// lockWaits is the transactions waiting on an InnoDB row lock right now, and
	// is known only where the server reports it: one without InnoDB does not.
	// slowQueries counts the statements slower than long_query_time since the
	// server started, whether or not the slow query log is on.
	lockWaits      int64
	lockWaitsKnown bool
	slowQueries    int64
}

// readServerInfo is the two statements a glance starts from. They are read
// apart for the overview, whose rows each cost only themselves when the other
// half cannot be read.
func readServerInfo(ctx context.Context, db *sql.DB) (serverInfo, error) {
	info, err := readIdentity(ctx, db)
	if err != nil {
		return info, err
	}
	return readCounters(ctx, db, info)
}

// readIdentity is what answered and how many connections it will take.
func readIdentity(ctx context.Context, db *sql.DB) (serverInfo, error) {
	var info serverInfo
	var scheduler string
	row := db.QueryRowContext(ctx, `SELECT VERSION(), @@max_connections, @@event_scheduler`)
	if err := row.Scan(&info.version, &info.maxConns, &scheduler); err != nil {
		return info, err
	}
	info.scheduler = isOn(scheduler)
	info.flavour = flavourOf(info.version)
	return info, nil
}

// readCounters adds the server's own counters to what readIdentity found.
//
// SHOW GLOBAL STATUS rather than performance_schema: it is available to
// an unprivileged user and on every version back to 5.x, where the
// performance_schema tables need a grant somebody has to have thought to
// give. A description of the server should not be the call that needs the
// most privilege.
func readCounters(ctx context.Context, db *sql.DB, info serverInfo) (serverInfo, error) {
	rows, err := db.QueryContext(ctx, `SHOW GLOBAL STATUS WHERE Variable_name IN `+
		`('Uptime','Threads_connected','Threads_running','Innodb_row_lock_current_waits','Slow_queries',`+
		`'Max_used_connections','Connection_errors_max_connections')`)
	if err != nil {
		return info, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return info, err
		}
		n, _ := strconv.ParseInt(value, 10, 64)
		switch name {
		case "Uptime":
			info.uptime = time.Duration(n) * time.Second
		case "Threads_connected":
			info.threads = n
		case "Threads_running":
			info.running = n
		case "Innodb_row_lock_current_waits":
			info.lockWaits, info.lockWaitsKnown = n, true
		case "Slow_queries":
			info.slowQueries = n
		case "Max_used_connections":
			info.peak = n
		case "Connection_errors_max_connections":
			info.refused = n
		}
	}
	return info, rows.Err()
}

// flavourOf reads the fork out of the version string, which is the only place
// it is stated. MariaDB reports something like "11.4.2-MariaDB"; MySQL does
// not carry the word at all. Worth surfacing because the two have diverged
// enough that somebody debugging needs to know which one answered — and
// because the answer decides whether plugins/mariadb has anything to add.
func flavourOf(version string) string {
	lower := strings.ToLower(version)
	for _, marker := range []string{"MariaDB", "Percona"} {
		if strings.Contains(lower, strings.ToLower(marker)) {
			return marker
		}
	}
	return "MySQL"
}

func statusView(ctx context.Context, db *sql.DB, req plugin.Request) (view.View, error) {
	info, err := readServerInfo(ctx, db)
	if err != nil {
		return nil, classify(err, req)
	}
	return view.KeyValue{Pairs: statusPairs(info, req)}, nil
}

// statusPairs is the status page. The server is named as its reader reaches it
// again (Request.Reached): through a forward the address is 127.0.0.1 and a
// port that closed with the call, which a page kept or pasted into a ticket
// named and the reader could do nothing with.
func statusPairs(info serverInfo, req plugin.Request) []view.Pair {
	pairs := []view.Pair{
		{Key: "server", Value: req.Reached(address(req)), Status: view.StatusPlain},
		{Key: "flavour", Value: info.flavour},
		{Key: "version", Value: info.version},
		{Key: "uptime", Value: format.Uptime(info.uptime)},
		{Key: "connections", Value: fmt.Sprintf("%d of %d", info.threads, info.maxConns)},
		{Key: "running", Value: strconv.FormatInt(info.othersRunning(), 10)},
	}
	if dbName := req.String("database"); dbName != "" {
		pairs = append(pairs, view.Pair{Key: "database", Value: dbName, Status: view.StatusPlain})
	}
	return pairs
}

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         engine.NS + ".overview",
		Title:      "Database server",
		Summary:    "Everything about this connection at a glance",
		Keywords:   []string{"summary", "health", "dashboard"},
		Safety:     plugin.Read,
		Idempotent: true,
		Detailed:   true,
		Description: "The compact form is what a dashboard tile shows and what an agent reads by default, " +
			"ordered for five seconds: `status` first (ok, or warn or fail and the worst fact in a few " +
			"words, or partial where the account is not shown enough to say ok), then `up since`, `replication` (the thread that " +
			"stopped or how far behind a replica is; " + engine.NS + ".replication.status has the rest), " +
			"`connections` (of max_connections, a warning from 85% and a failure from 95%, with how many were " +
			"refused and the most there were at once since the server started), `transactions` (InnoDB's, with " +
			"a warning that names the session and how long for one that has held locks and done nothing " +
			"for 10 minutes, one waiting 30 seconds for a row and one open for 8 hours; it needs " +
			"PROCESS), `running` (the other threads running a " +
			"statement and the slow queries since the server started, when there are any), `cluster` " +
			"(" + engine.Cluster + ") and `server` (the " +
			"address and the version). A row that could not be read says so and the status names it; " +
			"what the server hides from an ordinary account is said with the privilege it needs, and " +
			"not graded.\n\n" +
			"The full page (`detail`) opens with the same rows and adds what they leave out: the " +
			"server's status, replication in full sentences, the largest databases on it, and what every " +
			"session that is not asleep is doing, with the ones `transactions` names, without the " +
			"statement text — state, time and command, which answers " +
			"\"is anything stuck\" and hands back nothing anybody stored. The statement text is " +
			engine.NS + ".activity, and it is a write for exactly that reason. The databases are an " +
			"aggregation over INFORMATION_SCHEMA that the compact form never runs. A section that " +
			"could not be read is a line that says why.",
		Agent: "A status row first (ok, or warn or fail and the worst fact, or partial where nothing read " +
			"is wrong and some is hidden from this account), then up since, replication " +
			"(the stopped thread or the lag), connections of " +
			"max_connections (warn from 85%, fail from 95%) with the peak and the ones refused since start, " +
			"open transactions (warn for one idle 10m holding locks, waiting 30s for a row or open 8h; " +
			"needs PROCESS), the other threads " +
			"running and the slow queries since start when there are any, " + engine.ClusterAgent + ", " +
			"and the address and version. `detail` adds the largest databases and " +
			"what every session at work or named above is doing, without statement text. States and " +
			"counts only, never stored values.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withDB(ctx, req, func(ctx context.Context, db *sql.DB) (view.View, error) {
				if req.Bool("detail") {
					return detailedOverview(ctx, db, req)
				}
				return compactOverview(ctx, db, req)
			})
		},
		Actions: sessionKeys(activitySection),
	})
}

// overviewFacts is everything the overview reads, once, for the compact form and for the
// page that opens with it: the two say the same thing because they are made from the
// same reading. Each part keeps its own error, so that a read that fails costs the
// reader the rows made from it and never the page.
type overviewFacts struct {
	info serverInfo
	st   state
	trx  transactionFacts

	idErr, countersErr, trxErr error
	stateErr                   *view.Error
}

func readOverview(ctx context.Context, db *sql.DB, req plugin.Request) overviewFacts {
	var o overviewFacts
	o.info, o.idErr = readIdentity(ctx, db)
	o.info, o.countersErr = readCounters(ctx, db, o.info)
	o.st, o.stateErr = readState(ctx, db, req)
	if !o.withoutInnoDB() {
		o.trx, o.trxErr = readTransactions(ctx, db)
	}
	return o
}

// answered is whether anything at all could be read: with nothing, the overview is an
// error and not a page of refusals.
func (o overviewFacts) answered() bool {
	return o.idErr == nil || o.countersErr == nil || o.stateErr == nil
}

// compactOverview is the form a dashboard tile and an agent read by default, and
// a tile shows the first eight lines of it, so what it says is ordered for
// someone with five seconds: the verdict, then how the server is doing (when it
// started, replication, connections, transactions, what is running, a cluster),
// and what it is called last.
//
// Each part is read on its own, in the same "add what answered" style as
// builtin/sys's runOverview: a statement that fails costs the reader its rows,
// said as rows that could not be read and named in the verdict, and never the
// page. Only when nothing at all could be read is it an error, and it is the
// first statement's.
//
// **It asks the server for less than the page does**: never the aggregation over
// INFORMATION_SCHEMA that totals every table of every database for a table the
// compact form does not show, and the list of sessions only where a transaction has
// been open for long enough to ask whose it is. The counters it adds to SHOW GLOBAL
// STATUS are names in the statement that was already there.
func compactOverview(ctx context.Context, db *sql.DB, req plugin.Request) (view.View, error) {
	o := readOverview(ctx, db, req)
	if !o.answered() {
		return nil, classify(o.idErr, req)
	}
	return o.summary(req), nil
}

// summary is the compact form.
func (o overviewFacts) summary(req plugin.Request) view.KeyValue {
	info := o.info
	var (
		rows    []view.Pair
		found   verdict
		named   []string
		numbers = map[string]float64{}
	)
	add := func(r view.Pair) { rows = append(rows, r) }
	plain := func(key, value string) { add(view.Pair{Key: key, Value: value}) }
	// A part that could not be read names itself once in the verdict, however
	// many rows are made from it.
	unread := func(name string) {
		if !slices.Contains(named, name) {
			named = append(named, name)
			found.Unread(name)
		}
	}
	unreadRow := func(name, key string, err error) {
		unread(name)
		plain(key, view.CouldNotRead(classify(err, req).Message))
	}

	if o.countersErr != nil {
		unreadRow("status variables", "up since", o.countersErr)
	} else {
		plain("up since", upSince(info.uptime))
	}

	if o.stateErr != nil {
		unreadRow("replication", "replication", o.stateErr)
	} else {
		add(replicationRowOf(o.st, &found))
	}

	switch {
	case o.countersErr != nil:
		unreadRow("status variables", "connections", o.countersErr)
	case o.idErr != nil:
		unreadRow("max_connections", "connections", o.idErr)
	default:
		add(info.connectionsRow(&found, numbers))
	}
	if transactions := o.transactionsRow(req, &found, numbers); transactions != nil {
		add(*transactions)
	}
	if o.countersErr == nil && info.loadText() != "" {
		plain("running", info.loadText())
	}
	if o.stateErr == nil {
		if cluster := clusterRowOf(o.st, &found); cluster != nil {
			add(*cluster)
		}
	}

	server := req.Reached(address(req)) + " · version could not be read"
	if o.idErr != nil {
		unread("version")
	} else {
		server = serverText(req.Reached(address(req)), info)
	}
	add(view.Pair{Key: "server", Value: server, Status: view.StatusPlain})
	return view.KeyValue{Pairs: append([]view.Pair{found.line()}, rows...), Numbers: numbers}
}

// activitySection is the overview's list of sessions, which a key on its rows names.
const activitySection = "activity"

// detailedOverview is the full page: the compact form itself, made from the same reading,
// so that the page a tile opens begins with what the tile said; then the server,
// replication, the largest databases and what every session is doing. It is composed
// through the one connection its own Run already opened rather than through
// plugin.Page.AddAs, which would open a connection per section for what is meant to be
// a single glance.
//
// **A section that could not be read is a line that says so**, in its place and with
// the reason. The databases are an aggregation that a server may refuse or give up on,
// and one refusal took the whole page with it, the replication that had been read
// included. The page's warnings keep the code and the hint. Only when no section at all
// could be read is it an error.
func detailedOverview(ctx context.Context, db *sql.DB, req plugin.Request) (view.View, error) {
	o := readOverview(ctx, db, req)
	p := plugin.NewPage(ctx, req)
	answered := o.answered()
	putAs := func(id, title string, v view.View, err error) {
		if err != nil {
			why := classify(err, req)
			p.Warn(why)
			p.PutAs(id, title, view.Text{Body: view.CouldNotRead(why.Message)})
			return
		}
		answered = true
		p.PutAs(id, title, v)
	}
	put := func(title string, v view.View, err error) { putAs("", title, v, err) }

	p.Put("summary", o.summary(req))
	put("status", view.KeyValue{Pairs: append(statusPairs(o.info, req),
		view.Pair{Key: "slow queries", Value: strconv.FormatInt(o.info.slowQueries, 10) + " since start"})},
		cmp.Or(o.idErr, o.countersErr))

	if o.stateErr != nil {
		put("replication", nil, o.stateErr)
	} else {
		line, warnings := replicationSummary(o.st)
		p.Put("replication", line)
		for i := range warnings {
			p.Warn(&warnings[i])
		}
	}

	databases, err := databaseTable(ctx, db, req, 10, false)
	put("databases", databases, err)
	activity, err := activityView(ctx, db, req, false, false, o.trx.sessions()...)
	putAs(activitySection, "activity", activity, err)

	if !answered {
		return nil, classify(o.idErr, req)
	}
	return p.View(), nil
}

func databaseListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         engine.NS + ".database.list",
		Title:      "Databases",
		Summary:    "List databases on this server, with their sizes",
		Keywords:   []string{"db", "catalog", "schemas"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Names, table counts and on-disk sizes. Sizes come from INFORMATION_SCHEMA " +
			"and are what the storage engine last reported rather than a live measurement — " +
			"close enough to find the big one, not close enough to bill on.\n\n" +
			"Only the databases this user may see: " + engine.Product + " filters INFORMATION_SCHEMA by grant, so " +
			"a short list here means a narrow grant and not an empty server.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withDB(ctx, req, func(ctx context.Context, db *sql.DB) (view.View, error) {
				return databaseTable(ctx, db, req, req.Int("limit"), true)
			})
		},
	},
		// The bound of every listing of what is on a server, which is the one
		// mysql.table.list's comment gives the reason for.
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "database.list.limit", Default: 50, Min: 1, Max: 1000,
			Help: "how many databases to show"})
}

func databaseTable(ctx context.Context, db *sql.DB, req plugin.Request, limit int, say bool) (view.Table, error) {
	// Aggregated from INFORMATION_SCHEMA.TABLES rather than SHOW DATABASES,
	// because the size is the column that makes this worth running and SHOW
	// does not carry it. LEFT JOIN off SCHEMATA so a database holding no
	// tables still appears — an empty database is a fact, and dropping it
	// would make the list disagree with SHOW DATABASES for no stated reason.
	rows, err := db.QueryContext(ctx, `
		SELECT s.SCHEMA_NAME,
		       COUNT(t.TABLE_NAME),
		       COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0)
		  FROM INFORMATION_SCHEMA.SCHEMATA s
		  LEFT JOIN INFORMATION_SCHEMA.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME
		 GROUP BY s.SCHEMA_NAME
		 ORDER BY 3 DESC
		 LIMIT ?`, limit+1)
	if err != nil {
		return view.Table{}, classify(err, req)
	}
	defer func() { _ = rows.Close() }()

	t := view.Table{Columns: []view.Column{
		{Name: "Database", Kind: view.KindName},
		{Name: "Tables", Kind: view.KindNumber},
		{Name: "Size", Kind: view.KindBytes},
	}}
	for rows.Next() {
		var name string
		var tables int64
		var size any
		if err := rows.Scan(&name, &tables, &size); err != nil {
			return view.Table{}, classify(err, req)
		}
		t.Add(nameCell(name), view.Plain(strconv.FormatInt(tables, 10)), bytesCell(size))
	}
	if err := rows.Err(); err != nil {
		return view.Table{}, classify(err, req)
	}
	t = cutAtLimit(t, limit, "database", say, req.Surface())
	t.Total = len(t.Rows)
	t.Empty = "no databases"
	return t, nil
}
