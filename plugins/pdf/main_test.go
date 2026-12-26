package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/md5" //nolint:gosec // the PDF standard security handler, revision 2, is MD5 and RC4: a fixture, not protection
	"crypto/rc4" //nolint:gosec // as above
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// spec is a PDF for a test to write: one page per entry of pages, each
// holding that text ("" is a page with no text, as a scan has), with a
// title, padding to make it large, and the standard security handler.
type spec struct {
	pages []string
	title string
	pad   int // bytes of comment in the first page's content
	// height is how tall each page is, in points, 792 where it is 0; one is 612 wide.
	height int
	// marked puts a note drawn over the first page at noteAt, and a form's field
	// filled in at fieldAt, each a black box: what is on a page without being of
	// its content.
	marked bool
	// encrypted protects the PDF with the user password password ("" opens
	// without one, which is the protection most protected PDFs have).
	encrypted bool
	password  string
}

// Where a marked page has its note and its field, in points from its foot.
var noteAt, fieldAt = [4]int{100, 300, 150, 320}, [4]int{400, 300, 450, 320}

// padding is the standard security handler's password padding.
var padding = []byte{0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41, 0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA,
	0x01, 0x08, 0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80, 0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A}

func padded(pw string) []byte { return append([]byte(pw), padding...)[:32] }

