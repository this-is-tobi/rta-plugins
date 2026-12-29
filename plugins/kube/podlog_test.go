package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// verbKubectl is a kubectl that answers each of its verbs from what the test wrote for it, byte
// for byte, and says what it was called with. A verb nothing was written for fails, so a call a
// test did not expect is one it hears of.
type verbKubectl struct{ dir string }

func newVerbKubectl(t *testing.T) verbKubectl {
	t.Helper()
	k := verbKubectl{dir: t.TempDir()}
	dir := shellQuote(k.dir)
	script := `#!/bin/sh
echo "$*" >> ` + dir + `/calls
if [ -f ` + dir + `/"$1".fails ]; then
	cat ` + dir + `/"$1".fails >&2
	exit 1
fi
cat ` + dir + `/"$1".says
`
	path := filepath.Join(k.dir, "kubectl")
	if err := writeKubectl(path, script); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = path
	t.Cleanup(func() { kubectlBin = orig })
	return k.current(t, "lab")
}

// current makes name the context that is current in the kubeconfig, which holds lab and prod, and
// adrift, whose cluster it does not. It may be one that it does not hold, or none.
func (k verbKubectl) current(t *testing.T, name string) verbKubectl {
	t.Helper()
	return k.says(t, "config", `{"current-context":"`+name+`","contexts":[{"name":"lab","context":{"cluster":"lab"}},`+
		`{"name":"prod","context":{"cluster":"prod"}},{"name":"my lab","context":{"cluster":"lab"}},{"name":"adrift","context":{"cluster":"sunk"}}],`+
		`"clusters":[{"name":"lab","cluster":{"server":"https://lab.test:6443"}},{"name":"prod","cluster":{"server":"https://prod.test:6443"}}]}`)
}

func (k verbKubectl) says(t *testing.T, verb, stdout string) verbKubectl {
	t.Helper()
	if err := os.WriteFile(filepath.Join(k.dir, verb+".says"), []byte(stdout), 0o600); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k verbKubectl) fails(t *testing.T, verb, stderr string) verbKubectl {
	t.Helper()
	if err := os.WriteFile(filepath.Join(k.dir, verb+".fails"), []byte(stderr), 0o600); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k verbKubectl) calls(t *testing.T) []string { return (&scriptedCluster{dir: k.dir}).calls(t) }

// called is the calls of one verb.
func (k verbKubectl) called(t *testing.T, verb string) []string {
	return slices.DeleteFunc(k.calls(t), func(call string) bool { return !strings.HasPrefix(call, verb+" ") })
}

// asked is req as the host makes it of a call: the defaults the declaration states filled in.
func asked(t *testing.T, id string, sf plugin.Surface, dryRun bool, values map[string]any) plugin.Request {
	t.Helper()
	return plugin.ResolveRequest(capabilityNamed(t, id), plugin.Inputs{Caller: values}, dryRun, false).WithSurface(sf)
}

// onTheCluster is every call that went to the cluster, past the reads of the kubeconfig.
func (k verbKubectl) onTheCluster(t *testing.T) []string {
	return slices.DeleteFunc(k.calls(t), func(call string) bool { return strings.HasPrefix(call, "config ") })
}

func with(values map[string]any, more ...any) map[string]any {
	out := map[string]any{}
	for name, value := range values {
		out[name] = value
	}
	for i := 0; i < len(more); i += 2 {
		out[more[i].(string)] = more[i+1]
	}
	return out
}

var webPod = map[string]any{"pod": "web-1", "namespace": "shop"}

func readLog(t *testing.T, sf plugin.Surface, values map[string]any) (view.Text, error) {
	t.Helper()
	v, err := runLogGet(context.Background(), asked(t, "kube.log.get", sf, false, values))
	if err != nil {
		return view.Text{}, err
	}
	return v.(view.Text), nil
}

// aPod is web-1 with the containers given, as JSON of the parts that are read.
func aPod(annotations, spec, status string) string {
	return `{"metadata":{"name":"web-1","namespace":"shop","annotations":{` + annotations + `}},` +
		`"spec":{"nodeName":"n1",` + spec + `},"status":{"phase":"Running",` + status + `}}`
}

const (
	oneContainer = `"containers":[{"name":"web"}]`
	running      = `"state":{"running":{}}`
	crashed      = `"lastState":{"terminated":{"reason":"OOMKilled","exitCode":137}}`
	webRunning   = `"containerStatuses":[{"name":"web",` + running + `}]`
)

