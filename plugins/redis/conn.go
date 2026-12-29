package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to a Redis server: its settings, where a call goes,
// how the server's certificate is checked and the words for a connection that
// failed are the SDK's. What is left here is Redis's own: the ACL user, the
// password and the database, what the server answers once reached (classify),
// and what a port on this machine with nothing on it most often is
// (classifyDial).
var service = plugin.Service{
	Namespace:  "redis",
	Product:    "Redis",
	Reach:      plugin.EndpointAddress,
	Default:    "127.0.0.1:6379",
	Port:       6379,
	PortHint:   "redis listens on 6379 by default, and a server bound to localhost only answers from its own host",
	Switch:     plugin.TLSOnOff,
	ClientCert: true,
}

// connFields are the inputs every capability here shares.
//
// Every one is Local, and that is the security property rather than a detail.
// Together they name which server this call reaches and as whom, and an MCP
// caller may not choose that: caller values resolve above config and above the
// host's own environment, so an agent that could set `address` would point
// rta at a server of its own and have the host supply $RTA_REDIS_PASSWORD
// beside it. Config still fills these and a person at a terminal still passes
// them as ordinary flags.
func connFields() []plugin.Field {
	return append(service.Fields(),
		// Redis 6 ACLs name a user; before that, and on most servers still,
		// AUTH takes a bare password and the user is "default". Empty means
		// the latter, which is why this has no default of its own.
		plugin.Field{Name: "username", Type: plugin.String, Default: "", Config: "username",
			Local: true, Help: "ACL user to authenticate as (Redis 6+); empty for the default user"},
		plugin.Field{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "password, or the ACL user's password"},
		// No Max: 16 databases is only the default of the server's
		// `databases` setting, which an operator can raise. A bound here would
		// refuse a caller's --db 20 on a server that has it, and a host that
		// clamps a configured number into range would quietly SELECT 15 — a
		// different database, read as though it were the one configured. The
		// server knows its own count; classify names its refusal.
		plugin.Field{Name: "db", Type: plugin.Int, Default: 0, Config: "db", Min: 0,
			Local: true, Help: "logical database to SELECT"})
}

const (
	dialTimeout = 10 * time.Second
	// ioTimeout bounds every single round trip. Redis answers in microseconds
	// or it is not answering; a call that waits longer than this is waiting
	// on a server that is loading, blocked, or gone.
	ioTimeout = 10 * time.Second
)

// client speaks RESP2 over one connection.
//
// RESP2 rather than RESP3, deliberately: every server since 2.0 speaks it, the
// six reply types below are the whole protocol, and nothing this plugin reads
// needs the typed maps RESP3 adds. HELLO is never sent, so a Redis 5 answers
// as well as a Redis 7.
type client struct {
	conn stdnet.Conn
	r    *bufio.Reader
	w    *bufio.Writer
	addr string
	// reached names the server as its reader reaches it again, for what the
	// server said once connected (Request.Reached): through a forward addr is
	// 127.0.0.1 and a port that closed with the call, which "rejected the
	// credentials" named and the reader could do nothing with. addr stays what
	// was dialled, for the failures of the dial.
	reached string
	// sf is the surface the request came through, so a message about this
	// connection names an input the way its reader gives one.
	sf plugin.Surface
	// req is the request the connection was made for, which a refusal needs to
	// hand its reader a call that reaches this server (nextCall).
	req plugin.Request
}

func (c *client) Close() { _ = c.conn.Close() }

// withHost is req with this machine named in an address that names no host. An
// address of nothing, or of a port alone, has always reached this machine, as
// Go dials one, and Service.Target refuses it for naming none.
func withHost(req plugin.Request) plugin.Request {
	address := strings.TrimSpace(req.String("address"))
	if address == "" || strings.HasPrefix(address, ":") && !strings.HasPrefix(address, "::") {
		return req.With(map[string]any{"address": "localhost" + address})
	}
	return req
}

