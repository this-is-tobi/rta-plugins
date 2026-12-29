package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// finding is one thing worth acting on in a cluster, as the status page lists it
// under "Needs attention" and the list names it.
type finding struct {
	// what is its name, the same word in the table, in the line the page opens with
	// and in the list, so that whoever read it in one finds it in the next.
	what string
	// grade is fail, warn, or info for one that nothing is known to be wrong with.
	grade view.Grade
	// why is the finding in a few words, and more is what it means or whose it is,
	// which only the table has room for.
	why, more string
}

func (f finding) detail() string {
	if f.more == "" {
		return f.why
	}
	return f.why + " — " + f.more
}

var gradeOrder = []view.Grade{view.GradeFail, view.GradeWarn, view.GradeInfo}

// findings is everything worth acting on, and is empty on a healthy cluster.
//
// **The order is the order they are read in**, the worst first and among those of
// one grade what loses data or stops the database before what only leaves it
// exposed. The list and the page's first line name the first of them, so the order
// is what somebody is told of a cluster with several.
func (c cluster) findings(p pointers) []finding {
	var out []finding
	add := func(f finding) { out = append(out, f) }

	// **No primary is the worst state a database cluster has**, and the first
	// version of this table had no case for it: the list view graded it fail
	// from the same field, and the page somebody opens to find out *why* said
	// nothing at all. Found by writing the test for every field and asking
	// what each one's absence means.
	//
	// The operator names a primary once and does not take the name back, so a young
	// cluster without one never had one and is being created.
	created := "the cluster was created " + age(c.Metadata.CreationTimestamp) + " ago"
	switch {
	case c.Status.CurrentPrimary == "" && c.settingUp():
		add(finding{"primary", view.GradeInfo, "there is none yet", created})
	case c.Status.CurrentPrimary == "":
		add(finding{"primary", view.GradeFail, "there is no primary", "nothing can be written to this cluster"})
	case c.Status.PrimaryFailingSince != nil:
		add(finding{"primary", view.GradeFail, c.Status.CurrentPrimary + " unhealthy for " + age(*c.Status.PrimaryFailingSince), ""})
	}
	// **Divergence rather than lag, and the difference is the finding.** An
	// instance on another timeline is not behind and will not catch up: it
	// followed a history the cluster has abandoned, which is what a promotion
	// an instance missed leaves behind. Live replication lag is not in this
	// resource at all — see settings.go for why this plugin does not go and
	// get it — so this is the desync question the single read can answer, and
	// it happens to be the one that does not resolve itself.
	if diverged := c.divergedInstances(); len(diverged) > 0 {
		add(finding{"timeline", view.GradeFail, joinClipped(diverged) + " reports a timeline other than the cluster's " +
			strconv.Itoa(c.Status.TimelineID), "a diverged instance does not catch up"})
	}
	// Before the instances and the backup, because it is the one of them that turns
	// into an outage by being left: what is not archived stays on the volume the
	// server writes to, until that is full.
	if c.archivingFailing() {
		cond := c.condition(continuousArchiving)
		add(finding{"WAL archiving", view.GradeWarn, "failing", firstNonEmpty(oneLine(cond.Message), oneLine(cond.Reason))})
	}
	if c.switchingOver() {
		add(finding{"switchover", view.GradeWarn, "promoting " + c.Status.TargetPrimary, "the primary is still " + c.Status.CurrentPrimary})
	}
	switch {
	case c.healthy():
	case c.settingUp():
		add(finding{"instances", view.GradeInfo, c.ready() + " ready", joinedWith("; ", joinClipped(c.notHealthy()), created)})
	default:
		add(finding{"instances", view.GradeWarn, c.ready() + " ready",
			joinedWith("; ", joinClipped(c.notHealthy()), "the cluster is short of its own spec")})
	}
	if f, found := c.backupFinding(p); found {
		add(f)
	}
	for _, f := range c.certFindings() {
		add(f)
	}
	// Archiving off is not a backup finding: a cluster can have a perfectly
	// good base backup and still only recover to the instant it was taken.
	if c.Spec.PostgreSQL.Parameters["archive_mode"] == "off" && c.backupConfigured() {
		add(finding{"WAL archiving", view.GradeWarn, "off, while a backup is configured",
			"a restore recovers to the backup's own instant and no further"})
	}
	for _, pvc := range []struct {
		what  string
		names []string
	}{
		{"dangling PVCs", c.Status.DanglingPVC},
		{"unusable PVCs", c.Status.UnusablePVC},
		{"resizing PVCs", c.Status.ResizingPVC},
	} {
		if len(pvc.names) > 0 {
			add(finding{pvc.what, view.GradeWarn, joinClipped(pvc.names), ""})
		}
	}
	for _, cond := range c.unmet() {
		if alreadyFound(cond, out) {
			continue
		}
		add(finding{cond.Type, view.GradeWarn, firstNonEmpty(oneLine(cond.Reason), "is "+cond.Status), oneLine(cond.Message)})
	}
	if c.singleNode() {
		add(finding{"topology", view.GradeWarn, "every instance is on one node", "nothing survives losing it"})
	}
	slices.SortStableFunc(out, func(a, b finding) int {
		return slices.Index(gradeOrder, a.grade) - slices.Index(gradeOrder, b.grade)
	})
	return out
}

