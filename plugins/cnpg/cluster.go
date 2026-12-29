package main

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// The slice of the CloudNativePG Cluster resource this reads.
//
// Every field below was taken from the published CRD schema
// (postgresql.cnpg.io_clusters.yaml, v1) rather than from memory.
//
// Deliberately partial. A Cluster's status has fifty fields, most of them
// operator bookkeeping — configmap resource versions, the operator's own
// binary hash, PVC name lists — and what is not decoded cannot be
// misinterpreted. What is here is what somebody looks at a database cluster
// to find out.

type clusterList struct {
	Items []cluster `json:"items"`
}

type cluster struct {
	Metadata struct {
		Name              string    `json:"name"`
		Namespace         string    `json:"namespace"`
		CreationTimestamp time.Time `json:"creationTimestamp"`
	} `json:"metadata"`
	Spec struct {
		Instances int    `json:"instances"`
		ImageName string `json:"imageName"`
		Storage   struct {
			Size string `json:"size"`
		} `json:"storage"`
		WalStorage struct {
			Size string `json:"size"`
		} `json:"walStorage"`
		// Decoded for the shape of what is set up: a cluster with no `backup`
		// stanza has nothing to back it up, which is a different finding from
		// one whose configured backups never succeed, and which mechanisms are
		// configured is the question a backup request has to answer before it
		// sends anything.
		//
		// Past the shape, only where the bytes go, under what server name and
		// for how long (clusterBackup says why that much and no more): the
		// object store's stanza holds that beside references to the secrets
		// holding its keys, and the references are not decoded.
		Backup *clusterBackup `json:"backup,omitempty"`
		// Plugins is the other way a cluster can be backed up, and reading it
		// is a correction rather than an addition.
		//
		// CloudNativePG is moving object-store backup out of `.spec.backup`
		// and into a WAL-archiver plugin — the CRD says so itself, in
		// `isWALArchiver`'s own description: "This cannot be enabled if the
		// `.spec.backup.barmanObjectStore` configuration is present." So the
		// two stanzas are alternatives, and treating the absence of the first
		// as "nothing backs this cluster up" told every cluster on the newer
		// arrangement that it had no backups, on the screen somebody opens to
		// check exactly that.
		Plugins []clusterPlugin `json:"plugins,omitempty"`

		Resources struct {
			Requests map[string]string `json:"requests"`
			Limits   map[string]string `json:"limits"`
		} `json:"resources"`
		// PostgreSQL.Parameters is the server configuration this cluster
		// states, and the reason to read it is that half of what an operator
		// wants to know about replication and recovery is a setting rather
		// than a status field.
		//
		// **A parameter that is absent is not a parameter that is off**: it
		// is at whatever CloudNativePG defaults it to, and the CRD does not
		// say what that is. So nothing here fills a blank with a number —
		// absent is reported as absent, which is the only honest reading and
		// the one that stays true across operator versions.
		PostgreSQL struct {
			Parameters map[string]string `json:"parameters"`
		} `json:"postgresql"`
		MinSyncReplicas int `json:"minSyncReplicas"`
		MaxSyncReplicas int `json:"maxSyncReplicas"`
		// A pointer because absent and false mean different things: the
		// operator's default has changed across CNPG versions, so an unset
		// field is "whatever this operator does", not "disabled" — and
		// printing a guess would be worse than printing nothing.
		EnableSuperuserAccess *bool `json:"enableSuperuserAccess,omitempty"`
		// Certificates names the Secrets a person supplies in place of the ones the
		// operator would generate, one by one: a cluster may bring the server's and
		// leave the clients' to the operator.
		Certificates struct {
			ServerCASecret       string `json:"serverCASecret,omitempty"`
			ServerTLSSecret      string `json:"serverTLSSecret,omitempty"`
			ClientCASecret       string `json:"clientCASecret,omitempty"`
			ReplicationTLSSecret string `json:"replicationTLSSecret,omitempty"`
		} `json:"certificates"`
		ReplicationSlots struct {
			HighAvailability struct {
				Enabled *bool `json:"enabled,omitempty"`
			} `json:"highAvailability"`
		} `json:"replicationSlots"`
	} `json:"spec"`
	Status struct {
		Phase       string `json:"phase"`
		PhaseReason string `json:"phaseReason"`

		Instances      int `json:"instances"`
		ReadyInstances int `json:"readyInstances"`

		CurrentPrimary string `json:"currentPrimary"`
		TargetPrimary  string `json:"targetPrimary"`
		// Set only while the primary is unhealthy, which makes its presence
		// the finding rather than its value.
		PrimaryFailingSince *time.Time `json:"currentPrimaryFailingSinceTimestamp,omitempty"`
		// When the current primary took the role — which is the answer to
		// "did this cluster fail over recently", the question a young value
		// raises on its own.
		CurrentPrimaryTimestamp string `json:"currentPrimaryTimestamp"`

		Image           string `json:"image"`
		PGDataImageInfo struct {
			Image        string `json:"image"`
			MajorVersion int    `json:"majorVersion"`
		} `json:"pgDataImageInfo"`
		TimelineID int `json:"timelineID"`

		// When each certificate the cluster uses expires, by the name of its
		// Secret, whoever renews it (clusterCert).
		Certificates struct {
			Expirations map[string]string `json:"expirations"`
		} `json:"certificates"`

		InstanceNames          []string                 `json:"instanceNames"`
		InstancesStatus        map[string][]string      `json:"instancesStatus"`
		InstancesReportedState map[string]instanceState `json:"instancesReportedState"`

		// **Every one of these five is the operator's record of its own
		// mechanisms and of nothing else.** The CRD says it of each — "Deprecated:
		// the field is not set for backup plugins" — the by-method maps included,
		// which is the half that is easy to miss: they replaced the single
		// timestamps for the in-tree methods and were never given the plugins to
		// carry. A cluster archived through a WAL-archiver plugin therefore leaves
		// all five empty however healthy its backups are, and an empty field read
		// as "no backup has ever succeeded" is a claim about a record that was
		// never going to hold the answer (recordIsRead).
		//
		// The last failure is the one the operator writes all the same, for a
		// Backup it handed to a plugin and that came back failed, so one that is
		// there is real whatever took the backup (lastFailure).
		LastSuccessfulBackup             string            `json:"lastSuccessfulBackup"`
		LastFailedBackup                 string            `json:"lastFailedBackup"`
		FirstRecoverabilityPoint         string            `json:"firstRecoverabilityPoint"`
		LastSuccessfulBackupByMethod     map[string]string `json:"lastSuccessfulBackupByMethod"`
		FirstRecoverabilityPointByMethod map[string]string `json:"firstRecoverabilityPointByMethod"`

		Conditions []condition `json:"conditions"`

		// PluginStatus is what each loaded plugin declared of itself to the
		// operator on its last reconcile. Decoded for one question, whether the
		// WAL-archiver plugin says it can take a backup (pluginDeclaresBackup).
		PluginStatus []clusterPluginStatus `json:"pluginStatus"`

		Topology struct {
			NodesUsed int `json:"nodesUsed"`
		} `json:"topology"`

		DanglingPVC []string `json:"danglingPVC"`
		UnusablePVC []string `json:"unusablePVC"`
		ResizingPVC []string `json:"resizingPVC"`
	} `json:"status"`

	// window is what the ObjectStore the cluster names reports of its backups, for
	// a cluster that archives through the barman-cloud plugin: another resource,
	// which cnpg.list and cnpg.status read beside this one (storewindow.go). It is
	// nil where there was none to read or it could not be read, and empty where it
	// was read and holds nothing for this cluster's server.
	window *recoveryWindow
}

