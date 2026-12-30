// Command rta-plugin-argocd reads Argo CD the way an operator, or an agent
// working beside one, needs to while debugging a deployment: which applications
// are out of sync or unhealthy, why, what a sync would change, and then the sync
// itself. The kube plugin says what runs; this one says what should.
//
// # What it changes
//
// One application at a time, behind a grant naming it: argocd.app.sync deploys
// what git says, argocd.app.refresh has Argo CD compare with git again.
// argocd.app.diff is classed write too, for what a manifest can disclose.
// Pruning, forcing, a rollback, a deletion, a revision of the caller's and the
// edition of an application are not here: a grant naming the application says
// nothing of what they would remove or replace.
//
// # What it acts as
//
// The token it is given, through Argo CD's own REST API, so that Argo CD's RBAC
// holds and its history names who synced: the token of an account that has the
// apiKey capability, or of a project role. There is no username and no password
// here, since a login makes a session with everything that person may do.
//
// Build it and put it on your $PATH as `rta-plugin-argocd`:
//
//	cd plugins/argocd && go build -o ~/.local/bin/rta-plugin-argocd .
//
// State the server once, in rta's config, under the artifact's own section —
// `rta explain argocd.overview` prints the exact heading including the digest:
//
//	plugins:
//	  argocd@<digest>:
//	    url: https://argocd.example.com
//
// and export RTA_ARGOCD_TOKEN, or map it from the store in a profile. A
// profile's kube: or ssh: forward to argocd-server fills url itself. The server
// does TLS there unless it was told not to, which the profile says with
// tunnel-tls: true, and its certificate, one it made for itself more often than
// not, is then checked against ca-file for the name in tls-server-name.
package main

import (
	"strconv"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/view"
)

func main() { sdk.Serve(Plugin()) }

// version is what this build claims to be, stamped by whatever built it:
// `-X main.version=`, which is the Makefile's flag and GoReleaser's own
// default. A build nobody stamped says "dev" rather than claiming a release
// number that was never cut.
var version = "dev"

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "argocd",
		Summary: "Argo CD: what is out of sync or unhealthy and why, clusters, repositories; diff, refresh and sync behind a grant",
		Version: version,
		Capabilities: []plugin.Capability{
			overviewCapability(),
			appListCapability(),
			appShowCapability(),
			resourceListCapability(),
			clusterListCapability(),
			repoListCapability(),
			appDiffCapability(),
			appRefreshCapability(),
			appSyncCapability(),
		},
	}
}

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default.
//
// NoPreview because every one reaches off the box: the automatic dashboard
// runs Read capabilities unasked every few seconds, against a server other
// people deploy through. An operator who decided otherwise names the tile in
// dashboard.tiles, which accepts any capability.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	c.NoPreview = true
	if c.Safety == "" {
		c.Safety = plugin.Read
	}
	// A read is idempotent by nature; a write states whether it is.
	if c.Safety == plugin.Read {
		c.Idempotent = true
	}
	return c
}

// appField is the application a call is about, namespace and all in one input:
// a grant is scoped by it, and has to name the whole of what is touched. An
// application of the same name in another namespace is another application.
func appField() plugin.Field {
	return plugin.Field{Name: "app", Type: plugin.String, Required: true, Positional: true,
		Help: "the application, by its name, or namespace/name for one outside Argo CD's own namespace"}
}

// unhealthyField keeps what asks for a look, in a list of what.
func unhealthyField(what string) plugin.Field {
	return plugin.Field{Name: "unhealthy", Type: plugin.Bool, Help: "only " + what + " that are not both in sync and healthy"}
}

// onlyUnhealthy is the key a list takes that switch by.
func onlyUnhealthy() []plugin.Toggle {
	return []plugin.Toggle{{Key: "U", Label: "unhealthy only", Input: "unhealthy"}}
}

// appKeys are what a list of applications, and the page of one, do with an
// application: its resources, what a sync would change, and the two that change
// something, which ask first in one line.
func appKeys(source plugin.ActionSource) []plugin.Action {
	return []plugin.Action{
		{Key: "o", Label: "resources", Target: "argocd.resource.list", Source: source, Bare: true},
		{Key: "d", Label: "diff", Target: "argocd.app.diff", Source: source, Bare: true},
		{Key: "s", Label: "sync", Target: "argocd.app.sync", Source: source, Confirm: true},
		{Key: "R", Label: "refresh", Target: "argocd.app.refresh", Source: source, Confirm: true},
	}
}

// finish stamps a table's Total, and the sentence said in place of no row.
func finish(t view.Table, empty string) view.Table {
	t.Total = max(t.Total, len(t.Rows))
	if len(t.Rows) == 0 {
		t.Empty = empty
	}
	return t
}

// mostListed is the most applications one call lists. Argo CD answers with every
// one there is, so it bounds what is drawn and not what is asked.
const mostListed = 500

// partial says a listing was cut where a reader of the table looks. A program is
// told by Total, which is all there are.
func partial(t view.Table, total int, noun string, sf plugin.Surface) view.Table {
	t.Total = total
	hint := "raise " + sf.InputName("limit") + ", up to " + strconv.Itoa(mostListed)
	if len(t.Rows) >= mostListed {
		hint = strconv.Itoa(mostListed) + " is the most one call lists; " + sf.InputName("project") + " narrows it"
	}
	t.Warnings = append(t.Warnings, view.Error{
		Code:    "argocd.list.partial",
		Message: "the first " + strconv.Itoa(len(t.Rows)) + " of " + format.CountOf(total, noun),
		Hint:    hint,
	})
	return t
}

func col(name string) view.Column    { return view.Column{Name: name} }
func status(name string) view.Column { return view.Column{Name: name, Kind: view.KindStatus} }

// named is a line whose text somebody else wrote: a name, a path, a message. It
// is drawn plain, whatever word it happens to begin with.
func named(key, text string) view.Pair {
	return view.Pair{Key: key, Value: text, Status: view.GradePlain}
}

func stampCell(t time.Time) view.Cell {
	if t.IsZero() {
		return view.Plain("")
	}
	return view.Ago(t)
}
