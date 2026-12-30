package main

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// actionsOf is the keys a capability declares, by the key pressed.
func actionsOf(t *testing.T, id string) map[string]plugin.Action {
	t.Helper()
	keys := map[string]plugin.Action{}
	for _, a := range declared(t, id).Actions {
		keys[a.Key] = a
	}
	return keys
}

// pressed is what the key a hands its target from row r of tbl: each input Seed maps, from
// the column it names. A column the table does not have is a box left empty, or a key that
// does nothing, and here it is a failure.
func pressed(t *testing.T, a plugin.Action, tbl view.Table, r int) map[string]any {
	t.Helper()
	in := map[string]any{}
	for input, column := range a.Seed {
		at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == column })
		if at < 0 {
			t.Fatalf("%s reads %s from a column %q the rows do not have: %+v", a.Key, input, column, tbl.Columns)
		}
		if in[input] = tbl.Rows[r][at]; tbl.Value(r, at) != "" {
			in[input] = tbl.Value(r, at)
		}
	}
	return in
}

const twoServers = `{"servers":[{"id":"s1","name":"web-1","status":"ACTIVE"},{"id":"s2","name":"db-1","status":"ERROR","fault":{"message":"No valid host was found."}}]}`

// sectionTable is the table of one section of a page.
func sectionTable(t *testing.T, v view.View, id string) view.Table {
	t.Helper()
	for _, s := range v.(view.Sections).Items {
		if s.ID == id {
			return s.View.(view.Table)
		}
	}
	t.Fatalf("no section %s", id)
	return view.Table{}
}

// A key on a server restarts, stops or starts a real one, and two projects have a web-1 as
// often as not. So the line that asks says the project and the region, and it says what
// the row was read in and not what is configured by the time it is read.
func TestAServerIsActedOnFromItsRowInTheProjectAndRegionTheRowSays(t *testing.T) {
	for _, tc := range []struct {
		list, section, key string
		target, sent       string
		confirm            bool
	}{
		{"openstack.server.list", "", "R", "openstack.server.restart", `{"reboot":{"type":"SOFT"}}`, true},
		{"openstack.server.list", "", "X", "openstack.server.stop", `{"os-stop":null}`, true},
		{"openstack.server.list", "", "s", "openstack.server.start", `{"os-start":null}`, true},
		// A server in ERROR takes no soft reboot, so this key opens the form with its box.
		{"openstack.overview", "servers", "R", "openstack.server.restart", `{"reboot":{"type":"SOFT"}}`, false},
		{"openstack.overview", "servers", "X", "openstack.server.stop", `{"os-stop":null}`, true},
	} {
		a, ok := actionsOf(t, tc.list)[tc.key]
		if !ok || a.Target != tc.target || a.Confirm != tc.confirm || a.Bare || a.Section != tc.section || a.Source != plugin.ActionRow {
			t.Errorf("%s on %s is %+v, want %s, asked about in a line: %v", tc.key, tc.list, a, tc.target, tc.confirm)
			continue
		}
		f := newFakeCloud(t, map[string]string{
			"/compute/v2.1/servers/detail":    twoServers,
			"/compute/v2.1/servers/s1/action": ``,
			"/compute/v2.1/limits":            `{"limits":{"absolute":{}}}`,
		})
		in := appCred(f)
		if tc.section != "" {
			in["detail"] = true
		}
		v, err := run(t, tc.list, in)
		if err != nil {
			t.Fatal(err)
		}
		tbl, ok := v.(view.Table)
		if !ok {
			tbl = sectionTable(t, v, tc.section)
		}
		given := pressed(t, a, tbl, 0)
		if want := map[string]any{"server": "web-1", "in-project": "demo", "in-region": "RegionOne"}; !maps.Equal(given, want) {
			t.Errorf("%s on a row of %s gives %v, want %v", tc.key, tc.list, given, want)
		}

		call := appCred(f)
		maps.Copy(call, given)
		if _, err := run(t, tc.target, call); err != nil {
			t.Fatalf("%s on a row of %s: %v", tc.key, tc.list, err)
		}
		if want := []string{"POST /compute/v2.1/servers/s1/action " + tc.sent}; !slices.Equal(f.sent, want) {
			t.Errorf("%s on a row of %s sent %q, want %q", tc.key, tc.list, f.sent, want)
		}
	}
	if got := slices.Sorted(maps.Keys(actionsOf(t, "openstack.overview"))); !slices.Equal(got, []string{"R", "X", "enter"}) {
		t.Errorf("a server in ERROR has the keys %v, and start is refused by one that is not stopped", got)
	}
}

