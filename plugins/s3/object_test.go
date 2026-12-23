package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// endpointOf turns an httptest.Server's URL into the host[:port] form the
// endpoint field takes — minio.New parses a bare authority, never a scheme
// (the scheme is the separate --tls bool).
func endpointOf(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	return srv.URL
}

// reqFor builds a resolved request for one capability against a fake
// endpoint, so a handler can be driven end to end without a live S3.
func reqFor(t *testing.T, capID, endpoint string, values map[string]any) plugin.Request {
	t.Helper()
	values["url"] = endpoint
	values["access-key"] = "test"
	values["secret-key"] = "test"
	return req(t, capID, values)
}

// A regression test for a real bug live testing caught.
//
// minio-go's GetObject is lazy: it validates the names, returns a *Object,
// and does not issue the HTTP request until the first Read. So the error
// that actually says "no such key" arrives from io.ReadAll, not from
// GetObject — and the first draft wrapped exactly that in its own
// view.Errorf("s3.object.read", ...), turning every real S3 error on this
// path (a missing key, a denied read, expired credentials) into one
// undifferentiated "reading bucket/key: ..." with no code to switch on and
// no hint. Only running it against a real MinIO surfaced it; the unit tests
// on classify passed the whole time, because classify was never reached.
func TestAMissingObjectIsClassifiedThroughTheLazyRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A bare 404 with no XML body: minio-go falls back to the HTTP
		// status and builds NoSuchKey itself when an object name is in
		// play, which is what a real S3 404 on a GET decodes to.
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	r := reqFor(t, "s3.object.get", endpointOf(t, srv), map[string]any{
		"bucket": "test-bucket", "key": "missing.txt",
	})
	_, err := runObjectGet(context.Background(), r)
	if err == nil {
		t.Fatal("a missing object returned no error")
	}
	verr := view.AsError(err, "x")
	if verr.Code != "s3.object.notfound" {
		t.Errorf("code = %q, want s3.object.notfound — the lazy read's error bypassed classify", verr.Code)
	}
	if verr.Hint == "" {
		t.Error("no hint")
	}
}

// The --out path reads through io.Copy rather than io.ReadAll and had the
// identical bug for the identical reason, so it gets its own case rather
// than trusting that one fix covered both.
func TestAMissingObjectIsClassifiedOnTheOutPathToo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	out := filepath.Join(t.TempDir(), "downloaded.txt")
	r := reqFor(t, "s3.object.get", endpointOf(t, srv), map[string]any{
		"bucket": "test-bucket", "key": "missing.txt", "out": out,
	})
	_, err := runObjectGet(context.Background(), r)
	if err == nil {
		t.Fatal("a missing object returned no error")
	}
	if verr := view.AsError(err, "x"); verr.Code != "s3.object.notfound" {
		t.Errorf("code = %q, want s3.object.notfound — io.Copy's error bypassed classify", verr.Code)
	}
}

// Every handler that reaches the network has to route its failure through
// classify, not just the ones that were remembered. This drives each one
// against a server that refuses everything and asserts the code is a real
// s3.* classification rather than whatever the library said — the check
// that would have caught the lazy-read bug in the first place, generalised
// so the next capability added here cannot quietly skip it.
func TestEveryHandlerClassifiesItsFailures(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	endpoint := endpointOf(t, srv)

	// Every capability, with just enough inputs to reach the network.
	cases := []struct {
		capID  string
		run    plugin.Handler
		values map[string]any
	}{
		{"s3.overview", runOverview, map[string]any{}},
		{"s3.bucket.list", runBucketList, map[string]any{}},
		{"s3.policy.get", runPolicyGet, map[string]any{"bucket": "test-bucket"}},
		{"s3.object.list", runObjectList, map[string]any{"bucket": "test-bucket"}},
		{"s3.object.show", runObjectShow, map[string]any{"bucket": "test-bucket", "key": "test-key"}},
		{"s3.object.get", runObjectGet, map[string]any{"bucket": "test-bucket", "key": "test-key"}},
		{"s3.object.set", runObjectSet, map[string]any{"bucket": "test-bucket", "key": "test-key", "value": "v"}},
		{"s3.object.copy", runObjectCopy, map[string]any{"bucket": "test-bucket", "key": "test-key", "dest-key": "test-key-2"}},
		{"s3.object.rename", runObjectRename, map[string]any{"bucket": "test-bucket", "key": "test-key", "dest-key": "test-key-2"}},
		{"s3.object.rm", runObjectRemove, map[string]any{"bucket": "test-bucket", "key": "test-key"}},
	}
	for _, tc := range cases {
		t.Run(tc.capID, func(t *testing.T) {
			r := reqFor(t, tc.capID, endpoint, tc.values)
			_, err := tc.run(context.Background(), r)
			if err == nil {
				t.Fatal("a refusing server produced no error")
			}
			verr := view.AsError(err, "unclassified")
			if !strings.HasPrefix(verr.Code, "s3.") {
				t.Fatalf("code = %q, want an s3.* code — this failure never went through classify", verr.Code)
			}
			// The generic transport-level fallbacks mean the error reached
			// classify but matched nothing S3-specific, which for a server
			// answering 403 means the response was not classified as such.
			if verr.Code == "s3.conn.failed" {
				t.Errorf("code = %q: a 403 response classified as a connection failure", verr.Code)
			}
		})
	}
}

