package main

import (
	"context"
	"crypto/tls"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// toolSaying is a program standing where pg_dump or psql would. It keeps the
// environment and the arguments it is started with, prints says on its stderr
// and exits with code, and ran returns what it kept.
func toolSaying(t *testing.T, code, says string) (path string, ran func() (env, args []string)) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "tool")
	script := "#!/bin/sh\n/usr/bin/env > \"$0.env\"\nprintf '%s\\n' \"$@\" > \"$0.args\"\n" +
		"/bin/cat \"$0.says\" >&2\nexit " + code + "\n"
	if err := os.WriteFile(path+".says", []byte(says), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path, func() (env, args []string) {
		lines := func(name string) []string {
			return strings.Split(strings.TrimRight(string(mustRead(t, name)), "\n"), "\n")
		}
		return lines(path + ".env"), lines(path + ".args")
	}
}

// **What rta runs connects the way rta did.** The mode, the CA, the client pair
// and the name to check reach pg_dump, pg_restore and psql in libpq's own words,
// each of them, whatever the shell rta was started from says for itself, and the
// password in the environment and on no command line, which any process here can
// read.
func TestEveryToolIsStartedWithTheProtectionOfThePluginsOwnConnection(t *testing.T) {
	for name, value := range map[string]string{"PGSSLMODE": "disable", "PGSSLROOTCERT": "/of-the-shell/ca.pem", "PGHOSTADDR": "10.9.9.9",
		"PGGSSENCMODE": "prefer", "PGPASSWORD": "of-the-shell", "PGSERVICE": "of-the-shell", "PGREQUIRESSL": "0"} {
		t.Setenv(name, value)
	}
	dir := t.TempDir()
	cert, key := pairIn(t, dir, "client")
	file := caFileOf(t, otherCA(t))
	password := "carried" + "-by-the-environment"
	tool, ran := toolSaying(t, "0", "")
	for name, tc := range map[string]struct {
		values map[string]any
		tunnel plugin.Tunnel
		env    []string
		host   string
	}{
		"prefer": {map[string]any{"host": "db.internal"}, "",
			[]string{"PGSSLMODE=prefer", "PGSSLROOTCERT=" + unreadable, "PGSSLCERT=" + unreadable, "PGSSLKEY=" + unreadable}, "db.internal"},
		"disable": {map[string]any{"host": "db.internal", "tls": "disable"}, "",
			[]string{"PGSSLMODE=disable", "PGSSLROOTCERT=" + unreadable}, "db.internal"},
		"require and a pair": {map[string]any{"host": "db.internal", "tls": "require", "cert-file": cert, "key-file": key}, "",
			[]string{"PGSSLMODE=require", "PGSSLROOTCERT=" + unreadable, "PGSSLCERT=" + cert, "PGSSLKEY=" + key}, "db.internal"},
		"verify-ca": {map[string]any{"host": "db.internal", "tls": "verify-ca", "ca-file": file}, "",
			[]string{"PGSSLMODE=verify-ca", "PGSSLROOTCERT=" + file}, "db.internal"},
		"verify-full": {map[string]any{"host": "db.internal", "tls": "verify-full", "ca-file": file}, "",
			[]string{"PGSSLMODE=verify-full", "PGSSLROOTCERT=" + file}, "db.internal"},
		"verify-full, no CA named": {map[string]any{"host": "db.internal", "tls": "verify-full"}, "",
			[]string{"PGSSLMODE=verify-full", "PGSSLROOTCERT=system"}, "db.internal"},
		"another name": {map[string]any{"host": "10.0.0.5", "tls": "verify-full", "ca-file": file, "tls-server-name": "db.internal"}, "",
			[]string{"PGSSLMODE=verify-full", "PGHOSTADDR=10.0.0.5"}, "db.internal"},
		"an ssh forward": {map[string]any{"host": "127.0.0.1", "tls": "disable"}, plugin.TunnelSSH,
			[]string{"PGSSLMODE=disable"}, "127.0.0.1"},
		"an ssh forward and a CA": {map[string]any{"host": "127.0.0.1", "tls": "disable", "ca-file": file, "tls-server-name": "db.internal"},
			plugin.TunnelSSH, []string{"PGSSLMODE=verify-full", "PGSSLROOTCERT=" + file, "PGHOSTADDR=127.0.0.1"}, "db.internal"},
	} {
		tc.values["password"] = password
		for id, start := range map[string]func(plugin.Request, string) *view.Error{
			"pg.dump": func(r plugin.Request, tool string) *view.Error {
				return runDumpTool(context.Background(), tool, dumpArgs(r), r, nil)
			},
			"pg.restore": func(r plugin.Request, tool string) *view.Error {
				return runRestoreTool(context.Background(), tool, restoreArgs(r, formatPlain, "/backups/app.sql"), r, formatPlain,
					"/backups/app.sql", source{})
			},
		} {
			t.Run(id+"/"+name, func(t *testing.T) {
				r := reqFor(t, id, tc.values)
				if tc.tunnel != "" {
					r = r.WithProfile("lab", tc.tunnel)
				}
				if verr := checkTransport(r); verr != nil {
					t.Fatal(verr)
				}
				if verr := checkChildren(r); verr != nil {
					t.Fatal(verr)
				}
				if verr := start(r, tool); verr != nil {
					t.Fatal(verr)
				}
				env, args := ran()
				for _, want := range append(tc.env, "PGPASSWORD="+password, "PGGSSENCMODE=disable") {
					if !slices.Contains(env, want) {
						t.Errorf("the tool is started without %s", want)
					}
				}
				for _, kv := range env {
					if strings.Contains(kv, "of-the-shell") || strings.HasPrefix(kv, "PGREQUIRESSL=") || kv == "PGHOSTADDR=10.9.9.9" {
						t.Errorf("the tool is started with %s, which is the shell's and not the call's", kv)
					}
				}
				if !slices.Contains(args, "--host="+tc.host) {
					t.Errorf("args = %q, want --host=%s", args, tc.host)
				}
				if strings.Contains(strings.Join(args, " "), password) {
					t.Errorf("the password is on the command line: %q", args)
				}
			})
		}
	}
}

