package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func show(t *testing.T, arc, entry string) (view.View, error) {
	t.Helper()
	return run(t, "archive.show", map[string]any{"file": arc, "entry": entry})
}

func shown(t *testing.T, arc, entry string) view.View {
	t.Helper()
	v, err := show(t, arc, entry)
	if err != nil {
		t.Fatalf("%s: %v (%s)", entry, err, code(err))
	}
	return v
}

func shownText(t *testing.T, arc, entry string) view.Text {
	t.Helper()
	text, ok := shown(t, arc, entry).(view.Text)
	if !ok {
		t.Fatalf("%s is not shown as a text", entry)
	}
	return text
}

// runAs is a call as another surface than the terminal sdktest.Run stands for makes it.
func runAs(t *testing.T, sf plugin.Surface, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	c := Plugin().Capability(id)
	return c.Run(context.Background(), plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: inputs}), false, false).WithSurface(sf))
}

func warned(v view.View, code string) string {
	for _, w := range view.WarningsOf(v) {
		if w.Code == code {
			return w.Message
		}
	}
	return ""
}

func section(t *testing.T, v view.View, id string) view.View {
	t.Helper()
	page, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("%T is no page", v)
	}
	for _, s := range page.Items {
		if s.ID == id {
			return s.View
		}
	}
	t.Fatalf("no section %s in %+v", id, page)
	return nil
}

func aPicture(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 90, 90))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// both is one archive of the entries as a tar and as a zip: a tar is read from its start
// and a zip from its directory, and what is shown is the same.
func both(t *testing.T, items ...zipped) map[string]string {
	t.Helper()
	dir := t.TempDir()
	tarred, zippedUp := filepath.Join(dir, "a.tar.gz"), filepath.Join(dir, "a.zip")
	var in []item
	for _, it := range items {
		in = append(in, item{name: it.name, body: it.stored})
	}
	writeTar(t, tarred, in)
	writeZip(t, zippedUp, items)
	return map[string]string{"tar": tarred, "zip": zippedUp}
}

func TestAnEntryIsShownAsTheTextItsNameSaysItIs(t *testing.T) {
	want := map[string]view.Text{
		"app/values.yaml": {Body: "replicas: 2\n", Syntax: "yaml"},
		"app/Dockerfile":  {Body: "FROM scratch\n", Syntax: "dockerfile"},
		"README.md":       {Body: "# Title\n", Markdown: true},
		"LICENSE":         {Body: "Apache\n"},
		// The name says nothing, and the file does.
		"hooks/pre-commit": {Body: "#!/bin/sh\nmake lint\n", Syntax: "shell"},
	}
	var items []zipped
	for name, text := range want {
		items = append(items, zipped{name: name, stored: text.Body})
	}
	for kind, arc := range both(t, items...) {
		for name, text := range want {
			got := shownText(t, arc, name)
			if got.Body != text.Body || got.Syntax != text.Syntax || got.Markdown != text.Markdown {
				t.Errorf("%s: %s is shown as %+v, want %+v", kind, name, got, text)
			}
			if len(got.Warnings) > 0 {
				t.Errorf("%s: %s is whole and warns %v", kind, name, got.Warnings)
			}
		}
	}
}

func TestAnEntryIsShownFromEveryFormat(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "proj")
	_ = os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("alpha"), 0o644)
	for _, ext := range []string{".zip", ".tar", ".tar.gz", ".tar.zst", ".tar.sz", ".zip.age"} {
		out := filepath.Join(dir, "proj"+ext)
		in := map[string]any{"from": src, "out": out, "passphrase": "correct horse"}
		if _, err := run(t, "archive.pack", in); err != nil {
			t.Fatal(err)
		}
		v, err := run(t, "archive.show", map[string]any{"file": out, "entry": "proj/sub/a.txt", "passphrase": "correct horse"})
		if err != nil || v.(view.Text).Body != "alpha" {
			t.Errorf("%s: %+v, %v", ext, v, err)
		}
	}
	// One compressed file is the one thing there is to show.
	one := filepath.Join(dir, "a.yaml.gz")
	_ = os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("a: 1\n"), 0o644)
	if _, err := run(t, "archive.pack", map[string]any{"from": filepath.Join(dir, "a.yaml"), "out": one}); err != nil {
		t.Fatal(err)
	}
	for _, inputs := range []map[string]any{{"file": one}, {"file": one, "entry": "a.yaml"}} {
		if v, err := run(t, "archive.show", inputs); err != nil || v.(view.Text).Body != "a: 1\n" || v.(view.Text).Syntax != "yaml" {
			t.Errorf("%v: %+v, %v", inputs, v, err)
		}
	}
}

