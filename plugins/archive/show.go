package main

import (
	"bytes"
	"cmp"
	"context"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// maxShown, maxPicture, maxDumped and maxListed are what the built-in fs.show holds a
	// file on the disk to, for the reasons it gives.
	maxShown   = 1 << 20
	maxPicture = 64 << 20
	maxDumped  = 256
	maxListed  = 2000
)

func showCapability() plugin.Capability {
	return plugin.Capability{
		ID:       "archive.show",
		Title:    "Entry",
		Summary:  "Show one entry of an archive as what it is, with nothing unpacked",
		Keywords: []string{"view", "preview", "read", "open", "cat", "picture", "image"},
		Examples: []plugin.Example{
			{Title: "read a file of an archive", Inputs: map[string]any{"file": "~/Downloads/release.tar.gz", "entry": "README.md"}},
			{Title: "what is at the top of it", Inputs: map[string]any{"file": "~/Downloads/release.tar.gz"}},
		},
		Description: "A text is drawn in the colours of the language its name says it is in, and markdown is laid " +
			"out. A PNG, a JPEG or a GIF is a picture, and in a pipe the file. A folder is listed, one level of " +
			"it, and a link says where it points and never what is there. Anything else is described: what it " +
			"is by how it begins, its size and its first bytes. An archive in the archive is described too, and " +
			"not opened. Of one compressed file, a `.gz` and its kind, that file is what is shown.\n\n" +
			"Nothing is written. What `archive.unpack` would refuse is refused here: a path that climbs out of " +
			"the folder or is absolute, a device, an entry that is encrypted or not what its header says. No " +
			"more than the first MiB of a text is read.\n\n" +
			"Of two entries with one name the last is shown, the one unpacking would leave, and the answer says " +
			"there are two. A tar has to be read from its start to know: what comes before the entry is " +
			"decompressed against the operator's bounds, and no more than 64 MiB of what comes after it, which " +
			"the answer says when there is more.",
		Safety:     plugin.Read,
		Idempotent: true,
		// As the built-in fs.show, and for its reason: the client an agent runs in reads files
		// with tools of its own, which answer to that client's rules about which, and those go
		// by a file's path. A .env in a zip is a .env, and named here it is an argument of a
		// call about a zip, which no such rule looks at.
		//
		// So an agent that needs a file of an archive has archive.unpack, behind a grant naming
		// the folder: the file is then on the disk under its own name, where the client's rules
		// see it. A grant for this one could name the archive, and never the entry a person
		// would want left out.
		HumanOnly: true,
		Actions: []plugin.Action{
			opensEntry(),
			{Key: "u", Label: "unpack", Target: "archive.unpack", Source: plugin.ActionSelf},
		},
		Inputs: append([]plugin.Field{
			{Name: "file", Type: plugin.Path, Positional: true, Required: true, Help: "the archive"},
			{Name: "entry", Type: plugin.String, Positional: true, Default: ".", Suggest: suggestNames(false),
				Help: "the entry, by the name archive.list gives it; `.` is the top of the archive"},
		}, append(limitFields(), openFields()...)...),
		Run: runShow,
	}
}

// opensEntry is enter on a row that lists an entry, the archive read off the row as well
// (fileColumn).
func opensEntry() plugin.Action {
	return plugin.Action{Key: "enter", Label: "show", Target: "archive.show", Source: plugin.ActionRow,
		Seed: map[string]string{"entry": "Name"}, Bare: true}
}

// fileColumn is the archive a row is an entry of, held by every row for the key that opens
// one: the first thing a target takes by its place is read from the row, and never from what
// the page was asked about, so a row without it would open nothing.
//
// Held and not drawn, since it is the path the page was asked for, the same on each, and the
// width is the names'. On the TUI alone, where there are keys: anywhere else a value is
// encoded, and an agent would pay for one path once for each row.
func fileColumn(req plugin.Request, src *source) ([]view.Column, []view.Cell) {
	if req.Surface() != plugin.SurfaceTUI {
		return nil, nil
	}
	return []view.Column{{Name: "File", Kind: view.KindName}}, []view.Cell{{Value: src.path}}
}

