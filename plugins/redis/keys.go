package main

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The keyspace, and the line drawn through it.
//
// redis.key.list and redis.key.tree return key names, types and TTLs.
// redis.key.show adds what the server says about one key: its size, its idle time.
// redis.key.get returns what a key holds, and it is the only capability here
// that does — so it is a write, and it needs a grant naming the key.
//
// Names are walked with SCAN, never KEYS: KEYS blocks the server for the
// whole walk, which on a large keyspace is an outage a listing caused.

const (
	maxKeys      = 1000
	maxTreeNodes = 500
	// scanBatch is the COUNT hint per SCAN call. Redis treats it as a hint
	// and may return more or fewer; the bound that matters is maxKeys.
	scanBatch = 200
	// maxValueItems bounds a collection value. A list with a million entries
	// is a value, and it is not an answer.
	maxValueItems = 100
)

// maxScans is how many SCAN calls one walk makes before it stops waiting for
// the cursor to come back to 0: twenty million keys, at scanBatch each.
//
// **Only the server says a walk is over.** One that hands out a cursor for
// ever, as a proxy that loses track of whose it was does, had a listing ask it
// for ever, and a pattern nothing matches never reaches the limit that would
// have ended it. The bound is a number and not the size of the keyspace, which
// is the word of the same server, and a command an ACL user may be refused.
//
// A variable for the tests alone.
var maxScans = 100_000

func patternField() plugin.Field {
	return plugin.Field{Name: "pattern", Type: plugin.String, Positional: true, Default: "*",
		Help: "glob to match key names against (user:* , *:session); * walks the whole keyspace"}
}

func keyListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "redis.key.list",
		Title:    "Keys",
		Summary:  "Key names matching a pattern — never their contents",
		Keywords: []string{"keys", "scan", "glob", "ls"},
		Examples: []plugin.Example{
			{Title: "the session keys", Inputs: map[string]any{"pattern": "session:*", "limit": 50}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Names, types and time to live for every key matching a glob, walked with " +
			"SCAN so the server keeps answering everybody else while it runs.\n\n" +
			"Never a value: this is the read tier, and redis.key.get is where contents live. " +
			"Bounded, and it says when it stopped — a listing that quietly ended at a " +
			"thousand reads exactly like a keyspace with a thousand keys in it.",
		Actions: keysOnAKey(plugin.ActionRow),
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *client) (view.View, error) {
				return keyListView(ctx, c, req)
			})
		},
	}, patternField(),
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "key.list.limit", Default: 200, Min: 1, Max: maxKeys,
			Help: "how many keys to return"})
}

// keysOnAKey are the keys on a key under the cursor, on the two capabilities that show
// names only. Enter opens its page, which discloses nothing. v shows what it holds, and
// says what it is about to do in the footer and does it on enter: a value is a session or
// a token as often as not, and one put on a shared screen by a finger that slipped is not
// taken back.
func keysOnAKey(from plugin.ActionSource) []plugin.Action {
	return []plugin.Action{
		{Key: "enter", Label: "show", Target: "redis.key.show", Source: from, Bare: true},
		{Key: "v", Label: "reveal", Target: "redis.key.get", Source: from, Confirm: true},
	}
}

// walkEnd is what ended a walk of the keyspace.
type walkEnd int

const (
	walkedWhole   walkEnd = iota // the cursor came back to 0
	walkedToLimit                // as many keys as were asked for, and there are more
	walkedNoEnd                  // maxScans calls, and the cursor never came back
)

// unfinished is what a listing says of a walk that ended at maxScans. The keys
// met are answered beside it: they are there, whatever else is.
func unfinished() view.Error {
	return view.Error{Code: "redis.scan.unfinished",
		Message: fmt.Sprintf("stopped after %d SCAN calls, and the server had not said the keyspace was walked to its end; "+
			"there may be more keys", maxScans),
		Hint: "`redis-cli --scan` walks a keyspace larger than this; if it does not end either, the server, or a proxy " +
			"in front of it, never returns the cursor to 0"}
}

