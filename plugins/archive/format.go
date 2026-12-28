package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"cmp"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"filippo.io/age"
	"github.com/klauspost/compress/s2"
	"github.com/klauspost/compress/zstd"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// format is what a file name says an archive is: a container (tar, zip, or
// none for one compressed file), the compression around it, and whether age
// sealed the lot. The name decides, never the content: what a file is called
// is what a person reading the folder will take it for, and an archive whose
// name says one thing and whose bytes say another is refused rather than
// read as whichever the bytes claim.
type archiveFormat struct {
	container string // "tar", "zip", or "" for a single compressed file
	codec     string // "gzip", "zstd", "snappy", "bzip2", or ""
	sealed    bool
	suffix    string // as matched, ".age" included
}

var suffixes = []struct {
	ext       string
	container string
	codec     string
}{
	{".tar.gz", "tar", "gzip"}, {".tgz", "tar", "gzip"},
	{".tar.zst", "tar", "zstd"}, {".tzst", "tar", "zstd"},
	{".tar.sz", "tar", "snappy"},
	{".tar.bz2", "tar", "bzip2"}, {".tbz2", "tar", "bzip2"}, {".tbz", "tar", "bzip2"},
	{".tar", "tar", ""},
	{".zip", "zip", ""},
	{".gz", "", "gzip"},
	{".zst", "", "zstd"},
	{".sz", "", "snappy"},
	{".bz2", "", "bzip2"},
}

const knownNames = ".zip, .tar, .tar.gz (.tgz), .tar.zst (.tzst), .tar.sz, .tar.bz2, or one file as .gz, .zst, .sz or .bz2 — any of them followed by .age when sealed"

func detect(input, p string) (archiveFormat, *view.Error) {
	base := strings.ToLower(filepath.Base(p))
	var f archiveFormat
	if strings.HasSuffix(base, ".age") {
		f.sealed, base = true, strings.TrimSuffix(base, ".age")
	}
	for _, s := range suffixes {
		if strings.HasSuffix(base, s.ext) && len(base) > len(s.ext) {
			f.container, f.codec, f.suffix = s.container, s.codec, s.ext
			if f.sealed {
				f.suffix += ".age"
			}
			return f, nil
		}
	}
	return f, view.Errorf("archive.format.unknown", "%s is not named as an archive this reads or writes", filepath.Base(p)).
		WithHint("the name says the format: " + knownNames).WithInput(input)
}

func (f archiveFormat) String() string { return strings.TrimPrefix(f.suffix, ".") }

// stem is the name of the one file a single compressed file holds: its own
// name without the suffix, as gunzip names what it writes.
func stem(p string, f archiveFormat) string {
	base := filepath.Base(p)
	return base[:len(base)-len(f.suffix)]
}

// --- what is inside --------------------------------------------------------

type kind int

const (
	kindFile kind = iota
	kindDir
	kindSymlink
	kindHardlink
	kindOther
)

func (k kind) String() string {
	return [...]string{"file", "folder", "link", "hard link", "special"}[k]
}

// entry is one member of an archive as the archive describes it. Nothing in
// it has been checked: judge does that.
type entry struct {
	name   string
	kind   kind
	mode   fs.FileMode
	size   int64 // as declared; -1 when the format does not say
	packed int64 // a zip member's compressed size; -1 elsewhere
	link   string
	mtime  time.Time
	what   string // for kindOther: device, pipe, socket
	// locked and method are why a zip member's content cannot be read here: it is
	// encrypted, or compressed in a way that method names.
	locked bool
	method string
	// damaged is a link of a zip whose target, which a zip keeps as its content, cannot be read.
	damaged bool
}

func (e entry) readable() bool { return !e.locked && e.method == "" }

// budget is what an archive may still unpack to. Every decompressed byte is
// counted against it as it is read — a tar's headers and the data a listing
// skips included, since skipping a tar member is decompressing it — so a bomb
// is stopped where it crosses the line, not after it has been inflated.
type budget struct {
	left  int64
	limit int64
	why   string // which bound set limit, for the refusal
}

var errOverBudget = errors.New("over budget")

type counted struct {
	r io.Reader
	b *budget
}

