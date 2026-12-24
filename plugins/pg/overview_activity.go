package main

import (
	"context"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// blockersNamed is how many of the sessions in the way of one are named. A lock
// everybody wants has everybody who came earlier in the way too, and the ones that
// matter are at the head.
const blockersNamed = 3

// activitySection is the overview's list of sessions, which a key on its rows names.
const activitySection = "activity"

// overviewActivitySQL is what the sessions of the server are doing, for the page of
// pg.overview: the ones the glance counts, with the longest transaction first, since
// that is the one the rest are held up by, and an idle session left out, since a pool
// keeps dozens and they hold nothing.
//
// **It never asks for the text of a statement.** A running query is a place a value
// hides — `select * from patients where mrn = '...'` is a row of somebody's data
// wearing a WHERE clause — and pg.overview is Read because state, age and what a
// session waits for are values nobody stored. pg.activity has the text and is Write for
// it. Left out of the SQL and not trimmed off a table that already holds it: that is
// the kind of protection that lasts until somebody logs the intermediate, and a column
// nobody asked for never crosses the connection.
//
// Every database, as max_connections and the vacuum a transaction holds back are the
// server's: the session in the way is as often as not in another database than the one
// connected to. The type is NULL for a session the role may not see into, which is
// listed all the same and says so, since a page that left it out would read as a server
// with nobody on it.
//
// **pg_blocking_pids is asked for the sessions that wait on a lock and no other**, after
// the limit: each call takes the lock manager's partitions for itself, and the
// documentation warns of calling it often. Zero is its way of saying a prepared
// transaction, which has no process. What a session is behind includes the ones that
// queue before it, so the ones that wait for nothing themselves, which is where ending
// one helps, are named first.
const overviewActivitySQL = `
	with everyone as (
		select pid, datname, usename, application_name, state, wait_event_type, wait_event, xact_start, backend_type, backend_start
		from pg_stat_activity
	), s as (
		select * from everyone
		where datname is not null and pid <> pg_backend_pid()
		  and coalesce(backend_type, 'client backend') = 'client backend'
		  and state is distinct from 'idle'
		order by xact_start nulls last, pid
		limit $1
	)
	select s.pid, s.datname, s.usename, s.application_name,
	       coalesce(s.state, '` + hiddenSession + `'),
	       extract(epoch from now() - s.xact_start)::bigint,
	       concat_ws(' ', s.wait_event_type, s.wait_event),
	       case when s.wait_event_type = 'Lock' then (
	         select string_agg(b.who, ', ' order by b.n) filter (where b.n <= $2)
	                || case when count(*) > $2 then ', ' || count(*) - $2 || ' more' else '' end
	         from (
	           select case when p.pid = 0 then 'a prepared transaction'
	                       else p.pid || coalesce(' (' || nullif(e.backend_type, 'client backend') || ')', '') end as who,
	                  row_number() over (order by e.wait_event_type is not distinct from 'Lock', e.xact_start, p.pid) as n
	           from (select distinct unnest(pg_blocking_pids(s.pid)) as pid) p left join everyone e on e.pid = p.pid
	         ) b) end,
	       ` + connectedText + `
	from s
	order by s.xact_start nulls last, s.pid`

func overviewActivity(ctx context.Context, conn querier, req plugin.Request) (view.View, error) {
	rows, err := conn.Query(ctx, overviewActivitySQL, overviewActivityLimit, blockersNamed)
	if err != nil {
		return nil, classify(err, req)
	}
	defer rows.Close()
	t, err := rowsToTable(rows, overviewActivityLimit)
	if err != nil {
		return nil, classify(err, req)
	}
	// A short line keeps what a person acts on: which process, what it is doing and for
	// how long, and which one is in its way. When it connected is what a key hands over
	// beside the process id (session.go), from a row that does not draw it too.
	t.Columns = []view.Column{
		{Name: "PID", Kind: view.KindNumber},
		{Name: "Database", Kind: view.KindName, Priority: 2},
		{Name: "User", Kind: view.KindName, Priority: 1},
		{Name: "Application", Priority: 3},
		{Name: "State", Kind: view.KindStatus},
		{Name: "Open for", Kind: view.KindDuration},
		{Name: "Waiting on", Kind: view.KindStatus},
		{Name: "Blocked by"},
		{Name: "Connected", Kind: view.KindTimestamp, Priority: 4},
	}
	typed(&t)
	t.Empty = "no session is doing anything"
	return t, nil
}
