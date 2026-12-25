package main

import (
	"archive/tar"
	"archive/zip"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// problemsOf is what a listing of arc says about each entry of it.
func problemsOf(t *testing.T, arc string) map[string]string {
	t.Helper()
	v, err := run(t, "archive.list", map[string]any{"file": arc})
	if err != nil {
		t.Fatal(err)
	}
	tbl, said := v.(view.Table), map[string]string{}
	for i, row := range tbl.Rows {
		said[tbl.Value(i, 0)] = row[len(row)-1]
	}
	return said
}

// An archive need not declare the folders its entries are in, so a name can be taken for a
// folder with no entry that says so. What is not one under that name stopped the unpacking
// where it came, with everything before it written.
func TestWhatTakesTheNameOfAFolderIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	for name, tc := range map[string]struct {
		items []item
		bad   string
	}{
		"a file":               {[]item{{name: "docs/a.txt", body: "a"}, {name: "docs", body: "x"}}, "docs"},
		"a link":               {[]item{{name: "docs/a.txt", body: "a"}, {name: "docs", typ: tar.TypeSymlink, link: "other"}}, "docs"},
		"a hard link":          {[]item{{name: "docs/a.txt", body: "a"}, {name: "docs", typ: tar.TypeLink, link: "docs/a.txt"}}, "docs"},
		"a folder further up":  {[]item{{name: "a/b/c/d.txt", body: "a"}, {name: "a/b", body: "x"}}, "a/b"},
		"above a declared one": {[]item{{name: "a/b/", typ: tar.TypeDir, mode: 0o755}, {name: "a", body: "x"}}, "a"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			arc, into := filepath.Join(dir, "a.tar.gz"), filepath.Join(dir, "out")
			writeTar(t, arc, tc.items)
			says := "in the place of " + tc.bad + ", a folder that other entries are in"
			if got := problemsOf(t, arc)[tc.bad]; got != says {
				t.Errorf("%s is listed with %q, want %q", tc.bad, got, says)
			}
			_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
			if code(err) != "archive.refused" || !strings.Contains(err.Error(), tc.bad+": "+says) {
				t.Errorf("err = %v (%s), want archive.refused naming %s", err, code(err), tc.bad)
			}
			if got := entries(t, into); len(got) != 0 {
				t.Errorf("written: %v", got)
			}
		})
	}
}

// A folder declared after what is in it is the same folder, as zip and tar both write one.
func TestAFolderDeclaredAfterWhatIsInItIsUnpacked(t *testing.T) {
	dir := t.TempDir()
	arc, into := filepath.Join(dir, "a.tar.gz"), filepath.Join(dir, "out")
	writeTar(t, arc, []item{{name: "docs/deep/a.txt", body: "a"}, {name: "docs/", typ: tar.TypeDir, mode: 0o755},
		{name: "docs/deep/", typ: tar.TypeDir, mode: 0o755}, {name: "docs/", typ: tar.TypeDir, mode: 0o755}})
	if _, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(entries(t, into), " "); got != "docs docs/deep docs/deep/a.txt" {
		t.Errorf("written: %s", got)
	}
}

// Below a link the archive made, every entry has the problem and not only the first in each
// folder: the listing says which ones an unpacking refuses.
func TestEveryEntryBelowALinkIsListedWithIt(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, []item{{name: "x", typ: tar.TypeSymlink, link: "real"}, {name: "x/d/one", body: "1"}, {name: "x/d/two", body: "2"}})
	said := problemsOf(t, arc)
	for _, name := range []string{"x/d/one", "x/d/two"} {
		if !strings.Contains(said[name], "written through x, a link") {
			t.Errorf("%s is listed with %q", name, said[name])
		}
	}
}