// clusterBackup is `.spec.backup`: which mechanisms are set up, and for the
// object store where it goes, under what server name and for how long.
//
// **That much and no further, and the line is a rule rather than a gap.** The
// barmanObjectStore stanza holds that beside the endpoint's CA and references
// to the secrets holding its keys, and a struct without a field for them cannot
// grow a view that prints them — what is not decoded cannot be misinterpreted.
// The destination, the server name and the retention are what `cnpg.backup.show`
// is asked for and nothing else here has a question that needs more.
type clusterBackup struct {
	BarmanObjectStore *barmanStore `json:"barmanObjectStore,omitempty"`
	VolumeSnapshot    *struct{}    `json:"volumeSnapshot,omitempty"`
	RetentionPolicy   string       `json:"retentionPolicy,omitempty"`
}

// barmanStore is where an in-tree object store sends its bytes. The path is
// shown with whatever userinfo it carries stripped (plainURL), since a URL is
// a place somebody may have put a credential in.
type barmanStore struct {
	DestinationPath string `json:"destinationPath,omitempty"`
	ServerName      string `json:"serverName,omitempty"`
}

// clusterPlugin is one entry of `.spec.plugins`.
//
// `parameters` is a free-form string map a plugin defines for itself, and the
// only two keys read are the two the barman-cloud plugin documents: the
// ObjectStore its backups and WAL go to, and the server name they are filed
// under. A struct with those two fields drops every other key the plugin was
// given, which is the same rule clusterBackup holds for its own stanza — a
// plugin's parameters may be anything, credentials included, and what this
// does not decode it cannot print.
type clusterPlugin struct {
	Name string `json:"name"`
	// Enabled is a pointer because the CRD's default is true — an entry
	// present with nothing said about it is on, and reading absent as false
	// would report a backed-up cluster as unprotected.
	Enabled       *bool `json:"enabled,omitempty"`
	IsWALArchiver bool  `json:"isWALArchiver,omitempty"`
	Parameters    struct {
		BarmanObjectName string `json:"barmanObjectName,omitempty"`
		ServerName       string `json:"serverName,omitempty"`
	} `json:"parameters"`
}

