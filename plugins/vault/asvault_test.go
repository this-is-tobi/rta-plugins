package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers here are held to the vault command's: each of these was another one, or
// sent whoever asked the wrong way, when both were asked the same question.

// A mount or a secret with delete_version_after dates the end of a version when it is
// written, and each of them was said to be deleted from its first second.
func TestAVersionWhoseEndIsToComeIsNotDeleted(t *testing.T) {
	soon := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
	body := fmt.Sprintf(`{"data":{"current_version":2,"max_versions":0,"versions":{`+
		`"1":{"created_time":"2026-01-01T00:00:00Z","deletion_time":%q,"destroyed":false},`+
		`"2":{"created_time":"2026-02-01T00:00:00Z","deletion_time":%q,"destroyed":false}}}}`, soon, soon)
	srv, _ := recordingVault(t, map[string]string{"/v1/secret/metadata/app/db": body})
	v, err := runKVHistory(t.Context(), vaultReq(t, "vault.kv.history", srv.URL, map[string]any{"path": "app/db"}))
	if err != nil {
		t.Fatal(err)
	}
	sections := v.(view.Sections)
	table := sections.Items[0].View.(view.Table)
	for i, want := range []struct {
		state string
		grade view.Grade
	}{{"kept until " + soon, view.GradePlain}, {"current until " + soon, view.GradeOK}} {
		if got := table.Rows[i][2]; got != want.state {
			t.Errorf("version %d is %q, want %q", i+1, got, want.state)
		}
		if got := table.Grade(i, 2); got != want.grade {
			t.Errorf("version %d is graded %q, want %q", i+1, got, want.grade)
		}
	}
	// 10 is Vault's number and not always the mount's, which has one of its own to set and
	// is not asked for it.
	if got, want := metaPair(sections.Items[1].View.(view.KeyValue), "max versions"), "10, unless the mount sets its own"; got != want {
		t.Errorf("max versions = %q, want %q", got, want)
	}
}

// Vault answers a deleted version and a destroyed one alike, without data. The one can be
// brought back, and the page said that its data was gone.
func TestAVersionWithoutItsDataSaysWhetherItComesBack(t *testing.T) {
	for name, tc := range map[string]struct {
		answer, want string
	}{
		"deleted": {
			`{"data":null,"metadata":{"created_time":"2026-01-01T00:00:00Z","deletion_time":"2026-02-15T00:00:00Z","destroyed":false,"version":2}}`,
			"version 2 was deleted 2026-02-15T00:00:00Z — its data is kept, and `rta vault kv undelete` brings it back"},
		"destroyed": {
			`{"data":null,"metadata":{"created_time":"2026-01-01T00:00:00Z","deletion_time":"","destroyed":true,"version":1}}`,
			"version 1 was destroyed — nothing brings its data back"},
		"answered with nothing": {`null`, "no data came with this version"},
	} {
		srv, _ := recordingVault(t, map[string]string{"/v1/secret/data/app/db": `{"data":` + tc.answer + `}`})
		v, err := runKVGet(t.Context(), vaultReq(t, "vault.kv.get", srv.URL, map[string]any{"path": "app/db"}))
		if err != nil {
			t.Fatal(err)
		}
		if got := metaPair(v.(view.KeyValue), "status"); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// A KV v1 mount takes any path, so the write of a new version was one of a secret at
// data/<path>, and it was then said that nothing was at that path.
func TestAWriteIsNotSentToAMountWithoutVersions(t *testing.T) {
	for name, mount := range map[string]string{"options null": legacyMount, "version 1": v1Explicit} {
		srv, asked := recordingVault(t, map[string]string{"/v1/sys/internal/ui/mounts/legacy": mount})
		_, err := runKVSet(t.Context(), vaultReq(t, "vault.kv.set", srv.URL,
			map[string]any{"mount": "legacy", "path": "app/db", "data": []string{"user=app"}}))
		if verr := view.AsError(err, ""); verr == nil || verr.Code != "vault.kv.mount.v1" || verr.Input != "mount" {
			t.Errorf("%s: %+v, want the mount refused", name, err)
		}
		if slices.ContainsFunc(asked(), func(line string) bool { return strings.HasPrefix(line, "PUT ") }) {
			t.Errorf("%s: sent %v, want nothing written", name, asked())
		}
	}
}

// A secret of a v1 mount is in the list, and every call on it said that nothing is there.
func TestNothingAtAPathOfAMountWithoutVersionsIsTheMounts(t *testing.T) {
	srv, _ := recordingVault(t, legacyFixture)
	for id, tc := range map[string]struct {
		run    func(context.Context, plugin.Request) (view.View, error)
		values map[string]any
	}{
		"vault.kv.get":      {runKVGet, map[string]any{}},
		"vault.kv.history":  {runKVHistory, map[string]any{}},
		"vault.kv.delete":   {runKVDelete, map[string]any{}},
		"vault.kv.undelete": {runKVUndelete, map[string]any{"versions": []string{"1"}}},
		"vault.kv.destroy":  {runKVDestroy, map[string]any{"versions": []string{"1"}}},
	} {
		tc.values["mount"], tc.values["path"] = "legacy", "root-token"
		_, err := tc.run(t.Context(), vaultReq(t, id, srv.URL, tc.values))
		if verr := view.AsError(err, ""); verr == nil || verr.Code != "vault.kv.mount.v1" {
			t.Errorf("%s: %+v, want the mount named", id, err)
		}
	}
	_, err := runKVGet(t.Context(), vaultReq(t, "vault.kv.get", srv.URL,
		map[string]any{"mount": "legacy", "path": "root-token", "version": 2}))
	if verr := view.AsError(err, ""); verr == nil || verr.Code != "vault.kv.mount.v1" {
		t.Errorf("a version asked for by number: %+v, want the mount named", err)
	}
}
