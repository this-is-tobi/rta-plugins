package main

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The user reads describe who exists and how they authenticate — never
// what they authenticate with. A credential is listed by type (password,
// otp, webauthn) and by when it was set, which is what "does this person
// have a second factor" needs; the API does not hand out the value and
// this plugin would not ask.
//
// Usernames and email addresses are values somebody stored, handed to whatever
// asked, and the capabilities that return them are Write for that: a grant a
// person issued, which can name one search term or one user. The destination
// being one the operator named in a profile bounds where a call goes and not
// what comes back from it, and a profile's read grant is consent to describe
// a realm, not to list the people in it.
// Attributes are the exception and are never listed — a realm's custom
// attributes are where the sensitive things people bolt onto a user go.

func userListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "keycloak.user.list",
		Title:    "Users",
		Summary:  "Who exists in the realm, whether each is enabled, verified and has a second factor",
		Keywords: []string{"accounts", "people", "identities", "mfa", "2fa", "totp"},
		Examples: []plugin.Example{
			{Title: "find a user by name or email", Inputs: map[string]any{"search": "alice"}},
		},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "search",
		Idempotent: true,
		Description: "One row per user: username, email, enabled, email verified, whether an OTP " +
			"is configured, and when the account was created. Service accounts are not users " +
			"here — Keycloak lists them under their client. Bounded by `limit`, and it says when it " +
			"stopped; a search narrows by username, email or name.\n\n" + peopleNote,
		Agent: "One row per user: username, email, enabled, email verified, whether an OTP is configured and " +
			"when the account was created. `search` narrows by username, email or name; `limit` bounds the rows " +
			"and the answer says when it stopped. Needs a grant, which can name one `search`.",
		Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "keycloak.user.show", Source: plugin.ActionRow,
			Bare: true, Seed: map[string]string{"user": "Username"}}},
		Run: runUserList,
	},
		plugin.Field{Name: "search", Type: plugin.String, Positional: true, Default: "",
			Help: "username, email, first or last name to look for; empty lists from the start"},
		limitField("user.list.limit", 100, mostListed, "how many users to list"),
	)
}

func runUserList(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		what := "list " + upTo(req.Int("limit"), "user")
		if search := req.String("search"); search != "" {
			what += " matching " + strconv.Quote(search)
		}
		return preview(req, what)
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		got, verr := s.users(ctx, req.String("search"), askFor(limit))
		if verr != nil {
			return nil, verr
		}
		users, more := bounded(got, limit)
		t := columns(nameCol("Username"), col("Email"), col("Enabled"), col("Verified"), col("OTP"),
			view.Column{Name: "Created", Kind: view.KindTimestamp, Priority: 1})
		for _, u := range users {
			t.Add(nameCell(u.Username), view.Plain(listed(u.Email)), view.Plain(yesNo(u.Enabled)), view.Plain(yesNo(u.EmailVerified)),
				view.Plain(yesNo(u.TOTP)), stampCell(u.CreatedTimestamp))
		}
		if more {
			t = stoppedAt(t, limit, "user", req.Surface(), "narrow it with "+req.Surface().ArgumentName("search"))
		}
		return finish(withEmpty(t, "no users")), nil
	})
}

// users lists up to max users, in full representation. Full rather than
// brief because brief leaves `totp` null, and whether an OTP is configured
// is the one column this listing exists for.
func (s *session) users(ctx context.Context, search string, max int) ([]userRep, *view.Error) {
	var users []userRep
	q := query("briefRepresentation", "false", "max", strconv.Itoa(max), "search", search)
	if verr := s.get(ctx, "users", q, &users); verr != nil {
		return nil, verr
	}
	return users, nil
}

func userShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "keycloak.user.show",
		Summary:  "One user: profile, credential types, effective roles, groups and sessions",
		Keywords: []string{"account", "mfa", "credentials", "identity"},
		Examples: []plugin.Example{
			{Title: "one user in full", Inputs: map[string]any{"user": "alice"}},
		},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "user",
		Idempotent: true,
		Description: "Everything the realm knows about one account except its secrets: the " +
			"profile and its required actions, which kinds of credential are set (password, " +
			"otp, webauthn — types and dates, never values), the realm roles in effect once " +
			"composites are expanded, client roles per client, group membership, and the " +
			"sessions open right now.\n\n" + peopleNote,
		Agent: "One account in full: the profile, which kinds of credential are set (never values), the roles in " +
			"effect, groups and open sessions. `user` is a username or an id. Needs a grant naming the user.",
		Run: runUserShow,
	},
		plugin.Field{Name: "user", Type: plugin.String, Positional: true, Required: true,
			Help: "username, or the user's id"},
	)
}

