package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func keyField(help string) plugin.Field {
	return plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true, Help: help,
		Live: true, Suggest: suggestKeys("key")}
}

// listLimit is how many objects one listing returns unless somebody asks for
// more.
//
// A bucket is not a directory and does not behave like one: a build-artifact
// bucket holds millions of keys, and `s3 object list` used to walk every one
// of them into a table in memory. Two hundred is a screen or two — enough to
// see the shape of a prefix, which is what a listing is for — and the answer
// says how to continue rather than stopping in silence.
const listLimit = 200

// mostListed is the most one call lists, the bound of its limit.
const mostListed = 10000

func s3ObjectListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "s3.object.list",
		Title:    "Objects",
		Summary:  "List objects in a bucket",
		Keywords: []string{"ls", "files", "keys", "blobs"},
		Examples: []plugin.Example{
			{Title: "every object under a prefix", Inputs: map[string]any{"bucket": "backups", "prefix": "2026/", "recursive": true, "limit": 100}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Grouped by \"/\" like a directory listing unless `recursive` flattens the " +
			"whole prefix.\n\n" +
			"Bounded: a bucket can hold millions of keys, so this returns `limit` of them and " +
			"says what to pass as `after` for the next page. A listing that stopped and did not " +
			"say so reads exactly like a bucket with that little in it.",
		Run: runObjectList,
	}, bucketField("bucket to list"),
		plugin.Field{Name: "prefix", Short: "p", Type: plugin.String, Config: "prefix", Help: "only keys starting with this",
			Live: true, Suggest: suggestKeys("prefix")},
		plugin.Field{Name: "recursive", Short: "r", Type: plugin.Bool, Config: "recursive", Help: "ignore the \"/\" delimiter and list everything under prefix"},
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "object.list.limit", Default: listLimit, Min: 1, Max: mostListed,
			Help: "how many objects to return"},
		plugin.Field{Name: "after", Type: plugin.String,
			Help: "continue from the key the last page ended at"})
}

func runObjectList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(ctx, req, func(ctx context.Context, client *minio.Client) (view.View, error) {
		bucket := req.String("bucket")
		limit := req.Int("limit")
		t := view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}, {Name: "Size", Kind: view.KindBytes}, {Name: "Modified", Kind: view.KindTimestamp}}}
		last, after := "", req.String("after")
		for obj := range listObjects(ctx, client, bucket, minio.ListObjectsOptions{
			Prefix:     req.String("prefix"),
			Recursive:  req.Bool("recursive"),
			StartAfter: after,
			// The one past the limit, below, and the folder a page ended at.
			MaxKeys: min(limit+2, mostPageKeys),
		}) {
			if obj.Err != nil {
				return nil, classify(obj.Err, req)
			}
			// Some servers answer the folder the last page ended at again, since what
			// is under it sorts after its name.
			if obj.Key == after {
				continue
			}
			if len(t.Rows) == limit {
				// One past the limit is what tells a full page from a page that
				// happens to end on the boundary — the difference between "here
				// is the rest" and "there is more" cannot be guessed from a count.
				//
				// The cursor alone is a bare string over MCP, with no input
				// named beside it, so an agent holding it could neither pass
				// it back nor tell it was a continuation. Said where it reads
				// the table, in the words of the surface reading it.
				//
				// A key that is not text, which some servers take, gets neither:
				// as the cursor it would be refused on its way to the host with
				// the whole page, and as `after` on its way back.
				//
				// More says it goes on whatever the key is, for what reads the
				// answer without reading the sentence, and the key that asks for
				// more rows goes by it (view.Table.More).
				t.More = true
				sf := req.Surface()
				hint := "narrow it with " + sf.InputName("prefix")
				if limit < mostListed {
					hint += " or raise " + sf.InputName("limit")
				}
				if utf8.ValidString(last) {
					t.Page = &view.Cursor{Next: last}
					hint = "pass " + sf.InputTo("after", last) + " for the next page, or " + hint
				}
				t.Warnings = append(t.Warnings, view.Error{
					Code:    "s3.object.list.partial",
					Message: fmt.Sprintf("stopped after %s; more keys follow %s", format.CountOf(limit, "object"), quoted(last)),
					Hint:    hint,
				})
				break
			}
			last = obj.Key
			if isMarker(obj) && obj.LastModified.IsZero() {
				// A common prefix of a non-recursive listing, not a real
				// object — shown as a folder, not a zero-byte file nobody
				// wrote. The marker of a folder is one somebody wrote, and has
				// the date.
				t.Add(view.Name(obj.Key), view.Plain(""), view.Plain(""))
				continue
			}
			// Shown as format.Bytes writes a size, not the integer. pkg/format
			// exists because "the first one to show a byte count showed
			// 1392640", and this was it: a size column nobody can read at a
			// glance is a column that gets piped into another tool instead of
			// being looked at. The integer is the cell's value, which is what
			// a program reading it wants instead.
			t.Add(view.Name(obj.Key), view.Bytes(obj.Size),
				view.Time(obj.LastModified.Format("2006-01-02 15:04"), obj.LastModified))
		}
		if verr := ctxErr(ctx, req); verr != nil {
			return nil, verr
		}
		// A Total of the rows sent would say they are all the objects there are.
		if !t.More {
			t.Total = len(t.Rows)
		}
		t.Empty = "no objects in " + plugin.ListedName(bucket)
		if prefix := req.String("prefix"); prefix != "" {
			t.Empty = "no objects under " + quoted(prefix)
		}
		return t, nil
	})
}

