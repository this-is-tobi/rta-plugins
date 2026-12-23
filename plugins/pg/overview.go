package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pg.overview composes what the other four capabilities already know how to
// answer into one screen, through the one connection its own Run already
// opened — the reason its sections are called directly rather than through
// plugin.Page.AddAs, which invokes a full Handler and would open a separate
// connection per section for what is supposed to be a single glance.
//
// It stays NoPreview like every capability here (see cap's comment): the
// automatic dashboard must not decide, on its own, that a database is worth
// polling every five seconds. An operator who has looked at their own setup
// and decided otherwise can still say so explicitly — `dashboard.tiles`
// accepts it regardless, because naming a capability in a config file is
// the asking.

// overviewTableLimit and overviewActivityLimit are the counts pg.overview
// asks for from pg.table.list and pg.activity — narrower than each
// capability's own default, because five sections share one screen and this
// one is a glance, not the report `rta pg table list` gives on its own.
const (
	overviewTableLimit    = 5
	overviewActivityLimit = 10
)

// cacheHitFloor is the textbook rule of thumb for pg_statio's cache hit
// ratio: below it, more of shared_buffers usually pays for itself. Not a
// verdict on any particular workload — a cold cache after a restart reads
// identically to one that is genuinely starved, which is why the line names
// what to check rather than declaring the number wrong.
const cacheHitFloor = 90.0

// overviewFacts is everything the overview reads, once, for the glance and for
// the page that carries it: the two say the same thing because they are made from
// the same reading. Each part keeps its own error, so that a read that fails costs
// the reader the rows made from it and never the page.
type overviewFacts struct {
	database databaseFacts
	repl     replicationFacts
	sessions sessionFacts
	archiver archiverFacts
	ids      wraparoundFacts

	databaseErr, replErr, sessionsErr, archiverErr, idsErr error
}

// readOverview asks for all of it, in eight statements on a primary and nine on a
// standby: the role and the uptime come from the replication reading's own first
// statement, and the database count rides on the statement of its neighbour. The cache
// is the page's alone, so that a tile asks for no more than it did when it had a row
// for it.
func readOverview(ctx context.Context, conn querier) overviewFacts {
	var o overviewFacts
	o.database, o.databaseErr = readDatabase(ctx, conn)
	o.repl, o.replErr = readReplication(ctx, conn)
	o.sessions, o.sessionsErr = readSessions(ctx, conn, o.repl.server.versionNum)
	o.archiver, o.archiverErr = readArchiver(ctx, conn)
	o.ids, o.idsErr = readWraparound(ctx, conn)
	return o
}

// serverRead is whether the server said which it is, which the replication
// reading asks first and may then fail after.
func (o overviewFacts) serverRead() bool { return o.repl.server.versionNum != 0 }

// answered is whether anything at all could be read: with nothing, the overview is
// an error and not a page of refusals.
func (o overviewFacts) answered() bool {
	return o.serverRead() || o.databaseErr == nil || o.sessionsErr == nil || o.archiverErr == nil || o.idsErr == nil
}

// compactOverview is the form a dashboard tile and an agent read by default,
// and a tile shows the first eight lines of it, so what it says is ordered for
// someone with five seconds: the verdict, then how the service is doing
// (sessions, the oldest transaction, replication, the archiver, how near
// wraparound is), then when it last started, and what it is called only after
// that. The WAL position, which only grows and wraps on a tile, the pointer to
// the replication page, and the cache's hit ratio, an average since its counters
// began that nobody acts on from a tile, are in the detail.
//
// Each figure is read on its own, in the same "add what answered" style as
// builtin/sys's runOverview: a read that fails costs the reader that one row,
// said as a row that could not be read and named in the verdict, and never the
// page. Only when nothing at all could be read is it an error.
func compactOverview(ctx context.Context, conn querier, req plugin.Request) (view.View, error) {
	o := readOverview(ctx, conn)
	if !o.answered() {
		return nil, view.Errorf("pg.overview.unavailable", "no figure could be read")
	}
	return o.summary(req), nil
}

