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
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to Argo CD: its settings, the client a call goes
// through and the words for a call that never got an answer are the SDK's. What
// is left here is Argo CD's own: what its answers mean.
//
// There is no default: an Argo CD is somebody's, and there is no address one is
// likely to have. A sync is a POST, and the redirect of one is followed nowhere.
var service = plugin.Service{
	Namespace: "argocd",
	Product:   "Argo CD",
	Reach:     plugin.EndpointURL,
	Switch:    plugin.TLSByScheme,
	URLForm:   "the server's address, https://<host>, followed by the path it is served under when it has one",
	CA:        plugin.CAForProxy,
	Redirects: plugin.RedirectReads,
	RedirectCause: "an Argo CD server that does TLS itself answers a call in the clear by sending it to https:// on the " +
		"same port, and a proxy in front of one that signs people in sends every call to its login page",
	ResponseTimeout: refreshTimeout,
}

// connFields are where the server is and what it is read with. All Local: the
// host a call reaches and the token it carries are the operator's to choose,
// never a remote caller's — an agent naming url would be choosing where the
// token goes.
func connFields() []plugin.Field {
	return append(service.Fields(), plugin.Field{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
		Help: "the token of an account with the apiKey capability, or of a project role; what it may read and sync is Argo CD's RBAC to say"})
}

const (
	requestTimeout = 30 * time.Second
	refreshTimeout = time.Minute
)

// refreshWait is how long a refresh may take to answer: Argo CD holds the request
// until its controller compared the application with git.
var refreshWait = refreshTimeout

// maxResponseBytes bounds one answer. A thousand applications, of the fields the
// list asks for, are under a megabyte, and the manifests of a large one a few; a
// server streaming without end is neither.
var maxResponseBytes int64 = 32 << 20

type session struct {
	req   plugin.Request
	base  string
	http  *http.Client
	token string
	// What no text of an answer may repeat: the token, and once an application was
	// read the values it holds.
	held []*withheld
}

func connect(req plugin.Request) (*session, *view.Error) {
	if strings.TrimSpace(req.String("url")) == "" {
		return nil, view.Errorf("argocd.url.missing", "no Argo CD server named").
			WithHint(req.Surface().SettingName("url") + " is " + service.URLForm + "; `url:` under this plugin's section in rta's " +
				"config states it once, and so does a profile").
			WithInput("url").
			WithAbsent("No Argo CD server configured — its url and a token fill this tile in.")
	}
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr
	}
	client, verr := service.HTTPClient(req)
	if verr != nil {
		return nil, verr
	}
	s := &session{req: req, base: strings.TrimRight(target.String(), "/"), http: client, token: req.String("token")}
	if len(s.token) >= shortest {
		c := newCollector()
		c.add("", s.token)
		s.held = []*withheld{c.withheld()}
	}
	return s, nil
}

// get is one read of the API, path being under /api/v1.
func (s *session) get(ctx context.Context, path string, query url.Values, out any) *view.Error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return s.send(ctx, http.MethodGet, "/api/v1/"+path, query, nil, out)
}

// send is one request to path, its JSON answer decoded into out.
func (s *session) send(ctx context.Context, method, path string, query url.Values, body []byte, out any) *view.Error {
	u := s.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return view.Errorf("argocd.url.invalid", "%s cannot be used", s.req.Surface().SettingName("url")).WithInput("url")
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "rta-plugin-argocd/"+version)
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.token)
	}
	resp, err := s.http.Do(httpReq)
	if err != nil {
		return s.refused(err)
	}
	defer func() { _ = resp.Body.Close() }()
	// One byte past the bound tells an answer that ends on it from one that goes on.
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return s.refused(err)
	}
	payload = s.withoutToken(payload)
	if resp.StatusCode >= 300 {
		return s.classifyStatus(resp, payload)
	}
	if int64(len(payload)) > maxResponseBytes {
		return view.Errorf("argocd.response.toolarge", "%s answered with more than the %s read of one answer", s.reached(),
			format.Bytes(maxResponseBytes))
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return view.Errorf("argocd.response.malformed", "%s did not answer with the JSON expected", s.reached()).
			WithHint(s.req.Surface().SettingName("url") + " is " + service.URLForm + ", without /api/v1")
	}
	return nil
}

