package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to Vault's HTTP API: its settings, the HTTP client
// a call goes through and the words for a call that never got an answer are the
// SDK's. What is left here is Vault's own: the library's client, held to what
// service decides (connect, answers), and what a Vault that answered refused
// (classify).
var service = plugin.Service{
	Namespace: "vault",
	Product:   "Vault",
	Reach:     plugin.EndpointURL,
	Switch:    plugin.TLSByScheme,
	Default:   "http://127.0.0.1:8200",
	Port:      8200,
	// Vault passes most of what a standby is asked on to the active node, and
	// answers the rest with a redirect to that node's own api_addr: a snapshot
	// and a restore always, and everything once nodes cannot reach each other.
	RedirectHint: standbyNames + ": point url at that one",
	// A snapshot's first byte comes once Vault has taken it, and the answer to
	// a restore once Vault has unpacked and checked the file, which for a large
	// storage is minutes and has no bound. Every other call ends at requestTimeout.
	ResponseTimeout: plugin.NoTimeout,
}

// standbyNames is what sends a redirect to another address in this product.
const standbyNames = "a standby node answers what it cannot serve by naming the active node"

// requestTimeout bounds every call but a snapshot and a restore, whole: the
// library's own default, which it leaves out of a configuration it did not
// make.
const requestTimeout = time.Minute

// connFields are the inputs every capability here shares: service's, then which
// tenant inside the Vault and what it is read with. Resolved through
// plugin.Request rather than left to the library's own reading of VAULT_ADDR,
// VAULT_NAMESPACE and VAULT_TOKEN, so what a handler does never depends on what
// happens to be exported in the process it runs in.
//
// Every field here is Local, and that is a security property rather than a
// detail. `url` names which Vault this call reaches and `namespace` names which
// tenant inside it; an MCP caller may not choose either, or an agent could
// point rta at a Vault it controls and have the host supply $RTA_VAULT_TOKEN
// beside it. The token differs only in also declaring EnvFallback, which is for
// values that genuinely are credentials.
func connFields() []plugin.Field {
	return append(service.Fields(),
		plugin.Field{Name: "namespace", Type: plugin.String, Default: "", Config: "namespace",
			Local: true, Help: "Vault Enterprise namespace — empty for OSS or the root namespace"},
		plugin.Field{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "Vault token"})
}

// connect builds a client from the resolved inputs, over the HTTP client
// service gives for this call. It dials nothing, so a dry run asks it too.
//
// **The library's configuration is stated and never its DefaultConfig**, which
// has a transport, an address, a proxy, a CA and a retry count of its own, half
// of them read from the environment. What is left unset below is what the
// library is not to do.
func connect(req plugin.Request) (*vaultapi.Client, *view.Error) {
	httpClient, verr := service.HTTPClient(req)
	if verr != nil {
		return nil, verr
	}
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr
	}
	token := req.String("token")
	// The library's own check, made here for its words: it fails each request
	// before it is sent, and what reaches classify is an error with no type.
	if strings.ContainsFunc(token, func(c rune) bool { return !unicode.IsPrint(c) }) {
		return nil, view.Errorf("vault.token.invalid", "the token holds a character that cannot be sent").
			WithHint("one read from a file or a command most often ends in a line break, which is no part of it").
			WithInput("token")
	}
	httpClient.Transport = answers{RoundTripper: httpClient.Transport, req: req}
	forgetEnvironment()
	client, err := vaultapi.NewClient(&vaultapi.Config{
		Address:    target.String(),
		HttpClient: httpClient,
		Timeout:    requestTimeout,
		// One attempt. The library retries a refused connection or a 5xx twice, a
		// second or more apart, so a call to a Vault that was down answered four
		// seconds late with the refusal it would have had at once, and the
		// overview, which reads twice, took eight. Every call here is one an agent
		// or an operator can simply make again, and a write that a 5xx answered is
		// not one to repeat on their behalf.
		MaxRetries: 0,
		// The library follows a redirect by itself, once, to any address and with
		// the token on the request. That is a request of its own and not one
		// service's policy is asked about, so the policy holds only with this set.
		DisableRedirects: true,
	})
	if err != nil {
		return nil, classify(err, req)
	}
	client.SetToken(token)
	if ns := req.String("namespace"); ns != "" {
		client.SetNamespace(ns)
	}
	return client, nil
}

