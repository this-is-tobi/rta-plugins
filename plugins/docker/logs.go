package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxLogHeld is what is held of a log, from its end. `--tail` bounds its lines and nothing
// bounds the length of one: a program that prints a request body on a line prints megabytes.
// The end is what is kept, since a log says why the program stopped there.
var maxLogHeld = 4 << 20

func containerLogCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "docker.container.log",
		Summary:  "The last lines one container printed",
		Keywords: []string{"logs", "output", "stdout", "stderr", "crash", "tail"},
		Examples: []plugin.Example{
			{Title: "the end of a container's log", Inputs: map[string]any{"container": "web"}},
			{Title: "the last quarter of an hour", Inputs: map[string]any{"container": "web", "since": "15m", "lines": 1000}},
		},
		Description: "The end of what one container printed: its last `lines` lines, and no line older than " +
			"`since` when that is given. Docker keeps one log for all the runs of a container, so what it said " +
			"before it was last restarted is in it too. The log is read once and never followed, and the last " +
			format.Bytes(maxLogHeld) + " is held of one.\n\n" +
			"**stdout and stderr are one log here**, in the order docker received them: which of the two a line " +
			"was written to is not kept, and the answer says so. A container with a terminal has only the one. An " +
			"empty log says why it may be, and a container whose log docker does not keep, its logging driver being " +
			"`none` or one docker cannot read back, is an error that names the driver.\n\n" +
			"**Behind a grant naming the container, for what it discloses**: a log holds whatever the program " +
			"printed.",
		Agent: "The last `lines` lines one container printed, stdout and stderr together, its runs before a restart " +
			"included. `container` is the exact name or id. `since` (15m) narrows it. Needs a grant naming the container.",
		// Write for what it discloses and not for what it changes, as docker.container.env is.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "container",
		Run:        runContainerLog,
	},
		nameInput("the container whose log to read"),
		// The bound docker does not have: it takes a fraction of a second, and nothing is read for it.
		plugin.Field{Name: "since", Type: plugin.Duration, Min: "1s",
			Help: "only what was printed in the last while, such as 10m or 2h"},
		plugin.Field{Name: "lines", Short: "l", Type: plugin.Int, Config: "container.log.lines", Default: 100, Min: 1, Max: 5000,
			Help: "how many lines from the end"},
	)
}

// loggedContainer is what the daemon says of a container that its log does not.
type loggedContainer struct {
	ID string `json:"id"`
	// Tty is whether it has a terminal, which is one stream where a container has two.
	Tty    bool   `json:"tty"`
	Driver string `json:"driver"`
	Status string `json:"status"`
}

// loggedFormat selects those and nothing else, as runStateFormat does.
const loggedFormat = `{"id":{{json .Id}},"tty":{{json .Config.Tty}},"driver":{{json .HostConfig.LogConfig.Type}},"status":{{json .State.Status}}}`

// logCall is one call of docker.container.log, its name checked.
type logCall struct {
	connection
	name  string
	since time.Duration
	lines int
}

func logCallOf(req plugin.Request) (logCall, *view.Error) {
	c, verr := connectionOf(req)
	if verr != nil {
		return logCall{}, verr
	}
	l := logCall{connection: c, name: strings.TrimSpace(req.String("container")), since: req.Duration("since"), lines: req.Int("lines")}
	if verr := checkName("container", l.name); verr != nil {
		return logCall{}, verr.WithInput("container")
	}
	return l, nil
}

func runContainerLog(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := logCallOf(req)
	if verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.Text{Body: l.preview()}, nil
	}
	k, warned, verr := l.find(ctx)
	if verr != nil {
		return nil, verr
	}
	body, cut, verr := l.read(ctx, k, warned)
	if verr != nil {
		return nil, verr
	}
	return view.Text{Body: body, Syntax: "log", Empty: "the log of container " + l.name + " " + l.empty(),
		Warnings: l.warnings(k, body, cut)}, nil
}

func (l logCall) preview() string {
	when, where := "", ""
	if l.since > 0 {
		when = " in the last " + format.FormatDuration(l.since)
	}
	if l.reached != "" {
		where = " on " + l.reached
	}
	return "would read the last " + format.CountOf(l.lines, "line") + " printed" + when + " by container " + l.name + where
}

// find is the container the call names, and what docker warned of while it answered. The log is asked
// for by the id found here, for lookUp's reason: what is said beside it is of this container.
func (l logCall) find(ctx context.Context) (loggedContainer, string, *view.Error) {
	raw, warned, verr := runWarned(ctx, l.connection, "inspect", "--type=container", "--format", loggedFormat, l.name)
	if verr != nil {
		return loggedContainer{}, "", ofContainer(verr)
	}
	got, verr := jsonLines[loggedContainer](raw)
	if verr != nil {
		return loggedContainer{}, "", verr
	}
	if len(got) == 0 || got[0].ID == "" {
		return loggedContainer{}, "", l.notFound(l.name)
	}
	// The id is docker's answer and goes on its command line. No input is named: none was given it.
	if verr := checkName("container", got[0].ID); verr != nil {
		return loggedContainer{}, "", verr
	}
	return got[0], warned, nil
}

