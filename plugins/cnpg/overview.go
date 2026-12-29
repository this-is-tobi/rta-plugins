package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// cnpg.overview is the clusters of a scope as one answer: whether they are all right, and
// whether they could be got back. It is what cnpg.list reads, counted.
//
// **Everything it grades is a finding of a cluster, in the finding's word and with its
// grade** (findings.go), and a cluster is healthy here when its row in the list is ok. A
// threshold of its own would be a cluster that is fine on the dashboard and wrong on the
// page it opens, or the other way round.

const (
	// overviewLines is the most lines the page has: what a dashboard tile shows of it
	// without cutting any. The findings are what is folded to keep to it (troubleLines),
	// since every other line is there once.
	overviewLines = 8
	// lineRoom and keyRoom are the widths a value and a key are cut at, which with the two
	// cells between them are the 80 columns of a line. Every line leads with what it is
	// there to say, so what is cut is the end of a list of names or of a reason.
	lineRoom = 60
	keyRoom  = 18
	// attentionSection is the section of the rows, which the keys on them name.
	attentionSection = "attention"

	notHealthyFigure   = "clusters_not_healthy"
	readyFigure        = "instances_ready"
	oldestBackupFigure = "oldest_backup_age_seconds"
)

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID: "cnpg.overview", Title: "Postgres health",
		Summary:  "Every CloudNativePG cluster at a glance: what is wrong, and how old the backups are",
		Keywords: []string{"postgres", "postgresql", "summary", "health", "dashboard", "databases"},
		Examples: []plugin.Example{
			{Title: "every cluster in every namespace", Inputs: map[string]any{"all-namespaces": true}},
			{Title: "the clusters of two namespaces", Inputs: map[string]any{"namespace": []string{"production", "staging"}}},
		},
		Safety: plugin.Read, Idempotent: true, Detailed: true,
		Description: "At most eight lines, a line with nothing to say left out. `status` is ok, or warn or fail with the worst " +
			"finding and the cluster that has it (`fail — primary: app-db, and 2 more findings`), or `being set up` where " +
			"nothing is wrong and a cluster is in its first 15 minutes. `clusters` is how many there are and how many are not " +
			"healthy, which is every one cnpg.list grades warn or fail. `instances` is there when some are not ready. Then a line " +
			"for each finding cnpg.status lists under Needs attention, by its name there, with the cluster that has it or how " +
			"many do, the worst first, and those there is no line left for together under `findings`. `last backup` is the oldest " +
			"of the clusters' last good backups, with its cluster. `backups` is the clusters that have none, `not configured` or " +
			"`never`, those whose last attempt failed since, `failing`, and those nothing is wrong with that have none to show: " +
			"`none yet` on a new one, `not recorded` where a plugin's record was not read. " +
			"A name found nowhere and a namespace that cannot be read are lines, and the status is then not ok. No clusters is " +
			"an answer, and no failure. `detail` adds the clusters that are not ok, as the rows of cnpg.list.\n\n" +
			"It costs what cnpg.list costs for the same scope and nothing for each cluster: one `kubectl get` in each namespace, " +
			"or one call for `all-namespaces`, and one more of the ObjectStores in each with a cluster the barman-cloud plugin backs up. " +
			"`namespace` and `cluster` are lists of at most 30 and narrow it as they do there: none reads the context's own " +
			"namespace, and several clusters are filtered from the namespace's whole list. " +
			listsBelongInTheCall + " No pods, exec or logs.",
		Agent: "`status` is ok, `being set up`, or warn or fail with the worst finding and its cluster. Then how many " +
			"clusters and how many not healthy, instances ready when some are not, a line for each finding with the cluster or " +
			"how many have it, `last backup`, the oldest of the last good ones, and `backups`, the clusters with none or whose " +
			"last attempt failed. `detail` adds the rows of the clusters that are not ok; cnpg.status has the reasons of one. " +
			"`namespace` and `cluster` are arrays of at most 30: one call for each namespace, the context's own when none is " +
			"named, `all-namespaces` for every one. A namespace not read or a name not found is a line, and never ok.",
		Inputs: []plugin.Field{
			clustersField("only these clusters — every cluster of the namespaces when omitted"),
			namespacesField(),
			allNamespacesField(),
		},
		Actions: listKeys(attentionSection),
		Run:     runOverview,
	})
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	r, verr := readClusters(ctx, req)
	if verr != nil {
		return nil, verr
	}
	f := fleetOf(r)
	if !req.Bool("detail") {
		return f.page(), nil
	}
	sections := []view.Section{{ID: "clusters", Title: "Clusters", View: f.page()}}
	if t := f.toLookAt(); len(t.Rows) > 0 {
		sections = append(sections, view.Section{ID: attentionSection, Title: "Clusters to look at", View: t})
	}
	return view.Sections{Items: sections}, nil
}

