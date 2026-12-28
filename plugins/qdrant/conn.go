package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to Qdrant's REST API: its settings, the client a
// call goes through and the words for a call that never got an answer are the
// SDK's. What is left here is Qdrant's own: what an answer it did give means,
// what only somebody who knows the product adds to a failure (classify), and
// how long a snapshot may take.
var service = plugin.Service{
	Namespace:     "qdrant",
	Product:       "Qdrant",
	Reach:         plugin.EndpointURL,
	Switch:        plugin.TLSByScheme,
	Default:       "http://127.0.0.1:6333",
	Port:          6333,
	PortHint:      "Qdrant listens on 6333 by default; 6334 is its gRPC port, which will not answer this",
	RedirectCause: "Qdrant's API sends no redirect of its own, so a proxy in front of it sent this one",
	// A server asked to write a snapshot, or to recover a collection from one,
	// answers once that is done, which takes as long as the collection is large.
	// Every other request is given up on by its own context (call).
	ResponseTimeout: plugin.NoTimeout,
}

// connFields are the inputs every capability here shares.
//
// Every one is Local, and that is the security property rather than a detail.
// Together they name which instance this call reaches and as whom, and an MCP
// caller may not choose that: caller values resolve above config and above the
// host's own environment, so an agent that could set `url` would point rta at
// an instance of its own and have the host supply $RTA_QDRANT_API_KEY beside
// it. Config still fills these and a person at a terminal still passes them as
// ordinary flags.
func connFields() []plugin.Field {
	fields := service.Fields()
	for i := range fields {
		switch fields[i].Name {
		case "url":
			// The whole of it by example, since this is also what a configuration
			// that still says `address` and `tls` is told to write (Plugin.Renamed).
			// And the port, because Qdrant serves REST on 6333 and gRPC on 6334, one
			// character away, and the failure of the one names neither port nor
			// protocol.
			fields[i].Help += " — the REST API's, port included, such as https://qdrant.internal:6333; the gRPC " +
				"port, 6334, does not answer it"
		}
	}
	return append(fields, plugin.Field{Name: "api-key", Type: plugin.Secret, Local: true, EnvFallback: true,
		Help: "API key, for an instance that requires one"})
}

// requestTimeout bounds every call. Qdrant answers most of these instantly,
// and the ones that do not — a count over a large collection without an index
// — are the ones where waiting forever is the wrong behaviour.
const requestTimeout = 30 * time.Second

// overviewTimeout is how long a request of the overview is allowed, in place of
// requestTimeout. The overview asks for the instance, its cluster and its
// collections' status, which a Qdrant answers from memory; none of it is a count
// over a large collection, which is what the thirty seconds is for. An instance
// that took the connection and never answered held the page for thirty-one, and
// a tile for as long again at every refresh.
//
// Each request's, and not the page's: the overview reads up to a hundred
// collections one at a time, and their sum over a slow link is no fault of an
// instance that answers every one. A variable so a test need not wait ten
// seconds to see it given up on.
var overviewTimeout = 10 * time.Second

// get issues one REST call and decodes Qdrant's envelope into out.
//
// Qdrant wraps every answer in {"result": ..., "status": ..., "time": ...},
// so decoding straight into the caller's type would silently produce a zero
// value. The envelope is unwrapped here, once, rather than at each call site.
func get(ctx context.Context, req plugin.Request, path string, out any) *view.Error {
	return call(ctx, req, http.MethodGet, path, nil, out)
}

func post(ctx context.Context, req plugin.Request, path string, body, out any) *view.Error {
	return call(ctx, req, http.MethodPost, path, body, out)
}

// getRaw is for the one endpoint that has no envelope. Qdrant's root answers
// {"title": ..., "version": ...} directly, so decoding it through get would
// look for a "result" that is not there and quietly produce a zero value.
func getRaw(ctx context.Context, req plugin.Request, path string, out any) *view.Error {
	return call(ctx, req, http.MethodGet, path, nil, rawTarget{out})
}

// rawTarget marks a decode target as already-unwrapped, so call can tell the
// two shapes apart without a second parameter that every other caller would
// have to pass.
type rawTarget struct{ into any }

func call(ctx context.Context, req plugin.Request, method, path string, body, out any) *view.Error {
	timeout := requestTimeout
	if d, ok := ctx.Value(requestTimeoutKey{}).(time.Duration); ok {
		timeout = d
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return slowCall(ctx, req, method, path, body, out)
}

// requestTimeoutKey carries, on a context, the time each request made under it
// is allowed in place of requestTimeout. A value on the context and not a
// parameter, because the requests of the overview are made by helpers the
// collection listing shares (fetchCluster, collectionTableIn), and a listing is
// not held to what the overview is.
type requestTimeoutKey struct{}

// boundedTo is ctx with every request made under it held to d.
func boundedTo(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, requestTimeoutKey{}, d)
}

