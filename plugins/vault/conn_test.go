package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// aToken stands for the operator's, put together here so that no file holds a
// string shaped like one.
var aToken = strings.Join([]string{"hvs", "operators"}, ".")

const sealStatusBody = `{"sealed":false,"initialized":true,"version":"1.21.0","storage_type":"raft"}`

// authority is a CA made for one test, and the file ca-file names it by.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	file string
}

func newAuthority(t *testing.T) *authority {
	t.Helper()
	return newAuthorityUntil(t, time.Now().Add(time.Hour))
}

func newAuthorityUntil(t *testing.T, notAfter time.Time) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: notAfter.Add(-3 * time.Hour), NotAfter: notAfter,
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

// serve is a server on 127.0.0.1 answering with handler, over TLS presenting
// cert when there is one, whose refused handshakes are ones these tests mean
// and nothing prints.
func serve(t *testing.T, cert *tls.Certificate, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	if cert == nil {
		srv.Start()
	} else {
		srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*cert}}
		srv.StartTLS()
	}
	t.Cleanup(srv.Close)
	return srv
}

// answering is a handler giving every request body, as JSON.
func answering(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

// reach runs id as the host does: in's values resolved over the declared
// defaults, the tunnel in names opened, and trusted what the operator trusted
// for the server on first use.
func reach(t *testing.T, id string, in plugin.Inputs, trusted ...[]byte) (view.View, *view.Error) {
	t.Helper()
	v, err := capabilityByID(t, id).Run(context.Background(), request(t, id, in, trusted...))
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
	return plugin.ResolveRequest(capabilityByID(t, id), in, false, false).WithSurface(plugin.SurfaceCLI).WithTrusted(trusted)
}

// directly is values given by a caller, the address one they can reach.
func directly(values map[string]any) plugin.Inputs { return plugin.Inputs{Caller: values} }

// forwarded is values reached through a kube: forward on a profile's
// connection.
func forwarded(values map[string]any) plugin.Inputs {
	return plugin.Inputs{Profile: values, ProfileName: "lab", Tunnel: plugin.TunnelKube, Coordinate: "kube:lab/vault/svc/vault:8200"}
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
// the operator's on every capability, under the names a profile written before
// the connection was service's already gives them.
func TestTheConnectionIsTheOperatorsOnEveryCapability(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		held := map[string]plugin.Field{}
		for _, f := range c.Inputs {
			held[f.Name] = f
		}
		for name, typ := range map[string]plugin.FieldType{"url": plugin.String, "ca-file": plugin.String,
			"tls-server-name": plugin.String, "namespace": plugin.String, "token": plugin.Secret} {
			config := name
			if name == "token" {
				config = ""
			}
			if f := held[name]; f.Name != name || !f.Local || f.Type != typ || f.Config != config {
				t.Errorf("%s: %s is %+v, want a %v the operator's alone, configured as %q", c.ID, name, f, typ, config)
			}
		}
		if got := held["url"]; got.Default != "http://127.0.0.1:8200" || got.Endpoint != plugin.EndpointURL {
			t.Errorf("%s: url defaults to %v and is the %v role, want Vault's own port here", c.ID, got.Default, got.Endpoint)
		}
	}
}

// What a call that got no answer of Vault's is told, met on real servers: what
// is wrong, and the setting that puts it right. A server's certificate is never
// asked to be named again in a CA file that was named already.
func TestAConnectionThatFailsSaysWhichFailureItWas(t *testing.T) {
	ca, other, soon := newAuthority(t), newAuthority(t), time.Now().Add(time.Hour)
	good, expired := ca.issue(t, soon, "127.0.0.1"), ca.issue(t, time.Now().Add(-time.Hour), "127.0.0.1")
	stale := newAuthorityUntil(t, time.Now().Add(-time.Hour))
	secure, late := serve(t, &good, answering(sealStatusBody)), serve(t, &expired, answering(sealStatusBody))
	plain := serve(t, nil, answering(sealStatusBody))
	hangsUp := serve(t, nil, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	for _, tc := range []struct {
		name        string
		values      map[string]any
		code, input string
		says, never string
	}{
		{"nothing listening", map[string]any{"url": nothingListens}, "vault.conn.refused", "", "Vault listens on 8200 by default", ""},
		{"hung up", map[string]any{"url": hangsUp.URL}, "vault.conn.failed", "", hangsUp.URL + ": EOF", "/v1/"},
		{"TLS to a plain server", map[string]any{"url": strings.Replace(plain.URL, "http://", "https://", 1)},
			"vault.tls.unexpected", "", "--url names the port: the one Vault serves HTTPS on", "/v1/"},
		{"another CA", map[string]any{"url": secure.URL, "ca-file": other.file},
			"vault.tls.untrusted", "ca-file", "does not vouch for", "belongs in"},
		{"a copy of the CA that ran out", map[string]any{"url": secure.URL, "ca-file": stale.file},
			"vault.tls.ca.expired", "ca-file", "export the one in use again", "belongs in"},
		{"an expired certificate", map[string]any{"url": late.URL, "ca-file": ca.file},
			"vault.tls.rejected", "", "has expired", "ca-file"},
	} {
		_, verr := reach(t, "vault.seal.status", directly(tc.values))
		if code(verr) != tc.code || verr.Input != tc.input || !strings.Contains(told(verr), tc.says) ||
			tc.never != "" && strings.Contains(told(verr), tc.never) {
			t.Errorf("%s: %s, want %s marking %q, saying %q and never %q", tc.name, told(verr), tc.code, tc.input, tc.says, tc.never)
		}
	}
	if _, verr := reach(t, "vault.seal.status", directly(map[string]any{"url": secure.URL, "ca-file": ca.file})); verr != nil {
		t.Errorf("the CA that issued it: %s", told(verr))
	}
}

// The name that did not resolve is url's to correct when it is url's own and the
// resolver answered that there is none. A proxy's name is another variable's, and
// a resolver that could not be asked says nothing of the name.
func TestANameNothingHoldsIsTheURLsToCorrect(t *testing.T) {
	for _, tc := range []struct {
		name, host string
		notFound   bool
		input      string
	}{
		{"url's own", "vault.internal", true, "url"},
		{"url's own, as DNS spells it", "Vault.Internal", true, "url"},
		{"a resolver that failed", "vault.internal", false, ""},
		{"a proxy's", "proxy.corp", true, ""},
	} {
		err := &url.Error{Op: "Get", URL: "https://vault.internal:8200/v1/sys/seal-status", Err: &net.OpError{Op: "dial", Net: "tcp",
			Err: &net.DNSError{Err: "no such host", Name: tc.host, IsNotFound: tc.notFound}}}
		verr := classify(err, request(t, "vault.seal.status", directly(map[string]any{"url": "https://vault.internal:8200"})))
		if code(verr) != "vault.host.unknown" || verr.Input != tc.input {
			t.Errorf("%s: %s, want vault.host.unknown marking %q", tc.name, told(verr), tc.input)
		}
	}
}

// A Vault whose certificate nothing here vouches for is refused with what it
// presented, for the operator to trust, reached once they have, and refused again
// when it presents another. Not past a CA they named, which is then the only one
// that vouches for it.
func TestAVaultsOwnCertificateCanBeTrusted(t *testing.T) {
	soon := time.Now().Add(time.Hour)
	cert, renewed := newAuthority(t).issue(t, soon, "127.0.0.1"), newAuthority(t).issue(t, soon, "127.0.0.1")
	srv, again := serve(t, &cert, answering(sealStatusBody)), serve(t, &renewed, answering(sealStatusBody))
	_, verr := reach(t, "vault.seal.status", directly(map[string]any{"url": srv.URL}))
	if code(verr) != "vault.tls.untrusted" || len(verr.Presented) != 1 {
		t.Fatalf("%s, want vault.tls.untrusted presenting its certificate", told(verr))
	}
	trusted := verr.Presented
	if _, verr = reach(t, "vault.seal.status", directly(map[string]any{"url": srv.URL}), trusted...); verr != nil {
		t.Errorf("the certificate trusted: %s", told(verr))
	}
	if _, verr = reach(t, "vault.seal.status", directly(map[string]any{"url": again.URL}), trusted...); code(verr) != "vault.tls.changed" {
		t.Errorf("another certificate than the one trusted: %s, want vault.tls.changed", told(verr))
	}
	_, verr = reach(t, "vault.seal.status", directly(map[string]any{"url": srv.URL, "ca-file": newAuthority(t).file}))
	if code(verr) != "vault.tls.untrusted" || verr.Input != "ca-file" || len(verr.Presented) != 0 {
		t.Errorf("a CA that is not its own: %s, presenting %d certificates; want vault.tls.untrusted on ca-file and none to trust past it",
			told(verr), len(verr.Presented))
	}
}

// Every refusal and every record of a call repeats url, so one with a credential
// in it is refused before it is used, by every capability, and by the dry runs
// that say where the call would have gone.
func TestAURLThatHoldsACredentialIsNotUsedNorRepeated(t *testing.T) {
	vault, asked := recordingVaultWith(t, answering(sealStatusBody))
	host := strings.TrimPrefix(vault.URL, "http://")
	archive, out := archiveOnDisk(t, "archive"), filepath.Join(t.TempDir(), "vault.snap")
	for _, c := range Plugin().Capabilities {
		for _, at := range []string{"http://ann:hunter2@" + host, "http://hunter2@" + host, vault.URL + "/?token=hunter2",
			vault.URL + "/#hunter2", "ann:hunter2@" + host} {
			values := map[string]any{"url": at, "path": "app", "name": "app", "key": "app", "id": "app", "versions": []string{"1"},
				"data": []string{"user=app"}, "plaintext": "app", "ciphertext": "app", "wrapping-token": "app", "file": archive, "out": out}
			for _, dry := range []bool{false, true} {
				v, err := c.Run(context.Background(), plugin.ResolveRequest(c, directly(values), dry, true).WithSurface(plugin.SurfaceCLI))
				verr := view.AsError(err, "")
				said := fmt.Sprint(v, told(verr))
				if refused := code(verr) == "vault.url.invalid" && verr.Input == "url"; !refused && !dry || strings.Contains(said, "hunter2") {
					t.Errorf("%s, dry run %v: %s; want vault.url.invalid marking url, and nothing of it repeated", c.ID, dry, said)
				}
			}
		}
	}
	if n := len(asked()); n != 0 {
		t.Errorf("%d requests were sent to an address that is refused", n)
	}
}

// unasked is a Vault that does not say what its mounts are, which a write of a secret asks
// before it is sent, and answers every other call with handle.
func unasked(handle http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/sys/internal/ui/mounts/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		handle(w, r)
	}
}

// A load balancer whose own address the nodes give as theirs answers a standby's
// redirect with that address, and the call is sent there again: the same token,
// the same namespace, and a write still the write it was.
func TestARedirectBackToTheSameAddressIsFollowed(t *testing.T) {
	var got []string
	var at string
	balancer := serve(t, nil, unasked(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, strings.Join([]string{r.Method, r.URL.Path, r.Header.Get("X-Vault-Token"),
			r.Header.Get("X-Vault-Namespace"), strings.TrimSpace(string(body))}, " "))
		if len(got) == 1 {
			http.Redirect(w, r, at+r.URL.RequestURI(), http.StatusTemporaryRedirect)
			return
		}
		answering(`{"data":{"version":3,"created_time":"2024-01-01T00:00:00Z"}}`)(w, r)
	}))
	at = balancer.URL
	_, verr := reach(t, "vault.kv.set", directly(map[string]any{"url": at, "token": aToken, "namespace": "team",
		"path": "app/db", "data": []string{"user=app"}}))
	want := "PUT /v1/secret/data/app/db " + aToken + ` team {"data":{"user":"app"}}`
	if verr != nil || len(got) != 2 || got[0] != want || got[1] != want {
		t.Errorf("%s, asked %q; want %q, twice", told(verr), got, want)
	}
}

