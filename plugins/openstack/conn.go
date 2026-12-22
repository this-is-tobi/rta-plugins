package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to Keystone, the one server the operator names:
// its settings, the client a call to it goes through and the words for a call
// that never got an answer are the SDK's. What is left here is OpenStack's
// own: the token exchange, and the services the catalog names, each a server
// of its own (catalog.go).
var service = plugin.Service{
	Namespace: "openstack",
	Product:   "Keystone",
	Reach:     plugin.EndpointURL,
	Switch:    plugin.TLSByScheme,
	Port:      5000,
}

// connFields are which cloud, which project, and what to authenticate with.
// All Local: the Keystone a call authenticates against and the credentials it
// sends are the operator's to choose, never a remote caller's.
func connFields() []plugin.Field {
	fields := service.Fields()
	for i := range fields {
		switch fields[i].Name {
		case "url":
			fields[i].Help += " — the v3 address, such as https://keystone.example.com:5000/v3, which a cloud's openrc " +
				"calls OS_AUTH_URL"
		case "ca-file":
			// Whole, and not a clause after Service's, which says an https:// url
			// is what reads it: here the services do, beside an http:// one.
			fields[i].Help = "PEM bundle of the CA that the certificates of Keystone, and of every service the catalog " +
				"names, are checked against, in place of this machine's own trust store — read for whichever of them " +
				"answer over https"
			// The rta this module pins writes the plugin's reference page as a
			// built-in's, and refuses there a setting declared as a file a
			// profile reads for each call. The path is read all the same.
			fields[i].File = plugin.FileNone
		case "tls-server-name":
			fields[i].Help += "; Keystone's alone, each other service being checked for its own host"
		}
	}
	local := func(name, def, help string) plugin.Field {
		return plugin.Field{Name: name, Type: plugin.String, Default: def, Config: name, Local: true, Help: help}
	}
	return append(fields,
		local("region", "", "the region whose endpoints to use — the catalog's first when omitted"),
		local("interface", "public", "which endpoint of each service to call: public, internal or admin"),
		local("application-credential-id", "", "an application credential's id; the recommended way in"),
		plugin.Field{Name: "application-credential-secret", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "that application credential's secret"},
		local("username", "", "a user to authenticate as, when no application credential is set"),
		plugin.Field{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true, Help: "that user's password"},
		local("user-domain", "Default", "the domain the user is in"),
		local("project", "", "the project to scope the token to, by name, with a password"),
		local("project-domain", "Default", "the domain the project is in"))
}

const requestTimeout = 30 * time.Second

var maxResponseBytes int64 = 32 << 20

type endpoint struct {
	Interface string `json:"interface"`
	Region    string `json:"region_id"`
	URL       string `json:"url"`
}

type catalogEntry struct {
	Type      string     `json:"type"`
	Endpoints []endpoint `json:"endpoints"`
}

type session struct {
	req plugin.Request
	// base is Keystone's v3 address, and keystone the client for that server
	// alone; services is the client for every other address the catalog names.
	base               *url.URL
	keystone, services *http.Client
	token              string
	project            string
	region             string
	catalog            []catalogEntry
}

func withSession(ctx context.Context, req plugin.Request,
	fn func(context.Context, *session) (view.View, error)) (view.View, error) {
	s, verr := connect(ctx, req)
	if verr != nil {
		return nil, verr
	}
	return fn(ctx, s)
}

// keystoneURL is the url setting checked and ending in /v3, without a
// connection — which is also all a dry run may do. A forward's end has no path,
// so one through it gets its /v3 here as well.
func keystoneURL(req plugin.Request) (*url.URL, *view.Error) {
	if strings.TrimSpace(req.String("url")) == "" {
		return nil, view.Errorf("openstack.url.missing", "no Keystone address").
			WithHint(req.Surface().SettingName("url") + " — the OS_AUTH_URL of the cloud's openrc, ending in /v3").
			WithInput("url")
	}
	target, verr := service.Target(req)
	if verr != nil {
		return nil, unusableURL(req, verr)
	}
	if !strings.HasSuffix(target.Path, "/v3") {
		// Joined to no path at all, v3 comes back without its slash, which only
		// String writes, and movedTo reads the path beside a request's.
		if target.Path == "" {
			target.Path = "/"
		}
		target = target.JoinPath("v3")
	}
	return target, nil
}

