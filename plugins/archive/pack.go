package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"github.com/klauspost/compress/s2"
	"github.com/klauspost/compress/zstd"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// scryptWorkFactor overrides what a passphrase costs to try. Zero keeps age's
// own, about a second for each archive sealed or opened, which is the right cost
// for a file that travels and the only value shipped. The tests lower it: they
// seal and open archives over and over, the race detector makes each several
// times slower, and what they check is never the derivation.
//
// Opening needs no such setting: an archive says what it was sealed with.
var scryptWorkFactor = 0

func packCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "archive.pack",
		Summary:  "Pack a file or a folder into an archive, leaving out files named like credentials",
		Keywords: []string{"zip", "tar", "compress", "create", "encrypt", "seal", "backup"},
		Examples: []plugin.Example{
			{Title: "pack a folder", Inputs: map[string]any{"from": "~/work/report", "out": "~/work/report.tar.zst"}},
			{Title: "seal it to a key", Inputs: map[string]any{"from": "~/work/report", "out": "~/work/report.tar.zst.age",
				"recipient": []string{"age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p"}}},
		},
		Description: "Packs `from` into `out`, whose name says the format: .zip, .tar, .tar.gz, .tar.zst or .tar.sz for " +
			"a folder or a file, .gz, .zst or .sz for one file. A name ending in .age seals it with age — to " +
			"`recipient` keys (post-quantum age1pq1…, or age1… and SSH keys, which the receipt names as not post-quantum), or else to the operator's passphrase. Nothing already there " +
			"is overwritten, and the archive is written readable by its owner only.\n\n" +
			"Files named like credentials — .env and its variants, private keys and certificates (.pem, .key, " +
			".p12, .pfx), id_rsa and its kind, .netrc, .npmrc, .pypirc, .git-credentials, .pgpass, Terraform " +
			"state, and any folder called secrets, .ssh, .aws or .gnupg — are left out and named in the receipt; " +
			"only the operator can include them. Links are stored as links, never followed, so packing a folder " +
			"never reaches out of it; devices, pipes and sockets are skipped. No owner or user name is recorded.",
		Agent: "Packs the file or folder `from` into `out` (.zip, .tar.gz, .tar.zst, .tar.sz, .gz, .zst, .sz; add .age " +
			"to seal it to `recipient` keys). Leaves out files named like credentials and says which. Never overwrites. " +
			"Needs a grant naming `out`.",
		// Write, scoped to what it writes: a grant names the archive that may
		// be made. What is read is under the roots already.
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "out",
		// Idempotent: a second run finds the archive the first one made and
		// refuses to overwrite it.
		Idempotent: true,
		Inputs: []plugin.Field{
			{Name: "from", Type: plugin.Path, Positional: true, Required: true, Help: "the file or folder to pack"},
			{Name: "out", Type: plugin.Path, Required: true, Help: "the archive to write, named for its format; never overwritten"},
			{Name: "recipient", Type: plugin.StringSlice, Config: "recipients",
				Help: "a key to seal a .age archive to — age1pq1… (post-quantum), age1… or ssh-…; repeatable"},
			passphraseField(),
			{Name: "with-credentials", Type: plugin.Bool, Config: "with-credentials", Default: false, Local: true,
				Help: "include files named like credentials, which are otherwise left out"},
		},
		Run: runPack,
	}
}

// packed is what a pack wrote, or would.
type packed struct {
	files, dirs, links int
	bytes              int64
	leftOut, skipped   []string
}

func (p *packed) summary() string {
	return format.CountOf(p.files, "file") + ", " + format.CountOf(p.dirs, "folder") + ", " + format.CountOf(p.links, "link")
}