func TestAPictureInAnArchiveIsAPicture(t *testing.T) {
	picture := aPicture(t)
	// The end of the file is past what tells what it is, and the picture is the whole of it.
	padded := append(slices.Clone(picture), make([]byte, 3*sniffed)...)
	for kind, arc := range both(t, zipped{name: "docs/logo.png", stored: string(picture)}, zipped{name: "long.png", stored: string(padded)}) {
		got, ok := shown(t, arc, "docs/logo.png").(view.Image)
		if !ok || !bytes.Equal(got.Data, picture) || got.Alt != "docs/logo.png in "+arc {
			t.Errorf("%s: %+v", kind, got)
		}
		if got, ok := shown(t, arc, "long.png").(view.Image); !ok || !bytes.Equal(got.Data, padded) {
			t.Errorf("%s: %d bytes of a picture of %d", kind, len(got.Data), len(padded))
		}
	}
}

func TestAPictureThatCannotBeDrawnIsDescribedWithWhy(t *testing.T) {
	broken := aPicture(t)[:20]
	for kind, arc := range both(t, zipped{name: "cut.png", stored: string(broken)}) {
		v := shown(t, arc, "cut.png")
		if got := pair(section(t, v, "summary"), "kind"); got != "a PNG picture" {
			t.Errorf("%s: kind = %q", kind, got)
		}
		if warned(v, "core.image.unreadable") == "" {
			t.Errorf("%s: warnings = %+v", kind, view.WarningsOf(v))
		}
	}
}

// Its header says so, and nothing of it is read to find out.
func TestAPictureTooLargeToDrawIsDescribed(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.zip")
	writeZip(t, arc, []zipped{{name: "scan.png", stored: string(aPicture(t)) + strings.Repeat("\x00", sniffed), size: maxPicture + 1}})
	v := shown(t, arc, "scan.png")
	if got := pair(section(t, v, "summary"), "size"); got != "64.0 MiB" {
		t.Errorf("size = %q", got)
	}
	if got := warned(v, "archive.show.picture"); got != "the picture is not drawn: it is larger than 64.0 MiB" {
		t.Errorf("warnings = %+v", view.WarningsOf(v))
	}
}

func TestAnythingElseIsItsSizeAndItsFirstBytes(t *testing.T) {
	program := "\x7fELF\x02\x01\x01" + strings.Repeat("\x00\x01", 100_000)
	for kind, arc := range both(t, zipped{name: "bin/tool", stored: program}) {
		v := shown(t, arc, "bin/tool")
		summary := section(t, v, "summary")
		if pair(summary, "kind") != "a Linux program" || pair(summary, "size") != "195.3 KiB" || pair(summary, "entry") != "bin/tool" {
			t.Errorf("%s: %+v", kind, summary)
		}
		first := section(t, v, "beginning").(view.Text).Body
		if !strings.HasPrefix(first, "00000000  7f 45 4c 46") || strings.Count(first, "\n") != maxDumped/16-1 {
			t.Errorf("%s: %q", kind, first)
		}
	}
}

func TestWhatIsNoTextSaysWhenItWasChangedAndHowLargeItIsWhenThatIsKnown(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.tar.gz")
	writeTar(t, arc, []item{{name: "x", body: "\x00", when: time.Now().Add(-49 * time.Hour)}})
	if got := pair(section(t, shown(t, arc, "x"), "summary"), "modified"); got != "2d ago" {
		t.Errorf("modified = %q", got)
	}
	// One compressed file does not say how large it is, so that is known of one read whole.
	for name, tc := range map[string]struct {
		body string
		size string
	}{"small.bin": {"\x00\x01\x02", "3 B"}, "large.bin": {strings.Repeat("\x00", sniffed+1), ""}} {
		_ = os.WriteFile(filepath.Join(dir, name), []byte(tc.body), 0o644)
		if _, err := run(t, "archive.pack", map[string]any{"from": filepath.Join(dir, name), "out": filepath.Join(dir, name+".gz")}); err != nil {
			t.Fatal(err)
		}
		if got := pair(section(t, shown(t, filepath.Join(dir, name+".gz"), "."), "summary"), "size"); got != tc.size {
			t.Errorf("%s: size = %q, want %q", name, got, tc.size)
		}
	}
}