func connect(ctx context.Context, req plugin.Request) (*client, *view.Error) {
	req = withHost(req)
	target, verr := service.Target(req)
	if verr != nil {
		return nil, verr
	}
	plan, verr := service.TLS(req)
	if verr != nil {
		return nil, verr
	}
	addr := target.Host
	dialer := stdnet.Dialer{Timeout: dialTimeout}
	var conn stdnet.Conn
	var err error
	if plan.Config != nil {
		// tls.Dialer and not tls.DialWithDialer, which takes the deadline and
		// drops the context: a caller who stopped waiting left this sitting
		// on a handshake for the whole of dialTimeout with nobody to answer.
		// The plain branch below always honoured ctx; this is the same
		// promise for the TLS one.
		conn, err = (&tls.Dialer{NetDialer: &dialer, Config: plan.Config}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, classifyDial(err, addr, req)
	}
	c := &client{conn: conn, r: bufio.NewReader(conn), w: bufio.NewWriter(conn), addr: addr, reached: req.Reached(addr), sf: req.Surface(), req: req}

	var auth []string
	switch user, pw := req.String("username"), req.String("password"); {
	case user != "" && (pw != "" || user != defaultUser):
		// Without a password as well, which an ACL user can be set to need none of.
		// Unsent, the name was passed over and the call ran as the default user, who
		// may be allowed what the one named is not.
		auth = []string{"AUTH", user, pw}
	case pw != "":
		auth = []string{"AUTH", pw}
	}
	if auth != nil {
		if _, err := c.do(ctx, auth...); err != nil {
			c.Close()
			return nil, classifyDial(err, addr, req)
		}
	}
	if db := req.Int("db"); db != 0 {
		if _, err := c.do(ctx, "SELECT", strconv.Itoa(db)); err != nil {
			c.Close()
			return nil, classifyDial(err, addr, req)
		}
	}
	// One PING, so that a server that requires a password nobody supplied is
	// reported as exactly that, here, rather than as a NOAUTH on whichever
	// command a capability happens to send first.
	if _, err := c.do(ctx, "PING"); err != nil {
		c.Close()
		return nil, classifyDial(err, addr, req)
	}
	return c, nil
}

// reply is one RESP2 value. kind is the type byte the server sent.
type reply struct {
	kind  byte // '+' simple, '-' error, ':' integer, '$' bulk, '*' array
	str   string
	num   int64
	null  bool
	items []reply
}

// defaultUser is who a connection is until it says otherwise, on a server with ACLs.
const defaultUser = "default"

// serverError is a `-` reply: the server answered, and the answer is no.
type serverError struct{ msg string }

func (e *serverError) Error() string { return e.msg }

// do sends one command and reads its reply. Every command is an array of
// bulk strings on the wire, which is the only request form Redis has needed
// since 1.2 and the one every version accepts.
//
// It is not sent for a caller that has stopped waiting. The connection reads
// ctx for its deadline alone, so a walk of many commands asked before each one
// is what ends when its caller does.
func (c *client) do(ctx context.Context, args ...string) (reply, error) {
	if err := ctx.Err(); err != nil {
		return reply{}, err
	}
	deadline := time.Now().Add(ioTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := c.conn.SetDeadline(deadline); err != nil {
		return reply{}, err
	}
	fmt.Fprintf(c.w, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(c.w, "$%d\r\n%s\r\n", len(a), a)
	}
	if err := c.w.Flush(); err != nil {
		return reply{}, err
	}
	r, err := c.read()
	if err != nil {
		return reply{}, err
	}
	if r.kind == '-' {
		return reply{}, &serverError{msg: r.str}
	}
	return r, nil
}

// What a reply may claim of itself, held before anything is sized from it. A
// length is the server's word, and a buffer made to a number a server chose is
// how a wrong one, or a hostile one, takes the plugin down with it: a bulk
// string "of" 9 GB was a 9 GB allocation, and so was an array of a billion
// items, before a single byte of either had arrived.
const (
	// maxBulk is Redis's own ceiling on one bulk string (proto-max-bulk-len,
	// 512 MiB unless an operator raised it).
	maxBulk = 512 << 20
	// maxLine bounds a line that is not a bulk string: a status, an error text,
	// a length. The longest a server writes is a few thousand bytes.
	maxLine = 64 << 10
	// maxDepth bounds arrays inside arrays. The deepest reply Redis sends, a
	// stream's full info, is about five levels.
	maxDepth = 16
	// preallocated is how many items of an array are made room for before they
	// arrive; the rest grow with what is read.
	preallocated = 1024
)

func (c *client) read() (reply, error) { return c.readAt(0) }

// readLine is the next line without its terminator, refused past maxLine.
func (c *client) readLine() (string, error) {
	var line []byte
	for {
		chunk, err := c.r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxLine {
			return "", fmt.Errorf("a reply line longer than %d bytes", maxLine)
		}
		if err == nil {
			return strings.TrimRight(string(line), "\r\n"), nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", err
		}
	}
}

func (c *client) readAt(depth int) (reply, error) {
	line, err := c.readLine()
	if err != nil {
		return reply{}, err
	}
	if line == "" {
		return reply{}, errors.New("empty reply line")
	}
	kind, rest := line[0], line[1:]
	switch kind {
	case '+', '-':
		return reply{kind: kind, str: rest}, nil
	case ':':
		n, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			return reply{}, fmt.Errorf("bad integer reply %q", rest)
		}
		return reply{kind: kind, num: n}, nil
	case '$':
		n, err := strconv.Atoi(rest)
		if err != nil {
			return reply{}, fmt.Errorf("bad bulk length %q", rest)
		}
		if n < 0 {
			return reply{kind: kind, null: true}, nil
		}
		if n > maxBulk {
			return reply{}, fmt.Errorf("a bulk reply of %d bytes, past the %d Redis sends", n, maxBulk)
		}
		// What arrives, not what was announced: the buffer grows with the bytes.
		body, err := io.ReadAll(io.LimitReader(c.r, int64(n)+2))
		if err != nil {
			return reply{}, err
		}
		if len(body) != n+2 {
			return reply{}, io.ErrUnexpectedEOF
		}
		return reply{kind: kind, str: string(body[:n])}, nil
	case '*':
		n, err := strconv.Atoi(rest)
		if err != nil {
			return reply{}, fmt.Errorf("bad array length %q", rest)
		}
		if n < 0 {
			return reply{kind: kind, null: true}, nil
		}
		if depth >= maxDepth {
			return reply{}, fmt.Errorf("a reply nested more than %d arrays deep", maxDepth)
		}
		items := make([]reply, 0, min(n, preallocated))
		for i := 0; i < n; i++ {
			item, err := c.readAt(depth + 1)
			if err != nil {
				return reply{}, err
			}
			items = append(items, item)
		}
		return reply{kind: kind, items: items}, nil
	default:
		return reply{}, fmt.Errorf("unknown reply type %q", line)
	}
}

// text is the reply as a string, whatever it was: a simple string, a bulk
// string, or an integer spelled out. An array or a null is empty.
func (r reply) text() string {
	switch r.kind {
	case ':':
		return strconv.FormatInt(r.num, 10)
	default:
		return r.str
	}
}

// strings is an array reply's items as text, in order.
func (r reply) strings() []string {
	out := make([]string, 0, len(r.items))
	for _, it := range r.items {
		out = append(out, it.text())
	}
	return out
}

// pairs reads the flat key-value array shape Redis uses for CONFIG GET,
// HGETALL and MEMORY STATS: [k1, v1, k2, v2, ...].
func (r reply) pairs() [][2]string {
	out := make([][2]string, 0, len(r.items)/2)
	for i := 0; i+1 < len(r.items); i += 2 {
		out = append(out, [2]string{r.items[i].text(), r.items[i+1].text()})
	}
	return out
}

// classify turns a connection or server error into something an operator can
// act on. Server errors arrive as a `-` line whose first word is the code;
// the words are the stable part, the sentence after them is not.
//
// A failed connection is worded by service (Refusal), and what is Redis's own
// is here or in redisWords.
//
// addr is where the connection was made, for the failures of the dial; what the
// server answered names the server as its reader reaches it again
// (Request.Reached), since through a forward addr is the end of one that closed
// with the call. The request is also what a call this hands its reader is
// given the reach of (nextCall).
func classify(err error, addr string, req plugin.Request) *view.Error {
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}
	if errors.Is(err, context.Canceled) {
		return view.Errorf("redis.cancelled", "the call was cancelled")
	}
	reached, sf := req.Reached(addr), req.Surface()
	var srv *serverError
	if errors.As(err, &srv) {
		code, _, _ := strings.Cut(srv.msg, " ")
		switch code {
		case "NOAUTH":
			// Not redis.auth.failed: AUTH is sent whenever a password is set
			// (connect), and one the server does not accept ends the call right
			// there, before anything else is sent, as WRONGPASS or as `ERR invalid
			// password` from a Redis before 6, so a NOAUTH only reaches here when no
			// password was presented. The code ends in neither `.auth.failed` nor `.denied`
			// on purpose: a dashboard stops asking a tile whose credential was
			// refused twice by reading those endings (view.Error.CredentialRefused),
			// and a server that was never given a password has refused nothing,
			// so the tile keeps showing what it needs until one is set.
			//
			// Where the password comes from rather than a verb telling the
			// reader to pass one: an agent told to pass `password` has no
			// such argument, since the bridge drops a Local input given, and
			// would read this refusal again.
			return view.Errorf("redis.auth.required", "%s requires a password", reached).
				WithHint(passwordBelongs(sf))
		case "WRONGPASS":
			if req.String("username") != "" && req.String("password") == "" {
				// Nothing was refused that was given, as with a NOAUTH, and the server
				// tells a user it does not have from one who has a password in no way.
				return view.Errorf("redis.auth.required", "%s does not let the user it was given in without a password", reached).
					WithHint(passwordBelongs(sf) + "; or " + sf.SettingName("username") + " is no user of that server")
			}
			return credentialsRejected(reached, sf)
		case "NOPERM":
			denied := view.Errorf("redis.denied", "%s: %s", reached, relayed(srv.msg, req))
			// The connection's own PING, which no capability asked for and no
			// grant of the commands a view reads covers: a monitoring user was
			// sent to look for the command in the view it was running.
			if strings.Contains(strings.ToLower(srv.msg), "'ping' command") {
				return denied.WithHint("every call opens with a PING to check the connection, so the ACL user needs " +
					"+ping beside the commands the view reads (+info, and +cluster|info and the like for the cluster)")
			}
			return denied.WithHint("the ACL user is valid but not allowed this command or key")
		case "LOADING":
			return view.Errorf("redis.loading", "%s is still loading its dataset", reached).
				WithHint("a server restoring a large RDB or AOF answers this until it is done — try again shortly")
		case "MOVED", "ASK":
			return view.Errorf("redis.cluster.redirect", "%s: %s", reached, relayed(srv.msg, req)).
				WithHint("this is a cluster and that key lives on another node — " + nextCall(req, "redis.cluster") +
					" lists them; point " + sf.SettingName("address") + " at the one named")
		case "ERR":
			// The same refusal as WRONGPASS, in the words of a Redis before 6, which has
			// no error code for it: `ERR invalid password`. Left to the fallback below
			// it was redis.server.error, and a tile on a server of that age whose
			// password was wrong sent it again at every refresh.
			if strings.Contains(srv.msg, "invalid password") {
				return credentialsRejected(reached, sf)
			}
			if strings.Contains(srv.msg, "unknown command") {
				return view.Errorf("redis.unsupported", "%s: %s", reached, relayed(srv.msg, req)).
					WithHint("the server is older than the command, or a proxy in front of it does not pass it through")
			}
			if strings.Contains(srv.msg, "DB index is out of range") {
				return view.Errorf("redis.db.range", "%s has no database with that index", reached).
					WithHint("the server's `databases` setting counts them from 0 (16 unless raised) — pick " + sf.SettingName("db") + " below it").
					WithInput("db")
			}
			// Redis 5 and older say "Client sent AUTH, but no password is set";
			// 6 and later "AUTH <password> called without any password
			// configured for the default user", the placeholder written as is.
			// Only the first was read, and a newer server's answer was a bare
			// redis.server.error.
			if strings.Contains(srv.msg, "AUTH") &&
				(strings.Contains(srv.msg, "no password") || strings.Contains(srv.msg, "without any password configured")) {
				return view.Errorf("redis.auth.unneeded", "%s has no password set, and one was given", reached).
					WithHint("drop " + sf.SettingName("password") + " (or the environment variable) for this server")
			}
		}
		return view.Errorf("redis.server.error", "%s: %s", reached, relayed(srv.msg, req))
	}

	// Asked with the address as dialled, the port given to one that named
	// none, which the refusal of a dial then says.
	if verr := service.Refusal(req.With(map[string]any{"address": addr}), err); verr != nil {
		return redisWords(verr, err, req)
	}
	// A call that used TLS is no plaintext client, and told to turn TLS on it
	// was sent to a setting already on.
	if errors.Is(err, io.EOF) && overTLS(req) {
		return view.Errorf("redis.conn.closed", "%s closed the connection", reached).
			WithHint("this call used TLS, and the server hung up — check that the port reached is the server's " +
				"TLS port, and the server's log for why it refused this client")
	}
	if errors.Is(err, io.EOF) {
		return view.Errorf("redis.conn.closed", "%s closed the connection", reached).
			WithHint("a TLS server answers a plaintext client by hanging up — try " + sf.SettingTo("tls", true))
	}
	return view.Errorf("redis.conn.failed", "could not reach %s: %v", addr, err).
		WithHint(sf.SettingsHint("redis.overview"))
}

