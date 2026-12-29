package main

import (
	"strconv"
	"strings"
	"testing"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/this-is-tobi/rta/pkg/view"
)

// sized is the three members, each with its own status, the second's database
// file at size bytes of the fixtures' 2 GiB quota.
func sized(t *testing.T, size, inUse int64) (*clientv3.StatusResponse, []memberRow, leaderView) {
	t.Helper()
	st := statusOfJSON(t, statusLeader)
	rows, lead := rowsOf(t, memberListThree, map[uint64]string{
		idLeader: statusLeader, idFollower: statusFollower, idCutOff: statusFollower})
	for i := range rows {
		if rows[i].id == idFollower {
			rows[i].st.DbSize, rows[i].st.DbSizeInUse = size, inUse
		}
	}
	return st, rows, lead
}

// A full member raises the alarm for the whole cluster, so the one that was
// asked is not the one to grade alone.
func TestEveryMemberReadIsGradedAgainstItsOwnQuota(t *testing.T) {
	st, rows, lead := sized(t, 1_900_000_000, 3<<20)
	kv := compactOverview(st, rows, lead, "")
	if got, want := pair(kv, "storage"), "88.5% of 2.0 GiB on dbwp-oth-eh2, 3.0 MiB in use"; got != want {
		t.Errorf("storage = %q, want %q", got, want)
	}
	if got, want := pair(kv, "status"), "warn — storage at 88.5% on dbwp-oth-eh2"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got := rowGrade(kv, "storage"); got != view.GradeWarn {
		t.Errorf("storage is graded %q", got)
	}
	if kv.Numbers["storage_used_percent"] != 88.5 {
		t.Errorf("numbers = %v", kv.Numbers)
	}
	assertFitsATile(t, kv)

	st, rows, lead = sized(t, 100<<20, 1<<20)
	kv = compactOverview(st, rows, lead, "")
	if pair(kv, "status") != "ok" || pair(kv, "storage") != "4.9% of 2.0 GiB quota" || pair(kv, "to clear") != "" {
		t.Errorf("healthy: status %q, storage %q, rows %v", pair(kv, "status"), pair(kv, "storage"), kv.Pairs)
	}
}

func TestAStorageReadFromSomeMembersSaysHowMany(t *testing.T) {
	st := statusOfJSON(t, statusLeader)
	rows, lead := rowsOf(t, memberListThree, map[uint64]string{idLeader: statusLeader, idFollower: statusFollower})
	kv := compactOverview(st, rows, lead, "")
	if got, want := pair(kv, "storage"), "0.0% of 2.0 GiB quota (2 of 3 read)"; got != want {
		t.Errorf("storage = %q, want %q", got, want)
	}
}

// The alarm lists on every member's status, so it is one trouble and not one
// for the alarm, one for the storage and one for each member.
func TestANospaceAlarmIsOneTroubleWithTheStepsToClearIt(t *testing.T) {
	alarm := "memberID:" + strconv.FormatUint(idFollower, 10) + " alarm:NOSPACE "
	st, rows, lead := sized(t, 2<<30, 3<<20)
	st.Errors = []string{alarm}
	for i := range rows {
		rows[i].st.Errors = []string{alarm}
	}
	kv := compactOverview(st, rows, lead, "")
	if got, want := pair(kv, "to clear"), "compact, defrag, then alarm disarm"; got != want {
		t.Errorf("to clear = %q, want %q", got, want)
	}
	var graded []string
	for i, p := range kv.Pairs {
		if w := kv.Grade(i); p.Key != "status" && (w == view.GradeFail || w == view.GradeWarn) {
			graded = append(graded, p.Key)
		}
	}
	if strings.Join(graded, ",") != "alarms" {
		t.Errorf("graded rows = %v, want the alarm alone: %v", graded, kv.Pairs)
	}
	assertFitsATile(t, kv)
}

// Read down the members table, one full member was a failure of all three.
func TestAnAlarmIsOnTheRowOfTheMemberItIsAbout(t *testing.T) {
	alarm := "memberID:" + strconv.FormatUint(idFollower, 10) + " alarm:NOSPACE "
	_, rows, lead := sized(t, 2<<30, 3<<20)
	for i := range rows {
		rows[i].st.Errors = []string{alarm}
	}
	health := func() map[uint64]string {
		out := map[uint64]string{}
		table := membersTable(rows, lead)
		for i, r := range rows {
			out[r.id] = table.Rows[i][len(table.Columns)-1]
		}
		return out
	}
	if got := health(); got[idLeader] != "ok" || got[idFollower] != "fail — NOSPACE alarm" || got[idCutOff] != "ok" {
		t.Errorf("health = %v, want the full member's alone to fail", got)
	}
	for i := range rows {
		if rows[i].id == idFollower {
			rows[i].st, rows[i].why = nil, "no answer within 2s"
		}
	}
	if got, want := health()[idLeader], "fail — NOSPACE alarm on "+hexID(idFollower); got != want {
		t.Errorf("health = %q, want %q where the member itself does not answer", got, want)
	}
}

func TestAMemberNamedLikeAGradeDoesNotColourTheLeaderRow(t *testing.T) {
	st := statusOfJSON(t, statusLeader)
	rows, lead := rowsOf(t, strings.ReplaceAll(memberListThree, `"dbwp-oth-eh1"`, `"fail"`), map[uint64]string{
		idLeader: statusLeader, idFollower: statusFollower, idCutOff: statusFollower})
	kv := compactOverview(st, rows, lead, "")
	if got := rowGrade(kv, "leader"); got != view.GradePlain {
		t.Errorf("leader %q is graded %q", pair(kv, "leader"), got)
	}
}

func rowGrade(kv view.KeyValue, key string) view.Grade {
	for i, p := range kv.Pairs {
		if p.Key == key {
			return kv.Grade(i)
		}
	}
	return ""
}

// The commands are the vendor's (etcd.io/docs/v3.6/op-guide/maintenance), in
// its order: the revision, compaction, defragmentation, then the alarm.
func TestTheDetailNamesTheVendorsStepsInOrder(t *testing.T) {
	full := healthyMember(1, "a", 1)
	full.status.Errors = []string{"memberID:1 alarm:NOSPACE "}
	v, _ := overviewAt(t, startCluster(t, []*fakeMember{full}), map[string]any{"detail": true})
	var body string
	for _, s := range v.(view.Sections).Items {
		if s.ID == "clear-the-alarm" || s.Title == "clear the alarm" {
			body = s.View.(view.Text).Body
		}
	}
	at := -1
	for _, step := range []string{"rev=$(etcdctl endpoint status", "etcdctl compact $rev", "etcdctl defrag", "etcdctl alarm disarm"} {
		i := strings.Index(body, step)
		if i <= at {
			t.Fatalf("%q is missing or out of order in:\n%s", step, body)
		}
		at = i
	}
}
