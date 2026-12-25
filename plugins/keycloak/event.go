package main

import (
	"context"
	"strconv"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The event log is the identity provider's own record — every login, every
// failure, every administrative change — and reading it is what an
// incident starts with. It is also empty for the wrong reason more often
// than for the right one: a realm records nothing until somebody turns
// events on, which is why keycloak.audit has a finding for exactly that,
// and why an empty answer here is worth a second look rather than relief.

func eventListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "keycloak.event.list",
		Title:    "Login events",
		Summary:  "Login events, newest first: logins, failures, token refreshes, who and from where",
		Keywords: []string{"audit", "bruteforce", "history", "security", "authentication"},
		Examples: []plugin.Example{
			{Title: "the last failed logins", Inputs: map[string]any{"type": "LOGIN_ERROR", "limit": 50}},
		},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "user",
		Idempotent: true,
		Description: "The realm's login event log, newest first — LOGIN, LOGIN_ERROR, LOGOUT, " +
			"CODE_TO_TOKEN, REFRESH_TOKEN and the rest — with the user, the client and the " +
			"address each came from. Filter by `type`, `user` or `client`; bound by `limit`, and it " +
			"says when it stopped. Empty when the realm does not record events, which " +
			"`keycloak.audit` flags.\n\n" + peopleNote,
		Agent: "The realm's login events, newest first, with the user, the client and the address each came " +
			"from. Filter by `type`, `user` or `client`; `limit` bounds the rows and the answer says when it " +
			"stopped. Empty when the realm does not record events. Needs a grant, which can name one `user`.",
		Run: runEventList,
	},
		plugin.Field{Name: "type", Short: "t", Type: plugin.String, Default: "", Help: "one event type, e.g. LOGIN_ERROR"},
		plugin.Field{Name: "user", Short: "u", Type: plugin.String, Default: "", Help: "events of one user, by username or id"},
		plugin.Field{Name: "client", Short: "c", Type: plugin.String, Default: "", Help: "events of one client",
			Live: true, Suggest: suggestClients},
		limitField("event.list.limit", 50, mostListed, "how many events to list"),
	)
}

func runEventList(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		return preview(req, "list "+upTo(req.Int("limit"), "event")+", newest first"+
			matching("type", req.String("type"), "user", req.String("user"), "client", req.String("client")))
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		q := query("max", strconv.Itoa(askFor(limit)), "type", req.String("type"), "client", req.String("client"))
		if name := req.String("user"); name != "" {
			u, verr := s.user(ctx, name)
			if verr != nil {
				return nil, verr
			}
			q.Set("user", u.ID)
		}
		var got []eventRep
		if verr := s.get(ctx, "events", q, &got); verr != nil {
			return nil, verr
		}
		events, more := bounded(got, limit)
		t := columns(view.Column{Name: "Time", Kind: view.KindTimestamp}, col("Type"), nameCol("User"),
			view.Column{Name: "Client", Kind: view.KindName, Priority: 2}, view.Column{Name: "Address", Priority: 1}, col("Error"))
		for _, e := range events {
			t.Add(stampCell(e.Time), view.Plain(e.Type), nameCell(firstOf(e.Details["username"], e.UserID)),
				nameCell(e.ClientID), view.Plain(listed(e.IPAddress)), view.Plain(e.Error))
		}
		if more {
			sf := req.Surface()
			t = stoppedAt(t, limit, "event", sf, "narrow it with "+sf.InputName("type")+", "+
				sf.InputName("user")+" or "+sf.InputName("client"))
		}
		return finish(withEmpty(t, "no events")), nil
	})
}

func eventAdminCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "keycloak.event.admin",
		Title:    "Admin events",
		Summary:  "Admin events, newest first: what was created, changed or deleted in the realm, by whom",
		Keywords: []string{"audit", "changes", "history", "who", "security"},
		// Write, and no record to name: the log is the one thing it returns, so
		// a grant covers the capability, as pg.activity's does. By the rule
		// that draws the line — what returns a value somebody stored — it is
		// the login log's twin: the account and the address each change came
		// from are the same two values.
		Safety:     plugin.Write,
		NeedsGrant: true,
		Idempotent: true,
		Description: "The realm's administrative change log: each operation, the resource it " +
			"touched, the path to it, and the account and address it came from. What an " +
			"incident wants first when a client or a role appeared that nobody remembers " +
			"adding. Bound by `limit`, and it says when it stopped.\n\n" + peopleNote,
		Agent: "The realm's administrative change log, newest first: each operation, the resource it touched, " +
			"and the account and address it came from. `limit` bounds the rows and the answer says when it " +
			"stopped. Needs a grant.",
		Run: runEventAdmin,
	},
		limitField("event.admin.limit", 50, mostListed, "how many events to list"),
	)
}

func runEventAdmin(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		return preview(req, "list "+upTo(req.Int("limit"), "admin event")+", newest first")
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		var got []adminEventRep
		if verr := s.get(ctx, "admin-events", query("max", strconv.Itoa(askFor(limit))), &got); verr != nil {
			return nil, verr
		}
		events, more := bounded(got, limit)
		t := columns(view.Column{Name: "Time", Kind: view.KindTimestamp}, col("Operation"), col("Resource"),
			col("Path"), col("By"), view.Column{Name: "Address", Priority: 1}, col("Error"))
		for _, e := range events {
			t.Add(stampCell(e.Time), view.Plain(e.OperationType), view.Plain(e.ResourceType), view.Plain(listed(e.ResourcePath)),
				view.Plain(e.AuthDetails.UserID), view.Plain(listed(e.AuthDetails.IPAddress)), view.Plain(e.Error))
		}
		if more {
			t = stoppedAt(t, limit, "event", req.Surface(), "")
		}
		return finish(withEmpty(t, "no admin events")), nil
	})
}
