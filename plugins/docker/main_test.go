package main

import (
	"os"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
)

// noDocker is a program no machine has.
const noDocker = "rta-test-no-docker-on-this-path"

// No test reaches the docker of whoever runs the suite. There is no program to
// run until a test puts a fake one in its place (scriptedDocker): a test that
// forgot to, on a machine with a daemon, would stop and remove containers there.
// And the plugin looks at docker's configuration and environment to tell which
// daemon a call reaches, so every test starts from one with nothing in it.
func TestMain(m *testing.M) {
	dockerBin = noDocker
	dir, err := os.MkdirTemp("", "docker-config")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("DOCKER_CONFIG", dir)
	_ = os.Unsetenv("DOCKER_HOST")
	_ = os.Unsetenv("DOCKER_CONTEXT")
	code := m.Run()
	_ = os.Remove(dir)
	os.Exit(code)
}

// sdktest is the definition of "a correct plugin" — no exemption for docker,
// and until now no test file at all, which is the same exemption taken
// silently. Three mutating capabilities (stop, restart, rm) had nothing
// checking that their dry runs describe rather than act, and rm is
// Destructive: `--dry-run` is an accepted substitute for `--yes` on a
// Destructive capability, so the dry-run rule is the only thing standing
// between "preview" and an unconfirmed removal.
//
// conformanceInputs aims the six container capabilities at sdktest.Nowhere,
// with a container that does not exist, so the operator's own daemon is never
// asked and a dry run that connects is seen doing it. The log's says what would
// be read and asks nothing. Each of the others does, on
// purpose: stop, restart and rm find the container before they say what they
// would do to it, and inspect and env are classified write for what they
// disclose, so their dry run is the read. Each of those is waived from
// RuleDryRunOffline for that, and still held to RuleDryRun's data directory.
func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(aimedNowhere(t)), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleDryRunOffline, "docker.container.stop", "finds the container a stop would reach"),
		sdktest.Skip(sdktest.RuleDryRunOffline, "docker.container.restart", "finds the container a restart would reach"),
		sdktest.Skip(sdktest.RuleDryRunOffline, "docker.container.rm", "finds the stopped container a removal would reach"),
		sdktest.Skip(sdktest.RuleDryRunOffline, "docker.container.inspect", disclosed),
		sdktest.Skip(sdktest.RuleDryRunOffline, "docker.container.env", disclosed))
}

// disclosed is why a capability classified write for what it discloses
// connects under --dry-run.
const disclosed = "classified write for what it discloses, so its dry run is the read"

// The one test that runs the docker of this machine, for a dry run that
// connects to be seen doing it, and only once its environment too leads
// Nowhere: a capability added without an entry below is asked of no daemon.
func aimedNowhere(t *testing.T) func(dir string) map[string]map[string]any {
	return func(dir string) map[string]map[string]any {
		t.Setenv("DOCKER_HOST", "tcp://"+sdktest.Nowhere(dir))
		dockerBin = "docker"
		t.Cleanup(func() { dockerBin = noDocker })
		return conformanceInputs(dir)
	}
}

func conformanceInputs(dir string) map[string]map[string]any {
	container := map[string]any{"container": "rta-conformance-does-not-exist", "host": "tcp://" + sdktest.Nowhere(dir)}
	return map[string]map[string]any{
		"docker.container.stop":    container,
		"docker.container.restart": container,
		"docker.container.rm":      container,
		"docker.container.inspect": container,
		"docker.container.env":     container,
		"docker.container.log":     container,
	}
}
