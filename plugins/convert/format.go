package main

import (
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// docFormat is one format, by the name a caller types and the name pandoc
// gives it.
type docFormat struct {
	name   string
	pandoc string
	exts   []string
	// file marks a format written only to a file: a zip (docx, odt, epub,
	// pptx), or text nobody reads in a reply (RTF, a notebook's JSON).
	file bool
	// standalone marks a format whose file is a whole document only with
	// pandoc's --standalone: an HTML page with its head, a LaTeX file with
	// its preamble. Without it the file is a fragment that opens as nothing.
	standalone bool
}

// readers are the formats a document is read as. A fixed list, never a name
// passed through: pandoc takes the path of a Lua script as a format and runs
// it, and the format+extension grammar would let a caller switch on raw
// passthrough a reader keeps off.
var readers = []docFormat{
	{name: "docx", pandoc: "docx", exts: []string{".docx"}},
	{name: "odt", pandoc: "odt", exts: []string{".odt"}},
	{name: "epub", pandoc: "epub", exts: []string{".epub"}},
	{name: "pptx", pandoc: "pptx", exts: []string{".pptx"}},
	{name: "xlsx", pandoc: "xlsx", exts: []string{".xlsx"}},
	{name: "rtf", pandoc: "rtf", exts: []string{".rtf"}},
	{name: "html", pandoc: "html", exts: []string{".html", ".htm", ".xhtml"}},
	{name: "markdown", pandoc: "markdown", exts: []string{".md", ".markdown"}},
	{name: "gfm", pandoc: "gfm"},
	{name: "commonmark", pandoc: "commonmark"},
	{name: "rst", pandoc: "rst", exts: []string{".rst"}},
	{name: "org", pandoc: "org", exts: []string{".org"}},
	{name: "asciidoc", pandoc: "asciidoc", exts: []string{".adoc", ".asciidoc"}},
	{name: "latex", pandoc: "latex", exts: []string{".tex", ".latex"}},
	{name: "typst", pandoc: "typst", exts: []string{".typ"}},
	{name: "mediawiki", pandoc: "mediawiki", exts: []string{".wiki", ".mediawiki"}},
	{name: "textile", pandoc: "textile", exts: []string{".textile"}},
	{name: "djot", pandoc: "djot", exts: []string{".dj", ".djot"}},
	{name: "docbook", pandoc: "docbook", exts: []string{".dbk"}},
	{name: "jats", pandoc: "jats"},
	{name: "ipynb", pandoc: "ipynb", exts: []string{".ipynb"}},
	{name: "fb2", pandoc: "fb2", exts: []string{".fb2"}},
	{name: "opml", pandoc: "opml", exts: []string{".opml"}},
	{name: "csv", pandoc: "csv", exts: []string{".csv"}},
	{name: "tsv", pandoc: "tsv", exts: []string{".tsv"}},
}

// writers are the formats a document is written as. Markdown is GitHub's:
// pipe tables, fenced code, and the dialect an agent and most renderers read.
var writers = []docFormat{
	{name: "markdown", pandoc: "gfm", exts: []string{".md", ".markdown"}},
	{name: "commonmark", pandoc: "commonmark"},
	{name: "plain", pandoc: "plain", exts: []string{".txt"}},
	{name: "html", pandoc: "html5", exts: []string{".html", ".htm"}, standalone: true},
	{name: "rst", pandoc: "rst", exts: []string{".rst"}},
	{name: "org", pandoc: "org", exts: []string{".org"}},
	{name: "asciidoc", pandoc: "asciidoc", exts: []string{".adoc", ".asciidoc"}},
	{name: "latex", pandoc: "latex", exts: []string{".tex", ".latex"}, standalone: true},
	{name: "typst", pandoc: "typst", exts: []string{".typ"}, standalone: true},
	{name: "mediawiki", pandoc: "mediawiki", exts: []string{".wiki", ".mediawiki"}},
	{name: "jira", pandoc: "jira"},
	{name: "docx", pandoc: "docx", exts: []string{".docx"}, file: true},
	{name: "odt", pandoc: "odt", exts: []string{".odt"}, file: true},
	{name: "epub", pandoc: "epub3", exts: []string{".epub"}, file: true},
	{name: "pptx", pandoc: "pptx", exts: []string{".pptx"}, file: true},
	{name: "rtf", pandoc: "rtf", exts: []string{".rtf"}, file: true, standalone: true},
	{name: "ipynb", pandoc: "ipynb", exts: []string{".ipynb"}, file: true},
}

func readerNames() []string { return names(readers, false) }

// textNames are the formats an answer can be given in: the writers that are
// text a person or an agent reads.
func textNames() []string { return names(writers, true) }

func writerNames() []string { return names(writers, false) }

func names(fs []docFormat, textOnly bool) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		if !textOnly || !f.file {
			out = append(out, f.name)
		}
	}
	return out
}

func byName(fs []docFormat, name string) (docFormat, bool) {
	for _, f := range fs {
		if f.name == name {
			return f, true
		}
	}
	return docFormat{}, false
}

func byExt(fs []docFormat, path string) (docFormat, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	for _, f := range fs {
		for _, e := range f.exts {
			if e == ext {
				return f, true
			}
		}
	}
	return docFormat{}, false
}

// reader is the format the document named by the `file` input is read as:
// `from` when it names one, else the file's extension.
func reader(req plugin.Request, file string) (docFormat, *view.Error) {
	from := strings.TrimSpace(req.String("from"))
	if from != "" && from != "auto" {
		f, ok := byName(readers, from)
		if !ok {
			return docFormat{}, view.Errorf("convert.from.unknown", "%q is not a format read here", from).
				WithHint("one of: " + strings.Join(readerNames(), ", ")).WithInput("from")
		}
		return f, nil
	}
	if f, ok := byExt(readers, file); ok {
		return f, nil
	}
	sf := req.Surface()
	if strings.EqualFold(filepath.Ext(file), ".pdf") {
		return docFormat{}, view.Errorf("convert.from.pdf", "pandoc does not read PDF").
			WithHint("a PDF holds placed glyphs, not a document's structure: pdf.text, of the pdf plugin, reads its text, " +
				"and the source the PDF was made from converts").
			WithInput("file")
	}
	return docFormat{}, view.Errorf("convert.from.unknown", "%s's extension names no format read here", filepath.Base(file)).
		WithHint(sf.InputName("from") + " names it: " + strings.Join(readerNames(), ", ")).WithInput("from")
}

// writer is the format a file named out is written as: `to` when it names
// one, else out's extension.
func writer(req plugin.Request, out string) (docFormat, *view.Error) {
	to := strings.TrimSpace(req.String("to"))
	if to != "" && to != "auto" {
		f, ok := byName(writers, to)
		if !ok {
			return docFormat{}, view.Errorf("convert.to.unknown", "%q is not a format written here", to).
				WithHint("one of: " + strings.Join(writerNames(), ", ")).WithInput("to")
		}
		return f, nil
	}
	if f, ok := byExt(writers, out); ok {
		return f, nil
	}
	if strings.EqualFold(filepath.Ext(out), ".pdf") {
		return docFormat{}, view.Errorf("convert.to.pdf", "PDF is not written here").
			WithHint("pandoc makes a PDF by running a TeX engine, a second program its sandbox does not hold; " +
				".docx, .odt or .html print to one").WithInput("out")
	}
	return docFormat{}, view.Errorf("convert.to.unknown", "%s's extension names no format written here", filepath.Base(out)).
		WithHint(req.Surface().InputName("to") + " names it: " + strings.Join(writerNames(), ", ")).WithInput("to")
}