// scanKeys walks SCAN until the cursor comes back to 0, limit is reached or
// maxScans calls were made, and reports which of the three stopped it.
//
// A key SCAN returns again is skipped: what SCAN promises is that every key
// present for the whole walk comes back at least once, and a repeat counted
// as a key of its own inflated every count drawn from it and spent the limit
// on keys already held. The keys are sorted whichever stopped the walk, so a
// list cut short reads in the order a whole one does.
func scanKeys(ctx context.Context, c *client, pattern string, limit int) (keys []string, end walkEnd, verr *view.Error) {
	cursor := "0"
	seen := map[string]bool{}
	for range maxScans {
		r, err := c.do(ctx, "SCAN", cursor, "MATCH", pattern, "COUNT", strconv.Itoa(scanBatch))
		if err != nil {
			return nil, walkedWhole, classify(err, c.addr, c.req)
		}
		if len(r.items) != 2 {
			return nil, walkedWhole, view.Errorf("redis.scan.malformed", "%s answered SCAN with %s, want 2", c.reached, format.CountOf(len(r.items), "item"))
		}
		for _, k := range r.items[1].strings() {
			if seen[k] {
				continue
			}
			if len(keys) == limit {
				sort.Strings(keys)
				return keys, walkedToLimit, nil
			}
			seen[k] = true
			keys = append(keys, k)
		}
		cursor = r.items[0].text()
		if cursor == "0" {
			sort.Strings(keys)
			return keys, walkedWhole, nil
		}
	}
	sort.Strings(keys)
	return keys, walkedNoEnd, nil
}

func keyListView(ctx context.Context, c *client, req plugin.Request) (view.View, error) {
	limit := req.Int("limit")
	keys, end, verr := scanKeys(ctx, c, req.String("pattern"), limit)
	if verr != nil {
		return nil, verr
	}
	t := view.Table{Columns: []view.Column{
		{Name: "Key", Kind: view.KindName},
		{Name: "Type"},
		{Name: "TTL"},
	}}
	for _, k := range keys {
		typ, err := c.do(ctx, "TYPE", k)
		if err != nil {
			return nil, classify(err, c.addr, c.req)
		}
		ttl, err := c.do(ctx, "TTL", k)
		if err != nil {
			return nil, classify(err, c.addr, c.req)
		}
		t.Add(view.Name(k), view.Plain(typ.text()), view.Plain(ttlText(ttl.num)))
	}
	t.Empty = "no keys match " + quotedName(req.String("pattern"))
	switch end {
	case walkedWhole:
		t.Total = len(t.Rows)
		return t, nil
	case walkedNoEnd:
		t.More = true
		t.Empty = "no key met matches " + quotedName(req.String("pattern"))
		t.Warnings = append(t.Warnings, unfinished())
		return t, nil
	}
	// A listing that quietly ended at the limit reads exactly like a keyspace
	// that size. More says it goes on to what reads the answer without reading
	// the sentence, and the key that asks for more rows goes by it
	// (view.Table.More); no Total, the keys listed not being all of them. A
	// warning and not a row: a row standing in for the rest was counted with
	// the keys, and was one of them to whatever read the rows.
	sf := req.Surface()
	hint := "narrow the pattern or raise " + sf.InputName("limit") + ", up to " + strconv.Itoa(maxKeys)
	if limit >= maxKeys {
		hint = "narrow the pattern; " + strconv.Itoa(maxKeys) + " is the most one call lists"
	}
	t.More = true
	t.Warnings = append(t.Warnings, view.Error{Code: "redis.key.list.partial",
		Message: "stopped at " + format.CountOf(limit, "key") + "; there are more", Hint: hint})
	return t, nil
}

// quotedName is a key as a message names it: in quotes, as %q always put it,
// and in ListedName's spelling when the key holds a character a reader would
// not see as itself — a Braille blank or a zero-width mark, which %q leaves
// as they are, so that "prod" and a "prod" with one after it read alike.
func quotedName(name string) string {
	if listed := plugin.ListedName(name); listed != name {
		return listed
	}
	return strconv.Quote(name)
}

