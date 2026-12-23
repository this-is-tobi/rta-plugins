package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// held is what was counted of a bucket's keys, over a first page or over a walk of
// a few: the objects, their size, and the newest write — the line a backup bucket is
// read for, since a bucket whose newest object is a week old is a backup that has
// stopped.
//
// partial is that there are more keys than were read, or, for a page that came back
// full, that there may be. Every line made of one says so: "2000 objects" of a bucket
// that has two million reads as the whole of it, and a size or a newest write beside
// it reads as the bucket's too.
type held struct {
	objects int
	bytes   int64
	newest  time.Time
	partial bool
	// last is the last key read, which is where a walk that stopped had come to.
	last string
}

func (h *held) add(obj minio.ObjectInfo) {
	h.last = obj.Key
	// A zero-byte directory marker is not an object anybody stored (see
	// runObjectTree).
	if strings.HasSuffix(obj.Key, "/") {
		return
	}
	h.objects++
	h.bytes += obj.Size
	if obj.LastModified.After(h.newest) {
		h.newest = obj.LastModified
	}
}

// sizeLine is what the objects take together. It is the line to watch of a bucket
// (Figure), whose size is what a rule that stopped expiring shows in, and only where
// it was read whole: the size of a first page is the same at every refresh.
func (h held) sizeLine() view.Pair {
	if h.partial {
		return view.Pair{Key: "size", Value: "at least " + format.Bytes(h.bytes)}
	}
	return view.Pair{Key: "size", Value: format.Bytes(h.bytes), Figure: "size_bytes"}
}

// newestLine is when the last object was written, and what the reader should know of
// it where it is the last of the keys read and not of the bucket.
func (h held) newestLine(ofPart string) view.Pair {
	when := format.Ago(h.newest) + " (" + h.newest.Format("2006-01-02 15:04") + ")"
	if h.partial {
		when += " — " + ofPart
	}
	return view.Pair{Key: "newest", Value: when}
}

// numbers are the counts as a program reads them, and none for a bucket read in part,
// whose count is how far the read went.
func (h held) numbers() map[string]float64 {
	if h.partial {
		return nil
	}
	n := map[string]float64{"objects": float64(h.objects), "size_bytes": float64(h.bytes)}
	if h.objects > 0 {
		n["newest_age_seconds"] = max(0, time.Since(h.newest).Truncate(time.Second).Seconds())
	}
	return n
}

// readFirstPage lists one page of the bucket's keys, a thousand at most, and
// stops there: the iterator pulls a page at a time in this goroutine, so breaking
// at the last key of the first leaves the second unasked.
//
// **A page that is full may be all of the bucket, and is said not to be.** The
// listing's answer to whether there is more is on the page and not in the keys,
// and the iterator keeps it to itself; a bucket of exactly a thousand reads
// "1000+", where the detail's peek for one more key tells them apart. The newest
// write is the newest of what was read: S3 lists in key order, and a bucket whose
// keys are dates lists its oldest first, so the row says it is of the page.
func readFirstPage(ctx context.Context, req plugin.Request, client *minio.Client, bucket, prefix string) (held, *view.Error) {
	var h held
	read := 0
	for obj := range listObjects(ctx, client, bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true, MaxKeys: firstPageKeys}) {
		if obj.Err != nil {
			return h, classify(obj.Err, req)
		}
		h.add(obj)
		if read++; read == firstPageKeys {
			h.partial = true
			break
		}
	}
	return h, nil
}

// walkFirstKeys counts a bucket over at most walkKeys keys.
//
// **Stopped at the budget, not one key past it.** The iterator only knows
// there is a key beyond the last of a page by fetching the next page, so
// reading the 2001st to find out whether the 2000th was the end cost a whole
// third page, a thousand keys of metadata, to answer yes or no. The walk breaks
// as soon as the budget is read and asks the server for the one key that
// follows it, which is the same answer in a request that carries one line. A
// bucket of exactly the budget is the case that distinguishes the two:
// nothing follows, and it is not partial.
func walkFirstKeys(ctx context.Context, req plugin.Request, client *minio.Client, bucket, prefix string) (held, *view.Error) {
	var h held
	read := 0
	for obj := range listObjects(ctx, client, bucket, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if obj.Err != nil {
			return h, classify(obj.Err, req)
		}
		h.add(obj)
		if read++; read == walkKeys {
			break
		}
	}
	if verr := ctxErr(ctx, req); verr != nil {
		return h, verr
	}
	if read < walkKeys {
		return h, nil
	}
	more, err := hasKeyAfter(ctx, client, bucket, prefix, h.last)
	if err != nil {
		return h, classify(err, req)
	}
	h.partial = more
	return h, ctxErr(ctx, req)
}

// hasKeyAfter asks whether the bucket holds anything after key: one listing
// of one key, which is all a yes or a no needs.
func hasKeyAfter(ctx context.Context, client *minio.Client, bucket, prefix, key string) (bool, error) {
	for obj := range listObjects(ctx, client, bucket, minio.ListObjectsOptions{
		Prefix: prefix, Recursive: true, StartAfter: key, MaxKeys: 1,
	}) {
		if obj.Err != nil {
			return false, obj.Err
		}
		return true, nil
	}
	return false, nil
}

// contentsPage is what a bucket holds, as the detail says it.
func contentsPage(req plugin.Request, prefix string, h held, after time.Duration) view.KeyValue {
	count := format.CountOf(h.objects, "object")
	if h.partial {
		count = strconv.Itoa(h.objects) + "+ objects — read through " + plugin.ListedName(h.last) + " in key order; " +
			req.Surface().CapabilityName("s3.object.tree") + " reads further"
	}
	var pairs []view.Pair
	if prefix != "" {
		pairs = append(pairs, namedLine("prefix", prefix))
	}
	return view.KeyValue{Pairs: append(pairs, h.lines(count, "the newest of the keys read, not necessarily of the bucket", after)...), Numbers: h.numbers()}
}

// lines are how many objects a bucket holds, and of one that holds any what they take
// and when the newest was written.
func (h held) lines(count, ofPart string, after time.Duration) []view.Pair {
	objects := view.Pair{Key: "objects", Value: count}
	if h.objects == 0 {
		return []view.Pair{h.staleLine(objects, after)}
	}
	return []view.Pair{objects, h.sizeLine(), h.staleLine(h.newestLine(ofPart), after)}
}
