package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// connFields are the inputs every capability here shares — the same three
// things `vault` itself needs told (VAULT_ADDR, VAULT_NAMESPACE, VAULT_TOKEN),
// resolved explicitly through plugin.Request rather than left to the
// client library's own environment-variable defaults, so a handler's
// behavior never depends on what happens to be exported in the process it
// runs in. The same shape plugins/pg's connFields documents.
//
// Every field here is Local, and that is a security property rather than a
// detail — the same reasoning plugins/pg's own connFields documents at
// length. `url` names which Vault this call reaches and
// `namespace` names which tenant inside it; an MCP caller may not choose
// either, or an agent could point rta at a Vault it controls and have the
// host supply $RTA_VAULT_TOKEN beside it. Both remain Config-backed and
// remain ordinary flags for a person at a terminal. The token differs only
// in also declaring EnvFallback, which is for values that genuinely are
// credentials.
func connFields() []plugin.Field {
	return []plugin.Field{
		// One input holding a whole URL, which is the url role — the third
		// shape, and the other reason the roles are shapes rather than names.
		{Name: "url", Type: plugin.String, Default: "http://127.0.0.1:8200", Config: "url",
			Local: true, Endpoint: plugin.EndpointURL, Help: "Vault server URL"},
		{Name: "namespace", Type: plugin.String, Default: "", Config: "namespace",
			Local: true, Help: "Vault Enterprise namespace — empty for OSS or the root namespace"},
		{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "Vault token"},
		// Local for the same reason plugins/etcd's own ca-file is: it is read
		// off this machine's disk, and an input naming a file that the host
		// then opens is a file-read primitive the moment a caller can choose
		// the path. Named to match etcd's field rather than inventing a
		// second word for the same thing — an operator who has configured one
		// already knows this one. Matters most for a `kube:`/`ssh:`
		// connection with `tls: true`: the server's own certificate is
		// commonly signed by a cluster-internal CA (a Vault operator's
		// generated root, cert-manager's cluster issuer) the host's trust
		// store does not carry, and the URL alone reaching https:// does not
		// change what rta is willing to trust.
		{Name: "ca-file", Type: plugin.String, Default: "", Config: "ca-file",
			Local: true, Help: "PEM bundle of the CA to verify the server against, in place of this machine's own trust store"},
		// The name the certificate is checked for when it is not the host in
		// url — above all through a kube: or ssh: forward, whose end is
		// 127.0.0.1 whatever the Vault is called, and which its certificate
		// names only by luck. Checked as strictly as the host would have been:
		// it moves the check, never loosens it. Local for the reason url
		// is: what a certificate has to prove is the operator's to say.
		{Name: "tls-server-name", Type: plugin.String, Default: "", Config: "tls-server-name",
			Local: true, Help: "name to check the server's certificate for, in place of the URL's host"},
	}
}