// forgetEnvironment drops every VAULT_* variable from this process.
//
// **The library reads them wherever it likes, whatever it is given.** NewClient
// makes a default configuration beside the one it was handed, and fails on a
// variable that does not parse or names a CA that is not there; it takes a
// namespace and headers from two more, and every request asks another whether
// its answer is to come back wrapped. The host hands a plugin none of them, so
// this is for the binary run outside it, and by prefix, so that no list here has
// to follow the library's.
func forgetEnvironment() {
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "VAULT_") {
			_ = os.Unsetenv(name)
		}
	}
}

// answers is the transport of a call's HTTP client, refusing the redirects
// net/http hands back as an answer without asking the client's policy.
//
// **The library takes any 3xx for a call that went well.** A standby never passes
// a restore on: it answers 307, for the client to send the file to the active
// node itself. net/http asks about no 307 whose request has a body it can read
// only once, which a restore's file is, and returns the answer as it came. So the
// restore of a Vault that had read nothing was reported done.
type answers struct {
	http.RoundTripper
	req plugin.Request
}

func (t answers) RoundTrip(sent *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(sent)
	if err != nil || resp.StatusCode < 300 || resp.StatusCode > 399 || asksPolicy(sent, resp) {
		return resp, err
	}
	_ = resp.Body.Close()
	to, err := resp.Location()
	if err != nil {
		return nil, view.Errorf("vault.redirect.refused", "%s answered %d, a redirect, and named no address to go to",
			reached(t.req), resp.StatusCode).
			WithHint("nothing was done: the service, or a proxy in front of it, sends that answer, and it is theirs to fix")
	}
	next := &http.Request{Method: sent.Method, URL: to, Response: resp}
	if err := service.Redirects.CheckRedirect(next, []*http.Request{sent}); err != nil {
		return nil, err
	}
	// Back to the address the call was given, which is followed for every other
	// call: what was sent is gone, and there is nothing to send there again.
	hint := "a load balancer answers this way when its own address is the nodes' api_addr and it picked a standby: "
	if t.req.Tunnel() != plugin.TunnelNone {
		hint += "give the profile a connection to the active node"
	} else {
		hint += "point " + t.req.Surface().SettingName("url") + " at the active node"
	}
	return nil, view.Errorf("vault.redirect.refused", "%s answered with a redirect back to itself, and a file is not sent twice",
		reached(t.req)).WithHint(hint)
}

// asksPolicy reports whether net/http asks its CheckRedirect about resp: one that
// names an address, and would not send again a body it cannot read twice.
func asksPolicy(sent *http.Request, resp *http.Response) bool {
	if resp.Header.Get("Location") == "" {
		return false
	}
	if resp.StatusCode == http.StatusTemporaryRedirect || resp.StatusCode == http.StatusPermanentRedirect {
		return sent.Body == nil || sent.Body == http.NoBody || sent.GetBody != nil
	}
	return true
}

// classify turns a client error into something an operator can act on: first
// what a Vault that answered said, by its status, and what never got an answer
// of Vault's in service's words.
func classify(err error, req plugin.Request) *view.Error {
	sf := req.Surface()
	// The Vault as its reader reaches it again, for a refusal the Vault
	// itself gave: through a forward the address is 127.0.0.1 and a port that
	// closed with the call, and the token it refused was the profile's, which
	// is the one thing the reader can change.
	answered := reached(req)

	var respErr *vaultapi.ResponseError
	if errors.As(err, &respErr) {
		// A TLS port's answer to a call in the clear, and a proxy's to one it did
		// not carry: neither is Vault refusing.
		if verr := service.AnswerRefusal(req, respErr.StatusCode, []byte(joinErrors(respErr))); verr != nil {
			return verr
		}
		switch respErr.StatusCode {
		case 403:
			return view.Errorf("vault.denied", "%s refused: %s", answered, joinErrors(respErr)).
				WithHint("the token's policy does not allow this, or the token itself is invalid — " +
					nextCall(req, "vault.token.status") + " shows what the current token can do")
		case 404:
			return view.Errorf("vault.notfound", "nothing at that path on %s", answered).
				WithHint("check the path and the mount — a KV v2 mount is not always named \"secret\"")
		case 400:
			return view.Errorf("vault.badrequest", "%s rejected the request: %s", answered, joinErrors(respErr)).
				WithHint("this is Vault refusing, not rta")
		case 412:
			return sealed(req, answered)
		}
		// **A sealed Vault answers every path 503 "Vault is sealed"**, and trying
		// again does not unseal it: it is told apart from the Vault that is failing.
		if respErr.StatusCode == http.StatusServiceUnavailable &&
			strings.Contains(strings.ToLower(joinErrors(respErr)), "sealed") {
			return sealed(req, answered)
		}
		hint := fmt.Sprintf("HTTP %d", respErr.StatusCode)
		if respErr.StatusCode >= http.StatusInternalServerError {
			hint += ": " + serverErrorHint
		}
		return view.Errorf("vault.request.failed", "%s: %s", answered, joinErrors(respErr)).WithHint(hint)
	}

	if errors.Is(err, vaultapi.ErrSecretNotFound) {
		return view.Errorf("vault.notfound", "nothing at that path on %s", answered).
			WithHint("check the path and the mount — a KV v2 mount is not always named \"secret\"")
	}

	// An answer, and none of Vault's: its own web pages, or those of a proxy that
	// signs somebody in, where a redirect within the address was followed to
	// them. The address was reached, and is what to change.
	var notJSON *json.SyntaxError
	if errors.As(err, &notJSON) {
		return view.Errorf("vault.response.malformed", "%s did not answer with the JSON expected", answered).
			WithHint(sf.SettingName("url") + " is Vault's own address, without the /ui its web pages are at, and what " +
				"answers there may be a proxy in front of it")
	}

	if verr := service.Refusal(req, err); verr != nil {
		return ofVault(verr, err, req)
	}
	// The reason alone: Go puts the address of the request before it, which a
	// redirect within the server may have signed.
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return view.Errorf("vault.conn.failed", "could not reach %s: %v", answered, err).
		WithHint(sf.SettingsHint("vault.seal.status"))
}

