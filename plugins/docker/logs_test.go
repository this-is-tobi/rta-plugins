package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// webID is the id of the one container these fakes hold, which is what docker is asked for.
var webID = strings.Repeat("c0ffee", 10) + "c0de"

// logged is what the inspect that comes before a log answers of the container web.
func logged(tty bool, driver, status string) string {
	return fmt.Sprintf(`{"id":%q,"tty":%v,"driver":%q,"status":%q}`, webID, tty, driver, status)
}

// loggingDocker puts a docker in place whose inspect answers inspected and whose `logs` runs the
// script logs. always is run at every call, before either. It returns what docker was asked.
func loggingDocker(t *testing.T, inspected, always, logs string) func() []string {
	t.Helper()
	dir := t.TempDir()
	calls, answer := filepath.Join(dir, "calls"), filepath.Join(dir, "inspected")
	if err := os.WriteFile(answer, []byte(inspected+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	scriptedDocker(t, "echo \"$*\" >> '"+calls+"'\n"+always+"\n"+
		"case \" $* \" in\n"+
		"  *\" inspect \"*) cat '"+answer+"' ;;\n"+
		"  *\" logs \"*)\n"+logs+"\n;;\n"+
		"esac\n")
	return func() []string {
		raw, err := os.ReadFile(calls)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSpace(string(raw)), "\n")
	}
}

// logReq is a call for the log of web as the host makes it, the defaults the declaration states
// filled in.
func logReq(t *testing.T, sf plugin.Surface, dryRun bool, more map[string]any) plugin.Request {
	t.Helper()
	values := map[string]any{"container": "web"}
	maps.Copy(values, more)
	return plugin.ResolveRequest(capabilityNamed(t, "docker.container.log"), plugin.Inputs{Caller: values}, dryRun, false).WithSurface(sf)
}

func readLog(ctx context.Context, t *testing.T, more map[string]any) (view.Text, *view.Error) {
	t.Helper()
	v, err := capabilityNamed(t, "docker.container.log").Run(ctx, logReq(t, plugin.SurfaceCLI, false, more))
	if err != nil {
		return view.Text{}, view.AsError(err, "docker.test.none")
	}
	return v.(view.Text), nil
}

func warned(v view.View) []string {
	var codes []string
	for _, w := range view.WarningsOf(v) {
		codes = append(codes, w.Code)
	}
	return codes
}

// A log holds whatever the program printed, which is what a grant is for, and what the grant names is
// the container, as for its environment. An agent reads one too, behind it.
func TestALogIsReadBehindAGrantOnItsContainer(t *testing.T) {
	c := capabilityNamed(t, "docker.container.log")
	if c.Safety != plugin.Write || !c.NeedsGrant || !c.Idempotent || c.HumanOnly || c.Scope != "container" {
		t.Errorf("safety %v, needs a grant %v, idempotent %v, for a person only %v, scope %q, want a write behind a grant on the container that may be repeated",
			c.Safety, c.NeedsGrant, c.Idempotent, c.HumanOnly, c.Scope)
	}
	if len(c.Agent) > 350 {
		t.Errorf("every agent is sent %d characters of it at each session: %s", len(c.Agent), c.Agent)
	}
	of := func(name string) plugin.Field {
		at := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == name })
		if at < 0 {
			t.Fatalf("it takes no %s", name)
		}
		return c.Inputs[at]
	}
	if f := of("container"); !f.Required || !f.Positional || f.Suggest == nil {
		t.Errorf("container = %+v, want it required, positional and completed", f)
	}
	if f := of("since"); f.Type != plugin.Duration || f.Min != "1s" {
		t.Errorf("since = %+v, want a duration of a second at least", f)
	}
	if f := of("lines"); f.Min != 1 || f.Max != 5000 {
		t.Errorf("lines = %+v, want 1 to 5000 of them", f)
	}
}