func ttlText(ttl int64) string {
	switch {
	case ttl == -1:
		return "no expiry"
	case ttl == -2:
		return "gone"
	case ttl < 0:
		return ""
	default:
		return span(time.Duration(ttl) * time.Second)
	}
}

func keyTreeCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "redis.key.tree",
		Summary:  "The shape of the keyspace in one call — names only",
		Keywords: []string{"hierarchy", "namespaces", "structure", "ls"},
		Examples: []plugin.Example{
			{Title: "the keyspace two levels deep", Inputs: map[string]any{"depth": 2}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Redis keys are flat, and everybody names them as paths anyway: " +
			"user:42:session is a hierarchy that only the separator makes visible. This " +
			"walks a pattern once and draws it, with a count at every level.\n\n" +
			"Names and counts only, never a value. Same read tier as redis.key.list.",
		Actions: keysOnAKey(plugin.ActionNode),
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *client) (view.View, error) {
				return keyTreeView(ctx, c, req)
			})
		},
	}, patternField(),
		plugin.Field{Name: "separator", Type: plugin.String, Config: "separator", Default: ":",
			Help: "the character that separates levels in key names"},
		plugin.Field{Name: "depth", Short: "d", Type: plugin.Int, Config: "depth", Default: 4, Min: 1, Max: 20,
			Help: "how many levels to expand"},
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "key.tree.limit", Default: maxKeys, Min: 1, Max: 100000,
			Help: "how many keys to walk before stopping"})
}

func keyTreeView(ctx context.Context, c *client, req plugin.Request) (view.View, error) {
	limit := req.Int("limit")
	keys, end, verr := scanKeys(ctx, c, req.String("pattern"), limit)
	if verr != nil {
		return nil, verr
	}
	sep := req.String("separator")
	if sep == "" {
		sep = ":"
	}
	root := &treeNode{}
	for _, k := range keys {
		parts := splitKey(k, sep)
		if len(parts) == 0 {
			// A key of separators alone has no segment to stand under: it was
			// counted at the top and drawn nowhere.
			parts = []string{k}
		}
		root.insert(parts, k)
	}
	w := &treeRender{maxDepth: req.Int("depth"), sep: sep, sf: req.Surface()}
	children := w.expand(root)
	detail := format.CountOf(root.keys, "key")
	switch {
	case end == walkedToLimit:
		detail += fmt.Sprintf(" — stopped at %d; narrow the pattern or raise %s", limit, req.Surface().InputName("limit"))
	case w.stopped != "":
		detail += " — " + w.stopped
	}
	t := view.Tree{Roots: []view.Node{{Label: req.String("pattern"), Detail: detail, Children: children}}}
	if end == walkedNoEnd {
		t.Warnings = append(t.Warnings, unfinished())
	}
	return t, nil
}

func splitKey(key, sep string) []string {
	parts := strings.Split(key, sep)
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// treeNode is one level. key is the whole key that ends here, as the server
// holds it: the segments down to a leaf do not spell it, since an empty one is
// dropped.
type treeNode struct {
	children map[segment]*treeNode
	keys     int
	key      string
}

// segment is one level's name, and whether a key ends there. A key that is
// also a level (user:42 beside user:42:sessions) is two children of one name: keyed by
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
	sep      string
	nodes    int
	stopped  string
	sf       plugin.Surface
}

