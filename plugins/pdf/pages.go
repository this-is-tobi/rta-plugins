package main

import (
	"context"
	"strings"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The three page tools write a new PDF and never touch the ones they read.
// Write, each, scoped to what it writes: a grant names the file that may be
// made. What is read is under the roots already, and goes to disk, not into
// the caller's context. Idempotent: a second run finds the file the first
// made and refuses to overwrite it.

func extractCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "pdf.extract",
		Summary:  "Copy some pages of a PDF, in the order named, into a new PDF",
		Keywords: []string{"split", "subset", "reorder", "pdfium"},
		Examples: []plugin.Example{{Title: "the first three pages and the last one",
			Inputs: map[string]any{"file": "~/Documents/deck.pdf", "pages": "1-3,12", "out": "~/Documents/summary.pdf"}}},
		Description: "Writes the pages `pages` names (\"3\", \"1-4,9\", \"4,1,2\" — in that order, a page named twice " +
			"is copied twice) of `file` into the new PDF `out`. Splitting a PDF is one call per part. Nothing " +
			"already there is overwritten, the file is written readable by its owner only, and an encrypted PDF " +
			"is refused, since its pages would be written without that protection.",
		Agent:      "Copies the pages `pages` (\"1-3,9\") of the PDF `file` into the new PDF `out`. Never overwrites. Needs a grant naming `out`.",
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "out",
		Inputs: append([]plugin.Field{
			fileField("the PDF to copy pages from"),
			{Name: "pages", Type: plugin.String, Required: true, Help: "the pages to copy, in order, as \"3\" or \"1-4,9\""},
			outField(),
		}, engineFields()...),
		Run: runExtract,
	}
}

func mergeCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "pdf.merge",
		Summary:  "Join two PDFs, one after the other, into a new PDF",
		Keywords: []string{"combine", "concatenate", "append", "pdfium"},
		Examples: []plugin.Example{{Title: "a cover before a report",
			Inputs: map[string]any{"file": "~/work/cover.pdf", "with": "~/work/report.pdf", "out": "~/work/full.pdf"}}},
		Description: "Writes the pages of `file`, then those of `with`, into the new PDF `out`. More than two is one " +
			"call per file added, each joining the last result. Nothing already there is overwritten, the file is " +
			"written readable by its owner only, and an encrypted PDF is refused, since its pages would be " +
			"written without that protection.",
		Agent:      "Joins the PDF `file` and then the PDF `with` into the new PDF `out`. Never overwrites. Needs a grant naming `out`.",
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "out",
		Inputs: append([]plugin.Field{
			fileField("the PDF whose pages come first"),
			{Name: "with", Type: plugin.Path, Required: true, Help: "the PDF whose pages follow"},
			outField(),
		}, engineFields()...),
		Run: runMerge,
	}
}

func rotateCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "pdf.rotate",
		Summary:  "Turn pages of a PDF a quarter, half or three quarters clockwise, into a new PDF",
		Keywords: []string{"orientation", "landscape", "portrait", "pdfium"},
		Examples: []plugin.Example{{Title: "a scanned page that came out upside down",
			Inputs: map[string]any{"file": "~/scans/letter.pdf", "pages": "2", "angle": "180", "out": "~/scans/letter-fixed.pdf"}}},
		Description: "Writes `file` into the new PDF `out` with the pages `pages` names (all, when it names none) " +
			"turned `angle` degrees clockwise from where they are. Nothing already there is overwritten, the file " +
			"is written readable by its owner only, and an encrypted PDF is refused, since its pages would be " +
			"written without that protection.",
		Agent:      "Writes the PDF `file` into the new PDF `out` with the pages `pages` (all if empty) turned `angle` degrees clockwise. Never overwrites. Needs a grant naming `out`.",
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "out",
		Inputs: append([]plugin.Field{
			fileField("the PDF to turn pages of"),
			{Name: "angle", Type: plugin.String, Default: "90", Options: []string{"90", "180", "270"},
				Help: "degrees clockwise"},
			{Name: "pages", Type: plugin.String, Help: "the pages to turn, as \"3\" or \"1-4,9\"; all when empty"},
			outField(),
		}, engineFields()...),
		Run: runRotate,
	}
}

func runExtract(ctx context.Context, req plugin.Request) (view.View, error) {
	return writePages(ctx, req, []string{"file"}, func(p pdfium.Pdfium, docs []*document) (references.FPDF_DOCUMENT, string, *view.Error) {
		pages, verr := pageList(req, "pages", docs[0].pages)
		if verr != nil {
			return "", "", verr
		}
		made, verr := assemble(req, p, part{docs[0], pages})
		return made, format.Count(len(pages), "page", "pages") + " of " + docs[0].path, verr
	})
}

