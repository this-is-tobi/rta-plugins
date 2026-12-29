package main

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// overviewRefresh is how often a dashboard tile of etcd.overview is re-run, and
// the pace a configuration cannot shorten. A run is a Status, a MemberList and a
// connection to every other member it can reach, and a member that does not
// answer holds it for memberTimeout: the host's own pace, which a configuration
// could bring down to the timer's tick, dialled a cluster at the speed of a clock
// for a glance.
const overviewRefresh = time.Minute

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "etcd.overview",
		Title:      "Cluster",
		Summary:    "Whether this cluster is healthy, and what it is made of",
		Keywords:   []string{"summary", "status", "version", "leader", "quorum"},
		Safety:     plugin.Read,
		Idempotent: true,
		Detailed:   true,
		Refresh:    overviewRefresh,
		Description: "Whether writes work, in a few rows, worst first. `status` leads and is `ok`, or " +
			"`warn` or `fail` followed by the worst fact. Then the alarms, how many voting members " +
			"answer with a leader against what a write needs, who the leader is, how much of its " +
			"quota the database takes on the member nearest it, the revision, and last the version " +
			"and the member asked.\n\n" +
			"Storage is the row to watch. etcd raises NOSPACE when the database file reaches its " +
			"quota and then refuses every write while continuing to answer reads, which looks like " +
			"a working cluster from anywhere except here: a NOSPACE alarm is a `fail`, and the page " +
			"names the way out, which `detail` spells in etcd's own commands: compact, defragment each " +
			"member, disarm the alarm. Every member that is read is graded against its own quota. A server " +
			"older than 3.6 does not report a quota, and the row says so rather than guessing one.\n\n" +
			"Each member is asked at the client URL it advertises, and waited for two seconds: a " +
			"member that does not answer is named. Through a kube: or ssh: forward only the " +
			"endpoint's own member is asked, and the quorum is not counted. A username without " +
			"TLS asks no other member, and with it asks only those that advertise an https:// " +
			"URL, so a credential is never sent in the clear to an address the member list supplied.\n\n" +
			"`detail` adds the endpoint's own status (member id, raft term, committed and applied " +
			"index, revision, alarms) and a table of every member read from the member itself: role, " +
			"term, index, entries behind the leader, revision, database size and health. Members " +
			"that disagree about the leader or the term are not a cluster. A member 5000 entries " +
			"behind the leader or more is graded, because etcd keeps no more log than that after a " +
			"snapshot and sends a member further back the whole snapshot instead.",
		Agent: "Whether writes work, worst first: `status` is `ok`, or `warn` or `fail` and the worst " +
			"fact. Then alarms (NOSPACE is a fail: at the quota etcd refuses every write and still answers " +
			"reads; `detail` gives the commands that clear it), voting members answering against what a " +
			"write needs, the leader, storage against the quota on the member nearest it (blank before etcd 3.6), the revision and the version. A member that does not answer " +
			"in two seconds is named. Through a forward only the endpoint's member is asked and the quorum " +
			"is not counted. `detail` adds the endpoint's status and a row per member read from the member " +
			"itself: role, term, index, entries behind the leader, revision, size, health.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *clientv3.Client) (view.View, error) {
				return overviewView(ctx, c, req)
			})
		},
	})
}

