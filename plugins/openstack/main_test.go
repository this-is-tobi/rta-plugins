package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."))
}

func conformanceInputs(dir string) map[string]map[string]any {
	conn := func() map[string]any {
		return map[string]any{"url": "http://" + sdktest.Nowhere(dir) + "/v3",
			"application-credential-id": "conformance", "application-credential-secret": "conformance"}
	}
	return map[string]map[string]any{
		"openstack.overview":        conn(),
		"openstack.server.list":     conn(),
		"openstack.network.list":    conn(),
		"openstack.volume.list":     conn(),
		"openstack.secgroup.list":   conn(),
		"openstack.floatingip.list": conn(),
		"openstack.server.show":     with(conn(), "server", "web-1"),
		"openstack.server.start":    with(conn(), "server", "web-1"),
		"openstack.server.stop":     with(conn(), "server", "web-1"),
		"openstack.server.restart":  with(conn(), "server", "web-1"),
		"openstack.volume.snapshot": with(conn(), "volume", "db-data"),
	}
}

func with(m map[string]any, k string, v any) map[string]any {
	m[k] = v
	return m
}

const fakeToken = "fake-token"

// fakeCloud is Keystone and the services its catalog names, on one server.
// It records the auth request it was sent and the query each path was last asked
// with, and refuses any other request without the token.
type fakeCloud struct {
	*httptest.Server
	auth   map[string]any
	routes map[string]string
	asked  map[string]url.Values
	// versions is the OpenStack-API-Version each path was last asked with.
	versions map[string]string
	// project is the name of the project the token is for, and codes the status a
	// path is refused with in place of its answer.
	project string
	codes   map[string]int
	sent    []string
	// imageless is a cloud whose catalog has no image service.
	imageless bool
	// paged answers a path by what it was asked, for a list that comes in pages.
	paged map[string]func(url.Values) string
}

func newFakeCloud(t *testing.T, routes map[string]string) *fakeCloud {
	t.Helper()
	f := &fakeCloud{routes: routes, project: "demo", asked: map[string]url.Values{}, versions: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/auth/tokens" && r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &f.auth)
			w.Header().Set("X-Subject-Token", fakeToken)
			w.WriteHeader(http.StatusCreated)
			base := "http://" + r.Host
			images := `{"type":"image","endpoints":[{"interface":"public","region_id":"RegionOne","url":"` + base + `/image"}]},`
			if f.imageless {
				images = ""
			}
			_, _ = w.Write([]byte(`{"token":{"project":{"id":"p1","name":"` + f.project + `"},"catalog":[
				{"type":"compute","endpoints":[{"interface":"public","region_id":"RegionOne","url":"` + base + `/compute/v2.1"}]},
				{"type":"network","endpoints":[{"interface":"public","region_id":"RegionOne","url":"` + base + `/network"}]},
				` + images + `
				{"type":"volumev3","endpoints":[{"interface":"public","region_id":"RegionOne","url":"` + base + `/volume/v3/p1"}]}]}}`))
			return
		}
		if got := r.Header.Get("X-Auth-Token"); got != fakeToken {
			t.Errorf("%s arrived with X-Auth-Token %q", r.URL.Path, got)
		}
		f.versions[r.URL.Path] = r.Header.Get("OpenStack-API-Version")
		// Cinder refuses a version header that names only another service, as
		// Request.set_api_version_request in cinder/api/openstack/wsgi.py does
		// and test_versions.py asserts of "compute 2.22, identity 2.3".
		if v := f.versions[r.URL.Path]; strings.HasPrefix(r.URL.Path, "/volume/") && v != "" && !strings.Contains(v, "volume") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"badRequest":{"code":400,"message":"API version None is not supported on this method."}}`))
			return
		}
		if r.Method != http.MethodGet {
			body, _ := io.ReadAll(r.Body)
			f.sent = append(f.sent, r.Method+" "+r.URL.Path+" "+string(body))
		}
		f.asked[r.URL.Path] = r.URL.Query()
		if code := f.codes[r.URL.Path]; code != 0 {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(`{"NeutronError":{"type":"X","message":"refused here","detail":""}}`))
			return
		}
		body, ok := f.routes[r.URL.Path]
		if page := f.paged[r.URL.Path]; page != nil {
			body, ok = page(r.URL.Query()), true
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"itemNotFound":{"message":"not here"}}`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(f.Close)
	return f
}

