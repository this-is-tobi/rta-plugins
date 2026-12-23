package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// authority is a CA made for one test, and the file ca-file names it by.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	file string
}

func soon() time.Time { return time.Now().Add(time.Hour) }

func newAuthority(t *testing.T) *authority { return authorityUntil(t, soon()) }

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
	return &authority{cert: cert, key: key,
		file: fileHolding(t, "ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))}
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
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func serve(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func noCollections(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(envelope(`{"collections":[]}`)))
}

// unreached is a server no request may arrive at.
func unreached(t *testing.T) http.HandlerFunc {
	return func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("%s %s arrived, with the api-key %q", r.Method, r.URL.Path, r.Header.Get("api-key"))
	}
}

// wholeInstance answers every request the capabilities make about docs, and
// holds each to the key and the snapshot to its bytes.
func wholeInstance(t *testing.T, key string) http.HandlerFunc {
	routes := instanceRoutes()
	routes["/collections/docs/cluster"] = fxShardsSolo
	routes["/collections/docs/points/count"] = envelope(`{"count":3}`)
	routes["/collections/docs/points/scroll"] = envelope(`{"points":[]}`)
	routes["/collections/docs/snapshots"] = envelope(`{"name":"s.snapshot","size":5}`)
	routes["/collections/docs/snapshots/s.snapshot"] = snapshotBytes
	routes["/collections/docs/snapshots/upload"] = envelope(`true`)
	return func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("api-key"); got != key {
			t.Errorf("%s %s came with the api-key %q", r.Method, r.URL.Path, got)
		}
		body, ok := routes[r.URL.Path]
		switch {
		case !ok:
			t.Errorf("%s %s is no request of a Qdrant", r.Method, r.URL.EscapedPath())
			w.WriteHeader(http.StatusNotFound)
			return
		case r.Method == http.MethodDelete:
			body = envelope(`true`)
		case strings.HasSuffix(r.URL.Path, "/upload"):
			if got := uploaded(t, r); got != snapshotBytes {
				t.Errorf("the upload carried %q, want the snapshot", got)
			}
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/points/"):
			if sent, _ := io.ReadAll(r.Body); len(sent) == 0 {
				t.Errorf("%s arrived without its body", r.URL.Path)
			}
		}
		_, _ = w.Write([]byte(body))
	}
}

const snapshotBytes = "the bytes of a snapshot"

func uploaded(t *testing.T, r *http.Request) string {
	t.Helper()
	f, _, err := r.FormFile("snapshot")
	if err != nil {
		t.Errorf("the upload is no form: %v", err)
		return ""
	}
	raw, _ := io.ReadAll(f)
	return string(raw)
}

// made is a value no other text holds, for a key or a password whose place in
// an answer is looked for.
func made(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(raw)
}

// given is conn with what else id is given, so that every capability can be
// asked for real.
func given(t *testing.T, id string, conn map[string]any) map[string]any {
	t.Helper()
	values := map[string]any{}
	for name, value := range conn {
		values[name] = value
	}
	switch id {
	case "qdrant.overview", "qdrant.collection.list":
		return values
	case "qdrant.dump":
		values["out"] = filepath.Join(t.TempDir(), "docs.snapshot")
	case "qdrant.restore":
		values["file"], values["replace"] = fileHolding(t, "docs.snapshot", snapshotBytes), true
	}
	values["collection"] = "docs"
	return values
}

// reach runs id as the host does: in's values resolved over the declared
// defaults, the tunnel in names opened, and trusted what the operator trusted
// for the server on first use.
func reach(t *testing.T, id string, in plugin.Inputs, trusted ...[]byte) (view.View, *view.Error) {
	t.Helper()
	c := capabilityOf(t, id)
	r := plugin.ResolveRequest(c, in, false, false).WithSurface(plugin.SurfaceCLI).WithTrusted(trusted)
	v, err := c.Run(t.Context(), r)
	return v, view.AsError(err, "qdrant.test.uncoded")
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

// Where a call goes, how the server there is checked and what is sent to it are
// the operator's on every capability: an agent that could name any of them
// would choose where the key goes.
func TestTheConnectionIsTheOperatorsOnEveryCapability(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		for _, name := range []string{"url", "ca-file", "tls-server-name", "api-key"} {
			i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == name })
			if i < 0 || !c.Inputs[i].Local {
				t.Errorf("%s: %s is not declared, or an agent can name it", c.ID, name)
			}
		}
	}
}

