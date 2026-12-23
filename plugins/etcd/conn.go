package main

import (
	"context"
	"crypto/tls"
	"errors"
	stdnet "net"
	"slices"
	"strings"
	"time"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/status"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to a cluster: its settings, where a call goes, how
// the member is checked and the words for a connection that failed are the
// SDK's. What is left here is etcd's own: the forms an address may take (read),
// the client's gRPC connection and what a member that answered said.
var service = plugin.Service{
	Namespace: "etcd",
	Product:   "etcd",
	Reach:     plugin.EndpointAddress,
	Default:   "127.0.0.1:" + clientPort,
	Port:      2379,
	// Off by default because that is what a local `etcd` started for a try
	// answers on. Every production cluster is the other way, and says so in its
	// config rather than being guessed at here.
	Switch: plugin.TLSOnOff,
	// etcd clusters are commonly mTLS with no password at all.
	ClientCert: true,
}

// connFields are the inputs every capability here shares.
//
// Every one is Local, and that is the security property rather than a detail.
// Together they name which cluster this call reaches and as whom, and an MCP
// caller may not choose that: caller values resolve above config and above the
// host's own environment, so an agent that could set `address` would point
// rta at a cluster of its own and have the host supply $RTA_ETCD_PASSWORD
// beside it. Config still fills these and a person at a terminal still passes
// them as ordinary flags.
//
// The three certificate paths are Local for the same reason and one more:
// they are read off this machine's disk. An input naming a file that the host
// then opens is a file-read primitive if a caller can choose the path, and the
// path gate is not the right place to defend that — not offering the choice is.
func connFields() []plugin.Field {
	fields := service.Fields()
	for i := range fields {
		if fields[i].Name == "address" {
			fields[i].Help += "; http:// or https:// before it, or unix:<socket>, as etcd's own tools take one"
		}
	}
	return append(fields,
		plugin.Field{Name: "username", Type: plugin.String, Default: "", Config: "username",
			Local: true, Help: "user to authenticate as, if the cluster has auth enabled"},
		plugin.Field{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "password for the user"})
}

// dialTimeout bounds the wait for the client's connection to come up, and
// nothing after it.
//
// Setting clientv3.Config.DialTimeout to it does not do that on its own.
// etcd's client dials without blocking — grpc.NewClient, which never waits
// for the connection — so DialTimeout bounds only the token New fetches when
// a username is set. Every call after that waits for a connection for as long
// as its context lasts, WaitForReady being etcd's default, and the CLI's
// context ends only at a signal: pointed at a port nothing listens on, a call
// hung until interrupted. awaitConnection is what applies the bound. It holds
// the connection to it rather than the call, so a kv.tree walk over a large
// keyspace, or a snapshot of one, runs for as long as it takes once the
// connection is up.
const dialTimeout = 10 * time.Second

func connect(ctx context.Context, req plugin.Request) (*clientv3.Client, *view.Error) {
	return connectWithin(ctx, req, dialTimeout)
}

// plaintextEndpoint is the refusal for a setting that asks for TLS, given
// beside an endpoint behind http://.
//
// **etcd's client drops TLS for that scheme, whatever it was given**, so the
// call would go in the clear — the password in its first request — while a
// setting the operator wrote to have it checked sat there unread. It is the
// setting an operator writes once, for the https:// endpoint it was written
// for, and it is still there the day the endpoint is pointed at an http://
// one. Refused before anything is dialled, as vault and keycloak refuse a CA
// beside an address that is not https://, the CA under the code pg, mysql and
// mariadb give one nothing verifies against. A bare host:port is not this:
// the client takes TLS for it from the settings, which is why a forward's
// address, which the host fills bare, still turns it on.
func plaintextEndpoint(req plugin.Request) *view.Error {
	endpoint := endpointOf(req)
	if scheme, _, ok := strings.Cut(endpoint, "://"); !ok || !strings.EqualFold(scheme, "http") {
		return nil
	}
	sf := req.Surface()
	way := "an https:// endpoint, or a host:port with no scheme, is what makes the call TLS: "
	if req.String("ca-file") != "" {
		return view.Errorf("etcd.tls.ca.unused", "%s names a CA, and this call would reach %s over plain HTTP, "+
			"which never verifies against one", sf.SettingName("ca-file"), req.Reached(endpoint)).
			WithHint(way + sf.SettingName("ca-file") + " is the CA its certificate is checked against; " +
				"to call a plain server, clear " + sf.SettingName("ca-file"))
	}
	var setting string
	switch {
	case req.Bool("tls"):
		setting = "tls"
	case req.String("cert-file") != "":
		setting = "cert-file"
	case serverName(req) != "":
		setting = "tls-server-name"
	default:
		return nil
	}
	return view.Errorf("etcd.tls.plaintext", "%s asks for TLS, and this call would reach %s over plain HTTP",
		sf.SettingName(setting), req.Reached(endpoint)).
		WithHint(way + "etcd's client drops what " + sf.SettingName(setting) + " asks for behind http://; " +
			"to call a plain server, clear " + sf.SettingName(setting))
}

// link is one call's connection: what the settings ask for, read and checked
// before anything is dialled. It lives as long as the call does.
type link struct {
	// plan is nil of a Config for a plaintext connection.
	plan *plugin.TLSPlan
	to   target
}

// isSocket is whether the address is a unix socket, which etcd's client takes
// behind unix: and unixs:, with or without the slashes.
func isSocket(address string) bool {
	return strings.HasPrefix(address, "unix:") || strings.HasPrefix(address, "unixs:")
}

// read is the call's settings as service reads them, or the refusal of an
// address this plugin cannot dial.
//
// **The Service takes host[:port]; etcd's client also takes a URL and a unix
// socket, and operators write both.** So the scheme comes off here: https://
// turns TLS on, as the client requires it, and http:// leaves it off, the
// settings beside it having been refused already (plaintextEndpoint). A path
// after the host is dropped, as the client drops it. A socket has no host, and
// the name given in its place only matters to a certificate the operator
// trusted for it, which is matched by its bytes.
func read(req plugin.Request) (plugin.Request, *view.Error) {
	address := strings.TrimSpace(req.String("address"))
	setting := req.Surface().SettingName("address")
	invalid := func(why string) *view.Error {
		return view.Errorf("etcd.address.invalid", "%s is not an address for etcd: %s", setting, why).
			WithHint(setting + " is one member's host[:port], port " + clientPort + " when it names none, alone " +
				"or behind http:// or https://, or a unix: socket").WithInput("address")
	}
	if isSocket(address) {
		return req.With(map[string]any{"address": "localhost"}), nil
	}
	values := map[string]any{}
	if scheme, rest, ok := strings.Cut(address, "://"); ok {
		switch {
		case strings.EqualFold(scheme, "https"):
			values["tls"] = true
		case !strings.EqualFold(scheme, "http"):
			return req, invalid("its scheme is not one etcd's client dials")
		}
		// Cut at the path only where nothing in it could be a credential or a
		// query, which every message naming the cluster would repeat: left in,
		// the Service refuses the whole.
		if !strings.ContainsAny(rest, "@?#") {
			rest, _, _ = strings.Cut(rest, "/")
		}
		address = rest
	}
	// Words of its own for the two the Service has none for: a list, which
	// etcd's own tools take, and a credential, whose place here has a name.
	switch {
	case strings.Contains(address, "@"):
		return req, invalid("it holds a user or a password, which every refusal and record would repeat; " +
			"the credential is in " + req.Surface().SettingName("username", "password"))
	case strings.Contains(address, ","):
		return req, invalid("it names several members, and a call is made to one")
	}
	values["address"] = address
	seen := req.With(values)
	if _, verr := service.Target(seen); verr != nil {
		verr.Hint = invalid("").Hint
		return req, verr
	}
	return seen, nil
}

// connection is the link req's settings describe.
func connection(req plugin.Request) (link, *view.Error) {
	seen, verr := read(req)
	if verr != nil {
		return link{}, verr
	}
	if verr := plaintextEndpoint(req); verr != nil {
		return link{}, verr
	}
	plan, verr := service.TLS(seen)
	if verr != nil {
		return link{}, verr
	}
	l := link{plan: plan}
	if !isSocket(endpointOf(req)) {
		where, verr := service.Target(seen)
		if verr != nil {
			return link{}, verr
		}
		l.to = target{addr: where.Host, tls: plan.Config, reachable: true}
	}
	return l, nil
}

// connectWithin is connect with the bound given, so a test can reach the end
// of the wait without sitting out the real one.
func connectWithin(ctx context.Context, req plugin.Request, within time.Duration) (*clientv3.Client, *view.Error) {
	l, verr := connection(req)
	if verr != nil {
		return nil, verr
	}
	cfg := clientv3.Config{
		Endpoints:   []string{endpointOf(req)},
		DialTimeout: within,
		Username:    req.String("username"),
		Password:    req.String("password"),
		Context:     ctx,
	}

	if l.plan.Config != nil {
		cfg.TLS = l.plan.Config
		// And as the connection's authority, since gRPC's TLS handshake sets
		// the config's ServerName to the authority's host on every
		// connection, whatever the config held: given only there, the name
		// reached the diagnostic dial and never the client's own handshake,
		// which went on checking the certificate for 127.0.0.1.
		if name := l.plan.ServerName; name != "" {
			cfg.DialOptions = append(cfg.DialOptions, grpc.WithAuthority(name))
		}
	}
	to := l.to

	client, err := clientv3.New(cfg)
	if err != nil {
		// With a username, New fetches a token before it returns, and a
		// connection that never came up ends that as a bare deadline — so
		// the endpoint is asked why, as awaitConnection asks it. The bound
		// is spent by then, so the asking gets settle rather than the whole
		// of it over again: given within, a host that drops every packet
		// was answered at twice the bound, and as a cluster that lost
		// quorum, which is a connection that came up and a token that did
		// not.
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			dctx, cancel := context.WithTimeout(ctx, settle)
			defer cancel()
			switch why := to.dial(dctx); {
			case why != nil && dctx.Err() == nil:
				return nil, classify(why, req)
			case why != nil:
				return nil, noConnection(req)
			}
		}
		return nil, classify(err, req)
	}
	if verr := awaitConnection(ctx, client, req, to, within); verr != nil {
		_ = client.Close()
		return nil, verr
	}
	return client, nil
}

