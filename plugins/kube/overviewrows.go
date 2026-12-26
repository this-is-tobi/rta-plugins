package main

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The rows of kube.overview: what the cluster said, read once and put into
// words twice, in the compact page and in the longer first section of `detail`.
// Computing it once is what keeps the verdict of one from contradicting the
// other.

// overviewPage is the cluster as the page reads it.
type overviewPage struct {
	f   overviewFetch
	now time.Time
	// names are the namespaces the call named, sorted and each once; none means
	// every namespace was read.
	names []string
	// everyWarning is the call that reads the warnings a cut read left out.
	everyWarning string

	nodes, pods, deployments, certs, quotas, slots, spaces rowFacts

	// Of several namespaces named: how many exist, and which do not.
	found   int
	missing []string

	// What the tables of `detail` list, found on the way to the rows: the pods by
	// their standing, and the deployments short of replicas with a rollout under way
	// and without one.
	notReady, failed, starting, gated []podItem
	storm                             []podItem
	short, rolling                    []deploymentItem
	pressure                          []string
	lapsing                           certTrouble
	slotCount, slotsUsed              int
}

// rowFacts is a row's value and the clauses it adds to the verdict.
type rowFacts struct {
	value   string
	clauses []clause
}

// clause is one fact the verdict may name, ranked: a failure first, then a warning,
// then a part of the page that could not be read, since trouble that was read says
// more than what was not. Last is a part this credential is not meant to read, which
// is said where nothing is wrong and grades nothing (unreadRank). The order inside a
// rank is the order of the rows. when is since when, or by when, which the row the
// clause comes from says too.
type clause struct {
	rank       int
	text, when string
}

const (
	rankFail = iota
	rankWarn
	rankUnread
	rankSaid
)

// grade is the word a row is graded by, which is the worst of its clauses': its text
// begins with a count or with the cluster's words, and says nothing of itself.
func (f rowFacts) grade() view.Grade {
	best := rankSaid
	for _, c := range f.clauses {
		best = min(best, c.rank)
	}
	switch best {
	case rankFail:
		return view.GradeFail
	case rankSaid:
		return view.GradePlain
	}
	return view.GradeWarn
}

func readOverview(f overviewFetch, names []string, now time.Time) overviewPage {
	p := overviewPage{f: f, now: now, names: names}
	p.readNamespaces()
	p.readNodes()
	p.readPods()
	p.readDeployments()
	p.readCerts()
	p.readQuotas()
	p.readSlots()
	return p
}

// withNS is whether the pods, deployments, quotas and certificates read are
// those of more than one namespace, in which case a name needs its namespace in
// front of it to be one.
func (p *overviewPage) withNS() bool { return len(p.names) != 1 }

// several is whether the call named more than one namespace, which is when the
// page counts which of them exist and says which of them it could not read a
// list in. One namespace and every namespace are read as they always were.
func (p *overviewPage) several() bool { return len(p.names) > 1 }

// readNamespaces finds the namespaces named that are not in the cluster. A name
// that is not is not an error for the page, which reads it like the others and
// finds nothing there: it is a warning of the verdict and a row of the detail,
// because a tile that names a namespace its cluster does not have, or no longer
// has, is otherwise a page that is well and has nothing in it.
func (p *overviewPage) readNamespaces() {
	if !p.several() || p.f.nsErr != nil {
		return
	}
	exists := map[string]bool{}
	for _, n := range p.f.namespaces.Items {
		exists[n.Metadata.Name] = true
	}
	for _, name := range p.names {
		if exists[name] {
			p.found++
		} else {
			p.missing = append(p.missing, name)
		}
	}
	switch n := len(p.missing); {
	case n == 1:
		p.spaces = rowFacts{clauses: []clause{{rank: rankWarn, text: "namespace " + p.missing[0] + " does not exist"}}}
	case n > 1:
		p.spaces = rowFacts{clauses: []clause{{rank: rankWarn, text: fmt.Sprintf("%d namespaces do not exist", n)}}}
	}
}

// namespaceRows are the rows of the detailed page that say how many namespaces
// the cluster has, or, of several named, how many of those it has and which it
// has not. A list that was refused is said so whatever was named: it is the one
// read of the page whose refusal does not end it when namespaces are named.
func (p *overviewPage) namespaceRows() []view.Pair {
	switch {
	case p.f.nsErr != nil:
		// A credential made of a Role in each namespace is refused the list of them,
		// and gets the page of the ones it names: said, and no fault.
		return []view.Pair{{Key: "namespaces", Value: view.CouldNotRead(oneLine(p.f.nsErr.Message)), Status: view.GradePlain}}
	case !p.several():
		return []view.Pair{plainRow("namespaces", strconv.Itoa(len(p.f.namespaces.Items)))}
	}
	rows := []view.Pair{plainRow("namespaces", fmt.Sprintf("%d of %d named", p.found, len(p.names)))}
	if len(p.missing) > 0 {
		rows = append(rows, view.Pair{
			Key:   plural(len(p.missing), "namespace missing", "namespaces missing"),
			Value: strings.Join(p.missing, ", "), Status: view.GradeWarn})
	}
	return rows
}