func (p clusterPlugin) enabled() bool { return p.Enabled == nil || *p.Enabled }

// walArchiverPlugin names the enabled WAL-archiver plugin, or "".
//
// At most one may be designated, which the CRD states, so the first is the
// answer rather than one of several.
func (c cluster) walArchiverPlugin() string {
	return c.walArchiver().Name
}

// walArchiver is the enabled WAL-archiver entry itself, the zero entry when
// there is none: what a question about the plugin's own parameters is asked of.
func (c cluster) walArchiver() clusterPlugin {
	for _, p := range c.Spec.Plugins {
		if p.IsWALArchiver && p.enabled() && strings.TrimSpace(p.Name) != "" {
			return p
		}
	}
	return clusterPlugin{}
}

// barmanCloudPlugin is the name the barman-cloud plugin registers under, and
// the only plugin whose parameters this reads: `barmanObjectName` means an
// ObjectStore for it and means whatever it likes for any other.
const barmanCloudPlugin = "barman-cloud.cloudnative-pg.io"

// objectStoreName is the ObjectStore the cluster's barman-cloud plugin entry
// names, or "" when it is not that plugin or names none.
//
// **Only for that plugin.** A parameter called barmanObjectName on an entry of
// another plugin is that plugin's own word, and reading an ObjectStore of this
// name because an unrelated plugin happened to spell a key alike would attribute
// somebody else's configuration to the cluster's backups.
func (c cluster) objectStoreName() string {
	if p := c.walArchiver(); p.Name == barmanCloudPlugin {
		return strings.TrimSpace(p.Parameters.BarmanObjectName)
	}
	return ""
}

// archiveServerName is the name the cluster's backups and WAL are filed under
// in the object store: the one it states, or its own name, which is what both
// the in-tree object store and the barman-cloud plugin file them under when
// none is stated.
func (c cluster) archiveServerName() string {
	stated := ""
	switch {
	case c.walArchiver().Name == barmanCloudPlugin:
		stated = c.walArchiver().Parameters.ServerName
	case c.Spec.Backup != nil && c.Spec.Backup.BarmanObjectStore != nil:
		stated = c.Spec.Backup.BarmanObjectStore.ServerName
	}
	if stated = strings.TrimSpace(stated); stated != "" {
		return stated
	}
	return c.Metadata.Name
}

// backupConfigured reports whether anything at all would perform a backup of
// this cluster: the classic `.spec.backup` stanza, or a WAL-archiver plugin.
//
// The question a write asks before writing, and the same question the status
// view's "not configured" finding was already asking with only half the
// answer.
func (c cluster) backupConfigured() bool {
	return c.Spec.Backup != nil || c.walArchiverPlugin() != ""
}

