package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A name a stranger can choose — a secret's path or key, a policy, a mount, a
// transit key — is shown the way a person reads it in a list of names: as it
// is when it reads as itself, spaces and accents included, and otherwise in
// double quotes with each character they would not see written out. Without
// that an escape sequence in a key came out as another, ordinary name, and a
// newline split a row. Each of these runs a capability against a Vault that
// holds one such name and one ordinary name, and reads what comes back as the
// reader would, in the table, the tree, the pairs or the sentence.

const (
	// oddName holds an escape sequence and a newline, which no renderer may
	// draw as the name it would be without them.
	oddName = "a\x1b[31mb\nc"
	wantOdd = `"a\u001b[31mb\nc"`
	// plainName is one that reads as itself: a space and an accent.
	plainName = "mon secret é"
)

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// drawsAsItself fails when s holds a byte a renderer would act on, which is
// what a name shown as it is would have carried to the terminal.
func drawsAsItself(t *testing.T, what, s string) {
	t.Helper()
	if strings.ContainsAny(s, "\x1b\n") {
		t.Errorf("%s = %q holds a character that does not draw as itself", what, s)
	}
}

func sameSet(t *testing.T, what string, got, want []string) {
	t.Helper()
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
	for _, g := range got {
		drawsAsItself(t, what, g)
	}
}

func firstColumn(t *testing.T, v view.View) []string {
	t.Helper()
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("view is %s, want a Table", view.TypeOf(v))
	}
	var out []string
	for _, row := range tbl.Rows {
		out = append(out, row[0])
	}
	return out
}

// firstValues is what a program reads, and a row's action is handed, from the
// first column: the names themselves, which the column says it holds. Read off
// the drawing instead, a quoted name was another secret's, or no secret's, and
// anyone who may write a name can spell one like another's.
func firstValues(t *testing.T, v view.View) []string {
	t.Helper()
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("view is %s, want a Table", view.TypeOf(v))
	}
	if kind := tbl.Columns[0].Kind; kind != view.KindName {
		t.Errorf("column %s is %q, want %q", tbl.Columns[0].Name, kind, view.KindName)
	}
	var out []string
	for i := range tbl.Rows {
		out = append(out, tbl.Value(i, 0))
	}
	return out
}

// sameItems is whether got and want hold the same strings, in any order.
func sameItems(got, want []string) bool {
	got, want = slices.Clone(got), slices.Clone(want)
	slices.Sort(got)
	slices.Sort(want)
	return slices.Equal(got, want)
}

func pairsOf(t *testing.T, v view.View) map[string]string {
	t.Helper()
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("view is %s, want a KeyValue", view.TypeOf(v))
	}
	out := map[string]string{}
	for _, p := range kv.Pairs {
		out[p.Key] = p.Value
		drawsAsItself(t, "key "+p.Key, p.Key)
		drawsAsItself(t, "value of "+p.Key, p.Value)
	}
	return out
}

func TestAListedSecretNameThatDoesNotDrawAsItselfIsShownQuoted(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/metadata": `{"data":{"keys":` + asJSON(t, []string{oddName, oddName + "/", plainName, plainName + "/"}) + `}}`,
	})
	v, err := runKVList(context.Background(), mountReq(t, "vault.kv.list", srv.URL, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	// A folder keeps the "/" that marks it outside the quotes, since the
	// description tells a reader to look for a name that ends in one.
	sameSet(t, "names", firstColumn(t, v), []string{wantOdd, wantOdd + "/", plainName, plainName + "/"})
	// And its value is the entry as Vault listed it, "/" and all: a folder and
	// a secret may share a name, and the slash is all that tells them apart.
	listed := []string{oddName, oddName + "/", plainName, plainName + "/"}
	if got := firstValues(t, v); !sameItems(got, listed) {
		t.Errorf("values = %q, want %q", got, listed)
	}
}

func TestTheTreeShowsASecretNameThatDoesNotDrawAsItselfQuoted(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/metadata":              `{"data":{"keys":` + asJSON(t, []string{oddName, oddName + "/", plainName, plainName + "/"}) + `}}`,
		"/v1/secret/metadata/" + oddName:   `{"data":{"keys":` + asJSON(t, []string{"in" + oddName}) + `}}`,
		"/v1/secret/metadata/" + plainName: `{"data":{"keys":["inside"]}}`,
	})
	tree := treeOf(t, srv, map[string]any{})

	var labels, inner []string
	for _, n := range tree.Roots[0].Children {
		labels = append(labels, n.Label)
		for _, c := range n.Children {
			inner = append(inner, c.Label)
		}
	}
	sameSet(t, "labels", labels, []string{wantOdd, wantOdd + "/", plainName, plainName + "/"})
	// The walk went on into the folder under its real name, which is what
	// the server knows it by.
	sameSet(t, "labels inside the folders", inner, []string{`"ina\u001b[31mb\nc"`, "inside"})
}

