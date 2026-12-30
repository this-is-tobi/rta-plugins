package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// actionsShown is how many of the actions Nova recorded the page has, the latest ones.
const actionsShown = 10

// showServer is enter on a row of servers, whose section is the page's where there are
// several lists. By the id and not the name, unlike the keys that change a server: those
// are asked about in a line a person reads, and this one opens the page of the row it is
// on although two servers share its name.
func showServer(section string) plugin.Action {
	return plugin.Action{Key: "enter", Label: "show", Target: "openstack.server.show", Source: plugin.ActionRow, Bare: true,
		Seed: map[string]string{"server": "ID"}, Section: section}
}

func serverShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.server.show",
		Title:    "Server",
		Summary:  "One server in detail: its state and fault, flavor, image, addresses, volumes and the last actions on it",
		Keywords: []string{"describe", "instance", "vm", "nova", "fault", "history"},
		Examples: []plugin.Example{{Title: "one server's page", Inputs: map[string]any{"server": "web-1"}}},
		Description: "Its status, with the fault Nova recorded for one in ERROR; its power and what is being done to it, where the " +
			"status does not say as much; flavor with vCPUs, memory and disk, image, zone, key pair, when it was created and " +
			"launched, the addresses it has on each network (floating ones marked), security groups and tags. Then the volumes " +
			"attached, with size and device, and the last " + format.CountOf(actionsShown, "action") + " Nova recorded: what, when, by which request, and " +
			"whether it failed. The host is there where Nova tells it, which it does an administrator.\n\n" +
			"The user data, the console's text and the values of the metadata are left out, of which only the names are " +
			"shown: they hold passwords often enough, and this read asks for no grant.\n\n" +
			"Five calls at most after the token: the server by its name and then by its id, the image, the volumes of the " +
			"project and the actions. A part the credentials may not read is said in a warning, and the rest stands.",
		Agent: "One server by `server` (name or id): status and fault, power and task where they differ, flavor (vCPUs, memory, " +
			"disk), image, zone, key pair, addresses (floating marked), security groups, tags, metadata names, attached volumes, " +
			"last actions. Never user data, console text or metadata values.",
		Run: runServerShow,
	}, serverField("the server to show"))
}

// serverDetail is what the page reads of a server's own record. That holds more for
// whoever may see it, the user data and a fault's traceback among it, and what has no field
// here is on no page.
type serverDetail struct {
	serverRep
	Image    imageID `json:"image"`
	Metadata names   `json:"metadata"`
	KeyName  string  `json:"key_name"`
	Host     string  `json:"OS-EXT-SRV-ATTR:host"`
	Launched stamp   `json:"OS-SRV-USG:launched_at"`
	Power    int     `json:"OS-EXT-STS:power_state"`
	Task     string  `json:"OS-EXT-STS:task_state"`
	Groups   []struct {
		Name string `json:"name"`
	} `json:"security_groups"`
	Attached []struct {
		ID string `json:"id"`
	} `json:"os-extended-volumes:volumes_attached"`
	Tags []string `json:"tags"`
}

// imageID is the image a server was made from: an object with its id, or, for one that
// boots from a volume, the empty string.
type imageID string

func (i *imageID) UnmarshalJSON(b []byte) error {
	var image struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(b, &image) == nil {
		*i = imageID(image.ID)
	}
	return nil
}

// names is the keys of an object, whose values are dropped as they are read.
type names []string

func (n *names) UnmarshalJSON(b []byte) error {
	var of map[string]json.RawMessage
	if err := json.Unmarshal(b, &of); err != nil {
		return err
	}
	*n = slices.Sorted(maps.Keys(of))
	return nil
}

// powerWords are Nova's power states. 0 is that it does not know, and says nothing.
var powerWords = map[int]string{1: "running", 3: "paused", 4: "shut down", 6: "crashed", 7: "suspended"}

// powerSaid is the power each status says on its own. A suspended guest is saved and shut
// down by one hypervisor, and held by another.
var powerSaid = map[string][]int{"ACTIVE": {1}, "PAUSED": {3}, "SHUTOFF": {4}, "SUSPENDED": {4, 7},
	"SHELVED": {4}, "SHELVED_OFFLOADED": {4}}

type actionRep struct {
	Action  string `json:"action"`
	Request string `json:"request_id"`
	Started stamp  `json:"start_time"`
	// Message is "Error" for one that failed. Nova records nothing for one that went
	// well, nor for one that has not ended.
	Message string `json:"message"`
}

