package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	stdnet "net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// connFields are the inputs every capability here shares.
//
// Every one is Local, and that is the security property rather than a
// detail — the same reasoning plugins/pg's connFields documents at length.
// Together they name which Keycloak this call reaches, which realm inside
// it, and as whom; an MCP caller may not choose any of that, or an agent
// could point rta at a Keycloak of its own and have the host supply
// $RTA_KEYCLOAK_CLIENT_SECRET beside it. Config still fills these and a
// person at a terminal still passes them as ordinary flags.
//
// The credential is a client id and secret, never an admin password. The
// plugin acts as that client's service account, so what the secret can
// reach is exactly the realm-management roles the operator granted it
// (view-users, view-clients, view-realm, view-events, view-authorization) —
// and the token it mints lives five minutes by Keycloak's default and is
// minted again on the next call. An admin's own password would answer the
// same questions through the direct access grant, and that grant is one of
// the things keycloak.audit flags: the plugin must not be what it grades.
func connFields() []plugin.Field {
	return []plugin.Field{
		{Name: "url", Type: plugin.String, Default: "http://127.0.0.1:8080", Config: "url",
			Local: true, Endpoint: plugin.EndpointURL, Help: "Keycloak base URL — the part before /realms"},
		{Name: "realm", Short: "r", Type: plugin.String, Default: "master", Config: "realm",
			Local: true, Help: "the realm to read"},
		// A master-realm client with realm-management roles on every realm
		// is the ordinary way one service account audits a whole
		// deployment; a client that lives in the realm it reads is the
		// least-privilege way to audit one. Both are one configuration
		// away: this names where the client lives, and empty means the
		// same realm it reads.
		{Name: "auth-realm", Type: plugin.String, Default: "", Config: "auth-realm",
			Local: true, Help: "the realm the client lives in, when it is not the one being read"},
		{Name: "client-id", Type: plugin.String, Default: "rta", Config: "client-id",
			Local: true, Help: "the confidential client whose service account this acts as"},
		{Name: "client-secret", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "that client's secret, exchanged for a short-lived token on every call"},
		// Local for the same reason plugins/qdrant's own ca-file is: a path
		// read off this machine's disk is a file-read primitive the moment
		// a caller can choose it. Not a Secret — a CA certificate is the
		// public half.
		{Name: "ca-file", Type: plugin.String, Default: "", Config: "ca-file",
			Local: true, Help: "PEM bundle of the CA to verify the server against, in place of this machine's own trust store"},
		// The name the certificate is checked for when it is not the host in
		// url — above all through a kube: or ssh: forward, whose end is
		// 127.0.0.1 whatever the server is called, and which its certificate
		// names only by luck. Checked as strictly as the host would have been:
		// it moves the check, never loosens it. Local for the reason url is:
		// what a certificate has to prove is the operator's to say.
		{Name: "tls-server-name", Type: plugin.String, Default: "", Config: "tls-server-name",
			Local: true, Help: "name to check the server's certificate for, in place of the URL's host"},
	}
}

// requestTimeout bounds every call. The Admin REST API answers each of
// these from its own database; a listing that takes longer than this is a
// realm large enough that the bounded listing inputs are the answer, not
// waiting.
const requestTimeout = 30 * time.Second

// maxResponseBytes bounds one response. A page of a thousand users with
// their attributes is well under this; it is a backstop against a wrong
// URL that answers with something else, not a working limit.
var maxResponseBytes int64 = 16 << 20

// session is one capability run's view of one realm: the base URL, the
// realm every relative path is under, and the token minted for this run.
//
// One token per run rather than per request, and per run rather than
// cached across runs: a capability makes a handful of requests and the
// token outlives them by minutes, while nothing here keeps state between
// calls to begin with — call is per-request end to end, like every plugin
// in this repository. The cost is one extra round trip per capability, the
// same price kube pays for a TokenRequest, and what it buys is that no
// long-lived credential ever exists anywhere but the operator's own store.
type session struct {
	req   plugin.Request
	base  string
	realm string
	http  *http.Client
	token string
	// refused is the first answer of the Admin API that said the token was not
	// accepted (classifyStatus), kept for withSession.
	refused *view.Error
}

// connect validates the inputs and mints the run's token.
func connect(ctx context.Context, req plugin.Request) (*session, *view.Error) {
	s, verr := newSession(req)
	if verr != nil {
		return nil, verr
	}
	return s.authenticate(ctx)
}

