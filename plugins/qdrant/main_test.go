package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fakeQdrant answers the REST paths these capabilities call, in Qdrant's own
// envelope, so a handler can be driven end to end without an instance. The
// recorded requests are the interesting half: what this plugin asks for is as
// much part of its behaviour as what it prints.
type fakeQdrant struct {
	*httptest.Server
	// bodies records each request's path and decoded body, in the order they
	// arrived. A read of several collections makes its requests at once, so the
	// handlers append through record and a test reads bodies once the call is over.
	bodies []recorded
	mu     sync.Mutex
}

func (f *fakeQdrant) record(rec recorded) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodies = append(f.bodies, rec)
}

type recorded struct {
	path string
	body map[string]any
}

func newFakeQdrant(t *testing.T, routes map[string]string) *fakeQdrant {
	t.Helper()
	f := &fakeQdrant{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// EscapedPath, not Path: Path is already decoded, so a name escaped
		// into one segment and a name that broke out of it look identical
		// there. What went over the wire is the thing being asserted.
		rec := recorded{path: r.URL.EscapedPath()}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&rec.body)
		}
		f.record(rec)

		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":{"error":"Not found"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeQdrant) lastBody(t *testing.T) map[string]any {
	t.Helper()
	if len(f.bodies) == 0 {
		t.Fatal("no request was made")
	}
	return f.bodies[len(f.bodies)-1].body
}

func req(t *testing.T, capID string, values map[string]any) plugin.Request {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == capID {
			return plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false)
		}
	}
	t.Fatalf("no capability %q", capID)
	return plugin.Request{}
}

func reqAt(t *testing.T, f *fakeQdrant, capID string, values map[string]any) plugin.Request {
	t.Helper()
	values["url"] = f.URL
	return req(t, capID, values)
}

// sdktest is the definition of "a correct plugin", and qdrant gets no
// exemption from it — the spelling rule among the others, which holds what
// every capability declares to the SDK's speller.
//
// Every read here is NoPreview, so the suite runs none of them. What it
// drives is the three writes, under --dry-run, and each names a collection
// no default supplies: without one the suite fails rather than report a
// pass for a capability it never ran.
func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleDryRunOffline, "qdrant.points.scroll",
			"classified write for what it discloses, so its dry run is the read"))
}

// conformanceInputs points every write at sdktest.Nowhere, so none of them
// reaches an instance. qdrant.points.scroll has no dry run of its own — it
// changes nothing, and reads under --dry-run as it does without — so left at
// the default endpoint it would read points out of whatever Qdrant the
// machine running the tests has; it connects to Nowhere instead, and is
// waived from RuleDryRunOffline for it. A dump's or a restore's dry run that
// stopped being dry would connect there too, and fail.
//
// The dump's file and the restore's fixture are inside dir, the directory
// the suite watches: a dry run that wrote the one or touched the other is
// caught where it happened. The fixture has bytes in it, because the
// restore looks at the file before its dry run says anything, and refuses
// one that is not there or is empty.
func conformanceInputs(dir string) map[string]map[string]any {
	conn := func(m map[string]any) map[string]any {
		m["url"] = "http://" + sdktest.Nowhere(dir)
		m["collection"] = "conformance"
		return m
	}
	fixture := filepath.Join(dir, "conformance.snapshot")
	_ = os.WriteFile(fixture, []byte("conformance"), 0o600)
	return map[string]map[string]any{
		"qdrant.points.scroll": conn(map[string]any{}),
		"qdrant.dump":          conn(map[string]any{"out": filepath.Join(dir, "qdrant.snapshot")}),
		"qdrant.restore":       conn(map[string]any{"file": fixture}),
	}
}

// Every shared connection input must be Local. These fields together name
// which instance a call reaches and as whom, and an MCP caller may not choose
// that — an agent that could would point rta at an instance of its own and
// have the host supply the operator's key beside it.
func TestEveryConnectionInputIsLocal(t *testing.T) {
	for _, f := range connFields() {
		if !f.Local {
			t.Errorf("%s: connection input is not Local — an MCP caller could redirect this call", f.Name)
		}
	}
}

