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

// connFields are which cloud, which project, and what to authenticate with.
// All Local: the Keystone a call authenticates against and the credentials it
// sends are the operator's to choose, never a remote caller's.
func connFields() []plugin.Field {
	local := func(name, def, help string) plugin.Field {
		return plugin.Field{Name: name, Type: plugin.String, Default: def, Config: name, Local: true, Help: help}
	}
	authURL := local("auth-url", "", "Keystone's v3 address, such as https://keystone.example.com:5000/v3")
	authURL.Endpoint = plugin.EndpointURL
	return []plugin.Field{
		authURL,
		local("region", "", "the region whose endpoints to use — the catalog's first when omitted"),
		local("interface", "public", "which endpoint of each service to call: public, internal or admin"),
		local("application-credential-id", "", "an application credential's id; the recommended way in"),
		{Name: "application-credential-secret", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "that application credential's secret"},
		local("username", "", "a user to authenticate as, when no application credential is set"),
		{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true, Help: "that user's password"},
		local("user-domain", "Default", "the domain the user is in"),
		local("project", "", "the project to scope the token to, by name, with a password"),
		local("project-domain", "Default", "the domain the project is in"),
		local("ca-file", "", "PEM bundle of the CA to verify the cloud against, in place of this machine's own trust store"),
	}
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
	req     plugin.Request
	authURL string
	http    *http.Client
	token   string
	project string
	region  string
	catalog []catalogEntry
}

func withSession(ctx context.Context, req plugin.Request,
	fn func(context.Context, *session) (view.View, error)) (view.View, error) {
	s, verr := connect(ctx, req)
	if verr != nil {
		return nil, verr
	}
	return fn(ctx, s)
}

// keystoneURL is the auth-url input checked and ending in /v3, without a
// connection — which is also all a dry run may do.
func keystoneURL(req plugin.Request) (string, *view.Error) {
	base := strings.TrimRight(strings.TrimSpace(req.String("auth-url")), "/")
	if base == "" {
		return "", view.Errorf("openstack.auth.url.missing", "no Keystone address").
			WithHint(req.Surface().SettingName("auth-url") + " — the OS_AUTH_URL of the cloud's openrc, ending in /v3").
			WithInput("auth-url")
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", view.Errorf("openstack.auth.url.invalid", "%q is not a Keystone address", base).
			WithHint("http(s)://host[:port]/v3").WithInput("auth-url")
	}
	if !strings.HasSuffix(base, "/v3") {
		base += "/v3"
	}
	return base, nil
}

func connect(ctx context.Context, req plugin.Request) (*session, *view.Error) {
	sf := req.Surface()
	base, verr := keystoneURL(req)
	if verr != nil {
		return nil, verr
	}
	client, verr := httpClient(req)
	if verr != nil {
		return nil, verr
	}
	s := &session{req: req, authURL: base, http: client, region: strings.TrimSpace(req.String("region"))}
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
	h, verr := s.call(ctx, http.MethodPost, base+"/auth/tokens", body, &issued, s.classifyAuth)
	if verr != nil {
		return nil, verr
	}
	s.token = h.Get("X-Subject-Token")
	if s.token == "" {
		return nil, view.Errorf("openstack.token.empty", "%s issued no token", s.reached(base)).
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

// get reads path from the service of one of types.
func (s *session) get(ctx context.Context, types []string, path string, query url.Values, out any) *view.Error {
	base, verr := s.endpoint(types...)
	if verr != nil {
		return verr
	}
	u := base + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	_, verr = s.call(ctx, http.MethodGet, u, nil, out, s.classifyStatus)
	return verr
}

// post sends one write to a service the catalog names, its body built by the
// capability from its declared inputs.
func (s *session) post(ctx context.Context, types []string, path string, body any, out any) *view.Error {
	base, verr := s.endpoint(types...)
	if verr != nil {
		return verr
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return view.Errorf("openstack.request.invalid", "%v", err)
	}
	_, verr = s.call(ctx, http.MethodPost, base+"/"+strings.TrimLeft(path, "/"), payload, out, s.classifyWrite)
	return verr
}

func (s *session) call(ctx context.Context, method, u string, body []byte, out any,
	classify func(string, int, []byte) *view.Error) (http.Header, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, u, r)
	if err != nil {
		return nil, view.Errorf("openstack.url.invalid", "%v", err)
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
	resp, err := s.http.Do(httpReq)
	if err != nil {
		return nil, s.classifyTransport(u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.classifyTransport(u, err)
	}
	if resp.StatusCode >= 300 {
		return nil, classify(u, resp.StatusCode, payload)
	}
	if out != nil && len(payload) > 0 {
		if err := json.Unmarshal(payload, out); err != nil {
			return nil, view.Errorf("openstack.response.malformed", "%s did not answer with the JSON expected", s.reached(u)).
				WithHint(s.req.Surface().SettingName("auth-url") + " is Keystone's v3 address, the OS_AUTH_URL of the cloud's openrc")
		}
	}
	return resp.Header, nil
}

// sameHost follows a redirect only where the token already goes: X-Auth-Token
// is a custom header, which Go's client carries to any host a redirect names.
func sameHost(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("stopped after 5 redirects")
	}
	if req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
		return redirectRefused{to: req.URL.Redacted()}
	}
	return nil
}

type redirectRefused struct{ to string }

func (e redirectRefused) Error() string {
	return "a redirect to another host (" + e.to + ") is not followed"
}

func httpClient(req plugin.Request) (*http.Client, *view.Error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = http.ProxyFromEnvironment
	ca := plugin.ExpandHome(req.String("ca-file"))
	if ca == "" {
		return &http.Client{Transport: t, CheckRedirect: sameHost}, nil
	}
	sf := req.Surface()
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, view.Errorf("openstack.tls.ca.unreadable", "%v", err).
			WithHint(sf.SettingName("ca-file") + " is a path on this machine, read by rta rather than by the cloud").
			WithInput(plugin.PathInput("ca-file", err))
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, view.Errorf("openstack.tls.ca.invalid", "%s holds no PEM certificate", ca).
			WithHint(sf.SettingName("ca-file") + " wants a PEM certificate — the CA's — and a private key or a " +
				"DER-encoded certificate is not one").
			WithInput("ca-file")
	}
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
	return &http.Client{Transport: t, CheckRedirect: sameHost}, nil
}

