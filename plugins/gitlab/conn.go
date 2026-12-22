package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to GitLab's REST API: its settings, the client a
// call goes through and the words for a call that never got an answer are the
// SDK's. What is left here is GitLab's own: where an instance behind a forward
// has its API (apiBase), and what an answer it did give means.
var service = plugin.Service{
	Namespace: "gitlab",
	Product:   "GitLab",
	Reach:     plugin.EndpointURL,
	Switch:    plugin.TLSByScheme,
	Default:   "https://gitlab.com/api/v4",
}

// connFields are where the API is and what it is read with. All Local: the
// host a call reaches and the token it carries are the operator's to choose,
// never a remote caller's — an agent naming url would be choosing where the
// token goes.
func connFields() []plugin.Field {
	fields := service.Fields()
	for i := range fields {
		switch fields[i].Name {
		case "url":
			fields[i].Help += " — the REST API's base, https://<host>/api/v4 for a self-managed instance"
		case "ca-file":
			fields[i].Help += ", or an https:// proxy on the way to an http:// one"
			// The rta this module pins writes the plugin's reference page as a
			// built-in's, and refuses there a setting declared as a file a
			// profile reads for each call. The path is read all the same.
			fields[i].File = plugin.FileNone
		}
	}
	return append(fields, plugin.Field{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
		Help: "a token with the read_api scope, or api to retry and cancel; without one, public projects only"})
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
	base, verr := apiBase(req)
	if verr != nil {
		return nil, verr
	}
	// Service refuses ca-file beside an http:// url, whose server is asked for no
	// certificate. An https:// proxy on the way there presents one all the same,
	// the only one such a call meets, and ca-file is what vouches for it.
	toAPI, proxied := req, throughTLSProxy(base)
	if proxied {
		toAPI = req.With(map[string]any{"ca-file": ""})
	}
	client, verr := service.HTTPClient(toAPI)
	if verr != nil {
		return nil, verr
	}
	if proxied {
		roots, verr := plugin.CAPool(req, service.Namespace, "ca-file")
		if verr != nil {
			return nil, verr
		}
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = proxyFromEnvironment
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
		client.Transport = t
	}
	s := &session{req: req, base: base, http: client, token: req.String("token")}
	client.CheckRedirect = s.checkRedirect
	return s, nil
}

// proxyFromEnvironment is the proxy a call goes through, as HTTP_PROXY,
// HTTPS_PROXY and NO_PROXY say. A variable so a test can stand in for
// net/http's, which reads the environment once per process.
var proxyFromEnvironment = http.ProxyFromEnvironment

// throughTLSProxy reports whether a call to an http:// base goes to an https://
// proxy first.
func throughTLSProxy(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" {
		return false
	}
	proxy, err := proxyFromEnvironment(&http.Request{URL: u})
	return err == nil && proxy != nil && proxy.Scheme == "https"
}

// apiBase is where the REST API answers: url as the operator wrote it, and
// through a forward the API's own path as well. The host fills url with the
// forward's end, 127.0.0.1 and a port, so a path written there is gone with
// the rest of it, and an instance asked at its root answers with its web
// pages. GitLab has the API at /api/v4.
func apiBase(req plugin.Request) (string, *view.Error) {
	target, verr := service.Target(req)
	if verr != nil {
		return "", unusableURL(req, verr)
	}
	if req.Tunnel() != plugin.TunnelNone && target.Path == "" {
		target.Path = "/api/v4"
	}
	return target.String(), nil
}

// unusableURL is service's refusal of the url setting without the value, which
// service quotes. A url is refused for the credential somebody typed into it as
// much as for its form, as a user, in a query, or beside a port that does not
// parse, and a refusal is printed and recorded.
func unusableURL(req plugin.Request, verr *view.Error) *view.Error {
	what := "is not a GitLab URL"
	u, err := url.Parse(strings.TrimSpace(req.String("url")))
	if err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
		what = "carries a query or a fragment"
		if u.User != nil {
			what = "holds a user or a password"
		}
	}
	return view.Errorf(verr.Code, "%s %s", req.Surface().SettingName("url"), what).
		WithHint(verr.Hint + "; a self-managed instance has its API at https://<host>/api/v4").WithInput("url")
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
		return nil, s.refused(err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.refused(err)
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

// checkRedirect follows what service does, a redirect to where the token was
// going, and gives the refusal of any other the url to set instead. Service
// keeps the scheme and the host of where one leads, and the API is at a path
// below them: typed without it, or with the path it had before, the url reached
// a server with nothing to read.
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
		"where the API is now: " + s.req.Surface().SettingName("url") + " is the REST API's base, https://<host>/api/v4 " +
		"for a self-managed instance")
}

