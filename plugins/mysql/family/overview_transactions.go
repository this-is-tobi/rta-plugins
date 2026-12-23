package family

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// How long is long. The server ends none of the three by itself but the last, so all
// are rules of thumb, each set past what a healthy server does every day. They warn and
// never fail: whether a session may be ended is a question for whoever started it.
const (
	// trxIdleWarn is a session that took locks in a transaction, went quiet and did not
	// end it. Between two statements an application takes milliseconds and a person at a
	// prompt minutes; past this the likelier story is a client that forgot, and every
	// statement that wants one of its rows fails until it is gone.
	//
	// Only one that holds locks. A dump tool that reads through several connections opens
	// a consistent snapshot on each, and some of them sit in it with nothing to do while
	// the last table is read: that is a backup at work, and nobody waits for it.
	trxIdleWarn = 10 * time.Minute

	// trxOldWarn is a transaction of any kind, one hard at work included. A report runs
	// for minutes or an hour and a dump of a large database for a good part of the
	// night, all in one transaction, so nothing shorter than a night is remarkable.
	trxOldWarn = 8 * time.Hour

	// rowLockWarn is the longest a transaction has waited for a row another one holds.
	// innodb_lock_wait_timeout ends a wait after 50 seconds unless somebody changed it,
	// so a wait is graded while there is still one to see, and past the time it takes
	// two statements to get out of each other's way.
	rowLockWarn = 30 * time.Second
)

// transactionFacts is what InnoDB says of the transactions that are open now, less this
// connection's own.
type transactionFacts struct {
	open, waiting       int64
	longestWait, oldest time.Duration
	// idle is the session that has been quiet the longest while its transaction holds
	// locks, and old the one whose transaction is the oldest, each only once it is past
	// its threshold.
	idle, old *openTransaction
}

type openTransaction struct {
	session int64
	age     time.Duration
}

// innodbNow is the present as INNODB_TRX writes a moment.
//
// **InnoDB writes its moments in the zone of the server's machine and not in the
// session's**, which NOW() is in: subtracted as they are, a server started with
// default-time-zone='+00:00' on a machine in New York had every transaction five hours
// old. CONVERT_TZ takes SYSTEM for that zone without the time zone tables loaded.
const innodbNow = `CONVERT_TZ(NOW(), @@session.time_zone, 'SYSTEM')`

// openTransactionsSQL is the one statement a healthy server is asked. A transaction with
// no thread is one the server recovered or one that was prepared by a session that has
// left (XA), which no session can be named for.
const openTransactionsSQL = `
	SELECT COUNT(*), COALESCE(SUM(trx_state = 'LOCK WAIT'), 0),
	       COALESCE(MAX(TIMESTAMPDIFF(SECOND, trx_wait_started, ` + innodbNow + `)), 0),
	       COALESCE(MAX(TIMESTAMPDIFF(SECOND, trx_started, ` + innodbNow + `)), 0)
	  FROM INFORMATION_SCHEMA.INNODB_TRX
	 WHERE trx_mysql_thread_id NOT IN (0, CONNECTION_ID())`

// oldTransactionsSQL is who has the ones that have been open for long: the list of
// sessions is what knows whether one is asleep and since when, and reading it takes a
// lock every new connection wants, so it is read only where there is one to look for.
//
// The threads that apply a source's changes and the event scheduler are the server's
// own, and hold a transaction for as long as their work takes.
const oldTransactionsSQL = `
	SELECT p.ID, TIMESTAMPDIFF(SECOND, t.trx_started, ` + innodbNow + `),
	       p.COMMAND = 'Sleep' AND (t.trx_lock_structs > 0 OR t.trx_rows_modified > 0), p.TIME
	  FROM INFORMATION_SCHEMA.INNODB_TRX t
	  JOIN INFORMATION_SCHEMA.PROCESSLIST p ON p.ID = t.trx_mysql_thread_id
	 WHERE t.trx_mysql_thread_id <> CONNECTION_ID()
	   AND p.USER NOT IN ('system user', 'event_scheduler')
	   AND TIMESTAMPDIFF(SECOND, t.trx_started, ` + innodbNow + `) >= ?
	 ORDER BY t.trx_started`