// awaitConnection waits, for within at most, for the client's connection to
// come up, and says why it did not.
//
// A connection that fails leaves the client retrying it, and the reason —
// nothing listening, a name DNS does not know, a certificate nothing here
// trusts — never reaches the caller: the call waiting on it ends in a deadline
// and nothing else, which classify can only read as a cluster that answers
// nothing. So the first time the connection fails, the endpoint is dialled
// once more by hand, with the same TLS, and a failure there is the answer,
// given at once rather than at the end of the wait.
//
// A dial that gets through says something listens there, and nothing more: a
// member that was restarting when the client first tried gets that far. So
// the client is given until its next attempt, settle, to come up anyway, and
// a connection still down then — to a port that answers every dial — is a
// listener that does not speak etcd's client protocol over it: the peer port,
// or TLS on one side only. That is the answer, a few seconds in, rather than
// the whole bound's worth later.
//
// Failure is read once, not counted: gRPC holds a failed connection at
// TRANSIENT_FAILURE until it is READY, through every retry between.
func awaitConnection(ctx context.Context, c *clientv3.Client, req plugin.Request, to target, within time.Duration) *view.Error {
	wctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	conn := c.ActiveConnection()
	conn.Connect()
	s := until(wctx, conn, connectivity.Ready, connectivity.TransientFailure)
	if s == connectivity.TransientFailure {
		why := to.dial(wctx)
		switch {
		case why != nil && wctx.Err() == nil:
			return classify(why, req)
		case why == nil && to.reachable:
			sctx, scancel := context.WithTimeout(wctx, settle)
			s = until(sctx, conn, connectivity.Ready)
			scancel()
			if s != connectivity.Ready && wctx.Err() == nil {
				return wrongPort(req, to)
			}
		default:
			s = until(wctx, conn, connectivity.Ready)
		}
	}
	if s == connectivity.Ready {
		return nil
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return classify(ctx.Err(), req)
	}
	return noConnection(req)
}

