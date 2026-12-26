package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

func statusPage(t *testing.T, c cluster) (view.KeyValue, view.Sections) {
	t.Helper()
	page := statusView(c, pointers{}).(view.Sections)
	kv, ok := page.Items[0].View.(view.KeyValue)
	if !ok {
		t.Fatalf("the page opens with %T, want its lines", page.Items[0].View)
	}
	return kv, page
}

// The page opens with what is wrong, in the word the list has for it and with why,
// and what is wrong comes before what is not.
func TestThePageOpensWithTheWorstOfItsFindings(t *testing.T) {
	kv, page := statusPage(t, healthy())
	if got, want := kv.Pairs[0], view.StatusLine(view.GradeOK, ""); got != want {
		t.Errorf("a healthy cluster opens with %+v, want %+v", got, want)
	}
	if got := page.Items[1].Title; got != "Instances" {
		t.Errorf("a healthy cluster's second section is %q", got)
	}

	c := certsExpiring(map[string]time.Duration{"app-db-server": 4*day + time.Hour})
	c.Status.ReadyInstances = 2
	kv, page = statusPage(t, c)
	if got, want := kv.Pairs[0], view.StatusLine(view.GradeWarn, "instances: 2/3 ready, 1 more"); got != want {
		t.Errorf("the page opens with %+v, want %+v", got, want)
	}
	if got := page.Items[1].Title; got != "Needs attention" {
		t.Errorf("the second section is %q, want what is wrong", got)
	}
}

// A line that says what the resource says has no grade of its own, whatever word it
// begins with: the phase of a cluster that fails over is "Failing over", and what
// is wrong with it is told, and graded, in its finding.
func TestTheLinesOfThePageAreNotGradedByTheirWords(t *testing.T) {
	c := certsExpiring(map[string]time.Duration{"app-db-server": -time.Hour})
	c.Status.Phase, c.Status.PhaseReason = "Failing over", "Failing over from app-db-1 to app-db-2"
	c.Status.CurrentPrimary, c.Status.TargetPrimary = "app-db-1", "app-db-2"
	kv, _ := statusPage(t, c)
	for _, p := range kv.Pairs[1:] {
		if p.Status != view.GradePlain {
			t.Errorf("%s (%q) is graded %q", p.Key, p.Value, p.Status)
		}
	}
}

// The operator puts into its reason what it was told, by a server or by a person, and
// it is one line of text on the page whatever is in it.
func TestALineOfThePageIsOneLineOfPlainText(t *testing.T) {
	c := healthy()
	c.Status.PhaseReason = "cannot start:\n\x1b[31mred\x1b[0m\r and more"
	kv, _ := statusPage(t, c)
	i := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "Reason" })
	if i < 0 {
		t.Fatal("the page has no reason")
	}
	if got, want := kv.Pairs[i].Value, "cannot start: [31mred[0m and more"; got != want {
		t.Errorf("Reason = %q, want %q", got, want)
	}
}

// Which of the instances is not there, in the operator's word for it: it sorts them
// by state in the resource
// (https://cloudnative-pg.io/documentation/current/cloudnative-pg.v1/#clusterstatus).
func TestAClusterShortOfAnInstanceSaysWhichOne(t *testing.T) {
	c := healthy()
	c.Status.ReadyInstances = 2
	c.Status.InstancesStatus = map[string][]string{"healthy": {"app-db-1", "app-db-2"}, "failed": {"app-db-3"}}
	if got, want := problemsIn(t, c)["instances"], "2/3 ready — app-db-3 failed; the cluster is short of its own spec"; got != want {
		t.Errorf("instances = %q, want %q", got, want)
	}
	c.Status.InstanceNames = []string{"app-db-1", "app-db-2"}
	delete(c.Status.InstancesStatus, "failed")
	if got, want := problemsIn(t, c)["instances"], "2/3 ready — the cluster is short of its own spec"; got != want {
		t.Errorf("instances = %q, want %q", got, want)
	}
}

// The line the page opens with is one line of a tile. The row has the reason to its
// end, and is drawn whole on a narrow screen.
func TestALongReasonIsCutInTheLineAndWholeInItsRow(t *testing.T) {
	long := strings.Repeat("reason", 40)
	c := healthy()
	c.Status.Conditions = []condition{{Type: "ConsistentSystemID", Status: "False", Reason: long}}
	kv, page := statusPage(t, c)
	if got := kv.Pairs[0].Value; len(got) > len("warn — ConsistentSystemID: ")+whyRoom+len("…") || !strings.HasSuffix(got, "…") {
		t.Errorf("the page opens with %q, want the reason cut", got)
	}
	table := page.Items[1].View.(view.Table)
	if got := cellOf(t, table, 0, "Detail"); got != long {
		t.Errorf("the row has %q, want the whole reason", got)
	}
	if !table.Columns[2].Whole {
		t.Error("a page of 80 columns cuts the detail of a finding")
	}
}

// The figures a program would take the sentences apart for.
func TestThePageHasItsFiguresAsNumbers(t *testing.T) {
	c := certsExpiring(map[string]time.Duration{"app-db-server": 20 * day, "app-db-ca": 40 * day})
	c.Status.ReadyInstances = 2
	kv, _ := statusPage(t, c)
	for name, want := range map[string]float64{
		"instances": 3, "instances_ready": 2, "backup_age_seconds": (4 * time.Hour).Seconds(), "certificate_left_seconds": (20 * day).Seconds(),
	} {
		if got, ok := kv.Numbers[name]; !ok || got < want-60 || got > want+60 {
			t.Errorf("%s = %v (%v), want %v", name, got, ok, want)
		}
	}
	for key, want := range map[string]string{"Backup": "backup_age_seconds", "Certificates": "certificate_left_seconds"} {
		if got := figureOf(kv, key); got != want {
			t.Errorf("the figure of %s is %q, want %q", key, got, want)
		}
	}

	c.Status.LastSuccessfulBackup, c.Status.Certificates.Expirations = "", nil
	kv, _ = statusPage(t, c)
	if got := figureOf(kv, "Backup"); got != "" {
		t.Errorf("a cluster no backup is recorded of names the figure %q", got)
	}
	for _, name := range []string{"backup_age_seconds", "certificate_left_seconds"} {
		if got, ok := kv.Numbers[name]; ok {
			t.Errorf("%s = %v of what the resource does not say", name, got)
		}
	}
}

func figureOf(kv view.KeyValue, key string) string {
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Figure
		}
	}
	return ""
}
