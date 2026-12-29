package main

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A name a stranger chose is shown as it is when it reads as itself, and in
// quotes with each character a reader would not see written out when it does
// not. The odd one holds an escape sequence and a newline; the ordinary one a
// space and an accent, which is a name and not a hazard.
const (
	oddName   = "esc\x1b[31mred\nbreak"
	oddShown  = `"esc\u001b[31mred\nbreak"`
	plainName = "my key é"
)

func noRawControls(t *testing.T, where string, cells ...string) {
	t.Helper()
	for _, cell := range cells {
		if strings.ContainsAny(cell, "\x1b\n") {
			t.Errorf("%s = %q, want the escape and the newline written out", where, cell)
		}
	}
}

func TestAKeyListingShowsAnOddKeyQuotedAndAPlainOneAsItIs(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"), array(bulk(plainName), bulk(oddName))),
		"TYPE " + oddName:          "+string\r\n", "TTL " + oddName: ":-1\r\n",
		"TYPE " + plainName: "+hash\r\n", "TTL " + plainName: ":-1\r\n",
	})
	v, err := run(t, "redis.key.list", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	rows := tbl.Rows
	if len(rows) != 2 || rows[0][0] != oddShown || rows[1][0] != plainName {
		t.Fatalf("keys = %q, want %s and %s", []string{rows[0][0], rows[1][0]}, oddShown, plainName)
	}
	noRawControls(t, "key", rows[0][0], rows[1][0])
	// What a program reads, beside the drawing, is each key as Redis holds it:
	// read back off the drawing, the quoted spelling was another key, one
	// anybody who may write to the server can create.
	if got := keyValues(t, tbl); len(got) != 2 || got[0] != oddName || got[1] != plainName {
		t.Errorf("keys valued as %q, want %q and %q", got, oddName, plainName)
	}
}

// keyValues is the values of a key listing's first column, which says it holds
// names.
func keyValues(t *testing.T, tbl view.Table) []string {
	t.Helper()
	if kind := tbl.Columns[0].Kind; kind != view.KindName {
		t.Errorf("column %s is %q, want %q", tbl.Columns[0].Name, kind, view.KindName)
	}
	out := make([]string, len(tbl.Rows))
	for i := range tbl.Rows {
		out[i] = tbl.Value(i, 0)
	}
	return out
}

func TestAKeyTreeLabelsAnOddSegmentQuotedAndKeepsTheSeparatorOutside(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"), array(
			bulk(oddName+":tail\x1b[0m"), bulk(plainName+":é k"))),
	})
	v, err := run(t, "redis.key.tree", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	root := v.(view.Tree).Roots[0]
	if len(root.Children) != 2 {
		t.Fatalf("children = %+v", root.Children)
	}
	odd, plain := root.Children[0], root.Children[1]
	if odd.Label != oddShown+":" || len(odd.Children) != 1 || odd.Children[0].Label != `"tail\u001b[0m"` {
		t.Errorf("odd folder = %q with %+v, want %s: holding \"tail\\u001b[0m\"", odd.Label, odd.Children, oddShown)
	}
	if plain.Label != plainName+":" || len(plain.Children) != 1 || plain.Children[0].Label != "é k" {
		t.Errorf("plain folder = %q with %+v, want it as it was", plain.Label, plain.Children)
	}
}

// A hash field is shown under the name a reader can tell apart from its
// neighbours, which is the odd one quoted, and its value comes back as stored:
// redis.key.get is the reveal, and nothing on it is masked.
func TestAHashFieldAndTheKeyAreShownQuotedAndItsValueIsReturned(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"TYPE " + oddName: "+hash\r\n", "TTL " + oddName: ":-1\r\n",
		"HGETALL " + oddName: array(bulk(oddName), bulk("s3cret"), bulk(plainName), bulk("other-s3cret")),
	})
	v, err := run(t, "redis.key.get", srv, map[string]any{"key": oddName})
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	if got := pairValue(kv, "key"); got != oddShown {
		t.Errorf("key = %q, want %s", got, oddShown)
	}
	for field, want := range map[string]string{"field " + oddShown: "s3cret", "field " + plainName: "other-s3cret"} {
		if got := pairValue(kv, field); got != want {
			t.Errorf("%q = %q, want %q", field, got, want)
		}
	}
	if len(kv.Redacted) != 0 {
		t.Errorf("the reveal masks %v", kv.Redacted)
	}
}

