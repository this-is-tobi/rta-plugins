package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A kubeconfig that exists and names no current context made every call fail
// as kube.failed with kubectl's own sentence and no hint, when the two calls
// that fix it are this plugin's own: the listing of the contexts there are,
// and the switch that makes one current. An agent is told whose the fix is
// instead, since the listing needs a grant of its own for it
// (TestAnAgentIsNeitherToldTheContextsNorSentToTheListThatNeedsAGrant).
func TestAKubeconfigWithNoCurrentContextNamesTheCallsThatFixIt(t *testing.T) {
	for _, tc := range []struct {
		surface plugin.Surface
		want    string
	}{
		{plugin.SurfaceCLI, "`rta kube context list` shows the contexts this machine has, and `rta kube context set` makes one current"},
		{plugin.SurfaceTUI, "`kube.context.list` shows the contexts this machine has, and `kube.context.set` makes one current"},
		{plugin.SurfaceMCP, "ask the operator which context to use"},
	} {
		verr := classify(context.Background(), errors.New("exit status 1"), "error: current-context is not set\n",
			[]string{"get", "nodes"}, tc.surface)
		if verr.Code != "kube.context.none" {
			t.Errorf("%s: code = %q, want kube.context.none", tc.surface, verr.Code)
		}
		if !strings.Contains(verr.Hint, tc.want) {
			t.Errorf("%s: hint = %q, want %q in it", tc.surface, verr.Hint, tc.want)
		}
	}
}

// The switch to a context leaves the name for its reader to type, bare as a
// usage line spells it, rather than quoted as a name somebody gave.
func TestTheSwitchToAContextLeavesItsNameForTheReader(t *testing.T) {
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "`rta kube context set <name>` picks one",
		plugin.SurfaceTUI: "`kube.context.set name=<name>` picks one",
	} {
		if got := pickContext(sf); got != want {
			t.Errorf("%s: %q, want %q", sf, got, want)
		}
	}
}

// What kubectl says when it has no cluster to ask, which is that the one it tried in its
// place, on this machine, is not there.
const nothingOnLocalhost = `E1018 23:21:40.718598   43556 memcache.go:381] "Couldn't get current server API group list" ` +
	`err="Get \"http://localhost:8080/api?timeout=15s\": dial tcp [::1]:8080: connect: connection refused"
The connection to the server localhost:8080 was refused - did you specify the right host or port?`

// No program anywhere is called this, which is what a machine without kubectl is.
const kubectlNowhere = "rta-test-no-kubectl-on-this-path"

const twoContexts = `{"current-context":"","contexts":[{"name":"prod","context":{"cluster":"prod"}},{"name":"staging","context":{"cluster":"staging"}}],` +
	`"clusters":[{"name":"prod","cluster":{"server":"https://prod.example:6443"}},{"name":"staging","cluster":{"server":"https://staging.example:6443"}}]}`

// A kubeconfig with contexts and none of them current sends kubectl to localhost:8080 as
// one with no context does, and every list came back as a cluster that did not answer,
// with a VPN to check. What is missing is the choice of a context.
func TestAListWithNoCurrentContextSaysThatAndNotThatAClusterIsSilent(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		given        map[string]any
		code, hint   string
	}{
		{"contexts, none current", twoContexts, nil, "kube.context.none", "`rta kube context set` makes one current"},
		{"no context at all", `{"current-context":"","contexts":null}`, nil, "kube.noconfig", "KUBECONFIG names the files it reads"},
		{"a context that is there", `{"current-context":"proxy","contexts":[{"name":"proxy","context":{"cluster":"proxy"}}]}`, nil,
			"kube.unreachable", "the API server did not answer"},
		{"a context the call gives", twoContexts, map[string]any{"context": "prod"}, "kube.unreachable", "the API server did not answer"},
	} {
		c := newScriptedCluster(t)
		c.write(t, "config.json", tc.config)
		c.write(t, "get.fail", nothingOnLocalhost)
		_, err := runPodList(context.Background(), saReq(plugin.SurfaceCLI, false, tc.given))
		if verr := view.AsError(err, "kube.test.none"); err == nil || verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %+v, want %s with %q", tc.name, verr, tc.code, tc.hint)
		}
	}
}

