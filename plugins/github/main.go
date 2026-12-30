// Command rta-plugin-github reads GitHub the way an operator, or an agent
// working beside one, needs to while debugging a change: the repositories an
// owner has, the open issues and pull requests of one, an issue with its
// latest comments, a pull request with its checks, and the Actions runs that
// went red.
//
// # What it changes
//
// A run, and only by its id: github.run.retry and github.run.cancel, each
// behind a grant naming the repository. github.log.get is classed write too,
// for what a log can disclose. Commenting, labelling, reviewing, merging and
// dispatching a workflow are not here: the first three publish text an agent
// chose under the token owner's name, which a grant naming the repository
// says nothing about, and the last two ship whatever the repository wired to
// them.
//
// # What it acts as
//
// The token it is given, and nothing else: a fine-grained personal access
// token scoped to the repositories it should read, with read-only Metadata,
// Issues and Pull requests, and Actions read-only too unless runs are to be
// retried or cancelled, which needs it read and write. That is enough for the
// overview, your own pull requests included, but for one line: the releases of a
// private repository need read-only Contents, which is its code as well, and so do
// the two capabilities that read them. Their checks are the one thing of a
// private repository no fine-grained token can be allowed to read, and the
// overview says so in their place. No token at all reads public repositories, at
// the sixty requests an hour GitHub allows an address without one.
//
// Build it and put it on your $PATH as `rta-plugin-github`:
//
//	cd plugins/github && go build -o ~/.local/bin/rta-plugin-github .
//
// State the defaults once, in rta's config, under the artifact's own section —
// `rta explain github.overview` prints the exact heading including the digest:
//
//	plugins:
//	  github@<digest>:
//	    repo: owner/name
//
// and export RTA_GITHUB_TOKEN, or map it from the store in a profile. A GitHub
// Enterprise Server is the same plugin with url: https://<host>/api/v3, or
// with a profile's kube: or ssh: forward to it, whose url the host fills and
// whose certificate is checked for the name in tls-server-name.
package main

import (
	"strconv"
	"strings"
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
		Name:    "github",
		Summary: "GitHub: repositories, issues, pull requests with their checks, and Actions runs, retried or cancelled behind a grant",
		Version: version,
		Capabilities: []plugin.Capability{
			overviewCapability(),
			repoListCapability(),
			issueListCapability(),
			issueShowCapability(),
			prListCapability(),
			prShowCapability(),
			runListCapability(),
			runShowCapability(),
			logGetCapability(),
			releaseListCapability(),
			releaseShowCapability(),
			runRetryCapability(),
			runCancelCapability(),
		},
	}
}

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default.
//
// NoPreview because every one reaches off the box: the automatic dashboard
// runs Read capabilities unasked every few seconds, and each would spend the
// token's hourly budget — sixty an hour without one. An operator who decided
// otherwise names the tile in dashboard.tiles, which accepts any capability.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	c.NoPreview = true
	if c.Safety == "" {
		c.Safety = plugin.Read
	}
	// A read is idempotent by nature; a write states whether it is, since a
	// retry that runs a workflow again is not.
	if c.Safety == plugin.Read {
		c.Idempotent = true
	}
	return c
}

// repoField is the repository a call reads, as owner/name. Config-backed, so a
// person working on one repository states it once; not Local, since which
// repository to read is the question an agent is asking, and the host it is
// read from (url) and the token it is read with stay the operator's.
//
// Filled from the checkout rta runs in when nobody names one, so a call made
// inside a clone reads that clone's repository: the host fills it only from a
// remote on the server url points at, and never on run.retry, run.cancel or
// log.get, whose grant names the repository the call does.
func repoField() plugin.Field {
	return plugin.Field{Name: "repo", Short: "R", Type: plugin.String, Config: "repo", Default: "",
		Checkout: plugin.CheckoutRepo, Help: "the repository, as owner/name"}
}

