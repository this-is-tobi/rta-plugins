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
	return plugin.Inputs{Profile: values, ProfileName: "lab", Tunnel: plugin.TunnelKube, Coordinate: "kube:lab/ghe/svc/ghe:443"}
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

// Where a call goes, how its server is checked and what it is read with are
// the operator's on every capability: an agent that could name any of them
// would choose where the token goes, or which certificate is good enough.
func TestTheConnectionIsTheOperatorsOnEveryCapability(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		for _, name := range []string{"url", "ca-file", "tls-server-name", "token"} {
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

// Each failure a dial or a handshake can end in is its own answer, with the
// setting it is about marked: a VPN that is down is no port nothing listens
// on, a revoked certificate is no unknown issuer, and none of them is Go's
// own words under conn.failed.
func TestAFailedConnectionSaysWhichFailureItWas(t *testing.T) {
	sdktest.VerifierSystem(t, "darwin")
	dial := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}
	}
	lookup := func(name string, notFound bool) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: name, IsNotFound: notFound}}
	}
	for _, tc := range []struct {
		name        string
		err         error
		code, input string
		says        string
	}{
		{"no route to the host", dial(syscall.ENETUNREACH), "github.conn.unreachable", "", "VPN"},
		{"nothing listening", dial(syscall.ECONNREFUSED), "github.conn.refused", "", "is the server up"},
		{"a revoked certificate", sdktest.SystemVerdict("ghe.internal", sdktest.VerdictRevoked), "github.tls.rejected", "", "certificate is revoked"},
		{"a name that does not exist", lookup("ghe.internal", true), "github.host.unknown", "url", "ghe.internal"},
		{"a resolver that failed", lookup("ghe.internal", false), "github.host.unknown", "", "ghe.internal"},
		{"the proxy's name", lookup("proxy.corp", true), "github.host.unknown", "", "proxy.corp"},
		{"anything else", io.ErrUnexpectedEOF, "github.conn.failed", "", "unexpected EOF"},
	} {
		s, verr := connect(request(t, "github.overview", plugin.Inputs{Caller: map[string]any{"url": "https://ghe.internal/api/v3"}}))
		if verr != nil {
			t.Fatal(verr)
		}
		got := s.refused(&url.Error{Op: "Get", URL: "https://ghe.internal/api/v3/user", Err: tc.err})
		if got.Code != tc.code || got.Input != tc.input || !strings.Contains(got.Message+" "+got.Hint, tc.says) {
			t.Errorf("%s: %s, want %s marking %q and saying %q", tc.name, told(got), tc.code, tc.input, tc.says)
		}
	}
}

// Through a forward the server's certificate is for the name it answers as
// and never for 127.0.0.1: the refusal names the setting that holds that
// name, and given it, the call reads the API where a GitHub Enterprise Server
// has it, since the host fills url with the forward's end and no path.
func TestAnEnterpriseServerIsReachedThroughAForward(t *testing.T) {
	ca := newAuthority(t)
	var asked []string
	srv := serveTLS(t, ca.issue(t, time.Now().Add(time.Hour), "ghe.internal"), func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`[]`))
	})
	in := forwarded(map[string]any{"url": srv.URL, "ca-file": ca.file, "token": fakeToken, "repo": "o/r"})

	_, verr := reach(t, "github.release.list", in)
	if code(verr) != "github.tls.forward" || !strings.Contains(verr.Hint, "--tls-server-name") || len(asked) != 0 {
		t.Fatalf("%s after %v, want github.tls.forward naming --tls-server-name before any request", told(verr), asked)
	}

	in.Profile["tls-server-name"] = "ghe.internal"
	if _, verr = reach(t, "github.release.list", in); verr != nil {
		t.Fatalf("the name the certificate is for: %s", told(verr))
	}
	if want := "/api/v3/repos/o/r/releases Bearer " + fakeToken; len(asked) != 1 || asked[0] != want {
		t.Errorf("asked %q, want %q", asked, want)
	}

	in.Profile["tls-server-name"] = "other.internal"
	if _, verr = reach(t, "github.release.list", in); code(verr) != "github.tls.name" || len(asked) != 1 {
		t.Errorf("another name: %s after %d requests, want github.tls.name and no second one", told(verr), len(asked))
	}
}

