package main

import (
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
	scriptedDocker(t, "for a in \"$@\"; do\n"+
		"  case \"$a\" in\n"+
		"    image|system) echo 'permission denied while trying to connect to the Docker daemon socket' >&2; exit 1 ;;\n"+
		"    ps) echo '{\"Names\":\"web\",\"State\":\"running\",\"Status\":\"Up 2 hours\"}'; exit 0 ;;\n"+
		"  esac\n"+
		"done\n"+
		"exit 0\n")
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

// What a person does to a container is on the row it is in, in the list and among the
// containers the detailed overview names, and on the page enter opens of it, which is the
// read that asks for nothing. Restart and stop ask in one line. Inspect opens a
// form, being classified write for the command line it shows, the way kv's reveal does, so
// it may not run at once. The log opens at once, as a pod's and a job's do: what the program
// printed is what the key was pressed for. The key of a removal opens the page that asks, with no form before
// it: the only boxes such a form had were where the daemon is, and nothing is removed until
// enter on that page.
//
// The conformance suite reaches no daemon, so it never sees a page to hold the column to: a
// key reading a column the page does not draw, or a section the page does not name, filled
// nothing, and this is where that is caught.
func TestEveryListOfContainersActsOnTheContainerOfTheRow(t *testing.T) {
	key := func(key, label, target string, confirm bool) plugin.Action {
		return plugin.Action{Key: key, Label: label, Target: target, Source: plugin.ActionRow,
			Seed: map[string]string{"container": "name"}, Confirm: confirm}
	}
	log := key("L", "log", "docker.container.log", false)
	log.Bare = true
	remove := key("x", "remove", "docker.container.rm", false)
	remove.Bare = true
	show := key("enter", "show", "docker.container.show", false)
	show.Bare = true
	want := []plugin.Action{
		show,
		key("R", "restart", "docker.container.restart", true),
		key("X", "stop", "docker.container.stop", true),
		key("i", "inspect", "docker.container.inspect", false),
		log,
		remove,
	}
	if got := capabilityNamed(t, "docker.container.list").Actions; !reflect.DeepEqual(got, want) {
		t.Errorf("docker.container.list actions = %+v, want %+v", got, want)
	}
	onOverview := slices.Clone(want)
	for i := range onOverview {
		onOverview[i].Section = "containers"
	}
	if got := capabilityNamed(t, "docker.overview").Actions; !reflect.DeepEqual(got, onOverview) {
		t.Errorf("docker.overview actions = %+v, want %+v", got, onOverview)
	}
	onPage := slices.Clone(want[1:])
	for i := range onPage {
		onPage[i].Source, onPage[i].Seed = plugin.ActionSelf, nil
	}
	if got := capabilityNamed(t, "docker.container.show").Actions; !reflect.DeepEqual(got, onPage) {
		t.Errorf("docker.container.show actions = %+v, want %+v", got, onPage)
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
		if s.ID == "containers" {
			listed = s.View
		}
	}
	for where, v := range map[string]view.View{"docker.container.list": list, "the overview's containers": listed} {
		tbl, ok := v.(view.Table)
		col := -1
		if ok {
			col = slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "name" })
		}
		if col < 0 || len(tbl.Rows) == 0 || tbl.Rows[0][col] != "web" {
			t.Errorf("%s: a container is read from its name column, and the page is %#v", where, v)
		}
	}
}

// The page of a container masks what its variables are set to and names the call that shows
// them, and the key makes that call for the container of the page. It asks first: the values
// are on a screen from then on that somebody may be sharing. Its log is a key away as well.
func TestTheValuesAPageMasksAreRevealedFromIt(t *testing.T) {
	want := []plugin.Action{{Key: "v", Label: "reveal", Target: "docker.container.env", Source: plugin.ActionSelf, Confirm: true},
		{Key: "L", Label: "log", Target: "docker.container.log", Source: plugin.ActionSelf, Bare: true}}
	if got := capabilityNamed(t, "docker.container.inspect").Actions; !reflect.DeepEqual(got, want) {
		t.Errorf("docker.container.inspect actions = %+v, want %+v", got, want)
	}
	// The page hands over what it was run with, to an input of the same name and type.
	of := func(id string) plugin.Field {
		inputs := capabilityNamed(t, id).Inputs
		at := slices.IndexFunc(inputs, func(f plugin.Field) bool { return f.Name == "container" })
		if at < 0 {
			t.Fatalf("%s takes no container", id)
		}
		return inputs[at]
	}
	for _, id := range []string{"docker.container.env", "docker.container.log"} {
		if page, asked := of("docker.container.inspect"), of(id); page.Type != asked.Type {
			t.Errorf("the container is %v on the page and %v for %s", page.Type, asked.Type, id)
		}
	}
}

// A container is acted on from the list, and the person is back on it: the list is read
// again under the word that it is done. What `x` removes is a stopped container, and the
// list opens without them, so a key shows them.
func TestAContainerIsActedOnWithoutLeavingTheList(t *testing.T) {
	for _, id := range []string{"docker.container.restart", "docker.container.stop", "docker.container.rm"} {
		if !capabilityNamed(t, id).Flash {
			t.Errorf("%s opens its receipt as a page over the list it was run from", id)
		}
	}
	want := []plugin.Toggle{{Key: "A", Label: "stopped too", Input: "all"}}
	if got := capabilityNamed(t, "docker.container.list").Toggles; !reflect.DeepEqual(got, want) {
		t.Errorf("docker.container.list toggles = %+v, want %+v", got, want)
	}
}