// The folders of a path are made on the disk like any other, so they count against the most
// entries an archive may hold: one file can name two thousand of them.
func TestTheFoldersOnlyAPathNamesCountAgainstTheBound(t *testing.T) {
	dir := t.TempDir()
	arc, into := filepath.Join(dir, "a.tar.gz"), filepath.Join(dir, "out")
	writeTar(t, arc, []item{{name: strings.Repeat("d/", 50) + "one", body: "1"}, {name: "two", body: "2"}})
	for most, want := range map[int]string{51: "archive.toomany", 52: ""} {
		_, err := dry(t, "archive.unpack", map[string]any{"file": arc, "into": into, "max-entries": most})
		if code(err) != want {
			t.Errorf("with %d entries at most: %v (%s), want %q", most, err, code(err), want)
		}
		if got, refuses := verdictOf(t, map[string]any{"file": arc, "max-entries": most}), want != ""; strings.Contains(got, "would refuse") != refuses {
			t.Errorf("with %d entries at most the listing says %q", most, got)
		}
	}
	// Declared, a folder is an entry and is not counted twice.
	declared := filepath.Join(dir, "b.tar.gz")
	writeTar(t, declared, []item{{name: "d/one", body: "1"}, {name: "d/", typ: tar.TypeDir, mode: 0o755}, {name: "two", body: "2"}})
	if _, err := dry(t, "archive.unpack", map[string]any{"file": declared, "into": into, "max-entries": 3}); err != nil {
		t.Errorf("three entries were counted for more: %v", err)
	}
}

// One link that cannot be read says nothing against the entries beside it, which were lost
// with it: a zip keeps what a link leads to as its content, and the listing read it.
func TestAZipIsListedThoughOneLinkIsDamaged(t *testing.T) {
	for name, tc := range map[string]struct {
		link zipped
		says string
	}{
		"another sum":    {zipped{stored: "plain.txt", crc: 1}, "damaged"},
		"broken deflate": {zipped{stored: "\xff\xff\xff", size: 5, method: zip.Deflate}, "damaged"},
		"cut":            {zipped{stored: "plain.txt", size: 500}, "damaged"},
		"too long":       {zipped{stored: strings.Repeat("a", maxPath+1)}, "no usable target"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			arc, into := filepath.Join(dir, "a.zip"), filepath.Join(dir, "out")
			tc.link.name, tc.link.mode = "link", fs.ModeSymlink|0o777
			writeZip(t, arc, []zipped{{name: "plain.txt", stored: "hello"}, tc.link, {name: "after.txt", stored: "bye"}})
			v, err := run(t, "archive.list", map[string]any{"file": arc})
			if err != nil || len(v.(view.Table).Rows) != 3 {
				t.Fatalf("the listing is %v (%v), want its three entries", v, err)
			}
			if got := v.(view.Table).Rows[1][0]; got != "link" {
				t.Errorf("a link that leads nowhere is drawn as %q", got)
			}
			said := problemsOf(t, arc)
			if len(said) != 3 || !strings.Contains(said["link"], tc.says) || said["plain.txt"]+said["after.txt"] != "" {
				t.Errorf("listed as %q, want %q about the link alone", said, tc.says)
			}
			if v, err := run(t, "archive.show", map[string]any{"file": arc, "entry": "link"}); err != nil || strings.Contains(fmt.Sprint(v), "points to") {
				t.Errorf("its page is %v (%v), want one with nothing it points to", v, err)
			}
			_, err = run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
			if code(err) != "archive.refused" || !strings.Contains(err.Error(), "link: ") || !strings.Contains(err.Error(), tc.says) {
				t.Errorf("err = %v (%s), want archive.refused saying %q", err, code(err), tc.says)
			}
			if got := entries(t, into); len(got) != 0 {
				t.Errorf("written: %v", got)
			}
		})
	}
}

