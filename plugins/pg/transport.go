package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Which TLS files and names a call connects with, decided once.
//
// **Two clients read these, and they must read the same ones.** The pgx
// connection every capability opens first, and the libpq children (pg_dump,
// psql, pg_restore) a dump or a restore runs afterwards, each find a client
// certificate, its key and a root certificate under ~/.postgresql when none
// is named, and each find them their own way: pgx under the home directory
// the password database gives, libpq under $HOME, and libpq checks a key's
// permissions where pgx does not and reads a revocation list where pgx has no
// way to. A pre-flight that passed on one set of files was followed by a
// child that connected with another, or was refused for a key the pre-flight
// never questioned, and a ~/.postgresql/root.crt nobody named turned
// `require` into a verifying mode on both.
//
// So nothing is found. The files a call uses are the ones its settings name,
// read by the Service for the driver (secured) and handed to every child in its
// environment (childEnv), and where no file is named the child is pointed at a
// path that does not exist, since libpq reads an empty value as "use the
// default" (the passfile's lesson, childEnv). ssl-home is the one switch that
// asks for libpq's own defaults back, and it asks by name: this resolves them
// here, once, and both clients are handed the result.
type transport struct {
	// mode is the mode the connection and every child use: the setting's,
	// except over a forward, where the host forces disable and one of the
	// settings below asks for TLS all the same.
	mode string
	// rootCert is "", systemStore, or a path.
	rootCert string
	// clientCert and clientKey are paths, or empty.
	clientCert, clientKey string
	// serverName is the name the certificate is checked for in place of the
	// host's, or "".
	serverName string
	// forwardTLS is true when TLS is on over a forward only because a setting
	// asked for it: the host's disable stands under it otherwise.
	forwardTLS bool
	// fromHome says which files ssl-home supplied, for a refusal that has to
	// name the setting that put a file there.
	fromHome struct{ root, client bool }
}

// systemStore is the word ca-file takes for this machine's own CAs: libpq's,
// which its tools are handed as it is.
//
// What it says beside naming none is that nothing else vouches for the server:
// it is a CA named, so neither the root certificate ssl-home would find nor a
// certificate trusted on first use stands in for it.
const systemStore = "system"

// transportOf resolves the TLS side of req's connection. No file is read, so
// that every line this plugin hands its reader can ask it (reachArgs).
func transportOf(req plugin.Request) transport {
	t := transport{
		mode:       req.String("tls"),
		rootCert:   resolvedPath(req.String("ca-file")),
		clientCert: resolvedPath(req.String("cert-file")),
		clientKey:  resolvedPath(req.String("key-file")),
		serverName: serverName(req),
	}
	if t.mode == "" {
		t.mode = plugin.TLSPrefer
	}
	// **A kube: or ssh: forward turns TLS off, and these turn it back on
	// over it.** The host forces the mode to disable beside a forward (it is
	// the TLS role), and refuses a caller's own, so the plugin reads what the
	// operator can still say: a CA to verify against, a name to check, a
	// client certificate to present. Each is a request for TLS that nothing
	// else answers, and what it asks for is verify-full, as the Service has
	// it: the one mode that checks the name, which a forward's end (127.0.0.1)
	// never is, so the refusal for a certificate that is for another name
	// (plugin.ForwardNameRefusal) has the setting that cures it.
	if req.Tunnel() != plugin.TunnelNone &&
		(t.serverName != "" || t.rootCert != "" || t.clientCert != "" || t.clientKey != "") {
		t.mode, t.forwardTLS = plugin.TLSVerifyFull, true
	}
	if req.Bool("ssl-home") && t.mode != plugin.TLSDisable {
		t.addHomeDefaults()
	}
	return t
}

