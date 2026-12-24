package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The tree is the map of a mount, so what is under the cursor opens: its
// versions at once, since they are a read and show no value, and the secret
// itself once the footer has said which one, since what comes back is on a
// screen somebody may be sharing. On the versions, the secret opens in the same
// way, and a deleted version is brought back from a form: which one is a list of
// numbers, and no key fills a list from a row.
func TestASecretOpensFromTheTreeAndFromItsVersions(t *testing.T) {
	want := map[string][]plugin.Action{
		"vault.kv.tree": {
			{Key: "enter", Label: "versions", Target: "vault.kv.history", Source: plugin.ActionNode, Bare: true},
			{Key: "v", Label: "reveal", Target: "vault.kv.get", Source: plugin.ActionNode, Confirm: true},
		},
		"vault.kv.history": {
			{Key: "v", Label: "reveal", Target: "vault.kv.get", Source: plugin.ActionSelf, Confirm: true},
			{Key: "u", Label: "undelete", Target: "vault.kv.undelete", Source: plugin.ActionSelf},
		},
	}
	for id, actions := range want {
		if got := capabilityByID(t, id).Actions; !reflect.DeepEqual(got, actions) {
			t.Errorf("%s: actions = %+v\nwant %+v", id, got, actions)
		}
	}
	// What each key hands over is the path and nothing else, so nothing else may
	// be required of it but what its form asks for.
	for _, id := range []string{"vault.kv.history", "vault.kv.get"} {
		for _, f := range capabilityByID(t, id).Inputs {
			if f.Required && f.Name != "path" {
				t.Errorf("%s requires %s, which no node of the tree is", id, f.Name)
			}
		}
	}
}

// A version is brought back from the page of the versions, and the person is back on it: the
// page is read again under the line that says so, and the version reads as kept there.
func TestAVersionIsBroughtBackWithoutLeavingTheVersions(t *testing.T) {
	if !capabilityByID(t, "vault.kv.undelete").Flash {
		t.Error("vault.kv.undelete opens its receipt as a page over the versions")
	}
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/metadata/app/db": keptBody,
		"/v1/secret/undelete/app/db": `{}`,
	})
	v, err := runKVUndelete(context.Background(),
		vaultReq(t, "vault.kv.undelete", srv.URL, map[string]any{"path": "app/db", "versions": []string{"2"}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Text).Body; got != "brought back version 2 of secret/app/db" {
		t.Errorf("the line says %q", got)
	}
}

// refs is the path each node of a tree opens, by the path its labels draw.
func refs(nodes []view.Node, at string, out map[string]string) map[string]string {
	for _, n := range nodes {
		out[at+n.Label] = n.Ref
		refs(n.Children, at+n.Label, out)
	}
	return out
}

// A node is one segment of a path, so what opens on it is what the walk knows
// and the label does not say: the path within the mount, from the mount's root
// wherever the walk started, as Vault holds it. A folder is no secret. Nor is a
// name in a KV version 1 mount one these keys can open: the capabilities they
// open speak version 2, and would answer that nothing is there.
func TestALeafOfTheTreeKnowsItsWholePath(t *testing.T) {
	routes := map[string]string{
		"/v1/secret/metadata":     `{"data":{"keys":["top","app/"]}}`,
		"/v1/secret/metadata/app": `{"data":{"keys":["db",` + asJSON(t, oddName) + `]}}`,
	}
	srv, _ := recordingVault(t, routes)
	root := func(in map[string]any) map[string]string {
		t.Helper()
		node := treeOf(t, srv, in).Roots[0]
		return refs(node.Children, "", map[string]string{"": node.Ref})
	}
	if got, want := root(map[string]any{}), (map[string]string{
		"": "", "top": "top", "app/": "", "app/db": "app/db", "app/" + wantOdd: "app/" + oddName,
	}); !reflect.DeepEqual(got, want) {
		t.Errorf("the nodes open %q\nwant           %q", got, want)
	}
	if got, want := root(map[string]any{"path": "app/"}), (map[string]string{
		"": "", "db": "app/db", wantOdd: "app/" + oddName,
	}); !reflect.DeepEqual(got, want) {
		t.Errorf("walked from app/, the nodes open %q\nwant %q", got, want)
	}

	srv, _ = recordingVault(t, map[string]string{
		"/v1/sys/internal/ui/mounts/secret": `{"data":{"type":"kv","options":{"version":"1"}}}`,
		"/v1/secret":                        `{"data":{"keys":["top"]}}`,
	})
	if got, want := root(map[string]any{}), (map[string]string{"": "", "top": ""}); !reflect.DeepEqual(got, want) {
		t.Errorf("in a version 1 mount the nodes open %q, want none to", got)
	}
}
