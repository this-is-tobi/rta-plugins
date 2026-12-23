package main

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A tunnelled Qdrant's certificate is commonly signed by a CA nothing on
// this machine already trusts — an operator-generated root, a
// cluster-internal issuer — so this exercises the whole real path: connFields
// resolution, httpClient's TLS setup, and a real HTTPS round trip through
// classify. Not a unit test of crypto/tls's own behaviour.
func TestCAFileTrustsATunneledServersOwnCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"collections":[]},"status":"ok","time":0}`))
	}))
	defer srv.Close()

	caPath := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	// With an https:// url but no ca-file: the server's own certificate is not
	// signed by anything this machine already trusts, so this is a real TLS
	// failure and has to be classified as one.
	_, err := collectionTable(context.Background(), req(t, "qdrant.collection.list", map[string]any{
		"url": srv.URL,
	}))
	if err == nil {
		t.Fatal("a self-signed server was trusted with no ca-file")
	}
	if err.Code != "qdrant.tls.untrusted" {
		t.Fatalf("code = %s, want qdrant.tls.untrusted", err.Code)
	}
	// The way past it is the CA. An http:// url is not one: this server, like
	// any that presents a certificate, refuses plain HTTP on the port, and says
	// so in an answer that is read as the scheme and not as the API's.
	if !strings.Contains(err.Hint, "--ca-file") || strings.Contains(err.Hint, "http://") {
		t.Errorf("hint = %q, want the CA named in --ca-file and no http:// url", err.Hint)
	}
	inTheClear := strings.Replace(srv.URL, "https://", "http://", 1)
	_, plain := collectionTable(context.Background(), req(t, "qdrant.collection.list", map[string]any{
		"url": inTheClear,
	}))
	if plain == nil || plain.Code != "qdrant.tls.expected" {
		t.Fatalf("plain HTTP to a TLS server: %+v, want qdrant.tls.expected", plain)
	}

	// With ca-file naming the server's own certificate: the handshake
	// succeeds and the call goes all the way through to a real answer.
	table, err := collectionTable(context.Background(), req(t, "qdrant.collection.list", map[string]any{
		"url": srv.URL, "ca-file": caPath,
	}))
	if err != nil {
		t.Fatalf("ca-file did not establish trust: %v", err)
	}
	if table.Total != 0 {
		t.Errorf("got %d collections from an empty fake server: %+v", table.Total, table.Rows)
	}
}

// The client built for a ca-file states its TLS floor rather than inheriting
// one. crypto/tls already refuses anything below 1.2 for a client, so the pin
// changes no handshake today — it is there so the config says what it
// accepts, which is what a reader and a gosec G402 pass check, and so this
// client and plugins/keycloak's twin do not disagree about it.
func TestTheClientStatesItsTLSFloor(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	caPath := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caPath, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	client, verr := httpClient(t.Context(), req(t, "qdrant.collection.list", map[string]any{
		"url": "https://127.0.0.1:1", "ca-file": caPath,
	}))
	if verr != nil {
		t.Fatalf("httpClient: %v", verr)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want *http.Transport", client.Transport)
	}
	if got := transport.TLSClientConfig.MinVersion; got != tls.VersionTLS12 {
		t.Errorf("MinVersion = %#x, want %#x (TLS 1.2) — the floor is stated, not inherited", got, tls.VersionTLS12)
	}
}

// Naming a CA or a server name keeps what the default transport gives every
// call: the proxy the host hands the plugin, HTTP/2, and a dial and a
// handshake that give up. A bare http.Transport had none of the three.
func TestANamedCAKeepsTheProxyHTTP2AndTimeouts(t *testing.T) {
	caPath := filepath.Join(t.TempDir(), "ca.pem")
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, values := range map[string]map[string]any{
		"a CA":          {"url": "https://127.0.0.1:1", "ca-file": caPath},
		"a server name": {"url": "https://127.0.0.1:1", "tls-server-name": "qdrant.internal"},
	} {
		client, verr := httpClient(t.Context(), req(t, "qdrant.collection.list", values))
		if verr != nil {
			t.Fatalf("%s: %v", name, verr)
		}
		tr := client.Transport.(*http.Transport)
		if tr.Proxy == nil || !tr.ForceAttemptHTTP2 || tr.TLSHandshakeTimeout == 0 || tr.DialContext == nil {
			t.Errorf("%s: proxy %v, http/2 %v, handshake timeout %v, dialer %v; want the default transport's",
				name, tr.Proxy != nil, tr.ForceAttemptHTTP2, tr.TLSHandshakeTimeout, tr.DialContext != nil)
		}
	}
}

// ca-file is a path read on this machine, not a PEM blob a caller could hand
// over directly — a file that does not hold a certificate at all has to fail
// the same way, before any network call.
func TestCAFileRejectsAPathWithNoCertificate(t *testing.T) {
	notACert := filepath.Join(t.TempDir(), "not-a-cert.pem")
	if err := os.WriteFile(notACert, []byte("this is not PEM data"), 0o600); err != nil {
		t.Fatal(err)
	}
	verr := call(context.Background(), req(t, "qdrant.collection.list", map[string]any{
		"url": "https://127.0.0.1:1", "ca-file": notACert,
	}), http.MethodGet, "/", nil, nil)
	if verr == nil {
		t.Fatal("a ca-file with no certificate in it was accepted")
	}
	if verr.Code != "qdrant.tls.ca.invalid" {
		t.Errorf("code = %s, want qdrant.tls.ca.invalid", verr.Code)
	}
}

// ca-file resolves a leading ~ as every other path a plugin reads does.
// Opened as typed, ~/ca.pem was a path under a directory named ~, and a CA
// sitting in the operator's home was answered as no such file. The server's
// own certificate is its CA here, so a call that verifies proves the file
// was the one read.
func TestTheCAFileResolvesTheHomeDirectory(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"collections":[]},"status":"ok","time":0}`))
	}))
	defer srv.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(home, "ca.pem"), block, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, verr := collectionTable(context.Background(), req(t, "qdrant.collection.list", map[string]any{
		"url": srv.URL, "ca-file": "~/ca.pem",
	})); verr != nil {
		t.Fatalf("a ca-file under ~ did not verify its own server: %s: %s", verr.Code, verr.Message)
	}
}
