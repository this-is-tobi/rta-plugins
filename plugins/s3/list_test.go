package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A bucket is not a directory and does not behave like one: a build-artifact
// bucket holds millions of keys, and this used to walk every one of them into
// a table in memory. What makes the bound safe to add is that the answer says
// it stopped — a listing that quietly ends at 200 reads exactly like a bucket
// with 200 things in it.

// listingServer answers ListObjects v2 with `count` generated keys, in the
// XML minio-go parses. Enough of the real protocol to drive the handler end to
// end without a live S3.
func listingServer(t *testing.T, count int, size int64) *httptest.Server {
	t.Helper()
	type object struct {
		Key          string `xml:"Key"`
		LastModified string `xml:"LastModified"`
		Size         int64  `xml:"Size"`
		ETag         string `xml:"ETag"`
	}
	type result struct {
		XMLName     xml.Name `xml:"ListBucketResult"`
		Name        string   `xml:"Name"`
		IsTruncated bool     `xml:"IsTruncated"`
		Contents    []object `xml:"Contents"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := result{Name: "test-bucket"}
		after := r.URL.Query().Get("start-after")
		for i := range count {
			key := fmt.Sprintf("obj-%04d", i)
			if after != "" && key <= after {
				continue
			}
			res.Contents = append(res.Contents, object{
				Key: key, Size: size, ETag: `"e"`,
				LastModified: "2026-08-01T10:00:00.000Z",
			})
		}
		w.Header().Set("Content-Type", "application/xml")
		_ = xml.NewEncoder(w).Encode(res)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func listTable(t *testing.T, srv *httptest.Server, values map[string]any) view.Table {
	t.Helper()
	values["bucket"] = "test-bucket"
	v, err := runObjectList(context.Background(),
		reqFor(t, "s3.object.list", endpointOf(t, srv), values))
	if err != nil {
		t.Fatal(err)
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("want Table, got %s", view.TypeOf(v))
	}
	return tbl
}

func TestAListingStopsAtTheLimitAndSaysWhereToContinue(t *testing.T) {
	srv := listingServer(t, 500, 10)

	tbl := listTable(t, srv, map[string]any{})
	if len(tbl.Rows) != listLimit {
		t.Fatalf("rows = %d, want the default limit of %d", len(tbl.Rows), listLimit)
	}
	if tbl.Page == nil || tbl.Page.Next == "" {
		t.Fatal("a bounded listing came back looking complete")
	}
	// And says so without a cursor being read: a Total of the rows sent would
	// say they are all of them.
	if !tbl.More || tbl.Total != 0 {
		t.Errorf("more = %v, total = %d, want a list that goes on, uncounted", tbl.More, tbl.Total)
	}
	// The continuation is the last key returned, which is what --after takes.
	if got, want := tbl.Page.Next, tbl.Rows[len(tbl.Rows)-1][0]; got != want {
		t.Errorf("next = %q, want the last key shown (%q)", got, want)
	}

	// And it continues from there without repeating the boundary key.
	next := listTable(t, srv, map[string]any{"after": tbl.Page.Next})
	if next.Rows[0][0] == tbl.Rows[len(tbl.Rows)-1][0] {
		t.Error("the next page repeats the key it was told to start after")
	}
}

// A listing that fits says nothing about continuing — a cursor on a complete
// answer sends somebody looking for data that is not there.
func TestAListingThatFitsCarriesNoCursor(t *testing.T) {
	srv := listingServer(t, 5, 10)

	tbl := listTable(t, srv, map[string]any{})
	if len(tbl.Rows) != 5 {
		t.Fatalf("rows = %d, want 5", len(tbl.Rows))
	}
	if tbl.Page != nil {
		t.Errorf("a complete listing carries a cursor: %+v", tbl.Page)
	}
	if tbl.More || tbl.Total != 5 {
		t.Errorf("more = %v, total = %d, want a list of five", tbl.More, tbl.Total)
	}
}

// At ten thousand there is no higher limit to ask for.
func TestAtTheMostACallListsNoHintSaysRaiseIt(t *testing.T) {
	tbl := listTable(t, listingServer(t, mostListed+1, 1), map[string]any{"limit": mostListed})
	if !tbl.More || len(tbl.Warnings) != 1 || strings.Contains(tbl.Warnings[0].Hint, "raise") {
		t.Errorf("more = %v, warnings = %+v; want the list to go on and no advice to raise the limit", tbl.More, tbl.Warnings)
	}
}

// A key is bytes to the servers that do not hold it to text, and what is sent to the
// host is text: a cursor that is not failed the whole call, rows and all.
func TestAPageThatEndsOnAKeyThatIsNotTextIsStillShown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<ListBucketResult><Name>test-bucket</Name><EncodingType>url</EncodingType>` +
			`<Contents><Key>a%FF</Key><Size>1</Size></Contents><Contents><Key>b</Key><Size>1</Size></Contents></ListBucketResult>`))
	}))
	t.Cleanup(srv.Close)

	tbl := listTable(t, srv, map[string]any{"limit": 1})
	if len(tbl.Rows) != 1 || len(tbl.Warnings) != 1 || !strings.Contains(tbl.Warnings[0].Message, `"a\xff"`) {
		t.Errorf("the page is %+v, want its one row and the sentence that says where it stopped", tbl)
	}
	if tbl.Page != nil {
		t.Errorf("the page carries the cursor %q, which is no text and fails the whole answer", tbl.Page.Next)
	}
	// With no cursor to say it, More is what says the list goes on.
	if !tbl.More {
		t.Error("a page that ends on a key that is not text looks complete")
	}
	// Nor does the hint send anybody there: the host takes no input that is not text.
	if len(tbl.Warnings) == 1 && (strings.Contains(tbl.Warnings[0].Hint, "after") || !strings.Contains(tbl.Warnings[0].Hint, "--limit")) {
		t.Errorf("the hint is %q, want the ways on that work", tbl.Warnings[0].Hint)
	}
}

