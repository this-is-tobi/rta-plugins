package main

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// noDataDir is pandoc's data folder: a path below a device file, which no one
// can make. A data folder that does not exist leaves pandoc its built-in
// templates and reference documents; one that merely sat in a shared temp
// folder could be made by another user first, and fill both.
const noDataDir = "/dev/null/rta-convert"

// stderrMax is the most of pandoc's standard error kept: its warnings come
// first, and a document that makes it warn on every line is no reason to hold
// every line.
const stderrMax = 64 << 10

var errTooBig = errors.New("over the limit")

// doc is the document a call names, opened by the plugin, not by pandoc.
type doc struct {
	path string
	file *os.File
	size int64
}

func (d *doc) Close() { _ = d.file.Close() }

func (d *doc) describe(f docFormat) string {
	return d.path + " (" + f.name + ", " + format.Bytes(d.size) + ")"
}

// openDoc opens the file the `file` input names, if it is one this call may
// hand to pandoc.
//
// O_NONBLOCK, because the stat before it and the open are two moments: a pipe
// put in the file's place between them would block an open without it until
// something wrote to the pipe, and no timeout covers an open. On a regular
// file the flag changes nothing.
func openDoc(req plugin.Request) (*doc, *view.Error) {
	path := plugin.ExpandHome(strings.TrimSpace(req.String("file")))
	if path == "" {
		return nil, view.Errorf("convert.file.missing", "no document named").WithInput("file")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, view.Errorf("convert.file.unreadable", "%s cannot be read: %v", path, unwrapPath(err)).WithInput("file")
	}
	if !info.Mode().IsRegular() {
		return nil, view.Errorf("convert.file.notfile", "%s is not a file", path).WithInput("file")
	}
	if limit := maxBytes(req); info.Size() > limit {
		return nil, view.Errorf("convert.file.toobig", "%s is %s, more than the %s a document may be",
			path, format.Bytes(info.Size()), format.Bytes(limit)).
			WithHint(req.Surface().SettingName("max-mib") + " is the operator's to raise").WithInput("file")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, view.Errorf("convert.file.unreadable", "%s cannot be read: %v", path, unwrapPath(err)).WithInput("file")
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		_ = f.Close()
		return nil, view.Errorf("convert.file.notfile", "%s is not a file", path).WithInput("file")
	}
	return &doc{path: path, file: f, size: info.Size()}, nil
}

func maxBytes(req plugin.Request) int64 { return int64(req.Int("max-mib")) << 20 }

const defaultPandoc = "pandoc"

// program is the pandoc a call runs, found without running it — which is all
// a dry run may do.
func program(req plugin.Request) (string, *view.Error) {
	name := cmp.Or(plugin.ExpandHome(strings.TrimSpace(req.String("pandoc"))), defaultPandoc)
	bin, err := exec.LookPath(name)
	if err == nil {
		return bin, nil
	}
	sf := req.Surface()
	if errors.Is(err, exec.ErrNotFound) && !strings.ContainsRune(name, os.PathSeparator) {
		verr := view.Errorf("convert.pandoc.missing", "%s is not on $PATH", name).
			WithHint("install pandoc (pandoc.org, or the package manager's), or " + sf.SettingName("pandoc") + " names where it is")
		// Not for a name of somebody's own, which is a setting that names nothing.
		if name == defaultPandoc {
			verr = verr.WithAbsent("No pandoc on $PATH — install it and this tile fills in.")
		}
		return "", verr
	}
	return "", view.Errorf("convert.pandoc.missing", "%s cannot be run: %v", name, unwrapPath(err)).
		WithHint(sf.SettingName("pandoc") + " names the pandoc program")
}

// convert has pandoc read in as one format and write out as another, and
// returns what it warned of.
//
// Every argument is this plugin's own: the formats come from a fixed list and
// the document arrives on standard input, so nothing a caller typed is read
// by pandoc as an option, a path or a script. The environment is empty, which
// leaves out GHCRTS — the runtime reads its options from it too, and one set
// there would sit beside the heap bound given here.
//
// The input is fed through a reader that stops at the limit and the output
// through a writer that does, and either one going over ends pandoc at once:
// a pandoc left writing into a pipe nobody reads would sit there until the
// timeout.
func convert(ctx context.Context, req plugin.Request, in io.Reader, out io.Writer, limit int64,
	from, to docFormat, standalone bool) ([]string, *view.Error) {
	bin, verr := program(req)
	if verr != nil {
		return nil, verr
	}
	ctx, cancel := context.WithTimeout(ctx, req.Duration("timeout"))
	defer cancel()
	args := []string{
		"+RTS", "-M" + strconv.Itoa(req.Int("heap-mib")) + "m", "-RTS",
		"--sandbox",
		"--data-dir=" + noDataDir,
		"--from=" + from.pandoc,
		"--to=" + to.pandoc,
		"--wrap=none",
		"--output=-",
	}
	if standalone {
		args = append(args, "--standalone")
	}
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // bin is the operator's, every argument this plugin's own
	cmd.Env = []string{}
	src := &bounded{r: in, left: maxBytes(req), stop: cancel}
	dst := &capped{w: out, left: limit, stop: cancel}
	stderr := &head{max: stderrMax}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = src, dst, stderr
	// WaitDelay ends the wait for pandoc's pipes once it is killed: without
	// it, anything that inherited them would hold the call open.
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	switch {
	case src.over:
		return nil, view.Errorf("convert.file.toobig", "the document grew past the %s a document may be while it was read",
			format.Bytes(maxBytes(req))).WithHint(req.Surface().SettingName("max-mib") + " is the operator's to raise")
	case dst.over:
		return nil, view.Errorf("convert.out.toobig", "as %s, the document is more than %s", to.name, format.Bytes(limit))
	case err != nil:
		return nil, classify(ctx, req, err, string(stderr.buf))
	}
	return warnings(string(stderr.buf)), nil
}