func TestAKeyThatIsNotThereOrNotRenderedIsNamedQuoted(t *testing.T) {
	blank := "prod" + string(rune(0x2800))
	srv := newFakeServer(t, map[string]string{
		"TYPE " + oddName: "+none\r\n", "TTL " + oddName: ":-2\r\n",
		"TYPE " + plainName: "+none\r\n", "TTL " + plainName: ":-2\r\n",
		"TYPE " + blank: "+none\r\n", "TTL " + blank: ":-2\r\n",
		"TYPE vector:" + oddName: "+vectorset\r\n", "TTL vector:" + oddName: ":-1\r\n",
		"TYPE vector:" + blank: "+vectorset\r\n", "TTL vector:" + blank: ":-1\r\n",
		"TYPE vector:" + plainName: "+vectorset\r\n", "TTL vector:" + plainName: ":-1\r\n",
	})
	for _, tc := range []struct{ key, want string }{
		{oddName, "no key " + oddShown + " on "},
		{plainName, `no key "` + plainName + `" on `},
		{blank, `no key "prod\u2800" on `},
		{"vector:" + oddName, `"vector:esc\u001b[31mred\nbreak" is a vectorset`},
		{"vector:" + blank, `"vector:prod\u2800" is a vectorset`},
		{"vector:" + plainName, `"vector:` + plainName + `" is a vectorset`},
	} {
		_, err := run(t, "redis.key.get", srv, map[string]any{"key": tc.key})
		ve := view.AsError(err, "x")
		if !strings.Contains(ve.Message, tc.want) {
			t.Errorf("%q: message = %q, want %q in it", tc.key, ve.Message, tc.want)
		}
		noRawControls(t, "message", ve.Message)
	}
}

// %q leaves a character that draws as nothing as it is, and a key that ends
// in one reads as the key without it.
func TestAMessageQuotesAKeyThatDrawsAsNothingAsAListingDoes(t *testing.T) {
	for name, want := range map[string]string{
		"prod":          `"prod"`,
		plainName:       `"` + plainName + `"`,
		`say "hi"`:      `"say \"hi\""`,
		"prod\u2800":    `"prod\u2800"`,
		"prod\u200b":    `"prod\u200b"`,
		oddName:         oddShown,
		"":              `""`,
		" padded ":      `" padded "`,
		`"opens quoted`: `"\"opens quoted"`,
	} {
		if got := quotedName(name); got != want {
			t.Errorf("quotedName(%q) = %s, want %s", name, got, want)
		}
	}
}

// The slow log is the one listing where a stranger writes into it without
// being a client of the reader's: whoever runs a slow command chooses its
// arguments, and an admin reads them here.
func TestASlowlogCommandAndClientNameAreShownQuoted(t *testing.T) {
	entry := func(name string) string {
		return array(":1\r\n", ":1700000000\r\n", ":15000\r\n",
			array(bulk("SET"), bulk(oddName), bulk(plainName), bulk("v")),
			bulk("127.0.0.1:5000"), bulk(name))
	}
	for name, tc := range map[string]struct{ client, wantClient string }{
		"an odd client name":  {oddName, `127.0.0.1:5000 (` + oddShown + `)`},
		"a plain client name": {plainName, `127.0.0.1:5000 (` + plainName + `)`},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newFakeServer(t, map[string]string{"SLOWLOG GET 26": array(entry(tc.client))})
			v, err := run(t, "redis.slowlog", srv, nil)
			if err != nil {
				t.Fatal(err)
			}
			row := v.(view.Table).Rows[0]
			if row[3] != tc.wantClient {
				t.Errorf("client = %q, want %q", row[3], tc.wantClient)
			}
			if want := "SET " + oddShown + " " + plainName + " v"; row[4] != want {
				t.Errorf("command = %q, want %q", row[4], want)
			}
			noRawControls(t, "row", row...)
		})
	}
}

// A client chooses its own name (CLIENT SETNAME), and Redis itself holds it to
// the printable ASCII between ! and ~: an escape, a bidirectional override and
// an accent are all refused, so the name that reaches this table drawn as
// another one comes from a Redis-compatible server or proxy that does not
// check. A newline could not be in a name there either way, since the line a
// client is listed on would be two, so this one holds an escape and an
// override.
func TestAClientNameIsShownQuotedAndAnEmptyOneIsStillADash(t *testing.T) {
	const odd = "esc\x1b[31mred\u202e"
	table := clientTable("id=3 addr=10.0.0.1:5000 name=" + odd + " age=5 idle=1 db=0 cmd=get\n" +
		"id=4 addr=10.0.0.2:5001 name=wörker-1 age=5 idle=1 db=0 cmd=get\n" +
		"id=5 addr=10.0.0.3:5002 name= age=5 idle=1 db=0 cmd=get\n")
	if len(table.Rows) != 3 {
		t.Fatalf("rows = %v", table.Rows)
	}
	for i, want := range []string{`"esc\u001b[31mred\u202e"`, "wörker-1", ""} {
		if got := table.Rows[i][2]; got != want {
			t.Errorf("name of client %d = %q, want %q", i+3, got, want)
		}
	}
	// A program reads each name as the client gave it, and none for a client
	// that gave none, whose cell is empty.
	if kind := table.Columns[2].Kind; kind != view.KindName {
		t.Errorf("column %s is %q, want %q", table.Columns[2].Name, kind, view.KindName)
	}
	for i, want := range []string{odd, "wörker-1", ""} {
		if got := table.Value(i, 2); got != want {
			t.Errorf("client %d is valued %q, want %q", i+3, got, want)
		}
	}
}

