package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The rows of one relation, named in the grant.
//
// **The rule this exists to satisfy: a capability whose blast radius cannot
// be named in a grant does not belong on the agent surface.** rta's entire
// consent model rests on a call having a nameable radius — that is what
// Scope is for, and it is why grants are per-record: `kv.get <key>`,
// `s3.object.get <key>`, `net.hosts.toggle <hostname>`. A full database dump
// has no such radius; its single authorized use is "everything", which is
// why keys.backup and kv.copy refuse MCP outright rather than merely asking
// for a grant. One table does have a radius, so this is the shape a bulk read can
// take and still be consented to: `grant allow pg.table.rows --scope
// public.orders` authorizes that relation and nothing beside it.
//
// **Which is not a claim that the named table is the harmless one.** From
// the user: *"almost every table could store sensitive data in a db, not
// only user table"*. Orders carry addresses, events carry payloads,
// application logs carry tokens, and an audit table is a record of who did
// what to whom. There is no safe table to point at, and the per-table scope
// is not sorting them into safe and unsafe — it exists because "this one,
// now, for the next fifteen minutes" is the only thing a person can
// meaningfully consent to about a database. The operator decides whether the
// table they named is one they will hand over; the mechanism's job is to
// make sure that is the only table that moves.
//
// Three gates, and each one is a different question:
//
//   - **Safety: Write**, so an agent is refused it until a person issues a
//     grant. Nothing here mutates and the transaction is READ ONLY, so the
//     class is about disclosure rather than mutation — exactly the reading
//     kv.get gets, whose entire purpose is revealing something and which is
//     classified write for that reason. It also keeps the read-only MCP tier
//     coherent: with no grant, pg answers about health, shape and activity,
//     and hands over no bulk rows.
//   - **NeedsGrant with Scope "table"**, so a person named the relation and
//     the grant expires. Every class above Read costs a grant
//     (grant.Required); the scope is what narrows this one to a relation.
//   - **A bound on rows and on bytes**, refused rather than truncated,
//     because a shortened table is a different answer wearing the right
//     shape.
//
// Why pg.query next door stays Read and ungated, which is a fair thing to
// ask: its result is bounded per call by --limit, and where it matters —
// a profiled connection, i.e. any environment an operator has actually
// named — grant.Required is already true for every call in the namespace,
// pg.query included. The line this draws is magnitude: this is the one
// that says "all of it", and it is the one that has to be asked for.

// maxTableRows is the ceiling on --limit. Above it the byte bound would
// almost always fire first, so a larger number would only ever be an
// invitation to discover that the hard way.
const maxTableRows = 100000

// relation is one resolved, unambiguous relation.
type relation struct {
	oid    uint32
	schema string
	name   string
}

// listed is the relation as a sentence names it: schema.table, each part as a list
// shows a name (names.go).
func (r relation) listed() string {
	return plugin.ListedName(r.schema) + "." + plugin.ListedName(r.name)
}
func (r relation) sanitized() string { return pgx.Identifier{r.schema, r.name}.Sanitize() }

func runTableRows(ctx context.Context, req plugin.Request) (view.View, error) {
	return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
		var out view.View
		// READ ONLY for the reason pg.query is: it makes the safety class a
		// fact the server enforces rather than a claim this code makes. Here
		// it is also the second lock on identifier interpolation — the table
		// name is sanitized before it reaches the string, and if that were
		// ever wrong, the transaction is still one PostgreSQL will not let
		// write.
		err := readOnly(ctx, conn, func(tx pgx.Tx) error {
			rel, verr := resolveRelation(ctx, tx, req)
			if verr != nil {
				return verr
			}
			v, verr := readRows(ctx, tx, req, rel)
			if verr != nil {
				return verr
			}
			out = v
			return nil
		})
		if err != nil {
			// classify passes a view.Error through untouched, so a refusal
			// raised inside the transaction arrives as itself.
			return nil, classify(err, req)
		}
		return out, nil
	})
}

