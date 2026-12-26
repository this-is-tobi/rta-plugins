package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func findingsOf(c cluster) []string {
	var out []string
	for _, f := range c.findings(pointers{}) {
		out = append(out, string(f.grade)+" "+f.what)
	}
	return out
}

// The worst first, and among those of one grade what loses data or stops the server
// before what only leaves it exposed, whatever order the resource states them in.
func TestTheFindingsAreInTheOrderTheyAreReadIn(t *testing.T) {
	failing := time.Now().Add(-10 * time.Minute)
	c := certsExpiring(map[string]time.Duration{"app-db-server": -time.Hour})
	c.Status.PrimaryFailingSince = &failing
	c.Status.ReadyInstances = 2
	c.Status.Topology.NodesUsed = 1
	c.Status.UnusablePVC = []string{"app-db-4"}
	c.Status.LastFailedBackup = time.Now().Add(-time.Hour).Format(time.RFC3339)
	c.Status.Conditions = []condition{
		{Type: "ConsistentSystemID", Status: "False", Reason: "Mismatch"},
		{Type: "ContinuousArchiving", Status: "False", Reason: "ContinuousArchivingFailing"},
	}
	want := []string{"fail primary", "fail certificates", "warn WAL archiving", "warn instances", "warn backup",
		"warn unusable PVCs", "warn ConsistentSystemID", "warn topology"}
	if got := findingsOf(c); !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
}