// connect builds a client from the resolved inputs. Vault's own client
// constructor also reads VAULT_ADDR/VAULT_TOKEN/VAULT_NAMESPACE from the
// process environment as its own defaults — harmless here since every field
// this sets is overwritten immediately after, but worth naming: nothing this
// plugin does depends on that fallback, on purpose.
func connect(req plugin.Request) (*vaultapi.Client, *view.Error) {
	cfg := vaultapi.DefaultConfig()
	if cfg.Error != nil {
		return nil, classify(cfg.Error, req)
	}
	cfg.Address = req.String("url")
	// **The address the guard below judges has to be the one the client dials.**
	// The client prefers an agent address to Address whenever one is set, and
	// DefaultConfig fills it from VAULT_AGENT_ADDR: a process that had that
	// variable dialled it, plain, with the token, behind a ca-file that was
	// accepted for an https:// address it never used. The host strips the
	// variable from a plugin's environment, so nothing arrives here that way;
	// this is for the binary run outside it, and for the comment above, which
	// says nothing depends on the environment, to be true.
	cfg.AgentAddress = ""
	// One attempt. The client retries a refused connection or a 5xx twice,
	// a second or more apart, so a call to a Vault that was down answered
	// four seconds late with the refusal it would have had at once, and the
	// overview, which reads twice, took eight. Every call here is one an
	// agent or an operator can simply make again, and a write that a 5xx
	// answered is not one to repeat on their behalf.
	cfg.MaxRetries = 0
	// **A redirect is never followed.** The library follows one itself, once,
	// with the token on the request, and refuses only a step from https:// down
	// to http://. The address a call reaches is the one its operator chose, and
	// the token is the one they gave for it; an address the server names is
	// neither, and through a forward it is the cluster's own, outside the
	// forward. A standby that cannot serve a request names the active node's
	// api_addr this way, and the operator can address that node themselves.
	//
	// The library's switch alone would hand a 3xx back to every caller as a
	// response to decode, and each would fail on the body: so the HTTP client
	// is made to fail on the redirect itself, with an error classify can name.
	// Both are set because they guard different steps: the first stops the
	// library following, the second turns what it then returns into a refusal.
	cfg.DisableRedirects = true
	cfg.HttpClient.CheckRedirect = refuseRedirect
	// DefaultConfig's own ReadEnvironment already pulled in whatever
	// VAULT_CACERT/VAULT_CLIENT_CERT/VAULT_SKIP_VERIFY/etc. happen to be set
	// in this shell — harmless for Address, overwritten the line above, but
	// not for TLS trust: an operator who also uses the vault CLI directly
	// could have VAULT_SKIP_VERIFY=true exported for an unrelated reason and
	// find rta silently stopped verifying certificates, with nothing here
	// saying so. Reset to a clean baseline (DefaultConfig's own
	// MinVersion, nothing more) so the only things able to affect trust past
	// this line are the host's own trust store and ca-file below — the one
	// surface this plugin actually documents.
	if transport, ok := cfg.HttpClient.Transport.(*http.Transport); ok {
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	// The path with a leading ~ resolved, as every other path a plugin reads
	// is. Opened as typed, ~/ca.pem was a path under a directory named ~, and
	// a CA sitting in the operator's home was answered as no such file.
	//
	// tls-server-name is the handshake's ServerName and the SNI it sends, in
	// place of the URL's host. Refused over plain HTTP rather than
	// ignored: a name given is an operator expecting a certificate to be
	// checked, and the call would have gone in the clear with nothing said.
	//
	// **A CA file is the same expectation, and is refused the same way.** It is
	// the setting an operator writes once — in a profile, in the rta config —
	// for the https:// address it was written for, and it is still there the
	// day the address is pointed at an http:// one. Taken in silence, nothing
	// is verified against it, the token goes out in the clear, and the call
	// reads as checked: the one setting that makes it look so is the one that
	// does nothing. pg, mysql and mariadb refuse a CA that nothing will verify
	// against under the same code.
	name, ca := serverName(req), plugin.ExpandHome(req.String("ca-file"))
	if !strings.HasPrefix(strings.ToLower(req.String("url")), "https://") {
		switch {
		case name != "":
			return nil, plaintextServerName(req)
		case ca != "":
			return nil, plaintextCAFile(req)
		}
	}
	if ca != "" || name != "" {
		var bundle []byte
		if ca != "" {
			var verr *view.Error
			if bundle, verr = caBundle(req, ca); verr != nil {
				return nil, verr
			}
		}
		if err := cfg.ConfigureTLS(&vaultapi.TLSConfig{CACertBytes: bundle, TLSServerName: name}); err != nil {
			return nil, view.Errorf("vault.tls.ca.invalid", "%v", err).
				WithHint(req.Surface().SettingName("ca-file") + " is a path on this machine, read by rta rather than by Vault")
		}
	}
	cfg.HttpClient.Transport = unasked{cfg.HttpClient.Transport}
	client, err := vaultapi.NewClient(cfg)
	if err != nil {
		return nil, classify(err, req)
	}
	token := req.String("token")
	// The library's own check, made here for its words: it fails each request
	// before it is sent, and what reaches classify is an error with no type.
	if strings.ContainsFunc(token, func(c rune) bool { return !unicode.IsPrint(c) }) {
		return nil, view.Errorf("vault.token.invalid", "the token holds a character that cannot be sent").
			WithHint("one read from a file or a command most often ends in a line break, which is no part of it").
			WithInput("token")
	}
	client.SetToken(token)
	if ns := req.String("namespace"); ns != "" {
		client.SetNamespace(ns)
	}
	return client, nil
}

// redirectRefused is the HTTP client's answer to a redirect it was told not to
// follow, kept as a type so classify can say where the server pointed.
type redirectRefused struct {
	status int
	to     *url.URL
}

func (e *redirectRefused) Error() string {
	return fmt.Sprintf("redirected (HTTP %d) to %s", e.status, e.node())
}

// node is the scheme and host the server named, and nothing of the path or
// the query it added: where it pointed is the part an operator acts on.
func (e *redirectRefused) node() string {
	if e.to == nil {
		return "an address it does not name"
	}
	return e.to.Scheme + "://" + e.to.Host
}

func refuseRedirect(next *http.Request, _ []*http.Request) error {
	refused := &redirectRefused{to: next.URL}
	if next.Response != nil {
		refused.status = next.Response.StatusCode
	}
	return refused
}

// unasked is the HTTP client's transport, refusing the redirects net/http hands
// back as an answer without asking refuseRedirect.
//
// **The library takes any 3xx for a call that went well.** A standby never passes
// a restore on: it answers 307, for the client to send the file to the active
// node itself. net/http asks about no 307 whose request has a body it can read
// only once, which a restore's file is, and returns the answer as it came. So the
// restore of a Vault that had read nothing was reported done.
type unasked struct{ http.RoundTripper }

func (t unasked) RoundTrip(sent *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(sent)
	if err != nil || resp.StatusCode < 300 || resp.StatusCode > 399 || asksOf(sent, resp) {
		return resp, err
	}
	_ = resp.Body.Close()
	refused := &redirectRefused{status: resp.StatusCode}
	refused.to, _ = resp.Location()
	return nil, refused
}

// asksOf reports whether net/http asks its CheckRedirect about resp: one that
// names an address, and would not send again a body it cannot read twice.
func asksOf(sent *http.Request, resp *http.Response) bool {
	if resp.Header.Get("Location") == "" {
		return false
	}
	if resp.StatusCode == http.StatusTemporaryRedirect || resp.StatusCode == http.StatusPermanentRedirect {
		return sent.Body == nil || sent.Body == http.NoBody || sent.GetBody != nil
	}
	return true
}

// caBundle is the PEM the CA file at path holds, read here and handed to the
// client as bytes rather than as a path.
//
// **Read by rta, so it is refused in rta's words and under the codes every
// other plugin gives a CA file.** Handed over as a path, a file that was not
// there came back in the client library's own words — "Error loading CA File:
// open …" — under vault.tls.ca.invalid, where every other plugin that takes a
// CA file says .ca.unreadable for one that cannot be opened and .ca.invalid
// for one with no certificate in it.
func caBundle(req plugin.Request, path string) ([]byte, *view.Error) {
	sf := req.Surface()
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, view.Errorf("vault.tls.ca.unreadable", "%v", err).
			WithHint(sf.SettingName("ca-file") + " is a path on this machine, read by rta rather than by Vault").
			WithInput(plugin.PathInput("ca-file", err))
	}
	if !x509.NewCertPool().AppendCertsFromPEM(pem) {
		return nil, view.Errorf("vault.tls.ca.invalid", "%s holds no PEM certificate", path).
			WithHint(sf.SettingName("ca-file") + " wants a PEM certificate — the CA's, or a self-signed " +
				"server's own — and a private key or a DER-encoded certificate is not one").WithInput("ca-file")
	}
	return pem, nil
}

