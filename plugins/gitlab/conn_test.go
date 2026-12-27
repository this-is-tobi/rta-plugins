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
	"slices"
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

func newAuthority(t *testing.T) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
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
	return plugin.Inputs{Profile: values, ProfileName: "lab", Tunnel: plugin.TunnelKube, Coordinate: "kube:lab/gitlab/svc/gitlab:443"}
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
		{"no route to the host", dial(syscall.ENETUNREACH), "gitlab.conn.unreachable", "", "VPN"},
		{"nothing listening", dial(syscall.ECONNREFUSED), "gitlab.conn.refused", "", "is the server up"},
		{"a revoked certificate", sdktest.SystemVerdict("gitlab.internal", sdktest.VerdictRevoked), "gitlab.tls.rejected", "", "certificate is revoked"},
		{"a name that does not exist", lookup("gitlab.internal", true), "gitlab.host.unknown", "url", "gitlab.internal"},
		{"a resolver that failed", lookup("gitlab.internal", false), "gitlab.host.unknown", "", "gitlab.internal"},
		{"the proxy's name", lookup("proxy.corp", true), "gitlab.host.unknown", "", "proxy.corp"},
		{"anything else", io.ErrUnexpectedEOF, "gitlab.conn.failed", "", "unexpected EOF"},
	} {
		s, verr := connect(request(t, "gitlab.overview", plugin.Inputs{Caller: map[string]any{"url": "https://gitlab.internal/api/v4"}}))
		if verr != nil {
			t.Fatal(verr)
		}
		got := s.refused(&url.Error{Op: "Get", URL: "https://gitlab.internal/api/v4/user", Err: tc.err})
		if got.Code != tc.code || got.Input != tc.input || !strings.Contains(got.Message+" "+got.Hint, tc.says) {
			t.Errorf("%s: %s, want %s marking %q and saying %q", tc.name, told(got), tc.code, tc.input, tc.says)
		}
	}
}

// Through a forward the server's certificate is for the name it answers as
// and never for 127.0.0.1: the refusal names the setting that holds that
// name, and given it, the call reads the API where GitLab has it, since the
// host fills url with the forward's end and no path.
func TestASelfManagedInstanceIsReachedThroughAForward(t *testing.T) {
	ca := newAuthority(t)
	var asked []string
	srv := serveTLS(t, ca.issue(t, time.Now().Add(time.Hour), "gitlab.internal"), func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath()+" "+r.Header.Get("PRIVATE-TOKEN"))
		_, _ = w.Write([]byte(`[]`))
	})
	in := forwarded(map[string]any{"url": srv.URL, "ca-file": ca.file, "token": fakeToken, "project": "g/p"})

	_, verr := reach(t, "gitlab.release.list", in)
	if code(verr) != "gitlab.tls.forward" || !strings.Contains(verr.Hint, "--tls-server-name") || len(asked) != 0 {
		t.Fatalf("%s after %v, want gitlab.tls.forward naming --tls-server-name before any request", told(verr), asked)
	}

	in.Profile["tls-server-name"] = "gitlab.internal"
	if _, verr = reach(t, "gitlab.release.list", in); verr != nil {
		t.Fatalf("the name the certificate is for: %s", told(verr))
	}
	if want := "/api/v4/projects/g%2Fp/releases " + fakeToken; len(asked) != 1 || asked[0] != want {
		t.Errorf("asked %q, want %q", asked, want)
	}

	in.Profile["tls-server-name"] = "other.internal"
	if _, verr = reach(t, "gitlab.release.list", in); code(verr) != "gitlab.tls.name" || len(asked) != 1 {
		t.Errorf("another name: %s after %d requests, want gitlab.tls.name and no second one", told(verr), len(asked))
	}
}