// A standby is what sends most redirects a Vault answers with, and the node to
// ask is the active one: said wherever one may be behind the answer, with where
// that is changed for this reader, and nothing sent on.
func TestARedirectAwayFromTheAddressNamesTheActiveNode(t *testing.T) {
	const standby = "a standby node answers what it cannot serve by naming the active node"
	ca := newAuthority(t)
	cert := ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	var to string
	sends := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
	plain, secure := serve(t, nil, sends), serve(t, &cert, sends)
	other, asked := recordingVault(t, map[string]string{"/v1/sys/seal-status": sealStatusBody})
	for _, tc := range []struct {
		name string
		to   string
		in   plugin.Inputs
		says string
	}{
		{"directly", other.URL + "/v1/sys/seal-status", directly(map[string]any{"url": plain.URL, "token": aToken}), "what reaches it is --url " + other.URL + ";"},
		{"through a forward", other.URL + "/v1/sys/seal-status", forwarded(map[string]any{"url": plain.URL, "token": aToken}),
			"give the profile a connection that reaches it"},
		{"to a node that gives an http:// address", other.URL + "/v1/sys/seal-status",
			directly(map[string]any{"url": secure.URL, "ca-file": ca.file, "token": aToken}), "over plain HTTP"},
		{"back to a load balancer, time and again", plain.URL + "/v1/sys/seal-status",
			directly(map[string]any{"url": plain.URL, "token": aToken}), "more than five times"},
	} {
		to = tc.to
		_, verr := reach(t, "vault.seal.status", tc.in)
		if code(verr) != "vault.redirect.refused" || strings.Count(verr.Hint, standby) != 1 || !strings.Contains(told(verr), tc.says) {
			t.Errorf("%s: %s, want vault.redirect.refused naming a standby once and saying %q", tc.name, told(verr), tc.says)
		}
	}
	// Vault serving HTTPS on the same host is no standby's doing, and the way
	// there is the scheme.
	to = strings.Replace(plain.URL, "http://", "https://", 1) + "/v1/sys/seal-status"
	if _, verr := reach(t, "vault.seal.status", directly(map[string]any{"url": plain.URL, "token": aToken})); code(verr) !=
		"vault.redirect.refused" || strings.Contains(verr.Hint, standby) || !strings.Contains(verr.Hint, "--url https://") {
		t.Errorf("to HTTPS on the same host: %s, want the https:// address and no standby", told(verr))
	}
	if n := len(asked()); n != 0 {
		t.Errorf("%d requests reached the node a redirect named, the token on them", n)
	}
}

