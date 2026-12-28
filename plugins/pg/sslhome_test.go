package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A root certificate ssl-home found is held to the rules a named one is, and
// its refusals name the setting that put it there: beside prefer a CA verifies
// nothing in pgx and everything in libpq's children, which retry in plaintext
// when it fails, so it is refused there as an explicit one is; and a file that
// cannot be read is the home directory's to fix, not ca-file's, which
// names nothing.
func TestARootCertificateSSLHomeFoundIsHeldToTheSameRulesAndNamesSSLHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".postgresql")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "root.crt")
	if err := os.WriteFile(root, mustRead(t, testCA(t)), 0o644); err != nil {
		t.Fatal(err)
	}

	prefer := checkTransport(reqFor(t, "pg.status", map[string]any{"tls": "prefer", "ssl-home": true}))
	if prefer == nil || prefer.Code != "pg.tls.ca.unused" ||
		!strings.Contains(prefer.Message, "--ssl-home found the CA "+root+", and --tls prefer checks no certificate") ||
		!strings.Contains(prefer.Hint, "or drop --ssl-home, which stops the file being read, and name the client pair with --cert-file and --key-file") {
		t.Errorf("prefer beside a found CA: %v, want pg.tls.ca.unused naming --ssl-home, the file and the way out", prefer)
	}
	if named := checkTransport(reqFor(t, "pg.status", map[string]any{"tls": "prefer", "ca-file": root})); named == nil ||
		!strings.Contains(named.Message, "--ca-file names a CA, and") || strings.Contains(named.Hint, "ssl-home") {
		t.Errorf("prefer beside a named CA: %v, want the setting that named it and no ssl-home", named)
	}
	if got := checkTransport(reqFor(t, "pg.status", map[string]any{"tls": "verify-ca", "ssl-home": true})); got != nil {
		t.Errorf("verify-ca with the CA found under the home directory was refused: %s: %s", got.Code, got.Message)
	}

	if err := os.WriteFile(root, []byte("not a certificate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	invalid := checkTransport(reqFor(t, "pg.status", map[string]any{"tls": "verify-ca", "ssl-home": true}))
	if invalid == nil || invalid.Code != "pg.tls.ca.invalid" || !strings.Contains(invalid.Hint, "--ssl-home") ||
		strings.Contains(invalid.Hint, "--ca-file") || invalid.Input != "" {
		t.Errorf("a found file that is no CA: %v, want pg.tls.ca.invalid naming --ssl-home", invalid)
	}
}

// A HOME that names no directory from the root is no home: `.postgresql` would then be
// one of the working directory, and the CA in it that of whoever wrote the repository a
// command is run in.
func TestSSLHomeTakesNoFileOfTheWorkingDirectory(t *testing.T) {
	work := t.TempDir()
	dir := filepath.Join(work, ".postgresql")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "root.crt"), mustRead(t, testCA(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	pairIn(t, dir, "postgresql")
	t.Chdir(work)
	for _, home := range []string{".", "./", "work/.."} {
		t.Setenv("HOME", home)
		got := transportOf(reqFor(t, "pg.status", map[string]any{"tls": "verify-ca", "ssl-home": true}))
		if got.rootCert != "" || got.clientCert != "" || got.clientKey != "" {
			t.Errorf("with HOME=%s ssl-home took %q, %q and %q, want none", home, got.rootCert, got.clientCert, got.clientKey)
		}
	}
	t.Setenv("HOME", work)
	if got := transportOf(reqFor(t, "pg.status", map[string]any{"tls": "verify-ca", "ssl-home": true})); got.rootCert == "" || got.clientCert == "" {
		t.Errorf("with HOME=%s ssl-home took %q and %q, want the files there", work, got.rootCert, got.clientCert)
	}
}

// A certificate the server did not accept is named by its file where ssl-home found
// it: cert-file, which names nothing, holds nothing to change.
func TestARefusedClientCertificateIsNamedAsWhatNamedIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".postgresql")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cert, key := pairIn(t, dir, "postgresql")
	alert := errors.New("failed to receive message: remote error: tls: expired certificate")
	for _, tc := range []struct {
		name, message, input string
		values               map[string]any
	}{
		{"one a setting names", " refused the client certificate in --cert-file: expired certificate", "cert-file",
			map[string]any{"cert-file": cert, "key-file": key}},
		{"one ssl-home found", " refused the client certificate in " + cert + ", which --ssl-home found: expired certificate", "",
			map[string]any{"ssl-home": true}},
	} {
		tc.values["tls"] = "require"
		got := classify(alert, reqFor(t, "pg.status", tc.values))
		if got.Code != "pg.tls.client.auth.failed" || !strings.HasSuffix(got.Message, tc.message) || got.Input != tc.input {
			t.Errorf("%s: %s on %q saying %q, want pg.tls.client.auth.failed on %q ending %q", tc.name, got.Code, got.Input, got.Message, tc.input, tc.message)
		}
	}
}