func s3ObjectShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "s3.object.show",
		Summary:  "Show one object's metadata — size, type, etag — never its content",
		Keywords: []string{"head", "stat", "info", "headers"},
		Examples: []plugin.Example{
			{Title: "one object's metadata", Inputs: map[string]any{"bucket": "backups", "key": "2026/10/db.sql.gz"}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Actions: []plugin.Action{
			{Key: "v", Label: "reveal", Target: "s3.object.get", Source: plugin.ActionSelf},
		},
		Run: runObjectShow,
	}, bucketField("bucket the object is in"), keyField("object to inspect"))
}

func runObjectShow(ctx context.Context, req plugin.Request) (view.View, error) {
	run := func(ctx context.Context, client *minio.Client) (view.View, error) {
		info, err := client.StatObject(ctx, req.String("bucket"), req.String("key"), minio.StatObjectOptions{})
		if err != nil {
			verr := classify(err, req)
			// A HEAD's answer has no body, and minio-go reads a bare 404 as
			// NoSuchKey: from a server that sends no error code in a header, AWS
			// among them, a bucket that is not there was answered as an object
			// that is not there, naming the key. Which one it is is asked once,
			// on the way out, of the bucket.
			if verr.Code == "s3.object.notfound" {
				if exists, berr := client.BucketExists(ctx, req.String("bucket")); berr == nil && !exists {
					return nil, classify(minio.ErrorResponse{Code: minio.NoSuchBucket, BucketName: req.String("bucket"),
						StatusCode: 404}, req)
				}
			}
			return nil, verr
		}
		pairs := []view.Pair{
			{Key: "size", Value: format.Bytes(info.Size)},
			{Key: "content-type", Value: info.ContentType},
			{Key: "etag", Value: info.ETag},
			{Key: "modified", Value: info.LastModified.UTC().Format("2006-01-02 15:04:05 UTC")},
		}
		// Off the header: minio-go fills StorageClass from a listing alone.
		if class := info.Metadata.Get("X-Amz-Storage-Class"); class != "" {
			pairs = append(pairs, view.Pair{Key: "storage-class", Value: class})
		}
		return view.KeyValue{Pairs: pairs}, nil
	}
	return withClient(ctx, req, onDrawnKey(req, "s3.object.show", false, run))
}

