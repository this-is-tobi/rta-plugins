package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	stdnet "net"
	"strings"
	"testing"
	"time"

	"go.etcd.io/etcd/api/v3/etcdserverpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// secret is a password as an operator might type one into the address, built at
// run time so the source holds nothing that reads as a credential.
func secret() string { return strings.Repeat("hush", 3) }

// The address is the one setting every refusal, hint and dry run repeats, so a
// password typed into it was printed, sent to an agent and recorded with them:
// by a refusal of a host:port that did not parse, and, behind https://, on
// every answer of a call that connected, etcd's client ignoring the user info.
func TestACredentialInTheAddressIsRefusedAndNeverRepeated(t *testing.T) {
	password := secret()
	for _, address := range []string{
		"root:" + password + "@127.0.0.1:2379",
		"http://root:" + password + "@127.0.0.1:2379",
		"https://root:" + password + "@127.0.0.1:2379",
		"https://root:" + password + "/x@127.0.0.1:2379",
		password + "@127.0.0.1",
	} {
		for _, sf := range verdictSurfaces {
			values := map[string]any{"address": address, "out": t.TempDir() + "/etcd.snap"}
			r := req(t, "etcd.overview", values).WithSurface(sf)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			c, verr := connectWithin(ctx, r, time.Second)
			cancel()
			if verr == nil {
				_ = c.Close()
				t.Fatalf("%s: connected", sf)
			}
			assertSilentRefusal(t, verr, password)

			if sf == plugin.SurfaceMCP {
				continue
			}
			dry := plugin.NewRequest(plugin.Resolve(capabilityOf(t, "etcd.snapshot"), plugin.Inputs{Caller: values}),
				true, false).WithSurface(sf)
			v, err := runSnapshot(context.Background(), dry)
			if err == nil {
				t.Fatalf("%s: the dry run answered %v", sf, v)
			}
			assertSilentRefusal(t, view.AsError(err, "etcd.test"), password)
		}
	}
}

func assertSilentRefusal(t *testing.T, verr *view.Error, password string) {
	t.Helper()
	if verr.Code != "etcd.address.invalid" || verr.Input != "address" {
		t.Errorf("got %s (input %q) %q, want etcd.address.invalid on address", verr.Code, verr.Input, verr.Message)
	}
	if said := verr.Message + "\n" + verr.Hint; strings.Contains(said, password) {
		t.Errorf("the refusal repeats the password: %q", said)
	}
}

// etcd's own tools take a URL or a socket where the Service takes host[:port],
// and every form that connected has to go on connecting: the scheme comes off
// before the Service reads the address, and https:// still turns TLS on with
// no setting saying so.
func TestEveryFormOfAddressTheClientDialsIsStillRead(t *testing.T) {
	for _, tc := range []struct {
		address string
		dial    string
		tls     bool
	}{
		{"etcd-0.internal", "etcd-0.internal:2379", false},
		{" etcd-0.internal:4001 ", "etcd-0.internal:4001", false},
		{"[::1]", "[::1]:2379", false},
		{"http://etcd-0.internal", "etcd-0.internal:2379", false},
		{"HTTP://etcd-0.internal:4001/", "etcd-0.internal:4001", false},
		{"http://etcd-0.internal:4001/v3/", "etcd-0.internal:4001", false},
		{"https://etcd-0.internal", "etcd-0.internal:2379", true},
		{"HTTPS://etcd-0.internal:2379/", "etcd-0.internal:2379", true},
		{"unix:///run/etcd.sock", "", false},
		{"unix:etcd.sock", "", false},
		{"unixs:///run/me@here/etcd.sock", "", false},
	} {
		l, verr := connection(req(t, "etcd.overview", map[string]any{"address": tc.address}))
		if verr != nil {
			t.Errorf("%q was refused: %s %q", tc.address, verr.Code, verr.Message)
			continue
		}
		if l.to.addr != tc.dial || (l.plan.Config != nil) != tc.tls || (l.to.tls != nil) != (tc.tls && tc.dial != "") {
			t.Errorf("%q: dialled %q with TLS %v, want %q with %v", tc.address, l.to.addr, l.plan.Config != nil, tc.dial, tc.tls)
		}
	}
}

