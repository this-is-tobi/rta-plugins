package main

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	computeTypes = []string{"compute"}
	networkTypes = []string{"network"}
	volumeTypes  = []string{"block-storage", "volumev3", "volume"}
)

// stamp is a time as OpenStack writes them: Nova with a zone, Cinder and
// Neutron often without one, which they mean as UTC.
type stamp time.Time

func (s *stamp) UnmarshalJSON(b []byte) error {
	var text string
	// A time in a shape not recognised is left zero rather than failing the
	// whole listing it is one cell of.
	if err := json.Unmarshal(b, &text); err != nil || text == "" {
		return nil //nolint:nilerr // see above
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, text); err == nil {
			*s = stamp(t.UTC())
			return nil
		}
	}
	return nil
}

type link struct {
	Rel string `json:"rel"`
}

func hasNext(links []link) bool {
	for _, l := range links {
		if l.Rel == "next" {
			return true
		}
	}
	return false
}

// --- servers ---------------------------------------------------------------

type serverRep struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Flavor struct {
		OriginalName string `json:"original_name"`
		ID           string `json:"id"`
	} `json:"flavor"`
	Addresses map[string][]struct {
		Addr string `json:"addr"`
		Type string `json:"OS-EXT-IPS:type"`
	} `json:"addresses"`
	Zone    string `json:"OS-EXT-AZ:availability_zone"`
	Created stamp  `json:"created"`
	// Fault is what Nova recorded when the server went to ERROR: the one
	// field that says why, set on exactly the rows that need it.
	Fault *struct {
		Message string `json:"message"`
	} `json:"fault"`
}

func serverListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.server.list",
		Title:    "Servers",
		Summary:  "The project's servers: state, flavor, addresses and zone",
		Keywords: []string{"instances", "vms", "nova", "compute"},
		Examples: []plugin.Example{{Title: "servers in error", Inputs: map[string]any{"status": "ERROR"}}},
		Description: "Each server's name, status, flavor, the addresses it has on each network (floating ones " +
			"marked), availability zone and, for one in ERROR, the fault Nova recorded — which says why. " +
			"Newest first. `status` filters as Nova does: ACTIVE, ERROR, SHUTOFF, BUILD…",
		Agent: "Servers of the project, newest first: name, status, flavor, addresses per network (floating marked), zone, Nova's fault for one in ERROR; `status` filters (ACTIVE, ERROR, SHUTOFF…).",
		Run:   runServerList,
	},
		plugin.Field{Name: "status", Type: plugin.String, Default: "", Help: "only servers in this state, such as ERROR or SHUTOFF"},
		plugin.Field{Name: "name", Type: plugin.String, Default: "", Help: "only servers whose name matches this regular expression, as Nova filters"},
		limitField("server.list.limit", 100, "how many servers to list"),
	)
}

func runServerList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		q := url.Values{"limit": {strconv.Itoa(limit)}}
		if st := strings.TrimSpace(req.String("status")); st != "" {
			q.Set("status", strings.ToUpper(st))
		}
		if n := strings.TrimSpace(req.String("name")); n != "" {
			q.Set("name", n)
		}
		var answer struct {
			Servers []serverRep `json:"servers"`
			Links   []link      `json:"servers_links"`
		}
		if verr := s.get(ctx, computeTypes, "servers/detail", q, &answer); verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Name"), {Name: "Status", Kind: view.KindStatus}, {Name: "Flavor", Priority: 1},
			col("Addresses"), {Name: "Zone", Priority: 3}, {Name: "Created", Kind: view.KindTimestamp, Priority: 2}, col("Fault"),
			idCol(answer.Servers, func(sv serverRep) string { return sv.Name })}}
		for _, sv := range answer.Servers {
			flavor := sv.Flavor.OriginalName
			if flavor == "" {
				flavor = sv.Flavor.ID
			}
			t.Add(view.Plain(sv.Name), serverCell(sv.Status), view.Plain(flavor), view.Plain(addresses(sv)),
				view.Plain(sv.Zone), stampCell(time.Time(sv.Created)), view.Plain(fault(sv)), view.Plain(sv.ID))
		}
		if hasNext(answer.Links) {
			t = partial(t, limit, "server", req.Surface())
		}
		return finish(t, "no servers"), nil
	})
}