func overviewView(ctx context.Context, c *clientv3.Client, req plugin.Request) (view.View, error) {
	endpoint := endpointOf(req)
	st, err := c.Status(ctx, endpoint)
	if err != nil {
		return nil, classify(err, req)
	}

	// The endpoint answered, so what it cannot say about the others is a row
	// that says so and not a page that is an error: a role may read the status
	// and not the member list, and a quorum nobody counted must not read as ok.
	var unread string
	rows, err := askMembers(ctx, c, req, st)
	if err != nil {
		rows, unread = []memberRow{{id: st.Header.MemberId, st: st}}, memberListWhy(classify(err, req))
	}
	lead := leaderOf(st, rows)
	summary := compactOverview(st, rows, lead, unread)
	if !req.Bool("detail") {
		return summary, nil
	}

	pairs := []view.Pair{
		{Key: "address", Value: req.Reached(endpoint)},
		{Key: "version", Value: st.Version},
		{Key: "member id", Value: hexID(st.Header.MemberId)},
		{Key: "leader", Value: leaderText(st)},
		{Key: "raft term", Value: strconv.FormatUint(st.RaftTerm, 10)},
		{Key: "raft index", Value: strconv.FormatUint(st.RaftIndex, 10)},
		{Key: "applied index", Value: appliedText(st)},
		{Key: "revision", Value: strconv.FormatInt(st.Header.Revision, 10)},
	}
	if unread != "" {
		pairs = append(pairs, view.Pair{Key: "quorum", Value: view.CouldNotRead(unread)})
	} else if text, ok := quorumText(rows, st.Leader); ok {
		pairs = append(pairs, view.Pair{Key: "quorum", Value: text})
	}
	if len(rows) == 1 && rows[0].learner && rows[0].name == "" {
		pairs = append(pairs, view.Pair{Key: "members", Value: "only this one is shown: a learner is not served the " +
			"member list, so point " + req.Surface().SettingName("address") + " at a voting member to see the rest"})
	}
	// Alarms are the reason this capability is worth running. A cluster over
	// its quota answers reads normally and refuses every write, which is
	// invisible from the application side until something tries to write.
	if len(st.Errors) > 0 {
		for _, e := range st.Errors {
			pairs = append(pairs, view.Pair{Key: "ALARM", Value: e})
		}
	} else {
		pairs = append(pairs, view.Pair{Key: "alarms", Value: "none"})
	}

	p := plugin.NewPage(ctx, req)
	p.Put("summary", summary)
	if nospace(st) {
		p.Put("clear the alarm", view.Text{Body: spaceSteps, Syntax: "bash"})
	}
	p.Put("status", view.KeyValue{Pairs: pairs})
	p.Put("storage", storageTable(st))

	if unread != "" {
		p.Put("members", view.Text{Body: view.CouldNotRead(unread)})
	} else {
		p.Put("members", membersTable(rows, lead))
	}
	return p.View(), nil
}

// memberListWhy is why the member list could not be read, short enough for a
// row: the error a refusal comes as names the endpoint and the server's own
// sentence, which the row beside it does not need.
func memberListWhy(verr *view.Error) string {
	switch verr.Code {
	case "etcd.denied":
		return "the role may not list the members"
	case "etcd.timeout":
		return "no answer in time"
	}
	return "the member list failed (" + verr.Code + ")"
}

// leaderOf is the leader as the endpoint named it, with its status when the
// leader was among the members asked: the figure every other member's distance
// is read against.
func leaderOf(st *clientv3.StatusResponse, rows []memberRow) leaderView {
	lead := leaderView{id: st.Leader}
	for _, r := range rows {
		if r.id == st.Leader {
			lead.st = r.st
		}
	}
	return lead
}

// finding is one thing wrong, in a few words, for the status row, and the
// grade it gives the row that says it.
type finding struct {
	fail bool
	text string
}

// gradeOf is the word a row declares for its findings, "" for none.
func gradeOf(found []finding) view.Grade {
	var word view.Grade
	for _, f := range found {
		if f.fail {
			return view.GradeFail
		}
		word = view.GradeWarn
	}
	return word
}

// plainOr is gradeOf for a row whose text opens with a member's name, which
// somebody chose and which must not be read as a grade.
func plainOr(found []finding) view.Grade {
	if word := gradeOf(found); word != "" {
		return word
	}
	return view.GradePlain
}

// alarmPattern is how the status of a member spells an alarm in its errors:
// the member that raised it as a decimal id, which no tool of etcd's prints a
// member id as, and the alarm's name. It is a protobuf message printed as text,
// with a space after its last field too: matched without one, no alarm of a real
// server was ever read, and a cluster refusing every write showed this text in
// place of what it means and what to do. How much space there is between two
// fields is promised by nobody.
var alarmPattern = regexp.MustCompile(`^memberID:(\d+)\s+alarm:(\w+)\s*$`)

