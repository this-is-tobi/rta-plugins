package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"maps"
	"math/big"
	stdnet "net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// req builds a resolved request the way the host would — defaults applied,
// caller values on top — so these test the values a handler actually sees.
func req(t *testing.T, capID string, values map[string]any) plugin.Request {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == capID {
			return plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false)
		}
	}
	t.Fatalf("no capability %q", capID)
	return plugin.Request{}
}

func TestPluginIsValid(t *testing.T) {
	if err := Plugin().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestConformance(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(func(string) map[string]map[string]any {
		return map[string]map[string]any{"redis.key.get": {"key": "absent"}}
	}), sdktest.WithSource("."))
}

// The three certificate paths resolve a leading ~ as every other path a
// plugin reads does. Opened as typed, ~/ca.pem was a path under a directory
// named ~, and a CA sitting in the operator's home was answered as no such
// file.
func TestTheCertificatePathsResolveTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "rta test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, block := range map[string]*pem.Block{
		"cert.pem": {Type: "CERTIFICATE", Bytes: der},
		"key.pem":  {Type: "PRIVATE KEY", Bytes: keyDER},
	} {
		if err := os.WriteFile(filepath.Join(home, name), pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plan, verr := service.TLS(req(t, "redis.overview", map[string]any{
		"ca-file": "~/cert.pem", "cert-file": "~/cert.pem", "key-file": "~/key.pem",
	}))
	if verr != nil {
		t.Fatalf("paths under ~ were refused: %s: %s", verr.Code, verr.Message)
	}
	if cfg := plan.Config; cfg == nil || cfg.RootCAs == nil || len(cfg.Certificates) != 1 {
		t.Errorf("the CA or the client pair under ~ was not loaded: %+v", plan.Config)
	}
}

// Every shared connection input must be Local: together they name which
// server a call reaches and as whom, and an MCP caller may not choose that.
func TestEveryConnectionInputIsLocal(t *testing.T) {
	for _, f := range connFields() {
		if !f.Local {
			t.Errorf("%s: connection input is not Local — an MCP caller could redirect this call", f.Name)
		}
	}
}

func TestOnlySecretsUseEnvFallback(t *testing.T) {
	for _, f := range connFields() {
		if f.EnvFallback && f.Type != plugin.Secret {
			t.Errorf("%s: non-secret input declares EnvFallback", f.Name)
		}
	}
}

// The bound on how many rows a capability returns is `limit` here as in every
// other plugin. The slow log called it `count`, which is Redis's own word for
// the argument of SLOWLOG GET: an agent that learned `limit` from the key
// listing beside it passed it to the slow log and was refused as unknown.
func TestEveryRowBoundIsCalledLimit(t *testing.T) {
	bounds := 0
	for _, c := range Plugin().Capabilities {
		for _, f := range c.Inputs {
			switch f.Name {
			case "count", "max", "top", "n", "size":
				if f.Type == plugin.Int && !f.Local {
					t.Errorf("%s bounds its rows with `%s`, not `limit`", c.ID, f.Name)
				}
			case "limit":
				bounds++
			}
		}
	}
	if bounds == 0 {
		t.Error("no capability declares a `limit` — the check found nothing to check")
	}
}

// The line through the plugin: everything that returns something somebody
// stored is a write, and the one that names a single key needs a grant.
func TestTheDisclosingCapabilitiesAreWrites(t *testing.T) {
	want := map[string]plugin.Safety{
		"redis.overview": plugin.Read, "redis.client.list": plugin.Read, "redis.cluster": plugin.Read,
		"redis.key.list": plugin.Read, "redis.key.tree": plugin.Read, "redis.memory": plugin.Read,
		"redis.key.show": plugin.Read,
		"redis.key.get":  plugin.Write, "redis.config.get": plugin.Write, "redis.slowlog": plugin.Write,
	}
	for _, c := range Plugin().Capabilities {
		w, ok := want[c.ID]
		if !ok {
			t.Errorf("unexpected capability %s", c.ID)
			continue
		}
		if c.Safety != w {
			t.Errorf("%s safety = %s, want %s", c.ID, c.Safety, w)
		}
		if c.ID == "redis.key.get" && (!c.NeedsGrant || c.Scope != "key") {
			t.Errorf("redis.key.get must need a grant scoped to the key: NeedsGrant=%v Scope=%q", c.NeedsGrant, c.Scope)
		}
		if !c.NoPreview {
			t.Errorf("%s reaches off the box and must not be an automatic tile", c.ID)
		}
	}
}

// hangsUp, scripted for a command, is a server that goes away when it is asked.
const hangsUp = "hangs up"

// fakeServer speaks enough RESP2 to answer scripted commands. Commands are
// matched on their joined arguments; anything unscripted gets an -ERR.
type fakeServer struct {
	ln      stdnet.Listener
	answers map[string]string
	seen    []string
}

func newFakeServer(t *testing.T, answers map[string]string) *fakeServer {
	t.Helper()
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{ln: ln, answers: answers}
	go s.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *fakeServer) addr() string { return s.ln.Addr().String() }

func (s *fakeServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeServer) handle(conn stdnet.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		args, err := readCommand(r)
		if err != nil {
			return
		}
		cmd := strings.Join(args, " ")
		s.seen = append(s.seen, cmd)
		if ans, ok := s.answers[cmd]; ok {
			if ans == hangsUp {
				return
			}
			_, _ = conn.Write([]byte(ans))
			continue
		}
		if strings.EqualFold(args[0], "PING") {
			_, _ = conn.Write([]byte("+PONG\r\n"))
			continue
		}
		_, _ = fmt.Fprintf(conn, "-ERR unknown command '%s'\r\n", args[0])
	}
}

