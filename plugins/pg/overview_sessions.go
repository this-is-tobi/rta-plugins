package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// connectionsWarn and connectionsFail are the shares of max_connections taken
// at which the glance warns and fails. Rules of thumb, like the replication
// bands: past the first a deploy or a retry storm exhausts the rest, and past
// the second what is left is what superuser_reserved_connections holds back on
// a default server, so an ordinary role is about to be refused.
const (
	connectionsWarn = 85
	connectionsFail = 95
)

// How long is long. PostgreSQL has a default for none of the three, so all are rules
// of thumb, each set past what a healthy server does every day. They warn and never
// fail: whether a session may be ended is a question for whoever started it.
const (
	// idleWarn is a session that began a transaction, went quiet and did not end it.
	// Between two statements an application takes milliseconds and a person at a prompt
	// minutes; past this the likelier story is a client that forgot, and meanwhile it
	// keeps every lock it took and may keep vacuum from every row that has died since.
	idleWarn = 10 * time.Minute

	// oldXactWarn is a transaction of any kind, one hard at work included. A report runs
	// for minutes or an hour and a dump of a large database for a good part of the
	// night, all in one transaction, so nothing shorter than a night is remarkable. One
	// that is still open after it has kept vacuum from its database for a working day.
	oldXactWarn = 8 * time.Hour

	// lockWaitWarn is the longest a session has waited for a lock another one holds. A
	// statement queueing behind another for some seconds is how locks work, and the
	// server itself looks for a deadlock after one (deadlock_timeout); a minute is
	// somebody's request that has timed out.
	lockWaitWarn = time.Minute
)

// sessionFacts are the other sessions of the server, counted as
// max_connections counts them: every client of every database, and not this
// one, which is the session counting. The oldest transaction is the one that
// holds back vacuum and the locks it took, whatever its session is doing now.
//
// A client backend is a session somebody opened. A standby's walsender, an
// autovacuum worker and the workers of logical replication hold transactions and
// locks for as long as their work takes, and nobody left them open.
//
// **A number a role cannot make is not given.** pg_stat_activity shows a role
// every session's row, and fills in type, state, wait event and
// transaction start only for its own unless it holds pg_read_all_stats: the
// sessions of others are rows with nothing in them, a count of the client ones
// among them is a count of this role's own, and it reads as a quiet server when
// it is a blind one. Such a role is told what it cannot see, and not given a
// figure to read as the server's connections, nor a warning about the few it does see.
//
// Asked as USAGE, the privileges the role has, which is how pg_stat_activity
// decides what to show; MEMBER is true of a role that belongs to
// pg_read_all_stats without inheriting its rights, and is shown the same
// blanks. A superuser has every privilege, so the one question covers it.
type sessionFacts struct {
	total, active, idleInTx, waiting, max int64
	seesAll                               bool
	oldest                                openXact
	idle                                  openXact
	longestWait                           *int64
	prepared                              preparedXact
}

// openXact is one session with a transaction open, and how many seconds it has been
// open or, for the one that went idle, idle. The zero value is no such session.
//
// holdsVacuum is whether rows that died since are kept for it, which is what most of
// the harm is: a transaction that has read or written nothing yet, or that has only
// read under READ COMMITTED and gone quiet, keeps none. Never said on a standby, where
// it is the primary's vacuum that would be held, and only with hot_standby_feedback.
type openXact struct {
	pid         *int32
	seconds     *int64
	state       *string
	holdsVacuum *bool
}

func (x openXact) age() time.Duration {
	if x.seconds == nil {
		return 0
	}
	return time.Duration(*x.seconds) * time.Second
}

func (x openXact) doing() string {
	if x.state == nil {
		return ""
	}
	return *x.state
}

// name is which session it is, as pg_terminate_backend takes it.
func (x openXact) name() string {
	if x.pid == nil {
		return "a session"
	}
	return fmt.Sprintf("pid %d", *x.pid)
}

func (x openXact) harm() string {
	if x.holdsVacuum != nil && *x.holdsVacuum {
		return ", holding back vacuum"
	}
	return ""
}

func (x openXact) is(y openXact) bool { return x.pid != nil && y.pid != nil && *x.pid == *y.pid }

// minWaitStartVersion is the release pg_locks says since when a lock is waited for in.
const minWaitStartVersion = 140000

