package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	shownID  = "3fa85f64-5717-4562-b3fc-2c963f66afa6"
	imageAt  = "/image/v2/images/img-1"
	volumeAt = "/volume/v3/p1/volumes/detail"
	shownAt  = "/compute/v2.1/servers/" + shownID
	eventsAt = shownAt + "/os-instance-actions"
)

// recorded is the server's whole record as an administrator is given it, with more merged
// over it. What must be on no page holds the word unseen.
func recorded(t *testing.T, more map[string]any) string {
	t.Helper()
	sv := map[string]any{
		"id": shownID, "name": "web-1", "status": "ACTIVE", "created": "2026-12-01T10:00:00Z",
		"flavor": map[string]any{"original_name": "m1.small", "vcpus": 2, "ram": 4096, "disk": 20,
			"extra_specs": map[string]any{"hw:unseen": "unseen"}},
		"image": map[string]any{"id": "img-1"}, "key_name": "ops", "tags": []string{"prod", "web"},
		"addresses": map[string]any{"private": []any{
			map[string]any{"addr": "10.0.0.5", "OS-EXT-IPS:type": "fixed"},
			map[string]any{"addr": "203.0.113.7", "OS-EXT-IPS:type": "floating"}}},
		"security_groups":                      []any{map[string]any{"name": "web"}, map[string]any{"name": "default"}, map[string]any{"name": "web"}},
		"metadata":                             map[string]any{"owner": "unseen", "app": "unseen"},
		"OS-EXT-AZ:availability_zone":          "az1",
		"OS-EXT-SRV-ATTR:host":                 "compute-07",
		"OS-EXT-SRV-ATTR:user_data":            "unseen",
		"OS-EXT-STS:power_state":               1,
		"OS-EXT-STS:task_state":                nil,
		"OS-SRV-USG:launched_at":               "2026-12-01T10:01:00.000000",
		"os-extended-volumes:volumes_attached": []any{map[string]any{"id": "v1"}},
		"adminPass":                            "unseen",
	}
	for k, v := range more {
		sv[k] = v
	}
	body, err := json.Marshal(map[string]any{"server": sv})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// instance is a cloud with that one server and all that hangs on it.
func instance(t *testing.T, more map[string]any) *fakeCloud {
	t.Helper()
	return newFakeCloud(t, map[string]string{
		shownAt:                        recorded(t, more),
		"/compute/v2.1/servers/detail": `{"servers":[{"id":"` + shownID + `","name":"web-1","status":"ACTIVE"}]}`,
		imageAt:                        `{"id":"img-1","name":"ubuntu-24.04","os_secret":"unseen"}`,
		volumeAt: `{"volumes":[{"id":"v0","name":"other","status":"in-use","size":5,"attachments":[{"server_id":"s9","device":"/dev/vdz"}]},
			{"id":"v1","name":"data","status":"in-use","size":50,"volume_type":"ssd","metadata":{"k":"unseen"},"attachments":[{"server_id":"` + shownID + `","device":"/dev/vdb"}]}]}`,
		eventsAt: `{"instanceActions":[
			{"action":"create","request_id":"req-1","start_time":"2026-12-01T10:00:00.000000","message":null},
			{"action":"reboot","request_id":"req-3","start_time":"2026-12-03T10:00:00.000000","message":null},
			{"action":"resize","request_id":"req-2","start_time":"2026-12-02T10:00:00.000000","message":"Error"}]}`,
	})
}

// shown is the page of the server ref names: its card, its tables and what it warns of.
func shown(t *testing.T, f *fakeCloud, ref string) (map[string]view.Pair, view.Sections) {
	t.Helper()
	v, err := run(t, "openstack.server.show", with(appCred(f), "server", ref))
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections)
	lines := map[string]view.Pair{}
	for _, p := range page.Items[0].View.(view.KeyValue).Pairs {
		lines[p.Key] = p
	}
	return lines, page
}

