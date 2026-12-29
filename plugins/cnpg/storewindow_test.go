package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// late is a read of an ObjectStore that is answered, and after longer than the pages
// wait for it in these tests.
const late = "late"

// apiServer is a kubectl that holds Clusters and ObjectStores and answers a get of
// either as the API server does: a list in one namespace or in all of them, one
// object by its name, and a NotFound for a name it does not hold.
type apiServer struct {
	clusters, stores []map[string]any
	// storesFail is what a read of an ObjectStore says before it exits 1, or late.
	storesFail string
}

// serve puts it in front of the plugin and returns the calls it was asked, sorted.
func (a apiServer) serve(t *testing.T) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	for kind, docs := range map[string][]map[string]any{"clusters": a.clusters, "objectstores": a.stores} {
		lists := map[string][]map[string]any{"all": docs}
		for _, doc := range docs {
			meta := doc["metadata"].(map[string]any)
			ns, name := meta["namespace"].(string), meta["name"].(string)
			lists[ns] = append(lists[ns], doc)
			writeFile(t, filepath.Join(dir, kind+"."+ns+"."+name), mustJSON(t, doc))
		}
		for scope, items := range lists {
			writeFile(t, filepath.Join(dir, kind+"."+scope), mustJSON(t, map[string]any{"items": items}))
		}
	}
	failing := ":"
	switch a.storesFail {
	case "":
	case late:
		failing = "sleep 1"
	default:
		writeFile(t, filepath.Join(dir, "refusal"), a.storesFail)
		failing = "cat " + dir + "/refusal >&2; exit 1"
	}
	fakeKubectl(t, `if [ "$1" = config ]; then echo '{}'; exit 0; fi
echo "$*" >> `+dir+`/calls
file=`+dir+`/${2%%.*}
ns=own
for a in "$@"; do
  case "$a" in
    --namespace=*) ns="${a#--namespace=}" ;;
    --all-namespaces) ns=all ;;
  esac
done
case "$2" in objectstores.*) `+failing+` ;; esac
if [ "$3" = -o ]; then
  if [ -f $file.$ns ]; then cat $file.$ns; else echo '{"items":[]}'; fi
elif [ -f $file.$ns.$3 ]; then cat $file.$ns.$3
else echo "Error from server (NotFound): $2 \"$3\" not found" >&2; exit 1
fi
`)
	return func() []string {
		raw, _ := os.ReadFile(filepath.Join(dir, "calls"))
		out := strings.Split(strings.TrimSpace(string(raw)), "\n")
		slices.Sort(out)
		return out
	}
}

// storeReads is the calls that asked for an ObjectStore.
func storeReads(calls []string) []string {
	return slices.DeleteFunc(slices.Clone(calls), func(call string) bool { return !strings.HasPrefix(call, "get "+objectStoreCRD) })
}

// archivedIn is a cluster archived by the barman-cloud plugin in the ObjectStore
// named store, under a server name when one is stated.
func archivedIn(store, server string) func(map[string]any) {
	return func(c map[string]any) {
		archivedByPlugin(c)
		parameters := map[string]any{"barmanObjectName": store}
		if server != "" {
			parameters["serverName"] = server
		}
		c["spec"].(map[string]any)["plugins"].([]any)[0].(map[string]any)["parameters"] = parameters
	}
}

func createdAgo(d time.Duration) func(map[string]any) {
	return func(c map[string]any) { c["metadata"].(map[string]any)["creationTimestamp"] = rfc3339Ago(d) }
}

// aStore is an ObjectStore with a destination, an endpoint and credentials that no
// page here may show, reporting the windows given for each server.
func aStore(name, namespace string, windows map[string]any) map[string]any {
	store := anObjectStore()
	store["metadata"] = map[string]any{"name": name, "namespace": namespace}
	store["status"] = map[string]any{"serverRecoveryWindow": windows}
	return store
}

