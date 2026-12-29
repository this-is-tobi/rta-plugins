package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func entry(id string, pairs ...string) string {
	fields := make([]string, 0, len(pairs))
	for _, p := range pairs {
		fields = append(fields, bulk(p))
	}
	return array(bulk(id), array(fields...))
}

// streamAt is a server that holds one stream, called events.
func streamAt(t *testing.T, entries, length, groups string) *fakeServer {
	t.Helper()
	return newFakeServer(t, map[string]string{
		"TYPE events": "+stream\r\n", "TTL events": ":-1\r\n",
		"XREVRANGE events + - COUNT 101": entries, "XLEN events": length, "XINFO GROUPS events": groups,
	})
}

func pageOf(t *testing.T, srv *fakeServer) view.Sections {
	t.Helper()
	v, err := run(t, "redis.key.get", srv, map[string]any{"key": "events"})
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections)
}

// A stream was refused as a type of its own, and it is a list of hashes with a time
// each. Its values are shown as a hash's are, as they are stored, and written out
// where they are no text; a field's name is a stranger's and is drawn as a name.
func TestAStreamShowsItsNewestEntries(t *testing.T) {
	const packed = "\x80\x04caf\xe9"
	page := pageOf(t, streamAt(t,
		array(entry("1700000000002-0", "state", "failed", "password", "hunter", "page", packed), entry("1700000000001-0", oddName, "")),
		":2\r\n",
		array(array(bulk("name"), bulk(oddName), bulk("consumers"), ":3\r\n", bulk("pending"), ":7\r\n",
			bulk("last-delivered-id"), bulk("1700000000001-0"), bulk("entries-read"), ":1\r\n", bulk("lag"), ":1\r\n"),
			array(bulk("name"), bulk("old"), bulk("consumers"), ":0\r\n", bulk("pending"), ":0\r\n",
				bulk("last-delivered-id"), bulk("0-0"), bulk("entries-read"), "$-1\r\n", bulk("lag"), "$-1\r\n"))))

	entries := sectionOf(t, page, "entries").(view.Table)
	want := [][]string{
		{"1700000000002-0", "state", "failed"},
		{"1700000000002-0", "password", "hunter"},
		{"1700000000002-0", "page", strconv.Quote(packed)},
		{"1700000000001-0", oddShown, ""},
	}
	if !slices.EqualFunc(entries.Rows, want, slices.Equal[[]string]) {
		t.Errorf("the entries are %q, want %q", entries.Rows, want)
	}
	if entries.More || entries.Total != 4 || len(entries.Warnings) != 0 {
		t.Errorf("a stream read whole says there is more: %+v", entries)
	}

	about := sectionOf(t, page, "key").(view.KeyValue)
	if got := lineOf(t, about, "entries").Value; got != "2" {
		t.Errorf("entries = %q, want 2", got)
	}
	if got := lineOf(t, about, "consumer groups").Value; got != "2" {
		t.Errorf("consumer groups = %q, want 2", got)
	}
	groups := sectionOf(t, page, "consumer groups").(view.Table)
	want = [][]string{{oddShown, "3", "7", "1", "1700000000001-0"}, {"old", "0", "0", "", "0-0"}}
	if !slices.EqualFunc(groups.Rows, want, slices.Equal[[]string]) {
		t.Errorf("the groups are %q, want %q", groups.Rows, want)
	}
}

func TestAStreamPastTheHundredShownSaysSo(t *testing.T) {
	many := make([]string, maxValueItems+1)
	for i := range many {
		many[i] = entry(fmt.Sprintf("%d-0", 5000-i), "n", strconv.Itoa(i), "m", "x")
	}
	for length, tc := range map[string]struct{ said, warned string }{
		":5000\r\n":                  {"5000", "the newest 100 of 5000 entries are shown"},
		"-NOPERM no permissions\r\n": {"more than 100", "the newest 100 entries are shown; there are more"},
	} {
		page := pageOf(t, streamAt(t, array(many...), length, array()))
		entries := sectionOf(t, page, "entries").(view.Table)
		if len(entries.Rows) != 2*maxValueItems || !entries.More || entries.Total != 0 || entries.Rows[0][0] != "5000-0" {
			t.Errorf("%d rows, more %v, total %d; want the fields of the newest hundred, and more", len(entries.Rows), entries.More, entries.Total)
		}
		if len(entries.Warnings) != 1 || entries.Warnings[0].Message != tc.warned {
			t.Errorf("warnings = %+v, want %q", entries.Warnings, tc.warned)
		}
		if got := lineOf(t, sectionOf(t, page, "key").(view.KeyValue), "entries").Value; got != tc.said {
			t.Errorf("entries = %q, want %q", got, tc.said)
		}
	}
}

// One entry can have as many fields as a hash, and is held to as many.
func TestAnEntrysFieldsAreBoundedAsAHashsAre(t *testing.T) {
	pairs := make([]string, 0, 2*(maxValueItems+1))
	for i := range maxValueItems + 1 {
		pairs = append(pairs, fmt.Sprintf("f%d", i), "v")
	}
	entries := sectionOf(t, pageOf(t, streamAt(t, array(entry("1-0", pairs...)), ":1\r\n", array())), "entries").(view.Table)
	if len(entries.Rows) != maxValueItems || !entries.More {
		t.Errorf("%d rows, more %v; want %d of the entry's fields, and more", len(entries.Rows), entries.More, maxValueItems)
	}
	if len(entries.Warnings) != 1 || !strings.Contains(entries.Warnings[0].Message, "the first 100 fields") {
		t.Errorf("warnings = %+v, want the one that says the fields were cut", entries.Warnings)
	}
}

// A user may be let read a stream and not ask about it. No group is what a stream
// nobody reads in one has, so a question refused is not answered with none.
func TestTheGroupsAServerRefusesToNameAreNotNone(t *testing.T) {
	page := pageOf(t, streamAt(t, array(), ":0\r\n", "-NOPERM User app has no permissions to run the 'xinfo|groups' command\r\n"))
	about := sectionOf(t, page, "key").(view.KeyValue)
	if got := lineOf(t, about, "consumer groups").Value; !strings.Contains(got, "the ACL user may not run XINFO GROUPS") {
		t.Errorf("consumer groups = %q, want why they are not known", got)
	}
	for _, s := range page.Items {
		if s.ID == "groups" {
			t.Error("a table of groups is shown where none was read")
		}
	}
	if empty := sectionOf(t, page, "entries").(view.Table).Empty; empty != "no entries" {
		t.Errorf("an empty stream says %q", empty)
	}
}

func TestTheGroupsPastTheHundredShownAreSaid(t *testing.T) {
	many := make([]string, maxValueItems+1)
	for i := range many {
		many[i] = array(bulk("name"), bulk("g"+strconv.Itoa(i)), bulk("consumers"), ":0\r\n")
	}
	groups := sectionOf(t, pageOf(t, streamAt(t, array(entry("1-0", "a", "b")), ":1\r\n", array(many...))), "consumer groups").(view.Table)
	if len(groups.Rows) != maxValueItems || groups.Total != maxValueItems+1 {
		t.Errorf("%d rows of %d, want %d of %d", len(groups.Rows), groups.Total, maxValueItems, maxValueItems+1)
	}
	if len(groups.Warnings) != 1 || groups.Warnings[0].Message != "the first 100 of 101 consumer groups are shown" {
		t.Errorf("warnings = %+v, want how many are shown", groups.Warnings)
	}
}
