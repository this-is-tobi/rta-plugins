package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// canary is what each key of keyOf holds, wherever its type lets somebody write text.
const canary = "canary-ab12"

// keyOf is a server holding one key named k of type typ. It answers the commands that
// return a value too, so that a page which asked for one would show it.
func keyOf(t *testing.T, typ string, more map[string]string) *fakeServer {
	t.Helper()
	held := bulk(canary)
	answers := map[string]string{
		"CLIENT NO-TOUCH ON": "+OK\r\n",
		"TYPE k":             "+" + typ + "\r\n", "TTL k": ":3661\r\n",
		"OBJECT IDLETIME k": ":90\r\n", "OBJECT ENCODING k": bulk("listpack"), "MEMORY USAGE k": ":2048\r\n",
		"STRLEN k": ":1536\r\n", "HLEN k": ":3\r\n", "LLEN k": ":3\r\n", "SCARD k": ":3\r\n", "ZCARD k": ":3\r\n", "XLEN k": ":3\r\n",
		"XINFO GROUPS k": array(group("mail", 2, 7), group("audit", 1, 0)),
		"GET k":          held, "HGETALL k": array(held, held), "HKEYS k": array(held), "LRANGE k 0 100": array(held),
		"SRANDMEMBER k 101": array(held), "ZRANGE k 0 100 WITHSCORES": array(held, bulk("1")),
		"XREVRANGE k + - COUNT 101": array(entry("1-0", canary, canary)), "XINFO STREAM k": array(bulk("first-entry"), entry("1-0", canary, canary)),
	}
	for command, answer := range more {
		answers[command] = answer
	}
	return newFakeServer(t, answers)
}

// cardOf is the lines about the key, whatever else its page holds.
func cardOf(t *testing.T, v view.View) view.KeyValue {
	t.Helper()
	if page, ok := v.(view.Sections); ok {
		v = page.Items[0].View
	}
	card, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("the page is a %T", v)
	}
	return card
}

func showKey(t *testing.T, srv *fakeServer) view.View {
	t.Helper()
	v, err := run(t, "redis.key.show", srv, map[string]any{"key": "k"})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The page is the read tier's: what a key is, and nothing of what it holds. The names of
// a hash's fields are somebody's data as much as their values are.
func TestAKeysPageHoldsNothingTheKeyDoes(t *testing.T) {
	for typ, count := range map[string]view.Pair{
		"string": {Key: "size", Value: "1.5 KiB", Figure: "size_bytes"},
		"hash":   {Key: "fields", Value: "3", Figure: "fields"},
		"list":   {Key: "members", Value: "3", Figure: "members"},
		"set":    {Key: "members", Value: "3", Figure: "members"},
		"zset":   {Key: "members", Value: "3", Figure: "members"},
		"stream": {Key: "entries", Value: "3", Figure: "entries"},
	} {
		srv := keyOf(t, typ, nil)
		v := showKey(t, srv)
		page, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(page), canary) {
			t.Errorf("%s: the page holds what the key does: %s", typ, page)
		}
		card := cardOf(t, v)
		if got := lineOf(t, card, count.Key); got != count {
			t.Errorf("%s: %+v, want %+v", typ, got, count)
		}
		for line, want := range map[string]string{"key": "k", "type": typ, "ttl": "1h 1m", "idle": "1m 30s",
			"memory": "2.0 KiB", "encoding": "listpack"} {
			if got := lineOf(t, card, line).Value; got != want {
				t.Errorf("%s: %s = %q, want %q", typ, line, got, want)
			}
		}
		if !strings.Contains(lineOf(t, card, "expires").Value, "(in 1h") {
			t.Errorf("%s: expires = %q", typ, lineOf(t, card, "expires").Value)
		}
		if card.Numbers["ttl_seconds"] != 3661 || card.Numbers["idle_seconds"] != 90 || card.Numbers["memory_bytes"] != 2048 {
			t.Errorf("%s: numbers = %v", typ, card.Numbers)
		}
		if len(card.Warnings) != 0 {
			t.Errorf("%s: warnings = %+v", typ, card.Warnings)
		}
	}
}