// asked is req as the Service reads it: the settings it knows, holding what was
// decided here where that is not what the operator wrote. The mode among them,
// so the connection and the children cannot be given two.
//
// A CA written for this call alone keeps the value it has, which is what marks
// it as that (Request.Temporary) for the words of a refusal about it.
func (t transport) asked(req plugin.Request) plugin.Request {
	set := map[string]any{"tls": t.mode, "cert-file": t.clientCert, "key-file": t.clientKey}
	switch {
	case t.rootCert == systemStore:
		set["ca-file"] = ""
		req = req.WithTrusted(nil)
	case !req.Temporary("ca-file"):
		set["ca-file"] = t.rootCert
	}
	return req.With(set)
}

// addHomeDefaults fills in, from libpq's own directory, what no setting
// named: the root certificate when the file is there, and the client pair
// when both files are. The rule is pgx's and libpq's, a client certificate
// without its key being no certificate at all, and a file named explicitly
// is never mixed with one found: the client pair is the settings' when either
// is named.
func (t *transport) addHomeDefaults() {
	dir := libpqDir()
	if dir == "" {
		return
	}
	if t.rootCert == "" {
		if root := filepath.Join(dir, "root.crt"); exists(root) {
			t.rootCert, t.fromHome.root = root, true
		}
	}
	if t.clientCert == "" && t.clientKey == "" {
		cert, key := filepath.Join(dir, "postgresql.crt"), filepath.Join(dir, "postgresql.key")
		if exists(cert) && exists(key) {
			t.clientCert, t.clientKey, t.fromHome.client = cert, key, true
		}
	}
}

// libpqDir is where libpq looks for its files: ~/.postgresql. "" when the
// home directory is not known, as it is not where HOME names none from the
// root: with HOME=. the CA a server is checked by would be a file of the
// working directory.
func libpqDir() string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return ""
	}
	return filepath.Join(home, ".postgresql")
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// resolvedPath is a path setting with a leading ~ resolved and made
// absolute, or "" when it names nothing. One resolution for every place the
// path goes, so the driver, the children and the restore line a dump prints
// cannot name different files, and a line pasted in another directory still
// names this one. Passed through as typed, as it once was, ~/ca.pem reached
// libpq as a path under a directory named ~, and a CA sitting in the operator's
// home was answered "no such file or directory". systemStore is a word and no
// path, which made absolute would become a file named system here.
func resolvedPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == systemStore {
		return p
	}
	if abs, err := plugin.AbsPath(p); err == nil {
		return abs
	}
	return plugin.ExpandHome(p)
}

// serverName is the name the certificate is checked for in place of the
// host's, or "" for the host.
func serverName(req plugin.Request) string { return strings.TrimSpace(req.String("tls-server-name")) }

// childHost is what a libpq child is told to connect to: the host as it is,
// and no hostaddr, or, when another name is given to check the certificate
// for, that name as its host and the address as its hostaddr. libpq connects to
// the hostaddr and checks the certificate for the host it was given beside it,
// which is the one way to say "dial this address, check that name" to it, and
// the in-process connection does the same thing by setting the name on its TLS
// configuration (secured). checkChildName has refused a host that is not an
// address.
func childHost(req plugin.Request) (host, hostaddr string) {
	host = hostOf(req)
	if name := serverName(req); name != "" && name != host {
		return name, strings.Trim(host, "[]")
	}
	return host, ""
}