// The API's own path is added only where it was lost: a url the operator wrote
// is the base it says, and a host named api. serves the API at its root, as
// github.com's and a data-residency tenant's do, a jump host in the way or not.
func TestTheAPIsPathIsAddedOnlyThroughAForward(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   plugin.Inputs
		want string
	}{
		{"nothing stated", plugin.Inputs{}, "https://api.github.com"},
		{"an enterprise server", plugin.Inputs{Caller: map[string]any{"url": "https://ghe.internal/api/v3/"}}, "https://ghe.internal/api/v3"},
		{"a url with no path", plugin.Inputs{Caller: map[string]any{"url": "https://api.acme.ghe.com"}}, "https://api.acme.ghe.com"},
		{"a forward", forwarded(map[string]any{"url": "https://127.0.0.1:5000"}), "https://127.0.0.1:5000/api/v3"},
		{"a forward to an api. host", forwarded(map[string]any{"url": "https://127.0.0.1:5000", "tls-server-name": "api.github.com"}),
			"https://127.0.0.1:5000"},
	} {
		s, verr := connect(request(t, "github.overview", tc.in))
		if verr != nil {
			t.Errorf("%s: %s", tc.name, told(verr))
			continue
		}
		if s.base != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, s.base, tc.want)
		}
	}
}

// A setting the call could not use is refused before anything is sent.
func TestASettingTheCallCannotUseIsRefusedBeforeItIsMade(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("%s was asked", r.URL.Path)
	}))
	t.Cleanup(srv.Close)
	ca := newAuthority(t)
	for _, tc := range []struct {
		name        string
		values      map[string]any
		code, input string
	}{
		{"a CA file that is not there", map[string]any{"url": srv.URL, "ca-file": ca.file + ".gone"}, "github.tls.ca.unreadable", "ca-file"},
		{"a name beside http://", map[string]any{"url": srv.URL, "tls-server-name": "ghe.internal"}, "github.tls.name.unused", "tls-server-name"},
	} {
		tc.values["token"], tc.values["repo"] = fakeToken, "o/r"
		_, verr := reach(t, "github.release.list", plugin.Inputs{Caller: tc.values})
		if code(verr) != tc.code || verr.Input != tc.input {
			t.Errorf("%s: %s, want %s on %s", tc.name, told(verr), tc.code, tc.input)
		}
	}
}

// A url that cannot be used is refused without being repeated: it is refused
// for the credential somebody typed into it as well, and a refusal is printed
// and recorded. What it has to be is said whole, with the path an enterprise
// server has its API at, since a url typed without it reads nothing.
func TestAURLThatCannotBeUsedIsNotRepeated(t *testing.T) {
	for name, tc := range map[string]struct{ url, says string }{
		"a password":                {"https://ann:hunter2@ghe.internal/api/v3", "holds a user or a password"},
		"a token as the user":       {"https://hunter2@ghe.internal/api/v3", "holds a user or a password"},
		"a token in the query":      {"https://ghe.internal/api/v3?access_token=hunter2", "carries a query or a fragment"},
		"a token in the fragment":   {"https://ghe.internal/api/v3#hunter2", "carries a query or a fragment"},
		"a password and a bad port": {"https://ann:hunter2@ghe.internal:port/api/v3", "does not parse as a URL"},
		"a password with a percent": {"https://ann:hunter2%@ghe.internal/api/v3", "does not parse as a URL"},
		"a password and no scheme":  {"ann:hunter2@ghe.internal/api/v3", "is not an http:// or https:// URL"},
		"a password, not over http": {"ftp://ann:hunter2@ghe.internal/api/v3", "is not an http:// or https:// URL"},
		"a token beside the host":   {"https://ghe.internal;t=hunter2/api/v3", "holds a setting beside its host"},
		"no scheme":                 {"ghe.internal/api/v3", "is not an http:// or https:// URL"},
		"no host":                   {"https:///api/v3", "names no host"},
	} {
		_, verr := reach(t, "github.release.list", plugin.Inputs{Caller: map[string]any{"url": tc.url, "token": fakeToken, "repo": "o/r"}})
		if code(verr) != "github.url.invalid" || verr.Input != "url" || verr.Message != "--url "+tc.says ||
			!strings.Contains(verr.Hint, "https://<host>/api/v3") {
			t.Errorf("%s: %s, want github.url.invalid saying --url %s and where an enterprise server has its API", name, told(verr), tc.says)
		}
		if strings.Contains(told(verr), "hunter2") || strings.Contains(told(verr), "ghe.internal") {
			t.Errorf("%s: the refusal repeats the url: %s", name, told(verr))
		}
	}
}