// The page of the context in use says the same two things, where it sent the reader of a
// kubeconfig with no context at all to switch to one.
func TestTheContextInUseIsNotOneToPickWhereThereIsNone(t *testing.T) {
	for config, code := range map[string]string{
		twoContexts:                              "kube.context.none",
		`{"current-context":"","contexts":null}`: "kube.noconfig",
	} {
		c := newScriptedCluster(t)
		c.write(t, "config.json", config)
		_, err := runContextGet(context.Background(), saReq(plugin.SurfaceCLI, false, nil))
		verr := view.AsError(err, "kube.test.none")
		if err == nil || verr.Code != code {
			t.Errorf("%s: %+v, want %s", config, verr, code)
		}
		if sent := strings.Contains(verr.Hint, "rta kube context set"); sent != (code == "kube.context.none") {
			t.Errorf("%s: sent to switch to a context: %v (%q)", config, sent, verr.Hint)
		}
	}
}

// The kubeconfig is there and names a file that is not, which is what a cluster of minikube
// that was deleted leaves behind. A path with "kube" in it made that a machine with no
// kubeconfig, and sent its reader to a file with nothing wrong with it.
func TestAFileTheKubeconfigNamesIsNotTheKubeconfig(t *testing.T) {
	for _, stderr := range []string{
		"error: unable to read client-cert /home/ada/.minikube/client.crt for minikube due to open /home/ada/.minikube/client.crt: no such file or directory",
		"error: invalid configuration: [unable to read client-key /home/ada/.minikube/client.key for minikube due to " +
			"open /home/ada/.minikube/client.key: no such file or directory]",
		"error: unable to read certificate-authority /srv/kube/ca.crt for prod due to open /srv/kube/ca.crt: permission denied",
	} {
		verr := classify(context.Background(), errors.New("exit status 1"), stderr, []string{"get", "pods"}, plugin.SurfaceCLI)
		if verr.Code != "kube.credential.missing" || !strings.HasSuffix(stderr, verr.Message) {
			t.Errorf("%s: %q, want kube.credential.missing with the file in it", verr.Code, verr.Message)
		}
		if !strings.Contains(verr.Hint, "write it again") || verr.Absent != "" {
			t.Errorf("hint %q and tile %q, want what puts the file back and no tile's sentence", verr.Hint, verr.Absent)
		}
	}
}

// Only that address says kubectl had no cluster to ask. Any other that refused is a server
// the kubeconfig names, and the file is not read again to be told so.
func TestAServerThatRefusedIsNotPutDownToTheContext(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "config.json", twoContexts)
	c.write(t, "get.fail", "The connection to the server 10.0.0.1:6443 was refused - did you specify the right host or port?")
	_, err := runPodList(context.Background(), saReq(plugin.SurfaceCLI, false, nil))
	if verr := view.AsError(err, "kube.test.none"); err == nil || verr.Code != "kube.unreachable" {
		t.Errorf("%+v, want kube.unreachable", verr)
	}
	for _, call := range c.calls(t) {
		if strings.HasPrefix(call, "config view") {
			t.Errorf("the kubeconfig was read again: %q", c.calls(t))
		}
	}
}

// A kubectl that gives that answer to everything, reading its own file included, is asked
// for the file once: the failure of the question is not a reason to put it again.
func TestAKubectlThatFailsTheSameWayOnItsOwnFileIsNotAskedForever(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "config.fail", nothingOnLocalhost)
	c.write(t, "get.fail", nothingOnLocalhost)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := runPodList(ctx, saReq(plugin.SurfaceCLI, false, nil))
	if verr := view.AsError(err, "kube.test.none"); err == nil || verr.Code != "kube.unreachable" {
		t.Errorf("%+v, want kube.unreachable", verr)
	}
	if calls := c.calls(t); len(calls) != 2 {
		t.Errorf("kubectl was run %d times, want the list and one reading of its file", len(calls))
	}
}

