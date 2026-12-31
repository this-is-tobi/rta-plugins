package family

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The other half of the dump — the file back into a database.
//
// **It refuses MCP for the dump's reason run in reverse**, and it is
// Destructive besides: whatever the file says is written into a live
// database, and the dump client's default output drops and recreates every table
// it carries on the way in (--add-drop-table is part of --opt). The --yes
// gate is what a person should type through before that happens.
//
// **The guarantee is honest and weaker than pg's, because the server's is.**
// psql can replay a plain dump inside one transaction; neither fork can — DDL
// commits implicitly, so there is no transaction to roll a failed restore
// back with. What remains is stop-at-first-error, and the load-bearing
// choice here is an *absence*: --force is never passed, because it is the
// flag that counts errors quietly to the end and calls the survivor a
// restore. The receipt says what a failure would have meant.
//
// **A non-empty target is refused**, the dump's O_EXCL pointing the other
// way — and with no --clean to offer: whether this dump drops objects first
// was decided when the dump client wrote it, exactly like a plain pg dump, so the
// path through is a fresh database and the refusal says how to make one.
// rta does not create it: a typo'd name becoming a new database is worse
// than this refusal.

func restoreCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:        engine.NS + ".restore",
		HumanOnly: true,
		Summary:   "Restore a " + engine.NS + ".dump file into a database, for a person at a terminal",
		Keywords:  []string{"import", "recover", "load", "source"},
		// Destructive, because that is what it is: the dump's SQL drops and
		// recreates the tables it carries. The class buys the --yes gate.
		Safety:     plugin.Destructive,
		Idempotent: false,
		Description: "The other half of " + engine.NS + ".dump — the file back into a database. **Refuses MCP " +
			"outright** for the dump's reason run in reverse: the dump refuses because everything " +
			"would leave, and a restore is everything arriving, written into a live database — " +
			"with " + engine.dumpTools[0] + "'s own DROP TABLE statements running first. Neither direction has a " +
			"blast radius a grant could name, so both belong to the person at the keyboard.\n\n" +
			"**A database already holding tables is refused.** Whether a dump drops objects " +
			"first was decided when " + engine.dumpTools[0] + " wrote it, so there is no `clean` to offer — restore " +
			"into a fresh database, which stays one CREATE DATABASE away. rta does not create it: " +
			"a typo'd name becoming a new database is worse than the refusal. A read-only server " +
			"— a replica, usually — is refused before anything runs; restore on the primary, " +
			"which is the only path that keeps the two the same database.\n\n" +
			"Stops at the first error, which is the strongest guarantee " + engine.Product + " allows: DDL commits " +
			"implicitly, so a failed restore cannot roll back and the receipt says so. `" + engine.restoreTools[0] + " --force` " +
			"— the client's flag that counts errors quietly and calls the survivor a restore — is never " +
			"passed. LOAD DATA LOCAL is disabled, so a dump file cannot direct the client to " +
			"read this machine's own files into the server.\n\n" +
			"Stopped, it sends nothing more of the file, and the statement the server was at runs to its " +
			"end: `" + engine.NS + ".activity` lists it and `" + engine.NS + ".session.cancel` stops it.",
		Run: runRestore,
	},
		plugin.Field{Name: "file", Type: plugin.Path, Local: true, Positional: true,
			Required: true,
			Help:     "the dump to restore — what " + engine.NS + ".dump wrote"})
}

