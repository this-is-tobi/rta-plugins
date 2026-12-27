package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// writeKubectl makes path a program that runs script, a link to one program with the
// script beside it. macOS examines a program the first time it is run, and a new one
// for every test had the suite wait minutes for that; this one is examined once.
//
// On macOS sh is a program that starts bash, and starting is most of what a script this
// short takes. dash is there too, and is what sh is on the Linux the CI runs these on.
func writeKubectl(path, script string) error {
	name := "kubectl"
	if runtime.GOOS == "darwin" {
		name = "kubectl-dash"
	}
	program, err := filepath.Abs(filepath.Join("testdata", name))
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
