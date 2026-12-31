package main

import (
	"context"
	"crypto/tls"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to a PostgreSQL server: where a call goes, how the
// server's certificate is checked and the words for a connection that failed
// are the SDK's. What is left here is PostgreSQL's own: the role, the password
// and the database, what the server answers once reached (classify), what a port
// on this machine with nothing on it most often is (refusedHint), and the two
// words libpq has that the Service does not, `system` for this machine's own CAs
// and ssl-home for the files under ~/.postgresql (transport).
//
// **Two clients read these settings, and one of them reads no tls.Config.**
// pgx takes the plan the Service gives (configOf); pg_dump, psql and
// pg_restore take the same mode, CA, pair and name in libpq's words (childEnv).
var service = plugin.Service{
	Namespace:  "pg",
	Product:    "PostgreSQL",
	Reach:      plugin.EndpointHost,
	Default:    "localhost",
	Port:       5432,
	Switch:     plugin.TLSModes,
	ClientCert: true,
}

// connFields are the inputs every capability here shares: the Service's, then
// the role, the database, the password and libpq's own directory.
//
// Each one declares a Config key, which is the whole reason config keys exist:
// an operator states the connection once, in their own file, and never types
// it again. The handler reads req.String("host") and cannot tell whether that
// came from a flag, the config file or the declared default — which is the
// point, not an accident of the API.
//
// **Every one of them is also Local, and that is a security property rather
// than a detail**. Together they name *which server this
// call reaches and as whom*, and an MCP caller may not choose that. They
// were ordinary inputs until a design review found what that meant: an
// input a plugin declares is published in the MCP tool schema and accepted
// from a caller, and plugin.Resolve applies caller values last — above
// config, above the host's own environment — so an agent could name any
// database it liked and have rta fill $RTA_PG_PASSWORD in beside it,
// pointing a real credential at a machine the agent chose. Local closes it
// with no contract change: config still fills these, a person at a terminal
// still passes them as ordinary flags, and the one surface that must not
// choose them no longer can.
//
// The password differs only in also declaring EnvFallback, and that
// distinction is deliberate: EnvFallback is for values that genuinely
// are credentials, so the host resolves it from $RTA_PG_PASSWORD and
// `rta explain` prints that variable name. A field that merely chooses a
// destination must come from an explicit caller or from config, never from
// an ambient variable the MCP server happened to inherit.
//
// **The mode is off through a forward, and that is measured.** `tls` carries
// the TLS role, so the host sets it to disable beside a kube: or ssh:
// forward. Through a port-forward, `prefer` kills the forward on the *clean
// disconnect*: PostgreSQL closes, the TLS layer's trailing close_notify arrives
// at a socket that is already gone, the pod-side read resets, and kubectl
// exits. The next call gets "connection refused" on a local port and nothing
// connects the two. It buys nothing either, since the forward is loopback and
// the hop that leaves the machine is already inside the API server's TLS. A
// CA, a name to check or a client certificate turns it back on, at verify-full
// (transportOf).
func connFields() []plugin.Field {
	fields := service.Fields()
	for i := range fields {
		switch field := &fields[i]; field.Name {
		case "port":
			field.Short = "p"
		case "ca-file":
			field.Help += "; `system` beside verify-full is this machine's own store"
		case "tls-server-name":
			field.Help += "; a dump or a restore takes one only beside a host that is an address"
		case "cert-file":
			field.Help += "; it is what a pg_hba.conf line with clientcert, or the cert method, asks for"
		case "key-file":
			// libpq's rule, which its tools hold a key to and pgx does not
			// (checkClientKey).
			field.Help += ", and readable by its owner alone (mode 600)"
		}
	}
	return append(fields,
		plugin.Field{Name: "user", Short: "U", Type: plugin.String, Default: "postgres", Config: "user",
			Local: true, Help: "role to connect as"},
		plugin.Field{Name: "database", Short: "d", Type: plugin.String, Default: "postgres", Config: "database",
			Local: true, Help: "database to connect to"},
		plugin.Field{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "password for the role"},
		// The one switch for what libpq does unasked: look for the client
		// certificate, its key and the root certificate under ~/.postgresql
		// (postgresql.crt, postgresql.key, root.crt) when no setting names
		// them. Off, because that search is two clients doing it two ways
		// (transport), and a file nobody named changes what a connection
		// proves: a root.crt there turns `require` into a verifying connection
		// on libpq, and a postgresql.crt presents a certificate to a server the
		// operator never pointed it at. On, rta does the search once and hands
		// the result to the driver and to every child, so they still agree, and
		// a setting that names a file wins over the one found for it. Local,
		// for the reason the files are.
		plugin.Field{Name: "ssl-home", Type: plugin.Bool, Default: false, Config: "ssl-home",
			Local: true, Group: "tls",
			Help: "also use the client certificate, key and root certificate libpq looks for under ~/.postgresql " +
				"when cert-file, key-file and ca-file do not name them — off, so no file is read that a setting " +
				"did not name; rta resolves them once and hands both the driver and libpq's tools the same ones"})
}

// connectTimeout bounds a connection's coming up, the handshake and the
// login with it — as long as etcd's and mysql's plugins give theirs, and far
// past what a server on the other end of a port-forward takes.
const connectTimeout = 10 * time.Second

// dsn is the connection string the driver starts from: everything but the
// password and what secures the connection, which configOf sets on what the
// driver made of it.
//
// Assembled as key=value with each value quoted rather than as a URL, because
// a database or a role containing '@' or '/' silently produces a different
// connection string under URL parsing — and the failure is an authentication
// error that names nothing.
//
// **Never the password.** The driver quotes the string it could not parse in the
// error it answers with, and its own redaction stops at the first quote inside
// a password, so the end of one could be printed, sent to an agent and recorded.
func dsn(req plugin.Request) string {
	quote := func(s string) string {
		return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
	}
	return strings.Join([]string{
		"host=" + quote(hostOf(req)),
		fmt.Sprintf("port=%d", req.Int("port")),
		"user=" + quote(req.String("user")),
		"dbname=" + quote(req.String("database")),
		// The mode, for the attempts the driver makes of it: one over TLS and
		// one in the clear under prefer, one under every other. What each is
		// secured with is the Service's (secured).
		"sslmode=" + quote(transportOf(req).mode),
		// Emitted always, and empty on purpose. Leaving the key out does not
		// mean "no passfile" — pgconn's defaultSettings fills it with
		// $HOME/.pgpass and ParseConfig then loads a password from it whenever
		// none was supplied, so an operator who configured a host and a user
		// and deliberately no password got authenticated with whatever
		// credential their own interactive psql keeps for that host. That is
		// the exact shape connFields' Local-everywhere rule exists to prevent,
		// arriving one layer below it: not a value a caller chose, but a value
		// nobody chose, read out of the ambient environment.
		//
		// An empty passfile fails the open and pgconn skips the lookup, so
		// this fails closed. Note it is not interchangeable with the fix
		// pg.dump needs: libpq treats an empty PGPASSFILE as "use the default"
		// and reads ~/.pgpass anyway, which is why backup.go names a path
		// instead.
		"passfile=''",
		// The three files, empty for the same reason: the defaults fill them
		// from ~/.postgresql whenever the files are there, and from
		// PGSSLROOTCERT and its siblings, which the host's allowlist keeps out
		// of a plugin it starts and a binary run by hand has. An empty value is
		// a value, and overrides both. The ones a call uses are in the
		// Service's plan, and sslpassword is closed with them: a key that needs
		// a passphrase is refused (keyEncrypted), not asked for.
		"sslrootcert='' sslcert='' sslkey='' sslpassword=''",
		// The connect is bounded, and nothing after it. Without one it
		// waited on the operating system's own connect timeout, more than
		// a minute, and twice over under the default mode, prefer, which
		// tries TLS and then plaintext: a server behind a firewall that
		// drops packets was answered two and a half minutes in. The seconds
		// are pgconn's unit; each address a name resolves to gets them.
		fmt.Sprintf("connect_timeout=%d", int(connectTimeout/time.Second)),
	}, " ")
}

// configOf is how the driver connects for req: the server, the role and the
// password, and, on every attempt it would make, the TLS the settings ask for.
//
// **Every attempt, because the driver makes more than one.** A mode that falls
// back to the clear, and a host that lists several servers, each give it a list
// (Fallbacks) beside the configuration it tries first, and one of them left as
// the driver built it is a connection the settings did not describe: under
// verify-full, one that checks this machine's CAs in place of the one named.
func configOf(req plugin.Request) (*pgx.ConnConfig, *view.Error) {
	if verr := checkTransport(req); verr != nil {
		return nil, verr
	}
	cfg, err := pgx.ParseConfig(dsn(req))
	if err != nil {
		return nil, classify(err, req)
	}
	cfg.Password = req.String("password")
	if verr := secured(req, cfg.Host, &cfg.TLSConfig); verr != nil {
		return nil, verr
	}
	for _, fallback := range cfg.Fallbacks {
		if verr := secured(req, fallback.Host, &fallback.TLSConfig); verr != nil {
			return nil, verr
		}
	}
	return cfg, nil
}

// secured puts the Service's plan for host in place of the TLS configuration the
// driver built for an attempt at it.
//
// An attempt the driver makes in the clear stays one: the only one it makes of
// disable, the second under prefer, and any at a socket on this machine, where
// neither it nor libpq speaks TLS whatever the mode. What the driver knows of
// the attempt and the plan does not is kept: the name the handshake asks for
// when tls-server-name gives none, which is the host's and is what verify-full
// checks the certificate for, and the protocol a direct TLS connection names.
func secured(req plugin.Request, host string, config **tls.Config) *view.Error {
	if *config == nil {
		return nil
	}
	t := transportOf(req)
	plan, verr := service.TLS(t.asked(req).With(map[string]any{"host": host}))
	if verr != nil {
		return t.reworded(req, verr)
	}
	built := *config
	*config = plan.Config
	plan.Config.NextProtos = built.NextProtos
	if plan.Config.ServerName == "" {
		plan.Config.ServerName = built.ServerName
	}
	return nil
}

// connect opens a connection, mapping any failure through classify.
func connect(ctx context.Context, req plugin.Request) (*pgx.Conn, *view.Error) {
	cfg, verr := configOf(req)
	if verr != nil {
		return nil, verr
	}
	conn, err := open(ctx, cfg)
	if err != nil {
		return nil, classify(err, req)
	}
	return conn, nil
}

// passwordFrom is where the call reads its password, which with a profile is not where it does
// without one.
func passwordFrom(req plugin.Request) string {
	return "the password is read from " + plugin.CredentialSources(req, "pg.status", "password")
}

// classify turns a driver error into something an operator can act on.
//
// This is the capability the design brief singles out — "Error with hints for
// the classic connection failures" — and it is why pg is the plugin that
// proves the contract: every one of these is a sentence somebody has stared
// at without knowing what to do next.
//
// What the server said is read first, by its SQLSTATE; then the connection's
// own failures, which are the Service's to word (refusedConnection); then what
// only this protocol has: an alert about the client's certificate, and a server
// that has no TLS to offer.
func classify(err error, req plugin.Request) *view.Error {
	// **An error that is already a view.Error has already been classified,
	// and classifying it twice loses it.** Every capability here runs its
	// work inside a closure — withConn, and readOnly inside that — and a
	// closure can only report a refusal by returning an error, so a
	// handler's own view.Error arrives back at exactly the same place a
	// driver failure does. Falling through the switches below, it matched
	// nothing and came out as `pg.conn.failed: could not connect to
	// 127.0.0.1:55432: the query returned more than 1.0 MiB` — a connection
	// error naming a hint about an input, for a connection that was fine.
	//
	// Found by running pg.query against a real server rather than by a test:
	// the row bound had unit tests either side of this function and none
	// through it, so the refusal was correct, reached, and then thrown away
	// one frame later.
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return classifyServer(pgErr, req)
	}
	var unread pgx.ScanArgError
	if errors.As(err, &unread) {
		return unreadableValue(unread, req)
	}
	if verr := refusedConnection(err, req); verr != nil {
		return verr
	}
	where := address(req)
	// pgx's own words for a server that answered the request for TLS with a no,
	// which it gives no type to. A PgError was read above, so nothing here is a
	// sentence a server chose.
	if strings.Contains(err.Error(), "server refused TLS connection") {
		return tlsUnsupported(req)
	}
	return view.Errorf("pg.conn.failed", "could not connect to %s: %v", where, err).
		WithHint(req.Surface().SettingsHint("pg.status"))
}