func runRestore(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := humanOnly(req, engine.NS+".restore",
		"a restore writes a file's whole contents into a live database, dropping tables on "+
			"the way in — a blast radius no grant could name, in the direction that overwrites. "+
			"The dump this file came from was made by a person at a terminal, and it goes back "+
			"the same way"); verr != nil {
		return nil, verr
	}

	database := req.String("database")
	if database == "" {
		return nil, view.Errorf(engine.NS+".restore.nodatabase", "say which database to restore into").
			WithHint(req.Surface().SettingTo("database", plugin.Placeholder("name")) + " — " +
				nextCall(req, engine.NS+".database.list") + " shows what is there, and " +
				"CREATE DATABASE makes a fresh one").WithInput("database")
	}
	path, err := plugin.AbsPath(strings.TrimSpace(req.String("file")))
	if err != nil {
		return nil, view.Errorf(engine.NS+".restore.path", "resolving the dump path: %v", err).WithInput("file")
	}
	if verr := checkDumpFile(req.Surface(), path); verr != nil {
		return nil, verr
	}
	// The dump's reason: the dry run connects to nothing, and refuses the CA
	// the real run would.
	plan, verr := transport(req)
	if verr != nil {
		return nil, verr
	}
	if verr := checkClientTLS(req); verr != nil {
		return nil, verr
	}
	tool, err := lookupTool(engine.restoreTools)
	if err != nil {
		return nil, view.Errorf(engine.NS+".restore.missing", "no %s on $PATH",
			strings.Join(engine.restoreTools, " or ")).
			WithHint("rta does not reimplement it, for " + engine.NS + ".dump's reason run in reverse. " +
				"Install " + engine.clientInstall)
	}

	args := spokenTo(ctx, tool, plan, restoreArgs(req, plan))
	pinning := pins(ctx, tool, plan)
	if req.DryRun {
		if pinning {
			args = pinned(args, pinPending)
		}
		return view.Text{Body: fmt.Sprintf("would run %s %s\nfeeding it %s, restoring into %s on %s",
			filepath.Base(tool), withoutCallsCA(req, strings.Join(args, " ")), path, database, req.Reached(address(req)))}, nil
	}

	// Ask the server what it is before writing into it — the dump's
	// describeSource discipline, with the two questions only a restore has to
	// ask: a read-only server cannot be written, and a database already
	// holding tables is refused.
	pin, verr := checkTarget(ctx, req, database)
	if verr != nil {
		return nil, verr
	}
	if pinning {
		args = pinned(args, pin)
	}

	started := time.Now()
	if verr := runRestoreTool(ctx, tool, args, req, path); verr != nil {
		return nil, verr
	}

	return restoreReceipt(req, path, database, time.Since(started)), nil
}

func restoreReceipt(req plugin.Request, path, database string, took time.Duration) view.KeyValue {
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "restored", Value: path},
		{Key: "into", Value: database + " on " + req.Reached(address(req)), Status: view.GradePlain},
		{Key: "took", Value: took.Round(time.Millisecond).String()},
		// pg's restore can promise a rollback; this one cannot, and saying so
		// here is what keeps the difference from being discovered during an
		// incident.
		{Key: "guarantee", Value: "stopped at the first error — " + engine.Product + " DDL commits implicitly, " +
			"so a failure leaves a partial restore, and a fresh database is the clean way back"},
	}}
}

// checkDumpFile refuses the two files that would waste a destructive call:
// one that is not there, and one that is empty — an empty file restores as
// nothing and reports success, and only rta can say "the dump did not
// finish"; the server just sees no statements.
func checkDumpFile(sf plugin.Surface, path string) *view.Error {
	info, err := os.Stat(path)
	if err != nil && plugin.PathInput("file", err) == "" {
		// Only a path that leads nowhere is no dump. One this account cannot
		// look at, behind a directory it may not enter, was said not to be
		// there, about a file that may well be; it names no input, since the
		// path can be right.
		return view.Errorf(engine.NS+".restore.unreadable", "cannot look at %s: %v", path, err).
			WithHint("the dump may be there: check that this account can read it and enter every directory above it")
	}
	if err != nil {
		return view.Errorf(engine.NS+".restore.nofile", "no dump at %s", path).
			WithHint("`" + sf.Call(engine.NS+".dump", plugin.Arg{Name: "out", Value: plugin.Placeholder("path")}) + "` writes one; this restores what that wrote").
			WithInput(plugin.PathInput("file", err))
	}
	if info.IsDir() {
		return view.Errorf(engine.NS+".restore.notafile", "%s is a directory", path).
			WithHint("a " + engine.NS + ".dump file is a single SQL file").WithInput("file")
	}
	if info.Size() == 0 {
		return view.Errorf(engine.NS+".restore.empty", "%s is empty", path).
			WithHint("an empty file restores as nothing and reports success — if this was a " +
				"dump, it did not finish").WithInput("file")
	}
	return nil
}