// above is the segments of the levels over n.
func (w *treeRender) expand(n *treeNode, above ...string) []view.Node {
	depth := len(above) + 1
	segs := make([]segment, 0, len(n.children))
	for s := range n.children {
		segs = append(segs, s)
	}
	sort.Slice(segs, func(i, j int) bool {
		if segs[i].leaf != segs[j].leaf {
			return segs[j].leaf
		}
		return segs[i].name < segs[j].name
	})
	var out []view.Node
	for _, s := range segs {
		if w.nodes >= maxTreeNodes {
			w.stopped = fmt.Sprintf("stopped at %d nodes; narrow the pattern", maxTreeNodes)
			return append(out, view.Node{Label: "…", Detail: w.stopped})
		}
		w.nodes++
		c := n.children[s]
		// The segment is the name a stranger chose and the separator is the
		// caller's, so only the segment is quoted: a folder reads `"odd\x1b":`
		// and stays a folder, as fs's tree draws one.
		listed := plugin.ListedName(s.name)
		if s.leaf {
			leaf := view.Node{Label: listed, Ref: c.key}
			if spelled := strings.Join(append(slices.Clone(above), s.name), w.sep); spelled != c.key {
				// The way down to the leaf is not its key where a segment is
				// empty: `trail:` reads trail, which is another key or none.
				leaf.Detail = "the key is " + quotedName(c.key)
			}
			if c.keys > 1 {
				// job:7 and job::7 are two keys and one leaf. Nothing on the
				// screen says which of them a person means, so the leaf says it
				// is two and neither is offered.
				leaf = view.Node{Label: listed, Detail: format.CountOf(c.keys, "key") + " that differ only in their separators"}
			}
			out = append(out, leaf)
			continue
		}
		node := view.Node{Label: listed + w.sep, Detail: format.CountOf(c.keys, "key")}
		if depth >= w.maxDepth {
			node.Detail += " — not expanded, raise " + w.sf.InputName("depth")
		} else {
			node.Children = w.expand(c, append(slices.Clone(above), s.name)...)
		}
		out = append(out, node)
	}
	return out
}

func keyGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "redis.key.get",
		Summary:  "What one key holds",
		Keywords: []string{"value", "hash", "string", "session", "secret"},
		Examples: []plugin.Example{
			{Title: "one key's value", Inputs: map[string]any{"key": "session:42"}},
		},
		// Write, and it needs a grant naming it, for what it discloses rather
		// than what it changes: a session store keeps tokens, a cache keeps
		// whatever the application put there, and "read any key" is "read
		// any of that". NeedsGrant is available because this names exactly
		// one key, so a grant can name it too.
		Safety:     plugin.Write,
		NeedsGrant: true,
		Idempotent: true,
		Scope:      "key",
		// The call whose answer is the value: it says so, and the value comes
		// back as stored. The grant naming the key is the control, and a mask on
		// top of it was a grant that bought an agent ••••••.
		Reveals: true,
		Description: "The value at one key, whatever its type: a string as itself, a hash as " +
			"its fields, a list, set or sorted set as its members, a stream as its newest entries " +
			"with the consumer groups that read it — bounded, and it says when it stopped.\n\n" +
			"**What it holds comes back as stored, on every surface** — the field values of a hash or a " +
			"stream and a collection's members included, none of it masked, and an agent holding a grant for " +
			"the key has it in its context from then on. The read tier — redis.key.list, redis.key.tree " +
			"and redis.key.show — shows names, types, sizes and TTLs instead, which is usually the question " +
			"and costs none of this.\n\n" +
			"A value that is not text, a compressed page or a serialised object, is written in " +
			"double quotes with every byte that is no character of a text spelled out, as in " +
			"\\xff, and its line ends in `(escaped)`.\n\n" +
			"**Classified write for what it discloses, not what it changes.** A session store " +
			"keeps tokens and a cache keeps whatever the application cached, so reading an " +
			"arbitrary key can be reading somebody's session.",
		Agent: "The value at one key, whatever its type: a string as itself, a hash as its fields, a list, set " +
			"or sorted set as its members, a stream as its newest entries and its consumer groups; bounded, and " +
			"it says when it stopped. `key` is the exact key. " +
			"Needs a grant naming the key.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *client) (view.View, error) {
				v, err := keyGetView(ctx, c, req)
				return v, keyDrawing(ctx, c, req, "redis.key.get").Answer(err, req)
			})
		},
	}, plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true,
		Help: "the exact key to read"})
}

