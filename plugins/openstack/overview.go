package main

import (
	"cmp"
	"context"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.overview",
		Title:    "Cloud project",
		Summary:  "One project at a glance: servers in error, and how much of each quota is spent",
		Keywords: []string{"summary", "status", "limits", "quota"},
		Refresh:  5 * time.Minute,
		Detailed: true,
		Actions:  erroredKeys(),
		Description: "The first row, `status`, is the verdict: ok, or warn with the first thing to look at — a server " +
			"in ERROR, a quota nearly spent, or a part that could not be read. Then the servers in ERROR, each with " +
			"how long ago it failed and, for one alone, the fault Nova recorded; the instances, cores, RAM, volumes " +
			"and volume storage used against their quotas, the one nearest its limit first; and the project and " +
			"region. A service the cloud does not offer is left out.\n\n" +
			"A quota warns from nine tenths of its limit, which is when the next server or volume may be refused and " +
			"there is still time to ask for more or to free some. One of fewer than ten has no nine tenths before the " +
			"whole and is never graded, since a project sized for three servers that has its three is as it was meant " +
			"to be; nor is one without a limit.\n\n" +
			"`detail` adds a table of the servers in ERROR with the whole of each fault, the volumes in error, and the " +
			"network quotas: ports, networks, floating IPs and the rest. Of those only the ports are graded, since " +
			"every server takes one; the only floating IP of one, in use, is nothing to act on. Neutron decides who " +
			"may read its quotas, and where a cloud refuses them to this role the page says so and does not grade it.",
		Agent: "`status` (ok, or warn: a server in ERROR, a quota of ten or more at 90%, or a part that could not be read), " +
			"then servers in ERROR with their age, each quota as share, used and limit with the nearest to its limit first, " +
			"project and region. `numbers` holds each share as `<quota>_used_percent`. `detail` adds the servers in ERROR " +
			"with Nova's fault, the volumes in error and Neutron's quotas.",
		Run: runOverview,
	})
}

// erroredKeys are the page of a server in ERROR and what is done to one: it is stopped, or
// power-cycled. Not started, which only a stopped one is.
//
// The restart opens its form and does not ask in a line: the soft reboot that a line would
// ask about is refused by a server that is not running, so there is a box to tick first.
func erroredKeys() []plugin.Action {
	restart := rowKey("R", "restart", "openstack.server.restart", "server", "Server")
	restart.Confirm = false
	keys := []plugin.Action{restart, rowKey("X", "stop", "openstack.server.stop", "server", "Server")}
	for i := range keys {
		keys[i].Section = "servers"
	}
	return append([]plugin.Action{showServer("servers")}, keys...)
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		o := s.readOverview(ctx)
		if !req.Bool("detail") {
			return o.summary(), nil
		}
		s.readDetail(ctx, o)
		return o.page(ctx, req), nil
	})
}

// overview is what one run read of a project, and what it could not.
type overview struct {
	project, region string
	// place is the cells of the two columns that say where each server is, for its keys.
	place []view.Cell

	servers []serverRep
	// moreServers is that there are more servers in ERROR than were read.
	moreServers bool
	compute     bool

	volumes     []volumeRep
	moreVolumes bool
	storage     bool

	quotas []quota
	// network is Neutron's quotas, for the page, and networkSays why there are
	// none where that is no trouble.
	network     []quota
	networkSays string

	unread []view.Pair
}

func (o *overview) missed(key string, verr *view.Error) {
	o.unread = append(o.unread, view.Pair{Key: key, Value: view.CouldNotRead(verr.Message)})
}

// erroredCounted is how many servers in ERROR the overview counts. One more is
// asked for, which is what tells a full count from the first part of a longer one.
const erroredCounted = 20

// limits is what Nova and Cinder answer to a question about theirs: what the
// project may have and what it has, -1 for no limit.
type limits struct {
	Limits struct {
		Absolute map[string]int `json:"absolute"`
	} `json:"limits"`
}

