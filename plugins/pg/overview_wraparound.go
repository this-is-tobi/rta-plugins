package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// How near the server is to refusing writes because nothing has frozen its oldest
// rows: the one failure of PostgreSQL that arrives over months, stops every write at
// once, and takes hours of vacuum to come back from.
//
// Transaction ids and multixacts are two counters of 32 bits, each compared around a
// circle, so an id is only ever "older" than the 2^31-1 that follow it. A row whose id
// falls out of that half would be read as one from the future, and the server stops
// handing ids out before it can happen ("Preventing Transaction ID Wraparound
// Failures", in the chapter on routine vacuuming). The multixacts are counted and
// refused by the same arithmetic, and a server of few transactions and many shared row
// locks gets there on them alone.
const (
	idsApart = 1<<31 - 1

	// idsRefused is where the server stops: it "will refuse to assign new XIDs once
	// there are fewer than three million transactions left until wraparound". It was one
	// million before PostgreSQL 14, a difference of a tenth of a percent, so one figure
	// serves.
	idsRefused = idsApart - 3_000_000

	// idsFail is where the server itself starts to warn, in its log and to the client,
	// on every id it hands out. PostgreSQL 19 warns from a hundred million left and the
	// releases before it from forty; the wider of the two is used on all of them, since
	// the distance is needed for the vacuum to finish in and that is the same work on
	// each.
	idsFail = idsApart - 100_000_000

	// idsWarn is the default of vacuum_failsafe_age and of its multixact twin, the age
	// at which VACUUM drops everything else it does to freeze rows in time, which the
	// documentation calls a strategy of last resort.
	//
	// **It is not autovacuum_freeze_max_age**, 200 million by default, where a vacuum is
	// forced: every table of every healthy server gets there again and again, and a
	// warning there is a warning about a server that is doing its job. By the last
	// resort that vacuum has had 1.4 billion ids to finish in, and has not. The default
	// is used and not the server's own setting, which an operator lowers to have VACUUM
	// hurry sooner and raises to have it hurry later, neither of which moves the end.
	idsWarn = 1_600_000_000
)

// idCounter is one of the two counters: the database it is oldest in, how old, and the
// age at which a vacuum of it is forced. The rest is what the page says of each: a
// server out of transaction ids starts no transaction that writes, and one out of
// multixacts refuses only the row locks that several transactions share; a slot holds
// back the first and not the second.
type idCounter struct {
	what, short, stops, frees string

	database       string
	age, freezeMax int64
}

// share is how much of the way to the refusal is gone, floored so that the last
// percent is never said before it is there. A server that has stopped is at a hundred
// and not past it, since the oldest an id can be is a tenth of a percent further.
func (c idCounter) share() int64 { return c.age * 100 / idsRefused }

// warnsFrom is idsWarn, or later on a server whose vacuum is forced later still: the
// server holds its own last resort to no less than 105% of autovacuum_freeze_max_age,
// so that a vacuum that was only just forced is not one that is late, and the same
// margin is kept here.
func (c idCounter) warnsFrom() int64 { return max(idsWarn, c.freezeMax+c.freezeMax/20) }

func (c idCounter) grade() view.Grade {
	switch {
	case c.age >= idsFail:
		return gradeFail
	case c.age >= c.warnsFrom():
		return gradeWarn
	}
	return ""
}

// in names the database on the glance, once there is a percent to be in one.
func (c idCounter) in() string {
	if c.share() == 0 {
		return ""
	}
	return " (" + plugin.ListedName(c.database) + ")"
}

type wraparoundFacts struct {
	xids, multixacts idCounter
}

func newWraparound() wraparoundFacts {
	return wraparoundFacts{
		xids: idCounter{what: "transaction ids", short: "xids", stops: "writes",
			frees: "commit or roll back old prepared transactions, end long-running ones, drop old replication slots, then VACUUM in "},
		multixacts: idCounter{what: "multixacts", short: "multixacts", stops: "shared row locks",
			frees: "commit or roll back old prepared transactions, end long-running ones, then VACUUM in "},
	}
}