// A redirect within the address the operator named is followed with the token,
// as GitHub answers for a renamed repository; one that would send a write
// again as a read is not, or a cancel nobody received would read as one that
// succeeded.
func TestARedirectIsFollowedOnlyWhereTheCallStaysWhatItWas(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		if rest, renamed := strings.CutPrefix(r.URL.Path, "/repos/old/name"); renamed {
			http.Redirect(w, r, "/repositories/7"+rest, http.StatusMovedPermanently)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	in := plugin.Inputs{Caller: map[string]any{"url": srv.URL, "token": fakeToken, "repo": "old/name", "id": 9}}
	if _, verr := reach(t, "github.release.list", in); verr != nil {
		t.Fatalf("a renamed repository: %s", told(verr))
	}
	if want := "GET /repositories/7/releases Bearer " + fakeToken; len(asked) != 2 || asked[1] != want {
		t.Errorf("asked %q, want the second to be %q", asked, want)
	}
	asked = nil
	_, verr := reach(t, "github.run.cancel", in)
	if code(verr) != "github.redirect.refused" || len(asked) != 1 {
		t.Errorf("%s after %q, want github.redirect.refused after the one POST", told(verr), asked)
	}
}

// An address that sends the whole API on, to https as the front of an
// enterprise server does or to another host, is refused with the url to give
// instead: one that reads the API when it is typed as it is written, so with
// the path the API is at now, which is not always the one it was asked at.
func TestTheURLARedirectIsRefusedWithReadsTheAPI(t *testing.T) {
	ca := newAuthority(t)
	var at string
	ghe := serveTLS(t, ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1", "localhost"), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != at+"/repos/o/r/releases" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
	for name, to := range map[string]string{"https": ghe.URL, "another host": strings.Replace(ghe.URL, "127.0.0.1", "localhost", 1)} {
		for _, path := range []struct{ asked, now string }{{"/api/v3", "/api/v3"}, {"/api/v3", ""}, {"", "/api/v3"}, {"/ghe/api/v3", "/api/v3"}} {
			at = path.now
			front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, to+path.now+strings.TrimPrefix(r.URL.RequestURI(), path.asked), http.StatusMovedPermanently)
			}))
			t.Cleanup(front.Close)
			in := map[string]any{"url": front.URL + path.asked, "ca-file": ca.file, "token": fakeToken, "repo": "o/r"}
			_, verr := reach(t, "github.release.list", plugin.Inputs{Caller: in})
			if code(verr) != "github.redirect.refused" || strings.Contains(verr.Hint, "the REST API's base") {
				t.Errorf("%s, from %q to %q: %s, want github.redirect.refused with the url alone", name, path.asked, path.now, told(verr))
				continue
			}
			_, rest, _ := strings.Cut(verr.Hint, "--url ")
			in["url"] = strings.TrimRight(strings.Fields(rest + " none")[0], ";")
			if _, verr := reach(t, "github.release.list", plugin.Inputs{Caller: in}); verr != nil {
				t.Errorf("%s, from %q to %q: --url %s, as the hint said: %s", name, path.asked, path.now, in["url"], told(verr))
			}
		}
	}
}

// A redirect to a path that is not the API's, as to a page that signs somebody
// in, says nothing of where the API is. Its host is named and no url is
// offered as the one that works; and the address, which holds what that page
// was handed, is not repeated.
func TestARedirectAwayFromTheAPIOffersNoURL(t *testing.T) {
	var to string
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) }))
	t.Cleanup(front.Close)
	values := map[string]any{"url": front.URL + "/api/v3", "token": fakeToken, "repo": "o/r"}
	for name, at := range map[string]string{"another host": "https://sso.internal", "https": strings.Replace(front.URL, "http://", "https://", 1)} {
		to = at + "/login?state=hunter2"
		_, verr := reach(t, "github.release.list", plugin.Inputs{Caller: values})
		if code(verr) != "github.redirect.refused" || !strings.Contains(verr.Message, at) || !strings.Contains(verr.Hint, "--url is the REST API's base") ||
			strings.Contains(verr.Hint, "directly") || strings.Contains(verr.Hint, at) || strings.Contains(told(verr), "hunter2") {
			t.Errorf("%s: %s, want github.redirect.refused naming %s and offering no url", name, told(verr), at)
		}
	}
	to = strings.Replace(front.URL, "http://", "https://", 1) + "/login?state=hunter2"
	forward := forwarded(map[string]any{"url": front.URL, "token": fakeToken})
	forward.Caller = map[string]any{"repo": "o/r"}
	if _, verr := reach(t, "github.release.list", forward); code(verr) != "github.redirect.refused" || !strings.Contains(verr.Hint, "tunnel-tls: true") ||
		strings.Contains(verr.Hint, "--url") {
		t.Errorf("to https through a forward: %s, want github.redirect.refused naming tunnel-tls and not --url", told(verr))
	}
}