// s3.object.get is Write+NeedsGrant, the same correction kv.get made:
// revealing an object's content is the sensitive act, whatever the HTTP
// verb underneath is called. --out is Local — a person's flag only, since a
// grant authorizes revealing one object's content, not choosing which file
// on this machine it gets written to (kv.get's own reasoning, verbatim).
func s3ObjectGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID: "s3.object.get", Summary: "Download an object's content", Safety: plugin.Write, Idempotent: true,
		Keywords:   []string{"download", "cat", "fetch", "file"},
		NeedsGrant: true, Scope: "key",
		Description: "An object that is text comes back as it is, up to 1 MiB — a larger one is refused " +
			"rather than cut short. A PNG, a JPEG or a GIF is a picture, up to 32 MiB, whatever its key " +
			"ends in: drawn where a screen can, and the file itself in a pipe. Anything else comes back " +
			"as a hex dump of its first 256 bytes.\n\n" +
			boundBucketNote,
		Agent: "A text object comes back as it is, up to 1 MiB (a larger one is refused, not cut short); a " +
			"picture as its format and size, which the person sees drawn and you do not; any other " +
			"binary one as a hex dump of its first 256 bytes. Needs a grant naming the key. " +
			boundBucketAgentNote,
		Run: runObjectGet,
	}, boundBucketField("bucket the object is in"), keyField("object to reveal"),
		plugin.Field{Name: "out", Type: plugin.Path, Local: true,
			Help: "write the byte-exact content to this file (0600) instead of printing it: refused if it exists, " +
				"and a download that fails partway removes what it wrote. A person's input only — a grant " +
				"authorizes revealing the content, not choosing where on this machine it lands"})
}

// maxInline mirrors http's maxBody: enough for anything worth printing to a
// terminal or handing to an agent, not a general-purpose download path —
// --out exists for the rest, and streams rather than buffering.
const maxInline = 1 << 20 // 1 MiB

// maxPicture is how large a picture may be to be shown, which takes the whole of it. A
// photograph is a few of these, and what decodes it has a bound of its own on how many
// pixels there are. --out is for the rest, as it is for a text.
const maxPicture = 32 << 20

// maxDumped mirrors http.get's bound on a body that is not text: a binary
// object is identified by its first bytes — PDF, gzip and a DER certificate
// all announce themselves in the first line — and --out is where the rest is
// read, so the dump is sixteen lines rather than a mebibyte of hex.
const maxDumped = 256