func runPack(ctx context.Context, req plugin.Request) (view.View, error) {
	from := plugin.ExpandHome(strings.TrimSpace(req.String("from")))
	out := plugin.ExpandHome(strings.TrimSpace(req.String("out")))
	if from == "" {
		return nil, view.Errorf("archive.from.missing", "nothing named to pack").WithInput("from")
	}
	if out == "" {
		return nil, view.Errorf("archive.out.missing", "no archive named to write").WithInput("out")
	}
	f, verr := detect("out", out)
	if verr != nil {
		return nil, verr
	}
	if f.codec == "bzip2" {
		return nil, view.Errorf("archive.format.readonly", "bzip2 is read here, not written").
			WithHint(".tar.zst or .tar.gz packs a folder; .zst or .gz one file").WithInput("out")
	}
	info, err := os.Lstat(from)
	if err != nil {
		return nil, view.Errorf("archive.from.unreadable", "%s cannot be read: %v", from, unwrapPath(err)).WithInput("from")
	}
	if f.container == "" && !info.Mode().IsRegular() {
		return nil, view.Errorf("archive.from.notfile", "a %s holds one file, and %s is not one", f, from).
			WithHint("a .tar.zst, .tar.gz or .zip packs a folder").WithInput("from")
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return nil, view.Errorf("archive.from.special", "%s is neither a file nor a folder", from).WithInput("from")
	}
	if _, err := os.Lstat(out); err == nil {
		return nil, view.Errorf("archive.out.exists", "%s exists already, and is not overwritten", out).WithInput("out")
	}
	recipients, sealing, verr := sealWith(req, f)
	if verr != nil {
		return nil, verr
	}

	if req.DryRun {
		p := &packed{}
		if err := walkFrom(ctx, req, from, info, nil, p, func(string, fs.FileInfo, string, io.Reader) error { return nil }); err != nil {
			return nil, readErr(from, err)
		}
		body := "would pack " + p.summary() + " (" + format.Bytes(p.bytes) + ") from " + from + " into " + out
		if sealing != "" {
			body += ", sealed " + sealing
		}
		if len(p.leftOut) > 0 {
			body += "\nleaving out, as named like credentials: " + clipList(p.leftOut)
		}
		return view.Text{Body: body}, nil
	}

	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, view.Errorf("archive.out.uncreatable", "%s cannot be made: %v", out, unwrapPath(err)).WithInput("out")
	}
	self, _ := file.Stat()
	p, werr := write(ctx, req, f, file, recipients, from, info, self)
	if cerr := file.Close(); werr == nil && cerr != nil {
		werr = cerr
	}
	if werr != nil {
		// The file is this call's own, made with O_EXCL a moment ago: removing
		// it removes nothing anyone else wrote.
		_ = os.Remove(out)
		var verr *view.Error
		if errors.As(werr, &verr) {
			return nil, verr
		}
		return nil, readErr(from, werr)
	}
	size := int64(0)
	if st, err := os.Stat(out); err == nil {
		size = st.Size()
	}
	pairs := []view.Pair{
		{Key: "created", Value: out},
		{Key: "packed", Value: p.summary()},
		{Key: "size", Value: format.Bytes(p.bytes) + " packed to " + format.Bytes(size)},
		{Key: "sealed", Value: firstNonEmpty(sealing, "no")},
	}
	if len(p.leftOut) > 0 {
		pairs = append(pairs, view.Pair{Key: "left out", Value: clipList(p.leftOut) + " — named like credentials; " +
			req.Surface().SettingName("with-credentials") + " includes them"})
	}
	if len(p.skipped) > 0 {
		pairs = append(pairs, view.Pair{Key: "skipped", Value: clipList(p.skipped) + " — neither file, folder nor link"})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// sealWith is the recipients a .age archive is sealed to and how the receipt
// says so. Keys first; the passphrase only when no key was given, since age
// seals to a passphrase alone or not at all. An archive whose name does not
// end in .age is not sealed, whatever keys are configured: the name is what
// tells whoever finds the file what it is.
func sealWith(req plugin.Request, f archiveFormat) ([]age.Recipient, string, *view.Error) {
	if !f.sealed {
		return nil, "", nil
	}
	var rs []age.Recipient
	classic := 0
	for _, k := range req.StringSlice("recipient") {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		var r age.Recipient
		var err error
		switch {
		case strings.HasPrefix(k, "age1pq1"):
			r, err = age.ParseHybridRecipient(k)
		case strings.HasPrefix(k, "age1"):
			r, err = age.ParseX25519Recipient(k) //nolint:staticcheck // X25519 keys are what most age users hold; the receipt says the seal is not post-quantum
			classic++
		case strings.HasPrefix(k, "ssh-"):
			r, err = agessh.ParseRecipient(k) //nolint:staticcheck // as X25519: accepted, and named as not post-quantum
			classic++
		default:
			err = errors.New("neither age1pq1…, age1… nor ssh-…")
		}
		if err != nil {
			return nil, "", view.Errorf("archive.recipient.invalid", "%s is not an age or SSH public key: %v", format.Clip(k, 40), err).
				WithInput("recipient")
		}
		rs = append(rs, r)
	}
	switch {
	case len(rs) == 0:
	case classic == 0:
		return rs, "to " + format.CountOf(len(rs), "post-quantum key"), nil
	case classic == len(rs):
		return rs, "to " + format.CountOf(len(rs), "key") + " — not post-quantum: an age1pq1 key is", nil
	default:
		// age refuses the mix outright; said here in the words of the fix.
		return nil, "", view.Errorf("archive.recipient.mixed", "post-quantum keys cannot be mixed with age1… or SSH keys").
			WithHint("seal to post-quantum keys only, or to classic ones only").WithInput("recipient")
	}
	if pass := req.String("passphrase"); pass != "" {
		r, err := age.NewScryptRecipient(pass)
		if err != nil {
			return nil, "", view.Errorf("archive.passphrase.invalid", "the passphrase cannot be used: %v", err).WithInput("passphrase")
		}
		if scryptWorkFactor > 0 {
			r.SetWorkFactor(scryptWorkFactor)
		}
		return []age.Recipient{r}, "with the passphrase", nil
	}
	return nil, "", view.Errorf("archive.seal.nokey", "a .age archive needs a key to seal it to").
		WithHint(req.Surface().InputName("recipient") + " names an age or SSH public key; or the operator gives " +
			req.Surface().SettingName("passphrase")).WithInput("recipient")
}

// write packs from into file through the chain the name asks for: container,
// then compression, then age, then the file.
func write(ctx context.Context, req plugin.Request, f archiveFormat, file *os.File, recipients []age.Recipient,
	from string, info, self fs.FileInfo) (*packed, error) {
	var w io.Writer = file
	var closers []io.Closer
	closeAll := func() error {
		var first error
		for i := len(closers) - 1; i >= 0; i-- {
			if err := closers[i].Close(); err != nil && first == nil {
				first = err
			}
		}
		closers = nil
		return first
	}
	if f.sealed {
		aw, err := age.Encrypt(w, recipients...)
		if err != nil {
			return nil, err
		}
		w = aw
		closers = append(closers, aw)
	}
	switch f.codec {
	case "gzip":
		gw := gzip.NewWriter(w)
		w = gw
		closers = append(closers, gw)
	case "zstd":
		zw, err := zstd.NewWriter(w)
		if err != nil {
			_ = closeAll()
			return nil, err
		}
		w = zw
		closers = append(closers, zw)
	case "snappy":
		sw := s2.NewWriter(w, s2.WriterSnappyCompat())
		w = sw
		closers = append(closers, sw)
	}
	p := &packed{}
	var add func(name string, fi fs.FileInfo, link string, content io.Reader) error
	switch f.container {
	case "tar":
		tw := tar.NewWriter(w)
		closers = append(closers, tw)
		add = func(name string, fi fs.FileInfo, link string, content io.Reader) error {
			h := &tar.Header{Name: name, ModTime: fi.ModTime().UTC().Truncate(time.Second), Format: tar.FormatPAX,
				Mode: int64(fi.Mode().Perm())}
			switch {
			case fi.IsDir():
				h.Typeflag, h.Name = tar.TypeDir, name+"/"
			case link != "":
				h.Typeflag, h.Linkname = tar.TypeSymlink, link
			default:
				h.Typeflag, h.Size = tar.TypeReg, fi.Size()
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if content != nil {
				_, err := io.CopyN(tw, content, fi.Size())
				return err
			}
			return nil
		}
	case "zip":
		zw := zip.NewWriter(w)
		closers = append(closers, zw)
		add = func(name string, fi fs.FileInfo, link string, content io.Reader) error {
			h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: fi.ModTime()}
			mode := fi.Mode().Perm()
			switch {
			case fi.IsDir():
				h.Name, h.Method, mode = name+"/", zip.Store, mode|fs.ModeDir
			case link != "":
				h.Method, mode = zip.Store, mode|fs.ModeSymlink
				content = strings.NewReader(link)
			}
			h.SetMode(mode)
			fw, err := zw.CreateHeader(h)
			if err != nil || content == nil {
				return err
			}
			_, err = io.Copy(fw, content)
			return err
		}
	default:
		add = func(_ string, _ fs.FileInfo, _ string, content io.Reader) error {
			_, err := io.Copy(w, content)
			return err
		}
	}
	err := walkFrom(ctx, req, from, info, self, p, add)
	if cerr := closeAll(); err == nil {
		err = cerr
	}
	return p, err
}

// walkFrom calls add for from itself when it is a file, and for every entry
// under it when it is a folder, named below the folder's own name as tar -C
// would name them. The folder is opened as a root and walked through it, so
// a link inside is read as a link and nothing outside is reached. self is the
// archive being written, skipped if it lies inside.
func walkFrom(ctx context.Context, req plugin.Request, from string, info, self fs.FileInfo, p *packed,
	add func(name string, fi fs.FileInfo, link string, content io.Reader) error) error {
	withCredentials := req.Bool("with-credentials")
	if !withCredentials {
		kept, err := amongCredentials(from)
		if err != nil {
			return err
		}
		if kept != "" {
			p.leftOut = append(p.leftOut, kept)
			return nil
		}
	}
	base := filepath.Base(from)
	if info.Mode().IsRegular() {
		file, err := os.Open(from)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		p.files++
		p.bytes += info.Size()
		return add(base, info, "", file)
	}
	root, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		name := path.Join(base, rel)
		fi, err := root.Lstat(rel)
		if err != nil {
			return err
		}
		if self != nil && os.SameFile(fi, self) {
			return nil
		}
		if rel != "." && !withCredentials && credentialLike(d.Name(), d.IsDir()) {
			p.leftOut = append(p.leftOut, name)
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case fi.IsDir():
			p.dirs++
			return add(name, fi, "", nil)
		case fi.Mode()&fs.ModeSymlink != 0:
			target, err := root.Readlink(rel)
			if err != nil {
				return err
			}
			p.links++
			return add(name, fi, target, nil)
		case fi.Mode().IsRegular():
			file, err := root.Open(rel)
			if err != nil {
				return err
			}
			defer func() { _ = file.Close() }()
			p.files++
			p.bytes += fi.Size()
			return add(name, fi, "", file)
		}
		p.skipped = append(p.skipped, name)
		return nil
	})
}