// Read goes on refusing once the bound is crossed. The read that crosses it may have given
// all that was asked for, and io.ReadFull and io.CopyN, by which a tar's headers are read and
// its content skipped, drop the error that comes with the last byte they wanted.
func (c counted) Read(p []byte) (int, error) {
	if c.b.left < 0 {
		return 0, errOverBudget
	}
	n, err := c.r.Read(p)
	c.b.left -= int64(n)
	if c.b.left < 0 {
		return n, errOverBudget
	}
	return n, err
}

// expanded counts what a tar's reader gives beyond what was read for it. A sparse file is
// kept as its data and a map of the holes between, and the zeros of a hole are made up on
// the way out: a header of 512 bytes says a file is a terabyte, and the budget on the
// stream below sees none of it.
type expanded struct {
	r io.Reader
	b *budget
}

func (e expanded) Read(p []byte) (int, error) {
	before := e.b.left
	n, err := e.r.Read(p)
	if made := int64(n) - (before - e.b.left); made > 0 {
		e.b.left -= made
	}
	if e.b.left < 0 {
		return n, errOverBudget
	}
	return n, err
}

// ratioFloor is what any archive may unpack to whatever its size, so the
// ratio bound is about bombs and not about a small file of repetitive text.
const ratioFloor = 16 << 20

func newBudget(req plugin.Request, archiveSize int64) *budget {
	maxBytes := int64(req.Int("max-mib")) << 20
	b := &budget{limit: maxBytes, why: format.Bytes(maxBytes) + ", the most an archive may unpack to (max-mib)"}
	if byRatio := archiveSize * int64(req.Int("max-ratio")); byRatio < maxBytes && byRatio > ratioFloor {
		b.limit = byRatio
		b.why = format.Bytes(byRatio) + ", " + format.Bytes(archiveSize) + " times " +
			itoa(req.Int("max-ratio")) + " (max-ratio)"
	}
	b.left = b.limit
	return b
}

func (b *budget) used() int64 { return b.limit - b.left }

// --- opening one -----------------------------------------------------------

// source is an archive file, open, and what it is.
type source struct {
	req  plugin.Request
	path string
	f    archiveFormat
	file *os.File
	size int64
	ids  []age.Identity
}

func openSource(req plugin.Request, input string) (*source, *view.Error) {
	p := plugin.ExpandHome(strings.TrimSpace(req.String(input)))
	if p == "" {
		return nil, view.Errorf("archive.file.missing", "no archive named").WithInput(input)
	}
	f, verr := detect(input, p)
	if verr != nil {
		return nil, verr
	}
	file, err := os.Open(p)
	if err != nil {
		return nil, view.Errorf("archive.file.unreadable", "%s cannot be opened: %v", p, unwrapPath(err)).WithInput(input)
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, view.Errorf("archive.file.notfile", "%s is not a file", p).WithInput(input)
	}
	s := &source{req: req, path: p, f: f, file: file, size: info.Size()}
	if f.sealed {
		if s.ids, verr = identities(req); verr != nil {
			_ = file.Close()
			return nil, verr
		}
	}
	return s, nil
}

func (s *source) Close() { _ = s.file.Close() }

// maxWorkFactor is the most a sealed archive may ask to be spent on trying the
// passphrase, as a power of two: 2^20 rounds, which hold a gigabyte.
//
// **The archive chooses that cost itself**, in a header anybody can write, and
// the library meets 2^22 unless told otherwise: four gigabytes held for as long
// as the rounds take, asked for by a file of a thousand bytes through a list,
// which is a read. age seals at 2^18, so does archive.pack, and what is above it
// is left to a tool that sets the cost by how fast its own machine is.
const maxWorkFactor = 20