func readCommand(r *bufio.Reader) ([]string, error) {
	head, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(head[1:]))
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		lenLine, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, err := strconv.Atoi(strings.TrimSpace(lenLine[1:]))
		if err != nil {
			return nil, err
		}
		// By the length the client sent, as a server reads it: an argument is
		// whatever bytes it holds, a newline among them.
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func bulk(s string) string { return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s) }

func array(items ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(items))
	for _, it := range items {
		b.WriteString(it)
	}
	return b.String()
}

func run(t *testing.T, capID string, srv *fakeServer, values map[string]any) (view.View, error) {
	t.Helper()
	if values == nil {
		values = map[string]any{}
	}
	values["address"] = srv.addr()
	for _, c := range Plugin().Capabilities {
		if c.ID == capID {
			return c.Run(context.Background(), req(t, capID, values))
		}
	}
	t.Fatalf("no capability %q", capID)
	return nil, nil
}

const sampleInfo = "# Server\r\nredis_version:7.2.4\r\nredis_mode:standalone\r\nuptime_in_seconds:90061\r\n" +
	"# Clients\r\nconnected_clients:3\r\nblocked_clients:0\r\n" +
	"# Memory\r\nused_memory:800000000\r\nused_memory_rss:900000000\r\nmaxmemory:1000000000\r\nmaxmemory_policy:allkeys-lru\r\nmem_fragmentation_ratio:1.12\r\n" +
	"# Persistence\r\nloading:0\r\nrdb_changes_since_last_save:42\r\nrdb_bgsave_in_progress:0\r\nrdb_last_save_time:1700000000\r\nrdb_last_bgsave_status:ok\r\naof_enabled:1\r\naof_rewrite_in_progress:0\r\naof_last_bgrewrite_status:ok\r\n" +
	"# Stats\r\ninstantaneous_ops_per_sec:120\r\nevicted_keys:7\r\nkeyspace_hits:90\r\nkeyspace_misses:10\r\n" +
	"# Replication\r\nrole:master\r\nconnected_slaves:1\r\nslave0:ip=10.0.0.2,port=6379,state=online,offset=12345,lag=0\r\nmaster_repl_offset:12345\r\n" +
	"# Keyspace\r\ndb0:keys=1500,expires=200,avg_ttl=3600000\r\n"

func TestOverviewGradesMemoryAgainstMaxmemory(t *testing.T) {
	srv := newFakeServer(t, map[string]string{"INFO all": bulk(sampleInfo), "SLOWLOG LEN": ":0\r\n"})
	v, err := run(t, "redis.overview", srv, map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.Sections)
	mem := sectionOf(t, page, "memory").(view.Table)
	if got := mem.Rows[0]; got[2] != "80.0%" || got[5] != "allkeys-lru" || got[6] != "7" {
		t.Errorf("memory row = %v", got)
	}
	repl := sectionOf(t, page, "replication").(view.Table)
	if len(repl.Rows) != 1 || repl.Rows[0][1] != "10.0.0.2:6379" || repl.Rows[0][2] != "ok" {
		t.Errorf("replication rows = %v", repl.Rows)
	}
	ks := sectionOf(t, page, "keyspace").(view.Table)
	if ks.Rows[0][1] != "1500" || ks.Rows[0][3] != "1h 0m" {
		t.Errorf("keyspace row = %v", ks.Rows[0])
	}
	srvPairs := sectionOf(t, page, "server").(view.KeyValue)
	if got := pairValue(srvPairs, "hit ratio"); !strings.HasPrefix(got, "90.0%") {
		t.Errorf("hit ratio = %q", got)
	}
}