// Where the service is has one name per shape across the plugins: `address`
// takes host[:port] and `url` takes a URL, so a profile's `set:` reads the
// same whichever plugin it fills and nobody needs the card to know which word
// this one chose. Written against the role the input declares rather than a
// list of names, so a destination added later is held to it the day it is added.
func TestTheDestinationInputIsNamedForItsRole(t *testing.T) {
	found := false
	for _, f := range connFields() {
		if f.Endpoint == plugin.EndpointNone {
			continue
		}
		found = true
		if f.Endpoint != plugin.EndpointURL || f.Name != "url" || f.Config != "url" {
			t.Errorf("the %s input is %q (config %q), want %q: it takes a URL, and that is the word the plugins share",
				f.Endpoint, f.Name, f.Config, "url")
		}
	}
	if !found {
		t.Error("no connection input declares where the instance is")
	}
}

func TestOnlySecretsUseEnvFallback(t *testing.T) {
	for _, f := range connFields() {
		if f.EnvFallback && f.Type != plugin.Secret {
			t.Errorf("%s: non-secret input declares EnvFallback (%s); a destination must come from a caller or config",
				f.Name, f.Type)
		}
	}
}

func TestEveryCapabilityIsNoPreview(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if !c.NoPreview {
			t.Errorf("%s: NoPreview = false, want true — every capability here reaches off the box", c.ID)
		}
	}
}

// **The line this plugin draws, pinned.** Only the capability that returns
// stored points is a write, and it needs a grant naming it. Everything else
// describes collections and returns none of their contents.
func TestOnlyThePointReadIsAWrite(t *testing.T) {
	want := map[string]struct {
		safety plugin.Safety
		grant  bool
	}{
		"qdrant.overview":        {plugin.Read, false},
		"qdrant.collection.list": {plugin.Read, false},
		"qdrant.collection.show": {plugin.Read, false},
		"qdrant.points.count":    {plugin.Read, false},
		"qdrant.points.scroll":   {plugin.Write, true},
		// The pair with no nameable blast radius: both refuse MCP outright,
		// so neither carries NeedsGrant — a grant that can never be exercised
		// over the surface grants gate would be a standing entry in `grant
		// list` that means nothing (keys.backup's line, via pg.dump).
		"qdrant.dump":    {plugin.Write, false},
		"qdrant.restore": {plugin.Destructive, false},
	}
	seen := map[string]bool{}
	for _, c := range Plugin().Capabilities {
		seen[c.ID] = true
		expect, ok := want[c.ID]
		if !ok {
			t.Errorf("%s: not accounted for in this test's table", c.ID)
			continue
		}
		if c.Safety != expect.safety {
			t.Errorf("%s: Safety = %s, want %s", c.ID, c.Safety, expect.safety)
		}
		if c.NeedsGrant != expect.grant {
			t.Errorf("%s: NeedsGrant = %v, want %v", c.ID, c.NeedsGrant, expect.grant)
		}
	}
	for id := range want {
		if !seen[id] {
			t.Errorf("%s: declared in this test's table but not in Plugin()", id)
		}
	}
}

func TestEveryCapabilityIsRunnableAndDescribed(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.Run == nil {
			t.Errorf("%s: no Run", c.ID)
		}
		if strings.TrimSpace(c.Description) == "" {
			t.Errorf("%s: no Description — `rta explain` has nothing to print", c.ID)
		}
		if !strings.HasPrefix(c.ID, Plugin().Name+".") {
			t.Errorf("%s: capability IDs must be namespaced by %q", c.ID, Plugin().Name)
		}
	}
}

// **Vectors are a second decision, and the default is no.**
//
// An embedding is not a hash: inversion attacks recover substantial parts of
// the source text from embeddings alone. So --vectors must default to off even
// inside the write tier, and the request this plugin sends has to reflect that
// — asking for them and then not printing them would still have read them.
func TestVectorsAreNotRequestedUnlessAskedFor(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{
		"/collections/docs/points/scroll": `{"result":{"points":[
			{"id":1,"payload":{"text":"hello"},"vector":[0.1,0.2,0.3]}
		],"next_page_offset":null}}`,
	})

	if _, err := runPointsScroll(context.Background(),
		reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs"})); err != nil {
		t.Fatal(err)
	}
	if got := f.lastBody(t)["with_vector"]; got != false {
		t.Errorf("with_vector = %v by default — an embedding is close to the source text, "+
			"so this must be asked for", got)
	}

	if _, err := runPointsScroll(context.Background(),
		reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs", "vectors": true})); err != nil {
		t.Fatal(err)
	}
	if got := f.lastBody(t)["with_vector"]; got != true {
		t.Errorf("with_vector = %v when --vectors was passed", got)
	}
}

