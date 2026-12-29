package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// kube.serviceaccount.provision/.list/.revoke: minting a narrow, short-lived
// Kubernetes identity for an AI agent, instead of handing it the operator's
// own ambient kubeconfig — the same shape rta already gives a Postgres
// password (kept out of an agent's hands entirely) applied to the one
// credential type that has to be minted fresh rather than merely withheld.
//
// See the plan's "What changed from the original sketch" for why this does
// not write into rta's own kv store or read a grant's TTL: neither is
// reachable from a plugin process, and the shape here — return the result to
// the operator's own terminal, or write it to a file they name — is what
// keys.backup already established for exactly this situation.

// minTokenTTL and maxTokenTTL match the Kubernetes TokenRequest API's own
// hardcoded bounds, 600 and 2^32 seconds — not a policy this or any particular
// cluster chose. Every standard distribution's API server rejects a --duration
// outside them outright: "may not specify a duration less than 10 minutes",
// confirmed directly against a real cluster rather than assumed. Declared on the
// input, so the host refuses such a ttl before any cluster write — without it,
// the ServiceAccount/Role/RoleBinding get created and only the token mint
// fails, leaving a partial provision the operator has to notice and clean up.
//
// Inside them a cluster may have a ceiling of its own, and that one is found out
// from the token: it is clamped without a word (grantedExpiry).
const (
	minTokenTTL = "10m"
	maxTokenTTL = "49710d"
)

// meantNamespace is the namespace a revoke is meant for, which the row of a listing knows
// and revoke's own `namespace` cannot be told by one: that input is the operator's, so that a
// grant naming one identity does not reach its namesake elsewhere. This one chooses nothing.
// A call whose namespace turns out to be another is refused, so whoever may make the call may
// state it.
const meantNamespace = "in-namespace"

