package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lettersShared is a daemon holding api-db, whose id opens with "cafe", and a
// container called cafe, listed after it; both are in state. It answers an
// inspect as docker does, by the name before the start of an id, and what it is
// asked to do is in the calls it returns.
func lettersShared(t *testing.T, state string) func() []string {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "calls")
	scriptedDocker(t, "case \"$1\" in\n"+
		"  ps) echo '{\"ID\":\"cafe1234567890\",\"Names\":\"api-db\",\"Image\":\"postgres\",\"State\":\""+state+"\",\"Status\":\"since 2 hours\"}'\n"+
		"      echo '{\"ID\":\"0123456789abcd\",\"Names\":\"cafe\",\"Image\":\"menu\",\"State\":\""+state+"\",\"Status\":\"since 3 hours\"}'\n"+
		"      echo '{\"ID\":\"0123fedcba9876\",\"Names\":\"queue\",\"Image\":\"redis\",\"State\":\""+state+"\",\"Status\":\"since 4 hours\"}' ;;\n"+
		"  inspect) case \"$3\" in\n"+
		"      cafe|0123456789abcd) echo '[{\"Id\":\"0123456789abcd\",\"Name\":\"/cafe\"}]' ;;\n"+
		"      cafe1*) echo '[{\"Id\":\"cafe1234567890\",\"Name\":\"/api-db\"}]' ;;\n"+
		"      *) echo 'Error response from daemon: No such container' >&2; exit 1 ;;\n"+
		"    esac ;;\n"+
		"  *) echo \"$*\" >> '"+calls+"' ;;\n"+
		"esac\n")
	return func() []string {
		raw, err := os.ReadFile(calls)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSpace(string(raw)), "\n")
	}
}

// A container's name may be the start of another's id. Each row was tried by
// name and by id before the next was looked at, so the preview named the first
// container the letters fitted and docker, which reads them as a name first,
// removed the other: the card a person agreed to was not of what went.
func TestTheContainerShownIsTheOneActedOn(t *testing.T) {
	for _, tc := range []struct{ id, state, verb string }{
		{"docker.container.rm", "exited", "rm"},
		{"docker.container.restart", "running", "restart --time=10"},
		{"docker.container.stop", "running", "stop --time=10"},
	} {
		for _, at := range []struct{ given, name, image, acted string }{
			{"cafe", "cafe", "menu", "0123456789abcd"},
			{"api-db", "api-db", "postgres", "cafe1234567890"},
			{"cafe1234567890", "api-db", "postgres", "cafe1234567890"},
			{"cafe12", "api-db", "postgres", "cafe1234567890"},
		} {
			calls := lettersShared(t, tc.state)
			c := capabilityOf(t, tc.id)
			dry := plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"container": at.given}}), true, false)
			v, err := c.Run(t.Context(), dry)
			if err != nil {
				t.Fatalf("%s %s, dry run: %v", tc.id, at.given, err)
			}
			if said := v.(view.Text).Body; !strings.Contains(said, " "+at.name+" ("+at.image) {
				t.Errorf("%s %s says %q, want %s of %s", tc.id, at.given, said, at.name, at.image)
			}
			if got := calls(); len(got) > 0 {
				t.Errorf("%s %s, dry run, had docker run %q", tc.id, at.given, got)
			}
			if _, err := c.Run(t.Context(), capReq(t, tc.id, map[string]any{"container": at.given})); err != nil {
				t.Fatalf("%s %s: %v", tc.id, at.given, err)
			}
			if got, want := strings.Join(calls(), "\n"), tc.verb+" "+at.acted; got != want {
				t.Errorf("%s %s had docker run %q, want %q", tc.id, at.given, got, want)
			}
		}
	}
}

// The start of an id that opens two of them names neither, and the first of the
// list was taken for it. Under four letters it is too few to name one at all.
func TestTheStartOfTwoIdsNamesNoContainer(t *testing.T) {
	for _, id := range []string{"docker.container.rm", "docker.container.restart", "docker.container.stop"} {
		for _, given := range []string{"0123", "caf"} {
			calls := lettersShared(t, "exited")
			_, err := capabilityOf(t, id).Run(t.Context(), capReq(t, id, map[string]any{"container": given}))
			if ve := view.AsError(err, ""); ve == nil || ve.Code != "docker.notfound" || ve.Input != "container" {
				t.Errorf("%s %s: %+v, want docker.notfound on container", id, given, ve)
			}
			if got := calls(); len(got) > 0 {
				t.Errorf("%s %s had docker run %q", id, given, got)
			}
		}
	}
}

// The full id is read before a name, as docker reads it: a stop is sent to the
// id its inspect judged, and a container named after that id was taken for it.
func TestAContainerNamedAfterAnotherOnesIdIsNotTakenForIt(t *testing.T) {
	id := strings.Repeat("ab", 32)
	rows := []containerRow{{ID: strings.Repeat("cd", 32), Names: id}, {ID: id, Names: "web"}}
	if found, ok := findContainer(rows, id); !ok || found.Names != "web" {
		t.Errorf("the id of web finds %+v", found)
	}
}

// The id a container is acted on by is the daemon's answer, which docker's own
// command line would read a flag in.
func TestAnIdThatReadsAsAFlagIsNeverPutOnACommandLine(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	scriptedDocker(t, "case \"$1\" in\n"+
		"  ps) echo '{\"ID\":\"--force\",\"Names\":\"web\",\"Image\":\"nginx\",\"State\":\"exited\"}' ;;\n"+
		"  inspect) echo 'Error response from daemon: No such container: web' >&2; exit 1 ;;\n"+
		"  *) echo \"$*\" >> '"+calls+"' ;;\n"+
		"esac\n")
	for _, id := range []string{"docker.container.rm", "docker.container.restart"} {
		_, err := capabilityOf(t, id).Run(t.Context(), capReq(t, id, map[string]any{"container": "web"}))
		if ve := view.AsError(err, ""); ve == nil || ve.Code != "docker.name.invalid" || ve.Input != "" {
			t.Errorf("%s: %+v, want docker.name.invalid of docker's answer and no input", id, ve)
		}
	}
	if raw, err := os.ReadFile(calls); err == nil {
		t.Errorf("docker was run with %q", raw)
	}
}
