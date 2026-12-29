package main

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.event.list: what the cluster has been complaining about, and for how
// long.
//
// The obvious version of this capability is a bad one, and it is worth saying
// why before reading the code, because every decision below is a reaction to
// it. `kubectl get events` sorted by time gives a wall of rows dominated by
// whichever operator is chattiest — on a real cluster, hundreds of rows where
// the great majority are Normal churn from one storage controller reconciling
// happily. That view is technically complete and practically unreadable, and
// somebody who runs it once does not run it again.
//
// Two facts about the Events API make a better view possible, and both are
// counter-intuitive enough that the naive version gets them wrong.
//
// **An Event is not a log line, it is a counter.** A recurring problem does
// not append a new Event; the existing one is *updated*, its count
// incremented and its last-seen time refreshed. So the interesting payload is
// firstTimestamp and count together — an event first seen eleven days ago with
// thirteen thousand occurrences is a completely different signal from a one-off
// thirty seconds ago, and last-seen alone renders the two identically.
//
// **The retention window runs from last-seen, not from first-seen.** The
// default one-hour TTL is measured against the moment the event was last
// updated, so a problem that recurs steadily is never collected: its
// firstTimestamp can be days or weeks old. "Events only go back an hour" is
// true only for problems that stopped.

// eventItem is a core/v1 Event.
//
// The timestamp fields are the awkward part and are all carried deliberately.
// The original Event type used firstTimestamp/lastTimestamp/count; the newer
// events.k8s.io shape uses eventTime plus a series{count,lastObservedTime}
// block, and the core/v1 endpoint serves *both*, because the API server
// translates rather than migrating. So a real cluster's answer is a mix, and a
// large minority of rows carry a null lastTimestamp. Reading only the legacy
// pair is the single easiest way to get this wrong: those rows do not error,
// they decode to the zero time, sort to the very bottom, and vanish under
// everything else — and being the newer shape, they are disproportionately the
// recent ones.
type eventItem struct {
	Metadata       meta `json:"metadata"`
	InvolvedObject struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"involvedObject"`
	Reason         string    `json:"reason"`
	Message        string    `json:"message"`
	Type           string    `json:"type"`
	Count          int       `json:"count"`
	FirstTimestamp time.Time `json:"firstTimestamp"`
	LastTimestamp  time.Time `json:"lastTimestamp"`
	EventTime      time.Time `json:"eventTime"`
	Series         *struct {
		Count            int       `json:"count"`
		LastObservedTime time.Time `json:"lastObservedTime"`
	} `json:"series,omitempty"`
}

// firstAt and lastAt resolve the two times through every shape the API serves,
// falling back to the object's own creation timestamp — which is always set,
// and for a single-occurrence event is exactly when it happened.
func (e eventItem) firstAt() time.Time {
	if !e.FirstTimestamp.IsZero() {
		return e.FirstTimestamp
	}
	if !e.EventTime.IsZero() {
		return e.EventTime
	}
	return e.Metadata.CreationTimestamp
}

func (e eventItem) lastAt() time.Time {
	if !e.LastTimestamp.IsZero() {
		return e.LastTimestamp
	}
	if e.Series != nil && !e.Series.LastObservedTime.IsZero() {
		return e.Series.LastObservedTime
	}
	if !e.EventTime.IsZero() {
		return e.EventTime
	}
	return e.Metadata.CreationTimestamp
}

// occurrences is how many times this event has fired. Both shapes again, and
// the floor is 1 rather than 0: an event that exists happened at least once,
// and a "0" in that column would read as a bug in the cluster rather than in
// the field this plugin failed to find.
func (e eventItem) occurrences() int {
	if e.Count > 0 {
		return e.Count
	}
	if e.Series != nil && e.Series.Count > 0 {
		return e.Series.Count
	}
	return 1
}

// object names what the event is about, which is the column an operator scans.
func (e eventItem) object() string {
	if e.InvolvedObject.Kind == "" {
		return e.InvolvedObject.Name
	}
	return e.InvolvedObject.Kind + "/" + e.InvolvedObject.Name
}

// oneLine flattens a message for a table cell.
//
// Not truncated, deliberately: an event's message is frequently the entire
// diagnosis — "0/9 nodes are available: 3 Insufficient cpu, 6 node(s) had
// untolerated taint" is the answer, and a clipped version of it sends somebody
// to `kubectl describe` for the half that was cut. Newlines are collapsed
// because a cell containing one breaks the alignment of every renderer that
// draws a table, which is a formatting concern rather than a content one.
//
// What does not print goes with them: an escape, a character that turns the
// direction of the line around. A message is written by whatever may write the
// object, and is text on the page and never an instruction to the terminal it is
// read on.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)), " ")
}

// kubeletSays are the starts of what the kubelet writes itself of a probe that failed:
// one over the network, whose answer it read, and not a command, whose output it copies
// (https://github.com/kubernetes/kubernetes/tree/master/pkg/probe).
var kubeletSays = []string{
	"HTTP probe failed with", `Get "`, "dial tcp", "service unhealthy (responded with", "timeout: health rpc did not complete",
	"error: failed to connect service at", "error: this server does not implement the grpc health protocol",
}

// withoutOutput is an event's message without what a container's program printed, nor
// the command it was run with, either of which can hold a password.
//
// The kubelet puts them there in four places: a probe that runs a command says what
// the command wrote, or which one ran out of time; one that could not be run has the
// runtime's error, with what was printed until then; one that was sent to another host
// has the body it was answered with; and a lifecycle hook says what its command wrote.
// That a probe over the network failed is the kubelet's own sentence and stays, and so
// does the code of a runtime's error. A container that could not be started is the fifth:
// the runtime quotes the program it did not find, and that is the whole command line of a
// container whose command was written as one string.
func withoutOutput(e eventItem) string {
	msg := oneLine(e.Message)
	switch e.Reason {
	case "Unhealthy":
		if probe, said, failed := strings.Cut(msg, " probe failed: "); failed {
			const late = "command timed out"
			switch {
			case strings.HasPrefix(said, late):
				return probe + " probe failed: " + late
			case slices.ContainsFunc(kubeletSays, func(lead string) bool { return strings.HasPrefix(said, lead) }):
				return msg
			}
			return probe + " probe failed"
		}
		if probe, _, errored := strings.Cut(msg, " probe errored"); errored {
			said, why, _ := strings.Cut(msg[len(probe):], ": ")
			if code, _, coded := strings.Cut(why, " desc = "); coded && strings.HasPrefix(code, "rpc error: code = ") {
				return probe + said + ": " + code
			}
			return probe + said
		}
	case "ProbeWarning":
		probe, _, _ := strings.Cut(msg, " probe warning: ")
		return probe + " probe warning"
	case "FailedPostStartHook", "FailedPreStopHook":
		return "the hook's command failed"
	case "Failed":
		for _, lead := range []string{`exec: "`, "executable file `"} {
			if before, _, quoted := strings.Cut(msg, lead); quoted {
				return before + "the container's command could not be run"
			}
		}
	}
	return msg
}

// withheld is events without what a container's program printed in them (withoutOutput),
// and how many had any. For an agent: this list asks for no grant, and a password in it
// would be read with nobody's leave. A person has the terminal it was printed on, or
// can have, and what a probe printed is most of what there is to read of its failure.
func withheld(events []eventItem) ([]eventItem, int) {
	out, n := slices.Clone(events), 0
	for i, e := range out {
		if short := withoutOutput(e); short != oneLine(e.Message) {
			out[i].Message = short
			n++
		}
	}
	return out, n
}

func fetchEvents(ctx context.Context, s selection) ([]eventItem, *view.Error) {
	var out list[eventItem]
	if verr := getJSON(ctx, s, "events", &out); verr != nil {
		return nil, verr
	}
	return out.Items, nil
}

// eventsFor is events as sf may have them, and the warning that goes with it: an agent is
// not given what a container's program printed in one (withheld), and ask is whom to ask for it.
func eventsFor(sf plugin.Surface, events []eventItem, ask string) ([]eventItem, []view.Error) {
	if sf != plugin.SurfaceMCP {
		return events, nil
	}
	events, left := withheld(events)
	if left == 0 {
		return events, nil
	}
	return events, []view.Error{{
		Code:    "kube.events.output",
		Message: format.CountOf(left, "event") + " shown without a container's command or what it printed, which can hold a password",
		Hint:    ask + ", which shows it to them",
	}}
}

func runEventList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	items, unread, verr := readListing(ctx, l, fetchEvents)
	if verr != nil {
		return nil, verr
	}
	// Warnings only unless asked otherwise. This is the difference between a
	// view somebody reads and one they close: Normal events are the routine
	// narration of a cluster working — pulled an image, scheduled a pod,
	// reconciled a volume — and on any cluster running an active operator they
	// outnumber the Warnings by an order of magnitude and say nothing. The
	// full set stays one flag away rather than being unavailable, because
	// "which Normal event stopped happening" is occasionally the question.
	if !req.Bool("normal") {
		kept := items[:0]
		for _, e := range items {
			if e.Type == "Warning" {
				kept = append(kept, e)
			}
		}
		items = kept
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].lastAt().After(items[j].lastAt())
	})
	empty := "no events in " + l.scopeWords()
	if !req.Bool("normal") {
		empty = "no warning events in " + l.scopeWords() + " — " + req.Surface().InputName("normal") + " includes the routine ones"
	}
	items, warnings := eventsFor(req.Surface(), items, plugin.AskOperator("kube event list"))
	t := withEmpty(eventTable(items, l.wide(), true), empty)
	t.Warnings = append(t.Warnings, warnings...)
	// The message is the widest column of a table of events and the one a row
	// that cannot be read has the most to say in.
	return withUnread(t, unread, len(t.Columns)-1), nil
}

