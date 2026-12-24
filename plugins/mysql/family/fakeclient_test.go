package family

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// writeClient makes path a client tool that runs script, a link to one program with
// the script beside it. macOS examines a program the first time it is run, one at a
// time, and a new one for every test is a wait for each; this one is examined once.
// Writing to path itself would write through the link into the program every other
// test runs, so what a fake does is changed by calling this again.
//
// The stand-ins that are only ever looked up on $PATH, and never started, are
// written where they are used: nothing examines what is not run.
func writeClient(path, script string) error {
	program, err := filepath.Abs(filepath.Join("testdata", "client"))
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
