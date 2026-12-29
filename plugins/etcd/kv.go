package main

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.etcd.io/etcd/api/v3/mvccpb"
	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The keyspace, and the line drawn through it.
//
// etcd.kv.list and etcd.kv.tree return key names. etcd.kv.get
// returns what a key holds, and it is the only capability here that does — so
// it is the only one that is a write, and the only one that needs a grant
// naming it.
//
// The line is worth more here than in most places. A Kubernetes cluster keeps
// every object it has in etcd, including its Secrets, and those are stored
// base64-encoded rather than encrypted unless somebody turned encryption at
// rest on. So "read the value of an arbitrary key" is, on a very common
// deployment, "read every secret in the cluster" — and it should cost the same
// consent as saying that out loud.

const (
	// maxKeys bounds a listing. etcd holds the whole state of some systems;
	// a keyspace with a hundred thousand keys is normal and a listing of them
	// is not an answer.
	maxKeys = 1000
	// maxTreeNodes bounds the drawing rather than the fetch. One request
	// returns the keys; past this many nodes the way to find something is a
	// narrower --prefix.
	maxTreeNodes = 500
)

func prefixField() plugin.Field {
	return plugin.Field{Name: "prefix", Type: plugin.String, Positional: true, Default: "",
		Help: "only keys starting with this; empty walks the whole keyspace"}
}

func kvListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "etcd.kv.list",
		Title:    "Keys",
		Summary:  "Key names under a prefix — never their contents",
		Keywords: []string{"keys", "ls", "range", "namespace"},
		Examples: []plugin.Example{
			{Title: "the keys under one prefix", Inputs: map[string]any{"prefix": "/registry/pods/", "limit": 20}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Names, versions and lease bindings for every key under a prefix.\n\n" +
			"Never a value: this is the read tier, and etcd.kv.get is where contents live. No " +
			"size column either, and that is the same line rather than an omission — etcd " +
			"carries no length field, so the only way to report a size would be to fetch every " +
			"value and decline to print it, which has already read the thing.\n\n" +
			"Bounded, and it says when it stopped. A listing that quietly ended at a thousand " +
			"reads exactly like a keyspace with a thousand keys in it. A page that stopped names " +
			"the last key it shows, and `after` with that key is the next page.",
		Actions: revealKey(plugin.ActionRow),
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *clientv3.Client) (view.View, error) {
				return kvListView(ctx, c, req)
			})
		},
	}, prefixField(),
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "kv.list.limit", Default: 200, Min: 1, Max: maxKeys,
			Help: "how many keys to return"},
		plugin.Field{Name: "after", Type: plugin.String,
			Help: "continue after this key — the one the last page ended at"})
}

// fetchKeys is the one request both the listing and the tree are built from.
//
// WithKeysOnly is not decoration: without it etcd sends every value over the
// wire, so a "names only" capability would pull the entire keyspace's contents
// into this process and then discard them. The values would never be shown,
// and they would still have been read, logged by the cluster, and held in
// memory here.
//
// `after` is declared by the listing alone: the tree is one request by design
// and has no next page, so for it the input reads as empty.
func fetchKeys(ctx context.Context, c *clientv3.Client, req plugin.Request, limit int) (*clientv3.GetResponse, *view.Error) {
	key, opts := keyFetchOptions(req.String("prefix"), req.String("after"), limit)
	resp, err := c.Get(ctx, key, opts...)
	if err != nil {
		return nil, classify(err, req)
	}
	return resp, nil
}

// keyFetchOptions is split out so what this asks the cluster for is assertable
// without a cluster. WithKeysOnly is the one that has to be right, and its
// absence is invisible from the output: the values would arrive, be discarded,
// and the answer would look identical.
//
// A page after the first starts at the first key that sorts after `after`,
// which is `after` with a zero byte appended — the smallest key greater than
// it — and runs to the end of the prefix. An `after` that sorts before the
// prefix starts the prefix's own range instead of widening it.
func keyFetchOptions(prefix, after string, limit int) (string, []clientv3.OpOption) {
	opts := []clientv3.OpOption{
		clientv3.WithKeysOnly(),
		clientv3.WithSort(clientv3.SortByKey, clientv3.SortAscend),
		// One past the limit, which is what tells a full page from a page that
		// happens to end on the boundary. The difference between "here is the
		// rest" and "there is more" cannot be guessed from a count.
		clientv3.WithLimit(int64(limit) + 1),
	}
	start := prefix
	if after != "" && after >= prefix {
		start = after + "\x00"
	}
	if prefix == "" {
		// etcd has no "everything" prefix. The convention is to range from the
		// zero byte, which sorts before every printable key. WithFromKey and
		// WithPrefix are mutually exclusive, which is why this picks one here
		// rather than adding to a list that already holds the other.
		if start == "" {
			start = "\x00"
		}
		return start, append(opts, clientv3.WithFromKey())
	}
	if start == prefix {
		return prefix, append(opts, clientv3.WithPrefix())
	}
	return start, append(opts, clientv3.WithRange(clientv3.GetPrefixRangeEnd(prefix)))
}