func TestAServersPageSaysWhatItIsAndWhatHangsOnIt(t *testing.T) {
	f := instance(t, nil)
	lines, page := shown(t, f, shownID)
	for key, want := range map[string]string{
		"name": "web-1", "id": shownID, "status": "active", "flavor": "m1.small (2 vCPUs, 4 GiB of memory, 20 GiB of disk)",
		"image": "ubuntu-24.04 (img-1)", "addresses": "private: 10.0.0.5, 203.0.113.7 (floating)",
		"security groups": "default, web", "key pair": "ops", "tags": "prod, web", "metadata names": "app, owner",
		"zone": "az1", "host": "compute-07", "project": "demo", "region": "RegionOne",
	} {
		if got := lines[key].Value; got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for key, at := range map[string]time.Time{"created": time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), "launched": time.Date(2026, 12, 1, 10, 1, 0, 0, time.UTC)} {
		if want := format.When(at); lines[key].Value != want {
			t.Errorf("%s = %q, want %q", key, lines[key].Value, want)
		}
	}
	for _, key := range []string{"power", "task", "fault", "failed"} {
		if p, ok := lines[key]; ok {
			t.Errorf("a server that is well has a line %+v", p)
		}
	}
	if got, want := sectionTable(t, page, "volumes").Rows, [][]string{{"data", "in-use", "50 GiB", "/dev/vdb", "ssd", "v1"}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("volumes = %q, want %q", got, want)
	}
	var did []string
	for _, r := range sectionTable(t, page, "actions").Rows {
		did = append(did, strings.Join(r[1:], " "))
	}
	if want := []string{"reboot no error req-3", "resize error req-2", "create no error req-1"}; !slices.Equal(did, want) {
		t.Errorf("actions = %q, want %q", did, want)
	}
	if len(page.Warnings) != 0 {
		t.Errorf("warnings = %+v", page.Warnings)
	}
	// By its id, which is what enter on a row gives, nothing is looked up by name.
	if _, asked := f.asked["/compute/v2.1/servers/detail"]; asked {
		t.Error("the servers were listed to find one named by its id")
	}
}

// Nova hands the user data to whoever may see it, and somebody's password is in it as
// often as in the metadata's values.
func TestAServersPageLeavesOutWhatHoldsPasswords(t *testing.T) {
	_, page := shown(t, instance(t, map[string]any{"status": "ERROR",
		"fault": map[string]any{"message": "No valid host was found.", "details": "Traceback unseen", "created": "2026-12-04T10:00:00Z"}}), shownID)
	said, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(said), "unseen") {
		t.Errorf("the page holds what it is not to: %s", said)
	}
}

// A status is Nova's sum of three states. The power and the task are there where they say
// something it does not: a guest that shut itself down is "active" until Nova looks again.
func TestAServersPowerAndTaskAreSaidWhereItsStatusDoesNot(t *testing.T) {
	for _, tc := range []struct {
		status      string
		power       int
		task        any
		says, doing string
		grade       view.Grade
	}{
		{"ACTIVE", 1, nil, "", "", ""},
		{"ACTIVE", 4, nil, "shut down", "", view.GradeWarn},
		{"ACTIVE", 1, "powering-off", "", "powering-off", ""},
		{"SHUTOFF", 4, nil, "", "", ""},
		{"SHUTOFF", 6, nil, "crashed", "", view.GradeWarn},
		{"SUSPENDED", 4, nil, "", "", ""},
		{"ACTIVE", 0, nil, "", "", ""},
		{"REBOOT", 1, "rebooting", "running", "", view.GradePlain},
		{"BUILD", 0, "block_device_mapping", "", "block device mapping", ""},
		{"ERROR", 1, nil, "running", "", view.GradePlain},
	} {
		lines, _ := shown(t, instance(t, map[string]any{"status": tc.status, "OS-EXT-STS:power_state": tc.power, "OS-EXT-STS:task_state": tc.task}), shownID)
		if lines["power"].Value != tc.says || lines["power"].Status != tc.grade || lines["task"].Value != tc.doing {
			t.Errorf("%s, power %d, task %v: %+v and %+v", tc.status, tc.power, tc.task, lines["power"], lines["task"])
		}
	}
}

