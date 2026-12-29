package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The recovery window the barman-cloud plugin reports of a cluster, read beside the
// Cluster by the two pages that judge its backups.
//
// The Cluster keeps no record of a plugin's backups (cluster.go, recordIsRead), and
// the ObjectStore it names does: per server, when a backup last worked and last
// failed, and how far back a restore reaches. A page that reads the Cluster alone can
// only say it cannot tell, and says it of a cluster whose backups have failed for a
// month as of one whose backups work.
//
// **It is an extra, and never what the page depends on.** It is another resource with
// its own CRD and its own rule in a Role, and a credential that may read clusters and
// nothing else is a sensible one to give an agent. So whatever comes of the read, the
// page is what the Cluster says, and only the status page mentions that it failed: a
// list that warned of it would warn at every refresh of a choice somebody made. That
// holds for a credential the API server no longer accepts too, which the read of the
// clusters meets, and reports, at the next call.
//
// **And only the window is taken from it.** The same object holds where the backups go
// and which Secrets open it, which is what cnpg.backup.show is asked for, and is no
// part of whether they work.

// besideTimeout bounds the whole of it, well under what one call is given (timeout): a
// tile is drawn within a time its host sets, and a page that is complete but for this
// is worth nothing once that has passed. A variable for the tests.
var besideTimeout = 8 * time.Second

// objectStoreList is what a get of every ObjectStore in a scope decodes into.
type objectStoreList struct {
	Items []objectStore `json:"items"`
}

// windowOf is what the store reports of c, by the name c files its backups under:
// clusters may share a store. Empty, and not nil, when it reports nothing of it, which
// the plugin also writes as an empty window.
func (o objectStore) windowOf(c cluster) *recoveryWindow {
	window := o.Status.ServerRecoveryWindow[c.archiveServerName()]
	return &window
}

// readWindow sets on c the window of the ObjectStore it names, or returns why that
// could not be read, in words for the page.
func readWindow(ctx context.Context, s selection, c *cluster) (unread string) {
	ref := c.objectStoreName()
	if ref == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, besideTimeout)
	defer cancel()
	store, verr := readObjectStore(ctx, s, *c, ref)
	switch {
	case verr == nil:
		c.window = store.windowOf(*c)
		return ""
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Sprintf("kubectl did not answer within %s", besideTimeout)
	}
	return firstLine(verr.Message)
}

// readWindows sets the window of each cluster of a listing that names an ObjectStore.
//
// One call for each scope the clusters were read in, whatever the number of clusters
// and of stores, and none for a scope where no cluster names one: a fleet on the
// in-tree mechanism pays nothing for this. kept is which clusters the listing shows, so
// that one it filters out asks for nothing.
func readWindows(ctx context.Context, outs []outcome[clusterList], kept func(cluster) bool) {
	var scopes []selection
	for _, o := range outs {
		if o.err == nil && slices.ContainsFunc(o.got.Items, func(c cluster) bool { return kept(c) && c.objectStoreName() != "" }) {
			scopes = append(scopes, o.scope)
		}
	}
	if len(scopes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, besideTimeout)
	defer cancel()
	type key struct{ namespace, name string }
	stores := map[key]objectStore{}
	for _, o := range readEach(ctx, scopes, func(ctx context.Context, scope selection) (objectStoreList, *view.Error) {
		return fetch[objectStoreList](ctx, scope, objectStoreCRD, "")
	}) {
		if o.err != nil {
			continue
		}
		for _, store := range o.got.Items {
			stores[key{store.Metadata.Namespace, store.Metadata.Name}] = store
		}
	}
	for _, o := range outs {
		for i := range o.got.Items {
			c := &o.got.Items[i]
			if store, ok := stores[key{c.Metadata.Namespace, c.objectStoreName()}]; ok {
				c.window = store.windowOf(*c)
			}
		}
	}
}