// A log holds whatever the program printed, which is what a grant is for, and what the grant
// names is the namespace: a pod's name is another one after a rollout. No call names several,
// or every one, and none is made without one: it would name no record, and the only grant that
// covers such a call is on every namespace of the cluster.
func TestALogIsReadBehindAGrantOnItsNamespace(t *testing.T) {
	c := capabilityNamed(t, "kube.log.get")
	if c.Safety != plugin.Write || !c.NeedsGrant || !c.Idempotent || c.Scope != "namespace" {
		t.Errorf("safety %v, needs a grant %v, idempotent %v, scope %q, want a write behind a grant on the namespace that may be repeated",
			c.Safety, c.NeedsGrant, c.Idempotent, c.Scope)
	}
	namesItsOneNamespace(t, c, map[string]any{"pod": "web-1"})
	if len(c.Agent) > 350 {
		t.Errorf("every agent is sent %d characters of it at each session: %s", len(c.Agent), c.Agent)
	}
}

// namesItsOneNamespace holds a capability that acts in one namespace to naming it: the input is
// required of a person and of an agent, a profile cannot give it, and the fence of one refuses a
// call without it.
func namesItsOneNamespace(t *testing.T, c plugin.Capability, others map[string]any) {
	t.Helper()
	f := inputOf(c, "namespace")
	if f.Type != plugin.String || f.Local || f.Config != "namespace" || !f.Live || f.Suggest == nil {
		t.Errorf("the namespace is %+v, want one text an agent may give, with the config's default and a live completion", f)
	}
	for _, name := range []string{"all-namespaces", "in-namespace"} {
		if inputOf(c, name).Name != "" {
			t.Errorf("%s declares %s, which is no part of what the grant is checked on", c.ID, name)
		}
	}
	for _, sf := range []plugin.Surface{plugin.SurfaceMCP, plugin.SurfaceCLI, plugin.SurfaceTUI} {
		for _, blank := range []map[string]any{others, with(others, "namespace", "")} {
			missing := plugin.Missing(c, blank, sf)
			if len(missing) != 1 || missing[0].Name != "namespace" {
				t.Errorf("on %s the call %v is missing %v, want its namespace", sf, blank, missing)
			}
		}
	}
	for name, in := range map[string]plugin.Inputs{
		"a fence":       {Fence: plugin.Fence{"namespace": {"shop"}}, Caller: others},
		"a profile set": {ProfileName: "lab", Profile: map[string]any{"namespace": "shop"}, Caller: others},
	} {
		if got := plugin.ResolveRequest(c, in, false, false).String("namespace"); got != "" {
			t.Errorf("%s filled the namespace with %q after the grant was checked on none", name, got)
		}
	}
	fence := plugin.Fence{"namespace": {"shop"}}
	if breach := plugin.CheckFence(c, plugin.Inputs{Fence: fence, Caller: others}); breach == nil || !breach.Blank {
		t.Errorf("a call that names no namespace got past the fence: %+v", breach)
	}
	if breach := plugin.CheckFence(c, plugin.Inputs{Fence: fence, Caller: with(others, "namespace", "payments")}); breach == nil {
		t.Error("a namespace outside the fence got past it")
	}
}

// What a caller names is a name before kubectl is run at all: a value that starts with a dash is
// one of its flags, one with a `/` names a kind, and a namespace of white space alone would be
// read as none, which is the context's own.
func TestALogIsReadForNamesAlone(t *testing.T) {
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
		for _, tc := range []struct {
			input, value, code string
		}{
			{"pod", "--kubeconfig=/tmp/theirs", "kube.name.invalid"},
			{"pod", "-f", "kube.name.invalid"},
			{"pod", "deployment/web", "kube.name.invalid"},
			{"pod", "web-1 --follow", "kube.name.invalid"},
			{"pod", "Web_1", "kube.name.invalid"},
			{"pod", "  ", "kube.name.empty"},
			{"container", "--previous", "kube.name.invalid"},
			{"container", "web,sidecar", "kube.name.invalid"},
			{"namespace", "-A", "kube.name.invalid"},
			{"namespace", "shop --all-namespaces", "kube.name.invalid"},
			{"namespace", " ", "kube.namespace.empty"},
		} {
			k := newVerbKubectl(t)
			for _, dryRun := range []bool{false, true} {
				_, err := runLogGet(context.Background(), asked(t, "kube.log.get", sf, dryRun, with(webPod, tc.input, tc.value)))
				if err == nil {
					t.Fatalf("%s %q was taken", tc.input, tc.value)
				}
				if verr := asViewError(t, err); verr.Code != tc.code || verr.Input != tc.input {
					t.Errorf("%s %q: %s on %q, want %s", tc.input, tc.value, verr.Code, verr.Input, tc.code)
				}
			}
			if calls := k.calls(t); len(calls) != 0 {
				t.Errorf("%s %q reached kubectl: %q", tc.input, tc.value, calls)
			}
		}
	}
}

