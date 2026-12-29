// Command rta-plugin-cnpg reads the state of CloudNativePG PostgreSQL
// clusters: which ones exist, and everything one of them will tell you about
// its own health, replication, backups and storage.
//
// Build it and put it on your $PATH as `rta-plugin-cnpg`:
//
//	cd plugins/cnpg && go build -o ~/.local/bin/rta-plugin-cnpg .
//
// It needs `kubectl` and nothing else — no address to configure, no
// credential to state. Whatever cluster kubectl can already reach, this can
// read, through the same kubeconfig, contexts and exec credential plugins the
// operator already keeps working.
//
// # Why this exists next to `kubectl cnpg`
//
// CloudNativePG ships its own kubectl plugin and its `status` is excellent.
// It also does considerably more than read one custom resource — it reaches
// into pods — and that is the part that stops working behind proxies people
// put in front of clusters, where a plain API read goes through untouched.
// This asks for custom resources and derives the same answers from them, so it
// works wherever `kubectl get` works. Where both work, use theirs: it knows things
// only an exec into the pod can know.
//
// # What it deliberately does not do
//
// No switchover, no promotion, no restart, no destroy. Every one of those is
// an operation on a production database that can take it down, and this
// plugin holds the line plugins/kube holds against `kubectl`'s mutating half:
// a read-first fast path is a different thing from a control plane, and the
// tool that already does it well is one command away.
//
// # The one thing it writes
//
// This list once ended "no backup trigger", and said every capability here
// was Safety: Read. `cnpg.backup.request` ends that, so the reasoning is
// written out rather than quietly dropped.
//
// A backup is the one member of that list whose failure mode is not an
// outage. Switchover, promotion, restart and destroy can all take a database
// away; a backup costs I/O and object-store space. More to the point, it is
// the one that **chooses nothing**: a Backup object carries a cluster
// reference and no destination, so where the bytes go is whatever that
// cluster's own configuration already said. Every gate elsewhere in rta
// exists because a caller could name a place — `net.probe` and `cert.expiry`
// were closed for exactly that — and here there is no place to name.
//
// It is still gated. Safety: Write means an agent is refused every call until
// a person issues a grant, which names the cluster and expires on its own. The
// blanket claim that used to stand here — "an agent granted this can change
// nothing" — was a simpler sentence than the boundary's actual answer, and the
// actual answer is the one that holds: nothing reaches an agent that a person
// did not grant.
//
// # Reading several namespaces
//
// cnpg.overview, cnpg.list, cnpg.backup.list and cnpg.storage take a list of
// namespaces and a list of clusters, and read each namespace with a call of its
// own (see namespaces.go). That is how a tile on a connection fenced to several of
// them names those:
//
//	dashboard:
//	  tiles:
//	    - id: cnpg.overview
//	      profile: staging
//	      with: {namespace: [shop-web, shop-billing]}
package main

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/view"
)

func main() { sdk.Serve(Plugin()) }

// connFields is the connection half of every capability's inputs.
//
// `context` is Local for the reason plugins/kube states at length and which
// is worth restating because it is the security property of this plugin:
// **choosing which cluster a call reaches is choosing a destination, and a
// remote caller may never choose a destination.** A kubeconfig is a list of
// every cluster this machine can reach with a working identity attached to
// each; an agent free to pass `--context` would not be reading "the cluster
// the operator is working in" but any of them, production included. So config
// fills it, a person at a terminal passes it, and MCP cannot.
//
// `namespace` is not Local, and the difference is the point: a namespace is a
// record inside a cluster somebody has already chosen.
func connFields() []plugin.Field {
	return []plugin.Field{
		{Name: "context", Type: plugin.String, Config: "context", Local: true,
			Help:    "kubeconfig context to use — the current one when omitted",
			Suggest: suggestContexts},
	}
}

// clusterField is the cluster a capability works on: a flag rather than a
// positional, so a profile can carry it (`set: {cluster: shop-prod}`) and the
// day-to-day call is `rta cnpg status` with nothing typed. Config is refused
// on a positional — args fill positionals left to right, so a config-filled
// first argument would change what a typed one means — and kubectl draws the
// same line: the scope is a flag, the record is the argument.
//
// Required for a capability that works on one cluster, so a call with neither a
// flag nor a configured value is refused before it reaches the cluster, naming
// both ways to supply one; optional for a read that is a filter, where leaving
// it out means every cluster in the connection.
//
// **An empty value is a value, and it lifts a pin.** plugin.Resolve lets any
// value the caller gave win over the profile and the config, an empty string
// included, so `cluster: ""` against a profile that pins `shop-prod` reads
// every cluster (or, where it is Required, is refused as missing) rather than
// shop-prod. That is how a pinned default is overridden for one call, and the
// help says so; whether a caller may do it is the host's to decide, and a test
// holds this declaration to the behaviour it describes.
func clusterField(help string, required bool) plugin.Field {
	return plugin.Field{Name: "cluster", Short: "c", Type: plugin.String, Required: required, Config: "cluster",
		Help: help + "; empty lifts one a profile or the config pins", Live: true, Suggest: suggestClusters}
}