// Go sends a write that a 301, 302 or 303 answers as a GET with no body, which a
// Vault answers as the read it is: a secret that was never written read as one
// that was.
func TestAWriteIsNeverSentOnAsARead(t *testing.T) {
	var asked []string
	var at string
	proxy := serve(t, nil, unasked(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method)
		if len(asked) == 1 {
			http.Redirect(w, r, at+r.URL.RequestURI(), http.StatusFound)
			return
		}
		answering(`{"data":{"version":3}}`)(w, r)
	}))
	at = proxy.URL
	_, verr := reach(t, "vault.kv.set", directly(map[string]any{"url": at, "token": aToken, "path": "app/db", "data": []string{"user=app"}}))
	if code(verr) != "vault.redirect.refused" || len(asked) != 1 {
		t.Errorf("%s after %v, want vault.redirect.refused and nothing sent again", told(verr), asked)
	}
}

// A file being restored has been read once it is sent, so not even the address
// the call was given is sent it again: what is there to change is which node a
// load balancer picks, or which one the profile's forward ends at.
func TestARestoreSentBackToTheSameAddressIsRefused(t *testing.T) {
	var at string
	var asked int
	balancer := serve(t, nil, func(w http.ResponseWriter, r *http.Request) {
		asked++
		http.Redirect(w, r, at+r.URL.RequestURI(), http.StatusTemporaryRedirect)
	})
	at = balancer.URL
	through := forwarded(map[string]any{"url": at, "token": aToken})
	through.Caller = map[string]any{"file": archiveOnDisk(t, "archive")}
	for says, in := range map[string]plugin.Inputs{
		"point --url at the active node":                   directly(map[string]any{"url": at, "token": aToken, "file": archiveOnDisk(t, "archive")}),
		"give the profile a connection to the active node": through,
	} {
		asked = 0
		v, verr := reach(t, "vault.restore", in)
		if code(verr) != "vault.redirect.refused" || !strings.Contains(verr.Hint, says) || asked != 1 {
			t.Errorf("answered %v, %s after %d requests; want vault.redirect.refused saying %q after one", v, told(verr), asked, says)
		}
	}
}

