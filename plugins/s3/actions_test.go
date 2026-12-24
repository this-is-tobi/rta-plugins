package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A bucket opens as its tree, and an object of the tree as what is known of it or
// as what it holds. A node is a key and names no bucket: the bucket is the page's,
// and the host hands it on only to an input of the same name and type, so one that
// is renamed on either side leaves a person to type what is on the screen.
func TestABucketOpensAsItsTreeAndAnObjectFromIt(t *testing.T) {
	want := map[string][]plugin.Action{
		"s3.bucket.list": {
			{Key: "enter", Label: "open", Target: "s3.object.tree", Source: plugin.ActionRow, Bare: true,
				Seed: map[string]string{"bucket": "Name"}},
		},
		"s3.object.tree": {
			{Key: "enter", Label: "show", Target: "s3.object.show", Source: plugin.ActionNode},
			{Key: "v", Label: "reveal", Target: "s3.object.get", Source: plugin.ActionNode},
		},
		"s3.object.show": {
			{Key: "v", Label: "reveal", Target: "s3.object.get", Source: plugin.ActionSelf},
		},
	}
	for id, actions := range want {
		page := capabilityOf(t, id)
		if !reflect.DeepEqual(page.Actions, actions) {
			t.Errorf("%s: actions = %+v\nwant %+v", id, page.Actions, actions)
		}
		// What a key's target cannot do without is what the key reads off the
		// screen, or an input of the page under the same name and type.
		for _, a := range actions {
			for _, f := range capabilityOf(t, a.Target).Inputs {
				handed := f.Positional && a.Source != plugin.ActionSelf || a.Seed[f.Name] != "" ||
					slices.ContainsFunc(page.Inputs, func(on plugin.Field) bool { return on.Name == f.Name && on.Type == f.Type })
				if f.Required && !handed {
					t.Errorf("%s: %s requires %s, which nothing on the page gives", id, a.Target, f.Name)
				}
			}
		}
	}

	// The row's bucket is in the column the key names, as the server has it.
	odd := "shop\u202egol"
	tbl := bucketTable([]minio.BucketInfo{{Name: odd}})
	if tbl.Columns[0].Name != "Name" || tbl.Value(0, 0) != odd {
		t.Errorf("a row does not give s3.object.tree its bucket: %+v %q", tbl.Columns, tbl.Values)
	}
}

// refs is the key each node of a tree opens, by the path its labels draw.
func refs(nodes []view.Node, at string, out map[string]string) map[string]string {
	for _, n := range nodes {
		out[at+n.Label] = n.Ref
		refs(n.Children, at+n.Label, out)
	}
	return out
}

// A node of the tree is one level of a key, below the prefix that was asked for,
// so the key it opens is what its label does not say. A folder is no object and
// opens nothing, and nor does a leaf that stands for two: which of them a person
// means is on no screen.
func TestALeafOfTheTreeKnowsItsWholeKey(t *testing.T) {
	srv := keyServer(t, "logs/2026/app.txt", "logs//odd.txt", "logs/a//b", "logs/a/b", "logs/empty/", "top")

	got := refs(treeOf(t, srv, map[string]any{}).Roots, "", map[string]string{})
	want := map[string]string{
		"test-bucket":                  "",
		"test-bucketlogs/":             "",
		"test-bucketlogs/2026/":        "",
		"test-bucketlogs/2026/app.txt": "logs/2026/app.txt",
		"test-bucketlogs/odd.txt":      "logs//odd.txt",
		"test-bucketlogs/a/":           "",
		"test-bucketlogs/a/b":          "",
		"test-bucketlogs/empty/":       "",
		"test-buckettop":               "top",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the tree opens %v\nwant %v", got, want)
	}

	under := refs(treeOf(t, srv, map[string]any{"prefix": "logs/2026/"}).Roots, "", map[string]string{})
	if got := under["test-bucket/logs/2026"+"app.txt"]; got != "logs/2026/app.txt" {
		t.Errorf("under a prefix the leaf opens %q, want the whole key: %v", got, under)
	}
}
