package main

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// --- security groups -------------------------------------------------------

type ruleRep struct {
	Direction     string `json:"direction"`
	Ethertype     string `json:"ethertype"`
	Protocol      string `json:"protocol"`
	PortMin       *int   `json:"port_range_min"`
	PortMax       *int   `json:"port_range_max"`
	RemoteIP      string `json:"remote_ip_prefix"`
	RemoteGroupID string `json:"remote_group_id"`
	// RemoteAddressGroupID is a list of CIDRs kept as an object of its own.
	RemoteAddressGroupID string `json:"remote_address_group_id"`
}

type secgroupRep struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Rules []ruleRep `json:"security_group_rules"`
}

func secgroupListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.secgroup.list",
		Title:    "Security groups",
		Summary:  "The project's security groups, one row per rule: what each lets in and out",
		Keywords: []string{"firewall", "ports", "ingress", "egress"},
		Examples: []plugin.Example{{Title: "one group's rules", Inputs: map[string]any{"group": "web"}}},
		Description: "Every rule of every security group — direction, protocol, port range and where it lets " +
			"traffic from or to, a CIDR, another group by name or an address group by its id — sorted with ingress first. A rule open to " +
			"0.0.0.0/0 or ::/0 is what to look at first when a port is reachable that should not be, and a " +
			"missing ingress rule when one is not.",
		Agent: "Security group rules, one row each: group, direction, ethertype, protocol, ports, remote (CIDR or group name); `group` filters by name.",
		Run:   runSecgroupList,
	},
		plugin.Field{Name: "group", Short: "g", Type: plugin.String, Default: "", Help: "only the security group with this name"},
	)
}

func runSecgroupList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		q := url.Values{}
		if g := strings.TrimSpace(req.String("group")); g != "" {
			q.Set("name", g)
		}
		groups, more, verr := s.secgroups(ctx, q)
		if verr != nil {
			return nil, verr
		}
		names := map[string]string{}
		for _, g := range groups {
			names[g.ID] = g.Name
		}
		sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
		t := view.Table{Columns: []view.Column{col("Group"), col("Direction"), {Name: "Ethertype", Priority: 1}, col("Protocol"),
			col("Ports"), col("Remote")}}
		for _, g := range groups {
			rules := g.Rules
			sort.SliceStable(rules, func(i, j int) bool { return rules[i].Direction == "ingress" && rules[j].Direction != "ingress" })
			for _, r := range rules {
				t.Add(view.Plain(g.Name), view.Plain(r.Direction), view.Plain(r.Ethertype), view.Plain(firstOf(r.Protocol, "any")),
					view.Plain(ports(r)), view.Plain(remote(r, names)))
			}
		}
		t = finish(t, "no security group rules")
		if more {
			// No Total, which would say that these are all of them.
			t.Total = 0
			t.Warnings = append(t.Warnings, view.Error{Code: "openstack.list.partial",
				Message: "stopped at " + format.CountOf(len(groups), "security group") + "; there are more",
				Hint:    "name one with " + req.Surface().InputName("group")})
		}
		return t, nil
	})
}

// mostSecgroupPages bounds how many pages of security groups are read. How long
// a page may be is the cloud's to say, and most say nothing and answer with all
// of them at once.
const mostSecgroupPages = 20

// secgroups reads the groups q asks for, page by page, and reports whether there
// are more than it read. The next page is asked for by the last group of this
// one, as the next link does: the link itself is an address the cloud wrote, and
// the token goes to none but the catalog's.
func (s *session) secgroups(ctx context.Context, q url.Values) ([]secgroupRep, bool, *view.Error) {
	var groups []secgroupRep
	for range mostSecgroupPages {
		var page struct {
			Groups []secgroupRep `json:"security_groups"`
			Links  []link        `json:"security_groups_links"`
		}
		if verr := s.get(ctx, networkTypes, s.neutronPath("security-groups"), q, &page); verr != nil {
			return nil, false, verr
		}
		last := len(page.Groups) - 1
		if last >= 0 && page.Groups[last].ID == q.Get("marker") {
			return groups, true, nil // the same page again: this cloud does not go on by a marker
		}
		groups = append(groups, page.Groups...)
		if last < 0 || !hasNext(page.Links) {
			return groups, false, nil
		}
		q.Set("marker", page.Groups[last].ID)
	}
	return groups, true, nil
}