// Of an archive in the archive, what it is and how to go on, and nothing of what it holds.
func TestAnArchiveInTheArchiveIsNotOpened(t *testing.T) {
	dir := t.TempDir()
	inner := filepath.Join(dir, "inner.tar.gz")
	writeTar(t, inner, []item{{name: "within.txt", body: "x"}})
	raw, _ := os.ReadFile(inner)
	for kind, arc := range both(t, zipped{name: "vendor/inner.tar.gz", stored: string(raw)}) {
		v := shown(t, arc, "vendor/inner.tar.gz")
		if pair(section(t, v, "summary"), "kind") != "data compressed with gzip" {
			t.Errorf("%s: %+v", kind, section(t, v, "summary"))
		}
		at := slices.IndexFunc(view.WarningsOf(v), func(w view.Error) bool { return w.Code == "archive.show.inner" })
		if at < 0 {
			t.Fatalf("%s: warnings = %+v", kind, view.WarningsOf(v))
		}
		if w := view.WarningsOf(v)[at]; !w.Advisory || !strings.Contains(w.Hint, "`rta archive unpack "+arc+" --into <folder>`") ||
			!strings.Contains(w.Hint, "`rta archive list`") {
			t.Errorf("%s: %+v", kind, w)
		}
	}
}

func TestALongTextIsCutAtALineAndSaysHowMuchIsLeft(t *testing.T) {
	line := strings.Repeat("a", 99) + "\n"
	body := strings.Repeat(line, 3*maxShown/100)
	for kind, arc := range both(t, zipped{name: "big.log", stored: body}) {
		// What is past the cut is not read: it would cross the bound.
		v, err := run(t, "archive.show", map[string]any{"file": arc, "entry": "big.log", "max-mib": 2})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		got := v.(view.Text)
		if len(got.Body) > maxShown || len(got.Body) < maxShown-100 || !strings.HasSuffix(got.Body, "a\n") {
			t.Errorf("%s: %d bytes are shown", kind, len(got.Body))
		}
		if says := warned(v, "archive.show.cut"); says != "only the first 1023.9 KiB of 3.0 MiB is shown" {
			t.Errorf("%s: %q", kind, says)
		}
	}
}

func TestWhatIsNoTextIsReadNoFurtherThanItsStart(t *testing.T) {
	noise := "\x00" + strings.Repeat("x", 3<<20)
	for kind, arc := range both(t, zipped{name: "disk.img", stored: noise}) {
		v, err := run(t, "archive.show", map[string]any{"file": arc, "entry": "disk.img", "max-mib": 1})
		if err != nil || pair(section(t, v, "summary"), "size") != "3.0 MiB" {
			t.Errorf("%s: %+v, %v", kind, v, err)
		}
	}
}

func TestAnEmptyEntrySaysSoBesideItsBody(t *testing.T) {
	for kind, arc := range both(t, zipped{name: "empty.log"}) {
		if got := shownText(t, arc, "empty.log"); got.Body != "" || got.Empty != "empty.log is empty." {
			t.Errorf("%s: %+v", kind, got)
		}
	}
}

// What is in it and no deeper, the folders the archive has no entry for among them.
func TestAFolderIsWhatIsInIt(t *testing.T) {
	when := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	items := append(slices.Clone(treeItems), item{name: "docs/z.txt", body: "zz", when: when}, item{name: "../out", body: "x"},
		item{name: "docs-old/", typ: tar.TypeDir, when: when})
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, items)
	for entry, want := range map[string]string{
		"docs": "docs/deep/ docs/a.txt docs/z.txt", "docs/": "docs/deep/ docs/a.txt docs/z.txt", "./docs": "docs/deep/ docs/a.txt docs/z.txt",
		"docs/deep": "docs/deep/b.txt", ".": "docs-old/ docs/ ../out readme.md", "/": "docs-old/ docs/ ../out readme.md",
	} {
		tbl, ok := shown(t, arc, entry).(view.Table)
		if !ok {
			t.Fatalf("%s is not listed", entry)
		}
		if got := strings.Join(namesIn(tbl), " "); got != want || tbl.Total != len(tbl.Rows) {
			t.Errorf("%q holds %q of %d, want %q", entry, got, tbl.Total, want)
		}
		if len(tbl.Warnings) != 0 {
			t.Errorf("%q: warnings = %+v", entry, tbl.Warnings)
		}
	}
	top := shown(t, arc, ".").(view.Table)
	if top.Value(0, 3) != "2026-03-04T05:06:07Z" || top.Rows[0][1] != "folder" {
		t.Errorf("docs-old/ = %v, want what its own entry says", top.Rows[0])
	}
	if !strings.Contains(top.Rows[2][4], "climbs out") {
		t.Errorf("../out = %v, want what is wrong with it", top.Rows[2])
	}
	v, err := run(t, "archive.show", map[string]any{"file": arc})
	if err != nil || strings.Join(namesIn(v.(view.Table)), " ") != "docs-old/ docs/ ../out readme.md" {
		t.Errorf("no entry named: %+v, %v", v, err)
	}
	// One that names itself the top does not stand in the way of it.
	hiding := filepath.Join(t.TempDir(), "h.tar.gz")
	writeTar(t, hiding, []item{{name: "a.txt", body: "a"}, {name: ".", body: "nothing else here"}})
	if got, ok := shown(t, hiding, ".").(view.Table); !ok || strings.Join(namesIn(got), " ") != ". a.txt" || !strings.Contains(got.Rows[0][4], "in place of the folder") {
		t.Errorf("a file named for the top: %+v", got)
	}
	empty := filepath.Join(t.TempDir(), "e.tar.gz")
	writeTar(t, empty, []item{{name: "none/", typ: tar.TypeDir}})
	if got := shown(t, empty, "none").(view.Table); len(got.Rows) != 0 || got.Empty != "none/ is empty." {
		t.Errorf("an empty folder: %+v", got)
	}
}

