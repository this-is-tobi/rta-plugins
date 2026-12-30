package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, and the ones a line too short gives up, first to go first.
type hints struct{ title, spare string }

func hintsOf(t view.Table) hints {
	var spare []string
	for _, i := range t.DropOrder() {
		spare = append(spare, t.Columns[i].Name)
	}
	return hints{title: t.Columns[t.TitleColumn()].Name, spare: strings.Join(spare, ", ")}
}

// Read over several namespaces a list leads with the namespace, which names
// none of its rows: ten pods of one namespace were ten rows called by it, and a
// terminal too narrow for the row kept the namespace and gave the pod up. The
// object names the row, whether the read was of one namespace or of several,
// and what says that something is wrong is never given up.
//
// The object of a limit is its quota. A namespace may hold several, each with a
// limit on the same resource and named alike but for a word, and only a name is
// cut so that two of them still read apart.
//
// An event is the one row its object does not name. Its message is what the list
// is opened for, and a name is given its room before any other text is.
func TestAnObjectIsNamedByItsNameAndNotByWhereItIs(t *testing.T) {
	wide := map[string]hints{
		"kube.pod.list":            {title: "pod", spare: "node"},
		"kube.workload.list":       {title: "name", spare: "detail"},
		"kube.service.list":        {title: "service", spare: "address, external, type"},
		"kube.ingress.list":        {title: "ingress", spare: "status, address, class, detail, tls, kind"},
		"kube.event.list":          {title: "namespace", spare: "first seen, count"},
		"kube.quota.list":          {title: "quota"},
		"kube.pvc.list":            {title: "pvc", spare: "requested, storage class"},
		"kube.cert.list":           {title: "secret", spare: "renewed by, subject"},
		"kube.metrics.pod":         {title: "pod"},
		"kube.serviceaccount.list": {title: "Name"},
	}
	for _, lc := range listCases {
		t.Run(lc.id, func(t *testing.T) {
			lc.somewhere(t, "crowdsec", "gitea")
			want := wide[lc.id]
			if got := hintsOf(lc.mustRead(t, map[string]any{"namespace": []string{"crowdsec", "gitea"}})); got != want {
				t.Errorf("several namespaces: got %+v, want %+v", got, want)
			}
			switch lc.id {
			// The lists whose rows a key acts on name the namespace even when the
			// call named it, and every row then says the same, so it goes first.
			case "kube.serviceaccount.list":
				want.spare = "Namespace"
			case "kube.pod.list", "kube.workload.list":
				want.spare = "namespace, " + want.spare
			case "kube.service.list":
				want.spare = "address, external, namespace, type"
			case "kube.pvc.list":
				want.spare = "requested, namespace, storage class"
			case "kube.event.list":
				want.title = "last seen"
			}
			if got := hintsOf(lc.mustRead(t, map[string]any{"namespace": "gitea"})); got != want {
				t.Errorf("one namespace: got %+v, want %+v", got, want)
			}
		})
	}
}

// The row of a namespace that could not be read has its name and the reason and
// nothing else. So no line is short enough to give the reason up, and no list is
// named by a column that this row leaves blank: the one row that says something is
// missing would be the one without a name.
func TestTheRowOfANamespaceThatCouldNotBeReadHasANameAndItsReason(t *testing.T) {
	for _, lc := range listCases {
		t.Run(lc.id, func(t *testing.T) {
			c := lc.somewhere(t, "crowdsec", "gitea")
			lc.refuse(t, c, "gitea")
			table := lc.mustRead(t, map[string]any{"namespace": []string{"crowdsec", "gitea"}})

			row := unreadRowsOf(table)[0]
			if name := row[table.TitleColumn()]; name == "" {
				t.Errorf("the row is named by its %q, which is blank", table.Columns[table.TitleColumn()].Name)
			}
			for _, i := range table.DropOrder() {
				if row[i] != "" {
					t.Errorf("a short line gives up %q, which holds %q", table.Columns[i].Name, row[i])
				}
			}
		})
	}
}

// A rollout that is stuck, on an image that does not start, keeps the pods it
// was to replace: of three replicas every one is ready and available, and only
// how many are up to date says that the new ones never came.
func TestAStuckRolloutIsNeverGivenUp(t *testing.T) {
	wanted := 3
	stuck := deploymentItem{Metadata: meta{Name: "checkout", Namespace: "production"}}
	stuck.Spec.Replicas = &wanted
	stuck.Status.ReadyReplicas, stuck.Status.AvailableReplicas, stuck.Status.UpdatedReplicas = 3, 3, 1
	table := deploymentTable([]deploymentItem{stuck})

	kept := map[string]string{}
	for i, c := range table.Columns {
		if !slices.Contains(table.DropOrder(), i) {
			kept[c.Name] = table.Rows[0][i]
		}
	}
	if kept["ready"] != "3/3" || kept["up to date"] != "1" {
		t.Errorf("a short line keeps %v, want ready 3/3 beside up to date 1", kept)
	}
}

func TestTheOtherListsSayWhichColumnNamesARow(t *testing.T) {
	withFixtureKubectl(t, `{"items":[]}`)
	contexts, err := runContextList(context.Background(), saReq(plugin.SurfaceCLI, false, nil))
	if err != nil {
		t.Fatal(err)
	}
	for id, tc := range map[string]struct {
		table view.Table
		want  hints
	}{
		// The mark of the current context is blank on every other row.
		"kube.context.list": {contexts.(view.Table), hints{title: "context", spare: "server, cluster"}},
		"kube.node.list":    {nodeTable(nil), hints{title: "node", spare: "max pods, version"}},
		"kube.node.show":    {(&nodePage{}).resourceTable(), hints{title: "resource", spare: "capacity"}},
		"kube.pvc.usage":    {view.Table{Columns: pvcUsageColumns()}, hints{title: "claim"}},
	} {
		if got := hintsOf(tc.table); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", id, got, tc.want)
		}
	}
}
