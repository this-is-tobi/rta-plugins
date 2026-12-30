// Command rta-plugin-gitlab reads GitLab the way an operator, or an agent
// working beside one, needs to while debugging a change: the projects a group
// holds, the open issues and merge requests of one, an issue with its latest
// comments, a merge request with its pipeline, and the pipelines that went red.
//
// # What it changes
//
// A pipeline or a job, and only by its id: gitlab.pipeline.retry,
// gitlab.pipeline.cancel and gitlab.job.retry, each behind a grant naming the
// project. gitlab.log.get is classed write too, for what a log can disclose.
// Commenting, approving, merging, playing a manual job and creating a
// pipeline are not here: the first two publish text or a verdict under the
// token owner's name, which a grant naming the project says nothing about, and
// the rest ship whatever the project wired to them.
//
// # What it acts as
//
// The token it is given, and nothing else: a personal, group or project access
// token with the read_api scope is the shape to give it for reading. Retrying
// and cancelling need the api scope and the Developer role, which is a token
// worth keeping in a profile of its own. No token at all reads public projects.
//
// Build it and put it on your $PATH as `rta-plugin-gitlab`:
//
//	cd plugins/gitlab && go build -o ~/.local/bin/rta-plugin-gitlab .
//
// State the instance and defaults once, in rta's config, under the artifact's
// own section — `rta explain gitlab.overview` prints the exact heading
// including the digest:
//
//	plugins:
//	  gitlab@<digest>:
//	    url: https://gitlab.example.com/api/v4
//	    project: group/subgroup/name
//
// and export RTA_GITLAB_TOKEN, or map it from the store in a profile. A
// profile's kube: or ssh: forward to an instance fills url itself, and the
// instance's certificate is then checked for the name in tls-server-name.
package main

import (
	"net/url"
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
		Name:    "gitlab",
		Summary: "GitLab: projects, issues, merge requests with their pipelines, and CI pipelines, retried or cancelled behind a grant",
		Version: version,
		Capabilities: []plugin.Capability{
			overviewCapability(),
			projectListCapability(),
			issueListCapability(),
			issueShowCapability(),
			mrListCapability(),
			mrShowCapability(),
			pipelineListCapability(),
			pipelineShowCapability(),
			logGetCapability(),
			releaseListCapability(),
			releaseShowCapability(),
			pipelineRetryCapability(),
			pipelineCancelCapability(),
			jobRetryCapability(),
		},
	}
}

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default.
//
// NoPreview because every one reaches off the box: the automatic dashboard
// runs Read capabilities unasked every few seconds, against an instance whose
// rate limits are its administrator's. An operator who decided otherwise
// names the tile in dashboard.tiles, which accepts any capability.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	c.NoPreview = true
	if c.Safety == "" {
		c.Safety = plugin.Read
	}
	// A read is idempotent by nature; a write states whether it is, since a
	// retry that runs a job again is not.
	if c.Safety == plugin.Read {
		c.Idempotent = true
	}
	return c
}

// projectField is the project a call reads, by its full path. Config-backed,
// so a person working on one project states it once; not Local, since which
// project to read is the question an agent is asking, and the instance it is
// read from (url) and the token it is read with stay the operator's.
//
// Filled from the checkout rta runs in when nobody names one, so a call made
// inside a clone reads that clone's project: the host fills it only from a
// remote on the instance url points at, and never on the retries, the cancel
// or log.get, whose grant names the project the call does.
func projectField() plugin.Field {
	return plugin.Field{Name: "project", Short: "P", Type: plugin.String, Config: "project", Default: "",
		Checkout: plugin.CheckoutRepo, Help: "the project, by its full path: group/subgroup/name"}
}

// mostListed is the most one call lists: one page, which GitLab caps at a
// hundred.
const mostListed = 100

// limitField is the bound every listing here carries.
func limitField(key string, def int, help string) plugin.Field {
	return plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: key, Default: def, Min: 1, Max: mostListed, Help: help}
}

// partial says a listing was cut off where a reader of the table looks: one
// that quietly ended at its bound reads exactly like a project with that many
// in it. The sentence is for a person. A program is told by Total where GitLab
// counted the list (total, 0 where it gave no count), and by More where it did
// not (view.Table.More), and the key that asks for more rows goes by the two.
func partial(t view.Table, total, limit int, noun string, sf plugin.Surface) view.Table {
	if total > len(t.Rows) {
		t.Total = total
	} else {
		t.More = true
	}
	hint := "raise " + sf.InputName("limit") + ", up to " + strconv.Itoa(mostListed)
	if limit >= mostListed {
		hint = strconv.Itoa(mostListed) + " is the most one call lists"
	}
	t.Warnings = append(t.Warnings, view.Error{
		Code:    "gitlab.list.partial",
		Message: "stopped at " + format.CountOf(limit, noun) + "; there are more",
		Hint:    hint,
	})
	return t
}

// finish stamps a table's Total once its rows are in: the rows themselves,
// unless the list goes on past them. Then Total is what GitLab counted of it,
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

// projectCol names the project each row of a listing is in, by its full path. A
// key on a row fills an input from the column named for it, and only then from
// what a person gave the listing. One read in a checkout was given nothing: a
// read finds the project there again, and a write or a log, which takes its own
// from no checkout, would go to the one the configuration names, or be refused
// for naming none. Every row of one listing says the same, so a narrow screen
// gives the column up first, before any the listing ranks, and the row still
// holds it. A list that crosses projects names the column itself: there it is
// half of which row this is.
func projectCol() view.Column { return view.Column{Name: "Project", Priority: 9} }

// numberCol is what an issue (#) or a merge request (!) is opened by, and
// titleCol what it is about. The number is first in the row and names it to
// nobody: a record headed "1412" said what to type and not what it was, and a
// narrow screen cut the title to a few words to keep the columns around it
// whole.
//
// For a list of one project. One that crosses them names this column itself
// too, and declares no id: an id is given up before the columns beside it are
// cut, and a project with a long path left its issues with no number.
func numberCol(sigil string) view.Column {
	return view.Column{Name: sigil, Kind: view.KindNumber, Role: view.RoleID}
}

func titleCol() view.Column { return view.Column{Name: "Title", Role: view.RoleTitle} }

// listedProject is the full path a request path is for, as a person writes it.
func listedProject(path string) string {
	p := strings.TrimPrefix(path, "projects/")
	if u, err := url.PathUnescape(p); err == nil {
		return u
	}
	return p
}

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