// noLeaderError is what a member with no leader reports among its errors, which
// the leader row already says.
const noLeaderError = "etcdserver: no leader"

// compactOverview is the answer a tile and an agent read by default, built from
// what the overview already asked: the endpoint's status and every member's own.
//
// **The order is the order of a glance, and it is the order of what stops a
// write.** The verdict, then the alarms, then whether a quorum answers and who
// leads, then how close the database is to the quota that raises NOSPACE, and
// last the counters and the version, which are what a healthy cluster and a
// dying one have in common. A tile is cut from the bottom, and the four raft
// counters this used to open with were the first lines of every tile.
//
// **A member that is down is a warning, not a failure, unless the endpoint has
// no leader.** The cluster is serving on the others, and what an on-call
// person needs is which member to go and look at: its name is in the status
// row and the quorum row. Whether the cluster can still take a write is the
// leader's absence, which is the failure.
//
// **A member list the role may not read leaves the quorum unsaid and says so**
// (unread is why): the verdict is a warning that names the row, and the rows
// that came from the endpoint's own status stand.
func compactOverview(st *clientv3.StatusResponse, rows []memberRow, lead leaderView, unread string) view.KeyValue {
	name := func(id uint64) string {
		for _, r := range rows {
			if r.id == id && r.name != "" {
				return plugin.ListedName(r.name)
			}
		}
		return hexID(id)
	}
	alarms, alarmFound := alarmsRow(st, name)
	quorum, memberFound := quorumRow(rows, lead, name)
	leader, leaderFound := leaderRow(st, name)
	storage, storageFound, numbers := storageRow(st, rows, name)

	// The order a finding wins in among equals, which is not the order of the
	// rows: what stops a write, then the leader, then the members, then the
	// room left.
	var found view.Verdict
	for _, fs := range [][]finding{alarmFound, leaderFound, memberFound, storageFound} {
		for _, f := range fs {
			if f.fail {
				found.Fail(f.text)
				continue
			}
			found.Warn(f.text)
		}
	}
	if unread != "" {
		quorum, memberFound = view.CouldNotRead(unread), nil
		found.Unread("quorum")
	}
	// Without a leader every member says so, which is the leader's row; and an
	// alarm for space is the full file's trouble, said once in the alarm's.
	quorumGrade, storageGrade := gradeOf(memberFound), gradeOf(storageFound)
	if st.Leader == 0 {
		quorumGrade = ""
	}
	full := nospace(st)
	if full {
		storageGrade = view.GradePlain
	}
	pairs := []view.Pair{
		found.Line(),
		{Key: "alarms", Value: alarms, Status: gradeOf(alarmFound)},
	}
	if full {
		pairs = append(pairs, view.Pair{Key: "to clear", Value: "compact, defrag, then alarm disarm",
			Status: view.GradePlain})
	}
	figure := ""
	if numbers != nil {
		figure = "storage_used_percent"
	}
	pairs = append(pairs,
		view.Pair{Key: "quorum", Value: quorum, Status: quorumGrade},
		view.Pair{Key: "leader", Value: leader, Status: plainOr(leaderFound)},
		view.Pair{Key: "storage", Value: storage, Status: storageGrade, Figure: figure},
		view.Pair{Key: "revision", Value: strconv.FormatInt(st.Header.Revision, 10)},
		view.Pair{Key: "version", Value: st.Version + ", answered by " + name(st.Header.MemberId)},
	)
	return view.KeyValue{Pairs: pairs, Numbers: numbers}
}