func rc4With(key, data []byte) []byte {
	c, err := rc4.NewCipher(key) //nolint:gosec // see the import
	if err != nil {
		panic(err)
	}
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

// bytes writes s as a PDF: catalog, page tree, a Helvetica font, then a page
// and its content per page, and the cross-reference table PDFium checks.
func (s spec) bytes() []byte {
	var objs [][]byte
	obj := func(b []byte) int { objs = append(objs, b); return len(objs) }
	// The objects of a marked page come after the pages', in this order.
	note := 4 + 2*len(s.pages)
	field, box := note+1, note+2
	form, marks := "", ""
	if s.marked {
		form = fmt.Sprintf(" /AcroForm << /Fields [%d 0 R] >>", field)
		marks = fmt.Sprintf(" /Annots [%d 0 R %d 0 R]", note, field)
	}
	obj([]byte("<< /Type /Catalog /Pages 2 0 R" + form + " >>"))
	kids := make([]string, len(s.pages))
	for i := range s.pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj(fmt.Appendf(nil, "<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(s.pages)))
	obj([]byte("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"))

	id := []byte("0123456789abcdef")
	var key []byte
	var encrypt []byte
	if s.encrypted {
		// Algorithms 3, 2 and 4 of the PDF reference, revision 2.
		owner := md5.Sum(padded("owner")) //nolint:gosec // see the import
		o := rc4With(owner[:5], padded(s.password))
		p := make([]byte, 4)
		binary.LittleEndian.PutUint32(p, uint32(0xFFFFFFFC))
		k := md5.Sum(slicesConcat(padded(s.password), o, p, id)) //nolint:gosec // see the import
		key = k[:5]
		u := rc4With(key, padding)
		encrypt = fmt.Appendf(nil, "<< /Filter /Standard /V 1 /R 2 /O <%x> /U <%x> /P -4 >>", o, u)
	}
	for i, text := range s.pages {
		content := "q Q"
		if text != "" {
			content = "BT /F1 24 Tf 72 700 Td (" + text + ") Tj ET"
		}
		if i == 0 && s.pad > 0 {
			content = "%" + noise(s.pad) + "\n" + content
		}
		data := []byte(content)
		num := 5 + 2*i
		if key != nil {
			// Algorithm 1: each object's own key.
			k := md5.Sum(slicesConcat(key, []byte{byte(num), byte(num >> 8), byte(num >> 16), 0, 0})) //nolint:gosec // see the import
			data = rc4With(k[:10], data)
		}
		on := ""
		if i == 0 {
			on = marks
		}
		obj(fmt.Appendf(nil, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 %d] "+
			"/Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R%s >>", cmp.Or(s.height, 792), num, on))
		obj(append(append(fmt.Appendf(nil, "<< /Length %d >>\nstream\n", len(data)), data...), "\nendstream"...))
	}
	if s.marked {
		drawn := fmt.Sprintf("/F 4 /AP << /N %d 0 R >>", box)
		obj(fmt.Appendf(nil, "<< /Type /Annot /Subtype /Square /Rect %d %s >>", noteAt, drawn))
		obj(fmt.Appendf(nil, "<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (x) /Rect %d %s >>", fieldAt, drawn))
		const black = "0 g 0 0 50 20 re f"
		obj(fmt.Appendf(nil, "<< /Type /XObject /Subtype /Form /BBox [0 0 50 20] /Length %d >>\nstream\n%s\nendstream", len(black), black))
	}
	info, enc := 0, 0
	if s.title != "" && !s.encrypted {
		info = obj(fmt.Appendf(nil, "<< /Title (%s) >>", s.title))
	}
	if encrypt != nil {
		enc = obj(encrypt)
	}

	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R /ID [<%x> <%x>]", len(objs)+1, id, id)
	if info > 0 {
		fmt.Fprintf(&b, " /Info %d 0 R", info)
	}
	if enc > 0 {
		fmt.Fprintf(&b, " /Encrypt %d 0 R", enc)
	}
	fmt.Fprintf(&b, " >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return b.Bytes()
}

// noise is n characters a deflate stream cannot shrink much, so a padded PDF
// stays large once PDFium writes it compressed; seeded, so a run is the same
// every time.
func noise(n int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // padding for a fixture
	b := make([]byte, n)
	for i := range b {
		b[i] = alphabet[r.IntN(len(alphabet))]
	}
	return string(b)
}

func slicesConcat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func write(t *testing.T, dir, name string, s spec) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, s.bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func run(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, false)
}

// testHeapMiB is the heap-mib a call gets when it names none. PDFium is compiled
// once for each bound, and with the race detector on that is most of what this
// package's tests cost, so a test that starts the engine itself asks for the one
// the calls of the others have paid for.
const testHeapMiB = 1024

func code(err error) string {
	if verr, ok := err.(*view.Error); ok {
		return verr.Code
	}
	if err == nil {
		return ""
	}
	return "not a view.Error: " + err.Error()
}

func pair(t *testing.T, v view.View, key string) string {
	t.Helper()
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("got %T, want a KeyValue", v)
	}
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

func text(t *testing.T, inputs map[string]any) string {
	t.Helper()
	v, err := run(t, "pdf.text", inputs)
	if err != nil {
		t.Fatalf("pdf.text: %v", err)
	}
	return v.(view.Text).Body
}

func TestConformance(t *testing.T) {
	const why = "it answers with paths, page counts and sizes; the pages go to a file, never into the answer"
	sdktest.Check(t, Plugin(), sdktest.WithInputs(func(dir string) map[string]map[string]any {
		doc := filepath.Join(dir, "two.pdf")
		_ = os.WriteFile(doc, spec{pages: []string{"one", "two"}}.bytes(), 0o600)
		return map[string]map[string]any{
			"pdf.inspect": {"file": doc},
			"pdf.show":    {"file": doc},
			"pdf.text":    {"file": doc},
			"pdf.extract": {"file": doc, "pages": "1", "out": filepath.Join(dir, "one.pdf")},
			"pdf.merge":   {"file": doc, "with": doc, "out": filepath.Join(dir, "four.pdf")},
			"pdf.rotate":  {"file": doc, "out": filepath.Join(dir, "turned.pdf")},
		}
	}), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleRedaction, "pdf.extract", why),
		sdktest.Skip(sdktest.RuleRedaction, "pdf.merge", why),
		sdktest.Skip(sdktest.RuleRedaction, "pdf.rotate", why))
}

// TestPDFiumSeesNoFiles is the trap the engine is built around: go-pdfium
// mounts the whole disk into PDFium when it is given no file-system
// configuration, and a path PDFium can open is a path a document, or a bug in
// PDFium, can make it read. The bytes the plugin hands it are all it sees.
func TestPDFiumSeesNoFiles(t *testing.T) {
	path := write(t, t.TempDir(), "doc.pdf", spec{pages: []string{"on disk"}})
	pool, err := engine(testHeapMiB)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := pool.GetInstance(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inst.Close() }()
	if _, err := inst.OpenDocument(&requests.OpenDocument{FilePath: &path}); err == nil {
		t.Fatalf("PDFium opened %s by its path", path)
	}
	data, _ := os.ReadFile(path)
	if _, err := inst.OpenDocument(&requests.OpenDocument{File: &data}); err != nil {
		t.Fatalf("PDFium could not open the same PDF from its bytes: %v", err)
	}
}

func TestTheTextIsEachPageInOrder(t *testing.T) {
	doc := write(t, t.TempDir(), "two.pdf", spec{pages: []string{"Hello page one", "Second page here"}})
	if got, want := text(t, map[string]any{"file": doc}),
		"--- page 1 ---\nHello page one\n\n--- page 2 ---\nSecond page here"; got != want {
		t.Errorf("text =\n%q\nwant\n%q", got, want)
	}
	if got, want := text(t, map[string]any{"file": doc, "pages": "2,1"}),
		"--- page 2 ---\nSecond page here\n\n--- page 1 ---\nHello page one"; got != want {
		t.Errorf("pages 2,1 =\n%q\nwant\n%q", got, want)
	}
}

// A scan holds pictures of text, not text, and the answer says so rather than
// handing back a column of page markers over nothing.
func TestAScanAnswersWithWhyItHoldsNoText(t *testing.T) {
	doc := write(t, t.TempDir(), "scan.pdf", spec{pages: []string{"", ""}})
	v, err := run(t, "pdf.text", map[string]any{"file": doc})
	if err != nil {
		t.Fatal(err)
	}
	if tv := v.(view.Text); tv.Body != "" || !strings.Contains(tv.Empty, "scanned") {
		t.Errorf("a scan answered %q, empty %q", tv.Body, tv.Empty)
	}
	v, err = run(t, "pdf.inspect", map[string]any{"file": doc})
	if err != nil {
		t.Fatal(err)
	}
	if got := pair(t, v, "text"); !strings.Contains(got, "scanned") {
		t.Errorf("inspect says text %q of a scan", got)
	}
}

func TestInspectSaysWhatThePDFIs(t *testing.T) {
	doc := write(t, t.TempDir(), "report.pdf", spec{pages: []string{"a", "b", "c"}, title: "Quarterly report"})
	v, err := run(t, "pdf.inspect", map[string]any{"file": doc})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"file": "3 pages", "version": "1.7", "text": "yes, from page 1", "encrypted": "no", "title": "Quarterly report",
	} {
		if got := pair(t, v, key); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to hold %q", key, got, want)
		}
	}
}

