package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// mountField is shared by every capability that talks to a KV v2 engine.
// Vault's own `vault kv` CLI defaults to "secret" because `vault server -dev`
// mounts one there, not because every real deployment does — a production
// Vault routinely has several KV mounts under different names, so this is a
// Field with that default rather than a literal baked into the path.
func mountField() plugin.Field {
	// Local: a grant's Scope covers "path" only, not the mount — so an
	// MCP-settable mount would let a grant on vault.kv.get app/db-password
	// authorize the identical path in a mount the grant never named.
	return plugin.Field{Name: "mount", Type: plugin.String, Default: "secret", Config: "kv-mount",
		Local: true, Help: "the KV v2 secrets engine's mount path", Live: true, Suggest: suggestMounts("kv")}
}

// listedEntry is a name Vault's LIST answered, as a person reads it in a row or
// a tree label: a name that reads as itself as it is, and one that does not
// quoted with its characters written out.
//
// **The "/" that marks a folder stays outside the quotes.** It is Vault's
// marker and not part of the name, and vault.kv.list's description tells a
// reader to look for a name that ends in it: quoted whole, a folder holding an
// escape sequence ended in a quotation mark and read as a secret.
func listedEntry(name string) string {
	if folder, ok := strings.CutSuffix(name, "/"); ok {
		return plugin.ListedName(folder) + "/"
	}
	return plugin.ListedName(name)
}

// entryCell is an entry of a LIST answer as a row of vault.kv.list holds it:
// drawn as listedEntry draws it, and valued as Vault listed it, the "/" of a
// folder included. A secret and a folder may share a name — `app` beside
// `app/` — and the slash is all a program reading the value has to tell which
// of the two a row is.
func entryCell(name string) view.Cell {
	c := view.Name(name)
	c.Text = listedEntry(name)
	return c
}

// listedPath is where a call reached in the mount, as a sentence names it: the
// path is whatever its caller typed, and over MCP that is an agent.
func listedPath(mount, path string) string { return plugin.ListedName(mount + "/" + path) }

func pathField(help string) plugin.Field {
	return plugin.Field{Name: "path", Type: plugin.String, Positional: true, Required: true, Help: help,
		Live: true, Suggest: suggestPaths}
}

// inMount is the arguments that name path in the mount this call read, for a
// call handed on to its reader: the path, and off MCP the mount beside it.
//
// **The call on a path reads whichever mount it names.** Without the mount, a
// call made with `--mount kv` handed on the call on the same path in the
// mount the configuration names, or in "secret": another engine's secret, or
// nothing. The mount goes in whatever it was, since nothing here tells one
// typed from one the configuration filled in, and given again it is the same
// call spelled longer. Over MCP the mount is Local and the bridge drops one
// an agent sends, so the call an agent is handed reads the configured mount,
// which is the one this call read.
func inMount(req plugin.Request, path string) []plugin.Arg {
	args := []plugin.Arg{{Name: "path", Value: path, Positional: true}}
	if req.Surface() != plugin.SurfaceMCP {
		args = append(args, plugin.Arg{Name: "mount", Value: req.String("mount")})
	}
	return args
}

// pathDrawing answers capability id's refusal that nothing is at the path it
// was given, when the path is a list's drawing of one the mount does hold,
// with the call on that path (plugin.Drawing). The drawing may stand after a
// folder as well as alone: a folder's listing draws its entries without the
// folder, so the path a reader builds from one is the folder, a slash and the
// entry as the row drew it.
//
// The look reads the decoded path's metadata, which carries no data. It tells
// the caller nothing new: vault.kv.list shows every name in the mount and
// vault.kv.history every path's metadata, both at the read tier with no
// grant, and the call it hands on needs what the call on the drawing needed
// for its own — for vault.kv.get, the grant naming that path.
//
// more is what the call says beside the path, which the one handed on needs as
// well.
func pathDrawing(ctx context.Context, client *vaultapi.Client, req plugin.Request, id string, more ...plugin.Arg) plugin.Drawing {
	return plugin.Drawing{
		Code: "vault.notfound", Input: "path", What: "path", After: "/",
		Exists: func(name string) bool {
			// The name is decoded here and no input, so keptInPlace never saw it: a
			// drawing whose name holds a step spells none itself.
			if inPlace(pathField(""), name) != nil {
				return false
			}
			_, err := client.KVv2(req.String("mount")).GetMetadata(ctx, name)
			return err == nil
		},
		Retry: func(name string) string { return spelledCall(req, id, append(inMount(req, name), more...)...) },
	}
}

