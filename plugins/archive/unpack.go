package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func unpackCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "archive.unpack",
		Summary:  "Unpack an archive into a folder, refusing anything that would land outside it",
		Keywords: []string{"unzip", "untar", "decompress", "extract"},
		Examples: []plugin.Example{
			{Title: "unpack a download", Inputs: map[string]any{"file": "~/Downloads/release.tar.gz", "into": "~/work/release"}},
		},
		Description: "Unpacks into `into`, made when missing, and refuses the whole archive — before writing anything — " +
			"when one entry would climb out of it, is an absolute path, is a link that leads out or a file written " +
			"through a link the archive made, is a device, pipe or socket, is encrypted by the zip itself or " +
			"compressed in a way this does not read, or would overwrite something already there or take the place of another entry. What it unpacks to is counted as it is decompressed, against bounds the operator sets: a total, " +
			"a number of entries, and a multiple of the archive's own size past the first 16 MiB. Setuid, setgid " +
			"and world-write bits are dropped and no owner is set.\n\n" +
			"Every write goes through the folder opened as a root, so nothing in the archive can reach outside it " +
			"even through a path the checks did not foresee. A dry run reads and judges the whole archive and " +
			"writes nothing. `archive.list` shows every entry and what is wrong with it.",
		Agent: "Unpacks `file` into the folder `into` (made when missing). Refuses the whole archive, writing nothing, " +
			"if any entry escapes the folder, links out, is a device, would overwrite a file, or it unpacks past the " +
			"operator's size bounds. Needs a grant naming `into`.",
		// Write, and scoped to the destination: what a grant for this says is
		// "this folder may receive files", which is the decision a person is
		// making. The archive is only read.
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "into",
		// Idempotent: a second run finds the first one's files and refuses to
		// overwrite them, changing nothing.
		Idempotent: true,
		Inputs: append([]plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the archive"},
			{Name: "into", Type: plugin.Path, Required: true, Help: "the folder to unpack into; made when missing"},
		}, append(limitFields(), openFields()...)...),
		Run: runUnpack,
	}
}

type tally struct {
	files, dirs, links int
	bytes              int64
	notes              map[string]int
}

func (t *tally) add(e entry, problems []problem) {
	switch e.kind {
	case kindFile:
		t.files++
	case kindDir:
		t.dirs++
	default:
		t.links++
	}
	for _, p := range problems {
		if t.notes == nil {
			t.notes = map[string]int{}
		}
		t.notes[p.text]++
	}
}

func (t *tally) summary() string {
	return format.CountOf(t.files, "file") + ", " + format.CountOf(t.dirs, "folder") + ", " + format.CountOf(t.links, "link")
}

func (t *tally) changed() string {
	s := make([]string, 0, len(t.notes))
	for text, n := range t.notes {
		s = append(s, text+" on "+format.CountOf(n, "entry"))
	}
	sort.Strings(s)
	return strings.Join(s, "; ")
}

func runUnpack(ctx context.Context, req plugin.Request) (view.View, error) {
	src, verr := openSource(req, "file")
	if verr != nil {
		return nil, verr
	}
	defer src.Close()
	into := plugin.ExpandHome(strings.TrimSpace(req.String("into")))
	if into == "" {
		return nil, view.Errorf("archive.into.missing", "no folder to unpack into").WithInput("into")
	}
	// A dry run makes nothing, the folder included, and judges against what is
	// there when the folder already exists.
	var root *os.Root
	if info, err := os.Stat(into); err == nil {
		if !info.IsDir() {
			return nil, view.Errorf("archive.into.notdir", "%s is not a folder", into).WithInput("into")
		}
		if root, err = os.OpenRoot(into); err != nil {
			return nil, view.Errorf("archive.into.unreadable", "%s cannot be opened: %v", into, unwrapPath(err)).WithInput("into")
		}
		defer func() { _ = root.Close() }()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, view.Errorf("archive.into.unreadable", "%s cannot be read: %v", into, unwrapPath(err)).WithInput("into")
	}

	folds := foldsCase(into)
	judged, verr := judgeAll(ctx, req, src, root, folds)
	if verr != nil {
		return nil, verr
	}
	if req.DryRun {
		body := "would unpack " + judged.summary() + " (" + format.Bytes(judged.bytes) + ") from " + src.path + " into " + into
		if c := judged.changed(); c != "" {
			body += "\nchanged on the way: " + c
		}
		return view.Text{Body: body}, nil
	}

	if root == nil {
		if err := os.MkdirAll(into, 0o750); err != nil {
			return nil, view.Errorf("archive.into.uncreatable", "%s cannot be made: %v", into, unwrapPath(err)).WithInput("into")
		}
		r, err := os.OpenRoot(into)
		if err != nil {
			return nil, view.Errorf("archive.into.unreadable", "%s cannot be opened: %v", into, unwrapPath(err)).WithInput("into")
		}
		root = r
		defer func() { _ = root.Close() }()
	}
	written, err := unpack(ctx, req, src, root, folds)
	if err == nil && (written.files != judged.files || written.dirs != judged.dirs || written.links != judged.links) {
		err = view.Errorf("archive.changed", "unpacked %s where %s were judged", written.summary(), judged.summary())
	}
	if err != nil {
		var verr *view.Error
		if !errors.As(err, &verr) {
			verr = view.Errorf("archive.unpack.failed", "%v", err)
		}
		if written.files+written.dirs+written.links > 0 {
			verr.Message = "stopped after " + written.summary() + ": " + verr.Message
			verr = verr.WithHint("what was written is in " + into + ", and nothing there was overwritten; " +
				"the archive changed or failed between judging it and unpacking it")
		}
		return nil, verr
	}
	pairs := []view.Pair{
		{Key: "unpacked", Value: written.summary()},
		{Key: "size", Value: format.Bytes(written.bytes)},
		{Key: "into", Value: into},
		{Key: "from", Value: src.path + " (" + src.f.String() + ")"},
	}
	if c := written.changed(); c != "" {
		pairs = append(pairs, view.Pair{Key: "changed", Value: c})
	}
	return view.KeyValue{Pairs: pairs}, nil
}

