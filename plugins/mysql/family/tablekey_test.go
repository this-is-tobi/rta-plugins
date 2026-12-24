package family

import (
	"database/sql/driver"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Enter on a table opens its columns and keys. What the key can fill is the input its
// target takes by its place, so the table is that one and not a flag, and it is what the
// row calls Table.
func TestEnterOnATableOpensItsColumns(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		list := capabilityByID(t, engine.NS+".table.list")
		want := []plugin.Action{{Key: "enter", Label: "show", Target: engine.NS + ".schema",
			Source: plugin.ActionRow, Bare: true}}
		if !reflect.DeepEqual(list.Actions, want) {
			t.Fatalf("actions = %+v\nwant      %+v", list.Actions, want)
		}
		target := capabilityByID(t, engine.NS+".schema")
		f, _ := fieldNamed(target, "table")
		if !f.Positional || !f.Seedable() {
			t.Errorf("%s takes its table as %+v, which a row cannot fill", target.ID, f)
		}
		// The database the listing was read in goes along by its name, since the
		// rows do not say it.
		here, _ := fieldNamed(list, "schema")
		there, _ := fieldNamed(target, "schema")
		if here.Type != there.Type || here.Config != there.Config || here.Name == "" {
			t.Errorf("schema is %+v on the list and %+v on what it opens", here, there)
		}

		db := fakeDB(t, []string{"TABLE_NAME", "TABLE_TYPE", "ENGINE", "TABLE_ROWS", "SIZE"},
			[][]driver.Value{{"orders", "BASE TABLE", "InnoDB", int64(3), int64(4096)}})
		v, err := tableTable(t.Context(), db, req(t, list.ID, map[string]any{"schema": "shop"}))
		if err != nil {
			t.Fatal(err)
		}
		if first := v.(view.Table).Columns[0]; first.Name != "Table" || first.Kind != view.KindName {
			t.Errorf("the first column is %+v, want the table by its name", first)
		}
	})
}

// On a command line the table is an argument, so what a cut description says to give is
// written as one and not as a flag there is none of.
func TestACutDescriptionNamesTheTableAsTheCallerGivesIt(t *testing.T) {
	db := fakeDB(t, []string{"TABLE_NAME", "COLUMN_NAME", "COLUMN_TYPE", "IS_NULLABLE", "COLUMN_KEY", "EXTRA"},
		[][]driver.Value{
			{"customers", "id", "bigint", "NO", "PRI", ""},
			{"orders", "id", "bigint", "NO", "PRI", ""},
		})
	for surface, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "raise --limit or name one with <table>",
		plugin.SurfaceMCP: `raise the "limit" argument or name one with the "table" argument`,
	} {
		v, err := schemaTree(t.Context(), db,
			req(t, "mysql.schema", map[string]any{"schema": "shop", "limit": 1}).WithSurface(surface))
		if err != nil {
			t.Fatal(err)
		}
		if page, wrapped := v.(view.Sections); wrapped {
			v = page.Items[0].View
		}
		children := v.(view.Tree).Roots[0].Children
		if got := children[len(children)-1].Detail; !strings.HasSuffix(got, want) {
			t.Errorf("%v: %q, want it to end %q", surface, got, want)
		}
	}
}