// A configuration written when an instance was an address and a TLS switch is
// told what reads both now, in url's own words: an example with a scheme and a
// port, since the one it replaces had neither to choose.
func TestAConfigurationWithTheOldSettingsIsToldTheNewOne(t *testing.T) {
	p := Plugin()
	for _, old := range []string{"address", "tls"} {
		if got := p.Renamed[old]; got != "url" {
			t.Errorf("%s is said to be %q now, want url", old, got)
		}
		for _, c := range p.Capabilities {
			for _, f := range c.Inputs {
				if f.Name == old || f.Config == old {
					t.Errorf("%s still reads %s", c.ID, old)
				}
			}
		}
	}
	for _, f := range connFields() {
		if f.Name == "url" && (!strings.Contains(f.Help, "https://qdrant.internal:6333") || !strings.Contains(f.Help, "6334")) {
			t.Errorf("url says %q, want a whole url by example and the port it is not", f.Help)
		}
	}
}

// Each way a call fails short of an answer is its own refusal, from servers
// that fail that way: what is wrong is the port, the scheme, the CA, the
// certificate or the file, and each sends its reader somewhere else.
func TestWhatStopsACallIsNamedForWhatItIs(t *testing.T) {
	ca, past := newAuthority(t), time.Now().Add(-time.Hour)
	secure := serveTLS(t, ca.issue(t, soon(), "127.0.0.1"), noCollections).URL
	named := serveTLS(t, ca.issue(t, soon(), "vectors.example.internal"), noCollections).URL
	expired := serveTLS(t, ca.issue(t, past, "127.0.0.1"), noCollections).URL
	plain := serve(t, noCollections).URL
	gone, _ := refusedDial(t)
	for _, tc := range []struct {
		name        string
		values      map[string]any
		code, input string
		says        string
	}{
		{"nothing listening", map[string]any{"url": "http://" + gone}, "qdrant.conn.refused", "", "is --url right?"},
		{"a server that wants TLS, in the clear", map[string]any{"url": strings.Replace(secure, "https:", "http:", 1)},
			"qdrant.tls.expected", "", "--url names the scheme"},
		{"a plain server, over TLS", map[string]any{"url": strings.Replace(plain, "http:", "https:", 1)},
			"qdrant.tls.unexpected", "", "--url names the port: the one Qdrant serves HTTPS on"},
		{"a CA nobody named", map[string]any{"url": secure}, "qdrant.tls.untrusted", "", "belongs in --ca-file"},
		{"a CA that is not the server's", map[string]any{"url": secure, "ca-file": newAuthority(t).file},
			"qdrant.tls.untrusted", "ca-file", "does not vouch for"},
		{"a CA whose copy expired", map[string]any{"url": secure, "ca-file": authorityUntil(t, past).file},
			"qdrant.tls.ca.expired", "ca-file", "names a copy"},
		{"a certificate for another name", map[string]any{"url": named, "ca-file": ca.file},
			"qdrant.tls.name", "", "vectors.example.internal, not for 127.0.0.1"},
		{"a name the certificate is not for", map[string]any{"url": named, "ca-file": ca.file, "tls-server-name": "other.internal"},
			"qdrant.tls.name", "", "not for other.internal"},
		{"a certificate that expired", map[string]any{"url": expired, "ca-file": ca.file},
			"qdrant.tls.rejected", "", "expired"},
		{"a CA file that is not there", map[string]any{"url": secure, "ca-file": filepath.Join(t.TempDir(), "gone.pem")},
			"qdrant.tls.ca.unreadable", "ca-file", "no such file"},
		{"a CA file with no PEM in it", map[string]any{"url": secure, "ca-file": fileHolding(t, "ca.pem", "nothing\n")},
			"qdrant.tls.ca.invalid", "ca-file", "holds no PEM certificate"},
		{"the name the certificate is for", map[string]any{"url": named, "ca-file": ca.file,
			"tls-server-name": "vectors.example.internal"}, "", "", ""},
	} {
		_, verr := reach(t, "qdrant.collection.list", plugin.Inputs{Caller: tc.values})
		if tc.code == "" {
			if verr != nil {
				t.Errorf("%s: %s, want an answer", tc.name, told(verr))
			}
			continue
		}
		if code(verr) != tc.code || verr.Input != tc.input || !strings.Contains(told(verr), tc.says) {
			t.Errorf("%s: %s, want %s marking %q and saying %q", tc.name, told(verr), tc.code, tc.input, tc.says)
		}
	}
}