// A peer at an IPv6 address is named bracketed in the replication table, on
// either side of the link: joined with a bare colon, ::1 read ::1:6380, a port
// no reader could tell from the address.
func TestAReplicationPeerAtAnIPv6AddressIsNamedBracketed(t *testing.T) {
	for role, raw := range map[string]string{
		"primary": "# Replication\r\nrole:master\r\nconnected_slaves:1\r\n" +
			"slave0:ip=::1,port=6380,state=online,offset=12,lag=0\r\n",
		"replica": "# Replication\r\nrole:slave\r\nmaster_host:::1\r\nmaster_port:6380\r\n" +
			"master_link_status:up\r\n",
	} {
		if got := replicationTable(parseInfo(raw)).Rows[0][1]; got != "[::1]:6380" {
			t.Errorf("%s: peer = %q, want [::1]:6380", role, got)
		}
	}
}

// maxmemory 0 is no ceiling, and the share must be blank rather than 0%.
func TestOverviewBlanksTheShareWithoutACeiling(t *testing.T) {
	info := strings.Replace(sampleInfo, "maxmemory:1000000000", "maxmemory:0", 1)
	srv := newFakeServer(t, map[string]string{"INFO all": bulk(info), "SLOWLOG LEN": ":0\r\n"})
	v, err := run(t, "redis.overview", srv, map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	mem := sectionOf(t, v.(view.Sections), "memory").(view.Table)
	if got := mem.Rows[0]; got[1] != "not set" || got[2] != "" || !strings.Contains(got[5], "no ceiling") {
		t.Errorf("memory row without maxmemory = %v", got)
	}
}

func TestKeyListWalksScanAndNeverKeys(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH user:* COUNT 200": array(bulk("7"), array(bulk("user:2"), bulk("user:1"))),
		"SCAN 7 MATCH user:* COUNT 200": array(bulk("0"), array(bulk("user:3"))),
		"TYPE user:1":                   "+string\r\n",
		"TYPE user:2":                   "+hash\r\n",
		"TYPE user:3":                   "+list\r\n",
		"TTL user:1":                    ":-1\r\n",
		"TTL user:2":                    ":90\r\n",
		"TTL user:3":                    ":-1\r\n",
	})
	v, err := run(t, "redis.key.list", srv, map[string]any{"pattern": "user:*"})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 3 || tbl.Rows[0][0] != "user:1" || tbl.Rows[1][2] != "1m 30s" {
		t.Errorf("rows = %v", tbl.Rows)
	}
	for _, cmd := range srv.seen {
		if strings.HasPrefix(cmd, "KEYS") {
			t.Fatal("the listing used KEYS, which blocks the server")
		}
	}
}

func TestKeyListSaysWhenItStopped(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"), array(bulk("a"), bulk("b"), bulk("c"))),
		"TYPE a":                   "+string\r\n", "TYPE b": "+string\r\n", "TTL a": ":-1\r\n", "TTL b": ":-1\r\n",
	})
	v, err := run(t, "redis.key.list", srv, map[string]any{"limit": 2})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	// The rows are keys and nothing else: a row standing in for the rest was
	// counted with them, and read by a program as one more of them.
	if got := keyValues(t, tbl); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("keys valued as %q, want a and b", got)
	}
	if !tbl.More || tbl.Total != 0 {
		t.Errorf("more = %v, total = %d, want a list that goes on, uncounted", tbl.More, tbl.Total)
	}
	if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != "redis.key.list.partial" ||
		tbl.Warnings[0].Message != "stopped at 2 keys; there are more" || !strings.Contains(tbl.Warnings[0].Hint, "up to 1000") {
		t.Errorf("warnings = %+v, want the one that says it stopped", tbl.Warnings)
	}

	v, err = run(t, "redis.key.list", newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"), array(bulk("a"), bulk("b"))),
		"TYPE a":                   "+string\r\n", "TYPE b": "+string\r\n", "TTL a": ":-1\r\n", "TTL b": ":-1\r\n",
	}), map[string]any{"limit": 2})
	if err != nil {
		t.Fatal(err)
	}
	if whole := v.(view.Table); whole.More || whole.Total != 2 || len(whole.Warnings) != 0 {
		t.Errorf("a list of the limit: more = %v, total = %d, warnings = %+v", whole.More, whole.Total, whole.Warnings)
	}
}

