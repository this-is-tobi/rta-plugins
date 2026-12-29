package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `stale-after` is how long a bucket may go without a write: did the backup run. It is
// asked of the buckets something writes to on a schedule, and of no other.

// writtenFor is n keys, the newest written that long ago and the rest a day apart
// before it.
func writtenFor(n int, ago time.Duration) []fakeKey {
	keys := numberedKeys(n)
	for i := range keys {
		keys[i].Modified = time.Now().Add(-ago - time.Duration(n-1-i)*24*time.Hour)
	}
	return keys
}

const (
	untoldLine = "cannot tell when it was last written — read in part"
	theLimit   = 36 * time.Hour
)

// Both sides of the limit, on the tile and in the detail. The verdict says for how
// long, and the line that shows it is the one in colour, which opens with the trouble:
// a tile's title is the first words of it.
func TestABucketNotWrittenForLongerThanAskedIsAWarning(t *testing.T) {
	for name, tc := range map[string]struct {
		keys        []fakeKey
		status      string
		grade       view.Grade
		line, opens string
	}{
		"just within":   {writtenFor(3, theLimit-2*time.Minute), "ok", "", "newest", "1d ago ("},
		"just past":     {writtenFor(3, theLimit+2*time.Minute), "warn — nothing written for 1d 12h", view.GradeWarn, "newest", "nothing for 1d 12h (20"},
		"long past":     {writtenFor(3, 9*24*time.Hour+3*time.Hour+time.Minute), "warn — nothing written for 9d 3h", view.GradeWarn, "newest", "nothing for 9d 3h (20"},
		"in an hour":    {writtenFor(3, -time.Hour), "ok", "", "newest", "in "},
		"holds nothing": {nil, "warn — holds no objects", view.GradeWarn, "objects", "no objects"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newBucketFake(t, "backups", tc.keys)
			tile := tileOf(t, f, map[string]any{"stale-after": "36h"})
			if got := rowOf(tile, "status"); got != tc.status {
				t.Errorf("the tile's status = %q, want %q", got, tc.status)
			}
			if got := pairOf(tile, tc.line); !strings.HasPrefix(got.Value, tc.opens) || got.Status != tc.grade {
				t.Errorf("the tile's %s = %+v, want it to open %q and be graded %q", tc.line, got, tc.opens, tc.grade)
			}
			if got := pairOf(tile, tc.line).Value; tc.line == "newest" && !strings.HasSuffix(got, " UTC)") {
				t.Errorf("%q does not say the zone of its date", got)
			}
			assertFitsATile(t, tile)

			page := detailWith(t, f, map[string]any{"stale-after": "36h"})
			if got := rowOf(page.Items[0].View.(view.KeyValue), "status"); got != tc.status {
				t.Errorf("the detail's status = %q, want %q", got, tc.status)
			}
			if got := pairOf(page.Items[1].View.(view.KeyValue), tc.line); !strings.HasPrefix(got.Value, tc.opens) || got.Status != tc.grade {
				t.Errorf("the detail's %s = %+v, want it to open %q and be graded %q", tc.line, got, tc.opens, tc.grade)
			}
		})
	}
}

// Most buckets are quiet for good reasons: without the setting none is a warning, and
// with 0s neither, which is how a tile leaves a default out.
func TestABucketNobodyAskedAboutIsNeverStale(t *testing.T) {
	year := 365 * 24 * time.Hour
	// A map for each call, since the helpers write the bucket into the one they get.
	for name, asked := range map[string]func() map[string]any{
		"not given":  func() map[string]any { return map[string]any{} },
		"turned off": func() map[string]any { return map[string]any{"stale-after": "0s"} },
	} {
		t.Run(name, func(t *testing.T) {
			for _, f := range []*bucketFake{newBucketFake(t, "backups", writtenFor(3, year)), newBucketFake(t, "backups", nil),
				newBucketFake(t, "backups", writtenFor(1500, year))} {
				tile := tileOf(t, f, asked())
				if got := pairOf(tile, "status"); got != view.StatusLine(view.GradeOK, "") {
					t.Errorf("status = %+v, want ok", got)
				}
				for _, key := range []string{"newest", "objects"} {
					if got := pairOf(tile, key); got.Status != "" {
						t.Errorf("%s = %+v, want no grade", key, got)
					}
				}
			}
			a := newAccount(t, map[string][]fakeKey{"backups": writtenFor(3, year), "exports": nil, "media": writtenFor(1500, year)})
			kv := tileOn(t, a, asked())
			if got, want := keysOf(kv), "status,buckets,exports,backups,media,address"; got != want {
				t.Errorf("the account's rows = %s, want %s", got, want)
			}
			if got := pairOf(kv, "status"); got != view.StatusLine(view.GradeOK, "") {
				t.Errorf("the account's status = %+v, want ok", got)
			}
			if _, counted := kv.Numbers["buckets_stale"]; counted {
				t.Errorf("numbers = %v: no bucket was asked about", kv.Numbers)
			}
		})
	}
}