// identities are what opens a sealed archive: the passphrase, or the keys in
// the identity file. Both are the operator's (see openFields).
func identities(req plugin.Request) ([]age.Identity, *view.Error) {
	sf := req.Surface()
	var ids []age.Identity
	if pass := req.String("passphrase"); pass != "" {
		id, err := age.NewScryptIdentity(pass)
		if err != nil {
			return nil, view.Errorf("archive.passphrase.invalid", "the passphrase cannot be used: %v", err).WithInput("passphrase")
		}
		id.SetMaxWorkFactor(maxWorkFactor)
		ids = append(ids, id)
	}
	if p := plugin.ExpandHome(strings.TrimSpace(req.String("identity"))); p != "" {
		file, err := os.Open(p)
		if err != nil {
			return nil, view.Errorf("archive.identity.unreadable", "the identity file %s cannot be opened: %v", p, unwrapPath(err)).
				WithInput("identity")
		}
		defer func() { _ = file.Close() }()
		keys, err := age.ParseIdentities(file)
		if err != nil {
			return nil, view.Errorf("archive.identity.invalid", "%s holds no age identity: %v", p, err).WithInput("identity")
		}
		ids = append(ids, keys...)
	}
	if len(ids) == 0 {
		return nil, view.Errorf("archive.sealed.nokey", "the archive is sealed with age, and nothing to open it was given").
			WithHint(sf.SettingName("passphrase") + " or " + sf.SettingName("identity") +
				" — the operator's to give, since whoever names them can open what they protect")
	}
	return ids, nil
}

// zipReader is a zip archive opened for reading. A zip is read from its end,
// so a sealed one is opened through age's random access rather than held in
// memory whole.
func (s *source) zipReader() (*zip.Reader, *view.Error) {
	var ra io.ReaderAt = s.file
	size := s.size
	if s.f.sealed {
		dec, n, err := age.DecryptReaderAt(s.file, s.size, s.ids...)
		if err != nil {
			return nil, s.openRefused(err)
		}
		ra, size = dec, n
	}
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		// A zip's directory is at its end, so one cut short is no zip to its reader, and what
		// tells it from a file that never was one is how it starts.
		start := make([]byte, 4)
		if _, rerr := ra.ReadAt(start, 0); rerr == nil && string(start) == "PK\x03\x04" && errors.Is(err, zip.ErrFormat) {
			return nil, s.truncated()
		}
		return nil, s.corrupt(err)
	}
	return zr, nil
}

// stream is the archive's bytes decrypted and decompressed, counted against b.
func (s *source) stream(b *budget) (io.Reader, *view.Error) {
	// From the start every time: unpack reads the archive twice, and a
	// second pass that began where the first ended would read an empty tar,
	// which is not an error, and unpack nothing while saying it had.
	if _, err := s.file.Seek(0, io.SeekStart); err != nil {
		return nil, s.corrupt(err)
	}
	var r io.Reader = bufio.NewReaderSize(s.file, 1<<16)
	if s.f.sealed {
		dec, err := age.Decrypt(r, s.ids...)
		if err != nil {
			return nil, s.openRefused(err)
		}
		r = dec
	}
	switch s.f.codec {
	case "gzip":
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, s.corrupt(err)
		}
		r = zr
	case "zstd":
		// The window is what a zstd stream makes its reader allocate, and the
		// format lets it ask for terabytes. 128 MiB is what `zstd --long`
		// writes by default; a stream asking for more is refused, not met.
		zr, err := zstd.NewReader(r, zstd.WithDecoderMaxWindow(128<<20), zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil, s.corrupt(err)
		}
		r = zr.IOReadCloser()
	case "snappy":
		src := &watched{r: r}
		r = snappyReader{r: s2.NewReader(src), src: src}
	case "bzip2":
		r = bzip2.NewReader(r)
	}
	return counted{r: r, b: b}, nil
}

// watched remembers that what it reads has ended.
type watched struct {
	r     io.Reader
	ended bool
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	w.ended = w.ended || errors.Is(err, io.EOF)
	return n, err
}

// snappyReader says of a stream that stops early what the other codecs say of theirs: s2
// answers it with the error it has for damage.
type snappyReader struct {
	r   io.Reader
	src *watched
}