// The pod first and then the log, both in the namespace the call names and on its context, each
// value in the argument of its flag, and never followed.
func TestALogIsAskedForOnceAndToItsEnd(t *testing.T) {
	const tail = " --request-timeout=15s --context=homelab --namespace=shop"
	for _, tc := range []struct {
		name   string
		values map[string]any
		want   string
	}{
		{"as it is", nil, "logs web-1 --container=web --tail=100"},
		{"fewer lines", map[string]any{"lines": 20}, "logs web-1 --container=web --tail=20"},
		{"the run before", map[string]any{"previous": true}, "logs web-1 --container=web --tail=100 --previous"},
		{"the last while", map[string]any{"since": "90m"}, "logs web-1 --container=web --tail=100 --since=1h30m0s"},
	} {
		k := newVerbKubectl(t).says(t, "logs", "one\ntwo\n").
			says(t, "get", aPod("", oneContainer, `"containerStatuses":[{"name":"web","restartCount":1,`+running+`,`+crashed+`}]`))
		values := with(webPod, "context", "homelab")
		for name, value := range tc.values {
			values[name] = value
		}
		got, err := readLog(t, plugin.SurfaceCLI, values)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.Body != "one\ntwo" || got.Syntax != "log" || len(got.Warnings) != 0 {
			t.Errorf("%s: %+v, want the two lines as a log and nothing beside them", tc.name, got)
		}
		calls := k.onTheCluster(t)
		if want := []string{"get pod/web-1 -o json" + tail, tc.want + tail}; !slices.Equal(calls, want) {
			t.Errorf("%s: kubectl was asked\n%s\nwant\n%s", tc.name, strings.Join(calls, "\n"), strings.Join(want, "\n"))
		}
	}
}

// The container is the one the call names, or else the one the pod says is its default, or its
// first, and an answer that chose says which and names the others.
func TestALogSaysWhichContainerItIsOf(t *testing.T) {
	const several = `"initContainers":[{"name":"migrate"}],"containers":[{"name":"web"},{"name":"proxy"}],"ephemeralContainers":[{"name":"debugger"}]`
	const status = `"initContainerStatuses":[{"name":"migrate","state":{"terminated":{"exitCode":0}}}],` +
		`"containerStatuses":[{"name":"proxy",` + running + `},{"name":"web",` + running + `}],` +
		`"ephemeralContainerStatuses":[{"name":"debugger",` + running + `}]`
	for _, tc := range []struct {
		name, annotation, asked string
		read                    string
		says                    []string
	}{
		{"its first", "", "", "web", []string{"container web", "proxy, migrate (init), debugger (ephemeral)"}},
		{"its default", `"kubectl.kubernetes.io/default-container":"proxy"`, "", "proxy", []string{"container proxy", "web, migrate (init), debugger (ephemeral)"}},
		{"a default it does not have", `"kubectl.kubernetes.io/default-container":"gone"`, "", "web", []string{"container web"}},
		{"one that is named", `"kubectl.kubernetes.io/default-container":"proxy"`, "web", "web", nil},
		{"an init one", "", "migrate", "migrate", nil},
		{"an ephemeral one", "", "debugger", "debugger", nil},
	} {
		k := newVerbKubectl(t).says(t, "get", aPod(tc.annotation, several, status)).says(t, "logs", "hello\n")
		got, err := readLog(t, plugin.SurfaceMCP, with(webPod, "container", tc.asked))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if calls := k.called(t, "logs"); len(calls) != 1 || !strings.Contains(calls[0], " --container="+tc.read+" ") {
			t.Errorf("%s: read %q, want container %s", tc.name, calls, tc.read)
		}
		if got.Body != "hello" {
			t.Errorf("%s: the body is %q, want the log alone", tc.name, got.Body)
		}
		if len(tc.says) == 0 {
			if len(got.Warnings) != 0 {
				t.Errorf("%s: %+v, want nothing said of a container the call named", tc.name, got.Warnings)
			}
			continue
		}
		if len(got.Warnings) != 1 || !got.Warnings[0].Advisory || got.Warnings[0].Code != "kube.log.container" {
			t.Fatalf("%s: %+v, want one advisory that says which container was read", tc.name, got.Warnings)
		}
		for _, want := range tc.says {
			if !strings.Contains(got.Warnings[0].Message, want) {
				t.Errorf("%s: %q does not say %q", tc.name, got.Warnings[0].Message, want)
			}
		}
	}

	k := newVerbKubectl(t).says(t, "get", aPod("", several, status))
	_, err := readLog(t, plugin.SurfaceCLI, with(webPod, "container", "wbe"))
	verr := asViewError(t, err)
	if verr.Code != "kube.log.container.unknown" || verr.Input != "container" || !strings.Contains(verr.Hint, "web, proxy, migrate (init), debugger (ephemeral)") {
		t.Errorf("a container the pod does not have: %+v, want the ones it has", verr)
	}
	if calls := k.called(t, "logs"); len(calls) != 0 {
		t.Errorf("and kubectl was asked for its log: %q", calls)
	}
}

