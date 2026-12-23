package main

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The fields are INFO's persistence section (redis.io/docs/latest/commands/info):
// aof_last_write_status and rdb_last_bgsave_status are "ok" or "err".
func TestAFailedAOFWriteIsAFailureAndTheRowSaysItFirst(t *testing.T) {
	kv, _ := compactOf(t, healthyInfo(nil, "aof_last_write_status:err"), ":0\r\n")
	if got, want := pairValue(kv, "status"), "fail — the last AOF write failed"; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
	if got, want := pairValue(kv, "persistence"), "AOF write failed · RDB ok 6m 0s ago, AOF rewrite ok"; got != want {
		t.Errorf("persistence = %q, want %q", got, want)
	}
	if got := gradeOfRow(kv, "persistence"); got != "fail" {
		t.Errorf("persistence is graded %q, want fail", got)
	}
	assertFitsATile(t, kv)
}

func TestAWorkingAOFIsNotGraded(t *testing.T) {
	kv, _ := compactOf(t, healthyInfo(nil, "aof_last_write_status:ok"), ":0\r\n")
	if got := pairValue(kv, "status"); got != "ok" {
		t.Errorf("status = %q", got)
	}
	if got := gradeOfRow(kv, "persistence"); got == "fail" || got == "warn" {
		t.Errorf("persistence is graded %q", got)
	}
}

// With the AOF off, a last write status left from before is nobody's write.
func TestAnAOFThatIsOffIsNotJudgedByItsLastWrite(t *testing.T) {
	kv, _ := compactOf(t, healthyInfo(map[string]string{"aof_enabled": "0"}, "aof_last_write_status:err"), ":0\r\n")
	if got := pairValue(kv, "status"); got != "ok" {
		t.Errorf("status = %q", got)
	}
}

func TestEachTroubledRowDeclaresItsGrade(t *testing.T) {
	kv, _ := compactOf(t, healthyInfo(map[string]string{
		"used_memory": "966367641", "maxmemory_policy": "noeviction", "connected_clients": "9870",
		"rdb_last_bgsave_status": "err",
	}), ":0\r\n")
	for row, want := range map[string]string{"memory": "warn", "clients": "warn", "persistence": "fail"} {
		if got := gradeOfRow(kv, row); got != want {
			t.Errorf("%s is graded %q, want %q", row, got, want)
		}
	}
}

func TestTheOverviewGivesAProgramTheFiguresOfItsRows(t *testing.T) {
	kv, _ := compactOf(t, healthyInfo(nil), ":0\r\n")
	if kv.Numbers["used_memory_percent"] != 68.4 || kv.Numbers["connected_clients"] != 212 {
		t.Errorf("numbers = %v", kv.Numbers)
	}
}

func gradeOfRow(kv view.KeyValue, key string) string {
	for i, p := range kv.Pairs {
		if p.Key == key {
			return kv.GradeWord(i)
		}
	}
	return ""
}