// serverName is the name the certificate is checked for in place of the
// URL's host, or "" for the host.
func serverName(req plugin.Request) string { return strings.TrimSpace(req.String("tls-server-name")) }

// forwardPlaintextHint is where a call that spoke plain HTTP through a forward
// is changed: the forward carries http:// unless the profile's connection says
// its far end speaks TLS, which Vault's own listener does.
const forwardPlaintextHint = "a forward carries plain http:// unless the profile's connection says its far end " +
	"speaks TLS, as Vault's own listener does: tunnel-tls: true on that connection"

// plaintextServerName is the refusal for a certificate's name given to a
// call that would check no certificate: a URL that is not https://.
// Through a forward that is the host's doing — it fills url with
// http:// unless the connection says its far end speaks TLS — so the way out
// is named there, not in a URL the forward fills.
func plaintextServerName(req plugin.Request) *view.Error {
	sf := req.Surface()
	refusal := view.Errorf("vault.tls.plaintext", "%s names a certificate to check, and this call would "+
		"reach %s over plain HTTP", sf.SettingName("tls-server-name"), reached(req))
	if req.Tunnel() != plugin.TunnelNone {
		return refusal.WithHint(forwardPlaintextHint + plainExit(req, "tls-server-name"))
	}
	return refusal.WithHint("an https:// URL is what makes the call TLS, and " + sf.SettingName("tls-server-name") +
		" the name its certificate is checked for" + plainExit(req, "tls-server-name"))
}