// The failures no server of a test can make: the resolver's, the network's and
// a proxy's. A name that does not exist is url's to correct; a resolver that
// failed says nothing of the name, and a proxy's name is not in url at all. The
// gRPC port is no answer to a proxy that is down, and a wait that ran out is as
// often a count of a collection with no index as a server that is gone.
func TestAFailureOnTheWayNamesTheSettingOnlyWhenItHoldsTheFault(t *testing.T) {
	lookup := func(name string, notFound bool) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: name, IsNotFound: notFound}}
	}
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	r := req(t, "qdrant.overview", map[string]any{"url": "https://qdrant.internal:6333/search"})
	for _, tc := range []struct {
		name              string
		err               error
		code, input, says string
	}{
		{"a name that does not exist", lookup("qdrant.internal", true), "qdrant.host.unknown", "url", `"qdrant.internal"`},
		{"a resolver that failed", lookup("qdrant.internal", false), "qdrant.host.unknown", "", `"qdrant.internal"`},
		{"the proxy's name", lookup("proxy.corp", true), "qdrant.host.unknown", "", `"proxy.corp"`},
		{"a proxy that is down", &net.OpError{Op: "proxyconnect", Net: "tcp", Err: refused}, "qdrant.conn.refused", "", "is the proxy up?"},
		{"no answer in time", context.DeadlineExceeded, "qdrant.timeout", "", "large collection with no index"},
		{"anything else", io.ErrUnexpectedEOF, "qdrant.conn.failed", "", "unexpected EOF"},
	} {
		got := classify(&url.Error{Op: "Get", URL: "https://qdrant.internal:6333/search/cluster", Err: tc.err}, r)
		if got.Code != tc.code || got.Input != tc.input || !strings.Contains(told(got), tc.says) {
			t.Errorf("%s: %s, want %s marking %q and saying %q", tc.name, told(got), tc.code, tc.input, tc.says)
		}
		if strings.Contains(got.Hint, "6334") {
			t.Errorf("%s: %s is sent to look at the gRPC port", tc.name, told(got))
		}
	}
}

// A TLS port that speaks HTTP answers a call in the clear with a 400 of its
// own, which read as the API's sent its reader to the page of every input. Only
// a 400, and only to a call that went out in the clear: any other answer may
// quote the same words.
func TestA400FromATLSPortIsTheSchemesAndAnyOtherIsTheInstances(t *testing.T) {
	nginx := "<html><center>The plain HTTP request was sent to HTTPS port</center></html>"
	for _, tc := range []struct {
		name, at string
		status   int
		body     string
		want     string
	}{
		{"nginx's", "http://qdrant.internal:443", http.StatusBadRequest, nginx, "qdrant.tls.expected"},
		{"the instance's own", "http://qdrant.internal:6333", http.StatusBadRequest,
			`{"status":{"error":"Wrong input: Not existing vector name"}}`, "qdrant.request.failed"},
		{"the same words over TLS", "https://qdrant.internal:6333", http.StatusBadRequest, nginx, "qdrant.request.failed"},
		{"the same words in a 500", "http://qdrant.internal:6333", http.StatusInternalServerError, nginx, "qdrant.request.failed"},
	} {
		got := classifyStatus(tc.status, []byte(tc.body), req(t, "qdrant.overview", map[string]any{"url": tc.at}))
		if got.Code != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, told(got), tc.want)
		}
	}
}