func serviceAccountCapabilities() []plugin.Capability {
	return []plugin.Capability{
		cap(plugin.Capability{
			ID:        "kube.serviceaccount.provision",
			HumanOnly: true,
			Summary:   "Mint a scoped ServiceAccount, Role and token for an agent to use",
			Keywords:  []string{"rbac", "token", "credentials", "privilege", "access"},
			Examples: []plugin.Example{
				{Title: "a read-only token for an agent, good for a quarter of an hour", Inputs: map[string]any{"name": "agent-ro", "namespace": "production", "grant": []string{"kube.pod.list", "kube.event.list"}, "ttl": "15m"}},
			},
			// HumanOnly, and Write with no NeedsGrant or Scope, the way
			// keys.backup is declared. HumanOnly is what keeps this out of an
			// agent's tool list altogether: before the flag existed the
			// capability was advertised and then refused by Run, and under
			// the one-gate model an advertised Write costs a grant first —
			// the operator would have been asked to consent to a call that
			// was always going to be refused. NeedsGrant is left off for the
			// same reason. The SurfaceMCP check in Run stays because a plugin
			// binary travels to whichever rta is installed, and a host older
			// than 0.11.0 does not read the flag.
			//
			// One consequence worth being explicit about: this combination
			// means no CLI/TUI confirmation prompt either — that prompt is
			// wired strictly to Safety == Destructive in this codebase, which
			// this capability deliberately is not. keys.add accepts the same
			// tradeoff for a locally-written file; this accepts it for a
			// capability that creates live, network-visible cluster objects —
			// still gated by "you are a person at this operator's terminal",
			// the same bar every other ungated CLI action in rta accepts.
			Safety: plugin.Write,
			Description: "Creates a ServiceAccount, a Role built from exactly the grants named in " +
				"`grant` (nothing broader — an unmapped name refuses the whole request rather than " +
				"silently granting less than asked), a RoleBinding, and a token scoped to `ttl`. " +
				"A grant is either a kube.* capability ID (what that capability reads) or a bare " +
				"word naming a cluster permission for whatever client the minted identity is " +
				"handed to: logs, workloads, services, and — the one write — rollout, which " +
				"carries patch on workloads and is meant for environments where changing what runs " +
				"is acceptable. Returns the assembled kubeconfig — to the terminal, or to `out`, " +
				"which refuses an existing file unless `force` says to replace it. Refuses to run " +
				"anywhere but a person's own CLI/TUI: an agent must never be able to mint its own " +
				"parallel credential. There is no link enforced between `ttl` and any `grant.allow` " +
				"TTL issued elsewhere — matching them is the operator's convention to keep, not " +
				"something this checks.",
			Inputs: []plugin.Field{
				{Name: "name", Type: plugin.String, Positional: true, Required: true,
					Help: "name for the new ServiceAccount, Role and RoleBinding (all three share it)"},
				{Name: "namespace", Short: "n", Type: plugin.String, Required: true, Config: "namespace",
					// Live for nsFields' reason: this Suggest contacts the
					// cluster, so it answers a deliberate completion press
					// only, never a keystroke.
					Help: "namespace to provision the identity in",
					Live: true, Suggest: suggestNamespaces},
				{Name: "grant", Type: plugin.StringSlice, Required: true,
					// Options rather than Suggest: rulesFor fails closed on
					// anything outside the table, so the set really is closed
					// — and computing it from the table keeps the picker, the
					// validation and the enforcement one list.
					Options: provisionableNames(),
					Help:    "what the identity may do: a kube.* capability ID, or logs, workloads, services, rollout — repeatable"},
				{Name: "ttl", Type: plugin.Duration, Config: "serviceaccount.provision.ttl", Required: true,
					Min: minTokenTTL, Max: maxTokenTTL,
					Help: "how long the minted token should last, such as 15m, 1h30m or 2d"},
				{Name: "out", Type: plugin.Path, Local: true,
					Help: "write the kubeconfig to this file (0600) instead of printing it"},
				{Name: "force", Type: plugin.Bool, Local: true,
					Help: "replace `out`'s file if it already exists"},
			},
			Run: runServiceAccountProvision,
		}),
		cap(plugin.Capability{
			ID:       "kube.serviceaccount.list",
			Title:    "Service accounts",
			Summary:  "ServiceAccounts this plugin has provisioned, and whether they look expired",
			Keywords: []string{"rbac", "tokens", "expired", "agents"},
			Description: "Only ServiceAccounts carrying provision's own label — not every " +
				"ServiceAccount in the namespace. A minted token cannot be queried directly (Kubernetes " +
				"does not persist a TokenRequest token as an object), so \"expired\" here is computed " +
				"from the `ttl` and issue time provision recorded as annotations at mint time — a " +
				"best-effort estimate, not a live check against the API server. " + namespaceWords,
			Safety:     plugin.Read,
			Idempotent: true,
			Scope:      "namespace",
			// The key opens the page that asks. The row hands its namespace on as
			// the one the call is meant for and not as the one it is made in,
			// which is Local and which no row fills.
			Actions: []plugin.Action{{Key: "x", Label: "revoke", Target: "kube.serviceaccount.revoke", Source: plugin.ActionRow,
				Seed: map[string]string{"name": "Name", meantNamespace: "Namespace"}}},
			Run: runServiceAccountList,
		}, nsFields()...),
		cap(plugin.Capability{
			ID:       "kube.serviceaccount.revoke",
			Summary:  "Delete a provisioned ServiceAccount, Role and RoleBinding",
			Keywords: []string{"rbac", "token", "cleanup", "remove"},
			// Destructive, MCP-reachable, no SurfaceMCP refusal: the opposite
			// of provision on purpose. Revoking takes access away rather than
			// minting it, and Destructive already forces the ordinary
			// consent/grant gate regardless of NeedsGrant — the same pattern
			// net.hosts.rm and resolver.set already use for a destructive
			// local mutation. Scope is the ServiceAccount name, so a grant to
			// revoke one provisioned identity does not cover another.
			Safety:     plugin.Destructive,
			NeedsGrant: true,
			Scope:      "name",
			Description: "A TokenRequest bearer token has no independent early-revocation API — it " +
				"stays valid until its own `ttl` runs out, regardless of anything rta does. Deleting the " +
				"ServiceAccount is what invalidates every token minted against it immediately, and " +
				"because provision never reuses one ServiceAccount across grants, this always means " +
				"\"this one identity\", never \"every agent's access at once\". Refuses to touch " +
				"anything not carrying provision's own label, so this cannot be used to delete an " +
				"unrelated ServiceAccount that happens to share a name. Tolerates any of the three " +
				"objects already being gone (a previous partial provision, or a previous revoke run " +
				"twice) rather than refusing on the first missing piece.",
			Inputs: []plugin.Field{
				// Live, as namespace is: a cluster read answers a press, not a
				// keystroke.
				{Name: "name", Type: plugin.String, Positional: true, Required: true,
					Help: "the ServiceAccount to revoke",
					Live: true, Suggest: suggestProvisionedAccounts},
				// Local: Scope covers "name" alone, so a caller-settable
				// namespace would let a grant to revoke one identity reach
				// the identically-named ServiceAccount in a namespace the
				// grant never named — the label check above guards against
				// deleting an unrelated object, not against which namespace
				// an MCP caller may point the Destructive delete at.
				{Name: "namespace", Short: "n", Type: plugin.String, Required: true, Config: "namespace",
					Local: true,
					// Live for nsFields' reason: a cluster read answers a
					// press, not a keystroke.
					Help: "namespace it was provisioned in",
					Live: true, Suggest: suggestMeantNamespace},
				{Name: meantNamespace, Type: plugin.String,
					Help: "act only if this is the namespace the call is for"},
			},
			Run: runServiceAccountRevoke,
		}),
	}
}