// plaintextCAFile is plaintextServerName for a CA: the refusal for one named
// beside a URL that is not https://, which never verifies against it.
func plaintextCAFile(req plugin.Request) *view.Error {
	sf := req.Surface()
	refusal := view.Errorf("vault.tls.ca.unused", "%s names a CA, and this call would reach %s over plain HTTP, "+
		"which never verifies against one", sf.SettingName("ca-file"), reached(req))
	if req.Tunnel() != plugin.TunnelNone {
		return refusal.WithHint(forwardPlaintextHint + plainExit(req, "ca-file"))
	}
	return refusal.WithHint("an https:// URL is what makes the call TLS, and " + sf.SettingName("ca-file") +
		" the CA its certificate is checked against" + plainExit(req, "ca-file"))
}

// plainExit is the second way out of a refusal for a TLS setting given beside an
// URL that is not https://: the setting cleared, for a server that really is
// plain.
//
// **A refusal that names only the way to TLS reads as the only way.** The CA is
// the setting an operator writes once, among their global settings, for the
// servers that have one; the day one development Vault answers in the clear is
// the day it is refused, and told only how to get TLS on a server that has none,
// they bend the server to the setting when the setting is what should move.
// Through a forward the way is the profile's own set:, which a profile's value
// beats the global one in, so an empty value there clears it for that
// connection alone; there is no command line to name, since the host fills the
// address.
func plainExit(req plugin.Request, setting string) string {
	if req.Tunnel() != plugin.TunnelNone {
		return "; for a far end that is plain, give that profile's set: an empty " + setting + " instead"
	}
	return "; to call a plain server, clear " + req.Surface().SettingName(setting)
}

