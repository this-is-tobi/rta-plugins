package main

import (
	"context"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The listing of the contexts is where one is chosen, and the key takes the context of the
// row. It asks first: what it changes is where every later command on this machine goes,
// this plugin's and kubectl's, and the row under the cursor is one line away from another
// cluster's. The answer goes to the footer, and the listing under it is read again with the
// mark on the row it moved to.
func TestAContextIsMadeCurrentFromItsRow(t *testing.T) {
	want := []plugin.Action{{Key: "u", Label: "switch to", Target: "kube.context.set", Source: plugin.ActionRow,
		Seed: map[string]string{"name": "context"}, Confirm: true}}
	declared := map[string]plugin.Capability{}
	for _, c := range Plugin().Capabilities {
		declared[c.ID] = c
	}
	if got := declared["kube.context.list"].Actions; !reflect.DeepEqual(got, want) {
		t.Fatalf("kube.context.list actions = %+v, want %+v", got, want)
	}
	if !declared["kube.context.set"].Flash {
		t.Error("switching opens a page of its own, away from the listing")
	}

	c := newScriptedCluster(t)
	c.write(t, "config.json", twoContexts)
	v, err := runContextList(context.Background(), saReq(plugin.SurfaceTUI, false, nil))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	at := slices.IndexFunc(tbl.Columns, func(col view.Column) bool { return col.Name == want[0].Seed["name"] })
	if at < 0 || len(tbl.Rows) != 2 {
		t.Fatalf("the page draws %+v with %d rows, want a column %q and two rows", tbl.Columns, len(tbl.Rows), want[0].Seed["name"])
	}
	if _, err := runContextSet(context.Background(), saReq(plugin.SurfaceTUI, false, map[string]any{"name": tbl.Rows[1][at]})); err != nil {
		t.Fatal(err)
	}
	if calls := c.calls(t); !slices.ContainsFunc(calls, func(call string) bool { return strings.HasPrefix(call, "config use-context staging") }) {
		t.Errorf("kubectl was asked %q, want the switch to the context of the row", calls)
	}
}

// An identity is taken away from the row that lists it. The key opens the page that asks and
// never revokes at a press, and what it hands on is the name and the namespace of the row,
// whichever way the listing was read: two namespaces may each have an agent-a.
//
// The namespace that is acted in is still the one that is given, or configured: no caller
// chooses it by this road, and a grant naming agent-a reaches no other one. What the row says
// can only stop a call, and it stops it before the cluster is asked for anything.
func TestAnAccountIsRevokedFromItsRowAndInNoOtherNamespace(t *testing.T) {
	want := []plugin.Action{{Key: "x", Label: "revoke", Target: "kube.serviceaccount.revoke", Source: plugin.ActionRow,
		Seed: map[string]string{"name": "Name", "in-namespace": "Namespace"}}}
	if got := capabilityNamed(t, "kube.serviceaccount.list").Actions; !reflect.DeepEqual(got, want) {
		t.Fatalf("kube.serviceaccount.list actions = %+v, want %+v", got, want)
	}

	c := newScriptedCluster(t)
	for _, ns := range []string{"production", "staging"} {
		c.listIn(t, "serviceaccounts", ns, accountFx(t, ns, "agent-a"))
	}

	// The form is left with one box to fill, and completing it gives the namespace of the row.
	box := inputOf(capabilityNamed(t, "kube.serviceaccount.revoke"), "namespace")
	offered := box.LiveCandidates(t.Context(), saReq(plugin.SurfaceTUI, false, map[string]any{"name": "agent-a", "in-namespace": "production"}))
	if asked := c.calls(t); !slices.Equal(offered, []string{"production"}) || len(asked) != 0 {
		t.Errorf("the box of the namespace offers %q after %q, want the row's and nothing asked of the cluster", offered, asked)
	}
	for _, read := range [][]string{{"production"}, {"staging", "production"}} {
		v, err := runServiceAccountList(context.Background(), saReq(plugin.SurfaceTUI, false, map[string]any{"namespace": read}))
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		column := func(name string) int {
			return slices.IndexFunc(tbl.Columns, func(col view.Column) bool { return col.Name == name })
		}
		at := slices.IndexFunc(tbl.Rows, func(row []string) bool { return slices.Contains(row, "production") })
		if at < 0 || column("Name") < 0 || column("Namespace") < 0 {
			t.Fatalf("read of %v: the page is %+v, want a row in production with its name and its namespace", read, tbl)
		}
		given := map[string]any{}
		for input, col := range want[0].Seed {
			given[input] = tbl.Rows[at][column(col)]
		}

		// The box of the namespace holds another one, as a configuration may have it.
		given["namespace"] = "staging"
		for _, tc := range []struct {
			sf          plugin.Surface
			dryRun      bool
			input, hint string
		}{
			{plugin.SurfaceTUI, true, "namespace", "`kube.serviceaccount.revoke name=agent-a namespace=production` is the call"},
			{plugin.SurfaceCLI, false, "namespace", "`rta kube serviceaccount revoke agent-a --namespace production` is the call"},
			{plugin.SurfaceMCP, false, "in-namespace", "the operator's to set"},
		} {
			before := len(c.calls(t))
			_, err = runServiceAccountRevoke(context.Background(), saReq(tc.sf, tc.dryRun, given))
			verr := view.AsError(err, "x")
			if verr == nil || verr.Code != "kube.serviceaccount.namespace.other" || verr.Input != tc.input ||
				!strings.Contains(verr.Message, `"production", and the one it was given is "staging"`) || !strings.Contains(verr.Hint, tc.hint) {
				t.Errorf("read of %v, on %v: %+v, want the call refused with both namespaces named, and %q", read, tc.sf, err, tc.hint)
			}
			if asked := c.calls(t)[before:]; len(asked) != 0 {
				t.Errorf("read of %v, on %v: the cluster was asked %q", read, tc.sf, asked)
			}
		}
	}

	log := fakeRevokeCluster(t, "agent-a", true, true, true, true)
	for _, meant := range []string{"production", ""} {
		if _, err := runServiceAccountRevoke(context.Background(), saReq(plugin.SurfaceTUI, false,
			map[string]any{"name": "agent-a", "namespace": "production", "in-namespace": meant})); err != nil {
			t.Errorf("meant for %q: %v", meant, err)
		}
	}
	if sent, err := os.ReadFile(log); err != nil || strings.Count(string(sent), "delete serviceaccount agent-a") != 2 {
		t.Errorf("kubectl was asked (%v)\n%s\nwant the account deleted by both calls", err, sent)
	}
}