// Whether there is a log to read is told from the pod, in words that say what to do, and before
// kubectl is asked for one: the kubelet's own say neither which input asked nor where to look.
func TestALogThatIsNotThereIsSaidFromThePod(t *testing.T) {
	const waiting = `"state":{"waiting":{"reason":"ImagePullBackOff"}}`
	for _, tc := range []struct {
		name, spec, status string
		previous           bool
		code, input        string
		message, hint      string
	}{
		{name: "the run before of one that never restarted", status: webRunning, previous: true,
			code: "kube.log.previous.none", input: "previous", message: "has not restarted", hint: "leave --previous out"},
		{name: "the run before of one that never started", status: `"containerStatuses":[{"name":"web",` + waiting + `}]`, previous: true,
			code: "kube.log.previous.none", input: "previous", message: "has not restarted"},
		{name: "a run its node has let go of", status: `"containerStatuses":[{"name":"web","restartCount":3,` + running + `}]`, previous: true,
			code: "kube.log.previous.none", input: "previous", message: "has restarted 3 times, and its node no longer holds"},
		{name: "an image that is not there", status: `"containerStatuses":[{"name":"web",` + waiting + `}]`,
			code: "kube.log.unstarted", message: "container web of shop/web-1 has not started, so it has no log: ImagePullBackOff",
			hint: "`rta kube event list --namespace shop --context lab` shows"},
		{name: "a pod no node has taken", status: `"phase":"Pending"`,
			code: "kube.log.unstarted", message: "has no log: Pending"},
		{name: "a pod that was evicted first", status: `"phase":"Failed","reason":"Evicted"`,
			code: "kube.log.unstarted", message: "has no log: Evicted"},
		{name: "one behind its init containers", spec: `"initContainers":[{"name":"migrate"}],` + oneContainer,
			status: `"containerStatuses":[{"name":"web","state":{"waiting":{"reason":"PodInitializing"}}}]`,
			code:   "kube.log.unstarted", message: "PodInitializing", hint: "migrate (init)"},
	} {
		spec := tc.spec
		if spec == "" {
			spec = oneContainer
		}
		k := newVerbKubectl(t).says(t, "get", aPod("", spec, tc.status))
		_, err := readLog(t, plugin.SurfaceCLI, with(webPod, "previous", tc.previous))
		if err == nil {
			t.Fatalf("%s: a log was answered", tc.name)
		}
		verr := asViewError(t, err)
		if verr.Code != tc.code || verr.Input != tc.input || !strings.Contains(verr.Message, tc.message) || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %s on %q\n  %s\n  %s", tc.name, verr.Code, verr.Input, verr.Message, verr.Hint)
		}
		if calls := k.called(t, "logs"); len(calls) != 0 {
			t.Errorf("%s: kubectl was asked for the log all the same: %q", tc.name, calls)
		}
	}
}