// The API's own path is added only where it was lost: a url the operator wrote
// is the base it says, whatever GitLab is served under. The GraphQL API, which
// is found beside that path, is found through a forward as well.
func TestTheAPIsPathIsAddedOnlyThroughAForward(t *testing.T) {
	for _, tc := range []struct {
		name          string
		in            plugin.Inputs
		want, graphql string
	}{
		{"nothing stated", plugin.Inputs{}, "https://gitlab.com/api/v4", "https://gitlab.com/api/graphql"},
		{"under a relative root", plugin.Inputs{Caller: map[string]any{"url": "https://dev.internal/gitlab/api/v4/"}},
			"https://dev.internal/gitlab/api/v4", "https://dev.internal/gitlab/api/graphql"},
		{"a url with no path", plugin.Inputs{Caller: map[string]any{"url": "https://gitlab.internal"}}, "https://gitlab.internal", ""},
		{"a forward", forwarded(map[string]any{"url": "https://127.0.0.1:5000"}),
			"https://127.0.0.1:5000/api/v4", "https://127.0.0.1:5000/api/graphql"},
	} {
		s, verr := connect(request(t, "gitlab.overview", tc.in))
		if verr != nil {
			t.Errorf("%s: %s", tc.name, told(verr))
			continue
		}
		if graphql, _ := s.graphqlURL(); s.base != tc.want || graphql != tc.graphql {
			t.Errorf("%s: %s and %q, want %s and %q", tc.name, s.base, graphql, tc.want, tc.graphql)
		}
	}
}

// A setting the call would not read is refused before anything is sent.
func TestASettingTheCallWouldNotReadIsRefusedBeforeItIsMade(t *testing.T) {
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
		{"a CA beside http://", map[string]any{"url": srv.URL, "ca-file": ca.file}, "gitlab.tls.ca.unused", "ca-file"},
		{"a name beside http://", map[string]any{"url": srv.URL, "tls-server-name": "gitlab.internal"}, "gitlab.tls.name.unused", "tls-server-name"},
	} {
		tc.values["token"], tc.values["project"] = fakeToken, "g/p"
		_, verr := reach(t, "gitlab.release.list", plugin.Inputs{Caller: tc.values})
		if code(verr) != tc.code || verr.Input != tc.input {
			t.Errorf("%s: %s, want %s on %s", tc.name, told(verr), tc.code, tc.input)
		}
	}
}

// A url that cannot be used is refused without being repeated: it is refused
// for the credential somebody typed into it as well, and a refusal is printed
// and recorded. What it has to be is said whole, with the path an instance has
// its API at, since a url typed without it reads nothing.
func TestAURLThatCannotBeUsedIsNotRepeated(t *testing.T) {
	for name, tc := range map[string]struct{ url, says string }{
		"a password":                {"https://ann:hunter2@gitlab.internal/api/v4", "holds a user or a password"},
		"a token as the user":       {"https://hunter2@gitlab.internal/api/v4", "holds a user or a password"},
		"a token in the query":      {"https://gitlab.internal/api/v4?private_token=hunter2", "carries a query or a fragment"},
		"a token in the fragment":   {"https://gitlab.internal/api/v4#hunter2", "carries a query or a fragment"},
		"a password and a bad port": {"https://ann:hunter2@gitlab.internal:port/api/v4", "does not parse as a URL"},
		"a password with a percent": {"https://ann:hunter2%@gitlab.internal/api/v4", "does not parse as a URL"},
		"a password and no scheme":  {"ann:hunter2@gitlab.internal/api/v4", "is not an http:// or https:// URL"},
		"a password, not over http": {"ftp://ann:hunter2@gitlab.internal/api/v4", "is not an http:// or https:// URL"},
		"a token beside the host":   {"https://gitlab.internal;t=hunter2/api/v4", "holds a setting beside its host"},
		"no scheme":                 {"gitlab.internal/api/v4", "is not an http:// or https:// URL"},
		"no host":                   {"https:///api/v4", "names no host"},
	} {
		_, verr := reach(t, "gitlab.release.list", plugin.Inputs{Caller: map[string]any{"url": tc.url, "token": fakeToken, "project": "g/p"}})
		if code(verr) != "gitlab.url.invalid" || verr.Input != "url" || verr.Message != "--url "+tc.says ||
			!strings.Contains(verr.Hint, "https://<host>/api/v4") {
			t.Errorf("%s: %s, want gitlab.url.invalid saying --url %s and where an instance has its API", name, told(verr), tc.says)
		}
		if strings.Contains(told(verr), "hunter2") || strings.Contains(told(verr), "gitlab.internal") {
			t.Errorf("%s: the refusal repeats the url: %s", name, told(verr))
		}
	}
}