// An instance behind a reverse proxy at a prefix is a url with a path, which an
// address had no way to say. Every request of every capability goes under it,
// the snapshot's transfers among them, with a trailing slash or without, and
// the restore a dump names goes back there.
func TestAnInstanceAtAPathOfAProxyIsReachedWhole(t *testing.T) {
	const prefix = "/search/vectors"
	for _, written := range []string{prefix, prefix + "/"} {
		key := made(t)
		instance := http.StripPrefix(prefix, wholeInstance(t, key))
		var mu sync.Mutex
		var asked []string
		proxy := serve(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			asked = append(asked, r.Method+" "+r.URL.EscapedPath())
			mu.Unlock()
			if !strings.HasPrefix(r.URL.EscapedPath(), prefix+"/") {
				t.Errorf("%s %s is outside the path the url names", r.Method, r.URL.EscapedPath())
			}
			instance.ServeHTTP(w, r)
		})
		for _, c := range Plugin().Capabilities {
			v, verr := reach(t, c.ID, plugin.Inputs{Caller: given(t, c.ID, map[string]any{"url": proxy.URL + written, "api-key": key})})
			if verr != nil {
				t.Errorf("%s at %s: %s", c.ID, written, told(verr))
			} else if c.ID == "qdrant.dump" && !strings.HasSuffix(pairValue(t, v, "restore with"), " --url "+proxy.URL+written) {
				t.Errorf("the restore a dump names is %q, want the url whole", pairValue(t, v, "restore with"))
			}
		}
		for _, want := range []string{"GET /", "GET /cluster", "GET /collections", "POST /collections/docs/points/scroll",
			"POST /collections/docs/snapshots", "GET /collections/docs/snapshots/s.snapshot",
			"DELETE /collections/docs/snapshots/s.snapshot", "POST /collections/docs/snapshots/upload"} {
			method, path, _ := strings.Cut(want, " ")
			if !slices.Contains(asked, method+" "+prefix+path) {
				t.Errorf("%s was never asked at %s: %v", want, written, asked)
			}
		}
	}
}

// What a path of the url or a collection's name escapes is asked for as it is
// written: neither is one more segment than it was.
func TestARequestJoinsItsPathToTheURLs(t *testing.T) {
	for _, tc := range []struct{ at, path, want string }{
		{"http://qdrant.internal:6333", "/", "http://qdrant.internal:6333/"},
		{"https://proxy.internal/qdrant/", "/cluster", "https://proxy.internal/qdrant/cluster"},
		{"https://proxy.internal/team%2Fsearch", pathFor("/collections/%s", "a/b"),
			"https://proxy.internal/team%2Fsearch/collections/a%2Fb"},
		{"http://[::1]:6333", "/collections", "http://[::1]:6333/collections"},
	} {
		got, verr := newRequest(t.Context(), req(t, "qdrant.overview", map[string]any{"url": tc.at}), http.MethodGet, tc.path, nil)
		if verr != nil {
			t.Errorf("%s and %s: %s", tc.at, tc.path, told(verr))
		} else if got.URL.String() != tc.want {
			t.Errorf("%s and %s are asked for as %s, want %s", tc.at, tc.path, got.URL, tc.want)
		}
	}
}

