package family

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func dumpOnDisk(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.sql")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRestoreRefusesMCP(t *testing.T) {
	r := req(t, "mysql.restore", map[string]any{
		"database": "app", "file": dumpOnDisk(t, "CREATE TABLE t (id int);"),
	}).WithSurface(plugin.SurfaceMCP)
	_, err := runRestore(context.Background(), r)
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "mysql.human" || !verr.Refusal {
		t.Fatalf("err = %v, want mysql.human marked a refusal", err)
	}
	if !strings.Contains(verr.Hint, "overwrites") {
		t.Errorf("hint = %q, want it to explain the arriving direction", verr.Hint)
	}
}

func TestRestoreRequiresADatabase(t *testing.T) {
	_, err := runRestore(context.Background(), req(t, "mysql.restore", map[string]any{
		"file": dumpOnDisk(t, "sql"),
	}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "mysql.restore.nodatabase" {
		t.Fatalf("err = %v, want mysql.restore.nodatabase", err)
	}
}

func TestRestoreRefusesAMissingFile(t *testing.T) {
	_, err := runRestore(context.Background(), req(t, "mysql.restore", map[string]any{
		"database": "app", "file": filepath.Join(t.TempDir(), "nope.sql"),
	}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "mysql.restore.nofile" {
		t.Fatalf("err = %v, want mysql.restore.nofile", err)
	}
}

// An empty file restores as nothing and reports success; only rta can say
// "the dump did not finish" — the server just sees no statements.
func TestRestoreRefusesAnEmptyFile(t *testing.T) {
	_, err := runRestore(context.Background(), req(t, "mysql.restore", map[string]any{
		"database": "app", "file": dumpOnDisk(t, ""),
	}))
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "mysql.restore.empty" {
		t.Fatalf("err = %v, want mysql.restore.empty", err)
	}
}

// **The argv table for the restore direction.** The load-bearing entry is an
// absence: --force is the flag that counts errors quietly to the end and
// calls the survivor a restore, and stop-at-first-error is the only
// guarantee this direction has.
func TestRestoreArgsCarryTheDecidedFlags(t *testing.T) {
	args := strings.Join(restoreArgv(t, req(t, "mysql.restore", map[string]any{
		"database": "app", "file": "x.sql",
	})), " ")
	if !strings.HasPrefix(args, "--no-defaults") {
		t.Errorf("--no-defaults is not first: %q", args)
	}
	if !strings.Contains(args, "--local-infile=0") {
		t.Errorf("LOAD DATA LOCAL is not disabled — a dump file could read this machine's "+
			"files into the server: %q", args)
	}
	if !strings.Contains(args, "--protocol=TCP") {
		t.Errorf("TCP is not asked for — given localhost the client may write into whatever its "+
			"Unix socket reaches, not the server checkTarget asked: %q", args)
	}
	if strings.Contains(args, "--force") {
		t.Errorf("--force reached argv; stop-at-first-error is the whole guarantee: %q", args)
	}
	if strings.Contains(args, "password") {
		t.Errorf("a password reached argv: %q", args)
	}
	if !strings.HasSuffix(args, " app") {
		t.Errorf("the database does not come last: %q", args)
	}
}

// The pre-flight proves the server was there a moment ago, and nothing about
// the child's own connection a moment later: the restore's client is bound as
// the pre-flight was, in its seconds. mysqldump has no such flag, and refuses
// one, so the dump's argv carries none.
func TestTheRestoreChildConnectsWithinThePluginsBound(t *testing.T) {
	values := map[string]any{"database": "app"}
	if args := restoreArgv(t, req(t, "mysql.restore", values)); !slices.Contains(args, "--connect-timeout=10") {
		t.Errorf("restore argv = %q, want --connect-timeout=10", args)
	}
	if args := strings.Join(dumpArgv(t, req(t, "mysql.dump", values)), " "); strings.Contains(args, "connect-timeout") {
		t.Errorf("dump argv = %q, which the dump tool refuses as an unknown variable", args)
	}
}

// An IPv6 server is named bracketed where the restore names it: joined with a
// bare colon, ::1 read ::1:3306, which no reader could split into an address
// and a port.
func TestTheRestoreNamesAnIPv6ServerBracketed(t *testing.T) {
	dir := t.TempDir()
	for _, tool := range engine.restoreTools {
		if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	fixture := filepath.Join(dir, "app.sql")
	if err := os.WriteFile(fixture, []byte("select 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := plugin.NewRequest(plugin.Resolve(capabilityByID(t, "mysql.restore"), plugin.Inputs{Caller: map[string]any{
		"host": "::1", "port": 3306, "database": "app", "file": fixture,
	}}), true, false)
	v, err := runRestore(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "app on [::1]:3306") {
		t.Errorf("dry run = %q, want the server named [::1]:3306", body)
	}
}

func TestClassifyRestoreNamesTheFailure(t *testing.T) {
	r := req(t, "mysql.restore", map[string]any{"database": "app"})
	boom := errors.New("exit status 1")
	for name, tc := range map[string]struct {
		stderr string
		code   string
	}{
		"no target": {"ERROR 1049 (42000): Unknown database 'app'", "mysql.restore.notarget"},
		"auth":      {"ERROR 1045 (28000): Access denied for user 'app'@'%'", "mysql.auth.failed"},
		"read only": {"ERROR 1290 (HY000): The MySQL server is running with the --read-only option", "mysql.restore.readonly"},
		"refused":   {"ERROR 2002 (HY000): Can't connect to server on '127.0.0.1'", "mysql.conn.refused"},
		"mid file":  {"ERROR 1064 (42000) at line 42: You have an error in your SQL syntax", "mysql.restore.failed"},
		"anything":  {"something nobody anticipated", "mysql.restore.failed"},
		"no CA": {"ERROR 2026 (HY000): SSL connection error: CA certificate is required if ssl-mode is " +
			"VERIFY_CA or VERIFY_IDENTITY", "mysql.tls.ca.required"},
		"no route": {fmt.Sprintf("ERROR 2003 (HY000): Can't connect to MySQL server on 'db.internal:3306' (%d)",
			int(syscall.EHOSTUNREACH)), "mysql.conn.unreachable"},
		"in progress": {fmt.Sprintf("ERROR 2003 (HY000): Can't connect to MySQL server on 'db.internal:3306' (%d)",
			int(syscall.EINPROGRESS)), "mysql.conn.refused"},
		"timed out": {fmt.Sprintf("ERROR 2003 (HY000): Can't connect to MySQL server on 'db.internal:3306' (%d)",
			int(syscall.ETIMEDOUT)), "mysql.timeout"},
	} {
		t.Run(name, func(t *testing.T) {
			verr := classifyRestore(boom, tc.stderr, r)
			if verr.Code != tc.code {
				t.Errorf("code = %q, want %q (stderr %q)", verr.Code, tc.code, tc.stderr)
			}
			if verr.Hint == "" {
				t.Error("no hint")
			}
		})
	}
}

// The mid-file failure names its line, because that is where the operator's
// investigation starts — and its hint owns the partial restore.
func TestAMidFileFailureNamesItsLineAndThePartialState(t *testing.T) {
	verr := classifyRestore(errors.New("exit status 1"),
		"ERROR 1064 (42000) at line 42: You have an error in your SQL syntax",
		req(t, "mysql.restore", map[string]any{"database": "app"}))
	if !strings.Contains(verr.Message, "at line 42") {
		t.Errorf("message = %q, want the line carried verbatim", verr.Message)
	}
	if !strings.Contains(verr.Hint, "cannot roll") {
		t.Errorf("hint = %q, want it to own that a partial restore remains", verr.Hint)
	}
}

// A dump behind a directory this account may not enter is not said to be
// missing: it may well be there, and the path names no input.
func TestADumpThatCannotBeLookedAtIsNotSaidToBeMissing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("mode bits do not stop this reader")
	}
	shut := filepath.Join(t.TempDir(), "shut")
	if err := os.Mkdir(shut, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shut, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
	verr := checkDumpFile(plugin.SurfaceCLI, filepath.Join(shut, "app.sql"))
	if verr == nil || verr.Code != "mysql.restore.unreadable" || verr.Input != "" {
		t.Errorf("a dump that cannot be looked at = %+v, want mysql.restore.unreadable naming no input", verr)
	}
}

// The receipt of a restore leads its `into` with the name of the database, which
// somebody chose, and a line with no status of its own is graded by its first word:
// into a database called errors, a restore that worked read as one that failed.
func TestADatabaseNamedLikeAGradeDoesNotColourTheReceipt(t *testing.T) {
	r := req(t, "mysql.restore", map[string]any{"database": "errors"})
	receipt := restoreReceipt(r, "app.sql", "errors", time.Second)
	for i, p := range receipt.Pairs {
		if p.Key != "into" {
			continue
		}
		if got := receipt.GradeWord(i); got != view.StatusPlain {
			t.Errorf("into: %s is graded %q", p.Value, got)
		}
		return
	}
	t.Fatalf("the receipt does not say into what: %+v", receipt.Pairs)
}