// newSession validates the inputs and builds the client, and sends nothing:
// every refusal a call can meet before the server is reached is made here, so
// that a dry run is told them as the call would be, without reaching the server.
func newSession(req plugin.Request) (*session, *view.Error) {
	base := strings.TrimRight(req.String("url"), "/")
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, view.Errorf("keycloak.url.invalid", "%q is not a Keycloak base URL", req.String("url")).
			WithHint("http(s)://host[:port], the part of the address before /realms").
			WithInput("url")
	}
	// A name given is an operator expecting a certificate to be checked, and
	// over http:// the call would have gone in the clear with nothing said.
	//
	// **A CA file is the same expectation, and is refused the same way.** It is
	// the setting an operator writes once — in a profile, in the rta config —
	// for the https:// URL it was written for, and it is still there the day
	// the URL is pointed at an http:// one. Taken in silence, nothing is
	// verified against it, the client secret goes out in the clear in the token
	// request, and the call reads as checked. pg, mysql and mariadb refuse a CA
	// that nothing will verify against under the same code.
	if parsed.Scheme != "https" {
		switch {
		case serverName(req) != "":
			return nil, plaintextServerName(req, base)
		case plugin.ExpandHome(req.String("ca-file")) != "":
			return nil, plaintextCAFile(req, base)
		}
	}
	realm := req.String("realm")
	if realm == "" {
		return nil, view.Errorf("keycloak.realm.missing", "no realm named").
			WithHint(req.Surface().SettingName("realm") + ", or `realm:` under this plugin's section in rta's config").
			WithInput("realm")
	}
	// Where the secret comes from rather than a verb telling the reader to
	// set one: an agent has no host environment to set, and no secret
	// argument either, since the bridge drops a Local input given.
	secret := req.String("client-secret")
	if secret == "" {
		return nil, view.Errorf("keycloak.secret.missing", "no client secret").
			WithHint("the secret is read from " + secretSources(req)).
			WithInput("client-secret")
	}
	client, verr := httpClient(req)
	if verr != nil {
		return nil, verr
	}
	return &session{req: req, base: base, realm: realm, http: client}, nil
}

// authenticate mints the token this run's requests carry, from the client
// secret, which newSession has seen is there.
func (s *session) authenticate(ctx context.Context) (*session, *view.Error) {
	req, realm, secret := s.req, s.realm, s.req.String("client-secret")
	authRealm := req.String("auth-realm")
	if authRealm == "" {
		authRealm = realm
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {req.String("client-id")},
		"client_secret": {secret},
	}
	realmPath := "/realms/" + url.PathEscape(authRealm)
	var issued struct {
		AccessToken string `json:"access_token"`
	}
	var status int
	mint := func() *view.Error {
		return s.post(ctx, s.base+realmPath+"/protocol/openid-connect/token", form, &issued,
			func(code int, body []byte) *view.Error {
				status = code
				return s.classifyToken(code, body)
			})
	}
	verr := mint()
	if verr != nil && status == http.StatusNotFound && s.underAuth(ctx, realmPath) {
		s.base += "/auth"
		verr = mint()
	}
	if verr != nil {
		return nil, verr
	}
	if issued.AccessToken == "" {
		return nil, view.Errorf("keycloak.token.empty", "%s issued no access token", s.reached()).
			WithHint("the answer had the shape of a token response without a token in it")
	}
	s.token = issued.AccessToken
	return s, nil
}

// underAuth reports whether the realm at realmPath is served under /auth at
// the end of a forward the host opened, having been asked for at its root.
//
// **The host fills url with the forward's end and no path**, so the /auth a
// Keycloak before 17 serves under, and a later one told to keep it, is gone
// with the address it was written in. Unlike github's /api/v3 it is not every
// server's, so it is looked for and never assumed, by the realm's discovery
// document: a request that carries no credential. Only through a forward, and
// only where url has no path, since anywhere else url is the operator's own
// words for where the server is.
func (s *session) underAuth(ctx context.Context, realmPath string) bool {
	if s.req.Tunnel() == plugin.TunnelNone || !s.atRoot() {
		return false
	}
	var found struct {
		Issuer string `json:"issuer"`
	}
	none := func(int, []byte) *view.Error { return view.Errorf("keycloak.notfound", "nothing there") }
	verr := s.call(ctx, http.MethodGet, s.base+"/auth"+realmPath+"/.well-known/openid-configuration",
		nil, "", &found, none)
	return verr == nil && found.Issuer != ""
}

