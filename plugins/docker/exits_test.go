package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The status texts are the daemon's: go-units' HumanDuration followed by "ago"
// (github.com/docker/go-units, duration.go), which counts hours up to 47 before
// it counts days.
func TestAnExitIsNewsForADayAndCountedWithoutAColourAfterThat(t *testing.T) {
	for age, news := range map[string]string{
		"Less than a second": "just now",
		"45 seconds":         "45s ago",
		"About a minute":     "1m ago",
		"20 minutes":         "20m ago",
		"About an hour":      "1h ago",
		"24 hours":           "24h ago",
		"25 hours":           "",
		"47 hours":           "",
		"3 days":             "",
		"2 weeks":            "",
		"5 months":           "",
		"2 years":            "",
	} {
		t.Run(age, func(t *testing.T) {
			served(t, fixture{containers: []string{
				container("db", "running", "Up 2 days", ""),
				container("job", "exited", "Exited (1) "+age+" ago", ""),
			}, df: dfJSON})
			rows := rowsByKey(compactPairs(t, map[string]any{}))
			if news != "" {
				if want := "job (exit 1, " + news + ")"; rows["problems"] != want {
					t.Errorf("problems = %q, want %q", rows["problems"], want)
				}
				if rows["status"] != "warn — 1 exited non-zero" || rows["containers"] != "1 running of 2" {
					t.Errorf("status = %q, containers = %q", rows["status"], rows["containers"])
				}
				return
			}
			if rows["status"] != "ok" || rows["problems"] != "none" {
				t.Errorf("status = %q, problems = %q, want an old exit to be neither", rows["status"], rows["problems"])
			}
			if want := "1 running of 2 · 1 failed earlier"; rows["containers"] != want {
				t.Errorf("containers = %q, want %q", rows["containers"], want)
			}
		})
	}
}

// A container somebody created and never ran is news on the day it was made, as one that
// could not start is, and is counted after that.
func TestAContainerNeverStartedIsNewsForADay(t *testing.T) {
	for age, news := range map[string]bool{"2 hours": true, "": true, "3 weeks": false} {
		created := container("spare", "created", "Created", "")
		if age != "" {
			created = strings.Replace(created, `{`, `{"RunningFor":"`+age+` ago",`, 1)
		}
		served(t, fixture{containers: []string{container("db", "running", "Up 2 days", ""), created}, df: dfJSON})
		rows := rowsByKey(compactPairs(t, map[string]any{}))
		status, problems, containers := "ok", "none", "1 running of 2 · 1 never started"
		if news {
			status, problems, containers = "warn — 1 not running", "spare (created)", "1 running of 2"
		}
		if rows["status"] != status || rows["problems"] != problems || rows["containers"] != containers {
			t.Errorf("created %q ago: status %q, problems %q, containers %q", age, rows["status"], rows["problems"], rows["containers"])
		}
	}
}

// A container's name is whatever somebody called it: graded by its first word,
// one called "fail-over" was a failure on the tile of a healthy daemon.
func TestTheLinesThatNameContainersSayTheirOwnGrade(t *testing.T) {
	for _, tc := range []struct {
		name, state, status string
		word                view.Grade
	}{
		{"a warning", "exited", "Exited (1) 2 minutes ago", view.GradeWarn},
		{"a failure", "dead", "Dead", view.GradeFail},
	} {
		served(t, fixture{containers: []string{container("ok-job", tc.state, tc.status, "")}, df: dfJSON})
		pairs := compactPairs(t, map[string]any{})
		i := slices.IndexFunc(pairs, func(p view.Pair) bool { return p.Key == "problems" })
		if got := (view.KeyValue{Pairs: pairs}).Grade(i); got != tc.word {
			t.Errorf("%s: problems is graded %q, want %q", tc.name, got, tc.word)
		}
		if pairs[0].Status != tc.word {
			t.Errorf("%s: status declares %q, want %q", tc.name, pairs[0].Status, tc.word)
		}
	}
	served(t, fixture{containers: []string{container("fail-over", "running", "Up 2 days", "")}, df: dfJSON})
	kv := view.KeyValue{Pairs: compactPairs(t, map[string]any{})}
	for i, p := range kv.Pairs {
		if p.Key != "status" && kv.Grade(i) != view.GradePlain && p.Status != "" {
			t.Errorf("%s declares %q on a healthy daemon", p.Key, p.Status)
		}
	}
}

func TestTheCompactPageGivesAProgramItsCounts(t *testing.T) {
	served(t, fixture{containers: anUnwellDaemon(), df: dfJSON})
	v, err := runOverview(t.Context(), overviewReq(t, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	if kv.Numbers["containers"] != 10 || kv.Numbers["running_containers"] != 4 {
		t.Errorf("numbers = %v", kv.Numbers)
	}
}
