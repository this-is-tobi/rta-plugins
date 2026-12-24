package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// wrapSetCapability and wrapGetCapability are the answer to
// "share a secret within your own infra": Vault's native response-wrapping
// (sys/wrapping/wrap) as a single-use, TTL'd cubbyhole token, a thin
// pass-through rather than a new transport — it reaches only someone who can
// already reach this Vault deployment. That is "share within your infra",
// not "send to anybody", which would need a different transport entirely.
//
// No Scope on wrap.set: it wraps whatever data it is handed rather than
// acting on a record that already exists, so there is nothing to name one
// grant against the way vault.kv.get names a path.
func wrapSetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "vault.wrap.set",
		Summary:    "Wrap data into a single-use, TTL'd token",
		Keywords:   []string{"cubbyhole", "share", "handoff", "onetime", "response-wrapping"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Idempotent: false,
		Description: "The recipient calls vault.wrap.get with the token this returns, once — " +
			"Vault destroys the cubbyhole the instant it is read, by anyone, so a second read (an " +
			"eavesdropper, a retry) gets nothing. `ttl` is a duration such as 5m, and it bounds how " +
			"long the token waits unread.",
		Run: runWrapSet,
	}, dataField(),
		plugin.Field{Name: "ttl", Type: plugin.Duration, Config: "wrap.set.ttl", Default: "5m", Min: "1s", Suggest: suggestWrapTTL,
			Help: "how long the token stays valid, unread — not the data's own lifetime"})
}

// suggestWrapTTL offers the windows a wrapping token is usually given.
//
// Only a floor bounds them: a ttl of zero is Vault's way to ask for no wrapping
// at all, and how long a token may wait at most is for the server and its
// policies to say.
func suggestWrapTTL(context.Context, plugin.Request) []string {
	return []string{
		"60s\thanded over immediately",
		"5m\tthe default",
		"30m\tpasted into another terminal",
		"1h\tsent to somebody",
		"24h\tthe longest worth using for a hand-off",
	}
}

func runWrapSet(ctx context.Context, req plugin.Request) (view.View, error) {
	data, verr := dataFields(req.Surface(), req.StringSlice("data"))
	if verr != nil {
		return nil, verr
	}
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		ttl := req.Duration("ttl")
		// Wrapping mints a live single-use token in a real cubbyhole and this
		// prints it, so a preview that went through would hand out the
		// credential it was meant to be rehearsing — and burn a use of it.
		// vault.wrap.get already previews rather than consuming; this is the
		// same rule on the other half of the pair.
		if req.DryRun {
			return view.Text{Body: fmt.Sprintf("would wrap %s into a single-use token valid for %s",
				format.CountOf(len(data), "field"), plugin.FormatDuration(ttl))}, nil
		}
		// Go's own spelling, 36h0m0s for 1d12h: the header is read by a parser that
		// takes a day alone and refuses it beside anything else, and knows no week.
		client.SetWrappingLookupFunc(func(operation, path string) string { return ttl.String() })
		secret, err := client.Logical().WriteWithContext(ctx, "sys/wrapping/wrap", data)
		if err != nil {
			return nil, classify(err, req)
		}
		if secret == nil {
			return nil, noAnswer(req, "the wrap")
		}
		if secret.WrapInfo == nil {
			return nil, view.Errorf("vault.wrap.failed", "%s did not wrap the response", reached(req))
		}
		return view.KeyValue{Pairs: []view.Pair{
			{Key: "token", Value: secret.WrapInfo.Token},
			{Key: "ttl", Value: plugin.FormatDuration(time.Duration(secret.WrapInfo.TTL) * time.Second)},
		}}, nil
	})
}

func wrapGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "vault.wrap.get",
		Summary:    "Unwrap a single-use token, once",
		Keywords:   []string{"cubbyhole", "redeem", "receive", "handoff"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		// No Scope, and the token is the reason. A scope is written into the
		// grant file, printed by `rta grant list` and offered as a shell
		// completion, so scoping on a live single-use credential put it in
		// all three. It could not work either: a value that differs on every
		// call names a grant covering one call that has already happened by
		// the time anybody could issue it. vault.wrap.set next door had
		// already reasoned this out for the other half of the pair — "this
		// wraps whatever data it is handed rather than acting on a record
		// that already exists, so there is nothing to name one grant
		// against". Validate now refuses the combination outright.
		Idempotent: false,
		Description: "Consumes the token: a second call against the same token gets Vault's own " +
			"\"wrapping token is not valid or does not exist\" refusal, from Vault itself rather " +
			"than anything this plugin tracks. A dry run does not spend the one read this token " +
			"has: it asks Vault for the creation time, path and TTL instead, without the payload.\n\n" +
			"What comes back is whatever was wrapped: the fields of a secret, the token a login gave, " +
			"or a credential with the lease it ends with.",
		Run: runWrapGet,
	}, plugin.Field{Name: "wrapping-token", Type: plugin.Secret, Positional: true, Piped: true,
		Help: "the token vault.wrap.set returned — not the Vault token this plugin logs in with; " +
			"white space round it is dropped"})
}

func runWrapGet(ctx context.Context, req plugin.Request) (view.View, error) {
	// Never sent on empty: the library unwraps the token rta logs in with where
	// it is given none.
	token, verr := trimmed(wrapGetCapability(), "wrapping-token", req)
	if verr != nil {
		return nil, verr
	}
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		if req.DryRun {
			secret, err := client.Logical().WriteWithContext(ctx, "sys/wrapping/lookup",
				map[string]interface{}{"token": token})
			if err != nil {
				return nil, naming(classify(err, req), "wrapping-token", "vault.badrequest")
			}
			if secret == nil {
				return nil, noAnswer(req, "the lookup of the wrapping token")
			}
			kv := view.KeyValue{}
			keys := []string{"creation_path", "creation_time", "creation_ttl"}
			sort.Strings(keys)
			for _, k := range keys {
				if v, ok := secret.Data[k]; ok {
					value := cell(v)
					// The path the wrapped call was made at: for a wrapped read, the
					// path of the secret, which is a name its caller chose.
					if k == "creation_path" {
						value = nameCell(v)
					}
					kv.Pairs = append(kv.Pairs, view.Pair{Key: k, Value: value})
				}
			}
			return kv, nil
		}

		// A token that is spent, or never was, is Vault's 400 "wrapping token
		// is not valid or does not exist", to the lookup above and to this.
		secret, err := client.Logical().UnwrapWithContext(ctx, token)
		if err != nil {
			return nil, naming(classify(err, req), "wrapping-token", "vault.badrequest")
		}
		if secret == nil {
			return nil, noAnswer(req, "the unwrap")
		}
		pairs := unwrapped(secret)
		if len(pairs) == 0 {
			return nil, noAnswer(req, "the unwrap")
		}
		return view.KeyValue{Pairs: pairs}, nil
	})
}

// unwrapped is the lines of the answer a wrapping token held.
//
// Vault wraps any answer, and two of them keep beside the data what the call was
// made for: a login the token it gave, and a credential Vault issued the lease it
// ends with. Shown the data alone, a wrapped login was an empty page and the one
// read of it was spent. The lines have the names the vault CLI gives them, which
// no field of a secret is likely to have.
func unwrapped(secret *vaultapi.Secret) []view.Pair {
	pairs := storedFields(secret.Data)
	if secret.LeaseID != "" {
		pairs = append(pairs,
			view.Pair{Key: "lease_id", Value: plugin.ListedName(secret.LeaseID)},
			view.Pair{Key: "lease_duration", Value: lasting(secret.LeaseDuration)},
			view.Pair{Key: "lease_renewable", Value: cell(secret.Renewable)})
	}
	if auth := secret.Auth; auth != nil {
		policies := make([]string, len(auth.Policies))
		for i, name := range auth.Policies {
			policies[i] = plugin.ListedName(name)
		}
		pairs = append(pairs,
			view.Stored("token", auth.ClientToken),
			view.Pair{Key: "token_accessor", Value: auth.Accessor},
			view.Pair{Key: "token_policies", Value: strings.Join(policies, ", "), Status: view.StatusPlain},
			view.Pair{Key: "token_duration", Value: lasting(auth.LeaseDuration)},
			view.Pair{Key: "token_renewable", Value: cell(auth.Renewable)})
	}
	return pairs
}

// lasting is a duration Vault gave in seconds, whose 0 is no end and not one
// that has come.
func lasting(seconds int) string {
	if seconds == 0 {
		return "does not expire"
	}
	return format.Duration(time.Duration(seconds) * time.Second)
}
