package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fakeTerraform puts a terraform on PATH that answers the subcommands this
// plugin runs from fixed text, and records the arguments of every call.
func fakeTerraform(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$@" >> ` + calls + `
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
	if err := os.WriteFile(filepath.Join(dir, "terraform"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func TestConformance(t *testing.T) {
	fakeTerraform(t)
	sdktest.Check(t, Plugin(), sdktest.WithInputs(func(string) map[string]map[string]any {
		return map[string]map[string]any{"terraform.output.get": {"name": "db_host"}}
	}), sdktest.WithSource("."),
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

// fakeTerraformWithout is fakeTerraform with one subcommand that fails.
func fakeTerraformWithout(t *testing.T, subcommand string) {
	t.Helper()
	fakeTerraform(t)
	if subcommand == "" {
		return
	}
	dir, _, _ := strings.Cut(os.Getenv("PATH"), string(os.PathListSeparator))
	script := `#!/bin/sh
if [ "$1" = ` + subcommand + ` ]; then echo "Error: Backend initialization required" >&2; exit 1; fi
exec "$(dirname "$0")/terraform-that-works" "$@"
`
	if err := os.Rename(filepath.Join(dir, "terraform"), filepath.Join(dir, "terraform-that-works")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "terraform"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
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
			fakeTerraformWithout(t, tc.fails)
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

func TestAMissingBinaryIsNamed(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := run(t, "terraform.overview", map[string]any{"binary": "tofu"})
	if verr, ok := err.(*view.Error); !ok || verr.Code != "terraform.binary.missing" {
		t.Errorf("err = %v", err)
	}
}
