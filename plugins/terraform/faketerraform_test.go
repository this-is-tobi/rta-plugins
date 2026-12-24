package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// source is the plugin's own folder, which the tests of a tool that works in the folder it
// is started in do not stay in.
var source = func() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return dir
}()

// configured makes dir a folder that holds a configuration.
func configured(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeTerraform makes path a program that runs script, a link to one program with
// the script beside it. macOS examines a program the first time it is run, one at a
// time, and a new one for every test had the suite spend most of its time waiting
// for that; this one is examined once. Writing to path itself would write through
// the link into the program every other test runs, so what a fake does is changed
// by calling this again.
func writeTerraform(path, script string) error {
	program := filepath.Join(source, "testdata", "terraform")
	if err := os.WriteFile(path+".sh", []byte(script), 0o600); err != nil {
		return err
	}
	if err := os.Symlink(program, path); !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}