// validatedIdentity reads and checks name/namespace, the two fields every
// capability in this file requires.
func validatedIdentity(req plugin.Request) (name, namespace string, verr *view.Error) {
	name = strings.TrimSpace(req.String("name"))
	if verr = checkName("serviceaccount", name); verr != nil {
		return "", "", verr.WithInput("name")
	}
	if name == "" {
		return "", "", view.Errorf("kube.serviceaccount.name.empty", "name the ServiceAccount").WithInput("name")
	}
	namespace = strings.TrimSpace(req.String("namespace"))
	if verr = checkName("namespace", namespace); verr != nil {
		return "", "", verr.WithInput("namespace")
	}
	if namespace == "" {
		return "", "", view.Errorf("kube.serviceaccount.namespace.empty", "name the namespace").WithInput("namespace")
	}
	return name, namespace, nil
}

func runServiceAccountProvision(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.Surface() == plugin.SurfaceMCP {
		return nil, view.Refusef("kube.serviceaccount.mcp",
			"minting a Kubernetes identity is not available over MCP").
			WithHint("run this from the CLI or TUI — an agent must never be able to mint its own parallel credential")
	}

	name, namespace, verr := validatedIdentity(req)
	if verr != nil {
		return nil, verr
	}

	// Go's own spelling wherever it leaves this process, 36h0m0s for 1d12h:
	// kubectl reads --duration with Go's parser, which has no day, and so does an
	// older version of this plugin the annotation that lists it.
	ttl := req.Duration("ttl")
	asked := plugin.FormatDuration(ttl)

	rules, verr := rulesFor(req.Surface(), req.StringSlice("grant"))
	if verr != nil {
		return nil, verr.WithInput("grant")
	}

	// selectionOf reads "namespace" itself, the same field validatedIdentity
	// already checked — s.Namespace is that same validated value.
	s, verr := selectionOf(req)
	if verr != nil {
		return nil, verr
	}

	// **Checked here, before the first cluster write, and again at the write
	// itself.** The second check is the race-free one — O_EXCL is what
	// guarantees an existing file is never replaced — but on its own it fires
	// only after the ServiceAccount, Role, RoleBinding and token have all been
	// created, so pointing --out at a path that already exists would burn a
	// name, leave three objects behind, and discard a freshly minted token
	// that cannot be recovered. That is the same shape as minting against a
	// too-short --ttl, which the input's own bounds refuse for the same reason.
	//
	// So this is not a duplicate of the O_EXCL below: it is the difference
	// between refusing and refusing *cheaply*.
	out := strings.TrimSpace(req.String("out"))
	force := req.Bool("force")
	if out != "" && !force {
		if _, err := os.Stat(plugin.ExpandHome(out)); err == nil {
			return nil, view.Errorf("kube.serviceaccount.out.exists",
				"%s already exists", plugin.ExpandHome(out)).
				WithHint("name a path that does not exist yet, or pass " + req.Surface().InputName("force") + " to replace it — " +
					"checked before anything was created on the cluster").WithInput("out")
		}
	}

	// The kubeconfig handed over at the end is assembled from what this machine's own says of the
	// cluster, so that is read first, for the reason --out is looked at above: where it says
	// nothing, four calls have been made for a token nobody is given. Every call is held to the
	// context this one reading found current, as onOneCluster holds the others.
	rawCfg, verr := readRawClusterConfig(ctx, s.sf)
	if verr != nil {
		return nil, verr
	}
	coords, verr := coordinatesFor(rawCfg, s)
	if verr != nil {
		return nil, verr
	}
	s = s.heldTo(req, rawCfg.CurrentContext)

	if req.DryRun {
		return dryRunProvision(s, name, rules, asked), nil
	}

	labels := provisionLabels()
	now := time.Now().UTC()

	sa := serviceAccountManifest{
		APIVersion: "v1", Kind: "ServiceAccount",
		Metadata: objectMeta{
			Name: name, Namespace: namespace, Labels: labels,
			Annotations: map[string]string{
				"rta.dev/ttl":       ttl.String(),
				"rta.dev/issued-at": now.Format(time.RFC3339),
			},
		},
	}
	// Refused rather than reused: `create` fails on a name that already
	// exists, which is what makes "never shared" real rather than aspirational
	// — an operator who reuses a name gets a clear collision error, not a
	// silently-modified existing identity.
	if verr := createManifest(ctx, s, sa); verr != nil {
		return nil, verr.WithHint("if this failed partway through a previous attempt, " +
			revokeCall(s, name, namespace) + " cleans up whatever it left behind")
	}

	role := roleManifest{
		APIVersion: "rbac.authorization.k8s.io/v1", Kind: "Role",
		Metadata: objectMeta{Name: name, Namespace: namespace, Labels: labels},
		Rules:    rules,
	}
	if verr := createManifest(ctx, s, role); verr != nil {
		return nil, verr.WithHint("the ServiceAccount was created but the Role was not — " +
			revokeCall(s, name, namespace) + " cleans it up")
	}

	rb := roleBindingManifest{APIVersion: "rbac.authorization.k8s.io/v1", Kind: "RoleBinding"}
	rb.Metadata = objectMeta{Name: name, Namespace: namespace, Labels: labels}
	rb.RoleRef.APIGroup = "rbac.authorization.k8s.io"
	rb.RoleRef.Kind = "Role"
	rb.RoleRef.Name = name
	rb.Subjects = []struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	}{{Kind: "ServiceAccount", Name: name, Namespace: namespace}}
	if verr := createManifest(ctx, s, rb); verr != nil {
		return nil, verr.WithHint("the ServiceAccount and Role were created but the RoleBinding was not — " +
			revokeCall(s, name, namespace) + " cleans up both")
	}

	tokenOut, verr := run(ctx, s.sf, s.args("create", "token", name, "--duration="+ttl.String())...)
	if verr != nil {
		return nil, verr.WithHint("the ServiceAccount, Role and RoleBinding were created but no token " +
			"was minted — " + revokeCall(s, name, namespace) + " cleans up all three")
	}
	token := strings.TrimSpace(string(tokenOut))

	kubeconfigYAML, verr := assembleKubeconfig(coords, name, namespace, token)
	if verr != nil {
		return nil, verr
	}

	grantedExpiry := "unknown — could not read the token's own expiry"
	if exp, ok := tokenExpiry(token); ok {
		grantedExpiry = exp.Format(time.RFC3339)
		if exp.Sub(now) < ttl {
			// The cluster's own service-account-max-token-expiration clamped
			// the request silently — the token itself is the only place that
			// shows up, so surface it rather than let --ttl's promise stand
			// unchallenged. The TUI's name for the input already carries its
			// article, "the ttl box", and the CLI's is the bare flag.
			input := "the " + req.Surface().InputName("ttl")
			if req.Surface() == plugin.SurfaceTUI {
				input = req.Surface().InputName("ttl")
			}
			grantedExpiry += " (shorter than " + input +
				" requested — this cluster's own token expiry ceiling clamped it)"
		}
	}

	summary := view.KeyValue{Pairs: []view.Pair{
		{Key: "serviceaccount", Value: name},
		{Key: "namespace", Value: namespace},
		{Key: "on", Value: s.cluster()},
		{Key: "granted", Value: strings.Join(req.StringSlice("grant"), ", ")},
		{Key: "requested ttl", Value: asked},
		{Key: "actual token expiry", Value: grantedExpiry},
	}}

	if out == "" {
		return view.Sections{Items: []view.Section{
			{ID: "summary", Title: "summary", View: summary},
			{ID: "kubeconfig", Title: "kubeconfig", View: view.Text{Body: kubeconfigYAML, Syntax: "yaml"}},
		}}, nil
	}

	// plugin.ExpandHome, not the raw --out: the shell expands an unquoted ~ and
	// not a quoted one, and --out is exactly the flag somebody quotes. What that
	// costs here is worse than a wrong-looking path — `--out ~` wrote a bearer
	// token to a file literally named "~" in whatever directory the operator was
	// standing in, at mode 0600, a credential nobody would think to look for,
	// where naming the home directory earns the refusal that writing a file over
	// a directory deserves.
	path := plugin.ExpandHome(out)
	// 0750, not 0755: this directory is created to hold a bearer token, and
	// nothing outside the operator's own account has business listing it. The
	// file itself is 0600 either way — this narrows the path to it.
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, view.Errorf("kube.serviceaccount.out.unwritable", "creating %s: %v", filepath.Dir(path), err).WithInput("out")
	}
	if verr := writeKubeconfig(req.Surface(), path, []byte(kubeconfigYAML), force); verr != nil {
		return nil, verr.WithInput("out")
	}
	summary.Pairs = append(summary.Pairs, view.Pair{Key: "wrote kubeconfig to", Value: path})
	return summary, nil
}

