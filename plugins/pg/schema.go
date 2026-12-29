package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The schema description, and the one rule that makes it safe to hand to an agent.
//
// **"Zero rows" is not "zero values", and the difference is where a schema
// description leaks.** A default expression can be `'sk_live_51H...'`. A check
// constraint can be `region in ('eu-west-1','classified-3')`. A view body
// carries whatever WHERE clause somebody wrote, a function body can carry a
// dblink connection string with a password in it, and a partial index's
// predicate is a WHERE clause by another name. None of those is a row, and
// every one of them is a value.
//
// So the rule here is mechanical rather than clever: **an expression is a
// place a value can hide, so no expression crosses.** Names, types,
// nullability, key and foreign-key column lists — all of which are shape —
// and nothing that PostgreSQL would have to evaluate. It needs no parsing,
// no heuristics and no guessing at what looks sensitive, which matters
// because scanning text for secrets is the game nobody wins; the same reason
// pg.query leaves a write to the server to refuse, and looks for none in the
// SQL.
//
// What it costs: the output is a description, not a restorable dump. That is
// said out loud in the header rather than left for somebody to discover when
// psql rejects it, and the header names `pg_dump --schema-only` for the
// person who wants the rest. Everything dropped is *counted*, because a description
// that silently omits things reads exactly like a database that does not
// have them — the same defect view.Table.Page existed to fix for listings.
//
// Why it needs no grant, while pg.table.rows does: an agent holding pg.query
// can already `select table_name, column_name, data_type from
// information_schema.columns`, so refusing this would be theatre rather than
// a boundary. It discloses what a caller could already assemble, in one call
// instead of several — which is exactly the argument vault.kv.tree makes,
// including its better half: the ledger gets one line
// reading "described the schema" instead of a dozen catalogue queries
// nobody will reconstruct.

// maxSchemaTables bounds the walk. A schema with more tables than this is a
// generated one — per-tenant tables, partitions by day — and drawing all of
// them is neither useful nor cheap.
const maxSchemaTables = 500

// querier is whatever the catalogue queries and the views built from them run
// against: a connection, or the read-only transaction the rows read insists on.
// Both satisfy it, and so does a test's script of answers, which is why no view
// asks for more than this: what a view does with a name the server returned is
// testable without a server.
type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type schemaColumn struct {
	name    string
	typ     string
	notNull bool
	// expr records that this column has a default or generation expression,
	// which is the thing this dump does not carry. Kept as a flag rather than
	// as the text, so the value has no way to reach the output at all.
	expr bool
}

type schemaTable struct {
	name string
	// partitioned tables are declared with PARTITION BY, and the difference
	// matters to anybody reading the shape.
	partitioned bool
	columns     []schemaColumn
	// keys holds PRIMARY KEY and UNIQUE definitions, which are column lists.
	keys []string
	// foreign holds FOREIGN KEY definitions, emitted as ALTER after every
	// table so that a cycle between two tables is not an ordering problem.
	foreign []string
	indexes []schemaIndex
}

// schemaIndex is one index of a table. A failed CREATE INDEX CONCURRENTLY
// leaves one behind that no query uses and that, unique, vouches for nothing
// already in the table; its definition reads like any other's.
type schemaIndex struct {
	def     string
	invalid bool
}

// dropped counts what the structure rule left out, per kind. Every field
// here is a sentence in the header: an omission nobody is told about is
// indistinguishable from an absence.
type dropped struct {
	defaults int
	checks   int
	excludes int
	indexes  int
	views    int
	matviews int
	foreign  int
	routines int
	triggers int
	// truncated is a flag rather than a count on purpose: the walk reads one
	// table past the limit and stops, so it knows there is more and does not
	// know how much. Counting to one and printing "1 further table" would be
	// a number, and a wrong one.
	truncated bool
}