func (s snappyReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if errors.Is(err, s2.ErrCorrupt) && s.src.ended {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func (s *source) openRefused(err error) *view.Error {
	var nomatch *age.NoIdentityMatchError
	if errors.As(err, &nomatch) {
		return view.Errorf("archive.sealed.refused", "nothing given opens %s", filepath.Base(s.path)).
			WithHint("it was sealed to other keys, or with another passphrase")
	}
	// The library gives this refusal no type of its own, only its words.
	if strings.Contains(err.Error(), "work factor too large") {
		return view.Errorf("archive.sealed.costly", "%s asks for more work to try one passphrase than is spent here: %v",
			filepath.Base(s.path), err).
			WithHint(fmt.Sprintf("the file sets that cost itself: age seals at 18, and up to %d is accepted — one you trust "+
				"opens with age itself", maxWorkFactor))
	}
	return view.Errorf("archive.sealed.unreadable", "%s cannot be opened as an age file: %v", filepath.Base(s.path), err).
		WithHint("its name ends in .age, and its content is not an age file")
}

func (s *source) corrupt(err error) *view.Error {
	// Every reader here answers an archive that stops early with one of the two, and a zip,
	// which is read from its end, with a third (zipReader).
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return s.truncated()
	}
	return view.Errorf("archive.corrupt", "%s is not a readable %s: %v", filepath.Base(s.path), s.f, err).
		WithHint("its name says " + s.f.String() + "; a file named for one format and holding another is refused, not guessed at")
}

func (s *source) truncated() *view.Error {
	return view.Errorf("archive.truncated", "%s is cut short: it ends in the middle of what it holds", filepath.Base(s.path)).
		WithHint("the download or the copy that made it did not finish; fetch it again")
}

// member is the content of one entry of a zip, opened on the first read of it: a zip is
// listed from its directory, and one entry that cannot be read is no reason to list none.
// Closed, it can be read again from the start.
type member struct {
	zf *zip.File
	b  *budget
	rc io.ReadCloser
}

func (m *member) Read(p []byte) (int, error) {
	if m.rc == nil {
		rc, err := m.zf.Open()
		if err != nil {
			return 0, m.damaged(err)
		}
		m.rc = rc
	}
	n, err := counted{r: m.rc, b: m.b}.Read(p)
	switch {
	case err == nil, errors.Is(err, io.EOF), errors.Is(err, errOverBudget):
		return n, err
	case errors.Is(err, zip.ErrFormat):
		// What archive/zip answers once more is read than the header says.
		return n, m.lies("holds more than")
	case errors.Is(err, io.ErrUnexpectedEOF):
		return n, m.lies("ends before")
	case errors.Is(err, zip.ErrChecksum):
		return n, view.Errorf("archive.entry.checksum", "%s is not what was packed: its checksum is another", m.name()).
			WithHint("the archive was damaged or changed after it was made; fetch it again")
	}
	return n, m.damaged(err)
}

func (m *member) Close() {
	if m.rc != nil {
		_ = m.rc.Close()
		m.rc = nil
	}
}

func (m *member) name() string { return format.Clip(plugin.ListedName(m.zf.Name), 80) }

func (m *member) lies(how string) *view.Error {
	return view.Errorf("archive.entry.size", "%s %s the %s its header says", m.name(), how, format.Bytes(m.zf.UncompressedSize64)).
		WithHint("the archive is damaged, or was made to be read as something it is not")
}

func (m *member) damaged(err error) *view.Error {
	return view.Errorf("archive.entry.damaged", "%s cannot be read: %v", m.name(), err).
		WithHint("the archive is damaged there; fetch it again")
}

// walk calls fn with every entry of the archive, and for a file a reader of
// its content, counted against b. fn may leave the content unread. A zip's
// members are listed from its directory; a tar's and a single file's come
// from the stream itself.
func (s *source) walk(b *budget, fn func(entry, io.Reader) error) error {
	switch s.f.container {
	case "zip":
		zr, verr := s.zipReader()
		if verr != nil {
			return verr
		}
		for _, zf := range zr.File {
			e := zipEntry(zf)
			m := &member{zf: zf, b: b}
			var content io.Reader
			switch {
			case e.kind == kindFile:
				content = m
			case e.kind == kindSymlink && e.readable():
				// One byte past the longest there is, since a target cut at it leads elsewhere.
				target, err := io.ReadAll(io.LimitReader(m, maxPath+1))
				if errors.Is(err, errOverBudget) {
					m.Close()
					return err
				}
				if e.damaged = err != nil; !e.damaged && len(target) <= maxPath {
					e.link = string(target)
				}
			}
			err := fn(e, content)
			m.Close()
			if err != nil {
				return err
			}
		}
		return nil
	case "tar":
		r, verr := s.stream(b)
		if verr != nil {
			return verr
		}
		tr := tar.NewReader(r)
		for {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return s.readErr(err)
			}
			e := tarEntry(h)
			var content io.Reader
			if e.kind == kindFile {
				content = expanded{r: tr, b: b}
			}
			if err := fn(e, content); err != nil {
				return err
			}
		}
	default:
		r, verr := s.stream(b)
		if verr != nil {
			return verr
		}
		info, _ := s.file.Stat()
		return fn(entry{name: stem(s.path, s.f), kind: kindFile, mode: 0o644, size: -1, packed: -1, mtime: info.ModTime()}, r)
	}
}

