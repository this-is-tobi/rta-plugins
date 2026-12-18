package main

import (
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
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// connFields are where the API is and what it is read with. All Local: the
// host a call reaches and the token it carries are the operator's to choose,
// never a remote caller's — an agent naming url would be choosing where the
// token goes.
func connFields() []plugin.Field {
	return []plugin.Field{
		{Name: "url", Type: plugin.String, Default: "https://gitlab.com/api/v4", Config: "url",
			Local: true, Endpoint: plugin.EndpointURL,
			Help: "the REST API's base URL — https://<host>/api/v4 for a self-managed instance"},
		{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "a token with the read_api scope, or api to retry and cancel; without one, public projects only"},
		{Name: "ca-file", Type: plugin.String, Default: "", Config: "ca-file",
			Local: true, Help: "PEM bundle of the CA to verify the server against, in place of this machine's own trust store"},
	}
}

const requestTimeout = 30 * time.Second

// maxResponseBytes bounds one answer. A page of a hundred merge requests is a
// few hundred kilobytes; a server streaming without end is not a page.
var maxResponseBytes int64 = 16 << 20

type session struct {
	req   plugin.Request
	base  string
	http  *http.Client
	token string
}

func connect(req plugin.Request) (*session, *view.Error) {
	base := strings.TrimRight(req.String("url"), "/")
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, view.Errorf("gitlab.url.invalid", "%q is not an API base URL", req.String("url")).
			WithHint("https://gitlab.com/api/v4, or https://<host>/api/v4 for a self-managed instance").
			WithInput("url")
	}
	client, verr := httpClient(req)
	if verr != nil {
		return nil, verr
	}
	return &session{req: req, base: base, http: client, token: req.String("token")}, nil
}

func withSession(ctx context.Context, req plugin.Request,
	fn func(context.Context, *session) (view.View, error)) (view.View, error) {
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	return fn(ctx, s)
}

// project is the API path of the project input. GitLab addresses a project
// by its full path with every slash encoded, as one segment: a group nests
// to any depth, so the path is a name and not a route. Empty and dot
// segments are refused rather than encoded, since they name no project.
func (s *session) project() (string, *view.Error) {
	p := strings.Trim(strings.TrimSpace(s.req.String("project")), "/")
	if p == "" {
		return "", view.Errorf("gitlab.project.missing", "no project named").
			WithHint(s.req.Surface().InputName("project") + " group/name, or `project:` under this plugin's section in rta's config; " +
				"a read run inside a clone of a project on this instance reads that one, and a write names its own").
			WithInput("project")
	}
	return projectPath(p, "project")
}

// projectPath is the API path of the project whose full path is p, refused
// unless p is one; input is the input p was given as, which the refusal names.
func projectPath(p, input string) (string, *view.Error) {
	parts := strings.Split(p, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", view.Errorf("gitlab.project.invalid", "%q is not a project's path", p).
				WithHint("the part of the project's address after the host, such as group/subgroup/name").
				WithInput(input)
		}
	}
	if len(parts) < 2 {
		return "", view.Errorf("gitlab.project.invalid", "%q names no group", p).
			WithHint("a project's full path starts with its group or user: group/name").
			WithInput(input)
	}
	return "projects/" + encodePath(p), nil
}

// encodePath is a full path as one URL segment, %2F between its parts.
func encodePath(p string) string { return strings.ReplaceAll(url.PathEscape(p), "/", "%2F") }

// page is one GET, and whether the answer says a next page exists — the
// difference between "that is all of them" and "there are more" that a count
// alone cannot tell. X-Next-Page is set on offset pagination, the Link header
// on keyset pagination; either is a next page.
func (s *session) page(ctx context.Context, path string, query url.Values, out any) (bool, *view.Error) {
	resp, verr := s.do(ctx, http.MethodGet, path, query, out)
	if verr != nil {
		return false, verr
	}
	return resp.Get("X-Next-Page") != "" || strings.Contains(resp.Get("Link"), `rel="next"`), nil
}

func (s *session) get(ctx context.Context, path string, query url.Values, out any) *view.Error {
	_, verr := s.do(ctx, http.MethodGet, path, query, out)
	return verr
}

// post is a write with no body, which is every one this plugin makes: the
// path says what to act on, and nothing an agent wrote travels with it.
func (s *session) post(ctx context.Context, path string, out any) *view.Error {
	_, verr := s.do(ctx, http.MethodPost, path, nil, out)
	return verr
}

func (s *session) do(ctx context.Context, method, path string, query url.Values, out any) (http.Header, *view.Error) {
	return s.send(ctx, method, s.base+"/"+path, query, out)
}

