package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// writeTool makes path a client tool that runs script, a link to one program with
// the script beside it. macOS examines a program the first time it is run, one at a
// time, and a new one for every test is a wait for each; this one is examined once.
// Writing to path itself would write through the link into the program every other
// test runs, so what a fake does is changed by calling this again.
func writeTool(path, script string) error {
	program, err := filepath.Abs(filepath.Join("testdata", "tool"))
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
