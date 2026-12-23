package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// pairIn writes a client certificate and its key into dir, the key readable by
// its owner alone as libpq requires, and returns their paths.
func pairIn(t *testing.T, dir, name string) (cert, key string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "postgres"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "postgres"}}, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cert, key = filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return cert, key
}

// A client certificate the server could not be shown is refused before
// anything dials, naming the setting that put the file there, instead of a
// connection that failed quoting the whole connection string, or a child that
// libpq refused for what the pre-flight never looked at.
func TestAClientCertificateThatCannotBePresentedIsNamedAsThat(t *testing.T) {
	dir := t.TempDir()
	cert, key := pairIn(t, dir, "good")
	_, otherKey := pairIn(t, dir, "other")
	loose := filepath.Join(dir, "loose.key")
	if err := os.WriteFile(loose, mustRead(t, key), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(dir, "legacy.key")
	if err := os.WriteFile(legacy, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY",
		Headers: map[string]string{"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-128-CBC,00"}, Bytes: []byte("x")}), 0o600); err != nil {
		t.Fatal(err)
	}
	pkcs8 := filepath.Join(dir, "pkcs8.key")
	if err := os.WriteFile(pkcs8, pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("x")}), 0o600); err != nil {
		t.Fatal(err)
	}
	notPEM := filepath.Join(dir, "not.pem")
	if err := os.WriteFile(notPEM, []byte("not a certificate\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		values map[string]any
		code   string
		hint   string
	}{
		{"the pair", map[string]any{"cert-file": cert, "key-file": key}, "", ""},
		{"no key", map[string]any{"cert-file": cert}, "pg.tls.key.missing", "--cert-file and --key-file are a pair"},
		{"no certificate", map[string]any{"key-file": key}, "pg.tls.cert.missing", "--cert-file and --key-file are a pair"},
		{"a certificate that is not there", map[string]any{"cert-file": filepath.Join(dir, "absent.crt"), "key-file": key},
			"pg.tls.cert.unreadable", "--cert-file is a path on this machine"},
		{"a key that is not there", map[string]any{"cert-file": cert, "key-file": filepath.Join(dir, "absent.key")},
			"pg.tls.key.unreadable", "--key-file is a path on this machine"},
		{"a key others can read", map[string]any{"cert-file": cert, "key-file": loose}, "pg.tls.client.key.perms",
			"`chmod 600` on the file that --key-file names"},
		{"a key under a passphrase, legacy", map[string]any{"cert-file": cert, "key-file": legacy},
			"pg.tls.client.key.encrypted", "--key-file wants a key without one"},
		{"a key under a passphrase, PKCS#8", map[string]any{"cert-file": cert, "key-file": pkcs8},
			"pg.tls.client.key.encrypted", "--key-file wants a key without one"},
		{"a certificate that is no certificate", map[string]any{"cert-file": notPEM, "key-file": key},
			"pg.tls.pair.invalid", "--cert-file and --key-file are a pair"},
		{"a key for another certificate", map[string]any{"cert-file": cert, "key-file": otherKey},
			"pg.tls.pair.invalid", "the client certificate and its private key"},
		{"beside disable, which sends none", map[string]any{"tls": "disable", "cert-file": cert, "key-file": key},
			"pg.tls.cert.unused", "any other mode presents it"},
		{"a key alone beside disable", map[string]any{"tls": "disable", "key-file": key},
			"pg.tls.cert.unused", "any other mode presents it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.values["tls"] = valueOr(tc.values["tls"], "require")
			verr := checkTransport(reqFor(t, "pg.status", tc.values))
			switch {
			case tc.code == "" && verr != nil:
				t.Errorf("refused: %s: %s", verr.Code, verr.Message)
			case tc.code != "" && (verr == nil || verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint)):
				t.Errorf("got %v, want %s naming %q", verr, tc.code, tc.hint)
			}
		})
	}
}