// graphqlURL is the instance's GraphQL API, beside the REST API the url input
// names: https://<host>/api/v4 has it at https://<host>/api/graphql, under
// any relative root the host serves GitLab at. A base that does not end in
// /api/v4 says nothing of where it is, and is not guessed at.
func (s *session) graphqlURL() (string, bool) {
	root, ok := strings.CutSuffix(s.base, "/api/v4")
	if !ok {
		return "", false
	}
	return root + "/api/graphql", true
}

// graphql asks the GraphQL API one query, by GET: GitLab refuses a mutation
// sent that way, so a read cannot turn into a write whatever the query says,
// and no body travels with it, as with every request this plugin makes. out
// receives the answer's data. An answer carrying errors is a failure, its
// first message the error's: an instance that does not know a field or an
// argument refuses the whole query rather than answering part of it.
func (s *session) graphql(ctx context.Context, query string, variables map[string]any, out any) *view.Error {
	endpoint, ok := s.graphqlURL()
	if !ok {
		return view.Errorf("gitlab.graphql.unplaced", "%s does not end in /api/v4, beside which the GraphQL API answers",
			s.reached())
	}
	vars, err := json.Marshal(variables)
	if err != nil {
		return view.Errorf("gitlab.graphql.failed", "%v", err)
	}
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	q := url.Values{"query": {query}, "variables": {string(vars)}}
	if _, verr := s.send(ctx, http.MethodGet, endpoint, q, &answer); verr != nil {
		return verr
	}
	if len(answer.Errors) > 0 {
		return view.Errorf("gitlab.graphql.failed", "%s", format.Clip(answer.Errors[0].Message, 300))
	}
	if err := json.Unmarshal(answer.Data, out); err != nil {
		return view.Errorf("gitlab.response.malformed", "%s did not answer with the JSON expected", s.reached())
	}
	return nil
}

// send is one request to u, the query given, its JSON answer decoded into out.
func (s *session) send(ctx context.Context, method, u string, query url.Values, out any) (http.Header, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, view.Errorf("gitlab.url.invalid", "%v", err).WithInput("url")
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "rta-plugin-gitlab/"+version)
	if s.token != "" {
		httpReq.Header.Set("PRIVATE-TOKEN", s.token)
	}
	resp, err := s.http.Do(httpReq)
	if err != nil {
		return nil, s.classifyTransport(err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.classifyTransport(err)
	}
	if resp.StatusCode >= 300 {
		return nil, s.classifyStatus(resp, payload)
	}
	if out != nil && len(payload) > 0 {
		if err := json.Unmarshal(payload, out); err != nil {
			return nil, view.Errorf("gitlab.response.malformed", "%s did not answer with the JSON expected", s.reached()).
				WithHint(s.req.Surface().SettingName("url") + " is the REST API's base, the instance's address " +
					"followed by /api/v4 — not the web address alone")
		}
	}
	return resp.Header, nil
}

// sameHost follows a redirect only where the token already goes: one to any
// other host would carry the PRIVATE-TOKEN header, which Go's client does not
// strip as it does Authorization, to an address nobody chose.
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
		return nil, view.Errorf("gitlab.tls.ca.unreadable", "%v", err).
			WithHint(sf.SettingName("ca-file") + " is a path on this machine, read by rta rather than by the server").
			WithInput(plugin.PathInput("ca-file", err))
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, view.Errorf("gitlab.tls.ca.invalid", "%s holds no PEM certificate", ca).
			WithHint(sf.SettingName("ca-file") + " wants a PEM certificate — the CA's — and a private key or a " +
				"DER-encoded certificate is not one").
			WithInput("ca-file")
	}
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
	return &http.Client{Transport: t, CheckRedirect: sameHost}, nil
}

