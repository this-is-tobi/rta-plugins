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
		{Name: "url", Type: plugin.String, Default: "https://api.github.com", Config: "url",
			Local: true, Endpoint: plugin.EndpointURL,
			Help: "the REST API's base URL — https://<host>/api/v3 for a GitHub Enterprise Server"},
		{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "a token to act as; without one, public repositories read at sixty requests an hour"},
		{Name: "ca-file", Type: plugin.String, Default: "", Config: "ca-file",
			Local: true, Help: "PEM bundle of the CA to verify the server against, in place of this machine's own trust store"},
	}
}

const requestTimeout = 30 * time.Second

// maxResponseBytes bounds one answer. A page of a hundred pull requests is a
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
		return nil, view.Errorf("github.url.invalid", "%q is not an API base URL", req.String("url")).
			WithHint("https://api.github.com, or https://<host>/api/v3 for a GitHub Enterprise Server").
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

// repo splits the repo input, refusing anything that is not owner/name: the
// two segments are put into a path, and a third would address something else.
// Each holds what a GitHub name can, and nothing more: the pair also reaches
// the search API's query, where a space or a colon starts a qualifier of its
// own, and "o/r user:x" widened a listing to x's repositories.
func (s *session) repo() (string, *view.Error) {
	r := strings.Trim(strings.TrimSpace(s.req.String("repo")), "/")
	if r == "" {
		return "", view.Errorf("github.repo.missing", "no repository named").
			WithHint(s.req.Surface().InputName("repo") + " owner/name, or `repo:` under this plugin's section in rta's config; " +
				"a read run inside a clone of a repository on this server reads that one, and a write names its own").
			WithInput("repo")
	}
	return repoPath(r, "repo")
}

// repoPath is the request path of r, refused unless r is owner/name; input is
// the input r was given as, which the refusal names.
func repoPath(r, input string) (string, *view.Error) {
	owner, name, ok := strings.Cut(r, "/")
	if !ok || !isRepoName(owner) || !isRepoName(name) {
		return "", view.Errorf("github.repo.invalid", "%q is not owner/name", r).
			WithHint("the part of the repository's address after the host, such as octocat/hello-world; " +
				"a name holds letters, digits, '-', '_' and '.'").
			WithInput(input)
	}
	return "repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name), nil
}

// isRepoName reports whether p can be an owner's or a repository's name on
// GitHub: letters, digits, '-', '_' and '.', as GitHub allows (an
// enterprise-managed user's login carries an underscore), and not a dot
// segment, which a path would read as a step.
func isRepoName(p string) bool {
	if p == "" || p == "." || p == ".." {
		return false
	}
	for _, c := range p {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
		default:
			return false
		}
	}
	return true
}

// page is one GET, and whether the answer's Link header says a next page
// exists — the difference between "that is all of them" and "there are more"
// that a count alone cannot tell.
func (s *session) page(ctx context.Context, path string, query url.Values, out any) (bool, *view.Error) {
	resp, verr := s.do(ctx, http.MethodGet, path, query, out)
	if verr != nil {
		return false, verr
	}
	return strings.Contains(resp.Get("Link"), `rel="next"`), nil
}

func (s *session) get(ctx context.Context, path string, query url.Values, out any) *view.Error {
	_, verr := s.do(ctx, http.MethodGet, path, query, out)
	return verr
}

// post is a write with no body, which is every one this plugin makes: the
// path says what to act on, and nothing an agent wrote travels with it.
func (s *session) post(ctx context.Context, path string) *view.Error {
	_, verr := s.do(ctx, http.MethodPost, path, nil, nil)
	return verr
}

func (s *session) do(ctx context.Context, method, path string, query url.Values, out any) (http.Header, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	u := s.base + "/" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, view.Errorf("github.url.invalid", "%v", err).WithInput("url")
	}
	httpReq.Header.Set("Accept", "application/vnd.github+json")
	httpReq.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	httpReq.Header.Set("User-Agent", "rta-plugin-github/"+version)
	if s.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.token)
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
			return nil, view.Errorf("github.response.malformed", "%s did not answer with the JSON expected", s.reached()).
				WithHint(s.req.Surface().SettingName("url") + " is the REST API's base, https://api.github.com or " +
					"https://<host>/api/v3 — not the web address")
		}
	}
	return resp.Header, nil
}