func TestAServersPageSaysWhyItIsInError(t *testing.T) {
	lines, _ := shown(t, instance(t, map[string]any{"status": "ERROR",
		"fault": map[string]any{"message": "No valid host\nwas found.", "created": "2026-12-04T12:00:00Z"}}), shownID)
	if lines["status"].Status != view.GradeFail || lines["fault"].Value != "No valid host was found." || !strings.HasPrefix(lines["failed"].Value, "2026-12-0") {
		t.Errorf("status %+v, fault %+v, failed %+v", lines["status"], lines["fault"], lines["failed"])
	}
}

// The credentials may see the server and not its image or its volumes, or a policy keeps
// the actions from them. The server's own record stands, and holds the ids of the rest.
func TestAPartOfAServersPageThatIsRefusedLeavesTheRest(t *testing.T) {
	f := instance(t, nil)
	f.codes = map[string]int{imageAt: 403, volumeAt: 403, eventsAt: 403}
	lines, page := shown(t, f, shownID)
	if lines["image"].Value != "img-1" || lines["flavor"].Value == "" {
		t.Errorf("card = %+v", lines)
	}
	if got, want := sectionTable(t, page, "volumes").Rows, [][]string{{"", "", "", "", "", "v1"}}; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("volumes = %q, want %q", got, want)
	}
	if len(page.Items) != 2 {
		t.Errorf("sections = %+v, want none for the actions, which are not known to be none", page.Items)
	}
	var said []string
	for _, w := range page.Warnings {
		said = append(said, w.Code+" "+w.Message)
	}
	for i, want := range []string{"the image's name could not be read", "the size and device of the volumes could not be read", "the actions could not be read"} {
		if len(said) != 3 || !strings.HasPrefix(said[i], "openstack.server.partial "+want) {
			t.Errorf("warnings = %q, want %q", said, want)
		}
	}
}

// Nothing hung on a server is a word of its own: a deleted image, a cloud with no image
// service, a server that boots from a volume and one with no volume at all.
func TestAServersPageSaysWhatIsNotThere(t *testing.T) {
	f := instance(t, nil)
	delete(f.routes, imageAt)
	if lines, page := shown(t, f, shownID); lines["image"].Value != "img-1, which is deleted or no longer shared with the project" || len(page.Warnings) != 0 {
		t.Errorf("a deleted image is %q, with %+v", lines["image"].Value, page.Warnings)
	}
	f = instance(t, nil)
	f.imageless = true
	if lines, page := shown(t, f, shownID); lines["image"].Value != "img-1" || len(page.Warnings) != 0 {
		t.Errorf("an image of a cloud with no image service is %q, with %+v", lines["image"].Value, page.Warnings)
	}
	f = instance(t, map[string]any{"image": "", "os-extended-volumes:volumes_attached": []any{},
		"flavor": map[string]any{"original_name": "b1", "vcpus": 1, "ram": 512, "disk": 0}})
	lines, page := shown(t, f, shownID)
	if lines["image"].Value != "none, it boots from a volume" || lines["flavor"].Value != "b1 (1 vCPU, 0.5 GiB of memory)" {
		t.Errorf("image %q, flavor %q", lines["image"].Value, lines["flavor"].Value)
	}
	if tbl := sectionTable(t, page, "volumes"); len(tbl.Rows) != 0 || tbl.Empty != "no volume is attached" {
		t.Errorf("volumes = %+v", tbl)
	}
	if _, asked := f.asked[volumeAt]; asked {
		t.Error("the project's volumes were listed for a server that has none")
	}
}

// Cinder hands out so many volumes at once, and one that is not among them is on the
// server all the same.
func TestAVolumeCinderDidNotListIsSaidToBeUnread(t *testing.T) {
	f := instance(t, nil)
	f.routes[volumeAt] = `{"volumes":[]}`
	_, page := shown(t, f, shownID)
	if len(page.Warnings) != 1 || !strings.Contains(page.Warnings[0].Message, "among the project's 1000 newest volumes") {
		t.Errorf("warnings = %+v", page.Warnings)
	}
}