// eachTool runs do for the two capabilities that run a tool, dry, so nothing is
// dialled and no tool has to be there: what is refused is refused before both.
func eachTool(t *testing.T, values map[string]any, stamp func(plugin.Request) plugin.Request, check func(t *testing.T, verr *view.Error)) {
	t.Helper()
	dir := t.TempDir()
	dump := filepath.Join(dir, "app.sql")
	if err := os.WriteFile(dump, []byte("select 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for id, run := range map[string]func(context.Context, plugin.Request) (view.View, error){"pg.dump": runFullDump, "pg.restore": runRestore} {
		given := map[string]any{"out": filepath.Join(dir, "new.sql")}
		if id == "pg.restore" {
			given = map[string]any{"file": dump}
		}
		for k, v := range values {
			given[k] = v
		}
		t.Run(id, func(t *testing.T) {
			_, err := run(context.Background(), stamp(dryRunReqFor(t, id, given)))
			var verr *view.Error
			errors.As(err, &verr)
			check(t, verr)
		})
	}
}

// A certificate the operator trusted on first use cannot be handed to a libpq
// program, which takes a CA and nothing else. The dump and the restore say so
// before either connects, with the setting both can read, in place of a tool that
// fails after rta's own connection was accepted.
func TestADumpIsNotStartedOnACertificateItsToolCannotBeGiven(t *testing.T) {
	ca, _ := newCA(t)
	trusted := [][]byte{certFor(t, ca, "db.internal").Certificate[0]}
	trusting := func(r plugin.Request) plugin.Request { return r.WithTrusted(trusted) }

	eachTool(t, map[string]any{"host": "db.internal", "tls": "verify-full"}, trusting, func(t *testing.T, verr *view.Error) {
		if verr == nil || verr.Code != "pg.tls.client.trusted" || !strings.Contains(verr.Hint, "--ca-file") {
			t.Errorf("got %v (%q), want pg.tls.client.trusted naming ca-file", verr, hintOf(verr))
		}
	})
	for name, values := range map[string]map[string]any{
		"a CA named":       {"host": "db.internal", "tls": "verify-full", "ca-file": caFileOf(t, otherCA(t))},
		"system":           {"host": "db.internal", "tls": "verify-full", "ca-file": "system"},
		"a mode that asks": {"host": "db.internal", "tls": "require"},
	} {
		eachTool(t, values, trusting, func(t *testing.T, verr *view.Error) {
			if verr != nil && verr.Code == "pg.tls.client.trusted" {
				t.Errorf("%s: refused for a certificate that is not read: %s", name, verr.Message)
			}
		})
	}
	if verr := checkTransport(reqFor(t, "pg.status", map[string]any{"host": "db.internal", "tls": "verify-full"}).
		WithTrusted(trusted)); verr != nil {
		t.Errorf("a call that runs no tool is refused: %s", verr.Message)
	}
}

// What a dump cannot be given it is not offered either: neither a certificate to
// trust on first use, nor a second name beside a host that is one.
func TestADumpIsNotOfferedWhatItsToolCannotBeGiven(t *testing.T) {
	ca, caPEM := newCA(t)
	port, _ := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certFor(t, ca, "127.0.0.1")}})
	_, verr := preflight(context.Background(), reqFor(t, "pg.dump", map[string]any{"host": "127.0.0.1", "port": port, "tls": "verify-full"}))
	if verr == nil || verr.Code != "pg.tls.untrusted" || len(verr.Presented) != 0 {
		t.Errorf("got %v, want pg.tls.untrusted with nothing to trust", verr)
	}

	other, _ := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certFor(t, ca, "db.internal")}})
	for host, offered := range map[string]bool{"127.0.0.1": true, "localhost": false} {
		_, verr := preflight(context.Background(), reqFor(t, "pg.dump", map[string]any{"host": host, "port": other,
			"tls": "verify-full", "ca-file": caFileOf(t, caPEM)}))
		if verr == nil || verr.Code != "pg.tls.name" || strings.Contains(verr.Hint, "--tls-server-name") != offered {
			t.Errorf("%s: got %v (%q), want pg.tls.name, tls-server-name offered: %v", host, verr, hintOf(verr), offered)
		}
	}

	eachTool(t, map[string]any{"host": "db.internal", "tls": "verify-full", "tls-server-name": "other.internal"},
		func(r plugin.Request) plugin.Request { return r }, func(t *testing.T, verr *view.Error) {
			if verr == nil || verr.Code != "pg.tls.name.host" {
				t.Errorf("a name beside a host that is one: %v, want pg.tls.name.host", verr)
			}
		})
}