// unusableURL is service's refusal of the url setting without the value, which
// service quotes. A url is refused for the credential somebody typed into it as
// much as for its form, as a user, in a query, or beside a port that does not
// parse, and a refusal is printed and recorded.
func unusableURL(req plugin.Request, verr *view.Error) *view.Error {
	what := "is not a Keystone URL"
	u, err := url.Parse(strings.TrimSpace(req.String("url")))
	if err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
		what = "carries a query or a fragment"
		if u.User != nil {
			what = "holds a user or a password"
		}
	}
	return view.Errorf(verr.Code, "%s %s", req.Surface().SettingName("url"), what).
		WithHint(verr.Hint + "; a cloud's openrc states Keystone's as OS_AUTH_URL").WithInput("url")
}

// prepare is the session before anything is sent: every setting read, and one
// that cannot be used refused while no credential has left.
func prepare(req plugin.Request) (*session, *view.Error) {
	base, verr := keystoneURL(req)
	if verr != nil {
		return nil, verr
	}
	services, verr := catalogClient(req)
	if verr != nil {
		return nil, verr
	}
	// Service takes a CA beside an http:// url for one nothing reads, and
	// refuses it. Here the services read it: a Keystone answering in the clear
	// on a private network has a catalog of https:// addresses all the same.
	toKeystone, inTheClear := req, base.Scheme == "http"
	if inTheClear {
		toKeystone = req.With(map[string]any{"ca-file": ""})
	}
	keystone, verr := service.HTTPClient(toKeystone)
	if verr != nil {
		return nil, verr
	}
	// The only certificate a call to such a Keystone meets is an https://
	// proxy's, which ca-file vouches for on the way to every other service.
	if inTheClear {
		keystone.Transport = services.Transport
	}
	s := &session{req: req, base: base, keystone: keystone, services: services,
		region: strings.TrimSpace(req.String("region"))}
	keystone.CheckRedirect = s.checkRedirect
	return s, nil
}

func connect(ctx context.Context, req plugin.Request) (*session, *view.Error) {
	sf := req.Surface()
	s, verr := prepare(req)
	if verr != nil {
		return nil, verr
	}
	identity, scope, verr := s.authBody()
	if verr != nil {
		return nil, verr
	}
	auth := map[string]any{"identity": identity}
	if scope != nil {
		auth["scope"] = scope
	}
	body, _ := json.Marshal(map[string]any{"auth": auth})
	var issued struct {
		Token struct {
			Project struct {
				Name string `json:"name"`
			} `json:"project"`
			Catalog []catalogEntry `json:"catalog"`
		} `json:"token"`
	}
	h, verr := s.call(ctx, http.MethodPost, s.base.String()+"/auth/tokens", body, &issued, s.classifyAuth)
	if verr != nil {
		return nil, verr
	}
	s.token = h.Get("X-Subject-Token")
	if s.token == "" {
		return nil, view.Errorf("openstack.token.empty", "%s issued no token", s.reached(s.base)).
			WithHint("the answer had the shape of a token response without X-Subject-Token")
	}
	s.project, s.catalog = issued.Token.Project.Name, issued.Token.Catalog
	if len(s.catalog) == 0 {
		return nil, view.Errorf("openstack.catalog.empty", "the token is not scoped to a project, so it lists no service").
			WithHint("an application credential is scoped to the project it was made in; with a password, " +
				sf.SettingName("project") + " names the project")
	}
	return s, nil
}

// authBody is the identity and scope of the token request. An application
// credential carries its own scope, and naming one beside it is refused by
// Keystone, so only a password names a project.
func (s *session) authBody() (map[string]any, map[string]any, *view.Error) {
	req, sf := s.req, s.req.Surface()
	if id := strings.TrimSpace(req.String("application-credential-id")); id != "" {
		secret := req.String("application-credential-secret")
		if secret == "" {
			return nil, nil, view.Errorf("openstack.secret.missing", "no application credential secret").
				WithHint("it is read from " + secretSources(req, "application-credential-secret")).
				WithInput("application-credential-secret")
		}
		return map[string]any{"methods": []string{"application_credential"},
			"application_credential": map[string]any{"id": id, "secret": secret}}, nil, nil
	}
	user := strings.TrimSpace(req.String("username"))
	if user == "" {
		return nil, nil, view.Errorf("openstack.credentials.missing", "nothing to authenticate with").
			WithHint(sf.SettingName("application-credential-id") + " and its secret, or " + sf.SettingName("username") +
				" and a password: `openstack application credential create rta --role reader` makes the first")
	}
	password := req.String("password")
	if password == "" {
		return nil, nil, view.Errorf("openstack.secret.missing", "no password for %s", user).
			WithHint("it is read from " + secretSources(req, "password")).WithInput("password")
	}
	identity := map[string]any{"methods": []string{"password"}, "password": map[string]any{"user": map[string]any{
		"name": user, "password": password, "domain": map[string]any{"name": req.String("user-domain")}}}}
	var scope map[string]any
	if project := strings.TrimSpace(req.String("project")); project != "" {
		scope = map[string]any{"project": map[string]any{"name": project,
			"domain": map[string]any{"name": req.String("project-domain")}}}
	}
	return identity, scope, nil
}