func TestALargeFolderIsListedToABound(t *testing.T) {
	var items []item
	for i := range maxListed + 5 {
		items = append(items, item{name: "many/" + itoa(i)})
	}
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, items)
	if got := shown(t, arc, "many").(view.Table); len(got.Rows) != maxListed || got.Total != maxListed+5 {
		t.Errorf("%d rows of %d", len(got.Rows), got.Total)
	}
}

// Where it points, and never what is there: neither the entry in the archive nor the file on
// the disk of that name.
func TestALinkIsWhereItPoints(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.tar.gz")
	writeTar(t, arc, []item{
		{name: "real.txt", body: "the content"}, {name: "soft", typ: tar.TypeSymlink, link: "real.txt"},
		{name: "hard", typ: tar.TypeLink, link: "real.txt"}, {name: "out", typ: tar.TypeSymlink, link: "../../etc/hosts"},
		{name: "abs", typ: tar.TypeSymlink, link: "/etc/hosts"},
	})
	for entry, want := range map[string]struct{ kind, target, refused string }{
		"soft": {"link", "real.txt", ""}, "hard": {"hard link", "real.txt", ""},
		"out": {"link", "../../etc/hosts", "leads out of the folder"}, "abs": {"link", "/etc/hosts", "an absolute path"},
	} {
		v, ok := shown(t, arc, entry).(view.KeyValue)
		if !ok || pair(v, "kind") != want.kind || pair(v, "points to") != want.target {
			t.Errorf("%s: %+v", entry, v)
		}
		if got := warned(v, "archive.show.refused"); (got == "") != (want.refused == "") || !strings.Contains(got, want.refused) {
			t.Errorf("%s: %q, want %q", entry, got, want.refused)
		}
	}
	// A tar holds a path of any length, and says one no file system would take.
	long := filepath.Join(dir, "long.tar.gz")
	writeTar(t, long, []item{{name: "l", typ: tar.TypeSymlink, link: strings.Repeat("d/", 200_000)}, {name: strings.Repeat("d/", 200_000) + "a.txt"}})
	if got := pair(shown(t, long, "l"), "points to"); len(got) > 5000 {
		t.Errorf("%d bytes of a target are shown", len(got))
	}
	var verr *view.Error
	if _, err := show(t, long, "a.txt"); !errors.As(err, &verr) || len(verr.Hint) > 5000 || !strings.Contains(verr.Hint, "names every entry") {
		t.Errorf("a name no call can hold is not offered as one: %d bytes of hint", len(verr.Hint))
	}
	linked := filepath.Join(dir, "a.zip")
	writeZip(t, linked, []zipped{{name: "l", stored: "docs/a.txt", mode: fs.ModeSymlink | 0o777}})
	if v, ok := shown(t, linked, "l").(view.KeyValue); !ok || pair(v, "points to") != "docs/a.txt" {
		t.Errorf("a zip's link: %+v", v)
	}
}