func kvListView(ctx context.Context, c *clientv3.Client, req plugin.Request) (view.View, error) {
	limit := req.Int("limit")
	resp, verr := fetchKeys(ctx, c, req, limit)
	if verr != nil {
		return nil, verr
	}
	t := kvListTable(resp.Kvs, limit, req.Surface())
	if prefix := req.String("prefix"); prefix != "" {
		t.Empty = "no keys under " + quoted(prefix)
	}
	return t, nil
}

// revealKey is the key that shows what the key under the cursor holds, on the
// two capabilities that show names only. It says what it is about to do in the
// footer and does it on enter: a value is a secret as often as not, and one put
// on a shared screen by a finger that slipped is not taken back.
func revealKey(from plugin.ActionSource) []plugin.Action {
	return []plugin.Action{{Key: "v", Label: "reveal", Target: "etcd.kv.get", Source: from, Confirm: true}}
}

// kvListTable is split from the fetch so what a stopped page says is
// assertable without a cluster.
func kvListTable(kvs []*mvccpb.KeyValue, limit int, sf plugin.Surface) view.Table {
	// No size column, and that is a limit rather than an omission. etcd's
	// KeyValue carries no length field, so the only way to report a size is to
	// fetch the value — which is precisely what this capability exists not to
	// do. A "names only" listing that pulled every value to measure it would
	// have read the whole keyspace's contents and merely declined to print
	// them, which is not the same thing at all. etcd.kv.get reports the size
	// of the one key it was asked for.
	t := view.Table{Columns: []view.Column{
		{Name: "Key", Kind: view.KindName},
		{Name: "Version", Kind: view.KindNumber},
		{Name: "Lease"},
	}}
	last := ""
	for i, kv := range kvs {
		if i == limit {
			// The cursor alone is a bare string with no input named beside
			// it, which left an agent with a key it could neither pass back
			// nor tell was a continuation. Said where it reads the table.
			//
			// A key that is not text gets neither: as the cursor it would be
			// refused on its way to the host with the whole page, and as
			// `after` on its way back.
			//
			// More says it goes on whatever the key is, for what reads the
			// answer without reading the sentence, and the key that asks for
			// more rows goes by it (view.Table.More).
			t.More = true
			hint := "narrow it with " + sf.ArgumentName("prefix")
			if limit < maxKeys {
				hint += " or raise " + sf.InputName("limit")
			}
			if utf8.ValidString(last) {
				t.Page = &view.Cursor{Next: last}
				hint = "pass " + sf.InputTo("after", last) + " for the next page, or " + hint
			}
			t.Warnings = append(t.Warnings, view.Error{
				Code:    "etcd.kv.list.partial",
				Message: fmt.Sprintf("stopped after %s; more keys follow %s", format.CountOf(limit, "key"), quoted(last)),
				Hint:    hint,
			})
			break
		}
		lease := ""
		if kv.Lease != 0 {
			lease = leaseID(kv.Lease)
		}
		last = string(kv.Key)
		// The cursor and the hint beside it keep the key as etcd holds it, since
		// that is what the next page starts after, and so does the row's value,
		// which is what a program reads; only what is drawn is listed.
		t.Add(view.Name(last), view.Plain(strconv.FormatInt(kv.Version, 10)), view.Plain(lease))
	}
	// A Total of the rows sent would say they are all the keys there are.
	if !t.More {
		t.Total = len(t.Rows)
	}
	t.Empty = "no keys"
	return t
}

func kvTreeCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "etcd.kv.tree",
		Summary:  "The shape of the keyspace in one call — names only",
		Keywords: []string{"hierarchy", "directories", "structure", "ls"},
		Examples: []plugin.Example{
			{Title: "the keyspace two levels deep", Inputs: map[string]any{"depth": 2}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "etcd keys are flat, and everything treats them as paths anyway: " +
			"/registry/pods/default/... is a hierarchy that only the \"/\" makes visible. This " +
			"reads a prefix once and draws it.\n\n" +
			"One request however deep the result goes: the levels are built here from the keys " +
			"rather than fetched a level at a time, which is what makes this cheaper than the " +
			"repeated listing it replaces.\n\n" +
			"Names and counts only, never a value. Same read tier as etcd.kv.list, and the " +
			"reason a listing is ungated while a read is not.",
		Actions: revealKey(plugin.ActionNode),
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *clientv3.Client) (view.View, error) {
				return kvTreeView(ctx, c, req)
			})
		},
	}, prefixField(),
		plugin.Field{Name: "depth", Short: "d", Type: plugin.Int, Config: "depth", Default: 4, Min: 1, Max: 20,
			Help: "how many levels to expand"},
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "kv.tree.limit", Default: maxKeys, Min: 1, Max: 100000,
			Help: "how many keys to read before stopping"})
}

func kvTreeView(ctx context.Context, c *clientv3.Client, req plugin.Request) (view.View, error) {
	limit := req.Int("limit")
	resp, verr := fetchKeys(ctx, c, req, limit)
	if verr != nil {
		return nil, verr
	}
	return keyTree(resp.Kvs, req.String("prefix"), limit, req.Int("depth"), req.Surface()), nil
}

// keyTree is split from the fetch so what is drawn, the labels above all, is
// assertable without a cluster.
func keyTree(kvs []*mvccpb.KeyValue, prefix string, limit, depth int, sf plugin.Surface) view.Tree {
	root := &treeNode{}
	truncated, rooted := false, false
	for i, kv := range kvs {
		if i == limit {
			truncated = true
			break
		}
		rel := strings.TrimPrefix(string(kv.Key), prefix)
		rooted = rooted || strings.HasPrefix(rel, "/") && !strings.HasSuffix(prefix, "/")
		parts := splitKey(rel)
		if len(parts) == 0 {
			// The prefix itself, or slashes alone: no segment to stand under, so
			// it was in the count at the top and drawn nowhere.
			parts = []string{string(kv.Key)}
		}
		root.insert(parts, string(kv.Key))
	}

	label := "/"
	if prefix != "" {
		label = plugin.ListedName(prefix)
	}
	w := &treeRender{maxDepth: depth, sf: sf, above: prefix}
	if rooted {
		w.above += "/"
	}
	children := w.expand(root)

	detail := format.CountOf(root.keys, "key")
	switch {
	case truncated:
		detail += fmt.Sprintf(" — stopped at %d; narrow it with %s or raise %s", limit,
			sf.ArgumentName("prefix"), sf.InputName("limit"))
	case w.stopped != "":
		detail += " — " + w.stopped
	}
	return view.Tree{Roots: []view.Node{{Label: label, Detail: detail, Children: children}}}
}

// splitKey drops empty segments, so a key written with a leading or doubled
// separator — which etcd stores verbatim — does not produce an unnamed level
// nothing can navigate to.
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

// treeNode is one level. keys is the recursive count, accumulated on the way
// down: the total is wanted at every level, and adding to each node as a key
// passes through it costs one pass instead of two. key is the whole key that
// ends here, as etcd holds it: the segments down to a leaf do not spell it,
// since an empty one is dropped and the prefix asked for is not among them.
type treeNode struct {
	children map[segment]*treeNode
	keys     int
	key      string
}

// segment is one level's name, and whether a key ends there. A key that is
// also a level (/a/b beside /a/b/c) is two children of one name: keyed by
// name alone they were one node, drawn as the level only, which counted the
// key among the keys under it.
type segment struct {
	name string
	leaf bool
}

func (n *treeNode) insert(parts []string, key string) {
	n.keys++
	if len(parts) == 0 {
		n.key = key
		return
	}
	if n.children == nil {
		n.children = map[segment]*treeNode{}
	}
	s := segment{name: parts[0], leaf: len(parts) == 1}
	c, ok := n.children[s]
	if !ok {
		c = &treeNode{}
		n.children[s] = c
	}
	c.insert(parts[1:], key)
}

type treeRender struct {
	maxDepth int
	nodes    int
	stopped  string
	sf       plugin.Surface
	// above is what a key drawn at the top has before its first segment: the
	// prefix asked for, and a slash where the keys there start with one. That is
	// how the keys of one keyspace are written, so it is not said of each.
	above string
}

