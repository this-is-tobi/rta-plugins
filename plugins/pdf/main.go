// Command rta-plugin-pdf reads PDF files and rearranges their pages with
// PDFium, the PDF engine of Chrome, compiled to WebAssembly and run inside
// this process.
//
// # Why WebAssembly
//
// A PDF is a container of compressed streams, fonts, forms and scripts, and
// the native parsers an agent with a shell would run on whatever file it was
// handed — pdftotext, mutool, PDFium itself as a native library — have a long
// record of memory-corruption bugs that a crafted file turns into code
// running as whoever opened it. Here the parser is compiled to WebAssembly
// and run by wazero, a runtime written in Go, and what that buys is the
// reason this plugin exists:
//
//   - a bug in PDFium stays inside its sandbox: its memory is one block the
//     runtime hands it, and no address it can form reaches the rest of this
//     process;
//   - it is given no file system and no network. The plugin reads the file
//     and hands PDFium the bytes, and writes the bytes PDFium hands back;
//   - its memory is capped (heap-mib), and a call that runs past its time
//     (timeout) is stopped inside PDFium, not left to finish;
//   - each call gets an instance of its own, closed after it, so nothing a
//     document did outlives its call, and the memory WebAssembly never gives
//     back is returned with the instance;
//   - this build of PDFium runs none of the JavaScript a PDF may carry, and
//     there is nothing to install besides this binary.
//
// The price is size — PDFium is six megabytes of WebAssembly inside the
// binary — and the first call of a process, which compiles it: about half a
// second on four cores, two on one. Every call after that starts an instance
// in about a millisecond.
//
// # What it does not do
//
// It makes no PDF from another format (convert writes .docx, .odt and .html,
// which print to one), reads no text from a scanned page, which needs
// character recognition, and opens no PDF that needs a password.
//
// # Reading is disclosing
//
// pdf.show draws a page for the person at the terminal, and is never offered to
// an agent. pdf.text answers with the document's text, into the agent's
// context, so a grant names the file, as convert.text's does. pdf.extract, pdf.merge and
// pdf.rotate write a new file, never over one, and a grant names it.
//
// # Paths
//
// Over MCP every path is judged by rta against the server's roots, and what
// this plugin is handed is the path rta judged.
//
// Build it and put it on your $PATH as `rta-plugin-pdf`:
//
//	cd plugins/pdf && go build -o ~/.local/bin/rta-plugin-pdf .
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
		Name:    "pdf",
		Summary: "PDF files read and rearranged by PDFium in a WebAssembly sandbox: show a page, text, merge, rotate",
		Version: version,
		Capabilities: []plugin.Capability{
			inspectCapability(),
			showCapability(),
			textCapability(),
			extractCapability(),
			mergeCapability(),
			rotateCapability(),
		},
	}
}

// engineFields are the bounds PDFium runs within. Local, all of them: an
// agent that could raise one could hand PDFium the document the bound exists
// to stop.
func engineFields() []plugin.Field {
	return []plugin.Field{
		{Name: "max-mib", Type: plugin.Int, Config: "max-mib", Default: 64, Min: 1, Max: 1024, Local: true,
			Help: "the largest PDF read, and the largest written, in MiB"},
		{Name: "heap-mib", Type: plugin.Int, Config: "heap-mib", Default: 1024, Min: 64, Max: 4096, Local: true,
			Help: "the most memory PDFium may use, in MiB"},
		{Name: "timeout", Type: plugin.Duration, Config: "timeout", Default: "2m", Min: "1s", Max: "1h", Local: true,
			Help: "how long one call may take"},
	}
}

func fileField(help string) plugin.Field {
	return plugin.Field{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: help}
}

func outField() plugin.Field {
	return plugin.Field{Name: "out", Type: plugin.Path, Required: true, Help: "the PDF to write; never overwritten"}
}
