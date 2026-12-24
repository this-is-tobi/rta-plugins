package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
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
		client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	}
	return &session{req: req, base: base, http: client, token: req.String("token")}, nil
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
		return "", verr.WithHint(verr.Hint + "; a self-managed instance has its API at https://<host>/api/v4")
	}
	if req.Tunnel() != plugin.TunnelNone && target.Path == "" {
		target.Path = "/api/v4"
	}
	return target.String(), nil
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

func (s *session) classifyStatus(resp *http.Response, body []byte) *view.Error {
	// A TLS port's answer to a call in the clear, and a proxy's to one it did not
	// carry: neither is the API's.
	if verr := service.AnswerRefusal(s.req, resp.StatusCode, body); verr != nil {
		return verr
	}
	detail := apiMessage(body)
	sf := s.req.Surface()
	if resp.Request.Method != http.MethodGet {
		switch resp.StatusCode {
		case http.StatusForbidden, http.StatusBadRequest:
			return view.Errorf("gitlab.refused", "GitLab refused it: %s", detail).
				WithHint("the token needs the api scope, and its user at least the Developer role on the project and, " +
					"for a protected branch, the right to merge or push to it")
		// One retry of a pipeline runs at a time.
		case http.StatusConflict:
			return view.Errorf("gitlab.conflict", "GitLab refused it: %s", detail).
				WithHint("another call got there first: " + sf.CapabilityName("gitlab.pipeline.show") + " says how far the jobs are")
		}
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		return view.Errorf("gitlab.rate.limited", "%s is over the instance's rate limit", s.who()).
			WithHint("requests are accepted again " + acceptedAgain(resp.Header))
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

// acceptedAgain is when a refusal for too many requests says the next is taken. The limit
// on every request names the moment, RateLimit-Reset; the ones on retries and cancels, the
// application's own, say only how many seconds away it is.
func acceptedAgain(header http.Header) string {
	at := func(t time.Time) string { return "at " + t.UTC().Format(time.RFC3339) }
	if n, err := strconv.ParseInt(header.Get("RateLimit-Reset"), 10, 64); err == nil {
		return at(time.Unix(n, 0))
	}
	if n, err := strconv.Atoi(header.Get("Retry-After")); err == nil {
		return at(time.Now().Add(time.Duration(n) * time.Second))
	}
	return "later"
}

// refused words a call to GitLab that ended before an answer came back, as
// service does, and adds what service cannot know.
func (s *session) refused(err error) *view.Error {
	sf := s.req.Surface()
	verr := service.Refusal(s.req, err)
	if verr == nil {
		// The reason alone: Go puts the address of the request before it, which a
		// redirect within the instance may have signed.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return view.Errorf("gitlab.conn.failed", "could not reach %s: %v", s.base, err).WithHint(sf.SettingsHint("gitlab.overview"))
	}
	var moved *plugin.RedirectRefusal
	switch {
	// Service names url and offers no address for it when the redirect does not
	// say where the API is, as one to a page that signs somebody in does not.
	// What such an address looks like is GitLab's own to say.
	case errors.As(err, &moved) && strings.Contains(verr.Hint, sf.SettingName("url")) && !strings.Contains(verr.Hint, moved.To.String()):
		return verr.WithHint(verr.Hint + "; " + sf.SettingName("url") + " is the REST API's base, https://<host>/api/v4 for a " +
			"self-managed instance")
	// Service refuses ca-file beside an http:// url, and so sends every reader to
	// this machine's own trust store for a proxy's CA. Here ca-file stands in for
	// that store on the way to such a url (connect), and a CA added to the store
	// changes nothing.
	case plugin.AtProxy(err) && plugin.CertUntrusted(err) && strings.TrimSpace(s.req.String("ca-file")) != "":
		return verr.WithHint("the CA that issued it belongs in " + sf.SettingName("ca-file") + ", which is what the proxy is checked " +
			"against in place of this machine's own trust store; and NO_PROXY naming " + plugin.HostOf(s.base) +
			" reaches GitLab without the proxy")
	}
	return verr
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