// clustersField is clusterField for a read that is a filter: the clusters to
// keep, none meaning every cluster of the namespaces read.
//
// A list, with the name, the letter and the config key the single value had, so
// the key a profile fences it by is the same one. A list is the shape a
// connection fenced to several clusters can be handed: the host holds each
// element to the fence, and the handler reads the list it is given. A bare
// string is still one name, and an empty list lifts a pin as an empty string
// did: plugin.Resolve lets any value the caller gave win, an empty one
// included, and a test holds the help to that.
//
// Completed a name at a time, on a press of the key: Live, because the Suggest
// reads the cluster, and the host hands it the name being typed, takes out of the
// answer the clusters the box already lists and holds the rest to the fence
// (suggestClusters says what it reads of the namespaces beside it).
func clustersField(help string) plugin.Field {
	return plugin.Field{Name: "cluster", Short: "c", Type: plugin.StringSlice, Config: "cluster",
		Help: help + "; empty lifts the ones a profile or the config pins",
		Live: true, Suggest: suggestClusters}
}

// namespacesField is the namespace input of a read that takes several, each
// read with a call of its own (namespaces.go). cap adds the single-valued
// nsFields to every capability that does not declare its own.
//
// Completed a name at a time, on a press of the key, like the clusters beside it
// (clustersField) and for the same reason.
func namespacesField() plugin.Field {
	return plugin.Field{Name: "namespace", Short: "n", Type: plugin.StringSlice, Config: "namespace",
		Help: "namespaces to look in, each read on its own — the context's own when omitted",
		Live: true, Suggest: suggestNamespaces}
}

// listsBelongInTheCall is the sentence the reads that take lists carry for
// whoever would write one in the configuration.
//
// `namespace` and `cluster` are one config key for every capability that
// declares them, and the capabilities that act on one cluster declare them as
// text: a list under `plugins: cnpg:` or a profile's `set:` is read by the
// listings and refused (core.input.type) by cnpg.status, cnpg.backup.show and
// cnpg.backup.request, and `rta config check` does not see it. So a list is
// written where only the listings read it, and the key keeps a single name.
const listsBelongInTheCall = "A list is written in the call, a tile's `with:` or a profile's `only:` fence; " +
	"`namespace` and `cluster` under `plugins: cnpg:` or a profile's `set:` hold one name, since " +
	"cnpg.status, cnpg.backup.show and cnpg.backup.request share the keys and take them as text."

// allNamespacesField is the wide form of a read that takes a namespace: the
// same read over every namespace in the connection, in place of the one it
// would have made.
//
// One declaration for every capability that has it, so the name, the letter
// and the refusal of a namespace given beside it (selectionOf) are one thing
// and not three that drifted. Declared by the reads and by no write: a call
// that changes something names the one record it changes, and a switch that
// widened it would be a grant covering every namespace the kubeconfig reaches.
//
// No Config key, deliberately. A namespace is a place somebody sets once and
// keeps; "every namespace" is the answer to a question asked now, and a
// default of it in a file nobody is watching would widen every read made
// through that file without anybody having typed the word.
//
// Widens says the host what this switch does to the input beside it: it reads
// past it. A profile that fences `namespace` to the one or two an operator
// named (`only:`) is held to that by the host for every value of the input,
// and the host cannot read a handler to learn that this switch undoes it, so a
// switch that is not declared is a hole in a boundary the operator believes is
// closed. Declared, a call that sets it while the input is fenced is refused
// before anything is dialled.
func allNamespacesField() plugin.Field {
	return plugin.Field{Name: "all-namespaces", Short: "A", Type: plugin.Bool,
		Widens: "namespace", Help: "every namespace instead of one"}
}

func nsFields() []plugin.Field {
	return []plugin.Field{
		// Live, because the Suggest contacts the cluster: that read must be
		// something a completion press asked for, never something typing
		// caused. plugins/kube pins the same rule on its own namespace field.
		{Name: "namespace", Short: "n", Type: plugin.String, Config: "namespace",
			Help: "namespace to look in — the context's own when omitted",
			Live: true, Suggest: suggestNamespaces},
	}
}

// leading puts the Namespace column ahead of cols when the read covered more
// than one namespace (every one, or several named), and leaves them alone
// otherwise.
//
// A column that says what is already said is noise, and in one namespace the
// namespace is the question that was asked. Across all of them a row without
// its namespace is a name that may mean two things: two clusters called
// app-db in two namespaces are two databases, and a listing that does not say
// which is which is a listing nobody can act on. So the scope leads, only
// when it is a variable, in every wide read the same way.
//
// Not where a key on the row acts in the row's namespace, which it reads in that
// column and nowhere else: there it is in every read (runList, runBackupList).
func (s selection) leading(cols ...view.Column) []view.Column {
	if !s.wide() {
		return cols
	}
	return append([]view.Column{{Name: "Namespace"}}, cols...)
}

// problemCol is the column that names the row's own object in a table of clusters or
// of problems: a cluster, a backup or a volume. It names the row, unless the table has
// a row for a namespace that could not be read: that one has no object, and holds
// nothing there. The namespace then names them all, as the column they lead with, since
// "— fail" over a reason does not say what failed.
func problemCol[T any](name string, unread []outcome[T]) view.Column {
	if len(unread) > 0 {
		return view.Column{Name: name}
	}
	return view.Column{Name: name, Role: view.RoleTitle}
}

// lead is leading for a row, of text or of cells that carry their values: the
// namespace ahead of cells, in the wide read.
func lead[T any](s selection, namespace T, cells ...T) []T {
	if !s.wide() {
		return cells
	}
	return append([]T{namespace}, cells...)
}

