package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// noBuckets is what a server with nothing in it answers a listing of buckets
// with.
const noBuckets = `<ListAllMyBucketsResult><Owner><ID>o</ID></Owner><Buckets></Buckets></ListAllMyBucketsResult>`

func answerNoBuckets(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	_, _ = io.WriteString(w, noBuckets)
}

// testCA is a CA made at run time, with its certificate written to a file.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	file string
}

func newTestCA(t *testing.T) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "rta test CA"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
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
	return testCA{cert: cert, key: key, file: file}
}

// serve is an HTTPS server with a certificate the CA signed, for 127.0.0.1
// when ip is set and for other.example alone when not, expiring at notAfter.
func (ca testCA) serve(t *testing.T, ip bool, notAfter time.Time) *httptest.Server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "other.example"},
		DNSNames: []string{"other.example"}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: notAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip {
		tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(answerNoBuckets))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// listed is the refusal s3.bucket.list answers values with, nil when it was
// answered.
func listed(t *testing.T, values map[string]any, tunnel plugin.Tunnel, trusted ...[]byte) *view.Error {
	t.Helper()
	values["access-key"], values["secret-key"] = "k", "s"
	r := req(t, "s3.bucket.list", values).WithProfile("", tunnel)
	if tunnel != plugin.TunnelNone {
		r = r.WithProfile("lab", tunnel)
	}
	if len(trusted) > 0 {
		r = r.WithTrusted(trusted)
	}
	_, err := runBucketList(context.Background(), r)
	if err == nil {
		return nil
	}
	var verr *view.Error
	if !errors.As(err, &verr) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	return verr
}

// One url says where a call goes and whether it is TLS, and the old setting's
// key is named as the one it became. The default is the local MinIO it always
// was.
func TestOneURLSettingSaysWhereAndHow(t *testing.T) {
	if got := Plugin().Renamed["address"]; got != "url" {
		t.Errorf("Renamed[address] = %q, want url", got)
	}
	for _, c := range Plugin().Capabilities {
		for _, f := range c.Inputs {
			switch f.Name {
			case "address", "tls":
				t.Errorf("%s still declares %s", c.ID, f.Name)
			case "url":
				if f.Default != "http://127.0.0.1:9000" || f.Endpoint != plugin.EndpointURL {
					t.Errorf("%s: url defaults to %v and fills %q", c.ID, f.Default, f.Endpoint)
				}
			}
		}
	}
}

// S3 clients sign and address a request from the host, so a path below it is
// refused rather than dropped, in words that say so and hold none of it.
func TestAURLWithAPathIsRefused(t *testing.T) {
	verr := listed(t, map[string]any{"url": "http://127.0.0.1:1/hidden-segment"}, plugin.TunnelNone)
	if verr == nil || verr.Code != "s3.url.invalid" || verr.Input != "url" {
		t.Fatalf("%+v, want s3.url.invalid naming url", verr)
	}
	if said := verr.Message + " " + verr.Hint; !strings.Contains(said, "path") || strings.Contains(said, "hidden-segment") {
		t.Errorf("the refusal reads %q, want it to speak of a path and repeat none", said)
	}
	if verr := listed(t, map[string]any{"url": "http://127.0.0.1:1/"}, plugin.TunnelNone); verr == nil || verr.Code != "s3.conn.refused" {
		t.Errorf("a lone trailing slash: %+v, want the call to be made", verr)
	}
}

// A CA or a name beside a plain url is refused before anything is dialled:
// the setting was written for the https:// address, and the call it would have
// protected was about to go out in the clear.
func TestATLSSettingBesideAPlainURLIsRefusedBeforeAnythingIsDialled(t *testing.T) {
	var sent atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		answerNoBuckets(w, r)
	}))
	t.Cleanup(plain.Close)
	ca := newTestCA(t)
	for _, tc := range []struct{ setting, value, code string }{
		{"ca-file", ca.file, "s3.tls.ca.unused"},
		{"tls-server-name", "minio.svc", "s3.tls.name.unused"},
	} {
		verr := listed(t, map[string]any{"url": plain.URL, tc.setting: tc.value}, plugin.TunnelNone)
		if verr == nil || verr.Code != tc.code || verr.Input != tc.setting {
			t.Errorf("%s: %+v, want %s", tc.setting, verr, tc.code)
		}
	}
	if n := sent.Load(); n != 0 {
		t.Errorf("%d requests reached the plain server", n)
	}
}