// alarmsRow is what the endpoint reports among its errors, which is where etcd
// puts its alarms: each as the member that raised it, in decimal, and its name.
// The absence of a leader is among them too, and the leader row says it.
func alarmsRow(st *clientv3.StatusResponse, name func(uint64) string) (string, []finding) {
	var texts []string
	var found []finding
	for _, e := range st.Errors {
		if e == noLeaderError {
			continue
		}
		m := alarmPattern.FindStringSubmatch(e)
		if m == nil {
			texts = append(texts, plugin.ListedName(e))
			found = append(found, finding{true, plugin.ListedName(e)})
			continue
		}
		id, _ := strconv.ParseUint(m[1], 10, 64)
		text := m[2] + " on " + name(id)
		texts = append(texts, text)
		if m[2] == "NOSPACE" {
			text += ": writes are refused, reads still answer"
		}
		found = append(found, finding{true, text})
	}
	if len(texts) == 0 {
		return "none", nil
	}
	return strings.Join(texts, "; "), found
}

// nospace is whether the endpoint reports the alarm that stops every write.
func nospace(st *clientv3.StatusResponse) bool {
	for _, e := range st.Errors {
		if m := alarmPattern.FindStringSubmatch(e); m != nil && m[2] == "NOSPACE" {
			return true
		}
	}
	return false
}

// withoutAlarms is errors with the alarms taken out. Every member lists every
// alarm of the cluster, so read member by member one alarm was a warning about
// each of them beside the alarm itself.
func withoutAlarms(errs []string) []string {
	var out []string
	for _, e := range errs {
		if !alarmPattern.MatchString(e) {
			out = append(out, e)
		}
	}
	return out
}

// quorumRow says how many of the voting members answer with a leader against
// how many a write needs, and names the ones that do not answer at all.
//
// **It makes no claim where it did not ask.** A count of the members that were
// asked is a statement about the cluster only when all of them were, and
// through a forward, or with a username over plaintext, the others are not:
// the row says it did not count, and that is the route's limit and no fault of
// the cluster's, so it grades nothing.
func quorumRow(rows []memberRow, lead leaderView, name func(uint64) string) (string, []finding) {
	if len(rows) == 1 && rows[0].learner && rows[0].name == "" {
		return "not counted — a learner is not served the member list", nil
	}
	var found []finding
	var unreachable []string
	for _, r := range rows {
		var errs []string
		if r.st != nil {
			errs = withoutAlarms(r.st.Errors)
		}
		state, short, _ := judgeMember(r, lead, errs)
		switch state {
		case "ok", "info":
			continue
		case "unreachable":
			unreachable = append(unreachable, name(r.id))
		}
		found = append(found, finding{false, "member " + name(r.id) + " " + short})
	}
	voters, answered, ok := quorumCount(rows)
	if !ok {
		return "not counted — not every member is asked from here", found
	}
	text := fmt.Sprintf("%d of %s healthy, a write needs %d", answered, format.CountOf(voters, "member"), voters/2+1)
	if len(unreachable) > 0 {
		text += "; " + strings.Join(unreachable, ", ") + " unreachable"
	}
	return text, found
}

// leaderRow is who leads, by name. A member that reports leader 0 has none: an
// election is under way or the cluster has lost its quorum, and either way no
// write is committed until one ends.
func leaderRow(st *clientv3.StatusResponse, name func(uint64) string) (string, []finding) {
	if st.Leader == 0 {
		const why = "an election is under way or quorum is lost"
		return "none — " + why, []finding{{true, "no leader: " + why}}
	}
	return name(st.Leader), nil
}

