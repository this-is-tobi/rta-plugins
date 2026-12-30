package main

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

var (
	computeTypes = []string{"compute"}
	networkTypes = []string{"network"}
	volumeTypes  = []string{"block-storage", "volumev3", "volume"}
	imageTypes   = []string{"image"}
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

// askFor is one past the limit of a listing. Nova, Cinder and Neutron give a
// next link to any page that is full, which a list of exactly the limit is, so a
// link alone does not tell a list that was cut from one that is all there is.
func askFor(limit int) string { return strconv.Itoa(limit + 1) }

// bounded cuts rows back to limit, and says whether the list goes on: past the
// rows cut off, or past a page the cloud capped below what was asked, which it
// marks with a next link.
func bounded[T any](rows []T, limit int, links []link) ([]T, bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, hasNext(links)
}

// The project and the region of a row are the same on every one of a list, and no news to
// whoever reads it: a line too short for the whole does without them before anything else.
// They are for the keys on the row, which act there and nowhere else (rowKey).
const (
	projectColumn = "Project"
	regionColumn  = "Region"
)

func placeColumns() []view.Column {
	return []view.Column{{Name: projectColumn, Priority: 11}, {Name: regionColumn, Priority: 10}}
}

func (s *session) placeCells(types []string) []view.Cell {
	return []view.Cell{view.Plain(s.project), view.Plain(s.regionOf(types))}
}

// --- servers ---------------------------------------------------------------

type serverRep struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Flavor struct {
		OriginalName string `json:"original_name"`
		ID           string `json:"id"`
		VCPUs        int    `json:"vcpus"`
		RAM          int    `json:"ram"`  // in MiB
		Disk         int    `json:"disk"` // in GiB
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
		Created stamp  `json:"created"`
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
			"marked), availability zone and, for one in ERROR, the fault Nova recorded — which says why; and the " +
			"project and region they are all in. " +
			"Newest first. `status` filters as Nova does: ACTIVE, ERROR, SHUTOFF, BUILD…",
		Agent: "Servers of the project, newest first: name, status, flavor, addresses per network (floating marked), zone, Nova's fault for one in ERROR, project and region; `status` filters (ACTIVE, ERROR, SHUTOFF…).",
		Actions: []plugin.Action{
			showServer(""),
			rowKey("R", "restart", "openstack.server.restart", "server", "Name"),
			rowKey("X", "stop", "openstack.server.stop", "server", "Name"),
			rowKey("s", "start", "openstack.server.start", "server", "Name"),
		},
		Run: runServerList,
	},
		plugin.Field{Name: "status", Type: plugin.String, Default: "", Help: "only servers in this state, such as ERROR or SHUTOFF"},
		plugin.Field{Name: "name", Type: plugin.String, Default: "", Help: "only servers whose name matches this regular expression, as Nova filters"},
		limitField("server.list.limit", 100, "how many servers to list"),
	)
}

func runServerList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		q := url.Values{"limit": {askFor(limit)}}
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
		servers, more := bounded(answer.Servers, limit, answer.Links)
		t := view.Table{Columns: []view.Column{{Name: "Name", Kind: view.KindName}, {Name: "Status", Kind: view.KindStatus}, {Name: "Flavor", Priority: 1},
			col("Addresses"), {Name: "Zone", Priority: 3}, {Name: "Created", Kind: view.KindTimestamp, Priority: 2}, col("Fault"),
			idCol(servers, func(sv serverRep) string { return sv.Name })}}
		t.Columns = append(t.Columns, placeColumns()...)
		for _, sv := range servers {
			flavor := sv.Flavor.OriginalName
			if flavor == "" {
				flavor = sv.Flavor.ID
			}
			t.Add(append([]view.Cell{nameCell(sv.Name), serverCell(sv.Status), view.Plain(flavor), view.Plain(addresses(sv)),
				view.Plain(sv.Zone), stampCell(time.Time(sv.Created)), view.Plain(sv.reason()), view.Plain(sv.ID)},
				s.placeCells(computeTypes)...)...)
		}
		return listing(t, "no servers", more, limit, "server", req.Surface()), nil
	})
}

// reason is why the server is in ERROR, as Nova recorded it and on one line.
func (sv serverRep) reason() string {
	if sv.Fault == nil {
		return ""
	}
	return oneLine(sv.Fault.Message)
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
		return view.Status(word, view.GradeOK)
	case "ERROR":
		return view.Status(word, view.GradeFail)
	case "SHUTOFF", "SUSPENDED", "PAUSED", "SHELVED", "SHELVED_OFFLOADED":
		return view.Status(strings.ReplaceAll(word, "_", " "), view.GradeInfo)
	case "UNKNOWN":
		return view.Status(word, view.GradeWarn)
	case "BUILD", "REBUILD", "REBOOT", "HARD_REBOOT", "RESIZE", "REVERT_RESIZE", "MIGRATING", "PASSWORD":
		return view.Status(strings.ReplaceAll(word, "_", " "), view.GradeRunning)
	}
	return view.Status(strings.ReplaceAll(word, "_", " "), view.GradeInfo)
}