// endpoint is the catalog's address for one service type, in the region and
// interface asked for. The catalog is what the Keystone the operator named
// answered, so its addresses are that cloud's own, and the token goes to them
// as every OpenStack client sends it.
func (s *session) endpoint(types ...string) (string, *view.Error) {
	want := s.req.String("interface")
	var regions []string
	for _, t := range types {
		for _, e := range s.catalog {
			if e.Type != t {
				continue
			}
			for _, ep := range e.Endpoints {
				if ep.Interface != want {
					continue
				}
				regions = append(regions, ep.Region)
				if s.region == "" || ep.Region == s.region {
					return strings.TrimRight(ep.URL, "/"), nil
				}
			}
		}
	}
	verr := view.Errorf("openstack.service.missing", "the catalog has no %s %s endpoint", want, types[0])
	if len(regions) > 0 {
		return "", verr.WithHint("it has one in " + strings.Join(regions, ", ") + "; " +
			s.req.Surface().SettingName("region") + " names the region").WithInput("region")
	}
	return "", verr.WithHint("this cloud does not offer " + types[0] + " to this project, or " +
		s.req.Surface().SettingName("interface") + " names an interface it does not publish")
}

// address is where path is on the service of one of types. An address of the
// catalog's that nothing can call is said to be that service's and not quoted:
// what a server wrote there, a credential among it, is not for a refusal to
// print.
func (s *session) address(types []string, path string) (string, *view.Error) {
	base, verr := s.endpoint(types...)
	if verr != nil {
		return "", verr
	}
	if u, err := url.Parse(base); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", view.Errorf("openstack.endpoint.invalid", "the catalog's address for %s is not an http:// or https:// URL", types[0]).
			WithHint(s.listed())
	}
	return base + "/" + strings.TrimLeft(path, "/"), nil
}

// get reads path from the service of one of types.
func (s *session) get(ctx context.Context, types []string, path string, query url.Values, out any) *view.Error {
	u, verr := s.address(types, path)
	if verr != nil {
		return verr
	}
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	_, verr = s.call(ctx, http.MethodGet, u, nil, out, s.classifyStatus)
	return verr
}

// post sends one write to a service the catalog names, its body built by the
// capability from its declared inputs.
func (s *session) post(ctx context.Context, types []string, path string, body any, out any) *view.Error {
	u, verr := s.address(types, path)
	if verr != nil {
		return verr
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return view.Errorf("openstack.request.invalid", "%v", err)
	}
	_, verr = s.call(ctx, http.MethodPost, u, payload, out, s.classifyWrite)
	return verr
}

func (s *session) call(ctx context.Context, method, u string, body []byte, out any,
	classify func(*url.URL, int, []byte) *view.Error) (http.Header, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return nil, view.Errorf("openstack.request.invalid", "the address of this request does not parse")
	}
	at, client := httpReq.URL, s.services
	if s.isKeystone(at) {
		client = s.keystone
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "rta-plugin-openstack/"+version)
	// 2.47 is the microversion that puts the flavor's name in a server's own
	// record, which saves a flavor lookup per row; every Nova since Pike has it.
	httpReq.Header.Set("OpenStack-API-Version", "compute 2.47")
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		httpReq.Header.Set("X-Auth-Token", s.token)
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, s.refused(at, err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.refused(at, err)
	}
	if resp.StatusCode >= 300 {
		return nil, classify(at, resp.StatusCode, payload)
	}
	if out != nil && len(payload) > 0 {
		if err := json.Unmarshal(payload, out); err != nil {
			malformed := view.Errorf("openstack.response.malformed", "%s did not answer with the JSON expected", s.reached(at))
			if !s.isKeystone(at) {
				return nil, malformed.WithHint(s.listed())
			}
			return nil, malformed.WithHint(s.req.Surface().SettingName("url") +
				" is Keystone's v3 address, the OS_AUTH_URL of the cloud's openrc")
		}
	}
	return resp.Header, nil
}