func TestOfTwoEntriesWithOneNameTheLastIsShown(t *testing.T) {
	for kind, arc := range both(t, zipped{name: "a.txt", stored: "first"}, zipped{name: "b.txt", stored: "b"}, zipped{name: "a.txt", stored: "last"}) {
		v := shown(t, arc, "a.txt")
		if v.(view.Text).Body != "last" || !strings.Contains(warned(v, "archive.show.twice"), "holds 2 entries of this name: this is the last") {
			t.Errorf("%s: %+v", kind, v)
		}
		if v := shown(t, arc, "b.txt"); len(view.WarningsOf(v)) != 0 {
			t.Errorf("%s: b.txt warns %+v", kind, view.WarningsOf(v))
		}
	}
	// One path under two spellings: each is shown by its own, and is said to be the one
	// unpacking leaves or not.
	for kind, arc := range both(t, zipped{name: "./a.txt", stored: "first"}, zipped{name: "a.txt", stored: "last"}) {
		for entry, want := range map[string]struct{ body, says string }{
			"./a.txt": {"first", "a.txt comes later and unpacks to the same path"},
			"a.txt":   {"last", "this is the one unpacking would leave"},
		} {
			v := shown(t, arc, entry)
			if v.(view.Text).Body != want.body || !strings.Contains(warned(v, "archive.show.twice"), want.says) {
				t.Errorf("%s: %s: %+v", kind, entry, v)
			}
		}
	}
}

func TestWhatUnpackingWouldRefuseIsNotShown(t *testing.T) {
	dir := t.TempDir()
	tarred := filepath.Join(dir, "bad.tar.gz")
	writeTar(t, tarred, []item{
		{name: "fine.txt", body: "ok"}, {name: "../evil", body: "x"}, {name: "a/../../evil", body: "x"}, {name: "/etc/evil", body: "x"},
		{name: `..\evil`, body: "x"}, {name: "dev", typ: tar.TypeChar}, {name: "fifo", typ: tar.TypeFifo}, {name: "../evils/", typ: tar.TypeDir},
		{name: "sub/", typ: tar.TypeDir}, {name: "l", typ: tar.TypeSymlink, link: "sub"}, {name: "l/x", body: "x"}, {name: "fine.txt/y", body: "y"},
		{name: "sub/..", body: "x"},
	})
	odd := filepath.Join(dir, "bad.zip")
	const deflated = "\xff\xff\xff"
	writeZip(t, odd, []zipped{
		{name: "fine.txt", stored: "ok"}, {name: "nul\x00.txt", stored: "x"}, {name: "../locked", stored: "x", flags: 1},
		{name: "locked.txt", stored: "0123456789ab?????", flags: 1},
		{name: "small.txt", stored: "?????", method: lzma}, {name: "odd.txt", stored: "?????", method: unassigned},
		{name: "more.txt", stored: "hello world", size: 5}, {name: "less.txt", stored: "hello", size: 500},
		{name: "sum.txt", stored: "hello", crc: 1}, {name: "broken.txt", stored: deflated, size: 5, method: zip.Deflate},
	})
	for _, tc := range []struct{ arc, entry, code, says string }{
		{tarred, "../evil", "archive.entry.refused", "climbs out"},
		{tarred, "a/../../evil", "archive.entry.refused", "climbs out"},
		{tarred, "../evils/", "archive.entry.refused", "climbs out"},
		{tarred, "/etc/evil", "archive.entry.refused", "an absolute path"},
		{tarred, `..\evil`, "archive.entry.refused", "a backslash"},
		{tarred, "dev", "archive.entry.refused", "a device"},
		{tarred, "fifo", "archive.entry.refused", "a pipe"},
		{tarred, "l/x", "archive.entry.refused", "written through l"},
		{tarred, "fine.txt/y", "archive.entry.refused", "below fine.txt"},
		{tarred, "sub/..", "archive.entry.refused", "in place of the folder"},
		{odd, "nul\x00.txt", "archive.entry.refused", "a NUL"},
		{odd, "../locked", "archive.entry.refused", "climbs out"},
		{odd, "locked.txt", "archive.entry.encrypted", "locked.txt is encrypted"},
		{odd, "small.txt", "archive.entry.method", "compressed with LZMA"},
		{odd, "odd.txt", "archive.entry.method", "number 77"},
		{odd, "more.txt", "archive.entry.size", "holds more"},
		{odd, "less.txt", "archive.entry.size", "ends before"},
		{odd, "sum.txt", "archive.entry.checksum", "checksum"},
		{odd, "broken.txt", "archive.entry.damaged", "broken.txt"},
	} {
		if v, err := show(t, tc.arc, tc.entry); code(err) != tc.code || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%q: %+v, %v (%s), want %s saying %q", tc.entry, v, err, code(err), tc.code, tc.says)
		}
	}
	// What to do next is a command at a prompt and a capability to look for on the TUI.
	for sf, want := range map[plugin.Surface]string{plugin.SurfaceCLI: "`rta archive unpack` refuses", plugin.SurfaceTUI: "`archive.unpack` refuses"} {
		_, err := runAs(t, sf, "archive.show", map[string]any{"file": tarred, "entry": "../evil"})
		if verr := view.AsError(err, ""); !strings.HasPrefix(verr.Hint, want) {
			t.Errorf("the hint is %q, want it to begin %q", verr.Hint, want)
		}
	}
	// And the ones beside them are.
	for _, arc := range []string{tarred, odd} {
		if got := shownText(t, arc, "fine.txt").Body; got != "ok" {
			t.Errorf("fine.txt of %s = %q", arc, got)
		}
	}
}