// cap assembles a capability's inputs in the order a person reads them, and
// sets NoPreview on all of them: each reaches off the box, so none belongs on
// a dashboard that refreshes on a timer without somebody having said so.
//
// The scope leads, in the order plugins/kube lays it out: the cluster, the
// namespace it is in, and the switch that reads past that namespace. A form is
// filled from the top, and a switch that widens a box reads as an answer to it
// only when it is below it. Declared by the capability or by the helpers that
// give it these, they arrive in whatever order those were written in, with the
// cluster and the limit between the switch and the box it widens; so they are
// ranked here, once, and everything else keeps the order it was declared in.
//
// The namespace is the one input a capability may declare itself, as the reads
// that take a list of them do (namespacesField); one that does not gets the
// single value.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	inputs := append(append(own, c.Inputs...), connFields()...)
	if !slices.ContainsFunc(inputs, func(f plugin.Field) bool { return f.Name == "namespace" }) {
		inputs = append(inputs, nsFields()...)
	}
	slices.SortStableFunc(inputs, func(a, b plugin.Field) int { return inputRank(a.Name) - inputRank(b.Name) })
	c.Inputs = inputs
	c.NoPreview = true
	return c
}

// inputRank is where an input stands among a capability's: the scope first, the
// capability's own inputs after it, and the connection last.
func inputRank(name string) int {
	switch name {
	case "cluster":
		return 0
	case "namespace":
		return 1
	case "all-namespaces":
		return 2
	case "context":
		return 4
	}
	return 3
}

// version is what this build claims to be, stamped by whatever built it:
// `-X main.version=`, which is the Makefile's flag and GoReleaser's own
// default. A build nobody stamped says "dev" rather than claiming a release
// number that was never cut — an index entry carries this verbatim, and a
// version is a fact about a release, not about the source it came from.
var version = "dev"

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "cnpg",
		Summary: "Read the state of CloudNativePG PostgreSQL clusters",
		Version: version,
		Renamed: map[string]string{"backup.method": "backup.request.method", "backup.target": "backup.request.target",
			"backup.online": "backup.request.online"},
		// Everything this plugin does is a kubectl call, and kubectl cannot
		// make one without the kubeconfig. Declaring it is a request, not a
		// grant: rta denies credential locations to every plugin by default,
		// and `rta plugin access add cnpg` is where an operator decides — against
		// this artifact's digest, so a rebuild asks again.
		Needs: []plugin.Need{plugin.NeedKubeconfig},
		Runs:  []plugin.Program{{Name: "kubectl"}},
		Capabilities: []plugin.Capability{
			cap(plugin.Capability{
				ID: "cnpg.list", Title: "Postgres clusters", Summary: "Every CloudNativePG cluster, and whether it is healthy",
				Keywords: []string{"postgres", "postgresql", "operator", "databases"},
				Examples: []plugin.Example{
					{Title: "every cluster in every namespace", Inputs: map[string]any{"all-namespaces": true}},
					{Title: "the clusters of one namespace", Inputs: map[string]any{"namespace": "production"}},
					{Title: "the clusters of several namespaces", Inputs: map[string]any{"namespace": []string{"production", "staging"}}},
					{Title: "two clusters, wherever they are in those", Inputs: map[string]any{
						"namespace": []string{"production", "staging"}, "cluster": []string{"app-db", "billing-db"}}},
				},
				Safety: plugin.Read, Idempotent: true,
				Description: "One `kubectl get clusters.postgresql.cnpg.io -o json` for each namespace " +
					"read, one row per cluster. Status is ok, `being set up` for one " +
					"in its first 15 minutes, or warn or fail with the worst " +
					"finding cnpg.status lists under Needs attention and how many " +
					"more there are (`warn — backup, 2 more`), so a cluster " +
					"short of its own spec, whose WAL archiving fails, with no backup, a " +
					"certificate late to be renewed or no primary is not ok whatever its phase " +
					"says. Backup is the age of the last success, or `none` when nothing " +
					"is set up to take one, `never` when one is and none has, and `failing` when WAL " +
					"archiving fails or the last attempt failed since. For the barman-cloud plugin, " +
					"whose backups the Cluster does not record, it is read from the ObjectStore: one " +
					"more get in each namespace with such a cluster, and `none yet` in the first 15 " +
					"minutes. The right to list `objectstores.barmancloud.cnpg.io` is optional: without " +
					"it, as for another plugin, Backup is `not recorded`. Ready is " +
					"ready/desired instances; Phase is the operator's own, or `healthy`. " +
					"`namespace` is a list of at most 30, each " +
					"read with one call of its own, so a Role per namespace is enough; none reads the context's own " +
					"namespace, `all-namespaces` reads every one in one call, and an empty answer " +
					"says which it read. `cluster` is a list of at most 30 keeping the clusters " +
					"it names: one is asked of the API server, several are filtered from the " +
					"namespace's whole list, which a credential limited to clusters by name " +
					"(RBAC `resourceNames`) is refused. A name found nowhere is a row saying so, " +
					"and a profile that fences it (`only: cluster:`) lists those it names " +
					"and no other. A namespace that cannot be read is a row and a warning beside " +
					"the others. " + listsBelongInTheCall + " No pods, exec or logs.",
				Agent: "One row per cluster, with its namespace: Status (ok, `being set up`, warn or fail with the worst " +
					"cnpg.status lists, so failing WAL archiving, no backup, a certificate late to be renewed or a cluster " +
					"short of its instances is not ok), Backup (age of the last success; none, none yet, never, failing, or " +
					"not recorded where a plugin's record was not read), Ready, Primary and Phase. " +
					"`namespace` is an array of at most 30, one call each; none reads the context's own " +
					"namespace and `all-namespaces` reads every one. `cluster` is an array of at most 30 that " +
					"keeps those named, several filtered from the namespace's whole list; a name found nowhere " +
					"or a namespace not read is a row saying so. Custom resources only: no pods, exec or logs.",
				Inputs: []plugin.Field{
					clustersField("only these clusters — every cluster of the namespaces when omitted"),
					namespacesField(),
					allNamespacesField(),
				},
				Actions: listKeys(""),
				Run:     runList,
			}),
			overviewCapability(),
			cap(plugin.Capability{
				ID: "cnpg.status", Title: "Postgres cluster", Summary: "One cluster in depth: instances, replication, backups, storage",
				Keywords: []string{"primary", "replicas", "failover", "switchover", "lag", "wal"},
				Examples: []plugin.Example{
					{Title: "one cluster in depth", Inputs: map[string]any{"cluster": "app-db", "namespace": "production"}},
				},
				Safety: plugin.Read, Idempotent: true,
				Description: "Everything the Cluster resource reports about itself, laid out as " +
					"the questions somebody opens it to ask. The first line, `status`, is ok, or " +
					"warn or fail with the first of what is under Needs attention, or `being set up` for a cluster " +
					"in its first 15 minutes. Instances are listed primary first, " +
					"with the role taken from the cluster's own currentPrimary rather than each " +
					"instance's self-report, which disagrees with it during a failover. " +
					"A switchover in flight is derived: targetPrimary moves before " +
					"currentPrimary, so the two differing is a promotion happening now. " +
					"Every instance on one node is reported: the CRD's own " +
					"documentation calls that the absence of high availability. Conditions are " +
					"shown only when not satisfied. The last successful backup is an " +
					"age, and one that is not configured is told from one " +
					"configured and failing, which the resource spells identically. The resource " +
					"records no backup a plugin takes, so for the barman-cloud plugin one more get " +
					"reads the ObjectStore the cluster names, and the row adds how far back a restore " +
					"reaches. The right to get `objectstores.barmancloud.cnpg.io` is optional: where " +
					"it cannot be read the row says why, and that, as for another plugin, this cannot " +
					"tell. `cnpg.backup.list` lists the backups and `cnpg.backup.show` where they go. The " +
					"primary's tenure is derived (a young primary on an old cluster is the " +
					"trace of a failover). A certificate the operator renews warns once that " +
					"renewal is overdue (it is due 7 days before the expiry), and one named in " +
					"`spec.certificates` 30 days ahead. The replication posture, resource " +
					"bounds and superuser-access switch are read from the spec. The resource holds no replication positions or lag, and this " +
					"reads no pod. For a cluster with replicas one row says where they are read: " +
					"the pg plugin's replication page, which lists every standby's sent, write, " +
					"flush and replay LSN and lag from the primary, through a profile's `kube:` " +
					"forward to the read-write service `<cluster>-rw`, as a role in pg_monitor.",
				Agent: "One cluster as its Cluster resource reports it: `status` (ok, `being set up`, warn, fail), phase, instances (primary " +
					"first, by the cluster's own currentPrimary), a switchover in flight, instances sharing a " +
					"node, unmet conditions only, the last successful backup as an age (not configured, failing " +
					"and not known are told apart; cnpg.backup.list and cnpg.backup.show read more), " +
					"WAL archiving, certificates renewed late, " +
					"replication posture, resource bounds and superuser access. Replication positions (LSN) and lag " +
					"are not in it: the PostgreSQL plugin's replication capability lists " +
					"every standby's from the primary, over a profile's kube: forward to " +
					"<cluster>-rw. Custom resources only: no pods, exec or logs.",
				Inputs: []plugin.Field{clusterField("the cluster to read", true)},
				// The page has no line of that name, which leaves the cluster to the one it was
				// asked for: its Cluster line is the namespace and the name together, and no input
				// takes the two in one.
				Actions: []plugin.Action{{Key: "B", Label: "back up", Target: "cnpg.backup.request", Source: plugin.ActionSelf,
					Confirm: true, Seed: map[string]string{"cluster": "Cluster name"}}},
				Run: runStatus,
			}),
			backupListCapability(),
			backupShowCapability(),
			backupRequestCapability(),
			storageCapability(),
		},
	}
}

