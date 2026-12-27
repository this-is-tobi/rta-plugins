package family

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1" //nolint:gosec // the padding caching_sha2_password's key exchange is defined with
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	stdnet "net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// issue is a certificate this CA signed from tmpl, whose serial and dates are
// filled when it leaves them out.
func (ca privateCA) issue(t *testing.T, tmpl *x509.Certificate) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl.SerialNumber = big.NewInt(3)
	if tmpl.NotAfter.IsZero() {
		tmpl.NotBefore, tmpl.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	}
	tmpl.KeyUsage = x509.KeyUsageDigitalSignature
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, &key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// clientPair is the files of a client certificate this CA signed for app and
// of its key.
func clientPair(t *testing.T, ca privateCA) (certFile, keyFile string) {
	t.Helper()
	pair := ca.issue(t, &x509.Certificate{Subject: pkix.Name{CommonName: "app"},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return writeFile(t, "client.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]})),
		writeFile(t, "client-key.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
}

// loginServer is a server that carries a login as far as the authentication
// plugin it names asks, and remembers what it was sent.
type loginServer struct {
	// cert is what it offers TLS with, nil for a server that offers none.
	cert *tls.Certificate
	// asksForCert is whether it asks the client for a certificate, as an
	// account created REQUIRE X509 has it do.
	asksForCert bool
	// auth is mysql_native_password when empty.
	auth string
	// breaksTLS is whether it answers the handshake it offered in the clear.
	breaksTLS bool

	port int
	mu   sync.Mutex
	saw  sight
}

// sight is what a connection showed the server.
type sight struct {
	// wire is every byte that crossed the socket towards the server.
	wire []byte
	// overTLS is whether the login came over TLS.
	overTLS bool
	// client is the common name of the certificate the client presented.
	client string
	// password is the one the client gave, once decrypted.
	password string
	// login is whether a login was sent at all.
	login bool
}

// tap is a connection whose reads are kept.
type tap struct {
	stdnet.Conn
	server *loginServer
}

func (c tap) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.server.see(func(s *sight) { s.wire = append(s.wire, b[:n]...) })
	return n, err
}

func (s *loginServer) see(add func(*sight)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	add(&s.saw)
}

func (s *loginServer) seen() sight {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saw
}

// scramble is the greeting's challenge, in the two parts it is sent in.
const scramble = "12345678" + "123456789012"

// loginKey is the key every login server has the password sealed with, made once: looking
// for its primes is most of what a server costs. No test sees another's through it, since a
// server only reads it, and what each was sent is its own.
var loginKey = sync.OnceValues(func() (*rsa.PrivateKey, error) { return rsa.GenerateKey(rand.Reader, 2048) })

func (s *loginServer) start(t *testing.T) *loginServer {
	t.Helper()
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	key, err := loginKey()
	if err != nil {
		t.Fatal(err)
	}
	s.port = ln.Addr().(*stdnet.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.login(tap{c, s}, key)
		}
	}()
	return s
}

func (s *loginServer) login(c stdnet.Conn, key *rsa.PrivateKey) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	auth := s.auth
	if auth == "" {
		auth = "mysql_native_password"
	}
	if writePacket(c, 0, greeting(auth, s.cert != nil)) != nil {
		return
	}
	payload, seq, err := readPacket(c)
	if err != nil {
		return
	}
	var rw io.ReadWriter = c
	const clientSSL = 1 << 11
	if s.cert != nil && (int(payload[0])|int(payload[1])<<8)&clientSSL != 0 {
		if s.breaksTLS {
			_ = writePacket(c, 2, append([]byte{0xff, 0x10, 0x04}, "#08004Too many connections"...))
			return
		}
		cfg := &tls.Config{Certificates: []tls.Certificate{*s.cert}, MinVersion: tls.VersionTLS12}
		if s.asksForCert {
			cfg.ClientAuth = tls.RequireAnyClientCert
		}
		tc := tls.Server(c, cfg)
		if tc.Handshake() != nil {
			return
		}
		s.see(func(saw *sight) {
			saw.overTLS = true
			if peers := tc.ConnectionState().PeerCertificates; len(peers) > 0 {
				saw.client = peers[0].Subject.CommonName
			}
		})
		rw = tc
		if _, seq, err = readPacket(rw); err != nil {
			return
		}
	}
	s.see(func(saw *sight) { saw.login = true })
	if seq = s.authenticate(rw, auth, seq, key); seq == 0 {
		return
	}
	ok := []byte{0, 0, 0, 2, 0, 0, 0}
	for {
		if writePacket(rw, seq+1, ok) != nil {
			return
		}
		if payload, seq, err = readPacket(rw); err != nil || (seq == 0 && len(payload) > 0 && payload[0] == 1) {
			return
		}
	}
}

// authenticate is the rest of a login under auth: the sequence number of the
// client's last packet, or 0 for a client that gave up.
func (s *loginServer) authenticate(rw io.ReadWriter, auth string, seq byte, key *rsa.PrivateKey) byte {
	switch auth {
	case "mysql_clear_password":
		if writePacket(rw, seq+1, append([]byte{0xfe}, "mysql_clear_password\x00"...)) != nil {
			return 0
		}
		given, seq, err := readPacket(rw)
		if err != nil {
			return 0
		}
		s.see(func(saw *sight) { saw.password = strings.TrimRight(string(given), "\x00") })
		return seq
	case "caching_sha2_password":
		// 4 is the full exchange: this server has not cached the account.
		if writePacket(rw, seq+1, []byte{1, 4}) != nil {
			return 0
		}
		given, seq, err := readPacket(rw)
		if err != nil {
			return 0
		}
		if !bytes.Equal(given, []byte{2}) {
			s.see(func(saw *sight) { saw.password = strings.TrimRight(string(given), "\x00") })
			return seq
		}
		public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
		if err != nil {
			return 0
		}
		block := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public})
		if writePacket(rw, seq+1, append([]byte{1}, block...)) != nil {
			return 0
		}
		sealed, seq, err := readPacket(rw)
		if err != nil {
			return 0
		}
		plain, err := rsa.DecryptOAEP(sha1.New(), rand.Reader, key, sealed, nil) //nolint:gosec // the protocol's own
		if err != nil {
			return 0
		}
		for i := range plain {
			plain[i] ^= scramble[i%len(scramble)]
		}
		s.see(func(saw *sight) { saw.password = strings.TrimRight(string(plain), "\x00") })
		return seq
	}
	return seq
}

