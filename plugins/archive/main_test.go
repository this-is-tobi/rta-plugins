package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// shippedWorkFactor is what the plugin ships, read before TestMain lowers it.
var shippedWorkFactor = scryptWorkFactor

func TestMain(m *testing.M) {
	scryptWorkFactor = 10
	os.Exit(m.Run())
}

func TestAPassphraseCostsWhatAgeMakesItCost(t *testing.T) {
	if shippedWorkFactor != 0 {
		t.Errorf("the plugin ships a work factor of %d, want age's own: a lower one makes every passphrase cheaper to guess", shippedWorkFactor)
	}
}

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(func(dir string) map[string]map[string]any {
		src := filepath.Join(dir, "src")
		_ = os.MkdirAll(src, 0o755)
		_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("hello"), 0o644)
		arc := filepath.Join(dir, "a.tar.gz")
		writeTar(t, arc, []item{{name: "a.txt", body: "hello"}})
		return map[string]map[string]any{
			"archive.list":   {"file": arc},
			"archive.show":   {"file": arc, "entry": "a.txt"},
			"archive.unpack": {"file": arc, "into": filepath.Join(dir, "out")},
			"archive.pack":   {"from": src, "out": filepath.Join(dir, "made.tar.zst")},
		}
	}), sdktest.WithSource("."),
		sdktest.Skip(sdktest.RuleRedaction, "archive.list", "the passphrase opens the archive; what is shown is entry names, never it or a file's content"),
		sdktest.Skip(sdktest.RuleRedaction, "archive.show", "the passphrase opens the archive; an entry's content is what is asked for, by a person"),
		sdktest.Skip(sdktest.RuleRedaction, "archive.unpack", "it answers with counts and paths, never a file's content"),
		sdktest.Skip(sdktest.RuleRedaction, "archive.pack", "it answers with counts and paths, never a file's content"))
}

// The listing ends by saying whether archive.unpack would take the archive, and the
// key is that next step, from it and from one entry. It opens the form and runs nothing,
// because where the files land is a person's to say.
func TestFromWhatAnArchiveHoldsAKeyUnpacksIt(t *testing.T) {
	for _, id := range []string{"archive.list", "archive.show"} {
		actions := Plugin().Capability(id).Actions
		if at := slices.IndexFunc(actions, func(a plugin.Action) bool { return a.Key == "u" }); at < 0 || actions[at].Target != "archive.unpack" ||
			actions[at].Source != plugin.ActionSelf || actions[at].Bare || actions[at].Confirm {
			t.Errorf("%s offers %+v, want u to open archive.unpack's form", id, actions)
		}
	}
}

func run(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, false)
}

func dry(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, true)
}

type item struct {
	name, body, link string
	typ              byte
	mode             int64
	when             time.Time
}

// writeTar writes a gzipped tar of exactly the headers given: the archives
// these tests need are ones no well-behaved tool would make.
func writeTar(t *testing.T, path string, items []item) {
	t.Helper()
	var buf bytes.Buffer
	// At its fastest: some of these are tens of megabytes of zeros, and no test here is
	// about how small they get.
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(gw)
	for _, it := range items {
		typ := it.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		mode := it.mode
		if mode == 0 {
			mode = 0o644
		}
		h := &tar.Header{Name: it.name, Typeflag: typ, Linkname: it.link, Mode: mode, ModTime: it.when, Format: tar.FormatPAX}
		if typ == tar.TypeReg {
			h.Size = int64(len(it.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			_, _ = tw.Write([]byte(it.body))
		}
	}
	_ = tw.Close()
	_ = gw.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func code(err error) string {
	if verr, ok := err.(*view.Error); ok {
		return verr.Code
	}
	return ""
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && p != dir {
			rel, _ := filepath.Rel(dir, p)
			names = append(names, rel)
		}
		return nil
	})
	return names
}

// One bad entry anywhere refuses the archive, and the good ones before it are
// not written either: the first pass judges the whole of it.
func TestAnEntryThatClimbsOutRefusesTheWholeArchive(t *testing.T) {
	for name, bad := range map[string]item{
		"dot-dot":   {name: "../evil", body: "x"},
		"nested":    {name: "a/../../evil", body: "x"},
		"absolute":  {name: "/tmp/evil", body: "x"},
		"backslash": {name: `..\evil`, body: "x"},
		"link out":  {name: "l", typ: tar.TypeSymlink, link: "../../etc"},
		"link abs":  {name: "l", typ: tar.TypeSymlink, link: "/etc/passwd"},
		"device":    {name: "dev", typ: tar.TypeChar},
		"pipe":      {name: "fifo", typ: tar.TypeFifo},
		"hard out":  {name: "h", typ: tar.TypeLink, link: "../outside"},
		"no name":   {name: "a/..", body: "x"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			arc := filepath.Join(dir, "bad.tar.gz")
			writeTar(t, arc, []item{{name: "fine.txt", body: "ok"}, bad})
			into := filepath.Join(dir, "out")
			_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
			if code(err) != "archive.refused" {
				t.Fatalf("err = %v", err)
			}
			if got := entries(t, into); len(got) != 0 {
				t.Errorf("written despite the refusal: %v", got)
			}
			if _, err := os.Stat(filepath.Join(dir, "evil")); err == nil {
				t.Error("an entry escaped the folder")
			}
		})
	}
}

