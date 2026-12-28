package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Docker's own client joins the name it is given to the address it asks the
// daemon at, and cleans it: "web/../../images/nginx" is not a container but the
// image nginx, whose environment container.env then showed under a grant that
// names a container, and "web/" is the container web, which a grant of the folder
// web/ does not cover. Every capability that takes one refuses it before docker
// is run.
func TestAContainerNameWithAStepInItNeverReachesDocker(t *testing.T) {
	held := 0
	for _, c := range Plugin().Capabilities {
		if !slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == "container" }) {
			continue
		}
		held++
		for _, name := range []string{"web/../../images/nginx", "web/..", "web/./x", "a/../b", "web/", "web//", "web//x"} {
			for _, dry := range []bool{false, true} {
				calls := filepath.Join(t.TempDir(), "calls")
				scriptedDocker(t, "echo \"$*\" >> '"+calls+"'\n")
				r := plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"container": name}}), dry, false)
				_, err := c.Run(t.Context(), r)
				if ve := view.AsError(err, ""); ve == nil || ve.Code != "docker.name.invalid" || ve.Input != "container" || ve.Hint == "" {
					t.Errorf("%s of %s (dry run %v): %+v, want docker.name.invalid on container", c.ID, name, dry, ve)
				}
				if raw, err := os.ReadFile(calls); err == nil {
					t.Errorf("%s of %s (dry run %v) had docker run %q", c.ID, name, dry, raw)
				}
			}
		}
	}
	if held == 0 {
		t.Fatal("no capability takes a container: the declarations are no longer read")
	}
	// Dots that make no step, and the name a link gives, are names.
	for _, name := range []string{"web", "web/db", "v1..v2", "web.1", "a..", "registry:5000/a/b@sha256:0f"} {
		if verr := checkName("container", name); verr != nil {
			t.Errorf("%s: %v, and it is a name", name, verr)
		}
	}
}