// amongCredentials is from, spelled from the first name on its way that is one a
// credential is kept under, or "" when none is.
//
// **The way to from is looked at, and not its own name alone.** The walk leaves
// out what is named so below from, and never saw from itself: a folder of
// credentials was left out of its parent and packed whole when it was the one
// named, and so was anything inside it, whose own name, "sso" or "config", says
// nothing.
func amongCredentials(from string) (string, error) {
	if !filepath.IsAbs(from) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Not filepath.Join, which takes a ".." away together with the name
		// before it: the system follows that name first, and it can be a link.
		from = wd + "/" + from
	}
	var w way
	if err := w.follow(from); err != nil {
		return "", err
	}
	return w.at[len(w.at)-1].kept, nil
}

// way is how far a path has been followed: each folder from the root down, and
// what the path ends at, with no link among them.
type way struct {
	at    []place
	links int
}

// place is one step of a way. kept is how the names that led there say that
// credentials are kept in it, and "" when none does.
type place struct {
	path, kept string
	dir        bool
}

// maxLinks is how many links a way may hold, well over what a system follows.
const maxLinks = 255

// follow goes on along p as the system does, one name at a time and each link
// where it stands. The two ends of a chain are not enough to know what it leads
// to: a link can go into a folder of credentials under another name, that folder
// can be a link itself, as in a home kept in a repository, and then neither the
// path as given nor the one it ends at has the name that says so.
func (w *way) follow(p string) error {
	if filepath.IsAbs(p) {
		w.at = []place{{path: "/", dir: true}}
	}
	for name := range strings.SplitSeq(p, "/") {
		switch name {
		case "", ".":
			continue
		case "..":
			w.at = w.at[:max(1, len(w.at)-1)]
			continue
		}
		here := w.at[len(w.at)-1]
		next := filepath.Join(here.path, name)
		fi, err := os.Lstat(next)
		if err != nil {
			return err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			w.at = append(w.at, place{path: next, dir: fi.IsDir()})
		} else {
			if w.links++; w.links > maxLinks {
				return &fs.PathError{Op: "readlink", Path: next, Err: syscall.ELOOP}
			}
			target, err := os.Readlink(next)
			if err != nil {
				return err
			}
			if err := w.follow(target); err != nil {
				return err
			}
		}
		// A link says of where it leads what its own name and folder say, and
		// where it leads keeps what was said of it already.
		end := &w.at[len(w.at)-1]
		switch {
		case here.kept != "":
			end.kept = path.Join(here.kept, name)
		case credentialLike(name, end.dir):
			end.kept = name
		}
	}
	return nil
}

