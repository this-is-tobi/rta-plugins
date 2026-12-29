package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// dockerConfig is a docker configuration of the test's own: the contexts it
// holds, by name, with the daemon each reaches, and a config.json.
func dockerConfig(t *testing.T, contexts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"currentContext":"build-box"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, host := range contexts {
		at := filepath.Join(dir, "contexts", "meta", name)
		if err := os.MkdirAll(at, 0o700); err != nil {
			t.Fatal(err)
		}
		meta, err := json.Marshal(map[string]any{"Name": name, "Endpoints": map[string]any{"docker": map[string]any{"Host": host}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(at, "meta.json"), meta, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DOCKER_CONFIG", dir)
	return dir
}

// hide is what a sandbox does to a path: it is there, and may not be opened.
func hide(t *testing.T, path string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root opens a file whatever its mode")
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
}

// hiddenChoice is a docker whose config.json may not be opened, on a machine
// with a context for another daemon.
func hiddenChoice(t *testing.T) string {
	t.Helper()
	dir := dockerConfig(t, map[string]string{"build-box": "tcp://build-box:2376"})
	hide(t, filepath.Join(dir, "config.json"))
	return dir
}

// recordingDocker answers every call of the tests here, and writes what it was
// asked in the file returned.
func recordingDocker(t *testing.T) string {
	t.Helper()
	asked := filepath.Join(t.TempDir(), "asked")
	scriptedDocker(t, "echo \"$*\" >> '"+asked+"'\n"+
		"case \"$*\" in\n"+
		"  *inspect*) echo '[{\"Id\":\"abc123\",\"Name\":\"/web\",\"State\":{\"Status\":\"exited\"}}]' ;;\n"+
		"  *ps*) echo '{\"ID\":\"abc123\",\"Names\":\"web\",\"State\":\"exited\",\"Status\":\"Exited (0) 2 hours ago\"}' ;;\n"+
		"esac\n")
	return asked
}

func runCap(t *testing.T, id string, req plugin.Request) (view.View, error) {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == id {
			return c.Run(t.Context(), req)
		}
	}
	t.Fatalf("no %s capability", id)
	return nil, nil
}

func refusal(err error) *view.Error {
	var verr *view.Error
	errors.As(err, &verr)
	return verr
}

func unreadIn(v view.View) *view.Error {
	for _, w := range view.WarningsOf(v) {
		if w.Code == "docker.context.unread" {
			return &w
		}
	}
	return nil
}

var (
	dockerReads = []string{"docker.container.list", "docker.image.list", "docker.volume.list", "docker.overview"}
	oneByName   = []string{"docker.container.inspect", "docker.container.env", "docker.container.log", "docker.container.stop",
		"docker.container.restart", "docker.container.rm"}
)

// A docker whose config.json is hidden asks the daemon of its `default`
// context, without saying so where anybody reads it: a list of another
// machine's containers passed for the ones `docker ps` shows.
func TestAListOfTheDefaultContextSaysThatItIs(t *testing.T) {
	hiddenChoice(t)
	recordingDocker(t)
	for _, id := range dockerReads {
		v, err := runCap(t, id, capReq(t, id, nil))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		w := unreadIn(v)
		if w == nil {
			t.Errorf("%s says nothing of the context it asked: %+v", id, view.WarningsOf(v))
			continue
		}
		if !strings.Contains(w.Message, "`default` context") || !strings.Contains(w.Hint, "--context") {
			t.Errorf("%s: %+v, want the context it asked and the flag that names another", id, w)
		}
	}
}

// A container is acted on by its name, and another daemon may well have one of
// that name. The grant to stop `web` was given for the one a person sees.
func TestNoContainerIsReachedByNameInAContextNobodyChose(t *testing.T) {
	hiddenChoice(t)
	asked := recordingDocker(t)
	for _, id := range oneByName {
		for _, dry := range []bool{false, true} {
			req := capReq(t, id, map[string]any{"container": "web"})
			req.DryRun = dry
			v, err := runCap(t, id, req)
			verr := refusal(err)
			if verr == nil || verr.Code != "docker.context.unread" {
				t.Errorf("%s (dry run %v) = %+v, %v, want docker.context.unread", id, dry, v, err)
				continue
			}
			if verr.Input != "context" || !strings.Contains(verr.Hint, "--context") {
				t.Errorf("%s: %+v, want the context named as what to give", id, verr)
			}
		}
		if got := suggestContainers(t.Context(), capReq(t, id, nil)); got != nil {
			t.Errorf("%s completes %v, containers it then refuses", id, got)
		}
	}
	if b, err := os.ReadFile(asked); err == nil {
		t.Errorf("docker was asked all the same:\n%s", b)
	}
}

// Nothing is said, and nothing refused, where docker reads the choice itself,
// where the call or the environment names a daemon, and where whichever context
// is chosen reaches the daemon that was asked.
func TestAKnownDaemonIsNotSecondGuessed(t *testing.T) {
	other := map[string]string{"build-box": "tcp://build-box:2376"}
	socket := filepath.Join(t.TempDir(), "docker.sock")
	if err := os.WriteFile(socket, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "docker.sock")
	if err := os.Symlink(socket, link); err != nil {
		t.Fatal(err)
	}
	old := defaultDaemon
	defaultDaemon = "unix://" + link
	t.Cleanup(func() { defaultDaemon = old })

	for _, tc := range []struct {
		name   string
		inputs map[string]any
		set    func(t *testing.T)
	}{
		{"docker reads its config.json", nil, func(t *testing.T) { dockerConfig(t, other) }},
		{"there is no config.json", nil, func(t *testing.T) {
			if err := os.Remove(filepath.Join(dockerConfig(t, other), "config.json")); err != nil {
				t.Fatal(err)
			}
		}},
		{"the call names a context", map[string]any{"context": "default"}, func(t *testing.T) { hiddenChoice(t) }},
		{"the call names a host", map[string]any{"host": "tcp://lab:2376"}, func(t *testing.T) { hiddenChoice(t) }},
		{"DOCKER_CONTEXT names a context", nil, func(t *testing.T) { hiddenChoice(t); t.Setenv("DOCKER_CONTEXT", "build-box") }},
		{"DOCKER_HOST names a daemon", nil, func(t *testing.T) { hiddenChoice(t); t.Setenv("DOCKER_HOST", "tcp://lab:2376") }},
		{"no context was ever made", nil, func(t *testing.T) { hide(t, filepath.Join(dockerConfig(t, nil), "config.json")) }},
		{"every context reaches the same daemon", nil, func(t *testing.T) {
			hide(t, filepath.Join(dockerConfig(t, map[string]string{
				"by-link": "unix://" + link, "by-path": "unix://" + socket, "left-to-docker": "",
			}), "config.json"))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.set(t)
			recordingDocker(t)
			v, err := runCap(t, "docker.container.list", capReq(t, "docker.container.list", tc.inputs))
			if err != nil {
				t.Fatal(err)
			}
			if w := unreadIn(v); w != nil {
				t.Errorf("the list warns: %+v", w)
			}
			inputs := map[string]any{"container": "web"}
			for k, v := range tc.inputs {
				inputs[k] = v
			}
			removal := capReq(t, "docker.container.rm", inputs)
			removal.DryRun = true
			if _, err := runCap(t, "docker.container.rm", removal); err != nil {
				t.Errorf("a removal is refused: %v", err)
			}
		})
	}
}

// What cannot be ruled out is said: contexts this account may not list, and one
// whose file says nothing that can be read.
func TestContextsThatCannotBeReadAreNotTakenForNone(t *testing.T) {
	same := map[string]string{"desktop": defaultDaemon}
	for name, spoil := range map[string]func(t *testing.T, dir string){
		"the folder is hidden": func(t *testing.T, dir string) { hide(t, filepath.Join(dir, "contexts", "meta")) },
		"a file is hidden": func(t *testing.T, dir string) {
			hide(t, filepath.Join(dir, "contexts", "meta", "desktop", "meta.json"))
		},
		"a file is not JSON": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "contexts", "meta", "desktop", "meta.json"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := dockerConfig(t, same)
			hide(t, filepath.Join(dir, "config.json"))
			if (connection{}).contextUnread() {
				t.Fatal("a context that reaches the same daemon was taken for another")
			}
			spoil(t, dir)
			if !(connection{}).contextUnread() {
				t.Error("nothing is said, as if there were no other daemon")
			}
		})
	}
}

// The daemon of the `default` context is often not there at all, on a machine
// whose docker runs somewhere else, and starting it is not what that needs.
func TestAnUnreachableDefaultContextSaysThatAnotherMayBeChosen(t *testing.T) {
	scriptedDocker(t, "echo 'Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?' >&2\nexit 1\n")
	for _, hidden := range []bool{true, false} {
		if hidden {
			hiddenChoice(t)
		} else {
			dockerConfig(t, nil)
		}
		_, err := runCap(t, "docker.container.list", capReq(t, "docker.container.list", nil))
		verr := refusal(err)
		if verr == nil || verr.Code != "docker.unreachable" {
			t.Fatalf("hidden %v: %v, want docker.unreachable", hidden, err)
		}
		if strings.Contains(verr.Hint, "`docker context show`") != hidden {
			t.Errorf("hidden %v: hint = %q", hidden, verr.Hint)
		}
	}
}

// The way out is spelled for whoever reads it: a flag, a box, the operator's
// setting, or the profile the call came through.
func TestTheWayToNameTheContextIsTheReaders(t *testing.T) {
	hiddenChoice(t)
	recordingDocker(t)
	const forGood = "rta config set plugins.docker.context"
	for _, tc := range []struct {
		profile string
		surface plugin.Surface
		says    []string
	}{
		{"", plugin.SurfaceCLI, []string{"--context", "`" + forGood}},
		{"", plugin.SurfaceTUI, []string{"the context box", "`" + forGood}},
		{"", plugin.SurfaceMCP, []string{"the operator's `context` setting", "ask the operator to run `" + forGood}},
		{"prod", plugin.SurfaceCLI, []string{"the context of profile prod"}},
	} {
		req := capReq(t, "docker.container.rm", map[string]any{"container": "web"}).
			WithProfile(tc.profile, plugin.TunnelNone).WithSurface(tc.surface)
		_, err := runCap(t, "docker.container.rm", req)
		verr := refusal(err)
		if verr == nil {
			t.Fatalf("%v: not refused", tc)
		}
		for _, want := range tc.says {
			if !strings.Contains(verr.Hint, want) {
				t.Errorf("hint = %q, want %q in it", verr.Hint, want)
			}
		}
		if tc.profile != "" && strings.Contains(verr.Hint, forGood) {
			t.Errorf("hint = %q sends the reader past the profile", verr.Hint)
		}
	}
}

// Said beside what the answer already warns of, and once.
func TestTheContextIsSaidBesideTheOtherWarnings(t *testing.T) {
	hiddenChoice(t)
	fakeDocker(t)
	v, err := runCap(t, "docker.overview", capReq(t, "docker.overview", map[string]any{"detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, w := range view.WarningsOf(v) {
		codes = append(codes, w.Code)
	}
	slices.Sort(codes)
	if want := []string{"docker.context.unread", "docker.denied", "docker.denied"}; !slices.Equal(codes, want) {
		t.Errorf("warnings = %v, want %v", codes, want)
	}
}
