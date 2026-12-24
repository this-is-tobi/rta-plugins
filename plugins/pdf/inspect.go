package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func inspectCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "pdf.inspect",
		Summary:  "What a PDF is: pages, version, whether it holds text or scans, encryption, metadata, attachments",
		Keywords: []string{"pdfium", "properties", "info", "pdfinfo"},
		Examples: []plugin.Example{{Title: "a PDF at a glance", Inputs: map[string]any{"file": "~/Documents/contract.pdf"}}},
		Description: "Reads `file` and says what it is: how many pages, the PDF version, whether its first pages " +
			"hold text or only images (a scan, which needs character recognition this plugin does not do), whether " +
			"it is encrypted, the title, author and dates its metadata states, and how many attached files and " +
			"JavaScript actions it carries — counted, never opened or run.\n\n" +
			"Not the text: `pdf.text` reads that, behind a grant.",
		Agent: "Pages, version, text or scan, encryption, metadata and attachments of the PDF `file`; not its text.",
		// Read: the answer is about the file, and none of its text but the
		// short metadata fields it states about itself.
		Safety: plugin.Read,
		// The two ways on from what a PDF is: how a page looks, and what it says,
		// which the page has just told whether there is any of.
		Actions: []plugin.Action{
			{Key: "v", Label: "view", Target: "pdf.show", Source: plugin.ActionSelf, Bare: true},
			{Key: "t", Label: "text", Target: "pdf.text", Source: plugin.ActionSelf, Bare: true},
		},
		Inputs: append([]plugin.Field{fileField("the PDF to look at")}, engineFields()...),
		Run:    runInspect,
	}
}

// textProbe is how many pages are looked at for text before a PDF is called
// a scan: a cover that is one picture is common, a scan with text on page
// three is not.
const textProbe = 3

// metaLine bounds a metadata value shown: the fields are the document's own
// claims, written by whoever made it, and a title is a line.
const metaLine = 200

func runInspect(ctx context.Context, req plugin.Request) (view.View, error) {
	f, verr := readPDF(req, "file")
	if verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.Text{Body: "would read " + f.path + " (" + format.Bytes(int64(len(f.data))) + ")"}, nil
	}
	var pairs []view.Pair
	verr = withPDFium(ctx, req, func(p pdfium.Pdfium) *view.Error {
		d, verr := load(req, p, f)
		if verr != nil {
			return verr
		}
		pairs = append(pairs, view.Pair{Key: "file", Value: d.describe()})
		if v, err := p.FPDF_GetFileVersion(&requests.FPDF_GetFileVersion{Document: d.ref}); err == nil && v.FileVersion > 0 {
			pairs = append(pairs, view.Pair{Key: "version", Value: fmt.Sprintf("%d.%d", v.FileVersion/10, v.FileVersion%10)})
		}
		pairs = append(pairs, view.Pair{Key: "text", Value: textLayer(p, d)})
		encrypted := "no"
		if rev, ok := d.encrypted(p); ok {
			encrypted = fmt.Sprintf("yes, security revision %d: pdf.text reads it, and the page tools refuse it", rev)
		}
		pairs = append(pairs, view.Pair{Key: "encrypted", Value: encrypted})
		pairs = append(pairs, metadata(p, d)...)
		if n, err := p.FPDFDoc_GetAttachmentCount(&requests.FPDFDoc_GetAttachmentCount{Document: d.ref}); err == nil && n.AttachmentCount > 0 {
			pairs = append(pairs, view.Pair{Key: "attachments",
				Value: format.Count(n.AttachmentCount, "file", "files") + ", not opened here"})
		}
		if n, err := p.FPDFDoc_GetJavaScriptActionCount(&requests.FPDFDoc_GetJavaScriptActionCount{Document: d.ref}); err == nil && n.JavaScriptActionCount > 0 {
			pairs = append(pairs, view.Pair{Key: "scripts",
				Value: format.Count(n.JavaScriptActionCount, "JavaScript action", "JavaScript actions") + ", never run here"})
		}
		return nil
	})
	if verr != nil {
		return nil, verr
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// textLayer says whether the first pages hold text, which is the difference
// between a PDF pdf.text can read and a scan it cannot.
func textLayer(p pdfium.Pdfium, d *document) string {
	look := min(d.pages, textProbe)
	for i := range look {
		t, err := p.GetPageText(&requests.GetPageText{Page: requests.Page{ByIndex: &requests.PageByIndex{Document: d.ref, Index: i}}})
		if err == nil && strings.TrimSpace(t.Text) != "" {
			return fmt.Sprintf("yes, from page %d", i+1)
		}
	}
	if look == 0 {
		return "none: the document has no pages"
	}
	return fmt.Sprintf("none on the first %s: likely scanned images, which need character recognition",
		format.Count(look, "page", "pages"))
}

// metadata is the document information a PDF states about itself, the
// fields it left empty left out.
func metadata(p pdfium.Pdfium, d *document) []view.Pair {
	meta, err := p.GetMetaData(&requests.GetMetaData{Document: d.ref})
	if err != nil {
		return nil
	}
	keys := map[string]string{
		"Title": "title", "Author": "author", "Subject": "subject", "Keywords": "keywords",
		"Creator": "made with", "Producer": "written by", "CreationDate": "created", "ModDate": "modified",
	}
	var pairs []view.Pair
	for _, tag := range meta.Tags {
		key, ok := keys[tag.Tag]
		value := oneLine(tag.Value)
		if !ok || value == "" {
			continue
		}
		if tag.Tag == "CreationDate" || tag.Tag == "ModDate" {
			value = pdfDate(value)
		}
		pairs = append(pairs, view.Stored(key, value))
	}
	return pairs
}

// oneLine is a value the document states, as one line of at most metaLine
// characters.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > metaLine {
		s = string(r[:metaLine]) + "…"
	}
	return s
}

// pdfDate reads a PDF date, "D:20261215210956Z00'00'" or "D:20261215210956+01'00'",
// as a time; one that does not parse is shown as written.
func pdfDate(s string) string {
	raw := strings.ReplaceAll(strings.TrimPrefix(s, "D:"), "'", "")
	// Z is UTC, and some writers put an offset of zero after it anyway.
	if i := strings.IndexByte(raw, 'Z'); i >= 0 {
		raw = raw[:i]
	}
	for _, layout := range []string{"20060102150405-0700", "20060102150405", "200601021504", "20060102"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC().Format("2006-01-02 15:04:05 UTC")
		}
	}
	return s
}