// resolveRelation turns what the caller typed into exactly one relation, or
// refuses.
//
// **Over MCP the name must already be qualified**, and that is the
// interesting rule here rather than a nicety. The grant gate matches the
// caller's argument byte-for-byte against the scope a person wrote, before
// anything looks in the catalogue — so if a bare `orders` were resolved
// afterwards, one grant string would name whichever `orders` the search
// order happened to reach. Drop public.orders and create archive.orders and
// the same unexpired grant now reads a different table. Requiring
// schema.table over MCP makes the string in the ledger and the object read
// the same thing by construction, with no lookup in between to drift.
//
// A person at a terminal keeps the short form: refusing an unqualified name
// is a decision about *whether* a call is allowed, which a
// handler to take from the surface, and the CLI has a human to disambiguate
// for.
func resolveRelation(ctx context.Context, q querier, req plugin.Request) (relation, *view.Error) {
	raw := strings.TrimSpace(req.String("table"))
	schema, name, qualified := strings.Cut(raw, ".")
	if !qualified {
		if req.Surface() == plugin.SurfaceMCP {
			// Refusef, though this reads like validation: the bare name is
			// refused over MCP only, and for a grant-integrity reason — an
			// unqualified name would resolve through whichever schema comes
			// first, so the exact-match grant a person issued and the table
			// actually read could disagree. That is a policy line about
			// who is asking, which is Refusef's test. It names table all the
			// same (view.Error.Input): the bare name is what is refused, and
			// schema.table in that argument is what is sent again.
			return relation{}, view.Refusef("pg.table.unqualified",
				"name the table as schema.table, not %q", raw).
				WithHint("a grant for this name will not help — grants are matched exactly, so " +
					"an unqualified one would follow whichever schema resolves first. For the " +
					"qualified name, " + plugin.AskOperator("grant allow pg.table.rows <schema>."+raw) + "; " +
					nextCall(req, "pg.table.list") + " shows the schema of each table").WithInput("table")
		}
		schema, name = "", raw
	}

	rows, err := q.Query(ctx, `
		select c.oid, n.nspname, c.relname
		from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where c.relname = $1
		  and ($2 = '' or n.nspname = $2)
		  and c.relkind in ('r', 'p', 'v', 'm')
		  and n.nspname not like 'pg\_%' and n.nspname <> 'information_schema'
		order by n.nspname`, name, schema)
	if err != nil {
		return relation{}, classify(err, req)
	}
	defer rows.Close()
	var found []relation
	for rows.Next() {
		var r relation
		if err := rows.Scan(&r.oid, &r.schema, &r.name); err != nil {
			return relation{}, classify(err, req)
		}
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		return relation{}, classify(err, req)
	}

	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return relation{}, view.Errorf("pg.table.missing",
			"%s has no table named %q", req.String("database"), raw).
			WithHint(nextCall(req, "pg.table.list") + " shows what is there — foreign tables and the " +
				"system catalogues are deliberately not read here, since neither has rows " +
				"this database owns").WithInput("table")
	default:
		var where []string
		for _, r := range found {
			where = append(where, r.listed())
		}
		// Ambiguity is refused rather than resolved by precedence, so that a
		// name never quietly means a different table than it did yesterday.
		return relation{}, view.Errorf("pg.table.ambiguous",
			"%q names more than one table", raw).
			WithHint("say which: " + strings.Join(where, ", ")).WithInput("table")
	}
}

// readRows reads the relation, narrowed to the requested columns and bounded
// twice.
func readRows(ctx context.Context, q querier, req plugin.Request, rel relation) (view.View, *view.Error) {
	cols, err := columnsOf(ctx, q, rel.oid)
	if err != nil {
		return nil, classify(err, req)
	}
	if len(cols) == 0 {
		return nil, view.Errorf("pg.table.nocolumns",
			"%s has no readable columns", rel.listed())
	}

	// **--select narrows and can never widen.** A grant is per-record and
	// has no way to say "orders but not the email column", so this is the
	// caller minimising what it asks for rather than a control the operator
	// holds — worth having for exactly that reason, and worth not
	// mistaking for a permission. Every name is checked against the
	// catalogue, so the only identifiers that reach the query are ones
	// PostgreSQL handed back.
	selected := cols
	if want := req.StringSlice("select"); len(want) > 0 {
		selected = nil
		for _, w := range want {
			w = strings.TrimSpace(w)
			if w == "" {
				continue
			}
			if !slices.Contains(cols, w) {
				return nil, view.Errorf("pg.column.missing",
					"%s has no column %q", rel.listed(), w).
					WithHint("it has: " + listedNames(cols)).WithInput("select")
			}
			selected = append(selected, w)
		}
		if len(selected) == 0 {
			selected = cols
		}
	}

	limit := req.Int("limit")
	quoted := make([]string, len(selected))
	for i, c := range selected {
		quoted[i] = pgx.Identifier{c}.Sanitize()
	}
	sql := fmt.Sprintf("select %s from %s", strings.Join(quoted, ", "), rel.sanitized())

	// Ordered by primary key where there is one, so that "the first thousand
	// rows" is the same thousand rows on the next call. Without a key
	// PostgreSQL promises no order at all, and a read that returns a
	// different sample each time is not a read of the table.
	key, err := primaryKeyOf(ctx, q, rel.oid)
	if err != nil {
		return nil, classify(err, req)
	}
	if len(key) > 0 {
		ordered := make([]string, len(key))
		for i, k := range key {
			ordered[i] = pgx.Identifier{k}.Sanitize()
		}
		sql += " order by " + strings.Join(ordered, ", ")
	}
	// One past the bound, so rowsToTable can tell a table that fits exactly
	// from one that overflows.
	sql += " limit $1"

	rows, err := q.Query(ctx, sql, asPsql, limit+1)
	if err != nil {
		return nil, classify(err, req)
	}
	defer rows.Close()

	t, err := rowsToTable(rows, limit)
	switch {
	case errors.Is(err, ErrTooManyRows):
		// limit is the one box: naming fewer columns, which the hint also
		// offered, changes how wide a row is and never how many there are.
		return nil, view.Errorf("pg.table.rows.toomany",
			"%s has more than %s", rel.listed(), format.CountOf(limit, "row")).
			WithHint("raise " + req.Surface().InputName("limit") + " — refused rather " +
				"than shortened, because a truncated table is a different answer wearing " +
				"the right shape. `psql \\copy` is the tool for a whole table").WithInput("limit")
	case errors.Is(err, ErrTooLarge):
		return nil, view.Errorf("pg.table.rows.toolarge",
			"the rows of %s are over the %s a result may be",
			rel.listed(), format.Bytes(maxBytes)).
			WithHint("lower " + req.Surface().InputName("limit") + ", or name the columns you need with " +
				req.Surface().InputName("select") + " — " +
				"one wide column is usually what does this")
	case err != nil:
		return nil, classify(err, req)
	}
	// An empty result is the one answer this capability cannot give on its
	// own: see rlsRefusal.
	if len(t.Rows) == 0 {
		if verr := rlsOf(ctx, q, rel); verr != nil {
			return nil, verr
		}
	}
	return t, nil
}