func runSchema(ctx context.Context, req plugin.Request) (view.View, error) {
	return withConn(ctx, req, func(ctx context.Context, conn *pgx.Conn) (view.View, error) {
		var out view.View
		err := readOnly(ctx, conn, func(tx pgx.Tx) error {
			// PostgreSQL leaves the schema off a name its search path reaches, so
			// a key of billing.orders to public.users read REFERENCES users(id)
			// beside a billing.users that is another table. With no path every
			// name comes with its schema, which is how pg_dump asks. Local to the
			// transaction, so a pooler's connection goes back as it was.
			if _, err := tx.Exec(ctx, "set local search_path = ''"); err != nil {
				return err
			}
			var err error
			out, err = schemaDDL(ctx, tx, req)
			return err
		})
		if err != nil {
			return nil, classify(err, req)
		}
		return out, nil
	})
}

// unknownSchema is the refusal for a schema this role cannot see or that is
// not there, or nil when it is. It is the one answer both the dump and the
// table listing give, so a name that is wrong reads the same wherever it is
// typed. It names the schema input (view.Error.Input), which pg.schema,
// pg.table.list and pg.overview each declare under that name; a caller that
// called it something else would have to name its own.
func unknownSchema(ctx context.Context, q querier, req plugin.Request, schema string) *view.Error {
	names, err := schemaNames(ctx, q)
	if err != nil {
		return classify(err, req)
	}
	if slices.Contains(names, schema) {
		return nil
	}
	e := view.Errorf("pg.schema.missing", "%s has no schema named %q that this role may use",
		req.String("database"), schema).WithInput("schema")
	if len(names) == 0 {
		return e.WithHint("this role can see no schemas at all in this database — " +
			nextCall(req, "pg.status") + " shows which role the connection is using")
	}
	return e.WithHint("the schemas this role may use there: " + listedNames(names))
}

func schemaDDL(ctx context.Context, q querier, req plugin.Request) (view.View, error) {
	// The config key is pg.table.list's, where nothing named means every schema. One
	// description is of one schema, so here it means the one a database is made with.
	schema := cmp.Or(strings.TrimSpace(req.String("schema")), "public")
	only := strings.TrimSpace(req.String("table"))

	// The membership check before the walk, so "no such schema" is answered
	// as itself rather than as an empty dump — which reads as "this schema
	// has nothing in it" and sends somebody looking for a permissions
	// problem that is not there.
	if verr := unknownSchema(ctx, q, req, schema); verr != nil {
		return nil, verr
	}

	tables, om, err := readSchema(ctx, q, schema, only, req.Int("limit"))
	if err != nil {
		return nil, classify(err, req)
	}
	if only != "" && len(tables) == 0 {
		return nil, view.Errorf("pg.table.missing", "schema %s has no table named %q", quotedName(schema), only).
			WithHint(nextCall(req, "pg.table.list", plugin.Arg{Name: "schema", Value: schema}) + " shows what is there. " +
				"It lists a materialized view too, which is not described here, since its definition is a query; and " +
				req.Surface().InputName("schema") + " names another schema").WithInput("table")
	}

	body := renderDDL(req, schema, tables, om)
	// The same ceiling every result set here answers to, for the same
	// reason: a description the host would refuse over MCP is refused here
	// first, under a code of this capability's and the input that fixes it
	// (maxBytes says how far under the host's limit this is held).
	if len(body) > maxBytes {
		return nil, view.Errorf("pg.schema.toolarge",
			"the description of schema %s is %s, over the %s a result may be",
			quotedName(schema), format.Bytes(len(body)), format.Bytes(maxBytes)).
			WithHint("lower " + req.Surface().InputName("limit") + " to describe fewer tables, or use " +
				"`pg_dump --schema-only` for a schema this large").WithInput("limit")
	}
	return view.Text{Body: body, Syntax: "sql"}, nil
}

