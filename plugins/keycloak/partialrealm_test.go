package main

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// What RealmAdminResource.getRealm answers a client with some role of the realm
// and not view-realm, in Keycloak 21.1 and in 26.4: a 200 that leaves the
// settings out, and no refusal.
var partialRealms = map[string]obj{
	"21.1": {"realm": "demo"},
	"26.4": {"realm": "demo", "displayName": "Demo", "bruteForceProtected": true, "supportedLocales": []string{}},
}

func eachPartialRealm(t *testing.T, fn func(t *testing.T, f *fakeKeycloak)) {
	t.Helper()
	for version, realm := range partialRealms {
		t.Run(version, func(t *testing.T) {
			f := newFakeKeycloak(t)
			f.answer("", realm)
			fn(t, f)
		})
	}
}

// Every setting left out decoded as off, so a realm where all was well was
// "fail — realm disabled" to a client short one role.
func TestARealmWhoseSettingsAreWithheldIsNotCalledDisabled(t *testing.T) {
	eachPartialRealm(t, func(t *testing.T, f *fakeKeycloak) {
		for _, detail := range []bool{false, true} {
			v := run(t, f, "keycloak.overview", map[string]any{"detail": detail})
			if detail {
				v = sections(t, v)["summary"]
			}
			got := pairs(t, v)
			if want := "warn — settings could not be read"; got["status"] != want {
				t.Errorf("status = %q, want %q", got["status"], want)
			}
			if !strings.HasPrefix(got["settings"], "could not be read — ") {
				t.Errorf("settings = %q, want it said why they are missing", got["settings"])
			}
			if got["realm"] != "demo" {
				t.Errorf("realm = %q, want the name and no state", got["realm"])
			}
			for _, key := range []string{"brute force", "ssl required", "self-registration", "events"} {
				if v, shown := got[key]; shown {
					t.Errorf("%s = %q of a realm that did not say", key, v)
				}
			}
		}
	})
}

func TestAnAuditOfARealmWhoseSettingsAreWithheldIsRefused(t *testing.T) {
	eachPartialRealm(t, func(t *testing.T, f *fakeKeycloak) {
		_, err := capability(t, "keycloak.audit").Run(context.Background(), reqAt(t, f, "keycloak.audit", map[string]any{}))
		verr := view.AsError(err, "")
		if verr == nil || verr.Code != "keycloak.denied" || !strings.Contains(verr.Hint, "view-realm") {
			t.Errorf("err = %v, want keycloak.denied naming the role: every setting it grades was left out", err)
		}
	})
}

func TestAFlowIsNotCalledUnboundWhereTheRealmDidNotSay(t *testing.T) {
	eachPartialRealm(t, func(t *testing.T, f *fakeKeycloak) {
		tbl := table(t, run(t, f, "keycloak.flow.list", map[string]any{}))
		if len(tbl.Rows) == 0 || len(tbl.Warnings) != 1 || !strings.Contains(tbl.Warnings[0].Hint, "view-realm") {
			t.Fatalf("%d flows with %v, want them with a warning naming the role", len(tbl.Rows), tbl.Warnings)
		}
		for _, row := range tbl.Rows {
			if row[1] != "unknown" {
				t.Errorf("%s is bound to %q", row[0], row[1])
			}
		}
	})
	if tbl := table(t, run(t, newFakeKeycloak(t), "keycloak.flow.list", map[string]any{})); len(tbl.Warnings) != 0 {
		t.Errorf("a realm read whole warns %v", tbl.Warnings)
	}
}
