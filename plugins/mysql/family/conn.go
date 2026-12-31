package family

import (
	"context"
	"database/sql"
	"errors"
	stdnet "net"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// service is the connection to a server of this engine: its settings, where a
// call goes, how the server's certificate is checked and the words for a
// connection that failed are the SDK's, under the engine's own namespace and
// name. What is left here is the family's: the account and the database, and what
// the server answers once reached (classify).
//
// It offers a client certificate because both servers authenticate an account
// by one (CREATE USER ... REQUIRE X509, or its issuer and subject), and the
// clients a dump and a restore run take the pair as the driver does.
func (e Engine) service() plugin.Service {
	return plugin.Service{
		Namespace:  e.NS,
		Product:    e.Product,
		Reach:      plugin.EndpointHost,
		Default:    "localhost",
		Port:       3306,
		Switch:     plugin.TLSModes,
		ClientCert: true,
	}
}

// connFields are the inputs every capability here shares: the service's
// settings, and the account and database that are this protocol's own.
//
// Every one is Local, and that is the security property rather than a detail.
// Together they name which server this call reaches and as whom, and an MCP
// caller may not choose that: an input a plugin declares is published in the
// tool schema and accepted from a caller, and caller values resolve last —
// above config, above the host's own environment — so an agent that could set
// `host` would point rta at a database of its own and have the host supply
// $RTA_MYSQL_PASSWORD beside it. Local closes that without changing anything
// for the two callers who should choose: config still fills these, and a
// person at a terminal still passes them as ordinary flags.
//
// password differs only in also declaring EnvFallback, and the distinction is
// the point: EnvFallback is for values that genuinely are credentials. A field
// that merely chooses a destination must come from an explicit caller or from
// config, never from an ambient variable the MCP server happened to inherit.
func connFields() []plugin.Field {
	fields := engine.service().Fields()
	for i := range fields {
		switch fields[i].Name {
		case "port":
			fields[i].Short = "P"
		case "tls":
			// The modes had the driver's names once, and a setting that still
			// holds one is refused by the host before anything here runs, with
			// the modes there are and the page this is printed on.
			fields[i].Help += ". Of the old values, write disable for false, prefer for preferred, " +
				"require for skip-verify, verify-full for true"
		case "cert-file":
			fields[i].Help += "; an account created REQUIRE X509 asks for it"
		}
	}
	return append(fields,
		plugin.Field{Name: "user", Short: "u", Type: plugin.String, Default: "root", Config: "user",
			Local: true, Help: "user to connect as"},
		// Empty by default rather than a guessed name. MySQL will connect with
		// no default database selected, and every capability here that needs
		// one qualifies its own tables — so the zero-config case reaches a
		// server and can still describe it, instead of failing on a database
		// name this plugin invented.
		plugin.Field{Name: "database", Short: "D", Type: plugin.String, Default: "", Config: "database",
			Local: true, Help: "database to select (optional — the server is reachable without one)"},
		plugin.Field{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true,
			Help: "password for the user"})
}

// connectTimeout bounds a connection's coming up, the handshake and the login
// with it: the pre-flight's ping here, and the restore child's
// --connect-timeout, in the seconds the client counts in.
const connectTimeout = 10 * time.Second

// driverConfig is go-sql-driver's configuration for the resolved inputs.
//
// Handed to the driver as a mysql.Config, through mysql.NewConnector, and
// never as a DSN string. The string was built through this same Config's
// FormatDSN, which escaped what hand assembly got wrong — a password
// containing '@' or '/' made a different DSN, and an authentication error
// that named nothing — but a CA has no spelling in a DSN at all: the driver
// takes one there only by the name of a tls.Config registered with
// RegisterTLSConfig, a registry global to the process. Passed as the Config's
// own TLS, it belongs to this call alone.
func driverConfig(req plugin.Request) (*mysql.Config, *view.Error) {
	plan, verr := transport(req)
	if verr != nil {
		return nil, verr
	}
	c := mysql.NewConfig()
	c.Net = "tcp"
	c.Addr = address(req)
	c.User = req.String("user")
	c.Passwd = req.String("password")
	c.DBName = req.String("database")
	// The plan's own, nil for a connection in the clear, and never a word in
	// TLSConfig: the driver has modes of its own there, and reads one it does
	// not know as a name in its registry. The driver takes the name to verify
	// from the address when the plan gives none.
	c.TLS = plan.Config
	// A server that offers no TLS is one the driver hangs up on, unless this
	// says to go on in the clear. That is what prefer means, and no other mode
	// does.
	c.AllowFallbackToPlaintext = plan.Mode == plugin.TLSPrefer
	// Times come back as the server writes them, for no time.Time holds them all:
	// a zero date came out as the first day of year 1, and one whose month is zero
	// as a day of the year before.
	c.ParseTime = false
	// Without this the driver reports a lost connection as a bare
	// "invalid connection" with nothing to classify. Named errors are what
	// classify below turns into something an operator can act on.
	c.CheckConnLiveness = true
	return c, nil
}

// address is host and port as one address to dial, an IPv6 literal
// bracketed. Joined with a colon, as it once was, ::1 became ::1:3306, which
// the driver took for a name to look up, and the refusal said there was no
// address for ::1 — a message that sent the reader to DNS for an address.
//
// For a call transport let through, since it repeats what host holds: a URL
// written there has a password in it.
func address(req plugin.Request) string {
	return stdnet.JoinHostPort(hostName(req), strconv.Itoa(req.Int("port")))
}

// hostName is the host a call reaches, as the service reads the setting.
func hostName(req plugin.Request) string { return strings.TrimSpace(req.String("host")) }

// connect opens a pool and proves it works before handing it back.
//
// sql.OpenDB never dials — it returns a lazy pool — so without the ping
// here, every capability would discover an unreachable server at its own
// first query and each would have to classify the same failure separately.
func connect(ctx context.Context, req plugin.Request) (*sql.DB, *view.Error) {
	cfg, verr := driverConfig(req)
	if verr != nil {
		return nil, verr
	}
	return open(ctx, req, cfg)
}

// open is connect for a configuration already built, for a caller that has
// something to add to it before it dials: a record of the certificate the
// connection verified, for one (connectPinned).
func open(ctx context.Context, req plugin.Request, cfg *mysql.Config) (*sql.DB, *view.Error) {
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, view.Errorf(engine.NS+".conn.invalid", "%v", err).
			WithHint(req.Surface().SettingsHint(engine.NS + ".overview"))
	}
	db := sql.OpenDB(connector)
	// One connection, because a capability here runs one query and exits. A
	// pool that outlives the call would hold a socket open against somebody
	// else's server for nothing.
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, classify(err, req)
	}
	return db, nil
}