func plainRow(key, value string) view.Pair {
	return view.Pair{Key: key, Value: value, Status: view.GradePlain}
}

// unreadRows are the rows of the detailed page that say which namespaces a kind
// could not be read in and the whole of each reason. A kind that could not be
// read in the one namespace there was to read already has its row.
func unreadRows(kind string, facts rowFacts, miss []unreadNS, err *view.Error) []view.Pair {
	if len(miss) == 0 || (err != nil && len(miss) == 1) {
		return nil
	}
	reasons := make([]string, len(miss))
	for i, m := range miss {
		reasons[i] = m.namespace + " — " + oneLine(m.err.Message)
	}
	return []view.Pair{{Key: kind + " unread", Value: strings.Join(reasons, "; "), Status: facts.unreadGrade()}}
}

// unreadGrade is how the line of what a kind could not be read stands: what else its
// row says is on a line of its own on the page this one is on.
func (f rowFacts) unreadGrade() view.Grade {
	if slices.ContainsFunc(f.clauses, func(c clause) bool { return c.rank == rankUnread }) {
		return view.GradeWarn
	}
	return view.GradePlain
}

// unreadRow is a kind that could not be read at all, with the whole of the reason.
func unreadRow(key string, facts rowFacts, err *view.Error) view.Pair {
	return view.Pair{Key: key, Value: view.CouldNotRead(oneLine(err.Message)), Status: facts.unreadGrade()}
}

// blind is whether none of what the page is made of could be read: the nodes and
// every list of the namespaces asked about were refused or never answered. What
// each says is that it could not be read, which is a warning when there is more
// to the page than that, and is the whole page here: a token refused everything
// is not a cluster that is mostly well, and a tile has no business going yellow
// for it.
func (p overviewPage) blind() bool {
	f := p.f
	return f.nodeErr != nil && f.podErr != nil && f.depErr != nil && f.quotaErr != nil && f.certErr != nil
}

// verdict is the first row: ok, or the worst grade and the facts that earn it,
// as many as fit and the rest counted. Not view.Verdict, which names the one worst
// thing: a cluster is as often down in two places as in one, and a tile that names
// the node and not the pods sends somebody to look for the second.
func (p overviewPage) verdict() view.Pair {
	var all, said []clause
	for _, r := range []rowFacts{p.nodes, p.pods, p.deployments, p.certs, p.quotas, p.slots, p.spaces} {
		for _, c := range r.clauses {
			if c.rank == rankSaid {
				said = append(said, c)
			} else {
				all = append(all, c)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].rank < all[j].rank })
	word := view.GradeWarn
	switch {
	case p.blind():
		word, all = view.GradeFail, append(all, said...)
	case len(all) == 0:
		word, all = view.GradeOK, said
	case all[0].rank == rankFail:
		word = view.GradeFail
	}
	if len(all) == 0 {
		return view.StatusLine(word, "")
	}
	texts, dated := make([]string, len(all)), make([]string, len(all))
	for i, c := range all {
		texts[i], dated[i] = c.text, joinWords(c.text, c.when)
	}
	room := rowRoom - utf8.RuneCountInString(string(word)+" — ")
	// A second fact is worth more than the time of the first, which its row has.
	if fitting(dated, room, moreCount) >= fitting(texts, room, moreCount) {
		texts = dated
	}
	return view.StatusLine(word, fitList(texts, room, moreCount, true))
}

// compact is the page a tile and an agent read: the verdict, the state of the
// nodes and the pods, what is short of its replicas, what is about to lapse or
// run out, the capacity, and where this is — each on one line.
func (p overviewPage) compact(id identity) view.KeyValue {
	pairs := []view.Pair{p.verdict()}
	for _, row := range []struct {
		key   string
		facts rowFacts
	}{
		{"nodes", p.nodes}, {"pods", p.pods}, {"deployments", p.deployments}, {"certs", p.certs}, {"quotas", p.quotas},
	} {
		pairs = append(pairs, view.Pair{Key: row.key, Value: row.facts.value, Status: row.facts.grade()})
	}
	numbers := p.numbers()
	return view.KeyValue{Numbers: numbers, Pairs: append(pairs, p.slotsRow(numbers),
		view.Pair{Key: "context", Value: contextRow(id.context, p.names, kubeletVersions(p.f.nodes.Items)), Status: view.GradePlain})}
}

const slotsFigure = "pod_slots_used_percent"

// slotsRow is the one line that is the sentence of one number.
func (p overviewPage) slotsRow(numbers map[string]float64) view.Pair {
	row := view.Pair{Key: "pod slots", Value: p.slots.value, Status: p.slots.grade()}
	if _, ok := numbers[slotsFigure]; ok {
		row.Figure = slotsFigure
	}
	return row
}