// How a bucket is addressed is minio-go's to choose by the host it is given:
// the name before the host at AWS, a path everywhere else. The url hands it
// the same host and the same scheme the old address and tls did, so the signed
// links are the ones it made before.
func TestBucketsAreAddressedAsTheyWere(t *testing.T) {
	for _, tc := range []struct {
		url, host string
		secure    bool
		virtual   bool
	}{
		{"https://s3.amazonaws.com", "s3.amazonaws.com", true, true},
		{"https://s3.eu-west-3.amazonaws.com", "s3.eu-west-3.amazonaws.com", true, true},
		{"https://s3.example.com", "s3.example.com", true, false},
		{"https://s3.example.com:8443", "s3.example.com:8443", true, false},
		{"http://127.0.0.1:9000", "127.0.0.1:9000", false, false},
		{"http://[::1]:9000", "[::1]:9000", false, false},
	} {
		client, verr := connect(req(t, "s3.object.presign", map[string]any{
			"url": tc.url, "key": "k", "bucket": "shop", "access-key": "a", "secret-key": "s"}))
		if verr != nil {
			t.Fatalf("%s: %+v", tc.url, verr)
		}
		got, err := client.PresignedGetObject(context.Background(), "shop", "k", time.Minute, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		before, err := minio.New(tc.host, &minio.Options{Creds: credentials.NewStaticV4("a", "s", ""),
			Secure: tc.secure, Region: "us-east-1"})
		if err != nil {
			t.Fatalf("%s: %v", tc.host, err)
		}
		want, err := before.PresignedGetObject(context.Background(), "shop", "k", time.Minute, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.host, err)
		}
		if got.Scheme != want.Scheme || got.Host != want.Host || got.Path != want.Path {
			t.Errorf("%s: %s://%s%s, want %s://%s%s", tc.url, got.Scheme, got.Host, got.Path, want.Scheme, want.Host, want.Path)
		}
		if virtual := strings.HasPrefix(got.Host, "shop."); virtual != tc.virtual {
			t.Errorf("%s: host %s, virtual-host style %v, want %v", tc.url, got.Host, virtual, tc.virtual)
		}
	}
}

// Through a forward the host fills url with the forward's end, so a signed
// link names it: what it did before, pinned so it is changed on purpose.
func TestAPresignedLinkThroughAForwardNamesTheForwardsEnd(t *testing.T) {
	r := req(t, "s3.object.presign", map[string]any{"url": "http://127.0.0.1:54321", "key": "k",
		"bucket": "shop", "access-key": "a", "secret-key": "s"}).WithProfile("lab", plugin.TunnelKube)
	v, err := runObjectPresign(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.KeyValue).Pairs[0].Value; !strings.HasPrefix(got, "http://127.0.0.1:54321/shop/k?") {
		t.Errorf("url = %q, want the forward's end", got)
	}
}

// The transport is the SDK's with what minio-go's own had that a transfer
// relies on: an object is stored and read as it is, never decompressed on the
// way; a server has a minute to start answering, since a copy of a large
// object is answered once it is done; and the parts of an upload share
// connections rather than opening one each.
func TestTheTransportKeepsWhatATransferReliesOn(t *testing.T) {
	transport, verr := transportFor(req(t, "s3.bucket.list", map[string]any{"url": "https://s3.internal"}))
	if verr != nil {
		t.Fatal(verr)
	}
	if !transport.DisableCompression || transport.ResponseHeaderTimeout != time.Minute ||
		transport.MaxIdleConnsPerHost != 16 || transport.Proxy == nil {
		t.Errorf("compression disabled %v, wait %s, idle per host %d, proxy %v",
			transport.DisableCompression, transport.ResponseHeaderTimeout, transport.MaxIdleConnsPerHost, transport.Proxy != nil)
	}
}

// A stored object that is gzip is handed over as gzip. Go asks for it on its
// own when a transport lets it, and then unpacks what comes back, which is a
// backup that is not the file that was stored.
func TestAnObjectStoredCompressedIsNotUnpackedOnTheWay(t *testing.T) {
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = zw.Write([]byte(strings.Repeat("hello ", 100)))
	_ = zw.Close()
	var asked atomic.Value
	asked.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.Header.Get("Accept-Encoding"))
		answerNoBuckets(w, r)
	}))
	t.Cleanup(srv.Close)
	if verr := listed(t, map[string]any{"url": srv.URL}, plugin.TunnelNone); verr != nil {
		t.Fatal(verr)
	}
	if got := asked.Load().(string); got != "" {
		t.Errorf("Accept-Encoding = %q was sent, and what comes back would be unpacked", got)
	}
}

