package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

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
	script := `#!/bin/sh
here="$(dirname "$0")"
if [ "$1" = ` + subcommand + ` ]; then cat "$here/answer"; exit; fi
exec "$here/terraform-that-works" "$@"
`
	if err := os.Rename(filepath.Join(dir, "terraform"), filepath.Join(dir, "terraform-that-works")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "terraform"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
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