// numbers is the counts of the page for a program, of what was read alone: a count
// of nodes nobody could list is not zero.
func (p overviewPage) numbers() map[string]float64 {
	out := map[string]float64{}
	add := func(err *view.Error, counts map[string]int) {
		if err != nil {
			return
		}
		for name, n := range counts {
			out[name] = float64(n)
		}
	}
	notReady, _, _ := nodeTrouble(p.f.nodes.Items)
	add(p.f.nodeErr, map[string]int{"nodes": len(p.f.nodes.Items), "nodes_not_ready": len(notReady)})
	add(p.f.podErr, map[string]int{"pods": len(p.f.pods), "pods_not_ready": len(p.notReady), "pods_failed": len(p.failed),
		"pods_starting": len(p.starting)})
	add(p.f.depErr, map[string]int{"deployments": len(p.f.deps), "deployments_short": len(p.short)})
	add(p.f.certErr, map[string]int{"certs": len(p.f.certs), "certs_expired": len(p.lapsing.expired), "certs_expiring": len(p.lapsing.soon)})
	add(p.f.quotaErr, map[string]int{"quotas_over_80_percent": len(p.pressure)})
	if p.slotCount > 0 {
		out["pod_slots"] = float64(p.slotCount)
		out[slotsFigure] = 100 * float64(p.slotsUsed) / float64(p.slotCount)
	}
	return out
}

// contextRow is where this is: the context, the one namespace when the page
// read only that (or how many, of several), and the kubelet versions, last
// because they are identity and not state. The skew they may show is on the
// nodes row.
func contextRow(context string, names []string, versions []string) string {
	only := ""
	switch {
	case len(names) == 1:
		only = "namespace " + names[0] + " only"
	case len(names) > 1:
		only = fmt.Sprintf("%d namespaces only", len(names))
	}
	// The namespaces are said whatever the room: a short list of pods answers a
	// different question than the cluster's, and a page that did not say which is
	// read as the cluster's. The names of several are the detailed page's.
	return rowOf(format.Clip(context, rowRoom),
		func(int) string { return only },
		func(room int) string {
			switch len(versions) {
			case 0:
				return ""
			case 1:
				return within("kubelet " + versions[0])(room)
			}
			const lead = "kubelets "
			if list := fitList(versions, room-utf8.RuneCountInString(lead), moreWords, false); list != "" {
				return lead + list
			}
			return ""
		})
}

// unreadable is how a row says the credential could not read what it is made
// of. The reason is one line, however many the cluster wrote, and as wide as a
// line may be: a row that cannot be read has nothing else to say, and a reason
// cut at the width of a healthy row is cut before it names what was refused.
// The whole of it is on the detailed page.
func unreadable(e *view.Error) string {
	return format.Clip(view.CouldNotRead(oneLine(e.Message)), lineRoom)
}

func unreadClause(what string, e *view.Error) []clause {
	return []clause{{rank: unreadRank(what, e), text: what + " could not be read"}}
}

// unreadRank is what it says of a page that a kind could not be read on it: a
// warning, since the answer is partial, unless all of it is a refusal that an
// ordinary credential gets. Of what the page reads, Kubernetes' own read-only role
// (view) leaves out the nodes, which no namespace holds, and every Secret: a page
// that was amber for good, for each person it is right to refuse those to, had no
// colour left for a cluster in trouble. The row says what is missing either way. A
// read that failed for any other reason was meant to answer.
func unreadRank(what string, errs ...*view.Error) int {
	if what != "nodes" && what != "certs" {
		return rankUnread
	}
	if slices.ContainsFunc(errs, func(e *view.Error) bool { return e.Code != "kube.denied" }) {
		return rankUnread
	}
	return rankSaid
}

func missErrors(miss []unreadNS) []*view.Error {
	errs := make([]*view.Error, len(miss))
	for i, m := range miss {
		errs[i] = m.err
	}
	return errs
}

// unreadKind is the row of a kind that could not be read in any of the
// namespaces it was asked in. Of one namespace, or of every namespace, it is
// the row it always was; of several it names them, as many as fit, and says
// the first reason, which is the reason the others are likely to have.
func (p *overviewPage) unreadKind(what string, e *view.Error, miss []unreadNS) rowFacts {
	if !p.several() {
		return rowFacts{unreadable(e), unreadClause(what, e)}
	}
	where := whereWords(miss)
	const lead = "could not be read in "
	room := lineRoom - utf8.RuneCountInString(lead+where) - utf8.RuneCountInString(whyLead)
	return rowFacts{
		value:   lead + where + whyLead + format.Clip(oneLine(e.Message), room),
		clauses: []clause{{rank: unreadRank(what, missErrors(miss)...), text: what + " could not be read in " + where}},
	}
}