// The host fills url with the forward's end, over http:// unless the profile's
// connection says `tunnel-tls: true`: the scheme alone says whether the far end
// speaks TLS, and each way it can be wrong is told in the words of that
// connection, which is where it is put right.
func TestThroughAForwardTheSchemeSaysWhetherTheFarEndSpeaksTLS(t *testing.T) {
	ca := newAuthority(t)
	const name = "qdrant.search.svc"
	secure := serveTLS(t, ca.issue(t, soon(), name), noCollections)
	plain := serve(t, noCollections)
	inTheClear, overTLS := "http://"+secure.Listener.Addr().String(), "https://"+plain.Listener.Addr().String()
	for _, tunnel := range []plugin.Tunnel{plugin.TunnelKube, plugin.TunnelSSH} {
		for _, tc := range []struct {
			name       string
			values     map[string]any
			code, says string
		}{
			{"a plain far end", map[string]any{"url": plain.URL}, "", ""},
			{"tunnel-tls, with the name to check", map[string]any{"url": secure.URL, "ca-file": ca.file, "tls-server-name": name}, "", ""},
			{"tunnel-tls, with no name", map[string]any{"url": secure.URL, "ca-file": ca.file}, "qdrant.tls.forward", "--tls-server-name"},
			{"a far end that speaks TLS and nothing says so", map[string]any{"url": inTheClear},
				"qdrant.tls.expected", "`tunnel-tls: true` on that connection"},
			{"a CA and a name, and no tunnel-tls", map[string]any{"url": inTheClear, "ca-file": ca.file, "tls-server-name": name},
				"qdrant.tls.ca.unused", "`tunnel-tls: true` on that connection"},
			{"a name alone, and no tunnel-tls", map[string]any{"url": inTheClear, "tls-server-name": name},
				"qdrant.tls.name.unused", "`tunnel-tls: true` on that connection"},
			{"tunnel-tls, for a plain far end", map[string]any{"url": overTLS},
				"qdrant.tls.unexpected", "take `tunnel-tls: true` off that connection"},
		} {
			_, verr := reach(t, "qdrant.collection.list", plugin.Inputs{Profile: tc.values, ProfileName: "lab", Tunnel: tunnel})
			if code(verr) != tc.code || !strings.Contains(told(verr), tc.says) {
				t.Errorf("%s: %s: %s, want %q saying %q", tunnel, tc.name, told(verr), tc.code, tc.says)
			}
			if at, _ := tc.values["url"].(string); verr != nil && strings.Contains(told(verr), strings.SplitN(at, "://", 2)[1]) {
				t.Errorf("%s: %s: %s names the end of the forward, which closed with the call", tunnel, tc.name, told(verr))
			}
		}
	}
}

// What checks a server, named beside a url in the clear, is a mistake about to
// send the key unprotected: each turned TLS on by itself before the url had a
// scheme to say it with. Nothing is sent, by any capability, a dry run among
// them.
func TestACheckBesideAURLInTheClearIsRefusedBeforeAnythingIsSent(t *testing.T) {
	instance := serve(t, unreached(t))
	key := made(t)
	for _, c := range Plugin().Capabilities {
		for setting, want := range map[string]string{"ca-file": "qdrant.tls.ca.unused", "tls-server-name": "qdrant.tls.name.unused"} {
			values := given(t, c.ID, map[string]any{"url": instance.URL, "api-key": key, setting: "qdrant.internal"})
			for _, dry := range []bool{false, true} {
				_, err := c.Run(t.Context(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), dry, false))
				verr := view.AsError(err, "qdrant.test.uncoded")
				if code(verr) != want || verr.Input != setting || !strings.Contains(verr.Hint, "https:// URL") {
					t.Errorf("%s with %s, dry run %v: %s, want %s", c.ID, setting, dry, told(verr), want)
				}
			}
		}
	}
}