// qdrant.points.scroll is the reveal of this plugin: the payloads come back as
// stored, and the grant naming the collection is the control. The vector is
// never whole in the answer — its column is the dimensions and the first
// components — so nothing here is a mask the grant would not lift.
func TestPayloadsComeBackAsStoredAndTheVectorIsOnlyASummary(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{
		"/collections/docs/points/scroll": `{"result":{"points":[
			{"id":1,"payload":{"text":"a support ticket","customer":"acme"},"vector":[0.1,0.2,0.3,0.4,0.5]}
		],"next_page_offset":null}}`,
	})
	v, err := runPointsScroll(context.Background(),
		reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs", "vectors": true}))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Redacted) != 0 {
		t.Errorf("the reveal masks %v", tbl.Redacted)
	}
	row := strings.Join(tbl.Rows[0], " | ")
	for _, want := range []string{"a support ticket", "acme", "5d"} {
		if !strings.Contains(row, want) {
			t.Errorf("row %q does not carry %q", row, want)
		}
	}
	if strings.Contains(row, "0.5") {
		t.Errorf("row %q carries a component past the first few: the whole vector is never handed back", row)
	}
}

// The declaration, the class, the grant and the scope are one decision, and
// what the descriptions say about the payloads is what the result does with
// them: it reveals, and says nothing about a mask.
func TestTheScrollIsADeclaredRevealAndNoDescriptionSaysItMasks(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID != "qdrant.points.scroll" {
			continue
		}
		if !c.Reveals || c.Safety != plugin.Write || !c.NeedsGrant || c.Scope != "collection" {
			t.Errorf("qdrant.points.scroll: Reveals=%v Safety=%s NeedsGrant=%v Scope=%q; want a reveal, write, granted, scoped to the collection",
				c.Reveals, c.Safety, c.NeedsGrant, c.Scope)
		}
		for _, text := range []string{c.Description, c.AgentText()} {
			if strings.Contains(text, "come back masked") || strings.Contains(text, "••••••") {
				t.Errorf("qdrant.points.scroll says its payloads are masked, and they are not: %.80s…", text)
			}
		}
		return
	}
	t.Fatal("qdrant.points.scroll is not declared")
}

// A collection name is caller-supplied and Qdrant accepts a wide range of
// them, so a raw concatenation is a path traversal: a name of "docs/cluster"
// would reach a different endpoint entirely, the shards of docs.
func TestCollectionNamesCannotEscapeTheirPath(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{})
	_, _ = runCollectionShow(context.Background(),
		reqAt(t, f, "qdrant.collection.show", map[string]any{"collection": "docs/cluster"}))

	if len(f.bodies) == 0 {
		t.Fatal("no request was made")
	}
	got := f.bodies[0].path
	if strings.Contains(got, "/cluster") {
		t.Fatalf("a collection name escaped its path: %q", got)
	}
	if got != "/collections/docs%2Fcluster" {
		t.Errorf("path = %q, want the name escaped into one segment", got)
	}
}

// Qdrant reports vector configuration two ways, and both are ordinary. A
// struct fitting one silently reports nothing for the other.
func TestBothVectorConfigShapesAreRead(t *testing.T) {
	single := describeVectors(map[string]any{"size": float64(1536), "distance": "Cosine"})
	if len(single) != 1 || !strings.Contains(single[0].Value, "1536 dimensions") {
		t.Errorf("unnamed vector config not read: %+v", single)
	}
	if !strings.Contains(single[0].Value, "Cosine") {
		t.Errorf("distance metric not read: %+v", single)
	}

	named := describeVectors(map[string]any{
		"text":  map[string]any{"size": float64(768), "distance": "Dot"},
		"image": map[string]any{"size": float64(512), "distance": "Euclid"},
	})
	if len(named) != 2 {
		t.Fatalf("named vector configs not read: %+v", named)
	}
	// Sorted, because a map's order would reshuffle the rows between calls.
	if named[0].Key != "vector image" || named[1].Key != "vector text" {
		t.Errorf("named vectors are not in a stable order: %+v", named)
	}
}

// Qdrant omits these fields entirely on a collection it has not finished
// loading. Rendering that as 0 would say the collection is empty when it is
// merely not ready — two states with very different next steps.
func TestAnUnreportedCountIsNotZero(t *testing.T) {
	if got := countText(nil); got != "not reported" {
		t.Errorf("countText(nil) = %q — an unloaded collection would read as empty", got)
	}
	zero := int64(0)
	if got := countText(&zero); got != "0" {
		t.Errorf("countText(0) = %q, want 0", got)
	}
}

