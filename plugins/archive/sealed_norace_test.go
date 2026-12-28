//go:build !race

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The bound on what an archive may ask for stays above what age seals with, or
// an archive sealed here, or by age itself, would be refused on its way back.
func TestAnArchiveSealedAtAgesOwnCostOpens(t *testing.T) {
	lowered := scryptWorkFactor
	scryptWorkFactor = shippedWorkFactor
	defer func() { scryptWorkFactor = lowered }()
	dir := t.TempDir()
	from, out := filepath.Join(dir, "f"), filepath.Join(dir, "f.tar.age")
	if err := os.WriteFile(from, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "archive.pack", map[string]any{"from": from, "out": out, "passphrase": "right"}); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "archive.list", map[string]any{"file": out, "passphrase": "right"}); err != nil {
		t.Errorf("%v", err)
	}
}
