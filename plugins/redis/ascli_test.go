package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers here are held to redis-cli's: each of these was another one, or
// left something out, when both were asked the same question.

// Redis dates its last save from its own start until it makes one, so a server
// that saves nothing had "RDB ok 5d ago", the age of its process.
func TestAServerThatSavedNothingSinceItsStartSaysSo(t *testing.T) {
	const up = 360244
	start := time.Now().Unix() - up
	server := func(saved int64, last string) string {
		return healthyInfo(map[string]string{"rdb_last_save_time": fmt.Sprint(saved)},
			"# More", "rdb_last_bgsave_time_sec:"+last, fmt.Sprintf("server_time_usec:%d", time.Now().UnixMicro()))
	}
	for name, tc := range map[string]struct {
		info, row, cell string
	}{
		"never saved": {server(start, "-1"), "RDB ok, none saved since the start 4d 4h ago, AOF ok", "none since start"},
		"the two clocks a second apart": {
			server(start+1, "-1"), "RDB ok, none saved since the start 4d 4h ago, AOF ok", "none since start"},
		"a save asked for with SAVE": {server(start+up-7200, "-1"), "RDB ok 2h 0m ago, AOF ok", "2h 0m ago"},
		"a save as it started":       {server(start, "0"), "RDB ok 4d 4h ago, AOF ok", "4d 4h ago"},
		"a server that sends no time": {
			healthyInfo(map[string]string{"rdb_last_save_time": fmt.Sprint(start)}, "# More", "rdb_last_bgsave_time_sec:-1"),
			"RDB ok 4d 4h ago, AOF ok", "4d 4h ago"},
	} {
		in := parseInfo(tc.info)
		if got, _ := persistenceRow(in, time.Now()); got != tc.row {
			t.Errorf("%s: %q, want %q", name, got, tc.row)
		}
		if got := persistenceTable(in, time.Now()).Rows[0][0]; got != tc.cell {
			t.Errorf("%s: the table says %q, want %q", name, got, tc.cell)
		}
	}
}

// An empty segment is not drawn, so `trail:` was the leaf trail, which is
// another key, and `::` was in the count and nowhere under it.
func TestATreeSaysTheKeyItsLevelsDoNotSpell(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"),
			array(bulk("trail:"), bulk("user::2"), bulk("user:3"), bulk("::"), bulk(":::"), bulk("plain"))),
	})
	v, err := run(t, "redis.key.tree", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	var walk func(nodes []view.Node)
	walk = func(nodes []view.Node) {
		for _, n := range nodes {
			if len(n.Children) == 0 {
				got = append(got, strings.TrimSuffix(n.Label+" | "+n.Detail, " | "))
			}
			walk(n.Children)
		}
	}
	walk(v.(view.Tree).Roots)
	want := []string{`2 | the key is "user::2"`, "3", "::", ":::", "plain", `trail | the key is "trail:"`}
	if !slices.Equal(got, want) {
		t.Errorf("the leaves are %q, want %q", got, want)
	}
}

func TestADatabasesOwnMemoryIsSaid(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"MEMORY STATS": array(bulk("total.allocated"), ":2048\r\n",
			bulk("db.3"), array(bulk("overhead.hashtable.main"), ":424\r\n", bulk("overhead.hashtable.expires"), ":344\r\n"),
			bulk("keys.count"), ":2\r\n"),
		"MEMORY DOCTOR": bulk("fine"),
	})
	v, err := run(t, "redis.memory", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range v.(view.Sections).Items {
		if tbl, ok := s.View.(view.Table); ok {
			for _, row := range tbl.Rows {
				got = append(got, strings.Join(row, "="))
			}
		}
	}
	want := []string{"total.allocated=2.0 KiB", "db.3.overhead.hashtable.main=424", "db.3.overhead.hashtable.expires=344", "keys.count=2"}
	if !slices.Equal(got, want) {
		t.Errorf("the stats are %q, want %q", got, want)
	}
}

func TestDatabasesAreInTheOrderOfTheirNumbers(t *testing.T) {
	var got []string
	for _, row := range keyspaceTable(parseInfo("# Keyspace\r\ndb0:keys=1\r\ndb3:keys=1\r\ndb15:keys=1\r\n")).Rows {
		got = append(got, row[0])
	}
	if want := []string{"db0", "db3", "db15"}; !slices.Equal(got, want) {
		t.Errorf("the databases are %q, want %q", got, want)
	}
}
