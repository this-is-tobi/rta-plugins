package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"hash/crc32"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// zipped is one entry of a zip exactly as its header says, true or not.
type zipped struct {
	name   string
	stored string
	method uint16
	flags  uint16
	size   uint64 // as the header says it, or the length of stored when 0
	crc    uint32 // as the header says it, or stored's own when 0
	mode   fs.FileMode
}

func writeZip(t *testing.T, path string, items []zipped) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, it := range items {
		h := &zip.FileHeader{Name: it.name, Method: it.method, Flags: it.flags, CRC32: it.crc,
			CompressedSize64: uint64(len(it.stored)), UncompressedSize64: it.size}
		if h.UncompressedSize64 == 0 {
			h.UncompressedSize64 = uint64(len(it.stored))
		}
		if h.CRC32 == 0 {
			h.CRC32 = crc32.ChecksumIEEE([]byte(it.stored))
		}
		h.SetMode(cmp.Or(it.mode, 0o644))
		w, err := zw.CreateRaw(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(it.stored))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	lzma       = 14
	unassigned = 77
)

// An entry nobody here can read says nothing against the ones beside it, which used to be
// lost with it: the whole zip was called no zip at all.
func TestAZipIsListedThoughOneEntryCannotBeRead(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "mixed.zip")
	writeZip(t, arc, []zipped{
		{name: "plain.txt", stored: "hello"},
		{name: "locked.txt", stored: "0123456789ab?????", flags: 1},
		{name: "small.txt", stored: "?????", method: lzma},
		{name: "odd.txt", stored: "?????", method: unassigned},
	})
	v, err := run(t, "archive.list", map[string]any{"file": arc})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	problem := map[string]string{}
	for i, row := range tbl.Rows {
		problem[tbl.Value(i, 0)] = row[len(row)-1]
	}
	for name, want := range map[string]string{
		"plain.txt": "", "locked.txt": "encrypted", "small.txt": "compressed with LZMA", "odd.txt": "compressed by a method this does not know, number 77",
	} {
		if got, listed := problem[name]; !listed || !strings.Contains(got, want) || (want == "") != (got == "") {
			t.Errorf("%s: listed %v, problem %q, want %q in it", name, listed, got, want)
		}
	}
	_, err = run(t, "archive.unpack", map[string]any{"file": arc, "into": filepath.Join(t.TempDir(), "out")})
	if code(err) != "archive.refused" || !strings.Contains(err.Error(), "locked.txt: encrypted") {
		t.Errorf("err = %v, want the entry it is for and why", err)
	}
}

func TestAnEntryThatIsNotWhatItsHeaderSaysIsNamed(t *testing.T) {
	for name, tc := range map[string]struct {
		entry zipped
		code  string
		says  string
	}{
		"holds more":     {zipped{name: "a.txt", stored: "hello world", size: 5}, "archive.entry.size", "holds more"},
		"holds less":     {zipped{name: "a.txt", stored: "hello", size: 500}, "archive.entry.size", "ends before"},
		"another sum":    {zipped{name: "a.txt", stored: "hello", crc: 1}, "archive.entry.checksum", "checksum"},
		"broken deflate": {zipped{name: "a.txt", stored: "\xff\xff\xff", size: 5, method: zip.Deflate}, "archive.entry.damaged", "a.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			arc := filepath.Join(dir, "a.zip")
			writeZip(t, arc, []zipped{tc.entry})
			_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": filepath.Join(dir, "out")})
			if code(err) != tc.code || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("err = %v (%s), want %s saying %q", err, code(err), tc.code, tc.says)
			}
		})
	}
}

// A download that stopped half way is the commonest damage there is, and what to do about
// it is to fetch the file again, not to doubt its name.
func TestAnArchiveCutShortIsSaidToBe(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	_ = os.MkdirAll(src, 0o755)
	noise := make([]byte, 300<<10)
	seed := rand.NewChaCha8([32]byte{1})
	_, _ = seed.Read(noise)
	_ = os.WriteFile(filepath.Join(src, "noise"), noise, 0o644)
	for _, ext := range []string{".zip", ".tar", ".tar.gz", ".tar.zst", ".tar.sz", ".gz"} {
		t.Run(ext, func(t *testing.T) {
			whole, from := filepath.Join(dir, "whole"+ext), src
			if ext == ".gz" {
				from = filepath.Join(src, "noise")
			}
			if _, err := run(t, "archive.pack", map[string]any{"from": from, "out": whole}); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(whole)
			if err != nil {
				t.Fatal(err)
			}
			cut := filepath.Join(dir, "cut"+ext)
			_ = os.WriteFile(cut, raw[:len(raw)/2], 0o644)
			if _, err := run(t, "archive.list", map[string]any{"file": cut}); code(err) != "archive.truncated" {
				t.Errorf("listed: %v (%s), want archive.truncated", err, code(err))
			}
			into := filepath.Join(dir, "out"+ext)
			if _, err := run(t, "archive.unpack", map[string]any{"file": cut, "into": into}); code(err) != "archive.truncated" {
				t.Errorf("unpacked: %v (%s), want archive.truncated", err, code(err))
			}
			if got := entries(t, into); len(got) != 0 {
				t.Errorf("written: %v", got)
			}
		})
	}
	empty := filepath.Join(dir, "empty.tar.gz")
	_ = os.WriteFile(empty, nil, 0o644)
	if _, err := run(t, "archive.list", map[string]any{"file": empty}); code(err) != "archive.truncated" {
		t.Errorf("an empty file: %v (%s), want archive.truncated", err, code(err))
	}
}