// A removal looks for the object first only to say whether anything was
// there. A credential may hold s3:DeleteObject without s3:GetObject, which a
// HEAD needs, and that look refused is no reason to refuse the removal: it is
// sent, and answered as it was before anything looked.
func TestARemovalTheLookIsRefusedIsStillSentAndAnsweredRemoved(t *testing.T) {
	var deletes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			w.WriteHeader(http.StatusForbidden)
		case http.MethodDelete:
			deletes.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)

	v, err := runObjectRemove(t.Context(), reqFor(t, "s3.object.rm", endpointOf(t, srv),
		map[string]any{"bucket": "test-bucket", "key": "k"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.(view.Text).Body, "removed test-bucket/k"; got != want {
		t.Errorf("answer = %q, want %q", got, want)
	}
	if got := deletes.Load(); got != 1 {
		t.Errorf("%d removals were sent, want 1", got)
	}
}

// An object that is not text is dumped rather than printed. Printed, the
// renderer's control-character strip left an image as a few stray letters,
// in a terminal and in what an agent was handed alike; text is still printed
// exactly as stored.
func TestObjectGetDumpsWhatIsNotText(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"a PNG", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", "00000000  89 50 4e 47 0d 0a 1a 0a  00 00 00 0d 49 48 44 52  |.PNG........IHDR|"},
		{"text", "line one\nline two\n", "line one\nline two\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := objectGetBody(t, tc.body)
			if tc.name == "text" && body != tc.want {
				t.Errorf("text object = %q, want it exactly as stored", body)
			}
			if tc.name != "text" && !strings.Contains(body, tc.want) {
				t.Errorf("binary object =\n%s\nwant a dump holding %q", body, tc.want)
			}
		})
	}
}

// What an object is written in is said by its key, as a file's name says it, and the
// bytes are the ones that were stored.
func TestAnObjectIsDrawnInTheLanguageItsKeyNames(t *testing.T) {
	const body = "replicas: 3\n"
	for key, want := range map[string]view.Text{
		"charts/values.yaml": {Body: body, Syntax: "yaml"},
		"docs/README.md":     {Body: body, Markdown: true},
		"some/key":           {Body: body},
	} {
		if got := objectGet(t, key, body); got.Body != want.Body || got.Syntax != want.Syntax || got.Markdown != want.Markdown {
			t.Errorf("%s = %+v, want %+v", key, got, want)
		}
	}
}

// The dump is the answer an MCP caller gets too, and --out is Local, so a
// bound that slipped to the inline one would hand an agent four mebibytes of
// hex for a one-mebibyte image. The description promises the first 256
// bytes: sixteen lines, and a header that says the rest was left out.
func TestObjectGetDumpsOnlyTheFirst256Bytes(t *testing.T) {
	body := objectGetBody(t, "\x89PNG\r\n\x1a\n"+strings.Repeat("\x00", 1024))
	if header, _, _ := strings.Cut(body, "\n"); !strings.Contains(header, "the first 256 bytes shown") {
		t.Errorf("header = %q, want it to say only the first 256 bytes are shown", header)
	}
	if lines := strings.Count(body, "\n"); lines != 16 {
		t.Errorf("the dump has %d lines of hex, want 16", lines)
	}
}