// kvListRoot is where a KV mount is listed from: the path LIST is sent to, to
// which a folder's path is appended.
//
// **A v2 mount keeps its names under <mount>/metadata, and a v1 mount keeps
// them at <mount> itself.** Both listings assumed v2, and a v1 mount answers a
// LIST of metadata/ with a 404 that the client turns into an empty result with
// no error: ten secrets read as "0 secrets", and the check for a mount that
// does not exist did not fire because the mount does. Worse, a v1 mount with a
// folder called metadata is answered, with the wrong names. So the mount is
// asked what it is before it is listed, as the vault CLI does, and the
// version is read from the options it reports: 1, or none at all, is v1.
//
// A mount that cannot be asked about is listed as v2, which is what it was
// before and what the plugin's other KV capabilities speak: a token that may
// list a mount and not look it up, or a Vault without the endpoint, must not
// be told its mount is gone for it. Asked once per call, by whoever starts the
// listing, so a walk of two hundred folders pays one request for it.
func kvListRoot(ctx context.Context, client *vaultapi.Client, mount string) string {
	if isV1(ctx, client, mount) {
		return mount
	}
	return mount + "/metadata"
}

// isV1 is what the mount answers to that question, and false for one that does not.
func isV1(ctx context.Context, client *vaultapi.Client, mount string) bool {
	secret, err := client.Logical().ReadWithContext(ctx, "sys/internal/ui/mounts/"+mount)
	if err != nil || secret == nil {
		return false
	}
	options, present := secret.Data["options"]
	if !present {
		return false
	}
	version := ""
	if m, ok := options.(map[string]interface{}); ok {
		version, _ = m["version"].(string)
	}
	return version == "" || version == "1"
}

// withoutVersions refuses a call that speaks KV v2 on a mount of v1, by the same question
// as the listings.
//
// **A v1 mount takes any path.** A new version of <path> was written there as a secret of
// its own at data/<path>, and the answer, which names no version, was read as nothing at
// that path: a refusal of a write that was made, to where nobody looks for it. So a write
// asks first, as the vault CLI does, and every other call once it has found nothing.
func withoutVersions(ctx context.Context, client *vaultapi.Client, req plugin.Request) *view.Error {
	mount := req.String("mount")
	if !isV1(ctx, client, mount) {
		return nil
	}
	return view.Errorf("vault.kv.mount.v1", "%s on %s is a KV v1 mount, which keeps no versions of a secret",
		plugin.ListedName(mount), reached(req)).
		WithHint(req.Surface().CapabilityName("vault.kv.list") + " lists what it holds; only a v2 mount is read and " +
			"written here, and the vault command's own `vault kv` does both on either").
		WithInput("mount")
}

// notThere is the answer to a path where a call that speaks KV v2 found nothing: the
// mount's, where it has no versions at all, or the path's.
func notThere(ctx context.Context, client *vaultapi.Client, req plugin.Request, id string, verr *view.Error) error {
	if verr.Code == "vault.notfound" {
		if v1 := withoutVersions(ctx, client, req); v1 != nil {
			return v1
		}
	}
	return pathDrawing(ctx, client, req, id).Answer(naming(verr, "path", "vault.notfound"), req)
}