// A redirect within the address the operator named is followed with the token,
// as GitLab answers for a project that moved; one that would send a write
// again as a read is not, or a cancel nobody received would read as one that
// succeeded.
func TestARedirectIsFollowedOnlyWhereTheCallStaysWhatItWas(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.EscapedPath()+" "+r.Header.Get("PRIVATE-TOKEN"))
		if rest, moved := strings.CutPrefix(r.URL.EscapedPath(), "/projects/old%2Fname"); moved {
			http.Redirect(w, r, "/projects/7"+rest, http.StatusMovedPermanently)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/releases") {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	in := plugin.Inputs{Caller: map[string]any{"url": srv.URL, "token": fakeToken, "project": "old/name", "id": 9}}
	if _, verr := reach(t, "gitlab.release.list", in); verr != nil {
		t.Fatalf("a project that moved: %s", told(verr))
	}
	if want := "GET /projects/7/releases " + fakeToken; len(asked) != 2 || asked[1] != want {
		t.Errorf("asked %q, want the second to be %q", asked, want)
	}
	asked = nil
	_, verr := reach(t, "gitlab.pipeline.cancel", in)
	// The pipeline is read before it is cancelled, and that read is followed.
	writes := slices.DeleteFunc(slices.Clone(asked), func(r string) bool { return strings.HasPrefix(r, "GET ") })
	if code(verr) != "gitlab.redirect.refused" || len(writes) != 1 {
		t.Errorf("%s after %q, want gitlab.redirect.refused after the one POST", told(verr), asked)
	}
}

// An address that sends the whole API on, to https as the front of a
// self-managed instance does or to another host, is refused with the url to
// give instead: one that reads the API when it is typed as it is written, so
// with the path the API is at now, which is not always the one it was asked at.
func TestTheURLARedirectIsRefusedWithReadsTheAPI(t *testing.T) {
	ca := newAuthority(t)
	var at string
	gitlab := serveTLS(t, ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1", "localhost"), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != at+"/projects/g%2Fp/releases" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
	for name, to := range map[string]string{"https": gitlab.URL, "another host": strings.Replace(gitlab.URL, "127.0.0.1", "localhost", 1)} {
		for _, path := range []struct{ asked, now string }{{"/dev/api/v4", "/dev/api/v4"}, {"/dev/api/v4", "/api/v4"}, {"/api/v4", "/dev/api/v4"},
			{"", "/api/v4"}, {"/api/v4", "/d%65v%2Fops/api/v4"}} {
			at = path.now
			front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, to+path.now+strings.TrimPrefix(r.URL.RequestURI(), path.asked), http.StatusMovedPermanently)
			}))
			t.Cleanup(front.Close)
			in := map[string]any{"url": front.URL + path.asked, "token": fakeToken, "project": "g/p"}
			_, verr := reach(t, "gitlab.release.list", plugin.Inputs{Caller: in})
			if code(verr) != "gitlab.redirect.refused" || strings.Contains(verr.Hint, "the REST API's base") {
				t.Errorf("%s, from %q to %q: %s, want gitlab.redirect.refused with the url alone", name, path.asked, path.now, told(verr))
				continue
			}
			_, rest, _ := strings.Cut(verr.Hint, "--url ")
			in["url"], in["ca-file"] = strings.TrimRight(strings.Fields(rest + " none")[0], ";"), ca.file
			if _, verr := reach(t, "gitlab.release.list", plugin.Inputs{Caller: in}); verr != nil {
				t.Errorf("%s, from %q to %q: --url %s, as the hint said: %s", name, path.asked, path.now, in["url"], told(verr))
			}
		}
	}
}

