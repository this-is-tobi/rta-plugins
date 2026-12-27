package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Which context is in use is written in docker's config.json, and so are the
// logins of its registries, which is why rta's sandbox does not let a plugin
// open that file. The docker this plugin runs may not open it either, and does
// not fail for it: it warns on stderr and asks the daemon of its `default`
// context. On a machine where another context was chosen, that is another
// daemon than the one `docker ps` shows its owner, and nothing in the answer
// said so.
//
// The file is not asked for (plugin.Need): a credential is much to ask for the
// one name beside it, which the `context` input takes.

// defaultDaemon is the daemon of the CLI's `default` context, on macOS and on
// Linux alike. Overridable in tests, like dockerBin.
var defaultDaemon = "unix:///var/run/docker.sock"

// contextUnread is whether a call on c reaches the `default` context for want
// of the one in use: nothing names a daemon, docker's config.json is there and
// may not be opened, and some context of this machine reaches another daemon
// than the default one. Without the last, whatever the file says is the same
// daemon, and there is nothing to say.
func (c connection) contextUnread() bool {
	if c.Host != "" || c.Context != "" || os.Getenv("DOCKER_HOST") != "" || os.Getenv("DOCKER_CONTEXT") != "" {
		return false
	}
	dir := os.Getenv("DOCKER_CONFIG")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		dir = filepath.Join(home, ".docker")
	}
	config, err := os.Open(filepath.Join(dir, "config.json")) //nolint:gosec // the operator's own variable, and the file docker opens
	if err == nil {
		_ = config.Close()
		return false
	}
	return errors.Is(err, fs.ErrPermission) && reachesAnotherDaemon(filepath.Join(dir, "contexts", "meta"))
}

// reachesAnotherDaemon is whether a context stored under dir may reach a daemon
// that is not the default one. A context that cannot be read may.
func reachesAnotherDaemon(dir string) bool {
	contexts, err := os.ReadDir(dir)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	for _, entry := range contexts {
		if !entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name(), "meta.json")) //nolint:gosec // as above
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var meta struct {
			Endpoints map[string]struct{ Host string }
		}
		if err != nil || json.Unmarshal(raw, &meta) != nil {
			return true
		}
		if host := meta.Endpoints["docker"].Host; host != "" && daemonAt(host) != daemonAt(defaultDaemon) {
			return true
		}
	}
	return false
}

// daemonAt is host with the links of a socket's path followed: Docker Desktop
// and its like make the default socket a link to their own, so that their
// context and the `default` one are one daemon under two addresses.
func daemonAt(host string) string {
	path, isSocket := strings.CutPrefix(host, "unix://")
	if !isSocket {
		return host
	}
	if to, err := filepath.EvalSymlinks(path); err == nil {
		return to
	}
	return path
}

// knowingTheContext is run, for a capability of the class safety, told apart by
// what a wrong daemon costs it. A read answers, and says which context it is of.
// What takes one container by its name is refused, its dry run too: another
// daemon may hold a container of that name, and neither the person who typed it
// nor the grant that names it meant that one.
func knowingTheContext(safety plugin.Safety, run plugin.Handler) plugin.Handler {
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		// A connection that is refused is run's to refuse.
		c, verr := connectionOf(req)
		if verr != nil || !c.contextUnread() {
			return run(ctx, req)
		}
		if safety != plugin.Read {
			return nil, view.Errorf("docker.context.unread", unread+"this would reach a container of its `default` context").
				WithHint(c.contextHint()).WithInput("context")
		}
		v, err := run(ctx, req)
		if err != nil {
			return v, err
		}
		said := view.Errorf("docker.context.unread", unread+"this is its `default` context").WithHint(c.contextHint())
		return view.WithWarnings(v, append(slices.Clone(view.WarningsOf(v)), *said)), nil
	}
}

const unread = "docker's config.json, which names the context in use, may not be opened here, so "

// contextHint is how the reader of a message names the context that docker
// could not: `docker context show` prints it in a shell, which no sandbox keeps
// from the file.
func (c connection) contextHint() string {
	const forGood = "config set plugins.docker.context <name>"
	const shown = "`docker context show` prints the one in use"
	switch {
	case c.profile != "":
		return shown + ": set " + c.setting("context") + " to it"
	case c.sf == plugin.SurfaceMCP:
		return shown + ", which goes in " + c.setting("context") + ": " + plugin.AskOperator(forGood)
	}
	return shown + ": name it with " + c.setting("context") + ", or for every call with `rta " + forGood + "`"
}