// revokeCall is the revoke that cleans up what a provision left behind,
// spelled as the surface reading the hint makes the call: the identity by
// its name, and the namespace it was made in as the input revoke declares —
// on the CLI --namespace, which is a flag here and never kubectl's -n.
// Provision refuses MCP, so the reader is a person at a terminal or in the
// TUI, and revoke's namespace being Local keeps nothing from them.
//
// The profile and the context too, whenever the provision had them
// (Request.ReachArgs). A revoke without them reads the current context, which
// is another cluster whenever the provision was pointed elsewhere — where the
// objects left behind are not, and where a provisioned identity of the same
// name, carrying the label revoke checks for, may well be.
func revokeCall(s selection, name, namespace string) string {
	args := append([]plugin.Arg{
		{Name: "name", Value: name, Positional: true},
		{Name: "namespace", Value: namespace},
	}, s.reach...)
	return "`" + s.sf.Call("kube.serviceaccount.revoke", args...) + "`"
}

// accountsCall is the listing of the identities provisioned in namespace, in the cluster the
// call that names it was made in.
func accountsCall(s selection, namespace string) string {
	args := append([]plugin.Arg{{Name: "namespace", Value: []string{namespace}}}, s.reach...)
	return "`" + s.sf.Call("kube.serviceaccount.list", args...) + "`"
}