// A point id is an unsigned 64-bit integer or a UUID, and it is the column
// everything else is matched against. Through a float64 it printed 1234567 as
// 1.234567e+06 and the largest id as a different one, and the cursor for the
// next page came back in the same form — which, sent back as a string, is a
// UUID that does not parse.
func TestPointIDsAndPayloadNumbersAreShownAsQdrantSentThem(t *testing.T) {
	f := newFakeQdrant(t, map[string]string{
		"/collections/docs/points/scroll": `{"result":{"points":[
			{"id":1234567,"payload":{"n":9007199254740993,"tags":["a&b"]}},
			{"id":18446744073709551615,"payload":{"n":1.5}},
			{"id":"8c0d3f5e-5f7a-4a55-9f1b-0c6e2a9d7b11","payload":{}}
		],"next_page_offset":1234568}}`,
	})
	v, err := runPointsScroll(context.Background(),
		reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs"}))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	col := func(name string) int {
		for i, c := range tbl.Columns {
			if c.Name == name {
				return i
			}
		}
		t.Fatalf("no %q column in %v", name, tbl.Columns)
		return -1
	}
	id, n, tags := col("ID"), col("n"), col("tags")
	for i, want := range []string{"1234567", "18446744073709551615", "8c0d3f5e-5f7a-4a55-9f1b-0c6e2a9d7b11"} {
		if got := tbl.Rows[i][id]; got != want {
			t.Errorf("row %d id = %q, want %q", i, got, want)
		}
	}
	if got := tbl.Rows[0][n]; got != "9007199254740993" {
		t.Errorf("payload n = %q, want every digit", got)
	}
	if got := tbl.Rows[0][tags]; got != `["a&b"]` {
		t.Errorf("payload tags = %q, want the ampersand as sent", got)
	}
	if tbl.Page == nil || tbl.Page.Next != "1234568" {
		t.Errorf("cursor = %+v, want 1234568", tbl.Page)
	}

	// And that cursor reaches the next page: an unsigned integer goes back
	// as a JSON number, a UUID as a string. A hand-typed 007 is the id 7,
	// not an encoder error before any request is made.
	for offset, want := range map[string]any{
		"1234568":                              float64(1234568),
		"007":                                  float64(7),
		"8c0d3f5e-5f7a-4a55-9f1b-0c6e2a9d7b11": "8c0d3f5e-5f7a-4a55-9f1b-0c6e2a9d7b11",
	} {
		if _, err := runPointsScroll(context.Background(),
			reqAt(t, f, "qdrant.points.scroll", map[string]any{"collection": "docs", "offset": offset})); err != nil {
			t.Fatal(err)
		}
		if got := f.lastBody(t)["offset"]; got != want {
			t.Errorf("offset %q was sent as %#v, want %#v", offset, got, want)
		}
	}
}

// The scroll keeps numbers as json.Number, so this is payloadCell's float64
// branch on its own: a value decoded the default way, where JSON's one
// number type makes every integer a float, still prints 42 rather than
// 4.2e+01 — a column nobody can match against anything.
func TestIntegerPayloadValuesDoNotRenderAsFloats(t *testing.T) {
	if got := payloadCell(float64(42)); got != "42" {
		t.Errorf("payloadCell(42) = %q, want 42", got)
	}
	if got := payloadCell(float64(1.5)); got != "1.5" {
		t.Errorf("payloadCell(1.5) = %q, want 1.5", got)
	}
	// Nested values are compact JSON rather than Go's map[a:1], which nothing
	// can parse and nobody writes.
	if got := payloadCell(map[string]any{"a": float64(1)}); got != `{"a":1}` {
		t.Errorf("payloadCell(map) = %q, want compact JSON", got)
	}
}

// A vector rendered in full fills a terminal with numbers nobody can read. The
// summary keeps the dimensionality, which is the part somebody is checking.
func TestVectorsRenderAsASummaryRatherThanThousandsOfFloats(t *testing.T) {
	raw := json.RawMessage(`[0.1,0.2,0.3,0.4,0.5]`)
	got := vectorSummary(raw)
	if !strings.HasPrefix(got, "5d") {
		t.Errorf("vectorSummary = %q, want the dimensionality first", got)
	}
	if strings.Count(got, ",") > 2 {
		t.Errorf("vectorSummary = %q — the whole vector was printed", got)
	}

	named := json.RawMessage(`{"text":[0.1,0.2],"image":[0.3]}`)
	if got := vectorSummary(named); !strings.Contains(got, "image:1d") || !strings.Contains(got, "text:2d") {
		t.Errorf("named vectors not summarised: %q", got)
	}
}

