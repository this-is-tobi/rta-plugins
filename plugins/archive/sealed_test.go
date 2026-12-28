package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// costing is an archive sealed with a passphrase, whose header then asks for
// 2^factor of work to try one. The header is not sealed: what would tell it was
// changed is read with the key that work gives.
func costing(t *testing.T, name string, factor int) string {
	t.Helper()
	dir := t.TempDir()
	from, out := filepath.Join(dir, "f"), filepath.Join(dir, name)
	if err := os.WriteFile(from, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "archive.pack", map[string]any{"from": from, "out": out, "passphrase": "right"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	sealed, asked := []byte(" "+strconv.Itoa(scryptWorkFactor)+"\n"), []byte(" "+strconv.Itoa(factor)+"\n")
	if bytes.Count(raw[:200], sealed) != 1 {
		t.Fatalf("the header names no factor of %d: %q", scryptWorkFactor, raw[:200])
	}
	if err := os.WriteFile(out, bytes.Replace(raw, sealed, asked, 1), 0o600); err != nil {
		t.Fatal(err)
	}
	return out
}

// A sealed archive says itself what trying a passphrase on it costs, and a list
// of it, which is a read, paid whatever it said: gigabytes, for a file of a
// thousand bytes. One that asks for more than the bound is refused before any
// of it is spent, however it is read and whatever it holds.
func TestAnArchiveThatAsksForTooMuchWorkIsRefused(t *testing.T) {
	refused := func(id, file string, factor int, inputs map[string]any) {
		t.Helper()
		inputs["file"], inputs["passphrase"] = file, "right"
		_, err := run(t, id, inputs)
		verr := view.AsError(err, "")
		if verr == nil || verr.Code != "archive.sealed.costly" || !strings.Contains(verr.Message, strconv.Itoa(factor)) || verr.Hint == "" {
			t.Errorf("%s of %s asking for %d: %+v, want archive.sealed.costly saying so", id, filepath.Base(file), factor, verr)
		}
	}
	for _, name := range []string{"f.tar.age", "f.zip.age", "f.gz.age"} {
		file := costing(t, name, 1000)
		refused("archive.list", file, 1000, map[string]any{})
		refused("archive.show", file, 1000, map[string]any{"entry": "f"})
		refused("archive.unpack", file, 1000, map[string]any{"into": filepath.Join(t.TempDir(), "out")})
	}
	// The bound itself once: what is refused here is what is spent without it.
	refused("archive.list", costing(t, "f.tar.age", maxWorkFactor+1), maxWorkFactor+1, map[string]any{})
}