// schemaNames lists the schemas this role can see, minus PostgreSQL's own.
func schemaNames(ctx context.Context, q querier) ([]string, error) {
	rows, err := q.Query(ctx, `
		select nspname from pg_namespace
		where nspname not like 'pg\_%' and nspname <> 'information_schema'
		  and has_schema_privilege(oid, 'USAGE')
		order by nspname`)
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

// readSchema assembles the structure of one schema in four catalogue queries, or of the
// one table of it that only names.
func readSchema(ctx context.Context, q querier, schema, only string, limit int) ([]schemaTable, dropped, error) {
	var om dropped
	if limit <= 0 || limit > maxSchemaTables {
		limit = maxSchemaTables
	}

	// One past the limit, so a schema that fits exactly is not reported as
	// truncated — the same reason the object listings read one past theirs.
	rows, err := q.Query(ctx, `
		select c.relname, c.relkind = 'p'
		from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = $1 and c.relkind in ('r', 'p')
		  and ($3 = '' or c.relname = $3)
		order by c.relname
		limit $2`, schema, limit+1, only)
	if err != nil {
		return nil, om, err
	}
	byName := map[string]*schemaTable{}
	var ordered []*schemaTable
	for rows.Next() {
		var t schemaTable
		if err := rows.Scan(&t.name, &t.partitioned); err != nil {
			rows.Close()
			return nil, om, err
		}
		if len(ordered) == limit {
			om.truncated = true
			continue
		}
		ordered = append(ordered, &t)
		byName[t.name] = &t
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, om, err
	}
	if len(ordered) == 0 {
		return nil, om, nil
	}

	names := make([]string, 0, len(ordered))
	for _, t := range ordered {
		names = append(names, t.name)
	}

	// Columns. attidentity and attgenerated join atthasdef because all three
	// are expressions PostgreSQL evaluates; which kind it is does not change
	// whether a value could be sitting in it.
	rows, err = q.Query(ctx, `
		select c.relname, a.attname, format_type(a.atttypid, a.atttypmod),
		       a.attnotnull,
		       a.atthasdef or a.attidentity <> '' or a.attgenerated <> ''
		from pg_class c
		  join pg_namespace n on n.oid = c.relnamespace
		  join pg_attribute a on a.attrelid = c.oid
		where n.nspname = $1 and c.relname = any($2)
		  and a.attnum > 0 and not a.attisdropped
		order by c.relname, a.attnum`, schema, names)
	if err != nil {
		return nil, om, err
	}
	for rows.Next() {
		var table string
		var col schemaColumn
		if err := rows.Scan(&table, &col.name, &col.typ, &col.notNull, &col.expr); err != nil {
			rows.Close()
			return nil, om, err
		}
		if col.expr {
			om.defaults++
		}
		if t := byName[table]; t != nil {
			t.columns = append(t.columns, col)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, om, err
	}

	// Constraints. p/u/f are column lists and cross; c is a CHECK, which is
	// an expression and does not.
	rows, err = q.Query(ctx, `
		select c.relname, con.contype::text, pg_get_constraintdef(con.oid)
		from pg_constraint con
		  join pg_class c on c.oid = con.conrelid
		  join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = $1 and c.relname = any($2)
		  and con.contype in ('p', 'u', 'f', 'c', 'x')
		order by c.relname, con.contype, con.conname`, schema, names)
	if err != nil {
		return nil, om, err
	}
	for rows.Next() {
		var table, kind, def string
		if err := rows.Scan(&table, &kind, &def); err != nil {
			rows.Close()
			return nil, om, err
		}
		t := byName[table]
		switch {
		case kind == "c":
			om.checks++
		case kind == "x":
			om.excludes++
		case t == nil:
		case kind == "f":
			t.foreign = append(t.foreign, def)
		default:
			t.keys = append(t.keys, def)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, om, err
	}

	// Indexes, minus the ones a constraint already declared. A partial index
	// carries a WHERE clause and an expression index carries an expression;
	// both are counted and neither is drawn.
	//
	// The constraint has to be of the kinds that make their index: a foreign
	// key names one too, the index of the table it points at, and a unique
	// index somebody's key relied on was then missing from the description,
	// and counted nowhere.
	rows, err = q.Query(ctx, `
		select c.relname, pg_get_indexdef(ix.indexrelid),
		       ix.indpred is not null or ix.indexprs is not null,
		       not ix.indisvalid
		from pg_index ix
		  join pg_class c on c.oid = ix.indrelid
		  join pg_class i on i.oid = ix.indexrelid
		  join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = $1 and c.relname = any($2)
		  and not exists (select 1 from pg_constraint pc
		                  where pc.conindid = ix.indexrelid and pc.contype in ('p', 'u', 'x'))
		order by c.relname, i.relname`, schema, names)
	if err != nil {
		return nil, om, err
	}
	for rows.Next() {
		var table string
		var idx schemaIndex
		var expr bool
		if err := rows.Scan(&table, &idx.def, &expr, &idx.invalid); err != nil {
			rows.Close()
			return nil, om, err
		}
		if expr {
			om.indexes++
			continue
		}
		if t := byName[table]; t != nil {
			t.indexes = append(t.indexes, idx)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, om, err
	}

	// What else lives here. Not drawn — a view is a query and a routine is a
	// body — but counted, because "this schema has four views you are not
	// seeing" is the difference between a partial answer and a wrong one. Of
	// one table it is that table's triggers alone: the schema's views are not
	// missing from a description of a table.
	err = q.QueryRow(ctx, `
		select
		  (select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace
		     where $2 = '' and n.nspname = $1 and c.relkind = 'v'),
		  (select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace
		     where $2 = '' and n.nspname = $1 and c.relkind = 'm'),
		  (select count(*) from pg_class c join pg_namespace n on n.oid = c.relnamespace
		     where $2 = '' and n.nspname = $1 and c.relkind = 'f'),
		  (select count(*) from pg_proc p join pg_namespace n on n.oid = p.pronamespace
		     where $2 = '' and n.nspname = $1),
		  (select count(*) from pg_trigger tg
		     join pg_class c on c.oid = tg.tgrelid
		     join pg_namespace n on n.oid = c.relnamespace
		     where n.nspname = $1 and ($2 = '' or c.relname = $2) and not tg.tgisinternal)`, schema, only).
		Scan(&om.views, &om.matviews, &om.foreign, &om.routines, &om.triggers)
	if err != nil {
		return nil, om, err
	}

	out := make([]schemaTable, 0, len(ordered))
	for _, t := range ordered {
		out = append(out, *t)
	}
	return out, om, nil
}

// renderDDL writes the description.
//
// Uppercase keywords and PostgreSQL's own spelling of everything it
// generated, because a schema's DDL is a thing operators already read in one
// specific dialect — pg_dump's. The same argument statusView makes for
// pg_size_pretty: where the server has a vocabulary for this, borrowing it
// beats inventing one.
func renderDDL(req plugin.Request, schema string, tables []schemaTable, om dropped) string {
	var b strings.Builder
	about := "schema " + quotedName(schema)
	if only := strings.TrimSpace(req.String("table")); only != "" {
		about = "table " + relation{schema: schema, name: only}.listed()
	}
	fmt.Fprintf(&b, "-- %s of %s on %s\n", about, req.String("database"), req.Reached(address(req)))
	b.WriteString("--\n")
	b.WriteString("-- Structure only: no expression crosses this boundary, because an expression\n" +
		"-- is a place a value can hide. Defaults, check constraints, view and routine\n" +
		"-- bodies and partial-index predicates are omitted by rule, not by inspection.\n" +
		"-- This is a description, not a restorable dump — `pg_dump --schema-only` is the\n" +
		"-- tool when you need the rest.\n")
	if omitted := om.summary(req.Surface()); omitted != "" {
		b.WriteString("--\n-- Not shown: " + omitted + ".\n")
	}
	b.WriteString("\n")

	if len(tables) == 0 {
		fmt.Fprintf(&b, "-- schema %s holds no tables.\n", quotedName(schema))
		return b.String()
	}

	var foreign []string
	for _, t := range tables {
		qualified := sqlIdentifier(schema, t.name)
		fmt.Fprintf(&b, "CREATE TABLE %s (\n", qualified)

		// Aligned on the widest name and type, so a column list reads as a
		// column list rather than as ragged prose.
		//
		// **A type is a name a stranger chose as much as a table is**: whoever
		// may create an enum, a domain or a composite names it, and format_type
		// writes that name between quotes with the escape sequence and the
		// newline still in it, qualified by its schema when it is not on the
		// search path. So it is written out as the server's own statements are.
		var nameW, typeW int
		for _, c := range t.columns {
			nameW = max(nameW, len(sqlIdentifier(c.name)))
			typeW = max(typeW, len(writtenOut(c.typ)))
		}
		// code and note are kept apart all the way to the write, because a
		// trailing `-- ...` swallows whatever follows it on the line. The
		// first version of this appended the note to the line and then
		// joined with ",\n", which commented out every separator and
		// produced DDL that reads correctly and does not parse — the exact
		// failure `cert pem` is tested against with a real PEM decoder.
		type ddlLine struct{ code, note string }
		lines := make([]ddlLine, 0, len(t.columns)+len(t.keys))
		for _, c := range t.columns {
			line := ddlLine{code: fmt.Sprintf("    %-*s %-*s", nameW,
				sqlIdentifier(c.name), typeW, writtenOut(c.typ))}
			if c.notNull {
				line.code += " NOT NULL"
			}
			line.code = strings.TrimRight(line.code, " ")
			if c.expr {
				// Named on the column it belongs to as well as counted in the
				// header: a reader deciding whether they can recreate this
				// table needs to know which column is incomplete, not just
				// that one of them is.
				line.note = "-- default omitted"
			}
			lines = append(lines, line)
		}
		for _, k := range t.keys {
			lines = append(lines, ddlLine{code: "    " + writtenOut(k)})
		}
		for i, l := range lines {
			b.WriteString(l.code)
			if i < len(lines)-1 {
				b.WriteString(",")
			}
			if l.note != "" {
				b.WriteString(" " + l.note)
			}
			b.WriteString("\n")
		}
		b.WriteString(");")
		if t.partitioned {
			// After the terminator, for the same reason: the clause itself is
			// an expression, so the fact is stated rather than the definition
			// given, and stating it must not eat the semicolon.
			b.WriteString(" -- partitioned; PARTITION BY clause omitted")
		}
		b.WriteString("\n")
		for _, idx := range t.indexes {
			b.WriteString(writtenOut(idx.def) + ";")
			if idx.invalid {
				b.WriteString(" -- invalid: no query uses it, and it vouches for no row already there")
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
		for _, f := range t.foreign {
			foreign = append(foreign, fmt.Sprintf("ALTER TABLE %s ADD %s;", qualified, writtenOut(f)))
		}
	}

	// Foreign keys last, all together: two tables referencing each other is
	// ordinary, and inline definitions would make the output depend on an
	// ordering no schema guarantees.
	if len(foreign) > 0 {
		b.WriteString(strings.Join(foreign, "\n") + "\n")
	}
	return b.String()
}

// summary writes the omissions as one sentence, naming only what there was
// something to omit.
func (d dropped) summary(sf plugin.Surface) string {
	var parts []string
	add := func(n int, one, many string) {
		if n == 0 {
			return
		}
		if n == 1 {
			parts = append(parts, "1 "+one)
			return
		}
		parts = append(parts, fmt.Sprintf("%d %s", n, many))
	}
	add(d.defaults, "default expression", "default expressions")
	add(d.checks, "check constraint", "check constraints")
	// An exclusion constraint is operators over expressions, with a predicate
	// of its own, so it is one of the things counted and not drawn.
	add(d.excludes, "exclusion constraint", "exclusion constraints")
	add(d.indexes, "expression or partial index", "expression or partial indexes")
	add(d.views, "view", "views")
	add(d.matviews, "materialized view", "materialized views")
	add(d.foreign, "foreign table", "foreign tables")
	add(d.routines, "routine", "routines")
	add(d.triggers, "trigger", "triggers")
	if d.truncated {
		parts = append(parts, "further tables beyond "+sf.InputName("limit"))
	}
	return strings.Join(parts, ", ")
}