// configuredMethods lists the backup mechanisms this cluster has set up, in the
// order a Backup's method names them.
//
// What the resource just fetched states and nothing it would have to guess: a
// `.spec.backup` stanza is a mechanism for each sub-stanza it carries, and an
// enabled WAL-archiver plugin is the third. Whether that plugin can take a
// backup, and whether the ObjectStore it names exists, are other questions with
// other reads (pluginDeclaresBackup, readObjectStore).
func (c cluster) configuredMethods() []string {
	var out []string
	if b := c.Spec.Backup; b != nil {
		if b.BarmanObjectStore != nil {
			out = append(out, "barmanObjectStore")
		}
		if b.VolumeSnapshot != nil {
			out = append(out, "volumeSnapshot")
		}
	}
	if c.walArchiverPlugin() != "" {
		out = append(out, "plugin")
	}
	return out
}

// canTake reports whether a backup by this method is something the cluster is
// set up to perform. It is deliberately generous about what it cannot see, and
// only about that.
//
// **The generosity used to be keyed on the cluster and it needed to be keyed
// on the method.** "A WAL-archiver plugin is configured, so allow anything"
// let the ordinary call through against precisely the clusters that could not
// perform it: a cluster archiving through a plugin has no `.spec.backup` at
// all, because the CRD says the two cannot coexist, so a barmanObjectStore
// Backup was created, accepted, and failed minutes later in a place nobody is
// looking, with rta's receipt already saying it had checked.
//
// Every method rta can name is a fact about the resource just fetched: the two
// stanzas of `.spec.backup` are there or not, and so is the plugin entry that
// `plugin` is copied from — a Backup of method plugin with nothing to name in
// its pluginConfiguration cannot be built, so a cluster without the entry is
// refused here and not left to the webhook. What stays generous is a method a
// future CRD adds, which this plugin cannot judge, and refusing a legitimate
// backup is a worse failure than letting the API server have the last word.
func (c cluster) canTake(method string) bool {
	if slices.Contains(c.configuredMethods(), method) {
		return true
	}
	return !slices.Contains(backupMethods, method)
}

// clusterPluginStatus is one entry of the Cluster's `status.pluginStatus`.
type clusterPluginStatus struct {
	Name string `json:"name"`
	// BackupCapabilities are the protobuf names of what the plugin declared it
	// can do regarding backups, as the operator writes them: RPC_TYPE_BACKUP is
	// the one the operator itself checks before it hands a plugin a Backup.
	BackupCapabilities []string `json:"backupCapabilities"`
}

// backupCapability is the declaration the operator requires of a plugin before
// it will ask it for a backup, and fails the Backup without when it is absent.
const backupCapability = "RPC_TYPE_BACKUP"

// pluginDeclaresBackup reports whether the cluster's WAL-archiver plugin has
// declared it can take a backup, and whether the resource says anything about
// that plugin at all.
//
// **Refusal needs the entry to be there.** A plugin's status is rebuilt on each
// reconcile from the plugins the operator has loaded, so an entry that names the
// plugin and lists no backup capability is the operator saying what the plugin
// told it. An absent entry is the operator saying nothing — a plugin not loaded
// yet, or an operator older than the field — and that is not a plugin that
// cannot back up, so it is `known` false and the caller does not refuse on it.
func (c cluster) pluginDeclaresBackup() (declared, known bool) {
	name := c.walArchiverPlugin()
	for _, st := range c.Status.PluginStatus {
		if st.Name == name {
			return slices.Contains(st.BackupCapabilities, backupCapability), true
		}
	}
	return false, false
}

type instanceState struct {
	IP         string `json:"ip"`
	IsPrimary  bool   `json:"isPrimary"`
	TimelineID int    `json:"timeLineID"`
}

type condition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// desired is how many instances there should be.
func (c cluster) desired() int {
	if c.Spec.Instances == 0 {
		return c.Status.Instances
	}
	return c.Spec.Instances
}

// ready is the ready/desired pair the way an operator says it out loud.
func (c cluster) ready() string {
	return strconv.Itoa(c.Status.ReadyInstances) + "/" + strconv.Itoa(c.desired())
}