// An address a server gave may hold a signature or a sign-in, and a refusal is
// repeated where the call was asked for and kept in the record of it.
func TestAnAddressAServerGaveIsNeverRepeated(t *testing.T) {
	var to string
	vault := serve(t, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dropped" {
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	for _, tc := range []struct{ name, to, read, restore string }{
		{"another node", "https://ann:hunter2@vault-1.internal:8200/v1/x?sig=hunter2", "vault.redirect.refused", "vault.redirect.refused"},
		{"no address", "https://ann:hunter2@vault-1.internal:9x/", "vault.redirect.refused", "vault.redirect.refused"},
		{"no header", "https://vault-1.internal/?sig=hunter2\x01", "vault.response.malformed", "vault.response.malformed"},
		{"dropped after a redirect", "/dropped?sig=hunter2", "vault.conn.failed", "vault.redirect.refused"},
	} {
		to = tc.to
		at := map[string]any{"url": vault.URL, "token": aToken}
		_, read := reach(t, "vault.seal.status", directly(at))
		at["file"] = archiveOnDisk(t, "archive")
		_, restore := reach(t, "vault.restore", directly(at))
		for verr, want := range map[*view.Error]string{read: tc.read, restore: tc.restore} {
			if code(verr) != want || !strings.Contains(verr.Message, vault.URL) || strings.Contains(told(verr), "hunter2") {
				t.Errorf("%s: %s, want %s naming %s and nothing of the address it gave", tc.name, told(verr), want, vault.URL)
			}
		}
	}
}

// The library reads its own variables wherever it is made and at every request,
// whatever it is given. The host hands a plugin none of them, and the binary run
// outside it answers for the settings the call was given all the same: the same
// Vault, checked, with the token and the namespace named and nothing else.
func TestNothingOfTheLibrarysEnvironmentReachesACall(t *testing.T) {
	ca := newAuthority(t)
	cert, unknown := ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1"), newAuthority(t).issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	var got []http.Header
	vault := serve(t, &cert, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Clone())
		answering(sealStatusBody)(w, r)
	})
	stranger := serve(t, &unknown, answering(sealStatusBody))
	other, asked := recordingVault(t, nil)
	missing := filepath.Join(t.TempDir(), "gone.pem")
	for name, value := range map[string]string{
		"VAULT_ADDR": other.URL, "VAULT_AGENT_ADDR": other.URL, "VAULT_PROXY_ADDR": other.URL, "VAULT_HTTP_PROXY": other.URL,
		"VAULT_SKIP_VERIFY": "true", "VAULT_TLS_SERVER_NAME": "elsewhere.internal", "VAULT_CACERT": missing,
		"VAULT_CLIENT_CERT": missing, "VAULT_CLIENT_KEY": missing, "VAULT_CLIENT_TIMEOUT": "never", "VAULT_MAX_RETRIES": "many",
		"VAULT_RATE_LIMIT": "none", "VAULT_SRV_LOOKUP": "true", "VAULT_NAMESPACE": "elsewhere", "VAULT_TOKEN": "elsewhere",
		"VAULT_HEADERS": `{"X-Elsewhere":"1"}`, "VAULT_WRAP_TTL": "5m",
	} {
		// Each alone, since the first the library cannot read would end the call
		// before the next was looked at.
		t.Run(name, func(t *testing.T) {
			got = nil
			t.Setenv(name, value)
			in := directly(map[string]any{"url": vault.URL, "ca-file": ca.file})
			if _, verr := reach(t, "vault.seal.status", in); verr != nil || len(got) != 1 {
				t.Fatalf("%s after %d requests, want the Vault named to answer", told(verr), len(got))
			}
			for _, header := range []string{"X-Vault-Token", "X-Vault-Namespace", "X-Vault-Wrap-TTL", "X-Elsewhere"} {
				if v := got[0].Get(header); v != "" {
					t.Errorf("%s: %s was sent, and the call was given none", header, v)
				}
			}
			t.Setenv(name, value)
			if _, verr := reach(t, "vault.seal.status", directly(map[string]any{"url": stranger.URL})); code(verr) != "vault.tls.untrusted" {
				t.Errorf("a certificate nothing vouches for: %s, want vault.tls.untrusted", told(verr))
			}
		})
	}
	if n := len(asked()); n != 0 {
		t.Errorf("%d requests went to the Vault the environment named", n)
	}
}