// unreadableValue is a value the server sent and the driver could not take, over a
// connection that works. A server that only speaks PostgreSQL's protocol may write
// a type its own way.
func unreadableValue(err pgx.ScanArgError, req plugin.Request) *view.Error {
	column := plugin.ListedName(err.FieldName)
	if err.FieldName == "" || err.FieldName == "?column?" { // the server's word for a column of no name
		column = strconv.Itoa(err.ColumnIndex + 1)
	}
	return view.Errorf("pg.value.unreadable", "%s answered, and column %s of its answer could not be read: %v",
		address(req), column, err.Err).
		WithHint("a statement for " + req.Surface().CapabilityName("pg.query") + " that casts the column to text (`::text`) " +
			"has the server write it")
}

// classifyServer reads what the server itself answered, by its SQLSTATE.
func classifyServer(pgErr *pgconn.PgError, req plugin.Request) *view.Error {
	where, sf := req.Reached(address(req)), req.Surface()
	switch pgErr.Code {
	case "28P01", "28000": // invalid_password, invalid_authorization
		// **A pg_hba.conf that takes this connection only over TLS is not
		// a password refused.** It answers 28000 as a rejected password
		// does, and read as one the reader was sent to check a password
		// nothing had checked — through a forward, whose disable is every
		// call's, on every call. By the server's own words for it, which
		// end "no encryption" in the English a server speaks unless its
		// lc_messages says otherwise; in another language it is read as
		// it always was.
		if pgErr.Code == "28000" && strings.HasSuffix(pgErr.Message, "no encryption") {
			return tlsRequired(req)
		}
		// **A server that wants a client certificate answers a connection
		// without a good one in the same code**, 28000, and read as a
		// rejected password the reader was sent to check one that nothing
		// had looked at. By the server's own words for it, as the case
		// above is.
		if pgErr.Code == "28000" && strings.Contains(pgErr.Message, "requires a valid client certificate") {
			return clientCertRequired(where, req)
		}
		if pgErr.Code == "28000" && strings.Contains(pgErr.Message, "certificate authentication failed") {
			return clientCertRole(where, req)
		}
		// Where the password comes from rather than a verb telling the
		// reader to set one: pg.status and the reads beside it answer an
		// agent too, which has no host environment to set and no password
		// argument, since the bridge drops a Local input given.
		return view.Errorf("pg.auth.failed", "%s rejected the credentials for %q", where, req.String("user")).
			WithHint(passwordFrom(req) + " — check it, and " + sf.SettingName("user") +
				": rta only ever uses the password it is given, never ~/.pgpass")
	case "3D000": // invalid_catalog_name
		// The connection's own database is refused at startup, as a FATAL.
		// An ERROR is a statement's, about a database the statement names
		// (pg_database_size('nope')), while the connection's was there: it
		// was answered "has no database named <the connected one>", and is
		// the statement's failure, whose box is the sql (statementInput).
		if pgErr.SeverityUnlocalized == "ERROR" || pgErr.Severity == "ERROR" {
			break
		}
		return view.Errorf("pg.database.missing", "%s has no database named %q", where, req.String("database")).
			WithHint(nextCall(req, "pg.database.list") + " shows what is there").WithInput("database")
	case "42501": // insufficient_privilege
		return view.Errorf("pg.denied", "%q may not do that on %s",
			req.String("user"), req.String("database")).
			WithHint("this is the database refusing, not rta")
	}
	return view.Errorf("pg.query.failed", "%s", pgErr.Message).
		WithHint("SQLSTATE " + pgErr.Code)
}