// Nova says of an action that it failed, and nothing of one that did not or that has not
// ended. The latest one of a server that is busy is the one it is busy with.
func TestTheLastActionsAreTheLatestOnes(t *testing.T) {
	var of []actionRep
	for i := range actionsShown + 3 {
		of = append(of, actionRep{Action: fmt.Sprint("a", i), Started: stamp(time.Unix(int64(1000+i), 0))})
	}
	tbl := actionsTable(of, true)
	if len(tbl.Rows) != actionsShown || tbl.Total != actionsShown+3 || tbl.Rows[0][1] != "a12" {
		t.Errorf("%d of %d actions, the first %q", len(tbl.Rows), tbl.Total, tbl.Rows[0])
	}
	if tbl.Rows[0][2] != "under way" || tbl.Rows[1][2] != "no error" {
		t.Errorf("results = %q, %q", tbl.Rows[0][2], tbl.Rows[1][2])
	}
	if none := actionsTable(nil, false); none.Empty == "" || none.Total != 0 {
		t.Errorf("no action = %+v", none)
	}
}

// A name is found as openstack.server.restart finds it, and one that two servers share is
// refused with the ids, before either is read.
func TestAServersPageIsOfTheOneServerItsNameDenotes(t *testing.T) {
	f := instance(t, nil)
	if lines, _ := shown(t, f, "web-1"); lines["id"].Value != shownID {
		t.Errorf("web-1 opens %+v", lines["id"])
	}
	// A name in the shape of an id is a name still, where no server has the id.
	const odd = "3fa85f64-5717-4562-b3fc-2c963f66afa7"
	f.routes["/compute/v2.1/servers/detail"] = `{"servers":[{"id":"` + shownID + `","name":"` + odd + `"}]}`
	if lines, _ := shown(t, f, odd); lines["id"].Value != shownID {
		t.Errorf("%s opens %+v", odd, lines["id"])
	}
	f = instance(t, nil)
	f.routes["/compute/v2.1/servers/detail"] = `{"servers":[{"id":"s1","name":"web-1"},{"id":"s2","name":"web-1"}]}`
	in := with(appCred(f), "server", "web-1")
	_, show := run(t, "openstack.server.show", in)
	_, restart := run(t, "openstack.server.restart", in)
	if ve := view.AsError(show, "x"); ve == nil || ve.Code != "openstack.server.ambiguous" || ve.Error() != view.AsError(restart, "x").Error() || !strings.Contains(ve.Hint, "s1, s2") {
		t.Errorf("show: %+v, restart: %+v", show, restart)
	}
	if _, err := run(t, "openstack.server.show", with(appCred(f), "server", " ")); view.AsError(err, "x").Code != "openstack.server.missing" {
		t.Errorf("no server at all: %v", err)
	}
}

// Enter opens the page of the row it is on, although two servers have its name, so it
// goes by the id; and it asks nothing first, since it changes nothing.
func TestEnterOnAServerOpensItsPage(t *testing.T) {
	twins := `{"servers":[{"id":"` + shownID + `","name":"web-1","status":"ERROR"},{"id":"s2","name":"web-1","status":"ERROR"}]}`
	for list, section := range map[string]string{"openstack.server.list": "", "openstack.overview": "servers"} {
		a := actionsOf(t, list)["enter"]
		if a.Target != "openstack.server.show" || !a.Bare || a.Section != section {
			t.Errorf("enter on %s is %+v", list, a)
			continue
		}
		f := instance(t, nil)
		f.routes["/compute/v2.1/servers/detail"], f.routes["/compute/v2.1/limits"] = twins, `{"limits":{"absolute":{}}}`
		in := appCred(f)
		if section != "" {
			in["detail"] = true
		}
		v, err := run(t, list, in)
		if err != nil {
			t.Fatal(err)
		}
		tbl, ok := v.(view.Table)
		if !ok {
			tbl = sectionTable(t, v, section)
		}
		given := pressed(t, a, tbl, 0)
		if lines, _ := shown(t, f, given["server"].(string)); lines["id"].Value != shownID {
			t.Errorf("enter on %s gives %v", list, given)
		}
	}
}