// greeting is a server's first packet, naming the authentication plugin auth
// and offering TLS or not.
func greeting(auth string, offersTLS bool) []byte {
	caps := 1 | 1<<2 | 1<<9 | 1<<13 | 1<<15 | 1<<19
	if offersTLS {
		caps |= 1 << 11
	}
	hello := append([]byte{10}, "rta-fake\x00"...)
	hello = append(hello, 1, 0, 0, 0)
	hello = append(hello, scramble[:8]+"\x00"...)
	hello = append(hello, byte(caps), byte(caps>>8), 0x21, 2, 0, byte(caps>>16), byte(caps>>24), 21)
	hello = append(hello, make([]byte, 10)...)
	hello = append(hello, scramble[8:]+"\x00"...)
	return append(hello, auth+"\x00"...)
}

// secret is a password no other text here holds, made for one test.
func secret(t *testing.T) string {
	t.Helper()
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "pw-" + hex.EncodeToString(b)
}

// What each mode says holds, on a server that offers TLS and on one that does
// not: disable speaks none, prefer speaks it where it is offered, and the other
// three never go on without it. Under those three a server with no TLS is sent
// nothing at all, the account's name and the password's hash included.
func TestEveryModeConnectsAsItSaysAndNoWeaker(t *testing.T) {
	ca := newPrivateCA(t)
	caFile := writeFile(t, "ca.pem", ca.pem)
	cert, unnamed := ca.serverCert(t), ca.certFor(t, "db.internal", nil, "db.internal")
	const connects = ""
	for _, tc := range []struct {
		mode, ca string
		cert     *tls.Certificate
		code     string
		overTLS  bool
	}{
		{"disable", "", &cert, connects, false},
		{"disable", "", nil, connects, false},
		{"prefer", "", &unnamed, connects, true},
		{"prefer", "", nil, connects, false},
		{"require", "", &unnamed, connects, true},
		{"require", "", nil, "mysql.tls.unsupported", false},
		{"verify-ca", caFile, &unnamed, connects, true},
		{"verify-ca", caFile, nil, "mysql.tls.unsupported", false},
		{"verify-full", caFile, &cert, connects, true},
		{"verify-full", caFile, &unnamed, "mysql.tls.name", false},
		{"verify-full", caFile, nil, "mysql.tls.unsupported", false},
	} {
		offers := "a server with no TLS"
		if tc.cert != nil {
			offers = "a server with TLS"
		}
		t.Run(tc.mode+", "+offers, func(t *testing.T) {
			server := (&loginServer{cert: tc.cert}).start(t)
			db, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
				"host": "127.0.0.1", "port": server.port, "tls": tc.mode, "ca-file": tc.ca, "password": secret(t),
			}))
			if db != nil {
				_ = db.Close()
			}
			code := connects
			if verr != nil {
				code = verr.Code
			}
			saw := server.seen()
			if code != tc.code || saw.overTLS != tc.overTLS {
				t.Fatalf("answered %q, over TLS %v; want %q, over TLS %v", code, saw.overTLS, tc.code, tc.overTLS)
			}
			if tc.code != connects && saw.login {
				t.Error("a login was sent to a server the mode refuses")
			}
			if tc.code == "mysql.tls.unsupported" && len(saw.wire) != 0 {
				t.Errorf("%d bytes were sent to a server with no TLS", len(saw.wire))
			}
		})
	}
}

