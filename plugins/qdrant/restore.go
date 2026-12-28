package main

import (
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The other half of qdrant.dump — the file back into a collection.
//
// **It refuses MCP for the dump's reason run in reverse.** The dump refuses
// because everything would leave; a restore is everything arriving —
// whatever the file says becomes the collection, wholesale. Neither
// direction has a blast radius a grant could name, so both belong to the
// person at the keyboard. Destructive besides, because that is what it is:
// Qdrant's snapshot recovery replaces the collection rather than merging
// into it, so unlike the dump this one gets the --yes gate a person should
// have to type through.
//
// **A collection already holding points is refused unless --replace says
// that is the point** — the dump's O_EXCL pointing the other way. The dump
// never writes over an existing file; the restore never lands on a
// collection somebody's search is running against, silently. An existing
// but empty collection passes: recovery replaces its config along with its
// contents, and there is nothing in it to lose.
//
// **priority=snapshot is always sent, and it is the one flag that decides
// what "restore" means.** On a distributed deployment, recovery without it
// prefers the data the replicas already hold — the restore that reports
// success and restores nothing, which is the worst answer a backup tool can
// give. The snapshot is the authority here by definition: a person chose a
// file and asked for it back.
//
// The file's only validation is that it exists and is not empty. The server
// is the sole reader of its own snapshot format and rejects a corrupt one
// with an error classifyStatus hands through — unlike pg.restore, there is
// no wrong-tool failure mode to head off, because there is only one tool.

func restoreCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:        "qdrant.restore",
		HumanOnly: true,
		Summary:   "Restore a qdrant.dump snapshot into a collection, for a person at a terminal",
		Keywords:  []string{"import", "recover", "load"},
		// Destructive, because that is what it is: recovery replaces the
		// collection wholesale. The class buys the --yes gate a person
		// should have to type through.
		Safety:     plugin.Destructive,
		Idempotent: false,
		Description: "The other half of qdrant.dump — the file back into a collection. **Refuses " +
			"MCP outright** for the dump's reason run in reverse: the dump refuses because " +
			"everything would leave, and a restore is everything arriving, becoming the " +
			"collection wholesale. Neither direction has a blast radius a grant could name, " +
			"so both belong to the person at the keyboard.\n\n" +
			"**A collection already holding points is refused unless `replace` says that is " +
			"the point**, which is the dump's no-overwrite rule pointing the other way. The " +
			"collection named here does not have to be the one the snapshot came from — " +
			"restoring into a fresh name is how you inspect a backup without touching the " +
			"original.\n\n" +
			"Recovery is the server's own: the snapshot carries the collection's config and " +
			"indexes, and priority=snapshot makes the file the authority — without it a " +
			"distributed deployment prefers what its replicas already hold, which is a " +
			"restore that reports success and restores nothing. The receipt reports what the " +
			"collection holds afterwards, read back rather than assumed.",
		Run: runRestore,
	}, collectionField("collection to restore into (created if missing)"),
		plugin.Field{Name: "file", Type: plugin.Path, Local: true, Positional: true,
			Required: true,
			Help:     "the snapshot to restore — what qdrant.dump wrote"},
		plugin.Field{Name: "replace", Type: plugin.Bool,
			Help: "hand a collection that already holds points over to the snapshot"})
}