// vault.kv.list is Read for the line builtin/kv's kv.list and kv.get already
// draw: names describe where secrets live, and only a read of a secret's data
// is a disclosure.
func kvListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "vault.kv.list",
		Title:    "Secrets",
		Summary:  "List secret names at a path — never values",
		Keywords: []string{"ls", "secrets", "paths", "folders"},
		Examples: []plugin.Example{
			{Title: "the secrets under a path", Inputs: map[string]any{"path": "app/"}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Names only, never values — vault.kv.get is where a secret's data is. A name " +
			"ending in \"/\" is itself a path, one level further to list. A KV v1 mount is listed " +
			"as well as a v2 one; the capabilities that read or write a secret speak v2 only.",
		Run: runKVList,
	}, mountField(),
		plugin.Field{Name: "path", Type: plugin.String, Positional: true, Default: "",
			Help: "list under this path; empty lists the mount's root",
			Live: true, Suggest: suggestPaths})
}

// unknownMount tells the two answers apart that Vault gives as one.
//
// **A LIST against a mount that does not exist is a 404, and the client turns
// a 404 into an empty result with no error** — the identical value an
// existing mount holding nothing produces. So a mount named `homleab` where
// the Vault has `homelab` printed an empty table and a tree saying "0
// secrets", and the operator reads their own typo as the secrets having gone
// missing. There is nothing in the answer to notice, which is what makes it
// worth a second request: the failure is silent, and silence about a
// secret store is the wrong kind.
//
// Asked only once a listing has come back empty, so the ordinary path costs
// no extra round trip.
//
// **Silent when sys/mounts cannot be read, and that is the important half.**
// A token allowed to list one mount and not to enumerate the engines is an
// ordinary least-privilege setup — the policy a CI role gets — and turning
// its honest empty listing into "no such mount" would be inventing a failure
// out of a permission. The same rule the completion helpers hold: unable to
// tell means say nothing.
func unknownMount(ctx context.Context, client *vaultapi.Client, req plugin.Request) *view.Error {
	mount := req.String("mount")
	mounts, err := client.Sys().ListMountsWithContext(ctx)
	if err != nil {
		return nil //nolint:nilerr // the silence is the point, and the doc comment says why: a token that may list a mount but not enumerate the engines must not have its empty listing turned into "no such mount"
	}
	var kv []string
	for path, m := range mounts {
		if m.Type == "kv" {
			kv = append(kv, strings.TrimSuffix(path, "/"))
		}
	}
	if slices.Contains(kv, mount) {
		return nil
	}
	sort.Strings(kv)
	hint := "this Vault has no KV mount at all"
	if len(kv) > 0 {
		listed := make([]string, len(kv))
		for i, m := range kv {
			listed[i] = plugin.ListedName(m)
		}
		hint = "its KV mounts are: " + strings.Join(listed, ", ")
	}
	return view.Errorf("vault.kv.mount.unknown",
		"%s has no KV mount named %q", reached(req), mount).WithHint(hint).WithInput("mount")
}

func runKVList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		root := kvListRoot(ctx, client, req.String("mount"))
		secret, err := client.Logical().ListWithContext(ctx, root+"/"+req.String("path"))
		if err != nil {
			return nil, classify(err, req)
		}
		t := view.Table{Columns: []view.Column{{Name: "Name", Kind: view.KindName}}}
		if secret != nil {
			if keys, ok := secret.Data["keys"].([]interface{}); ok {
				names := make([]string, 0, len(keys))
				for _, k := range keys {
					if s, ok := k.(string); ok {
						names = append(names, s)
					}
				}
				sort.Strings(names)
				for _, n := range names {
					t.Add(entryCell(n))
				}
			}
		}
		t.Total = len(t.Rows)
		if t.Total == 0 {
			if verr := unknownMount(ctx, client, req); verr != nil {
				return nil, verr
			}
			t.Empty = "nothing under " + listedPath(req.String("mount"), req.String("path"))
		}
		return t, nil
	})
}