func eventTable(events []eventItem, withNS, withType bool) view.Table {
	// An event's reason and message are what the read is for: how often and since
	// when go before either is cut. The object heads nothing, though an event is
	// about one: a name is given its room before any other text is, and a pod's is
	// long enough to leave the message a word or two.
	cols := []view.Column{}
	if withNS {
		cols = append(cols, view.Column{Name: "namespace"})
	}
	cols = append(cols,
		view.Column{Name: "last seen", Kind: view.KindDuration},
		view.Column{Name: "first seen", Kind: view.KindDuration, Priority: 2},
		view.Column{Name: "count", Kind: view.KindNumber, Priority: 1},
	)
	if withType {
		cols = append(cols, view.Column{Name: "type", Kind: view.KindStatus})
	}
	cols = append(cols,
		view.Column{Name: "object"},
		view.Column{Name: "reason"},
		view.Column{Name: "message"},
	)
	t := view.Table{Columns: cols}
	for _, e := range events {
		var row []view.Cell
		if withNS {
			row = append(row, view.Plain(e.Metadata.Namespace))
		}
		row = append(row, ageCell(e.lastAt()), ageCell(e.firstAt()), view.Plain(fmt.Sprintf("%d", e.occurrences())))
		if withType {
			row = append(row, view.Status(e.Type, view.GradeOf(e.Type)))
		}
		t.Add(append(row, view.Plain(e.object()), view.Plain(e.Reason), view.Plain(oneLine(e.Message)))...)
	}
	t.Total = len(t.Rows)
	return t
}