// SSL_CERT_FILE was added to the roots by minio-go's own transport, and an
// operator who reaches their server that way still does.
func TestSSLCertFileIsStillTrusted(t *testing.T) {
	ca := newTestCA(t)
	srv := ca.serve(t, true, time.Now().Add(time.Hour))
	if verr := listed(t, map[string]any{"url": srv.URL}, plugin.TunnelNone); verr == nil || verr.Code != "s3.tls.untrusted" {
		t.Fatalf("without it: %+v, want s3.tls.untrusted", verr)
	}
	t.Setenv("SSL_CERT_FILE", ca.file)
	if verr := listed(t, map[string]any{"url": srv.URL}, plugin.TunnelNone); verr != nil {
		t.Errorf("with it: %+v", verr)
	}
	// A CA the operator names is the only issuer for that connection.
	named := map[string]any{"url": srv.URL, "ca-file": newTestCA(t).file}
	if verr := listed(t, named, plugin.TunnelNone); verr == nil || verr.Code != "s3.tls.untrusted" {
		t.Errorf("beside another CA: %+v, want s3.tls.untrusted", verr)
	}
}

// A server nothing vouches for offers its chain to be trusted on first use,
// and a call that carries what was trusted goes through.
func TestAServerNothingVouchesForCanBeTrustedOnFirstUse(t *testing.T) {
	srv := newTestCA(t).serve(t, true, time.Now().Add(time.Hour))
	verr := listed(t, map[string]any{"url": srv.URL}, plugin.TunnelNone)
	if verr == nil || verr.Code != "s3.tls.untrusted" || len(verr.Presented) == 0 {
		t.Fatalf("%+v, want s3.tls.untrusted with the chain presented", verr)
	}
	if !strings.Contains(verr.Hint, "public.crt") || !strings.Contains(verr.Hint, "--ca-file") {
		t.Errorf("hint = %q, want the CA setting and what a local MinIO's is", verr.Hint)
	}
	if verr := listed(t, map[string]any{"url": srv.URL}, plugin.TunnelNone, verr.Presented...); verr != nil {
		t.Errorf("trusted: %+v", verr)
	}
}

// Each way a connection fails has a code of its own and a hint that says what
// to change.
func TestEachFailedConnectionIsSaidAsWhatItIs(t *testing.T) {
	ca, other := newTestCA(t), newTestCA(t)
	later := time.Now().Add(time.Hour)
	good := ca.serve(t, true, later)
	named := ca.serve(t, false, later)
	expired := ca.serve(t, true, time.Now().Add(-time.Hour))
	plain := httptest.NewServer(http.HandlerFunc(answerNoBuckets))
	t.Cleanup(plain.Close)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + l.Addr().String()
	_ = l.Close()
	clear := "http" + strings.TrimPrefix(good.URL, "https")
	secured := "https" + strings.TrimPrefix(plain.URL, "http")
	for _, tc := range []struct {
		why, url, ca, code, hint string
	}{
		{"nothing listening", closed, "", "s3.conn.refused", "MinIO serves S3 on 9000 by default"},
		{"a server that wants TLS", clear, "", "s3.tls.expected", "--url names the scheme"},
		{"a plain server spoken to over TLS", secured, "", "s3.tls.unexpected", "--url names the port"},
		{"an issuer nothing vouches for", good.URL, "", "s3.tls.untrusted", "public.crt"},
		{"a CA that does not match", good.URL, other.file, "s3.tls.untrusted", "another CA issued it"},
		{"a certificate for another name", named.URL, ca.file, "s3.tls.name", "--tls-server-name"},
		{"an expired certificate", expired.URL, ca.file, "s3.tls.rejected", "its dates"},
		{"a CA file that is missing", good.URL, filepath.Join(t.TempDir(), "absent"), "s3.tls.ca.unreadable", "--ca-file"},
	} {
		values := map[string]any{"url": tc.url}
		if tc.ca != "" {
			values["ca-file"] = tc.ca
		}
		verr := listed(t, values, plugin.TunnelNone)
		if verr == nil || verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %+v, want %s with %q in the hint", tc.why, verr, tc.code, tc.hint)
			continue
		}
		// Go puts the request's own address before the reason, and the message
		// names the server already.
		if strings.Contains(verr.Message, `Get "`) {
			t.Errorf("%s: %q repeats the request", tc.why, verr.Message)
		}
	}
}

// Through a forward a port nothing answers on is the forward's, and a plain
// call to a server that wants TLS is fixed on the profile's connection.
func TestThroughAForwardTheRefusalsNameTheProfilesConnection(t *testing.T) {
	ca := newTestCA(t)
	good := ca.serve(t, true, time.Now().Add(time.Hour))
	clear := "http" + strings.TrimPrefix(good.URL, "https")
	verr := listed(t, map[string]any{"url": clear}, plugin.TunnelKube)
	if verr == nil || verr.Code != "s3.tls.expected" || !strings.Contains(verr.Hint, "`tunnel-tls: true`") ||
		!strings.Contains(verr.Message, "profile lab (through its kube: forward)") {
		t.Errorf("%+v, want s3.tls.expected naming tunnel-tls", verr)
	}
	verr = listed(t, map[string]any{"url": clear, "ca-file": ca.file}, plugin.TunnelKube)
	if verr == nil || verr.Code != "s3.tls.ca.unused" || !strings.Contains(verr.Hint, "`tunnel-tls: true`") {
		t.Errorf("a CA beside a plain forward: %+v, want s3.tls.ca.unused naming tunnel-tls", verr)
	}
}