// Go says a redirect or a header it could not parse in words that quote it, and
// any other failure with the address of the request that failed, which a
// redirect within the server may have signed. None is repeated: whoever holds a
// signed address reads what it opens.
func TestAnAddressAServerGaveIsNeverRepeated(t *testing.T) {
	ca := newAuthority(t)
	cert := ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	var to string
	redirects := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dropped" {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
	}
	sending := func(location string) *httptest.Server {
		return serveTLS(t, cert, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusFound)
		})
	}
	const garbled = "https://logs.internal/log?sig=hunter2\x01"
	storage, garbling := sending("https://logs.internal:9x/log?sig=hunter2"), sending(garbled)
	ghe := serveTLS(t, cert, redirects)
	for _, tc := range []struct{ name, id, to, code, says string }{
		{"no address", "github.release.list", "https://ann:hunter2@logs.internal:9x/", "github.redirect.refused", ghe.URL},
		{"no address for a log", "github.log.get", "https://logs.internal:9x/log?sig=hunter2", "github.redirect.refused", ghe.URL},
		{"no address from the storage", "github.log.get", storage.URL + "/log?sig=hunter2", "github.redirect.refused", strings.TrimPrefix(storage.URL, "https://")},
		{"no header", "github.release.list", garbled, "github.response.malformed", ghe.URL},
		{"no header for a log", "github.log.get", garbled, "github.response.malformed", ghe.URL},
		{"no header from the storage", "github.log.get", garbling.URL + "/log?sig=hunter2", "github.response.malformed", strings.TrimPrefix(garbling.URL, "https://")},
		{"dropped after a redirect", "github.log.get", "/dropped?sig=hunter2", "github.conn.failed", ghe.URL},
	} {
		to = tc.to
		_, verr := reach(t, tc.id, plugin.Inputs{Caller: map[string]any{"url": ghe.URL, "ca-file": ca.file, "token": fakeToken, "repo": "o/r", "id": 9}})
		if code(verr) != tc.code || !strings.Contains(verr.Message, tc.says) {
			t.Errorf("%s: %s, want %s naming %s", tc.name, told(verr), tc.code, tc.says)
		}
		if strings.Contains(told(verr), "hunter2") {
			t.Errorf("%s: the refusal repeats the address: %s", tc.name, told(verr))
		}
	}
}

// A server asked in the clear on a port that speaks TLS says so in a 400, which
// is no fault of the request: what it wants is an https:// url, or the
// profile's word that the far end of its forward speaks TLS. A write is told
// the same, and not that the run's state or the token does not allow it.
func TestAServerThatSpeaksOnlyTLSIsSaidToBeOne(t *testing.T) {
	srv := serveTLS(t, newAuthority(t).issue(t, time.Now().Add(time.Hour), "ghe.internal"), func(http.ResponseWriter, *http.Request) {
		t.Error("the call was read as one over TLS")
	})
	at := strings.Replace(srv.URL, "https://", "http://", 1)
	through := forwarded(map[string]any{"url": at, "token": fakeToken})
	through.Caller = map[string]any{"repo": "o/r", "id": 9}
	for _, tc := range []struct {
		name string
		in   plugin.Inputs
		says string
	}{
		{"directly", plugin.Inputs{Caller: map[string]any{"url": at, "token": fakeToken, "repo": "o/r", "id": 9}}, "an https:// URL"},
		{"through a forward", through, "tunnel-tls: true"},
	} {
		for _, id := range []string{"github.release.list", "github.run.cancel", "github.log.get"} {
			if _, verr := reach(t, id, tc.in); code(verr) != "github.tls.expected" || !strings.Contains(verr.Hint, tc.says) {
				t.Errorf("%s, %s: %s, want github.tls.expected saying %q", id, tc.name, told(verr), tc.says)
			}
		}
	}
}