func runObjectGet(ctx context.Context, req plugin.Request) (view.View, error) {
	run := func(ctx context.Context, client *minio.Client) (view.View, error) {
		bucket, key := req.String("bucket"), req.String("key")
		// GetObject is lazy: it validates the names and returns, and the
		// HTTP request does not happen until the first Read. So the error
		// that actually says "no such key" arrives from io.Copy/io.ReadAll
		// below, not from here — both of those go through classify for
		// exactly that reason, and wrapping them in a local code instead
		// would turn every real S3 error on this path into "reading
		// bucket/key: ...".
		obj, err := client.GetObject(ctx, bucket, key, minio.GetObjectOptions{})
		if err != nil {
			return nil, classify(err, req)
		}
		defer func() { _ = obj.Close() }()

		if out := req.String("out"); out != "" {
			if req.DryRun {
				return view.Text{Body: "would write " + address(bucket, key) + " to " + out}, nil
			}
			// O_EXCL, like pg.dump, vault.snapshot and s3.bucket.download:
			// this is the only path in the tree that used to open a
			// caller-named file O_TRUNC *before* the first byte arrived, so a
			// download that failed halfway — or a --dry-run, which never
			// reached the copy at all — left the operator with the empty
			// remains of whatever they pointed it at. Refusing an existing
			// destination is the same answer the rest of the family gives.
			f, ferr := os.OpenFile(plugin.ExpandHome(out), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if errors.Is(ferr, fs.ErrExist) {
				return nil, view.Errorf("s3.object.exists", "%s already exists", out).
					WithHint("this never overwrites — remove it, or name a path that does not exist yet").WithInput("out")
			}
			if ferr != nil {
				return nil, view.Errorf("s3.object.out", "opening %s: %v", out, ferr).WithInput("out")
			}
			// Closed here and not deferred, the same three lines
			// s3.bucket.download's fetchOne already runs. A Close that fails
			// after a clean Copy is the truncated file this whole branch is
			// built to avoid — the last buffered bytes never reached the
			// disk, which is what a full filesystem or a network mount
			// reports at exactly this moment — and a deferred close throws
			// that answer away after the success message is already written.
			n, cerr := io.Copy(f, obj)
			closeErr := f.Close()
			if cerr != nil || closeErr != nil {
				// The file did not exist before this call, so removing it
				// leaves the operator where they started rather than with a
				// truncated object under a name that says it is whole —
				// s3.bucket.download's rule, one object at a time.
				_ = os.Remove(plugin.ExpandHome(out))
			}
			if cerr != nil {
				return nil, classify(cerr, req)
			}
			if closeErr != nil {
				return nil, view.Errorf("s3.object.write", "finishing %s: %v", out, closeErr).WithInput("out")
			}
			return view.Text{Body: "wrote " + format.Bytes(n) + " to " + out}, nil
		}

		body, err := io.ReadAll(io.LimitReader(obj, maxInline+1))
		if err != nil {
			return nil, classify(err, req)
		}
		tooLarge := func(bound int64) *view.Error {
			return view.Errorf("s3.object.toolarge", "%s is larger than %s", address(bucket, key), format.Bytes(bound)).
				WithHint(outHint(req, bucket, key))
		}
		var notDrawn []view.Error
		if beginsAsPicture(body) {
			if body, err = io.ReadAll(io.LimitReader(io.MultiReader(bytes.NewReader(body), obj), maxPicture+1)); err != nil {
				return nil, classify(err, req)
			}
			if len(body) > maxPicture {
				return nil, tooLarge(maxPicture)
			}
			picture := view.Image{Data: body, Alt: address(bucket, key)}
			_, unreadable := picture.Info()
			if unreadable == nil {
				return picture, nil
			}
			notDrawn = append(notDrawn, *unreadable)
		} else if len(body) > maxInline {
			return nil, tooLarge(maxInline)
		}
		// An object is somebody else's bytes, and every renderer strips
		// control characters on the way to a terminal, so an image or an
		// archive printed as it came read as a few stray letters, and to an
		// agent as the same letters with nothing saying anything was lost.
		if !format.PlainText(body) {
			return view.Text{Body: format.Dump(body, maxDumped), Warnings: notDrawn}, nil
		}
		return view.TextOf(key, string(body)), nil
	}
	return withClient(ctx, req, onDrawnKey(req, "s3.object.get", true, run))
}

// beginsAsPicture is whether bytes start as a picture rta draws, which is all that is
// asked of the first of them: whether the rest is one is for Info, of the whole.
func beginsAsPicture(beginning []byte) bool {
	_, bad := view.Image{Data: beginning}.Info()
	return bad == nil || bad.Code == "core.image.unreadable"
}

// s3.object.set is Write+NeedsGrant, the same overwrite risk kv.set is
// gated for: setting a key that already exists replaces the object and
// nothing keeps the old one. --file is Local for the mirror-image reason
// kv.set's own --file is: it names a path on *this* machine, and a grant to
// write one key does not say which of the host's files may be read into
// it — without that, "upload the build artifact" would be reachable as
// "upload ~/.aws/credentials", the agent picking the path and this
// capability's own success message confirming what it found.
func s3ObjectSetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID: "s3.object.set", Summary: "Upload (or overwrite) an object", Safety: plugin.Write, Idempotent: true,
		Keywords:   []string{"upload", "put", "write", "create", "file"},
		NeedsGrant: true, Scope: "key",
		Description: "The content is the value given, or a file's; PutObject handles " +
			"large files with multipart upload internally, so there is no separate multipart " +
			"capability to reach for. " + quotedKeyNote + "\n\n" + boundBucketNote,
		Agent: "The content is the `value` given. Replaces an object that already exists and nothing keeps " +
			"the old one. Needs a grant naming the key. " + boundBucketAgentNote,
		Run: runObjectSet,
	}, boundBucketField("bucket to write to"), keyField("object to set"),
		plugin.Field{Name: "value", Type: plugin.Text, Positional: true, Help: "content to upload"},
		plugin.Field{Name: "file", Type: plugin.Path, Local: true, Help: "upload this file's content instead"},
		plugin.Field{Name: "content-type", Type: plugin.String, Suggest: suggestContentTypes,
			Help: "MIME type; text/plain for a value, and the file's extension's type for a file, if omitted"},
		plugin.Field{Name: "storage-class", Type: plugin.String, Config: "storage-class", Suggest: suggestStorageClasses,
			Help: "e.g. STANDARD, STANDARD_IA, GLACIER — left to the server's default if omitted"})
}