// Counting the members of a key is a use of it to the server, and restarts the idle time
// the page is there to say: that is read before anything, over a connection that asked
// not to count as a use.
func TestAKeysIdleTimeIsReadBeforeAnythingThatRestartsIt(t *testing.T) {
	srv := keyOf(t, "stream", nil)
	showKey(t, srv)
	at := func(command string) int {
		i := slices.Index(srv.seen, command)
		if i < 0 {
			t.Fatalf("%s was not asked: %q", command, srv.seen)
		}
		return i
	}
	if at("CLIENT NO-TOUCH ON") > at("OBJECT IDLETIME k") {
		t.Errorf("the connection asked to be no use after it was one: %q", srv.seen)
	}
	for _, command := range []string{"TYPE k", "TTL k", "OBJECT ENCODING k", "MEMORY USAGE k", "XLEN k", "XINFO GROUPS k"} {
		if at(command) < at("OBJECT IDLETIME k") {
			t.Errorf("%s is asked before the idle time: %q", command, srv.seen)
		}
	}
}

// A server that evicts by how often a key is used keeps no idle time, and says so as an
// error. That is no line left out: the count it keeps instead is the line.
func TestAServerThatCountsUsesSaysHowOftenInsteadOfHowLongAgo(t *testing.T) {
	const lfu = "-ERR An LFU maxmemory policy is selected, idle time not tracked.\r\n"
	card := cardOf(t, showKey(t, keyOf(t, "string", map[string]string{"OBJECT IDLETIME k": lfu, "OBJECT FREQ k": ":12\r\n"})))
	if p := lineOf(t, card, "frequency"); !strings.HasPrefix(p.Value, "12 of 255") || card.Numbers["frequency"] != 12 {
		t.Errorf("frequency = %+v, numbers %v", p, card.Numbers)
	}
	if len(card.Warnings) != 0 {
		t.Errorf("warnings = %+v", card.Warnings)
	}
	for _, p := range card.Pairs {
		if p.Key == "idle" {
			t.Errorf("an idle time nobody keeps: %+v", p)
		}
	}
}

// An ACL user may be let look at a key and refused MEMORY, and a managed server may not
// have OBJECT at all. What was not answered is left out and named, and is no zero.
func TestAFactTheServerRefusesIsLeftOutAndNamed(t *testing.T) {
	const denied = "-NOPERM User reader has no permissions to run the command\r\n"
	const unknown = "-ERR unknown command 'MEMORY', with args beginning with: 'USAGE' 'k' \r\n"
	srv := keyOf(t, "stream", map[string]string{"OBJECT IDLETIME k": denied, "OBJECT ENCODING k": denied, "MEMORY USAGE k": unknown,
		"TTL k": denied, "XLEN k": denied, "XINFO GROUPS k": denied})
	card := cardOf(t, showKey(t, srv))
	var lines []string
	for _, p := range card.Pairs {
		lines = append(lines, p.Key)
	}
	if want := []string{"key", "type"}; !slices.Equal(lines, want) {
		t.Errorf("lines = %q, want %q", lines, want)
	}
	var said []string
	for _, w := range card.Warnings {
		if w.Code != "redis.key.show.partial" {
			t.Errorf("warning %+v", w)
		}
		said = append(said, w.Message+" · "+w.Hint)
	}
	for _, want := range []string{
		"idle time not shown: the ACL user may not run OBJECT IDLETIME · it needs +object|idletime",
		"encoding not shown: the ACL user may not run OBJECT ENCODING · it needs +object|encoding",
		"memory not shown: the server does not have MEMORY USAGE · ",
		"time to live not shown: the ACL user may not run TTL · it needs +ttl",
		"entries not shown: the ACL user may not run XLEN · it needs +xlen",
		"consumer groups not shown: the ACL user may not run XINFO GROUPS · it needs +xinfo|groups",
	} {
		if !slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Errorf("no warning says %q: %q", want, said)
		}
	}
	if len(said) != 6 {
		t.Errorf("%d warnings: %q", len(said), said)
	}
	if slices.Contains(srv.seen, "OBJECT FREQ k") {
		t.Errorf("a user refused OBJECT was asked about again: %q", srv.seen)
	}
}