func (s *session) readOverview(ctx context.Context) *overview {
	o := &overview{project: s.project, region: s.region}
	if _, missing := s.endpoint(computeTypes...); missing == nil {
		o.place = s.placeCells(computeTypes)
		s.readCompute(ctx, o)
	}
	if _, missing := s.endpoint(volumeTypes...); missing == nil {
		var of limits
		if verr := s.get(ctx, volumeTypes, "limits", nil, &of); verr != nil {
			o.missed("volumes", verr)
		} else {
			a := of.Limits.Absolute
			o.quotas = append(o.quotas,
				quotaOf("volumes", "", a["totalVolumesUsed"], a["maxTotalVolumes"]),
				quotaOf("storage", "GiB", a["totalGigabytesUsed"], a["maxTotalVolumeGigabytes"]))
		}
	}
	return o
}

func (s *session) readCompute(ctx context.Context, o *overview) {
	var of limits
	if verr := s.get(ctx, computeTypes, "limits", nil, &of); verr != nil {
		o.missed("compute", verr)
	} else {
		a := of.Limits.Absolute
		ram := quotaOf("ram", "GiB", a["totalRAMUsed"], a["maxTotalRAMSize"])
		ram.used /= 1024 // Nova counts it in MiB
		if !ram.unlimited() {
			ram.limit /= 1024
		}
		o.quotas = append(o.quotas,
			quotaOf("instances", "", a["totalInstancesUsed"], a["maxTotalInstances"]),
			quotaOf("cores", "", a["totalCoresUsed"], a["maxTotalCores"]), ram)
	}
	var errored struct {
		Servers []serverRep `json:"servers"`
	}
	q := url.Values{"status": {"ERROR"}, "limit": {strconv.Itoa(erroredCounted + 1)}}
	if verr := s.get(ctx, computeTypes, "servers/detail", q, &errored); verr != nil {
		o.missed("in error", verr)
		return
	}
	o.compute = true
	o.servers = errored.Servers
	if o.moreServers = len(o.servers) > erroredCounted; o.moreServers {
		o.servers = o.servers[:erroredCounted]
	}
	slices.SortStableFunc(o.servers, func(a, b serverRep) int { return b.failedAt().Compare(a.failedAt()) })
}

// failedAt is when Nova recorded the fault that put the server in ERROR, and the
// zero time where it recorded none.
func (sv serverRep) failedAt() time.Time {
	if sv.Fault == nil {
		return time.Time{}
	}
	return time.Time(sv.Fault.Created)
}

// --- quotas ------------------------------------------------------------------

// quota is one limit of the project's and how much of it is taken, in unit.
type quota struct {
	name, unit  string
	used, limit float64
	// graded is that a new server or volume takes from it, so that one nearly
	// spent is a refusal to come. A network, a router or a floating IP is made
	// once and kept: a project that has the one it may have is not in trouble.
	graded bool
}

func quotaOf(name, unit string, used, limit int) quota {
	return quota{name: name, unit: unit, used: float64(used), limit: float64(limit), graded: true}
}

func (q quota) unlimited() bool { return q.limit < 0 }

// percent is how much of the quota is taken, and false where nothing is a share
// of it: one without a limit, and one of none at all.
func (q quota) percent() (float64, bool) {
	if q.limit <= 0 {
		return 0, false
	}
	return q.used * 100 / q.limit, true
}

// quotaGradedFrom is the smallest quota that is graded. Nine tenths of a limit
// is a warning with room left to act in, and a limit under ten has none: its
// nine tenths is the whole of it, and a small project that uses what it was
// given would be amber for good.
const quotaGradedFrom = 10

func (q quota) nearlySpent() bool {
	return q.graded && q.limit >= quotaGradedFrom && q.used*10 >= q.limit*9
}

// text puts the share first, which is what the lines are in the order of and
// what a narrow tile must not cut.
func (q quota) text() string {
	unit := ""
	if q.unit != "" {
		unit = " " + q.unit
	}
	if q.unlimited() {
		return amount(q.used) + unit + ", no limit"
	}
	of := amount(q.used) + "/" + amount(q.limit) + unit
	if share, ok := q.percent(); ok {
		// Cut and not rounded: 99.6% is not the whole of it.
		return strconv.Itoa(int(share)) + "%, " + of
	}
	return of
}

