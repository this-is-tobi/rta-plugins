package main

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Learning the shape of somebody else's bucket, and where its space went.
//
// s3.object.list answers one level at a time: it groups on "/" and returns
// the prefixes at that level, so finding out what a bucket actually holds
// means retyping --prefix a level deeper over and over. That is the same
// problem vault.kv.list has, and it has the same fix — walk it once, draw the
// shape — but the walk itself is a different animal, and the difference is
// worth stating because it decides the bounds below.
//
// A KV mount has to be mapped one LIST per folder, so its tree is bounded on
// requests: every folder costs a round trip somebody else pays for and an
// audit device somewhere records. A bucket does not work that way. One
// ListObjects with Recursive:true streams every key under the prefix, and the
// folders are a fiction the "/" delimiter creates on the client side — so
// there is exactly one request here however deep the result goes, and the
// only thing worth bounding is how much of the stream is read.
//
// Which also means this can answer a question s3.object.list cannot. Every
// key arrives with its size, so aggregating on the way up is free, and the
// tree reports objects and bytes per prefix. "Where did four terabytes go" is
// the question people actually bring to a bucket, and it is unanswerable from
// a paginated flat listing.

const (
	// defaultTreeKeys bounds what is read off the stream. This is deliberately
	// far above s3.object.list's 200: that limit sizes a table somebody reads
	// row by row, and this one sizes an aggregate, where ten thousand keys
	// collapse into the twenty prefixes that matter. The cost of raising it is
	// a longer read of one already-open stream, not more requests.
	defaultTreeKeys = 2000
	// maxTreeNodes bounds what is rendered, which is a different question from
	// what was read and needs its own answer. A bucket with 500 distinct
	// prefixes at one level is not a tree anybody reads — past that the way to
	// find something is a narrower --prefix, and saying so is more useful than
	// printing a wall.
	maxTreeNodes = 500
)

func s3ObjectTreeCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "s3.object.tree",
		Summary:  "The shape of a bucket in one call, with objects and bytes per prefix",
		Keywords: []string{"hierarchy", "folders", "directories", "du", "usage"},
		Examples: []plugin.Example{
			{Title: "where the space goes in a bucket", Inputs: map[string]any{"bucket": "backups", "depth": 2}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "`s3.object.list` groups on \"/\" and answers one level at a time, so " +
			"learning what is in somebody else's bucket means retyping `prefix` a level " +
			"deeper over and over. This reads the prefix once and draws the whole shape.\n\n" +
			"Every prefix carries its recursive object count and total size, which is the " +
			"question a flat paginated listing cannot answer: where the space went.\n\n" +
			"Names and sizes only, never content — the same Read/Write split s3.object.list " +
			"and s3.object.get already draw.\n\n" +
			"One request, however deep the result: the folders are built here from the keys, " +
			"not fetched a level at a time. Bounded on how much of the stream is read, and it " +
			"says when it stopped rather than looking like a smaller bucket.",
		// Neither can be Bare or ask in one line: both need the bucket, which is no
		// part of a node. The host hands on what the page was read with, so it is in
		// its box where a form opens, and the one that reveals always opens its
		// form, where a person may name the file the content goes to.
		Actions: []plugin.Action{
			{Key: "enter", Label: "show", Target: "s3.object.show", Source: plugin.ActionNode},
			{Key: "v", Label: "reveal", Target: "s3.object.get", Source: plugin.ActionNode},
		},
		Run: runObjectTree,
	}, bucketField("bucket to walk"),
		plugin.Field{Name: "prefix", Short: "p", Type: plugin.String, Config: "prefix", Help: "start here rather than at the root",
			Live: true, Suggest: suggestKeys("prefix")},
		plugin.Field{Name: "depth", Short: "d", Type: plugin.Int, Config: "depth", Default: 4, Min: 1, Max: 20,
			Help: "how many levels to expand"},
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "object.tree.limit", Default: defaultTreeKeys, Min: 1, Max: 100000,
			Help: "how many keys to read before stopping"})
}

