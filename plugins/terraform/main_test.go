package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fakeTerraform puts a terraform on PATH that answers the subcommands this
// plugin runs from fixed text, and records the arguments of every call. The test
// goes on in a folder that holds a configuration.
func fakeTerraform(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := `echo "$@" >> ` + calls + `
case "$1" in
version) echo '{"terraform_version":"1.9.0","terraform_outdated":true}' ;;
workspace) if [ "$2" = list ]; then printf '  default\n* prod\n'; else echo prod; fi ;;
state) printf 'aws_instance.web\nmodule.net.module.vpc.aws_vpc.main\ndata.aws_ami.ubuntu\n' ;;
output) echo '{"db_host":{"sensitive":false,"type":"string","value":"db.internal"},
  "db_password":{"sensitive":true,"type":"string","value":"hunter2"},
  "helm_values":{"sensitive":false,"type":["object",{"replicas":"number"}],"value":{"replicas":3}}}' ;;
plan)
  echo '{"type":"resource_drift","change":{"resource":{"addr":"aws_instance.web"},"action":"update"}}'
  echo '{"type":"planned_change","change":{"resource":{"addr":"aws_instance.web"},"action":"update"}}'
  echo '{"type":"change_summary","changes":{"add":0,"change":1,"remove":0,"import":0}}' ;;
esac
`
	if err := writeTerraform(filepath.Join(dir, "terraform"), script); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	here := t.TempDir()
	configured(t, here)
	t.Chdir(here)
	return calls
}

func TestConformance(t *testing.T) {
	fakeTerraform(t)
	sdktest.Check(t, Plugin(), sdktest.WithInputs(func(string) map[string]map[string]any {
		return map[string]map[string]any{"terraform.output.get": {"name": "db_host"}}
	}), sdktest.WithSource(source),
		sdktest.Skip(sdktest.RuleRedaction, "terraform.plan.show",
			"it shows resource addresses and the action planned for each, never an attribute's value"))
}

func run(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, false)
}

func TestTheListWithholdsSensitiveValues(t *testing.T) {
	fakeTerraform(t)
	v, err := run(t, "terraform.output.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, r := range v.(view.Table).Rows {
		got[r[0]] = r
	}
	if got["db_password"][2] != "(sensitive)" || got["db_host"][2] != "db.internal" || got["helm_values"][1] != "object" {
		t.Errorf("rows = %v", got)
	}
}

// What output.get returns is what a --set or a values file takes as it is.
func TestOutputGetReturnsTheValueAsItIsUsed(t *testing.T) {
	fakeTerraform(t)
	for name, want := range map[string]string{"db_host": "db.internal", "db_password": "hunter2", "helm_values": `{"replicas":3}`} {
		v, err := run(t, "terraform.output.get", map[string]any{"name": name})
		if err != nil {
			t.Fatal(err)
		}
		got := v.(view.Text)
		if got.Body != want {
			t.Errorf("%s = %q, want %q", name, got.Body, want)
		}
		if language := got.Syntax; (language == "json") != (name == "helm_values") {
			t.Errorf("%s is said to be written in %q", name, language)
		}
	}
	_, err := run(t, "terraform.output.get", map[string]any{"name": "nope"})
	if verr, ok := err.(*view.Error); !ok || verr.Code != "terraform.output.unknown" || !strings.Contains(verr.Hint, "db_host") {
		t.Errorf("err = %v", err)
	}
}

// An output is a string whatever is in it, and what is in it is often a document: the
// kubeconfig of a cluster, the user data of a machine.
func TestAnOutputHoldingADocumentIsDrawnInItsLanguage(t *testing.T) {
	for want, value := range map[string]string{
		"yaml":  "apiVersion: v1\nkind: Config\ncurrent-context: prod\n",
		"shell": "#!/bin/sh\necho hello\n",
		"json":  "{\"replicas\": 3}",
		"":      "the database of the shop, which is failing",
	} {
		body, err := json.Marshal(map[string]any{"it": map[string]any{"sensitive": false, "type": "string", "value": value}})
		if err != nil {
			t.Fatal(err)
		}
		answering(t, "output", string(body))
		v, err := run(t, "terraform.output.get", map[string]any{"name": "it"})
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Text); got.Syntax != want || got.Body != value {
			t.Errorf("%q is drawn as %q and is %q, want %q and the value as it is", value, got.Syntax, got.Body, want)
		}
	}
}