// An exactly-full page is the case a count cannot tell apart from a truncated
// one, which is why the handler reads one past the limit rather than counting.
func TestAnExactlyFullPageIsNotReportedAsTruncated(t *testing.T) {
	srv := listingServer(t, 10, 10)

	tbl := listTable(t, srv, map[string]any{"limit": 10})
	if len(tbl.Rows) != 10 {
		t.Fatalf("rows = %d, want 10", len(tbl.Rows))
	}
	if tbl.Page != nil {
		t.Errorf("a listing that ended exactly on the limit was reported as having more: %+v", tbl.Page)
	}
}

// Over MCP the cursor is a bare `page.next` with no input named beside it, so
// a listing that stopped also says so in words and names the argument that
// continues it, which etcd.kv.list does for the same reason.
func TestAStoppedListingNamesTheArgumentThatContinuesIt(t *testing.T) {
	srv := listingServer(t, 30, 10)

	v, err := runObjectList(context.Background(), reqFor(t, "s3.object.list", endpointOf(t, srv),
		map[string]any{"bucket": "test-bucket", "limit": 10}).WithSurface(plugin.SurfaceMCP))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "s3.object.list.partial" {
		t.Fatalf("warnings = %+v, want the one that says it stopped", tbl.Warnings)
	}
	if want := `the "after" argument set to "obj-0009"`; !strings.Contains(tbl.Warnings[0].Hint, want) {
		t.Errorf("hint = %q, want it to contain %s", tbl.Warnings[0].Hint, want)
	}

	whole := listTable(t, listingServer(t, 10, 10), map[string]any{"limit": 10})
	if len(whole.Warnings) != 0 {
		t.Errorf("a listing that ended on the limit warned: %+v", whole.Warnings)
	}
}

// pkg/format exists because "the first one to show a byte count showed
// 1392640", and this was it.
func TestSizesAreReadable(t *testing.T) {
	srv := listingServer(t, 1, 1392640)

	tbl := listTable(t, srv, map[string]any{})
	if got := tbl.Rows[0][1]; got != "1.3 MiB" {
		t.Errorf("size = %q, want it in units a person reads", got)
	}
	if _, err := strconv.ParseInt(tbl.Rows[0][1], 10, 64); err == nil {
		t.Error("the size column is still a raw byte count")
	}
}

// A Region column that is blank on every row is a heading over nothing, and
// RustFS and SeaweedFS, like most S3-compatible servers, never fill it. It is
// there when a server reports one, and the cells then still line up with the
// headings.
func TestTheRegionColumnIsOnlyThereWhenABucketReportsOne(t *testing.T) {
	names := func(tbl view.Table) string {
		var cols []string
		for _, c := range tbl.Columns {
			cols = append(cols, c.Name)
		}
		return strings.Join(cols, ",")
	}

	none := bucketTable([]minio.BucketInfo{{Name: "a"}, {Name: "b"}})
	if got := names(none); got != "Name,Created" {
		t.Errorf("columns = %s, want Name,Created when no bucket reports a region", got)
	}
	if len(none.Rows[0]) != 2 {
		t.Errorf("a row has %d cells under %d headings", len(none.Rows[0]), len(none.Columns))
	}

	some := bucketTable([]minio.BucketInfo{{Name: "a"}, {Name: "b", BucketRegion: "eu-west-3"}})
	if got := names(some); got != "Name,Region,Created" {
		t.Errorf("columns = %s, want the region kept when a bucket reports one", got)
	}
	if some.Rows[1][1] != "eu-west-3" || some.Rows[0][1] != "" || len(some.Rows[0]) != 3 {
		t.Errorf("rows = %v, want the region in its own column and blank only where unreported", some.Rows)
	}
}

// S3 counts a folder among the keys of a page and answers the folders after all of them,
// whatever their names. A page of the listing was cut from what came in that order, and
// went on after the last key it had: a folder whose name sorts before that key was on no
// page, and nothing said so.
func TestEveryFolderIsOnOnePageOfAListing(t *testing.T) {
	var keys []fakeKey
	var want []string
	for i := range 30 {
		file, folder := fmt.Sprintf("%02d-file", i), fmt.Sprintf("%02d-folder/", i)
		keys = append(keys, fakeKey{Key: file, Size: 1}, fakeKey{Key: folder + "a", Size: 1}, fakeKey{Key: folder + "b", Size: 1})
		want = append(want, file, folder)
	}
	srv := newBucketFake(t, "test-bucket", keys)

	for _, c := range []struct{ limit, shortPages int }{{1, 0}, {7, 0}, {59, 0}, {60, 0}, {200, 0}, {14, 10}, {200, 11}} {
		srv.shortPages = c.shortPages
		var got []string
		after := ""
		for range len(want) + 1 {
			tbl := listTable(t, srv.Server, map[string]any{"limit": c.limit, "after": after})
			for _, row := range tbl.Rows {
				got = append(got, row[0])
			}
			if tbl.Page == nil {
				break
			}
			after = tbl.Page.Next
		}
		if !slices.Equal(got, want) {
			t.Errorf("limit %d of a server giving %d a page: the pages hold %d names, want each of the %d once and in order: %q", c.limit, c.shortPages, len(got), len(want), got)
		}
	}
}