// noConnection is the bound run out with no connection up.
func noConnection(req plugin.Request) *view.Error {
	return view.Errorf("etcd.timeout", "%s did not answer in time", req.Reached(endpointOf(req))).
		WithHint("no connection came up: a firewall that drops rather than refuses looks exactly " +
			"like this, and so does a listener that takes the connection and never speaks")
}

// settle is how long a connection that failed, to a port that answered the
// dial, is given to come up anyway: past gRPC's first reconnect, a second
// after the failure give or take a fifth.
const settle = 3 * time.Second

// until waits for conn to be in one of states, and returns the state it is in
// when it is, or when ctx ends first.
func until(ctx context.Context, conn *grpc.ClientConn, states ...connectivity.State) connectivity.State {
	for {
		s := conn.GetState()
		if slices.Contains(states, s) || !conn.WaitForStateChange(ctx, s) {
			return s
		}
	}
}

// wrongPort is a listener that takes the connection and does not speak etcd's
// client protocol over it.
func wrongPort(req plugin.Request, to target) *view.Error {
	refusal := view.Errorf("etcd.conn.protocol", "%s takes a connection and answers nothing etcd's client "+
		"understands", req.Reached(endpointOf(req)))
	if to.tls != nil {
		return refusal.WithHint("etcd listens on 2379 for clients and 2380 for peers, and the peer port " +
			"will not answer this — nor will a client port serving TLS to a certificate it does not accept")
	}
	// **Through a forward, tls is no way on.** The host turns it off for the
	// forward it opens, and refuses it given beside one, so a hint naming it
	// sent the reader to a setting that could not apply. A CA file or the
	// name a certificate is checked for turns TLS on over the forward, as
	// connect reads them.
	if req.Tunnel() != plugin.TunnelNone {
		return refusal.WithHint("etcd listens on 2379 for clients and 2380 for peers, and the peer port will " +
			"not answer this — nor will a client port serving TLS, to the plaintext " +
			req.Reached(endpointOf(req)) + " asks for: " +
			req.Surface().SettingName("ca-file", "tls-server-name") + " each turn TLS on over the forward")
	}
	return refusal.WithHint("etcd listens on 2379 for clients and 2380 for peers, and the peer port will " +
		"not answer this — nor will a client port serving TLS, to a client without " +
		req.Surface().SettingName("tls") + " on")
}

