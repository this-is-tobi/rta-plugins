package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What the overview's glance reads beyond the replication facts, each as a
// small type of its own so that a read that fails costs its rows and not the
// page, and so that the compact form and the detailed page say the same thing
// from the same reading.

// clock is the moment an uptime is measured against, a variable so that a test
// can say what time it is.
var clock = time.Now

// upSince is when a server started and how long ago that was, the pair a
// reader wants from "what changed": a restart or a failover is the first
// answer, and it is the date that matches it to a log.
func upSince(started time.Time) string {
	return started.UTC().Format("2006-01-02 15:04 UTC") + " (" + format.Uptime(clock().Sub(started)) + ")"
}

// databaseFacts are the connected database, its size and how many databases
// the server holds. The count is of the ones a person connects to, the way
// pg.database.list counts them: templates are not databases anyone has.
type databaseFacts struct {
	name, size string
	databases  int64
}

const databaseSQL = `
	select current_database(), pg_size_pretty(pg_database_size(current_database())),
	       (select count(*) from pg_database where not datistemplate)`

func readDatabase(ctx context.Context, conn querier) (databaseFacts, error) {
	var d databaseFacts
	err := conn.QueryRow(ctx, databaseSQL).Scan(&d.name, &d.size, &d.databases)
	return d, err
}

func (d databaseFacts) count() string {
	return format.Count(int(d.databases), "database", "databases")
}

func (d databaseFacts) text() string {
	return plugin.ListedName(d.name) + " · " + d.size + ", " + d.count()
}

// archiverFacts are what pg_stat_archiver says, which any role may read: the
// cheapest answer to whether the backup chain is alive. The counters are since
// the statistics were last reset, which is why the glance leans on the order of
// the last success and the last failure and not on a count.
type archiverFacts struct {
	mode       string
	archived   int64
	lastWAL    string
	lastAt     *time.Time
	failed     int64
	failedWAL  string
	failedAt   *time.Time
	recovering bool
}

const archiverSQL = `
	select current_setting('archive_mode'), pg_is_in_recovery(), archived_count,
	       coalesce(last_archived_wal, ''), last_archived_time,
	       failed_count, coalesce(last_failed_wal, ''), last_failed_time
	from pg_stat_archiver`

func readArchiver(ctx context.Context, conn querier) (archiverFacts, error) {
	var a archiverFacts
	err := conn.QueryRow(ctx, archiverSQL).
		Scan(&a.mode, &a.recovering, &a.archived, &a.lastWAL, &a.lastAt, &a.failed, &a.failedWAL, &a.failedAt)
	return a, err
}

// failing is whether the last thing the archiver did was fail: a failure that a
// later success followed is history, and one that nothing has followed is the
// archive command still not working, however long ago it was.
func (a archiverFacts) failing() bool {
	return a.failedAt != nil && (a.lastAt == nil || a.failedAt.After(*a.lastAt))
}

// shown is whether the glance has a row for the archiver: a standby archives
// only where archive_mode is always, and where it is on or off the archiver is
// the primary's business, so a row about it would read as an archive nobody is
// writing. The detail says so in words.
func (a archiverFacts) shown() bool { return !a.recovering || a.mode == "always" }

func (a archiverFacts) archives() bool { return a.mode != "off" && a.shown() }

func (a archiverFacts) text() string {
	switch {
	case a.mode == "off":
		return "off — archive_mode is off"
	case !a.shown():
		return "not archiving — a standby archives only with archive_mode always"
	case a.failing():
		return "failing — " + a.failedWAL + " failed " + format.Ago(*a.failedAt) + ", " +
			format.Count(int(a.failed), "failure", "failures")
	case a.lastAt != nil:
		return "archived " + a.lastWAL + ", " + format.Ago(*a.lastAt)
	}
	return "nothing archived yet"
}

// archiverPairs is the archiver on the detailed page: the row of the glance,
// and the counters behind it, which are since the statistics were last reset.
func archiverPairs(a archiverFacts) view.KeyValue {
	pairs := []view.Pair{{Key: "archiver", Value: a.text()}, {Key: "archive_mode", Value: a.mode}}
	if a.archives() {
		pairs = append(pairs, view.Pair{Key: "archived", Value: format.Count(int(a.archived), "WAL file", "WAL files")})
		if a.failed > 0 {
			pairs = append(pairs, view.Pair{Key: "failed", Value: format.Count(int(a.failed), "attempt", "attempts") +
				", the last of " + a.failedWAL + " " + format.Ago(*a.failedAt)})
		}
	}
	return view.KeyValue{Pairs: pairs}
}

// archiverLine is the archiver on the glance, and the failure it adds to the
// verdict: how long nothing has been archived is what says how much a restore
// would lose.
func archiverLine(a archiverFacts, found *view.Verdict) view.Pair {
	row := view.Pair{Key: "archiver", Value: a.text()}
	if a.archives() && a.failing() {
		row.Status = gradeFail
		why := "WAL archiving is failing"
		if a.lastAt != nil {
			why += ", the last file went " + format.Ago(*a.lastAt)
		}
		found.Fail(why)
	}
	return row
}

// replicationLine is replication on the glance. Healthy, it is the role and how far
// behind the furthest standby is; where something needs attention it is that
// instead, which one and why, and how many more there are: a tile has room for the
// one or the other, and the whole of it is on the page.
func replicationLine(f replicationFacts, found *view.Verdict) view.Pair {
	table := attentionTable(f)
	attention := table.Rows
	if len(attention) == 0 {
		return view.Pair{Key: "replication", Value: roleWord(f) + ", " + replicationSummary(f)}
	}
	what, grade, detail := attention[0][0], table.Grade(0, 1), attention[0][2]
	line := what + ": " + firstReason(detail)
	if grade == gradeFail {
		found.Fail(line)
	} else {
		found.Warn(line)
	}
	if more := len(attention) - 1; more > 0 {
		line += fmt.Sprintf(", %d more", more)
	}
	return view.Pair{Key: "replication", Value: line + " (" + roleWord(f) + ")", Status: grade}
}

// firstReason is the first of the reasons a row was graded for, less what it leads
// to, which the page's attention list has: "inactive" and not "inactive, so nothing
// is reading it and the WAL it holds cannot be recycled".
func firstReason(detail string) string {
	reason, _, _ := strings.Cut(detail, "; ")
	reason, _, _ = strings.Cut(reason, ", so ")
	return reason
}

// hiddenFrom is what a role without pg_monitor is not shown of the replication
// it summarises. The summary already counts such a standby as hidden, and the
// status says it too: an ok because nothing could be seen of it is the quiet half
// of a failure, which the attention list refuses to paint green for the same
// reason.
func hiddenFrom(f replicationFacts) []string {
	var what []string
	for _, s := range f.standbys {
		if s.hidden() {
			what = append(what, "standby state")
			break
		}
	}
	if f.receiver.hidden {
		what = append(what, "upstream")
	}
	return what
}

// whyUnread is the reason a row could not be read, in the words the
// capabilities beside it would have refused with.
func whyUnread(err error, req plugin.Request) string {
	return view.CouldNotRead(classify(err, req).Message)
}