// A server that offers TLS and answers the handshake in the clear is said to do
// that, and is never gone on with in the clear, under prefer too: what it offered
// is what somebody between the two would have broken.
func TestAServerThatAnswersTheHandshakeInTheClearIsNotLoggedInTo(t *testing.T) {
	cert := newPrivateCA(t).serverCert(t)
	for _, mode := range []string{"prefer", "require", "verify-full"} {
		server := (&loginServer{cert: &cert, breaksTLS: true}).start(t)
		_, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
			"host": "127.0.0.1", "port": server.port, "tls": mode, "password": secret(t),
		}))
		if verr == nil || verr.Code != "mysql.tls.unexpected" || !strings.Contains(verr.Message, "answers in the clear") {
			t.Errorf("%s: %v, want mysql.tls.unexpected", mode, verr)
		}
		if server.seen().login {
			t.Errorf("%s: a login was sent", mode)
		}
	}
}

// The driver reads a word in TLSConfig as a mode of its own, weaker than the
// one stated for some, or as the name of a tls.Config in a registry global to
// the process. It is given the plan's tls.Config and no word, and goes on in
// the clear for prefer alone.
func TestTheDriverIsGivenThePlanAndNoWordOfItsOwn(t *testing.T) {
	ca := writeFile(t, "ca.pem", newPrivateCA(t).pem)
	for mode, caFile := range map[string]string{
		"disable": "", "prefer": "", "require": "", "verify-ca": ca, "verify-full": "",
	} {
		cfg, verr := driverConfig(req(t, "mysql.status", map[string]any{"tls": mode, "ca-file": caFile}))
		if verr != nil {
			t.Fatalf("%s: %s: %s", mode, verr.Code, verr.Message)
		}
		if cfg.TLSConfig != "" || (cfg.TLS == nil) != (mode == "disable") || cfg.AllowFallbackToPlaintext != (mode == "prefer") {
			t.Errorf("%s: TLSConfig %q, TLS %v, falls back %v", mode, cfg.TLSConfig, cfg.TLS, cfg.AllowFallbackToPlaintext)
		}
		if cfg.AllowCleartextPasswords || !cfg.AllowNativePasswords || cfg.AllowOldPasswords {
			t.Errorf("%s: the password plugins the driver takes changed", mode)
		}
	}
}

