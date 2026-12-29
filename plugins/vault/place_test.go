package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The library cleans a request's path before it sends it, so ".." in an input
// is a request for another place in the Vault: a listing of a mount the
// operator never configured, a credential minted by a read of its metadata, a
// policy written as though it were a secret. Nothing of it reaches Vault to be
// refused there, so it is refused here, before anything is sent.

// astray are values that would each have the library ask for another place than
// the one an input names. "a//b" is the mildest: it asks for a/b, which a grant
// naming a//b does not say.
var astray = []string{
	"..", ".", "../x", "x/..", "x/../y", "x/./y", "./x", "x//y", "/../x", "x/../", "//x", "x//",
	"../../prod-kv/metadata", "../../database/creds/admin", "../../sys/policy/admin",
}

// placeInputs gives every capability here what it requires, so that nothing but
// the value under test can refuse the call. An input one does not declare is
// left out of its request.
func placeInputs() map[string]any {
	return map[string]any{
		"path": "app/db", "name": "app", "key": "app", "id": "database/creds/app/x", "data": []string{"user=app"},
		"versions": []string{"1"}, "plaintext": "hello", "ciphertext": "vault:v1:xxxx",
	}
}

// ownStrings is the inputs of c that are a name or a path in the Vault: its own
// of type String, the connection's left out.
func ownStrings(c plugin.Capability) []string {
	shared := connFields()
	var out []string
	for _, f := range c.Inputs {
		if f.Type == plugin.String && !slices.ContainsFunc(shared, func(s plugin.Field) bool { return s.Name == f.Name }) {
			out = append(out, f.Name)
		}
	}
	return out
}

// Read off the declarations and not off a list, so a capability added with an
// input of its own is held to it on the day it is added.
func TestNoInputAsksForAnotherPlaceInTheVault(t *testing.T) {
	srv, asked := recordingVault(t, nil)
	held := 0
	for _, c := range Plugin().Capabilities {
		for _, input := range ownStrings(c) {
			held++
			for _, value := range astray {
				for _, build := range []func(*testing.T, string, string, map[string]any) plugin.Request{mountReq, dryReq} {
					values := placeInputs()
					values[input] = value
					r := build(t, c.ID, srv.URL, values)
					_, err := c.Run(context.Background(), r)
					if ve := view.AsError(err, ""); ve == nil || ve.Code != "vault.name.invalid" || ve.Input != input || ve.Hint == "" {
						t.Errorf("%s with %s %q (dry run %v): %+v, want vault.name.invalid on %s", c.ID, input, value, r.DryRun, ve, input)
					}
				}
			}
		}
	}
	if sent := asked(); len(sent) > 0 {
		t.Errorf("the Vault was asked for %q", sent)
	}
	if held < 16 {
		t.Errorf("%d inputs were held to it, and vault.kv alone has sixteen: the declarations are no longer read", held)
	}
}

// A name that ends in "/" is a folder, which is a thing to list and no secret,
// key or policy. The library drops the "/" and asks for the record beside the
// folder, and a grant of the folder app/, which covers what is under it, says
// nothing of the secret app. A "/" alone is the root, and no record either.
func TestOnlyAListingTakesAFolder(t *testing.T) {
	srv, asked := recordingVault(t, nil)
	for _, c := range Plugin().Capabilities {
		for _, input := range ownStrings(c) {
			if i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == input }); !c.Inputs[i].Required {
				continue
			}
			for _, value := range []string{"/", "app/", "app/db/", "/app/"} {
				for _, build := range []func(*testing.T, string, string, map[string]any) plugin.Request{mountReq, dryReq} {
					values := placeInputs()
					values[input] = value
					r := build(t, c.ID, srv.URL, values)
					_, err := c.Run(context.Background(), r)
					if ve := view.AsError(err, ""); ve == nil || ve.Code != "vault.name.invalid" || ve.Input != input {
						t.Errorf("%s with %s %q (dry run %v): %+v, want vault.name.invalid on %s", c.ID, input, value, r.DryRun, ve, input)
					}
				}
			}
		}
	}
	if sent := asked(); len(sent) > 0 {
		t.Errorf("the Vault was asked for %q", sent)
	}
	for _, id := range []string{"vault.kv.list", "vault.kv.tree"} {
		for value, folder := range map[string]string{"/": "", "app/": "/app", "/app/db/": "/app/db"} {
			srv, asked := recordingVault(t, map[string]string{"/v1/secret/metadata" + folder: `{"data":{"keys":["x"]}}`})
			if _, err := capabilityByID(t, id).Run(context.Background(), mountReq(t, id, srv.URL, map[string]any{"path": value})); err != nil {
				t.Errorf("%s of %s: %v, want what is in it", id, value, err)
			}
			if want := "GET /v1/secret/metadata" + folder + "?list=true"; !slices.Contains(asked(), want) {
				t.Errorf("%s of %s: asked %q, want %s", id, value, asked(), want)
			}
		}
	}
}

