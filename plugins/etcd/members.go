package main

import (
	"context"
	"errors"
	"fmt"
	stdnet "net"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// catchUpEntries is how far behind its leader a member may fall before it
// can no longer be brought level from the log: etcd keeps this many entries
// after each snapshot (--experimental-snapshot-catchup-entries, 5000 unless
// changed), and a follower further back than that is sent a whole snapshot
// instead. Past it a member is not slow, it is expensive to repair, which is
// the line worth grading — the same cliff redis's replication backlog is.
const catchUpEntries = 5000

// memberTimeout bounds each member's own answer, so one that drops packets
// costs a call this long rather than a call as long as every member's wait
// added up. The members are asked together, so it is also the whole cost.
//
// Two seconds, because a tile re-runs the overview and a member that is down
// costs every refresh the full wait: a member that answers a status does it in
// milliseconds on the network its peers share, and one that has not by two
// seconds is the finding. Three held a refresh for three.
const memberTimeout = 2 * time.Second

// memberRow is one member as the member list names it and, where it could be
// asked, as it reports itself.
type memberRow struct {
	id         uint64
	name       string
	clientURLs []string
	learner    bool
	// st is the member's own status, and nil for a member that was not or
	// could not be asked, in which case why says which and what to do.
	st  *clientv3.StatusResponse
	why string
	// notAsked marks a member that was never dialled, as opposed to one that
	// was dialled and did not answer.
	notAsked bool
}

// leaderView is the leader as the endpoint named it, and its status when the
// leader could be asked: the figure every other member's distance is read
// against.
type leaderView struct {
	id uint64
	st *clientv3.StatusResponse
}

// memberList is the member list as the endpoint holds it, read without asking
// the cluster to agree on it.
//
// **A linearizable read, which is the default, needs a quorum, and the one
// time this view is opened in earnest is when there is not one.** Against a
// cluster that has lost its majority the call waits for an answer no member
// can give until its context ends: the overview hung for as long as the
// caller let it, on exactly the outage it exists to explain, and the
// endpoint's own status, which does answer, was never shown. The list is
// membership, which changes only by an operator's own command, so a member's
// own copy is as good as the cluster's.
func memberList(ctx context.Context, c *clientv3.Client) (*clientv3.MemberListResponse, error) {
	return c.MemberList(ctx, clientv3.WithSerializable())
}

// askMembers reads every member's own status, the endpoint's own from the
// status already in hand and the others from the client URLs they advertise.
//
// **Two connections are not asked of the others.** Through a kube: or ssh:
// forward the host opened one pipe to one member, and every other member's
// advertised URL is a name from inside the cluster that this machine is not
// on: dialling them would cost a timeout each to learn nothing, and ask a
// stranger's address with this connection's credentials. And a username over
// plaintext is a token that would be handed, with each call, to whatever
// host a member's list names — a member list is data the cluster supplies,
// and a compromised member could point it anywhere. Over TLS the certificate
// has to vouch for the host first, which is what makes the same dial safe,
// for a member that advertises an https:// URL: one that advertises http://
// is dialled in the clear whatever the connection was (tokenSafeAt), and is
// not asked while a username is in play. All three say so in the member's row
// rather than leaving it to read as down.
//
// A member this machine cannot reach, for whatever reason — advertised
// names are the cluster's own, and a published port rarely reaches them —
// reads "unreachable" with why, which is a fact about the route from here and
// not necessarily about the member.
func askMembers(ctx context.Context, c *clientv3.Client, req plugin.Request, self *clientv3.StatusResponse) ([]memberRow, error) {
	resp, err := memberList(ctx, c)
	if errors.Is(err, rpctypes.Error(rpctypes.ErrGRPCNotSupportedForLearner)) {
		// A learner serves its own status and serializable reads and refuses
		// the member list, which is the one thing that names the others. The
		// endpoint is a member and this is what it can say; the rest are
		// asked of a voting member, and the view says so.
		return []memberRow{{id: self.Header.MemberId, learner: true, st: self}}, nil
	}
	if err != nil {
		return nil, classify(err, req)
	}
	rows := make([]memberRow, 0, len(resp.Members))
	for _, m := range resp.Members {
		rows = append(rows, memberRow{id: m.ID, name: m.Name, clientURLs: m.ClientURLs, learner: m.IsLearner})
	}

	skip := whyNotAsked(req)
	var wg sync.WaitGroup
	for i := range rows {
		r := &rows[i]
		switch {
		case r.id == self.Header.MemberId:
			r.st = self
		case len(r.clientURLs) == 0:
			r.why = "has not started: no client URL yet"
		case skip != "":
			r.notAsked, r.why = true, skip
		case !tokenSafeAt(req, r.clientURLs[0]):
			r.notAsked, r.why = true, "advertises "+plugin.ListedName(r.clientURLs[0])+", which is not https://, so "+
				"the credentials are not sent to it"
		default:
			wg.Add(1)
			go func() {
				defer wg.Done()
				mctx, cancel := context.WithTimeout(ctx, memberTimeout)
				defer cancel()
				if st, err := c.Status(mctx, r.clientURLs[0]); err != nil {
					r.why = unreachableAt(err, r.clientURLs[0])
				} else {
					r.st = st
				}
			}()
		}
	}
	wg.Wait()
	return rows, nil
}

func whyNotAsked(req plugin.Request) string {
	sf := req.Surface()
	switch {
	case req.Tunnel() != plugin.TunnelNone:
		return "the " + string(req.Tunnel()) + ": forward reaches one member; run this from inside the cluster's network to ask the rest"
	case req.String("username") != "" && !overTLS(req):
		return "not over TLS, so the credentials are not sent to an address the member list names; " +
			"an https:// endpoint, or " + sf.SettingName("tls", "ca-file", "tls-server-name") + ", turns TLS on " +
			"for a cluster whose client port serves it, and the others are then asked"
	}
	return ""
}

// overTLS is whether the connection is TLS: a setting asks for it
// (plugin.Service.TLS), or the endpoint is https://, which requires it with no
// setting at all. Read by the setting alone, a username over an https://
// endpoint, the usual secured cluster, was refused the other members as if its
// token travelled in the clear.
func overTLS(req plugin.Request) bool {
	endpoint := strings.ToLower(endpointOf(req))
	switch {
	case strings.HasPrefix(endpoint, "https://"):
		return true
	case strings.HasPrefix(endpoint, "http://"):
		return false
	}
	seen, verr := read(req)
	if verr != nil {
		return false
	}
	// A plan that cannot be read is no TLS: the answer this decides is whether a
	// token leaves, and no is the one that keeps it.
	plan, verr := service.TLS(seen)
	return verr == nil && plan.Config != nil
}

// tokenSafeAt is whether a member advertised at url may be handed this call's
// token: always without a username, and with one only at an https:// URL.
//
// **The scheme is the member's to choose, and the client obeys it.** etcd's
// client dials an http:// endpoint in the clear whatever TLS the connection
// that fetched the list was given, and attaches the auth token to every call
// it makes on any connection (measured: a client built with TLS and a token
// sent that token to an http:// address in the clear). The member list is data
// the cluster supplies, so the check that makes asking the others safe over
// TLS, the certificate vouching for the host, only exists for a URL that
// speaks TLS.
func tokenSafeAt(req plugin.Request, url string) bool {
	return req.String("username") == "" || strings.HasPrefix(strings.ToLower(url), "https://")
}

// unreachableAt is unreachableWhy beside the address the member advertised,
// which is the part that says which member it is — and is the member's to
// choose, so it is shown as a list shows a name (plugin.ListedName). The call
// itself went to the address as advertised.
func unreachableAt(err error, url string) string {
	return unreachableWhy(err) + " at " + plugin.ListedName(url)
}

// unreachableWhy is the shortest true reason a member's own status could not
// be read, for a cell: a refusal, a name that does not resolve, silence, or
// the words the cluster used.
//
// **Mostly silence, in practice.** etcd's client waits for a connection for as
// long as its context lasts, so a refused dial and a name that does not
// resolve are retried until the bound and arrive as a deadline: "no answer"
// is what an unreachable member usually reads, and the URL beside it is the
// part that says which. The typed reasons are for the dials that do fail
// outright; where gRPC wrapped one in a status the operating system's error
// survives only as the text its errno prints, and plugin.DialRefused and
// DialUnroutable read it as that: a dial's words, "connect: connection
// refused", and never when the text holds a handshake's or a certificate's
// failure, which only a server that was reached gives.
//
// **Not by the errno's words alone.** Matched as bare text, "connection
// refused" in a status read as a refused dial whatever the status was about,
// and a member whose certificate was valid for a name spelled that way, or
// whose reply quoted a backend of its own that refused, was a port nothing
// listened on, on a member that had answered. The name that does not resolve
// is read by its words too, since a flattened lookup keeps nothing else, but
// not from a handshake's.
func unreachableWhy(err error) string {
	msg := err.Error()
	var dnsErr *stdnet.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded:
		return "no answer within " + memberTimeout.String()
	case plugin.DialRefused(err):
		return "connection refused"
	case errors.As(err, &dnsErr), strings.Contains(msg, "no such host") && !strings.Contains(msg, "x509: ") &&
		!strings.Contains(msg, "tls: "):
		return "the name does not resolve from here"
	case plugin.DialUnroutable(err):
		return "no route from here"
	}
	if st, ok := status.FromError(err); ok {
		return strings.ToLower(st.Code().String()) + ": " + st.Message()
	}
	return msg
}