// A disk that takes two spellings for one name, as macOS's does, has one place for both, and
// the second stopped the unpacking there. What does not tell them apart is the folder's to
// say, so the listing, which has no folder, has nothing against either.
func TestTwoNamesOneDiskTakesForOneAreRefusedOnIt(t *testing.T) {
	for name, tc := range map[string]struct {
		items []item
		bad   string // the entry refused where the disk folds case, "" for none
		says  string
	}{
		"two files":             {[]item{{name: "net/xt_MARK.h", body: "1"}, {name: "net/xt_mark.h", body: "2"}}, "net/xt_mark.h", "in the place of net/xt_MARK.h, since the disk"},
		"a file and a folder":   {[]item{{name: "Docs/a.txt", body: "1"}, {name: "docs", body: "2"}}, "docs", "in the place of Docs, a folder that other entries are in, since the disk"},
		"below another's file":  {[]item{{name: "Docs", body: "1"}, {name: "docs/a.txt", body: "2"}}, "docs/a.txt", "below Docs, which the archive made a file, since the disk"},
		"one folder, two cases": {[]item{{name: "Docs/a.txt", body: "1"}, {name: "docs/b.txt", body: "2"}}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			arc, into := filepath.Join(dir, "a.tar.gz"), filepath.Join(dir, "out")
			writeTar(t, arc, tc.items)
			if said := problemsOf(t, arc); strings.TrimSpace(strings.Join(valuesOf(said), "")) != "" {
				t.Errorf("the listing says %q", said)
			}
			refused := tc.bad != "" && foldingDisk(t, dir)
			for _, asked := range []func(*testing.T, string, map[string]any) (view.View, error){dry, run} {
				_, err := asked(t, "archive.unpack", map[string]any{"file": arc, "into": into})
				if !refused {
					if err != nil {
						t.Fatalf("err = %v, want it unpacked", err)
					}
					continue
				}
				if code(err) != "archive.refused" || !strings.Contains(err.Error(), "— "+tc.bad+": "+tc.says) {
					t.Errorf("err = %v (%s), want archive.refused saying %s: %s", err, code(err), tc.bad, tc.says)
				}
				// The listing has nothing against it, so it is not what the hint sends to.
				if hint := err.(*view.Error).Hint; !strings.Contains(hint, "--into names another, on a disk that tells") {
					t.Errorf("hint = %q", hint)
				}
				if got := entries(t, into); len(got) != 0 {
					t.Errorf("written: %v", got)
				}
			}
		})
	}
}

// What is not text has no case, and two such names are two places.
func TestANameThatIsNotTextIsItsOwnPlace(t *testing.T) {
	j := newJudge()
	j.folds = true
	for name, want := range map[string]string{
		"Docs/A.TXT": "docs/a.txt", "caf\xe9/X": "caf\xe9/x", "caf\xe8/X": "caf\xe8/x", "caf\u00c9": "caf\u00e9", "\u0130": "\u0130",
	} {
		if got := j.place(name); got != want {
			t.Errorf("%q is at %q, want %q", name, got, want)
		}
	}
}

// The disk is asked by a name in the folder, by the folder's own where it holds none, and by
// the nearest folder that exists where it does not. Nothing is written to find out.
func TestTheDiskIsAskedWhetherItTellsTwoCasesApart(t *testing.T) {
	dir := t.TempDir()
	want := foldingDisk(t, dir)
	for _, name := range []string{"full/Name", "Empty", "123"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, folds := range map[string]bool{
		"full": want, "Empty": want, "Empty/out": want, "Empty/not/there/yet": want, "full/Name/deep": want, "123": false,
	} {
		if got := foldsCase(filepath.Join(dir, name)); got != folds {
			t.Errorf("%s: %v, want %v", name, got, folds)
		}
	}
	if got := strings.Join(entries(t, dir), " "); got != "123 Empty full full/Name" {
		t.Errorf("asking left %s", got)
	}
}

func valuesOf(m map[string]string) []string {
	var out []string
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

// foldingDisk is whether the disk dir is on takes two cases of a letter for one, by trying.
func foldingDisk(t *testing.T, dir string) bool {
	t.Helper()
	made := filepath.Join(dir, "Case.probe")
	if err := os.WriteFile(made, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(made) }()
	_, err := os.Stat(filepath.Join(dir, "cASE.PROBE"))
	return err == nil
}