// refusedConnection is a connection that failed in the Service's words, or in
// PostgreSQL's own where the plugin knows more than it does, and nil for a
// failure the Service does not name.
func refusedConnection(err error, req plugin.Request) *view.Error {
	t := transportOf(req)
	verr := service.Refusal(t.asked(req), err)
	if verr == nil {
		return nil
	}
	if verr.Code == "pg.conn.refused" {
		return verr.WithHint(refusedHint(req))
	}
	// system says that nothing but this machine's CAs vouches for the server, so
	// a certificate trusted on first use is not read beside it (asked): offered
	// all the same, the call that trusted it met the same refusal again.
	if t.rootCert == systemStore {
		verr = verr.WithPresented(nil)
	}
	return t.reworded(req, verr)
}

// refusedHint is what to look at when nothing is listening on the port a call
// dialled.
func refusedHint(req plugin.Request) string {
	sf, host := req.Surface(), hostOf(req)
	// TLS the settings asked for over a kube: forward, which that forward
	// does not survive a first connection of: a call that connects twice,
	// as a dump does for its pre-flight and again for its child, finds the
	// forward gone for the second. Said as that, since the port the
	// general hint below blames is the forward's own.
	if req.Tunnel() == plugin.TunnelKube && transportOf(req).mode != plugin.TLSDisable {
		hint := "a kubectl port-forward carrying TLS ends at the first clean disconnect — " +
			"PostgreSQL closes, the TLS layer's trailing close_notify reaches a socket already gone, and " +
			"kubectl exits — so a call that connects twice finds it gone the second time. " +
			sf.SettingName("ca-file", "tls-server-name", "cert-file", "key-file") + " are what turn TLS on here; one " +
			"connection per call (a query, a status) does not meet it"
		// Through a kube: forward the host trusts a server's first certificate
		// as it arrives and makes the call again with it, on the same forward.
		if len(req.Trusted()) > 0 {
			hint += ", except the call that met the server's certificate for the first time, which was made again " +
				"once it was trusted: run it once more"
		}
		return hint
	}
	if !loopback(host) {
		return "is the server up, and is the port right? `" + sf.Call("net.port",
			plugin.Arg{Name: "host", Value: host, Positional: true},
			plugin.Arg{Name: "ports", Value: req.Int("port")}) + "` answers the second"
	}
	// "Is the server up?" is the wrong question about a port on this
	// machine, and it is the question the general hint asks. A
	// loopback port with nothing on it is almost always a forward
	// that exited — and the reason it exited is worth naming,
	// because it is not obvious and it is caused by the default.
	forward := "PostgreSQL TLS through `kubectl port-forward` kills the forward on the first clean disconnect, so " +
		"`tls: disable` is what survives; that hop is already inside the API server's TLS"
	// **Said after the question that is true of every first call.** The
	// same port is also what a call nobody pointed anywhere reaches —
	// localhost:5432, the defaults — and for somebody who has just
	// installed this and never opened a forward, a hint that opens with
	// one is about a terminal they do not have. So it opens with whether
	// the server runs here and which settings say where, and the forward
	// is the next likeliest thing, for those who run one. With a forward
	// the host opened, the port was its own end and nobody's terminal is
	// the one to check: the sentence about the forward then stands alone.
	if req.Tunnel() == plugin.TunnelNone {
		return "is the server up on this machine, and are " + sf.SettingName("host", "port") +
			" right? A local port with nothing on it is also a port-forward that exited — check the " +
			"terminal running it. " + forward
	}
	return "a local port with nothing on it is usually a port-forward that exited — check the terminal running it. " + forward
}