// clusterReading is the clusters a call is about, read once for cnpg.list, which draws
// them, and for cnpg.overview, which counts them: a cluster the one holds and the other
// does not would be a fleet that is fine on one page and not on the next.
type clusterReading struct {
	reading[clusterList]
	// asked is the scope as the call gave it, and names the clusters it keeps, none
	// meaning every one.
	asked selection
	names []string
}

func readClusters(ctx context.Context, req plugin.Request) (clusterReading, *view.Error) {
	s, names, verr := listingOf(req)
	if verr != nil {
		return clusterReading{}, verr
	}
	// One name is asked of the API server and not filtered here, as storage does
	// for a volume's label: the cluster a call is not about is not read to be
	// thrown away, and a profile that fences `cluster` to one name lists it and
	// no other. Without it a connection fenced to one cluster answered with every
	// cluster of the namespace, names the fence was written to keep out.
	//
	// **Several names are the exception, and the namespace's list is read whole
	// and filtered below.** A field selector holds one `metadata.name`, so there
	// is no single request that asks for two. Asking once for each would be a
	// call per name in every namespace, which is the multiplication the cap on
	// the namespaces exists to bound; so the clusters are read as the list they
	// are, a handful of objects, and the ones not named are dropped here. The
	// price falls on a credential allowed particular clusters by name (RBAC
	// resourceNames): it can read each by name and is refused the list, and with
	// several names it reads none. Naming one at a time reads them.
	var extra []string
	if len(names) == 1 {
		extra = []string{"--field-selector", "metadata.name=" + names[0]}
	}
	r, verr := settle(s, readEach(ctx, s.scopes(), func(ctx context.Context, scope selection) (clusterList, *view.Error) {
		return fetch[clusterList](ctx, scope, clusterCRD, "", extra...)
	}))
	if verr != nil {
		return clusterReading{}, verr
	}
	if len(names) > 1 {
		for i := range r.outcomes {
			items := &r.outcomes[i].got.Items
			*items = slices.DeleteFunc(*items, func(c cluster) bool { return !slices.Contains(names, c.Metadata.Name) })
		}
	}
	readWindows(ctx, r.outcomes)
	return clusterReading{reading: r, asked: s, names: names}, nil
}