// The container is found by the name the call gives and its log asked for by the id that was found,
// each value in the argument of its flag, never followed, and without the labels and the variables
// that --details prints. What is asked of the container is what a log needs told of it: neither its
// command nor its environment leaves the CLI.
func TestALogIsAskedForOnceAndToItsEnd(t *testing.T) {
	const inspect = `inspect --type=container --format {"id":{{json .Id}},"tty":{{json .Config.Tty}},` +
		`"driver":{{json .HostConfig.LogConfig.Type}},"status":{{json .State.Status}}} web`
	for _, tc := range []struct {
		name   string
		values map[string]any
		on     string
		want   string
	}{
		{"as it is", nil, "", "logs --tail=100 "},
		{"fewer lines", map[string]any{"lines": 20}, "", "logs --tail=20 "},
		{"the last while", map[string]any{"since": "90m"}, "", "logs --tail=100 --since=1h30m0s "},
		{"another daemon", map[string]any{"host": "tcp://lab:2376"}, "--host=tcp://lab:2376 ", "logs --tail=100 "},
	} {
		asked := loggingDocker(t, logged(true, "json-file", "running"), "", "printf 'one\\ntwo\\n'")
		got, verr := readLog(t.Context(), t, tc.values)
		if verr != nil {
			t.Fatalf("%s: %+v", tc.name, verr)
		}
		if got.Body != "one\ntwo" || got.Syntax != "log" || len(got.Warnings) != 0 {
			t.Errorf("%s: %+v, want the two lines as a log and nothing beside them", tc.name, got)
		}
		if calls, want := asked(), []string{tc.on + inspect, tc.on + tc.want + webID}; !slices.Equal(calls, want) {
			t.Errorf("%s: docker was asked\n%s\nwant\n%s", tc.name, strings.Join(calls, "\n"), strings.Join(want, "\n"))
		}
	}
}

// The id is docker's answer and goes on its command line, where one that opens with a dash is a flag.
func TestALogIsNeverAskedForByAnIdThatReadsAsAFlag(t *testing.T) {
	asked := loggingDocker(t, `{"id":"--host=tcp://elsewhere","tty":false,"driver":"json-file","status":"running"}`, "", "echo no")
	got, verr := readLog(t.Context(), t, nil)
	if verr == nil || verr.Code != "docker.name.invalid" || verr.Input != "" {
		t.Errorf("got %+v, %+v, want docker.name.invalid and no input at fault", got, verr)
	}
	if calls := asked(); len(calls) != 1 {
		t.Errorf("docker was asked %q, want the inspect alone", calls)
	}
}

// What a program writes to stdout and to stderr is one log, in the order docker hands it over: read
// from two pipes, the reason a program stopped was as likely as not before what led to it. Which of
// the two a line came from is lost, and the answer says so, except of a container with a terminal,
// which has the one.
func TestALogKeepsBothStreamsInTheirOrder(t *testing.T) {
	const both = "i=0\nwhile [ $i -lt 200 ]; do echo \"out $i\"; echo \"err $i\" >&2; i=$((i+1)); done"
	var want []string
	for i := range 200 {
		want = append(want, fmt.Sprintf("out %d", i), fmt.Sprintf("err %d", i))
	}
	for tty, warnings := range map[bool][]string{false: {"docker.log.streams"}, true: nil} {
		loggingDocker(t, logged(tty, "json-file", "running"), "", both)
		got, verr := readLog(t.Context(), t, map[string]any{"lines": 400})
		if verr != nil {
			t.Fatal(verr)
		}
		if got.Body != strings.Join(want, "\n") {
			t.Errorf("with a terminal %v: the log is not in the order it was written:\n%.200s", tty, got.Body)
		}
		if codes := warned(got); !slices.Equal(codes, warnings) {
			t.Errorf("with a terminal %v: warnings %v, want %v", tty, codes, warnings)
		}
		if len(got.Warnings) == 1 && !got.Warnings[0].Advisory {
			t.Errorf("%+v heads as partial an answer that holds every line", got.Warnings[0])
		}
	}
}

// Both streams of a container come on the two docker complains on itself, so nothing in a line says
// whose it is: the exit status does. Docker that exits with 0 wrote a log, whatever its lines say.
func TestALineOfTheLogIsNotTakenForDockersOwn(t *testing.T) {
	const lines = "Error response from daemon: No such container: web\npermission denied while trying to connect to the Docker daemon socket"
	loggingDocker(t, logged(false, "json-file", "running"), "", "printf '%s\\n' '"+lines+"' >&2")
	got, verr := readLog(t.Context(), t, nil)
	if verr != nil {
		t.Fatalf("a log was taken for a failure: %+v", verr)
	}
	if got.Body != lines {
		t.Errorf("the body is %q, want the lines", got.Body)
	}
}