// The GraphQL API is beside the path url names and not below it. Sent on where
// it was asked, it is on the same instance under another address, and the url
// to give is the REST API's there.
func TestTheGraphQLAPISentOnGivesTheRESTAPIsURL(t *testing.T) {
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://gitlab.internal"+r.URL.RequestURI(), http.StatusMovedPermanently)
	}))
	t.Cleanup(front.Close)
	s, verr := connect(request(t, "gitlab.overview", plugin.Inputs{Caller: map[string]any{"url": front.URL + "/dev/api/v4"}}))
	if verr != nil {
		t.Fatal(told(verr))
	}
	if verr = s.graphql(context.Background(), "{}", nil, nil); code(verr) != "gitlab.redirect.refused" ||
		!strings.Contains(verr.Hint, "--url https://gitlab.internal/dev/api/v4;") {
		t.Errorf("%s, want gitlab.redirect.refused offering https://gitlab.internal/dev/api/v4", told(verr))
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
	values := map[string]any{"url": front.URL + "/api/v4", "token": fakeToken, "project": "g/p"}
	for name, at := range map[string]string{"another host": "https://sso.internal", "https": strings.Replace(front.URL, "http://", "https://", 1)} {
		to = at + "/users/sign_in?state=hunter2"
		_, verr := reach(t, "gitlab.release.list", plugin.Inputs{Caller: values})
		if code(verr) != "gitlab.redirect.refused" || !strings.Contains(verr.Message, at) || !strings.Contains(verr.Hint, "--url is the REST API's base") ||
			strings.Contains(verr.Hint, "directly") || strings.Contains(verr.Hint, at) || strings.Contains(told(verr), "hunter2") {
			t.Errorf("%s: %s, want gitlab.redirect.refused naming %s and offering no url", name, told(verr), at)
		}
	}
	to = strings.Replace(front.URL, "http://", "https://", 1) + "/users/sign_in?state=hunter2"
	forward := forwarded(map[string]any{"url": front.URL, "token": fakeToken})
	forward.Caller = map[string]any{"project": "g/p"}
	if _, verr := reach(t, "gitlab.release.list", forward); code(verr) != "gitlab.redirect.refused" || !strings.Contains(verr.Hint, "tunnel-tls: true") ||
		strings.Contains(verr.Hint, "--url") {
		t.Errorf("to https through a forward: %s, want gitlab.redirect.refused naming tunnel-tls and not --url", told(verr))
	}
}

// Go says a redirect or a header it could not parse in words that quote it, and
// any other failure with the address of the request that failed, which a
// redirect within the instance may have signed. None is repeated: whoever holds
// a signed address reads what it opens.
func TestAnAddressAServerGaveIsNeverRepeated(t *testing.T) {
	var to string
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dropped" {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(gitlab.Close)
	for _, tc := range []struct{ name, id, to, code string }{
		{"no address", "gitlab.release.list", "https://ann:hunter2@logs.internal:9x/", "gitlab.redirect.refused"},
		{"no address for a log", "gitlab.log.get", "https://logs.internal:9x/log?sig=hunter2", "gitlab.redirect.refused"},
		{"no header for a log", "gitlab.log.get", "https://logs.internal/log?sig=hunter2\x01", "gitlab.response.malformed"},
		{"dropped after a redirect", "gitlab.log.get", "/dropped?sig=hunter2", "gitlab.conn.failed"},
	} {
		to = tc.to
		_, verr := reach(t, tc.id, plugin.Inputs{Caller: map[string]any{"url": gitlab.URL, "token": fakeToken, "project": "g/p", "id": 9}})
		if code(verr) != tc.code || !strings.Contains(verr.Message, gitlab.URL) {
			t.Errorf("%s: %s, want %s naming %s", tc.name, told(verr), tc.code, gitlab.URL)
		}
		if strings.Contains(told(verr), "hunter2") {
			t.Errorf("%s: the refusal repeats the address: %s", tc.name, told(verr))
		}
	}
}

// A server asked in the clear on a port that speaks TLS says so in a 400, which
// is no fault of the request: what it wants is an https:// url, or the
// profile's word that the far end of its forward speaks TLS. A write is told
// the same, and not that the token lacks a scope.
func TestAnInstanceThatSpeaksOnlyTLSIsSaidToBeOne(t *testing.T) {
	srv := serveTLS(t, newAuthority(t).issue(t, time.Now().Add(time.Hour), "gitlab.internal"), func(http.ResponseWriter, *http.Request) {
		t.Error("the call was read as one over TLS")
	})
	at := strings.Replace(srv.URL, "https://", "http://", 1)
	through := forwarded(map[string]any{"url": at, "token": fakeToken})
	through.Caller = map[string]any{"project": "g/p", "id": 9}
	for _, tc := range []struct {
		name string
		in   plugin.Inputs
		says string
	}{
		{"directly", plugin.Inputs{Caller: map[string]any{"url": at, "token": fakeToken, "project": "g/p", "id": 9}}, "an https:// URL"},
		{"through a forward", through, "tunnel-tls: true"},
	} {
		for _, id := range []string{"gitlab.release.list", "gitlab.pipeline.cancel", "gitlab.log.get"} {
			if _, verr := reach(t, id, tc.in); code(verr) != "gitlab.tls.expected" || !strings.Contains(verr.Hint, tc.says) {
				t.Errorf("%s, %s: %s, want gitlab.tls.expected saying %q", id, tc.name, told(verr), tc.says)
			}
		}
	}
}