func (s *session) classifyAuth(u *url.URL, code int, body []byte) *view.Error {
	// A server that speaks only TLS says so to a call in the clear, most of them
	// in a 400: a failure to connect, which service words, and no answer of
	// Keystone's.
	if said := errors.New(string(body)); code == http.StatusBadRequest && plugin.TLSExpected(said) {
		if verr := service.Refusal(s.req, said); verr != nil {
			return verr
		}
	}
	sf := s.req.Surface()
	detail := apiMessage(body)
	switch code {
	case http.StatusUnauthorized:
		return view.Errorf("openstack.auth.failed", "%s refused the credentials: %s", s.reached(u), detail).
			WithHint("an application credential is refused once it expires or its user loses the project's role; " +
				"a password, also when " + sf.SettingName("user-domain") + " is not the user's domain")
	case http.StatusNotFound:
		return view.Errorf("openstack.url.wrong", "%s has no token endpoint", s.reached(u)).
			WithHint(sf.SettingName("url") + " is Keystone's v3 address, the OS_AUTH_URL of the cloud's openrc").
			WithInput("url")
	}
	return view.Errorf("openstack.auth.request.failed", "%s returned %d: %s", s.reached(u), code, detail).
		WithHint(sf.SettingsHint("openstack.overview"))
}

func (s *session) classifyStatus(u *url.URL, code int, body []byte) *view.Error {
	detail := apiMessage(body)
	switch code {
	case http.StatusUnauthorized:
		return view.Errorf("openstack.token.refused", "%s refused the token Keystone just issued", s.reached(u)).
			WithHint("a clock far off the cloud's makes a fresh token look expired")
	case http.StatusForbidden:
		return view.Errorf("openstack.denied", "the credentials may not read this: %s", detail).
			WithHint("the reader role on the project is enough for everything this plugin reads")
	case http.StatusNotFound:
		return view.Errorf("openstack.notfound", "%s has nothing at %s", s.reached(u), u.EscapedPath())
	}
	return view.Errorf("openstack.request.failed", "%s returned %d: %s", s.reached(u), code, detail).
		WithHint(s.req.Surface().SettingsHint("openstack.overview"))
}

// classifyWrite is classifyStatus for a write, whose refusals mean something
// else: a 403 is a role short of member, and a 409 is a server or volume whose
// state does not allow the act — Nova's own message says which.
func (s *session) classifyWrite(u *url.URL, code int, body []byte) *view.Error {
	detail := apiMessage(body)
	switch code {
	case http.StatusForbidden:
		return view.Errorf("openstack.denied", "the credentials may not do this: %s", detail).
			WithHint("acting on a server or a volume needs the member role on the project; reader is not enough")
	case http.StatusConflict, http.StatusBadRequest:
		return view.Errorf("openstack.conflict", "%s refused it: %s", s.reached(u), detail).
			WithHint("its state does not allow it now: openstack.server.list and openstack.volume.list show the state")
	}
	return s.classifyStatus(u, code, body)
}

// refused words a call that ended before an answer came back: service's words
// for Keystone, and this plugin's own for another service (unanswered).
func (s *session) refused(u *url.URL, err error) *view.Error {
	if !s.isKeystone(u) {
		return s.unanswered(u, err)
	}
	if verr := s.proxyUnverified(err); verr != nil {
		return verr
	}
	if unreadRedirect(err) {
		return view.Errorf("openstack.redirect.refused", "%s answered with a redirect to an address that does not parse", s.reached(u)).
			WithHint("the server, or a proxy in front of it, sends that address, and it is theirs to fix")
	}
	verr := service.Refusal(s.req, err)
	if verr == nil {
		// The reason alone: Go puts the address of the request before it, which a
		// redirect within the server may have signed.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return view.Errorf("openstack.conn.failed", "could not reach %s: %v", s.reached(u), err).
			WithHint(s.req.Surface().SettingsHint("openstack.overview"))
	}
	// Service names no input for a name that did not resolve. It is url's to
	// correct when the resolver answered that url's own host does not exist:
	// through a proxy the name asked about is the proxy's, and a resolver that
	// failed says nothing of the name.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound && strings.EqualFold(dnsErr.Name, s.base.Hostname()) {
		return verr.WithInput("url")
	}
	return verr
}

// proxyUnverified is the refusal of an https:// proxy whose certificate does
// not verify, or nil for any other failure.
//
// **Asked before service, which says every certificate is Keystone's**, and
// hands it to the host to be kept as such. What is trusted for Keystone is what
// the proxy is checked against too, so a proxy kept in its place would verify,
// and then answer as Keystone and be sent the credential.
func (s *session) proxyUnverified(err error) *view.Error {
	var opErr *net.OpError
	var verifyErr *tls.CertificateVerificationError
	if !errors.As(err, &opErr) || opErr.Op != "proxyconnect" || !errors.As(opErr, &verifyErr) {
		return nil
	}
	variable := "HTTPS_PROXY"
	fix := "Go checks an https:// proxy with the TLS settings meant for the server behind it: an http:// proxy carries the " +
		"call with its TLS still end to end"
	if s.base.Scheme == "http" {
		variable, fix = "HTTP_PROXY", "the proxy's own certificate is what has to be renewed, or reissued for the name HTTP_PROXY gives it"
		if plugin.CertUntrusted(err) {
			fix = s.req.Surface().SettingName("ca-file") + " names the CA it is checked against, in place of this machine's own trust store"
		}
	}
	return view.Errorf("openstack.proxy.tls", "the proxy %s names presented a certificate that does not verify: %v", variable, verifyErr.Err).
		WithHint(fix + ", and NO_PROXY naming " + s.base.Hostname() + " reaches Keystone without the proxy")
}

