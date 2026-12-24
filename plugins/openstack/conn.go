package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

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
	project, projectID string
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
		missing := view.Errorf("openstack.url.missing", "no Keystone address").
			WithHint(req.Surface().SettingName("url") + " — the OS_AUTH_URL of the cloud's openrc, ending in /v3").
			WithInput("url")
		if !partlyConfigured(req) {
			missing = missing.WithAbsent("No cloud configured — its Keystone url in the config fills this tile in.")
		}
		return nil, missing
	}
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr.WithHint(verr.Hint + "; a cloud's openrc states Keystone's as OS_AUTH_URL")
	}
	if !strings.HasSuffix(target.Path, "/v3") {
		target = target.JoinPath("v3")
	}
	return target, nil
}

// partlyConfigured is whether somebody has stated something of a cloud beside its address:
// whom to be there, or where in it to look. What has a default says nothing of the kind.
func partlyConfigured(req plugin.Request) bool {
	if req.Profile() != "" {
		return true
	}
	for _, setting := range []string{"application-credential-id", "username", "project", "region"} {
		if strings.TrimSpace(req.String(setting)) != "" {
			return true
		}
	}
	return false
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
	return &session{req: req, base: base, keystone: keystone, services: services,
		region: strings.TrimSpace(req.String("region"))}, nil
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
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"project"`
			Catalog []catalogEntry `json:"catalog"`
		} `json:"token"`
	}
	h, verr := s.call(ctx, http.MethodPost, s.base.String()+"/auth/tokens", "", body, &issued, s.classifyAuth)
	if verr != nil {
		return nil, verr
	}
	s.token = h.Get("X-Subject-Token")
	if s.token == "" {
		return nil, view.Errorf("openstack.token.empty", "%s issued no token", s.reached(s.base)).
			WithHint("the answer had the shape of a token response without X-Subject-Token")
	}
	s.project, s.projectID, s.catalog = issued.Token.Project.Name, issued.Token.Project.ID, issued.Token.Catalog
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

// endpoint is the catalog's entry for one service type, in the region and
// interface asked for. The catalog is what the Keystone the operator named
// answered, so its addresses are that cloud's own, and the token goes to them
// as every OpenStack client sends it.
func (s *session) endpoint(types ...string) (endpoint, *view.Error) {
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
					ep.URL = strings.TrimRight(ep.URL, "/")
					return ep, nil
				}
			}
		}
	}
	verr := view.Errorf("openstack.service.missing", "the catalog has no %s %s endpoint", want, types[0])
	if len(regions) > 0 {
		return endpoint{}, verr.WithHint("it has one in " + strings.Join(regions, ", ") + "; " +
			s.req.Surface().SettingName("region") + " names the region").WithInput("region")
	}
	return endpoint{}, verr.WithHint("this cloud does not offer " + types[0] + " to this project, or " +
		s.req.Surface().SettingName("interface") + " names an interface it does not publish")
}

// regionOf is the region the service of one of types is asked in, which is the
// catalog's first where the settings name none, and "" where it has no such service.
func (s *session) regionOf(types []string) string {
	ep, _ := s.endpoint(types...)
	return ep.Region
}

// address is where path is on the service of one of types. An address of the
// catalog's that nothing can call is said to be that service's and not quoted:
// what a server wrote there, a credential among it, is not for a refusal to
// print.
func (s *session) address(types []string, path string) (string, *view.Error) {
	at, verr := s.endpoint(types...)
	if verr != nil {
		return "", verr
	}
	if u, err := url.Parse(at.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", view.Errorf("openstack.endpoint.invalid", "the catalog's address for %s is not an http:// or https:// URL", types[0]).
			WithHint(s.listed())
	}
	return at.URL + "/" + strings.TrimLeft(path, "/"), nil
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
	_, verr = s.call(ctx, http.MethodGet, u, microversion(types), nil, out, s.classifyStatus)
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
	_, verr = s.call(ctx, http.MethodPost, u, microversion(types), payload, out, s.classifyWrite)
	return verr
}

// microversion is the version of its API the service of types is asked for, and
// nothing for one asked for none.
//
// 2.47 is the microversion that puts the flavor's name in a server's own
// record, which saves a flavor lookup per row; every Nova since Pike has it.
// It is said to Nova alone: Cinder refuses a request whose header names a
// version of another service and none of its own, so one header for every
// service is a cloud whose volumes cannot be read at all.
func microversion(types []string) string {
	if slices.Equal(types, computeTypes) {
		return "compute 2.47"
	}
	return ""
}

func (s *session) call(ctx context.Context, method, u, microversion string, body []byte, out any,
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
	if microversion != "" {
		httpReq.Header.Set("OpenStack-API-Version", microversion)
	}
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
	// A TLS port's answer to a call in the clear, and a proxy's to one it did not
	// carry: neither is Keystone's.
	if verr := service.AnswerRefusal(s.req, code, body); verr != nil {
		return verr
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

// refused words a call that ended before an answer came back: as service does
// for Keystone, with what service cannot know added, and in this plugin's own
// words for another service (unanswered).
func (s *session) refused(u *url.URL, err error) *view.Error {
	// A service at Keystone's own address is on that server, and what fails
	// there is said as Keystone's. Not where a redirect leads: Keystone answered
	// at url and issued the token, so url is right, and the catalog's address
	// is the one that is not.
	var moved *plugin.RedirectRefusal
	if !s.isKeystone(u) || s.token != "" && errors.As(err, &moved) {
		return s.unanswered(u, err)
	}
	sf := s.req.Surface()
	verr := service.Refusal(s.req, err)
	if verr == nil {
		// The reason alone: Go puts the address of the request before it, which a
		// redirect within the server may have signed.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return view.Errorf("openstack.conn.failed", "could not reach %s: %v", s.reached(u), err).
			WithHint(sf.SettingsHint("openstack.overview"))
	}
	switch {
	// Service names url and offers no address for it when the redirect does not
	// say where Keystone is, as one to a page that signs somebody in does not.
	// Where a cloud states that address is OpenStack's own to say.
	case errors.As(err, &moved) && strings.Contains(verr.Hint, sf.SettingName("url")) && !strings.Contains(verr.Hint, moved.To.String()):
		return verr.WithHint(verr.Hint + "; " + sf.SettingName("url") + " is Keystone's v3 address, the OS_AUTH_URL of the cloud's openrc")
	// Service refuses ca-file beside an http:// url, and so sends every reader to
	// this machine's own trust store for a proxy's CA. Here ca-file stands in for
	// that store on the way to such a url (prepare), and a CA added to the store
	// changes nothing.
	case plugin.AtProxy(err) && plugin.CertUntrusted(err) && strings.TrimSpace(s.req.String("ca-file")) != "":
		return verr.WithHint("the CA that issued it belongs in " + sf.SettingName("ca-file") + ", which is what the proxy is checked " +
			"against in place of this machine's own trust store; and NO_PROXY naming " + s.base.Hostname() +
			" reaches Keystone without the proxy")
	}
	return verr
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
// level or one object down — or the body itself, on one line and clipped.
func apiMessage(body []byte) string {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(body, &envelope); err == nil {
		var direct struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(body, &direct) == nil && direct.Message != "" {
			return format.Clip(oneLine(direct.Message), 300)
		}
		for _, raw := range envelope {
			var inner struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(raw, &inner) == nil && inner.Message != "" {
				return format.Clip(oneLine(inner.Message), 300)
			}
		}
	}
	if text := oneLine(string(body)); text != "" {
		return format.Clip(text, 300)
	}
	return "no detail given"
}

// oneLine is what a service wrote as one line of text: a break in it would give
// a cell a second row, and a control character is no part of what it says.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}
