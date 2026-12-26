package main

import (
	"context"
	"strings"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// vault.seal.status has the shape builtin/kv's kv.status has, for the same
// reason: where the vault is and what it would take to open it, without
// opening it or touching a secret.
func sealStatusCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "vault.seal.status",
		Title:      "Seal",
		Summary:    "Whether Vault is initialized, sealed, and what it takes to unseal it",
		Keywords:   []string{"unseal", "initialized", "shamir", "ha", "leader"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Where the vault is and what it would take to open it, without opening it or " +
			"touching a single secret. Answerable before authentication even matters — a sealed " +
			"Vault refuses every token, including a valid one, so this is the first thing worth " +
			"checking when anything else here fails. A sealed Vault says how many key shares it has been " +
			"given of how many it needs, or which seal opens it where shares do not.",
		Run: runSealStatus,
	})
}

func runSealStatus(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		status, err := client.Sys().SealStatusWithContext(ctx)
		if err != nil {
			return nil, classify(err, req)
		}
		kv := view.KeyValue{Pairs: []view.Pair{
			{Key: "initialized", Value: cell(status.Initialized)},
			{Key: "sealed", Value: cell(status.Sealed)},
			{Key: "version", Value: status.Version},
			{Key: "storage", Value: status.StorageType},
		}}
		switch {
		case status.Sealed && status.RecoverySeal:
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "unseal", Value: sealName(status) + " opens it, no key shares do"})
		case status.Sealed:
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "progress", Value: sharesGiven(status)})
		}
		if status.ClusterName != "" {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "cluster", Value: plugin.ListedName(status.ClusterName)})
		}
		return kv, nil
	})
}

// sharesGiven is how far an unseal is: how many of the key's shares the node has
// been given of how many open it. Counts, and never a share.
//
// Not for a Vault whose seal is a cloud's key or another Vault's (recovery_seal):
// the threshold it answers is its recovery key's, which authorizes a few
// operations and opens nothing, and "0 of 3 key shares" had somebody look for
// three people who could not have helped.
func sharesGiven(s *vaultapi.SealStatusResponse) string {
	return cell(s.Progress) + " of " + cell(s.T) + " key shares"
}

func sealName(s *vaultapi.SealStatusResponse) string {
	if s.Type == "" {
		return "its seal"
	}
	return plugin.ListedName(s.Type)
}

// stoppedRows is the overview of a Vault that takes no request: why, what opens it
// again, and what it is.
//
// **The next step leads with the command**, since a tile cuts a line from its end.
// Which it is depends on what stopped the Vault. Shares are given to each node by
// itself, a share a run. A node a seal opens tries by itself every few seconds from
// its start, and is not helped by a person running anything: its log says why the
// seal does not answer. It tries no more once it has been open, so one that was
// sealed by hand waits for a restart. A node taken out of a raft cluster stays
// sealed whatever it is given.
func stoppedRows(s *vaultapi.SealStatusResponse) []view.Pair {
	status, next := sealedLine(""), "vault operator unseal, on this node"
	switch {
	case !s.Initialized:
		status = view.Pair{Key: view.StatusKey, Value: "not initialized", Status: view.GradeWarn}
		next = "vault operator init"
		if s.StorageType == "raft" {
			next += ", or vault operator raft join to join a cluster"
		}
	case s.RemovedFromCluster != nil && *s.RemovedFromCluster:
		status = sealedLine("removed from its cluster")
		next = "joins again only once its raft data is deleted and it is restarted"
	case s.Migration:
		// The shares asked for are those of the seal it leaves, and the threshold
		// may be the other's.
		status = sealedLine("its seal is being changed")
		next = "vault operator unseal -migrate, on this node"
	case s.RecoverySeal:
		status = sealedLine(sealName(s) + " has not opened it")
		next = "read this node's log for why; restart it if it was sealed by hand"
	case s.T > 0:
		status = sealedLine(sharesGiven(s))
		runs := format.CountOf(s.T, "time")
		if s.Progress > 0 {
			runs = format.CountOf(s.T-s.Progress, "more time")
		}
		next = "vault operator unseal, " + runs + ", on this node"
	}
	rows := []view.Pair{status, {Key: "next", Value: next, Status: view.GradePlain}}
	if what := whatItIs(s); what != "" {
		rows = append(rows, view.Pair{Key: "vault", Value: what})
	}
	return rows
}

// sealedLine is the status line of a sealed Vault. It opens with Vault's word for
// the state where view.StatusLine would write the grade's, so the grade is declared
// beside it.
func sealedLine(why string) view.Pair {
	value := "sealed"
	if why != "" {
		value += " — " + why
	}
	return view.Pair{Key: view.StatusKey, Value: value, Status: view.GradeFail}
}

// whatItIs is the version of a Vault and its storage, each where it says it: a
// listener set to redact the version answers an empty one.
func whatItIs(s *vaultapi.SealStatusResponse) string {
	var parts []string
	if s.Version != "" {
		parts = append(parts, s.Version)
	}
	if s.StorageType != "" {
		parts = append(parts, plugin.ListedName(s.StorageType)+" storage")
	}
	return strings.Join(parts, " · ")
}