func fault(sv serverRep) string {
	if sv.Fault == nil {
		return ""
	}
	return format.Clip(sv.Fault.Message, 100)
}

func addresses(sv serverRep) string {
	nets := make([]string, 0, len(sv.Addresses))
	for net := range sv.Addresses {
		nets = append(nets, net)
	}
	sort.Strings(nets)
	parts := make([]string, 0, len(nets))
	for _, net := range nets {
		var addrs []string
		for _, a := range sv.Addresses[net] {
			if a.Type == "floating" {
				addrs = append(addrs, a.Addr+" (floating)")
			} else {
				addrs = append(addrs, a.Addr)
			}
		}
		parts = append(parts, net+": "+strings.Join(addrs, ", "))
	}
	return strings.Join(parts, "; ")
}

func serverCell(status string) view.Cell {
	word := strings.ToLower(status)
	switch status {
	case "ACTIVE":
		return view.Status(word, "ok")
	case "ERROR":
		return view.Status(word, "fail")
	case "SHUTOFF", "SUSPENDED", "PAUSED", "SHELVED", "SHELVED_OFFLOADED":
		return view.Status(strings.ReplaceAll(word, "_", " "), "off")
	case "UNKNOWN":
		return view.Status(word, "unknown")
	}
	return view.Status(strings.ReplaceAll(word, "_", " "), "info")
}

// networkCell is how Neutron says a network or a floating address is: ACTIVE,
// DOWN, ERROR, or BUILD while it is made.
func networkCell(status string) view.Cell {
	word := strings.ToLower(status)
	switch status {
	case "ACTIVE":
		return view.Status(word, "ok")
	case "DOWN", "ERROR":
		return view.Status(word, "fail")
	}
	return view.Status(word, "info")
}

// --- networks --------------------------------------------------------------

type networkRep struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Shared   bool     `json:"shared"`
	External bool     `json:"router:external"`
	Subnets  []string `json:"subnets"`
	MTU      int      `json:"mtu"`
}

func networkListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "openstack.network.list",
		Title:       "Networks",
		Summary:     "The networks the project sees: its own, shared ones and external ones",
		Keywords:    []string{"neutron", "subnets", "networking"},
		Description: "Each network's name, status, whether it is shared or external (where floating addresses come from), its subnet count and MTU.",
		Agent:       "Networks visible to the project: name, status, shared, external, subnet count, MTU.",
		Run:         runNetworkList,
	},
		limitField("network.list.limit", 100, "how many networks to list"),
	)
}

func runNetworkList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		var answer struct {
			Networks []networkRep `json:"networks"`
			Links    []link       `json:"networks_links"`
		}
		if verr := s.get(ctx, networkTypes, s.neutronPath("networks"), url.Values{"limit": {strconv.Itoa(limit)}}, &answer); verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Name"), {Name: "Status", Kind: view.KindStatus}, col("Shared"),
			col("External"), {Name: "Subnets", Kind: view.KindNumber}, {Name: "MTU", Kind: view.KindNumber},
			idCol(answer.Networks, func(n networkRep) string { return n.Name })}}
		for _, n := range answer.Networks {
			t.Add(view.Plain(n.Name), networkCell(n.Status), view.Plain(yesNo(n.Shared)), view.Plain(yesNo(n.External)),
				view.Count(len(n.Subnets)), view.Count(n.MTU), view.Plain(n.ID))
		}
		if hasNext(answer.Links) {
			t = partial(t, limit, "network", req.Surface())
		}
		return finish(t, "no networks"), nil
	})
}

