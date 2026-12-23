package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What an attempt at a server takes from it, from the least to the most.
const (
	inTheClear    = "in the clear"
	overAnyTLS    = "over TLS, whoever answers"
	anyNameOfACA  = "over TLS, from a server the CA vouches for"
	thatNameOfACA = "over TLS, from that server alone"
)

// attempts is what each connection the driver would open for r takes from a
// server, in the order it tries them, read by offering each one three servers:
// the one asked for, another one of the same CA, and one nothing vouches for.
func attempts(t *testing.T, r plugin.Request, name string, ca issuer) []string {
	t.Helper()
	cfg, verr := configOf(r)
	if verr != nil {
		t.Fatal(verr)
	}
	configs := []*tls.Config{cfg.TLSConfig}
	for _, fallback := range cfg.Fallbacks {
		configs = append(configs, fallback.TLSConfig)
	}
	stranger, _ := newCA(t)
	var took []string
	for _, c := range configs {
		if c == nil {
			took = append(took, inTheClear)
			continue
		}
		that := handshake(t, c, certFor(t, ca, name)) == nil
		another := handshake(t, c, certFor(t, ca, "another.internal")) == nil
		unknown := handshake(t, c, certFor(t, stranger, name)) == nil
		switch [3]bool{that, another, unknown} {
		case [3]bool{true, true, true}:
			took = append(took, overAnyTLS)
		case [3]bool{true, true, false}:
			took = append(took, anyNameOfACA)
		case [3]bool{true, false, false}:
			took = append(took, thatNameOfACA)
		default:
			t.Errorf("an attempt takes the server asked for: %v, another of its CA: %v, one nothing vouches for: %v",
				that, another, unknown)
		}
	}
	return took
}

// handshake is the client's verdict on a server presenting cert, reached the
// way c says.
func handshake(t *testing.T, c *tls.Config, cert tls.Certificate) error {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		far, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = far.Close() }()
		_ = tls.Server(far, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}).Handshake()
	}()
	near, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = near.Close() }()
	return tls.Client(near, c).Handshake()
}

func caFileOf(t *testing.T, caPEM []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, caPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// **Every connection the driver would open is as protected as the mode says.**
// It opens more than one: prefer's second is the one in the clear, and a host
// that lists servers has one for each. A plan put on the first alone left the
// others as the driver built them, which check this machine's own CAs and not
// the one that was named.
func TestEveryAttemptTheDriverMakesIsProtectedAsTheModeSays(t *testing.T) {
	ca, caPEM := newCA(t)
	file := caFileOf(t, caPEM)
	cert, key := pairIn(t, t.TempDir(), "client")
	for name, tc := range map[string]struct {
		values map[string]any
		tunnel plugin.Tunnel
		want   []string
	}{
		"disable":     {map[string]any{"tls": "disable"}, plugin.TunnelNone, []string{inTheClear}},
		"prefer":      {map[string]any{"tls": "prefer"}, plugin.TunnelNone, []string{overAnyTLS, inTheClear}},
		"no mode":     {map[string]any{}, plugin.TunnelNone, []string{overAnyTLS, inTheClear}},
		"require":     {map[string]any{"tls": "require"}, plugin.TunnelNone, []string{overAnyTLS}},
		"verify-ca":   {map[string]any{"tls": "verify-ca", "ca-file": file}, plugin.TunnelNone, []string{anyNameOfACA}},
		"verify-full": {map[string]any{"tls": "verify-full", "ca-file": file}, plugin.TunnelNone, []string{thatNameOfACA}},
		"verify-full, two servers": {map[string]any{"tls": "verify-full", "ca-file": file, "host": "db.internal,db.internal"},
			plugin.TunnelNone, []string{thatNameOfACA, thatNameOfACA}},
		"prefer, two servers": {map[string]any{"tls": "prefer", "host": "db.internal,db.internal"},
			plugin.TunnelNone, []string{overAnyTLS, inTheClear, overAnyTLS, inTheClear}},
		"a socket": {map[string]any{"tls": "verify-full", "ca-file": file, "host": "/var/run/postgresql"},
			plugin.TunnelNone, []string{inTheClear}},
		"a forward":           {map[string]any{"tls": "disable"}, plugin.TunnelKube, []string{inTheClear}},
		"a forward and a CA":  {map[string]any{"tls": "disable", "ca-file": file}, plugin.TunnelKube, []string{thatNameOfACA}},
		"over ssh, and a CA":  {map[string]any{"tls": "disable", "ca-file": file}, plugin.TunnelSSH, []string{thatNameOfACA}},
		"a forward and a two": {map[string]any{"tls": "disable", "ca-file": file, "cert-file": cert, "key-file": key}, plugin.TunnelKube, []string{thatNameOfACA}},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.values["host"] == nil {
				tc.values["host"] = "db.internal"
			}
			r := reqFor(t, "pg.status", tc.values)
			if tc.tunnel != plugin.TunnelNone {
				r = r.WithProfile("lab", tc.tunnel)
			}
			if got := attempts(t, r, "db.internal", ca); !slices.Equal(got, tc.want) {
				t.Errorf("the driver connects %q, want %q", got, tc.want)
			}
		})
	}
}