func TestTheTreesRootNamesTheStartingPathQuotedWhenItDoesNotDrawAsItself(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/metadata/" + oddName:   `{"data":{"keys":["x"]}}`,
		"/v1/secret/metadata/" + plainName: `{"data":{"keys":["x"]}}`,
	})
	for path, want := range map[string]string{
		oddName:   `"secret/a\u001b[31mb\nc"`,
		plainName: "secret/" + plainName,
	} {
		got := treeOf(t, srv, map[string]any{"path": path}).Roots[0].Label
		if got != want {
			t.Errorf("root for %q = %q, want %q", path, got, want)
		}
		drawsAsItself(t, "root", got)
	}
}

func TestARevealedSecretsFieldNamesAreShownQuotedWhenTheyDoNotDrawAsThemselves(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/data/app/db": `{"data":{"data":` + asJSON(t, map[string]string{oddName: "v1", plainName: "v2"}) +
			`,"metadata":{"version":1}}}`,
	})
	v, err := runKVGet(context.Background(), mountReq(t, "vault.kv.get", srv.URL, map[string]any{"path": "app/db"}))
	if err != nil {
		t.Fatal(err)
	}
	got := pairsOf(t, v)
	if got[wantOdd] != "v1" || got[plainName] != "v2" || len(got) != 2 {
		t.Errorf("fields = %q, want the odd name quoted and the plain one as it is", got)
	}
}

func TestAWrittenSecretsPathIsShownQuotedWhenItDoesNotDrawAsItself(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/data/" + oddName:   `{"data":{"version":2,"created_time":"2024-05-06T07:08:09Z"}}`,
		"/v1/secret/data/" + plainName: `{"data":{"version":2,"created_time":"2024-05-06T07:08:09Z"}}`,
	})
	for path, want := range map[string]string{oddName: wantOdd, plainName: plainName} {
		v, err := runKVSet(context.Background(), mountReq(t, "vault.kv.set", srv.URL,
			map[string]any{"path": path, "data": []string{"k=v"}}))
		if err != nil {
			t.Fatal(err)
		}
		if got := pairsOf(t, v)["path"]; got != want {
			t.Errorf("path for %q = %q, want %q", path, got, want)
		}

		pv, err := runKVSet(context.Background(), dryReq(t, "vault.kv.set", srv.URL,
			map[string]any{"path": path, "data": []string{"k=v"}}))
		if err != nil {
			t.Fatal(err)
		}
		body := pv.(view.Text).Body
		wantWhere := "secret/" + path
		if path == oddName {
			wantWhere = `"secret/a\u001b[31mb\nc"`
		}
		if !strings.HasPrefix(body, "would set "+wantWhere+" with 1 field") {
			t.Errorf("preview for %q = %q, want it to name %s", path, body, wantWhere)
		}
		drawsAsItself(t, "preview", body)
	}
}