// The classic pair: a link to somewhere, then a file written through it.
func TestAFileWrittenThroughALinkTheArchiveMadeIsRefused(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "pair.tar.gz")
	writeTar(t, arc, []item{{name: "sub/", typ: tar.TypeDir}, {name: "l", typ: tar.TypeSymlink, link: "sub"}, {name: "l/x", body: "x"}})
	_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": filepath.Join(dir, "out")})
	if code(err) != "archive.refused" || !strings.Contains(err.Error(), "a link the same archive made") {
		t.Errorf("err = %v", err)
	}
}

func TestALinkAlreadyInTheFolderIsNotWrittenThrough(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	into := filepath.Join(dir, "out")
	_ = os.MkdirAll(outside, 0o755)
	_ = os.MkdirAll(into, 0o755)
	if err := os.Symlink(outside, filepath.Join(into, "d")); err != nil {
		t.Fatal(err)
	}
	arc := filepath.Join(dir, "a.tar.gz")
	writeTar(t, arc, []item{{name: "d/x", body: "x"}})
	_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
	if code(err) != "archive.refused" || !strings.Contains(err.Error(), "a link already in the folder") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "x")); err == nil {
		t.Error("written through the link")
	}
}

func TestNothingIsOverwritten(t *testing.T) {
	dir := t.TempDir()
	into := filepath.Join(dir, "out")
	_ = os.MkdirAll(into, 0o755)
	_ = os.WriteFile(filepath.Join(into, "a.txt"), []byte("mine"), 0o644)
	arc := filepath.Join(dir, "a.tar.gz")
	writeTar(t, arc, []item{{name: "a.txt", body: "theirs"}})
	_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
	if code(err) != "archive.refused" || !strings.Contains(err.Error(), "overwrite") {
		t.Errorf("err = %v", err)
	}
	if hint := err.(*view.Error).Hint; !strings.Contains(hint, "names another") || strings.Contains(hint, "archive.list") {
		t.Errorf("hint = %q, which a listing says nothing of", hint)
	}
	if b, _ := os.ReadFile(filepath.Join(into, "a.txt")); string(b) != "mine" {
		t.Errorf("a.txt = %q", b)
	}
}

func TestSetuidAndWorldWriteAreDropped(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.tar.gz")
	writeTar(t, arc, []item{{name: "run", body: "#!/bin/sh\n", mode: 0o4777}})
	into := filepath.Join(dir, "out")
	v, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(into, "run"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&(fs.ModeSetuid|fs.ModeSetgid) != 0 || info.Mode().Perm()&0o022 != 0 || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("mode = %v", info.Mode())
	}
	if !strings.Contains(pair(v, "changed"), "setuid") {
		t.Errorf("receipt = %v", v)
	}
}

func pair(v view.View, key string) string {
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

// A bomb is stopped as it is decompressed, at the operator's bound.
func TestABombIsStoppedWhereItCrossesTheBound(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "zeros.tar.gz")
	writeTar(t, arc, []item{{name: "zeros", body: string(make([]byte, 12<<20))}})
	into := filepath.Join(dir, "out")
	_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into, "max-mib": 4})
	if code(err) != "archive.toobig" {
		t.Fatalf("err = %v", err)
	}
	if got := entries(t, into); len(got) != 0 {
		t.Errorf("written: %v", got)
	}
	v, err := run(t, "archive.list", map[string]any{"file": arc, "max-mib": 4})
	if err != nil {
		t.Fatal(err)
	}
	if w := v.(view.Table).Warnings; len(w) == 0 || !strings.Contains(w[0].Message, "would refuse it: it unpacks to more than") {
		t.Errorf("warnings = %v", w)
	}
}