// passwordFrom is where the call reads its password, which with a profile is not where it does
// without one, and what is checked beside it.
func passwordFrom(req plugin.Request) string {
	return "the password is read from " + plugin.CredentialSources(req, engine.NS+".overview", "password") +
		" — check it, and " + req.Surface().SettingName("user")
}

// classify turns a driver error into something an operator can act on.
//
// Every branch here is a sentence somebody has stared at without knowing what
// to do next. The MySQL error numbers are the stable part of the protocol —
// the text beside them is localized and version-dependent, so switching on the
// number is the only version of this that keeps working.
//
// What the server and the driver say in their own terms is read first, and a
// connection that failed is worded by the service (Refusal).
func classify(err error, req plugin.Request) *view.Error {
	// An error that is already a view.Error has been classified by whatever
	// raised it, and re-wrapping would bury a specific answer under a generic
	// one.
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}

	where := address(req)

	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) {
		switch myErr.Number {
		case 1045: // ER_ACCESS_DENIED_ERROR
			// Where the password comes from rather than a verb telling the
			// reader to set one: the reads here answer an agent too, which
			// has no host environment to set and no password argument, since
			// the bridge drops a Local input given.
			return view.Errorf(engine.NS+".auth.failed", "%s rejected user %q", req.Reached(where), req.String("user")).
				WithHint(passwordFrom(req))
		case 1044: // ER_DBACCESS_DENIED_ERROR
			return view.Errorf(engine.NS+".database.denied", "%q may not use database %q",
				req.String("user"), req.String("database")).
				WithHint("the credentials are valid but not granted on this database — check SHOW GRANTS")
		case 1049: // ER_BAD_DB_ERROR
			return view.Errorf(engine.NS+".database.notfound", "%s has no database %q", req.Reached(where), req.String("database")).
				WithHint(nextCall(req, engine.NS+".database.list") + " shows what is there").WithInput("database")
		case 1046: // ER_NO_DB_ERROR
			return noDatabase("no database is selected for this statement", req,
				"name the table as database.table in the statement")
		case 1792: // ER_CANT_EXECUTE_IN_READ_ONLY_TRANSACTION
			// Said as the design it is. This is the one refusal an agent is
			// sure to meet, because it will try a write, and the generic
			// answer below sent it to the operator to change a setting.
			return view.Errorf(engine.NS+".query.readonly", "%s", myErr.Message).
				WithHint("every statement here runs in a READ ONLY transaction, so the server refuses " +
					"one that writes — by design, whatever the account may do")
		case 1146: // ER_NO_SUCH_TABLE
			return view.Errorf(engine.NS+".table.notfound", "%s", myErr.Message).
				WithHint(nextCall(req, engine.NS+".table.list") + " shows what is there")
		case 1142, 1143: // ER_TABLEACCESS_DENIED_ERROR, ER_COLUMNACCESS_DENIED_ERROR
			return view.Errorf(engine.NS+".denied", "%s", myErr.Message).
				WithHint("the credentials are valid but not authorized for this — check SHOW GRANTS")
		case 1130: // ER_HOST_NOT_PRIVILEGED
			return view.Errorf(engine.NS+".host.denied", "%s will not accept connections from this machine", req.Reached(where)).
				WithHint(engine.Product + " authorizes on user@host — the grant has to name where you are connecting from")
		case 1290: // ER_OPTION_PREVENTS_STATEMENT
			// Any server option refuses a statement with this number, and the
			// message, in the server's language, names which: read_only is one,
			// and inside the READ ONLY transaction a write meets 1792 first, so
			// here it is as often secure_file_priv refusing a file a statement
			// reads or writes. The hint said read_only whatever it was.
			return view.Errorf(engine.NS+".readonly", "%s", myErr.Message).
				WithHint("a server option prevents this statement, and the message names it: read_only on a replica, " +
					"or secure_file_priv for a file the statement reads or writes")
		case 3159: // ER_SECURE_TRANSPORT_REQUIRED
			// The server refusing a connection without TLS, which is not a
			// query that failed: nothing was queried, and the answer is a
			// setting, not the page of every input. disable is what a tunnel
			// forces, so this is where a server started with
			// require_secure_transport meets one (tlsThroughForward).
			if req.Tunnel() != plugin.TunnelNone {
				return tlsThroughForward(req)
			}
			return view.Errorf(engine.NS+".tls.required", "%s accepts connections over TLS only", req.Reached(where)).
				WithHint(req.Surface().SettingTo("tls", plugin.TLSVerifyFull) + " connects over it, with " +
					req.Surface().SettingName("ca-file") + " naming the CA if the server's certificate is from one of its own")
		}
		return view.Errorf(engine.NS+".query.failed", "%d: %s", myErr.Number, myErr.Message).
			WithHint(req.Surface().SettingsHint(engine.NS + ".overview"))
	}

	// Any mode but prefer against a server that offers no TLS. The driver's
	// own sentence for it came out as "could not reach", which the server
	// was not: it answered, without the TLS that was asked for.
	if errors.Is(err, mysql.ErrNoTLS) {
		refused := view.Errorf(engine.NS+".tls.unsupported", "%s does not offer TLS", req.Reached(where))
		if req.Tunnel() != plugin.TunnelNone {
			return refused.WithHint("a forward turns TLS off, and " +
				req.Surface().SettingName("ca-file", "tls-server-name", "cert-file", "key-file") + " each turn it " +
				"back on: for a server that has none, give them empty in that profile's set:")
		}
		return refused.WithHint(req.Surface().SettingTo("tls", plugin.TLSDisable) + " if that is expected on this network")
	}

	if verr := engine.service().Refusal(req, err); verr != nil {
		return verr
	}
	return view.Errorf(engine.NS+".conn.failed", "could not reach %s: %v", where, err).
		WithHint(req.Surface().SettingsHint(engine.NS + ".overview"))
}