func (s *session) classifyStatus(resp *http.Response, body []byte) *view.Error {
	detail := apiMessage(body)
	sf := s.req.Surface()
	if resp.Request.Method != http.MethodGet {
		switch resp.StatusCode {
		case http.StatusForbidden, http.StatusBadRequest, http.StatusConflict:
			return view.Errorf("gitlab.refused", "GitLab refused it: %s", detail).
				WithHint("the token needs the api scope, and its user at least the Developer role on the project; " +
					"GitLab also refuses to retry a job that cannot be, or to cancel one that has finished")
		}
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		reset := "later"
		if n, err := strconv.ParseInt(resp.Header.Get("RateLimit-Reset"), 10, 64); err == nil {
			reset = "at " + time.Unix(n, 0).UTC().Format(time.RFC3339)
		}
		return view.Errorf("gitlab.rate.limited", "%s is over the instance's rate limit", s.who()).
			WithHint("requests are accepted again " + reset)
	case http.StatusUnauthorized:
		if s.token == "" {
			return s.tokenRequired()
		}
		return view.Errorf("gitlab.auth.failed", "%s refused the token: %s", s.reached(), detail).
			WithHint("the token has expired, been revoked, or lacks the read_api scope; it is read from " + tokenSources(s.req)).
			WithInput("token")
	case http.StatusForbidden:
		return view.Errorf("gitlab.denied", "the token may not read this: %s", detail).
			WithHint("the token needs the read_api scope, and its user at least the Reporter role on the project " +
				"for its merge requests and pipelines")
	case http.StatusNotFound:
		verr := view.Errorf("gitlab.notfound", "%s has nothing at %s", s.reached(), resp.Request.URL.EscapedPath())
		if s.token == "" {
			return verr.WithHint("a private project answers 404 to a call without a token: " + tokenSources(s.req))
		}
		return verr.WithHint("check " + sf.InputName("project") + "; a private project the token cannot read also answers 404")
	}
	return view.Errorf("gitlab.request.failed", "%s returned %d: %s", s.reached(), resp.StatusCode, detail).
		WithHint(sf.SettingsHint("gitlab.overview"))
}

func (s *session) classifyTransport(err error) *view.Error {
	sf := s.req.Surface()
	var redirect redirectRefused
	if errors.As(err, &redirect) {
		return view.Errorf("gitlab.redirect.refused", "%s answered with %s", s.reached(), redirect.Error()).
			WithHint("a redirect would carry the token to wherever it points: " + sf.SettingName("url") +
				" is the address the API itself answers on")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return view.Errorf("gitlab.timeout", "%s did not answer in time", s.base).
			WithHint("a firewall that drops rather than refuses looks exactly like this")
	}
	var dnsErr *stdnet.DNSError
	if errors.As(err, &dnsErr) {
		return view.Errorf("gitlab.host.unknown", "no address for %q", s.host()).WithHint(sf.DNSHint(s.host()))
	}
	if plugin.CertUntrusted(err) {
		return view.Errorf("gitlab.tls.untrusted", "%s presented a certificate nothing here trusts", s.reached()).
			WithHint("a server behind an internal CA wants that CA rather than verification turned off: " + sf.CAHint("ca-file"))
	}
	if plugin.DialRefused(err) {
		return view.Errorf("gitlab.conn.refused", "nothing is listening on %s", s.base).
			WithHint("is " + sf.SettingName("url") + " right?")
	}
	return view.Errorf("gitlab.conn.failed", "could not reach %s: %v", s.base, err).
		WithHint(sf.SettingsHint("gitlab.overview"))
}

// tokenRequired is the refusal of a read GitLab answers only to a caller with
// a token, asked without one: what a 401 means here, and what a read known to
// need one says without asking.
func (s *session) tokenRequired() *view.Error {
	return view.Errorf("gitlab.token.required", "%s answers this only to a caller with a token", s.reached()).
		WithHint("it is read from " + tokenSources(s.req)).WithInput("token")
}

// tokenSources says where the token is read from, in the words of the
// surface that will act on it.
func tokenSources(req plugin.Request) string {
	sf := req.Surface()
	profile := req.Profile()
	switch {
	case profile == "":
		return "$" + plugin.LocalEnvVar("gitlab.overview", "token") + " or " + sf.SettingName("token") +
			", or mapped from the store in a profile's secrets:"
	case strings.Contains(profile, "/"):
		return sf.SettingName("token") + ", or mapped from the store in profile " + profile + "'s secrets:"
	}
	return "$" + plugin.ProfileEnvVar(profile, "token") + " or " + sf.SettingName("token") +
		", or mapped from the store in profile " + profile + "'s secrets:"
}

func (s *session) reached() string { return s.req.Reached(s.base) }

func (s *session) who() string {
	if s.token == "" {
		return "this address"
	}
	return "the token"
}

func (s *session) host() string {
	parsed, err := url.Parse(s.base)
	if err != nil {
		return s.base
	}
	return parsed.Hostname()
}

// apiMessage is the message GitLab puts in an error's JSON body, or the body
// itself, clipped.
func apiMessage(body []byte) string {
	var envelope struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Message != "" {
		return format.Clip(envelope.Message, 300)
	}
	if text := strings.TrimSpace(string(body)); text != "" {
		return format.Clip(text, 300)
	}
	return "no detail given"
}