// relayed is the server's own words, for a refusal that repeats them, without
// the password. A server with no AUTH, a proxy above all, answers it as an
// unknown command and quotes its arguments, and a refusal is printed, sent to
// an agent and recorded. The quoted arguments are cut rather than searched for
// the password alone, since a server shortens a long one, and what is left is
// dropped whole if it still holds it, a password being short enough to be
// found inside an ordinary word.
func relayed(msg string, req plugin.Request) string {
	password := req.String("password")
	if password == "" {
		return msg
	}
	words, _, _ := strings.Cut(msg, ", with args")
	if strings.Contains(words, password) {
		return "its answer repeated the password, and is not shown"
	}
	return words
}

// passwordBelongs is where a password that is missing is set.
func passwordBelongs(sf plugin.Surface) string {
	return "the password belongs in $" + plugin.LocalEnvVar("redis.overview", "password") + " or " + sf.SettingName("password")
}

// credentialsRejected is the server turning the account down: redis.auth.failed,
// which a dashboard reads as a refused credential (view.Error.CredentialRefused).
func credentialsRejected(reached string, sf plugin.Surface) *view.Error {
	return view.Errorf("redis.auth.failed", "%s rejected the credentials", reached).
		WithHint("check the password, and " + sf.SettingName("username") + " if the server uses ACLs")
}