// storageRow is how much of its quota a database file takes, which is where
// NOSPACE is raised, for the member nearest its own. At the quota etcd refuses
// every write; before it the cluster is only closer, so the row warns from the
// theme's own amber and fails when a file is its quota.
//
// **Every member that was read, not only the one asked.** Each file grows and
// is defragmented on its own, and one full member raises the alarm for all of
// them, so the one asked can be at half its quota on the day another stops the
// cluster.
func storageRow(st *clientv3.StatusResponse, rows []memberRow, name func(uint64) string) (string, []finding, map[string]float64) {
	worst, worstID := st, st.Header.MemberId
	share, ok := quotaShare(st.DbSize, st.DbSizeQuota)
	read := 0
	for _, r := range rows {
		if r.id == st.Header.MemberId {
			read++
			continue
		}
		if r.st == nil {
			continue
		}
		read++
		if s, has := quotaShare(r.st.DbSize, r.st.DbSizeQuota); has && (!ok || s > share) {
			worst, worstID, share, ok = r.st, r.id, s, true
		}
	}
	some := ""
	if read < len(rows) {
		some = fmt.Sprintf(" (%d of %d read)", read, len(rows))
	}
	if !ok {
		return format.Bytes(st.DbSize) + ", no quota reported (before etcd 3.6)" + some, nil, nil
	}
	numbers := map[string]float64{"storage_used_percent": share}
	percent := strconv.FormatFloat(share, 'f', 1, 64) + "%"
	if share < view.UsageWarn {
		return percent + " of " + format.Bytes(worst.DbSizeQuota) + " quota" + some, nil, numbers
	}
	on := ""
	if len(rows) > 1 {
		on = " on " + name(worstID)
	}
	text := percent + " of " + format.Bytes(worst.DbSizeQuota) + on + ", " + format.Bytes(worst.DbSizeInUse) + " in use" + some
	if share >= 100 {
		full := "storage is at its quota: writes are refused"
		if on != "" {
			full = name(worstID) + " is at its storage quota: writes are refused"
		}
		return text, []finding{{true, full}}, numbers
	}
	why := "storage at " + percent + " of its quota"
	if on != "" {
		why = "storage at " + percent + on
	}
	return text, []finding{{false, why}}, numbers
}

// spaceSteps are etcd's own commands for a NOSPACE alarm, in the order its
// maintenance guide gives them (etcd.io/docs, "Space quota"). Each takes the
// flags that reach this cluster. A defragment applies to the member it is sent
// to and blocks it while it runs, so it is one member at a time, or all of them
// with the cluster flag.
//
// The flags are etcdctl's and not rta's, which is why the one with two dashes is
// joined in: the scan that holds rta's messages to spellings every surface can
// act on reads any such word in a sentence as an rta flag.
const etcdctlCluster = "--cluster"

const spaceSteps = `# 1. the current revision
rev=$(etcdctl endpoint status -w json | grep -Eo '"revision":[0-9]*' | grep -Eo '[0-9].*')

# 2. compact away the old revisions
etcdctl compact $rev

# 3. defragment every member: it blocks a member while it rebuilds, so one at a time
etcdctl defrag
#    or all of them: etcdctl defrag ` + etcdctlCluster + `

# 4. disarm the alarm, and writes are accepted again
etcdctl alarm disarm
`

// storageTable is the endpoint's own backend: how large the database file is,
// how much of it is live data, and how close it is to the quota that stops
// writes.
//
// **A table rather than three more pairs in the status block, because a
// percentage in a KeyValue cannot be graded.** view.Pair carries a key and a
// string and nothing else — there are no column kinds in a KeyValue — and
// grading is the entire point of showing this one. `use %` declares
// view.KindUsage, the kind for a figure where 100 is a wall rather than a
// total, which is exactly what a backend quota is: etcd raises NOSPACE at it,
// then refuses every write while still answering reads, and that is the
// failure that looks like a healthy cluster from everywhere except here.
func storageTable(st *clientv3.StatusResponse) view.Table {
	t := view.Table{
		Columns: []view.Column{
			{Name: "Size", Kind: view.KindBytes},
			{Name: "In use", Kind: view.KindBytes},
			{Name: "Quota", Kind: view.KindBytes},
			{Name: "Use %", Kind: view.KindUsage},
		},
		Total: 1,
	}
	quota := view.Plain(quotaBytes(st.DbSizeQuota))
	if st.DbSizeQuota > 0 {
		quota = view.Bytes(st.DbSizeQuota)
	}
	use := view.Plain(quotaCell(st.DbSize, st.DbSizeQuota))
	if share, ok := quotaShare(st.DbSize, st.DbSizeQuota); ok {
		use = view.Number(use.Text, share)
	}
	t.Add(view.Bytes(st.DbSize), view.Bytes(st.DbSizeInUse), quota, use)
	return t
}

