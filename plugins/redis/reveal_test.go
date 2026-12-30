package main

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lineOf is the line of a page under the name key.
func lineOf(t *testing.T, page view.KeyValue, key string) view.Pair {
	t.Helper()
	for _, p := range page.Pairs {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("no line %q in %+v", key, page.Pairs)
	return view.Pair{}
}

// What a key holds was written by somebody else, and so were the names of a
// hash's fields. A host grades a line by its words, so a job whose state is
// "failed" was drawn as a failure of the page's, and a session kept as JSON was
// one long line of text: the page says the value is nobody's verdict, and names
// the language it is written in. The value itself is what a pipe and an agent
// get, so it is the one the server holds, to the byte.
func TestAStoredValueIsGradedByNothingAndDrawnInItsLanguage(t *testing.T) {
	for value, syntax := range map[string]string{
		"failed":                        "",
		"expired 3 days ago":            "",
		`{"user":42,"roles":["admin"]}`: "json",
		"name: shop\nreplicas: 3\n":     "yaml",
	} {
		srv := newFakeServer(t, map[string]string{
			"TYPE one": "+string\r\n", "TTL one": ":-1\r\n", "GET one": bulk(value),
			"TYPE many": "+hash\r\n", "TTL many": ":-1\r\n", "HGETALL many": array(bulk("state"), bulk(value)),
		})
		for key, line := range map[string]string{"one": "value", "many": "field state"} {
			v, err := run(t, "redis.key.get", srv, map[string]any{"key": key})
			if err != nil {
				t.Fatal(err)
			}
			p := lineOf(t, v.(view.KeyValue), line)
			if p.Value != value {
				t.Errorf("%s: %q came back as %q", line, value, p.Value)
			}
			if p.Status != view.GradePlain {
				t.Errorf("%s: %q is graded %q by the page, want a line nothing grades", line, value, p.Status)
			}
			if p.Syntax != syntax {
				t.Errorf("%s: %q is drawn as %q, want %q", line, value, p.Syntax, syntax)
			}
		}
	}
}

// Enter opens the page of what is under the cursor, in the listing and in the tree,
// and asks nothing, since it shows nothing the key holds. The other key reveals that
// and asks in the footer first: the call shows a session or a token on a screen
// somebody may be sharing, and changes nothing that would have to be undone.
func TestTheKeyOnAListedKeyRevealsIt(t *testing.T) {
	declared := map[string]plugin.Capability{}
	for _, c := range Plugin().Capabilities {
		declared[c.ID] = c
	}
	for id, source := range map[string]plugin.ActionSource{
		"redis.key.list": plugin.ActionRow,
		"redis.key.tree": plugin.ActionNode,
	} {
		want := []plugin.Action{
			{Key: "enter", Label: "show", Target: "redis.key.show", Source: source, Bare: true},
			{Key: "v", Label: "reveal", Target: "redis.key.get", Source: source, Confirm: true},
		}
		if got := declared[id].Actions; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: actions = %+v, want %+v", id, got, want)
		}
	}

	// The key asks for nothing the row does not carry: the one input
	// redis.key.get requires is the column of its own name, holding the key as
	// the server has it and not as the listing draws it. The row that says the
	// listing stopped is no key and names none.
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"), array(bulk(oddName), bulk("zz"))),
		"TYPE " + oddName:          "+string\r\n", "TTL " + oddName: ":-1\r\n",
	})
	v, err := run(t, "redis.key.list", srv, map[string]any{"limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	for _, f := range declared["redis.key.get"].Inputs {
		if !f.Required {
			continue
		}
		col := -1
		for i, c := range tbl.Columns {
			if strings.EqualFold(c.Name, f.Name) {
				col = i
			}
		}
		if col < 0 || tbl.Value(0, col) != oddName || tbl.Value(1, col) != "" {
			t.Errorf("the rows do not give redis.key.get its %q: %+v %q", f.Name, tbl.Columns, tbl.Values)
		}
	}
}

