package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// writeSparse writes a tar of one sparse file, as GNU tar keeps one: its first block of
// data, and a header that says the rest of size is a hole. archive/tar writes none, so
// the header is made here.
func writeSparse(t *testing.T, path, name string, size int64) {
	t.Helper()
	const data = 512
	h := make([]byte, 512)
	octal := func(at, width int, n int64) { copy(h[at:], fmt.Sprintf("%0*o\x00", width-1, n)) }
	copy(h, name)
	octal(100, 8, 0o644)
	octal(108, 8, 0)
	octal(116, 8, 0)
	octal(124, 12, data)
	octal(136, 12, 0)
	h[156] = 'S'
	copy(h[257:], "ustar  \x00")
	octal(386, 12, 0)
	octal(398, 12, data)
	octal(483, 12, size)
	copy(h[148:], "        ")
	sum := 0
	for _, b := range h {
		sum += int(b)
	}
	copy(h[148:], fmt.Sprintf("%06o\x00 ", sum))
	out := append(h, bytes.Repeat([]byte("x"), data)...)
	if err := os.WriteFile(path, append(out, make([]byte, 1024)...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 2 KiB of tar that say they are 64 MiB: the hole of a sparse file comes out of the
// reader without a byte read, and is written to the disk all the same.
func TestTheHoleOfASparseFileIsCountedAgainstTheBound(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "sparse.tar")
	writeSparse(t, arc, "disk.img", 64<<20)
	into := filepath.Join(dir, "out")
	if _, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into, "max-mib": 4}); code(err) != "archive.toobig" {
		t.Fatalf("err = %v, want archive.toobig", err)
	}
	if got := entries(t, into); len(got) != 0 {
		t.Errorf("written: %v", got)
	}
	if got := verdictOf(t, map[string]any{"file": arc, "max-mib": 4}); !strings.Contains(got, "would refuse it: it unpacks to more than") {
		t.Errorf("verdict = %q, want what archive.unpack answers", got)
	}
}

func TestASparseFileInsideTheBoundIsUnpackedWhole(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "sparse.tar")
	writeSparse(t, arc, "disk.img", 2<<20)
	into := filepath.Join(dir, "out")
	if _, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into, "max-mib": 4}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(into, "disk.img")); err != nil || info.Size() != 2<<20 {
		t.Errorf("disk.img = %v, %v", info, err)
	}
}

// A zip is listed from its directory, so nothing of it is decompressed to be counted: what
// it unpacks to is what its entries say.
func TestAZipIsJudgedByTheSizesItsEntriesSay(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "zeros.zip")
	f, err := os.Create(arc)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range []string{"a", "b", "c"} {
		w, _ := zw.Create(name)
		_, _ = w.Write(make([]byte, 2<<20))
	}
	_ = zw.Close()
	_ = f.Close()
	if got := verdictOf(t, map[string]any{"file": arc, "max-mib": 4}); !strings.Contains(got, "would refuse it: it unpacks to more than") {
		t.Errorf("verdict = %q, want what archive.unpack answers", got)
	}
	if got := verdictOf(t, map[string]any{"file": arc}); !strings.Contains(got, "would unpack it: 3 entries, 6.0 MiB decompressed from ") {
		t.Errorf("verdict = %q, want the 6 MiB it unpacks to", got)
	}
}

func verdictOf(t *testing.T, inputs map[string]any) string {
	t.Helper()
	v, err := run(t, "archive.list", inputs)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range v.(view.Table).Warnings {
		if w.Code == "archive.verdict" {
			return w.Message
		}
	}
	t.Fatalf("no verdict on %+v", v)
	return ""
}

// A reader that asks for so many bytes and is given them drops the error that came with the
// last, and one that skips a small file asks for as many as there are. So the bound has to
// hold on the next read too.
func TestAListingOfManySmallFilesStopsAtTheBound(t *testing.T) {
	var items []item
	for i := range 2000 {
		items = append(items, item{name: itoa(i), body: string(make([]byte, 512))})
	}
	arc := filepath.Join(t.TempDir(), "small.tar.gz")
	writeTar(t, arc, items)
	v, err := run(t, "archive.list", map[string]any{"file": arc, "max-mib": 1, "limit": 5000})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(v.(view.Table).Rows); got == 0 || got > 1<<10+1 { // the last of them crosses it
		t.Errorf("%d entries of 1 KiB, header and all, are listed within a bound of 1 MiB", got)
	}
	if got := verdictOf(t, map[string]any{"file": arc, "max-mib": 1}); !strings.Contains(got, "would refuse it: it unpacks to more than") {
		t.Errorf("verdict = %q", got)
	}
}