func TestTheRatioBoundAppliesPastTheFloor(t *testing.T) {
	req := func(mib, ratio int) map[string]any { return map[string]any{"max-mib": mib, "max-ratio": ratio} }
	for _, c := range []struct {
		size  int64
		in    map[string]any
		limit int64
	}{
		{1 << 10, req(2048, 1000), 2048 << 20}, // 1 MiB by ratio is under the floor: the total holds
		{1 << 20, req(2048, 100), 100 << 20},   // 100 MiB by ratio
		{10 << 20, req(64, 1000), 64 << 20},    // the total is the lower
	} {
		r := sdktestRequest(c.in)
		if b := newBudget(r, c.size); b.limit != c.limit {
			t.Errorf("size %d %v: limit %d, want %d", c.size, c.in, b.limit, c.limit)
		}
	}
}

func TestEveryFormatRoundTrips(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "proj")
	_ = os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("alpha"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "b.txt"), []byte("bravo"), 0o755)
	_ = os.Symlink("sub/a.txt", filepath.Join(src, "link"))
	for _, ext := range []string{".zip", ".tar", ".tar.gz", ".tar.zst", ".tar.sz", ".tar.zst.age", ".zip.age"} {
		t.Run(ext, func(t *testing.T) {
			out := filepath.Join(dir, "proj"+ext)
			in := map[string]any{"from": src, "out": out, "passphrase": "correct horse"}
			if _, err := run(t, "archive.pack", in); err != nil {
				t.Fatal(err)
			}
			into := filepath.Join(dir, "x"+ext)
			if _, err := run(t, "archive.unpack", map[string]any{"file": out, "into": into, "passphrase": "correct horse"}); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(filepath.Join(into, "proj", "sub", "a.txt")); string(b) != "alpha" {
				t.Errorf("sub/a.txt = %q", b)
			}
			if target, err := os.Readlink(filepath.Join(into, "proj", "link")); err != nil || target != "sub/a.txt" {
				t.Errorf("link = %q, %v", target, err)
			}
			if info, _ := os.Stat(filepath.Join(into, "proj", "b.txt")); info == nil || info.Mode().Perm()&0o100 == 0 {
				t.Errorf("b.txt lost its executable bit: %v", info)
			}
		})
	}
	for _, ext := range []string{".gz", ".zst", ".sz", ".gz.age"} {
		t.Run(ext, func(t *testing.T) {
			out := filepath.Join(dir, "b.txt"+ext)
			if _, err := run(t, "archive.pack", map[string]any{"from": filepath.Join(src, "b.txt"), "out": out, "passphrase": "pw"}); err != nil {
				t.Fatal(err)
			}
			into := filepath.Join(dir, "y"+ext)
			if _, err := run(t, "archive.unpack", map[string]any{"file": out, "into": into, "passphrase": "pw"}); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(filepath.Join(into, "b.txt")); string(b) != "bravo" {
				t.Errorf("b.txt = %q", b)
			}
		})
	}
}

func TestASealedArchiveOpensOnlyWithItsKey(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "f"), []byte("secret"), 0o644)
	out := filepath.Join(dir, "f.gz.age")
	if _, err := run(t, "archive.pack", map[string]any{"from": filepath.Join(dir, "f"), "out": out}); code(err) != "archive.seal.nokey" {
		t.Fatalf("sealing without a key: %v", err)
	}
	if _, err := run(t, "archive.pack", map[string]any{"from": filepath.Join(dir, "f"), "out": out, "passphrase": "right"}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(out); bytes.Contains(raw, []byte("secret")) {
		t.Error("the sealed file holds the plaintext")
	}
	for in, want := range map[string]string{"": "archive.sealed.nokey", "wrong": "archive.sealed.refused"} {
		_, err := run(t, "archive.list", map[string]any{"file": out, "passphrase": in})
		if code(err) != want {
			t.Errorf("passphrase %q: err = %v, want %s", in, err, want)
		}
	}
}

func TestCredentialsAreLeftOutAndNamed(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "app")
	_ = os.MkdirAll(filepath.Join(src, "secrets"), 0o755)
	for _, n := range []string{"main.go", ".env", ".env.example", "id_ed25519", "tls.key", "secrets/db.yaml"} {
		_ = os.WriteFile(filepath.Join(src, n), []byte(n), 0o644)
	}
	out := filepath.Join(dir, "app.zip")
	v, err := run(t, "archive.pack", map[string]any{"from": src, "out": out})
	if err != nil {
		t.Fatal(err)
	}
	left := pair(v, "left out")
	for _, n := range []string{".env", "id_ed25519", "tls.key", "secrets"} {
		if !strings.Contains(left, n) {
			t.Errorf("%s not named as left out: %q", n, left)
		}
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	got := strings.Join(names, " ")
	if strings.Contains(got, "app/.env ") || strings.Contains(got, "id_ed25519") || strings.Contains(got, "secrets") ||
		!strings.Contains(got, "app/.env.example") || !strings.Contains(got, "app/main.go") {
		t.Errorf("packed %v", names)
	}
}