// An https:// proxy presents a certificate of its own before the server's is
// seen. One that does not verify is said to be the proxy's, with ways past it
// that work, and never handed to the host: kept as GitHub's, it would vouch for
// the proxy when it answers as GitHub, and be sent the token. Beside an http://
// url it is the one certificate the call meets, and the CA in ca-file is what
// vouches for it, as for the storage of the same server: named, it is where a
// proxy's own CA goes, and this machine's trust store, which it stands in for,
// is not.
func TestAProxysCertificateIsNeverTakenForGitHubs(t *testing.T) {
	ca, soon := newAuthority(t), time.Now().Add(time.Hour)
	good, strange := ca.issue(t, soon, "127.0.0.1"), newAuthority(t).issue(t, soon, "127.0.0.1")
	const plain, secure = "http://ghe.internal/api/v3", "https://ghe.internal/api/v3"
	for _, tc := range []struct {
		name, url, file string
		proxy           tls.Certificate
		trusted         [][]byte
		code            string
		says, never     string
	}{
		{"http, the CA that issued it", plain, ca.file, good, nil, "", "", ""},
		{"http, another CA", plain, ca.file, strange, nil, "github.proxy.tls", "belongs in --ca-file", "belongs in this machine's"},
		{"http, no CA", plain, "", good, nil, "github.proxy.tls", "belongs in this machine's own trust store", "--ca-file"},
		{"http, expired", plain, ca.file, ca.issue(t, time.Now().Add(-time.Hour), "127.0.0.1"), nil, "github.proxy.tls", "renewed", "--ca-file"},
		{"http, for another name", plain, ca.file, ca.issue(t, soon, "proxy.corp"), nil, "github.proxy.tls", "reissued", "--ca-file"},
		{"https, nothing vouches for it", secure, "", good, nil, "github.proxy.tls", "an http:// proxy carries the call", "--ca-file"},
		{"https, beside a server trusted on first use", secure, "", good, newAuthority(t).issue(t, soon, "ghe.internal").Certificate,
			"github.proxy.tls", "an http:// proxy carries the call", "--ca-file"},
	} {
		proxy := serveTLS(t, tc.proxy, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.String() != plain+"/user" || tc.code != "" {
				t.Errorf("%s: the proxy was asked %s %s", tc.name, r.Method, r.URL)
			}
			_, _ = w.Write([]byte(`{}`))
		})
		through, err := url.Parse(proxy.URL)
		if err != nil {
			t.Fatal(err)
		}
		s, verr := connect(request(t, "github.overview", plugin.Inputs{Caller: map[string]any{"url": tc.url, "ca-file": tc.file,
			"token": fakeToken}}, tc.trusted...))
		if verr != nil {
			t.Fatal(told(verr))
		}
		s.http.Transport.(*http.Transport).Proxy = http.ProxyURL(through)
		verr = s.get(context.Background(), "user", nil, nil)
		if code(verr) != tc.code {
			t.Errorf("%s: %s, want %q", tc.name, told(verr), tc.code)
		} else if verr != nil && (!strings.HasPrefix(verr.Message, "the proxy ") || len(verr.Presented) != 0 ||
			!strings.Contains(verr.Hint, "NO_PROXY naming ghe.internal ") ||
			!strings.Contains(told(verr), tc.says) || strings.Contains(told(verr), tc.never)) {
			t.Errorf("%s: %s, presenting %d certificates; want the proxy named, %s and not %s, the way round it, and none to keep",
				tc.name, told(verr), len(verr.Presented), tc.says, tc.never)
		}
	}
}

// A server whose certificate nothing here vouches for is refused with what it
// presented, for the operator to trust, and reached once they have. Not beside
// a CA they named, which is the only one that vouches for it then.
func TestAnEnterpriseServersOwnCertificateCanBeTrusted(t *testing.T) {
	cert := newAuthority(t).issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	srv := serveTLS(t, cert, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	in := plugin.Inputs{Caller: map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r"}}
	_, verr := reach(t, "github.release.list", in)
	if code(verr) != "github.tls.untrusted" || len(verr.Presented) != 1 {
		t.Fatalf("%s, want github.tls.untrusted presenting its certificate", told(verr))
	}
	if _, verr = reach(t, "github.release.list", in, verr.Presented...); verr != nil {
		t.Errorf("the certificate trusted: %s", told(verr))
	}
	in.Caller["ca-file"] = newAuthority(t).file
	if _, verr = reach(t, "github.release.list", in); code(verr) != "github.tls.untrusted" || verr.Input != "ca-file" ||
		len(verr.Presented) != 0 || strings.Contains(verr.Hint, "proxy") {
		t.Errorf("a CA that is not its own: %s, presenting %d certificates; want github.tls.untrusted on ca-file, none to trust past it and no proxy named",
			told(verr), len(verr.Presented))
	}
}

// githubServing is a GitHub Enterprise Server whose every log is at signed.
func githubServing(t *testing.T, cert tls.Certificate, signed string) *httptest.Server {
	t.Helper()
	return serveTLS(t, cert, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, signed, http.StatusFound)
	})
}

// The settings of the connection to GitHub are not the storage's, which is
// another host: the name in tls-server-name is not one its certificate has,
// and the token never goes there. ca-file is read for both, since an
// enterprise's own CA is as likely to have issued either.
func TestALogsStorageIsCheckedAsTheHostItIs(t *testing.T) {
	ca := newAuthority(t)
	soon := time.Now().Add(time.Hour)
	storage := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("the storage was sent Authorization %q", got)
		}
		_, _ = w.Write([]byte("one\ntwo\n"))
	})
	ghe := githubServing(t, ca.issue(t, soon, "ghe.internal"), storage.URL+"/log?sig=s")
	v, verr := reach(t, "github.log.get", plugin.Inputs{Caller: map[string]any{"url": ghe.URL, "ca-file": ca.file,
		"tls-server-name": "ghe.internal", "token": fakeToken, "repo": "o/r", "id": 9}})
	if verr != nil {
		t.Fatal(told(verr))
	}
	if got := v.(view.Text).Body; got != "one\ntwo" {
		t.Errorf("log = %q", got)
	}
}