// reachArgs points a call this one hands its reader at the server it reached,
// and has it checked the same way: the Service's (Service.ReachArgs), then the
// role and the database, which decide what the call may see, and ssl-home when it
// was asked for, since what it found is named by no setting of its own.
//
// systemStore is added here: the Service names a file by its whole path, and it
// is a word and no file.
func reachArgs(req plugin.Request) []plugin.Arg {
	system := resolvedPath(req.String("ca-file")) == systemStore
	asked := req
	if system {
		asked = req.With(map[string]any{"ca-file": ""})
	}
	args := service.ReachArgs(asked, "user", "database")
	if req.Surface() == plugin.SurfaceMCP {
		return args
	}
	if system {
		args = append(args, plugin.Arg{Name: "ca-file", Value: systemStore})
	}
	if req.Bool("ssl-home") && transportOf(req).mode != plugin.TLSDisable {
		args = append(args, plugin.Arg{Name: "ssl-home", Value: true})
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

// pasteEnv is the PG* assignments, each one word of a shell line, that make a
// libpq command pasted into a shell connect the way this call did: the mode
// when it insists on TLS, the files the call used however it found them, and
// the address behind the name its certificate was checked for. For a command
// that has no flag for them, as createdb has none.
//
// Every one of them but a CA the profile read for this call, whose file is gone
// by the time the line is pasted: createdbHint says so in words.
func pasteEnv(req plugin.Request) []string {
	t := transportOf(req)
	var env []string
	if verifiesOrRequires(t.mode) {
		env = append(env, "PGSSLMODE="+plugin.ShellWord(t.mode))
	}
	if _, hostaddr := childHost(req); hostaddr != "" {
		env = append(env, "PGHOSTADDR="+plugin.ShellWord(hostaddr))
	}
	root := t.childRoot()
	if req.Temporary("ca-file") {
		root = ""
	}
	for _, file := range []struct{ name, path string }{
		{"PGSSLROOTCERT", root}, {"PGSSLCERT", t.clientCert}, {"PGSSLKEY", t.clientKey},
	} {
		if file.path != "" {
			env = append(env, file.name+"="+plugin.ShellWord(file.path))
		}
	}
	return env
}

// childRoot is the root certificate as libpq is told it: the CA the call names,
// or, for verify-full with none named, system, which is what the driver does
// there: it checks this machine's own store, and libpq 16 and later takes the
// word for the same thing.
func (t transport) childRoot() string {
	if t.rootCert == "" && t.mode == plugin.TLSVerifyFull {
		return systemStore
	}
	return t.rootCert
}

// orUnreadable is the path a child is handed for one of its TLS files: the
// file the call uses, or the path that is not there when it uses none.
func orUnreadable(path string) string {
	if path == "" {
		return unreadable
	}
	return path
}

// ipLiteral reports whether host is an address and not a name: the one
// kind libpq's hostaddr takes, and what a forward's end always is.
func ipLiteral(host string) bool { return net.ParseIP(strings.Trim(host, "[]")) != nil }

// unreadable is the path of a file that does not exist, for the PG* variable
// of a file no setting named. libpq treats an empty value as unset and falls
// back to the default under ~/.postgresql; a path that is not there is
// answered as "no such file", which for a client certificate and a revocation
// list is "none", and for a root certificate is none too under the modes that
// do not verify.
const unreadable = "/nonexistent/rta-refuses-ambient-tls-files"

// reworded is a refusal of the Service's in the words of what the reader has to
// change, where that is not the setting the Service read the file from.
//
// **A file ssl-home found is in no setting of its own.** The Service is handed
// its path as though ca-file or cert-file named it (asked), and told to look
// at a ca-file they never wrote, a reader finds nothing there: the refusal names
// the file and the switch that found it, and no input, since the box a form
// would reopen on holds nothing to change.
func (t transport) reworded(req plugin.Request, verr *view.Error) *view.Error {
	sf, told := req.Surface(), *verr
	say := func(was, is string) {
		// The comma that closes "which ssl-home found" is for the words after it, and
		// a colon there closes it already.
		told.Message = strings.ReplaceAll(strings.ReplaceAll(told.Message, was+":", strings.TrimSuffix(is, ",")+":"), was, is)
		told.Hint = strings.ReplaceAll(told.Hint, was, is)
	}
	found := " which " + sf.SettingName("ssl-home") + " found,"
	if t.fromHome.root {
		say(sf.SettingName("ca-file"), t.rootCert+","+found)
		if told.Input == "ca-file" {
			told.Input = ""
		}
	}
	if t.fromHome.client {
		say(sf.SettingName("cert-file", "key-file"), t.clientCert+" and "+t.clientKey+","+found)
		say(sf.SettingName("cert-file"), t.clientCert+","+found)
		say(sf.SettingName("key-file"), t.clientKey+","+found)
		if told.Input == "cert-file" || told.Input == "key-file" {
			told.Input = ""
		}
	}
	return &told
}