// A node of the tree is one segment of a key, so the key on it is what the tree
// knows and the label does not say: the whole key, as the server holds it. A
// level is not a key. A doubled separator is part of a key's name and no level
// of the tree, so two keys can be drawn at one leaf, and revealing either would
// be a guess: that leaf says it is two and opens neither.
func TestALeafOfTheTreeKnowsItsWholeKey(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"), array(bulk("user:42"), bulk("user:42:"+oddName),
			bulk("job:7"), bulk("job::7"), bulk(":lead"))),
	})
	v, err := run(t, "redis.key.tree", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	details := map[string]string{}
	var walk func(string, []view.Node)
	walk = func(at string, nodes []view.Node) {
		for _, n := range nodes {
			got[at+n.Label], details[at+n.Label] = n.Ref, n.Detail
			walk(at+n.Label, n.Children)
		}
	}
	walk("", v.(view.Tree).Roots[0].Children)
	want := map[string]string{
		"user:": "", "user:42": "user:42", "user:42:": "", "user:42:" + oddShown: "user:42:" + oddName,
		"job:": "", "job:7": "", "lead": ":lead",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the nodes open %q\nwant           %q", got, want)
	}
	if !strings.Contains(details["job:7"], "2 keys") {
		t.Errorf("the leaf of two keys says %q", details["job:7"])
	}
}

// An application keeps what it likes under a key, a compressed page or a
// serialised object as often as a text, and an answer carries text: a value
// holding a byte that is no character of one failed the whole call, with an
// error about the plugin's transport that said nothing of the key. It is
// written out instead, every byte of it, and a line that says so is no line a
// program reads a text from.
func TestAValueThatIsNotTextIsWrittenOut(t *testing.T) {
	const packed = "\x80\x04\x95caf\xe9 au lait\x00"
	written := strconv.Quote(packed)
	srv := newFakeServer(t, map[string]string{
		"TYPE one": "+string\r\n", "TTL one": ":-1\r\n", "GET one": bulk(packed),
		"TYPE hash": "+hash\r\n", "TTL hash": ":-1\r\n", "HGETALL hash": array(bulk("page"), bulk(packed), bulk("n"), bulk("3")),
		"TYPE list": "+list\r\n", "TTL list": ":-1\r\n", "LRANGE list 0 100": array(bulk("text"), bulk(packed)), "LLEN list": ":2\r\n",
		"TYPE set": "+set\r\n", "TTL set": ":-1\r\n", "SRANDMEMBER set 101": array(bulk("text"), bulk(packed)), "SCARD set": ":2\r\n",
		"TYPE zset": "+zset\r\n", "TTL zset": ":-1\r\n",
		"ZRANGE zset 0 100 WITHSCORES": array(bulk("text"), bulk("1"), bulk(packed), bulk("2")), "ZCARD zset": ":2\r\n",
	})
	get := func(key string) view.View {
		t.Helper()
		v, err := run(t, "redis.key.get", srv, map[string]any{"key": key})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	for key, line := range map[string]string{"one": "value", "hash": "field page"} {
		page := get(key).(view.KeyValue)
		for _, p := range page.Pairs {
			if p.Key == line {
				t.Errorf("%s: what is no text is shown as the text %q", key, p.Value)
			}
		}
		if p := lineOf(t, page, line+" (escaped)"); p.Value != written || p.Status != view.GradePlain {
			t.Errorf("%s: %s, graded %q, want %s and no grade", key, p.Value, p.Status, written)
		}
	}
	if p := lineOf(t, get("hash").(view.KeyValue), "field n"); p.Value != "3" {
		t.Errorf("the text beside it is %q", p.Value)
	}

	for key, want := range map[string][]string{
		"list": {"text", written},
		"set":  {"text", written},
		"zset": {"text (1)", written + " (2)"},
	} {
		tbl := sectionOf(t, get(key).(view.Sections), "members").(view.Table)
		for i, row := range tbl.Rows {
			if row[0] != want[i] || !utf8.ValidString(row[0]) {
				t.Errorf("%s: member %d is %q, want %q", key, i, row[0], want[i])
			}
		}
	}
}
