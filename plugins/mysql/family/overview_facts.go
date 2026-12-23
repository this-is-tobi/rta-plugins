package family

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What the overview's compact form is made of beyond the replication facts,
// each as a small function of its own so that a part that cannot be read costs
// its rows and not the page.

// clock is the moment an uptime is measured against, a variable so that a test
// can say what time it is.
var clock = time.Now

// upSince is when a server started and how long ago that was, the pair a
// reader wants from "what changed": a restart or a failover is the first
// answer, and it is the date that matches it to a log. The server says how long
// it has been up and not when it started, so the start is that far back from
// now, to the minute: to the second it moved on every refresh of a tile.
func upSince(up time.Duration) string {
	return clock().Add(-up).UTC().Truncate(time.Minute).Format("2006-01-02 15:04 UTC") + " (" + format.Uptime(up) + ")"
}

// connectionsWarn and connectionsFail are the shares of max_connections taken
// at which the overview warns and fails. Rules of thumb: past the first a deploy
// or a retry storm exhausts the rest, and past the second what is left is what
// the one connection reserved for an administrator is, so an ordinary account
// is about to be refused.
const (
	connectionsWarn = 85
	connectionsFail = 95
)

// **Threads_running counts the session that is counting**, so an idle server
// said 1, and 2 with the event scheduler on, which is MySQL's default: its thread
// is running for as long as it waits. The overview leaves both out, as pg.overview
// leaves out its own session, and says nothing when no other thread is running.
func (i serverInfo) othersRunning() int64 {
	own := int64(1)
	if i.scheduler {
		own++
	}
	return max(i.running-own, 0)
}

// share is how much of max_connections is taken, floored so that a server at
// 94.9% never reads as the 95% that fails.
func (i serverInfo) share() int64 {
	if i.maxConns <= 0 {
		return 0
	}
	return i.threads * 100 / i.maxConns
}

// connectionsRow is how many of the connections are taken, with the share once it is
// one worth a warning, and what the server remembers: how many it has turned away for
// want of one, and the most there ever were at once.
//
// **What it remembers is said and not graded.** Both are counted since the server
// started and carry no date, so a burst of last month would keep the row amber until
// the next restart, long after max_connections was raised for it. They are what says,
// beside a quiet 12 of 151, that it was not always so.
func (i serverInfo) connectionsRow(found *verdict, numbers map[string]float64) view.Pair {
	row := view.Pair{Key: "connections", Value: fmt.Sprintf("%d of %d", i.threads, i.maxConns), Figure: "connections_used_percent"}
	share := i.share()
	why := fmt.Sprintf("%d%% of max_connections", share)
	switch {
	case share >= connectionsFail:
		row.Status = gradeFail
		found.Fail(why)
	case share >= connectionsWarn:
		row.Status = gradeWarn
		found.Warn(why)
	}
	if row.Status != "" {
		row.Value += fmt.Sprintf(", %d%%", share)
	}
	if i.refused > 0 {
		row.Value += fmt.Sprintf(", %d refused since start", i.refused)
	}
	if i.peak > 0 {
		row.Value += fmt.Sprintf(", peak %d", i.peak)
	}
	numbers["connections_used_percent"] = float64(share)
	numbers["connections"] = float64(i.threads)
	numbers["max_connections"] = float64(i.maxConns)
	// The connection that asks is one, so no peak is a server that does not count it.
	if i.peak > 0 {
		numbers["peak_connections"] = float64(i.peak)
		numbers["refused_connections"] = float64(i.refused)
	}
	return row
}

func (i serverInfo) lockWaitsText() string {
	if i.lockWaits == 0 {
		return "none"
	}
	return format.Count(int(i.lockWaits), "transaction", "transactions") + " waiting on a row lock"
}

// loadText is the row for what the server is doing now: the threads other than
// this one that are running a statement, and the statements that took longer
// than long_query_time. The slow ones are a count since the server started, and
// say so, since a counter that is not dated reads as a rate.
func (i serverInfo) loadText() string {
	var parts []string
	if n := i.othersRunning(); n > 0 {
		parts = append(parts, format.Count(int(n), "thread", "threads")+" running")
	}
	if i.slowQueries > 0 {
		parts = append(parts, format.Count(int(i.slowQueries), "slow query", "slow queries")+" since start")
	}
	return strings.Join(parts, ", ")
}

// serverText is the server as a reader names it: the address it was reached at,
// then what answered. A version string that already carries the flavour's name
// is not given it twice.
func serverText(address string, i serverInfo) string {
	what := i.version
	if !strings.Contains(strings.ToLower(i.version), strings.ToLower(i.flavour)) {
		what = i.flavour + " " + i.version
	}
	return address + " · " + what
}

// The two words a row or the status line is graded by.
const (
	gradeWarn = "warn"
	gradeFail = "fail"
)

// valueWidth is how much of a line the value of a row has at 80 columns beside
// the longest key of the compact form (`replication`, `connections`) and the
// two spaces after it.
const valueWidth = 66

var parenthetical = regexp.MustCompile(` \([^)]*\)`)

// fit makes words one line: whole when they fit, then without the parentheses
// that explain a number, then cut with an ellipsis. A row that wraps is a row
// the tile does not have.
func fit(text string, width int) string {
	if len([]rune(text)) <= width {
		return text
	}
	text = parenthetical.ReplaceAllString(text, "")
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	n := max(width-1, 1)
	cut := string(runes[:n])
	if runes[n] != ' ' {
		if i := strings.LastIndex(cut, " "); i > width/2 {
			cut = cut[:i]
		}
	}
	return strings.TrimRight(cut, " ,;:—") + "…"
}