// levels is the segments over n.
func (w *treeRender) expand(n *treeNode, levels ...string) []view.Node {
	depth := len(levels) + 1
	segs := make([]segment, 0, len(n.children))
	for s := range n.children {
		segs = append(segs, s)
	}
	// Levels before leaves, each alphabetically. Go randomizes map iteration
	// on purpose, so without this the same keyspace renders differently on
	// every call — undiffable, and untestable.
	sort.Slice(segs, func(i, j int) bool {
		if segs[i].leaf != segs[j].leaf {
			return segs[j].leaf
		}
		return segs[i].name < segs[j].name
	})

	var out []view.Node
	for _, s := range segs {
		if w.nodes >= maxTreeNodes {
			w.stopped = fmt.Sprintf("stopped at %d nodes; narrow it with %s", maxTreeNodes, w.sf.ArgumentName("prefix"))
			return append(out, view.Node{Label: "…", Detail: w.stopped})
		}
		w.nodes++
		c := n.children[s]
		listed := plugin.ListedName(s.name)
		if s.leaf {
			leaf := view.Node{Label: listed, Ref: c.key}
			place := w.above + strings.Join(append(slices.Clone(levels), s.name), "/")
			if place != c.key && !strings.Contains(s.name, "/") {
				// The way down to the leaf is not its key where a slash was
				// dropped: /a//b read as /a/b, which is another key or none. A
				// name with a slash in it is a key drawn whole (keyTree).
				leaf.Detail = "the key is " + quoted(c.key)
			}
			if c.keys > 1 {
				// /a/b and /a//b are two keys and one leaf. Nothing on the
				// screen says which of them a person means, so the leaf says it
				// is two and neither is offered.
				leaf = view.Node{Label: listed, Detail: format.CountOf(c.keys, "key") + " that differ only in their slashes"}
			}
			out = append(out, leaf)
			continue
		}
		node := view.Node{Label: listed + "/", Detail: format.CountOf(c.keys, "key")}
		if depth >= w.maxDepth {
			// Collapsed, not dropped. The count was accumulated on the way in,
			// so a level past the depth still reports how much is under it —
			// usually the answer somebody wanted — and says which input gets
			// them the rest.
			node.Detail += " — not expanded, raise " + w.sf.InputName("depth")
		} else {
			node.Children = w.expand(c, append(slices.Clone(levels), s.name)...)
		}
		out = append(out, node)
	}
	return out
}

func kvGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "etcd.kv.get",
		Summary:  "What one key holds",
		Keywords: []string{"value", "read", "etcdctl", "secret"},
		Examples: []plugin.Example{
			{Title: "one key's value", Inputs: map[string]any{"key": "/config/app/feature-flags"}},
		},
		// **Write, and it needs a grant naming it.** Nothing here mutates.
		//
		// The classification is about what it discloses. A Kubernetes cluster
		// keeps every object it has in etcd, and its Secrets are stored
		// base64-encoded rather than encrypted unless somebody turned
		// encryption at rest on. So on a very common deployment "read the
		// value of an arbitrary key" is "read every secret in the cluster",
		// and it should cost the same consent as saying that out loud.
		//
		// NeedsGrant on top of the write tier, because unlike a row from a
		// table this names exactly one thing — which means a grant can name it
		// too, and the narrow consent is actually available here.
		Safety:     plugin.Write,
		NeedsGrant: true,
		// Without this, `rta grant allow etcd.kv.get /registry/.../api` —
		// the exact consent the comment above and the description below
		// both advertise — parsed and sealed but matched nothing:
		// internal/grant's scopes() derives the record from the field
		// Scope names, and an empty Scope derives "", so the only grant
		// that ever actually worked was the capability-wide one naming a
		// key was supposed to make unnecessary.
		Scope:      "key",
		Idempotent: true,
		// Reveals is the declaration that this is the call whose answer is the
		// value, so a host can say so in the caller's words, and the value comes
		// back as stored: the grant above is the control, and a mask on top of
		// it was a grant that bought an agent ••••••.
		Reveals: true,
		Description: "The value stored at one key, with its version and lease.\n\n" +
			"**The value comes back as stored, on every surface** — it is not masked, and an agent " +
			"holding a grant for the key has it in its context from then on. The read tier — " +
			"etcd.kv.list and etcd.kv.tree — shows names instead, which is usually the question " +
			"and costs none of this.\n\n" +
			"A value that is not text, as most of a Kubernetes cluster's objects are not, comes " +
			"back on a line called `value (escaped)`: in double quotes, with every byte that is no " +
			"character of a text written out, as in \\xff.\n\n" +
			"**Classified write for what it discloses, not what it changes.** A Kubernetes " +
			"cluster keeps its Secrets in etcd base64-encoded rather than encrypted, unless " +
			"encryption at rest was turned on — so reading an arbitrary key here can be reading " +
			"every secret in the cluster.",
		Agent: "The value stored at one key, with its version, revisions and lease. `key` is the exact key, " +
			"not a prefix. Needs a grant naming the key.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *clientv3.Client) (view.View, error) {
				return kvGetView(ctx, c, req)
			})
		},
	}, plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true,
		Help: "the exact key to read"})
}