// The words tls took before the modes had these names are refused, never read
// as a mode: some of them say less than the mode they stood for, and a value
// not known read as the default checks nothing. The host refuses one before a
// handler runs, naming the modes and the page of the capability, and that page
// says which each word is now.
func TestAnOldModeIsRefusedAndThePageNamesTheOneToWrite(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		var tls plugin.Field
		for _, f := range capabilityByID(t, engine.NS+".status").Inputs {
			if f.Name == "tls" {
				tls = f
			}
		}
		for old, now := range map[string]string{
			"false": "disable", "preferred": "prefer", "skip-verify": "require", "true": "verify-full",
		} {
			if slices.Contains(tls.Options, old) || !slices.Contains(tls.Options, now) {
				t.Errorf("tls takes %v, want %s and not %s", tls.Options, now, old)
			}
			_, verr := transport(req(t, engine.NS+".status", map[string]any{"tls": old}))
			if verr == nil || verr.Code != engine.NS+".tls.invalid" {
				t.Errorf("tls=%s: %v, want it refused", old, verr)
			}
			if !strings.Contains(tls.Help, now+" for "+old) {
				t.Errorf("tls help = %q, want %s given for %s", tls.Help, now, old)
			}
		}
	})
}

// An account created REQUIRE X509 is one the client answers with a
// certificate, under any mode that has TLS and through a forward, where the
// pair alone turns TLS on.
func TestAClientCertificateIsPresentedToAServerThatAsksForOne(t *testing.T) {
	ca := newPrivateCA(t)
	caFile := writeFile(t, "ca.pem", ca.pem)
	certFile, keyFile := clientPair(t, ca)
	cert := ca.serverCert(t)
	for _, tc := range []struct {
		name, mode, ca string
		tunnel         plugin.Tunnel
	}{
		{"prefer", "prefer", "", plugin.TunnelNone},
		{"require", "require", "", plugin.TunnelNone},
		{"verify-full", "verify-full", caFile, plugin.TunnelNone},
		{"through a forward", "disable", caFile, plugin.TunnelKube},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := (&loginServer{cert: &cert, asksForCert: true}).start(t)
			db, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
				"host": "127.0.0.1", "port": server.port, "tls": tc.mode, "ca-file": tc.ca,
				"cert-file": certFile, "key-file": keyFile,
			}).WithProfile("prod", tc.tunnel))
			if verr != nil {
				t.Fatalf("%s: %s", verr.Code, verr.Message)
			}
			_ = db.Close()
			if got := server.seen().client; got != "app" {
				t.Errorf("the server was presented %q, want the certificate for app", got)
			}
		})
	}
}

// Half a pair is refused by the half that is missing before anything is
// dialled, through a forward too, where a key given alone would otherwise be
// the setting that did nothing and the call would go in the clear. A pair
// beside disable is refused as well: it would be presented to nobody.
func TestHalfAClientPairIsRefusedRatherThanDialled(t *testing.T) {
	certFile, keyFile := clientPair(t, newPrivateCA(t))
	for _, tc := range []struct {
		name, mode, cert, key string
		tunnel                plugin.Tunnel
		code, input           string
	}{
		{"a certificate alone", "prefer", certFile, "", plugin.TunnelNone, "mysql.tls.key.missing", "key-file"},
		{"a key alone", "prefer", "", keyFile, plugin.TunnelNone, "mysql.tls.cert.missing", "cert-file"},
		{"a certificate alone, through a forward", "disable", certFile, "", plugin.TunnelKube, "mysql.tls.key.missing", "key-file"},
		{"a key alone, through a forward", "disable", "", keyFile, plugin.TunnelKube, "mysql.tls.cert.missing", "cert-file"},
		{"a pair in the clear", "disable", certFile, keyFile, plugin.TunnelNone, "mysql.tls.cert.unused", "cert-file"},
		{"a key in the clear", "disable", "", keyFile, plugin.TunnelNone, "mysql.tls.cert.unused", "key-file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := (&loginServer{}).start(t)
			_, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
				"host": "127.0.0.1", "port": server.port, "tls": tc.mode, "cert-file": tc.cert, "key-file": tc.key,
			}).WithProfile("prod", tc.tunnel))
			if verr == nil || verr.Code != tc.code || verr.Input != tc.input {
				t.Fatalf("err = %v, want %s naming %s", verr, tc.code, tc.input)
			}
			if saw := server.seen(); len(saw.wire) != 0 || saw.login {
				t.Error("the server was reached")
			}
		})
	}
}