// summary is the glance.
//
// **What is found is noted in the order a person should hear it**, which is the
// order of the rows: the first of two equals is the one the verdict names.
func (o overviewFacts) summary(req plugin.Request) view.KeyValue {
	var (
		found   view.Verdict
		short   shortfall
		rows    []view.Pair
		numbers = map[string]float64{}
	)
	unread := func(name string, err error, keys ...string) {
		found.Unread(name)
		for _, key := range keys {
			rows = append(rows, view.Pair{Key: key, Value: whyUnread(err, req)})
		}
	}

	// The service's own state first: what is wrong or changed.
	if o.sessionsErr != nil {
		unread("sessions", o.sessionsErr, "sessions", "oldest xact")
	} else {
		if !o.sessions.seesAll {
			short.hidden = append(short.hidden, "sessions")
		}
		o.sessions.note(&found)
		rows = append(rows, o.sessions.pairs(numbers)...)
	}

	switch {
	case o.serverRead() && o.repl.server.versionNum < minReplicationVersion:
		short.tooOld = true
		rows = append(rows, view.Pair{Key: "replication", Value: replicationTooOld})
	case o.replErr != nil:
		unread("replication", o.replErr, "replication")
	default:
		short.hidden = append(short.hidden, hiddenFrom(o.repl)...)
		rows = append(rows, replicationLine(o.repl, &found))
	}

	if o.archiverErr != nil {
		unread("archiver", o.archiverErr, "archiver")
	} else if o.archiver.shown() {
		rows = append(rows, archiverLine(o.archiver, &found))
	}

	if o.idsErr != nil {
		unread("wraparound", o.idsErr, "wraparound")
	} else {
		rows = append(rows, o.ids.line(&found))
		o.ids.numbers(numbers)
	}

	// Then since when, and what it is called.
	if o.serverRead() {
		rows = append(rows, view.Pair{Key: "up since", Value: upSince(o.repl.server.started)})
	} else {
		rows = append(rows, view.Pair{Key: "up since", Value: whyUnread(o.replErr, req)})
	}
	if o.databaseErr != nil {
		unread("database", o.databaseErr, "database")
	} else {
		rows = append(rows, view.Pair{Key: "database", Value: o.database.text(), Status: view.StatusPlain})
	}
	return view.KeyValue{Pairs: append([]view.Pair{short.line(found)}, rows...), Numbers: numbers}
}

// shortfall is what the glance cannot say on this server or to this role, however
// often it asks.
//
// **It is said and not graded.** An application's role is not in pg_monitor and
// should not be, so an amber tile over one is amber for good, with nothing for
// anybody to do: it teaches the reader to look past the colour. Nor is it ok, which
// would be a verdict about sessions and standbys nobody could see. So the line opens
// with a word that has no colour, and only where nothing that was read is wrong. A
// read that failed is another matter, and is the verdict's own.
type shortfall struct {
	hidden []string
	tooOld bool
}

const replicationTooOld = "not read, it needs PostgreSQL 14 or newer"

func (s shortfall) line(found view.Verdict) view.Pair {
	var parts []string
	if len(s.hidden) > 0 {
		parts = append(parts, strings.Join(s.hidden, ", ")+" "+hiddenFromRole)
	}
	if s.tooOld {
		parts = append(parts, "replication not read before PostgreSQL 14")
	}
	if !found.OK() || len(parts) == 0 {
		return found.Line()
	}
	return view.StatusLine("partial", strings.Join(parts, ", "))
}

func roleWord(f replicationFacts) string {
	if f.server.recovering {
		return "standby"
	}
	return "primary"
}