// clusters is every cluster the call is about, in the order they were read.
func (r clusterReading) clusters() []cluster {
	var out []cluster
	for _, o := range r.outcomes {
		if o.err == nil {
			out = append(out, o.got.Items...)
		}
	}
	return out
}

// missing is the clusters the call names and that are nowhere it looked.
//
// Only for a list: one name that is not there is the sentence of an empty answer
// (emptyClusters). And only for what was read: a name not found in the namespaces that
// answered may be in one that did not.
func (r clusterReading) missing() []string {
	if len(r.names) < 2 || !r.answered() {
		return nil
	}
	found := map[string]bool{}
	for _, c := range r.clusters() {
		found[c.Metadata.Name] = true
	}
	return slices.DeleteFunc(slices.Clone(r.names), func(name string) bool { return found[name] })
}

// listTable is a table of clusters with no row yet, for listRow to fill. unread is
// the namespaces it will have a row for because they could not be read.
func listTable(unread []outcome[clusterList]) view.Table {
	// What a narrow tile keeps is decided by the order of these columns and by
	// Priority (the host's glance rules, glance.go in rta): the one the row is read
	// by always stays, the plain ones go from the last to the first, and the one
	// that grades itself goes last. So the namespace and the name lead, the verdict
	// is next, and what explains the verdict follows it. Primary and Phase say what
	// the verdict already does and are given up first; the phase is the prose the
	// host would otherwise let take the slack, at the cost of the Status when the
	// names are long.
	//
	// The namespace is a column in every read, where the plugin's other listings
	// have it only over several (leading): it is half of what a row is, and the page
	// a row opens is asked for by the two cells.
	return view.Table{Columns: []view.Column{
		{Name: "Namespace"},
		problemCol("Cluster", unread),
		{Name: "Status", Kind: view.KindStatus},
		{Name: "Backup"},
		{Name: "Ready"},
		{Name: "Primary", Priority: 1},
		{Name: "Phase", Priority: 2},
	}}
}

// listRow is the row of c under the columns of listTable.
func listRow(c cluster) []view.Cell {
	// The grade goes with the words: a cluster being set up does not lead with one.
	verdict := c.verdict(func(f finding) string { return f.what })
	return []view.Cell{view.Plain(c.Metadata.Namespace), view.Plain(c.Metadata.Name), view.Status(verdict.Value, verdict.Status),
		view.Plain(c.backupCell()), view.Plain(c.ready()), view.Plain(c.Status.CurrentPrimary),
		view.Plain(shortPhase(c.Status.Phase))}
}

// listKeys is the keys on a row of listTable, in the section given or on the whole
// page: enter opens the page the row is the summary of. A backup is asked for where the
// Backup column says there is none or that the last is old, and asks first: each one is a
// full copy.
func listKeys(section string) []plugin.Action {
	of := map[string]string{"cluster": "Cluster", "namespace": "Namespace"}
	return []plugin.Action{
		{Key: "enter", Label: "show", Target: "cnpg.status", Source: plugin.ActionRow, Bare: true, Seed: of, Section: section},
		{Key: "B", Label: "back up", Target: "cnpg.backup.request", Source: plugin.ActionRow, Confirm: true, Seed: of, Section: section},
	}
}

func runList(ctx context.Context, req plugin.Request) (view.View, error) {
	r, verr := readClusters(ctx, req)
	if verr != nil {
		return nil, verr
	}
	t := listTable(r.unread)
	// A namespace that could not be read, and a named cluster found nowhere,
	// are rows of their own where they would have been: the phase is the prose
	// column, and the warning under the table carries the same words to a tile
	// too narrow to keep it.
	for _, o := range r.outcomes {
		if o.err != nil {
			t.Rows = append(t.Rows, []string{o.scope.namespace, "", "fail — not read", "", "", "", o.reason()})
			continue
		}
		for _, c := range o.got.Items {
			t.Add(listRow(c)...)
		}
	}
	for _, name := range r.missing() {
		t.Rows = append(t.Rows, []string{r.read.nowhere(), name, "warn — not found", "", "", "", "not found in " + r.read.where()})
	}
	// The clusters there are, and not the rows that say what could not be read or
	// was not found: those are not clusters, and a total that counted them would
	// be a count of clusters that is wrong by exactly the failures.
	t.Total = len(r.clusters())
	if len(t.Rows) == 0 {
		t.Empty = emptyClusters(r.names, r.read)
	}
	t.Warnings = r.warnings()
	return t, nil
}

// emptyClusters is the sentence an empty listing carries (view.Table.Empty). It
// says where it looked, and what that was: a call that names no namespace reads
// the context's own and not the whole cluster, and an empty answer that did not
// say so read as "there are none" to somebody whose clusters live in another
// namespace. Unless the read already covered them all, it names the call that
// does.
func emptyClusters(names []string, s selection) string {
	body := "no CloudNativePG clusters in " + s.where()
	if len(names) > 0 {
		quoted := make([]string, len(names))
		for i, name := range names {
			quoted[i] = strconv.Quote(name)
		}
		body = "no CloudNativePG cluster called " + strings.Join(quoted, ", ") + " in " + s.where()
	}
	if !s.allNamespace {
		body += " — " + s.caller().listEverywhere() + " reads every namespace"
	}
	return body
}

