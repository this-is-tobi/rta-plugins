package main

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// overviewOn is the overview as one surface asks for it: a tile, or the page (detail).
func overviewOn(t *testing.T, sf plugin.Surface, detail bool, inputs map[string]any) view.KeyValue {
	t.Helper()
	c := capability(t, "terraform.overview")
	values := map[string]any{"detail": detail}
	maps.Copy(values, inputs)
	req := plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false).WithSurface(sf)
	v, err := c.Run(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("a %T, want one list of lines", v)
	}
	return kv
}

func capability(t *testing.T, id string) plugin.Capability {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == id {
			return c
		}
	}
	t.Fatal("no capability", id)
	return plugin.Capability{}
}

func keys(kv view.KeyValue) string {
	var got []string
	for _, p := range kv.Pairs {
		got = append(got, p.Key)
	}
	return strings.Join(got, " ")
}

// The verdict, then which directory it is about and what its state holds, and the tool
// last: it is the one line a tile can lose.
func TestTheOverviewSaysWhichDirectoryBeforeWhatItHolds(t *testing.T) {
	fakeTerraform(t)
	want := "status directory workspace resources outputs drift tool"
	if got := keys(overviewOn(t, plugin.SurfaceTUI, false, nil)); got != want {
		t.Errorf("lines = %s, want %s", got, want)
	}
}

// A path says the most at its end, where a tile cuts it, so there a long one leads with
// the directory's own name. Every other reader gets the path as it is.
func TestTheDirectoryIsNamedAsItsReaderKnowsIt(t *testing.T) {
	fakeTerraform(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, tc := range []struct{ under, tile, page string }{
		{"infra/prod", "~/infra/prod", "~/infra/prod"},
		{"infra/environments/prod", "~/infra/environments/prod", "~/infra/environments/prod"},
		{"infra/environments/prod1", "prod1, in ~/infra/environments", "~/infra/environments/prod1"},
		{"error/pending", "~/error/pending", "~/error/pending"},
	} {
		dir := filepath.Join(home, tc.under)
		configured(t, dir)
		for _, drawn := range []struct {
			surface plugin.Surface
			detail  bool
			want    string
		}{
			{plugin.SurfaceTUI, false, tc.tile},
			{plugin.SurfaceTUI, true, tc.page},
			{plugin.SurfaceCLI, false, tc.page},
			{plugin.SurfaceMCP, false, tc.page},
		} {
			got := pairs(t, overviewOn(t, drawn.surface, drawn.detail, map[string]any{"dir": dir}))["directory"]
			if got.Value != drawn.want || got.Status != view.StatusPlain {
				t.Errorf("%s, detail %t: directory = %+v, want %q declared plain", drawn.surface, drawn.detail, got, drawn.want)
			}
		}
	}
}

// Nobody named one, and the overview is of the directory rta was started in: which, is
// the first thing to know of it.
func TestTheDirectoryNobodyNamedIsNamedByThePage(t *testing.T) {
	fakeTerraform(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	here := filepath.Join(home, "here")
	configured(t, here)
	t.Chdir(here)
	if got := pairs(t, overviewOn(t, plugin.SurfaceTUI, true, nil))["directory"].Value; filepath.Base(got) != "here" {
		t.Errorf("directory = %q, want the one this runs in", got)
	}
}

// A page that said nothing of drift was read as saying there is none. The key is named
// only where it answers: on the dashboard p opens the plugins.
func TestTheOverviewSaysDriftIsNotCheckedAndWhatPlansIt(t *testing.T) {
	calls := fakeTerraform(t)
	for _, tc := range []struct {
		surface plugin.Surface
		detail  bool
		want    string
	}{
		{plugin.SurfaceTUI, false, "not checked"},
		{plugin.SurfaceTUI, true, "not checked — p plans it"},
		{plugin.SurfaceCLI, false, "not checked — `rta terraform plan show` plans it"},
		{plugin.SurfaceCLI, true, "not checked — `rta terraform plan show` plans it"},
		{plugin.SurfaceMCP, false, "not checked — the `terraform_plan_show` tool plans it, behind a grant"},
	} {
		got := pairs(t, overviewOn(t, tc.surface, tc.detail, nil))["drift"]
		if got.Value != tc.want || got.Status != view.StatusPlain {
			t.Errorf("%s, detail %t: drift = %+v, want %q declared plain", tc.surface, tc.detail, got, tc.want)
		}
	}
	recorded, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(recorded), "plan") {
		t.Errorf("the overview planned: %q", recorded)
	}
}

// A command that leaves out the directory of the page plans the one it is typed in.
func TestThePlanNamedIsOfTheDirectoryOnThePage(t *testing.T) {
	for _, tc := range []struct {
		surface plugin.Surface
		inputs  map[string]any
		want    string
	}{
		{plugin.SurfaceCLI, map[string]any{"dir": "infra/prod"}, "`rta terraform plan show --dir infra/prod`"},
		{plugin.SurfaceCLI, map[string]any{"dir": "infra", "binary": "tofu"}, "`rta terraform plan show --dir infra --binary tofu`"},
		{plugin.SurfaceCLI, map[string]any{"binary": "tofu"}, "`rta terraform plan show --binary tofu`"},
		{plugin.SurfaceMCP, map[string]any{"dir": "infra/prod"}, "`terraform_plan_show {\"dir\":\"infra/prod\"}`"},
	} {
		inputs := plugin.Resolve(capability(t, "terraform.overview"), plugin.Inputs{Caller: tc.inputs})
		got := driftLine(plugin.NewRequest(inputs, false, false).WithSurface(tc.surface)).Value
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s, %v: drift = %q, want it to name %s", tc.surface, tc.inputs, got, tc.want)
		}
	}
}