// healthy reports whether every instance the spec asks for is ready.
func (c cluster) healthy() bool { return c.desired() > 0 && c.Status.ReadyInstances >= c.desired() }

// settingUpFor is how long a cluster has to come up before having no primary, or fewer
// instances than it asks for, is a fault. The operator creates the instances one after
// the other, each from a job of its own that copies the one before it.
const settingUpFor = 15 * time.Minute

// settingUp is whether the cluster is young enough for what it has not got yet to be on
// its way. One whose creation is not given is not.
func (c cluster) settingUp() bool {
	created := c.Metadata.CreationTimestamp
	return !created.IsZero() && time.Since(created) < settingUpFor
}

// notHealthy names the instances the operator counts as anything but healthy, each
// with its word for it. One that does not exist yet has no name to give.
func (c cluster) notHealthy() []string {
	var out []string
	for _, i := range c.instances() {
		if i.state != "healthy" && i.state != "" {
			out = append(out, i.name+" "+i.state)
		}
	}
	return out
}

// switchingOver reports a promotion in flight.
//
// **The one derived fact that is not on any single field.** CNPG moves
// targetPrimary first and currentPrimary once the promotion lands, so the two
// differing is a switchover or a failover happening right now — which is
// exactly the moment somebody runs a status command, and exactly the thing a
// column of raw fields makes them work out for themselves.
func (c cluster) switchingOver() bool {
	t, cur := c.Status.TargetPrimary, c.Status.CurrentPrimary
	return t != "" && cur != "" && t != cur
}

// singleNode reports every instance sharing one node, which the CRD's own
// documentation calls out as the absence of high availability: a cluster with
// three replicas on one node survives nothing that takes the node.
func (c cluster) singleNode() bool {
	return c.Status.Topology.NodesUsed == 1 && c.Status.ReadyInstances > 1
}

