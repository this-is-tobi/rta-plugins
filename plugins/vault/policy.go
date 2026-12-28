package main

import (
	"context"
	"encoding/json"
	"sort"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Policies stay Read the way builtin/kv's kv.recipients does (public keys, not
// secrets): a policy names paths and capabilities, never a secret value.
func policyListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "vault.policy.list",
		Title:      "Policies",
		Summary:    "Every ACL policy defined on this Vault",
		Keywords:   []string{"acl", "permissions", "rbac", "hcl"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Names, not rules — vault.policy.get shows one policy's own document. A " +
			"policy names paths and capabilities, not secret values, so neither call needs a grant.",
		Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "vault.policy.get", Source: plugin.ActionRow,
			Bare: true}},
		Run: runPolicyList,
	})
}

func runPolicyList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		names, err := client.Sys().ListPoliciesWithContext(ctx)
		if err != nil {
			return nil, classify(err, req)
		}
		return policyTable(names), nil
	})
}

// policyTable is the policy names Vault listed, sorted, one to a row. A policy
// is named by whoever may write one, so each is a view.Name: a name holding an
// escape sequence or a newline is drawn quoted, one that reads as itself as it
// is, and either is valued as the name itself, which is what enter on a row
// hands vault.policy.get. Read off the drawing, the quoted spelling showed
// another policy, one anybody allowed to write a policy can name that way.
func policyTable(names []string) view.Table {
	sort.Strings(names)
	t := view.Table{Columns: []view.Column{{Name: "Name", Kind: view.KindName}}}
	for _, n := range names {
		t.Add(view.Name(n))
	}
	t.Total = len(t.Rows)
	return t
}

func policyGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "vault.policy.get",
		Summary:    "One policy's own rules, as HCL",
		Keywords:   []string{"acl", "permissions", "rbac", "hcl"},
		Safety:     plugin.Read,
		Idempotent: true,
		Run:        runPolicyGet,
	}, plugin.Field{Name: "name", Type: plugin.String, Positional: true, Required: true,
		Help: "the policy's name, as vault.policy.list shows it",
		Live: true, Suggest: suggestPolicies})
}

func runPolicyGet(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		rules, err := client.Sys().GetPolicyWithContext(ctx, req.String("name"))
		if err != nil {
			return nil, classify(err, req)
		}
		if rules == "" {
			refusal := view.Errorf("vault.policy.notfound", "no policy named %q", req.String("name")).
				WithHint(nextCall(req, "vault.policy.list") + " shows what exists").WithInput("name")
			return nil, policyDrawing(ctx, client, req).Answer(refusal, req)
		}
		// Vault takes a policy in either and gives it back as it was written.
		language := "hcl"
		if json.Valid([]byte(rules)) {
			language = "json"
		}
		return view.Text{Body: rules, Syntax: language}, nil
	})
}

// policyDrawing answers vault.policy.get's refusal that no policy goes by the
// name it was given, when the name is vault.policy.list's drawing of one that
// does, with the call on that policy (plugin.Drawing).
//
// The look reads the decoded name's rules and keeps nothing of them. It tells
// the caller nothing new: vault.policy.list shows every policy's name, and
// this call reads any policy's rules, both at the read tier with no grant.
func policyDrawing(ctx context.Context, client *vaultapi.Client, req plugin.Request) plugin.Drawing {
	return plugin.Drawing{
		Code: "vault.policy.notfound", Input: "name", What: "policy",
		Exists: func(name string) bool {
			// Decoded here, so keptInPlace never saw it.
			if inPlace(plugin.Field{Name: "name", Required: true}, name) != nil {
				return false
			}
			rules, err := client.Sys().GetPolicyWithContext(ctx, name)
			return err == nil && rules != ""
		},
		Retry: func(name string) string {
			return spelledCall(req, "vault.policy.get", plugin.Arg{Name: "name", Value: name, Positional: true})
		},
	}
}