// At a thousand there is no higher limit to ask for.
func TestAKeyListAtTheMostDoesNotSayRaiseTheLimit(t *testing.T) {
	answers := map[string]string{}
	keys := make([]string, maxKeys+1)
	for i := range keys {
		name := fmt.Sprintf("k%04d", i)
		keys[i] = bulk(name)
		answers["TYPE "+name], answers["TTL "+name] = "+string\r\n", ":-1\r\n"
	}
	answers["SCAN 0 MATCH * COUNT 200"] = array(bulk("0"), array(keys...))
	v, err := run(t, "redis.key.list", newFakeServer(t, answers), map[string]any{"limit": maxKeys})
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if !tbl.More || len(tbl.Warnings) != 1 || strings.Contains(tbl.Warnings[0].Hint, "raise") {
		t.Errorf("more = %v, warnings = %+v; want the list to go on and no advice to raise the limit", tbl.More, tbl.Warnings)
	}
}

// The slow log is read one entry past the limit, so a log cut at it is told
// from one that ends on it.
func TestASlowlogCutAtItsLimitSaysItGoesOn(t *testing.T) {
	entry := func(id int) string {
		return array(fmt.Sprintf(":%d\r\n", id), ":1700000000\r\n", ":15000\r\n", array(bulk("GET"), bulk("k")))
	}
	for held, want := range map[int]struct {
		rows, total int
		more        bool
	}{2: {2, 2, false}, 3: {2, 0, true}} {
		entries := make([]string, held)
		for i := range entries {
			entries[i] = entry(i)
		}
		srv := newFakeServer(t, map[string]string{"SLOWLOG GET 3": array(entries...)})
		v, err := run(t, "redis.slowlog", srv, map[string]any{"limit": 2})
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		if len(tbl.Rows) != want.rows || tbl.Total != want.total || tbl.More != want.more {
			t.Errorf("%d held: %d rows, total %d, more %v; want %+v", held, len(tbl.Rows), tbl.Total, tbl.More, want)
		}
		if (len(tbl.Warnings) == 1) != want.more {
			t.Errorf("%d held: warnings = %+v", held, tbl.Warnings)
		}
	}
}

// The members of a list, set or sorted set past the hundred shown are said in a
// warning, and the rows are members: a row standing in for them was a member to
// whatever read the rows.
func TestMembersPastTheHundredShownAreNotARow(t *testing.T) {
	many := make([]string, maxValueItems+1)
	for i := range many {
		many[i] = bulk("m" + strconv.Itoa(i))
	}
	srv := newFakeServer(t, map[string]string{
		"TYPE mylist": "+list\r\n", "TTL mylist": ":-1\r\n",
		"LRANGE mylist 0 100": array(many...),
		"LLEN mylist":         ":5000\r\n",
	})
	v, err := run(t, "redis.key.get", srv, map[string]any{"key": "mylist"})
	if err != nil {
		t.Fatal(err)
	}
	tbl := sectionOf(t, v.(view.Sections), "members").(view.Table)
	if len(tbl.Rows) != maxValueItems || tbl.Total != 5000 || tbl.More {
		t.Errorf("%d rows of %d, more %v; want %d of 5000", len(tbl.Rows), tbl.Total, tbl.More, maxValueItems)
	}
	if len(tbl.Warnings) != 1 || !strings.Contains(tbl.Warnings[0].Message, "first 100 of 5000 members") {
		t.Errorf("warnings = %+v, want the one that says how many are shown", tbl.Warnings)
	}
}

