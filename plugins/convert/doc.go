package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func docCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "convert.doc",
		Summary:  "Convert a document into a new file named for its format: docx, odt, epub, pptx, html, Markdown and more",
		Keywords: []string{"word", "pandoc", "export", "opendocument", "slides", "ebook"},
		Examples: []plugin.Example{
			{Title: "Markdown into a Word file", Inputs: map[string]any{"file": "~/work/report.md", "out": "~/work/report.docx"}},
		},
		Description: "Converts `file` into `out`, whose extension names the format written: .docx, .odt, .epub, " +
			".pptx, .rtf, .html, .md, .rst, .org, .adoc, .tex, .typ, .wiki, .txt or .ipynb — or `to` names it. " +
			"The format read is the one `file`'s extension names, or `from`. No PDF: pandoc makes one by running a " +
			"TeX engine, which its sandbox does not hold; a .docx, .odt or .html prints to one.\n\n" +
			"A file or URL the document names — an image, an include — is not read, since pandoc runs in its " +
			"sandbox, and the receipt names each one left out. Nothing already there is overwritten, and the file " +
			"is written readable by its owner only.",
		Agent: "Converts the document `file` into the new file `out`, whose extension names the format (.docx, .odt, " +
			".epub, .pptx, .html, .md, .tex, .typ…; no PDF). Never overwrites. Needs a grant naming `out`.",
		// Write, scoped to what it writes: a grant names the file that may be
		// made. What is read is under the roots already, and written to disk,
		// not into the caller's context.
		Safety: plugin.Write,
		// Idempotent: a second run finds the file the first one made and
		// refuses to overwrite it.
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "out",
		Inputs: append([]plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the document to convert"},
			{Name: "out", Type: plugin.Path, Required: true, Help: "the file to write, named for its format; never overwritten"},
			fromField(),
			{Name: "to", Type: plugin.String, Default: "auto", Options: append([]string{"auto"}, writerNames()...),
				Help: "the format to write; auto reads out's extension"},
		}, pandocFields()...),
		Run: runDoc,
	}
}

func runDoc(ctx context.Context, req plugin.Request) (view.View, error) {
	d, verr := openDoc(req)
	if verr != nil {
		return nil, verr
	}
	defer d.Close()
	out := plugin.ExpandHome(strings.TrimSpace(req.String("out")))
	if out == "" {
		return nil, view.Errorf("convert.out.missing", "no file named to write").WithInput("out")
	}
	from, verr := reader(req, d.path)
	if verr != nil {
		return nil, verr
	}
	to, verr := writer(req, out)
	if verr != nil {
		return nil, verr
	}
	if _, err := os.Lstat(out); err == nil {
		return nil, view.Errorf("convert.out.exists", "%s exists already, and is not overwritten", out).WithInput("out")
	}
	if info, err := os.Stat(filepath.Dir(out)); err != nil || !info.IsDir() {
		return nil, view.Errorf("convert.out.nodir", "%s is not a folder here", filepath.Dir(out)).WithInput("out")
	}
	if _, verr := program(req); verr != nil {
		return nil, verr
	}
	if req.DryRun {
		return view.Text{Body: "would convert " + d.describe(from) + " into " + out + " (" + to.name + ")"}, nil
	}

	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, view.Errorf("convert.out.uncreatable", "%s cannot be made: %v", out, unwrapPath(err)).WithInput("out")
	}
	notes, verr := convert(ctx, req, d.file, file, maxBytes(req), from, to, to.standalone)
	if cerr := file.Close(); verr == nil && cerr != nil {
		verr = view.Errorf("convert.out.unwritable", "%s could not be written: %v", out, unwrapPath(cerr)).WithInput("out")
	}
	if verr != nil {
		// The file is this call's own, made with O_EXCL a moment ago: removing
		// it removes nothing anyone else wrote.
		_ = os.Remove(out)
		if verr.Code == "convert.out.toobig" {
			verr = verr.WithHint(req.Surface().SettingName("max-mib") + " is the operator's to raise")
		}
		return nil, verr
	}
	size := int64(0)
	if st, err := os.Stat(out); err == nil {
		size = st.Size()
	}
	pairs := []view.Pair{
		{Key: "created", Value: out},
		{Key: "from", Value: d.describe(from)},
		{Key: "as", Value: to.name + ", " + format.Bytes(size)},
	}
	if len(notes) > 0 {
		pairs = append(pairs, view.Pair{Key: "notes", Value: strings.Join(notes, "; ")})
	}
	return view.KeyValue{Pairs: pairs}, nil
}