func readTransactions(ctx context.Context, db *sql.DB) (transactionFacts, error) {
	var (
		t            transactionFacts
		wait, oldest int64
	)
	if err := db.QueryRowContext(ctx, openTransactionsSQL).Scan(&t.open, &t.waiting, &wait, &oldest); err != nil {
		return t, err
	}
	t.longestWait, t.oldest = time.Duration(max(wait, 0))*time.Second, time.Duration(max(oldest, 0))*time.Second
	if t.oldest < trxIdleWarn {
		return t, nil
	}
	rows, err := db.QueryContext(ctx, oldTransactionsSQL, int64(trxIdleWarn/time.Second))
	if err != nil {
		return t, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id, age, inState int64
			forgotten        bool
		)
		if err := rows.Scan(&id, &age, &forgotten, &inState); err != nil {
			return t, err
		}
		if open := time.Duration(age) * time.Second; t.old == nil && open >= trxOldWarn {
			t.old = &openTransaction{id, open}
		}
		quiet := time.Duration(inState) * time.Second
		if forgotten && quiet >= trxIdleWarn && (t.idle == nil || quiet > t.idle.age) {
			t.idle = &openTransaction{id, quiet}
		}
	}
	return t, rows.Err()
}

// sessions are the ones the row names.
func (t transactionFacts) sessions() []int64 {
	var ids []int64
	for _, o := range []*openTransaction{t.idle, t.old} {
		if o != nil && !slices.Contains(ids, o.session) {
			ids = append(ids, o.session)
		}
	}
	return ids
}

// row is the transactions of the server. What is wrong leads it, in the words the
// verdict has, with the session as KILL takes it; how many there are follows where the
// line has room for it.
func (t transactionFacts) row(found *verdict, numbers map[string]float64) view.Pair {
	numbers["open_transactions"] = float64(t.open)
	numbers["lock_waits"] = float64(t.waiting)
	numbers["oldest_transaction_seconds"] = t.oldest.Seconds()
	row := view.Pair{Key: "transactions", Value: "none open", Figure: "oldest_transaction_seconds"}
	if t.open == 0 {
		return row
	}

	var wrong []string
	if t.idle != nil {
		wrong = append(wrong, fmt.Sprintf("session %d idle %s holding locks", t.idle.session, format.Duration(t.idle.age)))
	}
	if t.waiting > 0 && t.longestWait >= rowLockWarn {
		wrong = append(wrong, fmt.Sprintf("%d waiting %s on a row lock", t.waiting, format.Duration(t.longestWait)))
	}
	// A session that went quiet and is the oldest as well is one finding.
	if t.old != nil && (t.idle == nil || t.idle.session != t.old.session) {
		wrong = append(wrong, fmt.Sprintf("session %d in one transaction for %s", t.old.session, format.Duration(t.old.age)))
	}

	open := fmt.Sprintf("%d open", t.open)
	if len(wrong) == 0 {
		row.Value = open + ", the oldest for " + format.Duration(t.oldest)
		if t.waiting > 0 {
			row.Value += fmt.Sprintf(", %d waiting on a row lock", t.waiting)
		}
		return row
	}
	row.Status = gradeWarn
	for _, what := range wrong {
		found.Warn(what)
	}
	row.Value = strings.Join(wrong, ", ")
	if whole := row.Value + ", " + open; len([]rune(whole)) <= valueWidth {
		row.Value = whole
	}
	row.Value = fit(row.Value, valueWidth)
	return row
}

// transactionsRow is the row for what InnoDB is doing, and nil on a server without it.
//
// INNODB_TRX takes the PROCESS privilege, which an application's account has not. How
// many wait on a row lock is a counter any account may read, so that much is still
// said, without a grade: a count with no time to it is how locks work.
func (o overviewFacts) transactionsRow(req plugin.Request, found *verdict, numbers map[string]float64) *view.Pair {
	const key = "transactions"
	switch {
	case o.withoutInnoDB():
		return nil
	case o.trxErr == nil:
		row := o.trx.row(found, numbers)
		return &row
	case !isDenied(o.trxErr):
		found.Unread(key)
		return &view.Pair{Key: key, Value: view.CouldNotRead(classify(o.trxErr, req).Message)}
	}
	found.hidden = append(found.hidden, key)
	row := view.Pair{Key: key, Value: hiddenFromAccount + " (needs PROCESS)"}
	if o.info.lockWaitsKnown {
		numbers["lock_waits"], row.Figure = float64(o.info.lockWaits), "lock_waits"
		if o.info.lockWaits > 0 {
			row.Value = fmt.Sprintf("%d waiting on a row lock, the rest needs PROCESS", o.info.lockWaits)
		}
	}
	return &row
}

// withoutInnoDB is whether the server told its counters and has none of InnoDB's.
func (o overviewFacts) withoutInnoDB() bool { return o.countersErr == nil && !o.info.lockWaitsKnown }
