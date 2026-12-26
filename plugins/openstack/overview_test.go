package main

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	computeLimits  = "/compute/v2.1/limits"
	serversDetail  = "/compute/v2.1/servers/detail"
	volumeLimits   = "/volume/v3/p1/limits"
	volumesDetail  = "/volume/v3/p1/volumes/detail"
	networkDetails = "/network/v2.0/quotas/p1/details.json"
)

// The shape of doc/api_samples/limits/limit-get-resp.json in Nova and
// api-ref/source/v3/samples/limits/limits-show-response.json in Cinder, which
// write a limit that does not hold as -1.
const wellCompute = `{"limits":{"absolute":{"maxTotalInstances":10,"totalInstancesUsed":1,
	"maxTotalCores":20,"totalCoresUsed":4,"maxTotalRAMSize":51200,"totalRAMUsed":10240}}}`

const wellVolumes = `{"limits":{"absolute":{"maxTotalVolumes":10,"totalVolumesUsed":1,"maxTotalVolumeGigabytes":1000,"totalGigabytesUsed":10}}}`

const noServers, noVolumes = `{"servers":[]}`, `{"volumes":[]}`

// The answer documented in neutron-lib, api-ref/source/v2/samples/quota_details/
// quota-details-show-for-project-response.json, with the floating IPs and routers
// the router extension adds.
const wellNetwork = `{"quota":{"rbac_policy":{"used":4,"limit":10,"reserved":0},"subnetpool":{"used":2,"limit":-1,"reserved":0},
	"security_group_rule":{"used":10,"limit":100,"reserved":1},"security_group":{"used":3,"limit":10,"reserved":0},
	"subnet":{"used":3,"limit":100,"reserved":0},"port":{"used":21,"limit":500,"reserved":3},
	"network":{"used":9,"limit":100,"reserved":2},"floatingip":{"used":1,"limit":1,"reserved":0},"router":{"used":10,"limit":10,"reserved":0}}}`

func wellProject() map[string]string {
	return map[string]string{computeLimits: wellCompute, serversDetail: noServers, volumeLimits: wellVolumes,
		volumesDetail: noVolumes, networkDetails: wellNetwork}
}

// but is a project that is well but for what one path answers.
func but(path, body string) map[string]string {
	routes := wellProject()
	routes[path] = body
	return routes
}

func agoOf(d time.Duration) string { return time.Now().Add(-d).UTC().Format("2006-01-02T15:04:05Z") }