// What a key on a server did is a line over the list, "rebooting web-1", and the list is read
// again under it: the state is on the row, and the project and the region were on the line
// that asked. A snapshot's receipt stays a page. No list here has the snapshots, so the name
// and the id it was given are nowhere else.
func TestAServerIsActedOnWithoutLeavingTheList(t *testing.T) {
	for id, want := range map[string]string{
		"openstack.server.start":   "starting web-1",
		"openstack.server.stop":    "stopping web-1",
		"openstack.server.restart": "rebooting web-1",
	} {
		if !declared(t, id).Flash {
			t.Errorf("%s opens its receipt as a page over the list it was run from", id)
		}
		f := newFakeCloud(t, map[string]string{
			"/compute/v2.1/servers/detail":    twoServers,
			"/compute/v2.1/servers/s1/action": ``,
		})
		v, err := run(t, id, with(appCred(f), "server", "web-1"))
		if err != nil {
			t.Fatal(err)
		}
		if first := v.(view.KeyValue).Pairs[0]; first.Key+" "+first.Value != want {
			t.Errorf("%s says %q over the list, want %q", id, first.Key+" "+first.Value, want)
		}
	}
	if declared(t, "openstack.volume.snapshot").Flash {
		t.Error("the name and the id of a snapshot are gone with the footer")
	}
}

// A snapshot is asked for on the row of the volume, by the same rules. The row has a name,
// the volume's, and the snapshot has one too: handed over, it named every snapshot after
// its volume and nothing else, where the default says when it was taken as well.
func TestAVolumeIsSnapshottedFromItsRowUnderANameOfTheSnapshotsOwn(t *testing.T) {
	a, ok := actionsOf(t, "openstack.volume.list")["B"]
	if !ok || a.Target != "openstack.volume.snapshot" || !a.Confirm || a.Bare || a.Source != plugin.ActionRow {
		t.Fatalf("B on a volume is %+v, want a snapshot asked about in a line", a)
	}
	f := newFakeCloud(t, map[string]string{
		"/volume/v3/p1/volumes/detail": `{"volumes":[{"id":"v1","name":"db-data","status":"available"}]}`,
		"/volume/v3/p1/snapshots":      `{"snapshot":{"id":"snap1","name":"db-data 2026-12-24T03:04Z","status":"creating"}}`,
	})
	v, err := run(t, "openstack.volume.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if a.Seed["name"] == "" || slices.ContainsFunc(tbl.Columns, func(c view.Column) bool { return strings.EqualFold(c.Name, a.Seed["name"]) }) {
		t.Errorf("the snapshot's name is read from the column %q of the volume's row", a.Seed["name"])
	}
	a.Seed = maps.Clone(a.Seed)
	delete(a.Seed, "name")
	given := pressed(t, a, tbl, 0)
	if want := map[string]any{"volume": "db-data", "in-project": "demo", "in-region": "RegionOne"}; !maps.Equal(given, want) {
		t.Errorf("B on a row gives %v, want %v", given, want)
	}
	call := appCred(f)
	maps.Copy(call, given)
	v, err = run(t, a.Target, call)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 1 || !strings.HasPrefix(f.sent[0], `POST /volume/v3/p1/snapshots {"snapshot":{"name":"db-data 20`) {
		t.Errorf("sent %q, want a snapshot named after the volume and the time", f.sent)
	}
	said := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		said[p.Key] = p.Value
	}
	if said["project"] != "demo" || said["region"] != "RegionOne" {
		t.Errorf("the receipt says %v, want where the snapshot is", said)
	}
}

