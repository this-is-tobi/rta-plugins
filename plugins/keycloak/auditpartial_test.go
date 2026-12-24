package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// auditOf is what keycloak.audit shows of f on a surface that has no exit status: the page,
// whether or not every check in it could be made.
func auditOf(t *testing.T, f *fakeKeycloak, values map[string]any) view.View {
	t.Helper()
	v, err := capability(t, "keycloak.audit").Run(t.Context(), reqAt(t, f, "keycloak.audit", values))
	if v, err = plugin.Outcome(false, v, err); err != nil {
		t.Fatalf("keycloak.audit: %v", err)
	}
	return v
}

// auditTally is the overall line of an audit of f.
func auditTally(t *testing.T, f *fakeKeycloak) string {
	t.Helper()
	g, ok := graded(t, auditOf(t, f, map[string]any{}))["overall"]
	if !ok {
		t.Fatal("the audit has no overall line")
	}
	return g.detail
}

// unreadAudits are the ways an audit can miss a check, by what the server would not give,
// and how many checks each costs.
var unreadAudits = map[string]struct {
	deny   []string
	fail   string
	checks string
}{
	"the browser flow":           {deny: []string{"/executions"}, checks: "1 check"},
	"the required actions":       {deny: []string{"/authentication/required-actions"}, checks: "1 check"},
	"the users":                  {fail: "/demo/users", checks: "1 check"},
	"the credentials":            {deny: []string{"/credentials"}, checks: "1 check"},
	"the clients":                {fail: "/demo/clients", checks: "2 checks"},
	"a service account":          {deny: []string{"/service-account-user"}, checks: "1 check"},
	"a service account's roles":  {deny: []string{"/role-mappings"}, checks: "1 check"},
	"who holds one role":         {deny: []string{"/roles/realm-admin/users"}, checks: "1 check"},
	"the credentials and a role": {deny: []string{"/credentials", "/roles/realm-admin/users"}, checks: "2 checks"},
}

func eachUnreadAudit(t *testing.T, fn func(t *testing.T, f *fakeKeycloak, checks string)) {
	t.Helper()
	for name, tc := range unreadAudits {
		t.Run(name, func(t *testing.T) {
			f := newFakeKeycloak(t)
			f.deny = tc.deny
			if tc.fail != "" {
				f.fail = map[string]int{tc.fail: http.StatusInternalServerError}
			}
			fn(t, f, tc.checks)
		})
	}
}

// A check whose read the server refused is no mark against the realm and is not a check
// that passed either: the overall line counts it, or the audit reads as one that looked at
// everything.
func TestTheOverallLineCountsTheChecksThatCouldNotBeMade(t *testing.T) {
	if whole := auditTally(t, newFakeKeycloak(t)); strings.Contains(whole, "could not run") {
		t.Fatalf("an audit that read everything says %q", whole)
	}
	eachUnreadAudit(t, func(t *testing.T, f *fakeKeycloak, checks string) {
		if got, want := auditTally(t, f), ", "+checks+" could not run"; !strings.HasSuffix(got, want) {
			t.Errorf("overall = %q, want it to end %q", got, want)
		}
	})
}

// A job that runs the audit reads its exit status, and an audit that could not look at
// something is not one that found nothing there. So the call fails with its page, compact
// and detailed, and an audit that made every check does not, whatever it found.
func TestAnAuditThatCouldNotMakeEveryCheckFailsWithItsPage(t *testing.T) {
	audit := func(f *fakeKeycloak, values map[string]any) (view.View, error) {
		return capability(t, "keycloak.audit").Run(t.Context(), reqAt(t, f, "keycloak.audit", values))
	}
	for _, values := range []map[string]any{{}, {"detail": true}, {"limit": 1}} {
		if _, err := audit(newFakeKeycloak(t), values); err != nil {
			t.Errorf("%v: an audit that read everything failed: %v", values, err)
		}
	}
	eachUnreadAudit(t, func(t *testing.T, f *fakeKeycloak, checks string) {
		for _, detail := range []bool{false, true} {
			v, err := audit(f, map[string]any{"detail": detail})
			var held *plugin.AnsweredError
			if !errors.As(err, &held) || held.Err == nil || held.View == nil {
				t.Fatalf("detail %v: err = %v and the page %v, want the page inside the failure", detail, err, v)
			}
			if held.Err.Code != "keycloak.audit.partial" || !strings.HasPrefix(held.Err.Message, checks+" of ") {
				t.Errorf("detail %v: %s: %s, want keycloak.audit.partial to count %s", detail, held.Err.Code, held.Err.Message, checks)
			}
			if body := rendered(t, held.View); !strings.Contains(body, "could not be ") {
				t.Errorf("detail %v: the page does not say what could not be read:\n%s", detail, body)
			}
		}
	})
}

// The check of the temporary administrator is the master realm's alone.
func TestABootstrapAdminThatCouldNotBeLookedForIsCounted(t *testing.T) {
	f := newFakeKeycloak(t)
	f.fail = map[string]int{"/demo/users": http.StatusInternalServerError}
	s, verr := connect(t.Context(), reqAt(t, f, "keycloak.audit", map[string]any{}))
	if verr != nil {
		t.Fatal(verr)
	}
	r := &findings.Report{}
	s.auditBootstrapAdmin(t.Context(), r)
	if _, tally := r.Worst(); tally != "no issues in what was checked, but 1 check could not run" {
		t.Errorf("tally = %q", tally)
	}
}

// The master realm has no realm-management client, whatever the service account may read:
// that is how the realm is made and not a check a grant would let run.
func TestARealmWithNoRealmManagementClientIsNotAFailedCheck(t *testing.T) {
	f := newFakeKeycloak(t)
	var clients []map[string]any
	if err := json.Unmarshal(fixture("clients.json"), &clients); err != nil {
		t.Fatal(err)
	}
	clients = slices.DeleteFunc(clients, func(c map[string]any) bool { return c["clientId"] == "realm-management" })
	body, err := json.Marshal(clients)
	if err != nil {
		t.Fatal(err)
	}
	f.bodies = map[string][]byte{"/clients": body}

	if got := auditTally(t, f); strings.Contains(got, "could not run") {
		t.Errorf("overall = %q, and nothing was refused", got)
	}
	expect(t, graded(t, auditOf(t, f, map[string]any{"detail": true})), "realm-admin", findings.Info,
		"has no realm-management client")
}
