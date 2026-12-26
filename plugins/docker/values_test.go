package main

import (
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A size is shown as the CLI wrote it and valued as the bytes that text says,
// in decimal units as docker counts them, rounded to the byte; a size the CLI
// did not write as one has no value, rather than reading as zero to a program.
func TestASizeIsValuedAsTheBytesTheCLIWrote(t *testing.T) {
	images := imageTable([]imageRow{
		{Repository: "app", Tag: "v1", ID: "sha256:aaaa", Size: "4.35GB"},
		{Repository: "app", Tag: "v0", ID: "sha256:bbbb", Size: "N/A"},
	})
	disk := diskTable([]diskRow{{Type: "Images", TotalCount: "3", Active: "1", Size: "1.5kB", Reclaimable: "1kB (66%)"}})
	for _, tc := range []struct {
		name        string
		table       view.Table
		row         int
		text, value string
	}{
		{"images", images, 0, "4.35GB", "4350000000"},
		{"images", images, 1, "N/A", ""},
		{"disk", disk, 0, "1.5kB", "1500"},
	} {
		col := slices.IndexFunc(tc.table.Columns, func(c view.Column) bool { return c.Name == "size" })
		if got := tc.table.Rows[tc.row][col]; got != tc.text {
			t.Errorf("%s row %d shows %q, want %q", tc.name, tc.row, got, tc.text)
		}
		var value string
		if tc.row < len(tc.table.Values) && tc.table.Values[tc.row] != nil {
			value = tc.table.Values[tc.row][col]
		}
		if value != tc.value {
			t.Errorf("%s row %d is valued %q, want %q", tc.name, tc.row, value, tc.value)
		}
		if value != "" && !view.ValueOK(view.KindBytes, value) {
			t.Errorf("%s row %d's value %q is not one a size column takes", tc.name, tc.row, value)
		}
	}
}

// The daemon names a state in its own words, and each is graded in the list as the
// overview grades that container, whether or not rta knows the word.
func TestTheListGradesEveryStateTheDaemonNames(t *testing.T) {
	for _, tc := range []struct {
		row           containerRow
		state, health view.Grade
	}{
		{containerRow{State: "running"}, view.GradeOK, view.GradePlain},
		{containerRow{State: "running", HealthStatus: "healthy"}, view.GradeOK, view.GradeOK},
		{containerRow{State: "running", HealthStatus: "starting"}, view.GradeRunning, view.GradeRunning},
		{containerRow{State: "running", HealthStatus: "unhealthy"}, view.GradeRunning, view.GradeFail},
		{containerRow{State: "restarting"}, view.GradeWarn, view.GradePlain},
		{containerRow{State: "dead"}, view.GradeFail, view.GradePlain},
		{containerRow{State: "paused"}, view.GradeWarn, view.GradePlain},
		{containerRow{State: "exited", Status: "Exited (0) 2 hours ago"}, view.GradeInfo, view.GradePlain},
		{containerRow{State: "exited", Status: "Exited (1) 2 hours ago"}, view.GradeWarn, view.GradePlain},
		{containerRow{State: "exited", Status: "Exited (1) 3 days ago"}, view.GradePlain, view.GradePlain},
		{containerRow{State: "created", RunningFor: "2 hours ago"}, view.GradeWarn, view.GradePlain},
		{containerRow{State: "created", RunningFor: "3 days ago"}, view.GradePlain, view.GradePlain},
	} {
		table := containerTable([]containerRow{tc.row})
		state := slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Name == "state" })
		if got := table.Grade(0, state); got != tc.state {
			t.Errorf("%+v: the state is graded %q, want %q", tc.row, got, tc.state)
		}
		if got := table.Grade(0, state+1); got != tc.health {
			t.Errorf("%+v: the health is graded %q, want %q", tc.row, got, tc.health)
		}
	}
}
