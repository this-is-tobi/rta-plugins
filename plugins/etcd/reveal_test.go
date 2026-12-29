package main

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"go.etcd.io/etcd/api/v3/mvccpb"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// valuePair is the line of the page a key's value is on.
func valuePair(t *testing.T, value string) view.Pair {
	t.Helper()
	page := kvGetResult("/config/app", []byte(value), 1, 1, 1, 0).(view.KeyValue)
	for _, p := range page.Pairs {
		if p.Key == "value" {
			return p
		}
	}
	t.Fatalf("no line for the value in %+v", page.Pairs)
	return view.Pair{}
}

// What a key holds was written by somebody else. A host grades a line by its
// words, so a key holding "failed" was drawn as a failure of the page's, and a
// document was one long line of text: the page says the value is nobody's
// verdict, and names the language it is written in. The value itself is what a
// pipe and an agent get, so it is the one etcd holds, to the byte.
func TestAStoredValueIsGradedByNothingAndDrawnInItsLanguage(t *testing.T) {
	for value, syntax := range map[string]string{
		"failed":                       "",
		"expired 3 days ago":           "",
		`{"replicas":3,"zone":"eu-1"}`: "json",
		"[1, 2]":                       "json",
		"name: shop\nreplicas: 3\n":    "yaml",
	} {
		p := valuePair(t, value)
		if p.Value != value {
			t.Errorf("%q came back as %q", value, p.Value)
		}
		if p.Status != view.GradePlain {
			t.Errorf("%q is graded %q by the page, want a line nothing grades", value, p.Status)
		}
		if p.Syntax != syntax {
			t.Errorf("%q is drawn as %q, want %q", value, p.Syntax, syntax)
		}
	}
}

// One key reveals what is under the cursor, in the listing and in the tree, and
// asks in the footer first: the call shows a secret on a screen somebody may be
// sharing, and changes nothing that would have to be undone.
func TestTheKeyOnAListedKeyRevealsIt(t *testing.T) {
	for id, source := range map[string]plugin.ActionSource{
		"etcd.kv.list": plugin.ActionRow,
		"etcd.kv.tree": plugin.ActionNode,
	} {
		want := []plugin.Action{{Key: "v", Label: "reveal", Target: "etcd.kv.get", Source: source, Confirm: true}}
		if got := capabilityOf(t, id).Actions; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: actions = %+v, want %+v", id, got, want)
		}
	}

	// The key asks for nothing the row does not carry: the one input
	// etcd.kv.get requires is the column of its own name, holding the key as
	// etcd has it and not as the listing draws it.
	tbl := kvListTable([]*mvccpb.KeyValue{{Key: []byte(oddName), Version: 1}}, 10, plugin.SurfaceTUI)
	for _, f := range capabilityOf(t, "etcd.kv.get").Inputs {
		if !f.Required {
			continue
		}
		col := -1
		for i, c := range tbl.Columns {
			if strings.EqualFold(c.Name, f.Name) {
				col = i
			}
		}
		if col < 0 || tbl.Value(0, col) != oddName {
			t.Errorf("a row does not give etcd.kv.get its %q: %+v %q", f.Name, tbl.Columns, tbl.Values)
		}
	}
}

// A node of the tree is one segment of a key, so the key on it is what the tree
// knows and the label does not say: the whole key, as etcd holds it, whatever
// prefix the tree was asked for. A level is not a key.
func TestALeafOfTheTreeKnowsItsWholeKey(t *testing.T) {
	kvs := []*mvccpb.KeyValue{
		{Key: []byte("/config/app/" + oddName)},
		{Key: []byte("/config/app/replicas")},
		{Key: []byte("/config/app/replicas/max")},
	}
	for _, tc := range []struct {
		prefix string
		levels []string
	}{
		{"", []string{"config/", "app/"}},
		{"/config/", []string{"app/"}},
		{"/config/a", []string{"pp/"}},
	} {
		roots := keyTree(kvs, tc.prefix, 100, 9, plugin.SurfaceTUI).Roots
		app := child(t, roots[0].Children, tc.levels...)
		for label, key := range map[string]string{
			listedOdd:  "/config/app/" + oddName,
			"replicas": "/config/app/replicas",
		} {
			if got := child(t, app.Children, label).Ref; got != key {
				t.Errorf("under %q, %s is the key %q, want %q", tc.prefix, label, got, key)
			}
		}
		level := child(t, app.Children, "replicas/")
		if roots[0].Ref != "" || app.Ref != "" || level.Ref != "" {
			t.Errorf("under %q a level is offered as a key: %q, %q, %q", tc.prefix, roots[0].Ref, app.Ref, level.Ref)
		}
		if got := child(t, level.Children, "max").Ref; got != "/config/app/replicas/max" {
			t.Errorf("under %q, replicas/max is the key %q", tc.prefix, got)
		}
	}
}

