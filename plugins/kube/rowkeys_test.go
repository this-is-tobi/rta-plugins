package main

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The listing of the contexts is where one is chosen, and the key takes the context of the
// row. It asks first: what it changes is where every later command on this machine goes,
// this plugin's and kubectl's, and the row under the cursor is one line away from another
// cluster's. The answer goes to the footer, and the listing under it is read again with the
// mark on the row it moved to.
func TestAContextIsMadeCurrentFromItsRow(t *testing.T) {
	want := []plugin.Action{{Key: "u", Label: "switch to", Target: "kube.context.set", Source: plugin.ActionRow,
		Seed: map[string]string{"name": "context"}, Confirm: true}}
	declared := map[string]plugin.Capability{}
	for _, c := range Plugin().Capabilities {
		declared[c.ID] = c
	}
	if got := declared["kube.context.list"].Actions; !reflect.DeepEqual(got, want) {
		t.Fatalf("kube.context.list actions = %+v, want %+v", got, want)
	}
	if !declared["kube.context.set"].Flash {
		t.Error("switching opens a page of its own, away from the listing")
	}

	c := newScriptedCluster(t)
	c.write(t, "config.json", twoContexts)
	v, err := runContextList(context.Background(), saReq(plugin.SurfaceTUI, false, nil))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	at := slices.IndexFunc(tbl.Columns, func(col view.Column) bool { return col.Name == want[0].Seed["name"] })
	if at < 0 || len(tbl.Rows) != 2 {
		t.Fatalf("the page draws %+v with %d rows, want a column %q and two rows", tbl.Columns, len(tbl.Rows), want[0].Seed["name"])
	}
	if _, err := runContextSet(context.Background(), saReq(plugin.SurfaceTUI, false, map[string]any{"name": tbl.Rows[1][at]})); err != nil {
		t.Fatal(err)
	}
	if calls := c.calls(t); !slices.ContainsFunc(calls, func(call string) bool { return strings.HasPrefix(call, "config use-context staging") }) {
		t.Errorf("kubectl was asked %q, want the switch to the context of the row", calls)
	}
}
