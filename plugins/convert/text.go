package main

import (
	"bytes"
	"context"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func textCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "convert.text",
		Summary:  "A document's content as Markdown or another text format: docx, odt, epub, pptx, xlsx, html and more",
		Keywords: []string{"word", "pandoc", "slides", "spreadsheet", "ebook", "extract"},
		Examples: []plugin.Example{{Title: "a Word file as Markdown", Inputs: map[string]any{"file": "~/Documents/report.docx"}}},
		Description: "Reads `file` — Word, OpenDocument, EPUB, PowerPoint, Excel, RTF, HTML, a notebook, LaTeX and the " +
			"other formats `from` lists, known by the file's extension — and answers with its content as GitHub " +
			"Markdown, or as the text format `to` names. Images are left out, as references; a file or URL the " +
			"document names (an include, a stylesheet) is not read, since pandoc runs in its sandbox. An answer " +
			"longer than `max-kib` is refused rather than cut: `convert.doc` writes the whole of it to a file.\n\n" +
			"**Behind a grant naming the file, for what it discloses**: the answer is the document's content.",
		Agent: "The document `file` (docx, odt, epub, pptx, xlsx, rtf, html, ipynb, latex…; by extension, or name " +
			"`from`) as Markdown, or as the text format `to`. Needs a grant naming the file.",
		// Write for what it discloses, as gitlab.log.get is, and scoped so a
		// grant names the one file whose content it hands over.
		Safety:     plugin.Write,
		Reveals:    true,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "file",
		Inputs: append([]plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the document to read"},
			fromField(),
			{Name: "to", Type: plugin.String, Default: "markdown", Options: textNames(), Help: "the text format to answer in"},
			{Name: "max-kib", Type: plugin.Int, Config: "text.max-kib", Default: 512, Min: 1, Max: 8192,
				Help: "the longest answer, in KiB; a longer one is refused, not cut"},
		}, pandocFields()...),
		Run: runText,
	}
}

func runText(ctx context.Context, req plugin.Request) (view.View, error) {
	d, verr := openDoc(req)
	if verr != nil {
		return nil, verr
	}
	defer d.Close()
	from, verr := reader(req, d.path)
	if verr != nil {
		return nil, verr
	}
	to, ok := byName(writers, strings.TrimSpace(req.String("to")))
	if !ok || to.file {
		return nil, view.Errorf("convert.to.unknown", "%q is not a text format answered in", req.String("to")).
			WithHint("one of: " + strings.Join(textNames(), ", ") + "; convert.doc writes the others to a file").WithInput("to")
	}
	if _, verr := program(req); verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.Text{Body: "would read " + d.describe(from) + " as " + to.name}, nil
	}
	limit := min(int64(req.Int("max-kib"))<<10, maxBytes(req))
	var out bytes.Buffer
	if _, verr := convert(ctx, req, d.file, &out, limit, from, to, false); verr != nil {
		if verr.Code == "convert.out.toobig" {
			sf := req.Surface()
			return nil, view.Errorf("convert.text.toobig", "as %s, %s is longer than the %s an answer may be",
				to.name, d.path, format.Bytes(limit)).
				WithHint(sf.InputName("max-kib") + " raises it, up to 8 MiB; convert.doc writes the whole document to a file").
				WithInput("max-kib")
		}
		return nil, verr
	}
	return view.Text{
		Body:     out.String(),
		Markdown: to.name == "markdown" || to.name == "commonmark",
		Empty:    "the document holds no text",
	}, nil
}
