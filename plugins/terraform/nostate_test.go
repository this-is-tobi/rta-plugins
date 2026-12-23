package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// What `state list` writes, and exits with 1, where nothing was ever applied: Terraform
// and OpenTofu up to 1.9 (errStateNotFound of internal/command/state_list.go), and the
// diagnostic OpenTofu's main branch made of it (internal/command/views/state.go).
var noState = map[string]string{
	"as an error": "No state file was found!\n\nState management commands require a state file. Run this command\n" +
		"in a directory where Terraform has been run or use the -state flag\nto point the command to a specific state location.\n",
	"as a diagnostic": "\nError: No state file was found\n\nState management commands require a state file. Run this command in a " +
		"directory where OpenTofu has been run or use the -state flag to point the command to a specific state location.\n",
}

func pairs(t *testing.T, v view.View) map[string]view.Pair {
	t.Helper()
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("a %T, want one list of lines", v)
	}
	got := map[string]view.Pair{}
	for _, p := range kv.Pairs {
		got[p.Key] = p
	}
	return got
}

// Nothing to read is not something that could not be read: a directory nobody applied, or
// the wrong one, is told as what it is.
func TestADirectoryNothingWasAppliedInHasNoState(t *testing.T) {
	for name, text := range noState {
		t.Run(name, func(t *testing.T) {
			fakeTerraformFailing(t, "state", text, text)
			v, err := run(t, "terraform.overview", map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			got := pairs(t, v)
			if want := "warn — no state here"; got["status"].Value != want {
				t.Errorf("status = %q, want %q", got["status"].Value, want)
			}
			if want := "none — nothing was applied in this workspace"; got["resources"].Value != want {
				t.Errorf("resources = %q, want %q", got["resources"].Value, want)
			}

			_, err = run(t, "terraform.state.list", map[string]any{})
			verr, ok := err.(*view.Error)
			if !ok || verr.Code != "terraform.state.none" {
				t.Fatalf("err = %v, want terraform.state.none", err)
			}
			if strings.Contains(verr.Message+verr.Hint, "-state") {
				t.Errorf("%q, %q: it hands over a flag this plugin has not", verr.Message, verr.Hint)
			}
			for _, want := range []string{"rta terraform workspace list", "dir"} {
				if !strings.Contains(verr.Hint, want) {
					t.Errorf("hint = %q, want it to name %s", verr.Hint, want)
				}
			}
		})
	}
}

// An output is in the state once it was applied, and only then: `output -json` answers {}
// for a configuration that declares one and was never applied.
func TestAnOutputNobodyAppliedIsNotSaidToBeUndeclared(t *testing.T) {
	calls := fakeTerraform(t)
	script := "#!/bin/sh\necho {}\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(calls), "terraform"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := run(t, "terraform.output.get", map[string]any{"name": "db_host"})
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "terraform.output.unknown" || !strings.Contains(verr.Hint, "or nothing was applied yet") {
		t.Errorf("err = %v, want a hint that says nothing may have been applied", err)
	}
}