func aWindow(first, success, failure time.Duration) map[string]any {
	out := map[string]any{}
	for key, d := range map[string]time.Duration{
		"firstRecoverabilityPoint": first, "lastSuccessfulBackupTime": success, "lastFailedBackupTime": failure} {
		if d > 0 {
			out[key] = rfc3339Ago(d)
		}
	}
	return out
}

func listIn(t *testing.T, values map[string]any) view.Table {
	t.Helper()
	v, err := runList(context.Background(), req(values).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Table)
}

// rowOf is the Status and the Backup of the row of one cluster.
func rowOf(t *testing.T, tbl view.Table, namespace, name string) (status, backup string) {
	t.Helper()
	for i, row := range tbl.Rows {
		if row[0] == namespace && row[1] == name {
			return cellOf(t, tbl, i, "Status"), cellOf(t, tbl, i, "Backup")
		}
	}
	t.Fatalf("no row for %s/%s in %v", namespace, name, tbl.Rows)
	return "", ""
}

// pageOf is the status page of prod/app-db: its Backup line, and its row about the
// backups when it has one.
func pageOf(t *testing.T) (page view.Sections, line view.Pair, finding string) {
	t.Helper()
	v, err := runStatus(context.Background(),
		req(map[string]any{"cluster": "app-db", "namespace": "prod"}).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	page = v.(view.Sections)
	for _, p := range page.Items[0].View.(view.KeyValue).Pairs {
		if p.Key == "Backup" {
			line = p
		}
	}
	for _, s := range page.Items {
		if s.Title != "Needs attention" {
			continue
		}
		for _, row := range s.View.(view.Table).Rows {
			if row[0] == "backup" {
				finding = row[1] + " " + row[2]
			}
		}
	}
	return page, line, finding
}

// nothingOfTheStore fails if a page says where the store is or how it is reached.
func nothingOfTheStore(t *testing.T, v view.View) {
	t.Helper()
	for _, private := range []string{"bucket", "minio", "hunter2", "object-creds", "region-config", "ca-bundle"} {
		if page := flatten(v); strings.Contains(page, private) {
			t.Errorf("the page says %q of the ObjectStore:\n%s", private, page)
		}
	}
}

const (
	hour = time.Hour
	days = 24 * time.Hour
)

// What the ObjectStore records of a plugin's backups is judged as the Cluster's own
// record of the in-tree ones is, on the list and on the page of the cluster alike.
func TestThePluginsBackupsAreJudgedByTheWindowOfTheObjectStore(t *testing.T) {
	const pointers = "; `rta cnpg backup list --cluster app-db --namespace prod` lists the Backup objects, which are " +
		"the ground truth, and `rta cnpg backup show --cluster app-db --namespace prod` shows where they go"
	other := aWindow(90*days, 5*time.Minute, 0)
	snapshots := func(c map[string]any) {
		c["spec"].(map[string]any)["backup"] = map[string]any{"volumeSnapshot": map[string]any{}}
	}
	condition := func(kind, message string) func(map[string]any) {
		return withStatus(map[string]any{"conditions": []any{
			map[string]any{"type": kind, "status": "False", "message": message}}})
	}
	for _, tc := range []struct {
		name                         string
		cluster                      []func(map[string]any)
		windows                      map[string]any
		status, backup, line, detail string
	}{
		{"a success", nil, map[string]any{"app-db": aWindow(30*days, 2*hour, 0), "another": other},
			"ok", "2h ago", "last succeeded 2h ago; a restore reaches back to ", ""},
		{"a failure before the last success", nil, map[string]any{"app-db": aWindow(30*days, 2*hour, 5*hour)},
			"ok", "2h ago", "last succeeded 2h ago; ", ""},
		{"a failure after the last success", nil, map[string]any{"app-db": aWindow(60*days, 32*days, hour), "another": other},
			"warn — backup", "failing", "last succeeded 32d ago; ",
			"warn the most recent attempt failed 1h ago — the last success is 32d old"},
		{"the reason of a failure is the condition's, said once",
			[]func(map[string]any){condition("LastBackupSucceeded", "exit status 4")},
			map[string]any{"app-db": aWindow(60*days, 32*days, hour)},
			"warn — backup", "failing", "last succeeded 32d ago; ",
			"warn the most recent attempt failed 1h ago — the last success is 32d old; exit status 4"},
		// The plugin writes its failure in the ObjectStore, and one that never got as
		// far as the plugin is only in the Cluster.
		{"a failure only the operator recorded",
			[]func(map[string]any){withStatus(map[string]any{"lastFailedBackup": rfc3339Ago(hour)})},
			map[string]any{"app-db": aWindow(60*days, 32*days, 0)},
			"warn — backup", "failing", "last succeeded 32d ago; ", "warn the most recent attempt failed 1h ago — "},
		{"no window for the server", nil, map[string]any{"another": other},
			"warn — backup", "never", "none recorded in the ObjectStore s3-store for the server app-db" + pointers,
			"warn configured, but no backup has ever succeeded"},
		{"no status at all", nil, nil,
			"warn — backup", "never", "none recorded in the ObjectStore s3-store for the server app-db" + pointers,
			"warn configured, but no backup has ever succeeded"},
		// The plugin writes a window for a server it has looked for and found no backup of.
		{"a window with nothing in it", nil, map[string]any{"app-db": map[string]any{}},
			"warn — backup", "never", "none recorded in the ObjectStore s3-store for the server app-db; ",
			"warn configured, but no backup has ever succeeded"},
		{"every attempt failed", nil, map[string]any{"app-db": aWindow(0, 0, hour)},
			"warn — backup", "never", "none recorded in the ObjectStore s3-store for the server app-db; ",
			"warn configured, but no backup has ever succeeded — the last attempt failed 1h ago"},
		{"nothing yet, of a cluster being set up", []func(map[string]any){createdAgo(5 * time.Minute)}, nil,
			"ok", "none yet", "none recorded in the ObjectStore s3-store for the server app-db; ",
			"info there is none yet — the cluster was created 5m ago"},
		{"nothing yet, of a cluster that has had the time", []func(map[string]any){createdAgo(settingUpFor + time.Minute)}, nil,
			"warn — backup", "never", "none recorded", "warn configured, but no backup has ever succeeded"},
		{"a failure, of a cluster being set up", []func(map[string]any){createdAgo(5 * time.Minute)},
			map[string]any{"app-db": aWindow(0, 0, time.Minute)},
			"warn — backup", "never", "none recorded", "warn configured, but no backup has ever succeeded — the last attempt failed 1m ago"},
		{"a server name of its own", []func(map[string]any){archivedIn("s3-store", "app-db-v2")},
			map[string]any{"app-db": other, "app-db-v2": aWindow(30*days, 3*hour, 0)},
			"ok", "3h ago", "last succeeded 3h ago; ", ""},
		{"archiving that fails is first", []func(map[string]any){condition("ContinuousArchiving", "exit status 1")},
			map[string]any{"app-db": aWindow(30*days, 2*hour, 0)},
			"warn — WAL archiving", "failing", "last succeeded 2h ago; ", ""},
		// What the in-tree mechanism recorded before the cluster moved to the plugin is
		// of another store, and is no backup of the arrangement there is now.
		{"a success an older arrangement left", []func(map[string]any){withStatus(map[string]any{
			"lastSuccessfulBackup":             rfc3339Ago(18 * days),
			"lastSuccessfulBackupByMethod":     map[string]any{"barmanObjectStore": rfc3339Ago(18 * days)},
			"firstRecoverabilityPoint":         rfc3339Ago(80 * days),
			"firstRecoverabilityPointByMethod": map[string]any{"barmanObjectStore": rfc3339Ago(80 * days)},
		})}, nil,
			"warn — backup", "never", "none recorded in the ObjectStore s3-store for the server app-db; ",
			"warn configured, but no backup has ever succeeded"},
		{"volume snapshots beside the plugin, which the Cluster does record", []func(map[string]any){snapshots,
			withStatus(map[string]any{"lastSuccessfulBackupByMethod": map[string]any{"volumeSnapshot": rfc3339Ago(2 * hour)}})},
			nil, "ok", "2h ago", "last succeeded 2h ago by volumeSnapshot; ", ""},
		{"a plugin older than the spelling of its field", nil, map[string]any{"app-db": map[string]any{
			"firstRecoverabilityPoint": rfc3339Ago(30 * days), "lastSuccussfulBackupTime": rfc3339Ago(2 * hour)}},
			"ok", "2h ago", "last succeeded 2h ago; a restore reaches back to ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := aCluster("app-db", "prod", append([]func(map[string]any){archivedIn("s3-store", "")}, tc.cluster...)...)
			server := apiServer{clusters: []map[string]any{c}, stores: []map[string]any{aStore("s3-store", "prod", tc.windows)}}

			calls := server.serve(t)
			list := listIn(t, map[string]any{"namespace": []string{"prod"}})
			if status, backup := rowOf(t, list, "prod", "app-db"); status != tc.status || backup != tc.backup {
				t.Errorf("row = %q, Backup %q; want %q, Backup %q", status, backup, tc.status, tc.backup)
			}
			nothingOfTheStore(t, list)
			noSecretReads(t, calls())

			calls = server.serve(t)
			page, line, finding := pageOf(t)
			if !strings.HasPrefix(line.Value, tc.line) {
				t.Errorf("Backup line = %q, want it to begin %q", line.Value, tc.line)
			}
			if !strings.HasSuffix(line.Value, pointers) {
				t.Errorf("Backup line = %q, want it to end with the calls that list the Backup objects", line.Value)
			}
			if !strings.HasPrefix(finding, tc.detail) || (finding == "") != (tc.detail == "") {
				t.Errorf("finding = %q, want %q", finding, tc.detail)
			}
			if strings.Contains(flatten(page), "cannot say") || strings.Contains(flatten(page), "not recorded") {
				t.Errorf("the page still says it cannot tell:\n%s", flatten(page))
			}
			nothingOfTheStore(t, page)
			want := []string{"get " + clusterCRD + " app-db -o json --request-timeout=15s --namespace=prod",
				"get " + objectStoreCRD + " s3-store -o json --request-timeout=15s --namespace=prod"}
			if got := calls(); !slices.Equal(got, want) {
				t.Errorf("the page made the calls %q, want %q", got, want)
			}
		})
	}
}