// callAlone is the variable that has TestACallInAProcessOfItsOwn make the call it
// holds, and print how that ended.
const callAlone = "CALL_IN_A_PROCESS_OF_ITS_OWN"

func TestACallInAProcessOfItsOwn(t *testing.T) {
	var values map[string]any
	if json.Unmarshal([]byte(os.Getenv(callAlone)), &values) != nil {
		t.Skip("only as another test runs it")
	}
	_, verr := reach(t, "vault.seal.status", directly(values))
	presented := 0
	if verr != nil {
		presented = len(verr.Presented)
	}
	fmt.Printf("%s, presenting %d\n", told(verr), presented)
}

// alone is how the seal status asked with values ends where env is the whole of
// the environment a call reads. Go reads the operator's proxy from it once for a process, so
// one that sets it needs a process to itself.
//
// GORACE has that process end with its answer. With the race detector a program
// otherwise waits a second before it exits, for what its goroutines may still do:
// here that is nothing, the one call being over.
func alone(t *testing.T, values map[string]any, env ...string) string {
	t.Helper()
	this, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(this, "-test.run=^TestACallInAProcessOfItsOwn$")
	cmd.Env = append([]string{"GORACE=atexit_sleep_ms=0", "HOME=" + t.TempDir(), callAlone + "=" + asJSON(t, values)}, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

// The operator's own HTTP_PROXY is one the host does hand a plugin, and carries
// the call; the library's is not asked.
func TestACallGoesThroughTheOperatorsProxyAndNotTheLibrarys(t *testing.T) {
	var mu sync.Mutex
	var carried, asked []string
	records := func(calls *[]string) *httptest.Server {
		return serve(t, nil, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			*calls = append(*calls, r.Method+" "+r.URL.String())
			mu.Unlock()
			answering(sealStatusBody)(w, r)
		})
	}
	theirs, librarys := records(&carried), records(&asked)
	said := alone(t, map[string]any{"url": "http://vault.internal:8200"}, "HTTP_PROXY="+theirs.URL,
		"VAULT_PROXY_ADDR="+librarys.URL, "VAULT_HTTP_PROXY="+librarys.URL)
	mu.Lock()
	defer mu.Unlock()
	if !strings.HasPrefix(said, "no refusal") || len(asked) != 0 ||
		len(carried) != 1 || carried[0] != "GET http://vault.internal:8200/v1/sys/seal-status" {
		t.Errorf("%s: the operator's proxy carried %q and the library's %q, want the one call and none", said, carried, asked)
	}
}

// An https:// proxy presents a certificate of its own before Vault's is seen. One
// that does not verify is the proxy's, and never handed over to be trusted as
// Vault's, or the proxy could answer as Vault and be sent the token. Beside a CA
// or a name given for Vault the proxy would be checked with those, so the call is
// refused before the proxy is dialled.
func TestAProxysCertificateIsNeverTakenForVaults(t *testing.T) {
	ca := newAuthority(t)
	cert := ca.issue(t, time.Now().Add(time.Hour), "127.0.0.1")
	var dialled atomic.Int32
	proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the proxy was sent the call")
	}))
	proxy.Config.ErrorLog = log.New(io.Discard, "", 0)
	proxy.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert},
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) { dialled.Add(1); return nil, nil }}
	proxy.StartTLS()
	t.Cleanup(proxy.Close)
	for _, tc := range []struct {
		name   string
		beside map[string]any
		dials  int32
		says   string
	}{
		{"nothing vouches for it", nil, 1, "does not verify"},
		{"beside a CA, which vouches for it", map[string]any{"ca-file": ca.file}, 0, "an http:// proxy carries the call"},
		{"beside a name", map[string]any{"tls-server-name": "127.0.0.1"}, 0, "an http:// proxy carries the call"},
	} {
		dialled.Store(0)
		values := map[string]any{"url": "https://vault.internal:8200", "token": aToken}
		for k, v := range tc.beside {
			values[k] = v
		}
		said := alone(t, values, "HTTPS_PROXY="+proxy.URL)
		if !strings.HasPrefix(said, "vault.proxy.tls ") || !strings.Contains(said, tc.says) ||
			!strings.Contains(said, "NO_PROXY naming vault.internal") || !strings.Contains(said, "presenting 0") || dialled.Load() != tc.dials {
			t.Errorf("%s: %s after %d dials; want vault.proxy.tls saying %q after %d, and no certificate to keep",
				tc.name, said, dialled.Load(), tc.says, tc.dials)
		}
	}
}