// A url may hold a credential nobody meant to be printed: a password before the
// host, a key in the query, a connection string pasted whole. It is refused
// for what it is, by every capability and by a dry run, and no surface is
// given it back.
func TestAURLHoldingACredentialIsRefusedAndNeverRepeated(t *testing.T) {
	secret := made(t)
	for name, at := range map[string]string{
		"a password":                 "http://ann:" + secret + "@127.0.0.1:1",
		"a password holding a slash": "http://ann:x/" + secret + "@127.0.0.1:1",
		"a key in the query":         "http://127.0.0.1:1/?api-key=" + secret,
		"a key in the fragment":      "http://127.0.0.1:1/#" + secret,
		"no scheme":                  "ann:" + secret + "@127.0.0.1:1",
		"another scheme":             "grpc://ann:" + secret + "@127.0.0.1:1",
		"a setting beside the host":  "http://127.0.0.1 api-key=" + secret,
	} {
		for _, c := range Plugin().Capabilities {
			values := plugin.Resolve(c, plugin.Inputs{Caller: given(t, c.ID, map[string]any{"url": at})})
			for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
				for _, dry := range []bool{false, true} {
					v, err := c.Run(t.Context(), plugin.NewRequest(values, dry, false).WithSurface(sf))
					verr := view.AsError(err, "qdrant.test.uncoded")
					if verr == nil || sf != plugin.SurfaceMCP && (verr.Code != "qdrant.url.invalid" || verr.Input != "url") {
						t.Errorf("%s: %s on %s, dry run %v: %s and %v, want qdrant.url.invalid", name, c.ID, sf, dry, told(verr), v)
					}
					if strings.Contains(told(verr), secret) || strings.Contains(asJSON(t, v), secret) {
						t.Errorf("%s: %s on %s, dry run %v, repeats it: %s", name, c.ID, sf, dry, told(verr))
					}
				}
				// What a sentence and a call to paste name it by, whoever asks.
				r := plugin.NewRequest(values, false, false).WithSurface(sf)
				if named := endpoint(r) + asJSON(t, reachArgs(r)); strings.Contains(named, secret) {
					t.Errorf("%s: %s on %s is named as %s", name, c.ID, sf, named)
				}
			}
		}
	}
}

// A redirect within the instance's own address, as a proxy that moved it to
// another path sends, is followed by every request, the one that carries a
// snapshot whole among them; one to any other address by none, and the key does
// not go there.
func TestARedirectIsFollowedWithinTheAddressAndNowhereElse(t *testing.T) {
	elsewhere := serve(t, unreached(t))
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for to, want := range map[string]string{"": "", elsewhere.URL: "qdrant.redirect.refused"} {
			key := made(t)
			moved := http.StripPrefix("/moved", wholeInstance(t, key))
			front := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/moved/") {
					moved.ServeHTTP(w, r)
					return
				}
				http.Redirect(w, r, to+"/moved"+r.URL.RequestURI(), status)
			})
			for _, c := range Plugin().Capabilities {
				_, verr := reach(t, c.ID, plugin.Inputs{Caller: given(t, c.ID, map[string]any{"url": front.URL, "api-key": key})})
				if code(verr) != want {
					t.Errorf("%s, a %d to %q: %s, want %q", c.ID, status, to+"/moved", told(verr), want)
				}
			}
		}
	}
}

// The snapshot is asked for after everything else was answered, and may be the
// one thing kept elsewhere: the key does not follow it there, no file is left,
// and the copy on the server is still deleted.
func TestASnapshotKeptElsewhereTakesNoKeyAndLeavesNoFile(t *testing.T) {
	elsewhere := serve(t, unreached(t))
	key := made(t)
	instance := wholeInstance(t, key)
	var deleted atomic.Bool
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/s.snapshot") {
			http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
			return
		}
		deleted.Store(deleted.Load() || r.Method == http.MethodDelete)
		instance(w, r)
	})
	values := given(t, "qdrant.dump", map[string]any{"url": srv.URL, "api-key": key})
	_, verr := reach(t, "qdrant.dump", plugin.Inputs{Caller: values})
	if code(verr) != "qdrant.redirect.refused" || !deleted.Load() {
		t.Errorf("%s, and the copy deleted %v; want qdrant.redirect.refused and the copy deleted", told(verr), deleted.Load())
	}
	if _, err := os.Stat(values["out"].(string)); err == nil {
		t.Error("a file was left behind")
	}
}

