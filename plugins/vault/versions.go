package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A KV v2 secret is a chain of versions, and the chain is most of what makes
// the engine safe to write to: vault.kv.set never replaces anything, it adds
// a version and keeps the one before. Until this file, rta could add to the
// chain and read its head and nothing else — no way to see how long it was,
// which links were deleted, or to reach back one link after a bad rotation
// without the vault CLI. These are the four operations the metadata
// endpoint offers on the chain, with the safety classes their reversibility
// earns: reading the chain is a Read, hiding and unhiding a version is a
// Write under a grant naming the path, and destroying one — the only
// operation on a secret that nothing undoes — is for a person at a terminal.

// versionsField names versions the way vault.kv.history numbers them. A
// string list rather than an int one so that `1,2` and `--versions 1
// --versions 2` both work; parseVersions is where a word that is not a
// number is refused.
func versionsField(required bool, help string) plugin.Field {
	return plugin.Field{Name: "versions", Type: plugin.StringSlice, Required: required, Help: help}
}

func parseVersions(req plugin.Request) ([]int, *view.Error) {
	raw := req.StringSlice("versions")
	out := make([]int, 0, len(raw))
	for _, r := range raw {
		for _, part := range strings.Split(r, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			n, err := strconv.Atoi(part)
			if err != nil || n < 1 {
				return nil, view.Errorf("vault.kv.version.invalid", "%q is not a version number", part).
					WithHint(nextCall(req, "vault.kv.history", inMount(req, req.String("path"))...) + " numbers them, from 1").
					WithInput("versions")
			}
			out = append(out, n)
		}
	}
	return out, nil
}

func versionWords(versions []int) string {
	if len(versions) == 0 {
		return "the current version"
	}
	words := make([]string, len(versions))
	for i, v := range versions {
		words[i] = strconv.Itoa(v)
	}
	if len(words) == 1 {
		return "version " + words[0]
	}
	return "versions " + strings.Join(words, ", ")
}

// standing refuses a call on versions of a secret that would do nothing: a path
// that holds no secret, a version that is not there, and, for a call that leaves
// a destroyed one as it was, a version that is destroyed.
//
// **Vault does not say.** It passes over each of them and answers as it does for
// a version it acted on, so "brought back version 1" was said of data nothing
// brings back, and a mistyped path was deleted with a receipt. The chain is read
// first, which is what vault.kv.history reads and at the same tier.
//
// Only what the chain says refuses the call. A token may write here and not read
// the metadata, and then the call is made, as it was before this looked.
func standing(ctx context.Context, client *vaultapi.Client, req plugin.Request, id string, versions []int, destroyedToo bool) *view.Error {
	mount, path := req.String("mount"), req.String("path")
	meta, err := client.KVv2(mount).GetMetadata(ctx, path)
	if err != nil {
		verr := classify(err, req)
		if verr.Code != "vault.notfound" {
			return nil
		}
		if v1 := withoutVersions(ctx, client, req); v1 != nil {
			return v1
		}
		var more []plugin.Arg
		if given := req.StringSlice("versions"); len(given) > 0 {
			more = append(more, plugin.Arg{Name: "versions", Value: given})
		}
		return view.AsError(pathDrawing(ctx, client, req, id, more...).Answer(verr.WithInput("path"), req), verr.Code)
	}
	where := listedPath(mount, path)
	history := nextCall(req, "vault.kv.history", inMount(req, path)...)
	input := "versions"
	if len(versions) == 0 {
		// The current one, which the call names by naming none. A secret whose
		// metadata alone was written has none.
		if meta.CurrentVersion == 0 {
			return view.Errorf("vault.kv.version.notfound", "%s has no version yet", where).
				WithHint(history + " shows the metadata, which is all it holds").WithInput("path")
		}
		versions, input = []int{meta.CurrentVersion}, "path"
	}
	var absent, destroyed []int
	for _, n := range versions {
		switch v, ok := meta.Versions[strconv.Itoa(n)]; {
		case !ok:
			absent = append(absent, n)
		case v.Destroyed && !destroyedToo:
			destroyed = append(destroyed, n)
		}
	}
	switch {
	case len(absent) > 0:
		return view.Errorf("vault.kv.version.notfound", "%s has no %s", where, versionWords(absent)).
			WithHint(history + " lists the versions there are").WithInput(input)
	case len(destroyed) > 0:
		return view.Errorf("vault.kv.version.destroyed", "%s of %s %s destroyed", versionWords(destroyed), where,
			format.Plural(len(destroyed), "is", "are")).
			WithHint("nothing brings a destroyed version's data back; " + history + " says which versions still have theirs").
			WithInput(input)
	}
	return nil
}

func versionTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02T15:04:05Z07:00")
}