// unreadRedirect reports whether err is Go's for a redirect to an address it
// could not parse. It has no type, and quotes the address whole, with the
// credential or the signature it holds.
func unreadRedirect(err error) bool {
	return strings.Contains(err.Error(), "failed to parse Location header")
}

// checkRedirect follows what service does, a redirect to where the credential
// was going, and gives the refusal of any other the url to set instead. Service
// keeps the scheme and the host of where one leads, and Keystone is at a path
// below them: typed without it, or with the path it had before, the url reached
// a server with no token to issue.
func (s *session) checkRedirect(next *http.Request, via []*http.Request) error {
	err := service.Redirects.CheckRedirect(next, via)
	var refusal *plugin.RedirectRefusal
	if !errors.As(err, &refusal) {
		return err
	}
	if base := s.movedTo(via[len(via)-1].URL, next.URL); base != nil {
		refusal.To = base
		return refusal
	}
	verr := refusal.Refusal(s.req, service.Namespace, "url", service.RedirectHint)
	if s.req.Tunnel() != plugin.TunnelNone ||
		(refusal.Reason != plugin.RedirectElsewhere && refusal.Reason != plugin.RedirectUpgrade) {
		return verr
	}
	return verr.WithHint("the path changed as well, as it does on the way to a sign-in page, so the redirect does not say " +
		"where Keystone is now: " + s.req.Surface().SettingName("url") + " is Keystone's v3 address, the OS_AUTH_URL of the cloud's openrc")
}

// movedTo is Keystone's address at the other end of a redirect from asked to
// next that sends Keystone itself on: what stands there before the request's
// own path, or the address as it is when no path changed. Nil for one that
// leads to anything else, whose path can hold a token and is no url's.
func (s *session) movedTo(asked, next *url.URL) *url.URL {
	path := s.base.EscapedPath()
	if next.Path != asked.Path {
		rest, below := strings.CutPrefix(asked.EscapedPath(), path)
		before, same := strings.CutSuffix(next.EscapedPath(), rest)
		if !below || !same {
			return nil
		}
		path = before
	}
	there := &url.URL{Scheme: next.Scheme, Host: next.Host, RawPath: path}
	var err error
	if there.Path, err = url.PathUnescape(path); err != nil {
		return nil
	}
	return there
}

func secretSources(req plugin.Request, input string) string {
	sf := req.Surface()
	profile := req.Profile()
	switch {
	case profile == "":
		return "$" + plugin.LocalEnvVar("openstack.overview", input) + " or " + sf.SettingName(input) +
			", or mapped from the store in a profile's secrets:"
	case strings.Contains(profile, "/"):
		return sf.SettingName(input) + ", or mapped from the store in profile " + profile + "'s secrets:"
	}
	return "$" + plugin.ProfileEnvVar(profile, input) + " or " + sf.SettingName(input) +
		", or mapped from the store in profile " + profile + "'s secrets:"
}

// reached names the server u is on. Only Keystone is at the end of a profile's
// forward: a service is dialled at the address the catalog gives, and saying it
// was reached through the forward sent a reader to the wrong server.
func (s *session) reached(u *url.URL) string {
	if s.req.Tunnel() != plugin.TunnelNone && !s.isKeystone(u) {
		return u.Host
	}
	return s.req.Reached(u.Host)
}

// apiMessage is the message an OpenStack service puts in an error's body —
// every service wraps it differently, so the first "message" found at the top
// level or one object down — or the body itself, clipped.
func apiMessage(body []byte) string {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err == nil {
		var direct struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &direct) == nil && direct.Message != "" {
			return format.Clip(direct.Message, 300)
		}
		for _, raw := range envelope {
			var inner struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(raw, &inner) == nil && inner.Message != "" {
				return format.Clip(inner.Message, 300)
			}
		}
	}
	if text := strings.TrimSpace(string(body)); text != "" {
		return format.Clip(text, 300)
	}
	return "no detail given"
}