// A user may be let read a list and be refused its length. The members read are then all
// there are, or the first of more than were asked for, and never none.
func TestAMemberCountTheServerRefusedIsNotNone(t *testing.T) {
	few := []string{bulk("a"), bulk("b")}
	many := make([]string, maxValueItems+1)
	for i := range many {
		many[i] = bulk("m" + strconv.Itoa(i))
	}
	for _, tc := range []struct {
		held    []string
		members string
		total   int
		warned  string
	}{
		{few, "2", 2, ""},
		{many, "more than 100", 0, "the first 100 members are shown; there are more"},
	} {
		srv := newFakeServer(t, map[string]string{
			"TYPE held": "+list\r\n", "TTL held": ":-1\r\n",
			"LRANGE held 0 100": array(tc.held...),
			"LLEN held":         "-NOPERM this user has no permissions to run the 'llen' command\r\n",
		})
		v, err := run(t, "redis.key.get", srv, map[string]any{"key": "held"})
		if err != nil {
			t.Fatal(err)
		}
		facts := sectionOf(t, v.(view.Sections), "key").(view.KeyValue)
		if got := facts.Pairs[len(facts.Pairs)-1]; got.Key != "members" || got.Value != tc.members {
			t.Errorf("%d read, and the page says %s %q, want %q", len(tc.held), got.Key, got.Value, tc.members)
		}
		tbl := sectionOf(t, v.(view.Sections), "members").(view.Table)
		if tbl.Total != tc.total {
			t.Errorf("%d read, and the total is %d, want %d", len(tc.held), tbl.Total, tc.total)
		}
		warned := ""
		for _, w := range tbl.Warnings {
			warned += w.Message
		}
		if warned != tc.warned {
			t.Errorf("%d read, and the warnings say %q, want %q", len(tc.held), warned, tc.warned)
		}
	}
}

func TestKeyTreeDrawsTheSeparator(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SCAN 0 MATCH * COUNT 200": array(bulk("0"), array(bulk("user:1:name"), bulk("user:2:name"), bulk("cache:home"))),
	})
	v, err := run(t, "redis.key.tree", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree := v.(view.Tree)
	root := tree.Roots[0]
	if root.Detail != "3 keys" || len(root.Children) != 2 {
		t.Fatalf("root = %+v", root)
	}
	user := root.Children[1]
	if user.Label != "user:" || user.Detail != "2 keys" || len(user.Children) != 2 {
		t.Errorf("user node = %+v", user)
	}
}

func TestKeyGetReturnsTheValueAsStoredAndRefusesAMissingKey(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"TYPE session:1": "+string\r\n", "TTL session:1": ":300\r\n", "GET session:1": bulk("tok-secret"),
		"TYPE nope": "+none\r\n", "TTL nope": ":-2\r\n",
	})
	v, err := run(t, "redis.key.get", srv, map[string]any{"key": "session:1"})
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	if pairValue(kv, "value") != "tok-secret" || len(kv.Redacted) != 0 {
		t.Errorf("value not carried as stored: %+v", kv)
	}
	_, err = run(t, "redis.key.get", srv, map[string]any{"key": "nope"})
	if ve := view.AsError(err, "x"); ve.Code != "redis.key.notfound" {
		t.Errorf("missing key = %+v", ve)
	}
}

// What the descriptions say about a stored value is what the result does with
// it. redis.key.get is the reveal, so it declares it and says nothing about a
// mask; redis.config.get is the one that masks, four credentials that no grant
// lifts because rta connects with them already, and it says so. If either
// stops being true, this fails and the description has to follow.
func TestTheDescriptionsSayWhatComesBackMasked(t *testing.T) {
	configured := view.KeyValue{}
	for name := range secretDirectives {
		configured.Redacted = append(configured.Redacted, name)
	}
	masked := map[string]bool{"redis.key.get": false, "redis.config.get": len(configured.Redacted) > 0}

	for _, c := range Plugin().Capabilities {
		want, checked := masked[c.ID]
		if !checked {
			continue
		}
		if said := strings.Contains(c.Description, "masked (••••••), on every surface"); said != want {
			t.Errorf("%s: masks = %v, and its description says so = %v", c.ID, want, said)
		}
		if c.ID == "redis.key.get" && (!c.Reveals || strings.Contains(c.AgentText(), "masked")) {
			t.Errorf("redis.key.get: Reveals = %v, agent text %q; it hands the value back and says so", c.Reveals, c.AgentText())
		}
		delete(masked, c.ID)
	}
	for id := range masked {
		t.Errorf("%s is not declared", id)
	}
}

