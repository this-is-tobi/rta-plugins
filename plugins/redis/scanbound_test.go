package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// endless is a server whose SCAN never says the walk is over: a page of keys,
// and then the same cursor for as long as it is asked.
func endless(t *testing.T, first ...string) *fakeServer {
	t.Helper()
	keys := make([]string, len(first))
	answers := map[string]string{"SCAN 7 MATCH * COUNT 200": array(bulk("7"), array())}
	for i, k := range first {
		keys[i] = bulk(k)
		answers["TYPE "+k], answers["TTL "+k] = "+string\r\n", ":-1\r\n"
	}
	answers["SCAN 0 MATCH * COUNT 200"] = array(bulk("7"), array(keys...))
	return newFakeServer(t, answers)
}

// atMostScans lowers the bound on a walk for one test.
func atMostScans(t *testing.T, n int) {
	t.Helper()
	shipped := maxScans
	maxScans = n
	t.Cleanup(func() { maxScans = shipped })
}

// Only the server says when a SCAN is over, and one that never does had both
// listings ask it for ever. The walk gives up at its bound, answers with the
// keys it met, and says the keyspace was not walked to its end: without that a
// list of two reads as a keyspace of two.
func TestAWalkTheServerNeverEndsIsBoundedAndSaysSo(t *testing.T) {
	atMostScans(t, 20)
	said := func(id string, warnings []view.Error) {
		t.Helper()
		if len(warnings) != 1 || warnings[0].Code != "redis.scan.unfinished" ||
			!strings.Contains(warnings[0].Message, "20 SCAN calls") || warnings[0].Hint == "" {
			t.Errorf("%s: warnings = %+v, want the one that says the walk did not end", id, warnings)
		}
	}

	srv := endless(t, "b", "a")
	v, err := run(t, "redis.key.list", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if got := keyValues(t, tbl); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("keys = %q, want a and b", got)
	}
	if !tbl.More || tbl.Total != 0 {
		t.Errorf("more = %v, total = %d, want a list that may go on, uncounted", tbl.More, tbl.Total)
	}
	said("redis.key.list", tbl.Warnings)
	scans := 0
	for _, cmd := range srv.seen {
		if strings.HasPrefix(cmd, "SCAN ") {
			scans++
		}
	}
	if scans != 20 {
		t.Errorf("the server was asked %d times, want 20", scans)
	}

	v, err = run(t, "redis.key.tree", endless(t, "app:a", "app:b"), nil)
	if err != nil {
		t.Fatal(err)
	}
	tree := v.(view.Tree)
	said("redis.key.tree", tree.Warnings)
	if root := tree.Roots[0]; !strings.HasPrefix(root.Detail, "2 keys") || len(root.Children) != 1 {
		t.Errorf("the tree is %+v, want the two keys met under app", root)
	}

	// None met is not none there.
	v, err = run(t, "redis.key.list", endless(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if tbl := v.(view.Table); !tbl.More || strings.HasPrefix(tbl.Empty, "no keys match") {
		t.Errorf("more = %v, empty = %q: it says there are none", tbl.More, tbl.Empty)
	}
}

// The bound is on a walk that does not end, and one that ends on its last call
// allowed is whole.
func TestAWalkThatEndsOnItsLastCallIsWhole(t *testing.T) {
	atMostScans(t, 2)
	v, err := run(t, "redis.key.list", newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("7"), array(bulk("a"))),
		"SCAN 7 MATCH * COUNT 200": array(bulk("0"), array(bulk("b"))),
		"TYPE a":                   "+string\r\n", "TYPE b": "+string\r\n", "TTL a": ":-1\r\n", "TTL b": ":-1\r\n",
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if tbl := v.(view.Table); tbl.More || tbl.Total != 2 || len(tbl.Warnings) != 0 {
		t.Errorf("more = %v, total = %d, warnings = %+v, want the two keys and nothing said", tbl.More, tbl.Total, tbl.Warnings)
	}
}

// A caller that stopped waiting stops the walk, which read its context only for
// a deadline: cancelled, it went on asking with nobody left to answer.
func TestAWalkStopsWhenItsCallerDoes(t *testing.T) {
	atMostScans(t, 1<<30)
	for _, id := range []string{"redis.key.list", "redis.key.tree"} {
		srv := endless(t, "a")
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			for _, c := range Plugin().Capabilities {
				if c.ID == id {
					_, err := c.Run(ctx, req(t, id, map[string]any{"address": srv.addr()}))
					done <- err
				}
			}
		}()
		time.Sleep(100 * time.Millisecond)
		cancel()
		select {
		case err := <-done:
			if ve := view.AsError(err, ""); ve == nil || ve.Code != "redis.cancelled" {
				t.Errorf("%s: %+v, want redis.cancelled", id, ve)
			}
		case <-time.After(ioTimeout):
			t.Fatalf("%s is still walking %s after its caller stopped waiting", id, ioTimeout)
		}
	}
}