// The programs a dump and a restore run present the pair the connection did,
// under every mode that has TLS, and the line a dump hands over names it.
func TestTheClientPairGoesWhereverTheConnectionDoes(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		ca := newPrivateCA(t)
		caFile := writeFile(t, "ca.pem", ca.pem)
		certFile, keyFile := clientPair(t, ca)
		want := []string{"--ssl-cert=" + certFile, "--ssl-key=" + keyFile}
		for mode, caFile := range map[string]string{"prefer": "", "require": "", "verify-ca": caFile, "verify-full": caFile} {
			values := map[string]any{"host": "db.internal", "database": "app", "tls": mode, "ca-file": caFile,
				"cert-file": certFile, "key-file": keyFile}
			for name, args := range map[string][]string{
				"dump":    dumpArgv(t, req(t, engine.NS+".dump", values)),
				"restore": restoreArgv(t, req(t, engine.NS+".restore", values)),
			} {
				for _, flag := range want {
					if !slices.Contains(args, flag) {
						t.Errorf("%s, %s: argv = %q, want %s", mode, name, args, flag)
					}
				}
			}
			line := restoreCommand(req(t, engine.NS+".dump", values), "/backups/app.sql")
			if !strings.Contains(line, "--cert-file "+certFile+" --key-file "+keyFile) {
				t.Errorf("%s: restore line = %q, want the pair on it", mode, line)
			}
		}
	})
}

// caching_sha2_password, MySQL 8's own default, sends the password itself to a
// server that has not cached the account. In the clear it goes encrypted with
// the key the server gives, never as it is; over TLS it goes inside TLS.
func TestThePasswordIsNeverOnTheWireAsItIs(t *testing.T) {
	ca := newPrivateCA(t)
	cert := ca.serverCert(t)
	for _, tc := range []struct {
		mode string
		cert *tls.Certificate
	}{
		{"disable", nil}, {"disable", &cert}, {"prefer", nil}, {"prefer", &cert}, {"require", &cert},
	} {
		server := (&loginServer{cert: tc.cert, auth: "caching_sha2_password"}).start(t)
		password := secret(t)
		db, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
			"host": "127.0.0.1", "port": server.port, "tls": tc.mode, "password": password,
		}))
		if verr != nil {
			t.Fatalf("%s: %s: %s", tc.mode, verr.Code, verr.Message)
		}
		_ = db.Close()
		saw := server.seen()
		if saw.password != password {
			t.Errorf("%s: the server was not given the password, so this is no test of how it was", tc.mode)
		}
		if bytes.Contains(saw.wire, []byte(password)) {
			t.Errorf("%s: the password crossed the socket as it is", tc.mode)
		}
	}
}

// A server that asks for the password itself, which mysql_clear_password does
// over any transport, is refused before it is given one.
func TestAServerThatAsksForThePasswordInTheClearIsNotGivenIt(t *testing.T) {
	ca := newPrivateCA(t)
	cert := ca.serverCert(t)
	for name, offered := range map[string]*tls.Certificate{"in the clear": nil, "over TLS": &cert} {
		t.Run(name, func(t *testing.T) {
			server := (&loginServer{cert: offered, auth: "mysql_clear_password"}).start(t)
			password := secret(t)
			_, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
				"host": "127.0.0.1", "port": server.port, "password": password,
			}))
			if verr == nil || verr.Code != "mysql.conn.failed" || !strings.Contains(verr.Message, "clear text authentication") {
				t.Fatalf("err = %v, want the driver's refusal of clear text authentication", verr)
			}
			if saw := server.seen(); saw.password != "" || bytes.Contains(saw.wire, []byte(password)) {
				t.Error("the server was given the password")
			}
		})
	}
}