// withoutToken is an answer without the token it was asked with, wherever a server,
// or what stands before it, says it back: in a name or a state as well as in a
// message. Not one so short that it could be a piece of the JSON.
func (s *session) withoutToken(payload []byte) []byte {
	if len(s.token) < 8 {
		return payload
	}
	return bytes.ReplaceAll(payload, []byte(s.token), []byte(hidden))
}

// Argo CD's words for a refusal it has no code of its own for: a 403, or a 400,
// is what each of them comes with.
const (
	deniedPlainly = "permission denied"
	blockedWindow = "blocked by sync window"
	underWay      = "another operation is already in progress"
)

func (s *session) classifyStatus(resp *http.Response, body []byte) *view.Error {
	// A TLS port's answer to a call in the clear, and a proxy's to one it did not
	// carry: neither is the API's.
	if verr := service.AnswerRefusal(s.req, resp.StatusCode, body); verr != nil {
		return verr
	}
	message := apiMessage(body)
	detail := cmp.Or(format.Clip(said(message, s.held...), 300), "no detail given")
	sf := s.req.Surface()
	switch {
	case strings.Contains(message, blockedWindow):
		return windowRefusal(sf)
	case strings.Contains(message, underWay):
		return runningRefusal(sf)
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		sources := plugin.CredentialSources(s.req, "argocd.overview", "token")
		if s.token == "" {
			return view.Errorf("argocd.token.required", "%s answers only to a caller with a token", s.reached()).
				WithHint("it is read from " + sources).WithInput("token")
		}
		return view.Errorf("argocd.auth.failed", "%s refused the token: %s", s.reached(), detail).
			WithHint("the token has expired, been revoked, or is another server's; it is read from " + sources).
			WithInput("token")
	case http.StatusForbidden:
		// Argo CD does not say which: told apart, the two would let anybody ask which
		// applications exist.
		if message == deniedPlainly && strings.HasPrefix(resp.Request.URL.Path, s.path("/api/v1/applications/")) {
			return view.Errorf("argocd.app.denied", "there is no such application, or the token may not read it: Argo CD answers both alike").
				WithHint(sf.CapabilityName("argocd.app.list") + " lists the ones the token may read; " +
					"one outside Argo CD's own namespace is named namespace/name").
				WithInput("app")
		}
		// Not the token's doing: the cluster Argo CD runs in refused Argo CD, which
		// needs a role of its own there for an application outside its namespace.
		if !strings.HasPrefix(message, deniedPlainly) {
			return view.Errorf("argocd.request.failed", "Argo CD could not do it: %s", detail).
				WithHint("the cluster refused Argo CD itself, whose service account its administrator grants that to")
		}
		return view.Errorf("argocd.denied", "Argo CD refused it: %s", detail).
			WithHint("the token's account or project role needs that permission in Argo CD's RBAC, argocd-rbac-cm or the project's roles")
	case http.StatusNotFound:
		return view.Errorf("argocd.notfound", "%s has nothing at %s", s.reached(), resp.Request.URL.EscapedPath()).
			WithHint(sf.SettingName("url") + " is " + service.URLForm + ", without /api/v1")
	}
	return view.Errorf("argocd.request.failed", "%s returned %d: %s", s.reached(), resp.StatusCode, detail).
		WithHint(sf.SettingsHint("argocd.overview"))
}

// path is where p of the API is on this server, under the path it is served at.
func (s *session) path(p string) string {
	u, err := url.Parse(s.base)
	if err != nil {
		return p
	}
	return u.Path + p
}

// refused words a call to Argo CD that ended before an answer came back.
func (s *session) refused(err error) *view.Error {
	if verr := service.Refusal(s.req, err); verr != nil {
		return verr
	}
	// The reason alone: Go puts the address of the request before it, which a
	// redirect within the server may have signed.
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return view.Errorf("argocd.conn.failed", "could not reach %s: %s", s.base, said(err.Error(), s.held...)).
		WithHint(s.req.Surface().SettingsHint("argocd.overview"))
}

func (s *session) reached() string { return s.req.Reached(s.base) }

// apiMessage is the message Argo CD puts in an error's JSON body, or the body
// itself, as it came: what is shown of it goes through said, and is clipped then
// and not before, when half a value would be left to be known by.
func apiMessage(body []byte) string {
	var envelope struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil {
		if text := cmp.Or(envelope.Message, envelope.Error); text != "" {
			return text
		}
	}
	return string(body)
}
