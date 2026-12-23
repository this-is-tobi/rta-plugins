package main

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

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
	sent     []string
}

func newFakeCloud(t *testing.T, routes map[string]string) *fakeCloud {
	t.Helper()
	f := &fakeCloud{routes: routes, asked: map[string]url.Values{}, versions: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/auth/tokens" && r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &f.auth)
			w.Header().Set("X-Subject-Token", fakeToken)
			w.WriteHeader(http.StatusCreated)
			base := "http://" + r.Host
			_, _ = w.Write([]byte(`{"token":{"project":{"name":"demo"},"catalog":[
				{"type":"compute","endpoints":[{"interface":"public","region_id":"RegionOne","url":"` + base + `/compute/v2.1"}]},
				{"type":"network","endpoints":[{"interface":"public","region_id":"RegionOne","url":"` + base + `/network"}]},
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
		body, ok := f.routes[r.URL.Path]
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

func TestTheOverviewWarnsOnASpentQuotaAndAServerInError(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/limits": `{"limits":{"absolute":{"maxTotalInstances":10,"totalInstancesUsed":9,
			"maxTotalCores":20,"totalCoresUsed":4,"maxTotalRAMSize":-1,"totalRAMUsed":2048}}}`,
		"/compute/v2.1/servers": `{"servers":[{"name":"db"}]}`,
		"/volume/v3/p1/limits":  `{"limits":{"absolute":{"maxTotalVolumes":10,"totalVolumesUsed":1,"maxTotalVolumeGigabytes":1000,"totalGigabytesUsed":10}}}`,
	})
	v, err := run(t, "openstack.overview", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	if !strings.Contains(got["status"], "instances quota 90% spent") || !strings.Contains(got["status"], "1 server in ERROR") {
		t.Errorf("status = %q", got["status"])
	}
	if got["ram"] != "2048 MiB of no limit" || got["project"] != "demo" || got["volume storage"] != "10 GiB of 1000 GiB" {
		t.Errorf("pairs = %v", got)
	}
}

const wellCompute = `{"limits":{"absolute":{"maxTotalInstances":10,"totalInstancesUsed":1,
	"maxTotalCores":20,"totalCoresUsed":4,"maxTotalRAMSize":4096,"totalRAMUsed":1024}}}`

const wellVolumes = `{"limits":{"absolute":{"maxTotalVolumes":10,"totalVolumesUsed":1,"maxTotalVolumeGigabytes":1000,"totalGigabytesUsed":10}}}`

func overviewRows(t *testing.T, routes map[string]string) map[string]string {
	t.Helper()
	return overviewRowsOf(t, newFakeCloud(t, routes))
}

func overviewRowsOf(t *testing.T, f *fakeCloud) map[string]string {
	t.Helper()
	v, err := run(t, "openstack.overview", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	return got
}

// A project nobody could look at is not a project that is well: the row that could
// not be read said so while the verdict over it said ok, and the verdict is what a
// tile is read for.
func TestAnOverviewThatCouldNotReadAPartIsNotOK(t *testing.T) {
	const compute, servers, volumes = "/compute/v2.1/limits", "/compute/v2.1/servers", "/volume/v3/p1/limits"
	all := map[string]string{compute: wellCompute, servers: `{"servers":[]}`, volumes: wellVolumes}
	if got := overviewRows(t, all); got["status"] != "ok" {
		t.Fatalf("a project read whole and well is %q", got["status"])
	}
	for _, tc := range []struct {
		name    string
		refused []string
		want    string
		row     string
	}{
		{"compute limits", []string{compute}, "warn — compute could not be read", "compute"},
		{"volume limits", []string{volumes}, "warn — volumes could not be read", "volumes"},
		{"servers in error", []string{servers}, "warn — servers in error could not be read", "in error"},
		{"everything", []string{compute, servers, volumes}, "warn — compute, servers in error, volumes could not be read", "in error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			routes := map[string]string{}
			for path, body := range all {
				if !slices.Contains(tc.refused, path) {
					routes[path] = body
				}
			}
			got := overviewRows(t, routes)
			if got["status"] != tc.want {
				t.Errorf("status = %q, want %q", got["status"], tc.want)
			}
			if !strings.HasPrefix(got[tc.row], "could not be read") {
				t.Errorf("%s = %q, want it said to be unread", tc.row, got[tc.row])
			}
		})
	}
}

// Trouble that was read says more than what could not be.
func TestAServerInErrorIsNamedBeforeAPartThatCouldNotBeRead(t *testing.T) {
	got := overviewRows(t, map[string]string{"/compute/v2.1/servers": `{"servers":[{"name":"db"}]}`})
	if want := "warn — 1 server in ERROR"; got["status"] != want {
		t.Errorf("status = %q, want %q", got["status"], want)
	}
}

// The servers are read a page at a time, and a full page is not a count.
func TestMoreServersInErrorThanAPageHoldsAreNotCounted(t *testing.T) {
	body := func(n int) string {
		names := make([]string, n)
		for i := range names {
			names[i] = `{"name":"s"}`
		}
		return `{"servers":[` + strings.Join(names, ",") + `]}`
	}
	for n, want := range map[int]string{20: "warn — 20 servers in ERROR", 21: "warn — more than 20 servers in ERROR"} {
		f := newFakeCloud(t, map[string]string{"/compute/v2.1/limits": wellCompute,
			"/compute/v2.1/servers": body(n), "/volume/v3/p1/limits": wellVolumes})
		if got := overviewRowsOf(t, f); got["status"] != want {
			t.Errorf("%d servers: status = %q, want %q", n, got["status"], want)
		}
		if got := f.asked["/compute/v2.1/servers"].Get("limit"); got != "21" {
			t.Errorf("asked for %s servers, want one more than the 20 it counts", got)
		}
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

func TestAServerInErrorSaysWhy(t *testing.T) {
	f := newFakeCloud(t, map[string]string{
		"/compute/v2.1/servers/detail": `{"servers":[{"id":"1","name":"db","status":"ERROR","flavor":{"original_name":"m1"},
			"fault":{"message":"No valid host was found. There are not enough hosts available."}}]}`,
		"/network/v2.0/floatingips": `{"floatingips":[{"id":"f","floating_ip_address":"203.0.113.7","status":"DOWN"}]}`,
	})
	v, err := run(t, "openstack.server.list", appCred(f))
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Table).Rows[0][6]; !strings.HasPrefix(got, "No valid host was found") {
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
	for id, want := range map[string][]string{
		"openstack.server.list":     {"ok", "fail", "off", "unknown", "info"},
		"openstack.network.list":    {"ok", "fail", "fail", "info"},
		"openstack.floatingip.list": {"ok", "fail", "fail", "warn"},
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
			if got := table.Value(i, at); got != word {
				t.Errorf("%s: %q is declared %q, want %q", id, table.Rows[i][at], got, word)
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