// readErr names what stopped a read: the budget, an entry that says what is wrong with it
// itself, or the archive.
func (s *source) readErr(err error) error {
	var verr *view.Error
	if errors.Is(err, errOverBudget) || errors.As(err, &verr) {
		return err
	}
	return s.corrupt(err)
}

func zipEntry(zf *zip.File) entry {
	m := zf.Mode()
	// A zip made without Unix modes — by Windows, or a library left to its
	// defaults — has none, and Go reports 0666 for its files then. That mode
	// is made up, and a note that it was world-writable would be about
	// nothing; only a mode a Unix tool recorded is taken as the archive's.
	if creator := zf.CreatorVersion >> 8; creator != 3 && creator != 19 {
		m = m.Type() | 0o644
		if m.IsDir() {
			m |= 0o111
		}
	}
	e := entry{name: zf.Name, mode: m, size: clamp(zf.UncompressedSize64), packed: clamp(zf.CompressedSize64), mtime: zf.Modified}
	// A zip has no way to say there is no date: the zero of its clock reads as the end of
	// November 1979, before any date it can write.
	if e.mtime.Year() < 1980 {
		e.mtime = time.Time{}
	}
	e.locked = zf.Flags&1 != 0
	if zf.Method != zip.Store && zf.Method != zip.Deflate {
		e.method = methodName(zf.Method)
	}
	switch {
	case m.IsDir() || strings.HasSuffix(zf.Name, "/"):
		e.kind = kindDir
	case m&fs.ModeSymlink != 0:
		e.kind = kindSymlink
	case m.IsRegular():
		e.kind = kindFile
	default:
		e.kind, e.what = kindOther, specialName(m)
	}
	return e
}

// methodName says how a zip member this cannot read is compressed: the methods other tools
// write, by the names those tools give them.
func methodName(method uint16) string {
	switch method {
	case 9:
		return "with Deflate64"
	case 12:
		return "with bzip2"
	case 14:
		return "with LZMA"
	case 93:
		return "with zstd"
	case 95:
		return "with xz"
	case 98:
		return "with PPMd"
	}
	return "by a method this does not know, number " + itoa(int(method))
}

func tarEntry(h *tar.Header) entry {
	e := entry{name: h.Name, mode: fs.FileMode(h.Mode&0o777) | tarSpecial(h.Mode), size: h.Size, packed: -1, mtime: h.ModTime, link: h.Linkname}
	switch h.Typeflag {
	case tar.TypeReg, tar.TypeRegA, tar.TypeCont, tar.TypeGNUSparse: //nolint:staticcheck // TypeRegA is what old tars still say
		e.kind = kindFile
	case tar.TypeDir:
		e.kind, e.mode = kindDir, e.mode|fs.ModeDir
	case tar.TypeSymlink:
		e.kind = kindSymlink
	case tar.TypeLink:
		e.kind = kindHardlink
	case tar.TypeChar, tar.TypeBlock:
		e.kind, e.what = kindOther, "device"
	case tar.TypeFifo:
		e.kind, e.what = kindOther, "pipe"
	default:
		e.kind, e.what = kindOther, "entry of type "+string(h.Typeflag)
	}
	return e
}

// clamp is a zip's 64-bit size as the int64 everything else counts in. A
// size past that is a lie, and the budget refuses it on the first read.
func clamp(n uint64) int64 {
	if n > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(n)
}

// tarSpecial is a tar mode's setuid, setgid and sticky bits as fs.FileMode's.
func tarSpecial(mode int64) fs.FileMode {
	var m fs.FileMode
	if mode&0o4000 != 0 {
		m |= fs.ModeSetuid
	}
	if mode&0o2000 != 0 {
		m |= fs.ModeSetgid
	}
	if mode&0o1000 != 0 {
		m |= fs.ModeSticky
	}
	return m
}

func specialName(m fs.FileMode) string {
	switch {
	case m&(fs.ModeDevice|fs.ModeCharDevice) != 0:
		return "device"
	case m&fs.ModeNamedPipe != 0:
		return "pipe"
	case m&fs.ModeSocket != 0:
		return "socket"
	}
	return "special file"
}

