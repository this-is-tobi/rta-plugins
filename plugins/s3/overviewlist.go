package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The buckets of s3.overview: a list, each one read with requests of its own.
//
// A profile that fences the bucket to the several an application keeps is the
// connection of a tile that names them, and the overview was the capability
// that could not be handed them: its bucket was one name, and a list read as
// text that is in no fence entry. Each bucket is read with its own request (the
// first page of its keys) and not the account with a filter over it, for the
// reason the page for one bucket does not find it by listing the account: a key
// scoped to some buckets may not list the account, and a fence is meant to keep
// the read inside what the connection reaches, which a read of everything with
// the rest thrown away does not. The cost is the number of requests, and these
// constants bound it.

// maxBuckets is the most buckets one overview reads. A tile of thirty buckets
// is thirty-one requests every two minutes to a service that bills and logs
// them, and a list longer than that is a typo or a connection that should be
// several tiles. A cap that is refused is worth more than a tile that quietly
// takes the service's attention. An account of more reads the first thirty by
// name, and the verdict says so.
const maxBuckets = 30

// readsAtOnce is how many buckets one overview has in flight: enough that
// thirty are not thirty round trips in a line, few enough that a tile is not a
// burst against a service that rate-limits by account.
const readsAtOnce = 6

const (
	// rowsInATile is how many rows the compact form has, which is what a
	// dashboard tile holds; what does not fit is one row (foldedRow).
	rowsInATile = 8
	// tileWidth is the longest a row is, key and value, so that a third of a
	// screen shows it on a line. A name is cut to fit it (fitName) before
	// anything else on the row is.
	tileWidth    = 80
	minNameWidth = 12
)

// overviewBuckets is the buckets a call names, or none; a list longer than
// maxBuckets is refused before anything is asked.
//
// The refusal says what the cap is and that this call reaches more, and neither
// how many it reaches nor that the buckets were named: the list is not always
// what the caller wrote, since a call that names none under a profile's fence is
// handed the fence itself, and the host keeps what a fence holds from an agent,
// which a count of it would give back.
func overviewBuckets(req plugin.Request) ([]string, *view.Error) {
	named := bucketNames(req)
	if len(named) <= maxBuckets {
		return named, nil
	}
	hint := "name fewer buckets, or ask the operator to fence fewer"
	if sf := req.Surface(); sf != plugin.SurfaceMCP {
		hint = "name fewer with " + sf.InputName("bucket") + ", or fence fewer in the profile or the tile that names them"
	}
	return nil, view.Errorf("s3.bucket.toomany",
		"an overview reads at most %d buckets, and this call reaches more", maxBuckets).WithHint(hint).WithInput("bucket")
}

// readScope is what a list is read of: the buckets to read, and what the page
// says of the rest.
type readScope struct {
	targets []string
	// named is true when the caller named the buckets, and the account was not
	// listed to find them; total is then 0. Otherwise it is how many buckets the
	// credentials see, of which targets are the first maxBuckets by name.
	named bool
	total int
	// after is how long a bucket may go without a write, and 0 when nobody asked.
	after time.Duration
}

func (s readScope) capped() bool { return !s.named && s.total > len(s.targets) }

// scopeOf finds the buckets to read. None named is the account's listing, which
// is the one request the page makes beyond a request a bucket, and a key that
// cannot make it is the error it always was: there is nothing to read the
// buckets of.
func scopeOf(ctx context.Context, req plugin.Request, client *minio.Client, named []string) (readScope, *view.Error) {
	if len(named) > 0 {
		return readScope{targets: named, named: true}, nil
	}
	account, err := client.ListBuckets(ctx)
	if err != nil {
		return readScope{}, classifyListing(err, req)
	}
	sort.Slice(account, func(i, j int) bool { return account[i].Name < account[j].Name })
	scope := readScope{total: len(account)}
	for _, b := range account[:min(len(account), maxBuckets)] {
		scope.targets = append(scope.targets, b.Name)
	}
	return scope, nil
}

// bucketRead is what was read of one bucket of a list.
type bucketRead struct {
	name string
	// page is what the bucket holds: over the first page of its keys, which is the
	// whole of the compact form's reading, or over the detail's walk.
	page held
	// head is how the bucket keeps what is in it, which the detail alone asks.
	head bucketHead
	// unread is why the bucket's keys could not be read: not there, refused, or a
	// service that failed it.
	unread *view.Error
	// recency is how its newest write stands to what was asked of it.
	recency recency
}