// How far back a restore reaches is on the Backup line, in the words of the page that
// shows the window, and the age is the figure a program reads.
func TestTheBackupLineOfAPluginSaysHowFarBackARestoreReaches(t *testing.T) {
	c := aCluster("app-db", "prod", archivedIn("s3-store", ""),
		withStatus(map[string]any{"firstRecoverabilityPoint": rfc3339Ago(400 * days)}))
	apiServer{clusters: []map[string]any{c}, stores: []map[string]any{
		aStore("s3-store", "prod", map[string]any{"app-db": aWindow(30*days, 2*hour, 0)})}}.serve(t)
	page, line, _ := pageOf(t)
	if want := "a restore reaches back to " + stamp(rfc3339Ago(30*days)) + "; "; !strings.Contains(line.Value, want) {
		t.Errorf("Backup line = %q, want %q in it", line.Value, want)
	}
	if line.Figure != backupFigure {
		t.Errorf("the figure of the line is %q, want %q", line.Figure, backupFigure)
	}
	overview := page.Items[0].View.(view.KeyValue)
	if got := overview.Numbers[backupFigure]; got < 7195 || got > 7260 {
		t.Errorf("%s = %v, want the two hours of the last success", backupFigure, got)
	}
	// The row is the Cluster's own record, here of an arrangement the cluster has left.
	for _, p := range overview.Pairs {
		if p.Key == "Recoverable from" {
			t.Errorf("the page also says %q of a store the cluster no longer uses", p.Value)
		}
	}
}

