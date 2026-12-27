package main

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A chain of three, as Vault's metadata endpoint reports it: the first
// destroyed, the second deleted, the third current. deletion_time is the
// empty string on a live version, which is the shape the client has to
// tolerate rather than the zero time a Go fixture would write.
const metadataBody = `{"data":{"current_version":3,"oldest_version":1,"max_versions":0,` +
	`"created_time":"2026-01-01T00:00:00Z","updated_time":"2026-03-01T00:00:00Z","versions":{` +
	`"1":{"created_time":"2026-01-01T00:00:00Z","deletion_time":"","destroyed":true},` +
	`"2":{"created_time":"2026-02-01T00:00:00Z","deletion_time":"2026-02-15T00:00:00Z","destroyed":false},` +
	`"3":{"created_time":"2026-03-01T00:00:00Z","deletion_time":"","destroyed":false}}}}`

// keptBody is a chain of three of which every version still has its data.
const keptBody = `{"data":{"current_version":3,"versions":{` +
	`"1":{"created_time":"2026-01-01T00:00:00Z","deletion_time":"","destroyed":false},` +
	`"2":{"created_time":"2026-02-01T00:00:00Z","deletion_time":"","destroyed":false},` +
	`"3":{"created_time":"2026-03-01T00:00:00Z","deletion_time":"","destroyed":false}}}}`

func vaultReq(t *testing.T, capID, address string, values map[string]any) plugin.Request {
	t.Helper()
	values["url"] = address
	values["token"] = "test"
	return req(t, capID, values)
}

func metaPair(kv view.KeyValue, key string) string {
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	return ""
}

// The chain in order, one state per link — destroyed is final, deleted comes
// back, current is the head — and no version's data fetched to say so.
func TestHistoryListsEveryVersionWithItsState(t *testing.T) {
	srv, asked := recordingVault(t, map[string]string{"/v1/secret/metadata/app/db": metadataBody})
	v, err := runKVHistory(context.Background(),
		vaultReq(t, "vault.kv.history", srv.URL, map[string]any{"path": "app/db"}))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(view.Sections)
	if !ok || len(s.Items) != 2 {
		t.Fatalf("view = %T %+v, want the versions and the metadata", v, v)
	}
	tbl, ok := s.Items[0].View.(view.Table)
	if !ok || len(tbl.Rows) != 3 || tbl.Total != 3 {
		t.Fatalf("versions = %+v, want three rows", s.Items[0].View)
	}
	want := [][2]string{{"1", "destroyed"}, {"2", "deleted 2026-02-15T00:00:00Z"}, {"3", "current"}}
	for i, w := range want {
		if tbl.Rows[i][0] != w[0] || tbl.Rows[i][2] != w[1] {
			t.Errorf("row %d = %v, want version %s %s", i, tbl.Rows[i], w[0], w[1])
		}
	}
	// The kinds are what a host values the cells by: without them a program
	// reads the version as a string and the time as text it has to parse.
	kinds := []view.ColumnKind{view.KindNumber, view.KindTimestamp, view.KindStatus}
	for i, c := range tbl.Columns {
		if c.Kind != kinds[i] {
			t.Errorf("column %s is %q, want %q", c.Name, c.Kind, kinds[i])
		}
	}
	about, ok := s.Items[1].View.(view.KeyValue)
	if !ok || metaPair(about, "versions") != "3" || metaPair(about, "current") != "3" {
		t.Errorf("metadata = %+v, want 3 versions with 3 current", s.Items[1].View)
	}
	for _, line := range asked() {
		if strings.Contains(line, "/data/") {
			t.Errorf("history fetched a version's data: %s", line)
		}
	}
}

