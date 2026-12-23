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
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// authority is a CA made for one test, and the file ca-file names it by.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	file string
}

func newAuthority(t *testing.T) *authority { return authorityUntil(t, time.Now().Add(time.Hour)) }

func authorityUntil(t *testing.T, notAfter time.Time) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: notAfter.Add(-2 * time.Hour), NotAfter: notAfter,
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
	return &authority{cert: cert, key: key, file: file}
}

// issue is a certificate from a for names, an IP address among them read as
// one, good until notAfter.
func (a *authority) issue(t *testing.T, notAfter time.Time, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: names[0]},
		NotBefore: notAfter.Add(-2 * time.Hour), NotAfter: notAfter, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
			continue
		}
		tmpl.DNSNames = append(tmpl.DNSNames, name)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.cert, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// serveTLS is an HTTPS server on 127.0.0.1 presenting cert, whose refused
// handshakes are ones these tests mean and nothing prints.
func serveTLS(t *testing.T, cert tls.Certificate, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// reach runs id as the host does: in's values resolved over the declared
// defaults, the tunnel in names opened, and trusted what the operator trusted
// for the server on first use.
func reach(t *testing.T, id string, in plugin.Inputs, trusted ...[]byte) (view.View, *view.Error) {
	t.Helper()
	v, err := declared(t, id).Run(context.Background(), request(t, id, in, trusted...))
	if err == nil {
		return v, nil
	}
	verr, ok := err.(*view.Error)
	if !ok {
		t.Fatalf("%s: %v is no coded refusal", id, err)
	}
	return v, verr
}

func request(t *testing.T, id string, in plugin.Inputs, trusted ...[]byte) plugin.Request {
	t.Helper()
	return plugin.ResolveRequest(declared(t, id), in, false, false).WithSurface(plugin.SurfaceCLI).WithTrusted(trusted)
}

func declared(t *testing.T, id string) plugin.Capability {
	t.Helper()
	c := Plugin().Capability(id)
	if c.Run == nil {
		t.Fatalf("no capability %s", id)
	}
	return c
}

// forwarded is values reached through a kube: forward on a profile's
// connection.
func forwarded(values map[string]any) plugin.Inputs {
	return plugin.Inputs{Profile: values, ProfileName: "lab", Tunnel: plugin.TunnelKube, Coordinate: "kube:lab/openstack/svc/keystone:5000"}
}

func code(verr *view.Error) string {
	if verr == nil {
		return ""
	}
	return verr.Code
}

// told is a refusal as a test reports it: its code, the input it marks, its
// message and its hint.
func told(verr *view.Error) string {
	if verr == nil {
		return "no refusal"
	}
	return verr.Code + " [" + verr.Input + "]: " + verr.Message + " — " + verr.Hint
}

// Which cloud a call authenticates against, how its server is checked and what
// is sent to it are the operator's on every capability: an agent that could
// name any of them would choose where the credential goes.
func TestTheConnectionIsTheOperatorsOnEveryCapability(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		for _, name := range []string{"url", "ca-file", "tls-server-name", "region", "interface", "application-credential-id",
			"application-credential-secret", "username", "password", "user-domain", "project", "project-domain"} {
			found := false
			for _, f := range c.Inputs {
				if f.Name != name {
					continue
				}
				found = true
				if !f.Local {
					t.Errorf("%s: %s can be named by an agent", c.ID, name)
				}
			}
			if !found {
				t.Errorf("%s declares no %s", c.ID, name)
			}
		}
	}
}

// A configuration written when Keystone's address was auth-url is told what
// reads it now.
func TestAConfigurationWithTheOldSettingIsToldTheNewOne(t *testing.T) {
	p := Plugin()
	if got := p.Renamed["auth-url"]; got != "url" {
		t.Errorf("auth-url is said to be %q now, want url", got)
	}
	for _, c := range p.Capabilities {
		for _, f := range c.Inputs {
			if f.Name == "auth-url" || f.Config == "auth-url" {
				t.Errorf("%s still reads auth-url", c.ID)
			}
		}
	}
}

// The failures a dial or a handshake can end in, as both tests below meet
// them, and the code each is answered with.
var failures = []struct {
	name string
	err  error
	code string
	says string
}{
	{"no route to the host", dial(syscall.ENETUNREACH), "openstack.conn.unreachable", "VPN"},
	{"nothing listening", dial(syscall.ECONNREFUSED), "openstack.conn.refused", "nothing is listening"},
	{"a revoked certificate", sdktest.SystemVerdict("cloud.internal", sdktest.VerdictRevoked), "openstack.tls.rejected", "certificate is revoked"},
	{"a certificate for another name", &tls.CertificateVerificationError{Err: x509.HostnameError{
		Certificate: &x509.Certificate{DNSNames: []string{"other.internal"}}, Host: "cloud.internal"}}, "openstack.tls.name", "other.internal"},
	{"an unknown issuer", &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, "openstack.tls.untrusted", "nothing here trusts"},
	{"a name that does not exist", lookup("cloud.internal", true), "openstack.host.unknown", "cloud.internal"},
	{"a resolver that failed", lookup("cloud.internal", false), "openstack.host.unknown", "cloud.internal"},
	{"the proxy's name", lookup("proxy.corp", true), "openstack.host.unknown", "proxy.corp"},
	{"no answer in time", context.DeadlineExceeded, "openstack.timeout", "did not answer in time"},
	{"a read that timed out", &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}, "openstack.timeout", "did not answer in time"},
	{"anything else", io.ErrUnexpectedEOF, "openstack.conn.failed", "unexpected EOF"},
}