func amount(n float64) string {
	return strconv.FormatFloat(math.Round(n*10)/10, 'f', -1, 64)
}

// nearestFirst is quotas in the order of what is nearest to its limit, the ones
// that are a share of nothing last.
func nearestFirst(quotas []quota) []quota {
	return slices.SortedStableFunc(slices.Values(quotas), func(a, b quota) int {
		x, xok := a.percent()
		y, yok := b.percent()
		switch {
		case xok && yok:
			return cmp.Compare(y, x)
		case xok:
			return -1
		case yok:
			return 1
		}
		return 0
	})
}

// --- the summary -------------------------------------------------------------

// nameRoom is how much of a name somebody gave a server or a volume a line
// carries: the start of it says which, and the age after it is what a longer
// one would push off a tile.
const nameRoom = 24

func shortName(names ...string) string {
	return format.Clip(plugin.ListedName(firstOf(names...)), nameRoom)
}

func (o *overview) summary() view.KeyValue {
	var found view.Verdict
	var rows []view.Pair
	numbers := map[string]float64{}
	if o.compute && !o.moreServers {
		numbers["servers_in_error"] = float64(len(o.servers))
	}
	if len(o.servers) > 0 {
		found.Warn(o.serversWhy())
		rows = append(rows, view.Pair{Key: "in error", Value: o.serversLine(), Status: view.GradeWarn})
	}
	if len(o.volumes) > 0 {
		found.Warn(o.volumesWhy())
		rows = append(rows, view.Pair{Key: "volumes in error", Value: o.volumesLine(), Status: view.GradeWarn})
	}
	rows = append(rows, o.unread...)
	for _, q := range nearestFirst(o.quotas) {
		row := view.Pair{Key: q.name, Value: q.text()}
		if q.nearlySpent() {
			row.Status = view.GradeWarn
			share, _ := q.percent()
			found.Warn(q.name + " quota " + strconv.Itoa(int(share)) + "% spent")
		}
		if share, ok := q.percent(); ok {
			row.Figure = q.name + "_used_percent"
			numbers[row.Figure] = math.Floor(share*10) / 10
		}
		rows = append(rows, row)
	}
	for _, p := range o.unread {
		if p.Key == "in error" {
			found.Unread("servers in error")
			continue
		}
		found.Unread(p.Key)
	}
	if o.networkSays != "" {
		rows = append(rows, view.Pair{Key: "network quotas", Value: o.networkSays, Status: view.GradePlain})
	}
	rows = append(rows, view.Pair{Key: "project", Value: o.project, Status: view.GradePlain})
	if o.region != "" {
		rows = append(rows, view.Pair{Key: "region", Value: o.region, Status: view.GradePlain})
	}
	return view.KeyValue{Pairs: append([]view.Pair{found.Line()}, rows...), Numbers: numbers}
}

func (o *overview) serversWhy() string {
	last := o.servers[0]
	name, at := shortName(last.Name, last.ID), last.failedAt()
	switch {
	case o.moreServers:
		// The newest of the ones read, which need not be the newest there is.
		return "more than " + format.CountOf(erroredCounted, "server") + " in ERROR"
	case len(o.servers) > 1 && at.IsZero():
		return format.CountOf(len(o.servers), "server") + " in ERROR"
	case len(o.servers) > 1:
		return format.CountOf(len(o.servers), "server") + " in ERROR, the latest " + name + " " + format.Ago(at)
	case at.IsZero():
		return name + " is in ERROR"
	}
	return name + " went to ERROR " + format.Ago(at)
}

// serversLine names the servers, newest first, and says why only of one alone:
// the reason of the first of several would push the second off the line, and the
// page has a row for each.
func (o *overview) serversLine() string {
	named := make([]string, len(o.servers))
	for i, sv := range o.servers {
		named[i] = shortName(sv.Name, sv.ID)
		if at := sv.failedAt(); !at.IsZero() {
			named[i] += " " + format.Ago(at)
		}
	}
	if len(named) == 1 {
		if why := o.servers[0].reason(); why != "" {
			named[0] += ": " + why
		}
		return named[0]
	}
	count := strconv.Itoa(len(named))
	if o.moreServers {
		count = "more than " + count
	}
	return count + ": " + strings.Join(named, ", ")
}