// sessionsSQL reads the sessions in one statement.
//
// The session that went idle leaves out pg_dump: the leader of a parallel dump takes
// the snapshot its workers share and then waits in that transaction for as long as they
// work, which is the healthy half of a backup. It is still counted, and still an old
// transaction once it is one.
//
// A wait on an advisory lock is not counted as one on a lock: the application holds and
// waits for those by a design of its own, a standby scheduler blocked for days behind
// the one that runs among them, and the server's own locks are the ones a statement
// did not ask to wait for.
//
// pg_locks is read only where a session waits. Reading it takes every partition of the
// lock manager for a moment, which a glance repeated on a timer should not ask of a
// server that has nothing to tell. Before PostgreSQL 14 the view does not say since
// when, and the wait is counted and not timed.
func sessionsSQL(versionNum int) string {
	longest := "null::bigint"
	if versionNum >= minWaitStartVersion {
		longest = `case when exists (select from waiting) then
	         (select extract(epoch from now() - min(l.waitstart))::bigint
	            from pg_locks l join waiting using (pid) where not l.granted) end`
	}
	return `
	with s as (
		select pid, state, wait_event_type, wait_event, xact_start, state_change, application_name,
		       not pg_is_in_recovery() and (backend_xid is not null or backend_xmin is not null) as holds
		from pg_stat_activity
		where backend_type = 'client backend' and pid <> pg_backend_pid()
	), waiting as (
		select pid from s where wait_event_type = 'Lock' and wait_event <> 'advisory'
	), oldest as (
		select pid, state, holds, extract(epoch from now() - xact_start)::bigint as seconds
		from s where xact_start is not null order by xact_start limit 1
	), prepared as (
		select gid, database, extract(epoch from now() - prepared)::bigint as seconds
		from pg_prepared_xacts order by prepared, gid limit 1
	), idle as (
		select pid, state, holds, extract(epoch from now() - state_change)::bigint as seconds
		from s where state like 'idle in transaction%' and application_name is distinct from 'pg_dump'
		order by state_change limit 1
	)
	select count(*),
	       count(*) filter (where state = 'active'),
	       count(*) filter (where state like 'idle in transaction%'),
	       (select count(*) from waiting),
	       current_setting('max_connections')::bigint,
	       pg_has_role(current_user, 'pg_read_all_stats', 'USAGE'),
	       (select pid from oldest), (select seconds from oldest), (select state from oldest), (select holds from oldest),
	       (select pid from idle), (select seconds from idle), (select state from idle), (select holds from idle),
	       ` + longest + `,
	       (select gid from prepared), (select database from prepared), (select seconds from prepared)
	from s`
}

func readSessions(ctx context.Context, conn querier, versionNum int) (sessionFacts, error) {
	var s sessionFacts
	err := conn.QueryRow(ctx, sessionsSQL(versionNum)).Scan(&s.total, &s.active, &s.idleInTx, &s.waiting, &s.max, &s.seesAll,
		&s.oldest.pid, &s.oldest.seconds, &s.oldest.state, &s.oldest.holdsVacuum,
		&s.idle.pid, &s.idle.seconds, &s.idle.state, &s.idle.holdsVacuum, &s.longestWait,
		&s.prepared.gid, &s.prepared.database, &s.prepared.seconds)
	return s, err
}

// share is how much of max_connections is taken, floored so that a server at
// 94.9% never reads as the 95% that fails.
func (s sessionFacts) share() int64 {
	if s.max <= 0 {
		return 0
	}
	return s.total * 100 / s.max
}

// hiddenFromRole is the words for what PostgreSQL shows only to a role with more
// rights than this one.
const hiddenFromRole = "hidden from this role"

const noStatsRole = hiddenFromRole + " (needs pg_read_all_stats)"

// connectionsGrade is how close the server is to refusing a connection.
func (s sessionFacts) connectionsGrade() view.Grade {
	switch share := s.share(); {
	case !s.seesAll:
		return ""
	case share >= connectionsFail:
		return gradeFail
	case share >= connectionsWarn:
		return gradeWarn
	}
	return ""
}

func (s sessionFacts) wait() time.Duration {
	if s.longestWait == nil {
		return 0
	}
	return time.Duration(*s.longestWait) * time.Second
}

func (s sessionFacts) waitsTooLong() bool { return s.seesAll && s.wait() >= lockWaitWarn }

func (s sessionFacts) idleTooLong() bool { return s.seesAll && s.idle.age() >= idleWarn }

func (s sessionFacts) openTooLong() bool { return s.seesAll && s.oldest.age() >= oldXactWarn }

// note adds what the sessions say is wrong to the verdict, in the order a person should
// hear it: the connections that are about to be refused, then the session that went
// quiet, which is as often as not what the waiting ones are waiting for.
func (s sessionFacts) note(found *view.Verdict) {
	switch why := fmt.Sprintf("%d%% of max_connections", s.share()); s.connectionsGrade() {
	case gradeFail:
		found.Fail(why)
	case gradeWarn:
		found.Warn(why)
	}
	if s.idleTooLong() {
		found.Warn(s.idle.name() + " idle in transaction for " + format.Duration(s.idle.age()) + s.idle.harm())
	}
	if s.waitsTooLong() {
		longest := " for "
		if s.waiting > 1 {
			longest = ", the longest for "
		}
		found.Warn(format.Count(int(s.waiting), "session", "sessions") + " waiting on a lock" + longest + format.Duration(s.wait()))
	}
	if s.openTooLong() {
		found.Warn(s.oldest.name() + " has had a transaction open for " + format.Duration(s.oldest.age()) + s.oldest.harm())
	}
	if s.prepared.tooLong() {
		found.Warn(s.prepared.warning())
	}
}