// Every type comes back as stored: a string and a hash as pairs, a list, set
// and sorted set as one member per row, and none of them carries a mask the
// grant would not lift.
func TestKeyGetReturnsListSetAndZSetMembersToo(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"TYPE mylist": "+list\r\n", "TTL mylist": ":-1\r\n",
		"LRANGE mylist 0 100": array(bulk("secret-a"), bulk("secret-b")),
		"LLEN mylist":         ":2\r\n",

		"TYPE myset": "+set\r\n", "TTL myset": ":-1\r\n",
		"SRANDMEMBER myset 101": array(bulk("secret-c")),
		"SCARD myset":           ":1\r\n",

		"TYPE myzset": "+zset\r\n", "TTL myzset": ":-1\r\n",
		"ZRANGE myzset 0 100 WITHSCORES": array(bulk("secret-d"), bulk("1")),
		"ZCARD myzset":                   ":1\r\n",
	})
	for _, tc := range []struct{ key, secret string }{
		{"mylist", "secret-a"},
		{"myset", "secret-c"},
		{"myzset", "secret-d"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			v, err := run(t, "redis.key.get", srv, map[string]any{"key": tc.key})
			if err != nil {
				t.Fatal(err)
			}
			tbl := sectionOf(t, v.(view.Sections), "members").(view.Table)
			if len(tbl.Redacted) != 0 {
				t.Fatalf("members table Redacted = %v, want none", tbl.Redacted)
			}
			found := false
			for _, row := range tbl.Rows {
				found = found || strings.Contains(row[0], tc.secret)
			}
			if !found {
				t.Errorf("%s is not among the members: %v", tc.secret, tbl.Rows)
			}
		})
	}
}

func TestConfigGetMasksCredentials(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"CONFIG GET *": array(bulk("maxmemory"), bulk("0"), bulk("requirepass"), bulk("hunter2"), bulk("masterauth"), bulk("")),
	})
	v, err := run(t, "redis.config.get", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	if len(kv.Redacted) != 2 || kv.Redacted[0] != "requirepass" || kv.Redacted[1] != "masterauth" {
		t.Errorf("redacted = %v", kv.Redacted)
	}
	if pairValue(kv, "masterauth") != "(empty)" {
		t.Errorf("empty directive = %q", pairValue(kv, "masterauth"))
	}
}

// A directive's value is a setting and nobody's verdict: a server that logs at
// the level "warning" has nothing wrong with it, and its line was drawn as one
// that has.
func TestASettingIsGradedByNothing(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"CONFIG GET *": array(bulk("loglevel"), bulk("warning"), bulk("requirepass"), bulk("made-up")),
	})
	v, err := run(t, "redis.config.get", srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	page := v.(view.KeyValue)
	for i, p := range page.Pairs {
		if got := page.Grade(i); got != view.GradePlain && !page.IsRedacted(p.Key) {
			t.Errorf("%s is graded by %q", p.Key, got)
		}
	}
}

func TestServerErrorsAreClassified(t *testing.T) {
	// refused is whether a dashboard stops asking a tile that meets it twice
	// (view.Error.CredentialRefused): the server turning the account down, and
	// nothing else. A server nobody gave a password to has refused nothing.
	cases := map[string]struct {
		code    string
		refused bool
	}{
		"-NOAUTH Authentication required.\r\n":              {"redis.auth.required", false},
		"-WRONGPASS invalid username-password pair\r\n":     {"redis.auth.failed", true},
		"-ERR invalid password\r\n":                         {"redis.auth.failed", true},
		"-ERR unknown command 'PING'\r\n":                   {"redis.unsupported", false},
		"-ERR Client sent AUTH, but no password is set\r\n": {"redis.auth.unneeded", false},
		"-ERR AUTH <password> called without any password configured for the default user. Are you sure your configuration is correct?\r\n": {"redis.auth.unneeded", false},
		"-LOADING Redis is loading the dataset\r\n": {"redis.loading", false},
		"-MOVED 3999 127.0.0.1:6381\r\n":            {"redis.cluster.redirect", false},
		"-NOPERM this user has no permissions\r\n":  {"redis.denied", true},
	}
	for answer, want := range cases {
		srv := newFakeServer(t, map[string]string{"PING": answer})
		_, err := run(t, "redis.overview", srv, nil)
		ve := view.AsError(err, "x")
		if ve.Code != want.code {
			t.Errorf("%q → %s, want %s", strings.TrimSpace(answer), ve.Code, want.code)
		}
		if got := ve.CredentialRefused(); got != want.refused {
			t.Errorf("%s.CredentialRefused() = %v, want %v", ve.Code, got, want.refused)
		}
	}
}