// endsAtOnce, in the environment of a test that is run in a process of its own, has it end
// with its answer. With the race detector a program otherwise waits a second before it
// exits, for what its goroutines may still do: here that is nothing, the one call being over.
const endsAtOnce = "GORACE=atexit_sleep_ms=0"

// An https:// proxy presents a certificate of its own before the instance's is
// seen. One that does not verify is said to be the proxy's, with ways past it
// that work, and never handed to the host: kept as GitLab's, it would vouch for
// the proxy when it answers as GitLab, and be sent the token. Beside an http://
// url it is the one certificate the call meets, and the CA in ca-file is what
// vouches for it: named, it is where a proxy's own CA goes, and this machine's
// trust store, which it stands in for, is not. With no such proxy in the way
// nothing would read that CA, and it is refused.
//
// Go reads the operator's proxy from the environment once for a process, so each
// call is made in one of its own.
func TestAProxysCertificateIsNeverTakenForGitLabs(t *testing.T) {
	const over, file, trusted = "TEST_SCHEME", "ca.pem", "trusted.der"
	const plain, secure = "http://gitlab.internal/api/v4", "https://gitlab.internal/api/v4"
	if scheme := os.Getenv(over); scheme != "" {
		at := plain
		if scheme == "https" {
			at = secure
		}
		in := map[string]any{"url": at, "token": fakeToken}
		if _, err := os.Stat(file); err == nil {
			in["ca-file"] = file
		}
		var kept [][]byte
		if der, err := os.ReadFile(trusted); err == nil {
			kept = append(kept, der)
		}
		s, verr := connect(request(t, "gitlab.overview", plugin.Inputs{Caller: in}, kept...))
		if verr == nil {
			verr = s.get(context.Background(), "user", nil, nil)
		}
		if verr != nil {
			fmt.Printf("%d presented: %s\n", len(verr.Presented), told(verr))
		}
		return
	}
	this, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	through := func(proxy, at, caFile string, server []byte) string {
		scheme, _, _ := strings.Cut(at, "://")
		cmd := exec.Command(this, "-test.run=^"+t.Name()+"$")
		cmd.Dir = t.TempDir()
		cmd.Env = []string{endsAtOnce, "HOME=" + cmd.Dir, "HTTP_PROXY=" + proxy, "HTTPS_PROXY=" + proxy, over + "=" + scheme}
		if caFile != "" {
			if err := os.Symlink(caFile, filepath.Join(cmd.Dir, file)); err != nil {
				t.Fatal(err)
			}
		}
		if server != nil {
			if err := os.WriteFile(filepath.Join(cmd.Dir, trusted), server, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		said, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%v: %s", err, said)
		}
		answer, _, _ := strings.Cut(strings.TrimSuffix(string(said), "PASS\n"), "\n")
		return answer
	}
	ca, soon := newAuthority(t), time.Now().Add(time.Hour)
	good, strange := ca.issue(t, soon, "127.0.0.1"), newAuthority(t).issue(t, soon, "127.0.0.1")
	for _, tc := range []struct {
		name, url, file string
		proxy           tls.Certificate
		trusted         []byte
		code            string
		says, never     string
	}{
		{"http, the CA that issued it", plain, ca.file, good, nil, "", "", ""},
		{"http, another CA", plain, ca.file, strange, nil, "gitlab.proxy.tls", "belongs in --ca-file", "belongs in this machine's"},
		{"http, no CA", plain, "", good, nil, "gitlab.proxy.tls", "belongs in this machine's own trust store", "--ca-file"},
		{"http, expired", plain, ca.file, ca.issue(t, time.Now().Add(-time.Hour), "127.0.0.1"), nil, "gitlab.proxy.tls", "renewed", "--ca-file"},
		{"http, for another name", plain, ca.file, ca.issue(t, soon, "proxy.corp"), nil, "gitlab.proxy.tls", "reissued", "--ca-file"},
		{"https, nothing vouches for it", secure, "", good, nil, "gitlab.proxy.tls", "an http:// proxy carries the call", "--ca-file"},
		{"https, beside an instance trusted on first use", secure, "", good, newAuthority(t).issue(t, soon, "gitlab.internal").Certificate[0],
			"gitlab.proxy.tls", "an http:// proxy carries the call", "--ca-file"},
	} {
		proxy := serveTLS(t, tc.proxy, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.String() != plain+"/user" || tc.code != "" {
				t.Errorf("%s: the proxy was asked %s %s", tc.name, r.Method, r.URL)
			}
			_, _ = w.Write([]byte(`{}`))
		})
		said := through(proxy.URL, tc.url, tc.file, tc.trusted)
		if tc.code == "" {
			if said != "" {
				t.Errorf("%s: %s, want the call carried", tc.name, said)
			}
		} else if !strings.HasPrefix(said, "0 presented: "+tc.code+" ") || !strings.Contains(said, ": the proxy ") ||
			!strings.Contains(said, "NO_PROXY naming gitlab.internal ") || !strings.Contains(said, tc.says) || strings.Contains(said, tc.never) {
			t.Errorf("%s: %q, want %s, the proxy named, %s and not %s, the way round it, and no certificate to keep",
				tc.name, said, tc.code, tc.says, tc.never)
		}
	}
	if said := through("http://proxy.internal:3128", plain, ca.file, nil); !strings.HasPrefix(said, "0 presented: gitlab.tls.ca.unused ") {
		t.Errorf("a CA beside an http:// proxy, which presents no certificate: %q, want gitlab.tls.ca.unused", said)
	}
}