// How each version stands, which its word does not say to rta: every one was drawn
// plain and handed a program no grade, and a path whose current version is deleted,
// where a reader gets nothing, looked like one that is well.
func TestHistorySaysHowEachVersionStands(t *testing.T) {
	const live, deleted, destroyed = `"deletion_time":"","destroyed":false`,
		`"deletion_time":"2026-02-15T00:00:00Z","destroyed":false`, `"deletion_time":"","destroyed":true`
	for _, tc := range []struct {
		name     string
		versions []string
		text     []string
		grades   []view.Grade
	}{
		{"a current version that is there", []string{destroyed, deleted, live, live},
			[]string{"destroyed", "deleted 2026-02-15T00:00:00Z", "kept", "current"},
			[]view.Grade{view.GradeInfo, view.GradeInfo, view.GradePlain, view.GradeOK}},
		{"a current version that was deleted", []string{live, deleted},
			[]string{"kept", "deleted 2026-02-15T00:00:00Z, current"}, []view.Grade{view.GradePlain, view.GradeWarn}},
		{"a current version that was destroyed", []string{live, destroyed},
			[]string{"kept", "destroyed, current"}, []view.Grade{view.GradePlain, view.GradeWarn}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var chain []string
			for i, state := range tc.versions {
				chain = append(chain, `"`+strconv.Itoa(i+1)+`":{"created_time":"2026-01-01T00:00:00Z",`+state+`}`)
			}
			srv, _ := recordingVault(t, map[string]string{"/v1/secret/metadata/app/db": `{"data":{"current_version":` +
				strconv.Itoa(len(chain)) + `,"versions":{` + strings.Join(chain, ",") + `}}}`})
			v, err := runKVHistory(t.Context(), vaultReq(t, "vault.kv.history", srv.URL, map[string]any{"path": "app/db"}))
			if err != nil {
				t.Fatal(err)
			}
			tbl := v.(view.Sections).Items[0].View.(view.Table)
			for i, want := range tc.grades {
				if tbl.Rows[i][2] != tc.text[i] || tbl.Declared(i, 2) != want {
					t.Errorf("version %d is %q, graded %q, want %q, graded %q", i+1, tbl.Rows[i][2], tbl.Declared(i, 2), tc.text[i], want)
				}
				// What a program reads of the other two is their text, as it was.
				if tbl.Value(i, 0) != strconv.Itoa(i+1) || tbl.Value(i, 1) != "2026-01-01T00:00:00Z" {
					t.Errorf("version %d reads %q, created %q", i+1, tbl.Value(i, 0), tbl.Value(i, 1))
				}
			}
		})
	}
}

// --version reaches back along the chain: the request names the version and
// nothing else changes.
func TestGetReachesBackToTheVersionNamed(t *testing.T) {
	srv, asked := recordingVault(t, map[string]string{
		"/v1/secret/data/app/db": `{"data":{"data":{"password":"older"},"metadata":{"version":2}}}`,
	})
	v, err := runKVGet(context.Background(),
		vaultReq(t, "vault.kv.get", srv.URL, map[string]any{"path": "app/db", "version": 2}))
	if err != nil {
		t.Fatal(err)
	}
	if kv, ok := v.(view.KeyValue); !ok || metaPair(kv, "password") != "older" {
		t.Errorf("get --version 2 = %+v, want the older value", v)
	}
	if !slices.Contains(asked(), "GET /v1/secret/data/app/db?version=2") {
		t.Errorf("asked %v, want the version in the request", asked())
	}
}

// The history a version that is not there sends a person to is the history in
// the mount the call read. Without the mount it listed the versions of the
// same path in whichever mount the configuration names.
func TestTheHistoryAMissingVersionOffersIsInTheMountTheCallRead(t *testing.T) {
	srv, _ := recordingVault(t, nil)
	r := vaultReq(t, "vault.kv.get", srv.URL, map[string]any{"path": "app/db", "mount": "kv", "version": 2}).
		WithSurface(plugin.SurfaceCLI)
	_, err := runKVGet(context.Background(), r)
	want := nextCall(r, "vault.kv.history", plugin.Arg{Name: "path", Value: "app/db", Positional: true},
		plugin.Arg{Name: "mount", Value: "kv"})
	if ve := view.AsError(err, ""); ve == nil || !strings.Contains(ve.Hint, want) {
		t.Errorf("a version that is not there: %+v, want the hint to offer %q", ve, want)
	}
	if !strings.Contains(want, "--mount kv") {
		t.Errorf("the history offered is %q, which names no mount", want)
	}
}