// What is odd and still a name is sent as one, escaped, to the place it names:
// a "?" or a "#" starts no query and no fragment, an escape already in the name
// is not read as one, and a name that holds dots is not a step. One "/" before the
// names is dropped, as the library drops it.
func TestAnOddNameIsAskedForInItsPlace(t *testing.T) {
	for value, want := range map[string]string{
		"app/db":              "app/db",
		"/app/db":             "app/db",
		"app/db?version=2":    "app/db%3Fversion=2",
		"app/db#x":            "app/db%23x",
		"%2e%2e/%2e%2e/x":     "%252e%252e/%252e%252e/x",
		"..%2f..%2fx":         "..%252f..%252fx",
		`..\..\x`:             "..%5C..%5Cx",
		"...":                 "...",
		".env":                ".env",
		"v1..v2":              "v1..v2",
		"mon secret é":        "mon%20secret%20%C3%A9",
		"line\nbreak\x1b\x00": "line%0Abreak%1B%00",
	} {
		srv, asked := recordingVault(t, nil)
		for id, lines := range map[string][]string{
			"vault.kv.list":         {"GET /v1/sys/internal/ui/mounts/secret", "GET /v1/secret/metadata/" + want + "?list=true"},
			"vault.kv.history":      {"GET /v1/secret/metadata/" + want},
			"vault.kv.get":          {"GET /v1/secret/data/" + want},
			"vault.kv.set":          {"GET /v1/sys/internal/ui/mounts/secret", "PUT /v1/secret/data/" + want},
			"vault.policy.get":      {"GET /v1/sys/policies/acl/" + want},
			"vault.transit.encrypt": {"PUT /v1/transit/encrypt/" + want},
		} {
			before := len(asked())
			c := capabilityByID(t, id)
			values := placeInputs()
			for _, input := range ownStrings(c) {
				if input != "mount" {
					values[input] = value
				}
			}
			_, err := c.Run(context.Background(), mountReq(t, id, srv.URL, values))
			if ve := view.AsError(err, ""); ve != nil && ve.Code == "vault.name.invalid" {
				t.Errorf("%s of %q: %v, and it is a name", id, value, ve)
			}
			if got := asked()[before:]; len(got) < len(lines) || !slices.Equal(got[:len(lines)], lines) {
				t.Errorf("%s of %q asked %q, want %q", id, value, got, lines)
			}
		}
	}
}

// A completion asks with what is in the box, one key at a time, and a folder
// typed as ".." is one it would list.
func TestACompletionAsksForNoOtherPlace(t *testing.T) {
	srv, asked := recordingVault(t, map[string]string{"/v1/prod-kv/metadata": `{"data":{"keys":["payroll"]}}`})
	for _, c := range Plugin().Capabilities {
		own := ownStrings(c)
		for _, f := range c.Inputs {
			if f.Suggest == nil || !slices.Contains(own, f.Name) {
				continue
			}
			for _, input := range own {
				values := placeInputs()
				values["url"], values["token"] = srv.URL, "test"
				values[input] = "../../prod-kv/metadata/"
				if got := f.Suggest(context.Background(), plugin.CompletionRequest(c, values)); len(got) > 0 {
					t.Errorf("%s suggests %q for %s with %s outside its place", c.ID, got, f.Name, input)
				}
			}
		}
	}
	if sent := asked(); len(sent) > 0 {
		t.Errorf("the Vault was asked for %q", sent)
	}
}

// The name a list's drawing decodes to is no input, and the look for it is a
// request as much as the call was: a drawing of a name with a step in it holds
// none itself.
func TestADrawingIsLookedForInItsPlace(t *testing.T) {
	name := "../\x1bx"
	given := plugin.ListedName(name)
	if !strings.Contains(given, `\u001b`) {
		t.Fatalf("%q draws as %s, which is no drawing", name, given)
	}
	srv, asked := recordingVault(t, map[string]string{
		"/v1/secret/\x1bx":       metadataBody,
		"/v1/sys/policies/\x1bx": `{"data":{"policy":"path \"app/*\" {}"}}`,
	})
	for id, input := range map[string]string{"vault.kv.get": "path", "vault.kv.history": "path", "vault.kv.delete": "path", "vault.policy.get": "name"} {
		_, err := capabilityByID(t, id).Run(context.Background(), mountReq(t, id, srv.URL, map[string]any{input: given}))
		if ve := view.AsError(err, ""); ve == nil || strings.Contains(ve.Hint, "names it") {
			t.Errorf("%s of %s: %+v, want the refusal it had", id, given, ve)
		}
	}
	for _, line := range asked() {
		_, address, _ := strings.Cut(line, " ")
		if !strings.HasPrefix(address, "/v1/secret/data/") && !strings.HasPrefix(address, "/v1/secret/metadata/") &&
			!strings.HasPrefix(address, "/v1/sys/policies/acl/") && address != "/v1/sys/internal/ui/mounts/secret" {
			t.Errorf("the look asked for %s", address)
		}
	}
}