// ca-file is read for a log's storage whatever the scheme url has: a server
// answering in the clear on a private network keeps its logs behind https all
// the same. So it is no idle setting there, on a capability that reads no log
// either, since one section of the configuration serves them all.
func TestTheCAFileIsReadForTheStorageOfAPlainServer(t *testing.T) {
	ca, soon := newAuthority(t), time.Now().Add(time.Hour)
	storage := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("one\ntwo\n"))
	})
	ghe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/logs") {
			http.Redirect(w, r, storage.URL+"/log?sig=s", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(ghe.Close)
	with := func(file string) map[string]any {
		return map[string]any{"url": ghe.URL, "ca-file": file, "token": fakeToken, "repo": "o/r", "id": 9}
	}
	forward := forwarded(map[string]any{"url": ghe.URL, "ca-file": ca.file, "token": fakeToken})
	forward.Caller = map[string]any{"repo": "o/r", "id": 9}
	for name, in := range map[string]plugin.Inputs{"directly": {Caller: with(ca.file)}, "through a forward": forward} {
		v, verr := reach(t, "github.log.get", in)
		if verr != nil {
			t.Errorf("%s: %s", name, told(verr))
		} else if got := v.(view.Text).Body; got != "one\ntwo" {
			t.Errorf("%s: log = %q", name, got)
		}
	}
	if _, verr := reach(t, "github.release.list", plugin.Inputs{Caller: with(ca.file)}); verr != nil {
		t.Errorf("a capability that reads no log: %s", told(verr))
	}
	_, verr := reach(t, "github.log.get", plugin.Inputs{Caller: with(newAuthority(t).file)})
	if code(verr) != "github.tls.untrusted" || !strings.Contains(verr.Hint, "--ca-file") {
		t.Errorf("a storage another CA vouches for: %s, want github.tls.untrusted naming --ca-file", told(verr))
	}
	for _, f := range declared(t, "github.log.get").Inputs {
		if f.Name == "ca-file" && strings.Contains(f.Help, "an https:// URL only") {
			t.Errorf("ca-file is said to be for an https:// url alone: %s", f.Help)
		}
	}
}

// The storage may answer on GitHub's own hostname, at a port of its own, and is
// the storage there as well: refused as a redirect of the API's to https, the
// log could not be read. What is refused is the API sent on to https: on
// https's own port, or on the port that was asked. A redirect for
// the path that was asked for is the API's wherever it leads, under the base it
// was asked at or another: asked there without the token, it answers that a log
// it has is not there to read.
func TestALogsStorageMayBeOnGitHubsOwnHostname(t *testing.T) {
	ca := newAuthority(t)
	storage := serveTLS(t, ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1", "localhost"), func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" || r.URL.Path != "/log" {
			t.Errorf("%s was asked for with Authorization %q", r.URL.Path, got)
		}
		_, _ = w.Write([]byte("one\n"))
	})
	var target string
	ghe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusFound)
	}))
	t.Cleanup(ghe.Close)
	const asked = "/api/v3/repos/o/r/actions/jobs/9/logs"
	for _, tc := range []struct{ name, target, code string }{
		{"the storage's port", storage.URL + "/log?sig=s", ""},
		{"https's own port", "https://127.0.0.1/log?sig=s", "github.redirect.refused"},
		{"https's own port, written", "https://127.0.0.1:443/log?sig=s", "github.redirect.refused"},
		{"the port that was asked", strings.Replace(ghe.URL, "http:", "https:", 1) + "/log?sig=s", "github.redirect.refused"},
		{"the path that was asked for", storage.URL + asked, "github.redirect.refused"},
		{"that path on another host", strings.Replace(storage.URL, "127.0.0.1", "localhost", 1) + asked, "github.redirect.refused"},
		{"that path, escaped", storage.URL + strings.Replace(asked, "/9/", "/%39/", 1), "github.redirect.refused"},
		{"that path, a slash after it", storage.URL + asked + "/", "github.redirect.refused"},
		{"that path under another base", storage.URL + strings.TrimPrefix(asked, "/api/v3"), "github.redirect.refused"},
		{"another base on another host", strings.Replace(storage.URL, "127.0.0.1", "localhost", 1) + "/ghe" + asked, "github.redirect.refused"},
	} {
		target = tc.target
		v, verr := reach(t, "github.log.get", plugin.Inputs{Caller: map[string]any{"url": ghe.URL + "/api/v3", "ca-file": ca.file,
			"token": fakeToken, "repo": "o/r", "id": 9}})
		if code(verr) != tc.code {
			t.Errorf("%s: %s, want %q", tc.name, told(verr), tc.code)
		} else if tc.code == "" && v.(view.Text).Body != "one" {
			t.Errorf("%s: log = %q", tc.name, v.(view.Text).Body)
		}
	}
}