// statementInput is pg.query's refusal naming its sql input when the server
// refused the statement for what it says, which another statement in that box
// is the fix for: by the SQLSTATE classes the standard keeps for the statement
// and its data — syntax and the names in it (42: a table, a column or a
// function that is not there), data exceptions (22: a division by zero, text
// that is no number), a feature PostgreSQL does not have (0A), a subquery that
// answered more than one row (21) — and the write the READ ONLY transaction
// refused (25006). Every other failure names none: a statement cancelled, out
// of memory, or rolled back for a conflict may be exactly right, and trying
// again, or the server, is the answer there.
//
// By the code classify gave as well as by the class: 42501 is the role's
// privilege, which classify reads as pg.denied, and no box holds that.
func statementInput(verr *view.Error, err error) *view.Error {
	var pgErr *pgconn.PgError
	if verr.Code != "pg.query.failed" || !errors.As(err, &pgErr) {
		return verr
	}
	// What a file of several statements is answered with, in words about a
	// prepared statement that nobody who wrote the file prepared.
	if pgErr.Code == "42601" { // syntax_error
		verr.Hint += " — a call runs one statement, and another one behind a semicolon is a syntax error too"
	}
	switch code := pgErr.Code; {
	case strings.HasPrefix(code, "42"), strings.HasPrefix(code, "22"),
		strings.HasPrefix(code, "0A"), strings.HasPrefix(code, "21"),
		code == "3D000", // a database the statement names (classify)
		code == "25006": // read_only_sql_transaction
		return verr.WithInput("sql")
	}
	return verr
}