// slowCall is call without the requestTimeout bound. The snapshot operations
// behind qdrant.dump run for as long as the collection is large — creating a
// snapshot walks every segment, and 30 seconds is the bound for API chatter,
// not for work proportional to the data. The operator's own interrupt still
// cancels through ctx.
func slowCall(ctx context.Context, req plugin.Request, method, path string, body, out any) *view.Error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return view.Errorf("qdrant.request.invalid", "%v", err)
		}
		reader = bytes.NewReader(encoded)
	}

	httpReq, verr := newRequest(ctx, req, method, path, reader)
	if verr != nil {
		return verr
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}

	client, verr := httpClient(ctx, req)
	if verr != nil {
		return verr
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return classify(err, req)
	}
	defer func() { _ = resp.Body.Close() }()

	// Bounded read. A response body is attacker-controlled in the sense that
	// matters here — whatever is at that endpoint decides how much to send —
	// and an unbounded ReadAll is how a wrong endpoint becomes an out-of-memory.
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return classify(err, req)
	}
	if resp.StatusCode >= 300 {
		return classifyStatus(resp.StatusCode, payload, req)
	}

	if raw, ok := out.(rawTarget); ok {
		if err := json.Unmarshal(payload, raw.into); err != nil {
			return malformed(req)
		}
		return nil
	}

	var envelope struct {
		Result json.RawMessage `json:"result"`
		Status any             `json:"status"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return malformed(req)
	}
	if out != nil && len(envelope.Result) > 0 {
		if err := json.Unmarshal(envelope.Result, out); err != nil {
			return view.Errorf("qdrant.response.unexpected", "could not read the answer: %v", err).
				WithHint("this may be a Qdrant version whose response shape has moved")
		}
	}
	return nil
}

// newRequest builds one authenticated request against the configured
// endpoint — the address, the Accept header and the api-key in one place, so
// the JSON path above and the snapshot transfers in dump.go and restore.go
// cannot drift on any of them. path is joined to url as it is written, a path
// of url's own before it, which is where a proxy serves an instance beside
// other things.
func newRequest(ctx context.Context, req plugin.Request, method, path string,
	body io.Reader) (*http.Request, *view.Error) {
	// Every request is made here, so the names no caller checked are too: those
	// of a listing's collections, and that of a snapshot, the instance's own.
	at, _, _ := strings.Cut(path, "?")
	for escaped := range strings.SplitSeq(at, "/") {
		if escaped == "" {
			continue
		}
		// What does not unescape is no address, and is refused below.
		name, _ := url.PathUnescape(escaped)
		if verr := notAStep(name); verr != nil {
			if name == req.String("collection") {
				return nil, verr.WithInput("collection")
			}
			return nil, verr
		}
	}
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, target.String()+path, body)
	if err != nil {
		return nil, view.Errorf("qdrant.request.invalid", "the address of this request does not parse")
	}
	httpReq.Header.Set("Accept", "application/json")
	if key := req.String("api-key"); key != "" {
		httpReq.Header.Set("api-key", key)
	}
	return httpReq, nil
}

// clientKey carries, on a context, the client the requests made under it go
// through (withClient). On the context for the reason requestTimeoutKey is: the
// requests are made by helpers the capabilities share.
type clientKey struct{}

// callClient is that client, or why the settings make none.
type callClient struct {
	http *http.Client
	verr *view.Error
}

// withClient is ctx for one run of a capability, whose requests all go through
// one client, and what lets go of its connections when the run is over.
//
// **One for the run and not one for each request.** The overview makes a
// request for every collection, and a client built for each would open a
// connection, and shake hands over TLS, a hundred times over for one page.
//
// **And none for longer than the run.** One process serves every profile and
// every caller, and a connection kept from one would carry another's request.
//
// What is wrong with the settings is kept for the first request to answer, so
// a run that refuses for a reason of its own, before it has asked anything,
// still answers with that.
func withClient(ctx context.Context, req plugin.Request) (context.Context, func()) {
	client, verr := service.HTTPClient(req)
	done := func() {}
	if verr == nil {
		done = client.CloseIdleConnections
	}
	return context.WithValue(ctx, clientKey{}, callClient{client, verr}), done
}

// httpClient is the client of the run ctx is of, or one of its own for a
// request made outside any.
func httpClient(ctx context.Context, req plugin.Request) (*http.Client, *view.Error) {
	if c, ok := ctx.Value(clientKey{}).(callClient); ok {
		return c.http, c.verr
	}
	return service.HTTPClient(req)
}

// endpoint is the address this call goes to, for a sentence and a receipt. A
// url that cannot be used is refused before anything is asked and never
// repeated, so here it is only named: what makes it unusable may be a password
// typed into it.
func endpoint(req plugin.Request) string {
	target, verr := service.Target(req)
	if verr != nil {
		return "the address in " + req.Surface().SettingName("url")
	}
	return target.String()
}

// reachArgs points a call this one hands its reader at the instance it reached
// (Service.ReachArgs), and never holds the api-key.
//
// **Without them, the call named reached another instance.** Pasted, it ran
// against whatever endpoint the configuration there names, and a collection
// "not found" was looked for again somewhere it was never going to be.
func reachArgs(req plugin.Request) []plugin.Arg { return service.ReachArgs(req) }

// nextCall names capability id called with args and reachArgs, for a hint
// that sends its reader to it next, quoted for the sentence around it — or by
// its name alone when there is nothing to give, which reads better to an
// agent than a tool beside an empty object.
func nextCall(req plugin.Request, id string, args ...plugin.Arg) string {
	sf := req.Surface()
	args = append(args, reachArgs(req)...)
	if len(args) == 0 {
		return sf.CapabilityName(id)
	}
	return "`" + sf.Call(id, args...) + "`"
}

// maxResponseBytes bounds one response. Points carry payloads and vectors, and
// a scroll over a collection of documents is genuinely large — this is a
// backstop against a wrong endpoint, not a working limit.
//
// A var rather than a const so a test can lower it and actually reach the
// bound. Filling 32 MB to prove a limit works is a slow test nobody runs, and
// an unreached bound is one nothing would notice the removal of.
var maxResponseBytes int64 = 32 << 20

// classifyStatus turns an HTTP failure into something an operator can act on.
// Qdrant puts a reason in the body, and it is usually the useful half.
func classifyStatus(code int, body []byte, req plugin.Request) *view.Error {
	// A TLS port's answer to a call in the clear, and a proxy's to one it did not
	// carry, are no answer of the API's.
	if verr := service.AnswerRefusal(req, code, body); verr != nil {
		return verr
	}
	where := req.Reached(endpoint(req))
	detail := qdrantErrorText(body)

	switch code {
	case http.StatusUnauthorized:
		return view.Errorf("qdrant.auth.failed", "%s rejected the credentials", where).
			// Where the key comes from rather than a verb telling the reader to
			// set one: these reads answer an agent too, which has no host
			// environment to set and no key to pass, since the bridge drops a
			// Local input given.
			WithHint("the API key is read from $" + plugin.LocalEnvVar("qdrant.overview", "api-key") + " or " +
				req.Surface().SettingName("api-key") +
				" — an instance started without an API key refuses one that is sent, too")
	case http.StatusForbidden:
		// A 401 is a key or token the instance does not know, and the hint above
		// is for it. A 403 is one it knows and will not let do this: a read-only
		// key asked to write, or a token scoped to collections asked for the
		// cluster's own state, which wants global access. Sent to set the key
		// again, somebody with the right key and the wrong access changed
		// nothing and read the same refusal.
		return view.Errorf("qdrant.denied", "%s: %s", where, detail).
			WithHint("the credentials are valid but their access does not cover this: the read-only API key " +
				"reads everything and writes nothing, and a JWT scoped to collections cannot read the cluster's " +
				"own state, which needs global access")
	case http.StatusNotFound:
		// Naming no input: this serves every request, and a 404 of the root or
		// the cluster is no collection's. The call that asked for one names it
		// (ofCollection).
		return view.Errorf("qdrant.notfound", "%s: %s", where, detail).
			WithHint(nextCall(req, "qdrant.collection.list") + " shows what is there")
	case http.StatusTooManyRequests:
		return view.Errorf("qdrant.ratelimited", "%s is rate limiting: %s", where, detail).
			WithHint("this is the instance's own limit, not rta's")
	case http.StatusServiceUnavailable:
		return view.Errorf("qdrant.unavailable", "%s is not serving: %s", where, detail).
			WithHint("a Qdrant loading a collection from disk answers this until it is ready")
	case http.StatusInternalServerError:
		if refused, ok := peerNotAnswering(detail, where); ok {
			return refused.WithHint(nextCall(req, "qdrant.overview") + " lists the peers and says which of them do " +
				"not answer. A collection with a shard on one cannot be read whole until it is back, or until " +
				"that shard has a replica on another peer")
		}
	}
	// A 5xx is the instance failing, which no setting here changes: the page of
	// every input sent its reader looking for a fault of their own.
	if code >= http.StatusInternalServerError {
		return view.Errorf("qdrant.request.failed", "%s returned %d: %s", where, code, detail).
			WithHint("the service is overloaded or restarting; retry")
	}
	return view.Errorf("qdrant.request.failed", "%s returned %d: %s", where, code, detail).
		WithHint(req.Surface().SettingsHint("qdrant.overview"))
}

// peerURIInFailure is the address of the peer a read could not connect to, in
// the failure the server quotes. Present when the connection was refused, and
// absent when the name no longer resolves, which quotes the lookup instead.
var peerURIInFailure = regexp.MustCompile(`Failed to connect to (\S+?), error`)

// peerNotAnswering is qdrant.peer.unreachable: the 500 a read that needs a
// shard held by a peer answers when it cannot reach that peer, which names a
// transport library's status and, for a refused connection only, the address.
// It is a fact about the cluster and not about the request, and "returned 500"
// with the page of every input as its hint sent its reader to settings that
// were fine. The page that says which peer is the overview's.
func peerNotAnswering(detail, where string) (*view.Error, bool) {
	if !strings.Contains(detail, "Tonic status error") || !strings.Contains(detail, "currently unavailable") {
		return nil, false
	}
	if m := peerURIInFailure.FindStringSubmatch(detail); m != nil {
		return view.Errorf("qdrant.peer.unreachable", "%s could not read from the peer at %s, which does not answer",
			where, m[1]), true
	}
	return view.Errorf("qdrant.peer.unreachable", "%s could not read from a peer that does not answer", where), true
}

// qdrantErrorText digs the message out of Qdrant's error envelope, falling
// back to the raw body. A truncated body is better than "unknown error", and
// the whole body is worse than either — some of these run to kilobytes.
func qdrantErrorText(body []byte) string {
	var envelope struct {
		Status struct {
			Error string `json:"error"`
		} `json:"status"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Status.Error != "" {
		return format.Clip(envelope.Status.Error, 300)
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "no detail given"
	}
	return format.Clip(text, 300)
}