// A certificate the operator trusted for GitHub on first use is GitHub's
// alone, and one the storage presents is never handed to the host as GitHub's:
// through a kube: forward the host trusts what it is handed without asking, so
// whoever answers for the storage would answer for GitHub on the next call.
func TestALogsStorageIsNeverTrustedAsGitHub(t *testing.T) {
	ca := newAuthority(t)
	cert := ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	storage := serveTLS(t, cert, func(http.ResponseWriter, *http.Request) {
		t.Error("the storage was asked, its certificate vouched for by nothing")
	})
	ghe := githubServing(t, cert, storage.URL+"/log?sig=s")
	in := map[string]any{"url": ghe.URL, "token": fakeToken, "repo": "o/r", "id": 9}
	_, verr := reach(t, "github.log.get", plugin.Inputs{Caller: in}, cert.Certificate[0])
	if code(verr) != "github.tls.untrusted" || !strings.Contains(verr.Message, strings.TrimPrefix(storage.URL, "https://")) ||
		len(verr.Presented) != 0 {
		t.Errorf("%s, presenting %d certificates; want github.tls.untrusted naming the storage and none for the host to keep",
			told(verr), len(verr.Presented))
	}
}

// Each failure to reach the storage is its own answer, as a failure to reach
// GitHub is, and says the storage's host: a port nothing listens on is no
// firewall, and a certificate that expired is a host that was reached. No
// setting holds its address, so none is marked.
func TestAFailureToReachALogsStorageSaysWhichItWas(t *testing.T) {
	sdktest.VerifierSystem(t, "darwin")
	const signed = "https://logs.internal:9000/log?sig=hunter2"
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	s, verr := connect(request(t, "github.log.get", plugin.Inputs{Caller: map[string]any{"url": "https://ghe.internal/api/v3"}}))
	if verr != nil {
		t.Fatal(told(verr))
	}
	dial := func(errno syscall.Errno) error {
		return &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(10, 0, 0, 9), Port: 3128},
			Err: os.NewSyscallError("connect", errno)}
	}
	lookup := func(name string) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}}
	}
	proxy := func(err error) error { return &net.OpError{Op: "proxyconnect", Net: "tcp", Err: err} }
	for _, tc := range []struct {
		name string
		err  error
		code string
		says string
	}{
		{"no answer in time", context.DeadlineExceeded, "github.timeout", "did not answer in time"},
		{"a read that timed out", &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}, "github.timeout", "did not answer in time"},
		{"a name that does not exist", lookup("logs.internal"), "github.host.unknown", "rta net dns logs.internal"},
		{"the proxy's name", lookup("proxy.corp"), "github.host.unknown", "rta net dns proxy.corp"},
		{"no route to the host", dial(syscall.ENETUNREACH), "github.conn.unreachable", "VPN"},
		{"nothing listening", dial(syscall.ECONNREFUSED), "github.conn.refused", "nothing is listening on logs.internal:9000"},
		{"an unknown issuer", &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, "github.tls.untrusted", "--ca-file"},
		{"a certificate for another name", &tls.CertificateVerificationError{Err: x509.HostnameError{
			Certificate: &x509.Certificate{DNSNames: []string{"other.internal"}}, Host: "logs.internal"}}, "github.tls.name", "other.internal"},
		{"a revoked certificate", sdktest.SystemVerdict("logs.internal", sdktest.VerdictRevoked), "github.tls.rejected", "certificate is revoked"},
		{"a proxy that is down", proxy(dial(syscall.ECONNREFUSED)), "github.conn.refused", "the proxy the call goes through did not take the call"},
		{"a proxy's certificate", proxy(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}), "github.proxy.tls", "the proxy the call goes through presented"},
		{"anything else", io.ErrUnexpectedEOF, "github.conn.failed", "unexpected EOF"},
	} {
		got := s.unstored(u, &url.Error{Op: "Get", URL: signed, Err: tc.err})
		text := got.Message + " " + got.Hint
		if got.Code != tc.code || got.Input != "" || len(got.Presented) != 0 || !strings.Contains(text, tc.says) {
			t.Errorf("%s: %s, want %s marking nothing and saying %q", tc.name, told(got), tc.code, tc.says)
		}
		if !strings.Contains(text, "logs.internal:9000") || strings.Contains(text, "hunter2") || strings.Contains(text, "--url") {
			t.Errorf("%s: %q, want the storage's host named, without its signature and without --url", tc.name, text)
		}
	}
}

