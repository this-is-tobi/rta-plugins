package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The forward turns TLS off, and a CA or a name to check turns TLS back
// on over it, at verify-full: the one mode that checks a name, which a
// forward's end never is. Nothing else on the line says TLS, so without this
// a certificate behind a profile's forward could not be verified at all.
func TestAServerNameOrACATurnsTLSOnOverAForward(t *testing.T) {
	ca := testCA(t)
	cert, key := pairIn(t, t.TempDir(), "client")
	forwarded := func(extra map[string]any) plugin.Request {
		values := map[string]any{"host": "127.0.0.1", "port": 54321, "tls": "disable"}
		for k, v := range extra {
			values[k] = v
		}
		return reqFor(t, "pg.status", values).WithProfile("prod", plugin.TunnelKube)
	}
	for _, tc := range []struct {
		name   string
		extra  map[string]any
		tunnel plugin.Tunnel
		want   string
	}{
		{"nothing asks for TLS", nil, plugin.TunnelKube, "disable"},
		{"a name", map[string]any{"tls-server-name": "db.internal"}, plugin.TunnelKube, "verify-full"},
		{"a CA", map[string]any{"ca-file": ca}, plugin.TunnelKube, "verify-full"},
		{"this machine's CAs", map[string]any{"ca-file": "system"}, plugin.TunnelKube, "verify-full"},
		{"a client pair", map[string]any{"cert-file": cert, "key-file": key}, plugin.TunnelKube, "verify-full"},
		{"a name through an ssh forward", map[string]any{"tls-server-name": "db.internal"}, plugin.TunnelSSH,
			"verify-full"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := forwarded(tc.extra).WithProfile("prod", tc.tunnel)
			cfg, verr := configOf(r)
			if verr != nil {
				t.Fatal(verr)
			}
			if verifies := cfg.TLSConfig != nil && !cfg.TLSConfig.InsecureSkipVerify; verifies != (tc.want == "verify-full") {
				t.Errorf("the certificate and its name are checked: %v, want what %s does", verifies, tc.want)
			}
			if env := childEnv(r); !slices.Contains(env, "PGSSLMODE="+tc.want) {
				t.Errorf("the child's mode is not the connection's: %v", env)
			}
		})
	}
}

// A name beside a connection that would not check it is refused, since a
// name given is an operator expecting a check: beside disable the call goes
// in the clear, and beside the modes below verify-full no name is checked.
func TestAServerNameBesideAConnectionThatChecksNoNameIsRefused(t *testing.T) {
	ca := testCA(t)
	for _, tc := range []struct {
		name   string
		values map[string]any
		tunnel plugin.Tunnel
		code   string
	}{
		{"disabled", map[string]any{"host": "10.0.0.5", "tls": "disable"}, plugin.TunnelNone, "pg.tls.name.unused"},
		{"prefer", map[string]any{"host": "10.0.0.5", "tls": "prefer"}, plugin.TunnelNone, "pg.tls.name.unused"},
		{"verify-ca", map[string]any{"host": "10.0.0.5", "tls": "verify-ca", "ca-file": ca}, plugin.TunnelNone, "pg.tls.name.unused"},
		{"a host that is a name", map[string]any{"host": "db.internal", "tls": "verify-full"}, plugin.TunnelNone, ""},
		{"verify-full at an address", map[string]any{"host": "10.0.0.5", "tls": "verify-full"}, plugin.TunnelNone, ""},
		{"a forward", map[string]any{"host": "127.0.0.1", "tls": "disable"}, plugin.TunnelKube, ""},
		{"an IPv6 address", map[string]any{"host": "::1", "tls": "verify-full"}, plugin.TunnelNone, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.values["tls-server-name"] = "svc.example.internal"
			verr := checkTransport(reqFor(t, "pg.status", tc.values).WithProfile("prod", tc.tunnel))
			switch {
			case tc.code == "" && verr != nil:
				t.Errorf("refused: %s: %s", verr.Code, verr.Message)
			case tc.code != "" && (verr == nil || verr.Code != tc.code):
				t.Errorf("got %v, want %s", verr, tc.code)
			}
		})
	}
}