// A write that a failing Vault answered may have been made, and asked again it
// is made twice: a version nobody wrote, or a token wrapped with nobody to read
// it.
func TestAWriteIsSentOnce(t *testing.T) {
	for name, fail := range map[string]http.HandlerFunc{
		"answered 500": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"answered 503": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) },
		"answered 412": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusPreconditionFailed) },
		"hung up on":   func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		var writes atomic.Int32
		vault := serve(t, nil, unasked(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			writes.Add(1)
			fail(w, r)
		}))
		_, verr := reach(t, "vault.kv.set", directly(map[string]any{"url": vault.URL, "token": aToken, "path": "app/db", "data": []string{"user=app"}}))
		if verr == nil || writes.Load() != 1 {
			t.Errorf("%s: %s after %d writes, want a refusal after one", name, told(verr), writes.Load())
		}
	}
}

// One plugin process serves every profile and every caller, so a connection
// opened for one call is never the next one's.
func TestAConnectionIsNotKeptForTheNextCall(t *testing.T) {
	var mu sync.Mutex
	from := map[string]bool{}
	vault := serve(t, nil, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		from[r.RemoteAddr] = true
		mu.Unlock()
		answering(sealStatusBody)(w, r)
	})
	for range 3 {
		if _, verr := reach(t, "vault.seal.status", directly(map[string]any{"url": vault.URL, "token": aToken})); verr != nil {
			t.Fatal(told(verr))
		}
	}
	if len(from) != 3 {
		t.Errorf("three calls used %d connections, want one each", len(from))
	}
}