// The key opens the plan and does not run it: it is not bare, so its form is asked, and
// the plan stays the granted write it is.
func TestThePlanKeyOpensTheGrantedPlan(t *testing.T) {
	actions := capability(t, "terraform.overview").Actions
	if len(actions) != 1 {
		t.Fatalf("actions = %+v, want the plan alone", actions)
	}
	a := actions[0]
	if a.Key != "p" || a.Target != "terraform.plan.show" || a.Source != plugin.ActionNone || a.Bare {
		t.Errorf("action = %+v, want p opening terraform.plan.show, not bare", a)
	}
	if plan := capability(t, a.Target); !plan.NeedsGrant || plan.Safety != plugin.Write {
		t.Errorf("the plan is %s, grant %t; want a write behind a grant", plan.Safety, plan.NeedsGrant)
	}
}

func TestTheOverviewCarriesItsCountsAsNumbers(t *testing.T) {
	fakeTerraform(t)
	kv := overviewOn(t, plugin.SurfaceTUI, false, nil)
	want := map[string]float64{"resources": 3, "outputs": 3, "sensitive_outputs": 1}
	if !maps.Equal(kv.Numbers, want) {
		t.Errorf("numbers = %v, want %v", kv.Numbers, want)
	}
	if got := pairs(t, kv)["resources"].Figure; got != "resources" {
		t.Errorf("resources is the figure %q, want its own count", got)
	}
}

// What was not read has no number, where a 0 would be a state that lost everything. A
// workspace with no state has one.
func TestACountThatWasNotReadIsNotZero(t *testing.T) {
	fakeTerraformFailing(t, "state", plainStore, plainStore)
	kv := overviewOn(t, plugin.SurfaceTUI, false, nil)
	if n, ok := kv.Numbers["resources"]; ok {
		t.Errorf("resources = %v of a state nobody could read", n)
	}
	fakeTerraformFailing(t, "state", noState["as an error"], noState["as an error"])
	kv = overviewOn(t, plugin.SurfaceTUI, false, nil)
	if n, ok := kv.Numbers["resources"]; !ok || n != 0 {
		t.Errorf("resources = %v, %t of a workspace with no state, want 0", n, ok)
	}
}

