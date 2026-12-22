package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, the ones a line too short gives up, first to go first, and the ones whose
// values are never cut.
type hints struct{ title, spare, whole string }

func hintsOf(tbl view.Table) hints {
	var spare, whole []string
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	for _, c := range tbl.Columns {
		if c.Whole {
			whole = append(whole, c.Name)
		}
	}
	return hints{tbl.Columns[tbl.TitleColumn()].Name, strings.Join(spare, ", "), strings.Join(whole, ", ")}
}

// The flows of a client are a list, and one cut after its first word says that
// a client allowed implicit and direct access allows only the standard flow. A
// redirect URI cut at the width loses its scheme, which is where http instead
// of https is. What makes room for them is whether every role lands in a client's
// tokens, and never that a client is disabled: with that gone it reads as one that
// anybody may still sign in to. Something has to, in every realm: the longest name
// Keycloak gives a client of its own and two flows of another are more than eighty
// columns hold.
func TestWhatAClientAllowsIsNeverCut(t *testing.T) {
	f := newFakeKeycloak(t)
	if got, want := hintsOf(run(t, f, "keycloak.client.list", map[string]any{}).(view.Table)),
		(hints{"Client", "Full scope", "Flows"}); got != want {
		t.Errorf("the clients:\n got %+v\nwant %+v", got, want)
	}
	if got, want := hintsOf(originTable(clientRep{}).(view.Table)), (hints{"Value", "", "Value"}); got != want {
		t.Errorf("a client's URIs:\n got %+v\nwant %+v", got, want)
	}
}

// An event is named by when it happened, which no other row says, and a refresh
// finds the row it was on by that. What failed is never given up, nor who did
// it, nor what they did it to.
func TestAListKeepsWhatItIsOpenedFor(t *testing.T) {
	f := newFakeKeycloak(t)
	for id, want := range map[string]hints{
		"keycloak.event.list":  {title: "Time", spare: "Client, Address"},
		"keycloak.event.admin": {title: "Time", spare: "Address"},
		"keycloak.user.list":   {title: "Username", spare: "Created"},
	} {
		if got := hintsOf(run(t, f, id, map[string]any{}).(view.Table)); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", id, got, want)
		}
	}
	if got, want := hintsOf(sessionTable(nil)), (hints{title: "User", spare: "Started"}); got != want {
		t.Errorf("sessions:\n got %+v\nwant %+v", got, want)
	}
}

// Every realm role of a user is under the scope realm, so the role names the
// row and its scope does not.
func TestARoleAUserHoldsIsNamedByTheRole(t *testing.T) {
	page := run(t, newFakeKeycloak(t), "keycloak.user.show", map[string]any{"user": "alice"}).(view.Sections)
	for _, s := range page.Items {
		if s.Key() == "roles" {
			if got, want := hintsOf(s.View.(view.Table)), (hints{title: "Role"}); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
			return
		}
	}
	t.Error("the page has no roles")
}