// atRoot reports whether base names a server and no path below it.
func (s *session) atRoot() bool {
	parsed, err := url.Parse(s.base)
	return err == nil && parsed.Path == ""
}

// withSession is the shape every capability here has: connect, or return
// the classified error; run.
func withSession(ctx context.Context, req plugin.Request,
	fn func(context.Context, *session) (view.View, error)) (view.View, error) {
	s, verr := connect(ctx, req)
	if verr != nil {
		return nil, verr
	}
	v, err := fn(ctx, s)
	// **A token the Admin API refused is the call's error, however much of the page
	// was made without that read.** The overview and the audit set a read that failed
	// down as a row or a finding and answer with the rest, which is right for a service
	// account short of one role (keycloak.denied) and wrong for a token that was not
	// accepted: a dashboard stops asking a tile whose credential was refused twice, and
	// reads that off the error a call returns (view.Error.CredentialRefused), so a
	// refusal folded into a page is one it never sees and the secret goes out again at
	// every refresh. The first read of a realm meets it first, which is why this is
	// rare, and this is the net for the read that meets it later.
	if err == nil && s.refused != nil {
		return nil, s.refused
	}
	return v, err
}

// get reads one Admin REST resource under this session's realm. path is
// relative to /admin/realms/{realm}/; every dynamic segment in it has to
// arrive already escaped (see segment) because a username or a client id is
// caller-supplied and a raw concatenation is a path traversal.
func (s *session) get(ctx context.Context, path string, query url.Values, out any) *view.Error {
	u := s.base + "/admin/realms/" + url.PathEscape(s.realm)
	if path != "" {
		u += "/" + path
	}
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return s.call(ctx, http.MethodGet, u, nil, "", out, s.classifyStatus)
}

// getServer reads one resource outside any realm — /admin/serverinfo is the
// only one this plugin wants.
func (s *session) getServer(ctx context.Context, path string, out any) *view.Error {
	return s.call(ctx, http.MethodGet, s.base+"/admin/"+path, nil, "", out, s.classifyStatus)
}

func (s *session) post(ctx context.Context, u string, form url.Values, out any,
	classify func(int, []byte) *view.Error) *view.Error {
	return s.call(ctx, http.MethodPost, u, strings.NewReader(form.Encode()),
		"application/x-www-form-urlencoded", out, classify)
}

func (s *session) call(ctx context.Context, method, u string, body io.Reader, contentType string,
	out any, classify func(int, []byte) *view.Error) *view.Error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		// The url input's: every other part of u is escaped on its way in.
		return view.Errorf("keycloak.url.invalid", "%v", err).WithInput("url")
	}
	httpReq.Header.Set("Accept", "application/json")
	if contentType != "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	if s.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.token)
	}
	resp, err := s.http.Do(httpReq)
	if err != nil {
		return s.classifyTransport(err)
	}
	defer func() { _ = resp.Body.Close() }()

	// Bounded read: whatever is at that URL decides how much to send, and
	// an unbounded ReadAll is how a wrong URL becomes an out-of-memory.
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return s.classifyTransport(err)
	}
	if resp.StatusCode >= 300 {
		return classify(resp.StatusCode, s.redacted(payload))
	}
	if out == nil || len(payload) == 0 {
		return nil
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return view.Errorf("keycloak.response.malformed", "%s did not answer with the JSON expected", s.reached()).
			WithHint("is this the Keycloak base URL, and not a realm's or the account console's?")
	}
	return nil
}

// redacted is an error's body without what the call sent it: an error page that
// prints the request back holds the client secret, as typed or as the form
// encoded it, and the bearer token, and what is made of the body is printed,
// sent to an agent and recorded.
func (s *session) redacted(body []byte) []byte {
	secret := s.req.String("client-secret")
	for _, held := range []string{secret, url.QueryEscape(secret), s.token} {
		if held != "" {
			body = bytes.ReplaceAll(body, []byte(held), []byte("[redacted]"))
		}
	}
	return body
}

// refuseRedirect is this plugin's answer to a redirect: none is followed.
//
// **A redirect carries the credential wherever it points.** The token request is a POST with the client secret in its body, which a
// 307 or a 308 sends again whole, and every request after it carries a bearer
// token.
// Go strips only Authorization and Cookie from a request it sends on to another
// domain, and compares the domain alone, so a hop to another scheme or port of
// the same host keeps even those. A Keycloak the API is reached on has no
// redirect to give; one is a proxy rewriting the scheme or the host, and it is
// refused as that — said, not followed and not dropped silently — so a ca-file
// named for an https:// URL never stands behind a second hop it was not asked
// about. The same rule rta's own operator channel keeps.
func refuseRedirect(req *http.Request, _ []*http.Request) error {
	return redirectRefused{to: req.URL.Redacted()}
}