const whyLead = " — "

// missPhrase is what a row says of the namespaces a kind could not be read in
// when it could be read in others, as long as the room allows: the sentence, the
// same shortened, and at the least the namespaces and one word, which is said
// whatever the room because it is what the numbers before it are not.
func missPhrase(miss []unreadNS, room int) string {
	where := whereWords(miss)
	for _, phrase := range []string{"could not be read in " + where, "unread in " + where} {
		if utf8.RuneCountInString(phrase) <= room {
			return phrase
		}
	}
	return where + " unread"
}

// missClauses is the verdict's clause for the same, in the sentence.
func missClauses(what string, miss []unreadNS) []clause {
	if len(miss) == 0 {
		return nil
	}
	return []clause{{rank: unreadRank(what, missErrors(miss)...), text: what + " " + missPhrase(miss, lineRoom)}}
}

// missWidth is the room a row must leave for the namespaces it could not be read
// in, at its longest: the part is said whatever else the row has to say, because
// the numbers before it are the numbers of the namespaces that answered.
func missWidth(miss []unreadNS) int {
	if len(miss) == 0 {
		return 0
	}
	return sepWidth + utf8.RuneCountInString(missPhrase(miss, lineRoom))
}

// rowWith is rowOf for a kind some namespaces could not be read in: the row of
// the namespaces that answered, in the room that is left, and then the namespaces
// that did not — with the first reason where the line has room for it, which at
// a tile's width it seldom has, and the detailed page has the whole of. A row
// that says more than a tile's room for what it is for (fitList's must) leaves
// less for the namespaces: they are then said shorter, and if that is still too
// much the row is cut where it ends, since the one thing it may not lose is the
// namespaces it could not read.
func rowWith(miss []unreadNS, first string, rest ...func(room int) string) string {
	if len(miss) == 0 {
		return rowOf(first, rest...)
	}
	out := rowIn(rowRoom-missWidth(miss), first, rest...)
	phrase := missPhrase(miss, lineRoom-utf8.RuneCountInString(out)-sepWidth)
	if over := utf8.RuneCountInString(out) + sepWidth + utf8.RuneCountInString(phrase) - lineRoom; over > 0 {
		out = format.Clip(out, utf8.RuneCountInString(out)-over)
	}
	out += " · " + phrase
	const shortest = 16
	if room := lineRoom - utf8.RuneCountInString(out) - utf8.RuneCountInString(whyLead); room >= shortest {
		out += whyLead + format.Clip(oneLine(miss[0].err.Message), room)
	}
	return out
}

// ofSeveral is the time of the one a count is led by, said to be that one's where
// the count is of more: "3h ago", "(last 3h ago)".
func ofSeveral(n int, which, when string) string {
	if n == 1 || when == "" {
		return when
	}
	return "(" + which + " " + when + ")"
}

func (p *overviewPage) readNodes() {
	if p.f.nodeErr != nil {
		p.nodes = rowFacts{unreadable(p.f.nodeErr), unreadClause("nodes", p.f.nodeErr)}
		return
	}
	nodes := p.f.nodes.Items
	if len(nodes) == 0 {
		p.nodes = rowFacts{value: "none"}
		return
	}
	var down, pressured, away, cordoned []string
	var gone, drained []nodeHealth
	pressuredNodes := map[string]bool{}
	for _, n := range nodes {
		h := healthOfNode(n)
		name := n.Metadata.Name
		switch {
		case !h.ready && h.cordoned:
			away = append(away, h.down(name+" cordoned"))
			drained = append(drained, h)
		case !h.ready:
			down = append(down, h.down(name))
			gone = append(gone, h)
		case h.cordoned:
			cordoned = append(cordoned, name+" cordoned")
		}
		for _, pressure := range h.pressures {
			pressured = append(pressured, name+" "+pressure)
			pressuredNodes[name] = true
		}
	}
	var clauses []clause
	if len(gone) > 0 {
		clauses = append(clauses, nodesDown("node", rankFail, gone))
	}
	if n := len(pressuredNodes); n > 0 {
		clauses = append(clauses, clause{rank: rankWarn, text: fmt.Sprintf("%d %s under pressure", n, plural(n, "node", "nodes"))})
	}
	// Somebody took it out of use before it went away, which is what a reboot for an
	// upgrade looks like, and what a machine nobody brought back does too: worth a
	// look, and not a node the cluster lost.
	if len(drained) > 0 {
		clauses = append(clauses, nodesDown("cordoned node", rankWarn, drained))
	}
	trouble := slices.Concat(down, pressured, away, cordoned)
	skew := ""
	if kubeletSkew(kubeletVersions(nodes)) {
		skew = "skew"
	}
	p.nodes = rowFacts{
		value: rowOf(strconv.Itoa(len(nodes)),
			// The skew is a word and the trouble is a list: the list is cut to
			// leave the word its place, because a list that is already "and 2
			// more" loses less to it than a half-done upgrade loses to a name.
			func(room int) string {
				if skew != "" {
					room -= sepWidth + utf8.RuneCountInString(skew)
				}
				return fitList(trouble, room, moreWords, true)
			},
			within(skew)),
		clauses: clauses,
	}
}

