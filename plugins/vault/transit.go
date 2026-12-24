package main

import (
	"context"
	"encoding/base64"
	"fmt"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// transitMountField mirrors mountField for the transit engine, whose
// deployments name it "transit" far more consistently than KV mounts settle
// on "secret" — still a Field, not a literal, for the deployment that
// renamed it.
func transitMountField() plugin.Field {
	// Local for the same reason as vault/kv.go's mountField: Scope covers
	// "key" only, not the mount, so a caller-settable mount would let a
	// grant reach the identical key name in a mount it never named.
	return plugin.Field{Name: "mount", Type: plugin.String, Default: "transit", Config: "transit-mount",
		Local: true, Help: "the transit secrets engine's mount path", Live: true, Suggest: suggestMounts("transit")}
}

// vault.transit.encrypt is Write and needs no grant naming a key, and not
// Read+NeedsGrant like vault.kv.get: nothing is revealed that the caller did
// not hand over — the plaintext is theirs, only the ciphertext comes back —
// but the key material is materially used to produce it, which is what keeps
// this off Read. gpg.sign's design draws the same distinction for a
// signature: no key exposure, real use.
func transitEncryptCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "vault.transit.encrypt",
		Summary:    "Encrypt caller-supplied plaintext with a Vault-managed key",
		Keywords:   []string{"cipher", "kms", "protect", "encryption"},
		Safety:     plugin.Write,
		Idempotent: false,
		Description: "Nothing is revealed that the caller did not already hand over — the plaintext " +
			"is theirs, only the ciphertext comes back — but the key is used to produce it, which " +
			"is why this needs a grant. The key itself never leaves Vault. The ciphertext is the " +
			"`vault:v1:...` text vault.transit.decrypt takes back.",
		Run: runTransitEncrypt,
	}, transitMountField(),
		plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true,
			Help: "the transit key's name", Live: true, Suggest: suggestTransitKeys},
		// Secret, not Text. The whole point of handing something to
		// transit.encrypt is that it is worth encrypting, so the plaintext
		// is a credential by construction — and Text is not Sensitive, so it
		// was written verbatim into the sealed agent log on every MCP call
		// and into the completion shortlist from a terminal. The mask costs
		// nothing here: nothing completes a value nobody has typed before.
		//
		// Piped, since an argument is in the shell's history and the process
		// table. Every byte is encrypted: a file that ends in a line break has
		// to come back as that file, and nothing here says whether it is one.
		plugin.Field{Name: "plaintext", Type: plugin.Secret, Piped: true,
			Help: "the value to encrypt, to the byte: a line break it ends with, as echo writes one, is encrypted too"})
}

func runTransitEncrypt(ctx context.Context, req plugin.Request) (view.View, error) {
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		path := req.String("mount") + "/encrypt/" + req.String("key")
		// Encrypting is a write to the key: it advances the key's usage and,
		// on a convergent or auto-rotating key, is not free of consequence.
		// The plaintext is the caller's own, so a preview owes them only the
		// terms.
		if req.DryRun {
			return view.Text{Body: fmt.Sprintf("would encrypt %s with %s",
				format.Bytes(len(req.String("plaintext"))), plugin.ListedName(path))}, nil
		}
		secret, err := client.Logical().WriteWithContext(ctx, path, map[string]interface{}{
			"plaintext": base64.StdEncoding.EncodeToString([]byte(req.String("plaintext"))),
		})
		if err != nil {
			return nil, classify(err, req)
		}
		// No ciphertext and no error is a mount that is not transit. A KV
		// version 1 mount answers a write with an empty 204 and keeps what it
		// was sent, which here is the plaintext, at the path this wrote: it
		// has to be said, so whoever reads this can go and delete it.
		if secret == nil {
			return nil, view.Errorf("vault.transit.notransit",
				"%s answered with no ciphertext, so %s is not a transit mount, and nothing was encrypted", reached(req),
				req.String("mount")).
				WithHint("a mount that stores what it is written, KV version 1, now holds the plaintext at " + path +
					" — read it there and delete it, and point the call at the transit mount").WithInput("mount")
		}
		ciphertext, _ := secret.Data["ciphertext"].(string)
		return view.KeyValue{Pairs: []view.Pair{{Key: "ciphertext", Value: ciphertext}}}, nil
	})
}

// vault.transit.decrypt is the reveal half of transit, which is exactly
// vault.kv.get's blast radius against a different store — the same
// Write+NeedsGrant answer, scoped on the key.
func transitDecryptCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:      "vault.transit.decrypt",
		Summary: "Decrypt ciphertext back to its plaintext",
		Examples: []plugin.Example{
			{Title: "decrypt a ciphertext", Inputs: map[string]any{"key": "app", "ciphertext": "vault:v1:8SDd3WHDOjf7mq69CyCqYjBXAiQQAVZRkFM13ok481zoCmHnSeDX9vyf7w=="}},
		},
		Keywords:   []string{"cipher", "kms", "reveal", "decryption"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "key",
		Idempotent: true,
		// The plaintext is the answer, and the host says so where it matters:
		// in the agent's tool text, in the record and on the consent card.
		Reveals: true,
		Description: "The reveal half of transit: whoever holds the ciphertext gets the plaintext " +
			"back, so it needs a grant, as vault.kv.get does.\n\n" +
			"A plaintext that is not text, such as a data key, comes back in base64 on a line called " +
			"`plaintext (base64)`.",
		Run: runTransitDecrypt,
	}, transitMountField(),
		plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true,
			Help: "the transit key's name", Live: true, Suggest: suggestTransitKeys},
		plugin.Field{Name: "ciphertext", Type: plugin.Text, Piped: true,
			Help: "the vault:v#:... ciphertext to decrypt; white space round it is dropped"})
}

func runTransitDecrypt(ctx context.Context, req plugin.Request) (view.View, error) {
	ciphertext, verr := trimmed(transitDecryptCapability(), "ciphertext", req)
	if verr != nil {
		return nil, verr
	}
	return withClient(req, func(client *vaultapi.Client) (view.View, error) {
		path := req.String("mount") + "/decrypt/" + req.String("key")
		secret, err := client.Logical().WriteWithContext(ctx, path, map[string]interface{}{
			"ciphertext": ciphertext,
		})
		if err != nil {
			return nil, classify(err, req)
		}
		if secret == nil {
			return nil, noAnswer(req, "the decryption at "+path).WithInput("mount")
		}
		encoded, _ := secret.Data["plaintext"].(string)
		plaintext, decErr := base64.StdEncoding.DecodeString(encoded)
		if decErr != nil {
			return nil, view.Errorf("vault.transit.malformed", "decrypted but the plaintext was not valid base64: %v", decErr)
		}
		// What was encrypted is bytes, a data key as often as a text, and an
		// answer carries text: a string holding a byte that is no character of
		// one is refused on its way to the host, and the whole page with it.
		if !format.PlainText(plaintext) {
			return view.KeyValue{Pairs: []view.Pair{
				{Key: "plaintext (base64)", Value: encoded, Status: view.StatusPlain},
			}}, nil
		}
		return view.KeyValue{Pairs: []view.Pair{view.Stored("plaintext", string(plaintext))}}, nil
	})
}
