// Command rta-plugin-openstack reads an OpenStack project the way its
// operator needs to: what is running and in what state, its networks and
// volumes, and how much of its quota is spent.
//
// # What it changes
//
// One server's power — openstack.server.start, stop and restart — and one
// volume's snapshots, each behind a grant naming that server or volume. None
// of them can lose data. Deleting, resizing and rebuilding a server, and
// anything that changes a network or a security group, are not here: each
// reaches past the one thing a grant names, or cannot be taken back.
//
// # What it acts as
//
// The credentials it is given, exchanged with Keystone for a token on every
// call and thrown away after: an application credential scoped to one project
// with the reader role is the shape to give it, since it is revocable on its
// own and cannot outlive the project; the writes need the member role, which
// is a credential worth keeping in a profile of its own. A username and
// password work too.
//
// The credentials are settings and never a clouds.yaml: that file holds every
// cloud's password at a well-known path, and reading it would make this plugin
// a reader of all of them to answer a question about one.
//
// Build it and put it on your $PATH as `rta-plugin-openstack`:
//
//	cd plugins/openstack && go build -o ~/.local/bin/rta-plugin-openstack .
//
// State the cloud once, in rta's config, under the artifact's own section —
// `rta explain openstack.overview` prints the exact heading including the
// digest:
//
//	plugins:
//	  openstack@<digest>:
//	    url: https://keystone.example.com:5000/v3
//	    region: RegionOne
//	    application-credential-id: 1c2d…
//
// and export RTA_OPENSTACK_APPLICATION_CREDENTIAL_SECRET, or map it from the
// store in a profile.
//
// A profile's kube: or ssh: forward reaches Keystone, whose certificate is then
// checked for the name in tls-server-name, and nothing else: every other
// service is asked at the address the catalog gives it, which this machine has
// to reach on its own.
package main

import (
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
		Name:    "openstack",
		Summary: "OpenStack: servers, networks, security groups, addresses, volumes and quotas; power and snapshots behind a grant",
		Version: version,
		Capabilities: []plugin.Capability{
			overviewCapability(),
			serverListCapability(),
			networkListCapability(),
			volumeListCapability(),
			secgroupListCapability(),
			floatingipListCapability(),
			serverStartCapability(),
			serverStopCapability(),
			serverRestartCapability(),
			volumeSnapshotCapability(),
		},
		Renamed: map[string]string{"auth-url": "url"},
	}
}

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default.
//
// NoPreview because every one reaches off the box and authenticates: the
// automatic dashboard runs Read capabilities unasked every few seconds, and
// each run would be a token issued by Keystone. An operator who decided
// otherwise names the tile in dashboard.tiles, which accepts any capability.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	c.NoPreview = true
	if c.Safety == "" {
		c.Safety = plugin.Read
	}
	// A read is idempotent by nature; a write states whether it is, since a
	// reboot is not.
	if c.Safety == plugin.Read {
		c.Idempotent = true
	}
	return c
}

// limitField is the bound every listing here carries.
func limitField(key string, def int, help string) plugin.Field {
	return plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: key, Default: def, Min: 1, Max: 1000, Help: help}
}

// partial says a listing was cut off where a reader of the table looks: one
// that quietly ended at its bound reads exactly like a project with that many
// in it.
func partial(t view.Table, limit int, noun string, sf plugin.Surface) view.Table {
	t.Warnings = append(t.Warnings, view.Error{
		Code:    "openstack.list.partial",
		Message: "stopped at " + format.CountOf(limit, noun) + "; there are more",
		Hint:    "raise " + sf.InputName("limit"),
	})
	return t
}

func finish(t view.Table, empty string) view.Table {
	t.Total = len(t.Rows)
	if len(t.Rows) == 0 {
		t.Empty = empty
	}
	return t
}

func col(name string) view.Column { return view.Column{Name: name} }

// idCol is the id beside the name of each of rows: the first thing a line too
// short does without, while every name there is one row's. Nothing in OpenStack
// keeps a name to one of a kind, and a volume made for a server's disk often has
// none, so a list that holds two alike or one blank keeps the ids whatever the
// width. Only they say which row is which there, and start and stop refuse a name
// that two servers share and answer with their ids.
func idCol[T any](rows []T, name func(T) string) view.Column {
	taken := map[string]bool{"": true}
	for _, r := range rows {
		n := name(r)
		if taken[n] {
			return col("ID")
		}
		taken[n] = true
	}
	return view.Column{Name: "ID", Role: view.RoleID, Priority: 9}
}

func stampCell(t time.Time) view.Cell {
	if t.IsZero() {
		return view.Plain("")
	}
	return view.Time(t.UTC().Format(time.RFC3339), t)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