// 6334 is the gRPC port, one character from 6333, and it accepts the
// connection before failing to answer. Nothing about the resulting error says
// so, which is why the hint has to.
func TestTheGRPCPortMixupIsNamedInTheHint(t *testing.T) {
	r := req(t, "qdrant.overview", map[string]any{"url": "http://qdrant.internal:6334"})
	got := malformed(r)
	if !strings.Contains(got.Hint, "6334") {
		t.Errorf("the hint does not mention the gRPC port: %q", got.Hint)
	}
}

// A name DNS cannot resolve is that, and not a port nothing listens on. The
// HTTP client wraps a failed lookup in a *net.OpError inside a *url.Error,
// and the refused-dial check, read first, answered "nothing is listening on
// nonexistent.invalid:6333" and named the gRPC port, when the name was the
// problem.
func TestANameDNSCannotResolveIsNotReadAsNothingListening(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "http://qdrant.internal:6333/",
		Err: &stdnet.OpError{Op: "dial", Net: "tcp",
			Err: &stdnet.DNSError{Err: "no such host", Name: "qdrant.internal", IsNotFound: true}}}
	verr := classify(err, req(t, "qdrant.overview", map[string]any{"url": "http://qdrant.internal:6333"}))
	if verr.Code != "qdrant.host.unknown" {
		t.Errorf("code = %s, want qdrant.host.unknown: %s", verr.Code, verr.Message)
	}
}

// A failed dial is read by the operating system's error it carries, not by the
// *net.OpError every failed dial is: a host no route reaches is not a port
// nobody is on, a reset reached no port that refused it, and a dial that
// timed out is a timeout. Text that lost its errno is read by its words.
func TestADialIsReadByTheErrorItCarries(t *testing.T) {
	r := req(t, "qdrant.overview", map[string]any{"url": "http://10.0.0.9:6333"})
	wrap := func(err error) error { return &url.Error{Op: "Get", URL: "http://10.0.0.9:6333/", Err: err} }
	dial := func(errno syscall.Errno) error {
		return wrap(&stdnet.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)})
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"a refused port", dial(syscall.ECONNREFUSED), "qdrant.conn.refused"},
		{"no route to the host", dial(syscall.EHOSTUNREACH), "qdrant.conn.unreachable"},
		{"a network this machine is not on", dial(syscall.ENETUNREACH), "qdrant.conn.unreachable"},
		{"a connection reset", wrap(&stdnet.OpError{Op: "read", Net: "tcp",
			Err: os.NewSyscallError("read", syscall.ECONNRESET)}), "qdrant.conn.failed"},
		{"a dial that timed out", wrap(&stdnet.OpError{Op: "dial", Net: "tcp", Err: timeoutError{}}), "qdrant.timeout"},
		{"a refusal flattened into text", wrap(errors.New("dial tcp 10.0.0.9:6333: connect: " +
			syscall.ECONNREFUSED.Error())), "qdrant.conn.refused"},
	} {
		got := classify(tc.err, r)
		if got.Code != tc.want {
			t.Errorf("%s: classified %s %q, want %s", tc.name, got.Code, got.Message, tc.want)
		}
		if got.Code == "qdrant.conn.unreachable" && !strings.Contains(got.Message, "10.0.0.9:6333") {
			t.Errorf("%s: %q does not name the endpoint", tc.name, got.Message)
		}
	}
}

// timeoutError is a net.Error that timed out, as a dial's deadline reports.
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// Go's own verifier types three of its refusals, and a certificate that fails
// any of them is named for why: an unknown issuer is the CA to name, a name it
// is not for and a date it is not valid on are each the certificate's own
// reason, quoted in the verifier's words. The verdicts only a Mac's system
// verifier gives, untyped, are verdicts_test.go's.
func TestACertificateThatFailsVerificationIsNamedForWhy(t *testing.T) {
	r := req(t, "qdrant.overview", map[string]any{"url": "http://qdrant.internal:6333"})
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"Go's own verifier", x509.UnknownAuthorityError{}, "qdrant.tls.untrusted"},
		{"a name it is not for", x509.HostnameError{Certificate: &x509.Certificate{}, Host: "qdrant.internal"},
			"qdrant.tls.name"},
		{"a date it is not valid on", x509.CertificateInvalidError{Cert: &x509.Certificate{}, Reason: x509.Expired},
			"qdrant.tls.rejected"},
	} {
		err := &url.Error{Op: "Get", URL: "https://qdrant.internal:6333/",
			Err: &tls.CertificateVerificationError{Err: tc.err}}
		got := classify(err, r)
		if got.Code != tc.want {
			t.Errorf("%s: classified %s, want %s", tc.name, got.Code, tc.want)
		}
		if got.Code == "qdrant.tls.rejected" && !strings.Contains(got.Message, tc.err.Error()) {
			t.Errorf("%s: %q does not quote the verdict", tc.name, got.Message)
		}
	}
}