// Through a forward the name is tls-server-name's, whichever server the forward
// ends at.
func TestThroughAForwardTheCertificateIsCheckedForTheNameGiven(t *testing.T) {
	ca, caPEM := newCA(t)
	r := reqFor(t, "pg.status", map[string]any{"host": "127.0.0.1", "tls": "disable", "ca-file": caFileOf(t, caPEM),
		"tls-server-name": "db.internal"}).WithProfile("lab", plugin.TunnelKube)
	if got := attempts(t, r, "db.internal", ca); !slices.Equal(got, []string{thatNameOfACA}) {
		t.Errorf("the driver connects %q, want the name given and no other", got)
	}
}

// A setting that asks for TLS over a forward does so alone, and one that cannot
// be used is refused there and not passed over for a connection in the clear.
func TestASettingThatTurnsTLSOnIsNeverPassedOverForThePlainForward(t *testing.T) {
	dir := t.TempDir()
	cert, key := pairIn(t, dir, "client")
	for name, tc := range map[string]struct {
		values map[string]any
		code   string
	}{
		"half a pair, no key":         {map[string]any{"cert-file": cert}, "pg.tls.key.missing"},
		"half a pair, no certificate": {map[string]any{"key-file": key}, "pg.tls.cert.missing"},
		"a CA that is not there":      {map[string]any{"ca-file": filepath.Join(dir, "absent.pem")}, "pg.tls.ca.unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			port, logins := fakePG(t, nil)
			tc.values["host"], tc.values["port"], tc.values["tls"] = "127.0.0.1", port, "disable"
			_, verr := connect(context.Background(), reqFor(t, "pg.status", tc.values).WithProfile("lab", plugin.TunnelKube))
			if verr == nil || verr.Code != tc.code {
				t.Errorf("got %v, want %s", verr, tc.code)
			}
			if in := logins(); len(in) != 0 {
				t.Errorf("it logged in through the forward in the clear: %+v", in)
			}
		})
	}
	for name, values := range map[string]map[string]any{
		"a name":        {"tls-server-name": "db.internal"},
		"this machine":  {"ca-file": "system"},
		"a client pair": {"cert-file": cert, "key-file": key},
	} {
		values["host"], values["tls"] = "127.0.0.1", "disable"
		cfg, verr := configOf(reqFor(t, "pg.status", values).WithProfile("lab", plugin.TunnelKube))
		if verr != nil {
			t.Fatalf("%s: %v", name, verr)
		}
		if cfg.TLSConfig == nil || cfg.TLSConfig.InsecureSkipVerify || cfg.TLSConfig.RootCAs != nil || len(cfg.Fallbacks) != 0 {
			t.Errorf("%s: the forward is not at verify-full against this machine's CAs alone", name)
		}
	}
}