// quotaShare is how much of its backend quota a member's database file takes,
// as the percentage that is printed, and whether the server said enough to
// work one out.
//
// **DbSize, not DbSizeInUse.** The quota is checked against the physical file,
// so a database whose pages are mostly free still alarms; the difference
// between the two is what a defragment would give back, which is why the table
// prints both beside this.
//
// **A quota of zero is a server that did not report one, not a server without
// one.** dbSizeQuota arrived in etcd 3.6 and an older member answers the same
// StatusResponse with the field absent — while still having a quota, 2 GiB by
// default. Filling that blank with the default would grade a real number
// against an invented denominator, on the one screen somebody opens to find
// out whether they are near it. Nothing is reported instead, and the renderer
// paints a cell it cannot read neutral, which is the colour "this was not
// measured" is supposed to have.
//
// Rounded here, once, so that the number printed is the number graded: 89.96
// prints as "90.0%" and has to land in the band the renderer will put "90.0%"
// in, not the one the raw value falls in. `sys disk` carried exactly that bug
// — amber beside green about a single measurement — until it rounded first.
func quotaShare(dbSize, quota int64) (float64, bool) {
	if quota <= 0 || dbSize < 0 {
		return 0, false
	}
	return math.Round(float64(dbSize)/float64(quota)*1000) / 10, true
}

// quotaCell renders the graded cell, empty as every cell here is for a fact a
// member did not supply.
func quotaCell(dbSize, quota int64) string {
	share, ok := quotaShare(dbSize, quota)
	if !ok {
		return ""
	}
	return strconv.FormatFloat(share, 'f', 1, 64) + "%"
}

// quotaBytes is the denominator itself, blanked the same way for the same
// reason — a "0 B" quota would read like a cluster that can hold nothing.
func quotaBytes(quota int64) string {
	if quota <= 0 {
		return ""
	}
	return format.Bytes(quota)
}

// leaderText spells out the case a raw ID hides. A member reporting leader 0
// has no leader — it is mid-election or has lost quorum — and printing "0"
// looks like an ID rather than like the outage it is.
func leaderText(st *clientv3.StatusResponse) string {
	if st.Leader == 0 {
		return "NONE — this member has no leader, so the cluster is mid-election or has lost quorum"
	}
	if st.Leader == st.Header.MemberId {
		return hexID(st.Leader) + " (this member)"
	}
	return hexID(st.Leader)
}

// hexID renders a member ID the way etcdctl does, so an ID copied from here
// matches one copied from there.
func hexID(id uint64) string { return fmt.Sprintf("%x", id) }

// leaseID renders a lease ID the way etcdctl does, which is not the way it
// renders a member ID: %016x, zero-padded to sixteen digits. Put through
// hexID, a lease below 1<<60 lost its leading zero, and etcd issues those as
// a matter of course: the top two bytes of every ID it generates are the low
// two bytes of the granting member's ID, which begin with zeros for one
// member in eight once the sign bit is cleared. The same lease then read as
// two different strings in the two tools.
//
// It formats the signed ID the client hands over, as etcdctl formats it,
// rather than widening it first. Every lease etcd issues is positive, so the
// two forms agree on each of them; a negative one could only be an ID a
// client chose itself, and it now reads with its sign in both tools instead
// of as a two's complement only this one printed.
func leaseID(id int64) string { return fmt.Sprintf("%016x", id) }

func memberListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "etcd.member.list",
		Title:      "Members",
		Summary:    "Who is in this cluster, and how each one is reachable",
		Keywords:   []string{"peers", "nodes", "raft", "leader", "learner"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Member IDs, names and their client and peer URLs.\n\n" +
			"A member still learning the cluster's state has no name yet and is shown as " +
			"unstarted, which is the difference between a cluster mid-join and one with a " +
			"member that never came back.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *clientv3.Client) (view.View, error) {
				return memberTable(ctx, c, req)
			})
		},
	})
}

