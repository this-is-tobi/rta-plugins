// Command rta-plugin-qdrant talks to a Qdrant vector database: what it is,
// what collections it holds, how each is configured and how healthy its
// indexes are — and, behind the write tier, the points themselves.
//
// # Why the split here is not a formality
//
// A vector collection holds two things worth protecting, and they need saying
// separately because only one of them is obvious.
//
// The payloads are the obvious half: whatever was indexed, which for most
// deployments is chunks of documents — support tickets, internal wikis,
// contracts, customer records. Reading points is reading those.
//
// The vectors are the half people forget. An embedding is not a hash: it is a
// lossy but reversible-enough encoding, and inversion attacks recover
// substantial parts of the source text from embeddings alone. So handing back
// raw vectors is closer to handing back the documents than to handing back a
// checksum, and this plugin treats it that way.
//
// Which is why the read tier here describes collections — their configuration,
// their size, whether their indexes are built — and returns not one point.
// qdrant.points.scroll is the only capability that returns stored data to a
// caller, and it is a write that needs a grant naming it. qdrant.dump and
// qdrant.restore move whole collections as snapshot files, and they refuse
// MCP outright — see dump.go for why that pair belongs to a person at a
// terminal.
//
// Build it and put it on your $PATH as `rta-plugin-qdrant`:
//
//	cd plugins/qdrant && go build -o ~/.local/bin/rta-plugin-qdrant .
//
// State the connection once, in rta's config, under the artifact's own
// section — `rta explain qdrant.overview` prints the exact heading including
// the digest:
//
//	plugins:
//	  qdrant@<digest>:
//	    url: https://qdrant.internal:6333
//
// and export RTA_QDRANT_API_KEY. An instance only a cluster or a bastion
// reaches is a profile's, whose kube: or ssh: forward fills url with its own
// end over http://. One that serves HTTPS itself takes `tunnel-tls: true`
// beside the forward, and tls-server-name for the name its certificate is for:
//
//	profiles:
//	  staging:
//	    plugins:
//	      qdrant:
//	        kube: staging/search/svc/qdrant:6333
//	        tunnel-tls: true
//	        set:
//	          tls-server-name: qdrant.search.svc
//
// Every capability here reaches off the box, so none of them appear on the
// automatic dashboard on their own (see cap's comment); add one explicitly once
// you have decided polling it is fine:
//
//	dashboard:
//	  tiles:
//	    - id: qdrant.overview
//
// qdrant.overview and qdrant.collection.list take a list of collections, each
// read with a request of its own, which is how a tile on a connection fenced to
// several of them names those:
//
//	dashboard:
//	  tiles:
//	    - id: qdrant.overview
//	      profile: staging
//	      with: {collection: [docs, faq]}
//
// A list belongs in a tile's with:, in the call, or in a profile's only: fence.
// Under `collection:` in the config or a profile's set: it stays one name,
// because the other capabilities that share the key take text.
package main

import (
	"context"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/sdk"
	"github.com/this-is-tobi/rta/pkg/view"
)

func main() { sdk.Serve(Plugin()) }

// cap builds a capability with the shared connection inputs appended, so no
// declaration here can forget one and no two can disagree about a default, and
// runs it with one client for all of its requests (withClient).
//
// Every capability here is NoPreview because every one reaches off the box:
// the automatic dashboard runs Read capabilities unasked, and an instance
// somebody's search depends on is not something this plugin gets to decide, on
// its own, is fine to poll every few seconds. An operator who has looked at
// their own deployment and decided otherwise still can — dashboard.tiles
// accepts any capability regardless of NoPreview, because naming one in a
// config file is the asking.
func cap(c plugin.Capability, own ...plugin.Field) plugin.Capability {
	c.Inputs = append(own, connFields()...)
	c.NoPreview = true
	run := c.Run
	c.Run = func(ctx context.Context, req plugin.Request) (view.View, error) {
		ctx, done := withClient(ctx, req)
		defer done()
		return run(ctx, req)
	}
	return c
}

// version is what this build claims to be, stamped by whatever built it:
// `-X main.version=`, which is the Makefile's flag and GoReleaser's own
// default. A build nobody stamped says "dev" rather than claiming a release
// number that was never cut — an index entry carries this verbatim, and a
// version is a fact about a release, not about the source it came from.
var version = "dev"

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "qdrant",
		Summary: "Qdrant: collections, their configuration and index health",
		Version: version,
		// Both of the settings url took the place of, since each stops the plugin
		// in a configuration that still states it, and is told what to write.
		Renamed: map[string]string{"count.exact": "points.count.exact", "address": "url", "tls": "url"},
		Capabilities: []plugin.Capability{
			overviewCapability(),
			collectionListCapability(),
			collectionShowCapability(),
			pointsCountCapability(),
			pointsScrollCapability(),
			dumpCapability(),
			restoreCapability(),
		},
	}
}