// fleet is the clusters of a call and what is wrong with them.
type fleet struct {
	clusterReading
	members []member
	// troubles is the findings by their word, the worst first, and graded is how many
	// findings of each grade there are, a cluster's two of one word being two.
	troubles []trouble
	graded   map[view.Grade]int
}

// member is a cluster of a fleet, under the name that tells it from the others, and how
// it stands on its own page.
type member struct {
	cluster
	name    string
	verdict view.Pair
}

// trouble is one word of the findings and the clusters that have it.
type trouble struct {
	what string
	// grade is the worst it has in any of them, and why is the finding of the first.
	grade view.Grade
	why   string
	// of is the clusters, those it is as bad for as grade says first, and worst how
	// many those are.
	of    []string
	worst int
}

func fleetOf(r clusterReading) fleet {
	f := fleet{clusterReading: r, graded: map[view.Grade]int{}}
	for _, c := range r.clusters() {
		m := member{cluster: c, name: c.Metadata.Name, verdict: c.verdict(func(f finding) string { return f.what })}
		// Two clusters of two namespaces may share a name, and in one the namespace is
		// the question that was asked (leading).
		if r.asked.wide() {
			m.name = c.Metadata.Namespace + "/" + c.Metadata.Name
		}
		f.members = append(f.members, m)
	}
	for _, grade := range gradeOrder {
		for _, m := range f.members {
			for _, found := range m.findings(pointers{}) {
				if found.grade == grade {
					f.graded[grade]++
					f.note(found, m.name)
				}
			}
		}
	}
	slices.SortStableFunc(f.troubles, func(a, b trouble) int {
		if a.grade != b.grade {
			return slices.Index(gradeOrder, a.grade) - slices.Index(gradeOrder, b.grade)
		}
		return readAt(a.what) - readAt(b.what)
	})
	return f
}

// note adds a finding of the cluster called name to the trouble of its word. The findings
// come the worst first, so the first of a word has the grade of all of it.
func (f *fleet) note(found finding, name string) {
	at := slices.IndexFunc(f.troubles, func(t trouble) bool { return t.what == found.what })
	if at < 0 {
		at = len(f.troubles)
		f.troubles = append(f.troubles, trouble{what: found.what, grade: found.grade, why: found.why})
	}
	t := &f.troubles[at]
	if slices.Contains(t.of, name) {
		return
	}
	t.of = append(t.of, name)
	if found.grade == t.grade {
		t.worst++
	}
}

// trouble is the one of that word, and whether there is one.
func (f fleet) trouble(what string) (trouble, bool) {
	at := slices.IndexFunc(f.troubles, func(t trouble) bool { return t.what == what })
	if at < 0 {
		return trouble{}, false
	}
	return f.troubles[at], true
}

// standing is the names of the clusters whose verdict is one of the grades.
func (f fleet) standing(grades ...view.Grade) []string {
	var out []string
	for _, m := range f.members {
		if slices.Contains(grades, m.verdict.Status) {
			out = append(out, m.name)
		}
	}
	return out
}

// line is a line of the page, in the room there is for one. Its words are partly the
// operator's, or a name somebody chose, so its grade is declared and never read off them.
func line(key, value string, grade view.Grade) view.Pair {
	return view.Pair{Key: format.Clip(oneLine(key), keyRoom), Value: format.Clip(oneLine(value), lineRoom), Status: grade}
}

// lineGrade is a finding's grade for a line. A note is no trouble, and a line that is
// there for what it counts is not one for having it.
func lineGrade(g view.Grade) view.Grade {
	if g == view.GradeInfo {
		return view.GradePlain
	}
	return g
}

