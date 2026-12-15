package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pdfFile is a PDF the plugin read, whose bytes are what PDFium is handed.
type pdfFile struct {
	path string
	data []byte
}

func maxBytes(req plugin.Request) int64 { return int64(req.Int("max-mib")) << 20 }

// readPDF reads the file the input names, if it is one this call may hand to
// PDFium.
//
// O_NONBLOCK, because the stat before it and the open are two moments: a pipe
// put in the file's place between them would block an open without it until
// something wrote to the pipe, and no timeout covers an open. On a regular
// file the flag changes nothing. The read is bounded again, since the file
// may grow after the stat.
func readPDF(req plugin.Request, input string) (*pdfFile, *view.Error) {
	path := plugin.ExpandHome(strings.TrimSpace(req.String(input)))
	if path == "" {
		return nil, view.Errorf("pdf.file.missing", "no PDF named").WithInput(input)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, view.Errorf("pdf.file.unreadable", "%s cannot be read: %v", path, unwrapPath(err)).WithInput(input)
	}
	if !info.Mode().IsRegular() {
		return nil, view.Errorf("pdf.file.notfile", "%s is not a file", path).WithInput(input)
	}
	limit := maxBytes(req)
	tooBig := func(size int64) *view.Error {
		return view.Errorf("pdf.file.toobig", "%s is %s, more than the %s a PDF may be",
			path, format.Bytes(size), format.Bytes(limit)).
			WithHint(req.Surface().SettingName("max-mib") + " is the operator's to raise").WithInput(input)
	}
	if info.Size() > limit {
		return nil, tooBig(info.Size())
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, view.Errorf("pdf.file.unreadable", "%s cannot be read: %v", path, unwrapPath(err)).WithInput(input)
	}
	defer func() { _ = f.Close() }()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, view.Errorf("pdf.file.notfile", "%s is not a file", path).WithInput(input)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, view.Errorf("pdf.file.unreadable", "%s cannot be read: %v", path, unwrapPath(err)).WithInput(input)
	}
	if int64(len(data)) > limit {
		return nil, tooBig(int64(len(data)))
	}
	return &pdfFile{path: path, data: data}, nil
}

// maxPages bounds a page list once written out, so "1-9999999" is refused
// rather than expanded.
const maxPages = 10000

// pageList reads a list of pages — "3", "1-4", "1-4,9,2" — against a document
// of count pages, as zero-based indices in the order written. Empty means
// every page. A page may be named twice, which is how a page is repeated.
func pageList(req plugin.Request, input string, count int) ([]int, *view.Error) {
	spec := strings.TrimSpace(req.String(input))
	if spec == "" {
		all := make([]int, count)
		for i := range all {
			all[i] = i
		}
		return all, nil
	}
	bad := func(format string, args ...any) *view.Error {
		return view.Errorf("pdf.pages.invalid", format, args...).
			WithHint("pages are numbered from 1, as \"3\", \"1-4\" or \"1-4,9\"").WithInput(input)
	}
	var out []int
	for item := range strings.SplitSeq(spec, ",") {
		item = strings.TrimSpace(item)
		from, to, isRange := strings.Cut(item, "-")
		first, err := strconv.Atoi(strings.TrimSpace(from))
		if err != nil {
			return nil, bad("%q is not a page number or a range of them", item)
		}
		last := first
		if isRange {
			if last, err = strconv.Atoi(strings.TrimSpace(to)); err != nil {
				return nil, bad("%q is not a page number or a range of them", item)
			}
		}
		switch {
		case first < 1 || last < 1:
			return nil, bad("%q: pages are numbered from 1", item)
		case last < first:
			return nil, bad("%q runs backwards", item)
		case last > count:
			return nil, bad("%q: the document has %s", item, format.Count(count, "page", "pages"))
		case len(out)+last-first+1 > maxPages:
			return nil, bad("%q makes more than %d pages", spec, maxPages)
		}
		for p := first; p <= last; p++ {
			out = append(out, p-1)
		}
	}
	return out, nil
}

// outPath is the file a call writes, checked as far as can be before any
// work: named, not there yet, in a folder that is.
func outPath(req plugin.Request) (string, *view.Error) {
	out := plugin.ExpandHome(strings.TrimSpace(req.String("out")))
	if out == "" {
		return "", view.Errorf("pdf.out.missing", "no file named to write").WithInput("out")
	}
	if _, err := os.Lstat(out); err == nil {
		return "", view.Errorf("pdf.out.exists", "%s exists already, and is not overwritten", out).WithInput("out")
	}
	if info, err := os.Stat(filepath.Dir(out)); err != nil || !info.IsDir() {
		return "", view.Errorf("pdf.out.nodir", "%s is not a folder here", filepath.Dir(out)).WithInput("out")
	}
	return out, nil
}

// capped is a writer that refuses what would take the file over its limit.
type capped struct {
	f     *os.File
	left  int64
	tripd bool
}

var errTooBig = errors.New("over the limit")

func (c *capped) Write(b []byte) (int, error) {
	if int64(len(b)) > c.left {
		c.tripd = true
		return 0, errTooBig
	}
	c.left -= int64(len(b))
	return c.f.Write(b)
}

// writeNew saves doc, a document this call assembled, as the new file out:
// made with O_EXCL so nothing there is overwritten, readable by its owner
// only, and removed again if the save does not finish. Returns its size.
func writeNew(req plugin.Request, p pdfium.Pdfium, doc references.FPDF_DOCUMENT, out string) (int64, *view.Error) {
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, view.Errorf("pdf.out.uncreatable", "%s cannot be made: %v", out, unwrapPath(err)).WithInput("out")
	}
	limit := maxBytes(req)
	w := &capped{f: f, left: limit}
	_, serr := p.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{Document: doc, FileWriter: w, Flags: requests.SaveFlagNoIncremental})
	cerr := f.Close()
	var verr *view.Error
	switch {
	case w.tripd:
		verr = view.Errorf("pdf.out.toobig", "the PDF written would be more than the %s a PDF may be",
			format.Bytes(limit)).WithHint(req.Surface().SettingName("max-mib") + " is the operator's to raise")
	case serr != nil:
		verr = view.Errorf("pdf.out.unwritable", "%s could not be written: %v", out, serr).WithInput("out")
	case cerr != nil:
		verr = view.Errorf("pdf.out.unwritable", "%s could not be written: %v", out, unwrapPath(cerr)).WithInput("out")
	}
	if verr != nil {
		// The file is this call's own, made with O_EXCL a moment ago: removing
		// it removes nothing anyone else wrote.
		_ = os.Remove(out)
		return 0, verr
	}
	return limit - w.left, nil
}

// assemble is a new document holding the pages of each source, in order.
func assemble(req plugin.Request, p pdfium.Pdfium, parts ...part) (references.FPDF_DOCUMENT, *view.Error) {
	made, err := p.FPDF_CreateNewDocument(&requests.FPDF_CreateNewDocument{})
	if err != nil {
		return "", view.Errorf("pdf.failed", "PDFium could not start a document: %v", err)
	}
	at := 0
	for _, pt := range parts {
		if _, err := p.FPDF_ImportPagesByIndex(&requests.FPDF_ImportPagesByIndex{
			Source: pt.doc.ref, Destination: made.Document, PageIndices: pt.pages, Index: at,
		}); err != nil {
			return "", failed(req, pt.doc.path, err)
		}
		at += len(pt.pages)
	}
	return made.Document, nil
}

// part is some pages of one source document.
type part struct {
	doc   *document
	pages []int
}

// unwrapPath drops the operation and path an *fs.PathError repeats, since
// every message here names the path itself.
func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