// A Qdrant that speaks only TLS answers a plain-HTTP request with the alert
// that refuses it, which Go's client quotes as a malformed response: the
// answer names the scheme, and where it is chosen — in the url, and through a
// forward with tunnel-tls on the profile's connection, since the host writes
// the url there.
func TestPlainHTTPToAPortThatSpeaksOnlyTLSNamesTheScheme(t *testing.T) {
	// What Go's client makes of the alert a TLS-only Qdrant answers a
	// plain-HTTP request with: the record's bytes, quoted as a response line.
	alert := strconv.Quote(string([]byte{0x15, 0x03, 0x03, 0x00, 0x02, 0x02, 0x50}))
	err := &url.Error{Op: "Get", URL: "http://127.0.0.1:54321/collections",
		Err: errors.New("net/http: HTTP/1.x transport connection broken: malformed HTTP response " + alert)}
	for _, tc := range []struct {
		name    string
		profile string
		tunnel  plugin.Tunnel
		sf      plugin.Surface
		hint    string
	}{
		{"reached directly", "", plugin.TunnelNone, plugin.SurfaceCLI,
			"an https:// URL is what makes the call TLS: --url names the scheme"},
		{"reached directly, by an agent", "", plugin.TunnelNone, plugin.SurfaceMCP,
			"the operator's `url` setting names the scheme"},
		{"through a forward", "lab", plugin.TunnelKube, plugin.SurfaceCLI, "`tunnel-tls: true` on that connection"},
	} {
		r := req(t, "qdrant.overview", map[string]any{"url": "http://127.0.0.1:54321"}).
			WithProfile(tc.profile, tc.tunnel).WithSurface(tc.sf)
		got := classify(err, r)
		if got.Code != "qdrant.tls.expected" || !strings.Contains(got.Hint, tc.hint) {
			t.Errorf("%s: %s %q / %q, want qdrant.tls.expected naming %q", tc.name, got.Code, got.Message,
				got.Hint, tc.hint)
		}
		// Where the call went, said once: the endpoint or the profile and its
		// forward, never one wrapped in the parentheses of the other.
		want := "this call reached http://127.0.0.1:54321 in the clear, and it speaks only TLS"
		if tc.profile != "" {
			want = "this call reached profile lab (through its kube: forward) in the clear, and it speaks only TLS"
		}
		if got.Message != want {
			t.Errorf("%s: message = %q, want %q", tc.name, got.Message, want)
		}
	}
	// With TLS on the answer was never plain HTTP's, whatever it quotes.
	r := req(t, "qdrant.overview", map[string]any{"url": "https://127.0.0.1:54321"})
	if got := classify(err, r); got.Code == "qdrant.tls.expected" {
		t.Errorf("a call over TLS was told it spoke plain HTTP: %q", got.Message)
	}
}

// The same, from the real client: a listener that answers whatever it is sent
// with a TLS alert record, as rustls does a plain-HTTP request, is read as the
// scheme, so the words Go's client quotes the alert in are the ones matched.
func TestAnAlertForAPlainHTTPRequestIsReadAsTheScheme(t *testing.T) {
	l, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = c.Read(make([]byte, 4096))
			_, _ = c.Write([]byte{0x15, 0x03, 0x03, 0x00, 0x02, 0x02, 0x32})
			_ = c.Close()
		}
	}()
	_, verr := collectionTable(context.Background(), req(t, "qdrant.collection.list",
		map[string]any{"url": "http://" + l.Addr().String()}))
	if verr == nil || verr.Code != "qdrant.tls.expected" {
		t.Fatalf("got %+v, want qdrant.tls.expected", verr)
	}
}