// versionState is one word per version, in the order the words outrank each
// other: destroyed is final, deleted is reversible, and current names the
// head of the chain — which can itself be deleted, so it is a suffix rather
// than an alternative.
//
// An older version that is gone was put away by somebody and needs nobody. The
// current one gone is worth a look: whoever reads the path is given nothing, and
// the versions behind it may still hold what they were after.
//
// A deletion has a time to come where delete_version_after is set: Vault writes it
// beside the version as it makes it, and hands the data out until then.
func versionState(v vaultapi.KVVersionMetadata, current int, now time.Time) view.Cell {
	state, until := "", ""
	switch {
	case v.Destroyed:
		state = "destroyed"
	case v.DeletionTime.After(now):
		until = " until " + versionTime(v.DeletionTime)
	case !v.DeletionTime.IsZero():
		state = "deleted " + versionTime(v.DeletionTime)
	}
	switch {
	case v.Version == current && state != "":
		return view.Status(state+", current", view.GradeWarn)
	case v.Version == current:
		return view.Status("current"+until, view.GradeOK)
	case state != "":
		return view.Status(state, view.GradeInfo)
	}
	return view.Status("kept"+until, view.GradePlain)
}

// vault.kv.history is Read, like vault.kv.list: it is the shape of the chain
// and never a link of it, since no version's data is fetched. The structured
// equivalent of `vault kv metadata get`.
func kvHistoryCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "vault.kv.history",
		Summary:  "A secret's versions — which is current, which are deleted or destroyed — never values",
		Keywords: []string{"versions", "audit", "rollback", "metadata"},
		Examples: []plugin.Example{
			{Title: "the versions of one secret", Inputs: map[string]any{"path": "app/database"}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Every version the engine still knows about, when each was written, and whether " +
			"it is the current one, deleted (hidden, and vault.kv.undelete brings it back) or " +
			"destroyed (gone). The shape of the chain and never a link of it: no version's data " +
			"is fetched. The count is how many earlier values vault.kv.get's `version` can still " +
			"reach.",
		// From the page and not from a row of it: a version is one of a list of
		// numbers to vault.kv.undelete, which no key fills from a row, and a row
		// holds no path.
		Actions: []plugin.Action{
			{Key: "v", Label: "reveal", Target: "vault.kv.get", Source: plugin.ActionSelf, Confirm: true},
			{Key: "u", Label: "undelete", Target: "vault.kv.undelete", Source: plugin.ActionSelf},
		},
		Run: runKVHistory,
	}, mountField(), pathField("the secret's path within the mount"))
}

func runKVHistory(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		meta, err := client.KVv2(req.String("mount")).GetMetadata(ctx, req.String("path"))
		if err != nil {
			return nil, notThere(ctx, client, req, "vault.kv.history", classify(err, req))
		}
		// The map's keys are the numbers; the values do not carry their own.
		versions := make([]vaultapi.KVVersionMetadata, 0, len(meta.Versions))
		for key, v := range meta.Versions {
			if n, err := strconv.Atoi(key); err == nil {
				v.Version = n
			}
			versions = append(versions, v)
		}
		sort.Slice(versions, func(i, j int) bool { return versions[i].Version < versions[j].Version })
		// The number and the RFC 3339 time are kinds whose text is already their
		// value, so the host reads both from the rows.
		t := view.Table{Columns: []view.Column{
			{Name: "Version", Kind: view.KindNumber},
			{Name: "Created", Kind: view.KindTimestamp},
			{Name: "State", Kind: view.KindStatus},
		}}
		now := time.Now()
		for _, v := range versions {
			t.Add(view.Plain(strconv.Itoa(v.Version)), view.Plain(versionTime(v.CreatedTime)), versionState(v, meta.CurrentVersion, now))
		}
		t.Total = len(t.Rows)
		// The mount's own limit is in its configuration, which a token that reads this
		// secret's metadata may well not read.
		limit := "10, unless the mount sets its own"
		if meta.MaxVersions > 0 {
			limit = strconv.Itoa(meta.MaxVersions)
		}
		about := view.KeyValue{Pairs: []view.Pair{
			{Key: "current", Value: strconv.Itoa(meta.CurrentVersion)},
			{Key: "versions", Value: strconv.Itoa(len(versions))},
			{Key: "max versions", Value: limit},
			{Key: "updated", Value: versionTime(meta.UpdatedTime)},
		}}
		return view.Sections{Items: []view.Section{
			{ID: "versions", Title: "Versions", View: t},
			{ID: "metadata", Title: "Metadata", View: about},
		}}, nil
	})
}

// vault.kv.delete is `vault kv delete`: a soft delete, so it is Write with a
// grant rather than Destructive. It needs the grant vault.kv.set needs, naming
// the path, because hiding the current version is what a reader of that path
// sees as the secret going away.
func kvDeleteCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:      "vault.kv.delete",
		Summary: "Delete a secret's current version, or the versions named — undoable",
		Examples: []plugin.Example{
			{Title: "delete a secret's current version", Inputs: map[string]any{"path": "apps/billing"}},
			{Title: "delete two versions of it", Inputs: map[string]any{"path": "apps/billing", "versions": []string{"2", "3"}}},
		},
		Keywords:   []string{"remove", "soft", "trash"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "path",
		Idempotent: true,
		Description: "A soft delete: the data of the versions named is hidden and vault.kv.undelete " +
			"brings it back — nothing here is destroyed. With no `versions`, the current version. " +
			"The metadata and every other version stay, so vault.kv.get still answers for those " +
			"and vault.kv.history lists the deleted ones as deleted. It needs a grant naming the " +
			"path, because hiding the current version is what a reader of that path sees as the " +
			"secret going away.",
		Run: runKVDelete,
	}, mountField(), pathField("the secret's path within the mount"),
		versionsField(false, "version numbers written as text, [\"2\", \"3\"], as vault.kv.history lists them; none means the current version"))
}