// The description is the MCP tool's, and an agent plans around the bounds it
// states. It once borrowed http.get's, which shows 4 KiB of text and keeps a
// cut prefix of a body past 1 MiB, where this prints text whole up to 1 MiB
// and refuses anything larger. Each bound is read off the constant the
// handler holds, so a change to either side fails here rather than in what
// an agent was told.
func TestObjectGetDescribesItsOwnBounds(t *testing.T) {
	desc := s3ObjectGetCapability().Description
	for _, want := range []string{
		fmt.Sprintf("first %d bytes", maxDumped),
		fmt.Sprintf("up to %d MiB", maxInline>>20),
		fmt.Sprintf("up to %d MiB", maxPicture>>20),
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("the description never says %q, the bound the handler holds:\n%s", want, desc)
		}
	}
}

// The receipts of s3.object.get --out and s3.object.set name the size the
// way the set preview and every transfer receipt already do, through
// format.Bytes, which is also what keeps a one-byte object from being
// reported as "1 bytes".
func TestAOneByteObjectIsReportedAsOneByte(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The two headers minio-go refuses an object without.
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		w.Header().Set("ETag", `"9dd4e461268c8034f5c8564e155c67a6"`)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("x"))
		}
	}))
	defer srv.Close()

	out := filepath.Join(t.TempDir(), "one")
	v, err := runObjectGet(t.Context(), reqFor(t, "s3.object.get", endpointOf(t, srv),
		map[string]any{"bucket": "test-bucket", "key": "some/key", "out": out}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.(view.Text).Body, "wrote 1 B to "+out; got != want {
		t.Errorf("get receipt = %q, want %q", got, want)
	}

	v, err = runObjectSet(t.Context(), reqFor(t, "s3.object.set", endpointOf(t, srv),
		map[string]any{"bucket": "test-bucket", "key": "some/key", "value": "x"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.(view.Text).Body, "set test-bucket/some/key (1 B)"; got != want {
		t.Errorf("set receipt = %q, want %q", got, want)
	}
}

// objectGetBody is what s3.object.get prints for an object holding content.
func objectGetBody(t *testing.T, content string) string {
	t.Helper()
	return objectGet(t, "some/key", content).Body
}

func objectGet(t *testing.T, key, content string) view.Text {
	t.Helper()
	v, err := objectRead(t, key, content)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Text)
}

func objectRead(t *testing.T, key, content string) (view.View, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The two headers minio-go refuses an object without.
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		w.Header().Set("ETag", `"d41d8cd98f00b204e9800998ecf8427e"`)
		_, _ = w.Write([]byte(content))
	}))
	defer srv.Close()
	return runObjectGet(t.Context(), reqFor(t, "s3.object.get", endpointOf(t, srv),
		map[string]any{"bucket": "test-bucket", "key": key}))
}

// aPicture is the file of a small picture, with as many bytes after its end as asked:
// a decoder stops at the end, so it is the same picture, only heavier.
func aPicture(t *testing.T, padding int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	return b.String() + strings.Repeat("\x00", padding)
}

// A picture is shown as one, whatever its key ends in, and whole: a photograph is larger
// than any text worth printing.
func TestAnObjectThatIsAPictureIsShownAsOne(t *testing.T) {
	for name, content := range map[string]string{"small": aPicture(t, 0), "over the bound of a text": aPicture(t, maxInline)} {
		v, err := objectRead(t, "scans/page 1", content)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, ok := v.(view.Image)
		if !ok {
			t.Fatalf("%s: %T, want a picture", name, v)
		}
		if string(got.Data) != content {
			t.Errorf("%s: %d bytes, want the %d of the object as they are", name, len(got.Data), len(content))
		}
		if want := address("test-bucket", "scans/page 1"); got.Alt != want {
			t.Errorf("%s: alt = %q, want %q", name, got.Alt, want)
		}
	}
}

// Bytes that begin as a picture and are none are shown as bytes, and it says why they
// are not drawn.
func TestAPictureThatCannotBeReadIsShownAsItsBytes(t *testing.T) {
	got := objectGet(t, "broken.png", aPicture(t, 0)[:12])
	if !strings.Contains(got.Body, "12 bytes, not plain text") {
		t.Errorf("body = %q, want a dump", got.Body)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "core.image.unreadable" {
		t.Errorf("warnings = %+v, want why it is not drawn", got.Warnings)
	}
}

func TestAPictureOverTheBoundIsRefusedWithTheWayOut(t *testing.T) {
	_, err := objectRead(t, "huge.png", aPicture(t, maxPicture))
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "s3.object.toolarge" || !strings.Contains(verr.Message, "32.0 MiB") || !strings.Contains(verr.Hint, "--out") {
		t.Errorf("err = %+v, want it refused with the bound of a picture and --out", err)
	}
}
