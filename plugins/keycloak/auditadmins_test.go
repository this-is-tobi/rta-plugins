package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// administering is a fake whose realm administers the server, as the one named master
// does: no realm-management client, the roles in a client called after the realm, and the
// realm role admin above them.
func administering(t *testing.T) *fakeKeycloak {
	t.Helper()
	f := newFakeKeycloak(t)
	f.answer("/clients", []obj{
		{"id": "own", "clientId": "demo-realm", "enabled": true, "bearerOnly": true},
		{"id": "other", "clientId": "shop-realm", "enabled": true, "bearerOnly": true},
	})
	f.answer("/roles/admin/users", []obj{{"id": "u1", "username": "root"}, {"id": "u2", "username": "ops"}})
	f.answer("/clients/own/roles/manage-users/users", []obj{{"id": "u3", "username": "service-account-sync"}})
	for _, role := range []string{"manage-clients", "manage-realm", "impersonation"} {
		f.answer("/clients/own/roles/"+role+"/users", []obj{})
	}
	return f
}

// Whoever administers the master realm administers every realm of the server, and that
// realm keeps its administrators elsewhere than the others: looked for in realm-management
// alone, they were the one group the audit had nothing to say of.
func TestTheAdministratorsOfTheRealmThatAdministersTheServerAreNamed(t *testing.T) {
	got := graded(t, auditOf(t, administering(t), map[string]any{"detail": true}))
	expect(t, got, "admin", findings.Info, "2 accounts hold it directly, and with it every realm of this server: ops, root")
	expect(t, got, "manage-users", findings.Warn, "1 account holds it directly: service-account-sync")
	if g, ok := got["realm-admin"]; ok {
		t.Errorf("realm-admin = %q, a role this realm does not have", g.detail)
	}

	f := administering(t)
	f.answer("/roles/admin/users", []obj{})
	expect(t, graded(t, auditOf(t, f, map[string]any{"detail": true})), "admin", findings.Info, "nobody holds admin directly")

	f = administering(t)
	f.deny = []string{"/roles/admin/users"}
	expect(t, graded(t, auditOf(t, f, map[string]any{"detail": true})), "admin", findings.Info, "could not be read")
	if tally := auditTally(t, f); !strings.HasSuffix(tally, ", 1 check could not run") {
		t.Errorf("overall = %q, want the administrators counted as not read", tally)
	}
}

// Every realm has one of the two clients, so a list with neither is one the service account
// was not shown whole, and who administers the realm is a check that was not made.
func TestARealmThatShowsNoClientOfItsAdministratorsIsNotSaidToHaveNone(t *testing.T) {
	f := administering(t)
	f.answer("/clients", []obj{{"id": "app", "clientId": "app", "enabled": true, "bearerOnly": true}})
	expect(t, graded(t, auditOf(t, f, map[string]any{"detail": true})), "realm-admin", findings.Info,
		"neither realm-management nor demo-realm is among the clients this service account is shown")
	if tally := auditTally(t, f); !strings.HasSuffix(tally, ", 1 check could not run") {
		t.Errorf("overall = %q, want the administrators counted as not read", tally)
	}
}

// The server gives as many accounts as it was asked for and does not say that there are
// more, so a full page read as the whole of them.
func TestMoreHoldersOfARoleThanAreReadAreNotCountedAsAllOfThem(t *testing.T) {
	holders := func(n int) string {
		f := newFakeKeycloak(t)
		var users []obj
		for i := range n {
			users = append(users, obj{"id": fmt.Sprint(i), "username": fmt.Sprintf("user-%03d", i)})
		}
		f.answer("/clients/"+realmMgmt+"/roles/manage-users/users", users)
		v, err := capability(t, "keycloak.audit").Run(t.Context(),
			reqAt(t, f, "keycloak.audit", map[string]any{}).WithSurface(plugin.SurfaceMCP))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range f.paths() {
			if strings.Contains(p, "/roles/manage-users/users?") && !strings.Contains(p, "max=101") {
				t.Errorf("asked %s, want one more than is shown", p)
			}
		}
		return graded(t, v)["manage-users"].detail
	}
	if got := holders(100); !strings.HasPrefix(got, "100 accounts hold it directly: user-000, ") || !strings.HasSuffix(got, "user-099") {
		t.Errorf("a hundred holders: %q", got)
	}
	if got := holders(101); !strings.HasPrefix(got, "more than 100 accounts hold it directly, these among them: user-000, ") ||
		strings.Contains(got, "user-100") {
		t.Errorf("a hundred and one holders: %q", got)
	}
}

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

func TestARealmNobodyAdministersDirectlySaysSo(t *testing.T) {
	f := newFakeKeycloak(t)
	f.answer("/clients/"+realmMgmt+"/roles/realm-admin/users", []obj{})
	expect(t, graded(t, auditOf(t, f, map[string]any{"detail": true})), "realm-admin", findings.Info, "nobody holds realm-admin directly")
}

// A list of clients that could not be read is no list without realm-management in it, and
// looking for the other client in it asks the same failing server again.
func TestAListOfClientsThatCannotBeReadIsNotSearchedTwice(t *testing.T) {
	f := newFakeKeycloak(t)
	f.fail = map[string]int{"/demo/clients": http.StatusInternalServerError}
	expect(t, graded(t, auditOf(t, f, map[string]any{"detail": true})), "realm-admin", findings.Info, "could not be read")
	for _, p := range f.paths() {
		if strings.Contains(p, "clientId=demo-realm") {
			t.Errorf("asked %s after the list was refused", p)
		}
	}
}