// target is where etcd's client dials an endpoint, and with what TLS.
type target struct {
	addr string
	// tls is nil for a plaintext connection.
	tls *tls.Config
	// reachable is false for a form dial does not reach: a unix socket, or
	// a scheme etcd's client has and this does not know.
	reachable bool
}

// dial reaches the target as etcd's client does — TCP, then TLS when the
// client would use it — and returns what stopped it, or nil when nothing did,
// or when the target is not one it reaches. It is the diagnosis
// awaitConnection runs once the client's own connection has failed, and no
// call ever runs over it.
func (to target) dial(ctx context.Context) error {
	if !to.reachable {
		return nil
	}
	raw, err := (&stdnet.Dialer{}).DialContext(ctx, "tcp", to.addr)
	if err != nil {
		return err
	}
	defer func() { _ = raw.Close() }()
	if to.tls == nil {
		return nil
	}
	cfg := to.tls.Clone()
	if cfg.ServerName == "" {
		cfg.ServerName = plugin.HostOf(to.addr)
	}
	if err := tls.Client(raw, cfg).HandshakeContext(ctx); err != nil {
		return handshakeError{err}
	}
	return nil
}

// handshakeError is a TLS handshake that failed after the connection was
// made, marked so that classify never reads it as a port nobody is on: a
// reset or a hang-up inside a handshake arrives as the same *net.OpError a
// refused dial does.
type handshakeError struct{ err error }