// --- judging ---------------------------------------------------------------

// judge decides, entry by entry, whether an archive may be unpacked into a
// folder. It sees entries in the order the archive gives them and remembers
// what it has seen, since the tricks it exists for are pairs: a link and then
// a file written through it, a name and then the same name again.
type judge struct {
	seen map[string]met
	// folders are the ones that no entry declares, each made for what is in it, and as the
	// first of those spells it.
	folders map[string]string
	links   map[string]bool
	count   int
	// folds is for a folder whose disk takes the two cases of a letter for one. The three
	// above go by place, the name as such a disk knows it.
	folds bool
}

// met is an entry the judge has seen, by the name it was given.
type met struct {
	kind kind
	name string
}

func newJudge() *judge {
	return &judge{seen: map[string]met{}, folders: map[string]string{}, links: map[string]bool{}}
}

// place is where clean is unpacked to, as the disk tells one name from another: byte for
// byte as long as clean, so that a folder of the one is cut from the other. Such a disk folds
// more than this does, two ways to write an accent for one, and a pair of those is met at the
// write.
func (j *judge) place(clean string) string {
	if !j.folds {
		return clean
	}
	out := []byte(clean)
	for i, r := range clean {
		if low := unicode.ToLower(r); r != utf8.RuneError && utf8.RuneLen(low) == utf8.RuneLen(r) {
			utf8.EncodeRune(out[i:], low)
		}
	}
	return string(out)
}

// over is whether what the archive makes is more than the operator lets one hold. A folder
// that only a path names is made on the disk as a declared one is, and one path can name two
// thousand: counted by its entries alone, a small file made millions of them.
func (j *judge) over(most int) bool { return j.count+len(j.folders) > most }

// problem is what judge found wrong with one entry. A fatal one refuses the
// archive; a note is something unpacking changes, and says so. twin marks the one that is
// about another entry, at the same path, and not about this one. here marks the one that is
// about the folder it would unpack into, which another folder may not have.
type problem struct {
	fatal bool
	twin  bool
	here  bool
	text  string
}

// maxPath is the longest path Linux takes (PATH_MAX). A tar's is as long as whoever made it
// says, and every folder on the way of one is looked up.
const maxPath = 4096