// The password goes to the server the mode takes and to no other: over TLS to
// one that has it, and in the clear only where the mode says so.
func TestThePasswordCrossesOnlyWhereTheModeLetsIt(t *testing.T) {
	ca, caPEM := newCA(t)
	file := caFileOf(t, caPEM)
	cert, key := pairIn(t, t.TempDir(), "client")
	serves := func(names ...string) *tls.Config {
		return &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequestClientCert,
			Certificates: []tls.Certificate{certFor(t, ca, names...)}}
	}
	password := "sent" + "-once"
	for name, tc := range map[string]struct {
		offers *tls.Config
		values map[string]any
		tunnel plugin.Tunnel
		want   *login
		code   string
	}{
		"prefer, a server with TLS": {serves("another.internal"), map[string]any{"tls": "prefer"}, "", &login{overTLS: true, password: password}, ""},
		"prefer, a server without":  {nil, map[string]any{"tls": "prefer"}, "", &login{password: password}, ""},
		"disable":                   {serves("127.0.0.1"), map[string]any{"tls": "disable"}, "", &login{password: password}, ""},
		"require, a server without": {nil, map[string]any{"tls": "require"}, "", nil, "pg.tls.unsupported"},
		"verify-ca, a server without": {nil, map[string]any{"tls": "verify-ca", "ca-file": file}, "", nil,
			"pg.tls.unsupported"},
		"verify-full": {serves("127.0.0.1"), map[string]any{"tls": "verify-full", "ca-file": file}, "",
			&login{overTLS: true, password: password}, ""},
		"verify-full, the client's certificate": {serves("127.0.0.1"), map[string]any{"tls": "verify-full", "ca-file": file,
			"cert-file": cert, "key-file": key}, "", &login{overTLS: true, presented: "postgres", password: password}, ""},
		"verify-full, another name": {serves("db.internal"), map[string]any{"tls": "verify-full", "ca-file": file}, "", nil,
			"pg.tls.name"},
		"verify-full, that name": {serves("db.internal"), map[string]any{"tls": "verify-full", "ca-file": file,
			"tls-server-name": "db.internal"}, "", &login{overTLS: true, name: "db.internal", password: password}, ""},
		"verify-full, no CA named": {serves("127.0.0.1"), map[string]any{"tls": "verify-full"}, "", nil, "pg.tls.untrusted"},
		"a forward":                {serves("db.internal"), map[string]any{"tls": "disable"}, plugin.TunnelKube, &login{password: password}, ""},
		"a forward, that name": {serves("db.internal"), map[string]any{"tls": "disable", "ca-file": file,
			"tls-server-name": "db.internal"}, plugin.TunnelKube, &login{overTLS: true, name: "db.internal", password: password}, ""},
		"a forward, no name": {serves("db.internal"), map[string]any{"tls": "disable", "ca-file": file}, plugin.TunnelKube, nil,
			"pg.tls.forward"},
		"a forward, a server without": {nil, map[string]any{"tls": "disable", "ca-file": file}, plugin.TunnelKube, nil,
			"pg.tls.unsupported"},
	} {
		t.Run(name, func(t *testing.T) {
			port, logins := fakePG(t, tc.offers)
			tc.values["host"], tc.values["port"], tc.values["password"] = "127.0.0.1", port, password
			r := reqFor(t, "pg.status", tc.values)
			if tc.tunnel != "" {
				r = r.WithProfile("lab", tc.tunnel)
			}
			conn, verr := connect(context.Background(), r)
			if verr == nil {
				_ = conn.Close(context.Background())
			}
			var code string
			if verr != nil {
				code = verr.Code
			}
			var want []login
			if tc.want != nil {
				want = []login{*tc.want}
			}
			if got := logins(); code != tc.code || !slices.Equal(got, want) {
				t.Errorf("logged in as %+v and answered %q, want %+v and %q (%v)", got, code, want, tc.code, verr)
			}
		})
	}
}

// A certificate nothing vouches for is offered to the operator to trust, and is
// the server's once they do: under the mode that checks one, and not where a CA
// was named, `system` among them, which says what vouches for the server and
// that nothing else does.
func TestACertificateTrustedOnFirstUseIsTheServers(t *testing.T) {
	ca, _ := newCA(t)
	theirs, other := certFor(t, ca, "127.0.0.1"), certFor(t, ca, "127.0.0.1")
	port, logins := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{theirs}})
	call := func(extra map[string]any, trusted ...tls.Certificate) *view.Error {
		values := map[string]any{"host": "127.0.0.1", "port": port, "tls": "verify-full"}
		for k, v := range extra {
			values[k] = v
		}
		r := reqFor(t, "pg.status", values)
		for _, c := range trusted {
			r = r.WithTrusted([][]byte{c.Certificate[0]})
		}
		conn, verr := connect(context.Background(), r)
		if verr == nil {
			_ = conn.Close(context.Background())
		}
		return verr
	}

	verr := call(nil)
	if verr == nil || verr.Code != "pg.tls.untrusted" || len(verr.Presented) == 0 ||
		!slices.Equal(verr.Presented[0], theirs.Certificate[0]) {
		t.Fatalf("a certificate nothing vouches for is not offered to be trusted: %v", verr)
	}
	if verr := call(nil, theirs); verr != nil {
		t.Errorf("the certificate that was trusted is refused: %s: %s", verr.Code, verr.Message)
	}
	if verr := call(nil, other); verr == nil || verr.Code != "pg.tls.changed" {
		t.Errorf("another certificate than the one trusted: %v, want pg.tls.changed", verr)
	}
	before := len(logins())
	for name, named := range map[string]string{"system": "system", "a file": caFileOf(t, otherCA(t))} {
		verr := call(map[string]any{"ca-file": named}, theirs)
		if verr == nil || verr.Code != "pg.tls.untrusted" {
			t.Fatalf("%s: a trusted certificate was read beside the CA that was named: %v", name, verr)
		}
		if len(verr.Presented) != 0 {
			t.Errorf("%s: a certificate is offered to be trusted where trusting it changes nothing", name)
		}
	}
	if got := len(logins()); got != before {
		t.Errorf("%d logins at a server that was refused", got-before)
	}
}