// plainLetters are the letters a file system that is told no case reads as other
// ones, where they stand in a name below: macOS opens .ssh for a long s, or for
// the one letter that is two of them, and lowering the case leaves them as they
// are.
var plainLetters = strings.NewReplacer("\u017f", "s", "\u00df", "ss", "\u1e9e", "ss", "\ufb01", "fi", "\ufb05", "st", "\ufb06", "st")

// credentialLike is whether a name is one a credential is usually kept
// under. A name, not a look inside: it errs towards leaving a public
// certificate out, which the receipt says, over packing a private key, which
// nothing would.
func credentialLike(name string, dir bool) bool {
	n := strings.ToLower(plainLetters.Replace(name))
	if dir {
		switch n {
		case "secrets", ".ssh", ".aws", ".gnupg", ".kube", ".docker":
			return true
		}
		return false
	}
	switch n {
	case ".env", ".netrc", ".npmrc", ".pypirc", ".git-credentials", ".pgpass", ".my.cnf", ".vault-token",
		"credentials", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "kubeconfig":
		return true
	}
	if rest, ok := strings.CutPrefix(n, ".env."); ok {
		switch rest {
		case "example", "sample", "template", "dist":
			return false
		}
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".tfstate", ".tfstate.backup"} {
		if strings.HasSuffix(n, ext) {
			return true
		}
	}
	return false
}

func readErr(from string, err error) *view.Error {
	return view.Errorf("archive.pack.failed", "packing %s stopped: %v", from, unwrapPath(err))
}

func clipList(names []string) string {
	if len(names) > 8 {
		return strings.Join(names[:8], ", ") + " and " + format.CountOf(len(names)-8, "more")
	}
	return strings.Join(names, ", ")
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