// Each operation on the chain reaches the endpoint it names and no other:
// delete with no versions is the engine's own "delete the current version",
// the rest name theirs.
func TestVersionOperationsReachTheEndpointsTheyName(t *testing.T) {
	srv, asked := recordingVault(t, map[string]string{
		"/v1/secret/metadata/app/db": keptBody,
		"/v1/secret/data/app/db":     `{}`,
		"/v1/secret/delete/app/db":   `{}`,
		"/v1/secret/undelete/app/db": `{}`,
		"/v1/secret/destroy/app/db":  `{}`,
	})
	steps := []struct {
		id     string
		run    func(context.Context, plugin.Request) (view.View, error)
		values map[string]any
		want   string
	}{
		{"vault.kv.delete", runKVDelete, map[string]any{"path": "app/db"}, "DELETE /v1/secret/data/app/db"},
		{"vault.kv.delete", runKVDelete, map[string]any{"path": "app/db", "versions": []string{"1,2"}}, "PUT /v1/secret/delete/app/db"},
		{"vault.kv.undelete", runKVUndelete, map[string]any{"path": "app/db", "versions": []string{"2"}}, "PUT /v1/secret/undelete/app/db"},
		{"vault.kv.destroy", runKVDestroy, map[string]any{"path": "app/db", "versions": []string{"1"}}, "PUT /v1/secret/destroy/app/db"},
	}
	for _, s := range steps {
		before := len(asked())
		v, err := s.run(context.Background(), vaultReq(t, s.id, srv.URL, s.values))
		if err != nil {
			t.Fatalf("%s: %v", s.id, err)
		}
		if lines := asked()[before:]; !slices.Contains(lines, s.want) {
			t.Errorf("%s asked %v, want %s", s.id, lines, s.want)
		}
		if txt, ok := v.(view.Text); !ok || txt.Body == "" {
			t.Errorf("%s answered %+v, want a receipt", s.id, v)
		}
	}
}

// Destroy is for the person at the terminal: an agent is refused before any
// call, by the declaration and by the handler both.
func TestDestroyRefusesAnAgent(t *testing.T) {
	srv, asked := recordingVault(t, nil)
	_, err := runKVDestroy(context.Background(),
		vaultReq(t, "vault.kv.destroy", srv.URL, map[string]any{"path": "app/db", "versions": []string{"1"}}).
			WithSurface(plugin.SurfaceMCP))
	verr, ok := err.(*view.Error)
	if !ok || verr.Code != "vault.human" {
		t.Fatalf("err = %v, want vault.human", err)
	}
	if len(asked()) != 0 {
		t.Errorf("the refusal reached Vault: %v", asked())
	}
}

// A version that is not a number is refused before any call, with the call that lists the
// ones this secret has, spelled for whoever asked.
func TestAVersionThatIsNotANumberIsRefusedBeforeAnyCall(t *testing.T) {
	srv, asked := recordingVault(t, nil)
	for id, run := range map[string]func(context.Context, plugin.Request) (view.View, error){
		"vault.kv.delete": runKVDelete, "vault.kv.undelete": runKVUndelete, "vault.kv.destroy": runKVDestroy,
	} {
		for sf, want := range map[plugin.Surface]string{
			plugin.SurfaceCLI: "`rta vault kv history app/db --mount team",
			plugin.SurfaceTUI: "`vault.kv.history path=app/db mount=team",
		} {
			_, err := run(context.Background(), vaultReq(t, id, srv.URL,
				map[string]any{"path": "app/db", "mount": "team", "versions": []string{"latest"}}).WithSurface(sf))
			verr, ok := err.(*view.Error)
			if !ok || verr.Code != "vault.kv.version.invalid" || !strings.Contains(verr.Hint, want) {
				t.Errorf("%s on %v: %+v, want vault.kv.version.invalid with %q", id, sf, err, want)
			}
		}
	}
	if len(asked()) != 0 {
		t.Errorf("a bad version reached Vault: %v", asked())
	}
}