func otherCA(t *testing.T) []byte {
	t.Helper()
	_, caPEM := newCA(t)
	return caPEM
}

// The host is a host. An address with a password in it is refused before it is
// dialled, and by what is wrong with it: it was looked up as a name, and the
// refusal repeated it whole.
func TestAnAddressTypedIntoTheHostIsRefusedWithoutBeingRepeated(t *testing.T) {
	typed := "hunter" + "2"
	for _, host := range []string{
		"postgres://app:" + typed + "@db.internal/app",
		"app:" + typed + "@db.internal",
		"db.internal password=" + typed,
		"db.internal/" + typed,
	} {
		_, verr := connect(context.Background(), reqFor(t, "pg.status", map[string]any{"host": host}))
		if verr == nil || verr.Code != "pg.host.invalid" || verr.Input != "host" {
			t.Errorf("%d characters of an address: %v, want pg.host.invalid on the host", len(host), verr)
			continue
		}
		if strings.Contains(verr.Message+verr.Hint, typed) {
			t.Errorf("the refusal repeats the password in the address: %s — %s", verr.Message, verr.Hint)
		}
	}
	if _, verr := connect(context.Background(), reqFor(t, "pg.status", map[string]any{"host": " "})); verr == nil ||
		verr.Code != "pg.host.invalid" {
		t.Errorf("no host: %v, want pg.host.invalid and not whichever one the driver fills in", verr)
	}
}

// No failure repeats the password, whatever is in it: the driver quotes the
// connection string it could not use, and its redaction ends at a quote.
func TestNoRefusalRepeatsThePassword(t *testing.T) {
	password := "zq1' " + "zq2" + "@zq3"
	closed := closedPort(t)
	bare, _ := fakePG(t, nil)
	ca, _ := newCA(t)
	tlsOnly, _ := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certFor(t, ca, "127.0.0.1")}})
	for name, values := range map[string]map[string]any{
		"nothing listening":          {"port": closed},
		"no TLS there":               {"port": bare, "tls": "require"},
		"a certificate nobody knows": {"port": tlsOnly, "tls": "verify-full"},
		"a mode that is none":        {"port": bare, "tls": "strict"},
		"a port that is none":        {"port": 700000},
	} {
		values["host"], values["password"] = "127.0.0.1", password
		_, verr := connect(context.Background(), reqFor(t, "pg.status", values))
		if verr == nil {
			t.Errorf("%s: it connected", name)
			continue
		}
		for _, part := range []string{"zq1", "zq2", "zq3"} {
			if strings.Contains(verr.Message+verr.Hint, part) {
				t.Errorf("%s: the refusal repeats the password: %s — %s", name, verr.Message, verr.Hint)
			}
		}
	}
}

func closedPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

// Through a kube: forward TLS ends the forward at the first clean disconnect, and
// the host trusts a server's first certificate there as it arrives and makes the
// call again on the same forward: the call that finds nothing listening is told
// to run again, and one that trusted nothing is not.
func TestTheCallThatTrustedACertificateOverAKubeForwardIsToldToRunAgain(t *testing.T) {
	ca, _ := newCA(t)
	r := reqFor(t, "pg.status", map[string]any{"host": "127.0.0.1", "port": closedPort(t), "tls": "disable",
		"tls-server-name": "db.internal"}).WithProfile("lab", plugin.TunnelKube)
	for name, tc := range map[string]struct {
		req   plugin.Request
		again bool
	}{
		"trusted": {r.WithTrusted([][]byte{certFor(t, ca, "db.internal").Certificate[0]}), true},
		"not":     {r, false},
	} {
		_, verr := connect(context.Background(), tc.req)
		if verr == nil || verr.Code != "pg.conn.refused" || !strings.Contains(verr.Hint, "ends at the first clean disconnect") ||
			strings.Contains(verr.Hint, "run it once more") != tc.again {
			t.Errorf("%s: got %v (%q), want pg.conn.refused, told to run again: %v", name, verr, hintOf(verr), tc.again)
		}
	}
}