// The newest of a first page is the newest of the bucket or older than it. So one that
// was written lately says the bucket was, and one that was not says nothing: that
// bucket is no warning and no ok either, since what was asked could not be told.
func TestABucketReadInPartIsNeverStaleAndIsNotCalledOk(t *testing.T) {
	old := newBucketFake(t, "backups", writtenFor(2500, 9*24*time.Hour))
	page := detailWith(t, old, map[string]any{"stale-after": "36h"})
	for form, kv := range map[string]view.KeyValue{"the tile": tileOf(t, old, map[string]any{"stale-after": "36h"}), "the detail": page.Items[0].View.(view.KeyValue)} {
		if got, want := pairOf(kv, "status"), (view.Pair{Key: "status", Value: untoldLine, Status: view.GradePlain}); got != want {
			t.Errorf("%s: status = %+v, want %+v", form, got, want)
		}
	}
	for form, kv := range map[string]view.KeyValue{"the tile": tileOf(t, old, map[string]any{"stale-after": "36h"}), "the detail": page.Items[1].View.(view.KeyValue)} {
		if got := pairOf(kv, "newest"); got.Value == "" || got.Status != "" {
			t.Errorf("%s: newest = %+v, want it said and not graded", form, got)
		}
	}

	// A setting that could not be read is trouble, and outranks what nobody can tell.
	old.lifecycle = "broken"
	if got, want := rowOf(tileOf(t, old, map[string]any{"stale-after": "36h"}), "status"), "warn — retention could not be read"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}

	// The last key of the first page is an hour old, and the bucket has another.
	keys := writtenFor(1500, 0)
	keys[999].Modified = time.Now().Add(-time.Hour)
	if got := rowOf(tileOf(t, newBucketFake(t, "backups", keys), map[string]any{"stale-after": "36h"}), "status"); got != "ok" {
		t.Errorf("status = %q: the page holds a write of an hour ago", got)
	}
}

// Of several the verdict names the one to look at, the rows lead with it, and the
// table says the same of each.
func TestTheStaleBucketsOfAnAccountAreNamedAndComeFirst(t *testing.T) {
	day := 24 * time.Hour
	a := newAccount(t, map[string][]fakeKey{
		"backups": writtenFor(3, 9*day+time.Minute), "exports": nil, "logs": writtenFor(2, time.Hour),
		"media": writtenFor(2500, 40*day), "photos": writtenFor(2, day),
	})
	a.buckets["photos"].listDenied = true
	asked := map[string]any{"stale-after": "36h"}
	kv := tileOn(t, a, asked)
	if got, want := pairOf(kv, "status"), view.StatusLine(view.GradeWarn, "exports: holds no objects, and 1 more"); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	if got, want := keysOf(kv), "status,buckets,exports,backups,photos,media,logs,address"; got != want {
		t.Errorf("rows = %s, want %s", got, want)
	}
	for key, want := range map[string]view.Pair{
		"exports": {Key: "exports", Value: "no objects", Status: view.GradeWarn},
		"backups": {Key: "backups", Value: "nothing for 9d 0h · 3.0 KiB · 3 objects", Status: view.GradeWarn},
	} {
		if got := pairOf(kv, key); got != want {
			t.Errorf("%s = %+v, want %+v", key, got, want)
		}
	}
	if got := pairOf(kv, "media"); got.Status != "" || !regexp.MustCompile(`^cannot tell when last written · 1000\+ objects · newest read \S+ ago$`).MatchString(got.Value) {
		t.Errorf("media = %+v, want it said that nobody can tell", got)
	}
	if got := pairOf(kv, "logs"); got.Status != "" || !strings.HasPrefix(got.Value, "newest ") {
		t.Errorf("logs = %+v, want the row it always had", got)
	}
	if kv.Numbers["buckets_stale"] != 2 {
		t.Errorf("numbers = %v, want the two", kv.Numbers)
	}
	assertFitsATile(t, kv)

	status, table, rows := tableOn(t, a, asked)
	if got, want := rowOf(status, "status"), rowOf(kv, "status"); got != want {
		t.Errorf("the detail's status = %q, want the tile's %q", got, want)
	}
	if got, want := order(table), "exports,backups,photos,media,logs"; got != want {
		t.Errorf("the table's rows = %s, want %s", got, want)
	}
	for i, want := range []view.Grade{view.GradeWarn, view.GradeWarn, view.GradeWarn, view.GradePlain, view.GradeOK} {
		if got := table.Grade(i, 1); got != want {
			t.Errorf("row %d of the table is graded %q, want %q", i, got, want)
		}
	}
	for name, want := range map[string]string{"exports": "no objects", "backups": "nothing for 9d 0h", "media": "cannot tell, read in part", "logs": "ok"} {
		if got := rows[name]["Status"]; got != want {
			t.Errorf("%s: status = %q, want %q", name, got, want)
		}
	}
}

