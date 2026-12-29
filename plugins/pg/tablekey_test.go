package main

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Enter on a table opens what it is made of, on the listing and on the overview's page
// alike. The table is the input a call takes by its place, which is what a row can fill,
// and the schema beside it is read from the row's own column, since one listing holds
// several.
func TestEnterOnATableOpensItsColumns(t *testing.T) {
	want := func(section string) []plugin.Action {
		return []plugin.Action{{Key: "enter", Label: "show", Target: "pg.schema", Source: plugin.ActionRow,
			Bare: true, Section: section}}
	}
	if got := findCapability(t, "pg.table.list").Actions; !reflect.DeepEqual(got, want("")) {
		t.Errorf("pg.table.list: actions = %+v\nwant      %+v", got, want(""))
	}
	if got := findCapability(t, "pg.overview").Actions[:1]; !reflect.DeepEqual(got, want("tables")) {
		t.Errorf("pg.overview: actions = %+v\nwant      %+v", got, want("tables"))
	}

	for name, shape := range map[string]struct{ positional bool }{"table": {true}, "schema": {false}} {
		inputs := findCapability(t, "pg.schema").Inputs
		at := slices.IndexFunc(inputs, func(f plugin.Field) bool { return f.Name == name })
		if at < 0 {
			t.Errorf("pg.schema takes no %s", name)
		} else if f := inputs[at]; f.Positional != shape.positional || !f.Seedable() {
			t.Errorf("pg.schema takes its %s as %+v, which a row cannot fill", name, f)
		}
	}

	q := script{
		statusAnswer(),
		serverAnswer("170006", false),
		primaryAnswer("0/3000148", "000000010000000000000003"),
		{match: "s.sync_state"}, {match: "r.slot_type"},
		{match: "pg_stat_user_tables", cols: []string{"schemaname", "relname", "n_live_tup", "size"},
			rows: [][]any{{"billing", "orders", int64(10), "8 kB"}}},
		activityAnswer(),
	}
	list, err := tableListView(context.Background(), q, reqFor(t, "pg.table.list", nil), true)
	if err != nil {
		t.Fatal(err)
	}
	page, err := detailedOverview(context.Background(), q, reqFor(t, "pg.overview", map[string]any{"detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	items := page.(view.Sections).Items
	at := slices.IndexFunc(items, func(s view.Section) bool { return s.ID == "tables" })
	if at < 0 {
		t.Fatalf("the overview has no section called tables: %+v", items)
	}
	for name, v := range map[string]view.View{"the listing": list, "the overview": items[at].View} {
		columns := v.(view.Table).Columns
		for _, want := range []string{"Schema", "Table"} {
			if !slices.ContainsFunc(columns, func(c view.Column) bool { return c.Name == want && c.Kind == view.KindName }) {
				t.Errorf("%s has no %s that a key could read by its name: %+v", name, want, columns)
			}
		}
	}
}

// A profile fences a schema by naming it: only: {schema: [app]}. pg.schema took its own by
// its place, which no fence can hold, so it described any schema the role could see beside
// a fence written to keep the others out.
func TestASchemaFenceHoldsTheDescriptionToo(t *testing.T) {
	c := findCapability(t, "pg.schema")
	fence := plugin.Fence{"schema": {"app"}}
	if breach := plugin.CheckFence(c, plugin.Inputs{Fence: fence, Caller: map[string]any{}}); breach != nil {
		t.Errorf("a call naming nothing was refused under a one-entry fence: %+v", breach)
	}
	filled := plugin.ResolveRequest(c, plugin.Inputs{Fence: fence, Caller: map[string]any{}}, false, false)
	if got := filled.String("schema"); got != "app" {
		t.Errorf("the fence filled schema = %q, want the one it allows", got)
	}
	if plugin.CheckFence(c, plugin.Inputs{Fence: fence, Caller: map[string]any{"schema": "hr"}}) == nil {
		t.Error("a schema outside the fence was let through")
	}
}

func TestADescriptionThatNamesNoSchemaIsOfPublic(t *testing.T) {
	q := withArgs{script: describing([]any{"orders", false}), sent: new([]sentQuery)}
	v, err := schemaDDL(context.Background(), q, reqFor(t, "pg.schema", nil))
	if err != nil {
		t.Fatal(err)
	}
	if args := q.argsOf(t, "select c.relname, c.relkind = 'p'"); len(args) == 0 || args[0] != "public" {
		t.Errorf("the tables were asked for with %v, want those of public", args)
	}
	if body := v.(view.Text).Body; !strings.HasPrefix(body, `-- schema "public" of `) {
		t.Errorf("the description opens %q", firstLines(body, 1))
	}
}

func describing(tables ...[]any) script {
	return script{
		{match: "select nspname from pg_namespace", cols: []string{"nspname"}, rows: [][]any{{"billing"}, {"public"}}},
		{match: "select c.relname, c.relkind = 'p'", cols: []string{"relname", "partitioned"}, rows: tables},
		{match: "format_type(a.atttypid", rows: [][]any{{"orders", "id", "bigint", true, false}}},
		{match: "pg_get_constraintdef"},
		{match: "pg_get_indexdef"},
		{match: "from pg_proc p", rows: [][]any{{int64(0), int64(0), int64(0), int64(0), int64(0)}}},
	}
}

// One table named is one table described: the server is asked for that one, what is counted
// as left out is what that table leaves out and not its whole schema, and the header says
// which table it is.
func TestOneNamedTableIsDescribedAlone(t *testing.T) {
	q := withArgs{script: describing([]any{"orders", false}), sent: new([]sentQuery)}
	v, err := schemaDDL(context.Background(), q,
		reqFor(t, "pg.schema", map[string]any{"schema": "billing", "table": "orders"}))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	if first, _, _ := strings.Cut(body, "\n"); !strings.HasPrefix(first, "-- table billing.orders of ") {
		t.Errorf("the header is %q, want the table it is about", first)
	}
	if args := q.argsOf(t, "or c.relname = $3)"); !slices.Contains(args, any("orders")) {
		t.Errorf("the tables were asked for with %v, want the one named among them", args)
	}
	if args := q.argsOf(t, "or c.relname = $2) and not tg.tgisinternal"); !slices.Contains(args, any("orders")) {
		t.Errorf("what was left out was counted with %v, want the table among them", args)
	}
	if args := q.argsOf(t, "format_type(a.atttypid"); !reflect.DeepEqual(args, []any{"billing", []string{"orders"}}) {
		t.Errorf("the columns were asked for with %v", args)
	}
}

func TestATableTheSchemaDoesNotHaveIsRefusedByName(t *testing.T) {
	for name, given := range map[string]map[string]any{
		"another name":         {"schema": "billing", "table": "nope"},
		"a name with a schema": {"schema": "billing", "table": "public.orders"},
	} {
		_, err := schemaDDL(context.Background(), describing(), reqFor(t, "pg.schema", given))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "pg.table.missing" || verr.Input != "table" {
			t.Errorf("%s: %+v, want pg.table.missing on table", name, err)
			continue
		}
		if !strings.Contains(verr.Message, "billing") || !strings.Contains(verr.Hint, "--schema billing") ||
			!strings.Contains(verr.Hint, "--schema names another schema") {
			t.Errorf("%s: %s\n%s", name, verr.Message, verr.Hint)
		}
	}
}
