package family

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strconv"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// callMark is a comment to put before the statement of one call. The server reads past it, and
// has it in the process list, where it tells the call from every other one.
func callMark() string { return "/* rta " + rand.Text() + " */ " }

// stopRunning has the server give up the statement of a call that was stopped itself: the one
// behind mark, in the session hello was read from. cfg is what the call connected with.
//
// **A statement runs on without its client.** The server looks for its client when it has a
// row to send, so a query that reads for an hour and returns one runs for the hour, whoever
// has gone, and a caller that asks again has two of them on the server. The driver closes its
// socket and says nothing. What stops the statement is a KILL from another connection, as the
// mysql client sends one at Ctrl-C.
//
// **The other connection can end somewhere else.** One address may stand for several servers,
// and on another one the id is somebody else's. So the server is asked first whether its
// session of that number is at this very call, which an account may ask about its own sessions
// with no privilege. Nothing is sent where it is not, nor through a proxy that would take the
// number for a session of its own (serverHello). While a function runs a statement of its own, the
// server lists that one in place of the call's, and then the call runs on as it did.
//
// **It is asked about the mark, and never sent the statement.** This connection is in no READ
// ONLY transaction, and the statement is the caller's. Quoted in a question, it ends the quotes
// itself on a server that reads the session in another character set than the driver writes, as
// one whose init_connect says GBK does, and the rest of it runs as a statement of its own.
//
// **Not through a forward.** That ends with the call too, and what answers on its port from
// then on is whatever this machine runs that was waiting for it. It would be sent the password.
//
// Nothing says how it went: nobody is left to read it. A plugin that rta closes has little
// time for this (pkg/sdk), and one that goes on running has what any connection gets.
func stopRunning(ctx context.Context, req plugin.Request, cfg *mysql.Config, hello *serverHello, mark string) {
	id, known := hello.connectionID()
	if !known || req.Tunnel() != plugin.TunnelNone {
		return
	}
	session := strconv.FormatUint(uint64(id), 10)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), connectTimeout)
	defer cancel()
	again := hello.again()
	cfg.DialFunc = again.dial
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return
	}
	// Not open, whose ping is one more wait for the server.
	db := sql.OpenDB(connector)
	defer func() { _ = db.Close() }()
	conn, err := db.Conn(ctx)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()

	var server int64
	var running bool
	if conn.QueryRowContext(ctx, stillRunningSQL+session+" AND INFO LIKE '"+mark+"%'").Scan(&server, &running) != nil || !running {
		return
	}
	if number, known := again.connectionID(); !known || int64(number) != server {
		return
	}
	_, _ = conn.ExecContext(ctx, cancelSession.statement+session)
}

// stillRunningSQL is the number the server has for the connection that asks, and whether there
// is a session such as what follows it says.
const stillRunningSQL = "SELECT CONNECTION_ID(), COUNT(*) > 0 FROM INFORMATION_SCHEMA.PROCESSLIST WHERE ID = "