// A front that sends plain HTTP on to HTTPS is refused with the url to give
// instead, which reaches the instance typed as it is written: the path of a
// proxy is part of it.
func TestTheURLARedirectIsRefusedWithReachesTheInstance(t *testing.T) {
	ca, key := newAuthority(t), made(t)
	secure := serveTLS(t, ca.issue(t, soon(), "127.0.0.1"), http.StripPrefix("/search", wholeInstance(t, key)).ServeHTTP)
	front := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, secure.URL+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
	_, verr := reach(t, "qdrant.overview", plugin.Inputs{Caller: map[string]any{"url": front.URL + "/search", "api-key": key}})
	_, rest, _ := strings.Cut(verr.Hint, "--url ")
	if code(verr) != "qdrant.redirect.refused" || rest == "" {
		t.Fatalf("%s, want qdrant.redirect.refused with a url", told(verr))
	}
	offered := strings.TrimRight(strings.Fields(rest)[0], ";")
	if _, verr := reach(t, "qdrant.overview", plugin.Inputs{Caller: map[string]any{"url": offered, "api-key": key, "ca-file": ca.file}}); verr != nil {
		t.Errorf("--url %s, as the hint said: %s", offered, told(verr))
	}
}

// Go puts the address it last asked before the reason it failed, and a redirect
// within the instance's address may have put a signature in it. The reason is
// said, and that address is not.
func TestAFailureAfterARedirectDoesNotRepeatWhereItLed(t *testing.T) {
	signature := made(t)
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("signature") == "" {
			http.Redirect(w, r, r.URL.Path+"?signature="+signature, http.StatusTemporaryRedirect)
			return
		}
		dropped(w, r)
	})
	_, verr := reach(t, "qdrant.collection.show", plugin.Inputs{Caller: map[string]any{"url": srv.URL, "collection": "docs"}})
	if code(verr) != "qdrant.conn.failed" || strings.Contains(told(verr), signature) || !strings.Contains(verr.Message, srv.URL) {
		t.Errorf("%s, want qdrant.conn.failed at %s without the signature", told(verr), srv.URL)
	}
}

// A server nothing here trusts is handed to the host with what it presented, so
// that the operator can trust it on first use; trusted, it is answered, and
// another one at that address is refused before the key is sent. Not beside a
// CA the operator named, which is the only judge they gave.
func TestAServerTrustedOnFirstUseIsAnsweredAndAnotherIsNot(t *testing.T) {
	key := made(t)
	in := func(at string, more ...any) plugin.Inputs {
		values := map[string]any{"url": at, "api-key": key}
		if len(more) == 2 {
			values[more[0].(string)] = more[1]
		}
		return plugin.Inputs{Caller: values}
	}
	srv := serveTLS(t, newAuthority(t).issue(t, soon(), "127.0.0.1"), wholeInstance(t, key))
	_, verr := reach(t, "qdrant.overview", in(srv.URL))
	if code(verr) != "qdrant.tls.untrusted" || len(verr.Presented) != 1 {
		t.Fatalf("%s presenting %d certificates, want qdrant.tls.untrusted with the server's own", told(verr), len(verr.Presented))
	}
	trusted := verr.Presented
	if _, verr := reach(t, "qdrant.overview", in(srv.URL), trusted...); verr != nil {
		t.Errorf("the server trusted on first use: %s", told(verr))
	}
	if _, verr := reach(t, "qdrant.overview", in(srv.URL, "ca-file", newAuthority(t).file)); code(verr) != "qdrant.tls.untrusted" || len(verr.Presented) != 0 {
		t.Errorf("beside a CA that does not vouch for it: %s presenting %d certificates, want none to trust", told(verr), len(verr.Presented))
	}
	other := serveTLS(t, newAuthority(t).issue(t, soon(), "127.0.0.1"), unreached(t))
	if _, verr := reach(t, "qdrant.overview", in(other.URL), trusted...); code(verr) != "qdrant.tls.changed" {
		t.Errorf("another server: %s, want qdrant.tls.changed", told(verr))
	}
}