func dial(errno syscall.Errno) error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}
}

func lookup(name string, notFound bool) error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: name, IsNotFound: notFound}}
}

// failing is a refusal of a call to at that ended in err, with Keystone at
// https://cloud.internal:5000.
func failing(t *testing.T, at string, err error) *view.Error {
	t.Helper()
	s, verr := prepare(request(t, "openstack.overview", plugin.Inputs{Caller: map[string]any{"url": "https://cloud.internal:5000/v3"}}))
	if verr != nil {
		t.Fatal(told(verr))
	}
	u, perr := url.Parse(at)
	if perr != nil {
		t.Fatal(perr)
	}
	return s.refused(u, &url.Error{Op: "Get", URL: at, Err: err})
}

// Each failure to reach Keystone is its own answer, and one that says its host
// does not exist marks the setting that names it: a VPN that is down is no
// port nothing listens on, a revoked certificate is no unknown issuer, and
// none of them is Go's own words under conn.failed.
func TestAFailureToReachKeystoneSaysWhichItWas(t *testing.T) {
	sdktest.VerifierSystem(t, "darwin")
	for _, tc := range failures {
		input := ""
		if tc.name == "a name that does not exist" {
			input = "url"
		}
		got := failing(t, "https://cloud.internal:5000/v3/auth/tokens", tc.err)
		if got.Code != tc.code || got.Input != input || !strings.Contains(got.Message+" "+got.Hint, tc.says) {
			t.Errorf("%s: %s, want %s marking %q and saying %q", tc.name, told(got), tc.code, input, tc.says)
		}
	}
}

// The same failures at a service the catalog names are said of that service.
// No setting holds its address, so none is marked, and what a hint offers is
// the settings that choose among the catalog's; and what it presented is never
// handed to the host, which would keep it as Keystone's.
func TestAFailureToReachAServiceIsSaidOfTheService(t *testing.T) {
	sdktest.VerifierSystem(t, "darwin")
	for _, tc := range failures {
		got := failing(t, "https://nova.internal:8774/v2.1/servers", tc.err)
		if got.Code != tc.code || got.Input != "" || len(got.Presented) != 0 || !strings.Contains(got.Message+" "+got.Hint, tc.says) {
			t.Errorf("%s: %s, want %s marking nothing and saying %q", tc.name, told(got), tc.code, tc.says)
		}
		if !strings.Contains(got.Hint, "--interface") || strings.Contains(got.Hint, "--url") {
			t.Errorf("%s: %q, want a hint naming --interface and not --url", tc.name, got.Hint)
		}
		if !strings.HasPrefix(tc.code, "openstack.host.") && !strings.Contains(got.Message, "nova.internal:8774") {
			t.Errorf("%s: %q does not name the service", tc.name, got.Message)
		}
	}
	for _, tc := range []struct {
		name string
		err  error
		says string
	}{
		{"a proxy that is down", &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(10, 0, 0, 9), Port: 3128},
			Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, "10.0.0.9:3128"},
		{"a proxy's certificate", &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, "proxyconnect"},
	} {
		got := failing(t, "https://nova.internal:8774/v2.1/servers", &net.OpError{Op: "proxyconnect", Net: "tcp", Err: tc.err})
		if got.Code != "openstack.conn.failed" || !strings.Contains(got.Message, tc.says) || len(got.Presented) != 0 ||
			!strings.Contains(got.Hint, "the proxy HTTPS_PROXY names") || !strings.Contains(got.Hint, "NO_PROXY naming nova.internal ") {
			t.Errorf("%s: %s, want openstack.conn.failed saying %q and the way round the proxy", tc.name, told(got), tc.says)
		}
	}
	plain := failing(t, "http://nova.internal:8774/v2.1/servers", &net.OpError{Op: "proxyconnect", Net: "tcp", Err: dial(syscall.ECONNREFUSED)})
	if !strings.Contains(plain.Hint, "the proxy HTTP_PROXY names") {
		t.Errorf("a proxy on the way to a service in the clear: %s, want HTTP_PROXY named", told(plain))
	}
}

// cloudServing is a Keystone presenting cert, or answering in the clear with a
// nil one, whose catalog has one service, compute, at compute's address when
// it is asked.
func cloudServing(t *testing.T, cert *tls.Certificate, compute func() string) *httptest.Server {
	t.Helper()
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/compute/servers/detail" {
			answerServers(w, r)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v3/auth/tokens" {
			t.Errorf("Keystone was asked %s %s", r.Method, r.URL.Path)
		}
		answerToken(w, compute())
	}
	if cert != nil {
		return serveTLS(t, *cert, handler)
	}
	srv := httptest.NewServer(http.HandlerFunc(handler))
	t.Cleanup(srv.Close)
	return srv
}

