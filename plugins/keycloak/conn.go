package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to Keycloak: its settings, the client a call goes
// through and the words for a call that never got an answer are the SDK's.
// What is left here is Keycloak's own: the realm and the service account a
// call acts as, the /auth a forward drops (underAuth), which redirects the
// token request follows (checkRedirect) and what its answers mean.
//
// A redirect is followed within the address url names and nowhere else, so
// that neither the secret nor a token goes to a host, a port or a scheme the
// operator did not name; a proxy that adds a trailing slash or moves a path
// keeps working.
var service = plugin.Service{
	Namespace: "keycloak",
	Product:   "Keycloak",
	Reach:     plugin.EndpointURL,
	Switch:    plugin.TLSByScheme,
	Default:   "http://127.0.0.1:8080",
	Redirects: plugin.RedirectSameOrigin,
	RedirectHint: "a Keycloak sends one to its frontend URL (the hostname it is configured with), and so does a proxy " +
		"in front of it: url is the address the token and Admin API endpoints themselves answer on",
}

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
	fields := service.Fields()
	for i := range fields {
		if fields[i].Name == "url" {
			fields[i].Help += " — the base, the part before /realms"
		}
	}
	return append(fields,
		plugin.Field{Name: "realm", Short: "r", Type: plugin.String, Default: "master", Config: "realm",
			Local: true, Help: "the realm to read"},
		// A master-realm client with realm-management roles on every realm
		// is the ordinary way one service account audits a whole
		// deployment; a client that lives in the realm it reads is the
		// least-privilege way to audit one. Both are one configuration
		// away: this names where the client lives, and empty means the
		// same realm it reads.
		plugin.Field{Name: "auth-realm", Type: plugin.String, Default: "", Config: "auth-realm",
			Local: true, Help: "the realm the client lives in, when it is not the one being read"},
		plugin.Field{Name: "client-id", Type: plugin.String, Default: "rta", Config: "client-id",
			Local: true, Help: "the confidential client whose service account this acts as"},
		plugin.Field{Name: "client-secret", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "that client's secret, exchanged for a short-lived token on every call"})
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
	// scope is what the token endpoint said it issued that token for, which
	// tells why the Admin API did not accept it (tokenRefused).
	scope string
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
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr.WithHint(verr.Hint + "; the Keycloak base URL is the part of the address before /realms")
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
	if req.String("client-secret") == "" {
		return nil, view.Errorf("keycloak.secret.missing", "no client secret").
			WithHint("the secret is read from " + secretSources(req)).
			WithInput("client-secret")
	}
	client, verr := service.HTTPClient(req)
	if verr != nil {
		return nil, verr
	}
	client.CheckRedirect = checkRedirect
	return &session{req: req, base: target.String(), realm: realm, http: client}, nil
}

// checkRedirect is service.Redirects, less the token request: the one POST this
// plugin makes, with the client secret in its body.
//
// **A redirect of it is followed nowhere, the same address included.** A 307
// or a 308 sends the secret again whole, to a path the server chose, and the
// token endpoint is the one place it is for. The policy is asked first, so a
// redirect to another address or scheme is refused for what it is.
func checkRedirect(next *http.Request, via []*http.Request) error {
	if err := service.Redirects.CheckRedirect(next, via); err != nil || via[0].Method != http.MethodPost {
		return err
	}
	return plugin.RedirectNever.CheckRedirect(next, via)
}

// authRealm is the realm the client lives in, which the token is asked of:
// auth-realm when the call gave one, and the realm read otherwise.
func (s *session) authRealm() string { return cmp.Or(s.req.String("auth-realm"), s.realm) }