// classifyDial is classify for the dial, its handshake and the commands
// connect sends before it hands the connection over, where two failures are
// read for what made them: a forward that turned TLS off, and a port on this
// machine with nothing on it.
func classifyDial(err error, addr string, req plugin.Request) *view.Error {
	verr := classify(err, addr, req)
	switch {
	// **Through a forward the way to TLS is ca-file or tls-server-name, never
	// tls.** The forward turns tls off, and given by the caller tls is an
	// input the forward fills: the host then opens no forward at all, and the
	// call that followed "try --tls" went to the address config or the
	// default names, and was answered "nothing is listening" about a server
	// that had just hung up on plaintext. Either of the two turns TLS on and
	// leaves the forward open, and the name is what the certificate is then
	// checked for, in place of the forward's end.
	case verr.Code == "redis.conn.closed" && req.Tunnel() != plugin.TunnelNone && !overTLS(req):
		return verr.WithHint("a TLS server answers a plaintext client by hanging up, and plaintext is what " +
			"this call asks for — " +
			req.Surface().SettingName("ca-file", "tls-server-name") + " each turn TLS on over the forward, " +
			"and the name is the one the certificate is checked for, since the forward ends at " + plugin.HostOf(addr))
	// **A port on this machine with nothing on it is a forward that exited**
	// far more often than a server that is down, and "a server bound to
	// localhost only answers from its own host", redisWords' hint for a
	// refusal, is no question to ask about one. Through a forward the host
	// opened, the port was that forward's end, opened for this call and gone
	// before the call reached it; without one, a loopback address is a server
	// on this machine or a port-forward the operator runs, as pg's refusal
	// says.
	case verr.Code == "redis.conn.refused" && req.Tunnel() != plugin.TunnelNone:
		behind := "the pod behind it restarts"
		if req.Tunnel() == plugin.TunnelSSH {
			behind = "the SSH connection it rides drops"
		}
		return view.Errorf("redis.conn.refused", "nothing is listening on %s, the end of %s",
			addr, req.Reached(addr)).
			WithHint("a local port with nothing on it is a port-forward that exited — this one was opened for " +
				"this call and was gone before the call reached it, as a forward is when " + behind)
	case verr.Code == "redis.conn.refused" && loopback(plugin.HostOf(addr)):
		return verr.WithHint("redis listens on 6379 by default, and a local port with nothing on it is a server not " +
			"running on this machine or a port-forward that exited — check the terminal running it, and that " +
			req.Surface().SettingName("address") + " names the port it serves")
	}
	return verr
}