// errored is a server in ERROR as Nova lists it, the fault as in the sample of
// api-guide/source/faults.rst.
func errored(id, name string, since time.Duration, reason string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"status":"ERROR","fault":{"code":500,"created":%q,"message":%q}}`, id, name, agoOf(since), reason)
}

func servers(of ...string) string { return `{"servers":[` + strings.Join(of, ",") + `]}` }

func overviewOf(t *testing.T, f *fakeCloud, detail bool) view.View {
	t.Helper()
	v, err := run(t, "openstack.overview", with(appCred(f), "detail", detail))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func glance(t *testing.T, routes map[string]string) view.KeyValue {
	t.Helper()
	return overviewOf(t, newFakeCloud(t, routes), false).(view.KeyValue)
}

func pageOf(t *testing.T, f *fakeCloud) (view.KeyValue, map[string]view.Table) {
	t.Helper()
	tables := map[string]view.Table{}
	var summary view.KeyValue
	for _, s := range overviewOf(t, f, true).(view.Sections).Items {
		switch v := s.View.(type) {
		case view.KeyValue:
			summary = v
		case view.Table:
			tables[s.ID] = v
		}
	}
	return summary, tables
}

func rowsOf(kv view.KeyValue) map[string]string {
	got := map[string]string{}
	for _, p := range kv.Pairs {
		got[p.Key] = p.Value
	}
	return got
}

func keysOf(kv view.KeyValue) []string {
	var got []string
	for _, p := range kv.Pairs {
		got = append(got, p.Key)
	}
	return got
}

// graded is the lines under the verdict that a screen colours, by key: the ones
// that declare a word, and one that opens with what every screen draws amber.
func graded(kv view.KeyValue) []string {
	var got []string
	for _, p := range kv.Pairs {
		switch {
		case p.Key == view.StatusKey || p.Status == view.GradePlain:
		case p.Status != "":
			got = append(got, p.Key+" "+string(p.Status))
		case strings.HasPrefix(p.Value, view.CouldNotRead("")):
			got = append(got, p.Key+" unread")
		}
	}
	return got
}

func TestAProjectThatIsWellIsOKAndSaysHowMuchIsLeft(t *testing.T) {
	got := glance(t, wellProject())
	want := []view.Pair{
		{Key: "status", Value: "ok", Status: view.GradeOK},
		{Key: "cores", Value: "20%, 4/20", Figure: "cores_used_percent"},
		{Key: "ram", Value: "20%, 10/50 GiB", Figure: "ram_used_percent"},
		{Key: "instances", Value: "10%, 1/10", Figure: "instances_used_percent"},
		{Key: "volumes", Value: "10%, 1/10", Figure: "volumes_used_percent"},
		{Key: "storage", Value: "1%, 10/1000 GiB", Figure: "storage_used_percent"},
		{Key: "project", Value: "demo", Status: view.GradePlain},
	}
	if !slices.Equal(got.Pairs, want) {
		t.Errorf("pairs = %+v\nwant %+v", got.Pairs, want)
	}
	if g := graded(got); len(g) != 0 {
		t.Errorf("a project that is well has %v graded", g)
	}
	numbers := map[string]float64{"servers_in_error": 0, "cores_used_percent": 20, "ram_used_percent": 20,
		"instances_used_percent": 10, "volumes_used_percent": 10, "storage_used_percent": 1}
	if !maps.Equal(got.Numbers, numbers) {
		t.Errorf("numbers = %v, want %v", got.Numbers, numbers)
	}
}

// The quota nearest its limit is the one a reader has to act on, so it is the
// first of them whatever service it is of, and one without a limit is near
// nothing.
func TestTheQuotasAreInTheOrderOfWhatIsNearestToItsLimit(t *testing.T) {
	got := glance(t, map[string]string{
		computeLimits: `{"limits":{"absolute":{"maxTotalInstances":-1,"totalInstancesUsed":7,
			"maxTotalCores":200,"totalCoresUsed":150,"maxTotalRAMSize":524288,"totalRAMUsed":401920}}}`,
		serversDetail: noServers,
		volumeLimits:  `{"limits":{"absolute":{"maxTotalVolumes":0,"totalVolumesUsed":0,"maxTotalVolumeGigabytes":1000,"totalGigabytesUsed":996}}}`,
	})
	if want := []string{"status", "storage", "ram", "cores", "instances", "volumes", "project"}; !slices.Equal(keysOf(got), want) {
		t.Errorf("keys = %v, want %v", keysOf(got), want)
	}
	rows := rowsOf(got)
	for key, want := range map[string]string{
		"status": "warn — storage quota 99% spent", "storage": "99%, 996/1000 GiB", "ram": "76%, 392.5/512 GiB",
		"cores": "75%, 150/200", "instances": "7, no limit", "volumes": "0/0",
	} {
		if rows[key] != want {
			t.Errorf("%s = %q, want %q", key, rows[key], want)
		}
	}
	if n, ok := got.Numbers["instances_used_percent"]; ok {
		t.Errorf("a quota without a limit is %v%% of something", n)
	}
	if n := got.Numbers["ram_used_percent"]; n != 76.6 {
		t.Errorf("ram_used_percent = %v, want 76.6", n)
	}
}

// Nine tenths of a quota is when there is still time to ask for more. Under ten
// there is no nine tenths before the whole, and a project that has the three
// servers it was sized for is not in trouble.
func TestAQuotaWarnsFromNineTenthsOfALimitThatHasThem(t *testing.T) {
	for _, tc := range []struct {
		used, limit int
		status      string
	}{
		{17, 20, "ok"},
		{18, 20, "warn — cores quota 90% spent"},
		{20, 20, "warn — cores quota 100% spent"},
		{22, 20, "warn — cores quota 110% spent"},
		{8, 10, "ok"},
		{9, 10, "warn — cores quota 90% spent"},
		{9, 9, "ok"},
		{1, 1, "ok"},
		{0, 0, "ok"},
		{400, -1, "ok"},
	} {
		got := glance(t, but(computeLimits, fmt.Sprintf(`{"limits":{"absolute":{"maxTotalInstances":10,"totalInstancesUsed":1,
			"maxTotalCores":%d,"totalCoresUsed":%d,"maxTotalRAMSize":-1,"totalRAMUsed":2048}}}`, tc.limit, tc.used)))
		if s := rowsOf(got)["status"]; s != tc.status {
			t.Errorf("%d of %d: status = %q, want %q", tc.used, tc.limit, s, tc.status)
		}
		var want []string
		if tc.status != "ok" {
			want = []string{"cores warn"}
		}
		if g := graded(got); !slices.Equal(g, want) {
			t.Errorf("%d of %d: graded %v, want %v", tc.used, tc.limit, g, want)
		}
	}
}

func TestAServerInErrorIsNamedWithSinceWhenAndWhy(t *testing.T) {
	got := glance(t, but(serversDetail, servers(errored("1", "db", 3*time.Hour, "No valid host was found."))))
	rows := rowsOf(got)
	if want := "warn — db went to ERROR 3h ago"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	if want := "db 3h ago: No valid host was found."; rows["in error"] != want {
		t.Errorf("in error = %q, want %q", rows["in error"], want)
	}
	if g := graded(got); !slices.Equal(g, []string{"in error warn"}) {
		t.Errorf("graded %v", g)
	}
	if keys := keysOf(got); keys[1] != "in error" {
		t.Errorf("keys = %v, want the servers in error right below the verdict", keys)
	}
}

// Nova records no fault for a server an administrator put in ERROR.
func TestAServerInErrorWithoutAFaultIsNamedAlone(t *testing.T) {
	rows := rowsOf(glance(t, but(serversDetail, servers(`{"id":"1","name":"db","status":"ERROR"}`))))
	if rows["status"] != "warn — db is in ERROR" || rows["in error"] != "db" {
		t.Errorf("rows = %q", rows)
	}
}

func TestServersInErrorAreNamedTheLatestFirst(t *testing.T) {
	got := glance(t, but(serversDetail, servers(`{"id":"0","name":"old","status":"ERROR"}`,
		errored("1", "web", 5*24*time.Hour, "disk full"), errored("2", "db", 3*time.Hour, "No valid host was found."))))
	rows := rowsOf(got)
	if want := "warn — 3 servers in ERROR, the latest db 3h ago"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	if want := "3: db 3h ago, web 5d ago, old"; rows["in error"] != want {
		t.Errorf("in error = %q, want %q", rows["in error"], want)
	}
	if got.Numbers["servers_in_error"] != 3 {
		t.Errorf("numbers = %v", got.Numbers)
	}
}

// A fault is the cloud's own text and a name is whoever made the server's. Each
// is one line, and neither is graded by the word it begins with.
func TestWhatTheCloudWroteIsOneLineAndGradesNothing(t *testing.T) {
	f := newFakeCloud(t, but(serversDetail, servers(`{"id":"1","name":"ok\nstatus","status":"ERROR",
		"fault":{"created":"`+agoOf(time.Hour)+`","message":"ok:\n  Traceback\u001b[31m\r\n\tline 2"}}`)))
	summary, tables := pageOf(t, f)
	if got, want := rowsOf(summary)["in error"], `"ok\nstatus" 1h ago: ok: Traceback [31m line 2`; got != want {
		t.Errorf("in error = %q, want %q", got, want)
	}
	if g := graded(summary); !slices.Equal(g, []string{"in error warn"}) {
		t.Errorf("graded %v", g)
	}
	if got := tables["servers"].Rows[0][2]; strings.ContainsAny(got, "\n\r\x1b") {
		t.Errorf("reason = %q", got)
	}
}

func TestTheProjectAndRegionAreNotGradedByTheirNames(t *testing.T) {
	f := newFakeCloud(t, wellProject())
	f.project = "error"
	v, err := run(t, "openstack.overview", with(appCred(f), "region", "RegionOne"))
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	if rows := rowsOf(kv); rows["project"] != "error" || rows["region"] != "RegionOne" {
		t.Errorf("rows = %q", rows)
	}
	for _, p := range kv.Pairs {
		if (p.Key == "project" || p.Key == "region") && p.Status != view.GradePlain {
			t.Errorf("%s is graded by its text", p.Key)
		}
	}
}

// A project nobody could look at is not a project that is well: the row that could
// not be read said so while the verdict over it said ok, and the verdict is what a
// tile is read for.
func TestAnOverviewThatCouldNotReadAPartIsNotOK(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refused []string
		want    string
		row     string
	}{
		{"compute limits", []string{computeLimits}, "warn — compute could not be read", "compute"},
		{"volume limits", []string{volumeLimits}, "warn — volumes could not be read", "volumes"},
		{"servers in error", []string{serversDetail}, "warn — servers in error could not be read", "in error"},
		{"everything", []string{computeLimits, serversDetail, volumeLimits}, "warn — compute, servers in error, volumes could not be read", "in error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			routes := wellProject()
			for _, path := range tc.refused {
				delete(routes, path)
			}
			got := glance(t, routes)
			rows := rowsOf(got)
			if rows["status"] != tc.want {
				t.Errorf("status = %q, want %q", rows["status"], tc.want)
			}
			if !strings.HasPrefix(rows[tc.row], "could not be read") {
				t.Errorf("%s = %q, want it said to be unread", tc.row, rows[tc.row])
			}
			if _, counted := got.Numbers["servers_in_error"]; counted && slices.Contains(tc.refused, serversDetail) {
				t.Error("servers that could not be read are counted")
			}
		})
	}
}

// What is broken is named before what is nearly spent, and both before what
// could not be read.
func TestTheVerdictNamesWhatIsBrokenFirst(t *testing.T) {
	broken := servers(errored("1", "db", 3*time.Hour, "No valid host was found."))
	const spent = `{"limits":{"absolute":{"maxTotalVolumes":10,"totalVolumesUsed":9,"maxTotalVolumeGigabytes":1000,"totalGigabytesUsed":10}}}`
	for _, tc := range []struct {
		routes map[string]string
		want   string
	}{
		{map[string]string{serversDetail: broken, volumeLimits: spent}, "warn — db went to ERROR 3h ago"},
		{map[string]string{serversDetail: noServers, volumeLimits: spent}, "warn — volumes quota 90% spent"},
		{map[string]string{serversDetail: noServers, volumeLimits: wellVolumes}, "warn — compute could not be read"},
	} {
		if got := rowsOf(glance(t, tc.routes))["status"]; got != tc.want {
			t.Errorf("status = %q, want %q", got, tc.want)
		}
	}
}

// The servers are read a page at a time, and a full page is not a count.
func TestMoreServersInErrorThanAPageHoldsAreNotCounted(t *testing.T) {
	for n, want := range map[int]string{20: "warn — 20 servers in ERROR, the latest s 1h ago", 21: "warn — more than 20 servers in ERROR"} {
		f := newFakeCloud(t, but(serversDetail, servers(slices.Repeat([]string{errored("1", "s", time.Hour, "")}, n)...)))
		summary, tables := pageOf(t, f)
		if got := rowsOf(summary); got["status"] != want || strings.HasPrefix(got["in error"], "more than 20: s 1h ago,") != (n > 20) {
			t.Errorf("%d servers: rows = %q, want %q", n, got, want)
		}
		if _, counted := summary.Numbers["servers_in_error"]; counted != (n == 20) {
			t.Errorf("%d servers: numbers = %v", n, summary.Numbers)
		}
		if got := f.asked[serversDetail]; got.Get("limit") != "21" || got.Get("status") != "ERROR" {
			t.Errorf("asked for %v, want those in ERROR and one more than the 20 it counts", got)
		}
		if tbl := tables["servers"]; len(tbl.Rows) != 20 || len(tbl.Warnings) != n-20 {
			t.Errorf("%d servers: a table of %d with %v", n, len(tbl.Rows), tbl.Warnings)
		}
		// The page has no limit to raise, so a list cut short says neither how
		// many there are nor that asking for more would help.
		if tbl := tables["servers"]; tbl.More || tbl.Total != (20-20*(n-20)) {
			t.Errorf("%d servers: more = %v, total = %d", n, tbl.More, tbl.Total)
		}
	}
}

func TestThePageOfAProjectThatIsWellSaysSoOfEachPart(t *testing.T) {
	summary, tables := pageOf(t, newFakeCloud(t, wellProject()))
	rows := rowsOf(summary)
	if rows["status"] != "ok" || rows["ports"] != "4%, 21/500" {
		t.Errorf("rows = %q", rows)
	}
	if got := tables["servers"]; len(got.Rows) != 0 || got.Empty != "no server is in ERROR" {
		t.Errorf("servers = %+v", got)
	}
	if got := tables["volumes"]; len(got.Rows) != 0 || got.Empty != "no volume is in error" {
		t.Errorf("volumes = %+v", got)
	}
	want := [][]string{
		{"floating IPs", "1", "1", "100%"},
		{"routers", "10", "10", "100%"},
		{"rbac policies", "4", "10", "40%"},
		{"security groups", "3", "10", "30%"},
		{"security group rules", "10", "100", "10%"},
		{"networks", "9", "100", "9%"},
		{"ports", "21", "500", "4%"},
		{"subnets", "3", "100", "3%"},
		{"subnet pools", "2", "no limit", ""},
	}
	got := tables["network"]
	if !slices.EqualFunc(got.Rows, want, slices.Equal) {
		t.Errorf("network quotas = %q\nwant %q", got.Rows, want)
	}
	for _, c := range got.Columns {
		if c.Kind == view.KindUsage || c.Kind == view.KindStatus {
			t.Errorf("%s is graded: the only floating IP of one, in use, is nothing to act on", c.Name)
		}
	}
}

func TestThePageHasTheWholeOfEachFault(t *testing.T) {
	why := "No valid host was found. " + strings.Repeat("There are not enough hosts available. ", 8) + "Ask again."
	f := newFakeCloud(t, but(serversDetail, servers(errored("s1", "db", 3*time.Hour, why))))
	_, tables := pageOf(t, f)
	if got := tables["servers"].Rows; len(got) != 1 || got[0][0] != "db" || got[0][1] != "3h ago" || got[0][2] != why || got[0][3] != "s1" {
		t.Errorf("servers = %q", got)
	}
}

// Cinder has a state for each act that can fail, and a filter for "error" finds
// one of them.
func TestThePageListsTheVolumesInEveryStateOfError(t *testing.T) {
	f := newFakeCloud(t, but(volumesDetail, `{"volumes":[
		{"id":"v1","name":"data","status":"in-use","size":10,"updated_at":"`+agoOf(time.Minute)+`"},
		{"id":"v2","name":"old","status":"error","size":1,"updated_at":"`+agoOf(48*time.Hour)+`"},
		{"id":"v3","name":"","status":"error_deleting","size":20,"updated_at":"`+agoOf(2*time.Hour)+`"},
		{"id":"v4","name":"new","status":"error_backing-up","size":5,"updated_at":null}]}`))
	summary, tables := pageOf(t, f)
	rows := rowsOf(summary)
	if want := "warn — 3 volumes in error"; rows["status"] != want {
		t.Errorf("status = %q, want %q", rows["status"], want)
	}
	if want := "3: v3 error deleting, old error, new error backing-up"; rows["volumes in error"] != want {
		t.Errorf("volumes in error = %q, want %q", rows["volumes in error"], want)
	}
	if g := graded(summary); !slices.Equal(g, []string{"volumes in error warn"}) {
		t.Errorf("graded %v", g)
	}
	want := [][]string{{"", "error deleting", "20 GiB", "2h ago", "v3"}, {"old", "error", "1 GiB", "2d ago", "v2"},
		{"new", "error backing-up", "5 GiB", "", "v4"}}
	if got := tables["volumes"].Rows; !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("volumes = %q\nwant %q", got, want)
	}
	if got := f.asked[volumesDetail]; got.Has("status") {
		t.Errorf("asked for %v", got)
	}
}

func TestOneVolumeInErrorIsNamed(t *testing.T) {
	f := newFakeCloud(t, but(volumesDetail, `{"volumes":[{"id":"v3","name":"","status":"error_deleting","size":20}]}`))
	summary, _ := pageOf(t, f)
	if got := rowsOf(summary); got["status"] != "warn — volume v3 is in error deleting" || got["volumes in error"] != "v3 error deleting" {
		t.Errorf("rows = %q", got)
	}
}

// The line over the table names a few and counts the rest, which the table has.
func TestManyVolumesInErrorAreNamedInPart(t *testing.T) {
	for n, want := range map[int]string{
		5: "5: v error, v error, v error, v error, v error",
		7: "7: v error, v error, v error, v error, v error, 2 more",
	} {
		volumes := strings.Join(slices.Repeat([]string{`{"id":"i","name":"v","status":"error"}`}, n), ",")
		summary, tables := pageOf(t, newFakeCloud(t, but(volumesDetail, `{"volumes":[`+volumes+`]}`)))
		if got := rowsOf(summary)["volumes in error"]; got != want || len(tables["volumes"].Rows) != n {
			t.Errorf("%d volumes: %q over a table of %d, want %q", n, got, len(tables["volumes"].Rows), want)
		}
	}
}

// A project of more volumes than were looked through is not one without a volume
// in error.
func TestAListOfVolumesReadInPartIsSaidToBe(t *testing.T) {
	for volumes, want := range map[string]struct{ status, empty string }{
		`{"id":"v1","status":"in-use"}`:                                 {"ok", "none of the volumes read is in error"},
		`{"id":"v1","status":"error"},{"id":"v2","status":"error"}`:     {"warn — at least 2 volumes in error", ""},
		`{"id":"v1","status":"error"},{"id":"v2","status":"available"}`: {"warn — volume v1 is in error", ""},
	} {
		f := newFakeCloud(t, but(volumesDetail, `{"volumes":[`+volumes+`],"volumes_links":[{"rel":"next","href":"x"}]}`))
		summary, tables := pageOf(t, f)
		if got := rowsOf(summary)["status"]; got != want.status {
			t.Errorf("%s: status = %q, want %q", volumes, got, want.status)
		}
		if got := tables["volumes"]; got.Empty != want.empty || len(got.Warnings) != 1 {
			t.Errorf("%s: empty = %q, warnings = %v, want %q and one", volumes, got.Empty, got.Warnings, want.empty)
		}
		if got := tables["volumes"]; got.More || got.Total != 0 {
			t.Errorf("%s: more = %v, total = %d, want a list that claims neither", volumes, got.More, got.Total)
		}
	}
}

// Every server takes a port, so a project nearly out of them is nearly out of
// servers.
func TestAPortQuotaNearlySpentWarnsOnThePage(t *testing.T) {
	for used, want := range map[int]string{449: "ok", 450: "warn — ports quota 90% spent"} {
		f := newFakeCloud(t, but(networkDetails, fmt.Sprintf(`{"quota":{"port":{"used":%d,"limit":500,"reserved":0}}}`, used)))
		summary, _ := pageOf(t, f)
		if got := rowsOf(summary)["status"]; got != want {
			t.Errorf("%d of 500 ports: status = %q, want %q", used, got, want)
		}
	}
}

// Who may read Neutron's quotas is a policy of the cloud's, and some clouds have
// no answer to give. Neither is a fault of the project's; a service that failed
// is.
func TestNetworkQuotasThisRoleMayNotReadAreSaidAndNotGraded(t *testing.T) {
	for code, want := range map[int]struct{ status, row string }{
		http.StatusForbidden:           {"ok", "this role may not read them"},
		http.StatusNotFound:            {"ok", "this cloud does not say how much is used"},
		http.StatusInternalServerError: {"warn — network quotas could not be read", "could not be read"},
	} {
		f := newFakeCloud(t, wellProject())
		f.codes = map[string]int{networkDetails: code}
		summary, tables := pageOf(t, f)
		if got := rowsOf(summary); got["status"] != want.status || !strings.HasPrefix(got["network quotas"], want.row) {
			t.Errorf("%d: rows = %q, want %+v", code, got, want)
		}
		if g := graded(summary); (len(g) == 0) != (want.status == "ok") {
			t.Errorf("%d: graded %v", code, g)
		}
		if _, listed := tables["network"]; listed {
			t.Errorf("%d: a table of quotas nobody could read", code)
		}
	}
}

func TestAPageWhoseVolumesCouldNotBeReadDoesNotSayThereIsNoneInError(t *testing.T) {
	routes := wellProject()
	delete(routes, volumesDetail)
	summary, tables := pageOf(t, newFakeCloud(t, routes))
	if got, want := rowsOf(summary)["status"], "warn — volumes in error could not be read"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if _, listed := tables["volumes"]; listed {
		t.Error("a table of volumes nobody could read")
	}
}

// A tile is run again every few minutes for as long as it is open, so what it
// asks is counted, and what only the page shows is asked by the page.
func TestTheTileAsksThreeThingsAndThePageTwoMore(t *testing.T) {
	f := newFakeCloud(t, wellProject())
	overviewOf(t, f, false)
	tile := []string{computeLimits, serversDetail, volumeLimits}
	if got := slices.Sorted(maps.Keys(f.asked)); !slices.Equal(got, tile) {
		t.Errorf("the tile asked for %v, want %v", got, tile)
	}
	overviewOf(t, f, true)
	page := []string{computeLimits, serversDetail, networkDetails, volumeLimits, volumesDetail}
	if got := slices.Sorted(maps.Keys(f.asked)); !slices.Equal(got, page) {
		t.Errorf("the page asked for %v, want %v", got, page)
	}
}