// tlsRequired is pg.tls.required: the server takes this connection only over
// TLS, and it was made without.
//
// **Through a forward, not the mode that would verify it.** The forward
// sets disable, and a mode given by the caller is an input the forward
// fills, so the host opens no forward at all and the call goes to the host
// config or the default names — measured through a kube: profile, "nothing
// is listening on localhost:5432". What turns TLS on over one is a CA or a
// name to check (transportOf), and a profile holds either beside its
// forward. The name is the one the certificate is for, since the forward ends
// at 127.0.0.1; without it, the refusal for a certificate for another name
// (plugin.ForwardNameRefusal) says so.
func tlsRequired(req plugin.Request) *view.Error {
	sf, server := req.Surface(), req.Reached(address(req))
	if req.Tunnel() == plugin.TunnelNone {
		return view.Errorf("pg.tls.required", "%s accepts this connection over TLS only", server).
			WithHint(sf.SettingTo("tls", plugin.TLSVerifyFull) + " connects over it, with " + sf.SettingName("ca-file") +
				" naming the CA if the server's certificate is from one of its own")
	}
	// What the hop off this machine runs inside, which is why the forward
	// turns TLS off in the first place (plugin.EndpointTLS).
	carrier := "the SSH connection it rides"
	if req.Tunnel() == plugin.TunnelKube {
		carrier = "the API server's TLS"
	}
	return view.Errorf("pg.tls.required", "%s accepts this connection over TLS only, and the forward "+
		"carries none", server).
		WithHint("a forward runs the connection in the clear, the hop off this machine inside " + carrier +
			" — " + sf.SettingName("ca-file", "tls-server-name") + " each turn TLS on over it, at verify-full, " +
			"with the name the certificate is for in " + sf.SettingName("tls-server-name"))
}