// dryRunProvision describes what would be created, and where, before any cluster call —
// including the token mint, which is why this branches ahead of everything
// in runServiceAccountProvision rather than only around the final write, the
// way cert.pem's --out dry-run does: every step here is a mutation, not just
// the last one.
func dryRunProvision(s selection, name string, rules []policyRule, ttl string) view.View {
	ruleLines := make([]string, len(rules))
	for i, r := range rules {
		ruleLines[i] = strings.Join(r.APIGroups, ",") + "/" + strings.Join(r.Resources, ",") +
			": " + strings.Join(r.Verbs, ",")
	}
	return view.Text{Body: "would create ServiceAccount/Role/RoleBinding " + name + " in namespace " +
		s.Namespace + " on " + s.cluster() + ", mint a token valid for " + ttl + ", and return the assembled kubeconfig.\n\n" +
		"Role rules:\n  " + strings.Join(ruleLines, "\n  ")}
}

// createManifest JSON-encodes obj and hands it to `kubectl create -f -`.
// create, not apply: this plugin never wants "update the existing thing
// with this name", it wants "fail loudly if something with this name is
// already here" — see the ServiceAccount collision comment above.
func createManifest(ctx context.Context, s selection, obj any) *view.Error {
	body, err := json.Marshal(obj)
	if err != nil {
		return view.Errorf("kube.serviceaccount.encode", "building the manifest: %v", err)
	}
	_, verr := runStdin(ctx, s.sf, body, s.args("create", "-f", "-")...)
	return verr
}

// provisionedSAItem is the shape read back for kube.serviceaccount.list —
// only what the annotations provision itself wrote need reading.
type provisionedSAItem struct {
	Metadata struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		CreationTimestamp time.Time         `json:"creationTimestamp"`
		Annotations       map[string]string `json:"annotations"`
	} `json:"metadata"`
}