// Without the ObjectStore both pages say what the Cluster says, and the page of the
// cluster says why it could not be read. None of these is a failure of either page:
// a credential that may read clusters and nothing else keeps the whole of both.
func TestAnObjectStoreThatCannotBeReadLeavesThePagesAsTheyWere(t *testing.T) {
	saved := besideTimeout
	t.Cleanup(func() { besideTimeout = saved })
	for _, tc := range []struct{ name, fails, why string }{
		{"the type is not registered", `error: the server doesn't have a resource type "objectstores"`,
			"this cluster has no " + objectStoreCRD + " resource type"},
		{"refused", `Error from server (Forbidden): objectstores.barmancloud.cnpg.io "s3-store" is forbidden: User "u" cannot get ` +
			`resource "objectstores" in API group "barmancloud.cnpg.io" in the namespace "prod"`,
			"not allowed to get " + objectStoreCRD + " in namespace prod"},
		{"the credential is refused", "error: You must be logged in to the server (Unauthorized)", "this cluster does not know who you are"},
		{"unreachable", unreachableErr, "Unable to connect to the server"},
		{"no answer in time", late, "kubectl did not answer within 200ms"},
		{"not there", "", `objectstores.barmancloud.cnpg.io "s3-store" not found`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := apiServer{storesFail: tc.fails, clusters: []map[string]any{
				aCluster("app-db", "prod", archivedIn("s3-store", "")),
				aCluster("in-tree", "prod", withStatus(map[string]any{"lastSuccessfulBackup": rfc3339Ago(hour)}))}}
			besideTimeout = saved
			if tc.fails == late {
				besideTimeout = 200 * time.Millisecond
				server.stores = []map[string]any{aStore("s3-store", "prod", map[string]any{"app-db": aWindow(days, 2*hour, 0)})}
			}
			calls := server.serve(t)
			list := listIn(t, map[string]any{"namespace": []string{"prod"}})
			if status, backup := rowOf(t, list, "prod", "app-db"); status != "ok" || backup != "not recorded" {
				t.Errorf("row = %q, Backup %q; want what the Cluster alone says", status, backup)
			}
			if status, backup := rowOf(t, list, "prod", "in-tree"); status != "ok" || backup != "1h ago" {
				t.Errorf("the row of a cluster the plugin does not archive = %q, Backup %q", status, backup)
			}
			if len(list.Warnings) > 0 || list.Total != 2 {
				t.Errorf("warnings = %v and total = %d, want the whole list", list.Warnings, list.Total)
			}
			if got := storeReads(calls()); len(got) != 1 {
				t.Errorf("the ObjectStores were asked for %d times, want once: %q", len(got), got)
			}

			server.serve(t)
			_, line, finding := pageOf(t)
			for _, want := range []string{"not recorded — the Cluster resource keeps no record",
				"the ObjectStore s3-store, which records them, was not read: ", tc.why, "`rta cnpg backup list --cluster app-db --namespace prod`"} {
				if !strings.Contains(line.Value, want) {
					t.Errorf("Backup line = %q, want %q in it", line.Value, want)
				}
			}
			if !strings.HasPrefix(finding, "info the Cluster resource cannot say") {
				t.Errorf("finding = %q, want the note that nothing here can say", finding)
			}
		})
	}
}