// classify turns a client error into something an operator can act on — the
// same job plugins/pg's classify does for a driver error, against Vault's
// own error shapes instead of PostgreSQL's.
func classify(err error, req plugin.Request) *view.Error {
	addr, sf := req.String("url"), req.Surface()
	// The Vault as its reader reaches it again, for a refusal the Vault
	// itself gave: through a forward the address is 127.0.0.1 and a port that
	// closed with the call, and the token it refused was the profile's, which
	// is the one thing the reader can change.
	answered := reached(req)

	var redirect *redirectRefused
	if errors.As(err, &redirect) {
		hint := "a standby node answers what it cannot serve by naming the active node, and rta never " +
			"follows a redirect, which would send the token to an address the server chose — " +
			"point " + sf.SettingName("url") + " at the active node"
		if req.Tunnel() != plugin.TunnelNone {
			hint = "a standby node answers what it cannot serve by naming the active node, whose address " +
				"is the cluster's own and outside the forward, and rta never follows a redirect, which would " +
				"send the token to an address the server chose — give the profile a connection to the active node"
		}
		return view.Errorf("vault.redirected", "%s answered with a redirect to %s, which is not followed",
			answered, plugin.ListedName(redirect.node())).WithHint(hint)
	}

	var respErr *vaultapi.ResponseError
	if errors.As(err, &respErr) {
		switch respErr.StatusCode {
		case 403:
			return view.Errorf("vault.denied", "%s refused: %s", answered, joinErrors(respErr)).
				WithHint("the token's policy does not allow this, or the token itself is invalid — " +
					nextCall(req, "vault.token.status") + " shows what the current token can do")
		case 404:
			return view.Errorf("vault.notfound", "nothing at that path on %s", answered).
				WithHint("check the path and the mount — a KV v2 mount is not always named \"secret\"")
		case 400:
			// Go's own answer, from the listener rather than from Vault, to a
			// plain-HTTP request on a TLS port: the forward a profile opens
			// carries http:// unless its connection says otherwise, and Vault's
			// listener has no plaintext to fall back to. Read as Vault refusing,
			// it named nothing the operator could change.
			if plugin.TLSExpected(errors.New(joinErrors(respErr))) {
				return tlsExpected(req)
			}
			return view.Errorf("vault.badrequest", "%s rejected the request: %s", answered, joinErrors(respErr)).
				WithHint("this is Vault refusing, not rta")
		case 412:
			return sealed(req, answered)
		}
		// **A sealed Vault answers every path 503 "Vault is sealed"**, and trying
		// again does not unseal it: it is told apart from the Vault that is failing.
		if respErr.StatusCode == http.StatusServiceUnavailable &&
			strings.Contains(strings.ToLower(joinErrors(respErr)), "sealed") {
			return sealed(req, answered)
		}
		hint := fmt.Sprintf("HTTP %d", respErr.StatusCode)
		if respErr.StatusCode >= http.StatusInternalServerError {
			hint += ": " + serverErrorHint
		}
		return view.Errorf("vault.request.failed", "%s: %s", answered, joinErrors(respErr)).WithHint(hint)
	}

	// A deadline is the server not answering, as it is for the other plugins, and
	// not a failure to reach one that took the connection. Read ahead of the
	// network errors below, since the client hands a bare context error back and
	// it is no *url.Error to be found among them.
	if errors.Is(err, context.DeadlineExceeded) {
		return timedOut(addr)
	}

	if errors.Is(err, vaultapi.ErrSecretNotFound) {
		return view.Errorf("vault.notfound", "nothing at that path on %s", answered).
			WithHint("check the path and the mount — a KV v2 mount is not always named \"secret\"")
	}

	// An answer, and none of Vault's: its own web pages, or those of a proxy that
	// signs somebody in. The address was reached, and is what to change.
	var notJSON *json.SyntaxError
	if errors.As(err, &notJSON) {
		return view.Errorf("vault.response.malformed", "%s did not answer with the JSON expected", answered).
			WithHint(sf.SettingName("url") + " is Vault's own address, without the /ui its web pages are at, and what " +
				"answers there may be a proxy in front of it")
	}

	// The name first: a dial that could not resolve its host fails with a
	// *net.OpError wrapping the *net.DNSError, and read the other way round
	// every name nothing resolves was reported as a port nothing listens on.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		host := hostOf(addr)
		return view.Errorf("vault.host.unknown", "no address for %q", host).
			WithHint(sf.DNSHint(host))
	}
	// The certificate before the dial. A verdict on one is typed, so read
	// first it answers for nothing else; the dial's questions
	// (plugin.DialUnroutable, plugin.DialRefused) read an error's words when
	// it carries no errno, as no verdict does, and a verdict's words hold the
	// certificate's own names, which are the server's to choose. Read after
	// them, a certificate valid for "connection refused", or on macOS a
	// revoked one named so, was nothing listening, on a port that had
	// answered with a certificate.
	//
	// Asked of plugin.CertUntrusted rather than of the type Go's verifier
	// alone gives: with no ca-file, macOS answers a private CA's chain
	// untyped, and it was "could not reach". And only for a verdict that
	// means an issuer nothing here vouches for — a revoked certificate is
	// answered untyped too, and the CA file is no cure for it but a way
	// around the check that caught it.
	if plugin.CertUntrusted(err) {
		return view.Errorf("vault.tls.untrusted", "%s presented a certificate rta does not trust", reached(req)).
			WithHint("this is a real TLS trust failure, not something to work around here — a Vault " +
				"behind a tunnel commonly has its own operator- or cluster-generated CA, wanted rather than " +
				"verification turned off: " + sf.CAHint("ca-file"))
	}
	// Every other verdict is its own reason, quoted in the verifier's words —
	// the system's, for one macOS gives untyped — and never "could not reach":
	// the server was reached, and answered with a certificate.
	//
	// A certificate that is not for the end of a forward the host opened is
	// no fault of the Vault's, and not one the address can fix: through a
	// forward the host fills the address with 127.0.0.1 and a port of its
	// own, which a Vault's certificate names only by luck. So the refusal
	// names the forward and the name the certificate is for, and sends the
	// reader to tls-server-name, which checks that name in 127.0.0.1's place
	// — never to anything that checks less. Only when tls-server-name is not
	// set: a name given and not matched is the certificate's to explain.
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) && req.Tunnel() != plugin.TunnelNone && serverName(req) == "" {
		return plugin.ForwardNameRefusal(req, "vault.tls.forward", req.String("url"), "Vault", hostErr)
	}
	var verifyErr *tls.CertificateVerificationError
	if errors.As(err, &verifyErr) {
		checked := "the host in " + sf.SettingName("url")
		if serverName(req) != "" {
			checked = "the name in " + sf.SettingName("tls-server-name")
		}
		rejected := view.Errorf("vault.tls.rejected", "%s presented a certificate that does not verify: %v", reached(req), verifyErr.Err)
		// A rule of macOS's own, which the verdict's words do not name: a
		// ten-year certificate, the usual one for a Vault of one's own, is
		// "not standards compliant" there, and the hint below would have
		// sent its reader to check dates that were fine.
		if hint := plugin.CertPolicyHint(err); hint != "" {
			return rejected.WithHint(hint)
		}
		return rejected.WithHint("a certificate is checked for " + checked +
			", its dates and the use it was issued for, as well as for who issued it")
	}
	// Short of the host, before the port: a dial that found no way there
	// reached nothing that could refuse it, and read as refused, a Vault
	// behind a VPN that is down, or at an address of another network's, was
	// "nothing is listening" about a port no packet reached.
	//
	// Each read by the operating system's own error (plugin.DialUnroutable,
	// plugin.DialRefused), never by the *net.OpError around it, which every
	// failed dial is: read that way, a dial that was reset was "nothing is
	// listening" too, and one that timed out never reached the timeout below.
	if plugin.DialUnroutable(err) {
		reason := err
		var netErr *net.OpError
		if errors.As(err, &netErr) {
			reason = netErr.Err
		}
		return view.Errorf("vault.conn.unreachable", "%s cannot be reached from this machine: %v", addr, reason).
			WithHint("no route leads there from here — a VPN or tunnel the server sits behind that is " +
				"down looks exactly like this, and so does " + sf.SettingName("url") + " naming " +
				"an address on a network this machine is not on")
	}
	if plugin.DialRefused(err) {
		return view.Errorf("vault.conn.refused", "nothing is listening on %s", addr).
			WithHint("is the server up, and is " + sf.SettingName("url") + " right? Vault listens on 8200 by default")
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return timedOut(addr)
	}
	return view.Errorf("vault.conn.failed", "could not reach %s: %v", addr, err).
		WithHint(sf.SettingsHint("vault.seal.status"))
}

