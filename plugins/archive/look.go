package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// sniffed is how much of an entry is read to tell a text and a picture from anything
	// else, whose first bytes are all that is shown of it.
	sniffed = 4 << 10
	// lookedPast is how much more of a tar is read once the entry was: a later one of the
	// same name is the one unpacking leaves, and only the rest of the archive says whether
	// there is one. A bound of its own beside the archive's, since all else is known by then
	// and a person is waiting.
	lookedPast = 64 << 20
)

// looked is what one pass over an archive found of the name a call gave: the last entry
// that goes by it, or what is in the folder at that path.
type looked struct {
	want   string
	other  string // the name want is a list's drawing of, when it is one
	folder string // want as judge spells the path of a folder
	b      *budget
	sf     plugin.Surface // whom a refusal is written for

	match    match
	entry    entry
	clean    string // the path entry unpacks to
	problems []problem
	body     []byte
	content  *member // a zip's, not read until the whole of its directory was
	same     int     // how many entries go by the name
	after    string  // a later entry spelled another way that unpacks to the same path
	reading  bool    // the entry's own content is what is being read
	spare    int64   // what of the archive's bound lookedPast holds back
	unread   string  // why the rest of the archive was not looked through

	otherHeld bool   // an entry is named other
	near      string // an entry at the path want names, under another spelling
	deeper    string // the first at that path in some folder
	isFolder  bool
	children  []child
	folders   map[string]int // where in children the folder at a path is
}

type child struct {
	entry    entry
	problems []problem
}

// match is how well an entry's name answers the one a call gave.
type match int

const (
	noMatch match = iota
	// drawnMatch is an entry whose name is not UTF-8, called by how a list draws it. No
	// argument of a call can hold such a name, so its drawing is the one address it has: a
	// zip made by an old Windows holds names in the code page it ran in.
	drawnMatch
	exactMatch
)

// matches is how well e goes by the name given. None goes by ".", which is the top of the
// archive: a file of that name, which nothing unpacks, is listed there.
func (l *looked) matches(e entry) match {
	switch {
	case l.want == ".":
	case e.name == l.want:
		return exactMatch
	case l.other != "" && e.name == l.other && !utf8.ValidString(e.name):
		return drawnMatch
	}
	return noMatch
}

func lookFor(ctx context.Context, req plugin.Request, src *source) (*looked, *view.Error) {
	l := &looked{want: cmp.Or(req.String("entry"), "."), b: newBudget(req, src.size), sf: req.Surface(), folders: map[string]int{}}
	if l.want == "." && src.f.container == "" {
		l.want = stem(src.path, src.f) // one file, and nothing to choose
	}
	l.folder = folderOf(l.want)
	if name, ok := plugin.ReadListedName(l.want); ok && name != l.want {
		l.other = name
		if !utf8.ValidString(name) {
			l.folder = folderOf(name)
		}
	}
	l.isFolder = l.folder == "."
	j := newJudge()
	err := src.walk(l.b, func(e entry, content io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if j.count >= req.Int("max-entries") {
			return errTooMany
		}
		clean, problems := j.check(e)
		l.list(e, clean, problems)
		return l.consider(src, e, clean, problems, content)
	})
	found := l.match != noMatch
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return nil, view.Errorf("archive.show.cancelled", "reading %s was interrupted", src.path)
	case l.reading, !found && (!l.isFolder || !stoppedByBound(err)):
		return nil, l.stopped(req, src, err)
	case errors.Is(err, errOverBudget) && l.spare > 0:
		l.unread = "no more than the " + format.Bytes(lookedPast) + " after it was read"
	case errors.Is(err, errOverBudget):
		l.unread = "the archive unpacks to more than " + l.b.why + ", and no more of it was read"
	case errors.Is(err, errTooMany):
		l.unread = "the archive holds more than " + format.CountOf(req.Int("max-entries"), "entry") + " (max-entries), and no more were read"
	default:
		l.unread = err.Error()
	}
	return l, nil
}

func stoppedByBound(err error) bool {
	return errors.Is(err, errOverBudget) || errors.Is(err, errTooMany)
}

// stopped is the refusal for an archive that could not be read as far as the entry, or an
// entry that could not be read.
func (l *looked) stopped(req plugin.Request, src *source, err error) *view.Error {
	why, sf := shortName(l.want)+" was not reached", req.Surface()
	if l.reading {
		why = shortName(l.want) + " is not shown"
	}
	switch {
	case errors.Is(err, errOverBudget):
		return view.Errorf("archive.toobig", "%s: the archive unpacks to more than %s, and no more of it is read", why, l.b.why).
			WithHint("the bounds are the operator's: " + sf.SettingName("max-mib") + " and " + sf.SettingName("max-ratio"))
	case errors.Is(err, errTooMany):
		return view.Errorf("archive.toomany", "%s: the archive holds more than %s, and no more are read", why,
			format.CountOf(req.Int("max-entries"), "entry")).
			WithHint("the bound is the operator's: " + sf.SettingName("max-entries"))
	}
	return view.AsError(src.readErr(err), "archive.read.failed")
}