// findingOrder is the words of the findings in the order cluster.findings looks for them,
// for a page that has those of several clusters: the order one cluster's come in is not
// there to be read in another's. anyCondition is where the ones named by a condition are.
var findingOrder = []string{"primary", "timeline", "WAL archiving", "switchover", "instances", "backup", "certificates",
	"dangling PVCs", "unusable PVCs", "resizing PVCs", anyCondition, "topology"}

const anyCondition = ""

// readAt is where a word is in that order.
func readAt(what string) int {
	if at := slices.Index(findingOrder, what); at >= 0 {
		return at
	}
	return slices.Index(findingOrder, anyCondition)
}

// alreadyFound is whether a condition that is not true says again what a finding has
// said: two rows for one trouble make a cluster short of one instance look like one
// with two things wrong. A note says nothing is known to be wrong and the condition says
// something is, so a note has not said it: but for the notes of a cluster that is being
// created, which is what its Ready waits for.
func alreadyFound(cond condition, found []finding) bool {
	var by []string
	notes := cond.Type == "Ready"
	switch cond.Type {
	case continuousArchiving:
		by = []string{"WAL archiving"}
	case "Ready":
		by = []string{"primary", "instances"}
	case "ReplicasHealthy":
		by = []string{"timeline"}
	case lastBackupSucceeded:
		by = []string{"backup"}
	}
	return slices.ContainsFunc(found, func(f finding) bool { return (notes || f.grade != view.GradeInfo) && slices.Contains(by, f.what) })
}

// backupFinding is what is wrong with the backups, one row whatever it is: "nothing
// is configured", "configured and never once worked", "worked before, failing now"
// and "the resource cannot say" are different conversations with different people,
// and the old single message ("no successful backup has ever been recorded")
// collapsed the first two — sending somebody to debug a backup job that does not
// exist.
//
// The last one is the fourth because "never" is only a finding where the record
// could have held an answer (recordIsRead). It is graded info and not warn:
// nothing is known to be wrong, and a warning here would be the false alarm this row
// used to raise on every plugin-archived cluster that was backing up fine. Where the
// ObjectStore was read it is not said at all, and the plugin's backups get the
// findings, the grades and the words the in-tree ones do.
//
// But for one: a cluster being set up whose ObjectStore holds nothing of it yet is a
// note. Every cluster on the plugin starts there, and its first backup waits for an
// instance to take it from.
func (c cluster) backupFinding(p pointers) (finding, bool) {
	success, ever := c.lastSuccess()
	lastFail, failedOnce := c.lastFailure()
	reason := ""
	if cond := c.condition(lastBackupSucceeded); cond.unmet() {
		reason = oneLine(cond.Message)
	}
	switch {
	case !ever && !c.backupConfigured():
		return finding{"backup", view.GradeWarn, "not configured", "nothing backs this cluster up"}, true
	case !ever && !c.recordIsRead():
		msg := "it records no backup taken through the " + c.walArchiverPlugin() + " plugin"
		if failedOnce {
			msg += ", and the one failure it does record is " + age(lastFail) + " old"
		}
		return finding{"backup", view.GradeInfo, "the Cluster resource cannot say", msg + groundTruthPointer(p)}, true
	case c.firstBackupToCome():
		return finding{"backup", view.GradeInfo, "there is none yet",
			"the cluster was created " + age(c.Metadata.CreationTimestamp) + " ago"}, true
	case !ever:
		f := finding{"backup", view.GradeWarn, "configured, but no backup has ever succeeded", ""}
		if failedOnce {
			f.more = "the last attempt failed " + age(lastFail) + " ago"
		}
		f.more = joinedWith("; ", f.more, reason)
		return f, true
	case failedOnce && lastFail.After(success.at) && !c.recordIsRead():
		// What an older arrangement left behind: a cluster that moved to a
		// plugin keeps the last failure its in-tree mechanism recorded, and
		// since the plugin's successes are recorded elsewhere nothing a later
		// backup does can ever clear it. Graded warn it would stay on the page
		// for as long as the cluster lives, over daily backups that all worked.
		return finding{"backup", view.GradeInfo, "the Cluster resource's last recorded attempt failed " + age(lastFail) +
			" ago and its last recorded success is " + age(success.at) + " old, but it records no backup taken " +
			"through the " + c.walArchiverPlugin() + " plugin, so this says nothing of the backups taken now" +
			groundTruthPointer(p), ""}, true
	case failedOnce && lastFail.After(success.at):
		return finding{"backup", view.GradeWarn, "the most recent attempt failed " + age(lastFail) + " ago",
			joinedWith("; ", "the last success is "+age(success.at)+" old", reason)}, true
	}
	return finding{}, false
}