// What never reached one member, or reached one the operator had not named, is
// refused before anything is dialled, and by the setting rather than its value.
func TestAnAddressThatNamesNoOneMemberIsRefused(t *testing.T) {
	token := secret()
	for address, why := range map[string]string{
		"tcp://127.0.0.1:2379":                  "its scheme is not one etcd's client dials",
		"dns:///etcd.internal":                  "its scheme is not one etcd's client dials",
		"etcd-0:2379,etcd-1:2379":               "it names several members",
		":2379":                                 "it names no host",
		"127.0.0.1:etcd-client":                 "its port is not a number",
		"http://127.0.0.1:2379?token=" + token:  "it holds more than a host and a port",
		"https://127.0.0.1:2379/#frag-" + token: "it holds more than a host and a port",
		"fe80::1%en0":                           "neither a host nor a host and a port",
		"root:" + token + "@127.0.0.1:2379":     "the credential is in --username and --password",
	} {
		_, verr := connection(req(t, "etcd.overview", map[string]any{"address": address}))
		if verr == nil {
			t.Errorf("%q was read", address)
			continue
		}
		if verr.Code != "etcd.address.invalid" || verr.Input != "address" || !strings.Contains(verr.Message, why) {
			t.Errorf("%q: %s %q, want etcd.address.invalid saying %q", address, verr.Code, verr.Message, why)
		}
		if !strings.Contains(verr.Hint, "a unix: socket") {
			t.Errorf("%q: hint %q does not say what an address may be", address, verr.Hint)
		}
		if strings.Contains(verr.Message+verr.Hint, token) {
			t.Errorf("%q: the refusal repeats the value: %q %q", address, verr.Message, verr.Hint)
		}
	}
}

// The preview of a snapshot stands for the call, so a certificate file the call
// could not read is said by the preview.
func TestTheSnapshotPreviewReadsTheCertificateFiles(t *testing.T) {
	dir := t.TempDir()
	r := plugin.NewRequest(plugin.Resolve(capabilityOf(t, "etcd.snapshot"), plugin.Inputs{Caller: map[string]any{
		"ca-file": dir + "/absent.pem", "out": dir + "/etcd.snap"}}), true, false)
	_, err := runSnapshot(context.Background(), r)
	if err == nil || view.AsError(err, "etcd.test").Code != "etcd.tls.ca.unreadable" {
		t.Errorf("got %v, want etcd.tls.ca.unreadable", err)
	}
}

// selfSigned is a member serving etcd's KV over TLS with a certificate for
// 127.0.0.1 that nothing on this machine vouches for, and its DER.
func selfSigned(t *testing.T) (addr string, der []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "rta test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []stdnet.IP{stdnet.ParseIP("127.0.0.1")},
		KeyUsage:    x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err = x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	addr = serveGRPC(t, func(s *grpc.Server) { etcdserverpb.RegisterKVServer(s, emptyKV{}) },
		grpc.Creds(credentials.NewTLS(&tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		})))
	return addr, der
}

// A certificate nothing here trusts is handed to the host to be trusted on
// first use, and once trusted the client's own handshake takes it, behind
// https:// as behind the switch. Another certificate there is then a change,
// not merely an unknown issuer.
func TestACertificateTrustedOnFirstUseIsTakenByTheClientItself(t *testing.T) {
	addr, der := selfSigned(t)
	for name, values := range map[string]map[string]any{
		"the switch": {"address": addr, "tls": true},
		"https://":   {"address": "https://" + addr},
	} {
		r := req(t, "etcd.overview", values)
		_, verr := connectWithin(context.Background(), r, 5*time.Second)
		if verr == nil || verr.Code != "etcd.tls.untrusted" || len(verr.Presented) == 0 {
			t.Fatalf("%s: %+v, want etcd.tls.untrusted carrying what was presented", name, verr)
		}
		if !strings.HasPrefix(verr.Message, addr+" ") {
			t.Errorf("%s: message %q does not name the member", name, verr.Message)
		}
		c, verr := connectWithin(context.Background(), r.WithTrusted([][]byte{der}), 5*time.Second)
		if verr != nil {
			t.Fatalf("%s: the trusted certificate was refused: %s %q", name, verr.Code, verr.Message)
		}
		_, err := c.Get(context.Background(), "k")
		_ = c.Close()
		if err != nil {
			t.Fatalf("%s: connected and could not read: %v", name, err)
		}
		_, other := selfSigned(t)
		_, verr = connectWithin(context.Background(), r.WithTrusted([][]byte{other}), 5*time.Second)
		if verr == nil || verr.Code != "etcd.tls.changed" {
			t.Errorf("%s: %+v, want etcd.tls.changed", name, verr)
		}
	}
}

// The token leaves for the members the list names only over TLS, and a
// certificate file that cannot be read is no TLS.
func TestOnlyAPlanThatReadsIsOverTLS(t *testing.T) {
	for _, tc := range []struct {
		values map[string]any
		want   bool
	}{
		{map[string]any{"address": "etcd.internal"}, false},
		{map[string]any{"address": "etcd.internal", "tls": true}, true},
		{map[string]any{"address": "etcd.internal", "ca-file": writeCAFile(t)}, true},
		{map[string]any{"address": "etcd.internal", "ca-file": t.TempDir() + "/absent.pem"}, false},
		{map[string]any{"address": "unix:etcd.sock", "tls": true}, true},
		{map[string]any{"address": "tcp://etcd.internal", "tls": true}, false},
	} {
		if got := overTLS(req(t, "etcd.overview", tc.values)); got != tc.want {
			t.Errorf("%v: %v, want %v", tc.values, got, tc.want)
		}
	}
}
