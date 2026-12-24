package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, the ones a program keys the row on, and the ones a line too short gives
// up, first to go first.
type hints struct{ title, ids, spare string }

func hintsOf(tbl view.Table) hints {
	var ids, spare []string
	for _, c := range tbl.Columns {
		if c.Role == view.RoleID {
			ids = append(ids, c.Name)
		}
	}
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	return hints{tbl.Columns[tbl.TitleColumn()].Name, strings.Join(ids, ", "), strings.Join(spare, ", ")}
}

// The id beside a name is declared as one, and is the first thing a line too
// short does without, after what every row says alike: where the servers are. What is wrong with a row, its status or its fault, is
// never given up.
func TestAListingSaysWhichColumnIsTheIDAndWhatGoesFirst(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail":  `{"servers":[]}`,
		"/volume/v3/p1/volumes/detail":  `{"volumes":[]}`,
		"/network/v2.0/networks":        `{"networks":[]}`,
		"/network/v2.0/floatingips":     `{"floatingips":[]}`,
		"/network/v2.0/security-groups": `{"security_groups":[]}`,
	})
	for id, want := range map[string]hints{
		"openstack.server.list":     {"Name", "ID", "Project, Region, ID, Zone, Created, Flavor"},
		"openstack.volume.list":     {"Name", "ID", "Project, Region, ID, Bootable, Created, Type, Attached to"},
		"openstack.network.list":    {"Name", "ID", "ID"},
		"openstack.floatingip.list": {title: "Address", ids: "ID"},
		"openstack.secgroup.list":   {title: "Group", spare: "Ethertype"},
	} {
		v, err := run(t, id, appCred(f))
		if err != nil {
			t.Fatal(err)
		}
		if got := hintsOf(v.(view.Table)); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", id, got, want)
		}
	}
}

// Two of a kind may bear one name, and one made for something else, as a
// server's disk is, often has none. Only the id says which row is which there,
// and it is what the refusal of a name that two servers share answers with, so
// a list that holds such a row never gives the ids up.
func TestTheIDsStayWhereANameDoesNotSayWhichRowItIs(t *testing.T) {
	for id, at := range map[string]struct{ path, key string }{
		"openstack.server.list":  {"/compute/v2.1/servers/detail", "servers"},
		"openstack.volume.list":  {"/volume/v3/p1/volumes/detail", "volumes"},
		"openstack.network.list": {"/network/v2.0/networks", "networks"},
	} {
		for rows, given := range map[string]bool{
			`{"id":"a","name":"api"},{"id":"b","name":"web"}`: true,
			`{"id":"a","name":"api"},{"id":"b","name":"api"}`: false,
			`{"id":"a","name":"api"},{"id":"b","name":""}`:    false,
		} {
			f := newFakeCloud(t, map[string]string{at.path: `{"` + at.key + `":[` + rows + `]}`})
			v, err := run(t, id, appCred(f))
			if err != nil {
				t.Fatal(err)
			}
			got := hintsOf(v.(view.Table))
			if strings.Contains(got.spare, "ID") != given || (got.ids == "ID") != given {
				t.Errorf("%s of %s: got %+v, want the ids given up: %v", id, rows, got, given)
			}
		}
	}
}
