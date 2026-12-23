package family

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// mysqlDialect is MySQL's answer to each question the shared code cannot
// answer once for both forks (dialect); dialect_mariadb.go holds MariaDB's.
type mysqlDialect struct{}

func (mysqlDialect) versionString(raw string) string { return raw }

// MySQL renamed the replication statements in two steps, and removed the old
// spelling in 8.4: SHOW REPLICA STATUS and SHOW REPLICAS arrived in 8.0.22,
// SHOW BINARY LOG STATUS in 8.2.0. Each list is the spelling this version
// answers to first and the other after it — a server that does not know the
// first is told so with a syntax error, and firstSupported moves on only for
// that.
func (mysqlDialect) replicaStatusStatements(v serverVersion) []string {
	if v.atLeast(8, 0, 22) {
		return []string{"SHOW REPLICA STATUS", "SHOW SLAVE STATUS"}
	}
	return []string{"SHOW SLAVE STATUS", "SHOW REPLICA STATUS"}
}

func (mysqlDialect) binlogStatusStatements(v serverVersion) []string {
	if v.atLeast(8, 2, 0) {
		return []string{"SHOW BINARY LOG STATUS", "SHOW MASTER STATUS"}
	}
	return []string{"SHOW MASTER STATUS", "SHOW BINARY LOG STATUS"}
}

func (mysqlDialect) replicaHostsStatements(v serverVersion) []string {
	if v.atLeast(8, 0, 22) {
		return []string{"SHOW REPLICAS", "SHOW SLAVE HOSTS"}
	}
	return []string{"SHOW SLAVE HOSTS", "SHOW REPLICAS"}
}

// variablesStatement filters on the server so that a name this version does
// not have — super_read_only before 5.7, gtid_mode before 5.6 — is simply
// absent from the answer rather than an error that costs the others.
func (mysqlDialect) variablesStatement() string {
	return `SHOW GLOBAL VARIABLES WHERE Variable_name IN ` +
		`('server_id','server_uuid','read_only','super_read_only','log_bin','gtid_mode','gtid_executed')`
}

// privilegeFor names what the server wants for each statement. SHOW REPLICA
// STATUS and the binary log status take REPLICATION CLIENT; the connected
// replicas are a different, older privilege, REPLICATION SLAVE, which is the
// one a replica's own account holds — so an account that may monitor and not
// see its replicas is common and is what this names.
func (mysqlDialect) privilegeFor(s section, _ serverVersion) string {
	switch s {
	case sectionHosts:
		return "REPLICATION SLAVE"
	case sectionCluster:
		return "SELECT"
	}
	return "REPLICATION CLIENT"
}

func (mysqlDialect) privilegeNote(section) string { return "" }

// grantScope is what a grant is made ON. The replication privileges are
// global; the group's tables are read with a SELECT on the schema they are in.
func (mysqlDialect) grantScope(s section) string {
	if s == sectionCluster {
		return "performance_schema.*"
	}
	return "*.*"
}

func (mysqlDialect) vendorPairs(vars map[string]string) []view.Pair {
	var pairs []view.Pair
	if u := vars["server_uuid"]; u != "" {
		pairs = append(pairs, view.Pair{Key: "server uuid", Value: u})
	}
	if m := vars["gtid_mode"]; m != "" {
		pairs = append(pairs, view.Pair{Key: "gtid mode", Value: strings.ToLower(m)})
	}
	if g := vars["gtid_executed"]; g != "" {
		pairs = append(pairs, view.Pair{Key: "gtid executed", Value: clip(g)})
	}
	return pairs
}

// gtidOf reads what a replica has received and what it has applied, and
// subtracts one from the other. The server could do the subtraction
// (GTID_SUBTRACT), but a statement per channel is a round trip for what two
// strings already hold, and a function of two strings is one a test can feed
// the sets a replica really reported.
func (mysqlDialect) gtidOf(row map[string]string) gtidState {
	received := strings.Join(strings.Fields(row["retrieved_gtid_set"]), "")
	applied := strings.Join(strings.Fields(row["executed_gtid_set"]), "")
	g := gtidState{received: received, applied: applied}
	if received == "" && applied == "" {
		return g
	}
	g.mode = "by file position"
	if row["auto_position"] == "1" {
		g.mode = "auto-position"
	}
	got, ok1 := parseGTIDSet(received)
	have, ok2 := parseGTIDSet(applied)
	if !ok1 || !ok2 {
		g.pending = "?"
		return g
	}
	missing := got.subtract(have)
	if n := missing.count(); n > 0 {
		g.pending = strconv.FormatInt(n, 10) + " (" + clip(missing.String()) + ")"
	} else {
		g.pending = "0"
	}
	return g
}

// tlsArgs maps the plugin's tls modes onto mysqldump/mysql's --ssl-mode, by
// *meaning*: verify-full checks that the server is who it claims
// (VERIFY_IDENTITY), verify-ca its chain alone (VERIFY_CA), require encrypts
// without verifying (REQUIRED), and prefer is the client's default and passes
// no mode.
//
// ca-file goes with the two that verify as --ssl-ca, the CA the child verifies
// against, so the dump verifies the server the pre-flight connection did, and
// the client pair with every mode that has TLS: an account that asks for a
// certificate asks the child for it too.
func (mysqlDialect) tlsArgs(plan *plugin.TLSPlan) []string {
	var args []string
	switch plan.Mode {
	case plugin.TLSDisable:
		return []string{"--ssl-mode=DISABLED"}
	case plugin.TLSRequire:
		args = append(args, "--ssl-mode=REQUIRED")
	case plugin.TLSVerifyCA:
		args = append(args, "--ssl-mode=VERIFY_CA")
	case plugin.TLSVerifyFull:
		args = append(args, "--ssl-mode=VERIFY_IDENTITY")
	}
	return append(args, tlsFiles(plan)...)
}

// sourceNote adds nothing on MySQL, whose dump has never read the group's
// state; dialect_mariadb.go says why MariaDB's reads Galera's.
func (mysqlDialect) sourceNote(context.Context, *sql.DB, plugin.Surface) string { return "" }

// noCA answers MySQL's client refusing verify-full for want of a CA, which
// MariaDB's never does (classifyDump reads both). verify-full is
// VERIFY_IDENTITY to the child, and the MySQL client, unlike the driver, never
// reads the machine's own trust store, nor a certificate the operator trusted
// on first use: with no --ssl-ca it will not connect at all. The pre-flight
// connection verified against one of those and passed — a certificate nothing
// here trusts is refused there — so this is a server this machine already
// vouches for, and the CA that does so is what the child needs named.
func noCA(sf plugin.Surface, line string) *view.Error {
	return view.Errorf(engine.NS+".tls.ca.required", "%s", line).
		WithHint("the MySQL client verifies only against a CA it is given, never this machine's own store or a " +
			"certificate trusted on first use — " + sf.SettingName("ca-file") + " names one: the CA that issued " +
			"the server's certificate, the certificate itself when it is self-signed, or the machine's CA bundle")
}