// fetchProvisionedAccounts reads the ServiceAccounts carrying provision's own
// label, which is the set list reports and the only set revoke will act on.
func fetchProvisionedAccounts(ctx context.Context, s selection) ([]provisionedSAItem, *view.Error) {
	raw, verr := run(ctx, s.sf, s.args("get", "serviceaccounts",
		"-l", provisionedByLabel+"="+provisionedByValue, "-o", "json")...)
	if verr != nil {
		return nil, verr
	}
	var sas list[provisionedSAItem]
	if err := json.Unmarshal(raw, &sas); err != nil {
		return nil, view.Errorf("kube.unreadable", "kubectl's answer for serviceaccounts could not be read: %v", err)
	}
	return sas.Items, nil
}

// suggestProvisionedAccounts completes revoke's name with the ServiceAccounts
// provision made.
//
// Only the labelled ones, because revoke refuses any other: offering every
// ServiceAccount would offer targets that fail. Narrowed to the namespace when
// one is already given and across every namespace when not, since the name
// box comes before the namespace box and the answer to the second should not
// be a precondition of completing the first. Across namespaces the namespace
// is the entry's description, so two accounts of the same name are told apart.
//
// Like suggestNamespaces it reads the context and the namespace directly and
// not through selectionOf, which refuses combinations a completion should
// answer through, and it is silent on any failure.
func suggestProvisionedAccounts(ctx context.Context, req plugin.Request) []string {
	s := selection{
		Context:   strings.TrimSpace(req.String("context")),
		Namespace: strings.TrimSpace(req.String("namespace")),
		sf:        req.Surface(),
	}
	if checkName("context", s.Context) != nil || checkName("namespace", s.Namespace) != nil {
		return nil
	}
	s.AllNS = s.Namespace == ""
	items, verr := fetchProvisionedAccounts(ctx, s)
	if verr != nil {
		return nil
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Metadata.Name != items[j].Metadata.Name {
			return items[i].Metadata.Name < items[j].Metadata.Name
		}
		return items[i].Metadata.Namespace < items[j].Metadata.Namespace
	})
	names := make([]string, 0, len(items))
	for _, item := range items {
		if s.AllNS {
			names = append(names, item.Metadata.Name+"\t"+item.Metadata.Namespace)
		} else {
			names = append(names, item.Metadata.Name)
		}
	}
	return names
}

// suggestMeantNamespace completes revoke's namespace with the one the call is for, where a row
// has said it, since any other would be refused, and with the cluster's namespaces where none
// has.
func suggestMeantNamespace(ctx context.Context, req plugin.Request) []string {
	if meant := strings.TrimSpace(req.String(meantNamespace)); meant != "" {
		return []string{meant}
	}
	return suggestNamespaces(ctx, req)
}

func runServiceAccountList(ctx context.Context, req plugin.Request) (view.View, error) {
	l, verr := listingOf(req)
	if verr != nil {
		return nil, verr
	}
	items, unread, verr := readListing(ctx, l, fetchProvisionedAccounts)
	if verr != nil {
		return nil, verr
	}

	// Named on the rows of one namespace too, for the reason whereColumn gives,
	// where every row says the same: there it is the first thing a line too
	// short does without.
	inNamespace := view.Column{Name: "Namespace"}
	if !l.wide() {
		inNamespace.Priority = 1
	}
	t := view.Table{Columns: []view.Column{
		inNamespace, {Name: "Name", Role: view.RoleTitle}, {Name: "Age"}, {Name: "TTL"}, {Name: "Status", Kind: view.KindStatus},
	}}
	for _, item := range items {
		ttlStr := item.Metadata.Annotations["rta.dev/ttl"]
		issuedStr := item.Metadata.Annotations["rta.dev/issued-at"]
		status := "unknown — not stamped at provision time"
		if ttlStr != "" && issuedStr != "" {
			if ttl, err := plugin.ParseDuration(ttlStr); err == nil {
				ttlStr = plugin.FormatDuration(ttl)
				if issued, err := time.Parse(time.RFC3339, issuedStr); err == nil {
					// The state first and the doubt after it: a status is graded
					// and read by the word it leads with, and "likely" was both
					// states' word, drawn in neither's colour.
					if time.Now().After(issued.Add(ttl)) {
						status = "expired (likely)"
					} else {
						status = "active (likely)"
					}
				}
			}
		}
		t.Rows = append(t.Rows, []string{
			item.Metadata.Namespace, item.Metadata.Name, age(item.Metadata.CreationTimestamp), ttlStr, status,
		})
	}
	t.Total = len(t.Rows)
	t = withEmpty(t, "no ServiceAccounts provisioned in "+l.scopeWords()+" — "+
		req.Surface().CapabilityName("kube.serviceaccount.provision")+" makes one")
	return withUnread(t, unread, 1), nil
}