func runObjectTree(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(ctx, req, func(ctx context.Context, client *minio.Client) (view.View, error) {
		bucket := req.String("bucket")
		prefix := req.String("prefix")
		limit := req.Int("limit")

		root := &treeNode{}
		read := 0
		truncated, rooted := false, false
		for obj := range listObjects(ctx, client, bucket, minio.ListObjectsOptions{
			Prefix:    prefix,
			Recursive: true,
		}) {
			if obj.Err != nil {
				return nil, classify(obj.Err, req)
			}
			if read == limit {
				// Stopping mid-stream leaves the range unfinished — safely,
				// because ListObjectsIter's walk runs pulled, one page at a
				// time, in this same goroutine. break just stops calling it
				// again; there is no feeder goroutine parked on a channel
				// send that nobody is left to read.
				truncated = true
				break
			}
			read++
			// Relative to the prefix somebody asked about. Rooting the tree at
			// the bucket and then drawing four empty levels down to their
			// prefix would be answering a question they did not ask.
			rel := strings.TrimPrefix(obj.Key, prefix)
			parts := splitKey(rel)
			if isMarker(obj) {
				// The folder still has to appear — a marker with nothing under
				// it is the only trace an empty prefix leaves — but counting it
				// as an object would make every console-created folder inflate
				// the totals by one.
				root.ensure(parts)
				continue
			}
			rooted = rooted || prefix != "" && !strings.HasSuffix(prefix, "/") && strings.HasPrefix(rel, "/")
			if len(parts) == 0 {
				// The prefix itself, or slashes alone: no segment to stand under.
				parts = []string{obj.Key}
			}
			root.insert(parts, obj.Key, obj.Size)
		}
		if verr := ctxErr(ctx, req); verr != nil {
			return nil, verr
		}

		label := bucket
		if prefix != "" {
			label += "/" + strings.TrimSuffix(prefix, "/")
		}
		w := &treeRender{maxDepth: req.Int("depth"), sf: req.Surface(), above: prefix}
		if rooted {
			w.above += "/"
		}
		children := w.expand(root)

		detail := format.CountOf(root.objects, "object") + ", " + format.Bytes(root.bytes)
		switch {
		case truncated:
			detail += " — stopped at " + format.CountOf(limit, "key") + "; narrow it with " +
				req.Surface().InputName("prefix") + " or raise " + req.Surface().InputName("limit")
		case w.stopped != "":
			detail += " — " + w.stopped
		}
		return view.Tree{Roots: []view.Node{{
			Label: plugin.ListedName(label), Detail: detail, Children: children,
		}}}, nil
	})
}

// isMarker is whether an object is what a console writes to make a folder: a key that
// ends in a slash and holds nothing. One that holds data is somebody's object, whatever
// its name.
func isMarker(obj minio.ObjectInfo) bool {
	return obj.Size == 0 && strings.HasSuffix(obj.Key, "/")
}