func (e handshakeError) Error() string { return e.err.Error() }
func (e handshakeError) Unwrap() error { return e.err }

// serverCode is the gRPC code a failure carries and the server's words for
// it, however the client delivered it.
//
// **The client delivers most of them as an rpctypes.EtcdError, which is not a
// gRPC status.** clientv3 turns a status into its own error type on the way
// out, and status.FromError reads that type as no status at all, so a refused
// password, a role without the permission and a member without quorum all
// fell past the code switch below and were reported as "could not reach" the
// endpoint, with a hint about the settings. The tests fed the switch
// status.Error values, which is what the server sends and not what the
// client hands back.
func serverCode(err error) (codes.Code, string, bool) {
	if st, ok := status.FromError(err); ok {
		return st.Code(), st.Message(), true
	}
	var ee rpctypes.EtcdError
	if errors.As(err, &ee) {
		// etcd answers a wrong password and a missing user name with
		// InvalidArgument, and only a token it no longer honours with
		// Unauthenticated: the four are one finding for the person who has to
		// fix it, and the code alone sent three of them to the generic error.
		switch ee {
		case rpctypes.ErrAuthFailed, rpctypes.ErrUserEmpty, rpctypes.ErrInvalidAuthToken, rpctypes.ErrAuthOldRevision:
			return codes.Unauthenticated, ee.Error(), true
		}
		return ee.Code(), ee.Error(), true
	}
	return codes.OK, "", false
}

// classify turns a client error into something an operator can act on.
//
// etcd speaks gRPC, so most failures arrive as a status code rather than as a
// typed error. The codes are the stable part; the message beside them varies
// with the version and with which member answered.
func classify(err error, req plugin.Request) *view.Error {
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}
	where, sf := endpointOf(req), req.Surface()

	// etcd's own sentinel errors are checked before the gRPC codes, because
	// several of them share a code and only the sentinel says which is which.
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return view.Errorf("etcd.timeout", "%s did not answer in time", req.Reached(where)).
			WithHint("a cluster that has lost quorum accepts connections and answers nothing — " +
				nextCall(req, "etcd.overview") + " shows whether the members can see each other")
	case errors.Is(err, clientv3.ErrNoAvailableEndpoints):
		return view.Errorf("etcd.unreachable", "no endpoint answered at %s", where).
			WithHint("is the cluster up, and is " + sf.SettingName("address") + " right? etcd listens on 2379 for clients " +
				"and 2380 for peers, and the peer port will not answer this")
	}

	if code, msg, ok := serverCode(err); ok {
		switch code {
		case codes.Unauthenticated:
			// Where the password comes from rather than a verb telling the
			// reader to set one: an agent has no host environment to set, and
			// no password argument either, since the bridge drops a Local
			// input given.
			return view.Errorf("etcd.auth.failed", "%s rejected the credentials", req.Reached(where)).
				WithHint("the password is read from $" + plugin.LocalEnvVar("etcd.overview", "password") +
					" or " + sf.SettingName("password") + " — check it, and " + sf.SettingName("username") +
					": a cluster with auth disabled refuses a username too")
		case codes.PermissionDenied:
			return view.Errorf("etcd.denied", "%s: %s", req.Reached(where), msg).
				WithHint("the credentials are valid but the role does not cover this: a key range for a read of keys, " +
					"and for the cluster's own status, which etcd answers only to a user holding the root role")
		case codes.Unavailable:
			return view.Errorf("etcd.unavailable", "%s is not serving: %s", req.Reached(where), msg).
				WithHint("a member that has lost quorum reports exactly this — check the others")
		case codes.DeadlineExceeded:
			return view.Errorf("etcd.timeout", "%s did not answer in time", req.Reached(where)).
				WithHint("a firewall that drops rather than refuses looks exactly like this")
		}
	}

	// The dial's and the handshake's own failures, which the Service words for
	// every plugin. It reads the settings as read gives them, and as they were
	// typed for a socket or an address it would refuse, whose refusals then name
	// the setting and not its value.
	seen, verr := read(req)
	if verr != nil || isSocket(where) {
		seen = req
	}
	if refusal := service.Refusal(seen, err); refusal != nil {
		if refusal.Code == "etcd.conn.refused" {
			refusal.Hint = "is the cluster up, and is " + sf.SettingName("address") + " right? etcd listens on " +
				"2379 for clients and 2380 for peers, and the peer port will not answer this"
		}
		return refusal
	}
	var hsErr handshakeError
	if errors.As(err, &hsErr) {
		return view.Errorf("etcd.tls.failed", "TLS with %s failed: %v", req.Reached(where), hsErr.err).
			WithHint("a client port serving plaintext hangs up on TLS: TLS is for a cluster whose client " +
				"URLs are https://, and an https:// endpoint turns it on, as do " +
				sf.SettingName("tls", "ca-file", "cert-file", "tls-server-name"))
	}
	return view.Errorf("etcd.conn.failed", "could not reach %s: %v", where, err).
		WithHint(sf.SettingsHint("etcd.overview"))
}