func runStatus(ctx context.Context, req plugin.Request) (view.View, error) {
	s, verr := selectionOf(req)
	if verr != nil {
		return nil, verr
	}
	name := req.String("cluster")
	if verr := checkName("cluster", name); verr != nil {
		return nil, verr.WithInput("cluster")
	}
	var c cluster
	if verr := getJSON(ctx, s, name, &c); verr != nil {
		return nil, namedCluster(verr)
	}
	unread := readWindow(ctx, s, &c)
	return statusView(c, pointers{lag: lagPointer(req), backups: s.backupListOf(c), arrangement: s.backupShowOf(c),
		unread: unread}), nil
}

// lagPointer says where the positions and the lag this resource does not hold
// are read: the pg plugin's replication page, which connects to the server and
// reads them from the primary. Spelled for the surface that asked, a command at
// a terminal and the tool to an agent, and beside the profile the call came
// through when there was one, since a connection to the server is the
// profile's to make and the cnpg read is of the cluster around it.
//
// A pointer and not a read: this capability is a get of the custom resources that
// describe the cluster, and stays that. It is also a plugin that may not be
// installed, which is why this only names it.
func lagPointer(req plugin.Request) string {
	sf, call := req.Surface(), ""
	if profile := req.Profile(); profile != "" {
		call = "`" + sf.Call("pg.replication.status", plugin.Arg{Name: "profile", Value: profile}) + "`"
	} else {
		call = sf.CapabilityName("pg.replication.status")
	}
	return "not in the Cluster resource — " + call + " lists each standby's sent, write, flush and replay " +
		"position (LSN) and how far behind it is, read from the primary over a connection to " + readWriteService(req) +
		", which a profile's kube: forward reaches, as a role in pg_monitor"
}

// readWriteService names the Service that follows a cluster's primary, which is
// where every standby's position is read from. CloudNativePG names it
// <cluster>-rw, so with the cluster named the page can say the one thing to
// point a forward at; a call that named none says what it is.
func readWriteService(req plugin.Request) string {
	if name := strings.TrimSpace(req.String("cluster")); name != "" {
		return "the cluster's read-write service (" + name + "-rw)"
	}
	return "the cluster's read-write service"
}

// pointers are where a status page sends its reader for what the page does not
// read, for the reason lagPointer gives, and why it could not read what it does.
type pointers struct {
	// lag is where the replicas' positions and lag are read, shown only for a
	// cluster that has replicas.
	lag string
	// backups is the call that lists the Backup objects of this cluster, which
	// are the record of a backup the resource itself keeps none of.
	backups string
	// arrangement is the call that shows where this cluster's backups go and,
	// for a plugin, what the plugin's own resources say of them.
	arrangement string
	// unread is why the ObjectStore the cluster names could not be read, and empty
	// when it was, or when there is none to read (readWindow).
	unread string
}

// The figures a line of the page is the sentence of, by the names a program reads
// them under.
const (
	backupFigure = "backup_age_seconds"
	certFigure   = "certificate_left_seconds"
)

// numbers is the figures of the page, without the ones it did not read: a cluster
// whose backups are recorded somewhere else has no backup of no age.
func (c cluster) numbers() map[string]float64 {
	out := map[string]float64{
		"instances":       float64(c.desired()),
		"instances_ready": float64(c.Status.ReadyInstances),
	}
	if last, ever := c.lastSuccess(); ever {
		out[backupFigure] = time.Since(last.at).Round(time.Second).Seconds()
	}
	if certs, _ := c.certs(); len(certs) > 0 {
		out[certFigure] = time.Until(certs[0].expires).Round(time.Second).Seconds()
	}
	return out
}

