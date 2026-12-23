package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// restartWindow is how long after a start a restart the daemon made is still
// news. A count of restarts is history: a container restarted twice a year ago
// is healthy. A loop restarts within a minute at the daemon's longest back-off,
// and ten minutes leaves several refreshes of a tile to see it.
const restartWindow = 10 * time.Minute

// runState is what `ps` does not say of a container that is up or coming up.
type runState struct {
	restarts int
	// oom is the daemon's State.OOMKilled, which it clears at every start: on
	// a running container a process of it was killed for memory since then,
	// and on a restarting one the run that just ended was.
	oom     bool
	started time.Time
}

// restartedLately is a restart by the restart policy that is still news.
func (s runState) restartedLately(now time.Time) bool {
	return s.restarts > 0 && !s.started.IsZero() && now.Sub(s.started) < restartWindow
}

// runStateFormat selects the three facts and nothing else. `inspect` holds the
// command and the environment of a container, which never leave the CLI.
const runStateFormat = "{{.Id}} {{.RestartCount}} {{.State.OOMKilled}} {{.State.StartedAt}}"

// fetchRunStates asks once, for every container that is running or restarting
// together, so that its cost does not grow in calls with their number.
func fetchRunStates(ctx context.Context, c connection, rows []containerRow) (map[string]runState, *view.Error) {
	args := []string{"inspect", "--type=container", "--format", runStateFormat}
	fixed := len(args)
	for _, r := range rows {
		if (strings.EqualFold(r.State, "running") || strings.EqualFold(r.State, "restarting")) && nameRe.MatchString(r.ID) {
			args = append(args, r.ID)
		}
	}
	if len(args) == fixed {
		return nil, nil
	}
	raw, verr := run(ctx, c, args...)
	// A container removed since the list was made fails the call and is no
	// failure of it: the others were answered.
	if verr != nil && verr.Code != "docker.notfound" {
		return nil, verr
	}
	states := map[string]runState{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) != 4 {
			continue
		}
		restarts, err := strconv.Atoi(f[1])
		if err != nil {
			return nil, view.Errorf("docker.unreadable", "docker's answer could not be read: %q is no restart count", f[1])
		}
		started, err := time.Parse(time.RFC3339Nano, f[3])
		if err != nil {
			return nil, view.Errorf("docker.unreadable", "docker's answer could not be read: %v", err)
		}
		states[f[0]] = runState{restarts: restarts, oom: f[2] == "true", started: started}
	}
	return states, nil
}

// times is "41 times" or "once".
func times(n int) string {
	if n == 1 {
		return "once"
	}
	return fmt.Sprintf("%d times", n)
}