// movedTo is the API's base at the other end of a redirect from asked to next
// that sends the API itself on: what stands there before the request's own
// path, or the base as it is when no path changed, the GraphQL API's beside it
// included. Nil for one that leads to anything else, whose path can hold a
// token and is no url's.
func (s *session) movedTo(asked, next *url.URL) *url.URL {
	base, err := url.Parse(s.base)
	if err != nil {
		return nil
	}
	path := base.EscapedPath()
	if next.Path != asked.Path {
		rest, below := strings.CutPrefix(asked.EscapedPath(), path)
		before, same := strings.CutSuffix(next.EscapedPath(), rest)
		if !below || !same {
			return nil
		}
		path = before
	}
	there := &url.URL{Scheme: next.Scheme, Host: next.Host, RawPath: path}
	if there.Path, err = url.PathUnescape(path); err != nil {
		return nil
	}
	return there
}

func (s *session) classifyStatus(resp *http.Response, body []byte) *view.Error {
	// A server that speaks only TLS says so to a call in the clear, most of them
	// in a 400: a failure to connect, which service words, and no answer of the
	// API's.
	if said := errors.New(string(body)); resp.StatusCode == http.StatusBadRequest && plugin.TLSExpected(said) {
		if verr := service.Refusal(s.req, said); verr != nil {
			return verr
		}
	}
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

// refused words a call to GitLab that ended before an answer came back.
func (s *session) refused(err error) *view.Error {
	if verr := s.proxyUnverified(err); verr != nil {
		return verr
	}
	// Go's error for it has no type, and quotes the address whole, with the
	// credential or the signature it holds.
	if strings.Contains(err.Error(), "failed to parse Location header") {
		return view.Errorf("gitlab.redirect.refused", "%s answered with a redirect to an address that does not parse", s.reached()).
			WithHint("the server, or a proxy in front of it, sends that address, and it is theirs to fix")
	}
	verr := service.Refusal(s.req, err)
	if verr == nil {
		// The reason alone: Go puts the address of the request before it, which a
		// redirect within the instance may have signed.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return view.Errorf("gitlab.conn.failed", "could not reach %s: %v", s.base, err).
			WithHint(s.req.Surface().SettingsHint("gitlab.overview"))
	}
	// Service names no input for a name that did not resolve. It is url's to
	// correct when the resolver answered that url's own host does not exist:
	// through a proxy the name asked about is the proxy's, and a resolver that
	// failed says nothing of the name.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound && strings.EqualFold(dnsErr.Name, plugin.HostOf(s.base)) {
		return verr.WithInput("url")
	}
	return verr
}

// proxyUnverified is the refusal of an https:// proxy whose certificate does
// not verify, or nil for any other failure.
//
// **Asked before service, which says every certificate is GitLab's**, and hands
// it to the host to be kept as such. What is trusted for GitLab is what the
// proxy is checked against too, so a proxy kept in its place would verify, and
// then answer as GitLab and be sent the token.
func (s *session) proxyUnverified(err error) *view.Error {
	var opErr *net.OpError
	var verifyErr *tls.CertificateVerificationError
	if !errors.As(err, &opErr) || opErr.Op != "proxyconnect" || !errors.As(opErr, &verifyErr) {
		return nil
	}
	variable := "HTTPS_PROXY"
	fix := "Go checks an https:// proxy with the TLS settings meant for the server behind it: an http:// proxy carries the " +
		"call with its TLS still end to end"
	if strings.HasPrefix(s.base, "http://") {
		variable, fix = "HTTP_PROXY", "the proxy's own certificate is what has to be renewed, or reissued for the name HTTP_PROXY gives it"
		if plugin.CertUntrusted(err) {
			fix = s.req.Surface().SettingName("ca-file") + " names the CA it is checked against, in place of this machine's own trust store"
		}
	}
	return view.Errorf("gitlab.proxy.tls", "the proxy %s names presented a certificate that does not verify: %v", variable, verifyErr.Err).
		WithHint(fix + ", and NO_PROXY naming " + plugin.HostOf(s.base) + " reaches GitLab without the proxy")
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