// statusView lays one cluster out as what it is, what is wrong with it, and what its
// instances are doing.
//
// The section of what is wrong is absent when there is nothing in it, which is the
// same conditional-column doctrine the rest of rta follows one level up: a
// "Problems" heading with nothing under it trains people to skip the heading.
func statusView(c cluster, p pointers) view.View {
	overview := []view.Pair{
		{Key: "Cluster", Value: c.Metadata.Namespace + "/" + c.Metadata.Name},
		{Key: "Phase", Value: c.Status.Phase},
	}
	numbers := c.numbers()
	if c.Status.PhaseReason != "" {
		overview = append(overview, view.Pair{Key: "Reason", Value: c.Status.PhaseReason})
	}
	overview = append(overview,
		view.Pair{Key: "Instances", Value: c.ready() + " ready"},
		view.Pair{Key: "Primary", Value: primaryLine(c)},
	)
	// The major version answers "what am I actually running" one field
	// earlier than the image tag does; when the operator is too old to report
	// it, the image row carries what there is.
	if info := c.Status.PGDataImageInfo; info.MajorVersion > 0 {
		overview = append(overview, view.Pair{Key: "PostgreSQL",
			Value: strconv.Itoa(info.MajorVersion) + " — " +
				firstNonEmpty(info.Image, c.Status.Image, c.Spec.ImageName)})
	} else {
		overview = append(overview, view.Pair{
			Key: "Image", Value: firstNonEmpty(c.Status.Image, c.Spec.ImageName)})
	}
	overview = append(overview,
		view.Pair{Key: "Storage", Value: c.storageLine()},
	)
	if r := c.resourceLine(); r != "" {
		overview = append(overview, view.Pair{Key: "Resources", Value: r})
	}
	overview = append(overview,
		view.Pair{Key: "Replication", Value: c.replicationLine()},
	)
	if p.lag != "" && c.Spec.Instances > 1 {
		overview = append(overview, view.Pair{Key: "Lag and positions", Value: p.lag})
	}
	if e := c.Spec.EnableSuperuserAccess; e != nil {
		v := "disabled"
		if *e {
			v = "enabled"
		}
		overview = append(overview, view.Pair{Key: "Superuser access", Value: v})
	}
	overview = append(overview,
		view.Pair{Key: "Timeline", Value: strconv.Itoa(c.Status.TimelineID)},
		view.Pair{Key: "Backup", Value: backupLine(c, p), Figure: figureIn(numbers, backupFigure)},
	)
	// Beside the backup row, because it is the half that decides what a backup
	// is worth: a base backup recovers to the moment it was taken, and
	// everything after that comes from archived WAL.
	if line := c.archivingLine(); line != "" {
		overview = append(overview, view.Pair{Key: "WAL archiving", Value: line})
	}
	if certs, unparsed := c.certs(); len(certs)+len(unparsed) > 0 {
		var v string
		if len(certs) > 0 {
			first := certs[0]
			if time.Until(first.expires) <= 0 {
				v = first.secret + " expired " + age(first.expires) + " ago"
			} else {
				v = "soonest expires in " + until(first.expires) + " (" + first.secret + ")"
			}
			v += ", " + first.renewedBy()
		}
		if len(unparsed) > 0 {
			note := "expiry unreadable for " + strings.Join(unparsed, ", ")
			if v == "" {
				v = note + " — this cannot say whether they are near expiry"
			} else {
				v += " · " + note
			}
		}
		overview = append(overview, view.Pair{Key: "Certificates", Value: v, Figure: figureIn(numbers, certFigure)})
	}
	// The Backup row has said it already where it is of an ObjectStore.
	if from := c.recoverableFrom(); from != "" && c.window == nil {
		overview = append(overview, view.Pair{Key: "Recoverable from", Value: from})
	}

	// These lines are what the resource says, much of it in the operator's words or in
	// a name somebody chose, and none of them is graded: what is wrong is a finding,
	// and is graded where it is told, in the line the page opens with and in its row.
	for i := range overview {
		overview[i].Value, overview[i].Status = oneLine(overview[i].Value), view.GradePlain
	}
	verdict := c.verdict(func(f finding) string { return f.what + ": " + format.Clip(f.why, whyRoom) })

	instances := view.Table{Columns: []view.Column{
		{Name: "Instance"}, {Name: "Role"}, {Name: "State"}, {Name: "IP"}, {Name: "Timeline"},
	}}
	for _, r := range c.instances() {
		instances.Rows = append(instances.Rows,
			[]string{r.name, r.role, r.state, r.ip, strconv.Itoa(r.timeline)})
	}
	instances.Total = len(instances.Rows)

	sections := []view.Section{
		{Title: "Cluster", View: view.KeyValue{Pairs: append([]view.Pair{verdict}, overview...), Numbers: numbers}},
	}
	if problems := problemTable(c, p); len(problems.Rows) > 0 {
		sections = append(sections, view.Section{Title: "Needs attention", View: problems})
	}
	sections = append(sections, view.Section{Title: "Instances", View: instances})
	// Both settings sections come out of the read that already happened.
	// **This capability reads the Cluster, and one thing beside it**: the
	// ObjectStore that keeps the half of the record the Cluster lacks, without
	// which it cannot answer whether the cluster is backed up (storewindow.go).
	// Anything else that needs another resource (its volumes, its Backup objects,
	// its schedules) is its own capability rather than a round trip hidden inside
	// this one.
	if s := settingsTable(c, walSettings); len(s.Rows) > 0 {
		sections = append(sections, view.Section{
			Title: "Write-ahead log and recovery", View: s})
	}
	if s := settingsTable(c, serverSettings); len(s.Rows) > 0 {
		sections = append(sections, view.Section{Title: "Server settings", View: s})
	}
	return view.Sections{Items: sections}
}

// whyRoom is the room the line the page opens with gives the finding it names, whose
// row has the whole of it: the reason of a condition may be a thousand characters.
const whyRoom = 60

// figureIn is name where numbers has it, since a line may only name a figure its page
// holds.
func figureIn(numbers map[string]float64, name string) string {
	if _, ok := numbers[name]; !ok {
		return ""
	}
	return name
}

// settingsTable renders the parameters a cluster states from one of the
// curated lists, and says what it left to CloudNativePG.
//
// The unstated half is a row rather than an omission, because "max_connections
// is CloudNativePG's default" and "max_connections is 100" are different
// answers and only the first is one rta can stand behind — the CRD publishes
// no defaults, and somebody sizing a connection pool against a number this
// page made up would be sizing against nothing.
func settingsTable(c cluster, want []struct{ key, means string }) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Setting"}, {Name: "Value"}, {Name: "What it decides"},
	}}
	for _, row := range c.settings(want) {
		t.Rows = append(t.Rows, []string{row.key, row.value, row.means})
	}
	if len(t.Rows) == 0 {
		return t
	}
	if unstated := c.unstatedSettings(want); len(unstated) > 0 {
		t.Rows = append(t.Rows, []string{
			"not stated", strings.Join(unstated, ", "),
			"left at CloudNativePG's own defaults, which the resource does not publish",
		})
	}
	t.Total = len(t.Rows)
	return t
}

// healthyPhase is the sentence CloudNativePG gives a cluster with nothing to
// report, the one every row of a healthy fleet would otherwise spend its width
// on.
const healthyPhase = "Cluster in healthy state"