// tlsUnsupported is pg.tls.unsupported: the server was asked for TLS and has
// none to offer.
//
// The way back to a plain connection is the mode, except through a forward,
// where the mode is the host's and TLS is on because one of the settings that
// ask for it there is set (transportOf): naming the mode sent the reader to a
// setting that opens no forward at all, as tlsRequired says.
func tlsUnsupported(req plugin.Request) *view.Error {
	sf := req.Surface()
	refused := view.Errorf("pg.tls.unsupported", "%s does not offer TLS", req.Reached(address(req)))
	if req.Tunnel() == plugin.TunnelNone {
		return refused.WithHint(sf.SettingTo("tls", plugin.TLSDisable) + " if that is expected on this network")
	}
	return refused.WithHint("a forward runs the connection in the clear until one of " +
		sf.SettingName("ca-file", "tls-server-name", "cert-file", "key-file") + " asks for TLS over it: for a server " +
		"that has none, leave them out of that profile, or empty the one that comes from elsewhere in its set:")
}

// hostOf is the host the call dials, as Service.Target reads it.
func hostOf(req plugin.Request) string { return strings.TrimSpace(req.String("host")) }

// address is host and port as one address, an IPv6 literal bracketed, for
// the messages and receipts that name the server by it. Joined with a bare
// colon, as it once was, ::1 read ::1:5432, which no reader could split into
// an address and a port. Display only: the driver and the children are
// handed host and port apart.
func address(req plugin.Request) string {
	return net.JoinHostPort(hostOf(req), strconv.Itoa(req.Int("port")))
}

// loopback reports whether a host names this machine.
//
// By parse and by name: an operator writes "localhost" about as often as
// "127.0.0.1", and a resolved tunnel hands back whichever kubectl printed.
func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// readOnly runs fn inside a READ ONLY transaction.
//
// This is what lets pg.query say that it writes to no table. The alternative
// is parsing the SQL and refusing anything that looks like a write, which is
// a game nobody wins — `WITH x AS (DELETE ... RETURNING *) SELECT * FROM x`
// is a SELECT statement that deletes rows. PostgreSQL enforces this itself,
// server-side, against the parsed statement rather than against a string, and
// for the whole call: a function, a DO block or a procedure is held to it too,
// can neither commit inside the transaction nor turn it writable once it runs.
//
// **It holds the tables, and not everything a statement can do.** It runs
// COPY ... TO, which writes a file on the server or starts a program there, for
// a superuser or a role given that, so the caller's own statement is held to
// the words that begin one that reads (checkStatement). And it runs whatever
// function the role may call, where one that ends a session
// (pg_terminate_backend) or writes through another connection (dblink) writes
// to no table of this one. The first is sent to its own capability where a
// statement names it (signalCalled); past that it is nobody's to refuse but the
// role's, and pg.query says so to whoever grants it.
func readOnly(ctx context.Context, conn *pgx.Conn, fn func(pgx.Tx) error) error {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	// A call that was stopped has nothing to send it with: the transaction ends with the
	// connection (hangUp).
	defer func() {
		if ctx.Err() == nil {
			_ = tx.Rollback(ctx)
		}
	}()
	return fn(tx)
}

// rowsToTable renders a result set, whatever its shape.
// ErrTooManyRows is what a result set larger than the caller allowed comes
// back as, so the handler can say which flag fixes it.
var ErrTooManyRows = errors.New("the result set is larger than the row bound")

// ErrTooLarge is the other half: within the row bound, over the byte one.
var ErrTooLarge = errors.New("the result set is larger than the size bound")