// tlsThroughForward is mysql.tls.required for a server reached through
// the forward a kube: or ssh: profile opened.
//
// **Not tls verify-full, the way on for a direct connection.** The forward
// turns tls off, and tls given by the caller is an input the forward fills, so
// the host opens no forward at all and the call goes to the host config or the
// default names. Measured through a kube: profile: the call the hint handed
// over was "nothing is listening on localhost:3306". What turns TLS on over a
// forward is a CA or a name to check, which a profile holds beside it, and the
// name is the one the certificate is for, since the forward ends at 127.0.0.1;
// without it, the refusal for a certificate for another name
// (plugin.ForwardNameRefusal) says so.
func tlsThroughForward(req plugin.Request) *view.Error {
	// What the hop off this machine runs inside, which is why the forward
	// turns TLS off in the first place (plugin.EndpointTLS).
	carrier := "the SSH connection it rides"
	if req.Tunnel() == plugin.TunnelKube {
		carrier = "the API server's TLS"
	}
	return view.Errorf(engine.NS+".tls.required", "%s accepts connections over TLS only, and the forward "+
		"carries none", req.Reached(address(req))).
		WithHint("a forward runs the connection in the clear, the hop off this machine inside " + carrier +
			" — " + req.Surface().SettingName("ca-file", "tls-server-name") + " each turn TLS on over it, with " +
			"the name the certificate is for in " + req.Surface().SettingName("tls-server-name"))
}

// reachHint asks what the service's own refusal of a port nothing listens on
// does, for the client a dump or a restore runs, whose words the service is not
// asked about (unreached).
func reachHint(sf plugin.Surface) string {
	return "is the server up, and are " + sf.SettingName("host", "port") + " right? " + engine.Product + " listens on 3306 by default"
}