func runServerShow(ctx context.Context, req plugin.Request) (view.View, error) {
	ref := strings.TrimSpace(req.String("server"))
	if ref == "" {
		return nil, unnamedServer(req)
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		sv, verr := s.readServer(ctx, ref)
		if verr != nil {
			return nil, verr
		}
		p := plugin.NewPage(ctx, req)
		unread := func(what string, verr *view.Error) {
			p.Warn(view.Errorf("openstack.server.partial", "%s could not be read: %s", what, verr.Message).WithHint(verr.Hint))
		}
		p.PutAs("server", "server", s.serverCard(sv, s.imageLine(ctx, string(sv.Image), unread)))
		p.PutAs("volumes", "volumes", s.volumesOf(ctx, sv, unread))
		var recorded struct {
			Actions []actionRep `json:"instanceActions"`
		}
		if verr := s.get(ctx, computeTypes, "servers/"+url.PathEscape(sv.ID)+"/os-instance-actions", nil, &recorded); verr != nil {
			unread("the actions", verr)
		} else {
			p.PutAs("actions", "last actions", actionsTable(recorded.Actions, sv.Task != ""))
		}
		return p.View(), nil
	})
}

// readServer is the whole record of the one server ref denotes, found as findServer finds
// the one to act on. An id is read at once, which is what a row gives, and looked for as a
// name only where it is no server's.
func (s *session) readServer(ctx context.Context, ref string) (serverDetail, *view.Error) {
	var one struct {
		Server serverDetail `json:"server"`
	}
	read := func(id string) *view.Error {
		return s.get(ctx, computeTypes, "servers/"+url.PathEscape(id), nil, &one)
	}
	if uuidShape.MatchString(ref) {
		if verr := read(ref); verr == nil || verr.Code != "openstack.notfound" {
			return one.Server, verr
		}
	}
	found, verr := s.findServer(ctx, ref)
	if verr != nil {
		return serverDetail{}, verr
	}
	verr = read(found.ID)
	return one.Server, verr
}

// serverCard is the lines about the server itself. What somebody typed as a name is drawn
// as one, and none of it is a verdict.
func (s *session) serverCard(sv serverDetail, image string) view.KeyValue {
	var card view.KeyValue
	add := func(key, value string) {
		if value != "" {
			card.Pairs = append(card.Pairs, view.Pair{Key: key, Value: value, Status: view.GradePlain})
		}
	}
	at := func(key string, t time.Time) {
		if !t.IsZero() {
			add(key, format.When(t))
		}
	}
	add("name", plugin.ListedName(sv.Name))
	add("id", sv.ID)
	status := serverCell(sv.Status)
	card.Pairs = append(card.Pairs, view.Pair{Key: "status", Value: status.Text, Status: view.Grade(status.Value)})
	add("fault", sv.reason())
	at("failed", sv.failedAt())
	if word, said := powerWords[sv.Power], powerSaid[sv.Status]; word != "" && !slices.Contains(said, sv.Power) {
		line := view.Pair{Key: "power", Value: word, Status: view.GradePlain}
		if said != nil {
			line.Status = view.GradeWarn
		}
		card.Pairs = append(card.Pairs, line)
	}
	if !strings.HasPrefix(sv.Task, strings.ToLower(sv.Status)) {
		add("task", stateWords(sv.Task))
	}
	add("flavor", flavorLine(sv.serverRep))
	add("image", image)
	add("addresses", oneLine(addresses(sv.serverRep)))
	groups := make([]string, 0, len(sv.Groups))
	for _, g := range sv.Groups {
		groups = append(groups, g.Name)
	}
	// Nova names a group once for each port that has it.
	add("security groups", listOf(slices.Compact(slices.Sorted(slices.Values(groups)))))
	add("key pair", plugin.ListedName(sv.KeyName))
	add("tags", listOf(sv.Tags))
	add("metadata names", listOf(sv.Metadata))
	add("zone", oneLine(sv.Zone))
	add("host", oneLine(sv.Host))
	at("created", time.Time(sv.Created))
	at("launched", time.Time(sv.Launched))
	add("project", s.project)
	add("region", s.regionOf(computeTypes))
	return card
}

// listOf is names in a line, each drawn as one.
func listOf(of []string) string {
	drawn := make([]string, len(of))
	for i, n := range of {
		drawn[i] = plugin.ListedName(n)
	}
	return strings.Join(drawn, ", ")
}