func TestStateAddressesAreSplitIntoTypeAndModule(t *testing.T) {
	fakeTerraform(t)
	v, err := run(t, "terraform.state.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 3 || rows[1][1] != "aws_vpc" || rows[1][2] != "net.vpc" || rows[2][1] != "data.aws_ami" {
		t.Errorf("rows = %v", rows)
	}
}

// The plan never takes the lock and never saves, so nothing it does can be
// applied later by mistake.
func TestThePlanNeitherLocksNorSaves(t *testing.T) {
	calls := fakeTerraform(t)
	v, err := run(t, "terraform.plan.show", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 2 || tbl.Rows[0][2] != "drifted" || tbl.Rows[1][2] != "planned" {
		t.Errorf("rows = %v", tbl.Rows)
	}
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Message != "plan: 0 to add, 1 to change, 0 to destroy" {
		t.Errorf("warnings = %v", tbl.Warnings)
	}
	recorded, _ := os.ReadFile(calls)
	if !strings.Contains(string(recorded), "plan -json -lock=false") || strings.Contains(string(recorded), "-out") {
		t.Errorf("plan ran as %q", recorded)
	}
}

// A dry run of either granted capability runs nothing: both would reach the
// backend or the providers with the operator's credentials.
func TestADryRunRunsNothing(t *testing.T) {
	calls := fakeTerraform(t)
	for id, inputs := range map[string]map[string]any{
		"terraform.plan.show":  {},
		"terraform.output.get": {"name": "db_password"},
	} {
		v, err := sdktest.Run(context.Background(), Plugin(), id, inputs, true)
		if err != nil {
			t.Fatal(id, err)
		}
		if body := v.(view.Text).Body; !strings.HasPrefix(body, "would run terraform") || strings.Contains(body, "hunter2") {
			t.Errorf("%s preview = %q", id, body)
		}
	}
	if recorded, _ := os.ReadFile(calls); len(recorded) != 0 {
		t.Errorf("a dry run ran %q", recorded)
	}
}

func TestTheSelectedWorkspaceIsMarked(t *testing.T) {
	fakeTerraform(t)
	v, err := run(t, "terraform.workspace.list", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 2 || rows[0][0] != "default" || rows[0][1] != "" || rows[1][0] != "prod" || rows[1][1] != "selected" {
		t.Errorf("rows = %v", rows)
	}
}

// A directory whose state could not be read is not a directory that is well. A tool
// with a newer release out is, and its row says so.
func TestTheOverviewIsOKOnlyWhenEverythingWasRead(t *testing.T) {
	for _, tc := range []struct{ fails, status, row string }{
		{"", "ok", ""},
		{"workspace", "warn — workspace could not be read", "workspace"},
		{"state", "warn — resources could not be read", "resources"},
		{"output", "warn — outputs could not be read", "outputs"},
	} {
		t.Run("without "+tc.fails, func(t *testing.T) {
			if tc.fails == "" {
				fakeTerraform(t)
			} else {
				fakeTerraformFailing(t, tc.fails, plainStore, plainStore)
			}
			v, err := run(t, "terraform.overview", map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]string{}
			for _, p := range v.(view.KeyValue).Pairs {
				got[p.Key] = p.Value
			}
			if got["status"] != tc.status {
				t.Errorf("status = %q, want %q", got["status"], tc.status)
			}
			if tc.row != "" && !strings.HasPrefix(got[tc.row], "could not be read") {
				t.Errorf("%s = %q, want it said to be unread", tc.row, got[tc.row])
			}
			if want := "terraform 1.9.0, and a newer release is out"; got["tool"] != want {
				t.Errorf("tool = %q, want %q", got["tool"], want)
			}
		})
	}
}

// Every refresh runs the tool four times, and two of them read the state from
// wherever its backend keeps it.
func TestTheOverviewTilePacesItself(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID == "terraform.overview" && c.Refresh != 5*time.Minute {
			t.Errorf("terraform.overview refreshes every %s, want 5m", c.Refresh)
		}
	}
}

// A tile on a machine without terraform says what fills it in. One set to run tofu, which
// is not there, was set to by somebody, and is a setting to correct.
func TestAMissingBinaryIsNamed(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		inputs map[string]any
		binary string
		absent bool
	}{{map[string]any{}, "terraform", true}, {map[string]any{"binary": "tofu"}, "tofu", false}} {
		_, err := run(t, "terraform.overview", tc.inputs)
		verr, ok := err.(*view.Error)
		if !ok || verr.Code != "terraform.binary.missing" || !strings.Contains(verr.Message, tc.binary) {
			t.Fatalf("err = %v, want %s said to be missing", err, tc.binary)
		}
		if (verr.Absent != "") != tc.absent || tc.absent && !strings.Contains(verr.Absent, "terraform") {
			t.Errorf("%s: a tile says %q", tc.binary, verr.Absent)
		}
	}
}