// splitKey turns a key into its path segments, dropping empty ones so that a
// key written with a doubled separator ("logs//app.txt", which S3 accepts and
// stores verbatim) does not produce an unnamed level nobody can navigate to.
func splitKey(key string) []string {
	parts := strings.Split(key, "/")
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// treeNode is one prefix or one object. objects and bytes are recursive
// totals for a prefix and the object's own for a leaf, accumulated on the way
// down rather than summed on the way back up: the aggregate is wanted at
// every level, and adding to each node as a key passes through it costs one
// pass instead of two.
type treeNode struct {
	children map[segment]*treeNode
	objects  int
	bytes    int64
	// key is the object a leaf is, as the bucket has it. The levels above the
	// leaf do not spell it: the prefix asked for is not among them, nor is a
	// second separator.
	key string
}

// segment is one level's name, and whether an object ends there. A key that is
// also a level (logs beside logs/app.txt) is two children of one name: keyed by
// name alone they were one node, drawn as the level only, which counted the
// object's bytes as its own.
type segment struct {
	name string
	leaf bool
}

func (n *treeNode) child(s segment) *treeNode {
	if n.children == nil {
		n.children = map[segment]*treeNode{}
	}
	c, ok := n.children[s]
	if !ok {
		c = &treeNode{}
		n.children[s] = c
	}
	return c
}

func (n *treeNode) insert(parts []string, key string, size int64) {
	n.objects++
	n.bytes += size
	if len(parts) == 0 {
		n.key = key
		return
	}
	n.child(segment{name: parts[0], leaf: len(parts) == 1}).insert(parts[1:], key, size)
}

// ensure creates the path without counting anything, which is what a
// directory marker warrants: it proves the prefix exists and says nothing
// about what is in it.
func (n *treeNode) ensure(parts []string) {
	if len(parts) == 0 {
		return
	}
	n.child(segment{name: parts[0]}).ensure(parts[1:])
}

// treeRender carries the node budget across the walk, so the bound is one
// thing rather than a parameter every level has to remember to pass down.
type treeRender struct {
	maxDepth int
	nodes    int
	// stopped names the bound that was reached, in the words somebody needs to
	// do something about it. Empty means the whole tree was drawn.
	stopped string
	// sf is the surface the request came through, so a node that stopped
	// names the input that gets the rest the way its reader gives one.
	sf plugin.Surface
	// above is what the key of an object at the top has before its name: the
	// prefix asked for, and the slash after one that was given without.
	above string
}

// expand draws what is under n, and levels is the segments that lead to it.
func (w *treeRender) expand(n *treeNode, levels ...string) []view.Node {
	depth := len(levels) + 1
	segs := make([]segment, 0, len(n.children))
	for s := range n.children {
		segs = append(segs, s)
	}
	// Prefixes before objects, each alphabetically. A map's iteration order is
	// deliberately random in Go, so without this the same bucket renders
	// differently on every call — which would make the output useless to diff
	// and impossible to test.
	sort.Slice(segs, func(i, j int) bool {
		if segs[i].leaf != segs[j].leaf {
			return segs[j].leaf
		}
		return segs[i].name < segs[j].name
	})

	var out []view.Node
	for _, s := range segs {
		if w.nodes >= maxTreeNodes {
			w.stopped = fmt.Sprintf("stopped at %d nodes; narrow it with %s", maxTreeNodes, w.sf.InputName("prefix"))
			return append(out, view.Node{Label: "…", Detail: w.stopped})
		}
		w.nodes++
		c := n.children[s]
		if s.leaf {
			leaf := view.Node{Label: plugin.ListedName(s.name), Detail: format.Bytes(c.bytes), Ref: c.key}
			place := w.above + strings.Join(append(slices.Clone(levels), s.name), "/")
			if place != c.key && !strings.Contains(s.name, "/") {
				// a//b reads a/b, which is another key or none. A name with a
				// slash in it is a key drawn whole.
				leaf.Detail += " — the key is " + quoted(c.key)
			}
			if c.objects > 1 {
				// logs/app.txt and logs//app.txt are two objects and one leaf,
				// since the tree draws no level that has no name. Nothing on the
				// screen says which of them a person means, so neither is offered.
				leaf.Detail, leaf.Ref = format.CountOf(c.objects, "object")+", "+format.Bytes(c.bytes)+
					" — their keys differ only in their slashes", ""
			}
			out = append(out, leaf)
			continue
		}

		node := view.Node{
			Label:  plugin.ListedName(s.name) + "/",
			Detail: format.CountOf(c.objects, "object") + ", " + format.Bytes(c.bytes),
		}
		if depth >= w.maxDepth {
			// Collapsed, not dropped. The count and the size are already known
			// — they were accumulated on the way in — so a prefix past the
			// depth still reports how much is under it. That is usually the
			// answer somebody wanted, and when it is not, it says which input
			// gets them the rest.
			node.Detail += " — not expanded, raise " + w.sf.InputName("depth")
		} else {
			node.Children = w.expand(c, append(slices.Clone(levels), s.name)...)
		}
		out = append(out, node)
	}
	return out
}
