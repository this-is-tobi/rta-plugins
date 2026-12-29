package main

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A cell's value is what its text was made from: an age in seconds where the
// text rounds it to a day, a quantity in bytes, a share in percent from the
// fraction the text truncates, a pod's state without the init stage kubectl
// puts in front of it. What was not measured has no value, rather than
// reading as zero.
func TestTheCellsCarryWhatTheirTextWasMadeFrom(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cell        view.Cell
		kind        view.ColumnKind
		text, value string
	}{
		{"a quantity", quantityCell("10Gi"), view.KindBytes, "10.0 GiB", "10737418240"},
		{"no quantity", quantityCell(""), view.KindBytes, "", ""},
		{"a share", shareCell("87%", 0.875), view.KindUsage, "87%", "87.5"},
		{"no share", shareCell("", 0), view.KindUsage, "", ""},
		{"pressure", pctCell(12.5, true), view.KindPercent, "12.5%", "12.5"},
		{"no pressure", pctCell(0, false), view.KindPercent, "", ""},
		{"an init crash", podStatusCell("Init:CrashLoopBackOff"), view.KindStatus, "Init:CrashLoopBackOff", ""},
		{"an init wait", podStatusCell("Init:0/1"), view.KindStatus, "Init:0/1", "running"},
		{"an init exit", podStatusCell("Init:ExitCode:1"), view.KindStatus, "Init:ExitCode:1", "fail"},
		{"a cordoned node", nodeStatusCell(nodeHealth{status: "Ready,SchedulingDisabled", condition: "Ready", cordoned: true, ready: true}),
			view.KindStatus, "Ready,SchedulingDisabled", "plain"},
		{"a schedulable node", nodeStatusCell(nodeHealth{status: "Ready", condition: "Ready"}), view.KindStatus, "Ready", ""},
		{"a running pod", podStatusCell("Running"), view.KindStatus, "Running", ""},
		{"no age", ageCell(time.Time{}), view.KindDuration, "", ""},
	} {
		if tc.cell.Text != tc.text || tc.cell.Value != tc.value {
			t.Errorf("%s: %q valued %q, want %q valued %q", tc.name, tc.cell.Text, tc.cell.Value, tc.text, tc.value)
		}
		if tc.value != "" && !view.ValueOK(tc.kind, tc.cell.Value) {
			t.Errorf("%s: %q is not a value a %s column takes", tc.name, tc.cell.Value, tc.kind)
		}
	}

	aged := ageCell(time.Now().Add(-26 * time.Hour))
	seconds, err := strconv.ParseFloat(aged.Value, 64)
	if aged.Text != "26h" || err != nil || seconds < 26*3600 || seconds > 26*3600+60 {
		t.Errorf("an age of 26h reads %q valued %q", aged.Text, aged.Value)
	}

	deployments := deploymentTable([]deploymentItem{
		{Metadata: meta{Name: "web", CreationTimestamp: time.Now().Add(-3 * time.Hour)}},
		{Metadata: meta{Name: "job"}},
	}, false)
	if len(deployments.Values) != 2 || deployments.Values[0] == nil || deployments.Values[0][5] == "" || deployments.Values[1] != nil {
		t.Errorf("the deployments are valued %q, want an age for the first and nothing for the one with no creation time", deployments.Values)
	}
}

// A state a pod, a claim or a node is in has the colour it deserves, whether or
// not the word for it is one rta knows.
func TestAStateIsGradedWhateverItIsCalled(t *testing.T) {
	for _, tc := range []struct {
		cell view.Cell
		want view.Grade
	}{
		{podStatusCell("Running"), view.GradeRunning},
		{podStatusCell("Pending"), view.GradeWarn},
		{podStatusCell("ContainerCreating"), view.GradeRunning},
		{podStatusCell("PodInitializing"), view.GradeRunning},
		{podStatusCell("SchedulingGated"), view.GradeRunning},
		{podStatusCell("Completed"), view.GradeInfo},
		{podStatusCell("Succeeded"), view.GradeInfo},
		{podStatusCell("NodeLost"), view.GradeWarn},
		{podStatusCell("CreateContainerConfigError"), view.GradeFail},
		{podStatusCell("CreateContainerError"), view.GradeFail},
		{podStatusCell("RunContainerError"), view.GradeFail},
		{podStatusCell("ContainerCannotRun"), view.GradeFail},
		{podStatusCell("StartError"), view.GradeFail},
		{podStatusCell("DeadlineExceeded"), view.GradeFail},
		{podStatusCell("ExitCode:1"), view.GradeFail},
		{podStatusCell("Signal:9"), view.GradeFail},
		{podStatusCell("Init:CrashLoopBackOff"), view.GradeFail},
		{podStatusCell("Init:CreateContainerConfigError"), view.GradeFail},
		{podStatusCell("Init:1/3"), view.GradeRunning},
		{podStatusCell("ImageInspectError"), view.GradeFail},
		{podStatusCell("Init:ImageInspectError"), view.GradeFail},
		{podStatusCell("OutOfcpu"), view.GradeFail},
		{podStatusCell("NodeAffinity"), view.GradeWarn},
		{podStatusCell("SomethingNew"), view.GradeWarn},
		{podCell(podHealth{status: "Running", healthy: true}), view.GradeOK},
		{podCell(podHealth{status: "Running"}), view.GradeRunning},
		{podCell(podHealth{status: "Completed", healthy: true}), view.GradeInfo},
		{claimCell("Bound"), view.GradeOK},
		{claimCell("Pending"), view.GradeWarn},
		{claimCell("Lost"), view.GradeFail},
		{nodeStatusCell(nodeHealth{status: "Ready,SchedulingDisabled", cordoned: true, ready: true}), view.GradePlain},
		{nodeStatusCell(nodeHealth{status: "NotReady,SchedulingDisabled", cordoned: true}), view.GradeWarn},
		{nodeStatusCell(nodeHealth{status: "NotReady"}), view.GradeFail},
	} {
		table := view.Table{Columns: []view.Column{{Name: "status", Kind: view.KindStatus}}}
		table.Add(tc.cell)
		if got := table.Grade(0, 0); got != tc.want {
			t.Errorf("%q is graded %q, want %q", tc.cell.Text, got, tc.want)
		}
	}
}

// A Normal event is no state anybody has to act on, and is declared as that: rta
// has no grade for the word.
func TestTheTypeOfAnEventIsDeclared(t *testing.T) {
	table := eventTable([]eventItem{{Type: "Normal"}, {Type: "Warning"}}, false, true)
	col := slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Name == "type" })
	for row, want := range []view.Grade{view.GradePlain, view.GradeWarn} {
		if got := table.Declared(row, col); got != want {
			t.Errorf("%q is declared %q, want %q", table.Rows[row][col], got, want)
		}
	}
}