func run(t *testing.T, id string, inputs map[string]any) (view.View, error) {
	t.Helper()
	return sdktest.Run(context.Background(), Plugin(), id, inputs, false)
}

func appCred(f *fakeCloud) map[string]any {
	return map[string]any{"url": f.URL + "/v3", "application-credential-id": "ac", "application-credential-secret": "s3cret"}
}

func TestServersComeFromTheCatalogsComputeEndpoint(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail": `{"servers":[{"id":"1","name":"web","status":"ACTIVE","flavor":{"original_name":"m1.small"},
			"addresses":{"net":[{"addr":"10.0.0.5","OS-EXT-IPS:type":"fixed"},{"addr":"203.0.113.9","OS-EXT-IPS:type":"floating"}]},
			"created":"2026-01-02T03:04:05Z"}]}`,
	})
	v, err := run(t, "openstack.server.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 1 || rows[0][2] != "m1.small" || rows[0][3] != "net: 10.0.0.5, 203.0.113.9 (floating)" {
		t.Errorf("rows = %v", rows)
	}
	cred, _ := f.auth["auth"].(map[string]any)["identity"].(map[string]any)["application_credential"].(map[string]any)
	if cred["id"] != "ac" || cred["secret"] != "s3cret" {
		t.Errorf("the application credential was not what authenticated: %v", f.auth)
	}
	if _, scoped := f.auth["auth"].(map[string]any)["scope"]; scoped {
		t.Error("an application credential was sent with a scope, which Keystone refuses")
	}
}

// The version asked for is Nova's own, and no other service is told of it:
// Cinder answers a header that names only Nova with a refusal, so every volume
// was unreadable and every snapshot failed on a real cloud.
func TestOnlyNovaIsAskedForAVersionOfNovas(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail": `{"servers":[]}`,
		"/network/v2.0/networks":       `{"networks":[]}`,
		"/volume/v3/p1/volumes/detail": `{"volumes":[{"id":"v1","name":"db-data","status":"available"}]}`,
		"/volume/v3/p1/snapshots":      `{"snapshot":{"id":"snap1","name":"before","status":"creating"}}`,
	})
	for _, id := range []string{"openstack.server.list", "openstack.network.list", "openstack.volume.list"} {
		if _, err := run(t, id, appCred(f)); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := run(t, "openstack.volume.snapshot", with(appCred(f), "volume", "db-data")); err != nil {
		t.Errorf("openstack.volume.snapshot: %v", err)
	}
	want := map[string]string{
		"/compute/v2.1/servers/detail": "compute 2.47",
		"/network/v2.0/networks":       "",
		"/volume/v3/p1/volumes/detail": "",
		"/volume/v3/p1/snapshots":      "",
	}
	if !maps.Equal(f.versions, want) {
		t.Errorf("versions asked for = %q, want %q", f.versions, want)
	}
}

func TestNetworksAreReadBelowV2(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/network/v2.0/networks": `{"networks":[{"id":"n","name":"public","status":"ACTIVE","router:external":true,"subnets":["a","b"],"mtu":1500}]}`,
	})
	v, err := run(t, "openstack.network.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 1 || rows[0][3] != "yes" || rows[0][4] != "2" {
		t.Errorf("rows = %v", rows)
	}
}

func TestPasswordAuthIsScopedToTheProject(t *testing.T) {
	f := newFakeCloud(t, map[string]string{"/volume/v3/p1/volumes/detail": `{"volumes":[]}`})
	_, err := run(t, "openstack.volume.list", map[string]any{"url": f.URL, "username": "ann", "password": "pw", "project": "demo"})
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := f.auth["auth"].(map[string]any)["scope"].(map[string]any)["project"].(map[string]any)
	if scope["name"] != "demo" {
		t.Errorf("the token was not scoped to the project: %v", f.auth)
	}
}

func TestNoCredentialsIsRefusedBeforeAnyRequest(t *testing.T) {
	_, err := run(t, "openstack.server.list", map[string]any{"url": "http://127.0.0.1:1/v3"})
	if verr, ok := err.(*view.Error); !ok || verr.Code != "openstack.credentials.missing" {
		t.Errorf("err = %v, want openstack.credentials.missing", err)
	}
}

// A machine nobody pointed at a cloud has nothing broken on it, and a tile there says what
// would fill it in. A cloud half stated, its credential without its address, is a setting
// somebody got wrong, and that is an error on a tile as anywhere.
func TestATileWithNoCloudConfiguredSaysWhatFillsItIn(t *testing.T) {
	const absent = "No cloud configured — its Keystone url in the config fills this tile in."
	for _, tc := range []struct {
		name string
		in   map[string]any
		want string
	}{
		{"nothing set", nil, absent},
		{"a default stated again", map[string]any{"interface": "public"}, absent},
		{"a credential and no address", map[string]any{"application-credential-id": "ac"}, ""},
		{"a user and no address", map[string]any{"username": "ann"}, ""},
		{"a region and no address", map[string]any{"region": "RegionOne"}, ""},
		{"a project and no address", map[string]any{"project": "demo"}, ""},
	} {
		for _, id := range []string{"openstack.overview", "openstack.server.list"} {
			_, err := run(t, id, tc.in)
			verr, ok := err.(*view.Error)
			if !ok || verr.Code != "openstack.url.missing" || verr.Hint == "" {
				t.Errorf("%s with %s: err = %v, want openstack.url.missing with what to set", id, tc.name, err)
				continue
			}
			if verr.Absent != tc.want {
				t.Errorf("%s with %s: a tile says %q, want %q", id, tc.name, verr.Absent, tc.want)
			}
		}
	}
	// A profile is a cloud somebody named, whatever its entry leaves out.
	if _, verr := reach(t, "openstack.overview", plugin.Inputs{ProfileName: "lab"}); verr == nil || verr.Absent != "" {
		t.Errorf("a profile that states no address: %+v, want an error a tile shows", verr)
	}
	// An address that is no address was given, and is wrong.
	_, err := run(t, "openstack.overview", map[string]any{"url": "ftp://cloud.example"})
	if verr, ok := err.(*view.Error); !ok || verr.Absent != "" {
		t.Errorf("a wrong address: %+v, want an error a tile shows", err)
	}
}

func TestSecurityGroupRulesNameTheirRemoteAndPorts(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/network/v2.0/security-groups": `{"security_groups":[
			{"id":"g1","name":"web","security_group_rules":[
				{"direction":"egress","ethertype":"IPv4"},
				{"direction":"ingress","ethertype":"IPv4","protocol":"tcp","port_range_min":443,"port_range_max":443},
				{"direction":"ingress","ethertype":"IPv4","protocol":"tcp","port_range_min":5432,"port_range_max":5432,"remote_group_id":"g2"}]},
			{"id":"g2","name":"db","security_group_rules":[]}]}`,
	})
	v, err := run(t, "openstack.secgroup.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 3 || rows[0][1] != "ingress" || rows[0][4] != "443" || rows[0][5] != "0.0.0.0/0" ||
		rows[1][5] != "group db" || rows[2][1] != "egress" || rows[2][3] != "any" {
		t.Errorf("rows = %v", rows)
	}
}

// A rule limited to an address group names no CIDR and no security group, which
// is also how Neutron writes a rule open to everybody, and it was shown as one.
func TestARuleForAnAddressGroupIsNotOpenToAll(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/network/v2.0/security-groups": `{"security_groups":[{"id":"g1","name":"db","security_group_rules":[
			{"direction":"ingress","ethertype":"IPv4","protocol":"tcp","port_range_min":5432,"port_range_max":5432,
				"remote_address_group_id":"ag-1","remote_group_id":null,"remote_ip_prefix":null},
			{"direction":"ingress","ethertype":"IPv6","remote_address_group_id":"ag-2"},
			{"direction":"ingress","ethertype":"IPv6","remote_address_group_id":null}]}]}`,
	})
	v, err := run(t, "openstack.secgroup.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	for i, want := range []string{"address group ag-1", "address group ag-2", "::/0"} {
		if rows[i][5] != want {
			t.Errorf("rule %d lets in %q, want %q", i, rows[i][5], want)
		}
	}
}

// Neutron keeps the type and the code of an ICMP rule where it keeps the ports of
// any other, and a ping let in was listed as open on ports 8-0.
func TestAnICMPRuleHasATypeAndNoPorts(t *testing.T) {
	for _, tc := range []struct{ rule, want string }{
		{`"protocol":"icmp","port_range_min":8,"port_range_max":0`, "type 8, code 0"},
		{`"protocol":"icmp","port_range_min":0,"port_range_max":0`, "type 0, code 0"},
		{`"protocol":"icmp","port_range_min":3`, "type 3"},
		{`"protocol":"icmp"`, "any"},
		{`"protocol":"ipv6-icmp","port_range_min":128,"port_range_max":0`, "type 128, code 0"},
		{`"protocol":"icmpv6","port_range_min":128`, "type 128"},
		{`"protocol":"1","port_range_min":8,"port_range_max":0`, "type 8, code 0"},
		{`"protocol":"58","port_range_min":128,"port_range_max":0`, "type 128, code 0"},
		{`"protocol":"tcp","port_range_min":80,"port_range_max":443`, "80-443"},
	} {
		f := newFakeCloud(t, map[string]string{"/network/v2.0/security-groups": `{"security_groups":[
			{"id":"g1","name":"web","security_group_rules":[{"direction":"ingress",` + tc.rule + `}]}]}`})
		v, err := run(t, "openstack.secgroup.list", appCred(f))
		if err != nil {
			t.Fatal(err)
		}
		if got := v.(view.Table).Rows[0][4]; got != tc.want {
			t.Errorf("%s is listed as %q, want %q", tc.rule, got, tc.want)
		}
	}
}

// A cloud caps how long a page may be and marks one that goes on with a next
// link. The groups past the first page were left out without a word, which is
// how a project whose port is open reads as one whose port is not.
func TestEveryPageOfSecurityGroupsIsRead(t *testing.T) {
	const path, perPage = "/network/v2.0/security-groups", 2
	// cloud has as many groups of one rule as it is told, and stuck answers its
	// first page whatever it is asked.
	cloud := func(groups int, stuck bool) *fakeCloud {
		f := newFakeCloud(t, nil)
		f.paged = map[string]func(url.Values) string{path: func(q url.Values) string {
			from := 0
			if marker, err := strconv.Atoi(strings.TrimPrefix(q.Get("marker"), "id-")); err == nil && !stuck {
				from = marker + 1
			}
			var page []string
			for i := from; i < min(from+perPage, groups); i++ {
				page = append(page, fmt.Sprintf(`{"id":"id-%d","name":"group %03d","security_group_rules":[{"direction":"ingress"}]}`, i, i))
			}
			links := ""
			if len(page) == perPage {
				links = `{"rel":"next","href":"http://elsewhere.invalid/v2.0/security-groups?marker=nowhere"}`
			}
			return `{"security_groups":[` + strings.Join(page, ",") + `],"security_groups_links":[` + links + `]}`
		}}
		return f
	}
	for name, tc := range map[string]struct {
		cloud *fakeCloud
		rows  int
		more  bool
	}{
		"one page":                   {cloud(1, false), 1, false},
		"three pages":                {cloud(5, false), 5, false},
		"a last page that is full":   {cloud(4, false), 4, false},
		"as many pages as are read":  {cloud(mostSecgroupPages*perPage-1, false), mostSecgroupPages*perPage - 1, false},
		"more pages than are read":   {cloud(mostSecgroupPages*perPage+1, false), mostSecgroupPages * perPage, true},
		"a cloud that never goes on": {cloud(5, true), perPage, true},
	} {
		in := appCred(tc.cloud)
		in["group"] = "group"
		v, err := run(t, "openstack.secgroup.list", in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tbl := v.(view.Table)
		if len(tbl.Rows) != tc.rows {
			t.Errorf("%s: %d rows, want %d", name, len(tbl.Rows), tc.rows)
		}
		if got := tc.cloud.asked[path].Get("name"); got != "group" {
			t.Errorf("%s: the last page was asked for name %q, want the group's", name, got)
		}
		if said := len(tbl.Warnings) == 1 && tbl.Warnings[0].Code == "openstack.list.partial" && tbl.Total == 0; said != tc.more ||
			!tc.more && (len(tbl.Warnings) > 0 || tbl.Total != tc.rows) {
			t.Errorf("%s: warnings = %+v, total = %d; want it said to go on: %v", name, tbl.Warnings, tbl.Total, tc.more)
		}
	}
}

func TestAServerInErrorSaysWhy(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail": `{"servers":[{"id":"1","name":"db","status":"ERROR","flavor":{"original_name":"m1"},
			"fault":{"message":"No valid host was found.\nThere are not enough hosts available for the flavor m1 in the zone nova, with the server group db kept apart."}}]}`,
		"/network/v2.0/floatingips": `{"floatingips":[{"id":"f","floating_ip_address":"203.0.113.7","status":"DOWN"}]}`,
	})
	v, err := run(t, "openstack.server.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Table).Rows[0][6]; got != "No valid host was found. There are not enough "+
		"hosts available for the flavor m1 in the zone nova, with the server group db kept apart." {
		t.Errorf("fault = %q", got)
	}
	v, err = run(t, "openstack.floatingip.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Table).Rows[0][1]; got != "unattached" {
		t.Errorf("status = %q, want unattached", got)
	}
}

// What is down is declared a failure, whatever holds it: an address attached to a
// port reaches nothing while it is down.
func TestAStatusIsDeclaredForWhatItMeans(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail": `{"servers":[{"id":"1","name":"a","status":"ACTIVE"},{"id":"2","name":"b","status":"ERROR"},
			{"id":"3","name":"c","status":"SHELVED_OFFLOADED"},{"id":"4","name":"d","status":"UNKNOWN"},{"id":"5","name":"e","status":"HARD_REBOOT"}]}`,
		"/network/v2.0/networks": `{"networks":[{"id":"1","status":"ACTIVE"},{"id":"2","status":"DOWN"},{"id":"3","status":"ERROR"},{"id":"4","status":"BUILD"}]}`,
		"/network/v2.0/floatingips": `{"floatingips":[{"id":"1","status":"ACTIVE","port_id":"p"},{"id":"2","status":"DOWN","port_id":"p"},
			{"id":"3","status":"ERROR","port_id":"p"},{"id":"4","status":"DOWN"}]}`,
	})
	for id, want := range map[string][]view.Grade{
		"openstack.server.list":     {view.GradeOK, view.GradeFail, view.GradeInfo, view.GradeWarn, view.GradeRunning},
		"openstack.network.list":    {view.GradeOK, view.GradeFail, view.GradeFail, view.GradeRunning},
		"openstack.floatingip.list": {view.GradeOK, view.GradeFail, view.GradeFail, view.GradeWarn},
	} {
		v, err := run(t, id, appCred(f))
		if err != nil {
			t.Fatal(err)
		}
		table := v.(view.Table)
		if len(table.Rows) != len(want) {
			t.Fatalf("%s: %d rows, want %d", id, len(table.Rows), len(want))
		}
		at := slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Kind == view.KindStatus })
		for i, word := range want {
			if got := table.Declared(i, at); got != word {
				t.Errorf("%s: %q is declared %q, want %q", id, table.Rows[i][at], got, word)
			}
		}
	}
}

// What the cloud is at work on is neither well nor wrong, and is not over: grey, as a
// server that is shut off, is for what nothing is done to. The states are those of the
// Compute, Network and Block Storage APIs.
func TestWhatIsUnderWayIsNotDeclaredFinished(t *testing.T) {
	for what, cell := range map[string]struct {
		grade func(string) view.Cell
		words map[view.Grade][]string
	}{
		"server": {serverCell, map[view.Grade][]string{
			view.GradeRunning: {"BUILD", "REBUILD", "REBOOT", "HARD_REBOOT", "RESIZE", "REVERT_RESIZE", "MIGRATING", "PASSWORD"},
			// The first waits for somebody to accept the new size, for as long as nobody does.
			view.GradeInfo: {"VERIFY_RESIZE", "RESCUE", "SOFT_DELETED", "DELETED", "A_STATE_OF_TOMORROW"},
		}},
		"network": {networkCell, map[view.Grade][]string{view.GradeRunning: {"BUILD"}, view.GradeInfo: {"A_STATE_OF_TOMORROW"}}},
		"volume": {volumeCell, map[view.Grade][]string{
			view.GradeRunning: {"creating", "attaching", "detaching", "deleting", "extending", "retyping", "uploading",
				"downloading", "backing-up", "restoring-backup"},
			view.GradeInfo: {"reserved", "maintenance", "awaiting-transfer", "a-state-of-tomorrow"},
			view.GradeFail: {"error", "error_deleting", "error_extending"},
		}},
	} {
		for want, words := range cell.words {
			for _, word := range words {
				if got := cell.grade(word); got.Value != string(want) {
					t.Errorf("a %s that is %s is declared %q, want %q", what, word, got.Value, want)
				}
			}
		}
	}
}

// A server named rather than given by id is looked up, then acted on by id;
// a hard reboot says so in the one body sent.
func TestAServerIsActedOnByTheIDItsNameResolvesTo(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail":    `{"servers":[{"id":"s1","name":"web-1","status":"ACTIVE"},{"id":"s2","name":"web-10","status":"ACTIVE"}]}`,
		"/compute/v2.1/servers/s1/action": ``,
	})
	in := appCred(f)
	in["server"], in["hard"] = "web-1", true
	v, err := run(t, "openstack.server.restart", in)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.KeyValue).Pairs[1].Value; got != "s1" {
		t.Errorf("acted on %q", got)
	}
	if len(f.sent) != 1 || f.sent[0] != `POST /compute/v2.1/servers/s1/action {"reboot":{"type":"HARD"}}` {
		t.Errorf("sent %q", f.sent)
	}
	in["server"] = "web"
	if _, err := run(t, "openstack.server.stop", in); err == nil || err.(*view.Error).Code != "openstack.server.unknown" {
		t.Errorf("a name matching none exactly: err = %v", err)
	}
}

// A server called "failover" that was started is not a failure, and one that was
// in ERROR before it was restarted is not said to be in it still.
func TestWhatAnActDidIsNotGradedByTheNameItWasDoneTo(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail":    `{"servers":[{"id":"s1","name":"failover","status":"ERROR"}]}`,
		"/compute/v2.1/servers/s1/action": ``,
		"/volume/v3/p1/volumes/detail":    `{"volumes":[{"id":"v1","name":"errors","status":"available"}]}`,
		"/volume/v3/p1/snapshots":         `{"snapshot":{"id":"snap1","name":"errors before","status":"creating"}}`,
	})
	for id, tc := range map[string]struct{ input, of string }{
		"openstack.server.restart":  {"server", "failover"},
		"openstack.volume.snapshot": {"volume", "errors"},
	} {
		v, err := run(t, id, with(appCred(f), tc.input, tc.of))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range v.(view.KeyValue).Pairs {
			if p.Key != "id" && p.Key != view.StatusKey && p.Status != view.GradePlain {
				t.Errorf("%s: %s %q is graded by its text", id, p.Key, p.Value)
			}
		}
	}
}

// Nova refuses an act its server's state does not allow with the server's id and a
// "vm_state", and the person who asked knows the server by its name and wants what to do
// next. A refusal the state does not explain, a lock among them, keeps Nova's own words.
func TestARefusedActSaysWhatStateTheServerIsInAndWhatToDo(t *testing.T) {
	for _, tc := range []struct {
		act, status   string
		hard          bool
		message, hint string
		input         string
	}{
		{act: "start", status: "ACTIVE", message: "web-1 is running already", hint: "`rta openstack server restart web-1` reboots it"},
		{act: "stop", status: "SHUTOFF", message: "web-1 is stopped already", hint: "`rta openstack server start web-1` starts it"},
		{act: "restart", status: "SHUTOFF", message: "web-1 is stopped, and only a running server takes a soft reboot", hint: "`rta openstack server start web-1` starts it"},
		{act: "restart", status: "ERROR", message: "web-1 is in ERROR, and only a running server takes a soft reboot", hint: "--hard power-cycles it as it is", input: "hard"},
		{act: "restart", status: "PAUSED", message: "web-1 is paused, and only a running server takes a soft reboot", hint: "`openstack server unpause` brings it back as it was, and --hard power-cycles it as it is", input: "hard"},
		{act: "restart", status: "SUSPENDED", message: "web-1 is suspended, and only a running server takes a soft reboot", hint: "`openstack server resume` brings it back", input: "hard"},
		{act: "restart", status: "SHELVED_OFFLOADED", hard: true, message: "web-1 is shelved, and has to be brought back first", hint: "`openstack server unshelve` brings it back"},
		{act: "start", status: "ERROR", message: "web-1 is in ERROR, and only a stopped server starts", hint: "`rta openstack server restart web-1 --hard` power-cycles it"},
		{act: "start", status: "PAUSED", message: "web-1 is paused, and has to be brought back first", hint: "`openstack server unpause` brings it back"},
		{act: "stop", status: "SHELVED", message: "web-1 is shelved, and has to be brought back first", hint: "`openstack server unshelve` brings it back"},
		{act: "stop", status: "ACTIVE", message: "refused here", hint: "its state does not allow it now"},
		{act: "restart", status: "ERROR", hard: true, message: "refused here", hint: "its state does not allow it now"},
		{act: "restart", status: "PAUSED", hard: true, message: "refused here", hint: "its state does not allow it now"},
	} {
		f := newFakeCloud(t, map[string]string{
			"/compute/v2.1/servers/detail": `{"servers":[{"id":"s1","name":"web-1","status":"` + tc.status + `"}]}`,
		})
		f.codes = map[string]int{"/compute/v2.1/servers/s1/action": http.StatusConflict}
		in := with(appCred(f), "server", "web-1")
		if tc.act == "restart" {
			in["hard"] = tc.hard
		}
		_, verr := reach(t, "openstack.server."+tc.act, plugin.Inputs{Caller: in})
		if verr == nil || verr.Code != "openstack.conflict" || !strings.Contains(verr.Message, tc.message) ||
			!strings.Contains(verr.Hint, tc.hint) || verr.Input != tc.input {
			t.Errorf("%s (hard %v) of a server in %s: %+v,\nwant %q with %q on input %q", tc.act, tc.hard, tc.status, verr, tc.message, tc.hint, tc.input)
		}
	}
}

// A refusal of the server or the volume that was named says which list has them, in the
// words of the caller's surface: a command where there is one to type, and a tool for an
// agent. The same holds where none was named at all.
func TestARefusalOfAServerOrAVolumeNamesTheListThatHasThem(t *testing.T) {
	for _, tc := range []struct {
		id, input, ref string
		code           string
		cli, mcp       string
	}{
		{"openstack.server.stop", "server", "web", "openstack.server.unknown", "`rta openstack server list` lists them", "the `openstack_server_list` tool lists them"},
		{"openstack.server.stop", "server", " ", "openstack.server.missing", "`rta openstack server list` lists them", "the `openstack_server_list` tool lists them"},
		{"openstack.volume.snapshot", "volume", "db", "openstack.volume.unknown", "`rta openstack volume list` lists them", "the `openstack_volume_list` tool lists them"},
		{"openstack.volume.snapshot", "volume", " ", "openstack.volume.missing", "`rta openstack volume list` lists them", "the `openstack_volume_list` tool lists them"},
		{"openstack.server.stop", "server", "web-1", "openstack.conflict", "`rta openstack server list` and `rta openstack volume list` show the state",
			"the `openstack_server_list` tool and the `openstack_volume_list` tool show the state"},
	} {
		for sf, want := range map[plugin.Surface]string{plugin.SurfaceCLI: tc.cli, plugin.SurfaceMCP: tc.mcp} {
			f := newFakeCloud(t, map[string]string{
				"/compute/v2.1/servers/detail": `{"servers":[{"id":"s1","name":"web-1","status":"ACTIVE"}]}`,
				"/volume/v3/p1/volumes/detail": `{"volumes":[{"id":"v1","name":"db-data","status":"available"}]}`,
			})
			f.codes = map[string]int{"/compute/v2.1/servers/s1/action": http.StatusConflict}
			c := declared(t, tc.id)
			req := plugin.ResolveRequest(c, plugin.Inputs{Caller: with(appCred(f), tc.input, tc.ref)}, false, false).WithSurface(sf)
			_, err := c.Run(context.Background(), req)
			verr, ok := err.(*view.Error)
			if !ok || verr.Code != tc.code || !strings.Contains(verr.Hint, want) {
				t.Errorf("%s of %q on %v: %+v, want %s saying %q", tc.id, tc.ref, sf, err, tc.code, want)
			}
		}
	}
}

// Nova answers a state the act does not fit with 409. What it refuses for another reason
// is not the state's doing, whatever state the server is in.
func TestARefusalThatIsNotAboutTheStateIsNotPutDownToIt(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail": `{"servers":[{"id":"s1","name":"web-1","status":"ACTIVE"}]}`,
	})
	f.codes = map[string]int{"/compute/v2.1/servers/s1/action": http.StatusForbidden}
	_, err := run(t, "openstack.server.start", with(appCred(f), "server", "web-1"))
	if verr, ok := err.(*view.Error); !ok || verr.Code != "openstack.denied" || !strings.Contains(verr.Message, "may not do this") {
		t.Errorf("err = %v, want the role said to be what is short", err)
	}
}

// Cinder's refusal of a volume in use says it must be available, which it is not going to
// be while its server runs, and not that there is a switch for exactly that.
func TestASnapshotOfAVolumeInUseSaysWhatTakesItAllTheSame(t *testing.T) {
	for _, tc := range []struct {
		status        string
		attached      bool
		message, hint string
		input         string
	}{
		{status: "in-use", message: "db-data is attached to a server", hint: "--attached takes the snapshot all the same", input: "attached"},
		{status: "in-use", attached: true, message: "refused here", hint: "its state does not allow it now"},
		{status: "error", message: "refused here", hint: "its state does not allow it now"},
	} {
		f := newFakeCloud(t, map[string]string{
			"/volume/v3/p1/volumes/detail": `{"volumes":[{"id":"v1","name":"db-data","status":"` + tc.status + `"}]}`,
		})
		f.codes = map[string]int{"/volume/v3/p1/snapshots": http.StatusBadRequest}
		_, verr := reach(t, "openstack.volume.snapshot", plugin.Inputs{Caller: with(with(appCred(f), "volume", "db-data"), "attached", tc.attached)})
		if verr == nil || verr.Code != "openstack.conflict" || !strings.Contains(verr.Message, tc.message) ||
			!strings.Contains(verr.Hint, tc.hint) || verr.Input != tc.input {
			t.Errorf("a snapshot (attached %v) of a volume in %s: %+v,\nwant %q with %q on input %q", tc.attached, tc.status, verr, tc.message, tc.hint, tc.input)
		}
	}
}

func TestANameTwoServersShareIsRefused(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail": `{"servers":[{"id":"s1","name":"web"},{"id":"s2","name":"web"}]}`,
	})
	in := appCred(f)
	in["server"] = "web"
	_, err := run(t, "openstack.server.stop", in)
	if verr, ok := err.(*view.Error); !ok || verr.Code != "openstack.server.ambiguous" || !strings.Contains(verr.Hint, "s1, s2") {
		t.Errorf("err = %v", err)
	}
	if len(f.sent) != 0 {
		t.Errorf("sent %q", f.sent)
	}
}

func TestASnapshotSendsForceOnlyWhenAskedAndADryRunAuthenticatesNot(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/volume/v3/p1/volumes/detail": `{"volumes":[{"id":"v1","name":"db-data","status":"in-use"}]}`,
		"/volume/v3/p1/snapshots":      `{"snapshot":{"id":"snap1","name":"before","status":"creating"}}`,
	})
	in := appCred(f)
	in["volume"], in["name"] = "db-data", "before"
	if _, err := run(t, "openstack.volume.snapshot", in); err != nil {
		t.Fatal(err)
	}
	in["attached"] = true
	if _, err := run(t, "openstack.volume.snapshot", in); err != nil {
		t.Fatal(err)
	}
	want := []string{`POST /volume/v3/p1/snapshots {"snapshot":{"name":"before","volume_id":"v1"}}`,
		`POST /volume/v3/p1/snapshots {"snapshot":{"force":true,"name":"before","volume_id":"v1"}}`}
	if strings.Join(f.sent, "|") != strings.Join(want, "|") {
		t.Errorf("sent %q", f.sent)
	}
	f.auth = nil
	v, err := sdktest.Run(context.Background(), Plugin(), "openstack.volume.snapshot", in, true)
	if err != nil || f.auth != nil || len(f.sent) != 2 || !strings.HasPrefix(v.(view.Text).Body, "would snapshot volume db-data") {
		t.Errorf("dry run: %v, %v, auth %v, sent %d", v, err, f.auth, len(f.sent))
	}
}