// A doubled or a trailing slash is part of a key's name and no level of the
// tree, so two keys can be drawn at one leaf. Which one a person means is not
// on the screen, and revealing either would be a guess: the leaf says it is two
// keys, and there is no key to press on it.
func TestALeafThatIsTwoKeysOffersNeither(t *testing.T) {
	root := treeFrom(t, 6, "/a/b", "/a//b", "/a/c/", "/a/d")
	b := child(t, root.Children, "a/", "b")
	if b.Ref != "" {
		t.Errorf("the leaf of two keys opens %q", b.Ref)
	}
	if !strings.Contains(b.Detail, "2 keys") {
		t.Errorf("the leaf of two keys says %q", b.Detail)
	}
	if c := child(t, root.Children, "a/", "c"); c.Ref != "/a/c/" || c.Detail != `the key is "/a/c/"` {
		t.Errorf("a key that ends in a slash is %q, %q", c.Ref, c.Detail)
	}
}

// A Kubernetes cluster keeps its objects in etcd as protobuf, and an answer
// carries text: a value holding a byte that is no character of one failed the
// whole call, with an error about the plugin's transport that said nothing of
// the key. It is written out instead, every byte of it, on a line that says so
// and not on the one a program reads a text from.
func TestAValueThatIsNotTextIsWrittenOut(t *testing.T) {
	for _, value := range []string{"k8s\x00\n\x0c\n\x02v1\x12\x06Secret\xff\xfe", "caf\xe9", "\x00"} {
		page := kvGetResult("/registry/x", []byte(value), 1, 1, 1, 0).(view.KeyValue)
		written := ""
		for _, p := range page.Pairs {
			if !utf8.ValidString(p.Value) {
				t.Errorf("%s of %q does not cross to the host: %q", p.Key, value, p.Value)
			}
			switch p.Key {
			case "value":
				t.Errorf("%q is shown as the text %q", value, p.Value)
			case "value (escaped)":
				written = p.Value
				if p.Status != view.GradePlain {
					t.Errorf("the value is graded %q", p.Status)
				}
			}
		}
		if back, err := strconv.Unquote(written); err != nil || back != value {
			t.Errorf("%q is written out as %s, which reads back as %q", value, written, back)
		}
	}
}

// A cursor is text as well, so a page that ends on a key that is not carries
// none: it failed the listing of every key before it. The warning still says
// where the page stopped, and what to do instead.
func TestAPageThatEndsOnAKeyThatIsNotTextIsStillShown(t *testing.T) {
	kvs := []*mvccpb.KeyValue{{Key: []byte("/bin/\xff"), Version: 1}, {Key: []byte("/c"), Version: 1}}
	for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI, plugin.SurfaceMCP} {
		tbl := kvListTable(kvs, 1, sf)
		if tbl.Page != nil && !utf8.ValidString(tbl.Page.Next) {
			t.Errorf("%s: the page carries the cursor %q", sf, tbl.Page.Next)
		}
		if len(tbl.Warnings) != 1 {
			t.Fatalf("%s: warnings = %+v, want the one that says it stopped", sf, tbl.Warnings)
		}
		if w := tbl.Warnings[0]; !utf8.ValidString(w.Message+w.Hint) || !strings.Contains(w.Message, `"/bin/\xff"`) {
			t.Errorf("%s: %q, %q", sf, w.Message, w.Hint)
		}
		// `after` is not a way on: the host takes no input that is not text.
		if hint := tbl.Warnings[0].Hint; strings.Contains(hint, "after") || !strings.Contains(hint, "limit") {
			t.Errorf("%s: the hint is %q, want the ways on that work", sf, hint)
		}
	}
}