// unmet is every condition that says something is wrong, which is the only half
// worth printing: a list where every row says True is a list nobody reads.
func (c cluster) unmet() []condition {
	var out []condition
	for _, cond := range c.Status.Conditions {
		if cond.unmet() {
			out = append(out, cond)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

const (
	// continuousArchiving is the condition the operator keeps for whether WAL is
	// reaching the place it is archived to.
	continuousArchiving = "ContinuousArchiving"
	// lastBackupSucceeded is the one it keeps of the backups, and backupStarted the
	// reason it gives it while one runs.
	lastBackupSucceeded = "LastBackupSucceeded"
	backupStarted       = "BackupStarted"
	// noPromotableInstance is the one that is named for the trouble: every instance
	// has diverged and none can take over.
	noPromotableInstance = "NoPromotableInstance"
)

// unmet is whether the condition says something is wrong, which nearly all of them
// say by not being True.
//
// Two do not. The operator sets the one of the last backup to False when a backup
// starts and leaves it there until the backup ends, so a cluster in the middle of
// its nightly backup was a warning for as long as that took. And the one that is
// named for a trouble has it when it is True.
func (c condition) unmet() bool {
	switch {
	case c.Type == noPromotableInstance:
		return c.Status == "True"
	case c.Type == lastBackupSucceeded && c.Reason == backupStarted:
		return false
	}
	return c.Status != "True"
}

// condition is what the operator says of one of its conditions, the zero one where
// it says nothing.
func (c cluster) condition(kind string) condition {
	i := slices.IndexFunc(c.Status.Conditions, func(cond condition) bool { return cond.Type == kind })
	if i < 0 {
		return condition{}
	}
	return c.Status.Conditions[i]
}

// archivingFailing is the operator saying that WAL is not reaching its
// destination, which is the failure that fills the volume a database writes its
// WAL to and stops it. Only a condition that says False: one that is Unknown is
// not yet known, and a cluster that archives nowhere carries none.
func (c cluster) archivingFailing() bool { return c.condition(continuousArchiving).Status == "False" }

// instances lists the pods with what is known about each, primary first and
// then by name, so the row that matters is the row at the top.
func (c cluster) instances() []instanceRow {
	names := c.Status.InstanceNames
	if len(names) == 0 {
		for name := range c.Status.InstancesReportedState {
			names = append(names, name)
		}
	}
	byName := map[string]string{}
	for state, pods := range c.Status.InstancesStatus {
		for _, pod := range pods {
			byName[pod] = state
		}
	}
	out := make([]instanceRow, 0, len(names))
	for _, name := range names {
		st := c.Status.InstancesReportedState[name]
		out = append(out, instanceRow{
			name:     name,
			role:     role(name, c.Status.CurrentPrimary, st.IsPrimary),
			state:    byName[name],
			ip:       st.IP,
			timeline: st.TimelineID,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := out[i].role == "primary", out[j].role == "primary"; a != b {
			return a
		}
		return out[i].name < out[j].name
	})
	return out
}

type instanceRow struct {
	name, role, state, ip string
	timeline              int
}

// role prefers the cluster's own currentPrimary over each instance's
// self-report: during a failover an instance can still believe it is primary
// while the cluster has moved on, and the cluster's view is the one every
// other field here is consistent with.
func role(name, currentPrimary string, selfReport bool) string {
	switch {
	case currentPrimary != "":
		if name == currentPrimary {
			return "primary"
		}
		return "replica"
	case selfReport:
		return "primary"
	}
	return "replica"
}

// recordedBackup is a successful backup the Cluster resource records, and the
// method it says took it ("" when only the single legacy timestamp said so).
type recordedBackup struct {
	at     time.Time
	method string
}

// lastSuccess is the newest successful backup on record, from the by-method map
// and the legacy timestamp together, and from the ObjectStore's window where that
// was read.
//
// Both, because an operator that predates the map writes only the timestamp and
// one that has it writes both, the timestamp calculated from the map. The map
// is read first and the comparison is strict, so when the two name one instant
// the answer carries the method the map attached to it. The timestamps are
// RFC3339 in the resource; the question is always asked as a duration.
//
// Beside a window the legacy timestamp is left out: it is of whichever in-tree
// mechanism ran last, and the only cluster it would add anything to is one that
// has left that mechanism for the plugin (stillTakes).
func (c cluster) lastSuccess() (recordedBackup, bool) {
	var best recordedBackup
	var found bool
	consider := func(raw, method string) {
		if t, ok := parseWhen(raw); ok && (!found || t.After(best.at)) {
			best, found = recordedBackup{at: t, method: method}, true
		}
	}
	for _, method := range slices.Sorted(maps.Keys(c.Status.LastSuccessfulBackupByMethod)) {
		if c.stillTakes(method) {
			consider(c.Status.LastSuccessfulBackupByMethod[method], method)
		}
	}
	if c.window != nil {
		consider(c.window.lastSuccess(), "")
	} else {
		consider(c.Status.LastSuccessfulBackup, "")
	}
	return best, found
}

// lastFailure is the newest failed backup on record.
//
// The Cluster's and the window's together, because each misses what the other has:
// the plugin writes the failure of a backup it ran, and one that failed before the
// plugin ran anything is recorded by the operator alone.
func (c cluster) lastFailure() (time.Time, bool) {
	last, found := parseWhen(c.Status.LastFailedBackup)
	if c.window != nil {
		if t, ok := parseWhen(c.window.LastFailedBackupTime); ok && t.After(last) {
			last, found = t, true
		}
	}
	return last, found
}

// stillTakes reports whether what the Cluster records of method is a record of
// backups the cluster takes now.
//
// The operator never clears the record of a mechanism that was taken away, and
// for a cluster whose window was read it would answer for the plugin: the last
// backup of the object store it has left, over a new one that holds none. Volume
// snapshots stay, which a cluster can take beside the plugin. Without a window the
// Cluster is all there is to read, and is told whole.
func (c cluster) stillTakes(method string) bool {
	return c.window == nil || slices.Contains(c.configuredMethods(), method)
}

// firstBackupToCome is whether a cluster has no backup because it is being set up:
// nothing is recorded of it, not a failure either, and it has not had the time.
func (c cluster) firstBackupToCome() bool {
	_, ever := c.lastSuccess()
	_, failedOnce := c.lastFailure()
	return c.window != nil && !ever && !failedOnce && c.settingUp()
}

// recoverableFrom is the earliest first recoverability point on record, as it was
// written, or "" when there is none.
//
// The earliest, because the question is how far back a restore can reach and
// each method answers for its own window.
func (c cluster) recoverableFrom() string {
	var raw string
	var earliest time.Time
	consider := func(candidate string) {
		if t, ok := parseWhen(candidate); ok && (raw == "" || t.Before(earliest)) {
			raw, earliest = candidate, t
		}
	}
	for _, method := range slices.Sorted(maps.Keys(c.Status.FirstRecoverabilityPointByMethod)) {
		if c.stillTakes(method) {
			consider(c.Status.FirstRecoverabilityPointByMethod[method])
		}
	}
	if c.window != nil {
		consider(c.window.FirstRecoverabilityPoint)
	} else {
		consider(c.Status.FirstRecoverabilityPoint)
	}
	return raw
}

// recordIsRead reports whether what was read holds the record of every backup
// this cluster takes — and so whether its being empty means anything.
//
// **An empty record only means "never" where the record could have been
// filled.** The operator writes these fields for the mechanisms it runs
// itself, barmanObjectStore and volumeSnapshot, and the CRD says outright that
// they are not set for a backup plugin. For a cluster that archives through
// one, the plugin's backups are recorded somewhere else — the Backup objects,
// and the plugin's own resources — so reading the empty fields as "no backup
// has ever succeeded" told every healthy cluster on the newer arrangement that
// its backups never worked, on the page somebody opens to check exactly that.
//
// So it takes the plugin's own record, which for barman-cloud is the window of
// the ObjectStore the cluster names. Without it, because the plugin is another
// one or the ObjectStore could not be read, nothing here can say.
//
// A cluster with `.spec.backup` and a plugin together has the in-tree
// mechanism's record and not the plugin's, which is the same answer: the
// fields are a part of the story, and an empty part proves nothing.
func (c cluster) recordIsRead() bool { return c.walArchiverPlugin() == "" || c.window != nil }

// primaryFor is how long the current primary has held the role. A young
// value is the trace of a failover: the pod may be days old, the *role* hours
// old, and only the second one says something happened.
func (c cluster) primaryFor() (string, bool) {
	t, ok := parseWhen(c.Status.CurrentPrimaryTimestamp)
	if !ok || c.Status.CurrentPrimary == "" {
		return "", false
	}
	return age(t), true
}

// clusterCert is one certificate the cluster uses: when it expires, and whether
// somebody supplied it.
type clusterCert struct {
	secret   string
	expires  time.Time
	supplied bool
}

const (
	// certWarnDays mirrors builtin/internal/x509check.DefaultWarnDays — restated
	// rather than imported, because this plugin is its own module and that package
	// is internal to the core binary. If the two ever disagree, the core value is
	// the one to follow.
	certWarnDays = 30
	// operatorRenewsDays is how long before it expires the operator renews a
	// certificate it generated, unless it was configured otherwise
	// (EXPIRING_CHECK_THRESHOLD), which it says nowhere in the resource.
	operatorRenewsDays = 7
)

const day = 24 * time.Hour

// window is how much of its life a certificate may have left before somebody has to
// look at it.
//
// One the operator generated is nobody's until the operator is late. It lives ninety
// days, and thirty of them ahead called every healthy cluster a warning for three
// weeks of each quarter, under a sentence that said the operator should have renewed
// it already, which it had no reason to. Late is a day past its turn, because the
// operator looks when it next reconciles the cluster and not on the hour.
//
// One somebody supplied is theirs, thirty days ahead like every other certificate
// rta grades. cert-manager may be the one that renews it, and then thirty days is
// early for some; but that is written on the Secret and not on the cluster, so this
// stays on the side of saying it (kube.cert.list reads the Secrets, and knows).
func (c clusterCert) window() time.Duration {
	if c.supplied {
		return certWarnDays * day
	}
	return (operatorRenewsDays - 1) * day
}

// lapsing is whether the certificate has expired or is inside its window.
func (c clusterCert) lapsing() bool { return time.Until(c.expires) < c.window() }

// renewedBy is whose the renewal is, which is what a date means.
func (c clusterCert) renewedBy() string {
	if c.supplied {
		return "supplied in spec.certificates, so whoever issued it renews it"
	}
	return "renewed by the operator"
}

// certs is the cluster's certificates, the first to expire first.
//
// unparsed names the expirations it could not read. Skipping them silently
// meant a cluster whose only certificate carried a timestamp in a spelling
// parseWhen does not know produced no certificate row at all — and no row
// is how this page says "nothing to worry about here", on the check that
// answers whether TLS to the cluster is about to stop working.
func (c cluster) certs() (certs []clusterCert, unparsed []string) {
	stated := c.Spec.Certificates
	supplied := []string{stated.ServerCASecret, stated.ServerTLSSecret, stated.ClientCASecret, stated.ReplicationTLSSecret}
	// In the order of their names: that of a map is no order, and both are printed.
	for _, secret := range slices.Sorted(maps.Keys(c.Status.Certificates.Expirations)) {
		at, parsed := parseWhen(c.Status.Certificates.Expirations[secret])
		if !parsed {
			unparsed = append(unparsed, secret)
			continue
		}
		certs = append(certs, clusterCert{secret: secret, expires: at, supplied: slices.Contains(supplied, secret)})
	}
	slices.SortStableFunc(certs, func(a, b clusterCert) int { return a.expires.Compare(b.expires) })
	return certs, unparsed
}

// parseWhen reads the two timestamp spellings the Cluster resource actually
// uses: RFC3339 for the backup and primary fields, and Go's own time.String()
// form ("2026-11-06 01:46:28 +0000 UTC") for the certificate expirations —
// the operator writes those with fmt.Sprintf("%v"), so the second layout is
// its wire format whether anyone meant it to be or not.
func parseWhen(s string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05.999999999 -0700 MST"} {
		if t, err := time.Parse(layout, s); err == nil && !t.IsZero() {
			return t, true
		}
	}
	return time.Time{}, false
}

// replicationLine says how writes are protected, which the raw fields spread
// over three places: sync replica bounds in the spec, slot management in its
// own stanza, and "there is nothing to replicate to" implied by the instance
// count.
func (c cluster) replicationLine() string {
	if c.Spec.Instances <= 1 {
		return "none — a single instance has no replica"
	}
	mode := "asynchronous"
	if c.Spec.MinSyncReplicas > 0 || c.Spec.MaxSyncReplicas > 0 {
		mode = fmt.Sprintf("synchronous, %d–%d replicas",
			c.Spec.MinSyncReplicas, c.Spec.MaxSyncReplicas)
	}
	if e := c.Spec.ReplicationSlots.HighAvailability.Enabled; e != nil && *e {
		mode += ", HA replication slots"
	}
	return mode
}

// storageLine is the data volume and, when one is split off, the WAL volume —
// a full WAL volume stops writes just as surely as a full data volume, so a
// size that exists should be visible.
func (c cluster) storageLine() string {
	s := c.Spec.Storage.Size
	if s == "" {
		return ""
	}
	if w := c.Spec.WalStorage.Size; w != "" {
		s += " + " + w + " WAL"
	}
	return s
}

// resourceLine renders requests and limits, and is empty when neither is set
// — absence means the pods run unbounded, which is worth a word too, but not
// a row that says "requests — · limits —".
func (c cluster) resourceLine() string {
	var parts []string
	if r := quantities(c.Spec.Resources.Requests); r != "" {
		parts = append(parts, "requests "+r)
	}
	if l := quantities(c.Spec.Resources.Limits); l != "" {
		parts = append(parts, "limits "+l)
	}
	return strings.Join(parts, " · ")
}

func quantities(m map[string]string) string {
	var parts []string
	if v := m["cpu"]; v != "" {
		parts = append(parts, v+" cpu")
	}
	if v := m["memory"]; v != "" {
		parts = append(parts, v+" memory")
	}
	return strings.Join(parts, ", ")
}

// oneLine is text somebody else wrote as one line of it: what does not print goes, an
// escape or a character that turns the direction of the line around, since it is text
// on the page and never an instruction to the terminal it is read on.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)), " ")
}
