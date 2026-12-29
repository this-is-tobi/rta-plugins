package main

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lastBackedUp is a cluster whose last good backup is d old.
func lastBackedUp(d time.Duration) func(map[string]any) {
	return withStatus(map[string]any{"lastSuccessfulBackup": rfc3339Ago(d)})
}

// The troubles the pages below are made of, each of them one finding.
var (
	noPrimary   = withStatus(map[string]any{"currentPrimary": "", "targetPrimary": ""})
	onOneNode   = withStatus(map[string]any{"topology": map[string]any{"nodesUsed": 1}})
	shortOfOne  = withStatus(map[string]any{"readyInstances": 1})
	notArchived = withStatus(map[string]any{"conditions": []any{
		map[string]any{"type": continuousArchiving, "status": "False", "reason": "ArchivingFailing"}}})
)

func noBackup(c map[string]any) { delete(c["spec"].(map[string]any), "backup") }

// glance is the compact page of a call.
func glance(t *testing.T, values map[string]any) view.KeyValue {
	t.Helper()
	v, err := runOverview(t.Context(), req(values).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.KeyValue)
}

// saidBy is a page as text, a line each: its key, its value and its grade.
func saidBy(kv view.KeyValue) string {
	lines := make([]string, len(kv.Pairs))
	for i, p := range kv.Pairs {
		lines[i] = p.Key + ": " + p.Value + " [" + string(p.Status) + "]"
	}
	return strings.Join(lines, "\n")
}

func lines(want ...string) string { return strings.Join(want, "\n") }