// nodesDown names the nodes the control plane has lost or that report
// themselves unwell, in the word they share when they share one: NotReady and
// Unknown send an operator to different places (healthOfNode says where).
func nodesDown(noun string, rank int, gone []nodeHealth) clause {
	words := make([]string, len(gone))
	for i, h := range gone {
		words[i] = h.condition
	}
	c := downClause(noun, words, gone[0].since)
	c.rank = rank
	return c
}

// downClause counts what is down in the word all of it shares, and says only that it
// is not ready when it shares none. Of one thing it says since when: of several,
// each has a time of its own, which the page has.
func downClause(noun string, words []string, since time.Time) clause {
	n := len(words)
	word := format.Clip(words[0], reasonWidth)
	if slices.ContainsFunc(words, func(w string) bool { return w != words[0] }) {
		word = "not ready"
	}
	c := clause{rank: rankFail, text: fmt.Sprintf("%d %s %s", n, plural(n, noun, noun+"s"), word)}
	if n == 1 {
		c.when = age(since)
	}
	return c
}

// reasonWidth is the room the verdict gives a reason, which holds the longest the
// kubelet has with its init container named: it is a word whoever may write a pod's
// status chose.
const reasonWidth = 32

// kubeletVersions is the distinct kubelet versions of the nodes read, in order.
func kubeletVersions(nodes []nodeItem) []string {
	var out []string
	for _, n := range nodes {
		if v := n.Status.NodeInfo.KubeletVersion; v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

// kubeletSkew is whether the kubelets are on more than one minor version: an
// upgrade half done, or a node nobody upgraded. A patch release apart is not
// the skew the Kubernetes version policy means.
func kubeletSkew(versions []string) bool {
	minors := map[string]bool{}
	for _, v := range versions {
		minors[minorOf(v)] = true
	}
	return len(minors) > 1
}

// minorOf is "1.30" for "v1.30.2+k3s1", and the whole text for a version that
// is not major.minor.patch.
func minorOf(version string) string {
	parts := strings.SplitN(strings.TrimPrefix(version, "v"), ".", 3)
	if len(parts) < 2 {
		return version
	}
	return parts[0] + "." + parts[1]
}

func (p *overviewPage) readPods() {
	if p.f.podErr != nil {
		p.pods = p.unreadKind("pods", p.f.podErr, p.f.podMiss)
		return
	}
	miss := p.f.podMiss
	pods := p.f.pods
	if len(pods) == 0 {
		p.pods = rowFacts{rowWith(miss, "none"), missClauses("pods", miss)}
		return
	}
	reasons := map[string]int{}
	var down []string
	for _, pod := range pods {
		h := healthOf(pod)
		switch standingOf(pod, p.now) {
		case podDown:
			p.notReady = append(p.notReady, pod)
			reason := notReadyReason(pod)
			down = append(down, reason)
			reasons[reason]++
		case podFailed:
			p.failed = append(p.failed, pod)
		case podStarting:
			p.starting = append(p.starting, pod)
		case podGated:
			p.gated = append(p.gated, pod)
		case podFine:
			if pod.Status.Phase == "Running" && h.restarts > restartStorm {
				p.storm = append(p.storm, pod)
			}
		}
	}
	slices.SortStableFunc(p.failed, lastEnded)
	var clauses []clause
	if len(down) > 0 {
		clauses = append(clauses, downClause("pod", down, downSince(p.notReady[0])))
	}
	if n := len(p.failed); n > 0 {
		clauses = append(clauses, clause{rank: rankWarn, text: fmt.Sprintf("%d %s failed", n, plural(n, "pod", "pods")),
			when: ofSeveral(n, "last", endedWords(p.failed[0], p.now))})
	}
	if n := len(p.storm); n > 0 {
		clauses = append(clauses, clause{rank: rankWarn,
			text: fmt.Sprintf("%d %s over %d restarts", n, plural(n, "pod", "pods"), restartStorm)})
	}

	// The reasons are the pods that are not serving, counted, and they are not
	// introduced by a label: "64 · CrashLoopBackOff 1, ImagePullBackOff 1" reads as
	// the pods it is, the count of them is the verdict's, and the thirteen columns
	// of "2 not ready: " are what let the second reason stay on the line. They are
	// the reason the row is there, and are given the width of a line and not of a
	// tile: a second reason is worth the wrap a narrow tile makes of it, and a
	// reason cut to "and 1 more" is the one thing the row was for.
	//
	// Behind them, whatever the room: the pods left over from a failure and the ones
	// that restart and still serve, which are on no other line of the page, and the
	// verdict is the only place else their count can be, behind the failures. So the
	// reasons are given what those leave. When the last pod failed is said where the
	// line has the room: the verdict has it when nothing is worse.
	head := strconv.Itoa(len(pods))
	storm, failed := stormWord(len(p.storm)), p.failedWords()
	room := lineRoom - utf8.RuneCountInString(head) - missWidth(miss)
	if storm != "" {
		room -= sepWidth + utf8.RuneCountInString(storm)
	}
	if len(p.notReady) > 0 {
		short := failed
		if n := len(p.failed); n > 0 {
			short = fmt.Sprintf("%d failed", n)
			room -= sepWidth + utf8.RuneCountInString(short)
		}
		list := fitList(reasonGroups(reasons), room-sepWidth, moreWords, true)
		head += " · " + list
		if room -= sepWidth + utf8.RuneCountInString(list) + utf8.RuneCountInString(failed) - utf8.RuneCountInString(short); room < 0 {
			failed = short
		}
	}
	p.pods = rowFacts{
		value: format.Clip(rowWith(miss, head,
			func(int) string { return failed },
			func(int) string { return storm },
			within(countOf(len(p.starting), "starting")),
			within(countOf(len(p.gated), "gated")),
			func(room int) string { return fitList(p.worstPods(), room, noMore, false) }), lineRoom),
		clauses: append(clauses, missClauses("pods", miss)...),
	}
}

func countOf(n int, word string) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d %s", n, word)
}

// stormWord is what the pods row says of the serving pods that restart too
// often, or nothing when there are none.
func stormWord(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d over %d restarts", n, restartStorm)
}

// reasonGroups is "Reason n" for each reason the pods that are not ready give,
// the commonest first.
func reasonGroups(reasons map[string]int) []string {
	words := make([]string, 0, len(reasons))
	for reason := range reasons {
		words = append(words, reason)
	}
	sort.Slice(words, func(i, j int) bool {
		if reasons[words[i]] != reasons[words[j]] {
			return reasons[words[i]] > reasons[words[j]]
		}
		return words[i] < words[j]
	})
	out := make([]string, len(words))
	for i, reason := range words {
		out[i] = fmt.Sprintf("%s %d", reason, reasons[reason])
	}
	return out
}

// worstPods names the few pods that are not ready which have restarted most,
// because a pod that keeps coming back is the one somebody opens first, or where
// every pod is, the last that failed.
func (p *overviewPage) worstPods() []string {
	worst := slices.Clone(p.notReady)
	sort.SliceStable(worst, func(i, j int) bool {
		return healthOf(worst[i]).restarts > healthOf(worst[j]).restarts
	})
	if len(worst) == 0 {
		worst = p.failed
	}
	out := make([]string, 0, min(len(worst), worstNames))
	for _, pod := range worst[:min(len(worst), worstNames)] {
		out = append(out, labelOf(pod.Metadata.Namespace, pod.Metadata.Name, p.withNS()))
	}
	return out
}

// labelOf is how a thing is named on a page: namespace/name when the page reads
// every namespace, and the name alone when it reads one and the namespace is
// said once, where the context is.
func labelOf(namespace, name string, withNS bool) string {
	if !withNS {
		return name
	}
	return namespace + "/" + name
}

func (p *overviewPage) readDeployments() {
	if p.f.depErr != nil {
		p.deployments = p.unreadKind("deployments", p.f.depErr, p.f.depMiss)
		return
	}
	miss := p.f.depMiss
	deps := p.f.deps
	if len(deps) == 0 {
		p.deployments = rowFacts{rowWith(miss, "none"), missClauses("deployments", miss)}
		return
	}
	down := 0
	for _, d := range deps {
		if shortfall(d) == "" {
			continue
		}
		if rollingOut(d) {
			p.rolling = append(p.rolling, d)
			continue
		}
		p.short = append(p.short, d)
		if d.Status.ReadyReplicas == 0 {
			down++
		}
	}
	sort.SliceStable(p.short, func(i, j int) bool {
		a, b := p.short[i], p.short[j]
		if (a.Status.ReadyReplicas == 0) != (b.Status.ReadyReplicas == 0) {
			return a.Status.ReadyReplicas == 0
		}
		return desired(a)-a.Status.ReadyReplicas > desired(b)-b.Status.ReadyReplicas
	})
	var clauses []clause
	if down > 0 {
		clauses = append(clauses, clause{rank: rankFail, text: fmt.Sprintf("%d %s down", down, plural(down, "deployment", "deployments"))})
	}
	if n := len(p.short) - down; n > 0 {
		clauses = append(clauses, clause{rank: rankWarn, text: fmt.Sprintf("%d %s short", n, plural(n, "deployment", "deployments"))})
	}
	head := strconv.Itoa(len(deps))
	if len(p.short) > 0 {
		label := fmt.Sprintf("%d short: ", len(p.short))
		room := rowRoom - missWidth(miss) - utf8.RuneCountInString(head) - sepWidth - utf8.RuneCountInString(label)
		head += " · " + label + fitList(shortNames(p.short, p.withNS()), room, noMore, true)
	}
	p.deployments = rowFacts{rowWith(miss, head, func(room int) string {
		count := countOf(len(p.rolling), "rolling out")
		names := fitList(shortNames(p.rolling, p.withNS()), room-utf8.RuneCountInString(count)-2, noMore, false)
		if names != "" {
			return count + ": " + names
		}
		return within(count)(room)
	}), append(clauses, missClauses("deployments", miss)...)}
}

// shortNames is the deployments as a row names them, each with what it lacks.
func shortNames(deps []deploymentItem, withNS bool) []string {
	names := make([]string, len(deps))
	for i, d := range deps {
		names[i] = labelOf(d.Metadata.Namespace, d.Metadata.Name, withNS) + " " + shortfall(d)
	}
	return names
}

func (p *overviewPage) readCerts() {
	if p.f.certErr != nil {
		p.certs = p.unreadKind("certs", p.f.certErr, p.f.certMiss)
		return
	}
	miss := p.f.certMiss
	certs := p.f.certs
	if len(certs) == 0 {
		p.certs = rowFacts{rowWith(miss, "none"), missClauses("certs", miss)}
		return
	}
	p.lapsing = certPressure(certs, p.now)
	t := p.lapsing
	var clauses []clause
	if n := len(t.expired); n > 0 {
		clauses = append(clauses, clause{rank: rankFail, text: fmt.Sprintf("%d %s expired", n, plural(n, "cert", "certs")),
			when: ofSeveral(n, "last", p.whenOf(t.expired[0]))})
	}
	if n := len(t.invalid); n > 0 {
		clauses = append(clauses, clause{rank: rankFail, text: fmt.Sprintf("%d %s invalid", n, plural(n, "cert", "certs"))})
	}
	if n := len(t.soon); n > 0 {
		clauses = append(clauses, clause{rank: rankWarn, text: fmt.Sprintf("%d %s expiring", n, plural(n, "cert", "certs")),
			when: ofSeveral(n, "first", "in "+p.whenOf(t.soon[0]))})
	}
	value := rowWith(miss, strconv.Itoa(len(certs)),
		func(room int) string { return p.lapsed("expired", t.expired, room, true) },
		func(room int) string { return p.lapsed("invalid", t.invalid, room, true) },
		func(room int) string { return p.lapsed("soon", t.soon, room, false) })
	p.certs = rowFacts{value, append(clauses, missClauses("certs", miss)...)}
}

// whenOf is how long ago a certificate lapsed, or how long it has left, and
// nothing of one that has no date to go by.
func (p *overviewPage) whenOf(c tlsCert) string {
	switch {
	case c.Problem != "":
		return ""
	case c.NotAfter.Before(p.now):
		return format.RelativeAt(c.NotAfter, p.now)
	}
	return format.Left(c.NotAfter.Sub(p.now))
}

// certNames is the certificates as a row names them, each with its time.
func (p *overviewPage) certNames(certs []tlsCert, withNS bool) []string {
	names := make([]string, len(certs))
	for i, c := range certs {
		names[i] = strings.TrimSpace(labelOf(c.Namespace, c.Name, withNS) + " " + p.whenOf(c))
	}
	return names
}

// lapsed is "n word: names" for the certificates that are, or nothing for none
// of them. Where the names do not fit it is "n word" and the names are the
// detailed page's, unless must says the first has to be named: a certificate
// that is expired is the one the row is for, and one about to be is a count that
// the detailed page names.
func (p *overviewPage) lapsed(word string, certs []tlsCert, room int, must bool) string {
	if len(certs) == 0 {
		return ""
	}
	count := fmt.Sprintf("%d %s", len(certs), word)
	names := p.certNames(certs, p.withNS())
	if list := fitList(names, room-utf8.RuneCountInString(count)-2, noMore, must); list != "" {
		return count + ": " + list
	}
	return count
}

// inScope drops the namespace from a "namespace/name" label when the page read
// one namespace and says so once.
func (p *overviewPage) inScope(label string) string {
	if p.withNS() {
		return label
	}
	return strings.TrimPrefix(label, p.names[0]+"/")
}

func (p *overviewPage) readQuotas() {
	if p.f.quotaErr != nil {
		p.quotas = p.unreadKind("quotas", p.f.quotaErr, p.f.quotaMiss)
		return
	}
	miss := p.f.quotaMiss
	if len(p.f.quotas.Items) == 0 {
		p.quotas = rowFacts{rowWith(miss, "none"), missClauses("quotas", miss)}
		return
	}
	p.pressure = quotaPressure(p.f.quotas, quotaPressureThreshold)
	hits := quotaHits(p.f.quotas, quotaPressureThreshold)
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].used > hits[j].used })
	var clauses []clause
	if n := len(hits); n > 0 {
		clauses = append(clauses, clause{rank: rankWarn, text: fmt.Sprintf("%d %s over 80%%", n, plural(n, "quota", "quotas"))})
	}
	p.quotas = rowFacts{
		value: rowWith(miss, strconv.Itoa(len(p.f.quotas.Items)), func(room int) string {
			if len(hits) == 0 {
				return ""
			}
			lead := fmt.Sprintf("%d over 80%%: ", len(hits))
			names := make([]string, len(hits))
			for i, h := range hits {
				names[i] = fmt.Sprintf("%s %s %s",
					p.inScope(h.namespace+"/"+h.quota), h.resource, percentOf(h.used, 1))
			}
			return lead + fitList(names, room-utf8.RuneCountInString(lead), noMore, true)
		}),
		clauses: append(clauses, missClauses("quotas", miss)...),
	}
}