// What fails at the storage is said of the storage, or of the host it sent the
// call on to when that one failed, and its address without the signature that
// opens the log to whoever holds it.
func TestAStorageThatCannotBeReadIsNamedWithoutItsSignature(t *testing.T) {
	ca := newAuthority(t)
	soon := time.Now().Add(time.Hour)
	// Port 1, and not the port of a server that was closed: that one is free, and one of
	// the servers below may be given it.
	gone := &httptest.Server{URL: "https://127.0.0.1:1"}
	refusing := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("sig=hunter2 expired"))
	})
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the signed address was sent in the clear")
	}))
	t.Cleanup(plain.Close)
	unsigned := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Referer"); got != "" {
			t.Errorf("the host the storage sent the call on to was told %q", got)
		}
		w.WriteHeader(http.StatusForbidden)
	})
	sentOn := func(to *httptest.Server) *httptest.Server {
		return serveTLS(t, ca.issue(t, soon, "127.0.0.1"), func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, to.URL+"/log?sig=hunter2", http.StatusFound)
		})
	}
	looping := serveTLS(t, ca.issue(t, soon, "127.0.0.1"), func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.String(), http.StatusFound)
	})
	unasked := func(http.ResponseWriter, *http.Request) { t.Error("the storage was asked, its certificate refused") }
	other := serveTLS(t, ca.issue(t, soon, "logs.internal"), unasked)
	expired := serveTLS(t, ca.issue(t, time.Now().Add(-time.Hour), "127.0.0.1"), unasked)
	for _, tc := range []struct {
		name            string
		storage, failed *httptest.Server
		code            string
	}{
		{"nothing listening", gone, gone, "github.conn.refused"},
		{"refused by the storage", refusing, refusing, "github.log.failed"},
		{"a certificate for another name", other, other, "github.tls.name"},
		{"a certificate that expired", expired, expired, "github.tls.rejected"},
		{"sent on in a loop", looping, looping, "github.redirect.refused"},
		{"sent on to plain http", sentOn(plain), plain, "github.redirect.refused"},
		{"sent on to a port nothing listens on", sentOn(gone), gone, "github.conn.refused"},
		{"sent on to a server that refuses", sentOn(refusing), refusing, "github.log.failed"},
		{"sent on without the address it was signed at", sentOn(unsigned), unsigned, "github.log.failed"},
	} {
		ghe := githubServing(t, ca.issue(t, soon, "127.0.0.1"), tc.storage.URL+"/log?sig=hunter2")
		_, verr := reach(t, "github.log.get", plugin.Inputs{Caller: map[string]any{"url": ghe.URL, "ca-file": ca.file,
			"token": fakeToken, "repo": "o/r", "id": 9}})
		_, failed, _ := strings.Cut(tc.failed.URL, "://")
		if code(verr) != tc.code || !strings.Contains(verr.Message, failed) {
			t.Errorf("%s: %s, want %s naming %s", tc.name, told(verr), tc.code, failed)
		} else if strings.Contains(verr.Message+verr.Hint, "hunter2") {
			t.Errorf("%s: the refusal repeats the signature: %s", tc.name, told(verr))
		}
	}
}

// A CA that renews in place leaves its copies behind, and Go says an expired CA
// as it says an expired certificate: what the storage presented is not all
// there is to renew once ca-file is what vouches for it.
func TestAnExpiredCopyOfTheStoragesCAIsNotSaidToBeTheStorages(t *testing.T) {
	soon := time.Now().Add(time.Hour)
	ca, old := newAuthority(t), authorityUntil(t, time.Now().Add(-time.Hour))
	storage := serveTLS(t, old.issue(t, soon, "127.0.0.1"), func(http.ResponseWriter, *http.Request) {
		t.Error("the storage was asked, its certificate refused")
	})
	ghe := githubServing(t, ca.issue(t, soon, "127.0.0.1"), storage.URL+"/log?sig=s")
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
	_, verr := reach(t, "github.log.get", plugin.Inputs{Caller: map[string]any{"url": ghe.URL, "ca-file": both,
		"token": fakeToken, "repo": "o/r", "id": 9}})
	if code(verr) != "github.tls.ca.expired" || verr.Input != "ca-file" {
		t.Errorf("%s, want github.tls.ca.expired on ca-file", told(verr))
	}
}

// A proxy that wants a password of its own answers a call in the clear in
// GitHub's place, and no token given to GitHub is what it asks for.
//
// Go reads the operator's proxy from the environment once for a process, so the
// call is made in one of its own.
func TestAProxyThatWantsAPasswordIsNotReadAsGitHub(t *testing.T) {
	const behindAProxy = "TEST_BEHIND_A_PROXY"
	if os.Getenv(behindAProxy) != "" {
		_, verr := reach(t, "github.release.list", plugin.Inputs{Caller: map[string]any{"url": "http://ghe.internal/api/v3", "token": fakeToken, "repo": "o/r"}})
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
	if err != nil || !strings.HasPrefix(string(said), "github.proxy.auth.missing ") ||
		!strings.Contains(string(said), strings.TrimPrefix(proxy.URL, "http://")) {
		t.Errorf("%v: %s, want github.proxy.auth.missing naming the proxy", err, said)
	}
}