// redirectRefused is the error refuseRedirect returns, typed so that the
// failure it becomes is its own and not "could not reach" a server that
// answered.
type redirectRefused struct{ to string }

func (e redirectRefused) Error() string {
	return "Keycloak does not follow redirects (got one to " + e.to + ")"
}

// httpClient is the default transport unless ca-file names a CA to trust
// beyond this machine's own store — read fresh on every call like every
// other input, because nothing here outlives a run.
//
// The path with a leading ~ resolved, as every other path a plugin reads
// is. Opened as typed, ~/ca.pem was a path under a directory named ~, and a
// CA sitting in the operator's home was answered as no such file.
//
// And unless tls-server-name names what the certificate is checked for in
// place of the URL's host: the handshake's ServerName, and the SNI it sends.
func httpClient(req plugin.Request) (*http.Client, *view.Error) {
	ca := plugin.ExpandHome(req.String("ca-file"))
	if ca == "" && serverName(req) == "" {
		return &http.Client{CheckRedirect: refuseRedirect}, nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName(req)}
	if ca == "" {
		return &http.Client{Transport: transport(cfg), CheckRedirect: refuseRedirect}, nil
	}
	sf := req.Surface()
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, view.Errorf("keycloak.tls.ca.unreadable", "%v", err).
			WithHint(sf.SettingName("ca-file") + " is a path on this machine, read by rta rather than by the server").
			WithInput(plugin.PathInput("ca-file", err))
	}
	pool := x509.NewCertPool()
	// What the file has to hold, rather than a guess at what it held instead.
	// The hint once said "not the server's own certificate", and a
	// self-signed server's own certificate is exactly what belongs here — the
	// untrusted-certificate hint in classifyTransport sends the reader to put
	// it here — while one in PEM never reaches this line at all: only a file
	// with no PEM certificate in it does, a private key or a DER-encoded
	// certificate.
	if !pool.AppendCertsFromPEM(pem) {
		return nil, view.Errorf("keycloak.tls.ca.invalid", "%s holds no PEM certificate", ca).
			WithHint(sf.SettingName("ca-file") + " wants a PEM certificate — the CA's, or a self-signed " +
				"server's own — and a private key or a DER-encoded certificate is not one").
			WithInput("ca-file")
	}
	cfg.RootCAs = pool
	return &http.Client{Transport: transport(cfg), CheckRedirect: refuseRedirect}, nil
}

// transport is http.DefaultTransport's with cfg as its TLS settings, never a
// bare http.Transport: a bare one has no proxy, no HTTP/2 and no dial or
// handshake timeout, and naming a CA or a server name used to take all three
// away. The proxy is the one the host hands every plugin (HTTP(S)_PROXY), set
// again after the clone so nothing a dependency did to the default's decides
// it: a CA is no longer a way around it, and a host the proxy should not see
// belongs in NO_PROXY, as it does when no CA is named. A loopback address,
// which every forward is, is never proxied.
func transport(cfg *tls.Config) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = http.ProxyFromEnvironment
	t.TLSClientConfig = cfg
	return t
}

// serverName is the name the certificate is checked for in place of the
// URL's host, or "" for the host.
func serverName(req plugin.Request) string { return strings.TrimSpace(req.String("tls-server-name")) }

// plaintextServerName is the refusal for a certificate's name given to a
// call that would check no certificate: a URL that is not https://. Through
// a forward that is the host's doing — it fills url with http:// unless the
// connection says its far end speaks TLS — so the way out is named there,
// not in a URL the forward fills.
func plaintextServerName(req plugin.Request, base string) *view.Error {
	sf := req.Surface()
	refusal := view.Errorf("keycloak.tls.plaintext", "%s names a certificate to check, and this call would "+
		"reach %s over plain HTTP", sf.SettingName("tls-server-name"), req.Reached(base))
	if req.Tunnel() != plugin.TunnelNone {
		return refusal.WithHint(forwardPlaintextHint + plainExit(req, "tls-server-name"))
	}
	return refusal.WithHint("an https:// URL is what makes the call TLS, and " + sf.SettingName("tls-server-name") +
		" the name its certificate is checked for" + plainExit(req, "tls-server-name"))
}

