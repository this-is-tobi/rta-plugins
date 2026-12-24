// Command rta-plugin-convert turns a document from one format into another
// with pandoc: a Word file, an OpenDocument text, an EPUB, a web page or a
// slide deck read as Markdown, or Markdown written as a Word file.
//
// # What it is for
//
// An agent cannot read a .docx: it is a zip of XML. pandoc can, and an agent
// with a shell would run it — with everything pandoc reads besides the file.
// A LaTeX \input or an RST include pulls another file of the machine into the
// output, an image the document names is fetched from wherever it says, the
// user's data folder adds its templates and reference documents, and a
// crafted document takes as much memory and time as it was crafted to. What
// this adds is pandoc held to the one document it was handed:
//
//   - the plugin opens the document and the file it writes itself, and pandoc
//     sees only its standard input and output: no path of the caller's
//     reaches pandoc's command line, and every argument is one of this
//     plugin's own words;
//   - pandoc runs with --sandbox, which keeps its readers and writers from
//     opening any file or URL, so an include, an image or a stylesheet a
//     document names is not read, and the conversion goes on without it;
//   - its data folder is one that cannot exist and its environment is empty,
//     so no template, reference document or GHCRTS setting of the user's
//     joins in, and the formats are a fixed list — pandoc also takes the path
//     of a Lua script as a format, and runs it;
//   - the size of what it reads and writes, its heap and its time are bounded
//     by limits the operator sets and an agent cannot raise;
//   - no PDF: pandoc makes one by running a TeX engine, a second program with
//     a reach of its own that --sandbox does not cover.
//
// # Reading is disclosing
//
// convert.text answers with the document's content, into the agent's context,
// so a grant names the file, as gitlab.log.get's names the project whose logs
// it opens. convert.doc writes a new file, never over one, and a grant names
// that file.
//
// # Paths
//
// Over MCP every path is judged by rta against the server's roots, and what
// this plugin is handed is the path rta judged.
//
// Build it and put it on your $PATH as `rta-plugin-convert`:
//
//	cd plugins/convert && go build -o ~/.local/bin/rta-plugin-convert .
package main

import (
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
)

func main() { sdk.Serve(Plugin()) }

// version is what this build claims to be, stamped by whatever built it:
// `-X main.version=`, which is the Makefile's flag and GoReleaser's own
// default. A build nobody stamped says "dev" rather than claiming a release
// number that was never cut.
var version = "dev"

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "convert",
		Summary: "Documents converted with pandoc, held to the one file: Word, OpenDocument, EPUB, HTML to Markdown and back",
		Version: version,
		Runs:    []plugin.Program{{Name: "pandoc", Setting: "pandoc"}},
		Capabilities: []plugin.Capability{
			overviewCapability(),
			textCapability(),
			docCapability(),
		},
	}
}

// pandocFields are which pandoc runs and the bounds it runs within. Local,
// all of them: an agent that could name the program would run a program of
// its choosing, and one that could raise a bound could hand pandoc the
// document the bound exists to stop.
func pandocFields() []plugin.Field {
	return []plugin.Field{
		{Name: "pandoc", Type: plugin.String, Config: "pandoc", Default: defaultPandoc, Local: true,
			Help: "the pandoc program: a name on $PATH, or its path"},
		{Name: "max-mib", Type: plugin.Int, Config: "max-mib", Default: 64, Min: 1, Max: 4096, Local: true,
			Help: "the largest document read, and the largest file written, in MiB"},
		{Name: "heap-mib", Type: plugin.Int, Config: "heap-mib", Default: 1024, Min: 64, Max: 65536, Local: true,
			Help: "the most memory pandoc may use, in MiB"},
		{Name: "timeout", Type: plugin.Duration, Config: "timeout", Default: "2m", Min: "1s", Max: "1h", Local: true,
			Help: "how long one conversion may take"},
	}
}

func fromField() plugin.Field {
	return plugin.Field{Name: "from", Type: plugin.String, Default: "auto", Options: append([]string{"auto"}, readerNames()...),
		Help: "what the document is; auto reads its extension"}
}
