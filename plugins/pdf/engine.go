package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/klippa-app/go-pdfium"
	pdferrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// wasmPage is the size of one page of WebAssembly memory, the unit wazero
// caps a module's memory in.
const wasmPage = 64 << 10

// compileWorkers is how many cores compile PDFium, where there are that many.
// Every process pays for one compile before its first answer, and a command
// line is a process per call, so this is most of what such a call waits for.
// Measured on an M3 Max: 1.7 s and 336 MB at the peak with one worker, 0.8 s
// and 402 MB with two, 0.5 s and 477 MB with four, and nothing worth its
// memory after that.
const compileWorkers = 4

// engines holds one compiled PDFium per heap bound, since the bound is a
// setting of the runtime that compiles it. There is one in practice: the
// bound is the operator's, and changes only when their configuration does.
var engines = struct {
	sync.Mutex
	pools map[int]pdfium.Pool
}{pools: map[int]pdfium.Pool{}}

// engine is PDFium compiled for heapMiB, the first call paying for the
// compiling.
//
// **No file system.** go-pdfium mounts the whole disk into PDFium when it is
// given no file-system configuration at all, so an empty one is passed, which
// mounts nothing: a document's bytes are the only thing PDFium sees, and a
// path it is asked to open — by a document, or by a bug — names nothing it
// can read. TestPDFiumSeesNoFiles holds that.
//
// **One instance at a time.** heap-mib bounds an instance, and two documents
// read at once would be twice the bound the operator set; a second call waits
// for the first, within its own timeout.
//
// **An instance per call.** go-pdfium makes a new instance for each
// GetInstance unless told to reuse them, which is what is wanted: WebAssembly
// memory grows and is never given back while its instance lives, and an
// instance a document crashed is not one to hand the next document.
func engine(heapMiB int) (pdfium.Pool, error) {
	engines.Lock()
	defer engines.Unlock()
	if pool, ok := engines.pools[heapMiB]; ok {
		return pool, nil
	}
	config := wazero.NewRuntimeConfig().
		// What go-pdfium's own default enables: PDFium's setjmp and longjmp
		// are compiled to WebAssembly exception handling.
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		// Counted in int: 4096 MiB in bytes is 2^32, which a uint32 shift
		// wraps to a limit of nothing.
		WithMemoryLimitPages(uint32(heapMiB << 20 / wasmPage)). //nolint:gosec // heapMiB is held to 64..4096 by its input
		// So that the end of a call's context stops PDFium where it is,
		// rather than leaving a parse to run on after the call was answered.
		WithCloseOnContextDone(true)
	pool, err := webassembly.Init(webassembly.Config{
		Context:       experimental.WithCompilationWorkers(context.Background(), min(compileWorkers, runtime.GOMAXPROCS(0))),
		MinIdle:       0,
		MaxIdle:       1,
		MaxTotal:      1,
		FSConfig:      wazero.NewFSConfig(),
		RuntimeConfig: config,
		Stdout:        io.Discard,
		Stderr:        io.Discard,
	})
	if err != nil {
		return nil, err
	}
	// Compiling PDFium's six megabytes of WebAssembly draws some 300 MB from
	// the system, and the ten that stay in use are all of it that is not
	// garbage the moment the compile ends. The runtime returns the rest only
	// gradually, so a plugin process that stays up for days would hold it
	// from its first call: measured on macOS, 297 MB of physical footprint
	// kept, 60 MB once returned. ps reports the same either way there, since
	// memory handed back stays counted as resident until the system wants it.
	debug.FreeOSMemory()
	engines.pools[heapMiB] = pool
	return pool, nil
}

// withPDFium gives fn a PDFium instance of its own for one call, bounded by
// the call's timeout and heap, and words what stopped it.
func withPDFium(ctx context.Context, req plugin.Request, fn func(p pdfium.Pdfium) *view.Error) (verr *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, req.Duration("timeout"))
	defer cancel()
	pool, err := engine(req.Int("heap-mib"))
	if err != nil {
		return view.Errorf("pdf.engine", "PDFium could not start: %v", err).
			WithHint(req.Surface().SettingName("heap-mib") + " may be too small for PDFium itself, which needs about 20 MiB")
	}
	inst, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return timedOut(req)
		}
		return view.Errorf("pdf.engine", "PDFium could not start: %v", err)
	}
	// Kill, not Close: it cancels the instance's own context, which wazero
	// is watching inside PDFium's code (WithCloseOnContextDone), and does not
	// wait for the lock the running call holds.
	stop := context.AfterFunc(ctx, func() { _ = inst.Kill() })
	defer func() {
		if p := recover(); p != nil {
			verr = view.Errorf("pdf.failed", "PDFium stopped: %v", p)
		}
		if stop() {
			_ = inst.Close()
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			verr = timedOut(req)
		}
	}()
	return fn(inst)
}

