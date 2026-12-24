package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// What terraform 1.5 to 1.9 write to standard error, into a pipe as to a terminal: in
// colour until they are told -no-color, the summary of a diagnostic behind the box of a
// coloured one (Diagnostic and DiagnosticPlain of internal/command/format/diagnostic.go).
const (
	colouredInit = "\x1b[31m\x1b[31m╷\x1b[0m\x1b[0m\n" +
		"\x1b[31m│\x1b[0m \x1b[0m\x1b[1m\x1b[31mError: \x1b[0m\x1b[0m\x1b[1mBackend initialization required, please run \"terraform init\"\x1b[0m\n" +
		"\x1b[31m│\x1b[0m \x1b[0m\n" +
		"\x1b[31m│\x1b[0m \x1b[0m\x1b[0mReason: Initial configuration of the requested backend \"s3\"\n"
	plainInit = "\nError: Backend initialization required, please run \"terraform init\"\n\n" +
		"Reason: Initial configuration of the requested backend \"s3\"\n"
	// A backend's own answer has no summary (errors of internal/command/state_list.go):
	// the text is the store's, over as many lines as it likes.
	plainStore = "Failed to load state: AccessDenied: Access Denied\n\tstatus code: 403,\x07 request id: 7F1\n"
)

// fakeTerraformFailing is fakeTerraform where subcommands, one or several with | between
// them, fail: with coloured on standard error, and with plain once told not to colour.
func fakeTerraformFailing(t *testing.T, subcommands, coloured, plain string) string {
	t.Helper()
	calls := fakeTerraform(t)
	dir := filepath.Dir(calls)
	for name, text := range map[string]string{"coloured": coloured, "plain": plain} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := `here="$(dirname "$0")"
case "$1" in ` + subcommands + `)
  case " $* " in *" -no-color "*) cat "$here/plain" >&2 ;; *) cat "$here/coloured" >&2 ;; esac
  exit 1 ;;
esac
exec "$here/terraform-that-works" "$@"
`
	putInFront(t, dir, script)
	return calls
}

// putInFront makes the terraform in dir run script, and keeps what it ran until then
// as terraform-that-works beside it, for script to hand a call on to.
func putInFront(t *testing.T, dir, script string) {
	t.Helper()
	terraform := filepath.Join(dir, "terraform")
	until, err := os.ReadFile(terraform + ".sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeTerraform(filepath.Join(dir, "terraform-that-works"), string(until)); err != nil {
		t.Fatal(err)
	}
	if err := writeTerraform(terraform, script); err != nil {
		t.Fatal(err)
	}
}

// The reason a run failed is a sentence, and not the corner of the box it was drawn in.
func TestAFailureSaysItsReasonAndNotItsColours(t *testing.T) {
	for id, subcommand := range map[string]string{
		"terraform.state.list": "state", "terraform.workspace.list": "workspace", "terraform.output.list": "output",
	} {
		t.Run(id, func(t *testing.T) {
			fakeTerraformFailing(t, subcommand, colouredInit, plainInit)
			_, err := run(t, id, map[string]any{})
			verr, ok := err.(*view.Error)
			if !ok || verr.Code != "terraform.init.required" {
				t.Fatalf("err = %v, want terraform.init.required", err)
			}
			if want := `Backend initialization required, please run "terraform init"`; verr.Message != want {
				t.Errorf("message = %q, want %q", verr.Message, want)
			}
		})
	}
}

// A store's answer goes on a line of the overview, where a break in it is a second row.
func TestAStoresAnswerIsOneLineOfText(t *testing.T) {
	fakeTerraformFailing(t, "state", plainStore, plainStore)
	_, err := run(t, "terraform.state.list", map[string]any{})
	verr, ok := err.(*view.Error)
	if want := "Failed to load state: AccessDenied: Access Denied status code: 403, request id: 7F1"; !ok || verr.Message != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

// A plan's errors are its providers' words, and come as JSON on standard output.
func TestAPlansErrorsAreOneLineOfText(t *testing.T) {
	dir := t.TempDir()
	diagnostic := `{"type":"diagnostic","diagnostic":{"severity":"error","summary":"configuring provider:\n\tno region"}}`
	if err := os.WriteFile(filepath.Join(dir, "diagnostic"), []byte(diagnostic), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeTerraform(filepath.Join(dir, "terraform"), "cat \"$(dirname \"$0\")/diagnostic\"\nexit 1\n"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := run(t, "terraform.plan.show", map[string]any{})
	verr, ok := err.(*view.Error)
	if want := "configuring provider: no region"; !ok || verr.Code != "terraform.plan.failed" || verr.Message != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestEveryRunIsToldNotToColour(t *testing.T) {
	calls := fakeTerraform(t)
	for id, inputs := range map[string]map[string]any{
		"terraform.overview": {}, "terraform.output.list": {}, "terraform.output.get": {"name": "db_host"},
		"terraform.state.list": {}, "terraform.workspace.list": {}, "terraform.plan.show": {},
	} {
		if _, err := run(t, id, inputs); err != nil {
			t.Fatal(id, err)
		}
	}
	recorded, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(recorded)), "\n")
	if len(lines) != 9 {
		t.Errorf("%d runs, want 9: %q", len(lines), lines)
	}
	for _, line := range lines {
		if strings.Count(line, "-no-color") != 1 {
			t.Errorf("ran %q, want -no-color once", line)
		}
	}
}
