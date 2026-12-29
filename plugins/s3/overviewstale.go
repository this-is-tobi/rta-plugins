package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// staleField is how long a bucket may go without a write before the overview warns of
// it. It is there for the backup that stopped: nothing fails, the bucket answers, and
// the only thing that says so is a newest object that gets older.
//
// **Off until somebody asks.** Most buckets are quiet for good reasons, and how long is
// too long is known to whoever writes to one and to nobody else: a default would be
// amber over every archive. 0s is off as well, which is how a tile about other buckets
// leaves out the one the configuration has.
var staleField = plugin.Field{Name: "stale-after", Type: plugin.Duration, Config: "stale-after", Min: "0s",
	Help: "warn of a bucket with nothing written for longer than this, 36h for a daily backup — off when not given, or 0s"}

// recency is how a bucket's newest write stands to the age somebody asked about.
type recency int

const (
	// notAsked is no age to hold it to, or a bucket whose keys could not be read,
	// which is trouble of its own.
	notAsked recency = iota
	recent
	stale
	// untold is a bucket read in part whose keys read are all older than asked. The
	// rest may hold a write of a minute ago: S3 lists in the order of the keys, and
	// where those are dates the oldest come first. So it is no warning, and it is not
	// called ok either, since the page was asked and did not find out.
	untold
)

// recency judges what was read. The newest of a part of a bucket is as old as the
// bucket's or older, so a part written to lately is enough to say the bucket was. A
// bucket that holds nothing is one the backup is not in.
func (h held) recency(after time.Duration) recency {
	switch {
	case after <= 0:
		return notAsked
	case h.objects > 0 && time.Since(h.newest) <= after:
		return recent
	case h.partial:
		return untold
	}
	return stale
}

// silence is for how long nothing was written, or that there is nothing at all, in the
// few words a tile has beside a bucket's name.
func (h held) silence() string {
	if h.objects == 0 {
		return "no objects"
	}
	return "nothing for " + format.Uptime(time.Since(h.newest))
}

// silenceInFull is silence for the verdict, which is read with nothing beside it.
func (h held) silenceInFull() string {
	if h.objects == 0 {
		return "holds no objects"
	}
	return "nothing written for " + format.Uptime(time.Since(h.newest))
}

// readInPart is why the page cannot tell. A `prefix` that narrows the bucket to what
// can be read whole is the way out, which the description says.
const readInPart = "read in part"

// cannotTell is the line a page opens with when it was asked how old a bucket's newest
// write is and could not find out. Neither ok nor a warning: green would say that the
// backup ran, and amber would stay for as long as the bucket is large.
func cannotTell(what, why string) view.Pair {
	value := "cannot tell when " + what + " last written"
	if why != "" {
		value += " — " + why
	}
	return view.Pair{Key: view.StatusKey, Value: value, Status: view.GradePlain}
}

// bucketVerdict is the line the page of one bucket opens with, in both its forms.
func bucketVerdict(h held, unread *view.Error, head bucketHead, after time.Duration) view.Pair {
	var found view.Verdict
	if unread != nil {
		found.Unread("objects")
	}
	found.Unread(head.failed()...)
	if unread == nil {
		switch h.recency(after) {
		case stale:
			found.Warn(h.silenceInFull())
		case untold:
			if found.OK() {
				return cannotTell("it was", readInPart)
			}
		}
	}
	return found.Line()
}

// staleLine is the line of a bucket's page that shows the trouble, the count of one that
// holds nothing and the newest of another: it says what is wrong in front of what it
// says anyway, since a tile's title takes its words from the first line in colour, and
// "1w ago" there is nobody's trouble.
func (h held) staleLine(line view.Pair, after time.Duration) view.Pair {
	if h.recency(after) != stale {
		return line
	}
	line.Value = h.silence()
	if h.objects > 0 {
		line.Value += " (" + h.newest.UTC().Format("2006-01-02 15:04 UTC") + ")"
	}
	line.Status = view.GradeWarn
	return line
}

// staleVerdict names the first of the stale buckets, which is the first row of the
// page, and counts the others. "" for none.
func staleVerdict(reads []bucketRead) string {
	first, more := "", 0
	for _, r := range reads {
		switch {
		case r.recency != stale:
		case first == "":
			first = fitName(plugin.ListedName(r.name), 24) + ": " + r.page.silenceInFull()
		default:
			more++
		}
	}
	if more > 0 {
		first += ", and " + strconv.Itoa(more) + " more"
	}
	return first
}

// untoldVerdict is cannotTell for the buckets nobody can tell of, and false for none.
func untoldVerdict(reads []bucketRead, also []string) (view.Pair, bool) {
	var names []string
	for _, r := range reads {
		if r.recency == untold {
			names = append(names, fitName(plugin.ListedName(r.name), 20))
		}
	}
	switch len(names) {
	case 0:
		return view.Pair{}, false
	case 1:
		return cannotTell(names[0]+" was", strings.Join(append([]string{readInPart}, also...), "; ")), true
	}
	return cannotTell(names[0]+" and "+strconv.Itoa(len(names)-1)+" more were", strings.Join(also, "; ")), true
}
