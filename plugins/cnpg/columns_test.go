package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, and the ones a line too short gives up, first to go first.
type hints struct{ title, spare string }

func hintsOf(tbl view.Table) hints {
	var spare []string
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	return hints{title: tbl.Columns[tbl.TitleColumn()].Name, spare: strings.Join(spare, ", ")}
}

// The listing leads with the namespace, which names none of its rows: two
// backups of one namespace are told apart by their names. What goes first is what
// every row says: the namespace where the read was of one, and then the cluster
// where it named one.
func TestABackupIsNamedByItsNameAndNotByWhereItIs(t *testing.T) {
	failed := backupItems(aBackup("app-db-daily", "alpha", "app-db", "failed", time.Hour))
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		want   hints
	}{
		{"several namespaces", map[string]any{"namespace": []string{"alpha", "beta"}},
			hints{title: "Backup", spare: "Where, Took, Method, Phase"}},
		{"one cluster", map[string]any{"namespace": "alpha", "cluster": "app-db"},
			hints{title: "Backup", spare: "Namespace, Cluster, Where, Took, Method, Phase"}},
		{"two clusters", map[string]any{"namespace": "alpha", "cluster": []string{"app-db", "cache"}},
			hints{title: "Backup", spare: "Namespace, Where, Took, Method, Phase"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			servesPerNamespace(t, map[string]any{"alpha": failed}, nil, "")
			v, err := runBackupList(context.Background(), req(tc.inputs))
			if err != nil {
				t.Fatal(err)
			}
			tbl, problems := tableOf(t, v)
			if got := hintsOf(tbl); got != tc.want {
				t.Errorf("the backups: got %+v, want %+v", got, tc.want)
			}
			if problems == nil {
				t.Fatal("the failed backup has no row under what failed")
			}
			if got, want := hintsOf(*problems), (hints{title: "Backup"}); got != want {
				t.Errorf("what failed: got %+v, want %+v", got, want)
			}
		})
	}
}

// A volume's name begins with its cluster's and its instance's, so both go
// before the name is cut, and the sizes and the verdict stay.
func TestAVolumeIsNamedByItsNameAndNotByWhereItIs(t *testing.T) {
	servesPerNamespace(t, map[string]any{
		"alpha": volumeItems(aVolume("app-1", "alpha", "app-db", "app-db-1", pvcRoleData, "Pending")),
	}, nil, "")
	v, err := runStorage(context.Background(), req(map[string]any{"namespace": []string{"alpha", "beta"}}))
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections)
	if got, want := hintsOf(page.Items[0].View.(view.Table)),
		(hints{title: "Volume", spare: "Phase, Cluster, Class, Instance"}); got != want {
		t.Errorf("the volumes: got %+v, want %+v", got, want)
	}
	if got, want := hintsOf(page.Items[1].View.(view.Table)), (hints{title: "Volume"}); got != want {
		t.Errorf("what needs attention: got %+v, want %+v", got, want)
	}
}

// The row of a namespace that could not be read holds nothing where the others
// have their backup or their volume. A table with such a row is named by the
// namespace, which every row of it has: headed by an empty cell, the one row that
// says a namespace is missing would not say which.
func TestANamespaceThatCouldNotBeReadStillNamesItsRow(t *testing.T) {
	servesPerNamespace(t, nil, map[string]string{"beta": forbiddenBackups("beta")}, "")
	v, err := runBackupList(context.Background(), req(map[string]any{"namespace": []string{"alpha", "beta"}}))
	if err != nil {
		t.Fatal(err)
	}
	_, problems := tableOf(t, v)
	servesPerNamespace(t, nil, map[string]string{"beta": forbiddenVolumes("beta")}, "")
	v, err = runStorage(context.Background(), req(map[string]any{"namespace": []string{"alpha", "beta"}}))
	if err != nil {
		t.Fatal(err)
	}
	for what, tbl := range map[string]view.Table{"backups": *problems, "volumes": v.(view.Sections).Items[1].View.(view.Table)} {
		if got := tbl.Rows[0][tbl.TitleColumn()]; got != "beta" {
			t.Errorf("%s: the row of the namespace that could not be read is named %q, want beta", what, got)
		}
	}
}

// The method is the one thing of a schedule that its error can do without.
func TestAScheduleKeepsItsErrorBeforeItsMethod(t *testing.T) {
	routedKubectl(t, answers{
		clusterCRD:         {body: pluginCluster()},
		objectStoreCRD:     {body: anObjectStore()},
		backupCRD:          {body: backupItems()},
		scheduledBackupCRD: {body: scheduledItems(aSchedule("nightly", "app-db", nil, nil))},
	})
	v, err := showOf(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.(view.Sections).Items {
		if tbl, ok := s.View.(view.Table); ok && tbl.Columns[0].Name == "Schedule" {
			if got, want := hintsOf(tbl), (hints{title: "Schedule", spare: "Method"}); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
			return
		}
	}
	t.Error("the page has no table of schedules")
}