// An empty log is an answer, and of a container that has restarted it is not all of one: what
// it said before it stopped is another log. A container that is waiting to start again has no
// run but that one, which is the log the kubelet gives for it, so what is said is how it ended.
func TestTheEmptyLogOfAContainerThatRestartedSaysWhereTheOtherOneIs(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		values       map[string]any
		empty        string
		says         []string
		hint         []string
	}{
		{name: "one that never restarted", status: webRunning, empty: "the log of container web is empty"},
		{name: "one looked at for a while", status: webRunning, values: map[string]any{"since": "10m"},
			empty: "the log of container web holds nothing from the last 10m"},
		{name: "one that runs again", status: `"containerStatuses":[{"name":"web","restartCount":4,` + running + `,` + crashed + `}]`,
			empty: "the log of container web is empty", says: []string{"has restarted 4 times and the log of this run is empty", "OOMKilled, exit code 137"},
			hint: []string{`kube_log_get {"container":"web","namespace":"shop","pod":"web-1","previous":true}`}},
		{name: "one that waits to run again", status: `"containerStatuses":[{"name":"web","restartCount":4,"state":{"waiting":{"reason":"CrashLoopBackOff"}},` + crashed + `}]`,
			empty: "the log of container web is empty", says: []string{"CrashLoopBackOff", "the log of its last run", "OOMKilled, exit code 137, and it is empty"},
			hint: []string{"kube_event_list", `"previous":true`, "once the container has started again"}},
		{name: "the run before", status: `"containerStatuses":[{"name":"web","restartCount":4,` + running + `,` + crashed + `}]`,
			values: map[string]any{"previous": true}, empty: "the log of the run of container web before its last restart is empty"},
	} {
		newVerbKubectl(t).says(t, "get", aPod("", oneContainer, tc.status)).says(t, "logs", "")
		values := with(webPod)
		for name, value := range tc.values {
			values[name] = value
		}
		got, err := readLog(t, plugin.SurfaceMCP, values)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got.Body != "" || got.Empty != tc.empty {
			t.Errorf("%s: the body is %q and %q, want nothing and %q", tc.name, got.Body, got.Empty, tc.empty)
		}
		if len(tc.says) == 0 {
			if len(got.Warnings) != 0 {
				t.Errorf("%s: %+v, want nothing beside it", tc.name, got.Warnings)
			}
			continue
		}
		if len(got.Warnings) != 1 || !got.Warnings[0].Advisory {
			t.Fatalf("%s: %+v, want one advisory", tc.name, got.Warnings)
		}
		for _, want := range tc.says {
			if !strings.Contains(got.Warnings[0].Message, want) {
				t.Errorf("%s: %q does not say %q", tc.name, got.Warnings[0].Message, want)
			}
		}
		for _, want := range tc.hint {
			if !strings.Contains(got.Warnings[0].Hint, want) {
				t.Errorf("%s: the hint %q does not say %q", tc.name, got.Warnings[0].Hint, want)
			}
		}
	}

	// A log that has something in it is what was asked for, whatever ran before.
	newVerbKubectl(t).says(t, "logs", "listening\n").
		says(t, "get", aPod("", oneContainer, `"containerStatuses":[{"name":"web","restartCount":4,`+running+`,`+crashed+`}]`))
	if got, err := readLog(t, plugin.SurfaceMCP, webPod); err != nil || len(got.Warnings) != 0 {
		t.Errorf("a log with a line in it: %+v and %v, want the line and nothing beside it", got, err)
	}
}