// wraparoundSQL reads both ages from the catalogue every role may read, so it costs a
// row per database and no table is looked at. The age of a database is that of its
// oldest table, and the server counts from the oldest database.
//
// A database whose DROP was interrupted is left out (datconnlimit -2), as the server
// leaves it out: it can never be vacuumed, and holds nothing back. A template counts,
// and is named only where no other database is as old, because an operator looks for
// the one they made first.
const wraparoundSQL = `
	with d as (
		select datname, datistemplate, age(datfrozenxid)::bigint as xids, mxid_age(datminmxid)::bigint as multixacts
		from pg_database
		where datconnlimit <> -2
	)
	select (select datname from d order by xids desc, datistemplate, datname limit 1),
	       (select max(xids) from d),
	       current_setting('autovacuum_freeze_max_age')::bigint,
	       (select datname from d order by multixacts desc, datistemplate, datname limit 1),
	       (select max(multixacts) from d),
	       current_setting('autovacuum_multixact_freeze_max_age')::bigint`

func readWraparound(ctx context.Context, conn querier) (wraparoundFacts, error) {
	w := newWraparound()
	err := conn.QueryRow(ctx, wraparoundSQL).Scan(&w.xids.database, &w.xids.age, &w.xids.freezeMax,
		&w.multixacts.database, &w.multixacts.age, &w.multixacts.freezeMax)
	return w, err
}

// worse is the two counters with the one that is further along first: by its grade,
// and then by how much of it is gone, since each warns by a setting of its own.
func (w wraparoundFacts) worse() (first, second idCounter) {
	x, m := w.xids, w.multixacts
	if by := severity(m.grade()) - severity(x.grade()); by > 0 || by == 0 && m.share() > x.share() {
		return m, x
	}
	return x, m
}

// line is the glance's row and the finding it adds.
func (w wraparoundFacts) line(found *view.Verdict) view.Pair {
	first, second := w.worse()
	why := fmt.Sprintf("%d%% of %s used in %s", first.share(), first.what, plugin.ListedName(first.database))
	switch first.grade() {
	case gradeFail:
		found.Fail(why + ", " + first.stops + " are refused at 100%")
	case gradeWarn:
		found.Warn(why + ", vacuum is not keeping up")
	}
	return view.Pair{Key: "wraparound", Figure: "wraparound_used_percent", Status: first.grade(),
		Value: fmt.Sprintf("%s %d%% used%s, %s %d%%%s", first.short, first.share(), first.in(),
			second.short, second.share(), second.in())}
}

func (w wraparoundFacts) numbers(into map[string]float64) {
	first, _ := w.worse()
	into["wraparound_used_percent"] = float64(first.share())
	into["xids_used_percent"] = float64(w.xids.share())
	into["multixacts_used_percent"] = float64(w.multixacts.share())
}

// section is the two counters on the page: the ids themselves, where a vacuum is
// forced, and, only where one of them is late, what brings it back.
func (w wraparoundFacts) section(recovering bool) view.KeyValue {
	var pairs []view.Pair
	for _, c := range []idCounter{w.xids, w.multixacts} {
		pairs = append(pairs, view.Pair{Key: c.what, Status: c.grade(),
			Value: fmt.Sprintf("%s of %s used, %d%% (%s); a vacuum is forced at %s", grouped(c.age), grouped(idsRefused),
				c.share(), plugin.ListedName(c.database), grouped(c.freezeMax))})
	}
	first, _ := w.worse()
	if first.grade() != "" {
		// In the documentation's order: a vacuum cannot freeze what an open transaction,
		// a prepared one or a slot still holds, and run first it does its work for
		// nothing.
		advice := first.frees + plugin.ListedName(first.database)
		if recovering {
			advice += ", all of it on the primary"
		}
		pairs = append(pairs, view.Pair{Key: "to do", Value: advice})
	}
	return view.KeyValue{Pairs: pairs}
}

// grouped writes a count of ids with its thousands apart: at ten digits the eye cannot
// tell 214 million from 2.1 billion.
func grouped(n int64) string {
	digits := strconv.FormatInt(n, 10)
	for at := len(digits) - 3; at > 0; at -= 3 {
		digits = digits[:at] + "," + digits[at:]
	}
	return digits
}
