package main

import (
	"context"
	"os"
	"os/exec"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"

	"github.com/this-is-tobi/rta/pkg/view"
)

// ending is what becomes of a statement whose context is over, on the connection of one call.
//
// **A statement runs on without its client.** PostgreSQL looks for it when it has something to
// send, so a query that reads for an hour and returns one row runs for the hour, whoever has
// gone. It stops for a request to cancel, which goes over a connection of its own.
//
// **A call that was stopped waits for the server to say so.** By itself the driver answers its
// caller at once and asks the server in the background, which was all the time it had: the
// process of a plugin ends with the command that started it, and did before the request had
// left. What the server says to it is on the connection of the statement, a moment after the
// request, and is all there is to wait for. That it closes the two connections as well comes
// half a second to a second late, each, through a `kubectl port-forward`, and a statement that
// had ended after 15 ms held its call for two seconds. A server that says nothing, or gave no
// key to cancel with, has as long as for a connection, and less in a plugin that rta closes
// (pkg/sdk).
//
// **What the call gives up by itself, it goes on from.** A read with a time limit of its own and
// a result over its bound end as the driver has it, for there is somebody waiting for what the
// call has to say.
type ending struct {
	call context.Context
	conn *pgconn.PgConn
	ctxwatch.Handler
}

func (e *ending) HandleCancel(ctx context.Context) {
	e.Handler = &pgconn.DeadlineContextWatcherHandler{Conn: e.conn.Conn()}
	if e.call.Err() != nil {
		e.Handler = &pgconn.CancelRequestContextWatcherHandler{Conn: e.conn, DeadlineDelay: connectTimeout}
	}
	e.Handler.HandleCancel(ctx)
}

// open connects for one call, whose context ctx is.
func open(ctx context.Context, cfg *pgx.ConnConfig) (*pgx.Conn, error) {
	cfg.BuildContextWatcherHandler = func(conn *pgconn.PgConn) ctxwatch.Handler {
		return &ending{call: ctx, conn: conn}
	}
	return pgx.ConnectConfig(ctx, cfg)
}

// hangUp closes conn, whether or not its call was stopped: with a context that is over, the
// driver would ask the server to cancel once more, where nothing runs any longer.
func hangUp(ctx context.Context, conn *pgx.Conn) { _ = conn.Close(context.WithoutCancel(ctx)) }

// resultOf runs sql, and has what it returns as a table of at most bound rows (rowsToTable).
//
// A result that is refused is given up, and not read to its end: closed as it is, the rest of
// it would still be received, and a query of a table of twenty million rows took four seconds
// to be told that it has more than ten.
func resultOf(ctx context.Context, q querier, bound int, sql string, args ...any) (view.Table, error) {
	ctx, giveUp := context.WithCancel(ctx)
	defer giveUp()
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return view.Table{}, err
	}
	defer rows.Close()
	t, err := rowsToTable(rows, bound)
	if err != nil {
		giveUp()
	}
	return t, err
}

// asAtCtrlC has cmd, one of PostgreSQL's own clients, end the way it does for a person at a
// terminal: each of them asks the server to cancel what it runs, and then goes. Killed, which is
// what becomes of a command otherwise, it says nothing, and an index that a restore had begun to
// build was built to its end with the locks that takes, for a client that had gone.
func asAtCtrlC(cmd *exec.Cmd) *exec.Cmd {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = connectTimeout
	return cmd
}