// networkCell is how Neutron says a network or a floating address is: ACTIVE,
// DOWN, ERROR, or BUILD while it is made.
func networkCell(status string) view.Cell {
	word := strings.ToLower(status)
	switch status {
	case "ACTIVE":
		return view.Status(word, view.GradeOK)
	case "DOWN", "ERROR":
		return view.Status(word, view.GradeFail)
	case "BUILD":
		return view.Status(word, view.GradeRunning)
	}
	return view.Status(word, view.GradeInfo)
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
		if verr := s.get(ctx, networkTypes, s.neutronPath("networks"), url.Values{"limit": {askFor(limit)}}, &answer); verr != nil {
			return nil, verr
		}
		networks, more := bounded(answer.Networks, limit, answer.Links)
		t := view.Table{Columns: []view.Column{col("Name"), {Name: "Status", Kind: view.KindStatus}, col("Shared"),
			col("External"), {Name: "Subnets", Kind: view.KindNumber}, {Name: "MTU", Kind: view.KindNumber},
			idCol(networks, func(n networkRep) string { return n.Name })}}
		for _, n := range networks {
			t.Add(view.Plain(n.Name), networkCell(n.Status), view.Plain(yesNo(n.Shared)), view.Plain(yesNo(n.External)),
				view.Count(len(n.Subnets)), view.Count(n.MTU), view.Plain(n.ID))
		}
		return listing(t, "no networks", more, limit, "network", req.Surface()), nil
	})
}

// neutronPath is a Neutron resource's path below its endpoint, which some
// catalogs publish with the API version and most without.
func (s *session) neutronPath(resource string) string {
	if at, verr := s.endpoint(networkTypes...); verr == nil && strings.HasSuffix(at.URL, "/v2.0") {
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
	Updated stamp `json:"updated_at"`
}

func volumeListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "openstack.volume.list",
		Title:       "Volumes",
		Summary:     "The project's block storage volumes: state, size, type and what they are attached to",
		Keywords:    []string{"cinder", "disks"},
		Examples:    []plugin.Example{{Title: "volumes nothing uses", Inputs: map[string]any{"status": "available"}}},
		Description: "Each volume's name, status, size, type, whether it boots, the server and device it is attached to, and the project and region they are all in. `status: available` lists the ones attached to nothing.",
		Agent:       "Volumes of the project: name, status, size in GiB, type, bootable, attachment (server and device), project and region; `status: available` is the unattached ones.",
		Actions:     []plugin.Action{snapshotRow()},
		Run:         runVolumeList,
	},
		plugin.Field{Name: "status", Type: plugin.String, Default: "", Help: "only volumes in this state, such as available or error"},
		limitField("volume.list.limit", 100, "how many volumes to list"),
	)
}

// snapshotRow is the key that takes a snapshot of the volume of a row.
//
// Its name is mapped to a column the row does not have, so that the row leaves it alone.
// The two are called alike, and the volume's own would be taken for the snapshot's.
func snapshotRow() plugin.Action {
	a := rowKey("B", "snapshot", "openstack.volume.snapshot", "volume", "Name")
	a.Seed["name"] = "Snapshot"
	return a
}

func runVolumeList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		q := url.Values{"limit": {askFor(limit)}}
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
		volumes, more := bounded(answer.Volumes, limit, answer.Links)
		t := view.Table{Columns: []view.Column{{Name: "Name", Kind: view.KindName}, {Name: "Status", Kind: view.KindStatus}, {Name: "Size", Kind: view.KindBytes},
			{Name: "Type", Priority: 2}, {Name: "Bootable", Priority: 4}, {Name: "Attached to", Priority: 1},
			{Name: "Created", Kind: view.KindTimestamp, Priority: 3},
			idCol(volumes, func(v volumeRep) string { return v.Name })}}
		t.Columns = append(t.Columns, placeColumns()...)
		for _, v := range volumes {
			var attached []string
			for _, a := range v.Attachments {
				attached = append(attached, a.ServerID+" "+a.Device)
			}
			t.Add(append([]view.Cell{nameCell(v.Name), volumeCell(v.Status), sizeCell(v),
				view.Plain(v.VolumeType), view.Plain(v.Bootable), view.Plain(strings.Join(attached, ", ")),
				stampCell(time.Time(v.Created)), view.Plain(v.ID)}, s.placeCells(volumeTypes)...)...)
		}
		return listing(t, "no volumes", more, limit, "volume", req.Surface()), nil
	})
}

func sizeCell(v volumeRep) view.Cell {
	return view.Size(strconv.Itoa(v.Size)+" GiB", int64(v.Size)<<30)
}

// stateWords is a volume's state as a reader says it: "error deleting".
func stateWords(status string) string { return oneLine(strings.ReplaceAll(status, "_", " ")) }

func volumeCell(status string) view.Cell {
	switch {
	case status == "in-use" || status == "available":
		return view.Status(status, view.GradeOK)
	case strings.HasPrefix(status, "error"):
		return view.Status(stateWords(status), view.GradeFail)
	case strings.HasSuffix(status, "ing"), status == "backing-up", status == "restoring-backup":
		return view.Status(stateWords(status), view.GradeRunning)
	}
	return view.Status(stateWords(status), view.GradeInfo)
}