// certFindings is what is wrong with the certificates.
func (c cluster) certFindings() []finding {
	const what = "certificates"
	var out []finding
	certs, unparsed := c.certs()
	// The first of them that is late, and not the first to expire: one the operator
	// is about to renew may be ahead of one nobody has renewed.
	certs = slices.DeleteFunc(certs, func(cert clusterCert) bool { return !cert.lapsing() })
	if len(certs) > 0 {
		first, others := certs[0], ""
		if more := len(certs) - 1; more > 0 {
			others = " (and " + strconv.Itoa(more) + " more)"
		}
		switch {
		case time.Until(first.expires) <= 0:
			out = append(out, finding{what, view.GradeFail, first.secret + " expired " + age(first.expires) + " ago" + others,
				"TLS connections to this cluster are failing or about to"})
		case first.supplied:
			out = append(out, finding{what, view.GradeWarn, first.secret + " expires in " + until(first.expires) + others, first.renewedBy()})
		default:
			// Not a renewal somebody forgot: the operator is not doing it, which is
			// an operator problem wearing a certificate's clothes.
			out = append(out, finding{what, view.GradeWarn, first.secret + " expires in " + until(first.expires) + others,
				"the operator renews it " + strconv.Itoa(operatorRenewsDays) + " days before that, and has not"})
		}
	}
	if len(unparsed) > 0 {
		// A certificate whose expiry could not be read is not a certificate
		// that is fine: with no row at all, an expired one is indistinguishable
		// from a cluster whose certificates are all healthy.
		out = append(out, finding{what, view.GradeWarn, "expiry unreadable for " + joinClipped(unparsed),
			"whether they are expired or near it could not be determined"})
	}
	return out
}

// beingSetUp is how a cluster stands that has nothing wrong with it and is not there yet.
const beingSetUp = "being set up"

// verdict is the worst of the findings, named by name, and how many more there are:
// fail, else warn, else ok. The rows of "Needs attention" from the same function, so
// that the list cannot call a cluster ok whose status page has a warning on it. A
// note (info) is not a finding, and a cluster that is being created has nothing wrong
// with it and is not ok either: nothing can be written to it yet.
func (c cluster) verdict(name func(finding) string) view.Pair {
	found := c.findings(pointers{})
	comingUp := slices.ContainsFunc(found, func(f finding) bool {
		return f.grade == view.GradeInfo && (f.what == "primary" || f.what == "instances")
	})
	graded := slices.DeleteFunc(found, func(f finding) bool { return f.grade == view.GradeInfo })
	more := ""
	if n := len(graded) - 1; n > 0 {
		more = ", " + strconv.Itoa(n) + " more"
	}
	var v view.Verdict
	for _, f := range graded {
		if f.grade == view.GradeFail {
			v.Fail(name(f) + more)
		} else {
			v.Warn(name(f) + more)
		}
	}
	if v.OK() && comingUp {
		return view.Pair{Key: view.StatusKey, Value: beingSetUp, Status: view.GradeRunning}
	}
	return v.Line()
}

// joinedWith is parts joined by sep, without the empty ones.
func joinedWith(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}