// forwardPlaintextHint is where a call that spoke plain HTTP through a forward
// is changed: the forward carries http:// unless the profile's connection says
// its far end speaks TLS, which a Keycloak serving HTTPS on the port it
// forwards does.
const forwardPlaintextHint = "a forward carries plain http:// unless the profile's connection says its far end " +
	"speaks TLS: tunnel-tls: true on that connection, for a Keycloak serving HTTPS on the port it forwards"

// plaintextCAFile is plaintextServerName for a CA: the refusal for one named
// beside a URL that is not https://, which never verifies against it.
func plaintextCAFile(req plugin.Request, base string) *view.Error {
	sf := req.Surface()
	refusal := view.Errorf("keycloak.tls.ca.unused", "%s names a CA, and this call would reach %s over plain HTTP, "+
		"which never verifies against one", sf.SettingName("ca-file"), req.Reached(base))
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
// servers that have one; the day one development Keycloak answers in the clear is
// the day it is refused, and told only how to get TLS on a server that has none,
// they bend the server to the setting when the setting is what should move.
// Through a forward the way is the profile's own set:, which a profile's value
// beats the global one in, so an empty value there clears it for that
// connection alone; there is no command line to name, since the host fills the
// URL.
func plainExit(req plugin.Request, setting string) string {
	if req.Tunnel() != plugin.TunnelNone {
		return "; for a far end that is plain, give that profile's set: an empty " + setting + " instead"
	}
	return "; to call a plain server, clear " + req.Surface().SettingName(setting)
}

// secretSources names where this call's client secret is read from, for a
// refusal that has to say where one goes: the variable the host reads, the
// setting, and the store a profile's secrets: maps from.
//
// **The variable is the profile's own while a profile is in play.** The host
// reads RTA_PROFILE_<PROFILE>_CLIENT_SECRET for one (plugin.ProfileEnvVar),
// and $RTA_KEYCLOAK_CLIENT_SECRET not at all — plugin.Resolve switches the
// namespace-wide layer off whenever a profile is active — so a refusal that
// named the latter sent the reader to export a variable this call would never
// read. A labeled instance, profile/label, has no variable: the host derives
// none for one, since a spelling like that could be forged by naming another
// profile carefully, and its credential comes from secrets: alone.
func secretSources(req plugin.Request) string {
	sf := req.Surface()
	profile := req.Profile()
	switch {
	case profile == "":
		return "$" + plugin.LocalEnvVar("keycloak.overview", "client-secret") + " or " +
			sf.SettingName("client-secret") + ", or mapped from the store in a profile's secrets:"
	case strings.Contains(profile, "/"):
		return sf.SettingName("client-secret") + ", or mapped from the store in profile " + profile + "'s secrets:"
	}
	return "$" + plugin.ProfileEnvVar(profile, "client-secret") + " or " + sf.SettingName("client-secret") +
		", or mapped from the store in profile " + profile + "'s secrets:"
}

// reachArgs points a call this one hands its reader at the Keycloak and the
// realm it read, as the calls s3's and qdrant's messages name are: the
// profile it came through whenever there was one, since the secret it used
// may be the profile's and no other layer holds it, and url only when the
// host opened no forward (Request.Tunnel) — through one, url was 127.0.0.1
// and a port that closed with the call, and the profile is what reaches the
// same server again. Then the realm read and the client read as, which a
// forward does not fill and which may be ones typed over the profile's, and
// ca-file and tls-server-name when named, which decide what the certificate
// was checked against.
//
// **Without them, the call named reached another realm.** Pasted, it read
// whatever url and realm the configuration there named: a user "not found"
// was searched for in a realm it was never in. Over MCP the call gives the
// profile alone: the rest are Local, and the bridge drops one an agent sends.
func reachArgs(req plugin.Request) []plugin.Arg {
	if req.Surface() == plugin.SurfaceMCP {
		return req.ReachArgs()
	}
	args := req.ReachArgs(plugin.Arg{Name: "url", Value: req.String("url")})
	for _, name := range []string{"realm", "auth-realm", "client-id", "ca-file", "tls-server-name"} {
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
	sf := req.Surface()
	args = append(args, reachArgs(req)...)
	if len(args) == 0 {
		return sf.CapabilityName(id)
	}
	return "`" + sf.Call(id, args...) + "`"
}

// segment escapes one caller-supplied value into a path segment.
func segment(v string) string { return url.PathEscape(v) }

// classifyToken turns the token endpoint's refusal into something an
// operator can act on. The endpoint speaks OAuth's error vocabulary
// ({"error":"unauthorized_client"}) rather than the Admin API's, and the
// two failures worth telling apart are "wrong secret" and "wrong realm" —
// both are the operator's configuration, and they are fixed in different
// places.
func (s *session) classifyToken(code int, body []byte) *view.Error {
	oauthErr, desc := oauthError(body)
	sf := s.req.Surface()
	switch {
	case code == http.StatusNotFound:
		// Of the realm the token was asked of: auth-realm when the call gave
		// one, and the realm read otherwise (authenticate).
		asked := "realm"
		if s.req.String("auth-realm") != "" {
			asked = "auth-realm"
		}
		hint := sf.SettingName("auth-realm") + " (or " + sf.SettingName("realm") + ") names the realm the client " +
			"lives in; the issuer URL's last segment is its name"
		if s.req.Tunnel() != plugin.TunnelNone {
			hint += "; a forward carries no path, so through one a Keycloak is found at its root or under /auth " +
				"and at no other relative path"
		}
		return view.Errorf("keycloak.realm.unknown", "%s has no realm to authenticate against: %s", s.reached(), firstOf(desc, oauthErr)).
			WithHint(hint).
			WithInput(asked)
	case code == http.StatusUnauthorized,
		code == http.StatusBadRequest && (oauthErr == "invalid_client" || oauthErr == "invalid_grant"):
		return view.Errorf("keycloak.auth.failed", "%s refused the client credentials: %s", s.reached(), firstOf(desc, oauthErr)).
			WithHint(sf.SettingName("client-id") + " names a confidential client with service accounts enabled, " +
				"and its secret is read from " + secretSources(s.req))
	case code == http.StatusBadRequest && oauthErr == "unauthorized_client":
		// The secret was accepted and the client may not use this grant: the
		// account is known and may not do this, so it ends `.denied` — which,
		// like `.auth.failed`, is what a dashboard reads to stop asking a tile
		// whose credential was refused twice (view.Error.CredentialRefused).
		return view.Errorf("keycloak.grant.denied", "%s: %s", s.reached(), firstOf(desc, oauthErr)).
			WithHint("the client needs \"Service accounts roles\" (client credentials grant) enabled")
	}
	// Not a refusal of the client, and so not `.auth.failed`: a server that failed
	// (5xx), one that is rate limiting (429), a proxy in front of it and an answer
	// that is no OAuth error all reach here, and none of them judged the secret. A
	// dashboard stops asking a tile whose credential was refused twice, reading it
	// off that ending (view.Error.CredentialRefused), and a tile that stopped after
	// an outage would hide it for as long as it lasts.
	return view.Errorf("keycloak.request.failed", "%s returned %d from the token endpoint: %s", s.reached(), code, firstOf(desc, oauthErr, "no detail given")).
		WithHint("this is not the server refusing the client's credentials, which it answers with a 401 or an invalid_client — " +
			"a server error or a rate limit is the server's, so ask again later, and its own log says why if it keeps up")
}

// classifyStatus turns an Admin REST refusal into something an operator can
// act on. A 403 is by far the common one and it always means the same thing
// here: the service account lacks a realm-management role the read needs.
func (s *session) classifyStatus(code int, body []byte) *view.Error {
	detail := adminError(body)
	switch code {
	case http.StatusUnauthorized:
		verr := view.Errorf("keycloak.token.auth.failed", "%s refused the token it just issued", s.reached()).
			WithHint("a clock far off the server's makes a fresh token look expired")
		if s.refused == nil {
			s.refused = verr
		}
		return verr
	case http.StatusForbidden:
		return view.Errorf("keycloak.denied", "the service account may not read this in realm %q", s.realm).
			WithHint("grant it the realm-management roles view-users, view-clients, view-realm, " +
				"view-events and view-authorization — and, for a master-realm client, the same roles " +
				"of the realm being read")
	case http.StatusNotFound:
		return view.Errorf("keycloak.notfound", "%s", detail).
			WithHint("realm " + s.realm + " on " + s.reached())
	}
	return view.Errorf("keycloak.request.failed", "%s returned %d: %s", s.reached(), code, detail).
		WithHint(s.req.Surface().SettingsHint("keycloak.overview"))
}

// classifyTransport turns a failure to reach the server at all into
// something an operator can act on.
func (s *session) classifyTransport(err error) *view.Error {
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}
	var redirect redirectRefused
	if errors.As(err, &redirect) {
		return view.Errorf("keycloak.redirect.refused", "%s answered with a redirect to %s, which this call does not follow",
			s.reached(), redirect.to).
			WithHint("a redirect would carry the client secret and the token to wherever it points, so none is " +
				"followed: " + s.req.Surface().SettingName("url") + " is the address the Keycloak itself answers on, " +
				"and a proxy that rewrites the scheme or the host is what usually sends one")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return view.Errorf("keycloak.timeout", "%s did not answer in time", s.base).
			WithHint("a firewall that drops rather than refuses looks exactly like this")
	}
	// The name first: a dial that could not resolve its host fails with a
	// *net.OpError wrapping the *net.DNSError, and read the other way round
	// every name nothing resolves was reported as a port nothing listens on.
	var dnsErr *stdnet.DNSError
	if errors.As(err, &dnsErr) {
		return view.Errorf("keycloak.host.unknown", "no address for %q", s.host()).
			WithHint(s.req.Surface().DNSHint(s.host()))
	}
	sf := s.req.Surface()
	// The certificate before the dial. A verdict on one is typed, so read
	// first it answers for nothing else; the dial's questions
	// (plugin.DialUnroutable, plugin.DialRefused) read an error's words when
	// it carries no errno, as no verdict does, and a verdict's words hold the
	// certificate's own names, which are the server's to choose. Read after
	// them, a certificate valid for "connection refused", or on macOS a
	// revoked one named so, was nothing listening, on a port that had
	// answered with a certificate.
	//
	// The CA named as where it belongs, not as something to pass: over MCP
	// ca-file is the operator's setting, Local, and an agent told to pass it
	// has no such argument to give and would read this refusal again. Only for
	// a verdict that means an issuer nothing here vouches for
	// (plugin.CertUntrusted): macOS answers a revoked certificate untyped too,
	// and read as untrusted it was answered with the CA file to name — which
	// runs Go's verifier in the system's place, with no revocation check, and
	// connects.
	if plugin.CertUntrusted(err) {
		return view.Errorf("keycloak.tls.untrusted", "%s presented a certificate nothing here trusts", s.reached()).
			WithHint("a Keycloak behind an internal CA wants that CA rather than verification turned off: " +
				sf.CAHint("ca-file"))
	}
	// Every other verdict is its own reason, quoted in the verifier's words —
	// the system's, for one macOS gives untyped — and never "could not reach":
	// the server was reached, and answered with a certificate.
	//
	// A certificate that is not for the end of a forward the host opened is
	// no fault of the server's, and not one the URL can fix: through a
	// forward the host fills the URL with 127.0.0.1 and a port of its own,
	// which a server's certificate names only by luck. So the refusal names
	// the forward and the name the certificate is for, and sends the reader
	// to tls-server-name, which checks that name in 127.0.0.1's place — never
	// to anything that checks less. Only when tls-server-name is not set: a
	// name given and not matched is the certificate's to explain.
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) && s.req.Tunnel() != plugin.TunnelNone && serverName(s.req) == "" {
		return plugin.ForwardNameRefusal(s.req, "keycloak.tls.forward", s.req.String("url"), "server", hostErr)
	}
	var verifyErr *tls.CertificateVerificationError
	if errors.As(err, &verifyErr) {
		checked := "the host in " + sf.SettingName("url")
		if serverName(s.req) != "" {
			checked = "the name in " + sf.SettingName("tls-server-name")
		}
		rejected := view.Errorf("keycloak.tls.rejected", "%s presented a certificate that does not verify: %v", s.reached(), verifyErr.Err)
		// A rule of macOS's own, which the verdict's words do not name: a
		// ten-year certificate, the usual one for a server of one's own, is
		// "not standards compliant" there, and the hint below would have
		// sent its reader to check dates that were fine.
		if hint := plugin.CertPolicyHint(err); hint != "" {
			return rejected.WithHint(hint)
		}
		return rejected.WithHint("a certificate is checked for " + checked +
			", its dates and the use it was issued for, as well as for who issued it")
	}
	// Short of the host, before the port: a dial that found no way there
	// reached nothing that could refuse it, and read as refused, a Keycloak
	// behind a VPN that is down, or at an address of another network's, was
	// "nothing is listening" about a port no packet reached.
	//
	// Each read by the operating system's own error (plugin.DialUnroutable,
	// plugin.DialRefused), never by the *net.OpError around it, which every
	// failed dial is: read that way, a dial that was reset was "nothing is
	// listening" too, and one that timed out never reached the timeout below.
	if plugin.DialUnroutable(err) {
		reason := err
		var netErr *stdnet.OpError
		if errors.As(err, &netErr) {
			reason = netErr.Err
		}
		return view.Errorf("keycloak.conn.unreachable", "%s cannot be reached from this machine: %v", s.base, reason).
			WithHint("no route leads there from here — a VPN or tunnel the server sits behind that is " +
				"down looks exactly like this, and so does " + sf.SettingName("url") + " naming " +
				"an address on a network this machine is not on")
	}
	if plugin.DialRefused(err) {
		return view.Errorf("keycloak.conn.refused", "nothing is listening on %s", s.base).
			WithHint("is the server up, and is " + sf.SettingName("url") + " right? Keycloak listens on 8080 for " +
				"HTTP and 8443 for HTTPS by default")
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return view.Errorf("keycloak.timeout", "%s did not answer in time", s.base).
			WithHint("a firewall that drops rather than refuses looks exactly like this")
	}
	failed := view.Errorf("keycloak.conn.failed", "could not reach %s: %v", s.base, err)
	parsed, perr := url.Parse(s.base)
	plain := perr == nil && parsed.Scheme == "http"
	// A TLS alert where a response line belongs, to an http:// URL: a server
	// that speaks only TLS, and said so (plugin.TLSExpected). Keycloak's own
	// listener hangs up instead, below; a proxy built on OpenSSL in front of
	// it answers with the alert. Read as the failure it quoted, it was
	// "could not reach" a server that had answered, in bytes, with the page of
	// every input for a hint.
	if plain && plugin.TLSExpected(err) {
		return view.Errorf("keycloak.tls.expected", "this call spoke plain HTTP to %s, which speaks only TLS",
			s.req.Reached(s.base)).WithHint(s.plainHTTPHint("refuses plain HTTP like this"))
	}
	// A hang-up with no answer, to an http:// URL: Keycloak's HTTPS listener
	// closes a plain-HTTP connection this way, with no alert and no 400 to
	// tell it by, and a forward carries plain HTTP unless the profile's
	// connection says its far end speaks TLS. EOF says no more than that the
	// server hung up, so it stays conn.failed, and the hint names the likelier
	// reason and where it is changed rather than the page of every input.
	if plain && errors.Is(err, io.EOF) {
		return failed.WithHint(s.plainHTTPHint("hangs up on plain HTTP like this"))
	}
	return failed.WithHint(sf.SettingsHint("keycloak.overview"))
}