// What is held of a log is bounded, and what is given up is its beginning: the reason a program
// stopped is the last thing it printed. The line the bound went through is no line of the log.
func TestALogIsHeldToItsEnd(t *testing.T) {
	orig := maxLogHeld
	maxLogHeld = 64
	t.Cleanup(func() { maxLogHeld = orig })

	long := strings.Repeat("a line that says nothing of it\n", 5000) + "panic: out of ideas\nexit status 2\n"
	newVerbKubectl(t).says(t, "get", aPod("", oneContainer, webRunning)).says(t, "logs", long)
	got, err := readLog(t, plugin.SurfaceCLI, with(webPod, "lines", 5000))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(got.Body, "panic: out of ideas\nexit status 2") || len(got.Body) > maxLogHeld {
		t.Errorf("the body is %d bytes, %q, want the end of the log within %d", len(got.Body), got.Body, maxLogHeld)
	}
	if first, _, _ := strings.Cut(got.Body, "\n"); first != "panic: out of ideas" {
		t.Errorf("the body opens with %q, which is a part of a line", first)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "kube.log.partial" || got.Warnings[0].Advisory {
		t.Errorf("%+v, want the answer to say it is a part", got.Warnings)
	}

	for name, tc := range map[string]struct {
		writes []string
		want   string
		cut    bool
	}{
		"nothing":                       {nil, "", false},
		"as much as is held":            {[]string{strings.Repeat("x", 64)}, strings.Repeat("x", 64), false},
		"a byte more":                   {[]string{"y", strings.Repeat("x", 64)}, strings.Repeat("x", 64), true},
		"one write longer than is held": {[]string{"y\n" + strings.Repeat("x", 90) + "\nlast\n"}, "last", true},
		"many small ones":               {slices.Repeat([]string{"12345678\n"}, 20), strings.TrimSuffix(strings.Repeat("12345678\n", 7), "\n"), true},
	} {
		var end logEnd
		for _, w := range tc.writes {
			if n, err := end.Write([]byte(w)); n != len(w) || err != nil {
				t.Fatalf("%s: wrote %d of %d, %v", name, n, len(w), err)
			}
		}
		if got := end.text(); got != tc.want || end.cut != tc.cut {
			t.Errorf("%s: %q, cut %v, want %q, cut %v", name, got, end.cut, tc.want, tc.cut)
		}
	}
}

// A program prints what it likes: colours, a NUL, bytes that are no text. The log is answered
// as it was printed, since what a terminal may not act on is for the renderer, and it encodes.
func TestALogOfAnyBytesIsAnAnswer(t *testing.T) {
	printed := "\x1b[31merror\x1b[0m\n\x1b]0;title\x07\nnul \x00 here\r\nlatin \xe9t\xe9\n"
	newVerbKubectl(t).says(t, "get", aPod("", oneContainer, webRunning)).says(t, "logs", printed)
	got, err := readLog(t, plugin.SurfaceMCP, webPod)
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != strings.TrimSuffix(printed, "\n") {
		t.Errorf("the body is %q, want what was printed", got.Body)
	}
	raw, err := view.Marshal(got)
	if err != nil {
		t.Fatalf("the answer does not encode: %v", err)
	}
	if strings.ContainsAny(string(raw), "\x00\x1b\x07") || !strings.Contains(string(raw), `nul \u0000 here`) {
		t.Errorf("the answer is written as %s, want its controls escaped", raw)
	}
}

// A dry run says what would be read and on which cluster, and asks that cluster for nothing, the
// pod included.
func TestADryRunReadsNoLog(t *testing.T) {
	k := newVerbKubectl(t)
	for want, values := range map[string]map[string]any{
		"would read the last 100 lines printed by the pod's default container, or else its first, of pod shop/web-1 on context lab": webPod,
		"would read the last 1 line printed in the last 2h by container web of pod shop/web-1 on context homelab, from the run before its last restart": with(
			webPod, "context", "homelab", "container", "web", "lines", 1, "since", "2h", "previous", true),
	} {
		v, err := runLogGet(context.Background(), asked(t, "kube.log.get", plugin.SurfaceCLI, true, values))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Text).Body; got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
	if calls := k.onTheCluster(t); len(calls) != 0 {
		t.Errorf("the cluster was asked %q", calls)
	}
}

// A call that names no context is made on the one that was current as it began, every part of it
// and every call its hints name: kubectl finds the current one again each time it is run, and
// somebody may have made another one current in between.
func TestALogAndItsPodAreOfOneCluster(t *testing.T) {
	const crashing = `"containerStatuses":[{"name":"web","restartCount":4,` + running + `,` + crashed + `}]`
	for _, tc := range []struct {
		name, current string
		context, hint string
	}{
		{"the current one", "prod", " --context=prod ", "`rta kube log get web-1 --namespace shop --container web --previous --context prod`"},
		// kubectl takes a name with a space in it, and a call that gives this plugin one is refused.
		{"one a hint cannot name", "my lab", " --context=my lab ", "`rta kube log get web-1 --namespace shop --container web --previous`"},
		// Where there is no context, as in a pod, kubectl reaches a cluster all the same.
		{"none", "", "", "`rta kube log get web-1 --namespace shop --container web --previous`"},
	} {
		k := newVerbKubectl(t).current(t, tc.current).says(t, "get", aPod("", oneContainer, crashing)).says(t, "logs", "")
		got, err := readLog(t, plugin.SurfaceCLI, webPod)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		calls := k.onTheCluster(t)
		if len(calls) != 2 {
			t.Errorf("%s: the cluster was asked %q, want the pod and its log", tc.name, calls)
		}
		for _, call := range calls {
			if tc.context == "" && strings.Contains(call, "--context") || !strings.Contains(call+" ", tc.context) {
				t.Errorf("%s: kubectl was asked %q, want%s", tc.name, call, tc.context)
			}
		}
		if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0].Hint, tc.hint) {
			t.Errorf("%s: %+v, want the call that reads the other log, %s", tc.name, got.Warnings, tc.hint)
		}
	}

	v, err := runLogGet(context.Background(), asked(t, "kube.log.get", plugin.SurfaceCLI, true, webPod))
	if err != nil || !strings.HasSuffix(v.(view.Text).Body, " of pod shop/web-1 on the cluster kubectl reaches with no context current") {
		t.Errorf("with no context the dry run says %v, %v", v, err)
	}

	k := newVerbKubectl(t).current(t, "gone")
	_, err = readLog(t, plugin.SurfaceCLI, webPod)
	if verr := asViewError(t, err); verr.Code != "kube.context.unknown" || verr.Input != "" || len(k.onTheCluster(t)) != 0 {
		t.Errorf("a current context that is not there: %+v after %q, want it refused as kube.context.get does, on no input", verr, k.calls(t))
	}
}