// graded is a row that declares its grade and does not spend its first words on it: a
// tile has some twenty columns for a value, and "fail — " is a third of them beside a
// colour that says the same. What it adds to the verdict is the first of its reasons,
// without the explanation after its dash, which the row itself has.
func graded(key, grade, body string, found *verdict) view.Pair {
	first, _, _ := strings.Cut(body, "; ")
	first, _, _ = strings.Cut(first, " — ")
	why := fit(key+": "+first, valueWidth-len(grade+" — "))
	if grade == gradeFail {
		found.Fail(why)
	} else {
		found.Warn(why)
	}
	return view.Pair{Key: key, Value: fit(body, valueWidth), Status: grade}
}

// gradedFacet is a facet as one row. A healthy one says okBody and has no grade, since
// the line above it says ok once for all of them; one that is not says its reasons and
// leaves the role out, since a reader whose replica has stopped wants the thread and
// not the name of its source.
func gradedFacet(key string, f facet, okBody string, found *verdict) view.Pair {
	switch f.status {
	case "ok", "none":
		return view.Pair{Key: key, Value: fit(okBody, valueWidth), Status: view.StatusPlain}
	case gradeWarn, gradeFail:
		return graded(key, f.status, firstSet(f.short, f.detail), found)
	}
	return graded(key, gradeWarn, join(": ", f.role, f.detail), found)
}

// withoutCluster is the state as the replication row reads it: the clustering
// layer has a row of its own.
func (st state) withoutCluster() state {
	st.clusterElsewhere = st.cluster.facet != nil || st.unread[sectionCluster] != nil
	st.cluster = clusterPart{}
	unread := make(map[section]*view.Error, len(st.unread))
	for s, e := range st.unread {
		if s != sectionCluster {
			unread[s] = e
		}
	}
	st.unread = unread
	return st
}

// verdict is what the rows have found and what the account is not shown.
//
// **What is hidden is said and not graded.** An application's account has neither
// REPLICATION CLIENT nor PROCESS and should not, so an amber tile over one is amber for
// good, with nothing for anybody to do: it teaches the reader to look past the colour.
// Nor is it ok, which would be a verdict about a replica nobody could see. So the line
// opens with a word that has no colour, and only where nothing that was read is wrong.
// A read that failed for any other reason is a warning, as everywhere.
type verdict struct {
	view.Verdict
	hidden []string
}

const hiddenFromAccount = "hidden from this account"

func (v verdict) line() view.Pair {
	if !v.OK() || len(v.hidden) == 0 {
		return v.Line()
	}
	return view.StatusLine("partial", fit(strings.Join(v.hidden, ", ")+" "+hiddenFromAccount, valueWidth-len("partial — ")))
}

// denied is whether a part was refused for want of a privilege.
func (st state) denied(s section) bool {
	e := st.unread[s]
	return e != nil && strings.HasSuffix(e.Code, ".replication.denied")
}

func (st state) needs(s section) string {
	return hiddenFromAccount + " (needs " + engine.privilegeFor(s, st.version) + ")"
}

// unreadPart is a row whose part could not be read, or is not the account's to read,
// with the reason.
func unreadPart(key string, st state, s section, found *verdict) view.Pair {
	if st.denied(s) {
		found.hidden = append(found.hidden, key)
		return view.Pair{Key: key, Value: st.needs(s)}
	}
	found.Unread(key)
	return view.Pair{Key: key, Value: view.CouldNotRead(st.unread[s].Message)}
}

// replicationRowOf is the whole of replication as one row.
//
// The binary log has a privilege of its own on MariaDB, so an account may be shown the
// threads of a replica and not that: what was read is then the row, with what was not
// after it, and it warns only for what is wrong with a thread.
func replicationRowOf(st state, found *verdict) view.Pair {
	if st.unread[sectionReplica] != nil {
		return unreadPart("replication", st, sectionReplica, found)
	}
	st = st.withoutCluster()
	worst := 0
	channels := make([]channelRow, len(st.channels))
	for i, c := range st.channels {
		channels[i] = assessChannel(c)
		worst = max(worst, rank(channels[i].status))
	}
	f := summarise(st, channels)
	body := join(", ", f.role, f.brief)
	if worst == 0 && st.denied(sectionBinlog) {
		found.hidden = append(found.hidden, string(sectionBinlog))
		return view.Pair{Key: "replication", Value: fit(body+"; "+string(sectionBinlog)+" "+st.needs(sectionBinlog), valueWidth),
			Status: view.StatusPlain}
	}
	return gradedFacet("replication", f, body, found)
}

// clusterRowOf is the row for a clustering layer, and nil where none is
// configured: only a Galera node or a Group Replication member has one.
func clusterRowOf(st state, found *verdict) *view.Pair {
	var row view.Pair
	switch {
	case st.unread[sectionCluster] != nil:
		row = unreadPart("cluster", st, sectionCluster, found)
	case st.cluster.facet != nil:
		row = gradedFacet("cluster", *st.cluster.facet, st.cluster.facet.detail, found)
	default:
		return nil
	}
	return &row
}