func TestAnArchiveIsReadToTheEntryAgainstTheBounds(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "zeros.tar.gz")
	writeTar(t, arc, []item{{name: "first/a.txt", body: "a"}, {name: "zeros", body: string(make([]byte, 6<<20))}, {name: "first/b.txt", body: "b"}})
	with := func(entry, bound string, n int) (view.View, error) {
		return run(t, "archive.show", map[string]any{"file": arc, "entry": entry, bound: n})
	}
	for _, tc := range []struct {
		bound string
		n     int
		code  string
	}{{"max-mib", 4, "archive.toobig"}, {"max-entries", 2, "archive.toomany"}} {
		if v, err := with("first/b.txt", tc.bound, tc.n); code(err) != tc.code || !strings.HasPrefix(err.Error(), "first/b.txt was not reached: ") ||
			strings.Contains(err.Error(), "written") {
			t.Errorf("past %s: %+v, %v", tc.bound, v, err)
		}
		v, err := with("first/a.txt", tc.bound, tc.n)
		if err != nil || v.(view.Text).Body != "a" || !strings.Contains(warned(v, "archive.show.unread"), "a later entry of this name, if there is one") {
			t.Errorf("before %s: %+v, %v", tc.bound, v, err)
		}
		v, err = with("first", tc.bound, tc.n)
		if err != nil || strings.Join(namesIn(v.(view.Table)), " ") != "first/a.txt" {
			t.Fatalf("a folder within %s: %+v, %v", tc.bound, v, err)
		}
		// Nobody read the rest of the archive, so a total of the rows would say
		// the folder holds no more.
		if got := v.(view.Table); got.Total != 0 || got.More {
			t.Errorf("a folder within %s: total %d, more %v, want neither", tc.bound, got.Total, got.More)
		}
		if w := view.WarningsOf(v); len(w) != 1 || w[0].Code != "archive.show.partial" || w[0].Advisory {
			t.Errorf("a folder within %s: warnings %+v, want the listing said to be partial", tc.bound, w)
		}
		if v, err := with("nowhere", tc.bound, tc.n); code(err) != tc.code {
			t.Errorf("a name not found within %s: %+v, %v", tc.bound, v, err)
		}
	}
	if v, err := with("first/b.txt", "max-mib", 8); err != nil || v.(view.Text).Body != "b" {
		t.Errorf("within the bound: %+v, %v", v, err)
	}
	// The entry's own content against it too.
	if v, err := with("zeros", "max-mib", 1); err != nil || pair(section(t, v, "summary"), "kind") != "binary data" {
		t.Errorf("a start within the bound: %+v, %v", v, err)
	}
	text := filepath.Join(t.TempDir(), "text.tar.gz")
	writeTar(t, text, []item{{name: "pad", body: string(make([]byte, 1<<19))}, {name: "a.txt", body: strings.Repeat("a\n", 1<<19)}})
	if v, err := run(t, "archive.show", map[string]any{"file": text, "entry": "a.txt", "max-mib": 1}); code(err) != "archive.toobig" ||
		!strings.HasPrefix(err.Error(), "a.txt is not shown: ") {
		t.Errorf("an entry that crosses the bound: %+v, %v", v, err)
	}
}