func runShow(ctx context.Context, req plugin.Request) (view.View, error) {
	// The handler's half of HumanOnly, before the archive is opened: a plugin's binary
	// travels to whichever rta is installed, and one older than 0.11.0 does not read the
	// declaration.
	if req.Surface() == plugin.SurfaceMCP {
		return nil, view.Refusef("archive.show.human", "archive.show can only be run by a person at a terminal").
			WithHint(req.Surface().CapabilityName("archive.unpack") + " puts the files of an archive in a folder, " +
				"with a grant naming it, where your own tools read them")
	}
	src, verr := openSource(req, "file")
	if verr != nil {
		return nil, verr
	}
	defer src.Close()
	l, verr := lookFor(ctx, req, src)
	if verr != nil {
		return nil, verr
	}
	drawing := l.drawing(req, src)
	v, verr := l.show(ctx, req, src)
	if verr != nil {
		return nil, drawing.Answer(verr, req)
	}
	return drawing.Reply(view.WithWarnings(v, append(slices.Clone(view.WarningsOf(v)), l.warnings(req)...)), nil, req)
}

func (l *looked) show(ctx context.Context, req plugin.Request, src *source) (view.View, *view.Error) {
	switch {
	case l.match == noMatch && l.isFolder:
		return l.showFolder(req, src), nil
	case l.match == noMatch:
		return nil, l.notFound(req, src)
	}
	if verr := l.refusal(); verr != nil {
		return nil, verr
	}
	if l.entry.kind != kindFile {
		return l.showLink(), nil
	}
	if l.content != nil {
		defer l.content.Close()
		l.reading = true
		body, err := begin(l.content, l.entry.size)
		if err != nil {
			return nil, l.stopped(req, src, err)
		}
		l.body = body
	}
	if text, cut, ok := asText(l.body, maxShown); ok {
		return l.showText(req, src, text, cut), nil
	}
	if !pictured(l.body) {
		return l.showBytes(ctx, req, src), nil
	}
	picture := view.Image{Data: l.body, Alt: shortName(l.entry.name) + " in " + src.path}
	_, notDrawn := picture.Info()
	if l.entry.size > maxPicture || len(l.body) > maxPicture {
		notDrawn = view.Errorf("archive.show.picture", "the picture is not drawn: it is larger than %s", format.Bytes(maxPicture)).
			WithHint(unpacks(req, src) + " unpacks the archive, for a program made for pictures")
	}
	if notDrawn != nil {
		return view.WithWarnings(l.showBytes(ctx, req, src), []view.Error{*notDrawn}), nil
	}
	return picture, nil
}

func (l *looked) notFound(req plugin.Request, src *source) *view.Error {
	verr := view.Errorf("archive.entry.notfound", "%s holds no entry named %s", filepath.Base(src.path), shortName(l.want)).WithInput("entry")
	// Of a name that a call can hold, and no longer than one a list hands on.
	switch {
	// By its path, which is how a person types a name the archive spells ./docs/a.txt.
	case view.ValueOK(view.KindName, l.near):
		return verr.WithHint("`" + shows(req, src, l.near) + "` is how the archive spells it")
	// Most archives hold one folder, and all else in it.
	case view.ValueOK(view.KindName, l.deeper):
		return verr.WithHint("`" + shows(req, src, l.deeper) + "` is one of that name, in a folder")
	}
	return verr.WithHint("`" + req.Surface().Call("archive.list", plugin.Arg{Name: "file", Value: src.path, Positional: true}) +
		"` names every entry it holds")
}

// drawing answers a name that is a list's drawing of another. One that is not UTF-8 was
// found by its drawing already (drawnMatch), and no call could name it otherwise.
func (l *looked) drawing(req plugin.Request, src *source) plugin.Drawing {
	return plugin.Drawing{
		Code: "archive.entry.notfound", Input: "entry", What: "entry",
		Exists: func(name string) bool { return l.otherHeld && name == l.other && utf8.ValidString(name) },
		Retry:  func(name string) string { return shows(req, src, name) },
	}
}

