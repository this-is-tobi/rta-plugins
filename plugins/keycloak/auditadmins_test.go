package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A detail is cut to what fits a line of a screen, and an agent has no screen: cut there,
// the names an administrator is looked for among ended in an ellipsis.
func TestAnAgentIsGivenEachDetailWhole(t *testing.T) {
	f := newFakeKeycloak(t)
	const last = "the-last-of-many-administrators-whose-name-is-well-past-the-end-of-one-line"
	f.answer("/clients/"+realmMgmt+"/roles/realm-admin/users",
		[]obj{{"id": "u1", "username": "a-first-administrator"}, {"id": "u2", "username": last}})
	on := func(sf plugin.Surface) string {
		v, err := capability(t, "keycloak.audit").Run(t.Context(),
			reqAt(t, f, "keycloak.audit", map[string]any{}).WithSurface(sf))
		if err != nil {
			t.Fatal(err)
		}
		return graded(t, v)["realm-admin"].detail
	}
	if got := on(plugin.SurfaceMCP); !strings.Contains(got, last) {
		t.Errorf("an agent is given %q, want %s in it", got, last)
	}
	if got := on(plugin.SurfaceCLI); strings.Contains(got, last) {
		t.Errorf("a line of a screen holds %q, want it cut", got)
	}
}

// Nothing cuts what an agent is given, so a master realm that serves every application
// there is names some of them and counts the rest.
func TestTheApplicationsOfTheMasterRealmAreNamedUpToANumber(t *testing.T) {
	f := newFakeKeycloak(t)
	var clients []obj
	for i := range 23 {
		clients = append(clients, obj{"id": fmt.Sprint(i), "clientId": fmt.Sprintf("app-%02d", i), "enabled": true, "bearerOnly": true})
	}
	f.answer("/clients", clients)
	r := &findings.Report{Whole: true}
	sessionOn(t, f).auditClients(t.Context(), r, true)
	expect(t, graded(t, r.Table(false)), "master-realm", findings.Warn, "app-18, app-19 and 3 more — an application")
}

func TestNamesPastANumberAreCounted(t *testing.T) {
	for want, names := range map[string][]string{
		"":                nil,
		"a, b":            {"a", "b"},
		"a, b and 1 more": {"a", "b", "c"},
		"a, b and 2 more": {"a", "b", "c", "d"},
	} {
		if got := someOf(names, 2); got != want {
			t.Errorf("%v: %q, want %q", names, got, want)
		}
	}

	f := newFakeKeycloak(t)
	f.deny = []string{"/credentials"}
	var users []obj
	for i := range 7 {
		users = append(users, obj{"id": fmt.Sprint(i), "username": fmt.Sprintf("user-%d", i), "enabled": true})
	}
	f.answer("/users", users)
	expect(t, graded(t, auditOf(t, f, map[string]any{"detail": true})), "coverage-unread", findings.Info, "user-3, user-4 and 2 more")
}
