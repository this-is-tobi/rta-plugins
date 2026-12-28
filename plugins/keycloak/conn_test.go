package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// reaching is a request whose url is base, for a test that words a failure
// the server at base would end in without one.
func reaching(base string) plugin.Request {
	return plugin.ResolveRequest(Plugin().Capability("keycloak.overview"),
		plugin.Inputs{Caller: map[string]any{"url": base}}, false, false).WithSurface(plugin.SurfaceCLI)
}

// tokenFor connects as a call does, with what the operator trusted for the
// server on first use, and returns the refusal, or nil when a token came.
func tokenFor(t *testing.T, values map[string]any, trusted ...[]byte) *view.Error {
	t.Helper()
	values["client-secret"] = "s3cret-value"
	_, verr := connect(context.Background(), req(t, "keycloak.overview", values).
		WithSurface(plugin.SurfaceCLI).WithTrusted(trusted))
	return verr
}

// authority is a CA made for one test, and the file ca-file names it by.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	file string
}

func newAuthority(t *testing.T, notAfter time.Time) authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: notAfter.Add(-48 * time.Hour), NotAfter: notAfter,
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return authority{cert: cert, key: key, file: file}
}

// serve is a token endpoint over TLS on 127.0.0.1 with a certificate from a,
// for name, good until notAfter.
func (a authority) serve(t *testing.T, name string, notAfter time.Time) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: name},
		NotBefore: notAfter.Add(-2 * time.Hour), NotAfter: notAfter,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if ip := stdnet.ParseIP(name); ip != nil {
		tmpl.IPAddresses = []stdnet.IP{ip}
	} else {
		tmpl.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.cert, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"t"}`)
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL
}

// Each failure a dial or a handshake can end in is its own answer, with the
// setting it is about marked.
func TestAFailedConnectionSaysWhichFailureItWas(t *testing.T) {
	later := time.Now().Add(time.Hour)
	ca, other := newAuthority(t, later), newAuthority(t, later)
	stale := newAuthority(t, time.Now().Add(-time.Hour))
	good := ca.serve(t, "127.0.0.1", later)
	named := ca.serve(t, "sso.internal", later)
	expired := ca.serve(t, "127.0.0.1", time.Now().Add(-time.Minute))
	signedByStale := stale.serve(t, "127.0.0.1", later)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"t"}`)
	}))
	t.Cleanup(plain.Close)

	for _, tc := range []struct {
		name        string
		values      map[string]any
		code, input string
		says        string
	}{
		{"nothing listening", map[string]any{"url": "http://127.0.0.1:1"},
			"keycloak.conn.refused", "", "Keycloak listens on 8080 for HTTP and 8443 for HTTPS"},
		{"a server that wants TLS", map[string]any{"url": strings.Replace(good, "https://", "http://", 1)},
			"keycloak.tls.expected", "", "--url names the scheme"},
		{"a plain server spoken to over TLS", map[string]any{"url": strings.Replace(plain.URL, "http://", "https://", 1)},
			"keycloak.tls.unexpected", "", "the one Keycloak serves HTTPS on"},
		{"no CA named", map[string]any{"url": good},
			"keycloak.tls.untrusted", "", "--ca-file"},
		{"a CA that does not match", map[string]any{"url": good, "ca-file": other.file},
			"keycloak.tls.untrusted", "ca-file", "another CA issued it"},
		{"a certificate for another name", map[string]any{"url": named, "ca-file": ca.file},
			"keycloak.tls.name", "", "--tls-server-name"},
		{"an expired certificate", map[string]any{"url": expired, "ca-file": ca.file},
			"keycloak.tls.rejected", "", "its dates"},
		{"an expired CA", map[string]any{"url": signedByStale, "ca-file": stale.file},
			"keycloak.tls.ca.expired", "ca-file", "export the one in use"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verr := tokenFor(t, tc.values)
			if verr == nil {
				t.Fatal("connected")
			}
			if verr.Code != tc.code || verr.Input != tc.input || !strings.Contains(verr.Message+" "+verr.Hint, tc.says) {
				t.Errorf("%s [%s]: %s — %s\nwant %s [%s] saying %q",
					verr.Code, verr.Input, verr.Message, verr.Hint, tc.code, tc.input, tc.says)
			}
		})
	}
}

// A name nothing resolves is url's to correct only when the resolver said the
// url's own host does not exist.
func TestANameThatDoesNotExistMarksTheURL(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   *stdnet.DNSError
		input string
	}{
		{"the url's host", &stdnet.DNSError{Err: "no such host", Name: "sso.internal", IsNotFound: true}, "url"},
		{"a resolver that failed", &stdnet.DNSError{Err: "server misbehaving", Name: "sso.internal"}, ""},
		{"a proxy's name", &stdnet.DNSError{Err: "no such host", Name: "proxy.corp", IsNotFound: true}, ""},
	} {
		s := &session{req: reaching("http://sso.internal:8080"), base: "http://sso.internal:8080"}
		verr := s.classifyTransport(&url.Error{Op: "Post", URL: s.base,
			Err: &stdnet.OpError{Op: "dial", Net: "tcp", Err: tc.err}})
		if verr.Code != "keycloak.host.unknown" || verr.Input != tc.input {
			t.Errorf("%s: %s [%s], want keycloak.host.unknown [%s]", tc.name, verr.Code, verr.Input, tc.input)
		}
	}
}