func shows(req plugin.Request, src *source, name string) string {
	return req.Surface().Call("archive.show", plugin.Arg{Name: "file", Value: src.path, Positional: true},
		plugin.Arg{Name: "entry", Value: name, Positional: true})
}

func unpacks(req plugin.Request, src *source) string {
	return "`" + req.Surface().Call("archive.unpack", plugin.Arg{Name: "file", Value: src.path, Positional: true},
		plugin.Arg{Name: "into", Value: plugin.Placeholder("folder")}) + "`"
}

// warnings is what a person should know of the one shown, or of the listing of a folder,
// from the rest of the archive.
func (l *looked) warnings(req plugin.Request) []view.Error {
	if l.match == noMatch {
		if l.unread == "" {
			return nil
		}
		return []view.Error{{Code: "archive.show.partial", Message: l.unread + ": what else is in the folder is not listed"}}
	}
	var out []view.Error
	unpack := req.Surface().CapabilityName("archive.unpack")
	twice := ""
	switch {
	case l.after != "":
		twice = shortName(l.after) + " comes later and unpacks to the same path, so that one is what unpacking would leave"
	case l.same > 1:
		twice = "the archive holds " + format.CountOf(l.same, "entry") + " of this name: this is the last, the one unpacking would leave"
	case slices.ContainsFunc(l.problems, func(p problem) bool { return p.twin }):
		twice = "an entry before this one unpacks to the same path: this is the one unpacking would leave"
	}
	if twice != "" {
		out = append(out, view.Error{Code: "archive.show.twice", Advisory: true, Message: twice, Hint: unpack + " refuses the archive for it"})
	}
	if why := refusedFor(l.problems); why != "" {
		out = append(out, view.Error{Code: "archive.show.refused", Advisory: true, Message: unpack + " refuses the archive for this entry: " + why})
	}
	if l.unread != "" {
		out = append(out, view.Error{Code: "archive.show.unread", Advisory: true,
			Message: l.unread + ": a later entry of this name, if there is one, is what unpacking would leave"})
	}
	return out
}

func (l *looked) showText(req plugin.Request, src *source, body string, cut bool) view.Text {
	if cut {
		// Whole lines, unless there is one line and no end to it.
		if end := strings.LastIndexByte(body, '\n'); end >= 0 {
			body = body[:end+1]
		}
	}
	text := view.TextOf(path.Base(l.entry.name), body)
	text.Empty = shortName(l.entry.name) + " is empty."
	if cut {
		of := ""
		if l.entry.size > int64(len(body)) {
			of = " of " + format.Bytes(l.entry.size)
		}
		text.Warnings = []view.Error{{Code: "archive.show.cut", Message: "only the first " + format.Bytes(int64(len(body))) + of + " is shown",
			Hint: unpacks(req, src) + " unpacks the archive, to read the rest"}}
	}
	return text
}

func (l *looked) showLink() view.KeyValue {
	pairs := []view.Pair{
		{Key: "entry", Value: plugin.ListedName(l.entry.name), Status: view.StatusPlain},
		{Key: "kind", Value: l.entry.kind.String()},
	}
	if l.entry.link != "" {
		pairs = append(pairs, view.Pair{Key: "points to", Value: format.Clip(plugin.ListedName(l.entry.link), 4096), Status: view.StatusPlain})
	}
	return view.KeyValue{Pairs: append(pairs, l.changed()...)}
}

// changed is when the entry was, for one that says.
func (l *looked) changed() []view.Pair {
	if when := whenCell(l.entry.mtime).Text; when != "" {
		return []view.Pair{{Key: "modified", Value: when}}
	}
	return nil
}