// sameHost follows a redirect only where the token already goes. GitHub
// answers a renamed repository with one, on its own host; a redirect to any
// other would carry the Authorization header to an address nobody chose.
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
		return nil, view.Errorf("github.tls.ca.unreadable", "%v", err).
			WithHint(sf.SettingName("ca-file") + " is a path on this machine, read by rta rather than by the server").
			WithInput(plugin.PathInput("ca-file", err))
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, view.Errorf("github.tls.ca.invalid", "%s holds no PEM certificate", ca).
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
	switch code := resp.StatusCode; {
	case (code == http.StatusForbidden || code == http.StatusTooManyRequests) && resp.Header.Get("X-RateLimit-Remaining") == "0":
		reset := "later"
		if n, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			reset = "at " + time.Unix(n, 0).UTC().Format(time.RFC3339)
		}
		// Search has a budget of its own, a minute's: told the hour's was spent,
		// a person waited an hour for what comes back in one.
		budget, raised := "this hour's request budget", "sixty requests an hour to thousands"
		if resp.Header.Get("X-RateLimit-Resource") == "search" {
			budget, raised = "this minute's search budget", "ten searches a minute to thirty"
		}
		hint := "the budget comes back " + reset
		if s.token == "" {
			hint += "; a token raises it from " + raised + ": " + tokenSources(s.req)
		}
		return view.Errorf("github.rate.limited", "%s has spent %s", s.who(), budget).WithHint(hint)
	case code == http.StatusUnauthorized && s.token == "":
		return view.Errorf("github.token.required", "%s answers this only to a caller with a token", s.reached()).
			WithHint("it is read from " + tokenSources(s.req)).WithInput("token")
	case code == http.StatusUnauthorized:
		return view.Errorf("github.auth.failed", "%s refused the token: %s", s.reached(), detail).
			WithHint("the token has expired or been revoked; it is read from " + tokenSources(s.req)).
			WithInput("token")
	case code == http.StatusForbidden && resp.Request.Method != http.MethodGet:
		return view.Errorf("github.denied", "GitHub refused it: %s", detail).
			WithHint("a fine-grained token needs read and write access to Actions on this repository; " +
				"GitHub also refuses to re-run a run that has not finished, or one older than a month")
	case code == http.StatusConflict:
		return view.Errorf("github.conflict", "GitHub refused it: %s", detail).
			WithHint("the run's state no longer allows it: " + sf.InputName("id") + " is shown by github.run.list")
	case code == http.StatusForbidden:
		return view.Errorf("github.denied", "the token may not read this: %s", detail).
			WithHint("a fine-grained token needs read access to Metadata, Issues, Pull requests and Actions " +
				"on this repository; an organization may also require it to be approved")
	case code == http.StatusGone:
		return view.Errorf("github.gone", "%s says it is gone: %s", s.reached(), detail).
			WithHint("GitHub answers 410 for an issue that was deleted, and for any issue of a repository " +
				"whose issues are turned off")
	case code == http.StatusNotFound:
		verr := view.Errorf("github.notfound", "%s has nothing at %s", s.reached(), resp.Request.URL.Path)
		if s.token == "" {
			return verr.WithHint("a private repository answers 404 to a call without a token: " + tokenSources(s.req))
		}
		return verr.WithHint("check " + sf.InputName("repo") + "; a private repository the token cannot read also answers 404")
	}
	return view.Errorf("github.request.failed", "%s returned %d: %s", s.reached(), resp.StatusCode, detail).
		WithHint(sf.SettingsHint("github.overview"))
}

func (s *session) classifyTransport(err error) *view.Error {
	sf := s.req.Surface()
	var redirect redirectRefused
	if errors.As(err, &redirect) {
		return view.Errorf("github.redirect.refused", "%s answered with %s", s.reached(), redirect.Error()).
			WithHint("a redirect would carry the token to wherever it points: " + sf.SettingName("url") +
				" is the address the API itself answers on")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return view.Errorf("github.timeout", "%s did not answer in time", s.base).
			WithHint("a firewall that drops rather than refuses looks exactly like this")
	}
	var dnsErr *stdnet.DNSError
	if errors.As(err, &dnsErr) {
		return view.Errorf("github.host.unknown", "no address for %q", s.host()).WithHint(sf.DNSHint(s.host()))
	}
	if plugin.CertUntrusted(err) {
		return view.Errorf("github.tls.untrusted", "%s presented a certificate nothing here trusts", s.reached()).
			WithHint("a server behind an internal CA wants that CA rather than verification turned off: " + sf.CAHint("ca-file"))
	}
	if plugin.DialRefused(err) {
		return view.Errorf("github.conn.refused", "nothing is listening on %s", s.base).
			WithHint("is " + sf.SettingName("url") + " right?")
	}
	return view.Errorf("github.conn.failed", "could not reach %s: %v", s.base, err).
		WithHint(sf.SettingsHint("github.overview"))
}

// tokenSources says where the token is read from, in the words of the
// surface that will act on it.
func tokenSources(req plugin.Request) string {
	sf := req.Surface()
	profile := req.Profile()
	switch {
	case profile == "":
		return "$" + plugin.LocalEnvVar("github.overview", "token") + " or " + sf.SettingName("token") +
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

// apiMessage is the message GitHub puts in an error's JSON body, or the body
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
