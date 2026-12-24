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

// A backup is asked for from the row of the cluster and from its page, where a person reads
// that there is none or that the last is old. It asks first, being a full copy of a database
// each time, and its answer is a page of its own: where the bytes go, and the call to watch it
// by, are not a line of a footer.
func TestABackupIsRequestedFromTheRowAndFromThePageOfItsCluster(t *testing.T) {
	declared := map[string]plugin.Capability{}
	for _, c := range Plugin().Capabilities {
		declared[c.ID] = c
	}
	onRow := plugin.Action{Key: "B", Label: "back up", Target: "cnpg.backup.request", Source: plugin.ActionRow,
		Seed: map[string]string{"cluster": "Cluster", "namespace": "Namespace"}, Confirm: true}
	onPage := plugin.Action{Key: "B", Label: "back up", Target: "cnpg.backup.request", Source: plugin.ActionSelf,
		Seed: map[string]string{"cluster": "Cluster name"}, Confirm: true}
	if got := declared["cnpg.list"].Actions; !slices.ContainsFunc(got, func(a plugin.Action) bool { return reflect.DeepEqual(a, onRow) }) {
		t.Fatalf("cnpg.list actions = %+v, want %+v among them", got, onRow)
	}
	if got := declared["cnpg.status"].Actions; !reflect.DeepEqual(got, []plugin.Action{onPage}) {
		t.Errorf("cnpg.status actions = %+v, want %+v", got, onPage)
	}
	if declared["cnpg.backup.request"].Flash {
		t.Error("the receipt of a backup is folded into a footer")
	}

	// The two inputs the page of a cluster ran with are the request's by name and type, which
	// is what sends the backup to the cluster of the page and not to one the context's own
	// namespace holds. A line of the page read in the place of one would have to hold the name
	// alone, and none does.
	for _, p := range statusView(healthy(), pointers{}).(view.Sections).Items[0].View.(view.KeyValue).Pairs {
		if strings.EqualFold(p.Key, onPage.Seed["cluster"]) {
			t.Errorf("the page has a line %q, %q, that the key reads as the cluster", p.Key, p.Value)
		}
	}
	for _, name := range []string{"cluster", "namespace"} {
		page, onPage := inputOf(declared["cnpg.status"], name)
		asked, onRequest := inputOf(declared["cnpg.backup.request"], name)
		if !onPage || !onRequest || page.Type != asked.Type {
			t.Errorf("%s is %v on the page and %v on the request, so it does not go along", name, page.Type, asked.Type)
		}
	}

	stub := servesPerNamespace(t, map[string]any{
		"shop": backupItems(aCluster("app-db", "shop")), "crm": backupItems(aCluster("app-db", "crm")),
	}, nil, "")
	v, err := runList(context.Background(), req(map[string]any{"namespace": []string{"shop", "crm"}}))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	given := map[string]any{}
	for input, column := range onRow.Seed {
		at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == column })
		if at < 0 {
			t.Fatalf("the list draws %+v, and no column %q for %s", tbl.Columns, column, input)
		}
		given[input] = tbl.Rows[1][at]
	}
	listed := len(stub.calls())
	recording, sent := recordingKubectl(t, mustJSON(t, aCluster("app-db", given["namespace"].(string))))
	if _, err := runBackupRequest(context.Background(), req(given)); err != nil {
		t.Fatal(err)
	}
	if listed != 2 || !slices.Contains(recording(), "--namespace="+tbl.Rows[1][0]) {
		t.Errorf("the request ran kubectl %q, want the namespace of the row", recording())
	}
	if doc := sent(); !strings.Contains(doc, `"namespace":"`+tbl.Rows[1][0]+`"`) || !strings.Contains(doc, `"cluster":{"name":"app-db"}`) {
		t.Errorf("sent %s, want a backup of the cluster of the row", doc)
	}
}