// plainHTTPHint is where a call that spoke plain HTTP to a server that
// speaks only TLS is changed: the connection's tunnel-tls through a forward,
// which carries plain HTTP unless the profile says its far end speaks TLS,
// and the URL's scheme otherwise. How the server refused it is how, the
// clause a Keycloak serving only HTTPS does it by.
func (s *session) plainHTTPHint(how string) string {
	if s.req.Tunnel() != plugin.TunnelNone {
		return "a Keycloak serving only HTTPS " + how + ", and a forward " +
			"carries plain HTTP unless the profile's connection says its far end speaks TLS: tunnel-tls: true " +
			"on that connection"
	}
	return "a Keycloak serving only HTTPS on that port " + how + " — " +
		"an https:// URL is what makes the call TLS: " + s.req.Surface().SettingName("url") + " names the scheme"
}

// reached names the server as its reader reaches it again, for what the server
// answered (Request.Reached): through a forward base is 127.0.0.1 and a port
// that closed with the call, which "refused the client credentials" named and
// the reader could do nothing with. A dial that found nothing keeps base.
func (s *session) reached() string { return s.req.Reached(s.base) }

func (s *session) host() string {
	parsed, err := url.Parse(s.base)
	if err != nil {
		return s.base
	}
	return parsed.Hostname()
}

// adminError digs the message out of the Admin API's error body — it is
// {"error": "..."} sometimes with an "errorMessage" beside it — falling back
// to a bounded slice of the raw body.
func adminError(body []byte) string {
	var envelope struct {
		Error        string `json:"error"`
		ErrorMessage string `json:"errorMessage"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil {
		if msg := firstOf(envelope.ErrorMessage, envelope.Error); msg != "" {
			return format.Clip(msg, 300)
		}
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "no detail given"
	}
	return format.Clip(text, 300)
}

func oauthError(body []byte) (code, description string) {
	var envelope struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &envelope)
	return envelope.Error, envelope.Description
}

func firstOf(candidates ...string) string {
	for _, c := range candidates {
		if c != "" {
			return c
		}
	}
	return ""
}