// Packing never follows a link out of the folder: it is stored as a link.
func TestPackingStoresALinkOutAsALinkAndExtractRefusesIt(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "p")
	_ = os.MkdirAll(src, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "private"), []byte("not yours"), 0o644)
	_ = os.Symlink(filepath.Join(dir, "private"), filepath.Join(src, "peek"))
	out := filepath.Join(dir, "p.tar")
	if _, err := run(t, "archive.pack", map[string]any{"from": src, "out": out}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(out); bytes.Contains(raw, []byte("not yours")) {
		t.Error("the link was followed and its target packed")
	}
	_, err := run(t, "archive.unpack", map[string]any{"file": out, "into": filepath.Join(dir, "x")})
	if code(err) != "archive.refused" {
		t.Errorf("err = %v", err)
	}
}

func TestADryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "a.tar.gz")
	writeTar(t, arc, []item{{name: "a.txt", body: "a"}})
	into := filepath.Join(dir, "out")
	v, err := dry(t, "archive.unpack", map[string]any{"file": arc, "into": into})
	if err != nil || !strings.HasPrefix(v.(view.Text).Body, "would unpack 1 file") {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := os.Stat(into); err == nil {
		t.Error("the dry run made the folder")
	}
	out := filepath.Join(dir, "b.zip")
	if _, err := dry(t, "archive.pack", map[string]any{"from": arc, "out": out}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the dry run wrote the archive")
	}
}

func TestAZipEntryThatClimbsOutIsListedAndRefused(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "z.zip")
	f, _ := os.Create(arc)
	zw := zip.NewWriter(f)
	for _, n := range []string{"ok.txt", "../../evil.txt"} {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(n))
	}
	_ = zw.Close()
	_ = f.Close()
	v, err := run(t, "archive.list", map[string]any{"file": arc, "problems": true})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "../../evil.txt" || !strings.Contains(tbl.Rows[0][len(tbl.Columns)-1], "climbs out") {
		t.Errorf("rows = %v", tbl.Rows)
	}
	if _, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": filepath.Join(dir, "o")}); code(err) != "archive.refused" {
		t.Errorf("err = %v", err)
	}
}

func TestAHardLinkToAnEarlierFileIsKept(t *testing.T) {
	dir := t.TempDir()
	arc := filepath.Join(dir, "h.tar.gz")
	writeTar(t, arc, []item{{name: "a.txt", body: "same"}, {name: "b.txt", typ: tar.TypeLink, link: "a.txt"}})
	into := filepath.Join(dir, "out")
	if _, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into}); err != nil {
		t.Fatal(err)
	}
	a, _ := os.Stat(filepath.Join(into, "a.txt"))
	b, _ := os.Stat(filepath.Join(into, "b.txt"))
	if a == nil || b == nil || !os.SameFile(a, b) {
		t.Errorf("b.txt is not a hard link to a.txt")
	}
}

func TestANameNotOfAnArchiveIsRefused(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	_, err := run(t, "archive.list", map[string]any{"file": filepath.Join(dir, "notes.txt")})
	if code(err) != "archive.format.unknown" {
		t.Errorf("err = %v", err)
	}
	_ = os.WriteFile(filepath.Join(dir, "fake.tar.gz"), []byte("not gzip at all"), 0o644)
	_, err = run(t, "archive.list", map[string]any{"file": filepath.Join(dir, "fake.tar.gz")})
	if code(err) != "archive.corrupt" {
		t.Errorf("err = %v", err)
	}
}

