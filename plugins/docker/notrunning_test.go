package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// inState is a docker holding one container, web, in the state given, that writes every
// call it gets to a log; the function returned reads the acts among them.
func inState(t *testing.T, state, status string) func() []string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "calls")
	scriptedDocker(t, "echo \"$*\" >> '"+log+"'\n"+
		"case \"$*\" in\n"+
		"  *inspect*) echo '[{\"Id\":\"abcdef123456\",\"Name\":\"/web\",\"State\":{\"Status\":\""+state+"\"}}]' ;;\n"+
		"  *ps*) echo '{\"ID\":\"abcdef123456\",\"Names\":\"web\",\"Image\":\"nginx\",\"State\":\""+state+"\",\"Status\":\""+status+"\"}' ;;\n"+
		"esac\n")
	return func() []string {
		raw, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var acts []string
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if verb, _, _ := strings.Cut(line, " "); verb == "stop" || verb == "rm" {
				acts = append(acts, line)
			}
		}
		return acts
	}
}

// Docker answers a stop of a container that is not running with success and changes
// nothing, and the receipt over it said the container had been stopped and could be
// started again. It says there was nothing to do, and docker is not asked for it.
func TestAStopOfAContainerThatIsNotRunningSaysThereIsNothingToStop(t *testing.T) {
	for state, status := range map[string]string{
		"exited": "Exited (0) 2 hours ago", "created": "Created", "dead": "Dead",
	} {
		acts := inState(t, state, status)
		for _, dry := range []bool{false, true} {
			v, err := sdktest.Run(context.Background(), Plugin(), "docker.container.stop", map[string]any{"container": "web"}, dry)
			if err != nil {
				t.Fatal(err)
			}
			said, ok := v.(view.Text)
			if want := "web is not running (" + state + "), so there is nothing to stop"; !ok || said.Body != want {
				t.Errorf("dry run %v of a container that is %s answered %#v, want %q", dry, state, v, want)
			}
		}
		if got := acts(); len(got) != 0 {
			t.Errorf("docker was asked to %q for a container that is %s", got, state)
		}
	}
}

// What a removal says it would do, which is what is read before the yes at the command line
// and in front of an agent's call: the container by its name, what it is, and that what was
// written inside it goes too. Nothing is removed to say it.
func TestADryRunOfARemovalNamesTheContainerAndWhatGoesWithIt(t *testing.T) {
	acts := inState(t, "exited", "Exited (0) 2 hours ago")
	v, err := sdktest.Run(context.Background(), Plugin(), "docker.container.rm", map[string]any{"container": "web"}, true)
	if err != nil {
		t.Fatal(err)
	}
	said, ok := v.(view.Text)
	for _, want := range []string{"would remove web (nginx, Exited (0) 2 hours ago)", "its writable layer goes with it"} {
		if !ok || !strings.Contains(said.Body, want) {
			t.Errorf("the dry run of a removal says %#v, and not %q", v, want)
		}
	}
	if got := acts(); len(got) != 0 {
		t.Errorf("a dry run asked docker to %q", got)
	}
}

// A paused container and one between two starts are running to docker, which stops both and
// removes neither: the dry run of a stop said it would do nothing, and that of a removal
// that it would remove it.
func TestAPausedContainerAndARestartingOneAreRunningToDocker(t *testing.T) {
	for state, status := range map[string]string{
		"paused": "Up 3 hours (Paused)", "restarting": "Restarting (1) 5 seconds ago",
	} {
		acts := inState(t, state, status)
		v, err := sdktest.Run(context.Background(), Plugin(), "docker.container.stop", map[string]any{"container": "web"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if said := v.(view.Text).Body; !strings.HasPrefix(said, "would stop web (nginx)") {
			t.Errorf("the dry run of a stop of a container that is %s says %q", state, said)
		}
		if _, err := sdktest.Run(context.Background(), Plugin(), "docker.container.stop", map[string]any{"container": "web"}, false); err != nil {
			t.Fatal(err)
		}
		if got := acts(); len(got) != 1 {
			t.Errorf("a stop of a container that is %s asked docker to %q", state, got)
		}

		for _, dry := range []bool{true, false} {
			_, err := sdktest.Run(context.Background(), Plugin(), "docker.container.rm", map[string]any{"container": "web"}, dry)
			verr := view.AsError(err, "docker.test.none")
			if verr == nil || verr.Code != "docker.container.running" || !strings.Contains(verr.Message, "web is "+state) ||
				!strings.Contains(verr.Hint, "stop it first") {
				t.Errorf("a removal (dry run %v) of a container that is %s = %+v, want it refused with the stop to make first", dry, state, verr)
			}
		}
		if got := acts(); len(got) != 1 {
			t.Errorf("docker was asked to %q for a container that is %s", got[1:], state)
		}
	}
}