// A plan that is killed leaves the providers it started, and one interrupt has it wait for them.
// A read starts none and hears no interrupt, so it has no time to lose with one.
func TestAPlanThatIsStoppedIsInterruptedUntilItEnds(t *testing.T) {
	fakeTerraform(t)
	dir := t.TempDir()
	up, heard := filepath.Join(dir, "up"), filepath.Join(dir, "heard")
	script := "n=0\ntrap 'n=$((n+1)); echo $n > \"" + heard + "\"; [ $1 != plan ] || [ $n -lt 2 ] || exit 1' INT\n" +
		"echo up > \"" + up + "\"\nwhile :; do sleep 0.02; done\n"
	if err := writeTerraform(filepath.Join(dir, "terraform"), script); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for command, want := range map[string]string{"plan": "2\n", "state": ""} {
		_, _ = os.Remove(up), os.Remove(heard)
		ctx, stop := context.WithCancel(t.Context())
		back := make(chan *view.Error, 1)
		go func() {
			_, verr := tf(ctx, plugin.NewRequest(map[string]any{"binary": "terraform"}, false, false), time.Minute, command)
			back <- verr
		}()
		for began := time.Now(); ; time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(up); err == nil {
				break
			}
			if time.Since(began) > 20*time.Second {
				t.Fatal("terraform never started")
			}
		}
		stopped := time.Now()
		stop()
		if verr := <-back; verr == nil {
			t.Errorf("%s: a call that was stopped came back with an answer", command)
		}
		if took := time.Since(stopped); took >= waitDelay {
			t.Errorf("%s: it took %s to end", command, took)
		}
		if got, _ := os.ReadFile(heard); string(got) != want {
			t.Errorf("%s: it ended at interrupt %q, want %q", command, got, want)
		}
	}
}

// What terraform starts, a provider, can outlive it and keep the pipe it was given. The
// answer is terraform's, which has ended, and is not waited for past that.
func TestAHelperLeftRunningDoesNotHoldTheAnswer(t *testing.T) {
	delay := waitDelay
	waitDelay = 300 * time.Millisecond
	t.Cleanup(func() { waitDelay = delay })
	fakeTerraform(t)
	dir := t.TempDir()
	if err := writeTerraform(filepath.Join(dir, "terraform"), "/bin/sleep 8 &\necho said\n"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	began := time.Now()
	out, verr := tf(t.Context(), plugin.NewRequest(map[string]any{"binary": "terraform"}, false, false), time.Minute, "version")
	if verr != nil || string(out) != "said\n" {
		t.Errorf("%q, %+v", out, verr)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("waited %s for what terraform left running", took)
	}
}