// A log is read with the same client as everything else: PRIVATE-TOKEN is a
// header Go's client carries through any redirect, so one to another host is
// refused here too, and the far side never sees a request.
func TestAJobLogStaysOnTheInstance(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the other host was reached, with PRIVATE-TOKEN %q", r.Header.Get("PRIVATE-TOKEN"))
	}))
	t.Cleanup(far.Close)
	near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, far.URL+"/log", http.StatusFound)
	}))
	t.Cleanup(near.Close)
	_, verr := reach(t, "gitlab.log.get", plugin.Inputs{Caller: map[string]any{"url": near.URL, "token": fakeToken, "project": "g/p", "id": 9}})
	if code(verr) != "gitlab.redirect.refused" {
		t.Errorf("%s, want gitlab.redirect.refused", told(verr))
	}
}

// A server whose certificate nothing here vouches for is refused with what it
// presented, for the operator to trust, and reached once they have. Not beside
// a CA they named, which is the only one that vouches for it then.
func TestAnInstancesOwnCertificateCanBeTrusted(t *testing.T) {
	cert := newAuthority(t).issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	srv := serveTLS(t, cert, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	in := plugin.Inputs{Caller: map[string]any{"url": srv.URL, "token": fakeToken, "project": "g/p"}}
	_, verr := reach(t, "gitlab.release.list", in)
	if code(verr) != "gitlab.tls.untrusted" || len(verr.Presented) != 1 {
		t.Fatalf("%s, want gitlab.tls.untrusted presenting its certificate", told(verr))
	}
	if _, verr = reach(t, "gitlab.release.list", in, verr.Presented...); verr != nil {
		t.Errorf("the certificate trusted: %s", told(verr))
	}
	in.Caller["ca-file"] = newAuthority(t).file
	if _, verr = reach(t, "gitlab.release.list", in); code(verr) != "gitlab.tls.untrusted" || verr.Input != "ca-file" ||
		len(verr.Presented) != 0 || strings.Contains(verr.Hint, "proxy") {
		t.Errorf("a CA that is not its own: %s, presenting %d certificates; want gitlab.tls.untrusted on ca-file, none to trust past it and no proxy named",
			told(verr), len(verr.Presented))
	}
}

// A proxy that wants a password of its own answers a call in the clear in
// GitLab's place, and no token given to GitLab is what it asks for.
//
// Go reads the operator's proxy from the environment once for a process, so the
// call is made in one of its own.
func TestAProxyThatWantsAPasswordIsNotReadAsGitLab(t *testing.T) {
	const behindAProxy = "TEST_BEHIND_A_PROXY"
	if os.Getenv(behindAProxy) != "" {
		_, verr := reach(t, "gitlab.release.list", plugin.Inputs{Caller: map[string]any{"url": "http://gitlab.internal/api/v4", "token": fakeToken, "project": "g/p"}})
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
	cmd.Env = []string{endsAtOnce, "HOME=" + t.TempDir(), behindAProxy + "=yes", "HTTP_PROXY=" + proxy.URL}
	said, err := cmd.CombinedOutput()
	if err != nil || !strings.HasPrefix(string(said), "gitlab.proxy.auth.missing ") ||
		!strings.Contains(string(said), strings.TrimPrefix(proxy.URL, "http://")) {
		t.Errorf("%v: %s, want gitlab.proxy.auth.missing naming the proxy", err, said)
	}
}