// The url's scheme and host reach the refusal of a redirect unchanged: none is
// followed, and the answer is the server's own.
func TestTheClientFollowsNoRedirect(t *testing.T) {
	var followed atomic.Int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Add(1)
	}))
	t.Cleanup(elsewhere.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.URL.Query().Get("moved") == "" {
			http.Redirect(w, r, elsewhere.URL+"/?moved=1", http.StatusTemporaryRedirect)
			return
		}
		answerNoBuckets(w, r)
	}))
	t.Cleanup(srv.Close)
	if verr := listed(t, map[string]any{"url": srv.URL}, plugin.TunnelNone); verr == nil {
		t.Error("a redirect was answered as a listing")
	}
	if n := followed.Load(); n != 0 {
		t.Errorf("%d requests followed the redirect", n)
	}
}

// The url's own words are never repeated by the refusal of what it holds.
func TestACredentialTypedIntoTheURLIsNeverRepeated(t *testing.T) {
	password := strings.Repeat("p", 4) + "word"
	for _, raw := range []string{
		"AKIA:" + password + "@127.0.0.1:1",
		"http://AKIA:" + password + "@127.0.0.1:1",
		"http://127.0.0.1:1/?secret=" + password,
		(&url.URL{Scheme: "https", Host: "127.0.0.1:1", User: url.UserPassword("AKIA", password+"/x")}).String(),
	} {
		verr := listed(t, map[string]any{"url": raw}, plugin.TunnelNone)
		if verr == nil || verr.Code != "s3.url.invalid" || verr.Input != "url" {
			t.Errorf("%+v, want s3.url.invalid naming url", verr)
			continue
		}
		if said := verr.Message + " " + verr.Hint; strings.Contains(said, password) {
			t.Errorf("the refusal repeats the password: %s", said)
		}
	}
}

// A dial that failed at a proxy is the proxy's to fix, and what is known of
// MinIO's own port says nothing about it.
func TestAProxyThatDoesNotTakeTheCallIsNotReadAsTheServer(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "http://s3.internal:9000/", Err: &net.OpError{Op: "proxyconnect", Net: "tcp",
		Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}}
	verr := classify(err, req(t, "s3.overview", map[string]any{"url": "http://s3.internal:9000"}))
	if verr.Code != "s3.conn.refused" || !strings.Contains(verr.Hint, "NO_PROXY") || strings.Contains(verr.Hint, "MinIO") {
		t.Errorf("%s %q, want s3.conn.refused about the proxy", verr.Code, verr.Hint)
	}
}

// A CA a profile reads from a Secret is a file written for the call alone and
// gone once it returns (Request.Temporary). No command offered and no refusal
// names its path, none tells its reader to export a copy they do not have, and
// the profile is what reaches the CA again.
func TestACAWrittenForOneCallIsNeverHandedOn(t *testing.T) {
	ca := newTestCA(t)
	temporary := func(id string, values map[string]any) plugin.Request {
		values["access-key"], values["secret-key"] = "k", "s"
		return req(t, id, values).WithProfile("lab", plugin.TunnelNone).WithTemporary("ca-file")
	}
	r := temporary("s3.object.copy", map[string]any{"url": "https://s3.internal:9000", "ca-file": ca.file})
	call := rmCall(r, "shop", "k")
	if strings.Contains(call, ca.file) || strings.Contains(call, "ca-file") || !strings.Contains(call, "--profile lab") {
		t.Errorf("removal = %q, want the profile and no CA path", call)
	}

	notPEM := filepath.Join(t.TempDir(), "kept.pem")
	if err := os.WriteFile(notPEM, []byte("no"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := ca.serve(t, true, time.Now().Add(time.Hour))
	for _, tc := range []struct{ why, path, code string }{
		{"not PEM", notPEM, "s3.tls.ca.invalid"},
		{"not there", filepath.Join(t.TempDir(), "gone.pem"), "s3.tls.ca.unreadable"},
		{"another CA", newTestCA(t).file, "s3.tls.untrusted"},
	} {
		_, err := runBucketList(context.Background(), temporary("s3.bucket.list",
			map[string]any{"url": srv.URL, "ca-file": tc.path}))
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != tc.code {
			t.Errorf("%s: %v, want %s", tc.why, err, tc.code)
			continue
		}
		said := verr.Message + " " + verr.Hint
		if strings.Contains(said, tc.path) || strings.Contains(said, "export") {
			t.Errorf("%s: %q names the call's own file or a copy to export", tc.why, said)
		}
	}
}