// The plan takes the place of the checks the driver built, and not of what it
// knows of the connection: a server spoken to in TLS from the first byte wants
// the protocol named, and hangs up without it.
func TestTheProtocolTheDriverNamesIsKept(t *testing.T) {
	t.Setenv("PGSSLNEGOTIATION", "direct")
	cfg, verr := configOf(reqFor(t, "pg.status", map[string]any{"host": "db.internal", "tls": "verify-full"}))
	if verr != nil {
		t.Fatal(verr)
	}
	if !slices.Equal(cfg.TLSConfig.NextProtos, []string{"postgresql"}) {
		t.Errorf("the handshake names %q, want postgresql", cfg.TLSConfig.NextProtos)
	}
}

// An expired certificate is said to be one under every mode that checks it, and
// a name is brought up only where one was checked.
func TestAnExpiredCertificateIsNamedAsThat(t *testing.T) {
	past := selfSigned(t, "127.0.0.1")
	leaf, err := x509.ParseCertificate(past.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	leaf.NotAfter = leaf.NotBefore
	expired := &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{leaf},
		Err: x509.CertificateInvalidError{Cert: leaf, Reason: x509.Expired}}
	file := caFileOf(t, certBlock(past))
	for mode, named := range map[string]bool{"verify-ca": false, "verify-full": true} {
		verr := classify(expired, reqFor(t, "pg.status", map[string]any{"host": "127.0.0.1", "tls": mode, "ca-file": file}))
		if verr.Code != "pg.tls.rejected" || strings.Contains(verr.Hint, "--host") != named {
			t.Errorf("%s: %s (%q), want pg.tls.rejected, the host named: %v", mode, verr.Code, verr.Hint, named)
		}
	}
}

// A certificate that carries no name at all is not answered with another name to
// check it for.
func TestACertificateWithNoNamesIsToldToBeReissued(t *testing.T) {
	ca, caPEM := newCA(t)
	port, _ := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certFor(t, ca)}})
	_, verr := connect(context.Background(), reqFor(t, "pg.status", map[string]any{"host": "127.0.0.1", "port": port,
		"tls": "verify-full", "ca-file": caFileOf(t, caPEM)}))
	if verr == nil || verr.Code != "pg.tls.name" || !strings.Contains(verr.Hint, "reissued with 127.0.0.1") ||
		strings.Contains(verr.Hint, "--tls-server-name") {
		t.Errorf("got %v (%q), want the certificate reissued and no other name offered", verr, hintOf(verr))
	}
}

func hintOf(verr *view.Error) string {
	if verr == nil {
		return ""
	}
	return verr.Hint
}

// certBlock is cert as the PEM a CA file holds.
func certBlock(cert tls.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
}

// A server's own certificate, named as its CA, is what a dump takes in place of
// one trusted on first use: it vouches for the server here as it does in libpq.
func TestASelfSignedCertificateIsItsOwnCA(t *testing.T) {
	ca, _ := newCA(t)
	self := selfSigned(t, "127.0.0.1")
	port, logins := fakePG(t, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{self}})
	conn, verr := connect(context.Background(), reqFor(t, "pg.status", map[string]any{"host": "127.0.0.1", "port": port,
		"tls": "verify-full", "ca-file": caFileOf(t, certBlock(self))}))
	if verr != nil {
		t.Fatalf("a server's own certificate does not vouch for it: %s: %s", verr.Code, verr.Message)
	}
	_ = conn.Close(context.Background())
	if in := logins(); len(in) != 1 || !in[0].overTLS {
		t.Errorf("logins = %+v, want one over TLS", in)
	}
	if err := handshake(t, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: poolOf(ca)}, self); err == nil {
		t.Error("the certificate is another CA's, and this test says nothing")
	}
}

func poolOf(ca issuer) *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(ca.cert)
	return pool
}