// ofVault is verr, service's refusal of err, with what service cannot know.
func ofVault(verr *view.Error, err error, req plugin.Request) *view.Error {
	var moved *plugin.RedirectRefusal
	// Service says RedirectHint of one refusal alone, a redirect to another
	// address met without a forward. A standby is as likely behind these: through
	// a forward, which lands on any node of the cluster, over an https:// address
	// whose nodes give one another an http:// one, and at a load balancer whose
	// own address the nodes give. Told only that the service redirects, the reader
	// was not told that the node to ask is the active one.
	if errors.As(err, &moved) && fromAStandby(moved.Reason, req) {
		return verr.WithHint(standbyNames + "; " + verr.Hint)
	}
	return verr
}

func fromAStandby(why plugin.RedirectReason, req plugin.Request) bool {
	return why == plugin.RedirectDowngrade || why == plugin.RedirectLoop ||
		why == plugin.RedirectElsewhere && req.Tunnel() != plugin.TunnelNone
}

// naming is verr naming input (view.Error.Input) when its code is one of codes,
// and verr as it was otherwise.
//
// **Named where the call is made, never in classify.** classify words a 404 or
// a 400 alike for every capability, and what it is about depends on what the
// call sent: the path a read found nothing at, the lease id a lookup was
// refused, the wrapping token an unwrap was refused — and on a write, a mount
// that is not there, which is the same 404 and no input the caller gave. Only
// the call site knows which, so it says, and says nothing where it cannot tell.
func naming(verr *view.Error, input string, codes ...string) *view.Error {
	if slices.Contains(codes, verr.Code) {
		return verr.WithInput(input)
	}
	return verr
}

// serverErrorHint is what a 5xx from a server is to its reader: a failure of the
// service, which no setting here changes, and one a second call may not meet.
const serverErrorHint = "the service is overloaded or restarting; retry"

// sealed is the refusal for a Vault that is sealed or not yet initialized.
func sealed(req plugin.Request, answered string) *view.Error {
	return view.Errorf("vault.sealed", "%s is sealed or not yet initialized", answered).
		WithHint(nextCall(req, "vault.seal.status") + " shows which")
}

// reachArgs points a call this one hands its reader at the Vault it reached
// (Service.ReachArgs), and at the namespace, which decides what the token was
// asked about. Never the token.
//
// **Without them, the status a refusal offers reads another Vault.** Pasted,
// "what the current token can do" was asked of whatever the configuration
// there named.
func reachArgs(req plugin.Request) []plugin.Arg { return service.ReachArgs(req, "namespace") }

// nextCall names capability id called with args and reachArgs, for a hint
// that sends its reader to it next, quoted for the sentence around it — or by
// its name alone when there is nothing to give, which reads better to an
// agent than a tool beside an empty object.
func nextCall(req plugin.Request, id string, args ...plugin.Arg) string {
	if call := spelledCall(req, id, args...); call != "" {
		return "`" + call + "`"
	}
	return req.Surface().CapabilityName(id)
}