// eachAtOnce runs read for each of n, readsAtOnce at a time, and returns when
// all have. The gate is taken before the goroutine is started and not inside it,
// so that thirty buckets are never thirty goroutines waiting.
func eachAtOnce(n int, read func(i int)) {
	gate := make(chan struct{}, readsAtOnce)
	var wg sync.WaitGroup
	for i := range n {
		gate <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-gate; wg.Done() }()
			read(i)
		}()
	}
	wg.Wait()
}

// listOverview is the page of several buckets, or of the account's.
//
// **One deadline for the page.** The compact form is a request a bucket, six at
// a time, and holds to the overview's bound (overviewTimeout) as one bucket's
// page does. The detail is several requests a bucket and a page a person asked
// for, so its deadline grows with the number of rounds of six it takes: the
// bound a bucket is given alone, for each round. It is one deadline from the
// start of the call, not one for each bucket, so a service that answers nothing
// is given up on at the end of it and not once for each bucket.
//
// **A bucket that does not answer by then is a row, and the others stand.** The
// deadline fails every read still in flight or not yet begun with s3.timeout,
// and a bucket whose read failed that way is `could not be read — did not answer
// in time` like any other (unreadWhy), named by the verdict. It is the endpoint
// that answers none of them that is the error (serviceFailure), as it is for any
// other failure the service gives every bucket alike. Only the caller's own
// cancel ends the call, since nobody is left to read the page.
func listOverview(caller context.Context, req plugin.Request, client *minio.Client, named []string) (view.View, error) {
	started := time.Now()
	detail := req.Bool("detail")

	listing, cancel := context.WithTimeout(caller, overviewTimeout)
	scope, verr := scopeOf(listing, req, client, named)
	cancel()
	if verr != nil {
		return nil, verr
	}

	budget := overviewTimeout
	if detail {
		budget *= time.Duration(max(1, (len(scope.targets)+readsAtOnce-1)/readsAtOnce))
	}
	ctx, cancel := context.WithDeadline(caller, started.Add(budget))
	defer cancel()

	prefix := req.String("prefix")
	reads := make([]bucketRead, len(scope.targets))
	eachAtOnce(len(reads), func(i int) {
		if detail {
			reads[i] = readBucketDetail(ctx, req, client, scope.targets[i], prefix)
		} else {
			reads[i] = readBucketPage(ctx, req, client, scope.targets[i], prefix)
		}
	})
	if verr := ctxErr(caller, req); verr != nil {
		return nil, verr
	}
	if verr := serviceFailure(reads); verr != nil {
		return nil, verr
	}
	scope.after = req.Duration(staleField.Name)
	for i, r := range reads {
		if r.unread == nil {
			reads[i].recency = r.page.recency(scope.after)
		}
	}
	sortByStaleness(reads)
	if detail {
		return detailedBuckets(caller, req, scope, reads, prefix), nil
	}
	return compactBuckets(req, scope, reads, prefix), nil
}

// readBucketPage is the compact form's reading of a bucket: one request, for the
// first page of its keys. Whether the bucket is there is what that request says,
// so a name that is not is a row and not a second request to find out.
func readBucketPage(ctx context.Context, req plugin.Request, client *minio.Client, name, prefix string) bucketRead {
	page, unread := readFirstPage(ctx, req.With(map[string]any{"bucket": name}), client, name, prefix)
	return bucketRead{name: name, page: page, unread: unread}
}

// readBucketDetail is the detail of one bucket: what it holds over the first walkKeys
// keys, how it keeps versions, and what its rules do. Three requests of a bucket of a
// page of keys, and five of a large one.
//
// The keys first, since whether the bucket is there is what their listing says: one
// that is not has no settings to ask for, and one that did not answer has had its
// time. A bucket the key may not list may still say how it keeps versions.
func readBucketDetail(ctx context.Context, req plugin.Request, client *minio.Client, name, prefix string) bucketRead {
	one := req.With(map[string]any{"bucket": name})
	r := bucketRead{name: name}
	r.page, r.unread = walkFirstKeys(ctx, one, client, name, prefix)
	if r.unread == nil || r.unread.Code == "s3.denied" {
		r.head = readSettings(ctx, one, client, name)
	}
	return r
}

// bucketLevel is whether a failure is the bucket's own, as opposed to the
// service's: a name that is not there, a bucket the key may not list.
func bucketLevel(verr *view.Error) bool {
	switch verr.Code {
	case "s3.bucket.notfound", "s3.denied", "s3.bucket.invalid":
		return true
	}
	return false
}