func runRestore(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := humanOnly(req, "qdrant.restore",
		"a restore makes a file the whole collection — a blast radius no grant could "+
			"name, in the direction that overwrites. The snapshot this file came from was "+
			"made by a person at a terminal, and it goes back the same way"); verr != nil {
		return nil, verr
	}
	collection := req.String("collection")
	if verr := notAStep(collection); verr != nil {
		return nil, verr.WithInput("collection")
	}

	path, err := plugin.AbsPath(strings.TrimSpace(req.String("file")))
	if err != nil {
		return nil, view.Errorf("qdrant.restore.path", "resolving the snapshot path: %v", err)
	}
	if verr := checkSnapshotFile(req.Surface(), path); verr != nil {
		return nil, verr
	}

	if req.DryRun {
		// As the dump's dry run does: the settings are read and checked, so what it
		// says would be sent there is what would be.
		if _, verr := httpClient(ctx, req); verr != nil {
			return nil, verr
		}
		return view.Text{Body: fmt.Sprintf(
			"would upload %s to %s, recovering collection %q from it (priority=snapshot)",
			path, req.Reached(endpoint(req)), collection)}, nil
	}

	// Ask the server what is there before writing into it — the dump's
	// describeSource discipline, with the one question only a restore has to
	// ask: is there a live collection about to be replaced?
	if verr := checkTarget(ctx, req, collection); verr != nil {
		return nil, verr
	}

	started := time.Now()
	if verr := uploadSnapshot(ctx, req, collection, path); verr != nil {
		return nil, verr
	}

	return view.KeyValue{Pairs: []view.Pair{
		{Key: "restored", Value: path},
		{Key: "into", Value: fmt.Sprintf("collection %q on %s", collection, req.Reached(endpoint(req)))},
		{Key: "took", Value: time.Since(started).Round(time.Millisecond).String()},
		// Read back rather than assumed: the count is the server's own answer
		// about what the collection now holds, which is the closest thing a
		// restore has to proof it restored.
		{Key: "now holds", Value: countAfterRestore(ctx, req, collection)},
		{Key: "guarantee", Value: "the snapshot replaced the collection wholesale — config, " +
			"indexes and points came from the file, not from what was there"},
	}}, nil
}

// checkSnapshotFile refuses the two files that would waste a destructive
// call: one that is not there, and one that is empty — restoring an empty
// file would fail against the server anyway, but "the snapshot did not
// finish being written" is the answer, and the server does not know it.
func checkSnapshotFile(sf plugin.Surface, path string) *view.Error {
	info, err := os.Stat(path)
	if err != nil && plugin.PathInput("file", err) == "" {
		// Only a path that leads nowhere is no snapshot. One this account cannot
		// look at, behind a directory it may not enter, was said not to be
		// there, about a file that may well be; it names no input, since the
		// path can be right.
		return view.Errorf("qdrant.restore.unreadable", "cannot look at %s: %v", path, err).
			WithHint("the snapshot may be there: check that this account can read it and enter every directory above it")
	}
	if err != nil {
		return view.Errorf("qdrant.restore.missing", "no snapshot at %s", path).
			WithHint("`" + sf.Call("qdrant.dump", plugin.Arg{Name: "collection", Value: plugin.Placeholder("collection")},
				plugin.Arg{Name: "out", Value: plugin.Placeholder("path")}) + "` writes one; this restores what that wrote").
			WithInput(plugin.PathInput("file", err))
	}
	if info.IsDir() {
		return view.Errorf("qdrant.restore.notafile", "%s is a directory", path).
			WithHint("a qdrant.dump snapshot is a single file").
			WithInput("file")
	}
	if info.Size() == 0 {
		return view.Errorf("qdrant.restore.empty", "%s is empty", path).
			WithHint("an empty file holds no collection — if this was a dump, it did not finish").
			WithInput("file")
	}
	return nil
}