func TestTheOverviewOfClusters(t *testing.T) {
	in := func(names ...string) map[string]any { return map[string]any{"namespace": names} }
	barman := archivedIn("s3-store", "")
	for _, tc := range []struct {
		name   string
		server apiServer
		values map[string]any
		want   string
	}{
		{"every one is healthy", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)),
			aCluster("billing-db", "prod", lastBackedUp(30*hour)),
			aCluster("cache-db", "prod", lastBackedUp(2*hour)),
		}}, in("prod"), lines(
			"status: ok [ok]",
			"clusters: 3 [plain]",
			"last backup: oldest 30h ago (billing-db) [plain]",
		)},
		{"one alone is healthy", apiServer{clusters: []map[string]any{aCluster("app-db", "prod", lastBackedUp(4*hour))}}, in("prod"), lines(
			"status: ok [ok]",
			"clusters: 1 [plain]",
			"last backup: 4h ago [plain]",
		)},
		{"one of several fails", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)),
			aCluster("billing-db", "prod", lastBackedUp(3*hour), noPrimary),
			aCluster("cache-db", "prod", lastBackedUp(2*hour)),
		}}, in("prod"), lines(
			"status: fail — primary: billing-db [fail]",
			"clusters: 3, 1 not healthy [plain]",
			"primary: billing-db — there is no primary [fail]",
			"last backup: oldest 4h ago (app-db) [plain]",
		)},
		{"two have the same finding", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour), onOneNode),
			aCluster("billing-db", "prod", lastBackedUp(3*hour)),
			aCluster("cache-db", "prod", lastBackedUp(2*hour), onOneNode),
		}}, in("prod"), lines(
			"status: warn — topology: 2 clusters [warn]",
			"clusters: 3, 2 not healthy [plain]",
			"topology: 2 clusters — app-db, cache-db [warn]",
			"last backup: oldest 4h ago (app-db) [plain]",
		)},
		{"instances are missing", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour), shortOfOne),
			aCluster("billing-db", "prod", lastBackedUp(3*hour), withStatus(map[string]any{"readyInstances": 3})),
		}}, in("prod"), lines(
			"status: warn — instances: app-db [warn]",
			"clusters: 2, 1 not healthy [plain]",
			"instances: 3 of 4 ready — app-db [warn]",
			"last backup: oldest 4h ago (app-db) [plain]",
		)},
		{"none", apiServer{}, in("prod"), lines(
			"status: no clusters [plain]",
			"clusters: no CloudNativePG clusters in namespace prod — `rta cnpg list --all-namespaces` reads every namespace [plain]",
		)},
		{"none of the name", apiServer{}, map[string]any{"namespace": []string{"prod"}, "cluster": []string{"app-db"}}, lines(
			"status: no clusters [plain]",
			"clusters: no CloudNativePG cluster called \"app-db\" in namespace prod — `rta cnpg list --all-namespaces` reads every namespace [plain]",
		)},
		{"one of the names is nowhere", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)), aCluster("other", "prod", noPrimary),
		}}, map[string]any{"namespace": []string{"prod"}, "cluster": []string{"app-db", "gone"}}, lines(
			"status: warn — not found: gone [warn]",
			"clusters: 1 [plain]",
			"last backup: 4h ago [plain]",
			"not found: gone in namespace prod [warn]",
		)},
		{"several namespaces", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)),
			aCluster("app-db", "staging", lastBackedUp(5*hour), onOneNode),
		}}, in("prod", "staging"), lines(
			"status: warn — topology: staging/app-db [warn]",
			"clusters: 2, 1 not healthy [plain]",
			"topology: staging/app-db — every instance is on one node [warn]",
			"last backup: oldest 5h ago (staging/app-db) [plain]",
		)},
		{"every namespace", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)), aCluster("app-db", "staging", lastBackedUp(5*hour)),
		}}, map[string]any{"all-namespaces": true}, lines(
			"status: ok [ok]",
			"clusters: 2 [plain]",
			"last backup: oldest 5h ago (staging/app-db) [plain]",
		)},
		{"one is being created", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)),
			aCluster("new-db", "prod", barman, createdAgo(time.Minute), noPrimary, shortOfOne),
		}, stores: []map[string]any{aStore("s3-store", "prod", map[string]any{})}}, in("prod"), lines(
			"status: being set up — new-db [running]",
			"clusters: 2, 1 being set up [plain]",
			"instances: 3 of 4 ready — new-db [plain]",
			"last backup: oldest 4h ago (app-db) [plain]",
			"backups: new-db none yet [plain]",
		)},
		{"one is being created and another is not healthy", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour), onOneNode),
			aCluster("new-db", "prod", barman, createdAgo(time.Minute), noPrimary),
		}, stores: []map[string]any{aStore("s3-store", "prod", map[string]any{})}}, in("prod"), lines(
			"status: warn — topology: app-db [warn]",
			"clusters: 2, 1 not healthy, 1 being set up [plain]",
			"topology: app-db — every instance is on one node [warn]",
			"last backup: oldest 4h ago (app-db) [plain]",
			"backups: new-db none yet [plain]",
		)},
		{"backups that are not set up, never worked and stopped", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)),
			aCluster("bare-db", "prod", noBackup),
			aCluster("bare-too", "prod", noBackup),
			aCluster("never-db", "prod"),
			aCluster("stopped-db", "prod", lastBackedUp(3*days), withStatus(map[string]any{"lastFailedBackup": rfc3339Ago(hour)})),
		}}, in("prod"), lines(
			"status: warn — backup: 4 clusters [warn]",
			"clusters: 5, 4 not healthy [plain]",
			"last backup: oldest 3d ago (stopped-db) [plain]",
			"backups: 2 not configured, never-db never, stopped-db failing [warn]",
		)},
		{"no backup is configured for the one there is", apiServer{clusters: []map[string]any{aCluster("bare-db", "prod", noBackup)}}, in("prod"), lines(
			"status: warn — backup: bare-db [warn]",
			"clusters: 1, 1 not healthy [plain]",
			"backups: not configured [warn]",
		)},
		{"backups of the barman-cloud plugin", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)), aCluster("cloud-db", "prod", barman),
		}, stores: []map[string]any{aStore("s3-store", "prod", map[string]any{"cloud-db": aWindow(9*days, 26*hour, 0)})}}, in("prod"), lines(
			"status: ok [ok]",
			"clusters: 2 [plain]",
			"last backup: oldest 26h ago (cloud-db) [plain]",
		)},
		// What a cluster took before it moved to the plugin is no last backup of it: the
		// list says "not recorded" of the same cluster, and it would be the oldest for good.
		{"backups nothing records", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)),
			aCluster("moved-db", "prod", barman, lastBackedUp(200*days)),
		}, storesFail: "Error from server (Forbidden): objectstores is forbidden"}, in("prod"), lines(
			"status: ok [ok]",
			"clusters: 2 [plain]",
			"last backup: oldest 4h ago (app-db) [plain]",
			"backups: moved-db not recorded [plain]",
		)},
		// Archiving that fails is a finding of its own, and the last good backup of such
		// a cluster is the last point there is.
		{"archiving fails", apiServer{clusters: []map[string]any{
			aCluster("app-db", "prod", lastBackedUp(4*hour)),
			aCluster("stuck-db", "prod", lastBackedUp(4*days), notArchived),
		}}, in("prod"), lines(
			"status: warn — WAL archiving: stuck-db [warn]",
			"clusters: 2, 1 not healthy [plain]",
			"WAL archiving: stuck-db — failing [warn]",
			"last backup: oldest 4d ago (stuck-db) [plain]",
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.server.serve(t)
			if got := saidBy(glance(t, tc.values)); got != tc.want {
				t.Errorf("the page says\n%s\n\nwant\n%s", got, tc.want)
			}
		})
	}
}