// restoreArgs builds the restore client's argv — never a shell string, never
// the password (childEnv's MYSQL_PWD), option files ignored for the dump's
// ambient-credential reason.
func restoreArgs(req plugin.Request, plan *plugin.TLSPlan) []string {
	args := []string{
		"--no-defaults",
		"--host=" + hostName(req),
		"--port=" + strconv.Itoa(req.Int("port")),
		// dumpArgs' reason, with more at stake: the Unix socket localhost
		// can otherwise mean is a server checkTarget never asked, and this
		// direction writes into it.
		"--protocol=TCP",
		"--user=" + req.String("user"),
		// A dump file can contain LOAD DATA LOCAL INFILE, which directs the
		// *client* to read a file off this machine and hand it to the server.
		// The file being restored is the operator's own artifact, but closing
		// the primitive costs nothing and a hostile dump is not unthinkable.
		"--local-infile=0",
		// The bound the pre-flight connection had, given to the child in the
		// client's seconds. The pre-flight proves the server was there a
		// moment ago, and nothing about the child's own connection a moment
		// later: a server gone in between — a failover, a port-forward that
		// exited, a firewall that began dropping — left the client waiting
		// on the operating system's connect timeout, a minute or more, with
		// nothing on the terminal to say why.
		"--connect-timeout=" + strconv.Itoa(int(connectTimeout/time.Second)),
		// Non-interactive output; and note what is absent: --force, the flag
		// that would count errors quietly to the end and call the survivor a
		// restore. Without it the client stops at the first error, which is
		// the whole guarantee this direction has.
		"--batch",
	}
	args = append(args, engine.tlsArgs(plan)...)
	return append(args, req.String("database"))
}

// plainIdentifier is a name the server reads as an identifier without quotes.
var plainIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*$`)

// createDatabase is the statement that makes database, for a hint to print
// and a reader to paste. The name is the caller's, and the server reads a bare
// `my-app` as a subtraction and `orders 2024` as two words: a name that is
// not a plain identifier is quoted in backticks, one inside it doubled, which
// is how both forks quote an identifier whatever the SQL mode.
func createDatabase(database string) string {
	if !plainIdentifier.MatchString(database) {
		database = "`" + strings.ReplaceAll(database, "`", "``") + "`"
	}
	return "CREATE DATABASE " + database
}

// checkTarget asks the server what it is before anything writes into it, on
// one connection, and answers with the certificate pin.go hands the child.
func checkTarget(ctx context.Context, req plugin.Request, database string) (string, *view.Error) {
	db, pin, verr := connectPinned(ctx, req)
	if verr != nil {
		// The driver has already classified an absent database (1049), but
		// its hint points at `mysql database list` — the right next step for
		// a typo in mysql.status and the wrong one here: half the time the
		// missing database is the fresh target somebody has not created yet.
		// Same fact, restore's advice.
		if verr.Code == engine.NS+".database.notfound" {
			return "", view.Errorf(engine.NS+".restore.notarget", "%s", verr.Message).
				WithHint("rta does not create databases on its own — a typo'd name becoming a " +
					"new database is worse than this refusal. `" + createDatabase(database) +
					"` makes it, then restore again").WithInput("database")
		}
		return "", verr
	}
	defer func() { _ = db.Close() }()

	var ro int
	if err := db.QueryRowContext(ctx, "select @@read_only").Scan(&ro); err != nil {
		return "", classify(err, req)
	}
	if ro != 0 {
		return "", view.Errorf(engine.NS+".restore.readonly",
			"%s is read-only, and a read-only server cannot be written", req.Reached(address(req))).
			WithHint("usually a replica — restore on the primary, which the replica then " +
				"replays; that is the only path that keeps the two the same database")
	}

	var tables int
	if err := db.QueryRowContext(ctx, `
		select count(*) from information_schema.tables where table_schema = ?`,
		database).Scan(&tables); err != nil {
		return "", classify(err, req)
	}
	if tables > 0 {
		return "", view.Errorf(engine.NS+".restore.notempty",
			"%s already holds %s", database, format.CountOf(tables, "table")).
			WithHint("restore into a fresh database — CREATE DATABASE is one command, and " +
				"whether this dump drops objects first was decided when " + engine.dumpTools[0] + " wrote it, " +
				"so rta will not guess on its behalf").WithInput("database")
	}
	return pin, nil
}