func memberTable(ctx context.Context, c *clientv3.Client, req plugin.Request) (view.Table, error) {
	resp, err := memberList(ctx, c)
	if err != nil {
		return view.Table{}, classify(err, req)
	}
	return memberListTable(resp.Members), nil
}

// memberListTable is split from the fetch so what a member's name and URLs
// are drawn as is assertable without a cluster.
//
// **A member's name and its URLs are whatever the member says they are.** The
// name is its own --name, never checked beyond being given, and a member
// publishes the URLs it advertises to the cluster itself, so a stranger who
// runs one — or a member that is compromised — chooses both, and what the
// table prints is drawn as plugin.ListedName draws a name so that an escape
// sequence or a newline in either is written out rather than drawn.
func memberListTable(members []*etcdserverpb.Member) view.Table {
	id, name := memberColumns("ID", members, func(m *etcdserverpb.Member) string { return m.Name })
	t := view.Table{Columns: []view.Column{
		id,
		name,
		{Name: "Client URLs"},
		{Name: "Peer URLs", Priority: 1},
		{Name: "State", Kind: view.KindStatus},
	}}
	for _, m := range members {
		// Started is no grade: the list says a member once joined, not that it
		// is up, which `member status` reads from the member itself.
		state, grade := "started", view.GradePlain
		if m.Name == "" {
			state, grade = "unstarted", view.GradeWarn
		}
		if m.IsLearner {
			state, grade = "learner", view.GradeRunning
		}
		t.Add(view.Plain(hexID(m.ID)), memberCell(m.Name),
			view.Plain(joinURLs(m.ClientURLs)), view.Plain(joinURLs(m.PeerURLs)), view.Status(state, grade))
	}
	t.Total = len(t.Rows)
	return t
}

// memberColumns are the two columns the members of rows are told by: the id,
// under the heading its table gives it, and the name.
//
// The name is what a person knows a member by, and the id a hash a short line
// can do without, while every name is one member's. A member that was added and
// has not joined has none yet, and those started without --name are all called
// default. Nothing else in such a row says which it is: it would be headed by a
// dash, or as the next one is, and the id `etcdctl member remove` takes would be
// the first thing given up. The ids then name every row.
func memberColumns[T any](id string, rows []T, name func(T) string) (view.Column, view.Column) {
	taken := map[string]bool{"": true}
	for _, r := range rows {
		n := name(r)
		if taken[n] {
			return view.Column{Name: id}, view.Column{Name: "Name", Kind: view.KindName}
		}
		taken[n] = true
	}
	return view.Column{Name: id, Role: view.RoleID}, view.Column{Name: "Name", Kind: view.KindName, Role: view.RoleTitle}
}

// memberCell is a member's name as a table holds it: drawn as a list of names
// draws one, and valued as the name itself, which is what a program reading
// the table takes. etcd leaves the name empty until a member has joined and
// caught up, and the cell is empty then: the member has no name to read, and a
// dash written for it here would be read as one.
func memberCell(name string) view.Cell {
	if name == "" {
		return view.Cell{}
	}
	return view.Name(name)
}

func joinURLs(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	listed := make([]string, len(urls))
	for i, u := range urls {
		listed[i] = plugin.ListedName(u)
	}
	return strings.Join(listed, ", ")
}

func leaseListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "etcd.lease.list",
		Title:    "Leases",
		Summary:  "Outstanding leases and how long each has left",
		Keywords: []string{"ttl", "expiry", "expire", "keepalive"},
		Examples: []plugin.Example{
			{Title: "the first fifty leases", Inputs: map[string]any{"limit": 50}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Every lease the cluster is holding, with its granted TTL and what remains.\n\n" +
			"Leases are how ephemeral keys die: a service that stops renewing loses its " +
			"registration when the lease expires. A lease with a long TTL and no renewals is " +
			"why a dead service is still in service discovery.\n\n" +
			"IDs and timings only, never the keys attached to them — the same read/write split " +
			"etcd.kv.list and etcd.kv.get draw.",
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *clientv3.Client) (view.View, error) {
				return leaseTable(ctx, c, req)
			})
		},
	}, plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "lease.list.limit", Default: 200, Min: 1, Max: mostLeases,
		Help: "how many leases to show"})
}

