package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fakePandoc is a pandoc that records the arguments and the environment it
// was run with beside itself, answers the overview's three questions, and
// otherwise copies its input to its output — or misbehaves the way the file
// "mode" beside it says. The environment it runs in is empty, so the mode
// cannot come through it, and PATH is set before anything needs it.
const fakePandoc = `here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
/usr/bin/env > "$here/env"
PATH=/usr/bin:/bin
export PATH
printf '%s\n' "$@" > "$here/args"
case "$*" in
*--version*) echo "pandoc 3.14"; echo "Features: +server +lua"; exit 0 ;;
*--list-input-formats*) printf 'docx\nmarkdown\nhtml\nodt\n'; exit 0 ;;
*--list-output-formats*) printf 'gfm\nhtml5\ndocx\nplain\n'; exit 0 ;;
esac
mode=$(cat "$here/mode" 2>/dev/null)
case "$mode" in
heap) cat > /dev/null; echo "pandoc: Heap exhausted;" >&2; exit 251 ;;
slow) exec sleep 30 ;;
flood) cat > /dev/null; head -c 3000000 /dev/zero | tr '\0' x; exit 0 ;;
warn) echo '[WARNING] Could not fetch resource /etc/hosts: PandocResourceNotFound "/etc/hosts"' >&2
      echo '[WARNING] Could not fetch resource https://example.com/x.png: PandocResourceNotFound' >&2 ;;
fail) cat > /dev/null; echo "couldn't unpack docx container: Did not find end of central directory signature" >&2; exit 63 ;;
old) echo "Unknown option --sandbox." >&2; exit 2 ;;
esac
cat
`

// fixture is a folder holding a fake pandoc and a document.
type fixture struct {
	dir, pandoc, doc string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	pandoc := filepath.Join(bin, "pandoc")
	if err := writePandoc(pandoc, fakePandoc); err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(dir, "report.docx")
	if err := os.WriteFile(doc, []byte("# Report\n\nSome text.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return fixture{dir: dir, pandoc: pandoc, doc: doc}
}

func (f fixture) mode(t *testing.T, m string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(filepath.Dir(f.pandoc), "mode"), []byte(m), 0o600); err != nil {
		t.Fatal(err)
	}
}

// args is what the fake was last run with, one argument a line, or "" when
// it was never run.
func (f fixture) args(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(f.pandoc), "args"))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f fixture) inputs(more map[string]any) map[string]any {
	in := map[string]any{"pandoc": f.pandoc, "file": f.doc}
	for k, v := range more {
		in[k] = v
	}
	return in
}

func run(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, false)
}

func dry(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, true)
}

func code(err error) string {
	if verr, ok := err.(*view.Error); ok {
		return verr.Code
	}
	if err == nil {
		return ""
	}
	return "not a view.Error: " + err.Error()
}

func pair(t *testing.T, v view.View, key string) string {
	t.Helper()
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("got %T, want a KeyValue", v)
	}
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(func(dir string) map[string]map[string]any {
		pandoc := filepath.Join(dir, "pandoc")
		_ = writePandoc(pandoc, fakePandoc)
		doc := filepath.Join(dir, "report.md")
		_ = os.WriteFile(doc, []byte("# Report\n"), 0o600)
		return map[string]map[string]any{
			"convert.overview": {"pandoc": pandoc},
			"convert.text":     {"pandoc": pandoc, "file": doc},
			"convert.doc":      {"pandoc": pandoc, "file": doc, "out": filepath.Join(dir, "report.docx")},
		}
	}), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleRedaction, "convert.doc", "it answers with paths and sizes; the document goes to a file, never into the answer"))
}

