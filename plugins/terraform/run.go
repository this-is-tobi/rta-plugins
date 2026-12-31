package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// readTimeout bounds a read: an output or a state list is one backend read.
// planTimeout bounds a plan, which refreshes every resource against its
// provider and is minutes on a large configuration.
const (
	readTimeout = 2 * time.Minute
	planTimeout = 15 * time.Minute
)

// waitDelay is how long the output of terraform is still read once it has ended or was stopped.
// What it starts, a provider, can outlive it with the pipe it was given, and
// without this a call waited for that one too, past its own time limit. A variable so that a
// test does not wait it out.
var waitDelay = 2 * time.Second

// tf runs the chosen binary in the chosen directory and returns its stdout.
//
// TF_IN_AUTOMATION trims the advice written for a person at a prompt, and
// TF_INPUT=0 makes a variable nobody set an error rather than a prompt that
// would hang until the timeout. Nothing else of the environment is added:
// what the plugin process has is what rta handed it, and a TF_VAR_ the
// operator exported does not cross into it.
//
// -no-color goes to every run because the tool colours a pipe as it colours a
// terminal, and does not look at which it has: a failure came back as the box
// it is drawn in, with the line that says why behind the colour of its first
// word, where nothing here found it.
func tf(ctx context.Context, req plugin.Request, timeout time.Duration, args ...string) ([]byte, *view.Error) {
	bin, dir, verr := workdir(req)
	if verr != nil {
		return nil, verr
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append(slices.Clone(args), "-no-color")...) //nolint:gosec // bin is one of two names, checked above
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TF_IN_AUTOMATION=1", "TF_INPUT=0")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay
	if args[0] == "plan" {
		endWithProviders(cmd)
	}
	out, err := cmd.Output()
	// It ended well, and what it left running is not waited for.
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return out, nil
	}
	return out, classify(ctx, req, bin, err, stderr.String())
}

// endWithProviders has cmd, a plan, end as it does for somebody who presses Ctrl-C until it has:
// at the first interrupt it waits for what a provider is at, which can be minutes, and at the
// second it goes, and they go with it.
//
// Killed, which is what becomes of a command otherwise, it leaves them, and one alone can be
// hundreds of megabytes. rta ends whatever a plugin has started once the plugin itself ends, and
// in the TUI or an MCP server that is hours away: each plan that was stopped, or ran out of its
// time, left its providers there until then.
//
// Not for the reads: they start none, and take no notice of an interrupt.
func endWithProviders(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		go func() {
			// With a moment between them, for two at once are one to it.
			for cmd.Process.Signal(os.Interrupt) == nil {
				time.Sleep(100 * time.Millisecond)
			}
		}()
		return nil
	}
}

// workdir is the binary and directory a run would use, checked without
// running anything — which is also all a dry run may do.
func workdir(req plugin.Request) (string, string, *view.Error) {
	bin := req.String("binary")
	if bin != "terraform" && bin != "tofu" {
		return "", "", view.Errorf("terraform.binary.invalid", "%q is not terraform or tofu", bin).WithInput("binary")
	}
	dir := plugin.ExpandHome(strings.TrimSpace(req.String("dir")))
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return "", "", view.Errorf("terraform.dir.missing", "%s is not a directory here", dir).
				WithHint(req.Surface().SettingName("dir") + " names the working directory, on this machine").
				WithInput("dir")
		}
	}
	return bin, dir, nil
}

// preview is what a dry run of a granted capability answers: the checks a
// real run would make first, and what it would then run, without running it.
// Both granted ones execute the operator's providers or read a remote state,
// so a dry run that ran terraform would be the real thing.
func preview(req plugin.Request, what string) (view.View, error) {
	bin, dir, verr := workdir(req)
	if verr != nil {
		return nil, verr
	}
	if dir == "" {
		dir = "the current directory"
	}
	return view.Text{Body: "would run " + bin + " " + what + " in " + dir}, nil
}

// The two refusals the overview names rather than count among what it could not
// read. initCode is a directory whose backend or providers were never set up, or
// have changed since. noStateCode is a workspace that holds no state, which the
// tool exits on as it does on a state it could not read. It is another fact:
// there is nothing to read, because nothing was applied, or not here.
const (
	initCode    = "terraform.init.required"
	noStateCode = "terraform.state.none"
)

func classify(ctx context.Context, req plugin.Request, bin string, err error, stderr string) *view.Error {
	sf := req.Surface()
	if errors.Is(err, exec.ErrNotFound) {
		verr := view.Errorf("terraform.binary.missing", "%s is not on $PATH", bin).
			WithHint("install it, or " + sf.SettingName("binary") + " names the other of terraform and tofu").
			WithInput("binary")
		// Not for tofu, which runs only where somebody named it.
		if bin == defaultBinary {
			verr = verr.WithAbsent("No " + bin + " on $PATH — install it and this tile fills in.")
		}
		return verr
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return view.Errorf("terraform.timeout", "%s did not finish in time", bin).
			WithHint("a backend that does not answer, or a provider waiting on one, looks exactly like this")
	}
	msg := firstError(stderr)
	switch {
	case strings.Contains(stderr, "No state file was found"):
		return view.Errorf(noStateCode, "this workspace has no state: nothing was applied in it").
			WithHint("if another was meant, " + sf.CapabilityName("terraform.workspace.list") + " lists the workspaces, and " +
				sf.SettingName("dir") + " names the working directory")
	case strings.Contains(stderr, "terraform init") || strings.Contains(stderr, "tofu init") ||
		strings.Contains(stderr, "Backend initialization required"):
		return view.Errorf(initCode, "%s", msg).
			WithHint("the directory has not been initialised: run `" + bin + " init` in it, which downloads " +
				"providers and modules — a step this plugin does not take for you")
	case strings.Contains(stderr, "No configuration files"):
		return emptyFolder(req)
	case strings.Contains(stderr, "operation not permitted") || strings.Contains(stderr, "permission denied"):
		return view.Errorf("terraform.denied", "%s", msg).
			WithHint("a state in S3 or GCS reads that cloud's credentials, which `rta plugin access add terraform` gives")
	}
	return view.Errorf("terraform.failed", "%s", msg).WithHint(sf.SettingsHint("terraform.overview"))
}

// emptyFolder is a folder with no configuration in it. A tile that was given none looks
// where rta was started, which is anywhere, and says what would fill it in; one that was
// given a folder was given the wrong one.
func emptyFolder(req plugin.Request) *view.Error {
	verr := view.Errorf("terraform.dir.empty", "the directory holds no Terraform configuration").
		WithHint(req.Surface().SettingName("dir") + " names the working directory, where the .tf files are").WithInput("dir")
	if req.String("dir") == "" {
		verr = verr.WithAbsent("No Terraform configuration here — start rta in a folder that has one and this tile fills in.")
	}
	return verr
}

// firstError is the line a person would read first from terraform's stderr:
// the one after "Error:", which is the summary, with its box drawing gone. A
// backend's own answer has no such line and is all there is, so it is said
// whole, on one line.
func firstError(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "│╷╵ "))
		if rest, ok := strings.CutPrefix(line, "Error: "); ok {
			return format.Clip(oneLine(rest), 300)
		}
	}
	text := oneLine(stderr)
	if text == "" {
		return "it exited without saying why"
	}
	return format.Clip(text, 300)
}

// oneLine is what a provider or a state's store wrote as one line of text: a
// break in it would give a line of a page a second row, and a control
// character is no part of what it says.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}