// libpq has no setting for the name a certificate is checked for. A child
// that is given the name as its host and the address as hostaddr dials the
// address and checks the name, which is what the driver does with the name on
// its TLS configuration; both are handed the same one.
func TestTheChildrenCheckTheNameTheDriverChecks(t *testing.T) {
	values := map[string]any{"host": "127.0.0.1", "port": 54321, "tls": "disable",
		"tls-server-name": "svc.example.internal"}
	r := reqFor(t, "pg.dump", values).WithProfile("prod", plugin.TunnelKube)
	if args := dumpArgs(r); !slices.Contains(args, "--host=svc.example.internal") {
		t.Errorf("dump argv = %q, want the name as the host", args)
	}
	if args := restoreArgs(r, formatCustom, "/tmp/x.dump"); !slices.Contains(args, "--host=svc.example.internal") {
		t.Errorf("restore argv = %q, want the name as the host", args)
	}
	env := childEnv(r)
	for _, want := range []string{"PGHOSTADDR=127.0.0.1", "PGSSLMODE=verify-full"} {
		if !slices.Contains(env, want) {
			t.Errorf("the child's environment lacks %s: %v", want, env)
		}
	}

	plain := reqFor(t, "pg.dump", map[string]any{"host": "127.0.0.1", "port": 54321})
	if args := dumpArgs(plain); !slices.Contains(args, "--host=127.0.0.1") {
		t.Errorf("dump argv = %q, want the host", args)
	}
	for _, kv := range childEnv(plain) {
		if strings.HasPrefix(kv, "PGHOSTADDR=") {
			t.Errorf("a hostaddr with no name to check: %s", kv)
		}
	}
}

// What a dump's restore line carries to reach the same server again through
// a forward: the profile, and what turned TLS on there, never a mode the
// host would refuse beside the profile.
func TestTheRestoreLineCarriesWhatTurnedTLSOnOverAForward(t *testing.T) {
	ca := testCA(t)
	r := reqFor(t, "pg.dump", map[string]any{"host": "127.0.0.1", "port": 54321, "tls": "disable",
		"ca-file": ca, "tls-server-name": "svc.example.internal"}).WithProfile("prod", plugin.TunnelKube)
	line := restoreCommand(r, "/backups/app.dump")
	for _, want := range []string{"--profile prod", "--ca-file " + ca, "--tls-server-name svc.example.internal"} {
		if !strings.Contains(line, want) {
			t.Errorf("restore line = %q, want %q in it", line, want)
		}
	}
	for _, unwanted := range []string{"--tls ", "--host", "--port"} {
		if strings.Contains(line, unwanted) {
			t.Errorf("restore line = %q names %s, which the profile's forward fills or forces", line, unwanted)
		}
	}
	direct := restoreCommand(reqFor(t, "pg.dump", map[string]any{"host": "10.0.0.5", "tls": "verify-full",
		"ca-file": ca, "tls-server-name": "svc.example.internal"}), "/backups/app.dump")
	for _, want := range []string{"--tls verify-full", "--ca-file " + ca, "--tls-server-name svc.example.internal"} {
		if !strings.Contains(direct, want) {
			t.Errorf("direct restore line = %q, want %q in it", direct, want)
		}
	}
}

// A certificate for another name than the one checked is named as that, with
// the names it carries and the setting that moves the check. Through a forward
// the host dialled is 127.0.0.1, which a service's certificate names only by
// luck, and the cure is tls-server-name and never anything that checks less.
func TestACertificateForAnotherNameIsNamedAsThat(t *testing.T) {
	cert := &x509.Certificate{DNSNames: []string{"svc.example.internal", "b", "c", "d"}}
	refuse := func(values map[string]any, tunnel plugin.Tunnel, sf plugin.Surface) (code, message, hint string) {
		r := reqFor(t, "pg.status", values).WithProfile("prod", tunnel).WithSurface(sf)
		verr := classify(&tls.CertificateVerificationError{
			Err: x509.HostnameError{Certificate: cert, Host: "127.0.0.1"}}, r)
		return verr.Code, verr.Message, verr.Hint
	}

	code, message, hint := refuse(map[string]any{"host": "127.0.0.1", "port": 54321}, plugin.TunnelKube, plugin.SurfaceCLI)
	if code != "pg.tls.forward" ||
		!strings.Contains(message, "the certificate behind profile prod (through its kube: forward) is for "+
			"svc.example.internal, b, c and 1 more, not for 127.0.0.1") ||
		!strings.Contains(hint, "the name the server answers as instead: --tls-server-name") ||
		strings.Contains(hint, "--tls ") || strings.Contains(hint, "verify-ca") {
		t.Errorf("through a forward: %s %q %q", code, message, hint)
	}

	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceTUI: "the tls-server-name box",
		plugin.SurfaceMCP: "the operator's `tls-server-name` setting",
	} {
		if _, _, hint := refuse(map[string]any{"host": "127.0.0.1"}, plugin.TunnelSSH, sf); !strings.Contains(hint, want) {
			t.Errorf("%s: hint = %q, want %q", sf, hint, want)
		}
	}

	code, _, hint = refuse(map[string]any{"host": "10.0.0.5", "tls": "verify-full"}, plugin.TunnelNone, plugin.SurfaceCLI)
	if code != "pg.tls.name" || !strings.Contains(hint, "--tls-server-name checks it for one of those names in place of 127.0.0.1, as strictly") {
		t.Errorf("an address, directly: %s %q, want the name setting offered", code, hint)
	}
	code, _, hint = refuse(map[string]any{"host": "db.internal", "tls": "verify-full"}, plugin.TunnelNone, plugin.SurfaceCLI)
	if code != "pg.tls.name" || !strings.Contains(hint, "or reach the server by one of them") {
		t.Errorf("a name, directly: %s %q, want the name setting and the host offered", code, hint)
	}
	code, message, hint = refuse(map[string]any{"host": "127.0.0.1", "tls": "disable", "tls-server-name": "other"},
		plugin.TunnelKube, plugin.SurfaceCLI)
	if code != "pg.tls.name" || !strings.Contains(message, "not for 127.0.0.1") ||
		!strings.Contains(hint, "the certificate is checked for the name in --tls-server-name") {
		t.Errorf("a name given and not matched: %s %q %q", code, message, hint)
	}
}

