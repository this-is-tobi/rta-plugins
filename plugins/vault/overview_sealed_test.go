package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// sealedAs is a sealed Vault's own answer, from the sample of
// https://developer.hashicorp.com/vault/api-docs/system/seal-status, with what a
// case changes of it.
func sealedAs(t *testing.T, changed map[string]any) string {
	t.Helper()
	status := map[string]any{
		"type": "shamir", "initialized": true, "sealed": true, "t": 3, "n": 5, "progress": 1,
		"nonce": "ef05d55d-4d2c-c594-a5e8-55bc88604c24", "version": "1.19.0", "build_date": "2025-03-04T12:36:40Z",
		"migration": false, "recovery_seal": false, "storage_type": "raft",
	}
	for k, v := range changed {
		status[k] = v
	}
	body, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// A sealed Vault has one thing to say, and the overview said it and then asked
// the Vault things it had just been told it cannot answer: a token row
// reading "unreadable — Vault is sealed", which only restates the state, and in
// the detail a failing policy list on top of it. The state is the page, in either
// form: why it is stopped, and what opens it again.
func TestAStoppedVaultSaysWhatOpensItAndIsAskedNothingElse(t *testing.T) {
	const opened = "read this node's log for why; restart it if it was sealed by hand"
	sealed := func(value string) view.Pair {
		return view.Pair{Key: view.StatusKey, Value: value, Status: view.GradeFail}
	}
	notInitialized := view.Pair{Key: view.StatusKey, Value: "not initialized", Status: view.GradeWarn}
	for name, tc := range map[string]struct {
		changed map[string]any
		status  view.Pair
		next    string
		vault   string
	}{
		"one share of three given": {nil, sealed("sealed — 1 of 3 key shares"),
			"vault operator unseal, 2 more times, on this node", "1.19.0 · raft storage"},
		"one share left": {map[string]any{"progress": 2}, sealed("sealed — 2 of 3 key shares"),
			"vault operator unseal, 1 more time, on this node", "1.19.0 · raft storage"},
		"none given": {map[string]any{"progress": 0}, sealed("sealed — 0 of 3 key shares"),
			"vault operator unseal, 3 times, on this node", "1.19.0 · raft storage"},
		// t and n are the recovery key's here, which opens no Vault
		// (https://developer.hashicorp.com/vault/docs/concepts/seal#recovery-key).
		"a seal of a cloud's": {map[string]any{"type": "awskms", "recovery_seal": true, "recovery_seal_type": "shamir", "progress": 0},
			sealed("sealed — awskms has not opened it"), opened, "1.19.0 · raft storage"},
		// What Vault answers when it cannot read the seal's configuration.
		"no threshold known": {map[string]any{"t": 0, "n": 0, "progress": 0}, sealed("sealed"),
			"vault operator unseal, on this node", "1.19.0 · raft storage"},
		"its seal being changed": {map[string]any{"migration": true}, sealed("sealed — its seal is being changed"),
			"vault operator unseal -migrate, on this node", "1.19.0 · raft storage"},
		"not initialized, raft": {map[string]any{"initialized": false, "t": 0, "n": 0, "progress": 0},
			notInitialized,
			"vault operator init, or vault operator raft join to join a cluster", "1.19.0 · raft storage"},
		"not initialized, its own storage": {map[string]any{"initialized": false, "t": 0, "n": 0, "progress": 0, "storage_type": "file"},
			notInitialized, "vault operator init", "1.19.0 · file storage"},
		// https://developer.hashicorp.com/vault/docs/concepts/integrated-storage#removing-nodes-from-the-cluster
		"removed from its cluster": {map[string]any{"removed_from_cluster": true, "progress": 0},
			sealed("sealed — removed from its cluster"),
			"joins again only once its raft data is deleted and it is restarted", "1.19.0 · raft storage"},
		"a version its operator hides": {map[string]any{"version": ""}, sealed("sealed — 1 of 3 key shares"),
			"vault operator unseal, 2 more times, on this node", "raft storage"},
		"no more than its state": {map[string]any{"version": "", "storage_type": ""}, sealed("sealed — 1 of 3 key shares"),
			"vault operator unseal, 2 more times, on this node", ""},
	} {
		for _, detail := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s detail=%v", name, detail), func(t *testing.T) {
				srv, asked := sealedVault(t, sealedAs(t, tc.changed))
				v, err := overviewOf(t, srv, detail)
				if err != nil {
					t.Fatal(err)
				}
				if detail {
					page, ok := v.(view.Sections)
					if !ok || len(page.Items) != 1 || len(page.Warnings) != 0 {
						t.Fatalf("page = %+v, want the state alone", v)
					}
					v = page.Items[0].View
				}
				want := []view.Pair{tc.status, {Key: "next", Value: tc.next, Status: view.GradePlain}}
				if tc.vault != "" {
					want = append(want, view.Pair{Key: "vault", Value: tc.vault})
				}
				kv := v.(view.KeyValue)
				if fmt.Sprint(kv.Pairs) != fmt.Sprint(want) {
					t.Errorf("pairs = %+v\nwant    %+v", kv.Pairs, want)
				}
				assertFitsATile(t, kv)
				if strings.Contains(fmt.Sprint(kv.Pairs), "ef05d55d") {
					t.Errorf("pairs = %+v carry the nonce of an unseal somebody is making", kv.Pairs)
				}
				if got := asked(); len(got) != 1 || !strings.Contains(got[0], "seal-status") {
					t.Errorf("requests = %v, want the seal status alone", got)
				}
			})
		}
	}
}

// vault.seal.status counts the shares of the key that opens the Vault, and not
// those of a recovery key, which opens none.
func TestTheSealStatusCountsNoSharesWhereASealOfItsOwnOpensIt(t *testing.T) {
	for name, tc := range map[string]struct {
		changed map[string]any
		key     string
		value   string
	}{
		"shares":              {nil, "progress", "1 of 3 key shares"},
		"a seal of a cloud's": {map[string]any{"type": "awskms", "recovery_seal": true}, "unseal", "awskms opens it, no key shares do"},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := sealedVault(t, sealedAs(t, tc.changed))
			v, err := runSealStatus(t.Context(), mountReq(t, "vault.seal.status", srv.URL, map[string]any{}))
			if err != nil {
				t.Fatal(err)
			}
			got := pairsOf(t, v)
			if got[tc.key] != tc.value {
				t.Errorf("%s = %q in %v, want %q", tc.key, got[tc.key], got, tc.value)
			}
			if _, both := got[map[string]string{"progress": "unseal", "unseal": "progress"}[tc.key]]; both {
				t.Errorf("pairs = %v, want one of the two", got)
			}
		})
	}
}
