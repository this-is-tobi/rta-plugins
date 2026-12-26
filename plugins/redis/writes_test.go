package main

import (
	"slices"
	"testing"
	"time"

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
	if got := gradeOfRow(kv, "persistence"); got != view.GradeFail {
		t.Errorf("persistence is graded %q, want fail", got)
	}
	assertFitsATile(t, kv)
}

func TestAWorkingAOFIsNotGraded(t *testing.T) {
	kv, _ := compactOf(t, healthyInfo(nil, "aof_last_write_status:ok"), ":0\r\n")
	if got := pairValue(kv, "status"); got != "ok" {
		t.Errorf("status = %q", got)
	}
	if got := gradeOfRow(kv, "persistence"); got == view.GradeFail || got == view.GradeWarn {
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
	for row, want := range map[string]view.Grade{"memory": view.GradeWarn, "clients": view.GradeWarn, "persistence": view.GradeFail} {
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

func gradeOfRow(kv view.KeyValue, key string) view.Grade {
	for i, p := range kv.Pairs {
		if p.Key == key {
			return kv.Grade(i)
		}
	}
	return ""
}

// A save under way is neither good nor bad yet, and a server that is reading its
// dataset back serves nothing until it has: none of these words grades itself.
func TestAPersistenceStatusThatIsNotOkOrErrIsGraded(t *testing.T) {
	table := persistenceTable(parseInfo("rdb_bgsave_in_progress:1\r\naof_enabled:1\r\n"+
		"aof_rewrite_in_progress:1\r\naof_last_write_status:ok\r\nloading:1\r\n"), time.Now())
	for column, want := range map[string]view.Grade{"RDB status": view.GradeRunning,
		"AOF status": view.GradeRunning, "AOF write": view.GradeOK, "Loading": view.GradeWarn} {
		i := slices.IndexFunc(table.Columns, func(c view.Column) bool { return c.Name == column })
		if got := table.Grade(0, i); got != want {
			t.Errorf("%s is graded %q, want %q", column, got, want)
		}
	}
}
