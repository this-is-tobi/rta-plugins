package main

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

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

// The listing of the backups is where the last one is seen to have failed, and the next is
// asked for there: the key takes the cluster of the row, in the namespace of the row. That
// namespace is a column of every read, one namespace's too. What the listing was asked for is a
// list of them and the request takes one, so it does not go along, and a row that did not say
// it would back up the cluster of that name in the context's own namespace.
//
// The rows are a page of their own until a backup fails, and then a section beside what
// failed, and the keys are on both.
func TestABackupIsRequestedFromTheRowOfAnotherInItsOwnNamespace(t *testing.T) {
	seed := map[string]string{"cluster": "Cluster", "namespace": "Namespace"}
	var want []plugin.Action
	for _, section := range []string{"", "backups"} {
		want = append(want,
			plugin.Action{Key: "enter", Label: "set-up", Target: "cnpg.backup.show", Source: plugin.ActionRow, Bare: true, Seed: seed, Section: section},
			plugin.Action{Key: "B", Label: "back up", Target: "cnpg.backup.request", Source: plugin.ActionRow, Confirm: true, Seed: seed, Section: section})
	}
	if got := capabilityOf(t, "cnpg.backup.list").Actions; !reflect.DeepEqual(got, want) {
		t.Fatalf("cnpg.backup.list actions = %+v,\nwant %+v", got, want)
	}

	for name, tc := range map[string]struct {
		phase     string
		namespace any
	}{
		"one namespace":                       {"completed", []string{"crm"}},
		"the context's own":                   {"completed", nil},
		"several":                             {"completed", []string{"shop", "crm"}},
		"one namespace, where one has failed": {"failed", []string{"crm"}},
	} {
		t.Run(name, func(t *testing.T) {
			crm := backupItems(aBackup("app-db-1", "crm", "app-db", tc.phase, time.Hour))
			if tc.namespace == nil {
				serves(t, crm)
			} else {
				servesPerNamespace(t, map[string]any{"crm": crm, "shop": backupItems()}, nil, "")
			}
			v, err := runBackupList(context.Background(), req(map[string]any{"namespace": tc.namespace}))
			if err != nil {
				t.Fatal(err)
			}
			tbl, failed := tableOf(t, v)
			if (failed != nil) != (tc.phase == "failed") {
				t.Fatalf("what failed is %+v", failed)
			}
			if failed != nil && v.(view.Sections).Items[0].ID != want[2].Section {
				t.Errorf("the backups are the section %q, and the keys are on %q", v.(view.Sections).Items[0].ID, want[2].Section)
			}
			given := map[string]any{}
			for input, column := range seed {
				at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == column })
				if at < 0 {
					t.Fatalf("the list draws %+v, and no column %q for %s", tbl.Columns, column, input)
				}
				given[input] = tbl.Rows[0][at]
			}
			if !reflect.DeepEqual(given, map[string]any{"cluster": "app-db", "namespace": "crm"}) {
				t.Errorf("the row gives %v, want the cluster it is a backup of and the namespace it is in", given)
			}
			calls, sent := recordingKubectl(t, mustJSON(t, aCluster("app-db", "crm")))
			if _, err := runBackupRequest(context.Background(), req(given)); err != nil {
				t.Fatal(err)
			}
			if doc := sent(); !slices.Contains(calls(), "--namespace=crm") || !strings.Contains(doc, `"cluster":{"name":"app-db"}`) {
				t.Errorf("kubectl %q was sent %s, want a backup of app-db in crm", calls(), doc)
			}
		})
	}
}

// In a read of one namespace every row says the same one, so a line too short does without it
// before it does without anything else. Of several it says which, and it stays.
func TestTheNamespaceOfABackupIsTheFirstToGoWhereItIsTheOneAskedFor(t *testing.T) {
	for _, tc := range []struct {
		values map[string]any
		goes   bool
	}{
		{map[string]any{"namespace": []string{"crm"}, "cluster": []string{"app-db"}}, true},
		{map[string]any{"namespace": []string{"crm", "shop"}, "cluster": []string{"app-db"}}, false},
	} {
		servesPerNamespace(t, map[string]any{"crm": backupItems(aBackup("app-db-1", "crm", "app-db", "completed", time.Hour)), "shop": backupItems()}, nil, "")
		v, err := runBackupList(context.Background(), req(tc.values))
		if err != nil {
			t.Fatal(err)
		}
		tbl, _ := tableOf(t, v)
		first := tbl.Columns[0]
		if first.Name != "Namespace" {
			t.Fatalf("%v: the columns are %+v, want the namespace to lead", tc.values, tbl.Columns)
		}
		goes := first.Priority > 0
		for _, c := range tbl.Columns[1:] {
			if goes && c.Priority >= first.Priority {
				t.Errorf("%v: %s goes before the namespace", tc.values, c.Name)
			}
		}
		if goes != tc.goes {
			t.Errorf("%v: the namespace goes is %v, want %v", tc.values, goes, tc.goes)
		}
	}
}