// naming is verr naming input (view.Error.Input) when its code is one of codes,
// and verr as it was otherwise.
//
// **Named where the call is made, never in classify.** classify words a 404 or
// a 400 alike for every capability, and what it is about depends on what the
// call sent: the path a read found nothing at, the lease id a lookup was
// refused, the wrapping token an unwrap was refused — and on a write, a mount
// that is not there, which is the same 404 and no input the caller gave. Only
// the call site knows which, so it says, and says nothing where it cannot tell.
func naming(verr *view.Error, input string, codes ...string) *view.Error {
	if slices.Contains(codes, verr.Code) {
		return verr.WithInput(input)
	}
	return verr
}

// timedOut is the refusal for a Vault that did not answer in the time it was
// given, under the one code the plugins that wait on a server share, and with
// the cause that looks exactly like it.
func timedOut(addr string) *view.Error {
	return view.Errorf("vault.timeout", "%s did not answer in time", addr).
		WithHint("a firewall that drops rather than refuses looks exactly like this")
}

// serverErrorHint is what a 5xx from a server is to its reader: a failure of the
// service, which no setting here changes, and one a second call may not meet.
const serverErrorHint = "the service is overloaded or restarting; retry"

// sealed is the refusal for a Vault that is sealed or not yet initialized.
func sealed(req plugin.Request, answered string) *view.Error {
	return view.Errorf("vault.sealed", "%s is sealed or not yet initialized", answered).
		WithHint(nextCall(req, "vault.seal.status") + " shows which")
}

