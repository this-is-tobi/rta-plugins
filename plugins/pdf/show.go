package main

import (
	"context"
	"fmt"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// shownWidth is how wide a page is drawn, in pixels: about 200 to the inch of a
	// sheet of A4, at which its smallest print reads and a wide terminal on a dense
	// screen is filled.
	shownWidth = 1680
	// shownHeight bounds a page that is far taller than it is wide, a till roll or a
	// long web page printed as one, which is drawn narrower and not cut.
	shownHeight = 6 * shownWidth
)

func showCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "pdf.show",
		Title:    "Page",
		Summary:  "Show a page of a PDF as it looks, drawn by PDFium in a WebAssembly sandbox",
		Keywords: []string{"view", "preview", "read", "open", "render", "picture", "image"},
		Examples: []plugin.Example{
			{Title: "the first page", Inputs: map[string]any{"file": "~/Documents/contract.pdf"}},
			{Title: "another one", Inputs: map[string]any{"file": "~/Documents/contract.pdf", "page": 3}},
		},
		Description: "Draws one page of `file` as a picture, with what is filled in its forms and written over it. " +
			"In the TUI `[` and `]` turn the pages, and `+` goes between the width of the screen and the whole " +
			"page. In a pipe the answer is a PNG of the page. A scan is drawn as any other page, and a PDF that " +
			"needs a password is refused.",
		Safety:     plugin.Read,
		Idempotent: true,
		// An agent is never sent a picture, and what a page says is pdf.text's to
		// give it, behind a grant naming the file.
		HumanOnly: true,
		Inputs: append([]plugin.Field{
			fileField("the PDF to show"),
			{Name: "page", Type: plugin.Int, Default: 1, Min: 1, Help: "the page to show, counted from 1"},
		}, engineFields()...),
		Run: runShow,
	}
}

func runShow(ctx context.Context, req plugin.Request) (view.View, error) {
	f, verr := readPDF(req, "file")
	if verr != nil {
		return nil, verr
	}
	page := req.Int("page")
	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would draw page %d of %s (%s)", page, f.path, format.Bytes(int64(len(f.data))))}, nil
	}
	var shown view.Image
	verr = withPDFium(ctx, req, func(p pdfium.Pdfium) *view.Error {
		d, verr := load(req, p, f)
		if verr != nil {
			return verr
		}
		if verr := d.has(page); verr != nil {
			return verr
		}
		drawn, err := p.RenderToFile(&requests.RenderToFile{
			RenderPageInPixels: &requests.RenderPageInPixels{
				Page:        requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: page - 1}},
				Width:       shownWidth,
				Height:      shownHeight,
				RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
				RenderForm:  true,
				Document:    &d.ref,
			},
			OutputFormat: requests.RenderToFileOutputFormatPNG,
			OutputTarget: requests.RenderToFileOutputTargetBytes,
		})
		if err != nil {
			return failed(req, d.path, err)
		}
		shown = view.Image{Data: *drawn.ImageBytes, Alt: fmt.Sprintf("page %d of %d of %s", page, d.pages, d.path), Page: true}
		return nil
	})
	if verr != nil {
		return nil, verr
	}
	return shown, nil
}

// has refuses a page d does not hold.
func (d *document) has(page int) *view.Error {
	if page <= d.pages {
		return nil
	}
	return view.Errorf("pdf.pages.invalid", "%s has %s, and no page %d", d.path, format.Count(d.pages, "page", "pages"), page).
		WithInput("page")
}