// A call that says where it is meant changes nothing anywhere else: the credentials may be
// another project's by the time it is made, and a server of the same name is there too.
func TestACallMeantForAnotherProjectOrRegionChangesNothing(t *testing.T) {
	for _, tc := range []struct {
		name        string
		given       map[string]any
		code, input string
		message     string
	}{
		{"another project", map[string]any{"in-project": "shop"}, "openstack.project.other", "in-project",
			"the credentials are for project demo, and this call is for shop"},
		{"another region", map[string]any{"in-region": "RegionTwo"}, "openstack.region.other", "in-region",
			"the region asked is RegionOne, and this call is for RegionTwo"},
		{"the project by name", map[string]any{"in-project": "demo", "in-region": "RegionOne"}, "", "", ""},
		{"the project by id", map[string]any{"in-project": "p1"}, "", "", ""},
	} {
		for id, record := range map[string]string{
			"openstack.server.start": "server", "openstack.server.stop": "server", "openstack.server.restart": "server",
			"openstack.volume.snapshot": "volume",
		} {
			f := newFakeCloud(t, map[string]string{
				"/compute/v2.1/servers/detail":    twoServers,
				"/compute/v2.1/servers/s1/action": ``,
				"/volume/v3/p1/volumes/detail":    `{"volumes":[{"id":"v1","name":"web-1","status":"available"}]}`,
				"/volume/v3/p1/snapshots":         `{"snapshot":{"id":"snap1","name":"before","status":"creating"}}`,
			})
			in := with(appCred(f), record, "web-1")
			maps.Copy(in, tc.given)
			_, verr := reach(t, id, plugin.Inputs{Caller: in})
			if tc.code == "" {
				if verr != nil || len(f.sent) != 1 {
					t.Errorf("%s, %s: %v, sent %q", id, tc.name, verr, f.sent)
				}
				continue
			}
			if code(verr) != tc.code || verr.Input != tc.input || verr.Message != tc.message || !strings.HasPrefix(verr.Hint, "nothing was changed") {
				t.Errorf("%s, %s: %+v, want %s: %q", id, tc.name, verr, tc.code, tc.message)
			}
			if len(f.sent) != 0 {
				t.Errorf("%s, %s: sent %q", id, tc.name, f.sent)
			}
		}
	}
}

// A region the cloud does not offer the service in is what is wrong, whatever region the
// call was meant for.
func TestARegionWithNoServiceIsSaidToHaveNoneBeforeItIsSaidToBeAnother(t *testing.T) {
	f := newFakeCloud(t, map[string]string{"/compute/v2.1/servers/detail": twoServers})
	in := with(with(with(appCred(f), "server", "web-1"), "region", "Nowhere"), "in-region", "RegionOne")
	if _, verr := reach(t, "openstack.server.stop", plugin.Inputs{Caller: in}); code(verr) != "openstack.service.missing" || len(f.sent) != 0 {
		t.Errorf("%+v, sent %q, want openstack.service.missing", verr, f.sent)
	}
}

// A preview asks the cloud nothing, so where the call is meant is said as the condition it
// is and not as a fact.
func TestAPreviewSaysWhereTheCallIsMeantWithoutAskingTheCloud(t *testing.T) {
	f := newFakeCloud(t, nil)
	for want, given := range map[string]map[string]any{
		"": {},
		", if its credentials are for project demo":                             {"in-project": "demo"},
		", if its region is RegionOne":                                          {"in-region": "RegionOne"},
		", if its credentials are for project demo and its region is RegionOne": {"in-project": "demo", "in-region": "RegionOne"},
	} {
		in := with(appCred(f), "server", "web-1")
		maps.Copy(in, given)
		v, err := sdktest.Run(context.Background(), Plugin(), "openstack.server.stop", in, true)
		if err != nil {
			t.Fatal(err)
		}
		if got, whole := v.(view.Text).Body, "would stop server web-1 on the cloud at "+strings.TrimPrefix(f.URL, "http://")+want; got != whole {
			t.Errorf("the preview says %q, want %q", got, whole)
		}
	}
	v, err := sdktest.Run(context.Background(), Plugin(), "openstack.volume.snapshot", with(with(appCred(f), "volume", "db-data"), "in-project", "demo"), true)
	if err != nil || !strings.HasSuffix(v.(view.Text).Body, ", if its credentials are for project demo") {
		t.Errorf("the preview of a snapshot is %v, %v", v, err)
	}
	if f.auth != nil {
		t.Error("the preview authenticated")
	}
}

// Neither a server list nor a receipt said where the server was, and the settings may name
// no region at all, which is the catalog's first one and not none.
func TestAReceiptSaysTheProjectAndTheRegionActedIn(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail":    twoServers,
		"/compute/v2.1/servers/s1/action": ``,
	})
	v, err := run(t, "openstack.server.stop", with(appCred(f), "server", "web-1"))
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		said[p.Key] = p.Value
	}
	if want := map[string]string{"stopping": "web-1", "id": "s1", "was": "ACTIVE", "project": "demo", "region": "RegionOne"}; !reflect.DeepEqual(said, want) {
		t.Errorf("the receipt says %v, want %v", said, want)
	}
}