func kvGetView(ctx context.Context, c *clientv3.Client, req plugin.Request) (view.View, error) {
	key := req.String("key")
	resp, err := c.Get(ctx, key)
	if err != nil {
		return nil, classify(err, req)
	}
	if len(resp.Kvs) == 0 {
		return nil, keyDrawing(ctx, c, req).Answer(noSuchKey(req, key), req)
	}
	kv := resp.Kvs[0]
	return kvGetResult(string(kv.Key), kv.Value, kv.Version, kv.CreateRevision, kv.ModRevision, kv.Lease), nil
}

// keyDrawing answers etcd.kv.get's refusal that no key is stored by the name
// it was given, when the name is a list's drawing of a key the cluster does
// hold, with the call on that key (plugin.Drawing).
//
// The look is a count-only range on the key the drawing decodes to, which the
// call never named, so no value is read for it. It tells the caller nothing
// new: etcd.kv.list shows every key's name at the read tier, with no grant,
// and the call it hands over needs the grant naming that key the call on the
// drawing needed for its own.
func keyDrawing(ctx context.Context, c *clientv3.Client, req plugin.Request) plugin.Drawing {
	return plugin.Drawing{
		Code: "etcd.key.notfound", Input: "key", What: "key",
		Exists: func(name string) bool {
			resp, err := c.Get(ctx, name, clientv3.WithCountOnly())
			return err == nil && resp.Count > 0
		},
		Retry: func(name string) string {
			return req.Surface().Call("etcd.kv.get",
				append([]plugin.Arg{{Name: "key", Value: name, Positional: true}}, reachArgs(req)...)...)
		},
	}
}

// noSuchKey is split from the read so its wording is assertable without a
// cluster. The key in the hint's call is the one the reader would run, so it is
// given as typed; only the sentence names it as a person reads it.
func noSuchKey(req plugin.Request, key string) *view.Error {
	return view.Errorf("etcd.key.notfound", "no key %s", quoted(key)).
		WithHint("`" + req.Surface().Call("etcd.kv.list",
			append([]plugin.Arg{{Name: "prefix", Value: key, Positional: true}}, reachArgs(req)...)...) +
			"` shows what is there — this is an exact match, not a prefix").WithInput("key")
}

// quoted is a key named inside a sentence: in double quotes, as the sentences
// here have always set one off, and with what a reader would not see written
// out (plugin.ListedName).
//
// A name that does not read as itself comes back from ListedName already
// quoted, which is the form to use. One that does is quoted here, as %q did —
// and %q alone is not enough, since it writes an escape and a newline out and
// leaves a Hangul filler, a Braille blank or a variation selector as they are,
// which draw as nothing and make "prod/db" and the same name followed by one
// read alike.
func quoted(name string) string {
	if listed := plugin.ListedName(name); listed != name {
		return listed
	}
	return strconv.Quote(name)
}

// valueLine is the line of what a key holds: the text itself, or, where it is
// not one, the bytes written out.
//
// A Kubernetes cluster keeps most of its objects here as protobuf, and an answer
// carries text: a string holding a byte that is no character of one is refused
// on its way to the host, and the whole page with it. The other name on the
// line is what keeps a program from taking the writing for the value.
func valueLine(value []byte) view.Pair {
	if format.PlainText(value) {
		return view.Stored("value", string(value))
	}
	return view.Pair{Key: "value (escaped)", Value: strconv.Quote(string(value)), Status: view.GradePlain}
}

// kvGetResult is split from the fetch so the shape of the answer — and in
// particular that it marks nothing redacted, being the reveal — is assertable
// without a cluster.
func kvGetResult(key string, value []byte, version, created, modified, lease int64) view.View {
	leaseText := ""
	if lease != 0 {
		leaseText = leaseID(lease)
	}
	return view.KeyValue{
		Pairs: []view.Pair{
			{Key: "key", Value: plugin.ListedName(key)},
			valueLine(value),
			{Key: "size", Value: format.Bytes(len(value))},
			{Key: "version", Value: strconv.FormatInt(version, 10)},
			{Key: "created revision", Value: strconv.FormatInt(created, 10)},
			{Key: "modified revision", Value: strconv.FormatInt(modified, 10)},
			{Key: "lease", Value: leaseText},
		},
	}
}