// shortPhase is the operator's phase, with the one sentence it says of a
// healthy cluster as the word it comes to. Every other phase is the operator's
// own words and the news, and is left as it wrote them.
func shortPhase(phase string) string {
	if phase == healthyPhase {
		return "healthy"
	}
	return oneLine(phase)
}

// problemTable is the findings as rows, and is empty on a healthy cluster.
func problemTable(c cluster, p pointers) view.Table {
	t := view.Table{Columns: []view.Column{
		// The end of a detail is what to make of it, and whose it is.
		{Name: "What"}, {Name: "Status", Kind: view.KindStatus}, {Name: "Detail", Whole: true},
	}}
	for _, f := range c.findings(p) {
		t.Rows = append(t.Rows, []string{f.what, string(f.grade), f.detail()})
	}
	t.Total = len(t.Rows)
	return t
}

func primaryLine(c cluster) string {
	if c.Status.CurrentPrimary == "" {
		if c.settingUp() {
			return "none yet"
		}
		return "none — the cluster has no primary right now"
	}
	if c.switchingOver() {
		return c.Status.CurrentPrimary + " → " + c.Status.TargetPrimary + " (switching over)"
	}
	line := c.Status.CurrentPrimary
	// The tenure is the failover trace: a cluster whose primary is hours old
	// on a resource that is months old changed primaries recently, and this
	// is the only line that says so.
	if tenure, ok := c.primaryFor(); ok {
		line += " — primary for " + tenure
	}
	return line
}

// backupLine is the Backup row of the overview, and it says what the record is
// a record of: "none recorded" is a statement about the resource, and for a
// cluster whose backups are taken by a plugin the resource was never going to
// hold them. The ObjectStore that does is named where it holds none, with the
// server it was asked about: a server name that is not the one the backups are
// filed under looks the same.
func backupLine(c cluster, p pointers) string {
	last, ever := c.lastSuccess()
	archiver := c.walArchiverPlugin()
	by := ""
	if last.method != "" {
		by = " by " + last.method
	}
	unread := ""
	if p.unread != "" {
		unread = "; the ObjectStore " + c.objectStoreName() + ", which records them, was not read: " + p.unread
	}
	switch {
	case ever && c.window != nil:
		line := "last succeeded " + age(last.at) + " ago" + by
		if from := stamp(c.recoverableFrom()); from != "" {
			line += "; a restore reaches back to " + from
		}
		return line + groundTruthPointer(p)
	case c.window != nil:
		return "none recorded in the ObjectStore " + c.objectStoreName() + " for the server " + c.archiveServerName() +
			groundTruthPointer(p)
	case ever && c.recordIsRead():
		return "last succeeded " + age(last.at) + " ago"
	case ever:
		// Recorded, and so a real success, but of the mechanisms the operator
		// runs itself: the plugin's own are not counted.
		return "last succeeded " + age(last.at) + " ago" + by + " — backups taken through the " +
			archiver + " plugin are not recorded in the Cluster resource" + unread
	case !c.recordIsRead():
		line := "not recorded — the Cluster resource keeps no record of backups taken through the " +
			archiver + " plugin" + unread
		if p.backups != "" {
			line += "; " + p.backups + " lists them"
			if p.arrangement != "" {
				line += ", and " + p.arrangement + " shows where they go"
			}
		}
		return line
	}
	return "none recorded"
}

// backupCell is the Backup column of the list: how long ago the last backup
// succeeded, or in a word why there is nothing to say of one. Not the reason in
// full, which the status page has, but enough to read beside the Status.
//
// Archiving that fails is first, over an age that would read as a clean record:
// a backup four days old is the recovery point of a cluster that archives, and
// of one that has stopped it is the last point there is. A cluster that archives
// through a plugin is read by the window of its ObjectStore, and without one is
// "not recorded" whatever the resource holds, because the record it keeps is of the
// mechanisms the operator runs itself and says nothing of the plugin's backups
// (recordIsRead).
func (c cluster) backupCell() string {
	if c.archivingFailing() {
		return "failing"
	}
	if word := c.backupWord(); word != "" {
		return word
	}
	success, _ := c.lastSuccess()
	return age(success.at) + " ago"
}

// backupWord is what there is to say of the backups themselves in place of the age of the
// last good one, and "" where that age is the answer. The archiving is not in it, which
// cnpg.overview says on a line of its own.
func (c cluster) backupWord() string {
	success, ever := c.lastSuccess()
	lastFail, failedOnce := c.lastFailure()
	switch {
	case !ever && !c.backupConfigured():
		return "none"
	case !c.recordIsRead():
		return "not recorded"
	case c.firstBackupToCome():
		return "none yet"
	case !ever:
		return "never"
	case failedOnce && lastFail.After(success.at):
		return "failing"
	}
	return ""
}

// groundTruthPointer is the clause that sends somebody to the Backup objects,
// which are where a cluster archived through a plugin keeps its record, and to
// the call that shows where those backups go. It is empty when the surface has
// no call to name.
func groundTruthPointer(p pointers) string {
	if p.backups == "" {
		return ""
	}
	out := "; " + p.backups + " lists the Backup objects, which are the ground truth"
	if p.arrangement != "" {
		out += ", and " + p.arrangement + " shows where they go"
	}
	return out
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

// joinClipped names a few and counts the rest, so a cluster with forty stuck
// PVCs produces a finding rather than a wall.
func joinClipped(names []string) string {
	const max = 3
	if len(names) <= max {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:max], ", ") + " and " + strconv.Itoa(len(names)-max) + " more"
}
