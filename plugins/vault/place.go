package main

import (
	"context"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// inPlace refuses a value of f that would have a request made for another
// place in the Vault than the one f names.
//
// **The library cleans a request's path before it sends it**: "." and an empty
// name drop out, and ".." takes the name before it away. So a path of ".."
// steps climbed out of the mount the operator configured, and a listing or a
// history, which need no grant, read another engine; and since the address
// Vault was sent held no step, Vault had nothing to refuse. An empty name is
// refused with them, since what is asked for is no longer what the call, its
// preview and its grant say.
//
// Nothing else changes the place. The library escapes what it sends, so a "?",
// a "#", a "%2e%2e" or a control character reaches Vault as part of a name,
// which it may be.
//
// **A "/" after the names is a folder, and only an input that may be left out
// can name one**, as it names the root by a "/" alone: it is where a listing
// starts. A record is another thing. The library drops that "/" and answers
// app/ with the secret app, where a grant of app/ covers what is in the folder
// and says nothing of the secret beside it.
//
// One "/" before the names is dropped, as the library drops it: no grant is made
// wider by it, since a grant of "/" alone is refused. Two are not, for a grant of
// "//" is one of every path written that way, and so of the whole mount.
func inPlace(f plugin.Field, value string) *view.Error {
	path := strings.TrimPrefix(value, "/")
	if !f.Required {
		path = strings.TrimSuffix(path, "/")
	}
	if value == "" || path == "" && !f.Required || areNames(path) {
		return nil
	}
	return view.Errorf("vault.name.invalid", "the %s %s asks for another place in the Vault than it names",
		f.Name, plugin.ListedName(value)).
		WithHint(`write it as names with one "/" between them and none after the last; no name is empty, "." or ".."`).
		WithInput(f.Name)
}

// areNames says whether path is asked for as it is written: names with one "/"
// between them, and none the library drops or takes for a step.
func areNames(path string) bool {
	return !slices.ContainsFunc(strings.Split(path, "/"), func(name string) bool {
		return name == "" || name == "." || name == ".."
	})
}

// keptInPlace has c answer no call and no completion on an input inPlace
// refuses, before either connects and in a preview as well.
//
// Every String input a capability declares of its own is held to it, whatever
// it is called, since each is a name or a path in the Vault: a mount, a path, a
// key, a policy, and a lease, whose ID is the path that issued it and a last
// name. Nothing is left for a capability added later to remember.
func keptInPlace(c plugin.Capability, own []plugin.Field) plugin.Capability {
	refused := func(req plugin.Request, partial bool) *view.Error {
		for _, f := range own {
			if f.Type != plugin.String {
				continue
			}
			f.Required = f.Required && !partial
			if verr := inPlace(f, req.String(f.Name)); verr != nil {
				return verr
			}
		}
		return nil
	}
	run := c.Run
	c.Run = func(ctx context.Context, req plugin.Request) (view.View, error) {
		if verr := refused(req, false); verr != nil {
			return nil, verr
		}
		return run(ctx, req)
	}
	c.Inputs = make([]plugin.Field, len(own))
	for i, f := range own {
		if suggest := f.Suggest; suggest != nil {
			f.Suggest = func(ctx context.Context, req plugin.Request) []string {
				if refused(req, true) != nil {
					return nil
				}
				return suggest(ctx, req)
			}
		}
		c.Inputs[i] = f
	}
	return c
}