// serverName is the name the certificate is checked for in place of the
// endpoint's host, or "" for the host.
func serverName(req plugin.Request) string { return strings.TrimSpace(req.String("tls-server-name")) }

// clientPort is the port etcd serves its clients on.
const clientPort = "2379"

// endpointOf is the endpoint as etcd's client is handed it: the one given,
// with the client port when it names none, behind a scheme or not.
//
// The input's help says host[:port], as redis's address does, and etcd's
// client has no default port: a bare host is dialled as it stands and fails
// "missing port in address" on every retry, so a call over one hung until
// interrupted, and once the connect was bounded it read "nothing is
// listening" about a port nobody had named. A unix socket, and a host this
// cannot name a port for — an IPv6 address with a zone, a bracket left open —
// pass as given, for the dial to refuse.
func endpointOf(req plugin.Request) string {
	endpoint := strings.TrimSpace(req.String("address"))
	if strings.HasPrefix(endpoint, "unix:") || strings.HasPrefix(endpoint, "unixs:") {
		return endpoint
	}
	if scheme, rest, ok := strings.Cut(endpoint, "://"); ok {
		hostport, path, slash := strings.Cut(rest, "/")
		if slash {
			path = "/" + path
		}
		return scheme + "://" + withPort(hostport) + path
	}
	return withPort(endpoint)
}

func withPort(hostport string) string {
	if _, _, err := stdnet.SplitHostPort(hostport); err == nil {
		return hostport
	}
	if strings.HasPrefix(hostport, "[") != strings.HasSuffix(hostport, "]") {
		return hostport
	}
	host := strings.TrimSuffix(strings.TrimPrefix(hostport, "["), "]")
	if host == "" || strings.ContainsAny(host, "[]") || (strings.Contains(host, ":") && stdnet.ParseIP(host) == nil) {
		return hostport
	}
	return stdnet.JoinHostPort(host, clientPort)
}

// reachArgs points a call this one hands its reader at the cluster it read
// (Service.ReachArgs), and as whom: the user it authenticated as, whose roles
// decide which keys it may see.
//
// **Without them, the call named reached another cluster.** Pasted, it read
// whatever endpoint the configuration there named, and a key "not found" was
// looked for again somewhere it was never going to be.
func reachArgs(req plugin.Request) []plugin.Arg {
	args := service.ReachArgs(req, "username")
	if req.Surface() == plugin.SurfaceMCP || req.Tunnel() != plugin.TunnelNone {
		return args
	}
	// A URL and a socket are addresses here and not the Service's, which leaves
	// out what it would refuse. What read refuses stays out: it may hold a password.
	if _, verr := service.Target(req); verr != nil {
		if _, verr := read(req); verr == nil {
			args = append(args, plugin.Arg{Name: "address", Value: strings.TrimSpace(req.String("address"))})
		}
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