// Once the entry was read, the rest of a tar is looked through for one that would replace it,
// and no more than a part of it.
func TestThePartOfATarAfterTheEntryIsLookedThroughToABound(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.zst")
	f, err := os.Create(arc)
	if err != nil {
		t.Fatal(err)
	}
	zw, err := zstd.NewWriter(f)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	add := func(name, body string, more int64) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body)) + more}); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(tw, body)
		_, _ = io.CopyN(tw, zeros{}, more)
	}
	add("a.txt", "first", 0)
	add("near", "", lookedPast/2)
	add("a.txt", "second", 0)
	add("far", "", lookedPast)
	add("a.txt", "third", 0)
	if err := errors.Join(tw.Close(), zw.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	v := shown(t, arc, "a.txt")
	if v.(view.Text).Body != "second" || !strings.Contains(warned(v, "archive.show.twice"), "2 entries") ||
		!strings.HasPrefix(warned(v, "archive.show.unread"), "no more than the 64.0 MiB after it was read: ") {
		t.Errorf("%+v", v)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestAnArchiveCutShortShowsWhatComesBefore(t *testing.T) {
	dir := t.TempDir()
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	for _, name := range []string{"a.txt", "b.txt"} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: 6 << 10})
		_, _ = io.WriteString(tw, strings.Repeat(name[:1], 6<<10))
	}
	_ = tw.Close()
	cut := filepath.Join(dir, "cut.tar")
	_ = os.WriteFile(cut, raw.Bytes()[:8<<10], 0o644)
	v := shown(t, cut, "a.txt")
	if v.(view.Text).Body != strings.Repeat("a", 6<<10) || !strings.Contains(warned(v, "archive.show.unread"), "is cut short") {
		t.Errorf("a.txt: %+v", view.WarningsOf(v))
	}
	for _, entry := range []string{"b.txt", "c.txt", "."} {
		if v, err := show(t, cut, entry); code(err) != "archive.truncated" {
			t.Errorf("%s: %+v, %v (%s), want archive.truncated", entry, v, err, code(err))
		}
	}
	var one bytes.Buffer
	gw := gzip.NewWriter(&one)
	_, _ = io.WriteString(gw, "a log\n")
	_ = gw.Close()
	short := filepath.Join(dir, "a.log.gz")
	_ = os.WriteFile(short, one.Bytes()[:one.Len()-4], 0o644)
	if v, err := show(t, short, "."); code(err) != "archive.truncated" {
		t.Errorf("a.log: %+v, %v (%s), want archive.truncated", v, err, code(err))
	}
}

func TestAnEntryThatIsNotThereSaysHowToFindIt(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.zip")
	writeZip(t, arc, []zipped{{name: "docs/a.txt", stored: "a"}, {name: "./b.txt", stored: "b"}, {name: "odd\nname", stored: "c"}})
	for entry, hint := range map[string]string{
		"nowhere.txt":  "`rta archive list " + arc + "` names every entry",
		"./docs/a.txt": "`rta archive show " + arc + " docs/a.txt` is how the archive spells it",
		"b.txt":        "`rta archive show " + arc + " ./b.txt` is how the archive spells it",
		// As a list draws it, copied from one.
		`"odd\nname"`:   "as a JSON string, and this is that drawing",
		`"odd\tname"`:   "names every entry",
		"DOCS/A.TXT":    "names every entry",
		"a.txt":         "`rta archive show " + arc + " docs/a.txt` is one of that name, in a folder",
		"docs/a.txt/..": "",
	} {
		_, err := show(t, arc, entry)
		var verr *view.Error
		switch {
		case hint == "" && err == nil:
		case !errors.As(err, &verr) || verr.Code != "archive.entry.notfound" || verr.Input != "entry" || !strings.Contains(verr.Hint, hint):
			t.Errorf("%q: %+v, want the hint %q", entry, verr, hint)
		}
	}
}