func runKVDelete(ctx context.Context, req plugin.Request) (view.View, error) {
	versions, verr := parseVersions(req)
	if verr != nil {
		return nil, verr
	}
	where := listedPath(req.String("mount"), req.String("path"))
	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would delete %s of %s — hidden, and vault.kv.undelete brings it back",
			versionWords(versions), where)}, nil
	}
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		if verr := standing(ctx, client, req, "vault.kv.delete", versions, false); verr != nil {
			return nil, verr
		}
		kv := client.KVv2(req.String("mount"))
		var err error
		if len(versions) == 0 {
			err = kv.Delete(ctx, req.String("path"))
		} else {
			err = kv.DeleteVersions(ctx, req.String("path"), versions)
		}
		if err != nil {
			return nil, classify(err, req)
		}
		return view.Text{Body: fmt.Sprintf("deleted %s of %s — %s brings it back",
			versionWords(versions), where, req.Surface().CapabilityName("vault.kv.undelete"))}, nil
	})
}

func kvUndeleteCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:      "vault.kv.undelete",
		Summary: "Bring back deleted versions of a secret",
		Examples: []plugin.Example{
			{Title: "bring back one deleted version", Inputs: map[string]any{"path": "apps/billing", "versions": []string{"3"}}},
		},
		Keywords:   []string{"restore", "recover", "trash", "rollback"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "path",
		Idempotent: true,
		Description: "The other half of vault.kv.delete: the versions named become readable again, " +
			"exactly as they were. A destroyed version cannot come back this way or any other; " +
			"vault.kv.history says which is which before you ask.",
		Flash: true,
		Run:   runKVUndelete,
	}, mountField(), pathField("the secret's path within the mount"),
		versionsField(true, "version numbers written as text, [\"2\", \"3\"], as vault.kv.history lists them"))
}

func runKVUndelete(ctx context.Context, req plugin.Request) (view.View, error) {
	versions, verr := parseVersions(req)
	if verr != nil {
		return nil, verr
	}
	where := listedPath(req.String("mount"), req.String("path"))
	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would bring back %s of %s", versionWords(versions), where)}, nil
	}
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		if verr := standing(ctx, client, req, "vault.kv.undelete", versions, false); verr != nil {
			return nil, verr
		}
		if err := client.KVv2(req.String("mount")).Undelete(ctx, req.String("path"), versions); err != nil {
			return nil, classify(err, req)
		}
		return view.Text{Body: fmt.Sprintf("brought back %s of %s", versionWords(versions), where)}, nil
	})
}

func kvDestroyCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:        "vault.kv.destroy",
		HumanOnly: true,
		Summary:   "Destroy versions of a secret for good, for a person at a terminal",
		Examples: []plugin.Example{
			{Title: "destroy two versions for good", Inputs: map[string]any{"path": "apps/billing", "versions": []string{"2", "3"}}},
		},
		Keywords: []string{"purge", "wipe", "permanent", "erase"},
		// Destructive for the --yes gate: this is the one operation on a
		// secret that nothing undoes, and vault.kv.set's whole safety story
		// is that the version before is still there.
		Safety:     plugin.Destructive,
		Idempotent: true,
		Description: "The versions named are gone: the data is erased and the chain keeps only the " +
			"fact that a version of that number existed. **Refuses MCP outright**, on the reasoning " +
			"vault.snapshot states from the other side — vault.kv.delete hides a version and takes " +
			"a grant because undelete undoes it; nothing undoes this, so no grant can name what it " +
			"costs. vault.kv.history shows what you are about to lose.",
		Run: runKVDestroy,
	}, mountField(), pathField("the secret's path within the mount"),
		versionsField(true, "version numbers written as text, [\"2\", \"3\"], as vault.kv.history lists them"))
}

func runKVDestroy(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := humanOnly(req, "vault.kv.destroy",
		"destroying a version is the one operation on a secret nothing undoes — vault.kv.delete "+
			"hides one and takes a grant naming the path; this takes the person"); verr != nil {
		return nil, verr
	}
	versions, verr := parseVersions(req)
	if verr != nil {
		return nil, verr
	}
	where := listedPath(req.String("mount"), req.String("path"))
	if req.DryRun {
		return view.Text{Body: fmt.Sprintf("would destroy %s of %s — the data erased, nothing brings it back",
			versionWords(versions), where)}, nil
	}
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		if verr := standing(ctx, client, req, "vault.kv.destroy", versions, true); verr != nil {
			return nil, verr
		}
		if err := client.KVv2(req.String("mount")).Destroy(ctx, req.String("path"), versions); err != nil {
			return nil, classify(err, req)
		}
		return view.Text{Body: fmt.Sprintf("destroyed %s of %s", versionWords(versions), where)}, nil
	})
}