// serviceFailure is the error of a page in which no bucket could be read and
// none for a reason of its own: a service that cannot be reached, or rejects the
// credentials, fails every bucket the same way, and a page of rows that all say
// so is that error told once for each. The first, since they are the same. A
// bucket that is not there, or not the key's to list, is an answer and stays a
// row, however many of them there are.
func serviceFailure(reads []bucketRead) *view.Error {
	for _, r := range reads {
		if r.unread == nil || bucketLevel(r.unread) {
			return nil
		}
	}
	if len(reads) == 0 {
		return nil
	}
	return reads[0].unread
}

// troubles are the facts of a bucket that could not be read, for the verdict: the
// bucket, when its keys could not, and else each of its settings that failed.
func (r bucketRead) troubles() []string {
	name := plugin.ListedName(r.name)
	if r.unread != nil {
		return []string{name}
	}
	var out []string
	for _, key := range r.head.failed() {
		out = append(out, name+" "+key)
	}
	return out
}

// listVerdict is the status row of a list: ok, or a warning that names the buckets
// nothing was written to for longer than asked, or where there are none of those the
// ones that could not be read (view.Verdict has why in that order). When it read some
// of an account's buckets and not all, how many: the ok of an account of forty-one
// buckets is a claim about the thirty that were read, and the verdict is where that is
// said. Neither ok nor a warning where one was read in part and its age was asked
// (cannotTell).
func listVerdict(reads []bucketRead, scope readScope) view.Pair {
	var items []string
	troubled := 0
	for _, r := range reads {
		if t := r.troubles(); len(t) > 0 {
			items = append(items, t...)
			troubled++
		}
	}
	word, says := view.GradeOK, []string(nil)
	if quiet := staleVerdict(reads); quiet != "" {
		word, says = view.GradeWarn, append(says, quiet)
	} else if len(items) > 0 {
		word = view.GradeWarn
		if joined := strings.Join(items, ", "); len(items) <= 3 && utf8.RuneCountInString(joined) <= 40 {
			says = append(says, joined+" could not be read")
		} else {
			says = append(says, format.CountOf(troubled, "bucket")+" could not be read, first "+fitName(items[0], 24))
		}
	}
	if scope.capped() {
		says = append(says, strconv.Itoa(len(scope.targets))+" of "+strconv.Itoa(scope.total)+" buckets read")
	}
	if line, found := untoldVerdict(reads, says); found && word == view.GradeOK {
		return line
	}
	return view.StatusLine(word, strings.Join(says, "; "))
}

// bucketsRow is how many buckets the page is about: the ones named, or the ones
// the credentials see.
func bucketsRow(scope readScope) string {
	if scope.named {
		return strconv.Itoa(len(scope.targets)) + " named"
	}
	return strconv.Itoa(scope.total)
}

// listHead is what both forms of the page open with: the verdict, what is counted, and
// the prefix the counts are held to.
func listHead(scope readScope, reads []bucketRead, prefix string) []view.Pair {
	pairs := []view.Pair{listVerdict(reads, scope), {Key: "buckets", Value: bucketsRow(scope)}}
	if prefix != "" {
		pairs = append(pairs, namedLine("prefix", prefix))
	}
	return pairs
}

// keyset is the keys a page has, so that no two rows share one.
type keyset map[string]bool

// claim is the first of the candidates the page does not have yet, taken. When
// they are all taken it is the last, with `bucket ` in front of it for as many
// times as it takes: a bucket named like a key of the page itself (status,
// buckets, prefix, more and address are all valid bucket names) is `bucket
// status`, and only then. A reader that looks the page up by key, an agent or a
// tile that colours `status`, would otherwise get the bucket's row in place of
// the verdict.
func (k keyset) claim(candidates ...string) string {
	for _, c := range candidates {
		if !k[c] {
			k[c] = true
			return c
		}
	}
	key := candidates[len(candidates)-1]
	for k[key] {
		key = "bucket " + key
	}
	k[key] = true
	return key
}

// compactBuckets is the tile of several buckets: the verdict, what is counted,
// a row for each bucket, and where it is last.
//
// The keys the page uses itself are taken whether or not this page has the row:
// whether `more` or `prefix` is there depends on how many buckets the account
// has and on the filter, and a reader should not have to tell a bucket's row
// from the page's by which of them happened to be there.
func compactBuckets(req plugin.Request, scope readScope, reads []bucketRead, prefix string) view.KeyValue {
	pairs := listHead(scope, reads, prefix)
	room := rowsInATile - len(pairs) - 1
	shown, folded := reads, []bucketRead(nil)
	if len(reads) > room {
		shown, folded = reads[:room-1], reads[room-1:]
	}
	keys := keyset{"status": true, "buckets": true, "prefix": true, "more": true, "address": true}
	for _, r := range shown {
		value, name := bucketValue(r), plugin.ListedName(r.name)
		// The name cut to the room the row has, and in full when another bucket
		// was cut to the same thing: a name too cut to tell from another is no
		// name, and the row is long instead (fitName).
		key := keys.claim(fitName(name, tileWidth-2-utf8.RuneCountInString(value)), name)
		line := view.Pair{Key: key, Value: value}
		if r.recency == stale {
			line.Status = view.GradeWarn
		}
		pairs = append(pairs, line)
	}
	if len(folded) > 0 {
		pairs = append(pairs, foldedRow(folded))
	}
	return view.KeyValue{Pairs: append(pairs, addressLine(req)), Numbers: bucketNumbers(scope, reads)}
}