// page is the compact page, which `detail` opens with too.
func (f fleet) page() view.KeyValue {
	numbers := f.numbers()
	pairs := []view.Pair{f.verdict()}
	switch {
	case len(f.members) > 0:
		value := strconv.Itoa(len(f.members))
		if n := len(f.standing(view.GradeFail, view.GradeWarn)); n > 0 {
			value += ", " + strconv.Itoa(n) + " not healthy"
		}
		if n := len(f.standing(view.GradeRunning)); n > 0 {
			value += ", " + strconv.Itoa(n) + " " + beingSetUp
		}
		p := line("clusters", value, view.GradePlain)
		p.Figure = figureIn(numbers, notHealthyFigure)
		pairs = append(pairs, p)
	case f.answered() && len(f.missing()) == 0:
		// The one value that is not cut: it ends in the call that finds the clusters
		// somebody has elsewhere, and there is nothing else on the page.
		pairs = append(pairs, view.Pair{Key: "clusters", Value: emptyClusters(f.names, f.read), Status: view.GradePlain})
	}
	if short, found := f.trouble("instances"); found {
		p := line("instances", fmt.Sprintf("%.0f of %.0f ready — %s", numbers[readyFigure], numbers["instances"],
			joinClipped(short.of)), lineGrade(short.grade))
		p.Figure = figureIn(numbers, readyFigure)
		pairs = append(pairs, p)
	}
	after := f.backupLines(numbers)
	if missing := f.missing(); len(missing) > 0 {
		after = append(after, line("not found", joinClipped(missing)+" in "+f.read.where(), view.GradeWarn))
	}
	warnings := f.warnings()
	if len(warnings) > 0 {
		// The list has a row for each namespace with its reason, and this page a line for
		// all of them, which has room for the reason of one.
		why := warnings[0].Message
		if len(f.unread) == 1 {
			why = f.unread[0].scope.namespace + " " + f.unread[0].reason()
		}
		after = append(after, line("namespaces", why, f.unreadGrade()))
		warnings[0].Hint = f.asked.sf.CapabilityName("cnpg.list") + " has a row for each of them saying why, and any other " +
			"namespace is complete on this page"
	}
	pairs = append(pairs, f.troubleLines(overviewLines-len(pairs)-len(after))...)
	return view.KeyValue{Pairs: append(pairs, after...), Numbers: numbers, Warnings: warnings}
}

// verdict is the line the page opens with: the worst finding and the clusters it is that
// bad for, and how many findings there are besides. A name that is nowhere and a namespace
// nobody could read come after what is known to be wrong, and are not ok either.
func (f fleet) verdict() view.Pair {
	var v view.Verdict
	if len(f.troubles) > 0 {
		worst := f.troubles[0]
		why := worst.what + ": " + clustersCalled(worst.of[:worst.worst])
		if more := f.graded[view.GradeFail] + f.graded[view.GradeWarn] - worst.worst; more > 0 {
			why += ", and " + format.CountOf(more, "more finding")
		}
		switch worst.grade {
		case view.GradeFail:
			v.Fail(why)
		case view.GradeWarn:
			v.Warn(why)
		}
	}
	if missing := f.missing(); len(missing) > 0 {
		v.Warn("not found: " + joinClipped(missing))
	}
	if warnings := f.warnings(); len(warnings) > 0 {
		if f.unreadGrade() == view.GradeFail {
			v.Fail(warnings[0].Message)
		} else {
			v.Warn(warnings[0].Message)
		}
	}
	said := v.Line()
	switch comingUp := f.standing(view.GradeRunning); {
	case !v.OK():
	case len(comingUp) > 0:
		said.Value, said.Status = beingSetUp+" — "+clustersCalled(comingUp), view.GradeRunning
	case len(f.members) == 0:
		// Neither ok nor a failure: there is nothing to say either of.
		said.Value, said.Status = "no clusters", view.GradePlain
	}
	return line(said.Key, said.Value, said.Status)
}

// unreadGrade is how bad it is that namespaces could not be read: the page is partial,
// and when none was read it says nothing of any cluster.
func (f fleet) unreadGrade() view.Grade {
	if f.answered() {
		return view.GradeWarn
	}
	return view.GradeFail
}

// clustersCalled is the one cluster by its name, and several by how many they are.
func clustersCalled(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return format.CountOf(len(names), "cluster")
}

// troubleLines is a line for each word of the findings, in room lines at the most: those
// there is no line for are named together in the last one. The instances and the backups
// have a line of their own that says more, and a note has none: what it is of is counted
// with the clusters being set up and beside the backups.
func (f fleet) troubleLines(room int) []view.Pair {
	left := slices.DeleteFunc(slices.Clone(f.troubles), func(t trouble) bool {
		return t.grade == view.GradeInfo || t.what == "instances" || t.what == "backup"
	})
	var out []view.Pair
	for i, t := range left {
		if len(out) == room-1 && i < len(left)-1 {
			words := make([]string, 0, len(left)-i)
			for _, t := range left[i:] {
				word := t.what
				if len(t.of) > 1 {
					word += " (" + strconv.Itoa(len(t.of)) + ")"
				}
				words = append(words, word)
			}
			return append(out, line("findings", joinClipped(words), t.grade))
		}
		value := t.of[0] + " — " + t.why
		if len(t.of) > 1 {
			value = clustersCalled(t.of) + " — " + joinClipped(t.of)
		}
		out = append(out, line(t.what, value, t.grade))
	}
	return out
}