// read is the log of k, and whether its beginning was given up.
//
// **Both of docker's streams are written to one place**, which gives docker one pipe for the two: it
// hands the container's stdout and stderr over on its own, in the order the daemon received them, and
// two pipes are read in whichever order they are come to. So what docker says for itself comes among
// the lines of the log. What it warns of, it says first and at every call, and warned is that; what it
// failed of, its exit status tells (unread).
func (l logCall) read(ctx context.Context, k loggedContainer, warned string) (body string, cut bool, verr *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"logs", "--tail=" + strconv.Itoa(l.lines)}
	if l.since > 0 {
		args = append(args, "--since="+l.since.String())
	}
	args = append(args, k.ID)
	var end logEnd
	if err := invoke(ctx, l.connection, &end, &end, args...); err != nil {
		return "", false, l.unread(ctx, err, end.text(warned), args, k)
	}
	body = end.text(warned)
	if body == "" && k.Driver == "none" {
		return "", false, l.unkept(k)
	}
	return body, end.cut, nil
}

// unread is why the log could not be read, printed being all that docker wrote.
//
// **Docker that ends by itself with a failure says why last**, and every line before that one is the
// log's. Docker that was stopped, at the deadline or by a signal, says nothing, and the last line is the
// log's too: a program may well have printed "permission denied" there.
func (l logCall) unread(ctx context.Context, err error, printed string, args []string, k loggedContainer) *view.Error {
	log, said := printed, ""
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.Exited() {
		last := strings.LastIndexByte(printed, '\n') + 1
		log, said = printed[:last], printed[last:]
	}
	verr := classify(ctx, err, said, args, l.connection)
	switch {
	case strings.Contains(strings.ToLower(said), "does not support reading"):
		return l.unkept(k)
	case log == "" || verr.Code == "docker.cancelled":
		return ofContainer(verr)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return view.Errorf("docker.log.slow", "the log of container %s was still coming after %s", l.name, timeout).
			WithHint("ask for fewer lines of it, or for a shorter " + l.sf.InputName("since"))
	}
	why := firstLine(said)
	if why == "" {
		why = err.Error()
	}
	return view.Errorf("docker.log.broken", "docker stopped before the end of the log of container %s: %s", l.name, why).
		WithHint("the same call reads it again, and `" + l.infoLine() + "` says whether the daemon still answers")
}

// unkept is of a container whose log docker does not have. It is its logging driver's doing, which is
// chosen when a container is created, so no other call reads it.
func (l logCall) unkept(k loggedContainer) *view.Error {
	if k.Driver == "none" {
		return view.Errorf("docker.log.driver", "container %s keeps no log: its logging driver is none", l.name).
			WithHint("the driver is chosen when a container is created, and one created with the driver local keeps what it prints")
	}
	return view.Errorf("docker.log.driver", "docker cannot read the log of container %s back: its logging driver, %s, sends it elsewhere",
		l.name, plugin.ListedName(k.Driver)).
		WithHint("what it prints is where that driver sends it")
}

// empty says of a log that nothing was read of it, as far back as the call looked.
func (l logCall) empty() string {
	if l.since == 0 {
		return "is empty"
	}
	return "holds nothing from the last " + format.FormatDuration(l.since)
}

// warnings is what a reader of the log has to know beside it. They are not in the body, which a
// pipe writes to a file, nor only in the sentence for an empty one, which an agent is not sent.
func (l logCall) warnings(k loggedContainer, body string, cut bool) []view.Error {
	if body == "" {
		return []view.Error{l.silent(k)}
	}
	var out []view.Error
	if cut {
		out = append(out, view.Error{Code: "docker.log.partial",
			Message: "the last " + format.Bytes(maxLogHeld) + " of the log, which is what is held of one, are fewer than the " +
				format.CountOf(l.lines, "line") + " asked for",
			Hint: "the lines here are the last ones, and what is missing is before them"})
	}
	if !k.Tty {
		out = append(out, view.Error{Code: "docker.log.streams", Advisory: true,
			Message: "stdout and stderr are together here, in the order docker received them: which of the two a line was written to is not kept"})
	}
	return out
}

// silent is why the log of k may be empty, the likeliest first.
func (l logCall) silent(k loggedContainer) view.Error {
	out := view.Error{Code: "docker.log.empty", Advisory: true}
	switch {
	case k.Status == "created":
		out.Message = "container " + l.name + " was created and never started, so it has printed nothing"
	case l.since > 0:
		out.Message = "container " + l.name + " printed nothing in the last " + format.FormatDuration(l.since) + ", and may well have before"
		out.Hint = "a longer " + l.sf.InputName("since") + ", or none, reads further back"
	default:
		out.Message = "docker holds nothing that container " + l.name + " wrote to its stdout or stderr"
		out.Hint = "a program that logs to files of its own has them inside the container"
	}
	return out
}

// logEnd keeps the last maxLogHeld bytes of what is written to it.
type logEnd struct {
	held bytes.Buffer
	// cut is set when the log began before what is held does.
	cut bool
}

func (e *logEnd) Write(p []byte) (int, error) {
	kept := p[max(len(p)-maxLogHeld, 0):]
	over := max(e.held.Len()+len(kept)-maxLogHeld, 0)
	e.held.Next(over)
	e.cut = e.cut || over > 0 || len(kept) < len(p)
	e.held.Write(kept)
	return len(p), nil
}

// text is the log, without the warnings docker began with and without what is left of the line the
// cut went through, which is no line of it, unless that is all there is.
func (e *logEnd) text(warned string) string {
	held := e.held.String()
	if !e.cut {
		held = strings.TrimPrefix(held, warned)
	}
	text := strings.TrimRight(held, "\n")
	if _, whole, ok := strings.Cut(text, "\n"); e.cut && ok {
		return whole
	}
	return text
}