// classify words a call that ended before an answer came back, as service does,
// and adds what only somebody who knows Qdrant can.
func classify(err error, req plugin.Request) *view.Error {
	verr := service.Refusal(req, err)
	if verr == nil {
		return unanswered(err, req)
	}
	if verr.Code == "qdrant.timeout" {
		return verr.WithHint(verr.Hint + "; a count or a scroll over a large collection with no index is one such " +
			"request: narrow it, or check the collection is indexed")
	}
	return verr
}

// unanswered is the failure service has no name for: by its reason alone, since
// Go puts the address it last asked before it, which a redirect within the
// server may have signed.
func unanswered(err error, req plugin.Request) *view.Error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return view.Errorf("qdrant.conn.failed", "could not reach %s: %v", req.Reached(endpoint(req)), err).
		WithHint(req.Surface().SettingsHint("qdrant.overview"))
}

// ofCollection is verr naming the collection input when it is the instance's
// 404 to a request for the collection the call named: Qdrant's "Collection
// doesn't exist", which the refusal's own hint already reads it as. Every
// capability here declares that input under that name.
func ofCollection(verr *view.Error) *view.Error {
	if verr != nil && verr.Code == "qdrant.notfound" {
		return verr.WithInput("collection")
	}
	return verr
}

// pathFor escapes a collection name into a URL path. A name is caller-supplied
// and Qdrant accepts a wide range of them, so a raw concatenation is a path
// traversal waiting to happen: a name of "../cluster" would reach a different
// endpoint entirely. What escaping does not settle, a name with a step in it, is
// refused where the request is made (notAStep).
func pathFor(format string, name string) string {
	return fmt.Sprintf(format, url.PathEscape(name))
}