// INFO's keys are the server's own, and a script can name one: the key of an
// errorstat line is whatever prefix its error began with.
func TestADetailedInfoKeyIsShownQuoted(t *testing.T) {
	kv := sectionPairs(map[string]string{
		oddName: "1", plainName: "2", "used_memory": "3", "errorstat_ERR": "calls=1",
	})
	got := map[string]string{}
	for _, p := range kv.Pairs {
		got[p.Key] = p.Value
	}
	for key, want := range map[string]string{oddShown: "1", plainName: "2", "used_memory": "3", "errorstat_ERR": "calls=1"} {
		if got[key] != want {
			t.Errorf("pair %q = %q, want %q in %v", key, got[key], want, kv.Pairs)
		}
	}
	for key := range got {
		noRawControls(t, "key", key)
	}

	info := "# Errorstats\r\nerrorstat_\x1b[31mX:count=1\r\nerrorstat_ERR:count=2\r\n"
	srv := newFakeServer(t, map[string]string{"INFO all": bulk(sampleInfo + info)})
	v, err := run(t, "redis.overview", srv, map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	errorstats := sectionOf(t, v.(view.Sections), "info errorstats").(view.KeyValue)
	if pairValue(errorstats, `"errorstat_\u001b[31mX"`) != "count=1" || pairValue(errorstats, "errorstat_ERR") != "count=2" {
		t.Errorf("errorstats = %+v", errorstats.Pairs)
	}
}

// drawnTail is what follows the call on a key in the answer to a call on the
// key's drawing.
const drawnTail = " names it — a list draws a key that does not read as itself in quotes, as a JSON string, " +
	"and this is that drawing: the key is the string decoded"

// An agent is shown a key only as its cell, and the cell of a key that does
// not read as itself is the key in quotes, as a JSON string. Copied as it
// reads, it names no key, and the listing the refusal offered was the one the
// agent had copied the cell from. The refusal hands over the call on the key
// the cell draws instead, once the server says it holds it.
func TestACallOnAKeysDrawingIsHandedTheCallOnTheKey(t *testing.T) {
	gone := "gone\nkey"
	srv := newFakeServer(t, map[string]string{
		"TYPE " + oddShown: "+none\r\n", "TTL " + oddShown: ":-2\r\n",
		"EXISTS " + oddName:               ":1\r\n",
		"TYPE " + plugin.ListedName(gone): "+none\r\n", "TTL " + plugin.ListedName(gone): ":-2\r\n",
		"EXISTS " + gone: ":0\r\n",
		"TYPE absent":    "+none\r\n", "TTL absent": ":-2\r\n",
	})
	get := func(sf plugin.Surface, key string) *view.Error {
		t.Helper()
		r := req(t, "redis.key.get", map[string]any{"key": key, "address": srv.addr()}).WithSurface(sf)
		_, err := capabilityOf(t, "redis.key.get").Run(context.Background(), r)
		return view.AsError(err, "")
	}

	if ve := get(plugin.SurfaceMCP, oddShown); ve == nil || ve.Code != "redis.key.notfound" ||
		ve.Hint != "`redis_key_get {\"key\":"+oddShown+"}`"+drawnTail {
		t.Errorf("an agent's call on the drawing: %+v", ve)
	}
	cli := req(t, "redis.key.get", map[string]any{"key": oddShown, "address": srv.addr()}).WithSurface(plugin.SurfaceCLI)
	if ve, want := get(plugin.SurfaceCLI, oddShown), nextCall(cli, "redis.key.get",
		plugin.Arg{Name: "key", Value: oddName, Positional: true})+drawnTail; ve == nil || ve.Hint != want {
		t.Errorf("a person's call on the drawing: hint %q, want %q", ve.Hint, want)
	}
	// The drawing of a key the server does not hold either, and a key that is
	// no drawing at all, keep the listing: there is no call to hand over.
	for _, key := range []string{plugin.ListedName(gone), "absent"} {
		if ve := get(plugin.SurfaceMCP, key); ve == nil || ve.Code != "redis.key.notfound" || strings.Contains(ve.Hint, "names it") {
			t.Errorf("%q: %+v, want the refusal with the listing", key, ve)
		}
	}
}
