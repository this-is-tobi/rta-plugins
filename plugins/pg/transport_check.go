package main

import (
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// checkTransport refuses, before anything dials and in a dry run too, a host
// that is none and the TLS settings that cannot mean what they say.
//
// The Service reads every file and holds each setting to the mode. What is
// checked around it is what it has no way to know: the word system, the files
// ssl-home finds, and what libpq's tools ask of a key that the driver does not.
func checkTransport(req plugin.Request) *view.Error {
	if _, verr := service.Target(req); verr != nil {
		return verr
	}
	if verr := checkRootCert(req); verr != nil {
		return verr
	}
	t := transportOf(req)
	if _, verr := service.TLS(t.asked(req)); verr != nil {
		if verr.Code == "pg.tls.pair.invalid" && keyEncrypted(t.clientKey) {
			return encryptedKey(req)
		}
		return t.reworded(req, verr)
	}
	if verr := checkRevocation(req); verr != nil {
		return verr
	}
	return checkClientKey(req)
}

// checkRootCert refuses a root certificate that the mode cannot make mean
// verified: the word system beside anything but verify-full, and a file ssl-home
// found beside a mode that checks nothing. One that ca-file names beside such a
// mode is the Service's to refuse, and so is verify-ca with none.
//
// **Refused rather than applied, because neither prefer nor require can be made
// to mean verified.** prefer never verifies in pgx, whatever CA it is given, so
// the connection this plugin makes was TLS that nothing checked. libpq, which
// pg_dump, psql and pg_restore run on, does verify under prefer when a root
// certificate is there — and prefer then retries in plaintext when TLS
// fails, a certificate that did not verify included. Measured against a
// server whose certificate the named CA did not issue: psql connected, over
// no TLS at all. Applied as libpq applies it, the CA would read as a
// verified connection and turn an impostor into a cleartext session.
//
// require verifies beside a root certificate in libpq, and that is the trouble:
// it keeps the two as verify-ca only for compatibility, and its own
// documentation asks nobody to rely on it. The verification lives in the
// presence of a file, not in the mode — drop the file, or have a config
// layer empty it, and require stops verifying without a word, while the
// config and a dump's restore line still say what they said. verify-ca is
// the same check with its name on it, and it fails closed without a CA.
//
// system, libpq's word for this machine's own trust store rather than a
// file, is taken beside verify-full alone, as libpq takes it. Every public
// CA in that store issues certificates to anyone for a name they control, so
// a check that skips the name accepts all of them.
func checkRootCert(req plugin.Request) *view.Error {
	t, sf := transportOf(req), req.Surface()
	switch {
	case t.rootCert == systemStore && t.mode != plugin.TLSVerifyFull:
		return view.Errorf("pg.tls.ca.system", "%s trusts every CA this machine does, and is taken beside %s alone",
			sf.SettingTo("ca-file", systemStore), sf.SettingTo("tls", plugin.TLSVerifyFull)).
			WithHint("a certificate from any of them is had for any name its holder controls, so only the " +
				"mode that checks the name makes it mean anything. A CA of the server's own belongs in " +
				sf.SettingName("ca-file") + " as a file, which verify-ca reads too")
	case t.fromHome.root && t.mode != plugin.TLSVerifyCA && t.mode != plugin.TLSVerifyFull:
		// "ssl-home names a CA" read as though the setting held one, to a reader
		// who had set it for the client pair alone and never saw the file. And
		// leaving ssl-home off stops the file being read at all, which is the way
		// out for one who wanted the pair and not the CA.
		return view.Errorf("pg.tls.ca.unused", "%s found the CA %s, and %s checks no certificate",
			sf.SettingName("ssl-home"), t.rootCert, sf.SettingTo("tls", t.mode)).
			WithHint(sf.SettingTo("tls", plugin.TLSVerifyFull) + " checks the certificate against it, and verify-ca " +
				"its chain alone — or drop " + sf.SettingName("ssl-home") + ", which stops the file being read, and " +
				"name the client pair with " + sf.SettingName("cert-file", "key-file"))
	}
	return nil
}

// checkRevocation refuses ssl-home beside a revocation list under ~/.postgresql
// when the connection verifies the server, because nothing here would read it.
//
// libpq reads ~/.postgresql/root.crl unasked and refuses a certificate it
// revokes. pgx has no way to read one, and the children are pointed away from
// the file (PGSSLCRL, transport) so that they and the pre-flight judge a
// certificate by the same rules: a list read by one client alone is a child
// that refuses what the pre-flight accepted. ssl-home asks for libpq's own
// files, so an operator who has a list there is relying on it, and a
// connection that accepted a certificate the list revokes, with no word,
// would be the worst way to find out. It fails closed, before anything dials.
func checkRevocation(req plugin.Request) *view.Error {
	t := transportOf(req)
	if !req.Bool("ssl-home") || (t.mode != plugin.TLSVerifyCA && t.mode != plugin.TLSVerifyFull) {
		return nil
	}
	dir := libpqDir()
	if dir == "" {
		return nil
	}
	list := filepath.Join(dir, "root.crl")
	if !exists(list) {
		return nil
	}
	sf := req.Surface()
	return view.Errorf("pg.tls.crl.unsupported", "%s asks for libpq's own files, and %s is a revocation list that "+
		"nothing here reads", sf.SettingName("ssl-home"), list).
		WithHint("pgx has no way to check a certificate against one, so a certificate it revokes would be " +
			"accepted — move it aside, or drop " + sf.SettingName("ssl-home") + " and name the files with " +
			sf.SettingName("ca-file", "cert-file", "key-file") + ", which are read and nothing else is")
}

// checkClientKey refuses a private key that group or others can read.
//
// **libpq's rule, applied to the pre-flight too.** libpq refuses such a key,
// and neither pgx nor the Service looks, so a pre-flight that connected was
// followed by a child that was refused. Both are held to the stricter rule,
// here, before either runs.
func checkClientKey(req plugin.Request) *view.Error {
	t, sf := transportOf(req), req.Surface()
	if t.mode == plugin.TLSDisable || t.clientKey == "" {
		return nil
	}
	if info, err := os.Stat(t.clientKey); err == nil && info.Mode().Perm()&0o077 != 0 {
		return view.Errorf("pg.tls.client.key.perms", "%s is readable by others (mode %04o)", t.clientKey, info.Mode().Perm()).
			WithHint("libpq refuses a private key that group or others can read, and rta holds its own " +
				"connection to the same rule: `chmod 600` on the file that " + t.clientSetting(sf, "key-file") + " names")
	}
	return nil
}

// encryptedKey is the refusal of a private key a passphrase protects.
//
// **Refused rather than asked for.** pgx would ask a callback the plugin does
// not give, and libpq's children ask the controlling terminal through OpenSSL,
// past the child's own descriptors: a call that hangs at a prompt nobody sees.
// A key without a passphrase, readable by its owner alone, is what the client
// certificate of an unattended connection is. Said apart from a pair that is no
// pair, which is what the Service, and Go under it, read it as.
func encryptedKey(req plugin.Request) *view.Error {
	t, sf := transportOf(req), req.Surface()
	refused := view.Errorf("pg.tls.client.key.encrypted", "%s holds a private key protected by a passphrase", t.clientKey).
		WithHint("rta has nowhere to ask for it, and libpq would ask a terminal it does not own — " +
			t.clientSetting(sf, "key-file") + " wants a key without one: `openssl pkey -in <key> -out <new key>` writes it")
	if t.fromHome.client {
		return refused
	}
	return refused.WithInput("key-file")
}

// keyEncrypted reports whether the first PEM block of the private key at path
// is one a passphrase protects: PKCS#8's own type, and the legacy form that says
// so in a DEK-Info header (what x509.IsEncryptedPEMBlock reads, which is
// deprecated for everything but this).
func keyEncrypted(path string) bool {
	keyPEM, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(keyPEM)
	if block == nil {
		return false
	}
	_, legacy := block.Headers["DEK-Info"]
	return block.Type == "ENCRYPTED PRIVATE KEY" || legacy
}

// checkChildren refuses, before either connects and in a dry run too, a dump or
// a restore whose tool could not be given the transport security of the
// connection made before it. Each is something a call that runs no tool does
// without a word, so none of them is checkTransport's.
func checkChildren(req plugin.Request) *view.Error {
	if verr := checkChildForward(req); verr != nil {
		return verr
	}
	if verr := checkChildName(req); verr != nil {
		return verr
	}
	return checkChildTrust(req)
}

// checkChildForward refuses a dump or a restore that would run its tool over a
// TLS connection through a kube: forward, because the forward does not outlive
// the first connection.
//
// **Measured against a real kubectl port-forward**, to a PostgreSQL 17 with
// TLS: the first connection works and its clean close ends the forward
// ("lost connection to pod", the pod-side read reset by a server that has
// already gone), so the second finds nothing listening. A dump or a restore
// connects twice, once for the pre-flight that says what the server is and once
// for the tool, and the tool's was refused as "connection refused", which
// rta then passed through unchanged for a reader to wonder at. Said here, before
// either connects. An ssh: forward is a long-lived tunnel and does not do it,
// and one with no TLS on it does not either (the default over a forward).
func checkChildForward(req plugin.Request) *view.Error {
	if req.Tunnel() != plugin.TunnelKube || !transportOf(req).forwardTLS {
		return nil
	}
	return view.Errorf("pg.tls.client.forward", "a dump or a restore over TLS cannot run through %s",
		req.Reached(address(req))).
		WithHint("it connects twice, once to check the server and once for the tool, and a kube: forward ends " +
			"when the first TLS connection closes — run it from where the server is reached directly or from " +
			"inside the cluster. A call that connects once, a query or a schema, is fine through it")
}

// checkChildName refuses, for a dump or a restore, a name to check the
// certificate for beside a host that is no address.
//
// **libpq has no setting for the name a certificate is checked for.** The one
// way to make it check a name other than the host it dials is hostaddr, the
// address to connect to beside a host that names it: the children are given the
// name as their host and the address as hostaddr (childHost), which libpq reads
// as an address and not as a name to resolve. A second name beside a host that is
// one checks the connection against something they cannot be told to.
func checkChildName(req plugin.Request) *view.Error {
	host, hostaddr := childHost(req)
	if hostaddr == "" || ipLiteral(hostaddr) {
		return nil
	}
	sf := req.Surface()
	return view.Errorf("pg.tls.name.host", "a dump or a restore cannot check the certificate for %s while it reaches %s",
		host, sf.SettingTo("host", hostOf(req))).
		WithHint("the PostgreSQL client tools check the name in " + sf.SettingName("host") + ", or the one in " +
			sf.SettingName("tls-server-name") + " beside a host that is an address: give the server's address, or " +
			"reach it by the name its certificate is for. A call that runs no tool, a query or a schema, takes both")
}

// checkChildTrust refuses a dump or a restore of a server whose certificate the
// operator trusted on first use, when no CA is named for it.
//
// **What was trusted cannot be handed to libpq.** The driver takes the very
// certificate that was presented, whatever name and dates it carries, and libpq
// takes a root certificate and nothing else: given this machine's store, as it is
// where no CA is named, the tool would refuse the server the pre-flight had just
// reached, in OpenSSL's words. The same certificate in ca-file is what both can
// read.
func checkChildTrust(req plugin.Request) *view.Error {
	t, sf := transportOf(req), req.Surface()
	if t.mode != plugin.TLSVerifyFull || t.rootCert != "" || len(req.Trusted()) == 0 {
		return nil
	}
	return view.Errorf("pg.tls.client.trusted", "a dump or a restore cannot check %s against the certificate trusted for "+
		"it on first use", req.Reached(address(req))).
		WithHint("the PostgreSQL client tools check a server against a CA alone: " + sf.SettingName("ca-file") +
			" names the CA that issued its certificate, or the certificate itself when it is self-signed, and " +
			sf.SettingTo("ca-file", systemStore) + " this machine's own CAs when one of them vouches for it by now. A " +
			"call that runs no tool, a query or a schema, takes the trusted certificate")
}

// clientSetting names the setting that put the client pair in place: cert-file
// or key-file, or ssl-home when the files were found under ~/.postgresql.
func (t transport) clientSetting(sf plugin.Surface, setting string) string {
	if t.fromHome.client {
		return sf.SettingName("ssl-home")
	}
	return sf.SettingName(setting)
}

// sayable is text a tool printed without the path of a CA the profile read for
// this call, which names nothing by the time it is read: the setting is named in
// its place (reworded).
func sayable(text string, req plugin.Request) string {
	if ca := transportOf(req).rootCert; ca != "" && req.Temporary("ca-file") {
		return strings.ReplaceAll(text, ca, req.Surface().SettingName("ca-file"))
	}
	return text
}