func runServiceAccountRevoke(ctx context.Context, req plugin.Request) (view.View, error) {
	name, namespace, verr := validatedIdentity(req)
	if verr != nil {
		return nil, verr
	}
	// selectionOf reads "namespace" itself, the same field validatedIdentity
	// already checked — s.Namespace is that same validated value.
	s, verr := selectionOf(req)
	if verr != nil {
		return nil, verr
	}
	if meant := strings.TrimSpace(req.String(meantNamespace)); meant != "" && meant != namespace {
		input, next := "namespace", revokeCall(s, name, meant)+" is the call for that one"
		if req.Surface() == plugin.SurfaceMCP {
			input, next = meantNamespace, "which namespace it acts in is the operator's to set"
		}
		return nil, view.Errorf("kube.serviceaccount.namespace.other",
			"this call is for %q in namespace %q, and the one it was given is %q", name, meant, namespace).
			WithHint("nothing was changed: " + next).WithInput(input)
	}

	if s, verr = onOneCluster(ctx, req, s); verr != nil {
		return nil, verr
	}
	raw, verr := run(ctx, s.sf, s.args("get", "serviceaccount", name, "-o", "json")...)
	if verr != nil {
		if verr.Code == "kube.notfound" {
			return nil, view.Errorf("kube.serviceaccount.notfound",
				"no ServiceAccount named %q in namespace %q", name, namespace).
				WithHint(accountsCall(s, namespace) + " lists the ones provisioned there").WithInput("name")
		}
		return nil, verr
	}
	var sa struct {
		Metadata struct {
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &sa); err != nil {
		return nil, view.Errorf("kube.unreadable", "reading %s: %v", name, err)
	}
	if sa.Metadata.Labels[provisionedByLabel] != provisionedByValue {
		return nil, view.Errorf("kube.serviceaccount.notprovisioned",
			"%q was not created by kube.serviceaccount.provision", name).
			WithHint("this only deletes ServiceAccounts it minted itself — remove an unrelated one with plain kubectl")
	}
	if req.DryRun {
		return view.Text{Body: "would delete ServiceAccount/Role/RoleBinding " + name +
			" in namespace " + namespace + " on " + s.cluster() + " — every token minted against it would stop working immediately"}, nil
	}

	// The ServiceAccount's own label was just checked above, but the Role and
	// RoleBinding sharing its name were not — a real gap a review caught: this
	// deleted them by bare name with no ownership check of their own. Reached
	// in practice by provision's own recovery hint (a failed create of one of
	// these, e.g. a name collision with something this plugin never made,
	// tells the operator to run this exact revoke to clean up) — which would
	// otherwise have deleted the unrelated object it collided with. Checked
	// per-object now, and skipped rather than deleted when it exists but is
	// not this plugin's, the same refusal the ServiceAccount itself already
	// gets, just not escalated to a hard failure: the ServiceAccount — the
	// object that actually matters for "every token stops working" — still
	// gets deleted either way.
	var gone, absent, skipped []string
	for _, kind := range []string{"RoleBinding", "Role"} {
		exists, owned, verr := ownedByProvision(ctx, s, strings.ToLower(kind), name)
		if verr != nil {
			return nil, verr
		}
		switch {
		case !exists:
			absent = append(absent, kind)
			continue
		case !owned:
			skipped = append(skipped, strings.ToLower(kind))
			continue
		}
		gone = append(gone, kind)
		if _, verr := run(ctx, s.sf, s.args("delete", strings.ToLower(kind), name)...); verr != nil && verr.Code != "kube.notfound" {
			return nil, verr
		}
	}
	if _, verr := run(ctx, s.sf, s.args("delete", "serviceaccount", name)...); verr != nil && verr.Code != "kube.notfound" {
		return nil, verr
	}

	body := "revoked " + name + " in namespace " + namespace + " on " + s.cluster() +
		" — its ServiceAccount is gone, and every token minted against it stops working immediately"
	if len(gone) > 0 {
		body += "; its " + strings.Join(gone, " and ") + format.Plural(len(gone), " is", " are") + " gone too"
	}
	// A provision that stopped part way never made them, and its hint is this call.
	if len(absent) > 0 {
		body += "; there was no " + strings.Join(absent, " or ") + " of its name"
	}
	if len(skipped) > 0 {
		body += ".\n\nLeft alone: " + strings.Join(skipped, " and ") + " named " + name +
			format.Plural(len(skipped), " exists but was", " exist but were") +
			" not created by kube.serviceaccount.provision, so this did not touch " + format.Plural(len(skipped), "it", "them")
	}
	return view.Text{Body: body}, nil
}

// ownedByProvision reports whether the named object exists, and whether it
// carries this plugin's own provisioning label. The two are told apart because
// the caller says something else of each: one that is not there is nobody's, and
// one that is and has no label is somebody's.
func ownedByProvision(ctx context.Context, s selection, kind, name string) (exists, owned bool, verr *view.Error) {
	raw, verr := run(ctx, s.sf, s.args("get", kind, name, "-o", "json")...)
	if verr != nil {
		if verr.Code == "kube.notfound" {
			return false, false, nil
		}
		return false, false, verr
	}
	var obj struct {
		Metadata struct {
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false, false, view.Errorf("kube.unreadable", "reading %s/%s: %v", kind, name, err)
	}
	return true, obj.Metadata.Labels[provisionedByLabel] == provisionedByValue, nil
}

// writeKubeconfig puts the minted credential at path, refusing to replace
// whatever is already there unless the operator said to.
//
// **Refusing is the majority rule for a credential in this tree**, not a
// preference: pg's backup, vault's snapshot, s3's object and download, and
// kv's crypt all open their --out O_EXCL and refuse. cert.pem overwrites, and
// is the reason this originally did too — but cert.pem writes a public
// certificate, which is not the same kind of thing as a bearer token. The file
// a silent overwrite destroys here is most often a working kubeconfig, and by
// the time this runs the ServiceAccount backing the new token already exists
// on the cluster, so the mistake is not recoverable by re-running: that name
// is taken now.
//
// --force follows net.resolver.set's own `force` field rather than inventing a
// spelling for the same idea. Forcing goes through writeAtomically so that
// replacing is still all-or-nothing; refusing does not need to, because
// O_EXCL's guarantee is that there was nothing to lose.
func writeKubeconfig(sf plugin.Surface, path string, data []byte, force bool) *view.Error {
	if force {
		if err := writeAtomically(path, data, 0o600); err != nil {
			return view.Errorf("kube.serviceaccount.out.unwritable", "writing %s: %v", path, err)
		}
		return nil
	}
	// 0600 at creation rather than chmod'd after, so there is no instant where
	// the file holds a token at a wider mode. Not cert.pem's 0644: a
	// certificate is public by design, a bearer token is not.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return view.Errorf("kube.serviceaccount.out.exists", "%s already exists", path).
			WithHint("name a path that does not exist yet, or pass " + sf.InputName("force") + " to replace it")
	}
	if err != nil {
		return view.Errorf("kube.serviceaccount.out.unwritable", "creating %s: %v", path, err)
	}
	// Closed here and not deferred, the way writeAtomically below already
	// does it. What this file holds is a bearer token, and a Close that
	// fails after a clean Write is a token that is short its last bytes —
	// unusable, under a path the operator was told was written, at a moment
	// when the ServiceAccount backing it already exists on the cluster.
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return view.Errorf("kube.serviceaccount.out.unwritable", "writing %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		return view.Errorf("kube.serviceaccount.out.unwritable", "finishing %s: %v", path, err)
	}
	return nil
}

// writeAtomically is internal/atomicfile.Write, restated here because this
// plugin is its own Go module and cannot import an internal package, however
// small. The tilde rule that used to be restated alongside it no longer is:
// that one the SDK exports, as plugin.ExpandHome.
//
// Worth the duplication rather than a plain os.WriteFile, which truncates
// before it writes. --out is frequently an existing kubeconfig, and a
// truncating write that fails partway leaves the operator with neither the
// credential they just minted nor the one that was there before — at a moment
// when the ServiceAccount backing the new token already exists on the cluster,
// so the failure is not even recoverable by re-running. Temp-file-plus-rename
// makes the file either wholly old or wholly new, and never a half-written
// credential another process can read.
//
// No Sync, matching atomicfile's own measured decision: rename already covers
// a dying process, and surviving power loss is not what this is protecting.
func writeAtomically(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("creating a temporary file in %s: %w", dir, err)
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writing %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", tmp.Name(), err)
	}
	// Chmod before the rename, never after: the window where a credential sits
	// at the temp file's own mode is the window this is closing.
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		return fmt.Errorf("setting permissions on %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}
