package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	vaultapi "github.com/hashicorp/vault/api"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// raftLine is the raft cluster as autopilot sees it: whether it is healthy and
// how many more servers it can lose and still elect a leader. A Vault too old
// for autopilot says so; it is no fault of the cluster's.
//
// A cluster that is not healthy names the servers first, since a tile cuts the line
// from its end and which one it is decides what anybody does next. One by itself
// says since when. Several have a time each, which the detail's table has.
func raftLine(s *vaultapi.AutopilotState, now time.Time, found *view.Verdict) view.Pair {
	line := view.Pair{Key: "raft", Value: "autopilot is not available on this Vault"}
	if s == nil {
		return line
	}
	tolerates := ", tolerates " + format.CountOf(s.FailureTolerance, "failure")
	if s.Healthy {
		line.Value = "healthy" + tolerates
		return line
	}
	what := "not healthy"
	switch down := unhealthyServers(s); len(down) {
	case 0:
	case 1:
		what = plugin.ListedName(down[0].name) + " " + healthText(down[0].AutopilotServer, now)
	default:
		names := make([]string, 0, len(down))
		for _, server := range down {
			names = append(names, plugin.ListedName(server.name))
		}
		what = strings.Join(names, ", ") + " " + what
	}
	found.Warn("raft: " + what)
	line.Value, line.Status = what+tolerates, view.GradeWarn
	return line
}

// raftServer is one server of the cluster and its name, or its id where it has none.
type raftServer struct {
	*vaultapi.AutopilotServer
	name string
}

// raftServers are the servers autopilot knows, in the order they are read in: what
// is wrong, who leads, and the rest by name.
func raftServers(s *vaultapi.AutopilotState) []raftServer {
	if s == nil {
		return nil
	}
	servers := make([]raftServer, 0, len(s.Servers))
	for id, server := range s.Servers {
		if server != nil {
			servers = append(servers, raftServer{server, cmp.Or(server.Name, id)})
		}
	}
	rank := func(server raftServer) int {
		switch {
		case !server.Healthy:
			return 0
		case server.Status == "leader":
			return 1
		}
		return 2
	}
	slices.SortFunc(servers, func(a, b raftServer) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.name, b.name))
	})
	return servers
}

// unhealthyServers are the servers autopilot calls unhealthy, by name.
func unhealthyServers(s *vaultapi.AutopilotState) []raftServer {
	return slices.DeleteFunc(raftServers(s), func(server raftServer) bool { return server.Healthy })
}

// healthText is a server's health and, for one that lost it, since when: Vault's
// stable_since is the moment its health last changed, whichever way it did.
func healthText(server *vaultapi.AutopilotServer, now time.Time) string {
	if server.Healthy {
		return "healthy"
	}
	text := "not healthy"
	if since, err := time.Parse(time.RFC3339Nano, server.StableSince); err == nil && !since.IsZero() && since.Before(now) {
		text += " for " + format.Uptime(now.Sub(since))
	}
	return text
}

// raftTable is the servers of the cluster, from the answer the raft line was read
// from: which one is down, whether it is gone or lagging, and who leads.
func raftTable(s *vaultapi.AutopilotState, now time.Time) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Server", Kind: view.KindName},
		{Name: "Health", Kind: view.KindStatus},
		{Name: "Role"},
		{Name: "Last contact", Kind: view.KindDuration},
		{Name: "Version"},
	}}
	for _, server := range raftServers(s) {
		health, word := healthText(server.AutopilotServer, now), view.GradeOK
		if !server.Healthy {
			word = view.GradeWarn
			// "alive" beside a server that is not healthy is one that answers and
			// lags; "failed" and "left" are one that is not there.
			if server.NodeStatus != "" && server.NodeStatus != "alive" {
				health += ", " + nameCell(server.NodeStatus)
			}
		}
		t.Add(view.Name(server.name), view.Status(health, word), view.Plain(nameCell(server.Status)),
			lastContact(server.LastContact), view.Plain(nameCell(server.Version)))
	}
	return t
}

// lastContact is how long ago a server last heard from the leader, to the precision
// it is read with: Vault says it to the nanosecond.
func lastContact(text string) view.Cell {
	d, err := time.ParseDuration(text)
	switch {
	case err != nil:
		return view.Plain(nameCell(text))
	case d >= time.Minute:
		return view.Duration(format.Duration(d), d)
	case d >= time.Second:
		return view.Duration(d.Round(time.Second/10).String(), d)
	}
	return view.Duration(d.Round(time.Millisecond).String(), d)
}