func runMerge(ctx context.Context, req plugin.Request) (view.View, error) {
	return writePages(ctx, req, []string{"file", "with"}, func(p pdfium.Pdfium, docs []*document) (references.FPDF_DOCUMENT, string, *view.Error) {
		parts := make([]part, len(docs))
		from := make([]string, 0, len(docs))
		for i, d := range docs {
			parts[i] = part{d, every(d.pages)}
			from = append(from, d.describe())
		}
		made, verr := assemble(req, p, parts...)
		return made, strings.Join(from, ", then "), verr
	})
}

func runRotate(ctx context.Context, req plugin.Request) (view.View, error) {
	quarters := map[string]int{"90": 1, "180": 2, "270": 3}[strings.TrimSpace(req.String("angle"))]
	if quarters == 0 {
		return nil, view.Errorf("pdf.angle.invalid", "%q is not 90, 180 or 270", req.String("angle")).WithInput("angle")
	}
	return writePages(ctx, req, []string{"file"}, func(p pdfium.Pdfium, docs []*document) (references.FPDF_DOCUMENT, string, *view.Error) {
		d := docs[0]
		turn, verr := pageList(req, "pages", d.pages)
		if verr != nil {
			return "", "", verr
		}
		made, verr := assemble(req, p, part{d, every(d.pages)})
		if verr != nil {
			return "", "", verr
		}
		turned := map[int]bool{}
		for _, i := range turn {
			if turned[i] {
				continue
			}
			turned[i] = true
			if verr := rotatePage(req, p, made, i, quarters); verr != nil {
				return "", "", verr
			}
		}
		return made, d.describe() + ", " + format.Count(len(turned), "page", "pages") + " turned " +
			req.String("angle") + "°", nil
	})
}

// rotatePage turns page i of doc by quarters, from the rotation it has.
func rotatePage(req plugin.Request, p pdfium.Pdfium, doc references.FPDF_DOCUMENT, i, quarters int) *view.Error {
	page, err := p.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc, Index: i})
	if err != nil {
		return view.Errorf("pdf.failed", "PDFium could not load page %d: %v", i+1, err)
	}
	defer func() { _, _ = p.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: page.Page}) }()
	ref := requests.Page{ByReference: &page.Page}
	now, err := p.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: ref})
	if err != nil {
		return view.Errorf("pdf.failed", "PDFium could not read the rotation of page %d: %v", i+1, err)
	}
	to := enums.FPDF_PAGE_ROTATION((int(now.PageRotation) + quarters) % 4)
	if _, err := p.FPDFPage_SetRotation(&requests.FPDFPage_SetRotation{Page: ref, Rotate: to}); err != nil {
		return view.Errorf("pdf.failed", "PDFium could not turn page %d: %v", i+1, err)
	}
	return nil
}

func every(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// writePages is the shape the three page tools share: read the inputs named,
// check the file to write, open each in one PDFium instance, refuse a
// protected one, let build assemble the new document, and write it.
func writePages(ctx context.Context, req plugin.Request, inputs []string,
	build func(p pdfium.Pdfium, docs []*document) (references.FPDF_DOCUMENT, string, *view.Error),
) (view.View, error) {
	files := make([]*pdfFile, len(inputs))
	for i, input := range inputs {
		f, verr := readPDF(req, input)
		if verr != nil {
			return nil, verr
		}
		files[i] = f
	}
	out, verr := outPath(req)
	if verr != nil {
		return nil, verr
	}
	if req.DryRun {
		var from []string
		for _, f := range files {
			from = append(from, f.path)
		}
		return view.Text{Body: "would write " + out + " from " + strings.Join(from, " and ")}, nil
	}
	var pairs []view.Pair
	verr = withPDFium(ctx, req, func(p pdfium.Pdfium) *view.Error {
		docs := make([]*document, len(files))
		for i, f := range files {
			d, verr := load(req, p, f)
			if verr != nil {
				return verr.WithInput(inputs[i])
			}
			if verr := d.unprotected(p, inputs[i]); verr != nil {
				return verr
			}
			docs[i] = d
		}
		made, from, verr := build(p, docs)
		if verr != nil {
			return verr
		}
		count, err := p.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: made})
		if err != nil {
			return view.Errorf("pdf.failed", "PDFium could not count the pages it made: %v", err)
		}
		size, verr := writeNew(req, p, made, out)
		if verr != nil {
			return verr
		}
		pairs = []view.Pair{
			{Key: "created", Value: out},
			{Key: "from", Value: from},
			{Key: "holds", Value: format.Count(count.PageCount, "page", "pages") + ", " + format.Bytes(size)},
		}
		return nil
	})
	if verr != nil {
		return nil, verr
	}
	return view.KeyValue{Pairs: pairs}, nil
}