// neutronPath is a Neutron resource's path below its endpoint, which some
// catalogs publish with the API version and most without.
func (s *session) neutronPath(resource string) string {
	if base, verr := s.endpoint(networkTypes...); verr == nil && strings.HasSuffix(base, "/v2.0") {
		return resource
	}
	return "v2.0/" + resource
}

// --- volumes ---------------------------------------------------------------

type volumeRep struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Size        int    `json:"size"`
	VolumeType  string `json:"volume_type"`
	Bootable    string `json:"bootable"`
	Attachments []struct {
		ServerID string `json:"server_id"`
		Device   string `json:"device"`
	} `json:"attachments"`
	Created stamp `json:"created_at"`
}

func volumeListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "openstack.volume.list",
		Title:       "Volumes",
		Summary:     "The project's block storage volumes: state, size, type and what they are attached to",
		Keywords:    []string{"cinder", "disks"},
		Examples:    []plugin.Example{{Title: "volumes nothing uses", Inputs: map[string]any{"status": "available"}}},
		Description: "Each volume's name, status, size, type, whether it boots, and the server and device it is attached to. `status: available` lists the ones attached to nothing.",
		Agent:       "Volumes of the project: name, status, size in GiB, type, bootable, attachment (server and device); `status: available` is the unattached ones.",
		Run:         runVolumeList,
	},
		plugin.Field{Name: "status", Type: plugin.String, Default: "", Help: "only volumes in this state, such as available or error"},
		limitField("volume.list.limit", 100, "how many volumes to list"),
	)
}

func runVolumeList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		q := url.Values{"limit": {strconv.Itoa(limit)}}
		if st := strings.TrimSpace(req.String("status")); st != "" {
			q.Set("status", strings.ToLower(st))
		}
		var answer struct {
			Volumes []volumeRep `json:"volumes"`
			Links   []link      `json:"volumes_links"`
		}
		if verr := s.get(ctx, volumeTypes, "volumes/detail", q, &answer); verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Name"), {Name: "Status", Kind: view.KindStatus}, {Name: "Size", Kind: view.KindBytes},
			{Name: "Type", Priority: 2}, {Name: "Bootable", Priority: 4}, {Name: "Attached to", Priority: 1},
			{Name: "Created", Kind: view.KindTimestamp, Priority: 3},
			idCol(answer.Volumes, func(v volumeRep) string { return v.Name })}}
		for _, v := range answer.Volumes {
			var attached []string
			for _, a := range v.Attachments {
				attached = append(attached, a.ServerID+" "+a.Device)
			}
			t.Add(view.Plain(v.Name), volumeCell(v.Status), view.Size(strconv.Itoa(v.Size)+" GiB", int64(v.Size)<<30),
				view.Plain(v.VolumeType), view.Plain(v.Bootable), view.Plain(strings.Join(attached, ", ")),
				stampCell(time.Time(v.Created)), view.Plain(v.ID))
		}
		if hasNext(answer.Links) {
			t = partial(t, limit, "volume", req.Surface())
		}
		return finish(t, "no volumes"), nil
	})
}

func volumeCell(status string) view.Cell {
	switch {
	case status == "in-use" || status == "available":
		return view.Status(status, "ok")
	case strings.HasPrefix(status, "error"):
		return view.Status(strings.ReplaceAll(status, "_", " "), "fail")
	}
	return view.Status(strings.ReplaceAll(status, "_", " "), "info")
}