// A success the Cluster records of another mechanism is still told where the
// ObjectStore was not read, beside why it was not.
func TestTheReasonIsSaidBesideASuccessOfAnotherMechanismToo(t *testing.T) {
	apiServer{clusters: []map[string]any{aCluster("app-db", "prod", archivedIn("s3-store", ""), withStatus(map[string]any{
		"lastSuccessfulBackupByMethod": map[string]any{"volumeSnapshot": rfc3339Ago(2 * hour)}}))}}.serve(t)
	_, line, _ := pageOf(t)
	for _, want := range []string{"last succeeded 2h ago by volumeSnapshot", "are not recorded in the Cluster resource",
		"the ObjectStore s3-store, which records them, was not read: "} {
		if !strings.Contains(line.Value, want) {
			t.Errorf("Backup line = %q, want %q in it", line.Value, want)
		}
	}
}

// Clusters that share an ObjectStore are each found by the name they file their
// backups under, and a store of the same name in another namespace is another store.
func TestClustersThatShareAnObjectStoreAreEachReadByTheirServer(t *testing.T) {
	calls := apiServer{
		clusters: []map[string]any{
			aCluster("orders", "shop", archivedIn("s3-store", "")),
			aCluster("stock", "shop", archivedIn("s3-store", "stock-v2")),
			aCluster("returns", "shop", archivedIn("s3-store", "")),
			aCluster("orders", "billing", archivedIn("s3-store", "")),
			aCluster("classic", "billing", withStatus(map[string]any{"lastSuccessfulBackup": rfc3339Ago(hour)})),
			// An in-tree cluster is told `never` from its first minute, as it always was.
			aCluster("new", "billing", createdAgo(5*time.Minute)),
		},
		stores: []map[string]any{
			aStore("s3-store", "shop", map[string]any{"orders": aWindow(days, 2*hour, 0), "stock-v2": aWindow(9*days, 3*days, hour)}),
			aStore("s3-store", "billing", map[string]any{"orders": aWindow(days, 7*hour, 0)}),
		},
	}.serve(t)
	list := listIn(t, map[string]any{"all-namespaces": true})
	for _, want := range [][4]string{
		{"shop", "orders", "ok", "2h ago"},
		{"shop", "stock", "warn — backup", "failing"},
		{"shop", "returns", "warn — backup", "never"},
		{"billing", "orders", "ok", "7h ago"},
		{"billing", "classic", "ok", "1h ago"},
		{"billing", "new", "warn — backup", "never"},
	} {
		if status, backup := rowOf(t, list, want[0], want[1]); status != want[2] || backup != want[3] {
			t.Errorf("%s/%s = %q, Backup %q; want %q, Backup %q", want[0], want[1], status, backup, want[2], want[3])
		}
	}
	want := []string{"get " + clusterCRD + " -o json --request-timeout=15s --all-namespaces",
		"get " + objectStoreCRD + " -o json --request-timeout=15s --all-namespaces"}
	if got := calls(); !slices.Equal(got, want) {
		t.Errorf("calls = %q, want one for the clusters and one for the stores", got)
	}
}