// What a document states about itself is the words of whoever made it. A report called
// "Failed deliveries of March" is no failure of the page that names it, and was drawn as one.
func TestADocumentsOwnWordsAreNotReadAsAVerdict(t *testing.T) {
	const title = "Failed deliveries of March"
	doc := write(t, t.TempDir(), "report.pdf", spec{pages: []string{"a"}, title: title})
	v, err := run(t, "pdf.inspect", map[string]any{"file": doc})
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(v.(view.KeyValue).Pairs, func(p view.Pair) bool { return p.Key == "title" })
	if at < 0 {
		t.Fatal("inspect shows no title")
	}
	if got := v.(view.KeyValue).Pairs[at]; got.Value != title || got.Status != view.GradePlain {
		t.Errorf("title = %q graded %q, want the document's words graded by nothing", got.Value, got.Status)
	}
}

// The page tools make a new file each, readable by its owner, from pages in
// the order named, and leave alone a file that is already there.
func TestThePageToolsWriteANewFileOnly(t *testing.T) {
	dir := t.TempDir()
	doc := write(t, dir, "two.pdf", spec{pages: []string{"Page one", "Page two"}})

	out := filepath.Join(dir, "swapped.pdf")
	if _, err := run(t, "pdf.extract", map[string]any{"file": doc, "pages": "2,1", "out": out}); err != nil {
		t.Fatal(err)
	}
	if got := text(t, map[string]any{"file": out}); !strings.HasPrefix(got, "--- page 1 ---\nPage two") {
		t.Errorf("the extracted pages are not in the order named:\n%s", got)
	}
	if st, err := os.Stat(out); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("written with mode %v (%v), want 0600", st.Mode().Perm(), err)
	}
	before, _ := os.ReadFile(out)
	_, err := run(t, "pdf.extract", map[string]any{"file": doc, "pages": "1", "out": out})
	if code(err) != "pdf.out.exists" {
		t.Errorf("writing over a file: %v, want pdf.out.exists", err)
	}
	if after, _ := os.ReadFile(out); !bytes.Equal(before, after) {
		t.Error("the file that was there changed")
	}

	merged := filepath.Join(dir, "merged.pdf")
	v, err := run(t, "pdf.merge", map[string]any{"file": doc, "with": out, "out": merged})
	if err != nil {
		t.Fatal(err)
	}
	if got := pair(t, v, "holds"); !strings.HasPrefix(got, "4 pages") {
		t.Errorf("the merge holds %q, want 4 pages", got)
	}

	turned := filepath.Join(dir, "turned.pdf")
	if _, err := run(t, "pdf.rotate", map[string]any{"file": doc, "pages": "2", "angle": "270", "out": turned}); err != nil {
		t.Fatal(err)
	}
	if got := rotations(t, turned); got != "0,3" {
		t.Errorf("rotations = %s, want page 2 alone turned three quarters", got)
	}
}