// What is worst goes first, whatever the order of the clusters, and among what is as bad
// what the page of a cluster tells first: a fleet on one node is not said before the
// cluster of it that has stopped archiving, however many of the first there are.
func TestTheOverviewLeadsWithTheWorstOfAllTheClusters(t *testing.T) {
	apiServer{clusters: []map[string]any{
		aCluster("app-db", "prod", lastBackedUp(hour), onOneNode),
		aCluster("billing-db", "prod", lastBackedUp(hour), onOneNode, notArchived),
		aCluster("cache-db", "prod", lastBackedUp(2*hour), onOneNode, noPrimary),
	}}.serve(t)
	want := lines(
		"status: fail — primary: cache-db, and 4 more findings [fail]",
		"clusters: 3, 3 not healthy [plain]",
		"primary: cache-db — there is no primary [fail]",
		"WAL archiving: billing-db — failing [warn]",
		"topology: 3 clusters — app-db, billing-db, cache-db [warn]",
		"last backup: oldest 2h ago (cache-db) [plain]",
	)
	if got := saidBy(glance(t, map[string]any{"namespace": []string{"prod"}})); got != want {
		t.Errorf("the page says\n%s\n\nwant\n%s", got, want)
	}
}

// One word is in two grades: a certificate that expired and one that is late. The status
// counts the clusters it is as bad for as it says, and the line has them all, those first.
func TestTheStatusCountsTheClustersThatAreAsBadAsItSays(t *testing.T) {
	expires := func(in time.Duration) func(map[string]any) {
		return withStatus(map[string]any{"certificates": map[string]any{"expirations": map[string]any{
			"server-cert": time.Now().Add(in).UTC().Format("2006-01-02 15:04:05 -0700 MST")}}})
	}
	apiServer{clusters: []map[string]any{
		aCluster("app-db", "prod", lastBackedUp(hour), expires(2*days+hour)),
		aCluster("billing-db", "prod", lastBackedUp(2*hour), expires(-3*days)),
	}}.serve(t)
	want := lines(
		"status: fail — certificates: billing-db, and 1 more finding [fail]",
		"clusters: 2, 2 not healthy [plain]",
		"certificates: 2 clusters — billing-db, app-db [fail]",
		"last backup: oldest 2h ago (billing-db) [plain]",
	)
	if got := saidBy(glance(t, map[string]any{"namespace": []string{"prod"}})); got != want {
		t.Errorf("the page says\n%s\n\nwant\n%s", got, want)
	}
}

// inTrouble has every finding a cluster can have at once.
func inTrouble(name, namespace string) map[string]any {
	return aCluster(name, namespace, withStatus(map[string]any{
		"instances": 3, "readyInstances": 2, "timelineID": 4,
		"currentPrimaryFailingSinceTimestamp": rfc3339Ago(hour),
		"targetPrimary":                       name + "-2",
		"instancesReportedState":              map[string]any{name + "-2": map[string]any{"timelineID": 3}},
		"conditions": []any{
			map[string]any{"type": continuousArchiving, "status": "False"},
			map[string]any{"type": "PodsScheduled", "status": "False", "reason": "NoNodeFits"},
		},
		"certificates": map[string]any{"expirations": map[string]any{"server-cert": "not a date"}},
		"topology":     map[string]any{"nodesUsed": 1},
		"danglingPVC":  []string{"a"}, "unusablePVC": []string{"b"}, "resizingPVC": []string{"c"},
	}), func(c map[string]any) { c["spec"].(map[string]any)["instances"] = 3 })
}