// flavorLine is the flavor with what it gives: a name says that only to who chose it. A
// flavor without a disk of its own is one for servers that boot from a volume.
func flavorLine(sv serverRep) string {
	name, f := oneLine(firstOf(sv.Flavor.OriginalName, sv.Flavor.ID)), sv.Flavor
	if f.VCPUs == 0 {
		return name
	}
	line := name + " (" + format.CountOf(f.VCPUs, "vCPU") + ", " + amount(float64(f.RAM)/1024) + " GiB of memory"
	if f.Disk > 0 {
		line += ", " + amount(float64(f.Disk)) + " GiB of disk"
	}
	return line + ")"
}

// imageLine is what the server was made from, by the name Glance has for it, and by the id
// alone where the name is not to be had. That a cloud offers this project no images is no
// part of the page unread.
func (s *session) imageLine(ctx context.Context, id string, unread func(string, *view.Error)) string {
	if id == "" {
		return "none, it boots from a volume"
	}
	at, missing := s.endpoint(imageTypes...)
	if missing != nil {
		return id
	}
	path := "images/" + url.PathEscape(id)
	if !strings.HasSuffix(at.URL, "/v2") {
		path = "v2/" + path
	}
	var image struct {
		Name string `json:"name"`
	}
	if verr := s.get(ctx, imageTypes, path, nil, &image); verr != nil {
		if verr.Code == "openstack.notfound" {
			return id + ", which is deleted or no longer shared with the project"
		}
		unread("the image's name", verr)
	}
	if image.Name == "" {
		return id
	}
	return plugin.ListedName(image.Name) + " (" + id + ")"
}

// volumesOf is the volumes attached to sv. Nova knows their ids and Cinder the rest, from
// one listing of the project: it has no call for the volumes of a server.
func (s *session) volumesOf(ctx context.Context, sv serverDetail, unread func(string, *view.Error)) view.Table {
	known := map[string]volumeRep{}
	var refused *view.Error
	if len(sv.Attached) > 0 {
		var answer struct {
			Volumes []volumeRep `json:"volumes"`
		}
		refused = s.get(ctx, volumeTypes, "volumes/detail", url.Values{"limit": {strconv.Itoa(volumesRead)}}, &answer)
		for _, v := range answer.Volumes {
			known[v.ID] = v
		}
	}
	rows := make([]volumeRep, 0, len(sv.Attached))
	for _, a := range sv.Attached {
		v, ok := known[a.ID]
		if !ok && refused == nil {
			refused = view.Errorf("openstack.notfound", "Cinder does not name every one among the project's %d newest volumes", volumesRead)
		}
		v.ID = a.ID
		rows = append(rows, v)
	}
	if refused != nil {
		unread("the size and device of the volumes", refused)
	}
	t := view.Table{Columns: []view.Column{{Name: "Name", Kind: view.KindName}, {Name: "Status", Kind: view.KindStatus},
		{Name: "Size", Kind: view.KindBytes}, col("Device"), {Name: "Type", Priority: 1},
		idCol(rows, func(v volumeRep) string { return v.Name })}}
	for _, v := range rows {
		status, size, device := view.Plain(""), view.Plain(""), ""
		if v.Status != "" {
			status, size = volumeCell(v.Status), sizeCell(v)
		}
		for _, a := range v.Attachments {
			if a.ServerID == sv.ID {
				device = a.Device
			}
		}
		t.Add(nameCell(v.Name), status, size, view.Plain(oneLine(device)), view.Plain(oneLine(v.VolumeType)), view.Plain(v.ID))
	}
	return finish(t, "no volume is attached")
}

// actionsTable is the last of what was done to a server. Nova says of an action that it
// failed and not that it went well, so one it says nothing of is under way while the
// server is busy, if it is the latest.
func actionsTable(recorded []actionRep, busy bool) view.Table {
	t := view.Table{Total: len(recorded), Empty: "Nova recorded no action", Columns: []view.Column{
		{Name: "Started", Kind: view.KindTimestamp}, {Name: "Action", Role: view.RoleTitle},
		{Name: "Result", Kind: view.KindStatus}, {Name: "Request", Role: view.RoleID, Priority: 1}}}
	slices.SortStableFunc(recorded, func(a, b actionRep) int { return time.Time(b.Started).Compare(time.Time(a.Started)) })
	for i, a := range recorded[:min(len(recorded), actionsShown)] {
		result := view.Status("no error", view.GradeOK)
		switch {
		case a.Message != "":
			result = view.Status(strings.ToLower(oneLine(a.Message)), view.GradeFail)
		case busy && i == 0:
			result = view.Status("under way", view.GradeRunning)
		}
		started := view.Plain("")
		if at := time.Time(a.Started); !at.IsZero() {
			started = view.Ago(at)
		}
		t.Add(started, view.Plain(oneLine(a.Action)), result, view.Plain(a.Request))
	}
	return t
}