func (l *looked) showBytes(ctx context.Context, req plugin.Request, src *source) view.View {
	e := l.entry
	pairs := []view.Pair{
		{Key: "entry", Value: plugin.ListedName(e.name), Status: view.StatusPlain},
		{Key: "kind", Value: kindOf(l.body)},
	}
	switch {
	case e.size >= 0:
		pairs = append(pairs, view.Pair{Key: "size", Value: format.Bytes(e.size)})
	case len(l.body) < sniffed:
		pairs = append(pairs, view.Pair{Key: "size", Value: format.Bytes(int64(len(l.body)))})
	}
	pairs = append(pairs, l.changed()...)
	pairs = append(pairs, view.Pair{Key: "permissions", Value: e.mode.Perm().String()})
	p := plugin.NewPage(ctx, req)
	p.PutAs("summary", "summary", view.KeyValue{Pairs: pairs})
	// Without the line a dump opens with, which counts the bytes it was handed: that is what
	// was read of the entry, and its size is above.
	_, lines, _ := strings.Cut(format.Dump(l.body[:min(len(l.body), maxDumped)], maxDumped), "\n")
	p.PutAs("beginning", "first bytes", view.Text{Body: lines})
	if _, none := detect("entry", e.name); none == nil {
		p.Warn(&view.Error{Code: "archive.show.inner", Advisory: true, Message: "an archive in the archive, which is not opened here",
			Hint: unpacks(req, src) + " unpacks this one, and " + req.Surface().CapabilityName("archive.list") + " reads the one it held"})
	}
	return p.View()
}

// showFolder is what is in a folder, one level of it, the folders in it first.
func (l *looked) showFolder(req plugin.Request, src *source) view.Table {
	fileCol, fileCell := fileColumn(req, src)
	t := view.Table{
		Columns: append([]view.Column{{Name: "Name", Kind: view.KindName}, col("Kind"), {Name: "Size", Kind: view.KindBytes},
			{Name: "Modified", Kind: view.KindTimestamp, Priority: 1}, {Name: "Problem", Kind: view.KindStatus}}, fileCol...),
		Total: len(l.children),
		Empty: plugin.ListedName(l.folder+"/") + " is empty.",
	}
	if l.folder == "." {
		t.Empty = "no entries"
	}
	files := func(c child) int {
		if c.entry.kind == kindDir {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(l.children, func(a, b child) int {
		return cmp.Or(cmp.Compare(files(a), files(b)), cmp.Compare(a.entry.name, b.entry.name))
	})
	// Where the rest of the archive was not read, the folder may hold more than
	// was found, and a total of the rows would say it does not.
	if l.unread != "" && len(l.children) <= maxListed {
		t.Total = 0
	}
	for _, c := range l.children[:min(len(l.children), maxListed)] {
		size := c.entry.size
		if c.entry.kind != kindFile {
			size = -1
		}
		t.Add(append([]view.Cell{nameCell(c.entry), view.Plain(c.entry.kind.String()), sizeCell(size), whenCell(c.entry.mtime),
			problemCell(c.problems)}, fileCell...)...)
	}
	return t
}

// kinds names what a content is by the bytes it begins with, in the words of the built-in
// fs.show.
var kinds = []struct {
	at    int
	magic string
	name  string
}{
	{0, "\x89PNG\r\n\x1a\n", "a PNG picture"},
	{0, "\xff\xd8\xff", "a JPEG picture"},
	{0, "GIF8", "a GIF picture"},
	{8, "WEBP", "a WebP picture"},
	{0, "%PDF-", "a PDF document"},
	{0, "PK\x03\x04", "a ZIP archive, or a document kept as one"},
	{257, "ustar", "a tar archive"},
	{0, "\x1f\x8b", "data compressed with gzip"},
	{0, "\x28\xb5\x2f\xfd", "data compressed with zstd"},
	{0, "\xfd7zXZ\x00", "data compressed with xz"},
	{0, "BZh", "data compressed with bzip2"},
	{0, "\x7fELF", "a Linux program"},
	{0, "\xcf\xfa\xed\xfe", "a macOS program"},
	{0, "\xca\xfe\xba\xbe", "a macOS program for several processors, or a Java class"},
	{0, "\x00asm", "a WebAssembly module"},
	{0, "SQLite format 3\x00", "a SQLite database"},
	{4, "ftyp", "a video or a picture in an MP4 container"},
	{0, "ID3", "an MP3 recording"},
}

func kindOf(body []byte) string {
	for _, k := range kinds {
		if len(body) >= k.at && bytes.HasPrefix(body[k.at:], []byte(k.magic)) {
			return k.name
		}
	}
	return "binary data"
}