// The three that act on a version say where in the same sentence for the
// preview and for what they did.
func TestAVersionCallNamesThePathQuotedWhenItDoesNotDrawAsItself(t *testing.T) {
	routes := map[string]string{}
	for _, name := range []string{oddName, plainName} {
		for _, verb := range []string{"data", "delete", "undelete", "destroy"} {
			routes["/v1/secret/"+verb+"/"+name] = `{}`
		}
		routes["/v1/secret/metadata/"+name] = keptBody
	}
	srv, _ := recordingVault(t, routes)
	for _, tc := range []struct {
		id   string
		run  func(context.Context, plugin.Request) (view.View, error)
		verb string
	}{
		{"vault.kv.delete", runKVDelete, "delete"},
		{"vault.kv.undelete", runKVUndelete, "bring back"},
		{"vault.kv.destroy", runKVDestroy, "destroy"},
	} {
		for path, where := range map[string]string{oddName: `"secret/a\u001b[31mb\nc"`, plainName: "secret/" + plainName} {
			values := func() map[string]any { return map[string]any{"path": path, "versions": []string{"1"}} }
			preview, err := tc.run(context.Background(), dryReq(t, tc.id, srv.URL, values()))
			if err != nil {
				t.Fatalf("%s preview: %v", tc.id, err)
			}
			if body := preview.(view.Text).Body; !strings.Contains(body, "version 1 of "+where) {
				t.Errorf("%s preview for %q = %q, want it to name %s", tc.id, path, body, where)
			} else {
				drawsAsItself(t, tc.id+" preview", body)
			}
			done, err := tc.run(context.Background(), mountReq(t, tc.id, srv.URL, values()))
			if err != nil {
				t.Fatalf("%s: %v", tc.id, err)
			}
			if body := done.(view.Text).Body; !strings.Contains(body, "version 1 of "+where) {
				t.Errorf("%s for %q = %q, want it to name %s", tc.id, path, body, where)
			} else {
				drawsAsItself(t, tc.id, body)
			}
		}
	}
}

const policiesRoute = "/v1/sys/policies/acl"

func policyListBody(t *testing.T) string {
	t.Helper()
	return `{"data":{"keys":` + asJSON(t, []string{oddName, plainName, "default"}) + `}}`
}

func TestAPolicyNameThatDoesNotDrawAsItselfIsShownQuoted(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{policiesRoute: policyListBody(t)})
	want := []string{wantOdd, plainName, "default"}

	v, err := runPolicyList(context.Background(), mountReq(t, "vault.policy.list", srv.URL, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	sameSet(t, "policies", firstColumn(t, v), want)
	// enter on a row shows its policy, and is handed the name, not its drawing.
	named := []string{oddName, plainName, "default"}
	if got := firstValues(t, v); !sameItems(got, named) {
		t.Errorf("policy values = %q, want %q", got, named)
	}

	// The page lists them in the table the capability does.
	srv, _ = recordingVault(t, map[string]string{
		policiesRoute:                policyListBody(t),
		"/v1/sys/seal-status":        `{"sealed":false,"initialized":true,"version":"1.0.0"}`,
		"/v1/auth/token/lookup-self": `{"data":{"policies":["default"],"ttl":3600}}`,
	})
	pv, err := overviewOf(t, srv, true)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range pv.(view.Sections).Items {
		if s.Key() == "policies" {
			found = true
			sameSet(t, "overview policies", firstColumn(t, s.View), want)
			if got := firstValues(t, s.View); !sameItems(got, named) {
				t.Errorf("overview policy values = %q, want %q", got, named)
			}
		}
	}
	if !found {
		t.Fatal("the overview has no policies section")
	}
}

func TestATokensPoliciesAndDisplayNameAreShownQuotedWhenTheyDoNotDrawAsThemselves(t *testing.T) {
	for _, tc := range []struct {
		name, display, policies string
	}{
		{"names that do not draw as themselves", oddName, wantOdd + ", " + plainName},
		{"ordinary names", plainName, "default, " + plainName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policies := []string{"default", plainName}
			if tc.display == oddName {
				policies = []string{oddName, plainName}
			}
			srv, _ := recordingVault(t, map[string]string{
				"/v1/auth/token/lookup-self": `{"data":{"display_name":` + asJSON(t, tc.display) +
					`,"policies":` + asJSON(t, policies) + `,"ttl":3600}}`,
				"/v1/sys/seal-status": `{"sealed":false,"initialized":true,"version":"1.0.0"}`,
			})
			wantDisplay := tc.display
			if tc.display == oddName {
				wantDisplay = wantOdd
			}

			v, err := runTokenStatus(context.Background(), mountReq(t, "vault.token.status", srv.URL, map[string]any{}))
			if err != nil {
				t.Fatal(err)
			}
			got := pairsOf(t, v)
			if got["display name"] != wantDisplay || got["policies"] != tc.policies {
				t.Errorf("token status = %q, want display name %q and policies %q", got, wantDisplay, tc.policies)
			}

			ov, err := overviewOf(t, srv, false)
			if err != nil {
				t.Fatal(err)
			}
			if got := pairsOf(t, ov)["policies"]; got != tc.policies {
				t.Errorf("overview policies = %q, want %q", got, tc.policies)
			}
		})
	}
}