// The whole path, with no PostgreSQL behind it: the driver is pointed at a
// listener that answers the SSL request and speaks TLS with a certificate for
// svc.example.internal alone, at the address a forward's end would be. Given
// the name, the handshake verifies and the failure is the server hanging up
// after it; without it the certificate is refused for 127.0.0.1, and named.
func TestTheDriverChecksTheCertificateForTheNameGiven(t *testing.T) {
	addr, ca := pgBehindAForward(t)
	host, port, _ := net.SplitHostPort(addr)
	portNumber, _ := strconv.Atoi(port)
	through := func(extra map[string]any) plugin.Request {
		values := map[string]any{"host": host, "port": portNumber, "tls": "disable", "ca-file": ca}
		for k, v := range extra {
			values[k] = v
		}
		return reqFor(t, "pg.status", values).WithProfile("lab", plugin.TunnelKube)
	}

	_, verr := connect(context.Background(), through(nil))
	if verr == nil || verr.Code != "pg.tls.forward" {
		t.Fatalf("through a forward with no name: %v, want pg.tls.forward", verr)
	}

	_, verr = connect(context.Background(), through(map[string]any{"tls-server-name": "svc.example.internal"}))
	if verr == nil {
		t.Fatal("a listener that is no PostgreSQL connected")
	}
	if strings.HasPrefix(verr.Code, "pg.tls.") {
		t.Errorf("the name the certificate is for was refused: %s: %s", verr.Code, verr.Message)
	}

	_, verr = connect(context.Background(), through(map[string]any{"tls-server-name": "other.example.internal"}))
	if verr == nil || verr.Code != "pg.tls.name" || !strings.Contains(verr.Hint, "checked for the name in --tls-server-name") {
		t.Errorf("a name the certificate is not for: %v, want pg.tls.name naming the setting", verr)
	}
}

type issuer struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func newCA(t *testing.T) (issuer, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "rta test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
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
	return issuer{cert, key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// certFor is a server's certificate, issued by ca for hosts, each a name or an
// address.
func certFor(t *testing.T, ca issuer, hosts ...string) tls.Certificate {
	t.Helper()
	return serverCert(t, &ca, hosts)
}

// selfSigned is a server's certificate that no CA issued.
func selfSigned(t *testing.T, hosts ...string) tls.Certificate {
	t.Helper()
	return serverCert(t, nil, hosts)
}

func serverCert(t *testing.T, ca *issuer, hosts []string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "a server"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, host := range hosts {
		if ip := net.ParseIP(host); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, host)
		}
	}
	by := issuer{cert: tmpl, key: key}
	if ca != nil {
		by = *ca
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, by.cert, &key.PublicKey, by.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// pgBehindAForward serves what PostgreSQL's TLS does and no more: it answers
// the SSL request with S, speaks TLS with a certificate for
// svc.example.internal issued by a CA written to a file whose path it returns
// beside the address, and hangs up when the handshake is over.
func pgBehindAForward(t *testing.T) (addr, caFile string) {
	t.Helper()
	ca, caPEM := newCA(t)
	caFile = caFileOf(t, caPEM)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	config := &tls.Config{MinVersion: tls.VersionTLS12,
		Certificates: []tls.Certificate{certFor(t, ca, "svc.example.internal")}}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				var request [8]byte
				if _, err := io.ReadFull(conn, request[:]); err != nil ||
					binary.BigEndian.Uint32(request[4:]) != 80877103 {
					return
				}
				if _, err := conn.Write([]byte{'S'}); err != nil {
					return
				}
				_ = tls.Server(conn, config).Handshake()
			}()
		}
	}()
	return l.Addr().String(), caFile
}
