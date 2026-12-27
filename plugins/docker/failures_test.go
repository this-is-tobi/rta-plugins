package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The headline row of the overview says which of four things happened, in the
// words kube.overview uses for the same four, because "did not answer" sends
// somebody to check a daemon and a network, and said of a missing binary, a
// socket that refused this account or a context that does not exist it sent
// them the wrong way.
func TestTheDaemonRowSaysWhichKindOfFailureItHit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		script string
		want   string
	}{
		{"the daemon is not running",
			"echo 'Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?' >&2\nexit 1\n",
			"did not answer — Cannot connect to the Docker daemon"},
		{"the socket refuses this account",
			"echo 'permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock' >&2\nexit 1\n",
			"answered, and refused — permission denied while trying to"},
		{"the context does not exist",
			"echo 'context \"lab\": context not found: open /nowhere/lab: no such file or directory' >&2\nexit 1\n",
			"was never contacted — context \"lab\": context not found"},
		{"the daemon answers with something nobody classified",
			"echo 'Error response from daemon: boom' >&2\nexit 1\n",
			"could not be read — boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scriptedDocker(t, tc.script)
			if got := daemonRow(t); !strings.HasPrefix(got, tc.want) {
				t.Errorf("daemon = %q, want it to begin %q", got, tc.want)
			}
		})
	}
}

// The words are kube's, one for each code that says what happened, and the
// vaguest for the rest: a code nobody mapped may well be a daemon that answered.
func TestTheWordsForTheDaemonAreKubesAndTheDefaultClaimsNothing(t *testing.T) {
	for code, want := range map[string]string{
		"docker.unreachable":     "did not answer",
		"docker.denied":          "answered, and refused",
		"docker.context.unknown": "was never contacted",
		"docker.cancelled":       "was never contacted",
		"docker.failed":          "could not be read",
		"docker.new.code":        "could not be read",
	} {
		if got := daemonAnswer(code); got != want {
			t.Errorf("%s reads %q, want %q", code, got, want)
		}
	}
}

const dockersWarning = "WARNING: Error loading config file: open /home/me/.docker/config.json: operation not permitted"

// The CLI warns about a config.json it may not open before it says anything
// else, and a sandbox that hides the file has every call begin with it: the
// first line of stderr was taken for the failure, and a container that is not
// there, a daemon that is down and a context nobody made all read as
// "operation not permitted".
func TestAFailureIsDockersErrorAndNotTheWarningBeforeIt(t *testing.T) {
	for _, tc := range []struct{ name, stderr, code, says string }{
		{"a container that is not there", "Error response from daemon: No such container: web", "docker.notfound", "No such container: web"},
		{"a daemon that is down", "Cannot connect to the Docker daemon at tcp://127.0.0.1:1. Is the docker daemon running?",
			"docker.unreachable", "Cannot connect to the Docker daemon"},
		{"a context nobody made", `context "lab": context not found: open /nowhere: no such file or directory`,
			"docker.context.unknown", "context not found"},
		{"a refusal of the daemon's own", "Error response from daemon: exec: permission denied", "docker.failed", "exec: permission denied"},
		{"a failure nobody classified", "boom", "docker.failed", "boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, before := range []string{"", dockersWarning + "\n", dockersWarning + "\nWARNING: another\n"} {
				scriptedDocker(t, "printf '%s\\n' '"+before+tc.stderr+"' >&2\nexit 1\n")
				_, verr := run(t.Context(), connection{}, "ps")
				if verr == nil || verr.Code != tc.code || !strings.Contains(verr.Message, tc.says) {
					t.Errorf("after %q: %+v, want %s saying %q", before, verr, tc.code, tc.says)
				} else if strings.Contains(verr.Message, "WARNING") {
					t.Errorf("after %q the failure still begins with docker's warning: %s", before, verr.Message)
				}
			}
		})
	}
	scriptedDocker(t, "echo '"+dockersWarning+"' >&2\nexit 1\n")
	if _, verr := run(t.Context(), connection{}, "ps"); verr == nil || verr.Code != "docker.failed" || verr.Message != dockersWarning {
		t.Errorf("a docker that said nothing else: %+v, want its warning, which is all there is", verr)
	}
}

func daemonRow(t *testing.T) string {
	t.Helper()
	v, err := runOverview(t.Context(), overviewReq(t, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == "daemon" {
			return p.Value
		}
	}
	t.Fatal("no daemon row")
	return ""
}