// A user named without a password was not named to the server at all: the call went on as
// the default user, who may be allowed what the one named is not. An ACL user can have
// no password (nopass), and the server takes any for one, so the name is sent with none.
func TestAUserIsSignedInAsWithoutAPassword(t *testing.T) {
	overview := map[string]string{"INFO": bulk(sampleInfo), "SLOWLOG LEN": ":0\r\n"}
	for name, tc := range map[string]struct {
		values map[string]any
		answer string
		sent   string
		code   string
	}{
		"a user with no password":           {map[string]any{"username": "monitor"}, "+OK\r\n", "AUTH monitor ", ""},
		"a user who has one":                {map[string]any{"username": "monitor"}, "-WRONGPASS invalid username-password pair or user is disabled.\r\n", "AUTH monitor ", "redis.auth.required"},
		"the user every connection is":      {map[string]any{"username": "default"}, "-ERR wrong number of arguments for 'auth' command\r\n", "PING", ""},
		"nobody named":                      {nil, "", "PING", ""},
		"the default user, with a password": {map[string]any{"username": "default", "password": "pw"}, "+OK\r\n", "AUTH default pw", ""},
	} {
		t.Run(name, func(t *testing.T) {
			answers := maps.Clone(overview)
			answers["AUTH monitor "], answers["AUTH default "], answers["AUTH default pw"] = tc.answer, tc.answer, tc.answer
			srv := newFakeServer(t, answers)
			_, err := run(t, "redis.overview", srv, tc.values)
			code := ""
			if err != nil {
				code = view.AsError(err, "x").Code
			}
			if code != tc.code || len(srv.seen) == 0 || srv.seen[0] != tc.sent {
				t.Errorf("%q after %q, want %q after %q first", code, srv.seen, tc.code, tc.sent)
			}
		})
	}
}

// The line between the two, end to end: a password that is sent and not accepted
// is the server's refusal of it, and a server that asks for one nobody set is a
// credential that is missing. NOAUTH can only be the second because AUTH goes
// first whenever there is a password, so the code a dashboard reads as a refusal
// is never put on a call that presented nothing. The refusal is worded two ways: a
// Redis of 6 and newer answers the AUTH with WRONGPASS, and one of 5 and older with
// ERR invalid password, which is the same server turning the same account down.
func TestAServerThatAsksForAPasswordRefusesOnlyOneItWasGiven(t *testing.T) {
	answers := map[string]string{
		"AUTH wrong": "-WRONGPASS invalid username-password pair\r\n",
		"PING":       "-NOAUTH Authentication required.\r\n",
	}
	older := map[string]string{
		"AUTH wrong": "-ERR invalid password\r\n",
		"PING":       "-NOAUTH Authentication required.\r\n",
	}
	for name, tc := range map[string]struct {
		server  map[string]string
		values  map[string]any
		code    string
		refused bool
	}{
		"a wrong password":                     {answers, map[string]any{"password": "wrong"}, "redis.auth.failed", true},
		"a wrong password, Redis 5 and older":  {older, map[string]any{"password": "wrong"}, "redis.auth.failed", true},
		"no password given":                    {answers, nil, "redis.auth.required", false},
		"no password given, Redis 5 and older": {older, nil, "redis.auth.required", false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, "redis.overview", newFakeServer(t, tc.server), tc.values)
			ve := view.AsError(err, "x")
			if ve.Code != tc.code || ve.CredentialRefused() != tc.refused {
				t.Errorf("%s (credential refused: %v), want %s (%v)", ve.Code, ve.CredentialRefused(), tc.code, tc.refused)
			}
		})
	}
}

// What the server said names the server as its reader reaches it again.
// Through a forward the address the connection was made to is 127.0.0.1 and a
// port that closed with the call, and "127.0.0.1:41233 rejected the
// credentials" named nothing the reader could change.
func TestARefusalTheServerGaveNamesTheProfileAndNotTheEndOfItsForward(t *testing.T) {
	srv := newFakeServer(t, map[string]string{"PING": "-WRONGPASS invalid username-password pair\r\n"})
	r := req(t, "redis.overview", map[string]any{"address": srv.addr()}).WithProfile("prod", plugin.TunnelKube)
	for _, c := range Plugin().Capabilities {
		if c.ID != "redis.overview" {
			continue
		}
		_, err := c.Run(context.Background(), r)
		ve := view.AsError(err, "x")
		if ve.Code != "redis.auth.failed" || !strings.Contains(ve.Message, "profile prod (through its kube: forward)") ||
			strings.Contains(ve.Message, srv.addr()) {
			t.Errorf("error = %s: %q, want the profile and its forward, not %s", ve.Code, ve.Message, srv.addr())
		}
	}
}