// oldestBackup is the last good backup of the cluster whose last is the oldest: the one
// that decides how much a fleet stands to lose. A cluster whose record is not read is left
// out of it, as the list gives no age for it (backupWord): what it took before it moved to
// a plugin would be the oldest for good, over backups that work.
func (f fleet) oldestBackup() (at time.Time, name string) {
	for _, m := range f.members {
		if last, ever := m.lastSuccess(); ever && m.recordIsRead() && (name == "" || last.at.Before(at)) {
			at, name = last.at, m.name
		}
	}
	return at, name
}

// backupLines is the oldest of the last good backups, and the clusters that have none or
// whose last attempt failed since. Two lines, because each is an answer by itself: how much
// there is to lose, and of which clusters it is everything.
func (f fleet) backupLines(numbers map[string]float64) []view.Pair {
	alone := len(f.members) == 1
	var out []view.Pair
	if at, name := f.oldestBackup(); name != "" {
		value := "oldest " + age(at) + " ago (" + name + ")"
		if alone {
			value = age(at) + " ago"
		}
		p := line("last backup", value, view.GradePlain)
		p.Figure = figureIn(numbers, oldestBackupFigure)
		out = append(out, p)
	}
	var named, counted []string
	// What is wrong before what is only not known. The list has room for "none", which the
	// page of a cluster says in the words of the finding.
	for _, w := range []struct{ word, said string }{
		{"none", "not configured"}, {"never", "never"}, {"failing", "failing"},
		{"not recorded", "not recorded"}, {"none yet", "none yet"},
	} {
		var of []string
		for _, m := range f.members {
			if m.backupWord() == w.word {
				of = append(of, m.name)
			}
		}
		switch {
		case len(of) == 0:
		case alone:
			named = append(named, w.said)
		case len(of) == 1:
			named = append(named, of[0]+" "+w.said)
		default:
			named = append(named, strconv.Itoa(len(of))+" "+w.said)
		}
		if len(of) > 0 {
			counted = append(counted, strconv.Itoa(len(of))+" "+w.said)
		}
	}
	if value := strings.Join(named, ", "); value != "" {
		// A long name is given up before the count of those that come after it.
		if utf8.RuneCountInString(value) > lineRoom {
			value = strings.Join(counted, ", ")
		}
		grade := view.GradePlain
		if t, found := f.trouble("backup"); found {
			grade = lineGrade(t.grade)
		}
		out = append(out, line("backups", value, grade))
	}
	return out
}

// toLookAt is the clusters that are not ok as the list draws them, the worst first. A
// cluster alone is a row: a namespace that could not be read and a name found nowhere have
// no page for a key to open, and are said in the lines above.
func (f fleet) toLookAt() view.Table {
	t := listTable(nil)
	for _, grade := range []view.Grade{view.GradeFail, view.GradeWarn, view.GradeRunning} {
		for _, m := range f.members {
			if m.verdict.Status == grade {
				t.Add(listRow(m.cluster)...)
			}
		}
	}
	t.Total = len(t.Rows)
	return t
}

// numbers is the figures of the page, of what was read alone: no namespace read is no
// count of clusters, and not a count of none.
func (f fleet) numbers() map[string]float64 {
	if !f.answered() {
		return nil
	}
	ready, wanted := 0, 0
	for _, m := range f.members {
		// An instance beyond the spec of one cluster is not the one another lacks.
		ready += min(m.Status.ReadyInstances, m.desired())
		wanted += m.desired()
	}
	out := map[string]float64{
		"clusters":       float64(len(f.members)),
		notHealthyFigure: float64(len(f.standing(view.GradeFail, view.GradeWarn))),
		"instances":      float64(wanted),
		readyFigure:      float64(ready),
		"findings_fail":  float64(f.graded[view.GradeFail]),
		"findings_warn":  float64(f.graded[view.GradeWarn]),
	}
	if at, name := f.oldestBackup(); name != "" {
		out[oldestBackupFigure] = time.Since(at).Round(time.Second).Seconds()
	}
	return out
}