func runUserShow(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		return preview(req, "show user "+strconv.Quote(req.String("user"))+
			": the profile, credential types, roles, groups and open sessions")
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		u, verr := s.user(ctx, req.String("user"))
		if verr != nil {
			return nil, verr
		}
		p := plugin.NewPage(ctx, req)
		p.PutAs("profile", "profile", userProfile(u))

		var creds []credentialRep
		if verr := s.get(ctx, "users/"+segment(u.ID)+"/credentials", nil, &creds); verr != nil {
			p.Warn(verr)
		} else {
			p.PutAs("credentials", "credentials", credentialTable(creds))
		}

		roles, verr := s.effectiveRoles(ctx, u.ID)
		if verr != nil {
			p.Warn(verr)
		} else {
			p.PutAs("roles", "roles", roles)
		}

		var groups []groupRep
		if verr := s.get(ctx, "users/"+segment(u.ID)+"/groups", nil, &groups); verr != nil {
			p.Warn(verr)
		} else if len(groups) > 0 {
			t := columns(nameCol("Group"), nameCol("Path"))
			for _, g := range groups {
				t.Add(nameCell(g.Name), nameCell(g.Path))
			}
			p.PutAs("groups", "groups", finish(t))
		}

		var sessions []userSessionRep
		if verr := s.get(ctx, "users/"+segment(u.ID)+"/sessions", nil, &sessions); verr != nil {
			p.Warn(verr)
		} else if len(sessions) > 0 {
			p.PutAs("sessions", "sessions", sessionTable(sessions))
		}
		return p.View(), nil
	})
}

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// user resolves a username or an id to the account. Username first, exactly
// — Keycloak's `sub` is the id, and a person reading a token wants to paste
// it, so an id-shaped name that matched no username is tried as one.
//
// An account the realm does not have names the user input: every capability
// that resolves one takes it under that name.
func (s *session) user(ctx context.Context, name string) (userRep, *view.Error) {
	name = strings.TrimSpace(name)
	var matches []userRep
	if verr := s.get(ctx, "users", query("username", name, "exact", "true", "briefRepresentation", "false"), &matches); verr != nil {
		return userRep{}, verr
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if uuidShape.MatchString(strings.ToLower(name)) {
		var u userRep
		if verr := s.get(ctx, "users/"+segment(name), nil, &u); verr == nil {
			return u, nil
		}
	}
	return userRep{}, view.Errorf("keycloak.user.unknown", "no user %q in realm %s", name, s.realm).
		WithHint(nextCall(s.req, "keycloak.user.list", plugin.Arg{Name: "search", Value: name, Positional: true}) +
			" searches by username, email and name").
		WithInput("user")
}

func userProfile(u userRep) view.View {
	kv := view.KeyValue{}
	theirs := func(key, value string) { kv.Pairs = appendTheirs(kv.Pairs, key, value) }
	add := func(key, value string) {
		if value != "" {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: key, Value: value})
		}
	}
	theirs("username", listed(u.Username))
	add("id", u.ID)
	theirs("email", listed(u.Email))
	theirs("name", listed(strings.TrimSpace(u.FirstName+" "+u.LastName)))
	state := "enabled"
	if !u.Enabled {
		state = "disabled"
	}
	add("state", state+" · email verified: "+yesNo(u.EmailVerified))
	add("created", stamp(u.CreatedTimestamp))
	theirs("required actions", strings.Join(u.RequiredActions, ", "))
	theirs("federated from", u.FederationLink)
	theirs("service account of", listed(u.ServiceAccountClientID))
	return kv
}

func credentialTable(creds []credentialRep) view.View {
	t := columns(col("Type"), nameCol("Label"), view.Column{Name: "Created", Kind: view.KindTimestamp})
	for _, c := range creds {
		t.Add(view.Plain(c.Type), nameCell(c.UserLabel), stampCell(c.CreatedDate))
	}
	return finish(t)
}

// effectiveRoles is what the user can actually do: realm roles with
// composites expanded (the API's own /composite view, so a user who holds
// only default-roles-<realm> is shown what that composite grants), and
// client roles as directly assigned, per client.
func (s *session) effectiveRoles(ctx context.Context, id string) (view.View, *view.Error) {
	var realmRoles []roleRep
	if verr := s.get(ctx, "users/"+segment(id)+"/role-mappings/realm/composite", nil, &realmRoles); verr != nil {
		return nil, verr
	}
	var mappings roleMappings
	if verr := s.get(ctx, "users/"+segment(id)+"/role-mappings", nil, &mappings); verr != nil {
		return nil, verr
	}
	// A realm role's scope is the word realm and no client's name, so a
	// program reading the scope reads none for it, and a client role's the
	// client's own id.
	t := columns(nameCol("Scope"), view.Column{Name: "Role", Kind: view.KindName, Role: view.RoleTitle})
	for _, r := range sortedRoles(realmRoles) {
		t.Add(view.Plain("realm"), nameCell(r))
	}
	clients := make([]string, 0, len(mappings.ClientMappings))
	for _, m := range mappings.ClientMappings {
		clients = append(clients, m.Client)
	}
	sort.Strings(clients)
	for _, c := range clients {
		for _, m := range mappings.ClientMappings {
			if m.Client != c {
				continue
			}
			for _, r := range sortedRoles(m.Mappings) {
				t.Add(nameCell(c), nameCell(r))
			}
		}
	}
	return finish(t), nil
}

func sortedRoles(roles []roleRep) []string {
	names := make([]string, 0, len(roles))
	for _, r := range roles {
		names = append(names, r.Name)
	}
	sort.Strings(names)
	return names
}