func classify(ctx context.Context, req plugin.Request, err error, stderr string) *view.Error {
	sf := req.Surface()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return view.Errorf("convert.timeout", "pandoc did not finish in %s", req.Duration("timeout")).
			WithHint("a document that large, or one made to be slow to read; " + sf.SettingName("timeout") +
				" is the operator's to raise")
	case strings.Contains(stderr, "Heap exhausted"):
		return view.Errorf("convert.heap", "pandoc ran out of the %d MiB of memory it may use", req.Int("heap-mib")).
			WithHint("a document that large, or one made to swell as it is read; " + sf.SettingName("heap-mib") +
				" is the operator's to raise")
	case strings.Contains(stderr, "RTS options are disabled"):
		return view.Errorf("convert.pandoc.unbounded", "this pandoc takes no memory limit").
			WithHint("it was built without the runtime's options, and a document is not converted with no bound on " +
				"what it may take; pandoc's own releases and the package managers' builds take one")
	case strings.Contains(stderr, "Unknown option") && strings.Contains(stderr, "sandbox"):
		return view.Errorf("convert.pandoc.old", "this pandoc has no sandbox, which came with pandoc 2.15").
			WithHint("a document is not converted with pandoc free to read whatever file it names; a newer pandoc is needed")
	case strings.Contains(stderr, "Unknown input format") || strings.Contains(stderr, "Unknown output format"):
		return view.Errorf("convert.format.unsupported", "%s", firstLine(stderr)).
			WithHint("this pandoc is older than the format; convert.overview lists what it reads and writes")
	}
	msg := firstLine(stderr)
	if msg == "" {
		msg = err.Error()
	}
	return view.Errorf("convert.failed", "pandoc: %s", msg).
		WithHint("the document may not be the format its name says; " + sf.InputName("from") + " names another")
}

// warnings are pandoc's warnings, in this plugin's words where it has them:
// a file or URL the document names and the sandbox kept from pandoc is the
// one a reader most needs to hear of, since the conversion went on without it.
func warnings(stderr string) []string {
	var notRead, other []string
	for _, line := range strings.Split(stderr, "\n") {
		w, ok := strings.CutPrefix(strings.TrimSpace(line), "[WARNING] ")
		if !ok {
			continue
		}
		if res, ok := strings.CutPrefix(w, "Could not fetch resource "); ok {
			if i := strings.Index(res, ": "); i > 0 {
				res = res[:i]
			}
			notRead = append(notRead, res)
			continue
		}
		other = append(other, w)
	}
	var out []string
	if len(notRead) > 0 {
		out = append(out, "not read, as the sandbox keeps every file and URL a document names from pandoc: "+clip(notRead))
	}
	return append(out, other...)
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "pandoc:"))
		if line != "" {
			if len(line) > 300 {
				line = line[:300] + "…"
			}
			return line
		}
	}
	return ""
}

func clip(items []string) string {
	const shown = 5
	if len(items) <= shown {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:shown], ", ") + " and " + strconv.Itoa(len(items)-shown) + " more"
}

func unwrapPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// bounded reads at most left bytes of r, and stops pandoc when there is more.
type bounded struct {
	r    io.Reader
	left int64
	over bool
	stop func()
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.left <= 0 {
		// One byte more tells a document exactly at the limit from one past it.
		var one [1]byte
		if n, _ := b.r.Read(one[:]); n > 0 {
			b.over = true
			b.stop()
			return 0, errTooBig
		}
		return 0, io.EOF
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err
}

// capped writes at most left bytes to w, and stops pandoc when it is handed
// more.
type capped struct {
	w    io.Writer
	left int64
	over bool
	stop func()
}

func (c *capped) Write(p []byte) (int, error) {
	if int64(len(p)) > c.left {
		c.over = true
		c.stop()
		return 0, errTooBig
	}
	n, err := c.w.Write(p)
	c.left -= int64(n)
	return n, err
}

// head keeps the first max bytes written to it and drops the rest.
type head struct {
	buf []byte
	max int
}

func (h *head) Write(p []byte) (int, error) {
	if room := h.max - len(h.buf); room > 0 {
		h.buf = append(h.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}