func valueOr(v any, fallback string) any {
	if v == nil {
		return fallback
	}
	return v
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// **Nothing is read from the home directory unless asked.** libpq looks for a
// client certificate, its key and a root certificate under ~/.postgresql, and
// pgx for the same under the home the password database gives; with nothing
// named, the two found them their own ways, a root.crt nobody named turned
// require into a verifying mode, and a postgresql.crt nobody
// named was presented to any server. Here a home holds all three, and a call
// that names none uses none, for the driver and for every child alike.
func TestNothingIsFoundUnderTheHomeDirectoryUnlessAskedFor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".postgresql")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cert, key := pairIn(t, dir, "postgresql")
	ca, caPEM := newCA(t)
	root := filepath.Join(dir, "root.crt")
	if err := os.WriteFile(root, caPEM, 0o644); err != nil {
		t.Fatal(err)
	}

	alone := reqFor(t, "pg.dump", map[string]any{"tls": "verify-full"})
	cfg, verr := configOf(alone)
	if verr != nil {
		t.Fatal(verr)
	}
	if cfg.TLSConfig.RootCAs != nil || len(cfg.TLSConfig.Certificates) > 0 {
		t.Error("the driver was given a file no setting named")
	}
	child := childEnv(alone)
	for _, file := range []string{root, cert, key} {
		if slices.ContainsFunc(child, func(kv string) bool { return strings.HasSuffix(kv, "="+file) }) {
			t.Errorf("a child was handed %s, which no setting named: %v", file, child)
		}
	}
	if r := checkTransport(reqFor(t, "pg.dump", map[string]any{"tls": "verify-ca"})); r == nil || r.Code != "pg.tls.ca.missing" {
		t.Errorf("verify-ca found a CA nobody named: %v", r)
	}

	// Asked for, rta finds them once and hands the same ones to both.
	values := map[string]any{"tls": "verify-ca", "ssl-home": true}
	cfg, verr = configOf(reqFor(t, "pg.dump", values))
	if verr != nil {
		t.Fatalf("the files ssl-home found were refused: %v", verr)
	}
	if !holdsOnly(cfg.TLSConfig, ca) {
		t.Error("ssl-home: the driver does not check against the CA it found, or against that one alone")
	}
	if got := presents(t, cfg.TLSConfig); !bytes.Equal(got, derOf(t, cert)) {
		t.Error("ssl-home: the driver does not present the certificate it found")
	}
	child = childEnv(reqFor(t, "pg.dump", values))
	for name, file := range map[string]string{"PGSSLROOTCERT": root, "PGSSLCERT": cert, "PGSSLKEY": key} {
		if !slices.Contains(child, name+"="+file) {
			t.Errorf("ssl-home: the child lacks %s=%s: %v", name, file, child)
		}
	}

	// A file a setting names wins over the one found for it.
	named, namedKey := pairIn(t, t.TempDir(), "named")
	values["cert-file"], values["key-file"] = named, namedKey
	cfg, verr = configOf(reqFor(t, "pg.dump", values))
	if verr != nil {
		t.Fatal(verr)
	}
	if got := presents(t, cfg.TLSConfig); !bytes.Equal(got, derOf(t, named)) {
		t.Error("a named pair did not win over the one found")
	}

	// And nothing is found under disable, which reads none of it.
	plain := reqFor(t, "pg.dump", map[string]any{"tls": "disable", "ssl-home": true})
	if cfg, verr := configOf(plain); verr != nil || cfg.TLSConfig != nil {
		t.Errorf("disable reached for a file: %v", verr)
	}
	if child := childEnv(plain); slices.ContainsFunc(child, func(kv string) bool { return strings.Contains(kv, dir) }) {
		t.Errorf("disable handed a child a file: %v", child)
	}
}

// The driver and every child are handed the same files: whatever the driver
// checks against and presents, the child does, and where the driver has none the
// child is told the path that is not there.
func TestTheDriverAndTheChildrenReadTheSameFiles(t *testing.T) {
	dir := t.TempDir()
	cert, key := pairIn(t, dir, "good")
	ca, caPEM := newCA(t)
	caFile := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		values          map[string]any
		root, pair, key string
	}{
		"none":       {nil, unreadable, unreadable, unreadable},
		"a CA":       {map[string]any{"tls": "verify-full", "ca-file": caFile}, caFile, unreadable, unreadable},
		"the pair":   {map[string]any{"tls": "require", "cert-file": cert, "key-file": key}, unreadable, cert, key},
		"all three":  {map[string]any{"tls": "verify-ca", "ca-file": caFile, "cert-file": cert, "key-file": key}, caFile, cert, key},
		"disabled":   {map[string]any{"tls": "disable"}, unreadable, unreadable, unreadable},
		"the store":  {map[string]any{"tls": "verify-full"}, "system", unreadable, unreadable},
		"the system": {map[string]any{"tls": "verify-full", "ca-file": "system"}, "system", unreadable, unreadable},
	} {
		t.Run(name, func(t *testing.T) {
			r := reqFor(t, "pg.dump", tc.values)
			child := childEnv(r)
			for _, want := range []string{"PGSSLROOTCERT=" + tc.root, "PGSSLCERT=" + tc.pair, "PGSSLKEY=" + tc.key,
				"PGSSLMODE=" + r.String("tls")} {
				if !slices.Contains(child, want) {
					t.Errorf("the child lacks %s: %v", want, child)
				}
			}
			cfg, verr := configOf(r)
			if verr != nil {
				t.Fatal(verr)
			}
			if cfg.TLSConfig == nil {
				return
			}
			if named := tc.root == caFile; named != holdsOnly(cfg.TLSConfig, ca) || (!named && cfg.TLSConfig.RootCAs != nil) {
				t.Errorf("the driver does not check against what the child does, %s", tc.root)
			}
			if presented := presents(t, cfg.TLSConfig); (tc.pair == cert) != bytes.Equal(presented, derOf(t, cert)) {
				t.Errorf("the driver does not present what the child does, %s", tc.pair)
			}
		})
	}
}