// A null is a key that went between two calls, or a type the server keeps no such fact
// of. Read as a number it was a key used this very second.
func TestAFactTheServerAnswersWithNothingIsNoZero(t *testing.T) {
	card := cardOf(t, showKey(t, keyOf(t, "vectorset", map[string]string{
		"OBJECT IDLETIME k": "$-1\r\n", "OBJECT ENCODING k": "$-1\r\n", "MEMORY USAGE k": "$-1\r\n", "TTL k": ":-1\r\n"})))
	want := []view.Pair{{Key: "key", Value: "k"}, {Key: "type", Value: "vectorset"}, {Key: "ttl", Value: "no expiry"}}
	if !reflect.DeepEqual(card.Pairs, want) || len(card.Warnings) != 0 || len(card.Numbers) != 0 {
		t.Errorf("page = %+v", card)
	}
}

// A connection that ends halfway is no refusal of one fact: a page with every line after
// it left out would read as a key about which nothing is known.
func TestAKeysPageIsNotHalfOfOneWhenTheServerGoesAway(t *testing.T) {
	_, err := run(t, "redis.key.show", keyOf(t, "string", map[string]string{"MEMORY USAGE k": hangsUp}), map[string]any{"key": "k"})
	if ve := view.AsError(err, "x"); ve == nil || ve.Code != "redis.conn.closed" {
		t.Errorf("answered %+v, want the connection's end", ve)
	}
}

// Who reads a stream and how much of it waits for them is about the stream; the entries
// that wait are not on the page.
func TestAStreamsPageHasItsGroups(t *testing.T) {
	v := showKey(t, keyOf(t, "stream", nil))
	page, ok := v.(view.Sections)
	if !ok || len(page.Items) != 2 || page.Items[1].ID != "groups" {
		t.Fatalf("page = %+v", v)
	}
	groups := page.Items[1].View.(view.Table)
	if len(groups.Rows) != 2 || groups.Rows[0][0] != "mail" || groups.Rows[0][2] != "7" {
		t.Errorf("groups = %+v", groups.Rows)
	}
	if got := lineOf(t, cardOf(t, v), "consumer groups").Value; got != "2" {
		t.Errorf("consumer groups = %q", got)
	}
	if _, bare := showKey(t, keyOf(t, "stream", map[string]string{"XINFO GROUPS k": "*0\r\n"})).(view.KeyValue); !bare {
		t.Error("a stream nobody reads has a list of nobody")
	}
}

// The refusal of a key that is not there is redis.key.get's own, and so is the call it
// hands over when the name is a listing's drawing of a key that is.
func TestThePageOfAKeyThatIsNotThereSaysWhatIs(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"TYPE gone": "+none\r\n", "TTL gone": ":-2\r\n",
		"TYPE " + oddShown: "+none\r\n", "TTL " + oddShown: ":-2\r\n", "EXISTS " + oddName: ":1\r\n",
		"TYPE moved": "-MOVED 3999 127.0.0.1:6381\r\n",
	})
	refusal := func(id, key string) *view.Error {
		t.Helper()
		_, err := run(t, id, srv, map[string]any{"key": key})
		ve := view.AsError(err, "x")
		if ve == nil {
			t.Fatalf("%s %q was answered", id, key)
		}
		return ve
	}
	for _, key := range []string{"gone", "moved"} {
		if got, want := refusal("redis.key.show", key), refusal("redis.key.get", key); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", key, got, want)
		}
	}
	if got := refusal("redis.key.show", oddShown); got.Code != "redis.key.notfound" ||
		!strings.Contains(got.Hint, "redis key show") || !strings.HasSuffix(got.Hint, drawnTail) {
		t.Errorf("the drawing of a key: %+v", got)
	}
}

// The page leads on to what the key holds, by the letter the listings have for it, and
// asks first as they do.
func TestAKeysPageLeadsToWhatItHolds(t *testing.T) {
	want := []plugin.Action{{Key: "v", Label: "reveal", Target: "redis.key.get", Source: plugin.ActionSelf, Confirm: true}}
	if got := capabilityOf(t, "redis.key.show").Actions; !reflect.DeepEqual(got, want) {
		t.Errorf("actions = %+v, want %+v", got, want)
	}
}

// group is one consumer group as XINFO GROUPS answers it.
func group(name string, consumers, pending int) string {
	number := func(n int) string { return ":" + strconv.Itoa(n) + "\r\n" }
	return array(bulk("name"), bulk(name), bulk("consumers"), number(consumers), bulk("pending"), number(pending),
		bulk("last-delivered-id"), bulk("1-0"), bulk("lag"), number(0))
}