// Docker that exits with a failure says why last, and what it printed before that is the log.
func TestWhatDockerSaysIsNoLineOfTheLog(t *testing.T) {
	const misleading = "echo 'permission denied: No such container'; echo 'Cannot connect to the Docker daemon' >&2; "
	for _, tc := range []struct {
		name, driver, script string
		code, input          string
		says, never          string
	}{
		{name: "a driver docker does not read back", driver: "syslog",
			script: "echo 'Error response from daemon: configured logging driver does not support reading' >&2; exit 1",
			code:   "docker.log.driver", says: "syslog"},
		{name: "a container told to keep no log", driver: "none",
			script: "echo 'Error response from daemon: configured logging driver does not support reading' >&2; exit 1",
			code:   "docker.log.driver", says: "none"},
		{name: "a docker that answers nothing of a container told to keep no log", driver: "none", script: "exit 0",
			code: "docker.log.driver", says: "none"},
		{name: "a container gone since it was found", driver: "json-file",
			script: "echo 'Error response from daemon: No such container: " + webID + "' >&2; exit 1",
			code:   "docker.notfound", input: "container"},
		{name: "a daemon gone since it answered", driver: "json-file",
			script: "echo 'Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?' >&2; exit 1",
			code:   "docker.unreachable"},
		{name: "a log that broke off", driver: "json-file", script: misleading + "echo 'unexpected EOF' >&2; exit 1",
			code: "docker.log.broken", says: "unexpected EOF", never: "Cannot connect"},
		{name: "a docker that was killed, which said nothing", driver: "json-file", script: misleading + "kill -9 $$",
			code: "docker.log.broken", says: "killed", never: "Cannot connect"},
	} {
		loggingDocker(t, logged(false, tc.driver, "running"), "", tc.script)
		got, verr := readLog(t.Context(), t, nil)
		if verr == nil {
			t.Errorf("%s: answered %+v, want %s", tc.name, got, tc.code)
			continue
		}
		if verr.Code != tc.code || verr.Input != tc.input || !strings.Contains(verr.Message, tc.says) {
			t.Errorf("%s: %+v, want %s naming the input %q and saying %q", tc.name, verr, tc.code, tc.input, tc.says)
		}
		if tc.never != "" && strings.Contains(verr.Message, tc.never) {
			t.Errorf("%s: %q quotes the log as docker's reason", tc.name, verr.Message)
		}
	}
}

// Docker begins every call with a warning where a sandbox hides its config.json, on the stream it
// hands the container's stderr over on. It is no line of the log, and a container that runs docker
// itself may well have printed the same one, which is.
func TestAWarningOfDockersIsNoLineOfTheLog(t *testing.T) {
	const warning = "WARNING: Error loading config file: open /root/.docker/config.json: permission denied"
	const always = "echo '" + warning + "' >&2"
	for name, tc := range map[string]struct{ script, want string }{
		"a log":                         {"echo one; echo two >&2", "one\ntwo"},
		"an empty log":                  {"", ""},
		"a log that opens with as much": {"echo '" + warning + "'; echo two", warning + "\ntwo"},
	} {
		loggingDocker(t, logged(true, "json-file", "running"), always, tc.script)
		got, verr := readLog(t.Context(), t, nil)
		if verr != nil {
			t.Fatalf("%s: %+v", name, verr)
		}
		if got.Body != tc.want {
			t.Errorf("%s: the body is %q, want %q", name, got.Body, tc.want)
		}
	}
	loggingDocker(t, logged(true, "json-file", "running"), always, "echo 'Error response from daemon: No such container: web' >&2; exit 1")
	if _, verr := readLog(t.Context(), t, nil); verr == nil || verr.Code != "docker.notfound" {
		t.Errorf("a failure behind the warning is %+v, want docker.notfound", verr)
	}
}