// tlsExpected is the refusal for a plain-HTTP call to a port that speaks
// only TLS, which Vault's listener does.
func tlsExpected(req plugin.Request) *view.Error {
	refusal := view.Errorf("vault.tls.expected", "this call spoke plain HTTP to %s, which speaks only HTTPS",
		reached(req))
	if req.Tunnel() != plugin.TunnelNone {
		return refusal.WithHint(forwardPlaintextHint)
	}
	return refusal.WithHint("an https:// URL is what makes the call TLS: " + req.Surface().SettingName("url") +
		" names the scheme")
}

// reachArgs points a call this one hands its reader at the Vault it reached:
// the profile it came through whenever there was one, since the token it used
// may be the profile's and no other layer holds it, and the address only when
// the host opened no forward (Request.ReachArgs) — through one, the address
// was 127.0.0.1 and a port that closed with the call, and the profile is what
// reaches the same Vault again. Reached directly the address stays, since it
// may be one typed over the profile's, and with it the namespace, which
// decides what the token was asked about, and the CA file and the name the
// certificate was checked for. Never the token. Over MCP the call gives the
// profile alone: the rest are Local, and the bridge drops one an agent sends.
//
// **Without them, the status a refusal offers reads another Vault.** Pasted,
// "what the current token can do" was asked of whatever the configuration
// there named.
func reachArgs(req plugin.Request) []plugin.Arg {
	if req.Surface() == plugin.SurfaceMCP {
		return req.ReachArgs()
	}
	args := req.ReachArgs(plugin.Arg{Name: "url", Value: req.String("url")})
	for _, name := range []string{"namespace", "ca-file", "tls-server-name"} {
		if v := strings.TrimSpace(req.String(name)); v != "" {
			args = append(args, plugin.Arg{Name: name, Value: v})
		}
	}
	return args
}

// nextCall names capability id called with args and reachArgs, for a hint
// that sends its reader to it next, quoted for the sentence around it — or by
// its name alone when there is nothing to give, which reads better to an
// agent than a tool beside an empty object.
func nextCall(req plugin.Request, id string, args ...plugin.Arg) string {
	if call := spelledCall(req, id, args...); call != "" {
		return "`" + call + "`"
	}
	return req.Surface().CapabilityName(id)
}

// spelledCall is capability id called with args and reachArgs as req's
// surface spells it, unquoted, or "" when there is nothing to give.
func spelledCall(req plugin.Request, id string, args ...plugin.Arg) string {
	args = append(args, reachArgs(req)...)
	if len(args) == 0 {
		return ""
	}
	return req.Surface().Call(id, args...)
}