// keyDrawing answers the refusal of capability id, redis.key.get or redis.key.show, that
// the server holds no key by the name it was given, when the name is a list's drawing of
// a key the server does hold, with the call on that key (plugin.Drawing).
//
// The look is EXISTS on the key the drawing decodes to, which the call never
// named. It tells the caller nothing new: redis.key.list shows every key's
// name at the read tier, with no grant, and the call it hands over to
// redis.key.get needs the grant naming that key the call on the drawing needed
// for its own.
func keyDrawing(ctx context.Context, c *client, req plugin.Request, id string) plugin.Drawing {
	return plugin.Drawing{
		Code: "redis.key.notfound", Input: "key", What: "key",
		Exists: func(name string) bool {
			r, err := c.do(ctx, "EXISTS", name)
			return err == nil && r.num > 0
		},
		Retry: func(name string) string {
			return c.sf.Call(id,
				append([]plugin.Arg{{Name: "key", Value: name, Positional: true}}, reachArgs(req)...)...)
		},
	}
}

func keyGetView(ctx context.Context, c *client, req plugin.Request) (view.View, error) {
	key := req.String("key")
	typ, err := c.do(ctx, "TYPE", key)
	if err != nil {
		return nil, classify(err, c.addr, c.req)
	}
	ttl, err := c.do(ctx, "TTL", key)
	if err != nil {
		return nil, classify(err, c.addr, c.req)
	}
	pairs := []view.Pair{
		{Key: "key", Value: plugin.ListedName(key)},
		{Key: "type", Value: typ.text()},
		{Key: "ttl", Value: ttlText(ttl.num)},
	}
	var value string
	switch typ.text() {
	case "none":
		return nil, noKey(c, req, key)
	case "string":
		r, err := c.do(ctx, "GET", key)
		if err != nil {
			return nil, classify(err, c.addr, c.req)
		}
		value = r.text()
		pairs = append(pairs, view.Pair{Key: "size", Value: format.Bytes(len(value))})
	case "hash":
		r, err := c.do(ctx, "HGETALL", key)
		if err != nil {
			return nil, classify(err, c.addr, c.req)
		}
		kv := r.pairs()
		pairs = append(pairs, view.Pair{Key: "fields", Value: strconv.Itoa(len(kv))})
		for i, p := range kv {
			if i == maxValueItems {
				pairs = append(pairs, view.Pair{Key: "…", Value: format.CountOf(len(kv)-maxValueItems, "more field") + " not shown"})
				break
			}
			pairs = append(pairs, valueLine("field "+plugin.ListedName(p[0]), p[1]))
		}
		return view.KeyValue{Pairs: pairs}, nil
	case "list":
		r, err := c.do(ctx, "LRANGE", key, "0", strconv.Itoa(maxValueItems))
		if err != nil {
			return nil, classify(err, c.addr, c.req)
		}
		return collectionView(pairs, members(r), c.count(ctx, "LLEN", key)), nil
	case "set":
		r, err := c.do(ctx, "SRANDMEMBER", key, strconv.Itoa(maxValueItems+1))
		if err != nil {
			return nil, classify(err, c.addr, c.req)
		}
		return collectionView(pairs, members(r), c.count(ctx, "SCARD", key)), nil
	case "zset":
		r, err := c.do(ctx, "ZRANGE", key, "0", strconv.Itoa(maxValueItems), "WITHSCORES")
		if err != nil {
			return nil, classify(err, c.addr, c.req)
		}
		items := make([]string, 0, len(r.items)/2)
		for _, p := range r.pairs() {
			items = append(items, written(p[0])+" ("+p[1]+")")
		}
		return collectionView(pairs, items, c.count(ctx, "ZCARD", key)), nil
	case "stream":
		return streamView(ctx, c, key, pairs)
	default:
		return nil, view.Errorf("redis.key.type", "%s is a %s, which this does not render", quotedName(key), typ.text()).
			WithHint("modules' own types need their own client")
	}
	pairs = append(pairs, valueLine("value", value))
	return view.KeyValue{Pairs: pairs}, nil
}