func (s *session) classifyAuth(u string, code int, body []byte) *view.Error {
	sf := s.req.Surface()
	detail := apiMessage(body)
	switch code {
	case http.StatusUnauthorized:
		return view.Errorf("openstack.auth.failed", "%s refused the credentials: %s", s.reached(u), detail).
			WithHint("an application credential is refused once it expires or its user loses the project's role; " +
				"a password, also when " + sf.SettingName("user-domain") + " is not the user's domain")
	case http.StatusNotFound:
		return view.Errorf("openstack.auth.url.wrong", "%s has no token endpoint", s.reached(u)).
			WithHint(sf.SettingName("auth-url") + " is Keystone's v3 address, the OS_AUTH_URL of the cloud's openrc").
			WithInput("auth-url")
	}
	return view.Errorf("openstack.auth.request.failed", "%s returned %d: %s", s.reached(u), code, detail).
		WithHint(sf.SettingsHint("openstack.overview"))
}

func (s *session) classifyStatus(u string, code int, body []byte) *view.Error {
	detail := apiMessage(body)
	switch code {
	case http.StatusUnauthorized:
		return view.Errorf("openstack.token.refused", "%s refused the token Keystone just issued", s.reached(u)).
			WithHint("a clock far off the cloud's makes a fresh token look expired")
	case http.StatusForbidden:
		return view.Errorf("openstack.denied", "the credentials may not read this: %s", detail).
			WithHint("the reader role on the project is enough for everything this plugin reads")
	case http.StatusNotFound:
		return view.Errorf("openstack.notfound", "%s has nothing at %s", s.reached(u), u)
	}
	return view.Errorf("openstack.request.failed", "%s returned %d: %s", s.reached(u), code, detail).
		WithHint(s.req.Surface().SettingsHint("openstack.overview"))
}

// classifyWrite is classifyStatus for a write, whose refusals mean something
// else: a 403 is a role short of member, and a 409 is a server or volume whose
// state does not allow the act — Nova's own message says which.
func (s *session) classifyWrite(u string, code int, body []byte) *view.Error {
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

func (s *session) classifyTransport(u string, err error) *view.Error {
	sf := s.req.Surface()
	var redirect redirectRefused
	if errors.As(err, &redirect) {
		return view.Errorf("openstack.redirect.refused", "%s answered with %s", s.reached(u), redirect.Error()).
			WithHint("a redirect would carry the token to wherever it points")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return view.Errorf("openstack.timeout", "%s did not answer in time", host(u)).
			WithHint("a firewall that drops rather than refuses looks exactly like this")
	}
	var dnsErr *stdnet.DNSError
	if errors.As(err, &dnsErr) {
		return view.Errorf("openstack.host.unknown", "no address for %q", host(u)).WithHint(sf.DNSHint(host(u)))
	}
	if plugin.CertUntrusted(err) {
		return view.Errorf("openstack.tls.untrusted", "%s presented a certificate nothing here trusts", s.reached(u)).
			WithHint("a cloud behind an internal CA wants that CA rather than verification turned off: " + sf.CAHint("ca-file"))
	}
	if plugin.DialRefused(err) {
		return view.Errorf("openstack.conn.refused", "nothing is listening on %s", host(u)).
			WithHint("for Keystone, is " + sf.SettingName("auth-url") + " right? For any other service, its address " +
				"comes from the catalog, and " + sf.SettingName("interface") + " may name one this machine cannot reach")
	}
	return view.Errorf("openstack.conn.failed", "could not reach %s: %v", host(u), err).
		WithHint(sf.SettingsHint("openstack.overview"))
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

func (s *session) reached(u string) string { return s.req.Reached(host(u)) }

func host(u string) string {
	parsed, err := url.Parse(u)
	if err != nil {
		return u
	}
	return parsed.Host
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