func timedOut(req plugin.Request) *view.Error {
	return view.Errorf("pdf.timeout", "the PDF took longer than the %s a call may take", req.String("timeout")).
		WithHint(req.Surface().SettingName("timeout") + " is the operator's to raise")
}

// failed words an error PDFium answered with, for the document at path.
func failed(req plugin.Request, path string, err error) *view.Error {
	switch {
	case errors.Is(err, pdferrors.ErrPassword):
		return view.Errorf("pdf.file.locked", "%s needs a password to open, which this plugin does not take", path).
			WithInput("file")
	case errors.Is(err, pdferrors.ErrFormat), errors.Is(err, pdferrors.ErrFile):
		return view.Errorf("pdf.file.notpdf", "%s is not a PDF PDFium can read", path).WithInput("file")
	case errors.Is(err, pdferrors.ErrSecurity):
		return view.Errorf("pdf.file.locked", "%s is encrypted in a way PDFium does not support", path).WithInput("file")
	case strings.Contains(err.Error(), "could not allocate memory"):
		return view.Errorf("pdf.heap", "%s needs more memory than the %s PDFium may use",
			path, format.Bytes(int64(req.Int("heap-mib"))<<20)).
			WithHint(req.Surface().SettingName("heap-mib") + " is the operator's to raise")
	case strings.Contains(err.Error(), "wasm error: unreachable"):
		// PDFium aborting: its allocator gives up this way when the memory
		// it may use runs out, and so does a check it fails. Which one it was
		// is not on the error, so the message says what is likeliest and the
		// stack of WebAssembly function numbers stays out of it.
		return view.Errorf("pdf.aborted", "PDFium gave up on %s, as it does when the %s it may use runs out",
			path, format.Bytes(int64(req.Int("heap-mib"))<<20)).
			WithHint(req.Surface().SettingName("heap-mib") + " is the operator's to raise, if the PDF is one to trust with more")
	}
	first, _, _ := strings.Cut(err.Error(), "\n")
	return view.Errorf("pdf.failed", "PDFium could not read %s: %s", path, first)
}

// document is a PDF opened in one PDFium instance.
type document struct {
	path  string
	size  int64
	ref   references.FPDF_DOCUMENT
	pages int
}

// load hands PDFium the bytes of the PDF at path, read by the plugin.
func load(req plugin.Request, p pdfium.Pdfium, f *pdfFile) (*document, *view.Error) {
	opened, err := p.OpenDocument(&requests.OpenDocument{File: &f.data})
	if err != nil {
		return nil, failed(req, f.path, err)
	}
	count, err := p.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: opened.Document})
	if err != nil {
		return nil, failed(req, f.path, err)
	}
	return &document{path: f.path, size: int64(len(f.data)), ref: opened.Document, pages: count.PageCount}, nil
}

// encrypted reports whether d is protected, and the revision of its security
// handler when it is.
func (d *document) encrypted(p pdfium.Pdfium) (int, bool) {
	rev, err := p.FPDF_GetSecurityHandlerRevision(&requests.FPDF_GetSecurityHandlerRevision{Document: d.ref})
	if err != nil || rev.SecurityHandlerRevision < 0 {
		return 0, false
	}
	return rev.SecurityHandlerRevision, true
}

// unprotected refuses a protected PDF to a call that writes its pages into a
// new file. The pages PDFium copies carry none of the source's encryption or
// permissions, so writing them would be removing a protection somebody put
// there, quietly, as a side effect of rotating a page.
func (d *document) unprotected(p pdfium.Pdfium, input string) *view.Error {
	if rev, ok := d.encrypted(p); ok {
		return view.Errorf("pdf.file.protected", "%s is encrypted (security revision %d), and its pages "+
			"would be written without that protection", d.path, rev).
			WithHint("pdf.text still reads it; rearranging a protected PDF is left to a tool its owner chooses").
			WithInput(input)
	}
	return nil
}

func (d *document) describe() string {
	return fmt.Sprintf("%s (%s, %s)", d.path, format.Count(d.pages, "page", "pages"), format.Bytes(d.size))
}
