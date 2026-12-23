package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// ran is one line of the `inspect --format` the overview asks: the id as ps
// gave it, RestartCount, State.OOMKilled and State.StartedAt, which the daemon
// writes in RFC 3339 with nanoseconds (the Engine API's ContainerState).
func ran(name string, restarts int, oom bool, up time.Duration) string {
	return fmt.Sprintf("sha256:%064x %d %t %s", len(name), restarts, oom,
		time.Now().Add(-up).UTC().Format(time.RFC3339Nano))
}

func overviewOf(t *testing.T, containers, inspect []string) map[string]string {
	t.Helper()
	served(t, fixture{containers: containers, inspect: inspect, df: dfJSON})
	return rowsByKey(compactPairs(t, map[string]any{}))
}

func TestACrashLoopCaughtWhileRunningIsNamed(t *testing.T) {
	rows := overviewOf(t, []string{container("api", "running", "Up 12 seconds", "")},
		[]string{ran("api", 41, false, 2*time.Minute)})
	if want := "api (restarted 41 times, up 2m)"; rows["problems"] != want {
		t.Errorf("problems = %q, want %q", rows["problems"], want)
	}
	if want := "warn — 1 restarted lately"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
}

// A count of restarts is history: only one that was recent is news.
func TestAContainerRestartedLongAgoIsHealthy(t *testing.T) {
	for name, up := range map[string]time.Duration{"an hour": time.Hour, "a year": 365 * 24 * time.Hour, "just past": restartWindow + time.Minute} {
		rows := overviewOf(t, []string{container("api", "running", "Up 1 hour", "")},
			[]string{ran("api", 2, false, up)})
		if rows["status"] != "ok" || rows["problems"] != "none" {
			t.Errorf("%s: status = %q, problems = %q", name, rows["status"], rows["problems"])
		}
	}
}

func TestAContainerStartedLatelyWithNoRestartIsHealthy(t *testing.T) {
	rows := overviewOf(t, []string{container("api", "running", "Up 3 seconds", "")},
		[]string{ran("api", 0, false, 3*time.Second)})
	if rows["status"] != "ok" {
		t.Errorf("status = %q", rows["status"])
	}
}

// The daemon clears OOMKilled at every start, so on a running container it
// says a process of it was killed for memory since then and it lived on, and
// on a restarting one that the run just ended was.
func TestAnOOMKillIsSaidWhereTheDaemonStillHoldsIt(t *testing.T) {
	rows := overviewOf(t, []string{container("db", "running", "Up 3 days", "")},
		[]string{ran("db", 0, true, 72*time.Hour)})
	if want := "db (process OOM-killed, up 3d 0h)"; rows["problems"] != want {
		t.Errorf("problems = %q, want %q", rows["problems"], want)
	}
	if want := "warn — 1 with a process OOM-killed"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	rows = overviewOf(t, []string{container("worker", "restarting", "Restarting (137) 5 seconds ago", "")},
		[]string{ran("worker", 7, true, 5*time.Second)})
	if want := "worker (restarting, OOM-killed)"; rows["problems"] != want {
		t.Errorf("problems = %q, want %q", rows["problems"], want)
	}
}

// Nothing of a container's environment or command is asked for.
func TestTheInspectAsksForThreeFieldsAndNothingElse(t *testing.T) {
	calls := served(t, fixture{containers: []string{
		container("web", "running", "Up 2 days", ""),
		container("job", "exited", "Exited (0) 3 days ago", ""),
	}, df: dfJSON})
	compactPairs(t, map[string]any{})
	var got []string
	for _, c := range calls() {
		if strings.HasPrefix(c, "inspect ") {
			got = append(got, c)
		}
	}
	want := "inspect --type=container --format {{.Id}} {{.RestartCount}} {{.State.OOMKilled}} {{.State.StartedAt}} " +
		fmt.Sprintf("sha256:%064x", len("web"))
	if len(got) != 1 || got[0] != want {
		t.Errorf("inspect calls = %q, want %q: the running container alone", got, want)
	}
}

// A container started with --rm can be gone between the list and the look: the
// daemon answers for the others and says which it has not.
func TestAContainerGoneSinceTheListLeavesTheOthersRead(t *testing.T) {
	served(t, fixture{containers: []string{
		container("api", "running", "Up 12 seconds", ""),
		container("onceonly", "running", "Up 1 second", ""),
	}, inspect: []string{ran("api", 3, false, 2*time.Minute)},
		inspectFails: "Error: No such object: 0000", df: dfJSON})
	rows := rowsByKey(compactPairs(t, map[string]any{}))
	if rows["problems"] != "api (restarted 3 times, up 2m)" || rows["restarts"] != "" {
		t.Errorf("rows = %v", rows)
	}
}

func TestRestartsThatCannotBeReadAreSaid(t *testing.T) {
	served(t, fixture{containers: []string{container("api", "running", "Up 2 days", "")},
		inspectFails: "Error response from daemon: boom", df: dfJSON})
	pairs := compactPairs(t, map[string]any{})
	rows := rowsByKey(pairs)
	if rows["status"] != "warn — restarts could not be read" || rows["restarts"] != "could not be read — boom" {
		t.Errorf("rows = %v", rows)
	}
	for _, p := range pairs {
		if p.Key == "restarts" && p.Status != view.StatusPlain {
			t.Errorf("restarts declares %q: the status line holds the grade", p.Status)
		}
	}
}