// A user, a password, a query or a fragment in url is refused before anything
// is sent, and the refusal repeats none of it: url is the setting every
// refusal and record names.
func TestAURLHoldingACredentialIsRefusedAndNotRepeated(t *testing.T) {
	held := strings.Repeat("hunter2", 3)
	for _, raw := range []string{
		"http://admin:" + held + "@127.0.0.1:1",
		"ftp://admin:" + held + "@127.0.0.1:1",
		"http://127.0.0.1:1/?token=" + held,
		"http://127.0.0.1:1/#" + held,
		"http://admin:" + held + "/x@127.0.0.1:1",
	} {
		verr := tokenFor(t, map[string]any{"url": raw})
		if verr == nil || verr.Code != "keycloak.url.invalid" || verr.Input != "url" {
			t.Errorf("%q: %v, want keycloak.url.invalid", raw, verr)
			continue
		}
		if strings.Contains(verr.Message+" "+verr.Hint, held) {
			t.Errorf("the refusal repeats the credential: %s — %s", verr.Message, verr.Hint)
		}
	}
}

// heard is a server that answers with handle and records each request as
// method and path.
func heard(t *testing.T, handle func(w http.ResponseWriter, r *http.Request) bool) (string, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if handle(w, r) {
			return
		}
		if strings.HasSuffix(r.URL.Path, "/token") {
			_, _ = io.WriteString(w, `{"access_token":"t"}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

// The token request carries the client secret in its body, and no redirect of
// it is followed, one to the same address included: a 307 or a 308 would send
// the secret again to a path the server chose.
func TestTheTokenRequestIsNeverRedirected(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		base, asked := heard(t, func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/elsewhere" {
				return false
			}
			http.Redirect(w, r, "/elsewhere", status)
			return true
		})
		verr := tokenFor(t, map[string]any{"url": base})
		if verr == nil || verr.Code != "keycloak.redirect.refused" {
			t.Errorf("a %d: %v, want keycloak.redirect.refused", status, verr)
			continue
		}
		// It points at the address that was asked, so the address says nothing: what
		// was redirected does, and why it is not sent on where a read is.
		if !strings.Contains(verr.Message, "answered this POST with a redirect within its own address") ||
			!strings.Contains(verr.Hint, "can be a credential") {
			t.Errorf("a %d: %q does not say what was redirected", status, verr.Message)
		}
		if got := asked(); len(got) != 1 {
			t.Errorf("a %d: %v was asked, want the token request alone", status, got)
		}
	}
}

// An Admin API read follows a redirect within the address url names, as a
// proxy that adds a trailing slash sends one, and none away from it.
func TestAnAdminReadFollowsARedirectWithinItsAddressOnly(t *testing.T) {
	away, strangers := heard(t, func(http.ResponseWriter, *http.Request) bool { return false })
	base, asked := heard(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/admin/realms/master/clients":
			http.Redirect(w, r, "/admin/realms/master/clients/", http.StatusMovedPermanently)
		case "/admin/realms/master/roles":
			http.Redirect(w, r, away+r.URL.Path, http.StatusTemporaryRedirect)
		default:
			return false
		}
		return true
	})
	s, verr := connect(context.Background(), req(t, "keycloak.overview",
		map[string]any{"url": base, "client-secret": "s3cret-value"}))
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := s.get(context.Background(), "clients", nil, nil); verr != nil {
		t.Errorf("a redirect within the address was refused: %v", verr)
	}
	verr = s.get(context.Background(), "roles", nil, nil)
	if verr == nil || verr.Code != "keycloak.redirect.refused" || !strings.Contains(verr.Hint, "frontend URL") {
		t.Errorf("a redirect away: %v, want keycloak.redirect.refused naming what sends one", verr)
	}
	if got := strangers(); len(got) != 0 {
		t.Errorf("%v reached another address, the token with it (asked at home: %v)", got, asked())
	}
}

// A certificate nothing vouches for is handed to the host to be trusted on
// first use, and once trusted the server is reached with it; a CA the operator
// named stays the only judge.
func TestAServersCertificateCanBeTrustedOnFirstUse(t *testing.T) {
	later := time.Now().Add(time.Hour)
	ca := newAuthority(t, later)
	server := ca.serve(t, "127.0.0.1", later)

	verr := tokenFor(t, map[string]any{"url": server})
	if verr == nil || len(verr.Presented) == 0 {
		t.Fatalf("%v, want a refusal carrying what the server presented", verr)
	}
	if again := tokenFor(t, map[string]any{"url": server}, verr.Presented...); again != nil {
		t.Errorf("the trusted certificate was refused: %v", again)
	}
	named := tokenFor(t, map[string]any{"url": server, "ca-file": newAuthority(t, later).file}, verr.Presented...)
	if named == nil || named.Code != "keycloak.tls.untrusted" || len(named.Presented) != 0 {
		t.Errorf("beside a CA that does not vouch for it: %v, want it refused and nothing to trust", named)
	}
}

// One plugin process serves every profile, so a client kept past its call
// would carry the next profile's request on the last one's connections.
func TestEveryCallHasAClientOfItsOwn(t *testing.T) {
	r := req(t, "keycloak.overview", map[string]any{"client-secret": "s3cret-value"})
	first, verr := newSession(r)
	if verr != nil {
		t.Fatal(verr)
	}
	second, verr := newSession(r)
	if verr != nil {
		t.Fatal(verr)
	}
	if first.http == second.http || first.http.Transport == second.http.Transport {
		t.Error("two calls share a client")
	}
}

// What Keycloak asks of a connection that Service does not know: the settings
// are its own and the Service's, and every one the operator's.
func TestTheConnectionIsTheOperatorsOnEveryCapability(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		for _, name := range []string{"url", "ca-file", "tls-server-name", "realm", "auth-realm", "client-id", "client-secret"} {
			found := false
			for _, f := range c.Inputs {
				if f.Name == name {
					found = true
					if !f.Local {
						t.Errorf("%s: %s can be named by an agent", c.ID, name)
					}
				}
			}
			if !found {
				t.Errorf("%s declares no %s", c.ID, name)
			}
		}
	}
}