// rlsOf asks the catalogue whether an empty result might be a policy rather
// than an empty table. A failure to ask is not a failure to read: the
// caveat is an explanation of a result that is already in hand, so a
// catalogue this connection cannot read leaves the table to speak for
// itself rather than turning a successful read into an error.
func rlsOf(ctx context.Context, q querier, rel relation) *view.Error {
	row := q.QueryRow(ctx,
		`select relrowsecurity, relforcerowsecurity from pg_class where oid = $1`, rel.oid)
	if row == nil {
		return nil
	}
	var enabled, forced bool
	if err := row.Scan(&enabled, &forced); err != nil {
		return nil //nolint:nilerr // deliberate, and the doc comment says why: a catalogue this connection cannot read leaves the table to speak for itself rather than failing a read that worked
	}
	return rlsRefusal(rel, enabled, forced)
}

// rlsRefusal turns an empty read of a row-level-security table into the
// answer it actually is.
//
// **PostgreSQL enforces row-level security by narrowing the query, not by
// refusing it.** A policy that matches nothing for this role returns zero
// rows and no error — the same shape an empty table returns — on the one
// capability whose entire job is to show what is in a table. So an operator
// who granted pg.table.rows to look at a table, and got a well-formed table
// with the right headers and no rows, was told it is empty when a
// tenant-isolation policy keyed off a session setting rta never sets had
// filtered every row away.
//
// Refused rather than annotated, for the reason the row and size bounds a
// few lines up are refused: a result that is not the table's contents is a
// different answer wearing the right shape, and a view.Table has nowhere to
// say which one it is holding.
//
// The query it offers is for the table this call read, schema included, with
// both names as the SQL literals they are: a table called it's, or one that
// shares its name with another schema's, was a query that failed or listed
// somebody else's policies.
func rlsRefusal(rel relation, enabled, forced bool) *view.Error {
	if !enabled {
		return nil
	}
	hint := "either the table is empty or a policy filtered every row away, and this cannot tell " +
		"which — `select * from pg_policies where schemaname = " + sqlLiteral(rel.schema) +
		" and tablename = " + sqlLiteral(rel.name) + "` names the policies, " +
		"and a role they admit reads what they admit"
	if forced {
		hint += ". FORCE ROW LEVEL SECURITY is set, so the policies apply to the table's owner too"
	}
	return view.Errorf("pg.table.rows.rls",
		"%s returned no rows, and row-level security is enabled on it", rel.listed()).
		WithHint(hint)
}

// columnsOf lists a relation's live columns in declaration order.
func columnsOf(ctx context.Context, q querier, oid uint32) ([]string, error) {
	rows, err := q.Query(ctx, `
		select a.attname from pg_attribute a
		where a.attrelid = $1 and a.attnum > 0 and not a.attisdropped
		order by a.attnum`, oid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// primaryKeyOf returns the primary key's columns in key order, or nothing.
func primaryKeyOf(ctx context.Context, q querier, oid uint32) ([]string, error) {
	rows, err := q.Query(ctx, `
		select a.attname
		from pg_index ix
		  cross join lateral unnest(ix.indkey::smallint[]) with ordinality as k(attnum, ord)
		  join pg_attribute a on a.attrelid = ix.indrelid and a.attnum = k.attnum
		where ix.indrelid = $1 and ix.indisprimary
		order by k.ord`, oid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// sqlLiteral is s as a standard-conforming string literal, for a query a hint
// hands to a reader to paste. A name that does not read as itself is written
// in SQL's own escape (sqlnames.go), as the schema description writes it: the
// renderer strips an escape sequence from a hint on the way to the terminal, so
// the literal that was pasted would name another table's policies.
func sqlLiteral(s string) string {
	if !readsAsItself(s) {
		return unicodeEscaped(s, '\'')
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