// A URL is what a reader with the vendor's own client to hand types as the
// host, and it has the password in it. It is refused before anything is
// looked up, by the setting and never by its value, wherever a refusal or a
// call to make next would say the host.
func TestAHostThatHoldsAPasswordIsNotRepeated(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		password := secret(t)
		host := "mysql://app:" + password + "@db.internal/app"
		dry := func(id string, values map[string]any) plugin.Request {
			values["host"] = host
			return plugin.NewRequest(plugin.Resolve(capabilityByID(t, id), plugin.Inputs{Caller: values}), true, false)
		}
		file := writeFile(t, "app.sql", []byte("select 1;\n"))
		out := filepath.Join(t.TempDir(), "app.sql")
		for name, tc := range map[string]struct {
			code string
			run  func() error
		}{
			"a connection": {".host.invalid", func() error {
				_, verr := connect(context.Background(), req(t, engine.NS+".status", map[string]any{"host": host}))
				return errOf(verr)
			}},
			"a dump's dry run": {".host.invalid", func() error {
				_, err := runDump(context.Background(), dry(engine.NS+".dump", map[string]any{"database": "app", "out": out}))
				return err
			}},
			"a restore's dry run": {".host.invalid", func() error {
				_, err := runRestore(context.Background(), dry(engine.NS+".restore", map[string]any{"database": "app", "file": file}))
				return err
			}},
			"a dump that names no database": {".dump.nodatabase", func() error {
				_, err := runDump(context.Background(), dry(engine.NS+".dump", map[string]any{"out": out}))
				return err
			}},
			"a restore that names no database": {".restore.nodatabase", func() error {
				_, err := runRestore(context.Background(), dry(engine.NS+".restore", map[string]any{"file": file}))
				return err
			}},
		} {
			t.Run(name, func(t *testing.T) {
				var verr *view.Error
				if err := tc.run(); !errors.As(err, &verr) {
					t.Fatalf("err = %v, want a refusal", err)
				}
				if verr.Code != engine.NS+tc.code {
					t.Errorf("code = %s, want %s", verr.Code, engine.NS+tc.code)
				}
				if strings.Contains(verr.Message+verr.Hint, password) {
					t.Errorf("the refusal repeats the password: %q (%s)", verr.Message, verr.Hint)
				}
			})
		}
	})
}

// A certificate past its dates is refused in the verifier's words under both
// modes that check one, and a copy of the CA past its own is said to be that
// rather than the server's fault.
func TestACertificatePastItsDatesIsNamedAsThat(t *testing.T) {
	ca := newPrivateCA(t)
	caFile := writeFile(t, "ca.pem", ca.pem)
	expired := ca.issue(t, &x509.Certificate{IPAddresses: []stdnet.IP{stdnet.ParseIP("127.0.0.1")},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	port := tlsServer(t, expired)
	for _, mode := range []string{"verify-ca", "verify-full"} {
		_, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
			"host": "127.0.0.1", "port": port, "tls": mode, "ca-file": caFile,
		}))
		if verr == nil || verr.Code != "mysql.tls.rejected" || !strings.Contains(verr.Message, "expired") {
			t.Errorf("%s: %v, want mysql.tls.rejected saying it expired", mode, verr)
		}
	}
	stale := *ca.cert
	stale.NotBefore, stale.NotAfter = time.Now().Add(-48*time.Hour), time.Now().Add(-24*time.Hour)
	der, err := x509.CreateCertificate(rand.Reader, &stale, &stale, &ca.key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	staleFile := writeFile(t, "stale.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	_, verr := connect(context.Background(), req(t, "mysql.status", map[string]any{
		"host": "127.0.0.1", "port": 1, "tls": "verify-full", "ca-file": staleFile,
	}))
	if verr == nil || verr.Code != "mysql.tls.ca.expired" || verr.Input != "ca-file" {
		t.Errorf("err = %v, want mysql.tls.ca.expired naming ca-file", verr)
	}
}