// spelledCall is capability id called with args and reachArgs as req's
// surface spells it, unquoted, or "" when there is nothing to give.
func spelledCall(req plugin.Request, id string, args ...plugin.Arg) string {
	args = append(args, reachArgs(req)...)
	if len(args) == 0 {
		return ""
	}
	return req.Surface().Call(id, args...)
}

// trimmed is an input that holds no white space of its own, without what is
// round it: the line break a pipe ends with, the indent it was copied with. One
// that is nothing else was left out, whatever printed it, and is refused in the
// host's words for that.
func trimmed(c plugin.Capability, input string, req plugin.Request) (string, *view.Error) {
	if value := strings.TrimSpace(req.String(input)); value != "" {
		return value, nil
	}
	i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == input })
	return "", plugin.MissingInput(c, c.Inputs[i], req.Surface())
}

// dataHint says how data carries a secret's fields: on the CLI a flag repeated
// once per field, and elsewhere a list with one field per value.
func dataHint(sf plugin.Surface) string {
	if sf == plugin.SurfaceMCP || sf == plugin.SurfaceTUI {
		return "each value in " + sf.InputName("data") + " is one key=value pair, one per field"
	}
	return "each " + sf.InputName("data") + " is one key=value pair, repeated for more than one"
}

// reached names the Vault this call reached the way its reader reaches it
// again once the call is over (Request.Reached): the url is the input
// that names it.
func reached(req plugin.Request) string { return req.Reached(req.String("url")) }

// noAnswer is the refusal of a call Vault answered with no body. vault/api
// hands a 204 back as a nil secret and no error, and every handler that went
// on to read the secret's data panicked on it, taking the plugin's process with
// it. what is the call, as the message says it.
func noAnswer(req plugin.Request, what string) *view.Error {
	return view.Errorf("vault.answer.empty", "%s answered %s with nothing", reached(req), what).
		WithHint("Vault sends no body for a write a store kept, or a path that is no endpoint of this kind — " +
			"check the mount and the path")
}

// joinErrors renders a ResponseError's Errors slice the way Vault's own CLI
// does — one line, since a view.Error's Message is a line, not a list.
//
// Vault's own errors come in two shapes, and only one was a line. A rejected
// token is answered as one error holding a hashicorp/go-multierror's text —
// "2 errors occurred:", then each reason on a line of its own behind a tab and
// an asterisk — which went into the message with its newlines and tabs, and
// the first thing an agent read of a refused token was a list.
//
// An answer that is no JSON at all is a page, a proxy's most often, and the
// library hands the whole of it over as the one error: its start, on one line.
func joinErrors(respErr *vaultapi.ResponseError) string {
	if respErr.RawError && len(respErr.Errors) > 0 {
		if page := strings.Join(strings.Fields(respErr.Errors[0]), " "); page != "" {
			return format.Clip(page, 300)
		}
	}
	if len(respErr.Errors) == 0 || respErr.RawError {
		// ResponseError's own text is a paragraph — the request, the URL and
		// the code over several lines — for an answer that gave no reason.
		return fmt.Sprintf("HTTP status %d, with no reason given", respErr.StatusCode)
	}
	var reasons []string
	for _, e := range respErr.Errors {
		if !multiError.MatchString(e) {
			reasons = append(reasons, e)
			continue
		}
		for _, line := range strings.Split(e, "\n")[1:] {
			if reason := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*")); reason != "" {
				reasons = append(reasons, reason)
			}
		}
	}
	return strings.Join(reasons, "; ")
}

// multiError matches the first line of a go-multierror's text.
var multiError = regexp.MustCompile(`^\d+ errors? occurred:\n`)

// dataFields parses a repeated key=value input into a map, the shape every
// KV-writing capability here needs — the same convention `kubectl create
// secret generic --from-literal` uses, chosen because a Vault secret is a
// small document (several fields), not the single value builtin/kv stores,
// and plugin.Field has no map type to ask for one directly.
func dataFields(sf plugin.Surface, pairs []string) (map[string]interface{}, *view.Error) {
	data := make(map[string]interface{}, len(pairs))
	for i, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			// Where the entry is and never what it holds: an entry with no "="
			// is most often a value given without its key, which is the secret
			// itself, and a message is returned to the caller and written to the
			// agent ledger, which holds this input masked.
			return nil, view.Errorf("vault.data.invalid", "entry %d of %s is not key=value", i+1, sf.InputName("data")).
				WithHint(dataHint(sf)).WithInput("data")
		}
		data[key] = value
	}
	return data, nil
}