// What the API server refuses is said for whoever can act on it: the permission is the
// cluster's to give, to the identity of the kubeconfig, and the grant that let the call in has
// nothing to do with it.
func TestALogTheClusterRefusesSaysWhoCanAllowIt(t *testing.T) {
	const forbidden = `Error from server (Forbidden): pods "web-1" is forbidden: User "system:serviceaccount:ops:rta" ` +
		`cannot get resource "%s" in API group "" in the namespace "shop"`
	pod := aPod("", oneContainer, webRunning)
	for _, tc := range []struct {
		name          string
		k             func() verbKubectl
		code, input   string
		message, hint string
		refused       bool
	}{
		{name: "the pod", k: func() verbKubectl {
			return newVerbKubectl(t).fails(t, "get", strings.ReplaceAll(forbidden, "%s", "pods"))
		}, code: "kube.denied", message: `cannot get resource "pods"`, hint: "needs `get` on `pods` in namespace shop, which whoever administers the cluster", refused: true},
		{name: "its log", k: func() verbKubectl {
			return newVerbKubectl(t).says(t, "get", pod).fails(t, "logs", strings.ReplaceAll(forbidden, "%s", "pods/log"))
		}, code: "kube.denied", message: `cannot get resource "pods/log"`, hint: "needs `get` on `pods/log` in namespace shop, which whoever administers the cluster", refused: true},
		{name: "its log, by the kubelet, which turns the API server away", k: func() verbKubectl {
			return newVerbKubectl(t).says(t, "get", pod).fails(t, "logs", "Error from server (Forbidden): Forbidden "+
				"(user=kube-apiserver-kubelet-client, verb=get, resource=nodes, subresource=proxy) ( pods/log web-1)")
		}, code: "kube.denied", message: "user=kube-apiserver-kubelet-client", hint: "not said to be for want of a permission of the identity this context uses", refused: true},
		{name: "a pod that is gone", k: func() verbKubectl {
			return newVerbKubectl(t).fails(t, "get", `Error from server (NotFound): pods "web-1" not found`)
		}, code: "kube.pod.notfound", input: "pod", message: `no pod named "web-1" in namespace "shop"`, hint: "`rta kube pod list --namespace shop --context lab` lists"},
		{name: "a node that does not answer", k: func() verbKubectl {
			return newVerbKubectl(t).says(t, "get", pod).fails(t, "logs",
				`Error from server: Get "https://10.0.0.5:10250/containerLogs/shop/web-1/web?tailLines=100": dial tcp 10.0.0.5:10250: connect: no route to host`)
		}, code: "kube.log.node", message: "the kubelet of node n1 did not give the log of shop/web-1: dial tcp 10.0.0.5:10250: connect: no route to host",
			hint: "`rta kube node list --context lab` shows"},
		{name: "a cluster that does not answer", k: func() verbKubectl {
			return newVerbKubectl(t).fails(t, "get", `Unable to connect to the server: dial tcp 10.0.0.1:6443: i/o timeout`)
		}, code: "kube.unreachable", message: "Unable to connect to the server", hint: "check the VPN"},
	} {
		tc.k()
		_, err := readLog(t, plugin.SurfaceCLI, webPod)
		if err == nil {
			t.Fatalf("%s: a log was answered", tc.name)
		}
		verr := asViewError(t, err)
		if verr.Code != tc.code || verr.Input != tc.input || !strings.Contains(verr.Message, tc.message) || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %s on %q\n  %s\n  %s", tc.name, verr.Code, verr.Input, verr.Message, verr.Hint)
		}
		if verr.CredentialRefused() != tc.refused {
			t.Errorf("%s: %s reads as a refused credential: %v", tc.name, verr.Code, verr.CredentialRefused())
		}
	}

	// A log that is still coming when its time is up is a long one, and not a cluster that is
	// down, which is what it was said to be.
	c := logCall{selection: selection{Namespace: "shop", sf: plugin.SurfaceCLI}, pod: "web-1"}
	late := view.Errorf("kube.unreachable", "kubectl did not answer within 20s")
	if got := c.refused(late, "pods/log", "n1", true); got.Code != "kube.log.slow" || !strings.Contains(got.Hint, "fewer lines") {
		t.Errorf("a log cut off by the clock: %+v", got)
	}
	if got := c.refused(late, "pods/log", "n1", false); got.Code != "kube.unreachable" {
		t.Errorf("a log of which nothing came: %+v", got)
	}
}