// A server trusted on first use is reached under verify-full with no CA named,
// whatever its certificate names, as the one either server generates for
// itself names nothing. The refusal hands over what was presented, which is
// what there is to trust, and another certificate in its place is refused as
// one that changed.
func TestACertificateTrustedOnFirstUseReachesTheServer(t *testing.T) {
	ca := newPrivateCA(t)
	generated := ca.certFor(t, "Auto_Generated_Server_Certificate", nil)
	port := tlsServer(t, generated)
	full := func(port int) plugin.Request {
		return req(t, "mysql.status", map[string]any{"host": "127.0.0.1", "port": port, "tls": "verify-full"})
	}
	_, verr := connect(context.Background(), full(port))
	if verr == nil || verr.Code != "mysql.tls.name" || len(verr.Presented) == 0 {
		t.Fatalf("err = %v, want mysql.tls.name carrying what the server presented", verr)
	}
	trusted := verr.Presented

	db, verr := connect(context.Background(), full(port).WithTrusted(trusted))
	if verr != nil {
		t.Fatalf("the certificate trusted for it was refused: %s: %s", verr.Code, verr.Message)
	}
	_ = db.Close()

	other := tlsServer(t, ca.certFor(t, "Auto_Generated_Server_Certificate", nil))
	_, verr = connect(context.Background(), full(other).WithTrusted(trusted))
	if verr == nil || verr.Code != "mysql.tls.changed" {
		t.Errorf("another certificate in its place: %v, want mysql.tls.changed", verr)
	}
}

// No client of either engine can be told to take a certificate trusted on
// first use. MariaDB's is pinned to the one the pre-flight verified, in place
// of a check of its own that would refuse it; MySQL's is left to refuse for
// want of a CA, and its refusal says what to name.
func TestAChildIsPinnedToTheCertificateTrustedOnFirstUse(t *testing.T) {
	useEngine(t, MariaDB)
	generated := newPrivateCA(t).certFor(t, "Auto_Generated_Server_Certificate", nil)
	r := req(t, "mariadb.dump", map[string]any{"host": "127.0.0.1", "port": tlsServer(t, generated),
		"database": "app", "tls": "verify-full"}).WithTrusted([][]byte{generated.Certificate[0]})
	client := filepath.Join(t.TempDir(), "mariadb-dump")
	if err := writeClient(client, "echo '  --ssl-fp=name'\n"); err != nil {
		t.Fatal(err)
	}
	if !pins(context.Background(), client, planOf(t, r)) {
		t.Fatal("the child is not pinned, and would refuse the certificate the connection took")
	}
	db, fp, verr := connectPinned(context.Background(), r)
	if verr != nil {
		t.Fatalf("%s: %s", verr.Code, verr.Message)
	}
	_ = db.Close()
	if sum := sha256.Sum256(generated.Certificate[0]); fp != hex.EncodeToString(sum[:]) {
		t.Errorf("pin = %q, want the certificate trusted", fp)
	}
	args := strings.Join(pinned(dumpArgv(t, r), fp), " ")
	if !strings.Contains(args, "--ssl --ssl-fp="+fp) || strings.Contains(args, "verify-server-cert") {
		t.Errorf("argv = %q, want the pin and no check beside it", args)
	}
	untrusted := req(t, "mariadb.dump", map[string]any{"database": "app", "tls": "verify-full"})
	if pins(context.Background(), client, planOf(t, untrusted)) {
		t.Error("a certificate Go's own check vouches for is pinned, where the client can make that check")
	}
}