// rotations reads the quarter turns of each page of the PDF at path.
func rotations(t *testing.T, path string) string {
	t.Helper()
	pool, err := engine(testHeapMiB)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := pool.GetInstance(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inst.Close() }()
	data, _ := os.ReadFile(path)
	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		t.Fatal(err)
	}
	count, _ := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	var out []string
	for i := range count.PageCount {
		r, err := inst.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{
			Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: i}}})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprint(int(r.PageRotation)))
	}
	return strings.Join(out, ",")
}

// A protected PDF is read, since reading is what opening it without a
// password already allows; it is not rearranged, since the pages PDFium
// copies carry none of the protection. One that needs a password is refused.
func TestAProtectedPDFIsReadButNotRearranged(t *testing.T) {
	dir := t.TempDir()
	doc := write(t, dir, "protected.pdf", spec{pages: []string{"Protected words"}, encrypted: true})
	v, err := run(t, "pdf.inspect", map[string]any{"file": doc})
	if err != nil {
		t.Fatal(err)
	}
	if got := pair(t, v, "encrypted"); !strings.HasPrefix(got, "yes, security revision 2") {
		t.Errorf("encrypted = %q", got)
	}
	if got := text(t, map[string]any{"file": doc}); got != "Protected words" {
		t.Errorf("the text of a protected PDF = %q", got)
	}
	out := filepath.Join(dir, "copy.pdf")
	for id, in := range map[string]map[string]any{
		"pdf.extract": {"file": doc, "pages": "1", "out": out},
		"pdf.rotate":  {"file": doc, "out": out},
		"pdf.merge":   {"file": write(t, dir, "plain.pdf", spec{pages: []string{"x"}}), "with": doc, "out": out},
	} {
		if _, err := run(t, id, in); code(err) != "pdf.file.protected" {
			t.Errorf("%s of a protected PDF: %v, want pdf.file.protected", id, err)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("%s wrote %s", id, out)
		}
	}

	locked := write(t, dir, "locked.pdf", spec{pages: []string{"x"}, encrypted: true, password: "secret"})
	if _, err := run(t, "pdf.text", map[string]any{"file": locked}); code(err) != "pdf.file.locked" {
		t.Errorf("a PDF needing a password: %v, want pdf.file.locked", err)
	}
}