// text is the sessions of the server. What is wrong leads it, since a tile has room for
// that or for how many there are.
func (s sessionFacts) text() string {
	if !s.seesAll {
		return noStatsRole
	}
	line := fmt.Sprintf("%d of %d", s.total, s.max)
	if s.connectionsGrade() != "" {
		line += fmt.Sprintf(", %d%%", s.share())
	}
	waits := ""
	switch {
	case s.waitsTooLong():
		waits = fmt.Sprintf("%d waiting %s on a lock", s.waiting, format.Duration(s.wait()))
	case s.waiting > 0:
		waits = fmt.Sprintf("%d waiting on a lock", s.waiting)
	}
	parts := []string{fmt.Sprintf("%d active", s.active)}
	if s.idleInTx > 0 {
		parts = append(parts, fmt.Sprintf("%d idle in transaction", s.idleInTx))
	}
	if s.waitsTooLong() && s.connectionsGrade() == "" {
		line = waits + ", " + line
	} else if waits != "" {
		parts = append(parts, waits)
	}
	return line + " (" + strings.Join(parts, ", ") + ")"
}

func (s sessionFacts) grade() view.Grade {
	if grade := s.connectionsGrade(); grade != "" {
		return grade
	}
	if s.waitsTooLong() {
		return gradeWarn
	}
	return ""
}

// oldestText is the oldest transaction of the server, a session's or a prepared one,
// and beside it the other kind's where that one has been open too long as well.
func (s sessionFacts) oldestText() string {
	switch {
	case !s.prepared.there():
		return s.oldestSessionText()
	case !s.seesAll:
		return s.prepared.text() + "; sessions " + noStatsRole
	case s.oldest.seconds == nil:
		return s.prepared.text()
	case s.prepared.age() <= s.oldest.age():
		if s.prepared.tooLong() {
			return s.oldestSessionText() + "; " + s.prepared.text()
		}
		return s.oldestSessionText()
	case s.idleTooLong():
		return s.idleText() + "; the oldest is " + s.prepared.text()
	case s.openTooLong():
		return s.prepared.text() + "; " + s.oldestSessionText()
	}
	return s.prepared.text()
}

func (s sessionFacts) idleText() string {
	return "idle " + format.Duration(s.idle.age()) + " in a transaction (" + s.idle.name() + ")"
}

func (s sessionFacts) oldestSessionText() string {
	if !s.seesAll {
		return noStatsRole
	}
	if s.oldest.seconds == nil {
		return "none"
	}
	oldest := format.Duration(s.oldest.age())
	if doing := s.oldest.doing(); doing != "" {
		oldest += ", " + doing
	}
	if s.openTooLong() {
		oldest += " (" + s.oldest.name() + ")"
	}
	if !s.idleTooLong() {
		return oldest
	}
	if s.idle.is(s.oldest) {
		return s.idleText() + ", open for " + format.Duration(s.oldest.age())
	}
	return s.idleText() + "; the oldest is " + oldest
}

func (s sessionFacts) oldestGrade() view.Grade {
	if s.idleTooLong() || s.openTooLong() || s.prepared.tooLong() {
		return gradeWarn
	}
	if s.prepared.there() {
		// The row holds a name a client chose, which no word in it may grade.
		return view.GradePlain
	}
	return ""
}

// pairs is the two rows of the glance, and their figures, and what ends a prepared
// transaction left too long: unlike a session's, no process id does.
func (s sessionFacts) pairs(numbers map[string]float64) []view.Pair {
	sessions := view.Pair{Key: "sessions", Value: s.text(), Status: s.grade()}
	oldest := view.Pair{Key: "oldest xact", Value: s.oldestText(), Status: s.oldestGrade()}
	if s.seesAll {
		sessions.Figure, oldest.Figure = "connections_used_percent", "oldest_xact_seconds"
		numbers["connections_used_percent"] = float64(s.share())
		numbers["connections"] = float64(s.total)
		numbers["max_connections"] = float64(s.max)
		numbers["lock_waits"] = float64(s.waiting)
		numbers["oldest_xact_seconds"] = max(s.oldest.age(), s.prepared.age()).Seconds()
	}
	if s.prepared.tooLong() {
		return []view.Pair{sessions, oldest, {Key: "to end it", Value: s.prepared.toEnd(), Status: view.GradePlain}}
	}
	return []view.Pair{sessions, oldest}
}
