package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

const typedName, typedFrom = "mallory@example.com", "203.0.113.66"

// failedAgo is a LOGIN_ERROR event for each age, with what a real one carries: the
// name that was typed and the address it was typed from.
func failedAgo(ages ...time.Duration) []obj {
	events := make([]obj, len(ages))
	for i, age := range ages {
		events[i] = obj{"time": time.Now().Add(-age).UnixMilli(), "type": "LOGIN_ERROR", "clientId": "webapp",
			"userId": aliceID, "ipAddress": typedFrom, "error": "invalid_user_credentials", "details": obj{"username": typedName}}
	}
	return events
}

// hardened is what turns the fixture's realm into one with nothing to warn of.
func hardened(change obj) obj {
	out := obj{"bruteForceProtected": true}
	for k, v := range change {
		out[k] = v
	}
	return out
}

func failedLoginsRow(t *testing.T, f *fakeKeycloak) (view.Pair, view.KeyValue) {
	t.Helper()
	kv := run(t, f, "keycloak.overview", map[string]any{}).(view.KeyValue)
	at := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == "failed logins" })
	if at < 0 {
		t.Fatalf("no failed logins in %+v", kv.Pairs)
	}
	return kv.Pairs[at], kv
}

func askedForEvents(f *fakeKeycloak) bool {
	return slices.ContainsFunc(adminRequests(f), func(r string) bool { return strings.Contains(r, "/events") })
}

// The window is a day whatever the hour, and both sides of its edge are counted for
// what they are.
func TestTheOverviewCountsTheLoginsThatFailedInADay(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events []obj
		want   string
		n      float64
	}{
		{"none", []obj{}, "none in 24h", 0},
		{"one", failedAgo(time.Minute), "1 in 24h", 1},
		{"either side of a day", failedAgo(time.Minute, 24*time.Hour-time.Minute, 24*time.Hour+time.Minute), "2 in 24h", 2},
		{"other events", append(failedAgo(time.Hour), obj{"time": time.Now().UnixMilli(), "type": "LOGIN"},
			obj{"time": time.Now().UnixMilli(), "type": "CLIENT_LOGIN_ERROR"}), "1 in 24h", 1},
		{"as many as are counted", failedAgo(slices.Repeat([]time.Duration{time.Hour}, 100)...), "100 in 24h", 100},
		{"more than are counted", failedAgo(slices.Repeat([]time.Duration{time.Hour}, 101)...), "100+ in 24h", 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeKeycloak(t)
			aRealm(t, f, hardened(nil))
			f.answer("/events", tc.events)
			row, kv := failedLoginsRow(t, f)
			if row.Value != tc.want || row.Figure != "failed_logins" || kv.Numbers["failed_logins"] != tc.n {
				t.Errorf("row = %+v with %v, want %q and %v", row, kv.Numbers, tc.want, tc.n)
			}
			// How many is too many is the realm's own, so no count is graded.
			if row.Status != "" || kv.Pairs[0].Value != "ok" {
				t.Errorf("%s is graded: %+v under %q", tc.want, row, kv.Pairs[0].Value)
			}
		})
	}
}

// Who failed and from where is what a grant on keycloak.event.list is for, and
// neither is in anything this page hands on.
func TestTheFailedLoginsAreACountWithNoNameAndNoAddress(t *testing.T) {
	f := newFakeKeycloak(t)
	f.answer("/events", failedAgo(time.Minute, time.Hour))
	for _, detail := range []bool{false, true} {
		body := rendered(t, run(t, f, "keycloak.overview", map[string]any{"detail": detail}))
		if !strings.Contains(body, "2 in 24h") {
			t.Errorf("detail %v: no count in\n%s", detail, body)
		}
		for _, held := range []string{typedName, "mallory", typedFrom, aliceID, "invalid_user_credentials"} {
			if strings.Contains(body, held) {
				t.Errorf("detail %v: %q is on the page", detail, held)
			}
		}
	}
}

// A realm that deletes its events after an hour has an hour of them to count.
func TestAWindowIsNoLongerThanTheRealmKeepsItsEvents(t *testing.T) {
	for expiration, want := range map[int]string{0: "1 in 24h", 3600: "1 in 1h", 86400: "1 in 24h", 7 * 86400: "1 in 24h"} {
		f := newFakeKeycloak(t)
		aRealm(t, f, hardened(obj{"eventsExpiration": expiration}))
		f.answer("/events", failedAgo(time.Minute))
		if row, _ := failedLoginsRow(t, f); row.Value != want {
			t.Errorf("events kept %d seconds: %q, want %q", expiration, row.Value, want)
		}
	}
}

func TestARealmThatKeepsNoLoginFailuresSaysNotRecordedAndIsNotAsked(t *testing.T) {
	for name, tc := range map[string]struct {
		change obj
		want   string
		status string
	}{
		"no login events":         {obj{"eventsEnabled": false}, "not recorded", "warn — login events off"},
		"every type but this one": {obj{"enabledEventTypes": []string{"LOGIN", "LOGOUT"}}, "not recorded", "ok"},
		"this type among others":  {obj{"enabledEventTypes": []string{"LOGIN", "LOGIN_ERROR"}}, "none in 24h", "ok"},
		"no type named, all kept": {obj{"enabledEventTypes": []string{}}, "none in 24h", "ok"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeKeycloak(t)
			aRealm(t, f, hardened(tc.change))
			row, kv := failedLoginsRow(t, f)
			if row.Value != tc.want || kv.Pairs[0].Value != tc.status {
				t.Errorf("row = %+v under %q, want %q under %q", row, kv.Pairs[0].Value, tc.want, tc.status)
			}
			kept := tc.want != "not recorded"
			if askedForEvents(f) != kept {
				t.Errorf("asked %v", adminRequests(f))
			}
			if _, counted := kv.Numbers["failed_logins"]; counted != kept || (row.Status == view.StatusPlain) == kept {
				t.Errorf("row = %+v with %v", row, kv.Numbers)
			}
		})
	}
}

// view-events is the one role this row needs and the rest of the page does without,
// so a client that lacks it is said to and the realm is not worse for it. A server
// that failed is.
func TestAClientWithoutViewEventsIsToldWhichRoleAndNotWarned(t *testing.T) {
	f := newFakeKeycloak(t)
	aRealm(t, f, hardened(nil))
	f.deny = []string{"/events"}
	row, kv := failedLoginsRow(t, f)
	if row.Value != "needs view-events" || row.Status != view.StatusPlain || kv.Pairs[0].Value != "ok" {
		t.Errorf("row = %+v under %q", row, kv.Pairs[0].Value)
	}

	f = newFakeKeycloak(t)
	aRealm(t, f, hardened(nil))
	f.fail = map[string]int{"/events": http.StatusInternalServerError}
	row, kv = failedLoginsRow(t, f)
	if !strings.HasPrefix(row.Value, "could not be read — ") || kv.Pairs[0].Value != "warn — failed logins could not be read" {
		t.Errorf("row = %+v under %q", row, kv.Pairs[0].Value)
	}
}

// Whether the realm records them is one of the settings it withheld.
func TestFailedLoginsAreNotKnownWhereTheSettingsAreWithheld(t *testing.T) {
	eachPartialRealm(t, func(t *testing.T, f *fakeKeycloak) {
		if row, _ := failedLoginsRow(t, f); row.Value != "not known" || row.Status != view.StatusPlain {
			t.Errorf("row = %+v", row)
		}
		if askedForEvents(f) {
			t.Errorf("asked %v", adminRequests(f))
		}
	})
}