// A server's database count is its own setting, so a db past the default 16
// reaches it, and its refusal comes back named rather than as a bare ERR.
func TestADatabasePastSixteenIsTheServersToRefuse(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"SELECT 20": "+OK\r\n", "INFO": bulk(sampleInfo), "SLOWLOG LEN": ":0\r\n",
	})
	if _, err := run(t, "redis.overview", srv, map[string]any{"db": 20}); err != nil {
		t.Fatalf("db 20 on a server that has it: %v", err)
	}
	if srv.seen[0] != "SELECT 20" {
		t.Errorf("handshake = %v, want SELECT 20 first", srv.seen)
	}

	srv = newFakeServer(t, map[string]string{"SELECT 20": "-ERR DB index is out of range\r\n"})
	_, err := run(t, "redis.overview", srv, map[string]any{"db": 20})
	if ve := view.AsError(err, "x"); ve.Code != "redis.db.range" {
		t.Errorf("db 20 on a 16-database server = %+v, want redis.db.range", ve)
	}
}

func TestAuthIsSentAsTheServerExpects(t *testing.T) {
	srv := newFakeServer(t, map[string]string{
		"AUTH alice s3cret": "+OK\r\n", "SELECT 3": "+OK\r\n", "INFO": bulk(sampleInfo), "SLOWLOG LEN": ":0\r\n",
	})
	if _, err := run(t, "redis.overview", srv, map[string]any{"username": "alice", "password": "s3cret", "db": 3}); err != nil {
		t.Fatal(err)
	}
	if srv.seen[0] != "AUTH alice s3cret" || srv.seen[1] != "SELECT 3" || srv.seen[2] != "PING" {
		t.Errorf("handshake order = %v", srv.seen[:3])
	}
}

func TestNothingListeningIsCoded(t *testing.T) {
	_, err := run(t, "redis.overview", &fakeServer{ln: closedListener{nothingListens}}, nil)
	if ve := view.AsError(err, "x"); ve.Code != "redis.conn.refused" || ve.CredentialRefused() {
		t.Errorf("closed port = %+v, want redis.conn.refused, which is not a refused credential", ve)
	}
}

type closedListener struct{ a string }

func (c closedListener) Accept() (stdnet.Conn, error) { return nil, fmt.Errorf("closed") }
func (c closedListener) Close() error                 { return nil }
func (c closedListener) Addr() stdnet.Addr            { a, _ := stdnet.ResolveTCPAddr("tcp", c.a); return a }

func sectionOf(t *testing.T, s view.Sections, title string) view.View {
	t.Helper()
	for _, it := range s.Items {
		if it.Title == title {
			return it.View
		}
	}
	t.Fatalf("no section %q", title)
	return nil
}

func pairValue(kv view.KeyValue, key string) string {
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

// A key that is also a level, user:42 beside user:42:sessions, is drawn as
// both. Keyed by name alone they were one node: the level alone was drawn,
// and it counted the key user:42 among the keys under it.
func TestAKeyThatIsAlsoALevelIsDrawnAsBoth(t *testing.T) {
	root := &treeNode{}
	for _, k := range []string{"user:42", "user:42:sessions"} {
		root.insert(splitKey(k, ":"), k)
	}
	nodes := (&treeRender{maxDepth: 4, sep: ":", sf: plugin.SurfaceCLI}).expand(root)
	if len(nodes) != 1 || nodes[0].Label != "user:" {
		t.Fatalf("the root holds %+v, want user:", nodes)
	}
	kids := nodes[0].Children
	if len(kids) != 2 || kids[0].Label != "42:" || kids[1].Label != "42" {
		t.Fatalf("user: holds %+v, want the level 42: and the key 42", kids)
	}
	if !strings.Contains(kids[0].Detail, "1 key") {
		t.Errorf("42: detail = %q, want the one key under it", kids[0].Detail)
	}
}