// A CA the profile reads for each call is a file written for this call alone,
// gone once it returns. The programs the call runs are given it, and nothing
// that outlives the call names it: a line to paste, which the profile on it
// reaches the CA for again, a dry run, a refusal, or a client's own words.
func TestTheFileOfACAReadForTheCallIsNeverHandedOn(t *testing.T) {
	forEachEngine(t, func(t *testing.T) {
		ca := newPrivateCA(t)
		caFile := writeFile(t, "rta-ca-file.pem", ca.pem)
		values := func(extra map[string]any) map[string]any {
			v := map[string]any{"host": "db.internal", "database": "app", "tls": "verify-full", "ca-file": caFile}
			for k, x := range extra {
				v[k] = x
			}
			return v
		}
		call := func(id string, extra map[string]any) plugin.Request {
			return req(t, engine.NS+"."+id, values(extra)).WithProfile("prod", plugin.TunnelNone).WithTemporary("ca-file")
		}
		if args := dumpArgv(t, call("dump", nil)); !slices.Contains(args, "--ssl-ca="+caFile) {
			t.Errorf("argv = %q, want the CA the child checks the server against", args)
		}
		if line := restoreCommand(call("dump", nil), "/backups/app.sql"); strings.Contains(line, "--ca-file") {
			t.Errorf("restore line = %q, want the profile on it to reach the CA again", line)
		}

		onPath(t, append(slices.Clone(engine.dumpTools), engine.restoreTools...)...)
		dry := func(id string, extra map[string]any) plugin.Request {
			return plugin.NewRequest(plugin.Resolve(capabilityByID(t, engine.NS+"."+id), plugin.Inputs{Caller: values(extra)}),
				true, false).WithProfile("prod", plugin.TunnelNone).WithTemporary("ca-file")
		}
		said := func(verr *view.Error) string { return verr.Code + ": " + verr.Message + "\n" + verr.Hint }
		body := func(v view.View, err error) string {
			if err != nil {
				t.Fatal(err)
			}
			return v.(view.Text).Body
		}
		notPEM := writeFile(t, "rta-ca-file.pem", []byte("not a certificate\n"))
		absent := filepath.Join(t.TempDir(), "rta-ca-file.pem")
		served := tlsServer(t, newPrivateCA(t).serverCert(t))
		unvouched := map[string]any{"host": "127.0.0.1", "port": served}
		refused := func(extra map[string]any) string {
			_, verr := connect(context.Background(), call("status", extra))
			if verr == nil {
				t.Fatal("no refusal to read")
			}
			return said(verr)
		}
		for name, tc := range map[string]struct{ text, want string }{
			"the restore line": {restoreCommand(call("dump", nil), "/backups/app.sql"), "--profile prod"},
			"a dump's dry run": {body(runDump(context.Background(),
				dry("dump", map[string]any{"out": filepath.Join(t.TempDir(), "app.sql")}))), "the CA the profile reads for each call"},
			"a restore's dry run": {body(runRestore(context.Background(),
				dry("restore", map[string]any{"file": writeFile(t, "app.sql", []byte("select 1;\n"))}))),
				"the CA the profile reads for each call"},
			"what the dump's client said": {said(classifyDump(errors.New("exit status 2"),
				"SSL error: unable to load "+caFile, call("dump", nil))), "the CA the profile reads for each call"},
			"what the restore's client said": {said(classifyRestore(errors.New("exit status 1"),
				"SSL error: unable to load "+caFile, call("restore", nil))), "the CA the profile reads for each call"},
			"a CA that did not issue it": {refused(unvouched), "is read for each call from where the CA is kept"},
			"a file with no certificate": {refused(map[string]any{"ca-file": notPEM}), ".tls.ca.invalid"},
			"a file that is gone":        {refused(map[string]any{"ca-file": absent}), ".tls.ca.unreadable"},
		} {
			if strings.Contains(tc.text, "rta-ca-file") {
				t.Errorf("%s names the file: %q", name, tc.text)
			}
			if strings.Contains(tc.text, "export the CA") {
				t.Errorf("%s sends the reader to a copy there is none of: %q", name, tc.text)
			}
			if !strings.Contains(tc.text, tc.want) {
				t.Errorf("%s: %q, want %q in it", name, tc.text, tc.want)
			}
		}
	})
}