// TestPandocIsHeldToItsInput is the point of the plugin: what pandoc is run
// with is this plugin's own words, never a path or a word of the caller's,
// and nothing of the environment.
func TestPandocIsHeldToItsInput(t *testing.T) {
	f := newFixture(t)
	t.Setenv("GHCRTS", "-M64g")
	t.Setenv("RTA_CONVERT_SENTINEL", "leaked")
	v, err := run(t, "convert.text", f.inputs(nil))
	if err != nil {
		t.Fatalf("convert.text: %v", err)
	}
	if body := v.(view.Text).Body; body != "# Report\n\nSome text.\n" {
		t.Errorf("the answer is %q, want the document as the fake copied it", body)
	}
	if !v.(view.Text).Markdown {
		t.Error("a Markdown answer is not marked as Markdown")
	}
	want := []string{"+RTS", "-M1024m", "-RTS", "--sandbox", "--data-dir=" + noDataDir, "--from=docx", "--to=gfm", "--wrap=none", "--output=-"}
	if got := strings.Fields(f.args(t)); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("pandoc ran with\n  %q\nwant\n  %q", got, want)
	}
	if strings.Contains(f.args(t), f.dir) {
		t.Error("a path of the caller's reached pandoc's command line")
	}
	env, err := os.ReadFile(filepath.Join(filepath.Dir(f.pandoc), "env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"GHCRTS", "RTA_CONVERT_SENTINEL", "HOME="} {
		if strings.Contains(string(env), leak) {
			t.Errorf("pandoc's environment holds %s:\n%s", leak, env)
		}
	}
}

func TestTheFormatsAreAFixedList(t *testing.T) {
	f := newFixture(t)
	for _, from := range []string{"/tmp/reader.lua", "markdown+raw_html", "docx --lua-filter=x.lua", "pdf"} {
		if _, err := run(t, "convert.text", f.inputs(map[string]any{"from": from})); err == nil {
			t.Errorf("from %q was taken", from)
		}
	}
	for _, to := range []string{"/tmp/writer.lua", "gfm+raw_html", "pdf", "docx"} {
		if _, err := run(t, "convert.text", f.inputs(map[string]any{"to": to})); err == nil {
			t.Errorf("to %q was taken", to)
		}
	}
	if f.args(t) != "" {
		t.Error("pandoc ran for a format that is not on the list")
	}
}

