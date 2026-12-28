package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Finding a secret in somebody else's Vault is the job, and `vault kv list`
// answers one level at a time.
//
// A name ending in "/" is another path to list, so learning the shape of a
// mount means retyping the path input over and over — which is exactly how a
// person who does not already know where things are gives up and asks a
// colleague. The shape is the thing they are missing, and it is one walk away.

const (
	// maxTreeNodes bounds what comes back. A KV mount can hold a hundred
	// thousand paths, and a tree nobody can read is not a better answer than
	// no tree: this is a map somebody is orienting themselves on, and past a
	// few hundred entries the way to find something is a narrower --path.
	maxTreeNodes = 500
	// maxTreeRequests bounds what goes out, which is the half that costs
	// somebody else money. One LIST per folder, and a deep mount has more
	// folders than a person expects — audit devices record every one of them.
	maxTreeRequests = 200
)

// Read and ungated, like vault.kv.list, and the reason is worth stating
// rather than inherited: this discloses exactly what a caller could already
// have by walking kv.list level by level. Fewer round trips is not a wider
// permission — the safety model classifies by blast radius, and the blast radius of a
// list of names is the same list of names.
//
// What it does change is the record. Two hundred listings become one line in
// the ledger, so an operator reading what an agent did sees "mapped the
// mount" instead of a wall of individual calls, which is the more honest
// summary of what happened.
func kvTreeCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "vault.kv.tree",
		Summary:  "The whole shape of a KV mount in one call — names only",
		Keywords: []string{"hierarchy", "secrets", "structure", "ls"},
		Examples: []plugin.Example{
			{Title: "the whole mount, two levels deep", Inputs: map[string]any{"depth": 2}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "vault.kv.list answers one level at a time, and a name ending in \"/\" is " +
			"another path to list — so learning where anything lives in somebody else's Vault " +
			"means calling it over and over. This walks it once and draws the shape.\n\n" +
			"Names only, never values: vault.kv.get is where a secret's data is. A KV v1 mount is " +
			"mapped as well as a v2 one; the capabilities that read or write a secret speak v2 only.\n\n" +
			"Bounded in both directions, and it says when it stopped. A folder the token may not " +
			"list is marked and stepped over rather than ending the walk — a policy that grants " +
			"part of a mount is the normal case, and the part you can see is still the answer " +
			"you came for.",
		// The versions first, since they are a read and show no value: whether
		// there is anything to reveal, and since when, is most of what a person
		// opens a secret to learn.
		Actions: []plugin.Action{
			{Key: "enter", Label: "versions", Target: "vault.kv.history", Source: plugin.ActionNode, Bare: true},
			{Key: "v", Label: "reveal", Target: "vault.kv.get", Source: plugin.ActionNode, Confirm: true},
		},
		Run: runKVTree,
	}, mountField(),
		plugin.Field{Name: "path", Type: plugin.String, Positional: true, Default: "",
			Help: "start here; empty walks the whole mount",
			Live: true, Suggest: suggestPaths},
		plugin.Field{Name: "depth", Short: "d", Type: plugin.Int, Config: "depth", Default: 4, Min: 1, Max: 20,
			Help: "how many levels to expand"})
}

func runKVTree(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		w := &treeWalk{ctx: ctx, client: client, req: req, mount: req.String("mount")}
		w.root = kvListRoot(ctx, client, w.mount)
		start := strings.Trim(req.String("path"), "/")

		names, err := w.list(start)
		if err != nil {
			// The root is different from every other level: a walk that cannot
			// start has nothing to show, so this is the one listing whose
			// failure is the answer.
			return nil, classify(err, req)
		}
		children := w.expand(start, names, req.Int("depth")-1)
		// A tree of nothing is the same "0 secrets" a missing mount produces,
		// so it asks the same question the listing does.
		if len(children) == 0 {
			if verr := unknownMount(ctx, client, req); verr != nil {
				return nil, verr
			}
		}

		label := w.mount
		if start != "" {
			label += "/" + start
		}
		label = plugin.ListedName(label)
		detail := format.CountOf(w.secrets, "secret")
		if w.folders > 0 {
			detail += ", " + format.CountOf(w.folders, "folder")
		}
		if w.stopped != "" {
			detail += " — " + w.stopped
		}
		return view.Tree{Roots: []view.Node{{
			Label: label, Detail: detail, Children: children,
		}}}, nil
	})
}