// The ObjectStores cost one call in each namespace that holds a cluster naming one,
// and nothing anywhere else.
func TestTheListAsksForObjectStoresOnlyWhereAClusterNamesOne(t *testing.T) {
	another := func(c map[string]any) {
		archivedIn("s3-store", "")(c)
		c["spec"].(map[string]any)["plugins"].([]any)[0].(map[string]any)["name"] = "backup.example.org"
	}
	server := apiServer{
		clusters: []map[string]any{
			aCluster("app-db", "prod", archivedIn("s3-store", "")),
			aCluster("jobs-db", "prod", archivedIn("s3-store", "")),
			aCluster("classic", "prod"),
			aCluster("classic", "staging"),
			aCluster("vendor", "staging", another),
			aCluster("unnamed", "staging", archivedByPlugin),
		},
		stores: []map[string]any{aStore("s3-store", "prod", map[string]any{"app-db": aWindow(days, 2*hour, 0)})},
	}
	for _, tc := range []struct {
		name   string
		values map[string]any
		want   []string
	}{
		{"two namespaces, one of them with such a cluster", map[string]any{"namespace": []string{"prod", "staging"}}, []string{"prod"}},
		{"none in the namespaces read", map[string]any{"namespace": []string{"staging", "empty"}}, nil},
		{"none among the clusters named", map[string]any{"namespace": []string{"prod"}, "cluster": []string{"classic", "gone"}}, nil},
		{"one of the clusters named", map[string]any{"namespace": []string{"prod"}, "cluster": []string{"app-db", "gone"}}, []string{"prod"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := server.serve(t)
			listIn(t, tc.values)
			want := make([]string, len(tc.want))
			for i, ns := range tc.want {
				want[i] = fmt.Sprintf("get %s -o json --request-timeout=15s --namespace=%s", objectStoreCRD, ns)
			}
			if got := storeReads(calls()); !slices.Equal(got, want) {
				t.Errorf("the ObjectStores were asked for with %q, want %q", got, want)
			}
		})
	}

	server.serve(t)
	list := listIn(t, map[string]any{"namespace": []string{"prod", "staging"}})
	for _, want := range [][3]string{{"prod", "app-db", "2h ago"}, {"staging", "vendor", "not recorded"}, {"staging", "unnamed", "not recorded"}} {
		if _, backup := rowOf(t, list, want[0], want[1]); backup != want[2] {
			t.Errorf("%s/%s: Backup = %q, want %q", want[0], want[1], backup, want[2])
		}
	}
}