// bucketNumbers are the counts of the page as a program reads them. Never one for each
// bucket, whose name is not a number's.
func bucketNumbers(scope readScope, reads []bucketRead) map[string]float64 {
	unreadable, quiet := 0, 0
	for _, r := range reads {
		if r.unread != nil {
			unreadable++
		}
		if r.recency == stale {
			quiet++
		}
	}
	n := map[string]float64{"buckets": float64(max(scope.total, len(scope.targets))), "buckets_unreadable": float64(unreadable)}
	if scope.after > 0 {
		n["buckets_stale"] = float64(quiet)
	}
	return n
}

// bucketValue is the row of one bucket: what could not be read of it, or when the
// newest object was written, what they take and how many there are. In that order,
// since a tile cuts a row from its end, and that a backup stopped is the thing to see
// of the three.
//
// A full first page has a count to lead with instead, and its newest is no more than
// a bound: the bucket has been written then or since, which a bucket whose keys are
// dates, listed oldest first, makes a very different thing from its newest.
func bucketValue(r bucketRead) string {
	p := r.page
	switch {
	case r.unread != nil:
		return view.CouldNotRead(unreadWhy(r.unread))
	case p.partial && p.objects == 0:
		return "0+ objects (first page)"
	case r.recency == untold:
		return "cannot tell when last written · " + strconv.Itoa(p.objects) + "+ objects · newest read " + format.Ago(p.newest)
	case p.partial:
		return strconv.Itoa(p.objects) + "+ objects · over " + format.Bytes(p.bytes) + " · newest " + format.Ago(p.newest) + " or later"
	case r.recency == stale && p.objects == 0:
		return p.silence()
	case p.objects == 0:
		return "0 objects"
	}
	written := "newest " + format.Ago(p.newest)
	if r.recency == stale {
		written = p.silence()
	}
	return written + " · " + format.Bytes(p.bytes) + " · " + format.CountOf(p.objects, "object")
}

// foldedRow is what does not fit a tile, as one row: how many buckets, and that
// they are all well, or how many are not and in what way. What is wrong sorts first,
// so a row that says some are not well is only for a tile with more of them than it
// has rows, and is graded for them: its text opens with a count.
func foldedRow(rest []bucketRead) view.Pair {
	quiet, unread, unsaid := 0, 0, 0
	for _, r := range rest {
		switch {
		case r.unread != nil:
			unread++
		case r.recency == stale:
			quiet++
		case r.recency == untold:
			unsaid++
		}
	}
	says := []string{format.CountOf(len(rest), "bucket")}
	if quiet > 0 {
		says = append(says, strconv.Itoa(quiet)+" not written lately")
	}
	if unread > 0 {
		says = append(says, strconv.Itoa(unread)+" could not be read")
	}
	if unsaid > 0 {
		says = append(says, "cannot tell for "+strconv.Itoa(unsaid))
	}
	if len(says) == 1 {
		says = append(says, "all ok")
	}
	line := view.Pair{Key: "more", Value: strings.Join(says, ", ")}
	if quiet+unread > 0 {
		line.Status = view.GradeWarn
	}
	return line
}

// fitName cuts a name to the room it has, with an ellipsis, so that the row it is
// the key of stays on a line. Never to less than minNameWidth: a name too cut to
// tell from another is no name, and the row is long instead.
func fitName(name string, room int) string {
	room = max(room, minNameWidth)
	if utf8.RuneCountInString(name) <= room {
		return name
	}
	return string([]rune(name)[:room-1]) + "…"
}