// list keeps e when it is in the folder the call may be about, or is why there is one: an
// archive need not have an entry for a folder its files are in.
func (l *looked) list(e entry, clean string, problems []problem) {
	switch {
	case clean == "":
		// A name with no place in any folder, which the top of the archive shows with what is
		// wrong with it.
		if l.folder == "." && len(problems) > 0 {
			l.children = append(l.children, child{e, problems})
		}
		return
	case !within(clean, l.folder):
		return
	case clean == l.folder:
		l.isFolder = l.isFolder || e.kind == kindDir
		return
	}
	l.isFolder = true
	start := 0
	if l.folder != "." {
		start = len(l.folder) + 1
	}
	if i := strings.IndexByte(clean[start:], '/'); i >= 0 {
		dir := clean[:start+i]
		if _, known := l.folders[dir]; !known {
			l.folders[dir] = len(l.children)
			l.children = append(l.children, child{entry: entry{name: dir + "/", kind: kindDir}})
		}
		return
	}
	if e.kind == kindDir {
		if at, known := l.folders[clean]; known {
			l.children[at] = child{e, problems}
			return
		}
		l.folders[clean] = len(l.children)
	}
	l.children = append(l.children, child{e, problems})
}

// consider keeps e when it goes by the name, in place of an earlier one that did: the last
// is what unpacking the archive over itself leaves.
//
// A tar's content is read here, since it is gone once the next entry is asked for. A zip's
// is left until the walk is over, so that of a thousand entries with one name one is read.
func (l *looked) consider(src *source, e entry, clean string, problems []problem, content io.Reader) error {
	l.otherHeld = l.otherHeld || (l.other != "" && e.name == l.other)
	m := l.matches(e)
	if e.kind == kindDir && refusedFor(problems) == "" {
		m = noMatch // a folder is what is in it (list)
	}
	if m == noMatch || m < l.match {
		switch {
		case clean == "":
		case l.match != noMatch && clean == l.clean:
			l.after = e.name
		case clean == l.folder && e.kind != kindDir:
			l.near = e.name
		case l.deeper == "" && strings.HasSuffix(clean, "/"+l.folder):
			l.deeper = e.name
		}
		return nil
	}
	if m > l.match {
		l.same = 0
	}
	l.same++
	l.match, l.entry, l.clean, l.problems = m, e, clean, problems
	l.body, l.content, l.after = nil, nil, ""
	if zipped, ok := content.(*member); ok {
		l.content = zipped
		return nil
	}
	l.b.left += l.spare
	if content != nil && l.refusal() == nil {
		l.reading = true
		body, err := begin(content, e.size)
		if err != nil {
			return src.readErr(err)
		}
		l.body, l.reading = body, false
	}
	l.spare = max(l.b.left-lookedPast, 0)
	l.b.left -= l.spare
	return nil
}

// begin is as much of a content as is shown of it, and one byte more to tell whether that
// was all: the whole of a picture, the first MiB of a text, and of anything else enough to
// say that it is neither.
func begin(r io.Reader, size int64) ([]byte, error) {
	var body bytes.Buffer
	upTo := func(n int) error {
		_, err := io.Copy(&body, io.LimitReader(r, int64(n-body.Len())))
		return err
	}
	if err := upTo(sniffed); err != nil {
		return nil, err
	}
	if body.Len() < sniffed {
		return body.Bytes(), nil
	}
	var err error
	if pictured(body.Bytes()) {
		if size <= maxPicture {
			err = upTo(maxPicture + 1)
		}
	} else if _, _, text := asText(body.Bytes(), sniffed-1); text {
		err = upTo(maxShown + 1)
	}
	return body.Bytes(), err
}

// pictured is whether body begins as a picture rta draws. Info reads a header and decodes
// none of the pixels: how many there may be is the host's to bound, which draws them.
func pictured(body []byte) bool {
	_, bad := (view.Image{Data: body}).Info()
	return bad == nil || bad.Code == "core.image.unreadable"
}

// asText is the start of body that is at most limit bytes long, whether that leaves any out,
// and whether it is text.
func asText(body []byte, limit int) (text string, cut, ok bool) {
	head, rest := format.Head(string(body[:min(len(body), limit+1)]), limit)
	return head, rest > 0, format.PlainText([]byte(head))
}

// refusedFor is what is wrong with an entry that unpacking refuses the archive for, less
// that another is at its path, which is a thing to say about the one shown.
func refusedFor(ps []problem) string {
	return texts(slices.DeleteFunc(slices.Clone(ps), func(p problem) bool { return !p.fatal || p.twin }))
}

// refusal is why the entry found is not shown, or nil. A link is, whatever is wrong with
// where it leads: that is all that is shown of one.
func (l *looked) refusal() *view.Error {
	e, name := l.entry, shortName(l.entry.name)
	link := e.kind == kindSymlink || e.kind == kindHardlink
	switch why := refusedFor(l.problems); {
	case l.clean != "" && e.locked:
		return view.Errorf("archive.entry.encrypted", "%s is encrypted, and a zip's own encryption is not opened here", name).
			WithHint("the tool that made the archive opens it with the password").WithInput("entry")
	case l.clean != "" && e.method != "":
		return view.Errorf("archive.entry.method", "%s is compressed %s, which is not read here", name, e.method).
			WithHint("the tool that made the archive unpacks it").WithInput("entry")
	case why != "" && (!link || l.clean == ""):
		return view.Errorf("archive.entry.refused", "%s is not shown: %s", name, why).
			WithHint(l.sf.CapabilityName("archive.unpack") + " refuses the archive for it, and " + l.sf.CapabilityName("archive.list") +
				" says so beside every entry it is true of").
			WithInput("entry")
	}
	return nil
}

func shortName(name string) string { return format.Clip(plugin.ListedName(name), 80) }