// The order of the words is the one the page of a cluster tells them in.
func TestTheOverviewOrdersTheFindingsAsThePageOfAClusterDoes(t *testing.T) {
	var got []string
	for _, f := range decodeCluster(t, inTrouble("app-db", "prod")).findings(pointers{}) {
		got = append(got, f.what)
	}
	if len(got) != len(findingOrder) {
		t.Fatalf("the findings of the cluster are %q, want one of each of %q", got, findingOrder)
	}
	if !slices.IsSortedFunc(got, func(a, b string) int { return readAt(a) - readAt(b) }) {
		t.Errorf("the page of the cluster says %q, which the overview has in another order", got)
	}
}

// The findings there is no line left for are one line, the worst of them first.
func TestTheFindingsThatHaveNoLineLeftShareTheLast(t *testing.T) {
	apiServer{clusters: []map[string]any{inTrouble("app-db", "prod")}}.serve(t)
	want := lines(
		"status: fail — primary: app-db, and 11 more findings [fail]",
		"clusters: 1, 1 not healthy [plain]",
		"instances: 2 of 3 ready — app-db [warn]",
		"primary: app-db — app-db-1 unhealthy for 1h [fail]",
		"timeline: app-db — app-db-2 reports a timeline other than the cluster… [fail]",
		"WAL archiving: app-db — failing [warn]",
		"findings: switchover, certificates, dangling PVCs and 4 more [warn]",
		"backups: never [warn]",
	)
	if got := saidBy(glance(t, map[string]any{"namespace": []string{"prod"}})); got != want {
		t.Errorf("the page says\n%s\n\nwant\n%s", got, want)
	}
}

// Everything is wrong at once, with a cluster that is not found and a namespace that is
// refused, under the longest names: eight lines, each of them one on a terminal of 80.
func TestTheOverviewIsAtMostEightLines(t *testing.T) {
	long := strings.Repeat("n", 40)
	bare := aCluster("bare-db", long, noBackup, noPrimary)
	servesPerNamespace(t, map[string]any{long: backupItems(
		inTrouble("app-db", long), inTrouble(strings.Repeat("b", 50), long), bare,
		aCluster("cache-db", long, lastBackedUp(3*days)), aCluster("dropped", long),
	)}, map[string]string{"refused": forbiddenClusters("refused")}, "")
	kv := glance(t, map[string]any{"namespace": []string{long, "refused"},
		"cluster": []string{"app-db", "bare-db", "cache-db", strings.Repeat("b", 50), "gone"}})
	want := lines(
		"status: fail — primary: 3 clusters, and 23 more findings [fail]",
		"clusters: 4, 3 not healthy [plain]",
		"instances: 8 of 10 ready — "+long+"/ap… [warn]",
		"findings: primary (3), timeline (2), WAL archiving (2) and 7 more [fail]",
		"last backup: oldest 3d ago ("+long+"/cac… [plain]",
		"backups: 1 not configured, 2 never [warn]",
		"not found: gone in namespace "+long+" [warn]",
		"namespaces: refused could not be read — not allowed to list clusters.po… [warn]",
	)
	if len(kv.Pairs) != 8 {
		t.Errorf("%d lines, want 8", len(kv.Pairs))
	}
	if got := saidBy(kv); got != want {
		t.Errorf("the page says\n%s\n\nwant\n%s", got, want)
	}
	widest := 0
	for _, p := range kv.Pairs {
		widest = max(widest, utf8.RuneCountInString(p.Key))
	}
	for _, p := range kv.Pairs {
		if n := widest + 2 + utf8.RuneCountInString(p.Value); n > 80 {
			t.Errorf("%s takes %d columns, want at most 80", p.Key, n)
		}
	}
}