// mostLeases is the most one call lists, the bound of its limit.
const mostLeases = 10000

// leasesLeftOut says how many leases past the limit were not asked about, split
// from leaseTable so its wording is assertable without a cluster. A warning and
// not a row: a row standing in for them was a lease to whatever read the rows,
// and was counted beside them.
func leasesLeftOut(sf plugin.Surface, n, limit int) view.Error {
	hint := "raise " + sf.InputName("limit")
	if limit >= mostLeases {
		hint = strconv.Itoa(mostLeases) + " is the most one call lists"
	}
	return view.Error{Code: "etcd.lease.list.partial", Message: format.CountOf(n, "more lease") + " not shown", Hint: hint}
}

// leaseTimes is a lease's granted ttl and what remains of it, in the form every
// other duration here is written: format.Duration, "10m" and "1h30m", not
// time.Duration's "10m0s" and "1h30m0s", which nobody types and which carry
// a seconds figure that is never the answer. A lease the server reports no
// time left on is expired.
func leaseTimes(grantedSeconds, remainingSeconds int64) (granted, remaining string) {
	granted = format.Duration(time.Duration(grantedSeconds) * time.Second)
	if remainingSeconds <= 0 {
		return granted, "expired"
	}
	return granted, format.Duration(time.Duration(remainingSeconds) * time.Second)
}

func leaseTable(ctx context.Context, c *clientv3.Client, req plugin.Request) (view.View, error) {
	resp, err := c.Leases(ctx)
	if err != nil {
		return nil, classify(err, req)
	}
	limit := req.Int("limit")
	t := view.Table{Columns: []view.Column{
		{Name: "Lease"},
		{Name: "Granted TTL", Kind: view.KindDuration},
		{Name: "Remaining", Kind: view.KindDuration},
		{Name: "Keys", Kind: view.KindNumber},
	}}
	for i, l := range resp.Leases {
		if i == limit {
			// Named rather than dropped. There is no cursor to hand back —
			// Leases returns every ID in one response, and the cost being
			// bounded here is the one TimeToLive round trip each row needs —
			// so the honest thing is to say how many were not asked about.
			t.Warnings = append(t.Warnings, leasesLeftOut(req.Surface(), len(resp.Leases)-i, limit))
			break
		}
		// TimeToLive with WithAttachedKeys returns the count without the key
		// names, which is exactly the line this capability sits on: how many
		// things depend on this lease is a fact about the lease, and which
		// things they are is a fact about the keyspace.
		ttl, err := c.TimeToLive(ctx, l.ID, clientv3.WithAttachedKeys())
		if err != nil {
			return nil, classify(err, req)
		}
		t.Add(leaseRow(int64(l.ID), ttl.GrantedTTL, ttl.TTL, len(ttl.Keys))...)
	}
	// The leases there are, not the rows, which is what says how many the table
	// is part of.
	t.Total = len(resp.Leases)
	t.Empty = "no leases"
	return t, nil
}

// leaseRow is one lease's row, its two times valued in seconds, and an
// expired lease's time left as zero: the server reports -1 for it, which is
// no length of time, and a program asking which leases end within a minute
// should find the ones that already have.
func leaseRow(id, grantedSeconds, remainingSeconds int64, keys int) []view.Cell {
	granted, remaining := leaseTimes(grantedSeconds, remainingSeconds)
	return []view.Cell{
		view.Plain(leaseID(id)),
		view.Duration(granted, time.Duration(grantedSeconds)*time.Second),
		view.Duration(remaining, time.Duration(max(remainingSeconds, 0))*time.Second),
		view.Plain(strconv.Itoa(keys)),
	}
}