// noKey is the refusal of a key the server does not hold.
func noKey(c *client, req plugin.Request, key string) *view.Error {
	return view.Errorf("redis.key.notfound", "no key %s on %s", quotedName(key), c.reached).
		WithHint("`" + c.sf.Call("redis.key.list", append([]plugin.Arg{
			{Name: "pattern", Value: plugin.Placeholder("pattern"), Positional: true}}, reachArgs(req)...)...) +
			"` shows what exists").WithInput("key")
}

// valueLine is the line of a stored value, a key's own or a field's: the text
// itself, or, where it is not one, the bytes written out.
//
// An answer carries text: a string holding a byte that is no character of one is
// refused on its way to the host, and the whole page with it. The other name on
// the line is what keeps a program from taking the writing for the value.
func valueLine(name, value string) view.Pair {
	if format.PlainText([]byte(value)) {
		return view.Stored(name, value)
	}
	return view.Pair{Key: name + " (escaped)", Value: written(value), Status: view.GradePlain}
}

// written is a stored value as text: itself, or its bytes in double quotes, as
// redis-cli shows them, where it is not one. A member of a list that is that very
// spelling reads the same, since a row has no name to tell them apart as a line has.
func written(value string) string {
	if format.PlainText([]byte(value)) {
		return value
	}
	return strconv.Quote(value)
}

// members is what a list or a set answered with, each as text.
func members(r reply) []string {
	out := r.strings()
	for i, m := range out {
		out[i] = written(m)
	}
	return out
}

// count is how many members key has, by the command of its type, and 0 where the
// server does not say: a user may be let read a list and be refused its length.
func (c *client) count(ctx context.Context, command, key string) int64 {
	n, err := c.do(ctx, command, key)
	if err != nil {
		return 0
	}
	return n.num
}

// bound is what a key's answer says of how much of it is there: how many it holds,
// what is shown of them, and whether that is less than all. total is 0 where they
// were not counted.
type bound struct {
	says, shown string
	total       int64
	cut         bool
}

// boundOf holds read items, asked for with one past maxValueItems, against how many the
// server says there are.
//
// A total below the items read is no count of them (count), or one of a key that
// changed between the two calls. What was read is then all there is, or a part
// of more than was asked for.
func boundOf(read int, total int64, which, nouns string) bound {
	b := bound{total: total, cut: read > maxValueItems}
	if total < int64(read) {
		if b.cut {
			return bound{cut: true, says: fmt.Sprintf("more than %d", maxValueItems),
				shown: fmt.Sprintf("the %s %d %s are shown; there are more", which, maxValueItems, nouns)}
		}
		b.total = int64(read)
	}
	b.says = strconv.FormatInt(b.total, 10)
	b.shown = fmt.Sprintf("the %s %d of %d %s are shown", which, maxValueItems, b.total, nouns)
	return b
}

// collectionView is a list, set or sorted set: the metadata pairs, then the
// members as rows, bounded and honest about the bound.
func collectionView(meta []view.Pair, items []string, total int64) view.View {
	held := boundOf(len(items), total, "first", "members")
	if held.cut {
		items = items[:maxValueItems]
	}
	meta = append(meta, view.Pair{Key: "members", Value: held.says})
	t := view.Table{Columns: []view.Column{{Name: "Member"}}}
	for _, it := range items {
		t.Rows = append(t.Rows, []string{it})
	}
	t.Total = int(held.total)
	if held.cut {
		// Said beside the members, not as one of them.
		t.Warnings = append(t.Warnings, view.Error{Code: "redis.key.members.partial",
			Message: held.shown,
			Hint:    "redis-cli reads the rest"})
	}
	return view.Sections{Items: []view.Section{
		{ID: "key", Title: "key", View: view.KeyValue{Pairs: meta}},
		{ID: "members", Title: "members", View: t},
	}}
}
