package main

import (
	"context"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// preparedXact is the oldest transaction somebody prepared (PREPARE TRANSACTION) and
// nobody has ended. The zero value is none, which is every server that leaves
// max_prepared_transactions at its 0.
//
// It holds its locks and holds back vacuum as an open one does, and it has no session:
// pg_stat_activity does not list it, closing connections does not end it and neither
// does restarting the server, so the coordinator that forgot it is the one thing that
// ever would have. Any role may see it, whatever it may see of the sessions.
//
// Its age is since it was prepared, which is all the server keeps.
type preparedXact struct {
	gid, database *string
	seconds       *int64
}

func (x preparedXact) there() bool { return x.gid != nil && x.database != nil && x.seconds != nil }

func (x preparedXact) age() time.Duration {
	if !x.there() {
		return 0
	}
	return time.Duration(*x.seconds) * time.Second
}

// tooLong is the bound of a transaction of any kind. A coordinator that works ends its
// own in the time of a round trip, but one that is down for an hour comes back and does.
func (x preparedXact) tooLong() bool { return x.age() >= oldXactWarn }

func (x preparedXact) text() string {
	return format.Duration(x.age()) + ", prepared (" + plugin.ListedName(*x.gid) + " in " + plugin.ListedName(*x.database) + ")"
}

func (x preparedXact) warning() string {
	return "transaction " + plugin.ListedName(*x.gid) + " has been prepared in " + plugin.ListedName(*x.database) +
		" for " + format.Duration(x.age()) + ", holding back vacuum"
}

func (x preparedXact) toEnd() string {
	return endsPrepared(*x.gid) + ", in " + plugin.ListedName(*x.database) + ", by its owner or a superuser"
}

// endsPrepared is the two statements that end the prepared transaction gid. Which one is
// not rta's to say: the coordinator told the others to commit, or it did not.
func endsPrepared(gid string) string {
	return "COMMIT PREPARED " + sqlLiteral(gid) + " or ROLLBACK PREPARED " + sqlLiteral(gid)
}

const preparedSQL = `
	select gid, database, owner, extract(epoch from now() - prepared)::bigint
	from pg_prepared_xacts order by prepared, gid limit $1`

// preparedTable is the oldest of them for the page, as many as it lists sessions.
func preparedTable(ctx context.Context, conn querier, req plugin.Request) (view.View, error) {
	rows, err := conn.Query(ctx, preparedSQL, overviewActivityLimit)
	if err != nil {
		return nil, classify(err, req)
	}
	defer rows.Close()
	t, err := rowsToTable(rows, overviewActivityLimit)
	if err != nil {
		return nil, classify(err, req)
	}
	for i, row := range t.Rows {
		t.Rows[i] = append(row, endsPrepared(row[0]))
	}
	t.Columns = []view.Column{
		{Name: "Name", Kind: view.KindName, Role: view.RoleTitle},
		{Name: "Database", Kind: view.KindName},
		{Name: "Owner", Kind: view.KindName, Priority: 1},
		{Name: "Prepared for", Kind: view.KindDuration},
		{Name: "To end it", Priority: 2},
	}
	typed(&t)
	return t, nil
}
