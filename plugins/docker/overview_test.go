package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fakeDocker puts a script on dockerBin that answers `ps` and refuses
// `image` and `system` — the ordinary socket-permission split, where a daemon
// answers one query and not another, rather than a daemon that is down.
func fakeDocker(t *testing.T) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "docker")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do\n" +
		"  case \"$a\" in\n" +
		"    image|system) echo 'permission denied while trying to connect to the Docker daemon socket' >&2; exit 1 ;;\n" +
		"    ps) echo '{\"Names\":\"web\",\"State\":\"running\",\"Status\":\"Up 2 hours\"}'; exit 0 ;;\n" +
		"  esac\n" +
		"done\n" +
		"exit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := dockerBin
	dockerBin = bin
	t.Cleanup(func() { dockerBin = old })
}

func overviewReq(t *testing.T, values map[string]any) plugin.Request {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == "docker.overview" {
			return plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false)
		}
	}
	t.Fatal("no docker.overview capability")
	return plugin.Request{}
}

// **A dropped row reads as a compact report, not as a question nobody
// answered.**
//
// The images line was appended only when the image query succeeded, and the
// error was never looked at again — so a daemon answering `ps` and refusing
// `images` produced an overview with no images line at all, which is also
// exactly what a host with no images would look like here. The disk is the row
// of the same question now, and the refusal is its row.
func TestOverviewSaysWhenTheDiskQueryFailed(t *testing.T) {
	fakeDocker(t)

	v, err := runOverview(t.Context(), overviewReq(t, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("overview is %s, want a KeyValue", view.TypeOf(v))
	}
	var disk string
	var present bool
	for _, p := range kv.Pairs {
		if p.Key == "disk" {
			disk, present = p.Value, true
		}
	}
	if !present {
		t.Fatalf("the disk line was dropped rather than reported: %+v", kv.Pairs)
	}
	if !strings.HasPrefix(disk, "could not be read — permission denied") {
		t.Errorf("disk = %q, want it to say the query failed and why", disk)
	}
}

// A container that is up and failing its healthcheck is listed for the
// healthcheck, not for the state the daemon reports. The list was headed "not
// running or not healthy" and held "web (running)", which reads as the
// daemon's opinion that a container it says is running is not.
func TestAnUnhealthyContainerIsNamedForItsHealthNotItsState(t *testing.T) {
	scriptedDocker(t, "case \"$*\" in\n"+
		"  *ps*) echo '{\"Names\":\"web\",\"State\":\"running\",\"HealthStatus\":\"unhealthy\",\"Status\":\"Up 2 hours (unhealthy)\"}'\n"+
		"        echo '{\"Names\":\"old\",\"State\":\"exited\",\"Status\":\"Exited (0) 3 days ago\"}'\n"+
		"        echo '{\"Names\":\"ok\",\"State\":\"running\",\"HealthStatus\":\"healthy\",\"Status\":\"Up\"}' ;;\n"+
		"esac\n")
	v, err := runOverview(t.Context(), overviewReq(t, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		rows[p.Key] = p.Value
	}
	if want := "web (unhealthy)"; rows["problems"] != want {
		t.Errorf("problems = %q, want %q", rows["problems"], want)
	}
	if want := "2 running of 3 · 1 exited cleanly"; rows["containers"] != want {
		t.Errorf("containers = %q, want %q: a container that exited with 0 is finished and not a problem", rows["containers"], want)
	}
}

// And the detailed page carries the same fact where a page says it: in the
// warnings, which is what pkg/view built them for.
func TestTheDetailedOverviewWarnsAboutTheImageQuery(t *testing.T) {
	fakeDocker(t)

	v, err := runOverview(t.Context(), overviewReq(t, map[string]any{"detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detailed overview is %s, want Sections", view.TypeOf(v))
	}
	if len(s.Warnings) != 2 {
		t.Fatalf("warnings = %v, want the disk and the images each said", s.Warnings)
	}
	if !strings.Contains(s.Warnings[1].Message, "permission denied") {
		t.Errorf("the image query's refusal is not a warning: %v", s.Warnings)
	}
}

// i on a container opens inspect on a form the row has filled, from the list
// and from the containers the detailed overview names. inspect is classified
// write for the command line it shows, so the form is the step between a row
// and what it discloses, the way kv's reveal is one. The conformance suite
// reaches no daemon, so it never sees a page to hold the column to: an action
// reading a column the page does not draw, or a section the page does not
// name, filled nothing, and this is where that is caught.
func TestEveryListOfContainersInspectsTheContainer(t *testing.T) {
	want := plugin.Action{Key: "i", Label: "inspect", Target: "docker.container.inspect", Source: plugin.ActionRow,
		Seed: map[string]string{"container": "name"}}
	onOverview := want
	onOverview.Section = "containers"
	for id, w := range map[string]plugin.Action{"docker.container.list": want, "docker.overview": onOverview} {
		var got []plugin.Action
		for _, c := range Plugin().Capabilities {
			if c.ID == id {
				got = c.Actions
			}
		}
		if len(got) != 1 || !reflect.DeepEqual(got[0], w) {
			t.Errorf("%s actions = %+v, want %+v", id, got, w)
		}
	}

	scriptedDocker(t, "case \"$*\" in\n"+
		"  *ps*) echo '{\"Names\":\"web\",\"ID\":\"0123456789abcdef\",\"State\":\"exited\",\"Status\":\"Exited (1) 2 hours ago\"}' ;;\n"+
		"esac\n")
	list, err := runContainerList(t.Context(), capReq(t, "docker.container.list", map[string]any{"all": true}))
	if err != nil {
		t.Fatal(err)
	}
	page, err := runOverview(t.Context(), capReq(t, "docker.overview", map[string]any{"detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	var listed view.View
	for _, s := range page.(view.Sections).Items {
		if s.ID == onOverview.Section {
			listed = s.View
		}
	}
	for where, v := range map[string]view.View{"docker.container.list": list, "the overview's containers": listed} {
		tbl, ok := v.(view.Table)
		col := -1
		if ok {
			col = slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == want.Seed["container"] })
		}
		if col < 0 || len(tbl.Rows) == 0 || tbl.Rows[0][col] != "web" {
			t.Errorf("%s: a container is read from its %s column, and the page is %#v", where, want.Seed["container"], v)
		}
	}
}