// A directory that was never initialised is the failure everybody meets, and what it
// takes is one command: named, and not only the lines it left unread.
func TestADirectoryToInitialiseIsToldSo(t *testing.T) {
	fakeTerraformFailing(t, "state|output", colouredInit, plainInit)
	v, err := run(t, "terraform.overview", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	got := pairs(t, v)
	if want := "warn — run terraform init"; got["status"].Value != want {
		t.Errorf("status = %q, want %q", got["status"].Value, want)
	}
	for _, key := range []string{"resources", "outputs"} {
		if !strings.HasPrefix(got[key].Value, "could not be read — Backend initialization required") {
			t.Errorf("%s = %q, want why it could not be read", key, got[key].Value)
		}
	}
}

// A state that several lines could not be read from is told with every one of them.
func TestTheVerdictNamesEveryLineThatCouldNotBeRead(t *testing.T) {
	fakeTerraformFailing(t, "state|output", plainStore, plainStore)
	v, err := run(t, "terraform.overview", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pairs(t, v)["status"].Value, "warn — resources, outputs could not be read"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// answering is fakeTerraform where one subcommand answers text instead.
func answering(t *testing.T, subcommand, text string) {
	t.Helper()
	dir := filepath.Dir(fakeTerraform(t))
	if err := os.WriteFile(filepath.Join(dir, "answer"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	script := `here="$(dirname "$0")"
if [ "$1" = ` + subcommand + ` ]; then cat "$here/answer"; exit; fi
exec "$here/terraform-that-works" "$@"
`
	putInFront(t, dir, script)
}

// Whoever made the workspace named it, and the name is no word about its state.
func TestAWorkspaceIsNotColouredByItsName(t *testing.T) {
	for _, name := range []string{"failover", "error-budget", "pending", "prod"} {
		t.Run(name, func(t *testing.T) {
			answering(t, "workspace", name+"\n")
			v, err := run(t, "terraform.overview", map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			got := pairs(t, v)["workspace"]
			if got.Value != name || got.Status != view.StatusPlain {
				t.Errorf("workspace = %+v, want %s declared plain", got, name)
			}
		})
	}
}

// A folder nothing of Terraform is in was five lines of nothing under a warning: no state,
// no resources, no outputs. It is told as what it is, and a tile that was given no folder
// says quietly what fills it in. One that was given the folder was pointed at the wrong
// one, which is a mistake to be told of.
func TestAFolderWithoutAConfigurationIsToldSo(t *testing.T) {
	calls := fakeTerraform(t)
	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(empty)
	for _, tc := range []struct {
		inputs map[string]any
		absent bool
	}{{map[string]any{}, true}, {map[string]any{"dir": empty}, false}} {
		_, err := run(t, "terraform.overview", tc.inputs)
		verr, ok := err.(*view.Error)
		if !ok || verr.Code != "terraform.dir.empty" || !strings.Contains(verr.Hint, "dir") {
			t.Fatalf("%v: err = %v, want terraform.dir.empty", tc.inputs, err)
		}
		if (verr.Absent != "") != tc.absent || tc.absent && !strings.Contains(verr.Absent, "configuration") {
			t.Errorf("%v: a tile says %q", tc.inputs, verr.Absent)
		}
	}
	recorded, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(recorded), "state") || strings.Contains(string(recorded), "output") {
		t.Errorf("ran %q for a folder that holds nothing", recorded)
	}
}

// Any one of these is something the tool reads there: a configuration in either tool's
// spelling, the backend an init recorded, or a state kept beside a configuration that has
// gone.
func TestAFolderOfTerraformIsRead(t *testing.T) {
	for _, name := range []string{"main.tf", "main.tf.json", "main.tofu", "main.tofu.json", ".terraform", "terraform.tfstate", "terraform.tfstate.d"} {
		fakeTerraform(t)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := run(t, "terraform.overview", map[string]any{"dir": dir}); err != nil {
			t.Errorf("a folder with %s in it: %v", name, err)
		}
	}
}