// vault.kv.get is Write+NeedsGrant, the same as builtin/kv's kv.get and for the
// same reason: revealing a secret's plaintext has blast radius even though
// nothing here is modified, and the grant names the path it may read.
func kvGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "vault.kv.get",
		Summary:  "Reveal a secret's current version, or an earlier one",
		Keywords: []string{"read", "secret", "password", "credentials", "fetch"},
		Examples: []plugin.Example{
			{Title: "a secret's current version", Inputs: map[string]any{"path": "app/database"}},
			{Title: "an earlier version of it", Inputs: map[string]any{"path": "app/database", "version": 2}},
		},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "path",
		Idempotent: true,
		// Declared, so the host says in the agent's tool text that the stored
		// value comes back and becomes part of its context, records the call as
		// a reveal, and names it on the consent card. The grant naming the path
		// is the control, as it was.
		Reveals: true,
		Description: "Returns the secret's plaintext, which is why it needs a grant although nothing " +
			"here is modified. A deleted (but not destroyed) version says so, rather than answering " +
			"with an empty secret that looks the same as one that was never there.",
		Run: runKVGet,
	}, mountField(), pathField("the secret's path within the mount"),
		plugin.Field{Name: "version", Type: plugin.Int, Default: 0, Min: 0,
			Help: "a specific version, as vault.kv.history numbers them; 0 is the current one"})
}

func runKVGet(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		engine := client.KVv2(req.String("mount"))
		var (
			secret *vaultapi.KVSecret
			err    error
		)
		if v := req.Int("version"); v > 0 {
			secret, err = engine.GetVersion(ctx, req.String("path"), v)
		} else {
			secret, err = engine.Get(ctx, req.String("path"))
		}
		if err != nil {
			// The current version not there is the path's to answer for: the
			// mount the hint names beside it is the operator's setting, and the
			// path the box the caller holds. One asked for by number is the
			// path's or the version's, and Vault's answer is the same empty 404
			// for both, so it names neither.
			//
			// And its words say both: "nothing at that path" said only one of
			// them, and the wrong one whenever the path is there and the
			// version is not.
			if v := req.Int("version"); v > 0 {
				verr := classify(err, req)
				if verr.Code == "vault.notfound" {
					if v1 := withoutVersions(ctx, client, req); v1 != nil {
						return nil, v1
					}
					return nil, view.Errorf("vault.notfound", "no version %d at that path on %s, or nothing at the path at all",
						v, reached(req)).
						WithHint(nextCall(req, "vault.kv.history", inMount(req, req.String("path"))...) +
							" lists the versions there are, and fails the same way when the path is not there")
				}
				return nil, verr
			}
			return nil, notThere(ctx, client, req, "vault.kv.get", classify(err, req))
		}
		if secret.Data == nil {
			return view.KeyValue{Pairs: []view.Pair{
				{Key: "status", Value: withoutData(secret.VersionMetadata, req.Surface())},
			}}, nil
		}
		return view.KeyValue{Pairs: storedFields(secret.Data)}, nil
	})
}

// withoutData is why a version was answered without its data, which Vault does alike for
// one that is deleted and one that is destroyed.
func withoutData(v *vaultapi.KVVersionMetadata, sf plugin.Surface) string {
	switch {
	case v != nil && v.Destroyed:
		return fmt.Sprintf("version %d was destroyed — nothing brings its data back", v.Version)
	case v == nil || v.DeletionTime.IsZero():
		return "no data came with this version"
	}
	return fmt.Sprintf("version %d was deleted %s — its data is kept, and %s brings it back",
		v.Version, versionTime(v.DeletionTime), sf.CapabilityName("vault.kv.undelete"))
}

// storedFields is the lines of what a secret holds, in the order of its fields'
// names: a name and a value somebody else wrote, so each line is graded by
// nothing and drawn in the language the value says it is written in.
func storedFields(data map[string]interface{}) []view.Pair {
	names := make([]string, 0, len(data))
	for name := range data {
		names = append(names, name)
	}
	sort.Strings(names)
	pairs := make([]view.Pair, 0, len(names))
	for _, name := range names {
		pairs = append(pairs, view.Stored(plugin.ListedName(name), fieldText(data[name])))
	}
	return pairs
}