// maxRows bounds a result set rta wrote the SQL for and therefore already
// knows the size of — a ceiling against a catalogue nobody expected to be
// this big, not a limit anybody tunes.
const maxRows = 10000

// maxBytes bounds the same result set by size, because **a row bound is not
// a size bound**: `select body from documents` at two hundred rows is two
// hundred rows of whatever a text column holds, which is arbitrary. The row
// bound alone was the whole protection here, and it counts the wrong thing.
//
// What it protects is this process's memory and the size of an answer anybody
// can use, and it leaves room under the one limit that is not this plugin's.
// The transport sets none of its own, short of the 2 GiB that a message can say
// it is, but over MCP the host refuses an answer of more than 8 MiB
// (plugin.DefaultResultLimit) while it is still being received, as
// core.result.toolarge and a hint that names no column. What it
// counts is the answer on the wire: the text of every cell and two bytes more
// for each, a tag and a length. A mebibyte of text weighs at most about three
// there, in cells of one byte, so a result this lets through is always one the
// host receives, and the refusal below, which says to select fewer columns, is
// always the one that is read. The bridge cuts what a model is shown to its
// first rows long before either, so the bytes between are cost, not content.
//
// One mebibyte because that is the ceiling this codebase already applies
// twice for the same reason — builtin/http's response body and plugins/s3's
// inline object — and the one mysql and mariadb answer to as well: the rows
// a caller's own statement returns are one concept.
const maxBytes = 1 << 20

// rowsToTable reads a result set into a table, bounded.
//
// **The bound is a parameter because forgetting it is the bug.** Every
// listing capability in this plugin declares a limit and applies it in SQL,
// and pg.query — the one capability whose SQL the *caller* writes — did not:
// `select * from users` streamed every row into a slice in the plugin, then
// through the host, then at a model's context. That is an unbounded
// allocation driven by an argument, which is a denial of service, and a bulk
// read of a table nobody consented to row by row, which is the more
// interesting half.
//
// One past the bound, so a full page and an overflowing one are told apart,
// and the overflow is **refused rather than truncated** — the same rule
// ai.ask's context bound follows, and for the same reason: a silently
// shortened answer is a different answer wearing the right shape. The caller
// gets to decide, by raising the bound or by writing a LIMIT.
func rowsToTable(rows pgx.Rows, bound int) (view.Table, error) {
	var t view.Table
	// A heading is a name too: a result's columns are the columns of a table
	// somebody else created, and the cells under them are the data, which is
	// the difference names.go draws.
	fields := rows.FieldDescriptions()
	for _, fd := range fields {
		t.Columns = append(t.Columns, view.Column{Name: plugin.ListedName(fd.Name), Kind: kindOf(fd.DataTypeOID)})
	}
	if bound <= 0 {
		bound = maxRows
	}
	var size int
	for rows.Next() {
		if len(t.Rows) == bound {
			return t, ErrTooManyRows
		}
		raw := rows.RawValues()
		row := make([]string, len(raw))
		for i, sent := range raw {
			var err error
			if row[i], err = cell(rows.TypeMap(), fields[i], sent); err != nil {
				return t, pgx.ScanArgError{ColumnIndex: i, FieldName: fields[i].Name, Err: err}
			}
			size += len(row[i])
		}
		// Checked after the row is built rather than before, so the refusal
		// happens on the row that crosses the line instead of one row early
		// on a guess about how big the next one will be.
		if size > maxBytes {
			return t, ErrTooLarge
		}
		t.Rows = append(t.Rows, row)
	}
	return t, rows.Err()
}

// kindOf maps a result column's type onto the view kind that decides its
// alignment, its order and its value, as mysql's does from the type it was
// declared with: the numbers as numbers, the three times as times. Taken
// from the type rather than from the values, so a numeric column of NULLs
// still aligns right. Every column was text before, so a count sorted as a
// word (10 before 9) and nothing carried a value. Everything else stays
// text, money and interval among them: `$1.00` and `1 day 02:03:04` are
// spelled for a person, and reading one back would be the guess a value
// exists to replace.
func kindOf(oid uint32) view.ColumnKind {
	switch oid {
	case pgtype.Int2OID, pgtype.Int4OID, pgtype.Int8OID, pgtype.NumericOID, pgtype.Float4OID, pgtype.Float8OID:
		return view.KindNumber
	case pgtype.TimestamptzOID, pgtype.TimestampOID, pgtype.DateOID:
		return view.KindTimestamp
	}
	return ""
}