// dataHint says how data carries a secret's fields: on the CLI a flag repeated
// once per field, and elsewhere a list with one field per value.
func dataHint(sf plugin.Surface) string {
	if sf == plugin.SurfaceMCP || sf == plugin.SurfaceTUI {
		return "each value in " + sf.InputName("data") + " is one key=value pair, one per field"
	}
	return "each " + sf.InputName("data") + " is one key=value pair, repeated for more than one"
}

// reached names the Vault this call reached the way its reader reaches it
// again once the call is over (Request.Reached): the url is the input
// that names it.
func reached(req plugin.Request) string { return req.Reached(req.String("url")) }

// noAnswer is the refusal of a call Vault answered with no body. vault/api
// hands a 204 back as a nil secret and no error, and every handler that went
// on to read the secret's data panicked on it, taking the plugin's process with
// it. what is the call, as the message says it.
func noAnswer(req plugin.Request, what string) *view.Error {
	return view.Errorf("vault.answer.empty", "%s answered %s with nothing", reached(req), what).
		WithHint("Vault sends no body for a write a store kept, or a path that is no endpoint of this kind — " +
			"check the mount and the path")
}

// hostOf is the name in url, the one DNS was asked for: url is a
// URL, and a lookup given the whole of it, scheme and port and all, answers
// for no name anybody has. The address itself when it holds no host to take.
func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return address
}

// joinErrors renders a ResponseError's Errors slice the way Vault's own CLI
// does — one line, since a view.Error's Message is a line, not a list.
//
// Vault's own errors come in two shapes, and only one was a line. A rejected
// token is answered as one error holding a hashicorp/go-multierror's text —
// "2 errors occurred:", then each reason on a line of its own behind a tab and
// an asterisk — which went into the message with its newlines and tabs, and
// the first thing an agent read of a refused token was a list.
//
// An answer that is no JSON at all is a page, a proxy's most often, and the
// library hands the whole of it over as the one error: its start, on one line.
func joinErrors(respErr *vaultapi.ResponseError) string {
	if respErr.RawError && len(respErr.Errors) > 0 {
		if page := strings.Join(strings.Fields(respErr.Errors[0]), " "); page != "" {
			return format.Clip(page, 300)
		}
	}
	if len(respErr.Errors) == 0 || respErr.RawError {
		// ResponseError's own text is a paragraph — the request, the URL and
		// the code over several lines — for an answer that gave no reason.
		return fmt.Sprintf("HTTP status %d, with no reason given", respErr.StatusCode)
	}
	var reasons []string
	for _, e := range respErr.Errors {
		if !multiError.MatchString(e) {
			reasons = append(reasons, e)
			continue
		}
		for _, line := range strings.Split(e, "\n")[1:] {
			if reason := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*")); reason != "" {
				reasons = append(reasons, reason)
			}
		}
	}
	return strings.Join(reasons, "; ")
}

// multiError matches the first line of a go-multierror's text.
var multiError = regexp.MustCompile(`^\d+ errors? occurred:\n`)

// dataFields parses a repeated key=value input into a map, the shape every
// KV-writing capability here needs — the same convention `kubectl create
// secret generic --from-literal` uses, chosen because a Vault secret is a
// small document (several fields), not the single value builtin/kv stores,
// and plugin.Field has no map type to ask for one directly.
func dataFields(sf plugin.Surface, pairs []string) (map[string]interface{}, *view.Error) {
	data := make(map[string]interface{}, len(pairs))
	for i, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			// Where the entry is and never what it holds: an entry with no "="
			// is most often a value given without its key, which is the secret
			// itself, and a message is returned to the caller and written to the
			// agent ledger, which holds this input masked.
			return nil, view.Errorf("vault.data.invalid", "entry %d of %s is not key=value", i+1, sf.InputName("data")).
				WithHint(dataHint(sf)).WithInput("data")
		}
		data[key] = value
	}
	return data, nil
}