// checkTarget refuses a collection that already holds points, unless
// --replace names the intent. A missing collection passes — recovery creates
// it — and so does an existing empty one, which has nothing to lose.
func checkTarget(ctx context.Context, req plugin.Request, collection string) *view.Error {
	var info collectionInfo
	verr := get(ctx, req, pathFor("/collections/%s", collection), &info)
	if verr != nil {
		if verr.Code == "qdrant.notfound" {
			return nil
		}
		return verr
	}
	if req.Bool("replace") {
		return nil
	}
	// **A count Qdrant did not report is not a count of zero**, and this
	// guard stands in front of a write that replaces a collection wholesale.
	// points_count is left out while a collection is still loading, so one
	// holding millions of points answers nil until it finishes — and a nil
	// fell through the check below to "an existing empty one, which has
	// nothing to lose". Refused instead, because --replace exists precisely
	// so that overwriting something is a thing somebody typed.
	if info.PointsCount == nil {
		return view.Errorf("qdrant.restore.uncounted",
			"%q exists and did not report how many points it holds", collection).
			WithHint("Qdrant leaves the count out while a collection is still loading, so this " +
				"cannot tell an empty collection from a full one — check it, then " +
				req.Surface().InputName("replace") + " to hand it to the snapshot wholesale, or restore " +
				"into a fresh name")
	}
	if *info.PointsCount > 0 {
		return view.Errorf("qdrant.restore.notempty",
			"%q already holds %s", collection, format.CountOf(int(*info.PointsCount), "point")). //nolint:gosec // a point count, never past an int
			WithHint(req.Surface().InputName("replace") + " hands the collection to the snapshot wholesale, or restore " +
				"into a fresh name — the snapshot does not care what the collection it lands " +
				"in is called")
	}
	return nil
}

// uploadSnapshot streams the file to the server's recovery endpoint as
// multipart form data — through a pipe, so a multi-gigabyte snapshot never
// sits in this process's memory, and without the requestTimeout bound, for
// slowCall's reason: the transfer takes as long as the file is large.
//
// The body is one that can be sent again (GetBody), from the file: a proxy that
// answers 307 or 308 with another path of the same address is followed, as it
// is for every read before this one, and Go hands a redirect it cannot follow
// back as the answer, which was a 307 with nothing said of where it pointed.
func uploadSnapshot(ctx context.Context, req plugin.Request, collection, path string) *view.Error {
	client, verr := httpClient(ctx, req)
	if verr != nil {
		return verr
	}
	boundary := multipart.NewWriter(io.Discard).Boundary()
	form := func() (io.ReadCloser, error) { return snapshotForm(path, boundary) }
	body, err := form()
	if err != nil {
		return view.Errorf("qdrant.restore.unreadable", "opening %s: %v", path, err).WithInput(plugin.PathInput("file", err))
	}
	httpReq, verr := newRequest(ctx, req, http.MethodPost,
		pathFor("/collections/%s/snapshots/upload", collection)+"?priority=snapshot&wait=true", body)
	if verr != nil {
		_ = body.Close()
		return verr
	}
	httpReq.GetBody = form
	httpReq.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)

	resp, err := client.Do(httpReq)
	if err != nil {
		return classify(err, req)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return classify(err, req)
	}
	if resp.StatusCode >= 300 {
		return classifyStatus(resp.StatusCode, payload, req)
	}
	return nil
}

// snapshotForm is the file at path as the form the recovery endpoint takes, its
// parts apart by boundary, written as it is read. Closing it ends the writing.
func snapshotForm(path, boundary string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	if err := mw.SetBoundary(boundary); err != nil {
		_ = f.Close()
		return nil, err
	}
	go func() {
		defer func() { _ = f.Close() }()
		part, err := mw.CreateFormFile("snapshot", filepath.Base(path))
		if err == nil {
			_, err = io.Copy(part, f)
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	return pr, nil
}

// countAfterRestore reads what the collection reports now — best effort, for
// the receipt: a restore that succeeded is not failed retroactively because
// the read-back could not be made.
func countAfterRestore(ctx context.Context, req plugin.Request, collection string) string {
	var info collectionInfo
	if verr := get(ctx, req, pathFor("/collections/%s", collection), &info); verr != nil {
		return "unknown — the collection could not be read back: " + verr.Message
	}
	if info.PointsCount == nil {
		return "unknown — the server reported no point count"
	}
	return format.CountOf(int(*info.PointsCount), "point") //nolint:gosec // a point count, never past an int
}