// fieldText is what a field of a secret holds, as text. An object or a list is
// the JSON it was written as, without the escapes json.Marshal writes for a web
// page: cell runs a list together for a person to read, and what is stored is
// read by programs, to which "one, two" and two items are not the same.
func fieldText(v interface{}) string {
	switch v.(type) {
	case map[string]interface{}, []interface{}:
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if enc.Encode(v) == nil {
			return strings.TrimSuffix(b.String(), "\n")
		}
	}
	return cell(v)
}

// vault.kv.set carries the overwrite risk builtin/kv's kv.set does, and needs
// the same grant. It always writes a new version rather than merging into the
// current one, which is what makes the earlier one recoverable.
func kvSetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "vault.kv.set",
		Summary:    "Set (or overwrite) a secret",
		Keywords:   []string{"write", "put", "create", "store", "update"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "path",
		Idempotent: false,
		Description: "Always creates a new version holding exactly `data`: the fields of the current " +
			"version are replaced, not merged into. vault.kv.get shows what is there before this " +
			"replaces it, and the version it replaces is kept — read with vault.kv.get's `version` " +
			"until the mount's version limit drops it. A path whose name, or a folder on the way to it, " +
			"opens with a quotation mark is refused, since a list draws another name that way.",
		Run: runKVSet,
	}, mountField(), pathField("the secret's path within the mount"),
		dataField())
}

// quotedPath refuses a path to write a secret at when its name, or a folder on
// the way to it, opens with a quotation mark. It runs before anything is sent,
// a dry run included.
//
// **That spelling is how a list draws another name.** A name that does not
// read as itself is drawn in quotes, as a JSON string, and vault.kv.list draws
// a folder's entries by name, so the path an agent builds from a row is the
// folder, a slash and the entry quotes and all. Written, a path holding such a
// name stands where that path lands: the call reads it in place of the secret
// the row drew, and pathDrawing's answer, which only a refusal gets, never
// comes. Every name of the path is held to it, since pathDrawing reads a
// drawing after any slash. rta's own kv refuses the same keys for the same
// reason.
func quotedPath(req plugin.Request) *view.Error {
	path := req.String("path")
	for name := range strings.SplitSeq(path, "/") {
		if strings.HasPrefix(name, `"`) {
			return view.Errorf("vault.kv.path.quoted",
				"%s holds a name that opens with a quotation mark, which is how a list draws another name",
				listedPath(req.String("mount"), path)).
				WithHint("give a path whose names do not open with one — a list draws a name that does not read " +
					"as itself in quotes, as a JSON string, and a name copied off a list that way is that " +
					"string, decoded").
				WithInput("path")
		}
	}
	return nil
}

func runKVSet(ctx context.Context, req plugin.Request) (view.View, error) {
	if verr := quotedPath(req); verr != nil {
		return nil, verr
	}
	data, verr := dataFields(req.Surface(), req.StringSlice("data"))
	if verr != nil {
		return nil, verr
	}
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		// The field names, never the values: this reports what a write would
		// do, and the values are the caller's own input rather than anything
		// only Vault could tell them.
		if req.DryRun {
			return view.Text{Body: fmt.Sprintf("would set %s with %s — a new version, "+
				"the current one kept", listedPath(req.String("mount"), req.String("path")), format.CountOf(len(data), "field"))}, nil
		}
		if verr := withoutVersions(ctx, client, req); verr != nil {
			return nil, verr
		}
		secret, err := client.KVv2(req.String("mount")).Put(ctx, req.String("path"), data)
		if err != nil {
			return nil, classify(err, req)
		}
		return view.KeyValue{Pairs: []view.Pair{
			{Key: "path", Value: plugin.ListedName(req.String("path"))},
			{Key: "version", Value: cell(secret.VersionMetadata.Version)},
			{Key: "created", Value: secret.VersionMetadata.CreatedTime.Format("2006-01-02T15:04:05Z07:00")},
			{Key: "fields", Value: strconv.Itoa(len(data))},
		}}, nil
	})
}