// ports is what a rule opens of its protocol. ICMP has no ports, and Neutron keeps
// the type of a message and its code in their place; a rule of one type and no code
// is for every code of it.
func ports(r ruleRep) string {
	if r.PortMin != nil {
		switch r.Protocol {
		case "icmp", "icmpv6", "ipv6-icmp", "1", "58":
			said := "type " + strconv.Itoa(*r.PortMin)
			if r.PortMax != nil {
				said += ", code " + strconv.Itoa(*r.PortMax)
			}
			return said
		}
	}
	switch {
	case r.PortMin == nil && r.PortMax == nil:
		return "any"
	case r.PortMin != nil && r.PortMax != nil && *r.PortMin == *r.PortMax:
		return strconv.Itoa(*r.PortMin)
	case r.PortMin != nil && r.PortMax != nil:
		return strconv.Itoa(*r.PortMin) + "-" + strconv.Itoa(*r.PortMax)
	case r.PortMin != nil:
		return strconv.Itoa(*r.PortMin)
	}
	return strconv.Itoa(*r.PortMax)
}

// remote is where a rule lets traffic from or to: a CIDR, another group (by
// name where this listing holds it), an address group, or anywhere — which
// Neutron spells as no remote at all, so a kind of remote left out here is shown
// as open to everybody.
func remote(r ruleRep, names map[string]string) string {
	switch {
	case r.RemoteGroupID != "":
		if n := names[r.RemoteGroupID]; n != "" {
			return "group " + n
		}
		return "group " + r.RemoteGroupID
	case r.RemoteAddressGroupID != "":
		return "address group " + r.RemoteAddressGroupID
	case r.RemoteIP != "":
		return r.RemoteIP
	case r.Ethertype == "IPv6":
		return "::/0"
	}
	return "0.0.0.0/0"
}

func firstOf(candidates ...string) string {
	for _, c := range candidates {
		if c != "" {
			return c
		}
	}
	return ""
}

// --- floating addresses ----------------------------------------------------

type floatingRep struct {
	ID          string `json:"id"`
	Address     string `json:"floating_ip_address"`
	Fixed       string `json:"fixed_ip_address"`
	Status      string `json:"status"`
	PortID      string `json:"port_id"`
	Description string `json:"description"`
}

func floatingipListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.floatingip.list",
		Title:    "Floating IPs",
		Summary:  "The project's floating addresses, and which are attached to nothing",
		Keywords: []string{"public", "ips", "neutron"},
		Description: "Each floating address, the fixed address it points at, and its status. One attached to no " +
			"port is held — and usually billed — while reaching nothing.",
		Agent: "Floating IPs: address, fixed address, status, port; unattached ones marked.",
		Run:   runFloatingipList,
	},
		limitField("floatingip.list.limit", 100, "how many floating addresses to list"),
	)
}

func runFloatingipList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		var answer struct {
			IPs   []floatingRep `json:"floatingips"`
			Links []link        `json:"floatingips_links"`
		}
		if verr := s.get(ctx, networkTypes, s.neutronPath("floatingips"), url.Values{"limit": {askFor(limit)}}, &answer); verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Address"), {Name: "Status", Kind: view.KindStatus}, col("Fixed address"),
			col("Description"), {Name: "ID", Role: view.RoleID}}}
		ips, more := bounded(answer.IPs, limit, answer.Links)
		for _, ip := range ips {
			status := networkCell(ip.Status)
			if ip.PortID == "" {
				status = view.Status("unattached", view.GradeWarn)
			}
			t.Add(view.Plain(ip.Address), status, view.Plain(ip.Fixed), view.Plain(ip.Description), view.Plain(ip.ID))
		}
		return listing(t, "no floating addresses", more, limit, "floating address", req.Surface()), nil
	})
}