// What is held of a log is bounded, and what is given up is its beginning: the reason a program
// stopped is the last thing it printed. The line the bound went through is no line of the log.
func TestALogIsHeldToItsEnd(t *testing.T) {
	orig := maxLogHeld
	maxLogHeld = 64
	t.Cleanup(func() { maxLogHeld = orig })

	loggingDocker(t, logged(true, "json-file", "running"), "",
		"i=0; while [ $i -lt 500 ]; do echo 'a line that says nothing of it'; i=$((i+1)); done; printf 'panic: out of ideas\\nexit status 2\\n'")
	got, verr := readLog(t.Context(), t, map[string]any{"lines": 5000})
	if verr != nil {
		t.Fatal(verr)
	}
	if !strings.HasSuffix(got.Body, "panic: out of ideas\nexit status 2") || len(got.Body) > maxLogHeld {
		t.Errorf("the body is %d bytes, %q, want the end of the log within %d", len(got.Body), got.Body, maxLogHeld)
	}
	if first, _, _ := strings.Cut(got.Body, "\n"); first != "panic: out of ideas" {
		t.Errorf("the body opens with %q, which is a part of a line", first)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "docker.log.partial" || got.Warnings[0].Advisory {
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
		if got := end.text(""); got != tc.want || end.cut != tc.cut {
			t.Errorf("%s: %q, cut %v, want %q, cut %v", name, got, end.cut, tc.want, tc.cut)
		}
	}
}

// A program prints what it likes: colours, a NUL, bytes that are no text. The log is answered as it
// was printed, since what a terminal may not act on is for the renderer, and it encodes.
func TestALogOfAnyBytesIsAnAnswer(t *testing.T) {
	const printed = "\x1b[31merror\x1b[0m\n\x1b]0;title\x07\nnul \x00 here\r\nlatin \xe9t\xe9\n"
	path := filepath.Join(t.TempDir(), "printed")
	if err := os.WriteFile(path, []byte(printed), 0o600); err != nil {
		t.Fatal(err)
	}
	loggingDocker(t, logged(true, "json-file", "running"), "", "cat '"+path+"'")
	got, verr := readLog(t.Context(), t, nil)
	if verr != nil {
		t.Fatal(verr)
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

// An empty log is an answer, and the reason for it is not in it. The sentence a person is told in its
// place is not sent to an agent, so why is beside it as well.
func TestAnEmptyLogSaysWhyItMayBe(t *testing.T) {
	for name, tc := range map[string]struct {
		status string
		values map[string]any
		empty  string
		why    string
	}{
		"never started": {"created", nil, "the log of container web is empty", "never started"},
		"never started, whatever is asked": {"created", map[string]any{"since": "2h"},
			"the log of container web holds nothing from the last 2h", "never started"},
		"nothing lately": {"running", map[string]any{"since": "10m"},
			"the log of container web holds nothing from the last 10m", "longer --since"},
		"nothing at all": {"exited", nil, "the log of container web is empty", "stdout or stderr"},
	} {
		loggingDocker(t, logged(false, "json-file", tc.status), "", "")
		got, verr := readLog(t.Context(), t, tc.values)
		if verr != nil {
			t.Fatalf("%s: %+v", name, verr)
		}
		if got.Body != "" || got.Empty != tc.empty {
			t.Errorf("%s: %q in place of %q, want %q", name, got.Empty, got.Body, tc.empty)
		}
		if len(got.Warnings) != 1 || got.Warnings[0].Code != "docker.log.empty" || !got.Warnings[0].Advisory ||
			!strings.Contains(got.Warnings[0].Message+" "+got.Warnings[0].Hint, tc.why) {
			t.Errorf("%s: %+v, want one advice that says %q", name, got.Warnings, tc.why)
		}
	}
}

// outOfTime is a context past its deadline from when a fake docker writes the file at path: a deadline
// by the clock would fall before that on a machine that is busy.
func outOfTime(t *testing.T, path string) context.Context {
	t.Helper()
	late := lateContext{t.Context(), make(chan struct{})}
	go func() {
		for t.Context().Err() == nil {
			if _, err := os.Stat(path); err == nil {
				close(late.passed)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return late
}

type lateContext struct {
	context.Context
	passed chan struct{}
}

func (c lateContext) Done() <-chan struct{} { return c.passed }

func (c lateContext) Err() error {
	select {
	case <-c.passed:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// A log still coming when the time is up is a long one, and one that never began is a daemon that does
// not answer: the two are put right in different places.
func TestALogThatDoesNotEndInTimeIsSaidToBeLong(t *testing.T) {
	for script, want := range map[string]string{"echo one; echo two; ": "docker.log.slow", "": "docker.unreachable"} {
		reached := filepath.Join(t.TempDir(), "reached")
		loggingDocker(t, logged(false, "json-file", "running"), "", script+"touch '"+reached+"'; exec sleep 60")
		got, verr := readLog(outOfTime(t, reached), t, nil)
		if verr == nil || verr.Code != want {
			t.Errorf("after %q: %+v, %+v, want %s", script, got, verr, want)
			continue
		}
		if want == "docker.log.slow" && !strings.Contains(verr.Hint, "fewer lines") {
			t.Errorf("%+v, want what makes it shorter", verr)
		}
	}
}

// A dry run says what would be read and from which daemon, and asks docker for nothing.
func TestADryRunReadsNoLog(t *testing.T) {
	asked := loggingDocker(t, logged(false, "json-file", "running"), "", "echo no")
	for want, values := range map[string]map[string]any{
		"would read the last 100 lines printed by container web": nil,
		"would read the last 1 line printed in the last 2h by container web on tcp://lab:2376": {
			"lines": 1, "since": "2h", "host": "tcp://lab:2376"},
	} {
		v, err := capabilityNamed(t, "docker.container.log").Run(t.Context(), logReq(t, plugin.SurfaceCLI, true, values))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Text).Body; got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
	if calls := asked(); len(calls) != 0 {
		t.Errorf("docker was asked %q", calls)
	}
}

// The default a person sets for how many lines is theirs to set, within what the call allows.
func TestTheLinesOfALogAreConfigured(t *testing.T) {
	c := capabilityNamed(t, "docker.container.log")
	web := map[string]any{"container": "web"}
	for want, config := range map[int]map[string]any{100: nil, 400: {"container.log.lines": 400}, 5000: {"container.log.lines": 90000}} {
		if got := plugin.ResolveRequest(c, plugin.Inputs{Caller: web, Config: config}, false, false).Int("lines"); got != want {
			t.Errorf("with %v a call reads %d lines, want %d", config, got, want)
		}
	}
}
