package main

import (
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// gradedLines is the lines under a page's verdict that declare a grade.
func gradedLines(kv view.KeyValue) []string {
	var got []string
	for _, p := range kv.Pairs {
		if p.Key != view.StatusKey && p.Status != "" && p.Status != view.GradePlain {
			got = append(got, p.Key+" "+string(p.Status))
		}
	}
	return got
}

// A setting the verdict names is graded where it is said, and one it does not name
// is not.
func TestAPageGradesTheSettingsItsVerdictNames(t *testing.T) {
	for name, tc := range map[string]struct {
		change obj
		word   view.Grade
		want   []string
	}{
		"nothing wrong":   {hardened(nil), view.GradeOK, nil},
		"brute force off": {obj{}, view.GradeWarn, []string{"brute force warn"}},
		"ssl not required, and the admin events off": {hardened(obj{"sslRequired": "none", "adminEventsEnabled": false}),
			view.GradeWarn, []string{"ssl required warn", "events warn"}},
		"a realm that refuses every login": {hardened(obj{"enabled": false}), view.GradeFail, []string{"realm fail"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeKeycloak(t)
			aRealm(t, f, tc.change)
			kv := sections(t, run(t, f, "keycloak.overview", map[string]any{"detail": true}))["summary"].(view.KeyValue)
			if first := kv.Pairs[0]; first.Key != view.StatusKey || first.Status != tc.word {
				t.Errorf("the page opens with %+v, want %s", first, tc.word)
			}
			if got := gradedLines(kv); !slices.Equal(got, tc.want) {
				t.Errorf("graded %v, want %v", got, tc.want)
			}
		})
	}
}

// A realm, a flow, a client or a user is called whatever somebody called it, and
// the word a name begins with says nothing of it.
func TestALineSomebodyElseWroteIsNotGradedByIt(t *testing.T) {
	f := newFakeKeycloak(t)
	aRealm(t, f, hardened(obj{"realm": "failover", "browserFlow": "error page"}))
	f.answer("/clients", []obj{{"id": "c1", "clientId": "failover", "name": "expired tokens", "description": "failed over",
		"protocol": "openid-connect", "clientAuthenticatorType": "error", "rootUrl": "down", "baseUrl": "down",
		"defaultClientScopes": []string{"failed"}, "optionalClientScopes": []string{"failed"}, "attributes": obj{"login_theme": "failed"}}})
	f.answer("/users", []obj{{"id": aliceID, "username": "failover", "email": "error@example.com", "firstName": "Error",
		"requiredActions": []string{"EXPIRED_X"}, "federationLink": "failed", "serviceAccountClientId": "failed"}})

	theirs := map[string][]string{
		"summary":  {"realm", "browser flow"},
		"client":   {"client", "name", "description", "authenticates with", "root url", "base url"},
		"scopes":   {"default", "optional"},
		"settings": {"login theme"},
		"profile":  {"username", "email", "name", "required actions", "federated from", "service account of"},
	}
	pages := map[string]view.View{}
	for id, inputs := range map[string]map[string]any{
		"keycloak.overview":    {"detail": true},
		"keycloak.client.show": {"client": "failover"},
		"keycloak.user.show":   {"user": "failover"},
	} {
		for section, v := range sections(t, run(t, f, id, inputs)) {
			pages[section] = v
		}
	}
	for section, keys := range theirs {
		kv, ok := pages[section].(view.KeyValue)
		if !ok {
			t.Errorf("no %s", section)
			continue
		}
		for _, key := range keys {
			at := slices.IndexFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == key })
			if at < 0 || kv.Pairs[at].Status != view.GradePlain {
				t.Errorf("%s: %s is graded by its text in %+v", section, key, kv.Pairs)
			}
		}
	}
}

func TestTheAuditedRealmIsNotGradedByItsName(t *testing.T) {
	page := run(t, newFakeKeycloak(t), "keycloak.audit", map[string]any{"detail": true}).(view.Sections)
	if kv, ok := page.Items[0].View.(view.KeyValue); !ok || kv.Pairs[0].Key != "realm" || kv.Pairs[0].Status != view.GradePlain {
		t.Errorf("the page opens with %+v", page.Items[0].View)
	}
}