// The operator keeps a condition of what this already reads from the fields, and two
// rows for one trouble make a cluster short of an instance look like one with two
// things wrong with it.
func TestOneTroubleIsOneFinding(t *testing.T) {
	c := healthy()
	c.Status.ReadyInstances = 2
	c.Status.LastFailedBackup = time.Now().Add(-time.Hour).Format(time.RFC3339)
	c.Status.Conditions = []condition{
		{Type: "Ready", Status: "False", Reason: "ClusterIsNotReady", Message: "Cluster Is Not Ready"},
		{Type: "LastBackupSucceeded", Status: "False", Reason: "LastBackupFailed", Message: "exit status 4"},
	}
	if got, want := findingsOf(c), []string{"warn instances", "warn backup"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
	if got := problemsIn(t, c)["backup"]; !strings.HasSuffix(got, "; exit status 4") {
		t.Errorf("backup = %q, want what the operator says of the attempt kept", got)
	}

	// Said by nothing else, they are what is wrong.
	c = healthy()
	c.Status.Conditions = []condition{{Type: "Ready", Status: "False", Reason: "DetachedVolume"}}
	if got, want := findingsOf(c), []string{"warn Ready"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
	// A note of a backup the resource cannot speak of is not a finding, and the
	// condition of the last one is.
	c = decodeCluster(t, aCluster("shop", "prod", archivedByPlugin, withStatus(map[string]any{"conditions": []any{
		map[string]any{"type": "LastBackupSucceeded", "status": "False", "reason": "LastBackupFailed", "message": "exit status 4"},
	}})))
	if got, want := findingsOf(c), []string{"warn LastBackupSucceeded", "info backup"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
}

// What the operator says is text on the page: one line, without the characters a
// terminal acts on.
func TestTheOperatorsSentencesAreOneLineOfPlainText(t *testing.T) {
	esc := string(rune(0x1b))
	c := healthy()
	c.Status.Conditions = []condition{{Type: "ConsistentSystemID", Status: "False",
		Reason: "Mis" + esc + "[31mmatch", Message: "app-db-3\n\thas " + string(rune(0x202e)) + "another system ID"}}
	if got, want := problemsIn(t, c)["ConsistentSystemID"], "Mis[31mmatch — app-db-3 has another system ID"; got != want {
		t.Errorf("detail = %q, want %q", got, want)
	}
	c.Status.Phase = "Failing" + esc + "]0;x over\nnow"
	if got, want := cellOf(t, clusterTable(t, c), 0, "Phase"), "Failing]0;x over now"; got != want {
		t.Errorf("Phase = %q, want %q", got, want)
	}
}

// enter on a row opens the cluster of the row, in its namespace: the two cells it is
// asked for by are columns of every read, one namespace or several, and hold the
// names themselves. A row with no cluster holds a dash there, which a key reads as no
// value and stops at.
func TestARowOfTheListOpensItsCluster(t *testing.T) {
	list := capabilityOf(t, "cnpg.list")
	at := slices.IndexFunc(list.Actions, func(a plugin.Action) bool { return a.Key == "enter" })
	if at < 0 {
		t.Fatalf("actions = %+v, want one that opens a row", list.Actions)
	}
	a := list.Actions[at]
	if a.Target != "cnpg.status" || a.Source != plugin.ActionRow || !a.Bare {
		t.Errorf("action = %+v, want enter to open cnpg.status on the row", a)
	}
	servesPerNamespace(t, map[string]any{"alpha": backupItems(aCluster("app-db", "alpha"))},
		map[string]string{"beta": forbiddenClusters("beta")}, "")
	for name, values := range map[string]map[string]any{
		"one namespace": {"namespace": []string{"alpha"}}, "several": {"namespace": []string{"alpha", "beta"}},
	} {
		v, err := runList(t.Context(), req(values))
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		for input, want := range map[string]string{"cluster": "app-db", "namespace": "alpha"} {
			if got := cellOf(t, tbl, 0, a.Seed[input]); got != want {
				t.Errorf("%s: %s = %q, want %q", name, input, got, want)
			}
		}
		if len(tbl.Rows) > 1 {
			if got := cellOf(t, tbl, 1, a.Seed["cluster"]); got != "—" {
				t.Errorf("the namespace that was not read names the cluster %q", got)
			}
		}
	}
}

// comingUp is a cluster the operator is creating: no primary yet, no instance, and the
// condition that says it is not ready.
func comingUp(created time.Duration) cluster {
	c := healthy()
	c.Metadata.CreationTimestamp = time.Now().Add(-created)
	c.Status.Phase = "Setting up primary"
	c.Status.CurrentPrimary, c.Status.TargetPrimary = "", ""
	c.Status.ReadyInstances, c.Status.InstanceNames = 0, nil
	c.Status.InstancesStatus, c.Status.InstancesReportedState = nil, nil
	c.Status.Conditions = []condition{{Type: "Ready", Status: "False", Reason: "ClusterIsNotReady"}}
	return c
}

// A cluster has no primary for as long as the operator creates it, and that is not one
// that has lost it. It is said, with its age, and is no fault until it has had the time.
func TestAClusterThatIsBeingCreatedIsNotOneThatIsDown(t *testing.T) {
	young := comingUp(3 * time.Minute)
	if got, want := findingsOf(young), []string{"info primary", "info instances"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
	if got, want := problemsIn(t, young)["primary"], "there is none yet — the cluster was created 3m ago"; got != want {
		t.Errorf("primary = %q, want %q", got, want)
	}
	list := clusterTable(t, young)
	if got, want := cellOf(t, list, 0, "Status"), "being set up"; got != want {
		t.Errorf("Status = %q, want %q: nothing can be written to it, so it is not ok", got, want)
	}
	if got := list.Grade(0, slices.Index(columnNames(list), "Status")); got != view.GradeRunning {
		t.Errorf("Status is graded %q, want it under way", got)
	}
	want := view.Pair{Key: view.StatusKey, Value: "being set up", Status: view.GradeRunning}
	if got := young.verdict(func(f finding) string { return f.what }); got != want {
		t.Errorf("the page opens with %+v, want %+v", got, want)
	}

	old := comingUp(settingUpFor + time.Minute)
	if got, want := findingsOf(old), []string{"fail primary", "warn instances"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v once it has had the time", got, want)
	}
	// A creation the resource does not give is not one a moment ago.
	undated := comingUp(0)
	undated.Metadata.CreationTimestamp = time.Time{}
	if got, want := findingsOf(undated), []string{"fail primary", "warn instances"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v for one with no date", got, want)
	}
}

// Being young excuses what a cluster has not got yet and nothing else.
func TestAYoungClusterStillHasTheTroubleThatIsNotItsAge(t *testing.T) {
	c := comingUp(3 * time.Minute)
	c.Status.LastSuccessfulBackup = ""
	if got, want := findingsOf(c), []string{"warn backup", "info primary", "info instances"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
	if got, want := cellOf(t, clusterTable(t, c), 0, "Status"), "warn — backup"; got != want {
		t.Errorf("Status = %q, want %q", got, want)
	}
	failing := time.Now().Add(-time.Minute)
	c = healthy()
	c.Metadata.CreationTimestamp = time.Now().Add(-10 * time.Minute)
	c.Status.PrimaryFailingSince = &failing
	if got, want := findingsOf(c), []string{"fail primary"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v: it had a primary, and lost it", got, want)
	}
	// Ready is said again by nothing here, so it is what is wrong.
	c = healthy()
	c.Metadata.CreationTimestamp = time.Now().Add(-10 * time.Minute)
	c.Status.Conditions = []condition{{Type: "Ready", Status: "False", Reason: "DetachedVolume"}}
	if got, want := findingsOf(c), []string{"warn Ready"}; !slices.Equal(got, want) {
		t.Errorf("findings = %v, want %v", got, want)
	}
}