// **A CA the profile read for this call is handed to the tool and to nobody
// else.** Its file is removed when the call returns, so a line that names it is a
// line that cannot be run: the profile on it reads the CA again, and a line with
// no profile to carry says in words what is missing.
func TestACAReadForThisCallIsNeverHandedOn(t *testing.T) {
	ca, caPEM := newCA(t)
	file := caFileOf(t, caPEM)
	call := func(id string, tunnel plugin.Tunnel, extra map[string]any) plugin.Request {
		values := map[string]any{"host": "10.0.0.5", "database": "app", "tls": "verify-full", "ca-file": file}
		if tunnel != plugin.TunnelNone {
			values["host"], values["tls"] = "127.0.0.1", "disable"
		}
		for k, v := range extra {
			values[k] = v
		}
		return reqFor(t, id, values).WithProfile("prod", tunnel).WithTemporary("ca-file")
	}
	for _, tunnel := range []plugin.Tunnel{plugin.TunnelNone, plugin.TunnelSSH} {
		for _, surface := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
			r := call("pg.dump", tunnel, map[string]any{"tls-server-name": "db.internal"}).WithSurface(surface)
			for what, said := range map[string]string{
				"the restore line":    restoreCommand(r, "/backups/app.dump"),
				"the next call":       nextCall(r, "pg.database.list"),
				"the createdb line":   createdbHint(r),
				"the server's refuse": tlsUnsupported(r).Hint,
			} {
				if strings.Contains(said, file) || strings.Contains(said, filepath.Dir(file)) {
					t.Errorf("%s names a file that is gone when the call returns: %s", what, said)
				}
			}
			if line := restoreCommand(r, "/backups/app.dump"); !strings.Contains(line, "prod") {
				t.Errorf("the restore line has no profile to read the CA again: %s", line)
			}
		}
		if env := childEnv(call("pg.dump", tunnel, nil)); !slices.Contains(env, "PGSSLROOTCERT="+file) {
			t.Errorf("the tool is not given the CA the call was: %v", env)
		}
	}
	if hint := createdbHint(call("pg.restore", plugin.TunnelNone, nil)); !strings.Contains(hint, "PGSSLMODE=verify-full") ||
		!strings.Contains(hint, "once PGSSLROOTCERT names a file holding the CA") {
		t.Errorf("createdb line = %q, want it to say that the CA is missing from it", hint)
	}

	// What the tool prints is quoted, and libpq names the file it was given.
	says := `psql: error: connection to server at "10.0.0.5", port 5432 failed: root certificate file "` + file + `" does not exist`
	tool, _ := toolSaying(t, "2", says+"\n")
	for name, verr := range map[string]*view.Error{
		"a dump": func() *view.Error {
			r := call("pg.dump", plugin.TunnelNone, nil)
			return runDumpTool(context.Background(), tool, dumpArgs(r), r, nil)
		}(),
		"a restore": func() *view.Error {
			r := call("pg.restore", plugin.TunnelNone, nil)
			return runRestoreTool(context.Background(), tool, nil, r, formatPlain, "/backups/app.sql", source{})
		}(),
	} {
		if verr == nil || verr.Code != "pg.tls.ca.unreadable" || strings.Contains(verr.Message+verr.Hint, file) ||
			!strings.Contains(verr.Message, "--ca-file") {
			t.Errorf("%s: %v (%q), want pg.tls.ca.unreadable by the setting and not by the file", name, verr, hintOf(verr))
		}
	}

	// And what the connection is refused for is said of where the CA is kept,
	// since there is no copy to export again.
	stranger, _ := newCA(t)
	port, _ := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certFor(t, stranger, "127.0.0.1")}})
	_, verr := connect(context.Background(), call("pg.status", plugin.TunnelNone, map[string]any{"host": "127.0.0.1", "port": port}))
	if verr == nil || verr.Code != "pg.tls.untrusted" || strings.Contains(verr.Message+verr.Hint, file) ||
		strings.Contains(verr.Hint, "export") || len(verr.Presented) != 0 {
		t.Errorf("another CA's server: %v (%q), want pg.tls.untrusted with no file and nothing to export", verr, hintOf(verr))
	}
	good, logins := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certFor(t, ca, "127.0.0.1")}})
	conn, verr := connect(context.Background(), call("pg.status", plugin.TunnelNone, map[string]any{"host": "127.0.0.1", "port": good}))
	if verr != nil {
		t.Fatalf("the CA read for the call does not vouch for its own server: %s: %s", verr.Code, verr.Message)
	}
	_ = conn.Close(context.Background())
	if in := logins(); len(in) != 1 || !in[0].overTLS {
		t.Errorf("logins = %+v, want one over TLS", in)
	}
}

// An operator's config that still says libpq's names is told the new ones by the
// host, from here.
func TestTheOldNamesOfTheSettingsLeadToTheNewOnes(t *testing.T) {
	p := Plugin()
	declared := map[string]bool{}
	for _, f := range connFields() {
		declared[f.Name] = true
	}
	for was, is := range map[string]string{"sslmode": "tls", "sslrootcert": "ca-file", "sslcert": "cert-file", "sslkey": "key-file"} {
		if p.Renamed[was] != is || declared[was] || !declared[is] {
			t.Errorf("%s leads to %q, want %s, which is declared: %v", was, p.Renamed[was], is, declared[is])
		}
	}
}