func TestTheFormatIsReadFromTheExtension(t *testing.T) {
	f := newFixture(t)
	for name, want := range map[string]string{
		"a.ODT": "--from=odt", "b.htm": "--from=html", "c.md": "--from=markdown", "d.tex": "--from=latex", "e.ipynb": "--from=ipynb",
	} {
		p := filepath.Join(f.dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := run(t, "convert.text", f.inputs(map[string]any{"file": p})); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(f.args(t), want+"\n") {
			t.Errorf("%s ran with %q, want %s", name, f.args(t), want)
		}
	}
	for name, want := range map[string]string{"scan.pdf": "convert.from.pdf", "data.bin": "convert.from.unknown"} {
		p := filepath.Join(f.dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := run(t, "convert.text", f.inputs(map[string]any{"file": p})); code(err) != want {
			t.Errorf("%s: got %v, want %s", name, err, want)
		}
	}
	p := filepath.Join(f.dir, "notes.txt")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "convert.text", f.inputs(map[string]any{"file": p, "from": "markdown"})); err != nil {
		t.Errorf("from names what the extension does not: %v", err)
	}
}

func TestBoundsEndPandoc(t *testing.T) {
	f := newFixture(t)
	big := filepath.Join(f.dir, "big.docx")
	if err := os.WriteFile(big, make([]byte, 1<<20+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "convert.text", f.inputs(map[string]any{"file": big, "max-mib": 1})); code(err) != "convert.file.toobig" {
		t.Errorf("a document over max-mib: got %v", err)
	}
	if f.args(t) != "" {
		t.Error("pandoc ran on a document over the limit")
	}

	f.mode(t, "flood")
	if _, err := run(t, "convert.text", f.inputs(nil)); code(err) != "convert.text.toobig" {
		t.Errorf("an answer over max-kib: got %v", err)
	}
	out := filepath.Join(f.dir, "out.md")
	if _, err := run(t, "convert.doc", f.inputs(map[string]any{"out": out, "max-mib": 1})); code(err) != "convert.out.toobig" {
		t.Errorf("a file over max-mib: got %v", err)
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Error("a conversion that went over left its file behind")
	}

	f.mode(t, "heap")
	if _, err := run(t, "convert.text", f.inputs(nil)); code(err) != "convert.heap" {
		t.Errorf("heap exhausted: got %v", err)
	}
	f.mode(t, "slow")
	if _, err := run(t, "convert.text", f.inputs(map[string]any{"timeout": "1s"})); code(err) != "convert.timeout" {
		t.Errorf("a pandoc that does not finish: got %v", err)
	}
	f.mode(t, "old")
	if _, err := run(t, "convert.text", f.inputs(nil)); code(err) != "convert.pandoc.old" {
		t.Errorf("a pandoc without --sandbox: got %v", err)
	}
	f.mode(t, "fail")
	if _, err := run(t, "convert.text", f.inputs(nil)); code(err) != "convert.failed" {
		t.Errorf("a document pandoc cannot read: got %v", err)
	}
}

func TestDocWritesANewFileOnly(t *testing.T) {
	f := newFixture(t)
	out := filepath.Join(f.dir, "report.html")
	v, err := run(t, "convert.doc", f.inputs(map[string]any{"out": out}))
	if err != nil {
		t.Fatalf("convert.doc: %v", err)
	}
	if got := pair(t, v, "created"); got != out {
		t.Errorf("created %q, want %q", got, out)
	}
	if args := f.args(t); !strings.Contains(args, "--to=html5\n") || !strings.Contains(args, "--standalone\n") {
		t.Errorf("an .html file is written as a whole page: ran with %q", args)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("written %v, want 0600", info.Mode().Perm())
	}
	if _, err := run(t, "convert.doc", f.inputs(map[string]any{"out": out})); code(err) != "convert.out.exists" {
		t.Errorf("a second run: got %v, want convert.out.exists", err)
	}

	for name, want := range map[string]string{
		"x.pdf": "convert.to.pdf", "x.bin": "convert.to.unknown", filepath.Join("nowhere", "x.md"): "convert.out.nodir",
	} {
		if _, err := run(t, "convert.doc", f.inputs(map[string]any{"out": filepath.Join(f.dir, name)})); code(err) != want {
			t.Errorf("out %s: got %v, want %s", name, err, want)
		}
	}
	named := filepath.Join(f.dir, "named.out")
	if _, err := run(t, "convert.doc", f.inputs(map[string]any{"out": named, "to": "odt"})); err != nil {
		t.Errorf("to names what the extension does not: %v", err)
	}

	f.mode(t, "fail")
	failed := filepath.Join(f.dir, "failed.md")
	if _, err := run(t, "convert.doc", f.inputs(map[string]any{"out": failed})); code(err) != "convert.failed" {
		t.Errorf("a failed conversion: got %v", err)
	}
	if _, err := os.Lstat(failed); !os.IsNotExist(err) {
		t.Error("a failed conversion left its file behind")
	}
}

func TestDocNamesWhatTheSandboxKeptOut(t *testing.T) {
	f := newFixture(t)
	f.mode(t, "warn")
	v, err := run(t, "convert.doc", f.inputs(map[string]any{"out": filepath.Join(f.dir, "r.md")}))
	if err != nil {
		t.Fatalf("convert.doc: %v", err)
	}
	notes := pair(t, v, "notes")
	if !strings.Contains(notes, "/etc/hosts") || !strings.Contains(notes, "https://example.com/x.png") {
		t.Errorf("the receipt does not name what was not read: %q", notes)
	}
}

func TestDryRunsRunNothing(t *testing.T) {
	f := newFixture(t)
	out := filepath.Join(f.dir, "r.odt")
	v, err := dry(t, "convert.doc", f.inputs(map[string]any{"out": out}))
	if err != nil {
		t.Fatalf("dry convert.doc: %v", err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "would convert") || !strings.Contains(body, "(odt)") {
		t.Errorf("dry run said %q", body)
	}
	if _, err := dry(t, "convert.text", f.inputs(nil)); err != nil {
		t.Fatalf("dry convert.text: %v", err)
	}
	if f.args(t) != "" {
		t.Error("a dry run ran pandoc")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Error("a dry run wrote its file")
	}
}

// Which pandoc is installed and what it converts is the answer the day it is
// installed and every day after: a page to open, and never a tile, which the
// dashboard gave it unasked and ran pandoc three times for at every refresh.
func TestTheOverviewIsAPageAndNoTile(t *testing.T) {
	if !Plugin().Capability("convert.overview").NoPreview {
		t.Error("convert.overview is on the automatic dashboard, where it says the same thing for ever")
	}
}

func TestAMissingPandocIsNamed(t *testing.T) {
	f := newFixture(t)
	t.Setenv("PATH", f.dir)
	if _, err := run(t, "convert.text", f.inputs(map[string]any{"pandoc": "pandoc"})); code(err) != "convert.pandoc.missing" {
		t.Errorf("no pandoc on PATH: got %v", err)
	}
	if _, err := run(t, "convert.overview", map[string]any{"pandoc": filepath.Join(f.dir, "nope")}); code(err) != "convert.pandoc.missing" {
		t.Errorf("a pandoc path that is not there: got %v", err)
	}
}

func TestOverviewListsWhatThisPandocHas(t *testing.T) {
	f := newFixture(t)
	v, err := run(t, "convert.overview", map[string]any{"pandoc": f.pandoc})
	if err != nil {
		t.Fatalf("convert.overview: %v", err)
	}
	for key, want := range map[string]string{
		"version":     "pandoc 3.14",
		"sandbox":     "on: no file or URL a document names is read",
		"reads":       "docx, odt, html, markdown",
		"answers as":  "markdown, plain, html",
		"writes also": "docx — to a file",
	} {
		if got := pair(t, v, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := pair(t, v, "not in this pandoc"); !strings.Contains(got, "epub") || strings.Contains(got, "docx") {
		t.Errorf("not in this pandoc = %q", got)
	}
}

func TestSandboxedReadsTheVersion(t *testing.T) {
	for line, want := range map[string]bool{
		"pandoc 3.14": true, "pandoc 2.15": true, "pandoc 2.14.2": false, "pandoc 1.19": false, "pandoc.exe 10.0": true, "nonsense": true,
	} {
		if got := sandboxed(line); got != want {
			t.Errorf("sandboxed(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestEveryFormatHasOnePandocName(t *testing.T) {
	for _, list := range [][]docFormat{readers, writers} {
		seenName := map[string]bool{}
		seenExt := map[string]bool{}
		for _, f := range list {
			if seenName[f.name] || f.pandoc == "" || strings.ContainsAny(f.pandoc, "+-/. ") {
				t.Errorf("format %q (%q) is a duplicate or not a bare pandoc name", f.name, f.pandoc)
			}
			seenName[f.name] = true
			for _, e := range f.exts {
				if seenExt[e] || e != strings.ToLower(e) {
					t.Errorf("extension %s claimed twice or not lower case", e)
				}
				seenExt[e] = true
			}
		}
	}
}

// Two machines share a dashboard and one of them has no pandoc: the tile says what fills it
// in. A program somebody named, by another name or by its path, and that is not there is a
// setting to correct.
func TestATileWithoutPandocSaysWhatFillsItIn(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		inputs map[string]any
		absent bool
	}{
		{map[string]any{}, true},
		{map[string]any{"pandoc": "pandoc-3"}, false},
		{map[string]any{"pandoc": filepath.Join(t.TempDir(), "pandoc")}, false},
	} {
		_, err := run(t, "convert.overview", tc.inputs)
		if code(err) != "convert.pandoc.missing" {
			t.Fatalf("%v: err = %v, want convert.pandoc.missing", tc.inputs, err)
		}
		if absent := err.(*view.Error).Absent; (absent != "") != tc.absent || tc.absent && !strings.Contains(absent, "pandoc") {
			t.Errorf("%v: a tile says %q", tc.inputs, absent)
		}
	}
}