func membersTable(rows []memberRow, lead leaderView) view.Table {
	read := map[uint64]bool{}
	for _, r := range rows {
		read[r.id] = r.st != nil
	}
	// Eleven columns fit no terminal, and the raft figures are the ones to go:
	// Behind and Health are what they add up to, and are never given up.
	id, name := memberColumns("Member", rows, func(r memberRow) string { return r.name })
	t := view.Table{Columns: []view.Column{
		id,
		name,
		{Name: "Role"},
		{Name: "Version", Priority: 2},
		{Name: "Term", Kind: view.KindNumber, Priority: 3},
		{Name: "Index", Kind: view.KindNumber, Priority: 4},
		{Name: "Applied", Kind: view.KindNumber, Priority: 5},
		{Name: "Behind", Kind: view.KindNumber},
		{Name: "Revision", Kind: view.KindNumber, Priority: 6},
		{Name: "DB", Kind: view.KindBytes, Priority: 1},
		{Name: "Health", Kind: view.KindStatus},
	}}
	for _, r := range rows {
		cells := append([]view.Cell{view.Plain(hexID(r.id)), memberCell(r.name)},
			view.PlainRow(roleOf(r, lead), "-", "-", "-", "-", "-", "-", "-")...)
		if r.st != nil {
			cells[3] = view.Plain(r.st.Version)
			cells[4] = view.Plain(strconv.FormatUint(r.st.RaftTerm, 10))
			cells[5] = view.Plain(strconv.FormatUint(r.st.RaftIndex, 10))
			cells[6] = view.Plain(appliedText(r.st))
			cells[7] = view.Plain(behindText(r, lead))
			cells[8] = view.Plain(strconv.FormatInt(r.st.Header.Revision, 10))
			cells[9] = view.Bytes(r.st.DbSize)
		}
		t.Add(append(cells, view.Plain(healthWith(r, lead, errorsOf(r, read))))...)
	}
	t.Total = len(t.Rows)
	return t
}

