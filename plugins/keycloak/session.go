package main

import (
	"context"
	"sort"
	"strconv"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func sessionListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "keycloak.session.list",
		Title:    "Sessions",
		Summary:  "Who is signed in: sessions per client, or the sessions of one user or one client",
		Keywords: []string{"active", "online", "logins", "logout"},
		Examples: []plugin.Example{
			{Title: "one user's sessions", Inputs: map[string]any{"user": "alice"}},
		},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "user",
		Idempotent: true,
		Description: "By default the realm's session counts per client, active and offline — the " +
			"one-line answer to \"is anyone using this\". `user` lists one account's open " +
			"sessions with their address, start and last activity; `client` lists the sessions " +
			"open against one application. Sessions are described, never revoked: that is a " +
			"write this plugin does not have. The counts without the sessions are in keycloak.overview, " +
			"which needs no grant.\n\n" + peopleNote,
		Agent: "By default the session counts per client. `user` lists one account's open sessions with their " +
			"address, start and last activity; `client` lists the sessions open against one application, bounded " +
			"by `limit`. Needs a grant, which can name one `user`; keycloak.overview with detail has the counts " +
			"without one.",
		Run: runSessionList,
	},
		plugin.Field{Name: "user", Short: "u", Type: plugin.String, Default: "", Help: "one user's sessions, by username or id"},
		plugin.Field{Name: "client", Short: "c", Type: plugin.String, Default: "", Help: "the sessions open against one client",
			Live: true, Suggest: suggestClients},
		limitField("session.list.limit", 100, mostListed, "how many sessions to list for a client"),
	)
}

func runSessionList(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		switch {
		case req.String("user") != "":
			return preview(req, "list the open sessions of user "+strconv.Quote(req.String("user")))
		case req.String("client") != "":
			return preview(req, "list "+upTo(req.Int("limit"), "session")+" open against client "+
				strconv.Quote(req.String("client")))
		}
		return preview(req, "list the session counts per client")
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		switch {
		case req.String("user") != "":
			u, verr := s.user(ctx, req.String("user"))
			if verr != nil {
				return nil, verr
			}
			var sessions []userSessionRep
			if verr := s.get(ctx, "users/"+segment(u.ID)+"/sessions", nil, &sessions); verr != nil {
				return nil, verr
			}
			return sessionTable(sessions), nil
		case req.String("client") != "":
			c, verr := s.client(ctx, req.String("client"), "client")
			if verr != nil {
				return nil, verr
			}
			limit := req.Int("limit")
			var got []userSessionRep
			q := query("max", strconv.Itoa(askFor(limit)))
			if verr := s.get(ctx, "clients/"+segment(c.ID)+"/user-sessions", q, &got); verr != nil {
				return nil, verr
			}
			sessions, more := bounded(got, limit)
			t := sessionTable(sessions)
			if more {
				t = stoppedAt(t, limit, "session", req.Surface(), "")
			}
			return t, nil
		}
		t, verr := s.sessionStats(ctx)
		if verr != nil {
			return nil, verr
		}
		return t, nil
	})
}

func (s *session) sessionStats(ctx context.Context) (view.View, *view.Error) {
	stats, verr := s.clientSessionStats(ctx)
	if verr != nil {
		return nil, verr
	}
	return sessionStatTable(stats), nil
}

func (s *session) clientSessionStats(ctx context.Context) ([]clientSessionStat, *view.Error) {
	var stats []clientSessionStat
	if verr := s.get(ctx, "client-session-stats", nil, &stats); verr != nil {
		return nil, verr
	}
	return stats, nil
}

func sessionStatTable(stats []clientSessionStat) view.View {
	sort.Slice(stats, func(i, j int) bool { return stats[i].ClientID < stats[j].ClientID })
	t := columns(nameCol("Client"), view.Column{Name: "Active", Kind: view.KindNumber},
		view.Column{Name: "Offline", Kind: view.KindNumber})
	for _, st := range stats {
		t.Add(nameCell(st.ClientID), view.Plain(st.Active), view.Plain(st.Offline))
	}
	return finish(withEmpty(t, "no active sessions"))
}

func sessionTable(sessions []userSessionRep) view.Table {
	t := columns(nameCol("User"), col("Address"), view.Column{Name: "Started", Kind: view.KindTimestamp, Priority: 1},
		view.Column{Name: "Last access", Kind: view.KindTimestamp}, col("Clients"))
	for _, se := range sessions {
		clients := make([]string, 0, len(se.Clients))
		for _, c := range se.Clients {
			clients = append(clients, c)
		}
		sort.Strings(clients)
		t.Add(nameCell(se.Username), view.Plain(listed(se.IPAddress)), stampCell(se.Start), stampCell(se.LastAccess),
			view.Plain(listedAll(clients)))
	}
	return finish(withEmpty(t, "no sessions"))
}