func TestTheBoundsAreHeld(t *testing.T) {
	dir := t.TempDir()
	big := write(t, dir, "big.pdf", spec{pages: []string{"x"}, pad: 3 << 19})
	if _, err := run(t, "pdf.inspect", map[string]any{"file": big, "max-mib": 1}); code(err) != "pdf.file.toobig" {
		t.Errorf("a PDF over max-mib: %v, want pdf.file.toobig", err)
	}

	long := write(t, dir, "long.pdf", spec{pages: []string{strings.Repeat("word ", 400)}})
	if _, err := run(t, "pdf.text", map[string]any{"file": long, "max-kib": 1}); code(err) != "pdf.text.toobig" {
		t.Errorf("text over max-kib: %v, want pdf.text.toobig", err)
	}

	half := write(t, dir, "half.pdf", spec{pages: []string{"x"}, pad: 900 << 10})
	out := filepath.Join(dir, "joined.pdf")
	if _, err := run(t, "pdf.merge", map[string]any{"file": half, "with": half, "out": out, "max-mib": 1}); code(err) != "pdf.out.toobig" {
		t.Errorf("a PDF written over max-mib: %v, want pdf.out.toobig", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the PDF cut short was left behind")
	}
}

// A call stopped part way leaves PDFium usable: plugin processes live long,
// and an instance a stop broke must not be the one the next call gets.
func TestAStoppedCallLeavesTheNextOneWorking(t *testing.T) {
	doc := write(t, t.TempDir(), "two.pdf", spec{pages: []string{"still here", "and here"}})
	for _, d := range []time.Duration{time.Microsecond, time.Millisecond, 5 * time.Millisecond} {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		_, _ = sdktest.Run(ctx, Plugin(), "pdf.text", map[string]any{"file": doc}, false)
		cancel()
	}
	if got := text(t, map[string]any{"file": doc, "pages": "1"}); got != "--- page 1 ---\nstill here" {
		t.Errorf("after stopped calls, text = %q", got)
	}
}

func TestPagesAreNumberedFromOne(t *testing.T) {
	doc := write(t, t.TempDir(), "two.pdf", spec{pages: []string{"a", "b"}})
	for _, pages := range []string{"0", "3", "2-1", "a", "1-x", "-1", "1,,2"} {
		if _, err := run(t, "pdf.text", map[string]any{"file": doc, "pages": pages}); code(err) != "pdf.pages.invalid" {
			t.Errorf("pages %q: %v, want pdf.pages.invalid", pages, err)
		}
	}
	if got := text(t, map[string]any{"file": doc, "pages": " 1 - 2 "}); !strings.Contains(got, "--- page 2 ---") {
		t.Errorf("pages \" 1 - 2 \" = %q", got)
	}
}

func TestDryRunsWriteNothing(t *testing.T) {
	dir := t.TempDir()
	doc := write(t, dir, "two.pdf", spec{pages: []string{"a", "b"}})
	out := filepath.Join(dir, "out.pdf")
	for id, in := range map[string]map[string]any{
		"pdf.extract": {"file": doc, "pages": "1", "out": out},
		"pdf.merge":   {"file": doc, "with": doc, "out": out},
		"pdf.rotate":  {"file": doc, "out": out},
	} {
		v, err := sdktest.Run(context.Background(), Plugin(), id, in, true)
		if err != nil {
			t.Fatalf("%s dry run: %v", id, err)
		}
		if body := v.(view.Text).Body; !strings.HasPrefix(body, "would write "+out) {
			t.Errorf("%s dry run says %q", id, body)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatalf("%s wrote in a dry run", id)
		}
	}
}