func roleOf(r memberRow, lead leaderView) string {
	switch {
	case r.learner:
		return "learner"
	case len(r.clientURLs) == 0:
		return "unstarted"
	case r.id == lead.id:
		return "leader"
	}
	return "follower"
}

// appliedText is blank for a server that does not report it: raftAppliedIndex
// is 3.4's, and an older member answers with the field absent, which decodes
// as zero and would read as a member that has applied nothing.
func appliedText(st *clientv3.StatusResponse) string {
	if st.RaftAppliedIndex == 0 {
		return "-"
	}
	return strconv.FormatUint(st.RaftAppliedIndex, 10)
}

// behind is how many entries a member's log trails the leader's, and whether
// the leader's was read to say. The leader is behind nobody, and a follower
// read a moment before the leader's last write can seem to be ahead of it: the
// members are asked together and not at one instant, so a few entries either
// way are the cost of asking and the distance is floored at zero.
func behind(r memberRow, lead leaderView) (uint64, bool) {
	if r.st == nil || lead.st == nil || r.id == lead.id {
		return 0, false
	}
	if r.st.RaftIndex >= lead.st.RaftIndex {
		return 0, true
	}
	return lead.st.RaftIndex - r.st.RaftIndex, true
}

func behindText(r memberRow, lead leaderView) string {
	n, ok := behind(r, lead)
	if !ok {
		return "-"
	}
	return strconv.FormatUint(n, 10)
}

