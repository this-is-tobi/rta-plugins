package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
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
	return &session{req: req, base: base, http: client, token: req.String("token")}, nil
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
		return "", verr.WithHint(verr.Hint + "; a GitHub Enterprise Server has its API at https://<host>/api/v3")
	}
	if req.Tunnel() != plugin.TunnelNone && target.Path == "" &&
		!strings.HasPrefix(strings.TrimSpace(req.String("tls-server-name")), "api.") {
		target.Path = "/api/v3"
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

// graphqlPath is what the address of the GraphQL API ends with, wherever the
// server has it.
const graphqlPath = "/graphql"

// graphqlURL is where the GraphQL API answers: beside the REST API on GitHub's
// own hosts, and on a GitHub Enterprise Server at /api/graphql, next to /api/v3
// and not under it.
func (s *session) graphqlURL() string {
	if api, enterprise := strings.CutSuffix(s.base, "/v3"); enterprise {
		return api + graphqlPath
	}
	return s.base + graphqlPath
}

// withheldRep is one of the errors a GraphQL answer carries beside its data: a
// field the token may not read is null there, and the error has the path of it.
type withheldRep struct {
	Message string `json:"message"`
	Path    []any  `json:"path"`
}

// checksOf is which node of a list the error withheld the checks of, or -1.
func (e withheldRep) checksOf() int {
	at := slices.Index(e.Path, any("nodes"))
	if at < 0 || at+2 >= len(e.Path) || e.Path[at+2] != any("statusCheckRollup") {
		return -1
	}
	if n, ok := e.Path[at+1].(float64); ok {
		return int(n)
	}
	return -1
}

// reason is the first thing GitHub said, for the errors nothing else is known of.
func reason(errs []withheldRep) string {
	for _, e := range errs {
		if text := clean(e.Message, 300); text != "" {
			return text
		}
	}
	return "no detail given"
}

// query is one read of GitHub's GraphQL API, which takes every request as a
// POST: what it may do is in the query, and those here are this plugin's own
// words, with nothing a caller typed in them. It answers what GitHub withheld of
// the data beside the data. An answer without data is a query refused, which is
// also a 200 (docs.github.com, "Forming calls with GraphQL").
func (s *session) query(ctx context.Context, query string, vars map[string]any, out any) ([]withheldRep, *view.Error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return nil, view.Errorf("github.query.invalid", "%v", err)
	}
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []withheldRep   `json:"errors"`
	}
	header, verr := s.send(ctx, http.MethodPost, s.graphqlURL(), body, &answer)
	switch {
	case verr != nil && verr.Code == "github.notfound":
		return nil, s.unanswered(s.reached() + " has no GraphQL API at " + graphqlPath)
	case verr != nil:
		return nil, verr
	case len(answer.Data) == 0 || string(answer.Data) == "null":
		if header.Get("X-RateLimit-Remaining") == "0" {
			return nil, s.spent(header)
		}
		return nil, s.unanswered(s.reached() + " did not answer the query: " + reason(answer.Errors))
	}
	if err := json.Unmarshal(answer.Data, out); err != nil {
		return nil, s.unanswered("")
	}
	return answer.Errors, nil
}

// unanswered is a query GitHub did not take, said in the words given.
func (s *session) unanswered(message string) *view.Error {
	return view.Errorf("github.query.refused", "%s", cmp.Or(message, s.reached()+" did not answer the query with the data asked for")).
		WithHint("they are read through GitHub's GraphQL API, which a GitHub Enterprise Server older than a field of " +
			"the query refuses; nothing else here depends on it")
}

func (s *session) do(ctx context.Context, method, path string, query url.Values, out any) (http.Header, *view.Error) {
	return s.send(ctx, method, s.address(path, query), nil, out)
}

// address is where path of the REST API is.
func (s *session) address(path string, query url.Values) string {
	u := s.base + "/" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

func (s *session) send(ctx context.Context, method, address string, body []byte, out any) (http.Header, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	httpReq, verr := s.request(ctx, method, address, body)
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
func (s *session) request(ctx context.Context, method, address string, body []byte) (*http.Request, *view.Error) {
	httpReq, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, view.Errorf("github.url.invalid", "%v", err).WithInput("url")
	}
	if len(body) > 0 {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	httpReq.Header.Set("Accept", "application/vnd.github+json")
	httpReq.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	httpReq.Header.Set("User-Agent", "rta-plugin-github/"+version)
	if s.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.token)
	}
	return httpReq, nil
}