// holdsOnly reports whether c checks a server against ca and nothing else.
func holdsOnly(c *tls.Config, ca issuer) bool {
	only := x509.NewCertPool()
	only.AddCert(ca.cert)
	return c != nil && c.RootCAs != nil && c.RootCAs.Equal(only)
}

// presents is the client certificate c sends a server that asks for one, nil
// for none.
func presents(t *testing.T, c *tls.Config) []byte {
	t.Helper()
	if c == nil || len(c.Certificates) == 0 {
		return nil
	}
	return c.Certificates[0].Certificate[0]
}

func derOf(t *testing.T, path string) []byte {
	t.Helper()
	block, _ := pem.Decode(mustRead(t, path))
	if block == nil {
		t.Fatalf("%s holds no PEM", path)
	}
	return block.Bytes
}

// The restore line a dump prints presents the same certificate, by the
// settings that named it, and asks for the same search when it was ssl-home
// that found it: a restore without the certificate the server asked this dump
// for is refused, and one that searches the home of the shell it is pasted
// into presents whatever it finds there.
func TestTheRestoreLineCarriesTheClientCertificate(t *testing.T) {
	dir := t.TempDir()
	cert, key := pairIn(t, dir, "good")
	line := restoreCommand(reqFor(t, "pg.dump", map[string]any{"host": "10.0.0.5", "tls": "verify-ca",
		"ca-file": cert, "cert-file": cert, "key-file": key}), "/backups/app.dump")
	for _, want := range []string{"--cert-file " + cert, "--key-file " + key} {
		if !strings.Contains(line, want) {
			t.Errorf("restore line = %q, want %q in it", line, want)
		}
	}
	line = restoreCommand(reqFor(t, "pg.dump", map[string]any{"host": "10.0.0.5", "ssl-home": true}), "/backups/app.dump")
	if !strings.Contains(line, "--ssl-home") {
		t.Errorf("restore line = %q, want --ssl-home", line)
	}
	line = restoreCommand(reqFor(t, "pg.dump", map[string]any{"host": "127.0.0.1", "cert-file": cert, "key-file": key}).
		WithProfile("prod", plugin.TunnelKube), "/backups/app.dump")
	for _, want := range []string{"--profile prod", "--cert-file " + cert, "--key-file " + key} {
		if !strings.Contains(line, want) {
			t.Errorf("through a forward: restore line = %q, want %q in it", line, want)
		}
	}
}