// One bucket out of several that cannot be told of keeps the page from being ok.
func TestAnAccountWithABucketNobodyCanTellOfIsNotCalledOk(t *testing.T) {
	month := 30 * 24 * time.Hour
	a := newAccount(t, map[string][]fakeKey{"logs": writtenFor(2, time.Hour), "media": writtenFor(1500, month)})
	want := view.Pair{Key: "status", Value: "cannot tell when media was last written — read in part", Status: view.GradePlain}
	if got := pairOf(tileOn(t, a, map[string]any{"stale-after": "36h"}), "status"); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
	a = newAccount(t, map[string][]fakeKey{"archive": writtenFor(1500, month), "logs": writtenFor(2, time.Hour), "media": writtenFor(1500, month)})
	want.Value = "cannot tell when archive and 1 more were last written"
	if got := pairOf(tileOn(t, a, map[string]any{"stale-after": "36h"}), "status"); got != want {
		t.Errorf("status = %+v, want %+v", got, want)
	}
}

// A tile with more stale buckets than it has rows says how many it hides, in colour,
// and one that hides a bucket nobody can tell of does not say they are all ok.
func TestTheRowOfTheRestCountsTheStaleOnesItHides(t *testing.T) {
	many := map[string][]fakeKey{"logs": writtenFor(2, time.Hour)}
	for i := range 7 {
		many[fmt.Sprintf("bucket%d", i)] = writtenFor(1, 9*24*time.Hour+time.Duration(i)*time.Minute)
	}
	kv := tileOn(t, newAccount(t, many), map[string]any{"stale-after": "36h"})
	if got, want := pairOf(kv, "more"), (view.Pair{Key: "more", Value: "4 buckets, 3 not written lately", Status: view.GradeWarn}); got != want {
		t.Errorf("more = %+v, want %+v", got, want)
	}

	parts := map[string][]fakeKey{"logs": writtenFor(2, time.Hour)}
	for i := range 7 {
		parts[fmt.Sprintf("bucket%d", i)] = writtenFor(1001, 9*24*time.Hour)
	}
	kv = tileOn(t, newAccount(t, parts), map[string]any{"stale-after": "36h"})
	if got, want := pairOf(kv, "more"), (view.Pair{Key: "more", Value: "4 buckets, cannot tell for 3"}); got != want {
		t.Errorf("more = %+v, want %+v", got, want)
	}
}

// A setting of the plugin's like the others: under its own name in the configuration,
// off until somebody writes it, and refused where it is no length of time.
func TestHowLongABucketMayGoUnwrittenIsASettingAndOffByDefault(t *testing.T) {
	c := capabilityOf(t, "s3.overview")
	var field plugin.Field
	for _, f := range c.Inputs {
		if f.Name == "stale-after" {
			field = f
		}
	}
	if field.Type != plugin.Duration || field.Config != "stale-after" || field.Default != nil || field.Required || field.Local {
		t.Fatalf("stale-after = %+v, want a duration from the configuration, with no default", field)
	}
	for value, ok := range map[string]bool{"36h": true, "8d": true, "0s": true, "36": false, "-36h": false, "soon": false} {
		verr := plugin.CheckInputs(c, reqFor(t, "s3.overview", "http://127.0.0.1:1", map[string]any{"stale-after": value}))
		if (verr == nil) != ok {
			t.Errorf("stale-after %q: %v, want it accepted: %v", value, verr, ok)
		}
	}
	for _, says := range []string{"stale-after", "backup", "prefix"} {
		if !strings.Contains(c.Description, says) {
			t.Errorf("the description does not mention %q, which is what the setting is for", says)
		}
	}
}