// A cluster is never fine here and wrong on its page, or the other way round.
func TestTheOverviewOfOneClusterStandsAsItsRowInTheList(t *testing.T) {
	for name, c := range map[string]map[string]any{
		"healthy":      aCluster("app-db", "prod", lastBackedUp(hour)),
		"no primary":   aCluster("app-db", "prod", lastBackedUp(hour), noPrimary),
		"one node":     aCluster("app-db", "prod", lastBackedUp(hour), onOneNode),
		"no backup":    aCluster("app-db", "prod", noBackup),
		"never backed": aCluster("app-db", "prod"),
		"a plugin":     aCluster("app-db", "prod", archivedByPlugin),
		"being set up": aCluster("app-db", "prod", lastBackedUp(time.Minute), createdAgo(time.Minute), noPrimary),
		"everything":   inTrouble("app-db", "prod"),
	} {
		apiServer{clusters: []map[string]any{c}}.serve(t)
		values := map[string]any{"namespace": []string{"prod"}}
		row := listIn(t, values).Declared(0, 2)
		if got := glance(t, values).Pairs[0].Status; got != row {
			t.Errorf("%s: the overview is %q and the row of the list %q", name, got, row)
		}
	}
}

func TestTheOverviewOfANamespaceThatIsRefusedIsNotOk(t *testing.T) {
	servesPerNamespace(t, map[string]any{"alpha": backupItems(aCluster("app-db", "alpha", lastBackedUp(4*hour)))},
		map[string]string{"beta": forbiddenClusters("beta"), "gamma": forbiddenClusters("gamma")}, "")
	for _, tc := range []struct {
		namespaces []string
		want       string
	}{
		{[]string{"alpha", "beta"}, lines(
			"status: warn — 1 of 2 namespaces could not be read: beta [warn]",
			"clusters: 1 [plain]",
			"last backup: 4h ago [plain]",
			"namespaces: beta could not be read — not allowed to list clusters.postg… [warn]",
		)},
		{[]string{"alpha", "beta", "gamma"}, lines(
			"status: warn — 2 of 3 namespaces could not be read: beta, gamma [warn]",
			"clusters: 1 [plain]",
			"last backup: 4h ago [plain]",
			"namespaces: 2 of 3 namespaces could not be read: beta, gamma [warn]",
		)},
		{[]string{"beta", "empty"}, lines(
			"status: warn — 1 of 2 namespaces could not be read: beta [warn]",
			"clusters: no CloudNativePG clusters in namespace empty — `rta cnpg list --all-namespaces` reads every namespace [plain]",
			"namespaces: beta could not be read — not allowed to list clusters.postg… [warn]",
		)},
		{[]string{"beta", "gamma"}, lines(
			"status: fail — 2 of 2 namespaces could not be read: beta, gamma [fail]",
			"namespaces: 2 of 2 namespaces could not be read: beta, gamma [fail]",
		)},
	} {
		values := map[string]any{"namespace": tc.namespaces}
		kv := glance(t, values)
		if got := saidBy(kv); got != tc.want {
			t.Errorf("%v: the page says\n%s\n\nwant\n%s", tc.namespaces, got, tc.want)
		}
		list := listIn(t, values)
		if len(kv.Warnings) != 1 || len(list.Warnings) != 1 || kv.Warnings[0].Message != list.Warnings[0].Message {
			t.Errorf("%v: warnings = %+v, want what the list says: %+v", tc.namespaces, kv.Warnings, list.Warnings)
		}
		if hint := kv.Warnings[0].Hint; !strings.Contains(hint, "cnpg list") {
			t.Errorf("%v: hint = %q, want it to say where the reason of each is", tc.namespaces, hint)
		}
		// There may be no other namespace: said of those there are, it is true of none.
		for _, hint := range []string{kv.Warnings[0].Hint, list.Warnings[0].Hint} {
			if !strings.Contains(hint, "any other namespace is complete") {
				t.Errorf("%v: hint = %q claims namespaces nobody read", tc.namespaces, hint)
			}
		}
	}
	if kv := glance(t, map[string]any{"namespace": []string{"beta", "gamma"}}); len(kv.Numbers) != 0 {
		t.Errorf("numbers = %v of namespaces nobody could read", kv.Numbers)
	}
}

// What ends the list ends the overview, with the same error.
func TestTheOverviewIsRefusedAsTheListIs(t *testing.T) {
	for name, stderr := range map[string]string{
		"no operator":             `error: the server doesn't have a resource type "clusters"`,
		"a namespace refused":     forbiddenClusters("prod"),
		"a cluster out of reach":  unreachableErr,
		"a credential turned off": apiUnauthorized,
	} {
		servesPerNamespace(t, nil, map[string]string{"prod": stderr}, "")
		asked := req(map[string]any{"namespace": []string{"prod"}})
		_, listErr := runList(context.Background(), asked)
		v, err := runOverview(context.Background(), asked)
		if got, want := asViewError(t, err), asViewError(t, listErr); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: the overview is refused with %+v, want the list's %+v", name, got, want)
		}
		if v != nil {
			t.Errorf("%s: a page beside the refusal: %+v", name, v)
		}
	}
}

