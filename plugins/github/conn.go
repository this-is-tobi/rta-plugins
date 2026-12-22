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

// service is the connection to GitHub's REST API: its settings, the client a
// call goes through and the words for a call that never got an answer are the
// SDK's. What is left here is GitHub's own: where a server behind a forward
// has its API (apiBase), and a log, which another host serves (download).
var service = plugin.Service{
	Namespace: "github",
	Product:   "GitHub",
	Reach:     plugin.EndpointURL,
	Switch:    plugin.TLSByScheme,
	Default:   "https://api.github.com",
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
			fields[i].Help += " — the REST API's base, https://<host>/api/v3 for a GitHub Enterprise Server"
		case "ca-file":
			// Whole, and not a clause after Service's, which says an https:// url
			// is what reads it: here a log's storage does, beside an http:// one.
			fields[i].Help = "PEM bundle of the CA that the certificates of GitHub, and of the storage a job's log is " +
				"served from, are checked against, in place of this machine's own trust store — read for whichever " +
				"of the two answers over https"
			// The rta this module pins writes the plugin's reference page as a
			// built-in's, and refuses there a setting declared as a file a
			// profile reads for each call. The path is read all the same.
			fields[i].File = plugin.FileNone
		}
	}
	return append(fields, plugin.Field{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
		Help: "a token to act as; without one, public repositories read at sixty requests an hour"})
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
	base, verr := apiBase(req)
	if verr != nil {
		return nil, verr
	}
	// Service takes a CA beside an http:// url for one nothing reads, and
	// refuses it. Here a log's storage reads it (storageClient), over https
	// though the server answers in the clear on a private network. So does an
	// https:// proxy on the way to that server, whose certificate is the only
	// one such a call meets.
	toAPI, inTheClear := req, strings.HasPrefix(base, "http://")
	if inTheClear {
		toAPI = req.With(map[string]any{"ca-file": ""})
	}
	client, verr := service.HTTPClient(toAPI)
	if verr != nil {
		return nil, verr
	}
	if inTheClear {
		transport, verr := caTransport(req)
		if verr != nil {
			return nil, verr
		}
		client.Transport = transport
	}
	s := &session{req: req, base: base, http: client, token: req.String("token")}
	client.CheckRedirect = s.checkRedirect
	return s, nil
}

// apiBase is where the REST API answers: url as the operator wrote it, and
// through a forward the API's own path as well. The host fills url with the
// forward's end, 127.0.0.1 and a port, so a path written there is gone with
// the rest of it, and a GitHub Enterprise Server asked at its root answers
// with its web pages. It has the API at /api/v3; a host named api. has it at
// the root, github.com's and a data-residency tenant's alike, and behind a
// jump host tls-server-name is what says that one was meant.
func apiBase(req plugin.Request) (string, *view.Error) {
	target, verr := service.Target(req)
	if verr != nil {
		return "", unusableURL(req, verr)
	}
	if req.Tunnel() != plugin.TunnelNone && target.Path == "" &&
		!strings.HasPrefix(strings.TrimSpace(req.String("tls-server-name")), "api.") {
		target.Path = "/api/v3"
	}
	return target.String(), nil
}

// unusableURL is service's refusal of the url setting without the value, which
// service quotes. A url is refused for the credential somebody typed into it as
// much as for its form, as a user, in a query, or beside a port that does not
// parse, and a refusal is printed and recorded.
func unusableURL(req plugin.Request, verr *view.Error) *view.Error {
	what := "is not a GitHub URL"
	u, err := url.Parse(strings.TrimSpace(req.String("url")))
	if err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
		what = "carries a query or a fragment"
		if u.User != nil {
			what = "holds a user or a password"
		}
	}
	return view.Errorf(verr.Code, "%s %s", req.Surface().SettingName("url"), what).
		WithHint(verr.Hint + "; a GitHub Enterprise Server has its API at https://<host>/api/v3").WithInput("url")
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
	httpReq, verr := s.request(ctx, method, path, query)
	if verr != nil {
		return nil, verr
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
			return nil, view.Errorf("github.response.malformed", "%s did not answer with the JSON expected", s.reached()).
				WithHint(s.req.Surface().SettingName("url") + " is the REST API's base, https://api.github.com or " +
					"https://<host>/api/v3 — not the web address")
		}
	}
	return resp.Header, nil
}

// request is one call to the API, carrying the token: for s.http alone, whose
// redirects stay on the address the token was given for.
func (s *session) request(ctx context.Context, method, path string, query url.Values) (*http.Request, *view.Error) {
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
	return httpReq, nil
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
		"where the API is now: " + s.req.Surface().SettingName("url") + " is the REST API's base, https://<host>/api/v3 " +
		"for a GitHub Enterprise Server")
}

// movedTo is the API's base at the other end of a redirect from asked to next
// that sends the API itself on: what stands there before the request's own
// path, or the base as it is when no path changed. Nil for one that leads to
// anything else, whose path can hold a token and is no url's.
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

// refused words a call to GitHub that ended before an answer came back.
func (s *session) refused(err error) *view.Error {
	if verr := s.proxyUnverified(err); verr != nil {
		return verr
	}
	if unreadRedirect(err) {
		return view.Errorf("github.redirect.refused", "%s answered with a redirect to an address that does not parse", s.reached()).
			WithHint(brokenRedirect)
	}
	verr := service.Refusal(s.req, err)
	if verr == nil {
		// The reason alone: Go puts the address of the request before it, which a
		// redirect within the server may have signed.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return view.Errorf("github.conn.failed", "could not reach %s: %v", s.base, err).
			WithHint(s.req.Surface().SettingsHint("github.overview"))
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
// **Asked before service, which says every certificate is GitHub's**, and hands
// it to the host to be kept as such. What is trusted for GitHub is what the
// proxy is checked against too, so a proxy kept in its place would verify, and
// then answer as GitHub and be sent the token.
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
	return view.Errorf("github.proxy.tls", "the proxy %s names presented a certificate that does not verify: %v", variable, verifyErr.Err).
		WithHint(fix + ", and NO_PROXY naming " + plugin.HostOf(s.base) + " reaches GitHub without the proxy")
}

// unreadRedirect reports whether err is Go's for a redirect to an address it
// could not parse. It has no type, and quotes the address whole, with the
// credential or the signature it holds.
func unreadRedirect(err error) bool {
	return strings.Contains(err.Error(), "failed to parse Location header")
}

const brokenRedirect = "the server, or a proxy in front of it, sends that address, and it is theirs to fix"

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