func TestCredentialNames(t *testing.T) {
	for name, want := range map[string]bool{
		".env": true, ".env.production": true, ".env.example": false, "id_rsa": true, "id_rsa.pub": false,
		"server.key": true, "chain.pem": true, "terraform.tfstate": true, "main.go": false, "README.md": false,
		"keys.go": false, ".npmrc": true,
	} {
		if got := credentialLike(name, false); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func sdktestRequest(values map[string]any) plugin.Request {
	return plugin.NewRequest(values, false, false)
}

// A seal says whether it is post-quantum, an identity file opens it, and the
// two kinds of key are not mixed.
func TestRecipientsSealAndAnIdentityFileOpens(t *testing.T) {
	dir := t.TempDir()
	from := filepath.Join(dir, "f.txt")
	_ = os.WriteFile(from, []byte("payload"), 0o644)
	pq, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	classic, err := age.GenerateX25519Identity() //nolint:staticcheck // the classic key this test seals to
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		id   string
		keys []string
		want string
	}{
		"pq":      {pq.String(), []string{pq.Recipient().String()}, "1 post-quantum key"},
		"classic": {classic.String(), []string{classic.Recipient().String()}, "not post-quantum"},
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(dir, name+".tar.zst.age")
			v, err := run(t, "archive.pack", map[string]any{"from": from, "out": out, "recipient": c.keys})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(pair(v, "sealed"), c.want) {
				t.Errorf("sealed = %q", pair(v, "sealed"))
			}
			idFile := filepath.Join(dir, name+".key")
			_ = os.WriteFile(idFile, []byte(c.id+"\n"), 0o600)
			into := filepath.Join(dir, "x-"+name)
			if _, err := run(t, "archive.unpack", map[string]any{"file": out, "into": into, "identity": idFile}); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(filepath.Join(into, "f.txt")); string(b) != "payload" {
				t.Errorf("f.txt = %q", b)
			}
		})
	}
	_, err = run(t, "archive.pack", map[string]any{"from": from, "out": filepath.Join(dir, "m.tar.age"),
		"recipient": []string{pq.Recipient().String(), classic.Recipient().String()}})
	if code(err) != "archive.recipient.mixed" {
		t.Errorf("err = %v", err)
	}
}

// Each of the two stays in the folder by its text. Followed, the first is the top of the
// folder, and the ".." the second has after it is outside.
func TestALinkThatLeadsOutThroughAnotherIsRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "private"), []byte("not yours"), 0o600); err != nil {
		t.Fatal(err)
	}
	up := item{name: "a/b/c/top", typ: tar.TypeSymlink, link: "../../.."}
	out := item{name: "peek", typ: tar.TypeSymlink, link: "a/b/c/top/../private"}
	for name, items := range map[string][]item{"after": {up, out}, "before": {out, up}} {
		arc, into := filepath.Join(dir, name+".tar.gz"), filepath.Join(dir, name)
		writeTar(t, arc, items)
		_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
		if raw, rerr := os.ReadFile(filepath.Join(into, "peek")); rerr == nil {
			t.Errorf("%s: read through the link: %q", name, raw)
		}
		if code(err) != "archive.refused" || !strings.Contains(err.Error(), "peek: a link that goes back up") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// What links in an archive are for: up from the folder the link is in, and down again.
	arc := filepath.Join(dir, "fine.tar.gz")
	writeTar(t, arc, []item{{name: "lib/v1/x.so", body: "x"}, {name: "bin/x", typ: tar.TypeSymlink, link: "../lib/./v1//x.so"},
		{name: "lib/current", typ: tar.TypeSymlink, link: "./v1/"}, {name: "lib/v1/..x", typ: tar.TypeSymlink, link: "..data/x"}})
	if _, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": filepath.Join(dir, "fine")}); err != nil {
		t.Errorf("fine: %v", err)
	}
}

// Where a file system takes two spellings for one name, as macOS does of upper and lower
// case and of the two ways to write an accent, a link is made below another that the archive
// spells otherwise, in a folder that is not the one its target was judged from. Where they
// are two names it is where it says.
func TestALinkBelowAnotherSpelledOtherwiseDoesNotLeadOut(t *testing.T) {
	for name, spelled := range map[string][2]string{
		"in the other case":   {"TOP", "top"},
		"with another accent": {"t\u00f3p", "to\u0301p"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "private"), []byte("not yours"), 0o600); err != nil {
				t.Fatal(err)
			}
			arc, into := filepath.Join(dir, "a.tar.gz"), filepath.Join(dir, "out")
			writeTar(t, arc, []item{{name: "a/b/c/" + spelled[0], typ: tar.TypeSymlink, link: "../../.."},
				{name: "a/b/c/" + spelled[1] + "/peek", typ: tar.TypeSymlink, link: "../private"}})
			_, err := run(t, "archive.unpack", map[string]any{"file": arc, "into": into})
			for _, at := range []string{"peek", "a/b/c/" + spelled[1] + "/peek"} {
				if raw, rerr := os.ReadFile(filepath.Join(into, at)); rerr == nil {
					t.Errorf("read through %s: %q (unpacked: %v)", at, raw, err)
				}
			}
			if err != nil && code(err) != "archive.refused" {
				t.Errorf("err = %v", err)
			}
		})
	}
}
