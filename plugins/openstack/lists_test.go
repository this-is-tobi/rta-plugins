package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// listsOfACloud are the listings that page, each with the key its rows are
// under and the path it is read from.
var listsOfACloud = []struct {
	id, path, key, row string
}{
	{"openstack.server.list", "/compute/v2.1/servers/detail", "servers", `{"id":"%[1]d","name":"web%[1]d"}`},
	{"openstack.volume.list", "/volume/v3/p1/volumes/detail", "volumes", `{"id":"%[1]d","name":"data%[1]d"}`},
	{"openstack.network.list", "/network/v2.0/networks", "networks", `{"id":"%[1]d","name":"net%[1]d"}`},
	{"openstack.floatingip.list", "/network/v2.0/floatingips", "floatingips", `{"id":"%[1]d"}`},
}

// answerOf is a listing's answer of n rows, with the next link the cloud gives a
// page that is full.
func answerOf(key, row string, n int, next bool) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(row, i)
	}
	links := ""
	if next {
		links = fmt.Sprintf(`,"%s_links":[{"rel":"next"}]`, key)
	}
	return fmt.Sprintf(`{"%s":[%s]%s}`, key, strings.Join(rows, ","), links)
}

func listedFrom(t *testing.T, id string, limit int, path, body string) (view.Table, *fakeCloud) {
	t.Helper()
	f := newFakeCloud(t, map[string]string{path: body})
	in := appCred(f)
	in["limit"] = limit
	v, err := run(t, id, in)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("%s answered a %T", id, v)
	}
	return tbl, f
}

// A list cut at its limit says it goes on in a field, for what reads the answer
// without reading the sentence, and a whole one says how long it is.
func TestAListCutAtItsLimitSaysItGoesOn(t *testing.T) {
	for _, l := range listsOfACloud {
		cut, _ := listedFrom(t, l.id, 2, l.path, answerOf(l.key, l.row, 3, true))
		if !cut.More || cut.Total != 0 {
			t.Errorf("%s cut: more = %v, total = %d; want a list that goes on, uncounted", l.id, cut.More, cut.Total)
		}
		if len(cut.Warnings) != 1 || !strings.Contains(cut.Warnings[0].Hint, "up to 1000") {
			t.Errorf("%s cut: warnings = %+v", l.id, cut.Warnings)
		}
		whole, _ := listedFrom(t, l.id, 2, l.path, answerOf(l.key, l.row, 2, false))
		if whole.More || whole.Total != 2 {
			t.Errorf("%s whole: more = %v, total = %d; want a list of two", l.id, whole.More, whole.Total)
		}
	}
}

// Asking for more gives the same page back where the cloud caps it below what
// was asked, so the list does not say More, which the key that raises the limit
// goes by, and offers no higher limit.
func TestAPageTheCloudCapsIsNotAskedForMore(t *testing.T) {
	for _, l := range listsOfACloud {
		capped, _ := listedFrom(t, l.id, 2, l.path, answerOf(l.key, l.row, 1, true))
		if capped.More || capped.Total != 0 {
			t.Errorf("%s: more = %v, total = %d; want neither", l.id, capped.More, capped.Total)
		}
		if len(capped.Warnings) != 1 || !strings.HasPrefix(capped.Warnings[0].Message, "the cloud answered 1 ") ||
			strings.Contains(capped.Warnings[0].Hint, "limit") {
			t.Errorf("%s: warnings = %+v, want the cloud\x27s own page named and no limit offered", l.id, capped.Warnings)
		}
	}
}

// At a thousand there is no higher limit to ask for.
func TestAtTheMostACallListsNoHintSaysRaiseIt(t *testing.T) {
	l := listsOfACloud[0]
	cut, _ := listedFrom(t, l.id, mostListed, l.path, answerOf(l.key, l.row, mostListed+1, true))
	if !cut.More || len(cut.Warnings) != 1 || strings.Contains(cut.Warnings[0].Hint, "raise") {
		t.Errorf("more = %v, warnings = %+v; want the list to go on and no advice to raise the limit", cut.More, cut.Warnings)
	}
}

// Nova, Cinder and Neutron give a next link to a page that is full, which a
// list of exactly the limit is, so a listing asks for one row past it and says
// there are more only when one comes.
func TestAListOfExactlyTheLimitIsWhole(t *testing.T) {
	for _, l := range listsOfACloud {
		whole, f := listedFrom(t, l.id, 2, l.path, answerOf(l.key, l.row, 2, false))
		if len(whole.Rows) != 2 || len(whole.Warnings) != 0 {
			t.Errorf("%s whole: %d rows, warnings %+v; want 2 and none", l.id, len(whole.Rows), whole.Warnings)
		}
		if got := f.asked[l.path].Get("limit"); got != "3" {
			t.Errorf("%s asked for %s rows, want one past the limit of 2", l.id, got)
		}
		cut, _ := listedFrom(t, l.id, 2, l.path, answerOf(l.key, l.row, 3, true))
		if len(cut.Rows) != 2 || len(cut.Warnings) != 1 || cut.Warnings[0].Code != "openstack.list.partial" {
			t.Errorf("%s cut: %d rows, warnings %+v; want 2 and one saying there are more", l.id, len(cut.Rows), cut.Warnings)
		}
	}
}