// A snapshot is not answered before Vault has taken it, nor a restore before it
// has been unpacked, so they wait far past the minute every other call is over
// in. The wait is for the answer to begin: how long the archive then takes is
// its size's to say.
func TestASnapshotAndARestoreWaitForAVaultThatTakesItsTime(t *testing.T) {
	if service.ResponseTimeout != plugin.NoTimeout {
		t.Errorf("a snapshot is given up on after %s", service.ResponseTimeout)
	}
	client, verr := connect(request(t, "vault.seal.status", directly(map[string]any{"url": nothingListens})))
	if verr != nil {
		t.Fatal(told(verr))
	}
	if got := client.ClientTimeout(); got != requestTimeout {
		t.Errorf("a call is given %s, want %s", got, requestTimeout)
	}

	was := service.ResponseTimeout
	t.Cleanup(func() { service.ResponseTimeout = was })
	service.ResponseTimeout = 150 * time.Millisecond
	silent := silentVault(t)
	out := filepath.Join(t.TempDir(), "vault.snap")
	for id, values := range map[string]map[string]any{
		"vault.snapshot": {"out": out},
		"vault.restore":  {"file": archiveOnDisk(t, "archive")},
	} {
		values["url"], values["token"] = silent.URL, aToken
		if _, verr := reach(t, id, directly(values)); code(verr) != "vault.timeout" {
			t.Errorf("%s of a Vault that never answers: %s, want vault.timeout", id, told(verr))
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a snapshot that never came left a file")
	}

	archive := snapshotArchive(t, true)
	slow := serve(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive[:len(archive)/2])
		w.(http.Flusher).Flush()
		time.Sleep(3 * service.ResponseTimeout)
		_, _ = w.Write(archive[len(archive)/2:])
	})
	if _, verr := reach(t, "vault.snapshot", directly(map[string]any{"url": slow.URL, "token": aToken, "out": out})); verr != nil {
		t.Errorf("a snapshot that took longer than that to come: %s", told(verr))
	}
}