// A machine with no kubectl, or no context to ask, has no cluster to give a verdict on, and
// a red page about one that was never contacted said something was broken where nothing
// is. The overview answers with the error every other call has, and a tile nobody pointed
// at a cluster says what would fill it in. One that was given a context asked about that
// one, and keeps its page or its error.
func TestAnOverviewWithNoClusterToAskIsNoVerdictOnOne(t *testing.T) {
	const noContexts = `{"kind":"Config","apiVersion":"v1","preferences":{},"clusters":null,"users":null,"contexts":null,"current-context":""}`
	for _, tc := range []struct {
		name, config string
		values       map[string]any
		code, absent string
		person       string
	}{
		{"no kubectl", "", nil, "kube.kubectl.missing",
			"No kubectl command here — install kubectl and this tile fills in.", "install it, or put it on PATH"},
		{"no kubectl, and a context given", "", map[string]any{"context": "prod"}, "kube.kubectl.missing", "", "install it, or put it on PATH"},
		{"no context", noContexts, nil, "kube.noconfig",
			"No kubeconfig context here — add one and this tile fills in.", "kubectl config get-contexts"},
		{"no context, the whole page", noContexts, map[string]any{"detail": true}, "kube.noconfig",
			"No kubeconfig context here — add one and this tile fills in.", "kubectl config get-contexts"},
		{"none current", twoContexts, nil, "kube.context.none",
			"No kubeconfig context is current — make one current and this tile fills in.", "`rta kube context set` makes one current"},
	} {
		c := newScriptedCluster(t)
		c.write(t, "get.fail", nothingOnLocalhost)
		if tc.config == "" {
			kubectlBin = kubectlNowhere
		} else {
			c.write(t, "config.json", tc.config)
		}
		for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
			v, err := runOverview(context.Background(), saReq(sf, false, tc.values))
			verr := view.AsError(err, "kube.test.none")
			if err == nil || verr.Code != tc.code {
				t.Fatalf("%s: the overview answers %#v and %v, want %s", tc.name, v, err, tc.code)
			}
			if verr.Absent != tc.absent {
				t.Errorf("%s: a tile says %q, want %q", tc.name, verr.Absent, tc.absent)
			}
			for _, bad := range []string{"VPN", "localhost", "memcache"} {
				if strings.Contains(verr.Message+verr.Hint, bad) {
					t.Errorf("%s: %s: the answer mentions %q: %+v", tc.name, sf, bad, verr)
				}
			}
			if sf == plugin.SurfaceCLI && !strings.Contains(verr.Hint, tc.person) {
				t.Errorf("%s: a person is not told %q: %q", tc.name, tc.person, verr.Hint)
			}
			if sf == plugin.SurfaceMCP && tc.config != "" && !strings.Contains(verr.Hint, "ask the operator") {
				t.Errorf("%s: an agent is not told it is the operator's to fix: %q", tc.name, verr.Hint)
			}
		}
		if n := len(c.listed(t, "namespaces")) + len(c.listed(t, "pods")) + len(c.listed(t, "nodes")); n != 0 {
			t.Errorf("%s: a cluster was asked %d times:\n%s", tc.name, n, strings.Join(c.calls(t), "\n"))
		}
	}
}

// Every list a person may have put on the dashboard says it too, and none that names a
// context does.
func TestATileOfAListWithNoClusterToAskSaysWhatFillsItIn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		given  map[string]any
		absent bool
	}{
		{"nothing given", nil, true},
		{"a context given", map[string]any{"context": "prod"}, false},
	} {
		c := newScriptedCluster(t)
		kubectlBin = kubectlNowhere
		_, err := runPodList(context.Background(), saReq(plugin.SurfaceCLI, false, tc.given))
		if verr := view.AsError(err, "kube.test.none"); (verr.Absent != "") != tc.absent {
			t.Errorf("no kubectl, %s: a tile says %q", tc.name, verr.Absent)
		}
		kubectlBin = filepath.Join(c.dir, "kubectl")
		c.write(t, "config.json", twoContexts)
		c.write(t, "get.fail", nothingOnLocalhost)
		_, err = runPodList(context.Background(), saReq(plugin.SurfaceCLI, false, tc.given))
		if verr := view.AsError(err, "kube.test.none"); (verr.Absent != "") != tc.absent {
			t.Errorf("none current, %s: a tile says %q", tc.name, verr.Absent)
		}
	}
}

// A context the call or the configuration names needs none to be current.
func TestAnOverviewOfAContextItIsGivenNeedsNoneToBeCurrent(t *testing.T) {
	c := newScriptedCluster(t)
	c.write(t, "config.json", twoContexts)
	c.write(t, "get.fail", nothingOnLocalhost)
	v, err := runOverview(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{"context": "prod"}))
	if err != nil {
		t.Fatal(err)
	}
	if status := keyValues(t, v)["status"]; status != "fail — the cluster did not answer" {
		t.Errorf("status = %q, want a cluster that did not answer", status)
	}
	// Which of its lists, nobody can say: the first to learn that the cluster does not
	// answer says it for those that have yet to start.
	asked := kubectlCalls(t, c)
	if len(asked) == 0 {
		t.Error("its cluster was asked nothing")
	}
	for _, line := range asked {
		if !strings.Contains(line, "--context=prod") {
			t.Errorf("%q: asked of another cluster than the one named", line)
		}
	}
}