// redisWords is the SDK's refusal of a failed connection with what this plugin
// knows about a Redis server said in place of the hint, where it knows more.
func redisWords(verr *view.Error, err error, req plugin.Request) *view.Error {
	var nameErr x509.HostnameError
	switch {
	case verr.Code == "redis.timeout":
		return verr.WithHint("a server blocked on a long command, or a firewall that drops rather than refuses, " +
			"looks exactly like this")
	// A certificate with no name at all has none to give tls-server-name, which
	// is where the SDK's hint sends its reader.
	case verr.Code == "redis.tls.name" && errors.As(err, &nameErr) && nameless(nameErr.Certificate):
		return verr.WithHint("a certificate with no subject alternative names verifies as no host at all — it " +
			"reaches the server once it is reissued with " + nameErr.Host + " among them")
	}
	return verr
}

func nameless(cert *x509.Certificate) bool {
	return cert != nil && len(cert.DNSNames)+len(cert.IPAddresses) == 0
}

// overTLS is whether the call's settings ask for TLS, as service reads them.
func overTLS(req plugin.Request) bool {
	plan, verr := service.TLS(req)
	return verr == nil && plan.Config != nil
}

// reachArgs points a call this one hands its reader at the server it reached
// (Service.ReachArgs), and as whom and where: the ACL user, whose rules decide
// which keys it may see, and the database, since a key in database 3 is in no
// listing of database 0. An agent can give neither, and gets the profile alone.
//
// **Without them, the call named reached another server.** Pasted, it ran
// against whatever address the configuration there named, and a key "not
// found" was looked for again somewhere it was never going to be.
func reachArgs(req plugin.Request) []plugin.Arg {
	args := service.ReachArgs(req, "username")
	if db := req.Int("db"); db != 0 && req.Surface() != plugin.SurfaceMCP {
		args = append(args, plugin.Arg{Name: "db", Value: db})
	}
	return args
}

// nextCall names capability id called with args and reachArgs, for a hint
// that sends its reader to it next, quoted for the sentence around it — or by
// its name alone when there is nothing to give, which reads better to an
// agent than a tool beside an empty object.
func nextCall(req plugin.Request, id string, args ...plugin.Arg) string {
	sf := req.Surface()
	args = append(args, reachArgs(req)...)
	if len(args) == 0 {
		return sf.CapabilityName(id)
	}
	return "`" + sf.Call(id, args...) + "`"
}

// loopback reports whether host names this machine, by parse and by name:
// an operator writes "localhost" about as often as "127.0.0.1".
func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := stdnet.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