// The overview costs what the list does for the same scope, in either form.
func TestTheOverviewMakesTheCallsOfTheListAndNoOther(t *testing.T) {
	server := apiServer{
		clusters: []map[string]any{
			aCluster("app-db", "prod", archivedIn("s3-store", "")), aCluster("jobs-db", "prod", archivedIn("s3-store", "")),
			aCluster("classic", "prod"), aCluster("classic", "staging", noPrimary), aCluster("vendor", "staging", archivedByPlugin),
		},
		stores: []map[string]any{aStore("s3-store", "prod", map[string]any{"app-db": aWindow(days, 2*hour, 0)})},
	}
	for name, tc := range map[string]struct {
		values map[string]any
		calls  int
	}{
		"one namespace":                  {map[string]any{"namespace": []string{"staging"}}, 1},
		"one with backups of the plugin": {map[string]any{"namespace": []string{"prod"}}, 2},
		"several namespaces":             {map[string]any{"namespace": []string{"prod", "staging"}}, 3},
		"every namespace":                {map[string]any{"all-namespaces": true}, 2},
		"one cluster":                    {map[string]any{"namespace": []string{"prod"}, "cluster": []string{"app-db"}}, 2},
		"clusters without the plugin":    {map[string]any{"namespace": []string{"prod"}, "cluster": []string{"classic", "gone"}}, 1},
	} {
		calls := server.serve(t)
		listIn(t, tc.values)
		want := calls()
		if len(want) != tc.calls {
			t.Errorf("%s: the list makes %d calls, want %d: %q", name, len(want), tc.calls, want)
		}
		for _, detail := range []bool{false, true} {
			calls := server.serve(t)
			if _, err := runOverview(t.Context(), req(tc.values).With(map[string]any{"detail": detail})); err != nil {
				t.Fatal(err)
			}
			if got := calls(); !slices.Equal(got, want) {
				t.Errorf("%s, detail %v: the overview calls %q, want the list's %q", name, detail, got, want)
			}
		}
	}
}

func TestTheOverviewHasItsFiguresAsNumbers(t *testing.T) {
	apiServer{clusters: []map[string]any{
		aCluster("app-db", "prod", lastBackedUp(4*hour), noPrimary, onOneNode),
		aCluster("billing-db", "prod", lastBackedUp(3*hour), withStatus(map[string]any{"readyInstances": 3})),
		aCluster("cache-db", "prod", noBackup, shortOfOne),
	}}.serve(t)
	kv := glance(t, map[string]any{"namespace": []string{"prod"}})
	age := kv.Numbers["oldest_backup_age_seconds"]
	if want := (4 * hour).Seconds(); age < want || age > want+60 {
		t.Errorf("oldest_backup_age_seconds = %v, want about %v", age, want)
	}
	delete(kv.Numbers, "oldest_backup_age_seconds")
	// The instance one cluster has beyond its spec does not stand in for the one another lacks.
	want := map[string]float64{"clusters": 3, "clusters_not_healthy": 2, "instances": 6, "instances_ready": 5,
		"findings_fail": 1, "findings_warn": 3}
	if !reflect.DeepEqual(kv.Numbers, want) {
		t.Errorf("numbers = %v, want %v", kv.Numbers, want)
	}
	for key, want := range map[string]string{"clusters": "clusters_not_healthy", "instances": "instances_ready",
		"last backup": "oldest_backup_age_seconds"} {
		if got := figureOf(kv, key); got != want {
			t.Errorf("the figure of %s is %q, want %q", key, got, want)
		}
	}

	apiServer{clusters: []map[string]any{aCluster("cache-db", "prod", noBackup)}}.serve(t)
	kv = glance(t, map[string]any{"namespace": []string{"prod"}})
	if age, ok := kv.Numbers["oldest_backup_age_seconds"]; ok {
		t.Errorf("the age of a backup nobody took is %v", age)
	}
}