// One run asks the instance many things over one connection, and keeps none
// when it is over: one process serves every profile and every caller, and a
// connection left open for the next would carry its request as somebody else.
// So does a press on a box, which is no run of a capability.
func TestARunHasOneConnectionAndTheNextHasItsOwn(t *testing.T) {
	routes := manyRoutes(20, nil)
	var opened, closed atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(routes[r.URL.Path]))
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			opened.Add(1)
		case http.StateClosed:
			closed.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	overview := func() {
		in := plugin.Inputs{Profile: map[string]any{"url": srv.URL}, ProfileName: "lab"}
		if _, verr := reach(t, "qdrant.overview", in); verr != nil {
			t.Fatal(told(verr))
		}
	}
	run := int32(0)
	for _, ask := range []func(){overview, overview, func() {
		if got := press(t, "qdrant.overview", srv.URL, "", nil); len(got) != 20 {
			t.Fatalf("a press offered %v, want the twenty collections", got)
		}
	}} {
		ask()
		run++
		if got := opened.Load(); got != run {
			t.Errorf("%d connections after run %d, want one for each", got, run)
		}
		for deadline := time.Now().Add(5 * time.Second); closed.Load() < run; time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%d of the connections of %d runs are closed", closed.Load(), run)
			}
		}
	}
}

// A server answers for a snapshot once it has written it, however large, and
// for a restore once it has read one: neither is given up on as an ordinary
// request is, and the client bounds neither the wait nor the transfer.
func TestASnapshotIsWaitedForLongerThanAnythingElseIs(t *testing.T) {
	client, verr := httpClient(t.Context(), req(t, "qdrant.dump", map[string]any{"url": "http://127.0.0.1:1"}))
	if verr != nil {
		t.Fatal(told(verr))
	}
	if wait := client.Transport.(*http.Transport).ResponseHeaderTimeout; client.Timeout != 0 || wait != 0 {
		t.Errorf("a call is given %s in all and its headers %s, want no bound on a transfer nor on a snapshot", client.Timeout, wait)
	}
	key := made(t)
	instance := wholeInstance(t, key)
	const bound = 500 * time.Millisecond
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/snapshots") {
			time.Sleep(bound + bound/4)
		}
		instance(w, r)
	})
	for _, id := range []string{"qdrant.dump", "qdrant.restore"} {
		_, err := capabilityOf(t, id).Run(boundedTo(t.Context(), bound),
			req(t, id, given(t, id, map[string]any{"url": srv.URL, "api-key": key})))
		if verr := view.AsError(err, "qdrant.test.uncoded"); verr != nil {
			t.Errorf("%s, past what any other request is allowed: %s", id, told(verr))
		}
	}
}

// A snapshot goes to the file as it arrives: the server here sends its second
// half only once the first is on disk.
func TestADownloadedSnapshotIsWrittenAsItArrives(t *testing.T) {
	key := made(t)
	instance := wholeInstance(t, key)
	values := given(t, "qdrant.dump", map[string]any{"api-key": key})
	out := values["out"].(string)
	first, second, _ := strings.Cut(snapshotBytes, " of ")
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/s.snapshot") {
			instance(w, r)
			return
		}
		_, _ = w.Write([]byte(first))
		_ = http.NewResponseController(w).Flush()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if info, err := os.Stat(out); err == nil && info.Size() == int64(len(first)) {
				break
			}
			if time.Now().After(deadline) {
				t.Error("the first half of the snapshot was never on disk")
				break
			}
		}
		_, _ = w.Write([]byte(second))
	})
	values["url"] = srv.URL
	if _, verr := reach(t, "qdrant.dump", plugin.Inputs{Caller: values}); verr != nil {
		t.Fatal(told(verr))
	}
	if got, err := os.ReadFile(out); err != nil || string(got) != first+second {
		t.Errorf("the file holds %q (%v), want both halves", got, err)
	}
}
