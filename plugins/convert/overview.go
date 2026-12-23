package main

import (
	"context"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// askTimeout bounds one of the questions the overview puts to pandoc, each
// answered from its own tables without a document.
const askTimeout = 10 * time.Second

// overviewCapability is a page and not a tile (NoPreview). What it says changes when
// pandoc is upgraded or a limit is set, so a tile of it had nothing to tell anybody,
// and ran pandoc three times at every refresh of a dashboard nobody had asked to
// have it on. `dashboard.tiles` still accepts it by name.
func overviewCapability() plugin.Capability {
	return plugin.Capability{
		ID:        "convert.overview",
		Title:     "Converters",
		Summary:   "Which pandoc converts here, the formats it reads and writes, and the limits it runs within",
		Keywords:  []string{"version", "supported", "installed"},
		Agent:     "Which pandoc runs, its version, the formats convert.text and convert.doc take with it, and the operator's limits.",
		Safety:    plugin.Read,
		NoPreview: true,
		Inputs:    pandocFields(),
		Run:       runOverview,
	}
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	bin, verr := program(req)
	if verr != nil {
		return nil, verr
	}
	version, verr := ask(ctx, req, bin, "--version")
	if verr != nil {
		return nil, verr
	}
	inputs, verr := ask(ctx, req, bin, "--list-input-formats")
	if verr != nil {
		return nil, verr
	}
	outputs, verr := ask(ctx, req, bin, "--list-output-formats")
	if verr != nil {
		return nil, verr
	}
	line := firstLine(version)
	sandbox := "on: no file or URL a document names is read"
	if !sandboxed(line) {
		sandbox = "missing: it came with pandoc 2.15, and nothing is converted without it"
	}
	reads, noReads := supported(readers, strings.Fields(inputs), false)
	texts, noTexts := supported(writers, strings.Fields(outputs), true)
	files, noFiles := supported(writers, strings.Fields(outputs), false)
	files = slices.DeleteFunc(files, func(n string) bool { return slices.Contains(texts, n) })
	pairs := []view.Pair{
		{Key: "pandoc", Value: bin},
		{Key: "version", Value: line},
		{Key: "sandbox", Value: sandbox},
		{Key: "reads", Value: strings.Join(reads, ", ")},
		{Key: "answers as", Value: strings.Join(texts, ", ")},
		{Key: "writes also", Value: strings.Join(files, ", ") + " — to a file"},
		{Key: "limits", Value: strconv.Itoa(req.Int("max-mib")) + " MiB in and out, " + strconv.Itoa(req.Int("heap-mib")) +
			" MiB of memory, " + req.Duration("timeout").String() + " a conversion"},
	}
	if missing := slices.Compact(slices.Sorted(slices.Values(slices.Concat(noReads, noTexts, noFiles)))); len(missing) > 0 {
		pairs = append(pairs, view.Pair{Key: "not in this pandoc", Value: strings.Join(missing, ", ")})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// supported splits fs, by the caller's names, into the formats pandoc lists
// and the ones it does not; textOnly keeps to the formats answered in.
func supported(fs []docFormat, listed []string, textOnly bool) (have, missing []string) {
	for _, f := range fs {
		if textOnly && f.file {
			continue
		}
		if slices.Contains(listed, f.pandoc) {
			have = append(have, f.name)
		} else {
			missing = append(missing, f.name)
		}
	}
	return have, missing
}

// sandboxed is whether a `pandoc --version` first line names 2.15 or later.
// A line it cannot read counts as sandboxed: the conversion itself refuses a
// pandoc without --sandbox (classify), and the overview is not the gate.
func sandboxed(line string) bool {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return true
	}
	parts := strings.Split(fields[1], ".")
	if len(parts) < 2 {
		return true
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return true
	}
	return major > 2 || major == 2 && minor >= 15
}

// ask runs pandoc with one question and no document, under the empty
// environment a conversion gets.
func ask(ctx context.Context, req plugin.Request, bin, flag string) (string, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, flag) //nolint:gosec // bin is the operator's, the flag one of three
	cmd.Env = []string{}
	out := &head{max: stderrMax}
	stderr := &head{max: stderrMax}
	cmd.Stdout, cmd.Stderr = out, stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		msg := firstLine(string(stderr.buf))
		if msg == "" {
			msg = err.Error()
		}
		return "", view.Errorf("convert.pandoc.failed", "%s %s: %s", bin, flag, msg).
			WithHint(req.Surface().SettingName("pandoc") + " names the pandoc program")
	}
	return string(out.buf), nil
}