// entries is a count of raft entries as words. An index is unsigned and
// format.CountOf takes an int, which a log index never reaches but a
// conversion cannot know.
func entries(n uint64) string {
	if n == 1 {
		return "1 entry"
	}
	return strconv.FormatUint(n, 10) + " entries"
}

// unapplied is how far a member's applied index trails what it has committed:
// a member that has the entries and is slow to act on them, which no
// distance from the leader shows.
func unapplied(st *clientv3.StatusResponse) uint64 {
	if st.RaftAppliedIndex == 0 || st.RaftAppliedIndex >= st.RaftIndex {
		return 0
	}
	return st.RaftIndex - st.RaftAppliedIndex
}

// memberHealth grades one member by the rules its row can show, worst first.
//
// A member that cannot be asked grades nothing about the member. A learner is
// expected to trail while it catches up and is amber for it, never red. Terms
// that differ from the leader's are an election or a partition in progress,
// and a member that names a different leader than the endpoint does is one
// that has not heard of the change yet, or is on the far side of a split.
func memberHealth(r memberRow, lead leaderView) string {
	return healthWith(r, lead, errorsOf(r, nil))
}

// errorsOf is what the status of r reports, with an alarm about r in the words an
// operator knows it by, and without those about the members of read, which have a
// row to say it on: every member lists every alarm of the cluster, and read down the
// table one full member was a failure of them all. One about a member that did not
// answer is kept, there being no other row that would say it.
func errorsOf(r memberRow, read map[uint64]bool) []string {
	if r.st == nil {
		return nil
	}
	var out []string
	for _, e := range r.st.Errors {
		if m := alarmPattern.FindStringSubmatch(e); m != nil {
			id, _ := strconv.ParseUint(m[1], 10, 64)
			switch {
			case id == r.id:
				e = m[2] + " alarm"
			case read[id]:
				continue
			default:
				e = m[2] + " alarm on " + hexID(id)
			}
		}
		out = append(out, e)
	}
	return out
}

func healthWith(r memberRow, lead leaderView, errs []string) string {
	state, _, long := judgeMember(r, lead, errs)
	if state == "ok" {
		return "ok"
	}
	return state + " — " + long
}