// detailedOverview is the full page. It opens with the glance itself, made from the
// same reading, so that the verdict a tile showed is the first thing the page it opens
// says and a page never disagrees with its tile; then the server, the whole of
// replication, the archiver, the two counters of ids, the cache, the largest tables and
// current activity.
//
// **A section that could not be read is a line that says so**, in its place and with
// the reason: a page one section short reads as a page about a server that has nothing
// there. The page's warnings keep the code and the hint. Only when no section at all
// could be read is it an error.
func detailedOverview(ctx context.Context, conn querier, req plugin.Request) (view.View, error) {
	o := readOverview(ctx, conn)
	p := plugin.NewPage(ctx, req)
	answered := o.answered()
	put := func(title string, v view.View, err error) {
		if err != nil {
			why := classify(err, req)
			p.Warn(why)
			p.Put(title, view.Text{Body: view.CouldNotRead(why.Message)})
			return
		}
		answered = true
		p.Put(title, v)
	}

	p.Put("summary", o.summary(req))

	status, err := serverStatus(ctx, conn, req)
	if err == nil && o.databaseErr == nil {
		// A bonus beside the size, as the position is on pg.status: the glance says how
		// many databases the server holds, and the server's own section should too.
		status.Pairs = append(status.Pairs, view.Pair{Key: "databases", Value: strconv.FormatInt(o.database.databases, 10)})
	}
	put("status", status, err)

	switch {
	case o.replErr != nil:
		put("replication", nil, o.replErr)
	case o.repl.server.versionNum < minReplicationVersion:
		p.Warn(tooOldForReplication(o.repl.server, req))
		p.Put("replication", view.Text{Body: replicationTooOld})
	default:
		addReplication(p, o.repl, req)
	}
	put("archiver", archiverPairs(o.archiver), o.archiverErr)
	put("wraparound", o.ids.section(o.repl.server.recovering), o.idsErr)

	cache, err := cacheView(ctx, conn, req)
	put("cache", cache, err)

	tables, err := tableListView(ctx, conn, req.With(map[string]any{"limit": overviewTableLimit}), false)
	put("largest tables", tables, err)

	// Without the query text, which is what lets this page stay Read: the
	// overview answers "is anything stuck" from state, duration and what a
	// session is waiting on, and none of that is a value anybody stored.
	// `rta pg activity` is where the query text lives, and it is Write for
	// exactly that reason.
	sessions, err := activityView(ctx, conn, req.With(map[string]any{"limit": overviewActivityLimit}), false, false)
	put("activity", sessions, err)

	if !answered {
		return nil, view.Errorf("pg.overview.unavailable", "no section could be produced")
	}
	return p.View(), nil
}

// roleOf reports "primary" or "standby". pg_is_in_recovery is true for the
// lifetime of a standby, including one that has been promoted and is still
// catching up, which is exactly the moment this fact is worth having.
//
// Returns the raw driver error, uncoded: every caller already holds a
// plugin.Request and classifies it themselves, and roleOf has no request of
// its own to classify with. The overview does not call it: its replication
// reading already says whether the server is in recovery, in the one statement
// that also gives the uptime.
func roleOf(ctx context.Context, conn querier) (string, error) {
	var recovery bool
	if err := conn.QueryRow(ctx, `select pg_is_in_recovery()`).Scan(&recovery); err != nil {
		return "", err
	}
	if recovery {
		return "standby", nil
	}
	return "primary", nil
}

// cacheView renders pg_statio's buffer cache hit ratio, the textbook first
// question about a database that feels slow: a low ratio means the working
// set does not fit in shared_buffers, and everything else is downstream of
// that. -1 signals "nothing to divide by yet" from SQL rather than a NULL
// pgx has to be told how to scan, matching how pg.activity already turns
// query_start's possible NULL into 0 in the query itself.
//
// **A ratio of counters is a ratio since they were zeroed**, and read as
// current it is a figure about last month: the line says since when, from the
// database's own stats_reset, so that a hit ratio that has been dragged down
// by one bad hour three weeks ago reads as that.
func cacheView(ctx context.Context, conn querier, req plugin.Request) (view.KeyValue, error) {
	var ratio float64
	var since *time.Time
	err := conn.QueryRow(ctx, `
		select coalesce(round(100 * sum(heap_blks_hit) /
		       nullif(sum(heap_blks_hit) + sum(heap_blks_read), 0), 2), -1),
		       (select stats_reset from pg_stat_database where datname = current_database())
		from pg_statio_user_tables`).Scan(&ratio, &since)
	if err != nil {
		return view.KeyValue{}, classify(err, req)
	}
	if ratio < 0 {
		return view.KeyValue{Pairs: []view.Pair{
			{Key: "cache hit ratio", Value: "no read activity recorded yet"},
		}}, nil
	}
	line := fmt.Sprintf("%.1f%% since the counters began", ratio)
	if since != nil {
		line = fmt.Sprintf("%.1f%% since %s", ratio, since.UTC().Format("2006-01-02"))
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "cache hit ratio", Value: fmt.Sprintf("%s (%s)", line, cacheVerdict(ratio))},
	}}, nil
}

// cacheVerdict is cacheView's ratio-to-word mapping, pulled out to where it
// can be tested against the boundary without a database — the same reason
// builtin/sys keeps loadVerdict and usageStatus as plain functions of a
// float rather than inline in the query that produces one.
func cacheVerdict(ratio float64) string {
	if ratio < cacheHitFloor {
		return "low — cold cache or small shared_buffers"
	}
	return "healthy"
}