// volumesNamed is how many volumes in error the line over their table names.
const volumesNamed = 5

func (o *overview) volumesWhy() string {
	if len(o.volumes) > 1 {
		count := format.CountOf(len(o.volumes), "volume") + " in error"
		if o.moreVolumes {
			return "at least " + count
		}
		return count
	}
	v := o.volumes[0]
	return "volume " + shortName(v.Name, v.ID) + " is in " + stateWords(v.Status)
}

func (o *overview) volumesLine() string {
	named := make([]string, len(o.volumes))
	for i, v := range o.volumes {
		named[i] = shortName(v.Name, v.ID) + " " + stateWords(v.Status)
	}
	if len(named) == 1 {
		return named[0]
	}
	if rest := len(named) - volumesNamed; rest > 0 {
		named = append(named[:volumesNamed], strconv.Itoa(rest)+" more")
	}
	return strconv.Itoa(len(o.volumes)) + ": " + strings.Join(named, ", ")
}

// --- the page ----------------------------------------------------------------

// volumesRead is how many volumes the page looks through for one in error, which
// is the most Cinder hands out at once by default.
const volumesRead = 1000

// readDetail reads what the page has and a tile does not.
func (s *session) readDetail(ctx context.Context, o *overview) {
	if _, missing := s.endpoint(volumeTypes...); missing == nil {
		// The whole listing and not a filter: Cinder matches a state exactly, and a
		// volume that failed to delete, extend, restore or back up is in a state of
		// its own ("error_deleting") that "error" does not find.
		var answer struct {
			Volumes []volumeRep `json:"volumes"`
			Links   []link      `json:"volumes_links"`
		}
		q := url.Values{"limit": {strconv.Itoa(volumesRead)}}
		if verr := s.get(ctx, volumeTypes, "volumes/detail", q, &answer); verr != nil {
			o.missed("volumes in error", verr)
		} else {
			o.storage, o.moreVolumes = true, hasNext(answer.Links)
			o.volumes = slices.DeleteFunc(answer.Volumes, func(v volumeRep) bool { return !strings.HasPrefix(v.Status, "error") })
			slices.SortStableFunc(o.volumes, func(a, b volumeRep) int { return time.Time(b.Updated).Compare(time.Time(a.Updated)) })
		}
	}
	if _, missing := s.endpoint(networkTypes...); missing == nil && s.projectID != "" {
		s.readNetworkQuotas(ctx, o)
	}
}

func (s *session) readNetworkQuotas(ctx context.Context, o *overview) {
	var answer struct {
		Quota map[string]struct {
			Used  int `json:"used"`
			Limit int `json:"limit"`
		} `json:"quota"`
	}
	verr := s.get(ctx, networkTypes, s.neutronPath("quotas/"+url.PathEscape(s.projectID)+"/details.json"), nil, &answer)
	switch {
	case verr != nil && verr.Code == "openstack.denied":
		// Who may read them is Neutron's policy, and a role that may not is no
		// fault of the project's and nothing its reader broke.
		o.networkSays = "this role may not read them"
		return
	case verr != nil && verr.Code == "openstack.notfound":
		o.networkSays = "this cloud does not say how much is used"
		return
	case verr != nil:
		o.missed("network quotas", verr)
		return
	}
	for resource, of := range answer.Quota {
		q := quotaOf(networkResource(resource), "", of.Used, of.Limit)
		if q.graded = resource == "port"; q.graded {
			o.quotas = append(o.quotas, q)
		}
		o.network = append(o.network, q)
	}
	slices.SortFunc(o.network, func(a, b quota) int { return cmp.Compare(a.name, b.name) })
	o.network = nearestFirst(o.network)
}

// networkResource is what Neutron calls a kind of thing, as a reader does.
func networkResource(name string) string {
	switch name {
	case "floatingip":
		return "floating IPs"
	case "subnetpool":
		return "subnet pools"
	}
	return format.PluralOf(2, oneLine(strings.ReplaceAll(name, "_", " ")))
}