// The createdb a missing restore target offers connects the way the restore
// did: createdb has no flag for any of it, so the assignments ride the line,
// each one word as a shell reads it.
func TestTheCreatedbLineConnectsTheWayTheRestoreDid(t *testing.T) {
	dir := t.TempDir()
	cert, key := pairIn(t, dir, "good")
	r := reqFor(t, "pg.restore", map[string]any{"database": "prod", "host": "10.0.0.5", "user": "app",
		"tls": "verify-full", "ca-file": cert, "cert-file": cert, "key-file": key, "tls-server-name": "db.internal"})
	hint := createdbHint(r)
	for _, want := range []string{"PGSSLMODE=verify-full", "PGSSLROOTCERT=" + cert, "PGSSLCERT=" + cert, "PGSSLKEY=" + key,
		"PGHOSTADDR=10.0.0.5", "createdb --host=db.internal --port=5432 --username=app prod"} {
		if !strings.Contains(hint, want) {
			t.Errorf("createdb line = %q, want %q in it", hint, want)
		}
	}
	if plain := createdbHint(reqFor(t, "pg.restore", map[string]any{"database": "prod", "host": "10.0.0.5", "user": "app"})); strings.Contains(plain, "PG") {
		t.Errorf("createdb line = %q sets what the restore did not use", plain)
	}
	// With no CA named, verify-full checks this machine's own, which the
	// restore's tool is told by libpq's word for them. Left out of the line,
	// createdb looked for a root certificate under ~/.postgresql instead.
	system := createdbHint(reqFor(t, "pg.restore", map[string]any{"database": "prod", "host": "db.internal", "user": "app",
		"tls": "verify-full"}))
	if !strings.Contains(system, "PGSSLMODE=verify-full PGSSLROOTCERT=system createdb") {
		t.Errorf("createdb line = %q, want this machine's CAs named as the restore's tool has them", system)
	}
}

// A server that wants a client certificate answers a connection without a good
// one with the same FATAL 28000 a rejected password gets, and the reader was
// sent to check a password nothing had looked at. By the server's own words,
// each is named as what it is, with the setting that changes it.
func TestAServerThatWantsAClientCertificateIsNotAPasswordRefused(t *testing.T) {
	required := &pgconn.PgError{Code: "28000", Message: "connection requires a valid client certificate"}
	role := &pgconn.PgError{Code: "28000", Message: `certificate authentication failed for user "app"`}
	dir := t.TempDir()
	cert, key := pairIn(t, dir, "good")

	none := classify(required, reqFor(t, "pg.status", map[string]any{"host": "db.internal"}))
	if none.Code != "pg.tls.client.required" || !strings.Contains(none.Message, "none was presented") ||
		!strings.Contains(none.Hint, "--cert-file and --key-file name the certificate") ||
		strings.Contains(none.Hint, "password") {
		t.Errorf("none presented: %s %q %q", none.Code, none.Message, none.Hint)
	}
	// What a dashboard stops asking a tile for is a credential the server
	// turned down (view.Error.CredentialRefused). A server that wants a
	// certificate nobody presented has refused none, and its code ends in
	// neither `.auth.failed` nor `.denied`.
	if none.CredentialRefused() {
		t.Errorf("%s: no certificate was presented, and nothing was refused", none.Code)
	}
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceTUI: "the cert-file and key-file boxes name the certificate",
		plugin.SurfaceMCP: "the operator's `cert-file` and `key-file` settings name the certificate",
	} {
		got := classify(required, reqFor(t, "pg.status", map[string]any{}).WithSurface(sf))
		if !strings.Contains(got.Hint, want) {
			t.Errorf("%s: hint = %q, want %q", sf, got.Hint, want)
		}
	}
	presented := classify(required, reqFor(t, "pg.status", map[string]any{"cert-file": cert, "key-file": key}))
	if presented.Code != "pg.tls.client.auth.failed" || !strings.Contains(presented.Message, "refused the client certificate "+cert) ||
		!strings.Contains(presented.Hint, "ssl_ca_file") {
		t.Errorf("presented, refused: %s %q %q", presented.Code, presented.Message, presented.Hint)
	}
	if !presented.CredentialRefused() {
		t.Errorf("%s: a certificate the server turned down is a refused credential", presented.Code)
	}
	got := classify(role, reqFor(t, "pg.status", map[string]any{"user": "app"}))
	if got.Code != "pg.tls.client.role.denied" || !strings.Contains(got.Hint, "common name is the role it logs in as") {
		t.Errorf("another role: %s %q", got.Code, got.Hint)
	}
	if !got.CredentialRefused() {
		t.Errorf("%s: a certificate that is not for this role is a refused credential", got.Code)
	}
	alert := errors.New("failed to receive message: remote error: tls: unknown certificate authority")
	if got := classify(alert, reqFor(t, "pg.status", map[string]any{})); got.Code != "pg.tls.client.required" || got.CredentialRefused() {
		t.Errorf("a TLS alert about the certificate with none presented: %s, want pg.tls.client.required, which is not a refusal", got.Code)
	}
	if got := classify(alert, reqFor(t, "pg.status", map[string]any{"cert-file": cert, "key-file": key})); got.Code != "pg.tls.client.auth.failed" {
		t.Errorf("a TLS alert about the certificate presented: %s, want pg.tls.client.auth.failed", got.Code)
	}
	if got := classify(&pgconn.PgError{Code: "28P01", Message: "password authentication failed"},
		reqFor(t, "pg.status", map[string]any{})); got.Code != "pg.auth.failed" {
		t.Errorf("a rejected password: %s, want pg.auth.failed", got.Code)
	}
}

