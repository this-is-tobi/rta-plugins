package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The last warnings of the cluster, on the detailed page of kube.overview: what the
// tables above them are made of says what is wrong, and an event says what the
// controllers tried and what they were told.
//
// The page only and never the tile. Events are the one list here with no bound of
// its own, a cluster in trouble has the most of them, and a tile asks every minute.
// So the read is asked of the API server filtered and cut: its warnings, and
// warningsRead of them at most for each namespace read. It gives them in the order
// of their names and not of their time, so a page made of a cut read says so, and
// kube.event.list is the one that reads them all.

const (
	// warningsRead is the page size kubectl itself asks a list in.
	warningsRead = 500
	// warningsShown is how many the page has: enough to see what keeps happening,
	// and one screen of it.
	warningsShown = 10
)

// warningRead is the warnings of one read, and whether the server had more.
type warningRead struct {
	events []eventItem
	more   bool
}

// warningsPath is the read as a path, which is the one way to have kubectl ask for
// no more than this: `get events` follows the list to its end whatever it is given.
// namespace is a label the caller has held to one (checkNamespaceLabel), or empty.
func warningsPath(namespace string) string {
	scope := ""
	if namespace != "" {
		scope = "/namespaces/" + namespace
	}
	return "/api/v1" + scope + "/events?fieldSelector=type%3DWarning&limit=" + strconv.Itoa(warningsRead)
}

func fetchWarnings(ctx context.Context, s selection) ([]warningRead, *view.Error) {
	var out struct {
		list[eventItem]
		Metadata struct {
			Continue string `json:"continue"`
		} `json:"metadata"`
	}
	if verr := rawJSON(ctx, s, warningsPath(s.Namespace), &out); verr != nil {
		return nil, verr
	}
	return []warningRead{{events: out.Items, more: out.Metadata.Continue != ""}}, nil
}

// everyWarning is the call for all the warnings of the namespaces a page was read for. Those
// namespaces are said and never left to the list's own default, which is the context's one.
func everyWarning(s selection, names []string) string {
	where := plugin.Arg{Name: "all-namespaces", Value: true}
	if len(names) > 0 {
		where = plugin.Arg{Name: "namespace", Value: names}
	}
	return "`" + s.sf.Call("kube.event.list", append([]plugin.Arg{where}, s.reach...)...) + "`"
}

// newestWarnings is every warning read, the one last seen first, and whether any
// of the reads was cut.
func newestWarnings(reads []warningRead) (events []eventItem, cut bool) {
	for _, r := range reads {
		events, cut = append(events, r.events...), cut || r.more
	}
	slices.SortStableFunc(events, func(a, b eventItem) int { return b.lastAt().Compare(a.lastAt()) })
	return events, cut
}

// warningRows are the lines of the page that say how many warnings there are and
// which could not be read. A credential that reads pods and not events is an
// ordinary one, and nothing on the cluster is wrong for it: it is said, and is no
// fault of the page.
func (p overviewPage) warningRows() []view.Pair {
	const key = "warning events"
	if p.f.eventErr != nil {
		return []view.Pair{unreadRow(key, rowFacts{}, p.f.eventErr)}
	}
	value := "none"
	switch events, cut := newestWarnings(p.f.warnings); {
	case cut && len(events) == 0:
		// A page of a filtered list may hold nothing and still not be the last one.
		value = "none in the part that was read — " + p.everyWarning + " reads them all"
	case cut:
		value = fmt.Sprintf("over %d, last %s", len(events), format.RelativeAt(events[0].lastAt(), p.now))
	case len(events) > 0:
		value = fmt.Sprintf("%d, last %s", len(events), format.RelativeAt(events[0].lastAt(), p.now))
	}
	return append([]view.Pair{plainRow(key, value)}, unreadRows(key, rowFacts{}, p.f.eventMiss, p.f.eventErr)...)
}

// warningTable is the last warnings as rows. Without the column of their type,
// which is the same word in every one of them and would draw the table amber
// beside troubles that are on the page already.
func (p overviewPage) warningTable() view.Table {
	events, cut := newestWarnings(p.f.warnings)
	shown := slices.Clone(events[:min(len(events), warningsShown)])
	refused := 0
	for i := range shown {
		shown[i].Message = withoutOutput(shown[i])
		if strings.Contains(shown[i].Message, hidden) {
			refused++
		}
	}
	t := eventTable(shown, true, false)
	// The message, on the page somebody opened to read ten of them.
	t.Columns[len(t.Columns)-1].Whole = true
	t.Total = len(events)
	if refused > 0 {
		t.Warnings = append(t.Warnings, view.Error{Code: "kube.events.output", Advisory: true,
			Message: format.CountOf(refused, "event") + " shown without the value that was refused, which can be a password",
			Hint:    p.everyWarning + " shows it to a person"})
	}
	if cut {
		// A count of the events read is no count of the cluster's, and no More
		// either, there being no limit on this page to raise: the warning names
		// the call that reads them all.
		t.Total = 0
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "kube.events.partial",
			Message: fmt.Sprintf("the cluster has more warning events than the %d read, and gives them in no order of time", len(events)),
			Hint:    p.everyWarning + " reads them all",
		})
	}
	return t
}