// --- overview --------------------------------------------------------------

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.overview",
		Title:    "Cloud project",
		Summary:  "One project at a glance: servers in error, and how much of each quota is spent",
		Keywords: []string{"summary", "status", "limits"},
		Refresh:  5 * time.Minute,
		Description: "The first row, `status`, is the verdict: ok, or warn with the reason — a server in ERROR, " +
			"a quota nine-tenths spent, or a part that could not be read. Then the project and region, and the instances, cores, RAM and " +
			"volume storage used against their quotas. A service the cloud does not offer is left out.",
		Agent: "`status` (ok, or warn for a server in ERROR, a quota at 90% or a part that could not be read), project, region, then instances, cores, RAM and volume gigabytes used against quota.",
		Run:   runOverview,
	})
}

// erroredCounted is how many servers in ERROR the overview counts. One more is
// asked for, which is what tells a full count from the first part of a longer one.
const erroredCounted = 20

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		var warns, unread []string
		rows := []view.Pair{{Key: "project", Value: s.project}}
		if s.region != "" {
			rows = append(rows, view.Pair{Key: "region", Value: s.region})
		}
		add := func(k, v string) { rows = append(rows, view.Pair{Key: k, Value: v}) }
		missed := func(k, what string, verr *view.Error) {
			add(k, view.CouldNotRead(verr.Message))
			unread = append(unread, what)
		}
		usage := func(key, unit string, used, max int) {
			if max < 0 {
				add(key, strconv.Itoa(used)+unit+" of no limit")
				return
			}
			add(key, strconv.Itoa(used)+unit+" of "+strconv.Itoa(max)+unit)
			if max > 0 && used*10 >= max*9 {
				warns = append(warns, key+" quota "+strconv.Itoa(used*100/max)+"% spent")
			}
		}

		var compute struct {
			Limits struct {
				Absolute map[string]int `json:"absolute"`
			} `json:"limits"`
		}
		if _, missing := s.endpoint(computeTypes...); missing == nil {
			if verr := s.get(ctx, computeTypes, "limits", nil, &compute); verr != nil {
				missed("compute", "compute", verr)
			} else {
				a := compute.Limits.Absolute
				usage("instances", "", a["totalInstancesUsed"], a["maxTotalInstances"])
				usage("cores", "", a["totalCoresUsed"], a["maxTotalCores"])
				usage("ram", " MiB", a["totalRAMUsed"], a["maxTotalRAMSize"])
			}
			var errored struct {
				Servers []struct{ Name string } `json:"servers"`
			}
			q := url.Values{"status": {"ERROR"}, "limit": {strconv.Itoa(erroredCounted + 1)}}
			if verr := s.get(ctx, computeTypes, "servers", q, &errored); verr != nil {
				missed("in error", "servers in error", verr)
			} else if len(errored.Servers) > 0 {
				names := make([]string, 0, len(errored.Servers))
				for _, sv := range errored.Servers {
					names = append(names, sv.Name)
				}
				add("in error", format.Clip(strings.Join(names, ", "), 120))
				count := format.CountOf(len(errored.Servers), "server")
				if len(errored.Servers) > erroredCounted {
					count = "more than " + format.CountOf(erroredCounted, "server")
				}
				warns = append(warns, count+" in ERROR")
			}
		}
		var volume struct {
			Limits struct {
				Absolute map[string]int `json:"absolute"`
			} `json:"limits"`
		}
		if _, missing := s.endpoint(volumeTypes...); missing == nil {
			if verr := s.get(ctx, volumeTypes, "limits", nil, &volume); verr != nil {
				missed("volumes", "volumes", verr)
			} else {
				a := volume.Limits.Absolute
				usage("volumes", "", a["totalVolumesUsed"], a["maxTotalVolumes"])
				usage("volume storage", " GiB", a["totalGigabytesUsed"], a["maxTotalVolumeGigabytes"])
			}
		}

		status := "ok"
		switch {
		case len(warns) > 0:
			status = "warn — " + strings.Join(warns, "; ")
		case len(unread) > 0:
			status = "warn — " + strings.Join(unread, ", ") + " could not be read"
		}
		return view.KeyValue{Pairs: append([]view.Pair{{Key: "status", Value: status}}, rows...)}, nil
	})
}