// A certificate's names are the server's to choose, and a verdict quotes
// them: one valid for "connection refused" or "no route to host" alone, or
// a revoked one the system names so, is still a certificate that does not
// verify — never a port nothing listens on or a host no route reaches, as
// the dial's words, read first, would have had it.
func TestACertificatesOwnNamesAreNeverReadAsTheDialsFailure(t *testing.T) {
	sdktest.VerifierSystem(t, "darwin")
	r := req(t, "qdrant.overview", map[string]any{"url": "http://qdrant.internal:6333"})
	named := func(dnsName string) error {
		return &tls.CertificateVerificationError{Err: x509.HostnameError{
			Certificate: &x509.Certificate{DNSNames: []string{dnsName}}, Host: "qdrant.internal"}}
	}
	for _, tc := range []struct {
		verdict error
		want    string
	}{
		{named(syscall.ECONNREFUSED.Error()), "qdrant.tls.name"},
		{named(syscall.EHOSTUNREACH.Error()), "qdrant.tls.name"},
		{sdktest.SystemVerdict(syscall.ECONNREFUSED.Error(), sdktest.VerdictRevoked), "qdrant.tls.rejected"},
	} {
		err := &url.Error{Op: "Get", URL: "https://qdrant.internal:6333/", Err: tc.verdict}
		if got := classify(err, r); got.Code != tc.want {
			t.Errorf("%v: classified %s %q, want %s", tc.verdict, got.Code, got.Message, tc.want)
		}
	}
}

// Each HTTP failure must produce a distinct code and a hint naming the next
// step. A 401 against an instance with no key configured is the one people
// actually hit, and it fails the same way as a wrong key.
func TestHTTPFailuresAreClassified(t *testing.T) {
	r := req(t, "qdrant.overview", map[string]any{"url": "http://qdrant.internal:6333"})
	forwarded := req(t, "qdrant.overview", map[string]any{"url": "http://127.0.0.1:41233"}).
		WithProfile("prod", plugin.TunnelKube)
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusInternalServerError} {
		got := classifyStatus(code, []byte(`{"status":{"error":"detail here"}}`), forwarded)
		if !strings.Contains(got.Message, "profile prod (through its kube: forward)") ||
			strings.Contains(got.Message, "41233") {
			t.Errorf("%d: message = %q, want the profile and its forward, not the forward's end", code, got.Message)
		}
	}
	if got := malformed(forwarded).Message; !strings.Contains(got, "profile prod (through its kube: forward)") ||
		strings.Contains(got, "41233") {
		t.Errorf("malformed: message = %q, want the profile and its forward, not the forward's end", got)
	}
	cases := []struct {
		code int
		want string
	}{
		{http.StatusUnauthorized, "qdrant.auth.failed"},
		{http.StatusForbidden, "qdrant.denied"},
		{http.StatusNotFound, "qdrant.notfound"},
		{http.StatusTooManyRequests, "qdrant.ratelimited"},
		{http.StatusServiceUnavailable, "qdrant.unavailable"},
		{http.StatusInternalServerError, "qdrant.request.failed"},
	}
	for _, c := range cases {
		got := classifyStatus(c.code, []byte(`{"status":{"error":"detail here"}}`), r)
		if got.Code != c.want {
			t.Errorf("%d classified as %q, want %q", c.code, got.Code, c.want)
		}
		if strings.TrimSpace(got.Hint) == "" {
			t.Errorf("%d has no hint — the code alone does not say what to do next", c.code)
		}
	}
}

// What Qdrant 1.19 answers a JWT scoped to one collection when it asks for the
// cluster's own state: the credential is known, so telling its holder to set
// the key again sends them round a loop.
func TestAForbiddenTokenIsNotToldToSetItsKeyAgain(t *testing.T) {
	r := req(t, "qdrant.overview", map[string]any{"url": "http://qdrant.internal:6333"})
	got := classifyStatus(http.StatusForbidden, []byte(`{"status":{"error":"Forbidden: Global access is required"},"time":0.000027625}`), r)
	if got.Code != "qdrant.denied" || !strings.Contains(got.Message, "Global access is required") {
		t.Errorf("403 = %s %q", got.Code, got.Message)
	}
	if strings.Contains(got.Hint, "api-key") || !strings.Contains(got.Hint, "global access") {
		t.Errorf("hint = %q", got.Hint)
	}
	if rejected := classifyStatus(http.StatusUnauthorized, []byte(`Invalid API key or JWT`), r); rejected.Code != "qdrant.auth.failed" {
		t.Errorf("401 = %s", rejected.Code)
	}
}

