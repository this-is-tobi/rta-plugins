//go:build !race

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/this-is-tobi/rta/pkg/view"
)

// One compressed file does not say how large it is, so the bound on a picture is met by
// reading as much of it, and the race detector makes that a wait for nothing: there is one
// goroutine.
func TestAPictureThatDoesNotSayItIsTooLargeIsReadToTheBound(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "scan.png.zst")
	f, err := os.Create(arc)
	if err != nil {
		t.Fatal(err)
	}
	zw, err := zstd.NewWriter(f)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = zw.Write(aPicture(t))
	_, _ = io.CopyN(zw, zeros{}, 2*maxPicture)
	if err := errors.Join(zw.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	v := shown(t, arc, ".")
	if got := warned(v, "archive.show.picture"); got == "" {
		t.Errorf("warnings = %+v", view.WarningsOf(v))
	}
	// Past the bound and no further: twice as much would cross this one.
	if v, err := run(t, "archive.show", map[string]any{"file": arc, "max-mib": maxPicture>>20 + 1}); err != nil {
		t.Errorf("%+v, %v", v, err)
	}
}