// noValueHint names where s3.object.set takes its content from. file is
// Local, so over MCP it is no input at all: an agent is pointed at the value
// alone rather than at an argument its tool does not have.
func noValueHint(sf plugin.Surface) string {
	if sf == plugin.SurfaceMCP {
		return "give " + sf.ArgumentName("value")
	}
	return "give " + sf.ArgumentName("value") + ", or " + sf.InputName("file") + " to upload from disk"
}

func runObjectSet(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := quotedKey(req, "key"); verr != nil {
		return nil, verr
	}
	return withClient(ctx, req, func(ctx context.Context, client *minio.Client) (view.View, error) {
		bucket, key := req.String("bucket"), req.String("key")

		var body io.Reader
		var size int64 = -1
		contentType := req.String("content-type")
		if path := req.String("file"); path != "" {
			if namesStandardInput(path) {
				return nil, stdinRefusal(req, path)
			}
			f, err := os.Open(plugin.ExpandHome(path))
			if err != nil {
				return nil, view.Errorf("s3.file.unreadable", "reading %s: %v", path, err).WithInput(plugin.PathInput("file", err))
			}
			defer func() { _ = f.Close() }()
			info, err := f.Stat()
			if err != nil {
				return nil, view.Errorf("s3.file.unreadable", "reading %s: %v", path, err).WithInput(plugin.PathInput("file", err))
			}
			// A directory opens, and states a size of a few dozen bytes, so it
			// went up as a file of that length and failed on its first read,
			// reported as a connection failure once minio-go had sent the PUT
			// ten times.
			if info.IsDir() {
				return nil, view.Errorf("s3.file.directory", "%s is a directory", path).
					WithHint(req.Surface().CapabilityName("s3.bucket.upload") +
						" uploads the files under a directory, an object each").WithInput("file")
			}
			body = f
			// Anything else that is not a regular file is a stream, and its
			// size is left unknown: stream.go says how one is sent, and why
			// the size a stat states for it is no size at all.
			if info.Mode().IsRegular() {
				size = info.Size()
			}
			// The declaration promises the type is "guessed from --file's
			// extension if omitted" and nothing was doing the guessing:
			// minio's own default is a flat application/octet-stream, so
			// every uploaded .json, .html and .png was typed as bytes while
			// the help said otherwise. The dry-run preview below prints the
			// type, which is what made the gap visible.
			if contentType == "" {
				contentType = mime.TypeByExtension(filepath.Ext(path))
			}
		} else {
			value := req.String("value")
			if value == "" {
				return nil, view.Errorf("s3.set.novalue", "no content given").
					WithHint(noValueHint(req.Surface()))
			}
			body = strings.NewReader(value)
			size = int64(len(value))
			if contentType == "" {
				contentType = "text/plain; charset=utf-8"
			}
		}

		// After the content is resolved, so the preview reports the upload
		// that would actually happen — an unreadable --file or a missing
		// value is a refusal here exactly as it is on the real call.
		if req.DryRun {
			typed := contentType
			if typed == "" {
				typed = "application/octet-stream (the server's default)"
			}
			// size is minio's -1, "unknown, stream it", when --file names a
			// stream, which a preview does not read. Clamped, it read "0 B":
			// an empty object predicted for a pipe about to carry a dump.
			sized := "size unknown until it is read"
			if size >= 0 {
				sized = format.Bytes(size)
			}
			return view.Text{Body: fmt.Sprintf("would set %s (%s, %s)", address(bucket, key), sized, typed)}, nil
		}
		opts := minio.PutObjectOptions{
			ContentType:  contentType,
			StorageClass: req.String("storage-class"),
		}
		// After the dry-run branch on purpose: reading a stream consumes
		// it, and a preview has to leave the pipe as it found it.
		if size < 0 {
			var err error
			if body, size, err = streamed(body); err != nil {
				return nil, view.Errorf("s3.file.unreadable", "reading %s: %v", req.String("file"), err)
			}
			opts.PartSize = streamPartSize
		}
		info, err := client.PutObject(ctx, bucket, key, body, size, opts)
		if err != nil {
			return nil, uploadFailure(err, body, req)
		}
		return view.Text{Body: "set " + address(bucket, key) + " (" + format.Bytes(info.Size) + ")"}, nil
	})
}