// The page adds the clusters that are not ok to the lines, and nothing else: the rows of
// the list, the worst first, each with the name and the namespace a key on it asks for.
// What was refused or is nowhere has neither, and is in the lines alone.
func TestThePageOfTheOverviewHasTheRowsOfTheClustersThatNeedALook(t *testing.T) {
	servesPerNamespace(t, map[string]any{"alpha": backupItems(
		aCluster("app-db", "alpha", lastBackedUp(hour)), aCluster("bare-db", "alpha", noBackup),
		aCluster("new-db", "alpha", lastBackedUp(time.Minute), createdAgo(time.Minute), noPrimary), aCluster("down-db", "alpha", lastBackedUp(hour), noPrimary),
	)}, map[string]string{"beta": forbiddenClusters("beta")}, "")
	values := map[string]any{"namespace": []string{"alpha", "beta"},
		"cluster": []string{"app-db", "bare-db", "new-db", "down-db", "gone"}}
	v, err := runOverview(t.Context(), req(values).With(map[string]any{"detail": true}).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections)
	if len(page.Items) != 2 {
		t.Fatalf("%d sections, want the lines and the clusters", len(page.Items))
	}
	if got, want := saidBy(page.Items[0].View.(view.KeyValue)), saidBy(glance(t, values)); got != want {
		t.Errorf("the page opens with\n%s\n\nwant the lines of the tile\n%s", got, want)
	}

	tbl, list := page.Items[1].View.(view.Table), listIn(t, values)
	if got, want := columnNames(tbl), columnNames(list); !slices.Equal(got, want) {
		t.Errorf("columns = %q, want the list's %q", got, want)
	}
	if got, want := clusterNames(tbl), []string{"alpha/down-db", "alpha/bare-db", "alpha/new-db"}; !slices.Equal(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	if tbl.Total != 3 {
		t.Errorf("total = %d, want 3", tbl.Total)
	}
	for i, name := range []string{"down-db", "bare-db", "new-db"} {
		if want := clusterRow(t, list, "alpha/"+name); !slices.Equal(tbl.Rows[i], want) {
			t.Errorf("row %d = %q, want the list's %q", i, tbl.Rows[i], want)
		}
	}

	c := capabilityOf(t, "cnpg.overview")
	if len(c.Actions) != 2 {
		t.Fatalf("actions = %+v, want the list's two", c.Actions)
	}
	for i, a := range capabilityOf(t, "cnpg.list").Actions {
		a.Section = page.Items[1].ID
		if !reflect.DeepEqual(c.Actions[i], a) {
			t.Errorf("action = %+v, want the list's on the rows of the page: %+v", c.Actions[i], a)
		}
	}
}

func TestThePageOfAHealthyFleetHasNoClustersToLookAt(t *testing.T) {
	apiServer{clusters: []map[string]any{aCluster("app-db", "prod", lastBackedUp(hour))}}.serve(t)
	v, err := runOverview(t.Context(), req(map[string]any{"namespace": []string{"prod"}, "detail": true}))
	if err != nil {
		t.Fatal(err)
	}
	if page := v.(view.Sections); len(page.Items) != 1 {
		t.Errorf("%d sections, want the lines alone: %+v", len(page.Items), page.Items)
	}
}

// The scope is the list's, input by input, so that a fence and a tile that hold for one
// hold for the other; and it runs unasked no more than its siblings do.
func TestTheOverviewIsDeclaredAsTheListIs(t *testing.T) {
	overview, list := capabilityOf(t, "cnpg.overview"), capabilityOf(t, "cnpg.list")
	bare := func(c plugin.Capability) []plugin.Field {
		inputs := slices.Clone(c.Inputs)
		for i := range inputs {
			if inputs[i].Suggest == nil && inputs[i].Name != "all-namespaces" {
				t.Errorf("%s: %s completes nothing", c.ID, inputs[i].Name)
			}
			inputs[i].Suggest = nil
		}
		return inputs
	}
	if got, want := bare(overview), bare(list); !reflect.DeepEqual(got, want) {
		t.Errorf("inputs = %+v, want the list's %+v", got, want)
	}
	if overview.Safety != plugin.Read || !overview.Idempotent || !overview.NoPreview || overview.NeedsGrant || !overview.Detailed {
		t.Errorf("declared as %+v, want a read with a page of its own, repeatable, without a grant and never unasked", overview)
	}
}