// A rejected key is answered with where it is read from, not with a verb. The
// hint said `set $RTA_QDRANT_API_KEY`, which a reader with a host environment
// can do and an agent, which has none and passes no key, cannot; pg and mysql
// settled this the other way and qdrant kept the old form.
func TestARejectedKeyNamesWhereItIsReadFromForEverySurface(t *testing.T) {
	for _, tc := range []struct {
		surface plugin.Surface
		profile string
		want    string
	}{
		{plugin.SurfaceCLI, "", "the API key is read from $RTA_QDRANT_API_KEY or --api-key"},
		{plugin.SurfaceMCP, "", "the API key is read from $RTA_QDRANT_API_KEY or the operator's `api-key` setting"},
		// Through a profile it is read under the profile's name, and not the plugin's.
		{plugin.SurfaceCLI, "prod", "the API key is read from $RTA_PROFILE_PROD_API_KEY or --api-key"},
	} {
		r := req(t, "qdrant.overview", map[string]any{"url": "http://qdrant.internal:6333"}).WithSurface(tc.surface).
			WithProfile(tc.profile, plugin.TunnelNone)
		got := classifyStatus(http.StatusUnauthorized, []byte(`Invalid API key or JWT`), r)
		if !strings.Contains(got.Hint, tc.want) {
			t.Errorf("%s: hint = %q, want %q in it", tc.surface, got.Hint, tc.want)
		}
	}
}

// Qdrant puts the reason in the body and it is usually the useful half, but
// some of these run to kilobytes.
func TestErrorDetailIsExtractedAndBounded(t *testing.T) {
	got := qdrantErrorText([]byte(`{"status":{"error":"Collection ` + "`x`" + ` does not exist"}}`))
	if !strings.Contains(got, "does not exist") {
		t.Errorf("the reason was dropped: %q", got)
	}
	long := qdrantErrorText([]byte(strings.Repeat("x", 5000)))
	if len(long) > 320 {
		t.Errorf("an unbounded body reached the error: %d chars", len(long))
	}
	if got := qdrantErrorText(nil); got != "no detail given" {
		t.Errorf("an empty body produced %q", got)
	}
}

// A response body is attacker-controlled in the sense that matters here:
// whatever is at that endpoint decides how much to send. An unbounded ReadAll
// is how a wrong endpoint — or a hostile one — becomes an out-of-memory rather
// than an error message.
func TestAResponseIsNeverReadWithoutABound(t *testing.T) {
	original := maxResponseBytes
	maxResponseBytes = 512
	t.Cleanup(func() { maxResponseBytes = original })

	// Far more than the lowered bound, and valid JSON up to the cut so that a
	// failure here is the bound working rather than the parser giving up.
	huge := `{"result":{"collections":[` +
		strings.Repeat(`{"name":"padding-padding-padding"},`, 200) +
		`{"name":"last"}]}}`
	f := newFakeQdrant(t, map[string]string{"/collections": huge})

	var out collectionsResponse
	verr := get(context.Background(), reqAt(t, f, "qdrant.collection.list", map[string]any{}), "/collections", &out)
	if verr == nil {
		t.Fatalf("a %d-byte body was read whole under a %d-byte bound", len(huge), maxResponseBytes)
	}
	// It fails as malformed, which is correct: a truncated body is not JSON.
	// The point is that it fails rather than allocating whatever it was sent.
	if verr.Code != "qdrant.response.malformed" {
		t.Errorf("code = %q, want the truncated body to be reported as malformed", verr.Code)
	}
}

// **The single-vector shape has "size" holding a number, not an object.**
//
// Qdrant reports one unnamed vector as {"size": n, "distance": "..."} and
// named vectors as {"<name>": {"size": ...}, ...}. Telling them apart on
// the presence of a "size" key alone meant a collection with a vector
// actually named "size" was read as the first shape: the map itself was
// described as one vector, and every named vector in it vanished from the
// output with nothing to say they had.
func TestAVectorNamedSizeIsStillANamedVector(t *testing.T) {
	pairs := describeVectors(map[string]any{
		"size":  map[string]any{"size": float64(768), "distance": "Cosine"},
		"title": map[string]any{"size": float64(384), "distance": "Dot"},
	})
	var keys []string
	for _, p := range pairs {
		keys = append(keys, p.Key)
	}
	if len(pairs) != 2 {
		t.Fatalf("pairs = %v, want one per named vector", keys)
	}
	for _, want := range []string{"vector size", "vector title"} {
		var found bool
		for _, k := range keys {
			if k == want {
				found = true
			}
		}
		if !found {
			t.Errorf("no %q among %v", want, keys)
		}
	}
}

// And the genuine single-vector shape still reads as one vector.
func TestAnUnnamedVectorIsStillTheSingleShape(t *testing.T) {
	pairs := describeVectors(map[string]any{"size": float64(768), "distance": "Cosine"})
	if len(pairs) != 1 || pairs[0].Key != "vectors" {
		t.Fatalf("pairs = %+v, want the single unnamed vector", pairs)
	}
}