// judgeAll is the first pass: the whole archive read and every entry judged,
// against the folder as it stands when there is one. It returns what would be
// written, or the refusal naming the first few entries that were refused.
func judgeAll(ctx context.Context, req plugin.Request, src *source, root *os.Root, folds bool) (*tally, *view.Error) {
	b := newBudget(req, src.size)
	j := newJudge()
	j.folds = folds
	t := &tally{}
	var refusals []string
	refused, itself := 0, false
	linked := map[string]bool{}
	err := src.walk(b, func(e entry, content io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		clean, problems := j.check(e)
		if j.over(req.Int("max-entries")) {
			return errTooMany
		}
		if clean != "" && root != nil {
			problems = append(problems, existing(root, clean, e.kind, linked)...)
		}
		if fatalOf(problems) {
			refused++
			itself = itself || slices.ContainsFunc(problems, func(p problem) bool { return p.fatal && !p.here })
			if len(refusals) < 5 {
				refusals = append(refusals, format.Clip(plugin.ListedName(e.name), 80)+": "+texts(problems))
			}
			return nil
		}
		if clean == "" {
			return nil
		}
		// Read to the end, so the size counted is the size written and a zip
		// member's checksum is verified, both before anything is written.
		if content != nil {
			n, err := io.Copy(io.Discard, content)
			if err != nil {
				return src.readErr(err)
			}
			t.bytes += n
		}
		t.add(e, problems)
		return nil
	})
	if verr := walkErr(req, err, b); verr != nil {
		return nil, verr
	}
	if refused > 0 {
		msg := "refused, nothing written: " + format.CountOf(refused, "entry") + " with a problem — " +
			strings.Join(refusals, " | ")
		hint := "archive.list with " + req.Surface().InputName("problems") + " shows every entry refused and why"
		if !itself {
			// A listing knows nothing of the folder, and has nothing against these.
			hint = "it is the folder that does not take it, and not the archive that is at fault: " +
				req.Surface().InputName("into") + " names another"
			if folds {
				hint += ", on a disk that tells upper case from lower where two names differ in nothing else"
			}
		}
		return nil, view.Errorf("archive.refused", "%s", msg).WithHint(hint)
	}
	return t, nil
}

// foldsCase is whether the disk that dir is on, or would be made on, takes the two cases of a
// letter for one: whether a name that is there is found in the other case too. By a name in
// the nearest folder that exists, and else by the name of that folder, unless a disk begins
// there, whose name is kept by the one above it. False where nothing says, as on a disk that
// tells them apart.
func foldsCase(dir string) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	here, err := os.Stat(dir)
	for err != nil && filepath.Dir(dir) != dir {
		dir = filepath.Dir(dir)
		here, err = os.Stat(dir)
	}
	if err != nil {
		return false
	}
	if f, err := os.Open(dir); err == nil {
		names, _ := f.Readdirnames(100)
		_ = f.Close()
		for _, name := range names {
			if other := otherCase(name); other != name {
				return sameFile(filepath.Join(dir, name), filepath.Join(dir, other))
			}
		}
	}
	name, parent := filepath.Base(dir), filepath.Dir(dir)
	over, err := os.Stat(parent)
	if err != nil || !sameDisk(over, here) || otherCase(name) == name {
		return false
	}
	return sameFile(dir, filepath.Join(parent, otherCase(name)))
}

// otherCase is name with the case of each ASCII letter turned round.
func otherCase(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z':
			return r - 'A' + 'a'
		}
		return r
	}, name)
}

func sameFile(a, b string) bool {
	one, err := os.Lstat(a)
	if err != nil {
		return false
	}
	other, err := os.Lstat(b)
	return err == nil && os.SameFile(one, other)
}