func TestALeaseIDIsShownQuotedWhenItsRoleDoesNotDrawAsItself(t *testing.T) {
	for id, want := range map[string]string{
		"database/creds/" + oddName + "/x7": `"database/creds/a\u001b[31mb\nc/x7"`,
		"database/creds/" + plainName:       "database/creds/" + plainName,
	} {
		srv, _ := recordingVault(t, map[string]string{
			"/v1/sys/leases/lookup": `{"data":{"id":` + asJSON(t, id) + `,"ttl":60,"renewable":true}}`,
		})
		v, err := runLeaseShow(context.Background(), mountReq(t, "vault.lease.show", srv.URL, map[string]any{"id": id}))
		if err != nil {
			t.Fatal(err)
		}
		got := pairsOf(t, v)
		if got["id"] != want || got["renewable"] != "true" {
			t.Errorf("lease = %q, want id %q", got, want)
		}
	}
}

func TestAWrappedSecretsFieldNamesAndCreationPathAreShownQuotedWhenTheyDoNotDrawAsThemselves(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{
		"/v1/sys/wrapping/unwrap": `{"data":` + asJSON(t, map[string]string{oddName: "v1", plainName: "v2"}) + `}`,
		"/v1/sys/wrapping/lookup": `{"data":{"creation_path":` + asJSON(t, "secret/data/"+oddName) + `,"creation_ttl":300}}`,
	})
	v, err := runWrapGet(context.Background(), mountReq(t, "vault.wrap.get", srv.URL, map[string]any{"wrapping-token": "hvs.x"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := pairsOf(t, v); got[wantOdd] != "v1" || got[plainName] != "v2" || len(got) != 2 {
		t.Errorf("unwrapped fields = %q, want the odd name quoted and the plain one as it is", got)
	}

	pv, err := runWrapGet(context.Background(), dryReq(t, "vault.wrap.get", srv.URL, map[string]any{"wrapping-token": "hvs.x"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pairsOf(t, pv)["creation_path"], `"secret/data/a\u001b[31mb\nc"`; got != want {
		t.Errorf("creation_path = %q, want %q", got, want)
	}

	srv, _ = recordingVault(t, map[string]string{
		"/v1/sys/wrapping/lookup": `{"data":{"creation_path":"secret/data/` + plainName + `","creation_ttl":300}}`,
	})
	pv, err = runWrapGet(context.Background(), dryReq(t, "vault.wrap.get", srv.URL, map[string]any{"wrapping-token": "hvs.x"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pairsOf(t, pv)["creation_path"], "secret/data/"+plainName; got != want {
		t.Errorf("creation_path = %q, want it as it is, %q", got, want)
	}
}

func TestATransitPreviewNamesTheKeyQuotedWhenItDoesNotDrawAsItself(t *testing.T) {
	for key, want := range map[string]string{
		oddName:   `with "transit/encrypt/a\u001b[31mb\nc"`,
		plainName: "with transit/encrypt/" + plainName,
	} {
		v, err := runTransitEncrypt(context.Background(), dryReq(t, "vault.transit.encrypt", "http://127.0.0.1:1",
			map[string]any{"key": key, "plaintext": "hello"}))
		if err != nil {
			t.Fatal(err)
		}
		body := v.(view.Text).Body
		if !strings.HasSuffix(body, want) {
			t.Errorf("preview for %q = %q, want it to end %q", key, body, want)
		}
		drawsAsItself(t, "preview", body)
	}
}

func TestAClusterNameIsShownQuotedWhenItDoesNotDrawAsItself(t *testing.T) {
	for name, want := range map[string]string{oddName: wantOdd, plainName: plainName} {
		srv, _ := recordingVault(t, map[string]string{
			"/v1/sys/seal-status": `{"sealed":false,"initialized":true,"version":"1.0.0","storage_type":"raft","cluster_name":` +
				asJSON(t, name) + `}`,
		})
		r := mountReq(t, "vault.seal.status", srv.URL, map[string]any{})
		v, err := runSealStatus(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		if got := pairsOf(t, v)["cluster"]; got != want {
			t.Errorf("cluster = %q, want %q", got, want)
		}

		client, verr := connect(r)
		if verr != nil {
			t.Fatal(verr)
		}
		after := sealStateAfter(context.Background(), client, r)
		if !strings.HasPrefix(after, want+" is unsealed") {
			t.Errorf("read-back for %q = %q, want it to open on %s", name, after, want)
		}
		drawsAsItself(t, "read-back", after)
	}
}

func TestTheMountsAVaultHasAreListedQuotedWhenTheyDoNotDrawAsThemselves(t *testing.T) {
	srv, _ := recordingVault(t, map[string]string{
		"/v1/sys/mounts": `{"data":` + asJSON(t, map[string]any{
			oddName + "/":   map[string]string{"type": "kv"},
			"homelab/":      map[string]string{"type": "kv"},
			plainName + "/": map[string]string{"type": "kv"},
		}) + `}`,
	})
	_, err := runKVList(context.Background(), mountReq(t, "vault.kv.list", srv.URL, map[string]any{"mount": "typo"}))
	verr := view.AsError(err, "")
	if verr == nil || verr.Code != "vault.kv.mount.unknown" {
		t.Fatalf("err = %v, want vault.kv.mount.unknown", err)
	}
	if want := "its KV mounts are: " + wantOdd + ", homelab, " + plainName; verr.Hint != want {
		t.Errorf("hint = %q, want %q", verr.Hint, want)
	}
	drawsAsItself(t, "hint", verr.Hint)
}

// drawnTail is what follows the call on a name in the answer to a call on the
// name's drawing, for what a list calls the name.
func drawnTail(what string) string {
	return " names it — a list draws a " + what + " that does not read as itself in quotes, as a JSON string, " +
		"and this is that drawing: the " + what + " is the string decoded"
}

// An agent is shown a path or a policy only as its cell, and the cell of a
// name that does not read as itself is the name in quotes, as a JSON string.
// A folder's listing draws its entries without the folder, so the path an
// agent builds from one is the folder, a slash and the entry's drawing.
// Copied as it reads, it names nothing, and the refusal sent the agent back
// to the listing it had copied the cell from. The refusal hands over the call
// on the name the cell draws instead, once Vault says it holds it.
func TestACallOnANamesDrawingIsHandedTheCallOnTheName(t *testing.T) {
	gone := "gone\nsecret"
	srv, _ := recordingVault(t, map[string]string{
		"/v1/secret/metadata/app/" + oddName: metadataBody,
		"/v1/secret/metadata/" + oddName:     metadataBody,
		"/v1/kv/metadata/app/" + oddName:     metadataBody,
		"/v1/sys/policies/acl/" + oddName:    `{"data":{"name":"x","policy":"path \"app/*\" {}"}}`,
	})
	refused := func(sf plugin.Surface, id string, values map[string]any) *view.Error {
		t.Helper()
		_, err := capabilityByID(t, id).Run(context.Background(), mountReq(t, id, srv.URL, values).WithSurface(sf))
		return view.AsError(err, "")
	}

	for _, tc := range []struct {
		id, input, given, name, what, tool string
	}{
		{"vault.kv.get", "path", "app/" + wantOdd, "app/" + oddName, "path", "vault_kv_get"},
		{"vault.kv.get", "path", wantOdd, oddName, "path", "vault_kv_get"},
		{"vault.kv.history", "path", "app/" + wantOdd, "app/" + oddName, "path", "vault_kv_history"},
		{"vault.policy.get", "name", wantOdd, oddName, "policy", "vault_policy_get"},
	} {
		want := "`" + tc.tool + " {\"" + tc.input + "\":" + asJSON(t, tc.name) + "}`" + drawnTail(tc.what)
		if ve := refused(plugin.SurfaceMCP, tc.id, map[string]any{tc.input: tc.given}); ve == nil || ve.Hint != want {
			t.Errorf("an agent's %s on %s: %+v, want the hint %q", tc.id, tc.given, ve, want)
		}
	}

	// A person's call is handed back with the mount it read, which the call on
	// the name would otherwise read in whichever the configuration names.
	values := map[string]any{"path": "app/" + wantOdd, "mount": "kv"}
	cli := mountReq(t, "vault.kv.get", srv.URL, values).WithSurface(plugin.SurfaceCLI)
	want := nextCall(cli, "vault.kv.get", plugin.Arg{Name: "path", Value: "app/" + oddName, Positional: true},
		plugin.Arg{Name: "mount", Value: "kv"}) + drawnTail("path")
	if ve := refused(plugin.SurfaceCLI, "vault.kv.get", values); ve == nil || ve.Hint != want {
		t.Errorf("a person's call on the drawing: %+v, want the hint %q", ve, want)
	}
	if !strings.Contains(want, "--mount kv") {
		t.Errorf("the call handed on is %q, which names no mount", want)
	}

	// The drawing of a name Vault does not hold either, and a name that is no
	// drawing at all, keep the refusal as it was: there is no call to hand on.
	for _, tc := range []struct{ id, input, given, code string }{
		{"vault.kv.get", "path", "app/" + plugin.ListedName(gone), "vault.notfound"},
		{"vault.kv.get", "path", "app/absent", "vault.notfound"},
		{"vault.kv.history", "path", "app/" + plugin.ListedName(gone), "vault.notfound"},
		{"vault.policy.get", "name", plugin.ListedName(gone), "vault.policy.notfound"},
		{"vault.policy.get", "name", "absent", "vault.policy.notfound"},
	} {
		if ve := refused(plugin.SurfaceMCP, tc.id, map[string]any{tc.input: tc.given}); ve == nil || ve.Code != tc.code ||
			strings.Contains(ve.Hint, "names it") {
			t.Errorf("%s on %q: %+v, want %s with the hint it had", tc.id, tc.given, ve, tc.code)
		}
	}
}

// A path whose name, or a folder on the way to it, opens with a quotation mark
// is spelled the way a list draws another: a folder's listing draws its
// entries by name, and the path a reader builds from one is the folder, a
// slash and the entry as the row drew it. Written, it stands where that
// reader lands, in place of the secret the row drew, and the answer that
// would have handed over the call on that secret never comes. vault.kv.set
// refuses one before anything is sent, a dry run included.
func TestASecretIsNeverWrittenAtAPathThatOpensANameWithAQuotationMark(t *testing.T) {
	for _, path := range []string{wantOdd, "app/" + wantOdd, `app/"db/password`, `"plain`} {
		for _, r := range []plugin.Request{
			mountReq(t, "vault.kv.set", "http://127.0.0.1:1", map[string]any{"path": path, "data": []string{"user=app"}}),
			dryReq(t, "vault.kv.set", "http://127.0.0.1:1", map[string]any{"path": path, "data": []string{"user=app"}}),
		} {
			_, err := runKVSet(context.Background(), r)
			if ve := view.AsError(err, ""); ve == nil || ve.Code != "vault.kv.path.quoted" || ve.Input != "path" {
				t.Errorf("set %s (dry run %v): %+v, want vault.kv.path.quoted on path", path, r.DryRun, ve)
			}
		}
	}
	// A quotation mark anywhere but first in a name spells no drawing.
	for _, path := range []string{`app/say "hi"`, `app/db"`} {
		r := dryReq(t, "vault.kv.set", "http://127.0.0.1:1", map[string]any{"path": path, "data": []string{"user=app"}})
		if _, err := runKVSet(context.Background(), r); err != nil {
			t.Errorf("set %s: %v, want the dry run's preview", path, err)
		}
	}
}