// notAStep refuses a name an address reads as a step and not as a name.
//
// **Escaping does nothing for "." and "..".** A proxy in front of the instance
// resolves them as it would a file's path, and the snapshot of the collection
// ".." is then POST /snapshots, one of everything the instance holds. No escape
// says otherwise either: %2E%2E is the same step.
//
// Nor is an escaped "/" sure to stay one: a proxy that reads it as a "/" before it
// resolves the address finds the step inside a name too, and drops a "/" with no
// name beside it, so that "docs/" is the collection docs, which a grant of the
// folder docs/ does not cover. A "/" between two names is no step, and is sent as
// part of the name.
func notAStep(name string) *view.Error {
	if !slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool {
		return part == "" || part == "." || part == ".."
	}) {
		return nil
	}
	return view.Errorf("qdrant.collection.invalid", "%q names another place in an address and no collection", name).
		WithHint("a request for it could reach another part of the instance, so none is made")
}

// malformed is the answer when whatever is at that endpoint is not Qdrant. The
// hint names the likeliest cause rather than the likeliest-sounding one: 6334
// is the gRPC port, it is one character away from 6333, and it accepts the
// connection before failing to answer.
func malformed(req plugin.Request) *view.Error {
	return view.Errorf("qdrant.response.malformed", "%s did not answer with JSON", req.Reached(endpoint(req))).
		WithHint("Qdrant serves REST on 6333 and gRPC on 6334 — the gRPC port will not answer this")
}