// readSlots is how many of the schedulable nodes' pod slots are taken. It needs
// both the nodes and the pods, so it says which it is missing, and it does not
// set the pods of some namespaces against the slots of every node, a use of the
// cluster that other namespaces' pods make most of.
func (p *overviewPage) readSlots() {
	switch {
	case len(p.names) == 1:
		p.slots = rowFacts{value: "not counted — one namespace is read"}
		return
	case len(p.names) > 1:
		p.slots = rowFacts{value: fmt.Sprintf("not counted — %d namespaces are read", len(p.names))}
		return
	case p.f.nodeErr != nil:
		p.slots = rowFacts{value: view.CouldNotRead("needs the nodes")}
		return
	case p.f.podErr != nil:
		p.slots = rowFacts{value: view.CouldNotRead("needs the pods")}
		return
	}
	slots := podSlots(p.f.nodes.Items)
	if slots == 0 {
		// "0 of 0 used" would be a claim about capacity made from a read that
		// found none to count against: no node is schedulable, which is a
		// cluster in real trouble already reported by the nodes row, or one
		// with no nodes to read.
		p.slots = rowFacts{value: "0 — no node is schedulable"}
		return
	}
	used := occupiedSlots(p.f.pods)
	p.slotCount, p.slotsUsed = slots, used
	var clauses []clause
	if float64(used) >= slotPressure*float64(slots) {
		clauses = append(clauses, clause{rank: rankWarn, text: "pod slots " + percentOf(float64(used), float64(slots)) + " used"})
	}
	p.slots = rowFacts{
		value:   fmt.Sprintf("%d of %d used (%s)", used, slots, percentOf(float64(used), float64(slots))),
		clauses: clauses,
	}
}