func answerToken(w http.ResponseWriter, compute string) {
	w.Header().Set("X-Subject-Token", fakeToken)
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{"token":{"project":{"name":"demo"},"catalog":[
		{"type":"compute","endpoints":[{"interface":"public","region_id":"RegionOne","url":"` + compute + `"}]}]}}`))
}

func answerServers(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Auth-Token") != fakeToken {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_, _ = w.Write([]byte(`{"servers":[]}`))
}

// unreached is a service no request may arrive at.
func unreached(t *testing.T) http.HandlerFunc {
	return func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("%s was asked, with X-Auth-Token %q", r.URL.Path, r.Header.Get("X-Auth-Token"))
	}
}

func at(u string) func() string { return func() string { return u } }

// credentials is m with an application credential to authenticate with.
func credentials(m map[string]any) map[string]any {
	m["application-credential-id"], m["application-credential-secret"] = "ac", "s3cret"
	return m
}

// Through a forward the server's certificate is for the name it answers as and
// never for 127.0.0.1: the refusal names the setting that holds that name, and
// no credential is sent before it is given.
func TestKeystoneIsReachedThroughAForward(t *testing.T) {
	ca := newAuthority(t)
	soon := time.Now().Add(time.Hour)
	nova := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), answerServers)
	issued := 0
	cert := ca.issue(t, soon, "keystone.internal")
	keystone := cloudServing(t, &cert, func() string { issued++; return nova.URL })
	in := forwarded(credentials(map[string]any{"url": keystone.URL, "ca-file": ca.file}))

	_, verr := reach(t, "openstack.server.list", in)
	if code(verr) != "openstack.tls.forward" || !strings.Contains(verr.Hint, "--tls-server-name") || issued != 0 {
		t.Fatalf("%s after %d tokens, want openstack.tls.forward naming --tls-server-name before any", told(verr), issued)
	}
	in.Profile["tls-server-name"] = "keystone.internal"
	if _, verr = reach(t, "openstack.server.list", in); verr != nil || issued != 1 {
		t.Errorf("the name the certificate is for: %s after %d tokens", told(verr), issued)
	}
}

// An address that sends Keystone's calls on, to https as the front of a cloud
// does or to another host, is refused with the url to give instead: one that
// issues a token when it is typed as it is written, so with the path Keystone
// is at now, which is not always the one it was asked at.
func TestTheURLARedirectIsRefusedWithReachesKeystone(t *testing.T) {
	ca, soon := newAuthority(t), time.Now().Add(time.Hour)
	nova := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), answerServers)
	var at string
	keystone := serveTLS(t, ca.issue(t, soon, "127.0.0.1", "localhost"), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != at+"/v3/auth/tokens" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answerToken(w, nova.URL)
	})
	for name, to := range map[string]string{"https": keystone.URL, "another host": strings.Replace(keystone.URL, "127.0.0.1", "localhost", 1)} {
		for _, path := range []struct{ asked, now string }{{"/identity", "/identity"}, {"", "/identity"}, {"/identity", ""}, {"/old/identity", "/identity"}} {
			at = path.now
			front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, to+path.now+strings.TrimPrefix(r.URL.RequestURI(), path.asked), http.StatusPermanentRedirect)
			}))
			t.Cleanup(front.Close)
			in := credentials(map[string]any{"url": front.URL + path.asked, "ca-file": ca.file})
			_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: in})
			if code(verr) != "openstack.redirect.refused" || strings.Contains(verr.Hint, "OS_AUTH_URL") {
				t.Errorf("%s, from %q to %q: %s, want openstack.redirect.refused with the url alone", name, path.asked, path.now, told(verr))
				continue
			}
			_, rest, _ := strings.Cut(verr.Hint, "--url ")
			in["url"] = strings.TrimRight(strings.Fields(rest + " none")[0], ";")
			if _, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: in}); verr != nil {
				t.Errorf("%s, from %q to %q: --url %s, as the hint said: %s", name, path.asked, path.now, in["url"], told(verr))
			}
		}
	}
}

// A cloud behind one address may send only its services on, to https or to
// another host. Keystone answered at url and issued the token, so url is right:
// given the address its services moved to, it would be sent the credential next,
// and the catalog would name the old one still. What is said is that the
// catalog's address is the one that moved.
func TestAServiceSentOnFromKeystonesAddressIsTheCatalogsToCorrect(t *testing.T) {
	var cloud *httptest.Server
	var to string
	cloud = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/identity/v3/auth/tokens" {
			answerToken(w, cloud.URL+"/compute")
			return
		}
		http.Redirect(w, r, to+r.URL.RequestURI(), http.StatusPermanentRedirect)
	}))
	t.Cleanup(cloud.Close)
	for _, to = range []string{strings.Replace(cloud.URL, "http://", "https://", 1), "https://nova.internal"} {
		_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": cloud.URL + "/identity"})})
		if code(verr) != "openstack.redirect.refused" || !strings.Contains(verr.Message, to) || strings.Contains(verr.Hint, "--url") ||
			!strings.Contains(verr.Hint, "--interface") {
			t.Errorf("%s, want openstack.redirect.refused naming %s, and a hint naming --interface and not --url", told(verr), to)
		}
	}
}

// A redirect to a path that is not Keystone's, as to a page that signs
// somebody in, says nothing of where Keystone is. Its host is named and no url
// is offered as the one that works; and the address, which holds what that
// page was handed, is not repeated.
func TestARedirectAwayFromKeystoneOffersNoURL(t *testing.T) {
	var to string
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) }))
	t.Cleanup(front.Close)
	for name, at := range map[string]string{"another host": "https://sso.internal", "https": strings.Replace(front.URL, "http://", "https://", 1)} {
		to = at + "/login?state=hunter2"
		_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": front.URL + "/v3"})})
		if code(verr) != "openstack.redirect.refused" || !strings.Contains(verr.Message, at) || !strings.Contains(verr.Hint, "--url is Keystone's v3 address") ||
			strings.Contains(verr.Hint, "directly") || strings.Contains(verr.Hint, at) || strings.Contains(told(verr), "hunter2") {
			t.Errorf("%s: %s, want openstack.redirect.refused naming %s and offering no url", name, told(verr), at)
		}
	}
	to = strings.Replace(front.URL, "http://", "https://", 1) + "/login?state=hunter2"
	_, verr := reach(t, "openstack.server.list", forwarded(credentials(map[string]any{"url": front.URL})))
	if code(verr) != "openstack.redirect.refused" || !strings.Contains(verr.Hint, "tunnel-tls: true") || strings.Contains(verr.Hint, "--url") {
		t.Errorf("to https through a forward: %s, want openstack.redirect.refused naming tunnel-tls and not --url", told(verr))
	}
}

// Go says a redirect or a header it could not parse in words that quote it, and
// any other failure with the address of the request that failed; and the
// catalog's own addresses are Keystone's to write. None is repeated: whatever a
// server put in an address, a credential among it, is not for a refusal to
// print.
func TestAnAddressAServerGaveIsNeverRepeated(t *testing.T) {
	const broken, garbled = "https://ann:hunter2@nova.internal:9x/", "https://nova.internal/?sig=hunter2\x01"
	answers := func(location string, status int) *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/dropped" {
				panic(http.ErrAbortHandler)
			}
			if location != "" {
				w.Header().Set("Location", location)
			}
			w.WriteHeader(status)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	signedIn := func(u string) string { return strings.Replace(u, "://", "://hunter2@", 1) }
	keystone, dropping := answers(broken, http.StatusPermanentRedirect), answers("/dropped?sig=hunter2", http.StatusPermanentRedirect)
	nova, empty := answers(broken, http.StatusFound), answers("", http.StatusNotFound)
	garbling := answers(garbled, http.StatusFound)
	for _, tc := range []struct{ name, url, compute, code, says string }{
		{"Keystone sends no address", keystone.URL, "", "openstack.redirect.refused", strings.TrimPrefix(keystone.URL, "http://")},
		{"Keystone drops the call it sent on", dropping.URL, "", "openstack.conn.failed", strings.TrimPrefix(dropping.URL, "http://")},
		{"Keystone sends no header", garbling.URL, "", "openstack.response.malformed", strings.TrimPrefix(garbling.URL, "http://")},
		{"a service sends no address", "", nova.URL, "openstack.redirect.refused", strings.TrimPrefix(nova.URL, "http://")},
		{"a service sends no header", "", garbling.URL, "openstack.response.malformed", strings.TrimPrefix(garbling.URL, "http://")},
		{"a service has nothing there", "", signedIn(empty.URL), "openstack.notfound", strings.TrimPrefix(empty.URL, "http://")},
		{"the catalog names another scheme", "", "ftp://ann:hunter2@nova.internal/", "openstack.endpoint.invalid", "compute"},
		{"the catalog names no address", "", broken, "openstack.endpoint.invalid", "compute"},
	} {
		if tc.url == "" {
			tc.url = cloudServing(t, nil, at(tc.compute)).URL
		}
		_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": tc.url})})
		if code(verr) != tc.code || !strings.Contains(verr.Message, tc.says) {
			t.Errorf("%s: %s, want %s naming %s", tc.name, told(verr), tc.code, tc.says)
		}
		if strings.Contains(told(verr), "hunter2") {
			t.Errorf("%s: the refusal repeats the address: %s", tc.name, told(verr))
		}
	}
}

// A Keystone asked in the clear on a port that speaks TLS says so in a 400,
// which is no fault of the credentials: what it wants is an https:// url, or
// the profile's word that the far end of its forward speaks TLS.
func TestAKeystoneThatSpeaksOnlyTLSIsSaidToBeOne(t *testing.T) {
	srv := serveTLS(t, newAuthority(t).issue(t, time.Now().Add(time.Hour), "keystone.internal"), unreached(t))
	at := strings.Replace(srv.URL, "https://", "http://", 1)
	for _, tc := range []struct {
		name string
		in   plugin.Inputs
		says string
	}{
		{"directly", plugin.Inputs{Caller: credentials(map[string]any{"url": at})}, "an https:// URL"},
		{"through a forward", forwarded(credentials(map[string]any{"url": at})), "tunnel-tls: true"},
	} {
		if _, verr := reach(t, "openstack.server.list", tc.in); code(verr) != "openstack.tls.expected" || !strings.Contains(verr.Hint, tc.says) {
			t.Errorf("%s: %s, want openstack.tls.expected saying %q", tc.name, told(verr), tc.says)
		}
	}
}

// An https:// proxy presents a certificate of its own before Keystone's is
// seen. One that does not verify is said to be the proxy's, with ways past it
// that work, and never handed to the host: kept as Keystone's, it would vouch
// for the proxy when it answers as Keystone, and be sent the credential. Beside
// an http:// url it is the one certificate the call meets, and the CA in
// ca-file is what vouches for it, as for every service: named, it is where a
// proxy's own CA goes, and this machine's trust store, which it stands in for,
// is not.
func TestAProxysCertificateIsNeverTakenForKeystones(t *testing.T) {
	ca, soon := newAuthority(t), time.Now().Add(time.Hour)
	good, strange := ca.issue(t, soon, "127.0.0.1"), newAuthority(t).issue(t, soon, "127.0.0.1")
	const plain, secure = "http://cloud.internal/identity", "https://cloud.internal/identity"
	for _, tc := range []struct {
		name, url, file string
		proxy           tls.Certificate
		trusted         [][]byte
		code            string
		says, never     string
	}{
		{"http, the CA that issued it", plain, ca.file, good, nil, "", "", ""},
		{"http, another CA", plain, ca.file, strange, nil, "openstack.proxy.tls", "belongs in --ca-file", "belongs in this machine's"},
		{"http, no CA", plain, "", good, nil, "openstack.proxy.tls", "belongs in this machine's own trust store", "--ca-file"},
		{"http, expired", plain, ca.file, ca.issue(t, time.Now().Add(-time.Hour), "127.0.0.1"), nil, "openstack.proxy.tls", "renewed", "--ca-file"},
		{"http, for another name", plain, ca.file, ca.issue(t, soon, "proxy.corp"), nil, "openstack.proxy.tls", "reissued", "--ca-file"},
		{"https, nothing vouches for it", secure, "", good, nil, "openstack.proxy.tls", "an http:// proxy carries the call", "--ca-file"},
		{"https, beside a Keystone trusted on first use", secure, "", good, newAuthority(t).issue(t, soon, "cloud.internal").Certificate,
			"openstack.proxy.tls", "an http:// proxy carries the call", "--ca-file"},
	} {
		proxy := serveTLS(t, tc.proxy, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.String() != plain+"/v3/auth/tokens" || tc.code != "" {
				t.Errorf("%s: the proxy was asked %s %s", tc.name, r.Method, r.URL)
			}
			answerToken(w, "http://cloud.internal/compute")
		})
		through, err := url.Parse(proxy.URL)
		if err != nil {
			t.Fatal(err)
		}
		s, verr := prepare(request(t, "openstack.overview", plugin.Inputs{Caller: map[string]any{"url": tc.url, "ca-file": tc.file}}, tc.trusted...))
		if verr != nil {
			t.Fatal(told(verr))
		}
		s.keystone.Transport.(*http.Transport).Proxy = http.ProxyURL(through)
		_, verr = s.call(context.Background(), http.MethodPost, s.base.String()+"/auth/tokens", "", []byte(`{}`), nil, s.classifyAuth)
		if code(verr) != tc.code {
			t.Errorf("%s: %s, want %q", tc.name, told(verr), tc.code)
		} else if verr != nil && (!strings.HasPrefix(verr.Message, "the proxy ") || len(verr.Presented) != 0 ||
			!strings.Contains(verr.Hint, "NO_PROXY naming cloud.internal ") ||
			!strings.Contains(told(verr), tc.says) || strings.Contains(told(verr), tc.never)) {
			t.Errorf("%s: %s, presenting %d certificates; want the proxy named, %s and not %s, the way round it, and none to keep",
				tc.name, told(verr), len(verr.Presented), tc.says, tc.never)
		}
	}
}

// What the operator says of Keystone's certificate is said of Keystone: a
// service answering with the name in tls-server-name, at an address that is
// not that name's, is not the service the catalog named, and is sent no token.
func TestAServiceIsCheckedAsTheHostItIs(t *testing.T) {
	ca := newAuthority(t)
	cert := ca.issue(t, time.Now().Add(time.Hour), "keystone.internal")
	nova := serveTLS(t, cert, unreached(t))
	keystone := cloudServing(t, &cert, at(nova.URL))
	_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{
		"url": keystone.URL, "ca-file": ca.file, "tls-server-name": "keystone.internal"})})
	if code(verr) != "openstack.tls.name" || !strings.Contains(verr.Message, strings.TrimPrefix(nova.URL, "https://")) {
		t.Errorf("%s, want openstack.tls.name naming the service at %s", told(verr), nova.URL)
	}
}

// A certificate the operator trusted for Keystone on first use is Keystone's
// alone, and one a service presents is never handed to the host as Keystone's:
// through a kube: forward the host trusts what it is handed without asking, so
// whoever answers for a service would be sent the credential on the next call.
func TestAServiceIsNeverTrustedAsKeystone(t *testing.T) {
	cert := newAuthority(t).issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	nova := serveTLS(t, cert, unreached(t))
	keystone := cloudServing(t, &cert, at(nova.URL))
	in := plugin.Inputs{Caller: credentials(map[string]any{"url": keystone.URL})}

	_, verr := reach(t, "openstack.server.list", in)
	if code(verr) != "openstack.tls.untrusted" || len(verr.Presented) != 1 {
		t.Fatalf("%s, want Keystone's openstack.tls.untrusted presenting its certificate", told(verr))
	}
	_, verr = reach(t, "openstack.server.list", in, verr.Presented...)
	if code(verr) != "openstack.tls.untrusted" || !strings.Contains(verr.Message, strings.TrimPrefix(nova.URL, "https://")) {
		t.Errorf("%s, want openstack.tls.untrusted naming the service at %s", told(verr), nova.URL)
	} else if len(verr.Presented) != 0 {
		t.Errorf("the service's certificate was handed to the host, which keeps it as Keystone's")
	}
}

// A CA the operator named is the only one that vouches for Keystone. A
// certificate another issued is refused on that setting, with none to trust
// past it, and no proxy is said to have presented it.
func TestAKeystoneTheNamedCADidNotIssueIsRefusedOnThatSetting(t *testing.T) {
	keystone := serveTLS(t, newAuthority(t).issue(t, time.Now().Add(time.Hour), "127.0.0.1"), unreached(t))
	_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{
		"url": keystone.URL, "ca-file": newAuthority(t).file})})
	if code(verr) != "openstack.tls.untrusted" || verr.Input != "ca-file" || len(verr.Presented) != 0 || strings.Contains(verr.Hint, "proxy") {
		t.Errorf("%s, presenting %d certificates; want openstack.tls.untrusted on ca-file, none to trust past it and no proxy named",
			told(verr), len(verr.Presented))
	}
}

// A service on Keystone's own scheme, host and port is Keystone's server, and
// is checked the way the operator said to check it.
func TestAServiceOnKeystonesAddressIsCheckedAsKeystone(t *testing.T) {
	ca := newAuthority(t)
	cert := ca.issue(t, time.Now().Add(time.Hour), "cloud.internal")
	var keystone *httptest.Server
	keystone = cloudServing(t, &cert, func() string { return keystone.URL + "/compute" })
	if _, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{
		"url": keystone.URL, "ca-file": ca.file, "tls-server-name": "cloud.internal"})}); verr != nil {
		t.Errorf("checked for the name given: %s", told(verr))
	}
	if _, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": keystone.URL})},
		cert.Certificate[0]); verr != nil {
		t.Errorf("trusted on first use: %s", told(verr))
	}
}

// Another port of Keystone's host is another server, and plain HTTP on its own
// port is not the server whose certificate was checked.
func TestOnlyKeystonesOwnAddressIsKeystone(t *testing.T) {
	s, verr := prepare(request(t, "openstack.overview", plugin.Inputs{Caller: map[string]any{"url": "https://Cloud.internal/identity"}}))
	if verr != nil {
		t.Fatal(told(verr))
	}
	for u, want := range map[string]bool{
		"https://cloud.internal/compute/v2.1":      true,
		"https://CLOUD.internal:443/compute/v2.1":  true,
		"https://cloud.internal:8774/v2.1":         false,
		"http://cloud.internal/compute/v2.1":       false,
		"http://cloud.internal:443/compute/v2.1":   false,
		"https://nova.internal/v2.1":               false,
		"https://cloud.internal.evil.example/v2.1": false,
		"https://cloud.internal@evil.example/v2.1": false,
	} {
		at, err := url.Parse(u)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.isKeystone(at); got != want {
			t.Errorf("%s is Keystone: %v, want %v", u, got, want)
		}
	}
}

// ca-file is read for every service the catalog names, so it is no idle
// setting beside a Keystone answering in the clear, and the CA it holds is the
// only one that vouches for a service.
func TestTheCAFileIsReadForEveryService(t *testing.T) {
	ca, soon := newAuthority(t), time.Now().Add(time.Hour)
	nova := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), answerServers)
	keystone := cloudServing(t, nil, at(nova.URL))
	if _, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{
		"url": keystone.URL, "ca-file": ca.file})}); verr != nil {
		t.Errorf("a CA for the services beside a plain Keystone: %s", told(verr))
	}
	strange := serveTLS(t, newAuthority(t).issue(t, soon, "127.0.0.1"), unreached(t))
	keystone = cloudServing(t, nil, at(strange.URL))
	_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{
		"url": keystone.URL, "ca-file": ca.file})})
	if code(verr) != "openstack.tls.untrusted" || !strings.Contains(verr.Message, "the CA in --ca-file") || len(verr.Presented) != 0 {
		t.Errorf("a service another CA vouches for: %s, want openstack.tls.untrusted naming --ca-file", told(verr))
	}
	for _, f := range declared(t, "openstack.server.list").Inputs {
		if f.Name == "ca-file" && strings.Contains(f.Help, "an https:// URL only") {
			t.Errorf("ca-file is said to be for an https:// url alone: %s", f.Help)
		}
	}
}

// A CA that renews in place leaves its copies behind, and Go says an expired CA
// as it says an expired certificate: what a service presented is not all there
// is to renew once ca-file is what vouches for it.
func TestAnExpiredCopyOfAServicesCAIsNotSaidToBeTheServices(t *testing.T) {
	ca, old := newAuthority(t), authorityUntil(t, time.Now().Add(-time.Hour))
	nova := serveTLS(t, old.issue(t, time.Now().Add(time.Hour), "127.0.0.1"), unreached(t))
	keystone := cloudServing(t, nil, at(nova.URL))
	both := filepath.Join(t.TempDir(), "both.pem")
	var bundle []byte
	for _, file := range []string{ca.file, old.file} {
		one, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		bundle = append(bundle, one...)
	}
	if err := os.WriteFile(both, bundle, 0o600); err != nil {
		t.Fatal(err)
	}
	_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": keystone.URL, "ca-file": both})})
	if code(verr) != "openstack.tls.rejected" || !strings.Contains(verr.Hint, "--ca-file") {
		t.Errorf("%s, want openstack.tls.rejected and a hint naming --ca-file", told(verr))
	}
}

// What the catalog says is checked as an answer is: an address nothing can
// call is said to be the catalog's, and so is one that answers with a page.
func TestAnAddressTheCatalogGetsWrongIsSaidToBeTheCatalogs(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	t.Cleanup(page.Close)
	for address, want := range map[string]string{
		"nova.internal:8774/v2.1": "openstack.endpoint.invalid",
		"http://[nova/v2.1":       "openstack.endpoint.invalid",
		"/compute/v2.1":           "openstack.endpoint.invalid",
		page.URL:                  "openstack.response.malformed",
	} {
		keystone := cloudServing(t, nil, at(address))
		_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": keystone.URL})})
		if code(verr) != want || !strings.Contains(verr.Hint, "--interface") || strings.Contains(verr.Hint, "--url") {
			t.Errorf("%s: %s, want %s and a hint naming --interface", address, told(verr), want)
		}
	}
}

// A setting nothing would read is refused before a credential is sent, and so
// is a url nobody gave.
func TestASettingThatCannotBeUsedIsRefusedBeforeACredentialIsSent(t *testing.T) {
	ca := newAuthority(t)
	silent := httptest.NewServer(unreached(t))
	t.Cleanup(silent.Close)
	for _, tc := range []struct {
		name        string
		values      map[string]any
		code, input string
	}{
		{"a name beside http://", map[string]any{"url": silent.URL, "tls-server-name": "keystone.internal"}, "openstack.tls.name.unused", "tls-server-name"},
		{"a CA file that is not there", map[string]any{"url": silent.URL, "ca-file": ca.file + ".gone"}, "openstack.tls.ca.unreadable", "ca-file"},
		{"no url", map[string]any{}, "openstack.url.missing", "url"},
	} {
		_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(tc.values)})
		if code(verr) != tc.code || verr.Input != tc.input {
			t.Errorf("%s: %s, want %s on %s", tc.name, told(verr), tc.code, tc.input)
		}
	}
}

// A url that cannot be used is refused without being repeated: it is refused
// for the credential somebody typed into it as well, and a refusal is printed
// and recorded.
func TestAURLThatCannotBeUsedIsNotRepeated(t *testing.T) {
	for name, tc := range map[string]struct{ url, says string }{
		"a password":                {"https://ann:hunter2@cloud.internal:5000/v3", "holds a user or a password"},
		"a token as the user":       {"https://hunter2@cloud.internal:5000/v3", "holds a user or a password"},
		"a token in the query":      {"https://cloud.internal:5000/v3?token=hunter2", "carries a query or a fragment"},
		"a token in the fragment":   {"https://cloud.internal:5000/v3#hunter2", "carries a query or a fragment"},
		"a password and a bad port": {"https://ann:hunter2@cloud.internal:port/v3", "does not parse as a URL"},
		"a password with a percent": {"https://ann:hunter2%@cloud.internal:5000/v3", "does not parse as a URL"},
		"a password and no scheme":  {"ann:hunter2@cloud.internal:5000/v3", "is not an http:// or https:// URL"},
		"a password, not over http": {"ftp://ann:hunter2@cloud.internal:5000/v3", "is not an http:// or https:// URL"},
		"a token beside the host":   {"https://cloud.internal;t=hunter2/v3", "holds a setting beside its host"},
		"no scheme":                 {"cloud.internal:5000/v3", "is not an http:// or https:// URL"},
		"no host":                   {"https:///v3", "names no host"},
	} {
		_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": tc.url})})
		if code(verr) != "openstack.url.invalid" || verr.Input != "url" || verr.Message != "--url "+tc.says || !strings.Contains(verr.Hint, "OS_AUTH_URL") {
			t.Errorf("%s: %s, want openstack.url.invalid saying --url %s and where a cloud states it", name, told(verr), tc.says)
		}
		if strings.Contains(told(verr), "hunter2") || strings.Contains(told(verr), "cloud.internal") {
			t.Errorf("%s: the refusal repeats the url: %s", name, told(verr))
		}
	}
}

// The token goes to the addresses the catalog names and no further, and a
// write is sent once: answered with a redirect that would send it again as a
// read, a stop nobody received would read as one that succeeded.
func TestTheTokenGoesWhereTheCatalogSaysAndNoFurther(t *testing.T) {
	far := httptest.NewServer(unreached(t))
	t.Cleanup(far.Close)
	var asked []string
	nova := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/v2.1/servers/detail":
			_, _ = w.Write([]byte(`{"servers":[{"id":"s1","name":"web-1","status":"ACTIVE"}]}`))
		case "/looping/servers/detail":
			http.Redirect(w, r, r.URL.RequestURI(), http.StatusTemporaryRedirect)
		case "/v2.1/servers/s1/action":
			http.Redirect(w, r, "/moved", http.StatusMovedPermanently)
		default:
			http.Redirect(w, r, far.URL+r.URL.Path, http.StatusTemporaryRedirect)
		}
	}))
	t.Cleanup(nova.Close)
	base := nova.URL + "/elsewhere"
	keystone := cloudServing(t, nil, func() string { return base })
	in := plugin.Inputs{Caller: credentials(map[string]any{"url": keystone.URL, "server": "web-1"})}

	_, verr := reach(t, "openstack.server.list", in)
	if code(verr) != "openstack.redirect.refused" || !strings.Contains(verr.Message, far.URL) || strings.Contains(verr.Hint, "--url") {
		t.Errorf("a redirect to another host: %s, want openstack.redirect.refused naming %s", told(verr), far.URL)
	}
	base, asked = nova.URL+"/looping", nil
	_, verr = reach(t, "openstack.server.list", in)
	if code(verr) != "openstack.redirect.refused" || !strings.Contains(verr.Message, "more than five times") || !strings.Contains(verr.Hint, "in a loop") ||
		strings.Contains(verr.Hint, "no further") {
		t.Errorf("a service that redirects to itself: %s after %q, want openstack.redirect.refused saying it loops", told(verr), asked)
	}
	base, asked = nova.URL+"/v2.1", nil
	_, verr = reach(t, "openstack.server.stop", in)
	if code(verr) != "openstack.redirect.refused" || len(asked) != 2 {
		t.Errorf("a stop answered 301: %s after %q, want openstack.redirect.refused after the one POST", told(verr), asked)
	}
}

// Keystone is reached through the profile's forward and the services are not:
// a refusal naming one says its own address, for a person to look at the
// right server.
func TestARefusalNamesTheServerThatGaveIt(t *testing.T) {
	nova := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	t.Cleanup(nova.Close)
	keystone := cloudServing(t, nil, at(nova.URL))
	_, verr := reach(t, "openstack.server.list", forwarded(credentials(map[string]any{"url": keystone.URL})))
	if code(verr) != "openstack.request.failed" || !strings.HasPrefix(verr.Message, strings.TrimPrefix(nova.URL, "http://")) {
		t.Errorf("%s, want openstack.request.failed naming %s", told(verr), nova.URL)
	}
}

// A proxy that wants a password of its own answers a call in the clear in
// Keystone's place, and no token given to Keystone is what it asks for.
//
// Go reads the operator's proxy from the environment once for a process, so the
// call is made in one of its own.
func TestAProxyThatWantsAPasswordIsNotReadAsKeystone(t *testing.T) {
	const behindAProxy = "TEST_BEHIND_A_PROXY"
	if os.Getenv(behindAProxy) != "" {
		_, verr := reach(t, "openstack.server.list", plugin.Inputs{Caller: credentials(map[string]any{"url": "http://keystone.internal/v3"})})
		fmt.Println(told(verr))
		return
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	t.Cleanup(proxy.Close)
	this, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(this, "-test.run=^"+t.Name()+"$")
	cmd.Env = []string{"HOME=" + t.TempDir(), behindAProxy + "=yes", "HTTP_PROXY=" + proxy.URL}
	said, err := cmd.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(said), "openstack.proxy.auth.missing ") ||
		!strings.Contains(string(said), strings.TrimPrefix(proxy.URL, "http://")) {
		t.Errorf("%v: %s, want openstack.proxy.auth.missing naming the proxy", err, said)
	}
}