// sortByStaleness puts the buckets worst first, which for a tile is the order in
// which it is cut from the bottom: what is older than somebody asked for, what could
// not be read, what had a setting that failed, what nobody can tell the age of though
// it was asked, what holds nothing, then the one written longest ago. A backup bucket
// whose newest object is a week old is a backup that has stopped, and it is the row a
// glance should find. Last, the ones read in part: the newest of a first page is not the
// bucket's, and where keys are dates it is among its oldest, so by that date the
// busiest bucket of an account was its stalest. By name within them, so that the same
// account is the same page.
func sortByStaleness(reads []bucketRead) {
	rank := func(r bucketRead) int {
		switch {
		case r.recency == stale:
			return 0
		case r.unread != nil:
			return 1
		case len(r.head.failed()) > 0:
			return 2
		case r.recency == untold:
			return 3
		case r.page.partial:
			return 6
		case r.page.objects == 0:
			return 4
		}
		return 5
	}
	sort.SliceStable(reads, func(i, j int) bool {
		a, b := reads[i], reads[j]
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra < rb
		}
		if !a.page.partial && !a.page.newest.Equal(b.page.newest) {
			return a.page.newest.Before(b.page.newest)
		}
		return a.name < b.name
	})
}

// detailedBuckets is the page of several buckets with the detail of each: the status
// block, then a table with a row for each bucket, worst first as on the tile. One table
// and not a section each, since what is asked of several is which of them, and the page
// for one bucket alone has the rest. It is said to be partial when it read part of an
// account.
func detailedBuckets(ctx context.Context, req plugin.Request, scope readScope, reads []bucketRead, prefix string) view.View {
	p := plugin.NewPage(ctx, req)
	p.Put("status", view.KeyValue{Pairs: append(listHead(scope, reads, prefix), addressLine(req)), Numbers: bucketNumbers(scope, reads)})
	p.PutAs("buckets", "buckets", detailTable(scope, reads))
	if scope.capped() {
		p.Warn(&view.Error{
			Code:    "s3.buckets.partial",
			Message: fmt.Sprintf("read %d of %d buckets, the first by name", len(scope.targets), scope.total),
			Hint:    nextCall(req, "s3.bucket.list") + " lists every one",
		})
	}
	return p.View()
}

// detailTable is a row for each bucket of the detail. The columns a narrow terminal
// gives up go from what is a choice of the bucket's owner to what it holds. The total
// is the account's, so that a table of the first thirty is seen to be cut.
func detailTable(scope readScope, reads []bucketRead) view.Table {
	t := view.Table{
		Empty: "the credentials see no bucket",
		Columns: []view.Column{
			{Name: "Bucket", Kind: view.KindName},
			{Name: "Status", Kind: view.KindStatus},
			{Name: "Newest", Kind: view.KindTimestamp},
			{Name: "Objects", Kind: view.KindNumber, Priority: 2},
			{Name: "Size", Kind: view.KindBytes, Priority: 1},
			{Name: "Versioning", Priority: 3},
			{Name: "Retention", Priority: 1},
		},
	}
	for _, r := range reads {
		newest, objects, size := r.cells()
		t.Add(view.Name(r.name), r.status(), newest, objects, size,
			settingCell(r.head.versioning, r.head.versioningErr), settingCell(r.head.retention, r.head.retentionErr))
	}
	t.Total = max(scope.total, len(t.Rows))
	return t
}

func (r bucketRead) status() view.Cell {
	if r.recency == stale {
		return view.Status(r.page.silence(), view.GradeWarn)
	}
	if r.unread != nil {
		return view.Status(unreadWhy(r.unread), view.GradeWarn)
	}
	if failed := r.head.failed(); len(failed) > 0 {
		return view.Status(strings.Join(failed, ", ")+" could not be read", view.GradeWarn)
	}
	if r.recency == untold {
		return view.Status("cannot tell, "+readInPart, view.GradePlain)
	}
	return view.Status("ok", view.GradeOK)
}

// cells are when the newest object of a bucket was written, how many there are and
// what they take. Those of a bucket read in part are bounds, which are text and no
// number: a program that added the sizes up would have the sum of what was read.
func (r bucketRead) cells() (newest, objects, size view.Cell) {
	p := r.page
	switch {
	case r.unread != nil:
		return view.Plain(""), view.Plain(""), view.Plain("")
	case p.partial && p.objects == 0:
		return view.Plain(""), view.Plain("0+"), view.Plain("")
	case p.partial:
		return view.Plain(format.Ago(p.newest) + " or later"), view.Plain(strconv.Itoa(p.objects) + "+"), view.Plain("over " + format.Bytes(p.bytes))
	case p.objects == 0:
		return view.Plain(""), view.Count(0), view.Bytes(int64(0))
	}
	return view.Ago(p.newest), view.Count(p.objects), view.Bytes(p.bytes)
}

func settingCell(value string, verr *view.Error) view.Cell {
	if verr != nil {
		return view.Plain(unreadWhy(verr))
	}
	return view.Plain(value)
}
