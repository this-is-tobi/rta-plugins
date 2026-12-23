package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// writeKubectl makes path a program that runs script, a link to one program with the
// script beside it. macOS examines a program the first time it is run, and a new one
// for every test had the suite wait minutes for that; this one is examined once.
func writeKubectl(path, script string) error {
	program, err := filepath.Abs(filepath.Join("testdata", "kubectl"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".sh", []byte(script), 0o600); err != nil {
		return err
	}
	if err := os.Symlink(program, path); !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}