// asPsql are the formats a caller's own rows are asked for in, given to the
// query before its arguments. A type it does not name comes as text, written by
// the server, which is what psql prints: no reading of a value here can lose a
// digit of it, and a type this plugin never heard of reads as well as any other.
//
// The four it names come in binary, because their text hangs on a setting of
// the server's (DateStyle, bytea_output) and cell writes them one way.
var asPsql = pgx.QueryResultFormatsByOID{
	pgtype.TimestamptzOID: pgtype.BinaryFormatCode,
	pgtype.TimestampOID:   pgtype.BinaryFormatCode,
	pgtype.DateOID:        pgtype.BinaryFormatCode,
	pgtype.ByteaOID:       pgtype.BinaryFormatCode,
}

// cell renders one value as the server sent it: text as it is, and what came in
// binary, as most of this plugin's own listings do, by its type.
func cell(types *pgtype.Map, column pgconn.FieldDescription, sent []byte) (string, error) {
	switch {
	case sent == nil:
		// NULL is not the empty string, but a table cell has nowhere to say
		// so; empty at least reads as absent rather than as a value.
		return "", nil
	case column.Format == pgtype.TextFormatCode:
		return string(sent), nil
	case column.DataTypeOID == pgtype.ByteaOID:
		return byteaCell(sent), nil
	}
	known, ok := types.TypeForOID(column.DataTypeOID)
	if !ok {
		return string(sent), nil
	}
	v, err := known.Codec.DecodeValue(types, column.DataTypeOID, column.Format, sent)
	if err != nil {
		return "", err
	}
	return decodedCell(v, column.DataTypeOID), nil
}

// byteaShown is how much of a bytea a cell writes out: a digest or a key whole,
// and of a file what tells which kind it is.
const byteaShown = 64

// byteaCell writes bytes as psql does, and says how many there are where it
// stops short of them. As they are, they are no text: a terminal acts on them,
// and an answer in JSON replaces the ones it cannot hold.
func byteaCell(b []byte) string {
	if len(b) <= byteaShown {
		return `\x` + hex.EncodeToString(b)
	}
	return `\x` + hex.EncodeToString(b[:byteaShown]) + "… (" + format.CountOf(len(b), "byte") + ")"
}

// decodedCell renders a value the driver decoded, a time as its column's type
// holds it (timeCell).
//
// fmt.Sprint alone is wrong here and the failure is loud: pgx decodes
// `numeric` into a pgtype.Numeric struct, so `select total from orders`
// printed `{5 3 false finite true}` — the struct's fields — in the first
// version of this. Every pgtype scalar implements driver.Valuer and knows how
// to render itself, so ask it before falling back.
func decodedCell(v any, oid uint32) string {
	if valuer, ok := v.(driver.Valuer); ok {
		if dv, err := valuer.Value(); err == nil && dv != nil {
			if b, ok := dv.([]byte); ok {
				return string(b)
			}
			return fmt.Sprint(dv)
		}
	}
	if t, ok := v.(time.Time); ok {
		return timeCell(t, oid)
	}
	return fmt.Sprint(v)
}

// timeCell writes a time as its column's type holds it. A timestamptz is an
// instant, written in RFC 3339 with the offset pgx read it in. A timestamp
// and a date carry no zone, and pgx hands both back in UTC, so RFC 3339 wrote
// them with a Z the database never gave: 2026-10-31T14:02:05Z for a
// timestamp, 2026-10-31T00:00:00Z for a date. They are written as psql writes
// them, which rta values with no zone. Each keeps the fraction of a second the
// database holds, which RFC 3339 without one cut off.
//
// An offset is written in hours and minutes, and before standard time a zone's
// had seconds as well: Paris was 9 minutes and 21 seconds ahead until 1911. Cut
// to the minute, the cell named another instant, so one of those is in UTC.
//
// A year before the first is written as psql does. Go counts from a year 0,
// which is 1 BC, so 44 BC read -0043.
func timeCell(t time.Time, oid uint32) string {
	layout := time.RFC3339Nano
	switch oid {
	case pgtype.TimestampOID:
		layout = "2006-01-02 15:04:05.999999"
	case pgtype.DateOID:
		layout = "2006-01-02"
	}
	if _, offset := t.Zone(); offset%60 != 0 {
		t = t.UTC()
	}
	if t.Year() > 0 {
		return t.Format(layout)
	}
	return fmt.Sprintf("%04d", 1-t.Year()) + t.Format(strings.TrimPrefix(layout, "2006")) + " BC"
}