// runRestoreTool runs the child with the dump on its stdin — the descriptor
// handed over directly, so the bytes never pass through this process — and
// its stdout discarded: the client's output is for a terminal, and this
// handler's answer is the receipt.
func runRestoreTool(ctx context.Context, tool string, args []string,
	req plugin.Request, path string) *view.Error {
	f, err := os.Open(path)
	if err != nil {
		return view.Errorf(engine.NS+".restore.unreadable", "opening %s: %v", path, err).WithInput(plugin.PathInput("file", err))
	}
	defer func() { _ = f.Close() }()

	// Killed where the call is stopped, and not interrupted: at Ctrl-C both clients have the
	// server give up the statement that runs, and go on with the file behind it. They send that
	// to wherever the address leads by then, too, where the number of the session may be
	// somebody else's (stopRunning).
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Stdin = f
	var stderr strings.Builder
	cmd.Stderr = &stderr
	cmd.Env = childEnv(req)

	if err := cmd.Run(); err != nil {
		return classifyRestore(err, stderr.String(), req)
	}
	return nil
}

// classifyRestore turns the child's exit into something an operator can act
// on — classifyDump's job, for the failures that only happen in this
// direction.
func classifyRestore(err error, stderr string, req plugin.Request) *view.Error {
	stderr = withoutCallsCA(req, stderr)
	msg := func(needles ...string) string {
		if line := lineMatching(stderr, needles...); line != "" {
			return line
		}
		if line := lastLine(stderr); line != "" {
			return line
		}
		return err.Error()
	}

	switch {
	case strings.Contains(stderr, "Unknown database"):
		return view.Errorf(engine.NS+".restore.notarget", "%s", msg("Unknown database")).
			WithHint("rta does not create databases on its own — CREATE DATABASE makes it, " +
				"then restore again").WithInput("database")
	case strings.Contains(stderr, "Access denied"):
		return view.Errorf(engine.NS+".auth.failed", "%s", msg("Access denied")).
			WithHint("set $" + plugin.LocalEnvVar(engine.NS+".restore", "password") + ", or check " + req.Surface().SettingName("user"))
	case strings.Contains(stderr, "read-only") || strings.Contains(stderr, "read only"):
		return view.Errorf(engine.NS+".restore.readonly", "%s", msg("read")).
			WithHint("the target became read-only after the pre-flight check — a promoted " +
				"replica, usually. Restore on the primary")
	case strings.Contains(stderr, "CA certificate is required"):
		return noCA(req.Surface(), msg("CA certificate is required"))
	case strings.Contains(stderr, "Fingerprint validation"):
		return pinRefusal(msg("Fingerprint validation"))
	case strings.Contains(stderr, "Can't connect"):
		return unreached(req.Surface(), msg("Can't connect"))
	case strings.Contains(stderr, "at line"):
		// The client names the statement that failed and its line in the
		// file — the one detail worth surfacing verbatim, because it is where
		// the operator's investigation starts.
		return view.Errorf(engine.NS+".restore.failed", "%s", msg("at line")).
			WithHint("the restore stopped there; everything before it is applied — " + engine.Product + " " +
				"cannot roll a restore back. A fresh database and a fresh run is the clean " +
				"way back")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return view.Errorf(engine.NS+".restore.cancelled", "the restore was interrupted").
			WithHint("everything up to the interruption is applied — a fresh database and a " +
				"fresh run is the clean way back")
	}
	return view.Errorf(engine.NS+".restore.failed", "%s", msg("ERROR")).
		WithHint("the tool reported this; rta passed it through unchanged")
}