// The pods to choose from are those of the namespace given. Without one they are every
// namespace's with where each is, since the box of the pod comes first, and a completion is as
// quiet as the others when the cluster is not.
func TestAPodIsCompletedInItsNamespace(t *testing.T) {
	c := newScriptedCluster(t)
	c.list(t, "pods", podFx(t, "shop", "web-1", "Running", true, 0, "", "n1"), podFx(t, "lab", "api-0", "Running", true, 0, "", "n1"))
	c.listIn(t, "pods", "shop", podFx(t, "shop", "web-1", "Running", true, 0, "", "n1"))
	pod := inputOf(capabilityNamed(t, "kube.log.get"), "pod")
	if !pod.Live || !pod.Required || !pod.Positional {
		t.Errorf("the pod is %+v, want it given by its place, and completed at a press alone", pod)
	}
	for _, tc := range []struct {
		values map[string]any
		want   []string
	}{
		{map[string]any{"namespace": "shop"}, []string{"web-1"}},
		{nil, []string{"api-0\tlab", "web-1\tshop"}},
		{map[string]any{"namespace": "-x"}, nil},
		{map[string]any{"context": "-x"}, nil},
	} {
		if got := pod.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, tc.values)); !slices.Equal(got, tc.want) {
			t.Errorf("%v offers %q, want %q", tc.values, got, tc.want)
		}
	}
	c.forbidClusterWide(t)
	if got := pod.LiveCandidates(t.Context(), saReq(plugin.SurfaceCLI, false, nil)); len(got) != 0 {
		t.Errorf("a cluster that refuses the list offers %q", got)
	}
}

// The log of a pod is read from its row and from its page, in the namespace of the row: which one that is has to
// be on it however the pods were listed, and is the first thing a short line gives up where
// every row says the same.
func TestAPodsLogIsReadFromItsRow(t *testing.T) {
	names := map[string]string{"pod": "pod", "namespace": "namespace"}
	for id, want := range map[string][]plugin.Action{
		"kube.pod.list": {{Key: "enter", Label: "show", Target: "kube.pod.show", Source: plugin.ActionRow, Bare: true, Seed: names},
			{Key: "L", Label: "log", Target: "kube.log.get", Source: plugin.ActionRow, Bare: true, Seed: names}},
		"kube.pod.show": {{Key: "L", Label: "log", Target: "kube.log.get", Source: plugin.ActionSelf, Bare: true, Seed: names}},
	} {
		if got := capabilityNamed(t, id).Actions; !reflect.DeepEqual(got, want) {
			t.Fatalf("%s actions = %+v, want %+v", id, got, want)
		}
	}
	c := newScriptedCluster(t)
	c.list(t, "pods", podFx(t, "shop", "web-1", "Running", true, 0, "", "n1"))
	for _, values := range []map[string]any{{"namespace": []string{"shop"}}, nil, {"all-namespaces": true}, {"namespace": []string{"shop", "lab"}}} {
		v, err := runPodList(context.Background(), saReq(plugin.SurfaceTUI, false, values))
		if err != nil {
			t.Fatal(err)
		}
		table := v.(view.Table)
		row := map[string]string{}
		for i, col := range table.Columns {
			row[col.Name] = table.Rows[0][i]
		}
		if row["pod"] != "web-1" || row["namespace"] != "shop" {
			t.Errorf("%v: the row is %v, want the pod and its namespace", values, row)
		}
	}
}

// The default a person sets for how many lines is theirs to set, within what the call allows.
func TestTheLinesOfALogAreConfigured(t *testing.T) {
	c := capabilityNamed(t, "kube.log.get")
	for want, config := range map[int]map[string]any{100: nil, 400: {"log.get.lines": 400}, 5000: {"log.get.lines": 90000}} {
		if got := plugin.ResolveRequest(c, plugin.Inputs{Caller: webPod, Config: config}, false, false).Int("lines"); got != want {
			t.Errorf("with %v a call reads %d lines, want %d", config, got, want)
		}
	}
	if got := plugin.ResolveRequest(c, plugin.Inputs{Caller: with(webPod, "since", "2h")}, false, false).Duration("since"); got != 2*time.Hour {
		t.Errorf("since 2h reads as %s", got)
	}
}