func (s *session) classifyStatus(resp *http.Response, body []byte) *view.Error {
	// A TLS port's answer to a call in the clear, and a proxy's to one it did not
	// carry: neither is the API's.
	if verr := service.AnswerRefusal(s.req, resp.StatusCode, body); verr != nil {
		return verr
	}
	detail := apiMessage(body)
	sf := s.req.Surface()
	switch code := resp.StatusCode; {
	case (code == http.StatusForbidden || code == http.StatusTooManyRequests) && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return s.spent(resp.Header)
	case code == http.StatusUnauthorized && s.token == "":
		return view.Errorf("github.token.required", "%s answers this only to a caller with a token", s.reached()).
			WithHint("it is read from " + tokenSources(s.req)).WithInput("token")
	case code == http.StatusUnauthorized:
		return view.Errorf("github.auth.failed", "%s refused the token: %s", s.reached(), detail).
			WithHint("the token has expired or been revoked; it is read from " + tokenSources(s.req)).
			WithInput("token")
	// A query is sent as a write is, and is a read.
	case code == http.StatusForbidden && resp.Request.Method != http.MethodGet && !strings.HasSuffix(resp.Request.URL.Path, graphqlPath):
		return view.Errorf("github.denied", "GitHub refused it: %s", detail).
			WithHint("a fine-grained token needs read and write access to Actions on this repository, and its owner write " +
				"access to the repository; GitHub also refuses to run a run again more than fifty times, or while its " +
				"workflow is disabled")
	case code == http.StatusConflict:
		return view.Errorf("github.conflict", "GitHub refused it: %s", detail).
			WithHint("the run's state does not allow it: " + sf.CapabilityName("github.run.show") + " says how far it is")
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

// spent is a request refused because a budget is used up, from the headers
// GitHub says it in.
func (s *session) spent(header http.Header) *view.Error {
	reset := "later"
	if n, err := strconv.ParseInt(header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		reset = "at " + time.Unix(n, 0).UTC().Format(time.RFC3339)
	}
	// Search has a budget of its own, a minute's: told the hour's was spent, a
	// person waited an hour for what comes back in one. GraphQL has one too, an
	// hour's, and no request is made there without a token.
	budget, raised := "this hour's request budget", "sixty requests an hour to thousands"
	switch header.Get("X-RateLimit-Resource") {
	case "search":
		budget, raised = "this minute's search budget", "ten searches a minute to thirty"
	case "graphql":
		budget = "this hour's GraphQL budget"
	}
	hint := "the budget comes back " + reset
	if s.token == "" {
		hint += "; a token raises it from " + raised + ": " + tokenSources(s.req)
	}
	return view.Errorf("github.rate.limited", "%s has spent %s", s.who(), budget).WithHint(hint)
}

// refused words a call to GitHub that ended before an answer came back, as
// service does, and adds what service cannot know.
func (s *session) refused(err error) *view.Error {
	sf := s.req.Surface()
	verr := service.Refusal(s.req, err)
	if verr == nil {
		// The reason alone: Go puts the address of the request before it, which a
		// redirect within the server may have signed.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return view.Errorf("github.conn.failed", "could not reach %s: %v", s.base, err).WithHint(sf.SettingsHint("github.overview"))
	}
	var moved *plugin.RedirectRefusal
	switch {
	// Service names url and offers no address for it when the redirect does not
	// say where the API is, as one to a page that signs somebody in does not.
	// What such an address looks like is GitHub's own to say.
	case errors.As(err, &moved) && strings.Contains(verr.Hint, sf.SettingName("url")) && !strings.Contains(verr.Hint, moved.To.String()):
		return verr.WithHint(verr.Hint + "; " + sf.SettingName("url") + " is the REST API's base, https://<host>/api/v3 for a " +
			"GitHub Enterprise Server")
	// Service refuses ca-file beside an http:// url, and so sends every reader to
	// this machine's own trust store for a proxy's CA. Here ca-file stands in for
	// that store on the way to such a url (connect), and a CA added to the store
	// changes nothing.
	case plugin.AtProxy(err) && plugin.CertUntrusted(err) && strings.TrimSpace(s.req.String("ca-file")) != "":
		return verr.WithHint("the CA that issued it belongs in " + sf.SettingName("ca-file") + ", which is what the proxy is checked " +
			"against in place of this machine's own trust store; and NO_PROXY naming " + plugin.HostOf(s.base) +
			" reaches GitHub without the proxy")
	}
	return verr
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