// judgeMember is memberHealth's judgement in the two lengths its readers
// need: long is the cell of the members table, which has the width for the whole
// reason, and short is the clause of the compact answer's status row, which has
// the width of a tile and names the member in front of it. state is the word the
// theme grades the cell by: ok, info, pending, unreachable, warn or fail. errs is
// what the member's status reports, as the caller says it: the compact answer has a
// row for the alarms and takes the rest.
func judgeMember(r memberRow, lead leaderView, errs []string) (state, short, long string) {
	st := r.st
	if st == nil {
		switch {
		case r.notAsked:
			return "info", "", "not asked: " + r.why
		case len(r.clientURLs) == 0:
			return "pending", "has not started", r.why
		}
		reason := r.why
		if at := strings.LastIndex(reason, " at "); at >= 0 {
			reason = reason[:at]
		}
		return "unreachable", "unreachable, " + reason, r.why
	}
	// Before the errors, which carry "etcdserver: no leader" for the same
	// member, and say less: a member cut off from its peers reports it, and
	// what it means for the reader is what the rest of the cell is for.
	if st.Leader == 0 {
		return "fail", "has no leader, cut off from its peers",
			"no leader: cut off from its peers, or an election is under way"
	}
	if len(errs) > 0 {
		joined := strings.Join(errs, "; ")
		return "fail", "reports " + joined, joined
	}
	if lead.id != 0 && st.Leader != lead.id {
		long := "believes " + hexID(st.Leader) + " leads, the endpoint says " + hexID(lead.id)
		return "warn", "believes " + hexID(st.Leader) + " leads, not " + hexID(lead.id), long
	}
	if lead.st != nil && r.id != lead.id && st.RaftTerm != lead.st.RaftTerm {
		long := fmt.Sprintf("term %d, the leader's is %d", st.RaftTerm, lead.st.RaftTerm)
		return "warn", "is on " + long, long
	}
	if n, ok := behind(r, lead); ok && n >= catchUpEntries {
		if r.learner {
			return "pending", "is a learner catching up", "learner catching up, " + entries(n) + " behind"
		}
		return "warn", "is " + entries(n) + " behind the leader", entries(n) + " behind the leader, past the " +
			strconv.Itoa(catchUpEntries) + " it keeps log for: this member needs a snapshot to catch up"
	}
	if n := unapplied(st); n >= catchUpEntries {
		return "warn", "has " + entries(n) + " committed and not applied", entries(n) + " committed and not yet applied"
	}
	return "ok", "", ""
}

// quorumCount is how many voting members the cluster has and how many answered
// with a leader, and false when it cannot be said: some voter was never asked,
// or there is none. A learner votes for nothing and is not counted.
func quorumCount(rows []memberRow) (voters, answered int, ok bool) {
	for _, r := range rows {
		if r.learner {
			continue
		}
		if r.notAsked {
			return 0, 0, false
		}
		voters++
		if r.st != nil && r.st.Leader != 0 {
			answered++
		}
	}
	return voters, answered, voters > 0
}

// quorumText says how many of the voting members answered and how many a
// write needs, or reports nothing when some were never asked: a count taken
// of a subset is a claim about the cluster it cannot make.
//
// "Answered" is a fact about this machine's route to them, not about the
// members, and the wording keeps to it: a cluster reached through one
// published port answers from one member, and said "quorum lost" about a
// cluster that was serving every client but this one. The endpoint's own
// leader is the evidence that decides which it is — a member that can name a
// leader has heard from a quorum.
func quorumText(rows []memberRow, endpointLeader uint64) (string, bool) {
	voters, answered, ok := quorumCount(rows)
	if !ok {
		return "", false
	}
	need := voters/2 + 1
	text := fmt.Sprintf("%d of %s answering with a leader; a write needs %d", answered, format.CountOf(voters, "voting member"), need)
	switch {
	case voters == 1:
		text += " — a single member has no peer to fail over to"
	case answered < need && endpointLeader != 0:
		text += " — the others could not be reached from here, but the endpoint has a leader, so the cluster is serving"
	case answered < need:
		text += " — and the endpoint has no leader: the cluster is not accepting writes"
	case answered == need:
		text += " — one more member lost and writes stop"
	}
	return text, true
}