// rowOf is a row: its first part, which is always there, and the parts after
// it, each of which is given the room that is left, which may be none. A part
// says nothing when it has nothing to say or cannot say it in that, and says
// more than fits only for what the row is for: fitList's must, and nothing else.
func rowOf(first string, rest ...func(room int) string) string {
	return rowIn(rowRoom, first, rest...)
}

// rowIn is rowOf for a row that has width columns and not a tile's, which is
// less when the row has something else it must say after the parts.
func rowIn(width int, first string, rest ...func(room int) string) string {
	out := first
	for _, part := range rest {
		if s := part(width - utf8.RuneCountInString(out) - sepWidth); s != "" {
			out += " · " + s
		}
	}
	return out
}

// within is a part that is only said when it fits the room it is given.
func within(s string) func(room int) string {
	return func(room int) string {
		if s == "" || utf8.RuneCountInString(s) > room {
			return ""
		}
		return s
	}
}

// How the items a list leaves out are counted: "a, b and 3 more" for a list
// nothing else counts, "a, b +3" for the verdict, whose room is the tightest,
// and not at all for a list the text in front of it has already counted ("2
// short: a, b").
const (
	moreWords = " and %d more"
	moreCount = " +%d"
	noMore    = ""
)

// fitList is as many of items as fit in room, with the rest counted as more
// says. With must it says the first one whatever the room, and without it says
// nothing when not even that fits.
func fitList(items []string, room int, more string, must bool) string {
	k := fitting(items, room, more)
	if k == 0 && must && len(items) > 0 {
		k = 1
	}
	return firstOf(items, k, more)
}

// fitting is how many of items fit in room with the rest counted.
func fitting(items []string, room int, more string) int {
	for k := len(items); k >= 1; k-- {
		if utf8.RuneCountInString(firstOf(items, k, more)) <= room {
			return k
		}
	}
	return 0
}

// firstOf is the first k of items and the rest counted, or nothing for none.
func firstOf(items []string, k int, more string) string {
	if k == 0 {
		return ""
	}
	out := strings.Join(items[:k], ", ")
	if left := len(items) - k; left > 0 && more != "" {
		out += fmt.Sprintf(more, left)
	}
	return out
}