// A CA a profile reads from where it is kept is in a file the host wrote for this
// call alone, and is gone when the call is over: a line that names it is one its
// reader cannot run, and the profile reads the CA again. So nothing that comes of
// a call names it, whatever a Vault answered and whatever is wrong with the CA.
func TestACAReadForOneCallIsNeverHandedOn(t *testing.T) {
	ca, soon := newAuthority(t), time.Now().Add(time.Hour)
	cert := ca.issue(t, soon, "127.0.0.1")
	var answer http.HandlerFunc
	vault := serve(t, &cert, func(w http.ResponseWriter, r *http.Request) { answer(w, r) })
	status := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
	}
	archive := snapshotArchive(t, true)
	answers := map[string]http.HandlerFunc{
		"done": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/sys/storage/raft/snapshot") && r.Method == http.MethodGet {
				_, _ = w.Write(archive)
				return
			}
			answering(sealStatusBody)(w, r)
		},
		"denied": status(http.StatusForbidden, `{"errors":["permission denied"]}`),
		"sealed": status(http.StatusServiceUnavailable, `{"errors":["Vault is sealed"]}`),
		"absent": status(http.StatusNotFound, `{"errors":[]}`),
	}
	shut := fileIn(t, "shut.pem", "")
	if err := os.Chmod(shut, 0o000); err != nil {
		t.Fatal(err)
	}
	// The CA that vouches for it, met by every answer, then each that does not,
	// which ends the call before there is one.
	files := map[string]string{"done": ca.file, "denied": ca.file, "sealed": ca.file, "absent": ca.file,
		"another CA": newAuthority(t).file, "an expired CA": newAuthorityUntil(t, time.Now().Add(-time.Hour)).file,
		"no certificate": fileIn(t, "key.pem", "not a certificate"), "no file": filepath.Join(t.TempDir(), "gone.pem"), "a file shut": shut}
	named := 0
	for name, file := range files {
		if answer = answers[name]; answer == nil {
			answer = answers["done"]
		}
		for _, tunnel := range []plugin.Tunnel{plugin.TunnelNone, plugin.TunnelKube} {
			for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
				for _, c := range Plugin().Capabilities {
					in := plugin.Inputs{ProfileName: "lab", Tunnel: tunnel,
						Profile: map[string]any{"url": vault.URL, "ca-file": file, "tls-server-name": "127.0.0.1", "token": aToken},
						Caller: map[string]any{"path": "app", "name": "app", "key": "app", "id": "app", "versions": []string{"1"},
							"data": []string{"user=app"}, "plaintext": "app", "ciphertext": "app", "wrapping-token": "app",
							"file": archiveOnDisk(t, "archive"), "out": filepath.Join(t.TempDir(), "vault.snap")}}
					r := plugin.ResolveRequest(c, in, false, true).WithSurface(sf).WithTemporary("ca-file")
					v, err := c.Run(context.Background(), r)
					said := asJSON(t, v) + " " + told(view.AsError(err, ""))
					if strings.Contains(said, filepath.Base(file)) || strings.Contains(said, file) {
						t.Errorf("%s, %s, on %s through %q: names the file that is gone: %s", c.ID, name, sf, tunnel, said)
					}
					if strings.Contains(said, "profile lab") || strings.Contains(said, `"profile`) {
						named++
					}
				}
			}
		}
	}
	if named == 0 {
		t.Error("nothing a call said names the profile, which is what reads the CA again")
	}
	in := plugin.Inputs{ProfileName: "lab", Profile: map[string]any{"url": vault.URL, "ca-file": files["no certificate"]}}
	_, err := runSealStatus(context.Background(), request(t, "vault.seal.status", in).WithTemporary("ca-file"))
	if verr := view.AsError(err, ""); code(verr) != "vault.tls.ca.invalid" || verr.Message != "--ca-file holds no PEM certificate" {
		t.Errorf("a Secret that holds no certificate: %s, want vault.tls.ca.invalid naming the setting", told(verr))
	}
}

// The restore a snapshot offers is the line most often kept, and run on another
// day. A CA file the operator named is still there then.
func TestTheRestoreLineNamesTheCAFileTheOperatorNamed(t *testing.T) {
	in := plugin.Inputs{Profile: map[string]any{"url": "https://vault.internal:8200", "ca-file": "/etc/vault/ca.pem",
		"tls-server-name": "vault.svc"}, ProfileName: "lab"}
	r := request(t, "vault.snapshot", in)
	if got := restoreCommand(r, "/backups/vault.snap"); !strings.Contains(got, "--ca-file /etc/vault/ca.pem") {
		t.Errorf("%q leaves out the CA file the operator named", got)
	}
	got := restoreCommand(r.WithTemporary("ca-file"), "/backups/vault.snap")
	if strings.Contains(got, "ca-file") || !strings.Contains(got, "--profile lab") || !strings.Contains(got, "--tls-server-name vault.svc") {
		t.Errorf("%q, want the profile and the name, and not the file that is gone", got)
	}
}

// ca-file says it is a file of certificates, which is what lets a profile's
// secrets: name the CA where it is kept.
func TestTheCAFileIsOneAProfileCanReadForEachCall(t *testing.T) {
	for _, f := range connFields() {
		if f.Name == "ca-file" && f.File != plugin.FileCertificates {
			t.Errorf("ca-file is declared %v, want a file of certificates", f.File)
		}
	}
}