func (o *overview) page(ctx context.Context, req plugin.Request) view.View {
	p := plugin.NewPage(ctx, req)
	p.PutAs("summary", "summary", o.summary())
	if o.compute {
		p.PutAs("servers", "servers in error", o.serverTable(req.Surface()))
	}
	if o.storage {
		p.PutAs("volumes", "volumes in error", o.volumeTable(req.Surface()))
	}
	if len(o.network) > 0 {
		p.PutAs("network", "network quotas", o.networkTable())
	}
	return p.View()
}

// nameCell is a name somebody gave, and nothing for one nobody did: a volume made
// for a server's disk often has none, and its id is what says which it is.
func nameCell(name string) view.Cell {
	if name == "" {
		return view.Plain("")
	}
	return view.Name(name)
}

func (o *overview) serverTable(sf plugin.Surface) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Server", Kind: view.KindName}, {Name: "Since", Kind: view.KindTimestamp},
		col("Reason"), idCol(o.servers, func(sv serverRep) string { return sv.Name })}}
	t.Columns = append(t.Columns, placeColumns()...)
	for _, sv := range o.servers {
		since := view.Plain("")
		if at := sv.failedAt(); !at.IsZero() {
			since = view.Ago(at)
		}
		t.Add(append([]view.Cell{nameCell(sv.Name), since, view.Plain(sv.reason()), view.Plain(sv.ID)}, o.place...)...)
	}
	if o.moreServers {
		t.Warnings = append(t.Warnings, view.Error{Code: "openstack.list.partial",
			Message: "stopped at " + format.CountOf(erroredCounted, "server") + "; there are more",
			Hint:    "`" + sf.Call("openstack.server.list", plugin.Arg{Name: "status", Value: "ERROR"}) + "` lists more of them"})
	}
	return pageList(finish(t, "no server is in ERROR"), o.moreServers)
}

func (o *overview) volumeTable(sf plugin.Surface) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Volume", Kind: view.KindName}, col("State"), {Name: "Size", Kind: view.KindBytes},
		{Name: "Changed", Kind: view.KindTimestamp}, idCol(o.volumes, func(v volumeRep) string { return v.Name })}}
	for _, v := range o.volumes {
		changed := view.Plain("")
		if at := time.Time(v.Updated); !at.IsZero() {
			changed = view.Ago(at)
		}
		t.Add(nameCell(v.Name), view.Plain(stateWords(v.Status)), sizeCell(v), changed, view.Plain(v.ID))
	}
	empty := "no volume is in error"
	if o.moreVolumes {
		empty = "none of the volumes read is in error"
		t.Warnings = append(t.Warnings, view.Error{Code: "openstack.list.partial",
			Message: "looked through the first " + format.CountOf(volumesRead, "volume") + "; there are more",
			Hint:    "`" + sf.Call("openstack.volume.list", plugin.Arg{Name: "status", Value: "error"}) + "` asks for those in one state"})
	}
	return pageList(finish(t, empty), o.moreVolumes)
}

// pageList is one of the overview's lists, which has no limit to raise: cut
// short, it says neither how many there are, which would read as all of them,
// nor More, which would offer to read further.
func pageList(t view.Table, cut bool) view.Table {
	if cut {
		t.Total = 0
	}
	return t
}

func (o *overview) networkTable() view.Table {
	t := view.Table{Columns: []view.Column{col("Quota"), {Name: "Used", Kind: view.KindNumber}, {Name: "Limit", Kind: view.KindNumber},
		{Name: "Usage", Kind: view.KindPercent}}}
	for _, q := range o.network {
		limit, usage := view.Plain("no limit"), view.Plain("")
		if !q.unlimited() {
			limit = view.Count(int(q.limit))
		}
		if share, ok := q.percent(); ok {
			usage = view.Number(strconv.Itoa(int(share))+"%", math.Floor(share*10)/10)
		}
		t.Add(view.Plain(q.name), view.Count(int(q.used)), limit, usage)
	}
	return finish(t, "")
}