// authenticate mints the token this run's requests carry, from the client
// secret, which newSession has seen is there.
func (s *session) authenticate(ctx context.Context) (*session, *view.Error) {
	req, secret := s.req, s.req.String("client-secret")
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {req.String("client-id")},
		"client_secret": {secret},
	}
	realmPath := "/realms/" + url.PathEscape(s.authRealm())
	var issued struct {
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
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
	s.token, s.scope = issued.AccessToken, issued.Scope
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
	//
	// A page that came with a failure of its own (plugin.AnsweredError) is a page all
	// the same, so it is no answer to a refused token either.
	var held *plugin.AnsweredError
	if s.refused != nil && (err == nil || errors.As(err, &held)) {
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
	// A TLS port's answer to a call in the clear, and a proxy's to one it did not
	// carry, are no answer of Keycloak's.
	if verr := service.AnswerRefusal(s.req, resp.StatusCode, payload); verr != nil {
		return verr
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
// realm it read (Service.ReachArgs): the realm, and the client read as, may be
// ones typed over the profile's.
//
// **Without them, the call named reached another realm.** Pasted, it read
// whatever url and realm the configuration there named: a user "not found"
// was searched for in a realm it was never in.
func reachArgs(req plugin.Request) []plugin.Arg {
	return service.ReachArgs(req, "realm", "auth-realm", "client-id")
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
// three failures worth telling apart are "wrong secret", "wrong realm" and "a
// client with no service account" — all are the operator's configuration, and
// they are fixed in different places.
func (s *session) classifyToken(code int, body []byte) *view.Error {
	oauthErr, desc := oauthError(body)
	sf := s.req.Surface()
	refused := code == http.StatusUnauthorized || code == http.StatusBadRequest &&
		(oauthErr == "invalid_client" || oauthErr == "invalid_grant" || oauthErr == "unauthorized_client")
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
	case refused && noServiceAccount(desc) != "":
		return s.grantDenied(desc)
	case refused:
		return view.Errorf("keycloak.auth.failed", "%s refused the client credentials: %s", s.reached(), firstOf(desc, oauthErr)).
			WithHint(sf.SettingName("client-id") + " names a confidential client with service accounts enabled, " +
				"and its secret is read from " + secretSources(s.req))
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

// noServiceAccount is what a client is that Keycloak knows and will not issue a
// service account's token to, by the description it refuses with, or "" when the
// refusal is not that one.
//
// **By the description, because nothing else tells it from a wrong secret.**
// Keycloak answers `unauthorized_client` for both, a 401 each, and a refusal
// read off those two sent its reader to look for a fault in a secret the server
// had just accepted. Whole sentences, and only the ones Keycloak has: one that is
// not here stays the refusal of the credentials, whose hint names the secret and
// the service account both.
func noServiceAccount(desc string) string {
	switch desc {
	case "Client not enabled to retrieve service account":
		return "a client whose service account is off"
	case "Public client not allowed to retrieve service account":
		return "a public client, which has no service account"
	case "Bearer-only client not allowed to retrieve service account", "Bearer-only not allowed":
		return "a bearer-only client, which has no service account"
	}
	return ""
}

// grantDenied is the refusal of a client Keycloak knows and issues no service
// account's token to, by one of the descriptions noServiceAccount knows.
//
// It ends `.denied`, the account being known and not allowed this — which, like
// `.auth.failed`, is what a dashboard reads to stop asking a tile whose
// credential was refused twice (view.Error.CredentialRefused).
//
// The client and its realm by name, since the realm is not always the one the
// call reads. What the client needs next is said here too, since switching the
// service account on is only the first of it: without the roles the Admin API
// refuses the reads, and where the realm has a kc-admin-api client scope it
// refuses a token without that one, whatever the roles.
func (s *session) grantDenied(desc string) *view.Error {
	client, realm := s.req.String("client-id"), s.authRealm()
	// Where each realm's administration lives: in the realm itself on its
	// realm-management client, and in master on a client per realm.
	holder := "realm-management"
	if realm == "master" {
		holder = s.realm + "-realm"
	}
	hint := fmt.Sprintf("in the admin console, realm %q, Clients, %q, Capability config, \"Client authentication\" and "+
		"\"Service account roles\" both have to be on", realm, client)
	if strings.HasPrefix(desc, "Bearer-only") {
		// The console has no Capability config for one.
		hint = s.req.Surface().SettingName("client-id") + " names a client of realm " + strconv.Quote(realm) +
			" with \"Client authentication\" and \"Service account roles\" both on, which a bearer-only one cannot have"
	}
	return view.Errorf("keycloak.grant.denied", "%s knows %q in realm %q as %s: %s",
		s.reached(), client, realm, noServiceAccount(desc), desc).
		WithHint("no secret changes this: " + hint + fmt.Sprintf("; its service account then needs the roles %s of the client %q, "+
			"and the client the default client scope %q where its realm has one", readRoles, holder, adminScope))
}

// readRoles are the roles a service account reads a realm with.
const readRoles = "view-users, view-clients, view-realm, view-events and view-authorization"

// adminScope is the client scope a token has to hold for the Admin API to accept
// it, since Keycloak 26.8.2.
const adminScope = "kc-admin-api"

// tokenRefused is the Admin API's 401 to the token this run was just issued.
//
// **By the scope it was issued for, because the 401 does not say.** Its body and
// its headers are the same for a token past its time and for one without
// kc-admin-api, and only the clock was blamed. A new client has not got that
// scope, and an upgrade gives it to the realm and not to the clients the
// operator made, so one that worked before the upgrade is refused after it.
//
// Without the scope the clock is named too, and second: a Keycloak that has no
// such scope issues every token without it, and refuses none for that.
func (s *session) tokenRefused() *view.Error {
	const clock = "a clock far off the server's makes a fresh token look expired"
	verr := view.Errorf("keycloak.token.auth.failed", "%s refused the token it just issued", s.reached()).WithHint(clock)
	if slices.Contains(strings.Fields(s.scope), adminScope) {
		return verr
	}
	verr.Message += fmt.Sprintf(", which came without the scope %q", adminScope)
	return verr.WithHint(fmt.Sprintf("where realm %q has a client scope %q, the Admin API refuses a token without it, whatever "+
		"the roles, and a client has it only once it is added: in the admin console, realm %q, Clients, %q, Client scopes, "+
		"as Default, an Optional one being left out of this token; where the realm has none, ",
		s.authRealm(), adminScope, s.authRealm(), s.req.String("client-id")) + clock)
}

// classifyStatus turns an Admin REST refusal into something an operator can
// act on. A 403 is by far the common one and it always means the same thing
// here: the service account lacks a realm-management role the read needs.
func (s *session) classifyStatus(code int, body []byte) *view.Error {
	detail := adminError(body)
	switch code {
	case http.StatusUnauthorized:
		verr := s.tokenRefused()
		if s.refused == nil {
			s.refused = verr
		}
		return verr
	case http.StatusForbidden:
		return view.Errorf("keycloak.denied", "the service account may not read this in realm %q", s.realm).
			WithHint("grant it the realm-management roles " + readRoles + " — and, for a master-realm client, " +
				"the same roles of the realm being read")
	case http.StatusNotFound:
		return view.Errorf("keycloak.notfound", "%s", detail).
			WithHint("realm " + s.realm + " on " + s.reached())
	}
	return view.Errorf("keycloak.request.failed", "%s returned %d: %s", s.reached(), code, detail).
		WithHint(s.req.Surface().SettingsHint("keycloak.overview"))
}

// settingsDenied is why the realm's settings are not to be had where Keycloak
// answered with a partial realm, which it does in place of a refusal.
func (s *session) settingsDenied() *view.Error {
	return view.Errorf("keycloak.denied", "the service account may not read the settings of realm %q", s.realm).
		WithHint("grant it the realm-management role view-realm")
}

// classifyTransport words a call to Keycloak that ended before an answer came
// back, as service does, and adds what service cannot know.
func (s *session) classifyTransport(err error) *view.Error {
	sf := s.req.Surface()
	verr := service.Refusal(s.req, err)
	if verr == nil {
		return s.unworded(err)
	}
	var moved *plugin.RedirectRefusal
	switch {
	// Keycloak has two ports of its own, and a URL service has no one Port for
	// the refusal to name. Not said of a proxy that did not take the call.
	case verr.Code == "keycloak.conn.refused" && !plugin.AtProxy(err):
		return verr.WithHint(verr.Hint + " Keycloak listens on 8080 for HTTP and 8443 for HTTPS by default")
	// The one redirect refused for no reason of its address: the token request's
	// own (checkRedirect).
	// Service's own words name the address redirected to, which here may be the
	// one asked.
	case errors.As(err, &moved) && moved.Reason == plugin.RedirectPolicyNever:
		return view.Errorf(verr.Code, "%s redirected the token request, which is followed nowhere", s.reached()).
			WithHint("it carries the client secret, and is sent to the path asked for and no other: " +
				sf.SettingName("url") + " is the base the token endpoint answers under, a path such as /auth included")
	}
	return verr
}

// unworded is a failure none of service's refusals names.
func (s *session) unworded(err error) *view.Error {
	sf := s.req.Surface()
	// The reason alone: Go puts the address it last asked before it, which a
	// redirect within the server may have given a query of its own.
	reason := err
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		reason = urlErr.Err
	}
	failed := view.Errorf("keycloak.conn.failed", "could not reach %s: %v", s.base, reason)
	// A hang-up with no answer, to an http:// URL: Keycloak's HTTPS listener
	// closes a plain-HTTP connection this way, with no alert and no 400 to
	// tell it by, and a forward carries plain HTTP unless the profile's
	// connection says its far end speaks TLS. EOF says no more than that the
	// server hung up, so it stays conn.failed, and the hint names the likelier
	// reason and where it is changed rather than the page of every input.
	if strings.HasPrefix(s.base, "http://") && errors.Is(err, io.EOF) {
		return failed.WithHint(s.plainHTTPHint())
	}
	return failed.WithHint(sf.SettingsHint("keycloak.overview"))
}

// plainHTTPHint is where a call that spoke plain HTTP to a server that hung up
// on it is changed: the connection's tunnel-tls through a forward, which
// carries plain HTTP unless the profile says its far end speaks TLS, and the
// URL's scheme otherwise.
func (s *session) plainHTTPHint() string {
	if s.req.Tunnel() != plugin.TunnelNone {
		return "a Keycloak serving only HTTPS hangs up on plain HTTP like this, and a forward carries plain HTTP " +
			"unless the profile's connection says its far end speaks TLS: tunnel-tls: true on that connection"
	}
	return "a Keycloak serving only HTTPS on that port hangs up on plain HTTP like this — an https:// URL is what " +
		"makes the call TLS: " + s.req.Surface().SettingName("url") + " names the scheme"
}

// reached names the server as its reader reaches it again, for what the server
// answered (Request.Reached): through a forward base is 127.0.0.1 and a port
// that closed with the call, which "refused the client credentials" named and
// the reader could do nothing with. A dial that found nothing keeps base.
func (s *session) reached() string { return s.req.Reached(s.base) }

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