// Another plugin's page is what it was: its parameter is its own word, and no
// ObjectStore is asked for.
func TestTheStatusPageOfAnotherPluginAsksForNoObjectStore(t *testing.T) {
	c := aCluster("app-db", "prod", archivedIn("s3-store", ""))
	c["spec"].(map[string]any)["plugins"].([]any)[0].(map[string]any)["name"] = "backup.example.org"
	calls := apiServer{clusters: []map[string]any{c}}.serve(t)
	_, line, finding := pageOf(t)
	if got := calls(); len(got) != 1 {
		t.Errorf("calls = %q, want the Cluster alone", got)
	}
	if !strings.HasPrefix(line.Value, "not recorded — ") || strings.Contains(line.Value, "s3-store") ||
		!strings.HasPrefix(finding, "info the Cluster resource cannot say") {
		t.Errorf("line = %q, finding = %q", line.Value, finding)
	}
}

// The page of the arrangement shows the last success of a plugin older than the
// spelling of its field too.
func TestTheRecoveryWindowOfAnOlderPluginShowsItsLastSuccess(t *testing.T) {
	success := rfc3339Ago(2 * hour)
	apiServer{clusters: []map[string]any{aCluster("app-db", "prod", archivedIn("s3-store", ""))},
		stores: []map[string]any{aStore("s3-store", "prod", map[string]any{"app-db": map[string]any{"lastSuccussfulBackupTime": success}})}}.serve(t)
	v, err := showOf(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	window, _ := sectionOf(t, v, "recovery")
	if got := flatten(window); !strings.Contains(got, stamp(success)) {
		t.Errorf("the recovery window = %q, want the success of %s in it", got, stamp(success))
	}
}

// The status page asks kubectl for no store whose name kubectl would read as a flag,
// and is the page of a store that could not be read.
func TestTheStatusPageAsksForNoStoreNamedAsAFlag(t *testing.T) {
	calls := apiServer{clusters: []map[string]any{
		aCluster("app-db", "prod", archivedIn("--server=https://elsewhere.example.org", ""))}}.serve(t)
	_, line, _ := pageOf(t)
	if got := storeReads(calls()); len(got) != 0 {
		t.Errorf("kubectl was asked %q", got)
	}
	if !strings.Contains(line.Value, "is not a usable ObjectStore name") {
		t.Errorf("Backup line = %q, want why the store was not read", line.Value)
	}
}