func s3ObjectRemoveCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID: "s3.object.rm", Summary: "Delete an object", Safety: plugin.Destructive,
		Keywords: []string{"remove", "unlink", "purge"},
		// Destructive already forces the gate without NeedsGrant, but the gate
		// still needs to know which record it is gating: scopes() derives that
		// from the named field, and with no Scope it derives "". A grant
		// written as `grant allow s3.object.rm somekey` then matches nothing,
		// so the only grant that ever worked here was the capability-wide one
		// — every object in every bucket. The single irreversible call in this
		// plugin was the single one that could not be narrowed.
		Scope: "key",
		Description: "No history, no backup, no undo. S3's DELETE is " +
			"idempotent: removing a key that is already gone is not an error, and the answer says " +
			"nothing was removed. A dry run does not look first: to that look a missing bucket and " +
			"a missing key are one answer, and only the removal tells them apart.\n\n" + boundBucketNote,
		Agent: "No history, no backup, no undo. Removing a key that is already gone is not an error: the " +
			"answer says nothing was removed. Needs a grant naming the key. " + boundBucketAgentNote,
		Run: runObjectRemove,
	}, boundBucketField("bucket the object is in"), keyField("object to delete"))
}

func runObjectRemove(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(ctx, req, func(ctx context.Context, client *minio.Client) (view.View, error) {
		bucket, key := req.String("bucket"), req.String("key")
		if req.DryRun {
			return view.Text{Body: "would remove " + address(bucket, key)}, nil
		}
		// S3 answers the removal of a key nobody holds as it answers any other,
		// so "removed" was all a caller heard about a key that was never there:
		// a typo, or an agent passing on a list's quoted drawing of a name
		// instead of the name, told the object was gone while it stayed. The
		// look first is only for the answer. A 404 to it is NoSuchKey even when
		// the bucket is what is missing — a HEAD has no body to say which — so
		// the removal is still sent, and its NoSuchBucket is the refusal it
		// always was; and any other failure of the look (a credential holding
		// s3:DeleteObject without s3:GetObject is refused it) leaves the answer
		// as it was before anything looked.
		_, lookErr := client.StatObject(ctx, bucket, key, minio.StatObjectOptions{})
		absent := minio.ToErrorResponse(lookErr).Code == minio.NoSuchKey
		if err := client.RemoveObject(ctx, bucket, key, minio.RemoveObjectOptions{}); err != nil {
			return nil, classify(err, req)
		}
		if absent {
			body := "no object at " + address(bucket, key) + ": nothing removed"
			if hint := keyDrawing(ctx, client, req, bucket, "s3.object.rm", true).Hint(key); hint != "" {
				body += "; " + hint
			}
			return view.Text{Body: body}, nil
		}
		return view.Text{Body: "removed " + address(bucket, key)}, nil
	})
}

// suggestStorageClasses and suggestContentTypes turn two Help strings into
// something a surface can use.
//
// Both are Suggest rather than Options, and that distinction is the whole
// point: S3-compatible servers are not one server. MinIO, R2 and Ceph accept
// classes AWS never defined, and a closed set would refuse a value the
// operator's own storage understands. This offers the answers that are almost
// always right and takes nothing away.
//
// Static, so no connection is opened and nothing is enumerated on a keystroke.
func suggestStorageClasses(context.Context, plugin.Request) []string {
	return []string{
		"STANDARD\tthe default — immediate access",
		"STANDARD_IA\tinfrequent access, cheaper to store and dearer to read",
		"ONEZONE_IA\tinfrequent access in one availability zone",
		"INTELLIGENT_TIERING\tmoved between tiers by access pattern",
		"GLACIER_IR\tarchive with immediate retrieval",
		"GLACIER\tarchive, retrieved in minutes to hours",
		"DEEP_ARCHIVE\tcheapest archive, retrieved in hours",
		"REDUCED_REDUNDANCY\tlegacy, kept for older buckets",
	}
}

func suggestContentTypes(context.Context, plugin.Request) []string {
	return []string{
		"application/json\t",
		"application/octet-stream\tunknown bytes — what a server assumes",
		"application/pdf\t",
		"application/zip\t",
		"image/jpeg\t",
		"image/png\t",
		"image/svg+xml\t",
		"text/csv; charset=utf-8\t",
		"text/html; charset=utf-8\t",
		"text/plain; charset=utf-8\twhat this capability assumes for text",
	}
}