// mostListed is the most one call lists: one page, which GitHub caps at a
// hundred.
const mostListed = 100

// limitField is the bound every listing here carries.
func limitField(key string, def int, help string) plugin.Field {
	return plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: key, Default: def, Min: 1, Max: mostListed, Help: help}
}

// stateField is the open/closed/all filter issues, pull requests and their
// listings share.
func stateField() plugin.Field {
	return plugin.Field{Name: "state", Short: "s", Type: plugin.String, Default: "open",
		Options: []string{"open", "closed", "all"}, Help: "which to list"}
}

// partial says a listing was cut off where a reader of the table looks: one
// that quietly ended at its bound reads exactly like a repository with that
// many in it. The sentence is for a person. A program is told by Total where
// the API counted the list, and by More where it did not (view.Table.More), and
// the key that asks for more rows goes by the two.
func partial(t view.Table, limit int, noun string, sf plugin.Surface) view.Table {
	t.More = t.Total <= len(t.Rows)
	hint := "raise " + sf.InputName("limit") + ", up to " + strconv.Itoa(mostListed)
	if limit >= mostListed {
		hint = strconv.Itoa(mostListed) + " is the most one call lists"
	}
	t.Warnings = append(t.Warnings, view.Error{
		Code:    "github.list.partial",
		Message: "stopped at " + format.CountOf(limit, noun) + "; there are more",
		Hint:    hint,
	})
	return t
}

// finish stamps a table's Total once its rows are in: the rows themselves,
// unless the list goes on past them. Then Total is what the API counted of it,
// or nothing, since a Total of the rows sent says they are all there are.
func finish(t view.Table, empty string) view.Table {
	if !t.More {
		t.Total = max(t.Total, len(t.Rows))
	}
	if len(t.Rows) == 0 {
		t.Empty = empty
	}
	return t
}

func col(name string) view.Column { return view.Column{Name: name} }

// named is a line whose text somebody else wrote: a title, a name, a label, a
// branch. It is drawn plain, whatever word it happens to begin with.
func named(key, text string) view.Pair {
	return view.Pair{Key: key, Value: text, Status: view.GradePlain}
}

func timeCol(name string) view.Column { return view.Column{Name: name, Kind: view.KindTimestamp} }

// repoCol names the repository each row of a listing is in, as owner/name. A
// key on a row fills an input from the column named for it, and only then from
// what a person gave the listing. One read in a checkout was given nothing: a
// read finds the repository there again, and a write or a log, which takes its
// own from no checkout, would go to the one the configuration names, or be
// refused for naming none. Every row of one listing says the same, so a narrow
// screen gives the column up first, before any the listing ranks, and the row
// still holds it. A list that crosses repositories names the column itself:
// there it is half of which row this is.
func repoCol() view.Column { return view.Column{Name: "Repo", Priority: 9} }

// numberCol is what an issue or a pull request is opened by, and titleCol what
// it is about. The number is first in the row and names it to nobody: a record
// headed "1412" said what to type and not what it was, and a narrow screen cut
// the title to a few words to keep the columns around it whole.
//
// For a list of one repository. One that crosses them names this column itself
// too, and declares no id: an id is given up before the columns beside it are
// cut, and a repository with a long name left its issues with no number.
func numberCol() view.Column {
	return view.Column{Name: "#", Kind: view.KindNumber, Role: view.RoleID}
}

func titleCol() view.Column { return view.Column{Name: "Title", Role: view.RoleTitle} }

// runIDCol is what a run is opened, retried and cancelled by, beside the
// workflow and the branch a person knows it by.
func runIDCol() view.Column { return view.Column{Name: "ID", Role: view.RoleID} }

// listedRepo is the owner/name a request path is for, as a person writes it.
func listedRepo(path string) string { return unescape(strings.TrimPrefix(path, "repos/")) }

func stampCell(t time.Time) view.Cell {
	if t.IsZero() {
		return view.Plain("")
	}
	return view.Ago(t)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