// The name goes from a row to the entry it is, whatever is in it: a break of the line, a mark
// that reorders text, the code page of an old Windows, or quotes that draw as another's.
func TestARowOpensTheEntryItNames(t *testing.T) {
	names := []string{"plain.txt", "line\nbreak.txt", "esc\x1b[31mred.txt", "rev\u202etxt.exe", " spaced ", "relev\x82.txt",
		`"quoted"`, "dir\x82/in.txt", "-n"}
	var items []zipped
	for _, name := range names {
		items = append(items, zipped{name: name, stored: "I am " + plugin.ListedName(name)})
	}
	arc := filepath.Join(t.TempDir(), "odd.zip")
	writeZip(t, arc, items)
	for _, id := range []string{"archive.list", "archive.show"} {
		c := Plugin().Capability(id)
		if !slices.ContainsFunc(c.Actions, func(a plugin.Action) bool {
			return a.Key == "enter" && a.Target == "archive.show" && a.Source == plugin.ActionRow && a.Bare && a.Seed["entry"] == "Name"
		}) {
			t.Errorf("%s has no enter that shows the entry: %+v", id, c.Actions)
		}
		v, err := runAs(t, plugin.SurfaceTUI, id, map[string]any{"file": arc})
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		file := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "File" })
		if file < 0 || len(tbl.Rows) != len(names) {
			t.Fatalf("%s: %+v", id, tbl)
		}
		for i := range tbl.Rows {
			entry := tbl.Value(i, 0)
			if tbl.Value(i, file) != arc || !view.ValueOK(view.KindName, entry) {
				t.Fatalf("%s: %q is an entry %q of %q", id, tbl.Rows[i][0], entry, tbl.Value(i, file))
			}
			v, err := runAs(t, plugin.SurfaceTUI, "archive.show", map[string]any{"file": tbl.Value(i, file), "entry": entry})
			if err != nil {
				t.Errorf("%s: %q: %v", id, entry, err)
				continue
			}
			if in, ok := v.(view.Table); ok && len(in.Rows) == 1 {
				if v, err = runAs(t, plugin.SurfaceTUI, "archive.show", map[string]any{"file": arc, "entry": in.Value(0, 0)}); err != nil {
					t.Errorf("%s: %q: %v", id, in.Value(0, 0), err)
					continue
				}
			}
			if body := v.(view.Text).Body; !strings.Contains(body, strings.TrimSuffix(strings.TrimPrefix(tbl.Rows[i][0], `"`), `/"`)) {
				t.Errorf("%s: %q opened %q", id, tbl.Rows[i][0], body)
			}
		}
	}
}

// A name spelled as the drawing of one that is not UTF-8 is an entry's own, and has a
// backslash in it: the call on it is answered for that entry, and never with another's
// content.
func TestADrawingIsReadBackOnlyWhenNoEntryIsNamedThat(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "odd.zip")
	writeZip(t, arc, []zipped{{name: `"relev\x82.txt"`, stored: "its own"}, {name: "relev\x82.txt", stored: "another's"}})
	if v, err := show(t, arc, `"relev\x82.txt"`); code(err) != "archive.entry.refused" || !strings.Contains(err.Error(), "a backslash") {
		t.Errorf("%+v, %v", v, err)
	}
}

// The path is one a key needs and nobody reads: on a screen it is held and not drawn, and a
// listing for a terminal, a pipe or an agent has it once, in the call.
func TestOnlyAScreenWithKeysHoldsTheArchiveInEveryRow(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, treeItems)
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceMCP} {
		v, err := runAs(t, sf, "archive.list", map[string]any{"file": arc})
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(v.(view.Table).Columns, func(c view.Column) bool { return c.Name == "File" }) {
			t.Errorf("%v: %+v", sf, v.(view.Table).Columns)
		}
	}
	v, err := runAs(t, plugin.SurfaceTUI, "archive.list", map[string]any{"file": arc})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	for i, row := range tbl.Rows {
		if last := len(tbl.Columns) - 1; tbl.Columns[last].Name != "File" || row[last] != "" || tbl.Value(i, last) != arc {
			t.Errorf("row %d draws %q and holds %q", i, row[last], tbl.Value(i, last))
		}
	}
}

func TestAnEntryIsForAPersonAndNeverForAnAgent(t *testing.T) {
	c := Plugin().Capability("archive.show")
	if c.Safety != plugin.Read || !c.HumanOnly {
		t.Errorf("safety %v, for a person alone %v", c.Safety, c.HumanOnly)
	}
	// Refused before anything is opened: the file is not there, and that is not what is said.
	_, err := runAs(t, plugin.SurfaceMCP, "archive.show", map[string]any{"file": filepath.Join(t.TempDir(), "none.zip"), "entry": ".env"})
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "archive.show.human" || !verr.Refusal || !strings.Contains(verr.Hint, "`archive_unpack`") {
		t.Errorf("err = %+v", err)
	}
}

func TestLookingForAnEntryStopsWhenThePersonDoes(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, treeItems)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if v, err := sdktest.Run(ctx, Plugin(), "archive.show", map[string]any{"file": arc, "entry": "docs/a.txt"}, false); code(err) != "archive.show.cancelled" {
		t.Errorf("%+v, %v", v, err)
	}
}

func TestAnEntryIsCompletedFromTheArchive(t *testing.T) {
	arc := filepath.Join(t.TempDir(), "a.tar.gz")
	writeTar(t, arc, treeItems)
	want := "docs-old/ docs/ readme.md docs-old/c.txt docs/a.txt docs/deep/ docs/deep/b.txt"
	if got := strings.Join(suggestionsOf(t, "archive.show", "entry", map[string]any{"file": arc}), " "); got != want {
		t.Errorf("entries = %q, want %q", got, want)
	}
}