func sameDisk(a, b fs.FileInfo) bool {
	one, ok := a.Sys().(*syscall.Stat_t)
	other, too := b.Sys().(*syscall.Stat_t)
	return ok && too && one.Dev == other.Dev
}

// existing is what the folder as it stands says about writing name there:
// a file already at that path, or a folder on the way to it that is a link.
// The root would refuse a link that leads out when the write came, but by then
// other entries are written; judged here, the archive is refused whole. linked
// remembers each folder already asked about.
func existing(root *os.Root, name string, k kind, linked map[string]bool) []problem {
	for dir := range above(name) {
		is, asked := linked[dir]
		if !asked {
			info, err := root.Lstat(dir)
			is = err == nil && info.Mode()&fs.ModeSymlink != 0
			linked[dir] = is
		}
		if is {
			return []problem{{fatal: true, here: true, text: "would be written through " + named(dir) + ", a link already in the folder"}}
		}
	}
	info, err := root.Lstat(name)
	if err != nil || (k == kindDir && info.IsDir()) {
		return nil
	}
	return []problem{{fatal: true, here: true, text: "would overwrite what is already there"}}
}

var errTooMany = errors.New("too many entries")

func walkErr(req plugin.Request, err error, b *budget) *view.Error {
	var verr *view.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errOverBudget):
		return view.Errorf("archive.toobig", "refused, nothing written: it unpacks to more than %s", b.why).
			WithHint("the bounds are the operator's: " + req.Surface().SettingName("max-mib") + " and " +
				req.Surface().SettingName("max-ratio"))
	case errors.Is(err, errTooMany):
		return view.Errorf("archive.toomany", "refused, nothing written: it holds more than %s",
			format.CountOf(req.Int("max-entries"), "entry")).
			WithHint("the bound is the operator's: " + req.Surface().SettingName("max-entries"))
	case errors.As(err, &verr):
		return verr
	}
	return view.Errorf("archive.read.failed", "%v", err)
}

// unpack is the second pass: the archive read again and written through
// root. It judges every entry again rather than trusting the first pass,
// since the file can change between the two; anything refused now stops it.
func unpack(ctx context.Context, req plugin.Request, src *source, root *os.Root, folds bool) (*tally, error) {
	b := newBudget(req, src.size)
	j := newJudge()
	j.folds = folds
	t := &tally{}
	err := src.walk(b, func(e entry, content io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		clean, problems := j.check(e)
		if j.over(req.Int("max-entries")) {
			return errTooMany
		}
		if fatalOf(problems) {
			return view.Errorf("archive.refused", "%s: %s", format.Clip(plugin.ListedName(e.name), 80), texts(problems))
		}
		if clean == "" {
			return nil
		}
		if dir := path.Dir(clean); dir != "." {
			if err := root.MkdirAll(dir, 0o750); err != nil {
				return writeErr(clean, err)
			}
		}
		switch e.kind {
		case kindDir:
			if err := root.MkdirAll(clean, 0o750); err != nil {
				return writeErr(clean, err)
			}
		case kindSymlink:
			// Its target was judged from the folder its path names. A file system that takes two
			// spellings for one name, as macOS does of the two ways to write an accent, may have a
			// link of the archive's there, and from where that leads the same target leads
			// elsewhere. Only the disk knows them all, once the entries before this one are on it.
			if met := existing(root, clean, e.kind, map[string]bool{}); met != nil {
				return view.Errorf("archive.refused", "%s: %s", format.Clip(plugin.ListedName(e.name), 80), texts(met))
			}
			if err := root.Symlink(e.link, clean); err != nil {
				return writeErr(clean, err)
			}
		case kindHardlink:
			if err := root.Link(path.Clean(e.link), clean); err != nil {
				return writeErr(clean, err)
			}
		case kindFile:
			// O_EXCL: nothing already there is written over, including a file
			// that appeared since the first pass.
			f, err := root.OpenFile(clean, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm(e.mode))
			if err != nil {
				return writeErr(clean, err)
			}
			n, err := io.Copy(f, content)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			t.bytes += n
			if err != nil {
				if errors.Is(err, errOverBudget) {
					return err
				}
				return writeErr(clean, err)
			}
			if !e.mtime.IsZero() {
				_ = root.Chtimes(clean, e.mtime, e.mtime)
			}
		}
		t.add(e, problems)
		return nil
	})
	if verr := walkErr(req, err, b); verr != nil {
		return t, verr
	}
	return t, nil
}

// filePerm is the mode a file is written with: its own permission bits, less
// write for anyone but the owner, and always readable and writable by the
// owner. The setuid, setgid and sticky bits never reach the disk.
func filePerm(m fs.FileMode) fs.FileMode {
	p := m.Perm() &^ 0o022
	return p | 0o600
}

func writeErr(name string, err error) *view.Error {
	return view.Errorf("archive.write.failed", "%s cannot be written: %v", name, unwrapPath(err))
}