// check judges e and returns its clean name ("" for an entry that unpacks to
// nothing, as a tar's "./" does) and what is wrong with it.
func (j *judge) check(e entry) (string, []problem) {
	j.count++
	var out []problem
	fatal := func(s string) { out = append(out, problem{fatal: true, text: s}) }
	name := e.name
	switch {
	case len(name) > maxPath:
		fatal("a path longer than a file system takes")
		return "", out
	case strings.ContainsRune(name, 0):
		fatal("a NUL in its name")
		return "", out
	case strings.ContainsRune(name, '\\'):
		fatal("a backslash in its name, which a Windows tool meant as a folder separator")
		return "", out
	case strings.HasPrefix(name, "/"):
		fatal("an absolute path")
		return "", out
	}
	clean := path.Clean(strings.TrimSuffix(name, "/"))
	if clean == "." {
		if e.kind != kindDir {
			fatal("a " + e.kind.String() + " in place of the folder it would unpack into")
		}
		return "", out
	}
	if !filepath.IsLocal(clean) {
		fatal("climbs out of the folder")
		return "", out
	}
	place := j.place(clean)
	// What is wrong between two names that are one place, and is the disk's doing where they
	// are not spelled alike.
	between := func(text, one, other string) {
		if one != other {
			out = append(out, problem{fatal: true, here: true, text: text + ", since the disk it unpacks to does not tell upper case from lower"})
			return
		}
		fatal(text)
	}
	if prior, ok := j.seen[place]; ok && (prior.kind != kindDir || e.kind != kindDir) {
		if prior.name == clean {
			out = append(out, problem{fatal: true, twin: true, text: "a second entry for the same path"})
		} else {
			between("in the place of "+named(prior.name), prior.name, clean)
		}
	}
	if folder, ok := j.folders[place]; ok && e.kind == kindDir {
		delete(j.folders, place)
	} else if ok {
		between("in the place of "+named(folder)+", a folder that other entries are in", folder, clean)
	}
	// Above a folder that is known, each one is.
	known := false
	for dir := range above(place) {
		prior, declared := j.seen[dir]
		if j.links[dir] {
			between("written through "+named(prior.name)+", a link the same archive made", prior.name, clean[:len(dir)])
			break
		}
		if declared && prior.kind != kindDir {
			between("below "+named(prior.name)+", which the archive made a "+prior.kind.String(), prior.name, clean[:len(dir)])
			break
		}
		if _, made := j.folders[dir]; made || declared {
			known = true
		}
		if !known {
			j.folders[dir] = clean[:len(dir)]
		}
	}
	if e.kind == kindFile || e.kind == kindSymlink {
		switch {
		case e.locked:
			fatal("encrypted, and a zip's own encryption is not opened here")
		case e.method != "":
			fatal("compressed " + e.method + ", which is not read here")
		}
	}
	switch e.kind {
	case kindSymlink:
		switch target := e.link; {
		case !e.readable():
		case e.damaged:
			fatal("a link that is damaged, so what it leads to cannot be read")
		case target == "" || strings.ContainsRune(target, 0) || strings.ContainsRune(target, '\\'):
			fatal("a link with no usable target")
		case strings.HasPrefix(target, "/"):
			fatal("a link to an absolute path, " + named(target))
		case !filepath.IsLocal(path.Join(path.Dir(clean), target)):
			fatal("a link that leads out of the folder, to " + named(target))
		case backUp(target):
			fatal("a link that goes back up after a name, to " + named(target) + ", which leads out when that name is a link too")
		}
		j.links[place] = true
	case kindHardlink:
		target := path.Clean(e.link)
		if prior, ok := j.seen[j.place(target)]; !ok || prior.kind != kindFile || !filepath.IsLocal(target) {
			fatal("a hard link to something that is not a file earlier in the archive")
		}
	case kindOther:
		fatal("a " + e.what + ", which unpacking does not make")
	}
	if e.mode&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky) != 0 && e.kind != kindSymlink {
		out = append(out, problem{text: "setuid, setgid or sticky bit dropped"})
	}
	if e.mode.Perm()&0o002 != 0 && e.kind != kindSymlink {
		out = append(out, problem{text: "world-writable bit dropped"})
	}
	j.seen[place] = met{kind: e.kind, name: clean}
	return clean, out
}

// backUp is whether a link's target has a ".." after a name. The check above reads the text
// of it, where a/.. is nothing, and a file system follows it: when a is a link to the top of
// the folder, a/.. is the folder above. Whether a is one is for any other entry to say, one
// further on too. With ".." at the start alone, it is taken from the link's own folder, which
// is no link, and each name after it leads into the folder whatever it is.
func backUp(target string) bool {
	down := false
	for name := range strings.SplitSeq(target, "/") {
		switch name {
		case "", ".":
		case "..":
			if down {
				return true
			}
		default:
			down = true
		}
	}
	return false
}

// named is a path of the archive's own in a sentence, drawn as a list draws a name: whoever
// made the archive chose it.
func named(p string) string { return format.Clip(plugin.ListedName(p), 60) }

// above is each folder clean is in, the nearest first. Cut from clean, a path judge gave,
// where path.Dir reads and copies the whole of one for every folder of it.
func above(clean string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for i := strings.LastIndexByte(clean, '/'); i > 0; i = strings.LastIndexByte(clean[:i], '/') {
			if !yield(clean[:i]) {
				return
			}
		}
	}
}

// folderOf is the folder a call names, as judge spells a path: "docs" for docs/ and
// ./docs, and "." for the whole of an archive.
func folderOf(given string) string { return path.Clean(strings.TrimRight(cmp.Or(given, "."), "/")) }

// within is whether clean, a path judge gave, is folder or in it. An entry judge gave no
// path is in none but the whole archive.
func within(clean, folder string) bool {
	return folder == "." || clean == folder || strings.HasPrefix(clean, folder+"/")
}

func fatalOf(ps []problem) bool {
	for _, p := range ps {
		if p.fatal {
			return true
		}
	}
	return false
}

func texts(ps []problem) string {
	s := make([]string, len(ps))
	for i, p := range ps {
		s[i] = p.text
	}
	return strings.Join(s, "; ")
}

// unwrapPath is an *fs.PathError's reason without the path, which the message
// around it already names.
func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