// The children say it in libpq's words, pinned to the C locale (childEnv). The
// stderr here is what psql 18 printed against a postgres:17 asking for client
// certificates, with the files each case describes.
func TestWhatLibpqSaysAboutTheTLSFilesIsNamedAsThat(t *testing.T) {
	r := reqFor(t, "pg.restore", map[string]any{"host": "127.0.0.1", "tls": "verify-ca",
		"ca-file": "/etc/pg/ca.crt", "cert-file": "/etc/pg/client.crt", "key-file": "/etc/pg/client.key"})
	for _, tc := range []struct {
		name, stderr, code, hint string
	}{
		{"a certificate the server says it requires", `psql: error: connection to server at "127.0.0.1", port 55417 failed: FATAL:  connection requires a valid client certificate`,
			"pg.tls.client.auth.failed", "ssl_ca_file"},
		{"a certificate no CA of the server's issued", `psql: error: connection to server at "127.0.0.1", port 55417 failed: SSL error: tlsv1 alert unknown ca`,
			"pg.tls.client.auth.failed", "ssl_ca_file"},
		{"a key others can read", `psql: error: connection to server at "127.0.0.1", port 55417 failed: private key file "/etc/pg/client.key" has group or world access; file must have permissions u=rw (0600) or less if owned by the current user, or permissions u=rw,g=r (0640) or less if owned by root`,
			"pg.tls.client.key.perms", "`chmod 600` on the file that --key-file names"},
		{"a root certificate that is not there", "psql: error: connection to server at \"127.0.0.1\", port 55417 failed: root certificate file \"/etc/pg/ca.crt\" does not exist\nEither provide the file, use the system's trusted roots with sslrootcert=system, or change sslmode to disable server certificate verification.",
			"pg.tls.ca.unreadable", "--ca-file names a file on this machine"},
		{"system, to a libpq that does not know it", "psql: error: connection to server at \"127.0.0.1\", port 55417 failed: root certificate file \"system\" does not exist\nEither provide the file or change sslmode to disable server certificate verification.",
			"pg.tls.ca.system", "older than 16"},
		{"a key that is no key", `psql: error: connection to server at "127.0.0.1", port 55417 failed: could not load private key file "/etc/pg/client.key": unsupported`,
			"pg.tls.pair.invalid", "--key-file wants the PEM private key"},
		{"a CA that did not issue the server's certificate", `psql: error: connection to server at "127.0.0.1", port 55417 failed: SSL error: certificate verify failed`,
			"pg.tls.untrusted", "--ca-file"},
		{"a name the certificate is not for", `psql: error: connection to server at "127.0.0.1", port 55417 failed: server certificate for "pg.test.internal" (and 1 other name) does not match host name "127.0.0.1"`,
			"pg.tls.name", "--tls-server-name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dump := classifyDump(errors.New("exit status 2"), tc.stderr, r)
			restore := classifyRestore(errors.New("exit status 2"), tc.stderr, r, formatPlain, versions{})
			for what, got := range map[string][2]string{"dump": {dump.Code, dump.Hint}, "restore": {restore.Code, restore.Hint}} {
				if got[0] != tc.code || !strings.Contains(got[1], tc.hint) {
					t.Errorf("%s: %s %q, want %s naming %q", what, got[0], got[1], tc.code, tc.hint)
				}
			}
		})
	}
}

// The new settings are the operator's, as every other that names a file or a
// destination is: an agent that could choose a path would be reading files off
// this machine.
func TestTheTLSFileSettingsAreTheOperators(t *testing.T) {
	for _, name := range []string{"cert-file", "key-file", "ssl-home", "tls-server-name", "ca-file"} {
		found := false
		for _, f := range connFields() {
			if f.Name != name {
				continue
			}
			found = true
			if !f.Local || f.Config != name {
				t.Errorf("%s: Local %v, Config %q; want Local and configurable", name, f.Local, f.Config)
			}
		}
		if !found {
			t.Errorf("no %s input", name)
		}
	}
}