// treeWalk carries the budgets and the tally across a recursive walk, so the
// bound is one thing rather than a parameter every level has to remember to
// pass down.
type treeWalk struct {
	ctx    context.Context
	client *vaultapi.Client
	req    plugin.Request
	mount  string
	// root is where the mount is listed from (kvListRoot), asked once for the
	// walk.
	root string

	requests int
	nodes    int
	secrets  int
	folders  int
	// stopped names the bound that was reached, in the words the operator
	// needs to do something about it. Empty means the walk finished.
	stopped string
}

func (w *treeWalk) list(path string) ([]string, error) {
	w.requests++
	p := w.root
	if path != "" {
		p += "/" + path
	}
	secret, err := w.client.Logical().ListWithContext(w.ctx, p)
	if err != nil {
		return nil, err
	}
	if secret == nil {
		return nil, nil
	}
	raw, _ := secret.Data["keys"].([]interface{})
	names := make([]string, 0, len(raw))
	for _, k := range raw {
		if s, ok := k.(string); ok {
			names = append(names, s)
		}
	}
	sort.Strings(names)
	return names, nil
}

// expand turns one level's names into nodes, recursing into folders while
// there is depth and budget left.
func (w *treeWalk) expand(parent string, names []string, depth int) []view.Node {
	var out []view.Node
	for _, name := range names {
		if w.nodes >= maxTreeNodes {
			w.stopped = fmt.Sprintf("stopped at %d paths; narrow it with %s", maxTreeNodes, w.req.Surface().ArgumentName("path"))
			return append(out, view.Node{Label: "…", Detail: w.stopped})
		}
		w.nodes++
		full := name
		if parent != "" {
			full = parent + "/" + name
		}
		if !strings.HasSuffix(name, "/") {
			w.secrets++
			leaf := view.Node{Label: listedEntry(name)}
			// The capabilities the keys on a leaf open speak v2, so a name in a
			// v1 mount, which is listed from the mount itself, opens nothing.
			if w.root != w.mount {
				leaf.Ref = full
			}
			out = append(out, leaf)
			continue
		}

		w.folders++
		folder := strings.TrimSuffix(full, "/")
		node := view.Node{Label: listedEntry(name)}
		switch {
		case !areNames(folder):
			// The names are the server's, and one that is a step has the next
			// listing made somewhere else: in another engine, or in this folder
			// again until the depth runs out.
			node.Detail = "not expanded — this is no name a folder can have"
		case depth <= 0:
			node.Detail = "not expanded — raise " + w.req.Surface().InputName("depth")
		case w.requests >= maxTreeRequests:
			w.stopped = fmt.Sprintf("stopped after %d listings; narrow it with %s", maxTreeRequests,
				w.req.Surface().ArgumentName("path"))
			node.Detail = "not expanded — " + w.stopped
		default:
			children, err := w.list(folder)
			if err != nil {
				// **Marked and stepped over, not fatal.** A token whose policy
				// covers part of a mount is the ordinary case in a shared
				// Vault, and ending the walk at the first folder it may not
				// read would turn "here is the half you can see" into nothing
				// at all. The reason is the classified one, so a denial and an
				// engine that is not KV read differently.
				node.Detail = classify(err, w.req).Message
				break
			}
			node.Children = w.expand(folder, children, depth-1)
		}
		out = append(out, node)
	}
	return out
}
