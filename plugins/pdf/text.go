package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func textCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "pdf.text",
		Summary:  "The text of a PDF, page by page, read by PDFium in a WebAssembly sandbox",
		Keywords: []string{"extract", "contents", "pdftotext"},
		Examples: []plugin.Example{
			{Title: "a whole PDF", Inputs: map[string]any{"file": "~/Documents/contract.pdf"}},
			{Title: "two pages of it", Inputs: map[string]any{"file": "~/Documents/contract.pdf", "pages": "3-4"}},
		},
		Description: "Answers with the text of `file`, each page under a `--- page N ---` line, or of the pages " +
			"`pages` names (\"3\", \"1-4,9\"). Text as the page lays it out, without images or formatting. A page " +
			"that is a scanned image holds no text, and `pdf.inspect` says whether a PDF is one. A PDF that " +
			"needs a password is refused. An answer longer than `max-kib` is refused rather than cut: `pages` " +
			"reads part of it.\n\n" +
			"**Behind a grant naming the file, for what it discloses**: the answer is the document's content.",
		Agent: "The text of the PDF `file`, page by page, or of the pages `pages` names (\"1-4,9\"). Needs a grant " +
			"naming the file.",
		// Write for what it discloses, as convert.text is, and scoped so a
		// grant names the one file whose content it hands over.
		Safety:     plugin.Write,
		Reveals:    true,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "file",
		Inputs: append([]plugin.Field{
			fileField("the PDF to read"),
			{Name: "pages", Type: plugin.String, Help: "the pages to read, as \"3\" or \"1-4,9\"; all when empty"},
			{Name: "max-kib", Type: plugin.Int, Config: "text.max-kib", Default: 512, Min: 1, Max: 8192,
				Help: "the longest answer, in KiB; a longer one is refused, not cut"},
		}, engineFields()...),
		Run: runText,
	}
}

func runText(ctx context.Context, req plugin.Request) (view.View, error) {
	f, verr := readPDF(req, "file")
	if verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.Text{Body: "would read the text of " + f.path + " (" + format.Bytes(int64(len(f.data))) + ")"}, nil
	}
	limit := int64(req.Int("max-kib")) << 10
	var out strings.Builder
	verr = withPDFium(ctx, req, func(p pdfium.Pdfium) *view.Error {
		d, verr := load(req, p, f)
		if verr != nil {
			return verr
		}
		pages, verr := pageList(req, "pages", d.pages)
		if verr != nil {
			return verr
		}
		for n, i := range pages {
			t, err := p.GetPageText(&requests.GetPageText{Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}}})
			if err != nil {
				return failed(req, d.path, err)
			}
			if n > 0 {
				out.WriteString("\n\n")
			}
			if d.pages > 1 {
				fmt.Fprintf(&out, "--- page %d ---\n", i+1)
			}
			out.WriteString(pageText(t.Text))
			if int64(out.Len()) > limit {
				sf := req.Surface()
				return view.Errorf("pdf.text.toobig", "the text of %s is longer than the %s an answer may be",
					d.path, format.Bytes(limit)).
					WithHint(sf.InputName("pages") + " reads part of it, and " + sf.InputName("max-kib") +
						" raises the bound, up to 8 MiB").WithInput("max-kib")
			}
		}
		return nil
	})
	if verr != nil {
		return nil, verr
	}
	body := out.String()
	if onlyMarkers(body) {
		body = ""
	}
	return view.Text{
		Body:  body,
		Empty: "the PDF holds no text: its pages are likely scanned images, which need character recognition",
	}, nil
}

// pageText is a page's text with PDFium's line ends made Unix ones and the
// spaces it leaves at the end of a line dropped.
func pageText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// onlyMarkers reports whether the answer is page markers and nothing else,
// which is a PDF of scanned pages: worth the empty message, not a column of
// headings over nothing.
func onlyMarkers(body string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		marker := strings.HasPrefix(line, "--- page ") && strings.HasSuffix(line, " ---")
		if line != "" && !marker {
			return false
		}
	}
	return true
}
