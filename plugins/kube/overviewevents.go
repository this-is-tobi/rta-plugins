package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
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
		return []view.Pair{{Key: key, Value: view.CouldNotRead(oneLine(p.f.eventErr.Message)), Status: view.StatusPlain}}
	}
	value := "none"
	switch events, cut := newestWarnings(p.f.warnings); {
	case cut && len(events) == 0:
		// A page of a filtered list may hold nothing and still not be the last one.
		value = "none in the part that was read — kube.event.list reads them all"
	case cut:
		value = fmt.Sprintf("over %d, last %s", len(events), format.RelativeAt(events[0].lastAt(), p.now))
	case len(events) > 0:
		value = fmt.Sprintf("%d, last %s", len(events), format.RelativeAt(events[0].lastAt(), p.now))
	}
	rows := []view.Pair{{Key: key, Value: value, Status: view.StatusPlain}}
	for _, row := range unreadRows(key, p.f.eventMiss, p.f.eventErr) {
		row.Status = view.StatusPlain
		rows = append(rows, row)
	}
	return rows
}

// warningTable is the last warnings as rows. Without the column of their type,
// which is the same word in every one of them and would draw the table amber
// beside troubles that are on the page already.
func (p overviewPage) warningTable() view.Table {
	events, cut := newestWarnings(p.f.warnings)
	shown := slices.Clone(events[:min(len(events), warningsShown)])
	for i := range shown {
		shown[i].Message = withoutOutput(shown[i])
	}
	t := eventTable(shown, true, false)
	// The message, on the page somebody opened to read ten of them.
	t.Columns[len(t.Columns)-1].Whole = true
	t.Total = len(events)
	if cut {
		t.Warnings = append(t.Warnings, view.Error{
			Code:    "kube.events.partial",
			Message: fmt.Sprintf("the cluster has more warning events than the %d read, and gives them in no order of time", len(events)),
			Hint:    "kube.event.list reads them all",
		})
	}
	return t
}

// withoutOutput is an event's message without what a container's program printed.
// The kubelet puts it there in three places: a probe that runs a command says what
// the command wrote, one that was sent to another host has the body it was answered
// with, and a lifecycle hook says what its command wrote. That a probe over the
// network failed is the kubelet's own sentence and stays.
func withoutOutput(e eventItem) string {
	msg := oneLine(e.Message)
	switch e.Reason {
	case "Unhealthy":
		probe, said, failed := strings.Cut(msg, " probe failed: ")
		if !failed || slices.ContainsFunc([]string{"HTTP probe failed with", `Get "`, "dial tcp"}, func(lead string) bool {
			return strings.HasPrefix(said, lead)
		}) {
			return msg
		}
		return probe + " probe failed"
	case "ProbeWarning":
		probe, _, _ := strings.Cut(msg, " probe warning: ")
		return probe + " probe warning"
	case "FailedPostStartHook", "FailedPreStopHook":
		return "the hook's command failed"
	}
	return msg
}
