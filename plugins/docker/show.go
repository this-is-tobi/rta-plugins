package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// docker.container.show: one container, and what explains how it is doing.
//
// docker.container.inspect has more, and costs a grant for the command line and the paths of this
// host that are in it. This is a read that asks nobody and that an agent may call, so it describes
// the container and shows nothing somebody wrote into it or that it said. **What it leaves out never
// leaves the docker CLI** (shownFormat), which no change to the page can undo by drawing one more
// field. The one thing asked for that can quote any of it is the daemon's word on a start that
// failed, and of that only the kind is kept (startFailure).

func containerShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "docker.container.show",
		Title:    "Container",
		Summary:  "One container: how it is doing and why, what it uses, and what it is connected to",
		Keywords: []string{"describe", "stats", "cpu", "memory", "oomkilled", "crashloop", "unhealthy", "ports", "networks"},
		Examples: []plugin.Example{
			{Title: "how one container is doing", Inputs: map[string]any{"container": "web"}},
		},
		Description: "The first row, `status`, is graded as docker.container.list grades the state and the health of a " +
			"container, and warn, as docker.overview has it, for a running one that docker restarted within the last ten " +
			"minutes or killed a process of for memory. `why` is what there is to say of one that is not well, in a " +
			"sentence: the code it exited with, that it was killed for want of memory, what kept docker from starting " +
			"it, how many health checks it failed in a row, how often it was restarted. Then since when, its image and " +
			"whether the tag of it names another one by now, its compose project and service, restart policy, published " +
			"ports, networks with its address on each, and its limits of cpu and memory: `none` is a container that can " +
			"take all the host has. Then what a running one uses, as `docker stats` counts it, and what is mounted " +
			"where, a volume by its name.\n\n" +
			"**The command, the arguments, the environment, the labels but those two of compose, and what a health check " +
			"printed are left out**: they hold passwords often enough, and this read asks for no grant. So are the " +
			"folder of the host behind a bind mount and docker's own words on a start that failed, which can quote the " +
			"command. " +
			"docker.container.inspect shows the command and the folders, behind a grant.\n\n" +
			"Two calls of docker, the container and the image its tag names, and a third beside the second for a running " +
			"one. That one takes a second or two, since a share of the cpu is measured between two moments, and when it " +
			"does not come in time the page is shown without it and says so.",
		Agent: "One container: status and why, restarts, image, ports, networks, cpu and memory limits, what a running " +
			"one uses now, volumes by name. `container` is the exact name or id. The command, environment, labels, " +
			"health check output and host paths are never shown.",
		Safety:     plugin.Read,
		Idempotent: true,
		Scope:      "container",
		Actions:    containerKeys(plugin.ActionSelf, ""),
		Run:        runContainerShow,
	}, nameInput("the container to show"))
}

// shownContainer is what the page takes of a container.
type shownContainer struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Image      string       `json:"image"`
	ImageID    string       `json:"imageID"`
	Project    string       `json:"project"`
	Service    string       `json:"service"`
	Status     string       `json:"status"`
	Code       int          `json:"code"`
	OOM        bool         `json:"oom"`
	Failure    startFailure `json:"failure"`
	Restarts   int          `json:"restarts"`
	Created    time.Time    `json:"created"`
	Started    time.Time    `json:"started"`
	Finished   time.Time    `json:"finished"`
	Health     string       `json:"health"`
	Failing    int          `json:"failing"`
	Policy     string       `json:"policy"`
	Retries    int          `json:"retries"`
	AutoRemove bool         `json:"autoRemove"`
	NanoCPUs   int64        `json:"nanoCPUs"`
	CPUQuota   int64        `json:"cpuQuota"`
	CPUPeriod  int64        `json:"cpuPeriod"`
	CPUSet     string       `json:"cpuSet"`
	Memory     int64        `json:"memory"`
	// Bindings is what was asked for and Ports what a running container got: a port of the host
	// that docker chose is in the second alone, and a stopped container has only the first.
	Bindings    boundPorts `json:"bindings"`
	Ports       boundPorts `json:"ports"`
	NetworkMode string     `json:"networkMode"`
	Networks    map[string]struct {
		IPAddress         string `json:"IPAddress"`
		GlobalIPv6Address string `json:"GlobalIPv6Address"`
	} `json:"networks"`
	Mounts []shownMount `json:"mounts"`
	// Tmpfs is what --tmpfs made, which docker lists apart from the mounts: its options by where it is.
	Tmpfs map[string]string `json:"tmpfs"`
}

type shownMount struct {
	Type        string `json:"type"`
	Volume      string `json:"volume"`
	Destination string `json:"destination"`
	RW          bool   `json:"rw"`
}

type boundPorts map[string][]struct {
	IP   string `json:"HostIp"`
	Port string `json:"HostPort"`
}

// shownFormat selects those and nothing else, as runStateFormat does: of the labels, the two compose
// says what a container is of; of the health check, its verdict and not what it printed; of a mount,
// where it is in the container, and a name for a volume alone, since the source of the others is a
// path of the host.
//
// `index` and not a field for what docker leaves out of its answer where there is none of it: a
// field that is not there fails the whole call.
const shownFormat = `{"id":{{json .Id}},"name":{{json .Name}},"image":{{json .Config.Image}},"imageID":{{json .Image}},` +
	`{{with .Config.Labels}}"project":{{json (index . "com.docker.compose.project")}},` +
	`"service":{{json (index . "com.docker.compose.service")}},{{end}}` +
	`"status":{{json .State.Status}},"code":{{json .State.ExitCode}},"oom":{{json .State.OOMKilled}},` +
	`"failure":{{json .State.Error}},"restarts":{{json .RestartCount}},"created":{{json .Created}},` +
	`"started":{{json .State.StartedAt}},"finished":{{json .State.FinishedAt}},` +
	`{{with index .State "Health"}}"health":{{json .Status}},"failing":{{json .FailingStreak}},{{end}}` +
	`{{with .HostConfig}}"policy":{{json .RestartPolicy.Name}},"retries":{{json .RestartPolicy.MaximumRetryCount}},` +
	`"autoRemove":{{json .AutoRemove}},"nanoCPUs":{{json .NanoCpus}},"cpuQuota":{{json .CpuQuota}},` +
	`"cpuPeriod":{{json .CpuPeriod}},"cpuSet":{{json .CpusetCpus}},"memory":{{json .Memory}},` +
	`"bindings":{{json .PortBindings}},"networkMode":{{json .NetworkMode}},"tmpfs":{{json (index . "Tmpfs")}},{{end}}` +
	`"ports":{{json .NetworkSettings.Ports}},"networks":{{json .NetworkSettings.Networks}},` +
	`"mounts":[{{range $i, $m := .Mounts}}{{if $i}},{{end}}{"type":{{json $m.Type}},` +
	`{{if eq $m.Type "volume"}}"volume":{{json $m.Name}},{{end}}` +
	`"destination":{{json $m.Destination}},"rw":{{json $m.RW}}}{{end}}]}`

// startFailure is what kept docker from starting a container, in words of this plugin.
//
// The daemon's own quote what they are about: `exec: "mysql -pcorrect-horse": executable file not
// found in $PATH` of a command given as one word, and a path of the host of a mount.
type startFailure string

func (f *startFailure) UnmarshalJSON(raw []byte) error {
	var said string
	if err := json.Unmarshal(raw, &said); err != nil {
		return err
	}
	*f = failureOf(said)
	return nil
}

// quoted is what the daemon quotes: a command or a path, which may hold the words that a kind is
// told by.
var quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

func failureOf(said string) startFailure {
	if said == "" {
		return ""
	}
	said = strings.ToLower(quoted.ReplaceAllString(said, ""))
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(said, word) })
	}
	switch command := has("exec: "); {
	case has("port is already allocated", "address already in use"):
		return "a port it publishes is taken"
	case has("error mounting", "mount source path", "failed to mount"):
		return "something it mounts could not be put in its place"
	case command && has("permission denied"):
		return "its command may not be run"
	case command && has("exec format error"):
		return "its command is made for another kind of machine"
	case command && has("executable file not found", "no such file or directory"):
		return "its command is not in the image"
	case has("unable to find user", "unable to find group"):
		return "the user it runs as is not in the image"
	case has("network") && has("not found"):
		return "a network it was attached to is gone"
	}
	return "it gave a reason this page has no words for"
}

func runContainerShow(ctx context.Context, req plugin.Request) (view.View, error) {
	c, verr := connectionOf(req)
	if verr != nil {
		return nil, verr
	}
	name := strings.TrimSpace(req.String("container"))
	if verr := checkName("container", name); verr != nil {
		return nil, verr.WithInput("container")
	}
	d, verr := fetchShown(ctx, c, name)
	if verr != nil {
		return nil, verr
	}

	var (
		wg             sync.WaitGroup
		tag            string
		uses           usage
		tagErr, useErr *view.Error
	)
	wg.Go(func() { tag, tagErr = fetchTag(ctx, c, d) })
	if d.running() {
		wg.Go(func() { uses, useErr = fetchUsage(ctx, c, d.ID) })
	}
	wg.Wait()

	page := view.Sections{Items: []view.Section{{ID: "container", Title: "Container", View: d.card(tag, time.Now())}}}
	if d.running() && useErr == nil {
		page.Items = append(page.Items, view.Section{ID: "usage", Title: "Uses now", View: d.usagePage(uses)})
	}
	if t := d.mountTable(); len(t.Rows) > 0 {
		page.Items = append(page.Items, view.Section{ID: "mounts", Title: "Volumes and mounts", View: t})
	}
	if d.Failure != "" {
		page.Warnings = append(page.Warnings, view.Error{Code: "docker.container.unstarted", Advisory: true,
			Message: "docker's own words on why it did not start are left out, since they can quote the command",
			Hint:    "`" + c.line("inspect", "--type=container", "--format={{.State.Error}}", name) + "` prints them"})
	}
	if useErr != nil {
		page.Warnings = append(page.Warnings, view.Error{Code: useErr.Code, Hint: "the rest of the page is whole",
			Message: "what the container uses could not be read: " + useErr.Message})
	}
	if tagErr != nil {
		page.Warnings = append(page.Warnings, view.Error{Code: tagErr.Code, Hint: "the rest of the page is whole",
			Message: "whether the tag of the image has moved could not be read: " + tagErr.Message})
	}
	return page, nil
}

func fetchShown(ctx context.Context, c connection, name string) (shownContainer, *view.Error) {
	raw, verr := run(ctx, c, "inspect", "--type=container", "--format", shownFormat, name)
	if verr != nil {
		return shownContainer{}, ofContainer(verr)
	}
	got, verr := jsonLines[shownContainer](raw)
	if verr != nil {
		return shownContainer{}, verr
	}
	if len(got) == 0 || got[0].ID == "" {
		return shownContainer{}, c.notFound(name)
	}
	// The id is docker's answer and goes on its command line. No input is named: none was given it.
	if verr := checkName("container", got[0].ID); verr != nil {
		return shownContainer{}, verr
	}
	return got[0], nil
}

// fetchTag is the image that the tag d was made from names now, in words for the page, and "" where
// it is the one d runs. A digest names one image for ever, and is not asked about.
func fetchTag(ctx context.Context, c connection, d shownContainer) (string, *view.Error) {
	asks := d.Image != "" && !strings.Contains(d.Image, "@") && checkName("image", d.Image) == nil
	if !asks {
		return "", nil
	}
	raw, verr := run(ctx, c, "image", "inspect", "--format", "{{.Id}}", d.Image)
	switch now := strings.TrimSpace(string(raw)); {
	case verr != nil && verr.Code == "docker.notfound":
		return "gone: no image here is called that any more", nil
	case verr != nil:
		return "", verr
	case now == d.ImageID:
		return "", nil
	default:
		return "moved: it names " + short(now) + " now, and this container still runs the image before", nil
	}
}

// usage is a line of `docker stats`, in its own words.
type usage struct {
	CPU     string `json:"cpu"`
	Memory  string `json:"memory"`
	Share   string `json:"share"`
	Network string `json:"network"`
	Block   string `json:"block"`
	PIDs    string `json:"pids"`
}

const usageFormat = `{"cpu":{{json .CPUPerc}},"memory":{{json .MemUsage}},"share":{{json .MemPerc}},` +
	`"network":{{json .NetIO}},"block":{{json .BlockIO}},"pids":{{json .PIDs}}}`

// usageTimeout is how long the page waits for what a container uses. The daemon takes two samples a
// second apart for the share of the cpu, and one that has not given them in this time is a busy one,
// whose page is worth more now than whole.
var usageTimeout = 5 * time.Second

func fetchUsage(ctx context.Context, c connection, id string) (usage, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	late := view.Errorf("docker.container.usage.late", "docker did not measure it in time")
	raw, verr := run(ctx, c, "stats", "--no-stream", "--format", usageFormat, id)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return usage{}, late
	}
	if verr != nil {
		return usage{}, verr
	}
	got, verr := jsonLines[usage](raw)
	if verr != nil {
		return usage{}, verr
	}
	// Two dashes are how docker writes a figure it waited for and did not get.
	if len(got) == 0 || got[0].CPU == "--" {
		return usage{}, late
	}
	return got[0], nil
}

func (d shownContainer) running() bool { return strings.EqualFold(d.Status, "running") }

func (d shownContainer) standing(now time.Time) standing {
	s := standing{state: d.Status}
	switch strings.ToLower(d.Status) {
	case "running":
		// The verdict stays on a container that stopped, and is of the run that ended.
		s.health = declaredHealth(d.Health)
	case "created":
		s.old = pastADay(d.Created, now)
	case "exited":
		s.code, s.coded, s.old = d.Code, true, pastADay(d.Finished, now)
	}
	return s
}

// pastADay is lately's answer for a time, rounded to the hour as the daemon rounds the age it writes:
// a container is not graded otherwise here than on the list.
func pastADay(t, now time.Time) bool { return now.Sub(t).Round(time.Hour) > 24*time.Hour }

func (d shownContainer) runState() runState {
	return runState{restarts: d.Restarts, oom: d.OOM, started: d.Started}
}

// status is the verdict: the grade of the list's row, its health where that is the worse of the two,
// and the overview's for what a row of `ps` does not say of a container that is up.
func (d shownContainer) status(now time.Time) view.Pair {
	s := d.standing(now)
	cell := s.cell()
	out := view.Pair{Key: view.StatusKey, Value: s.state, Status: cmp.Or(view.Grade(cell.Value), view.GradeOf(cell.Text))}
	switch {
	case strings.EqualFold(s.health, "starting"):
		out.Value += ", health check starting"
	case s.health != "":
		out.Value += ", " + s.health
	}
	switch s.kindWith(d.runState(), now) {
	case kindUnhealthy:
		out.Status = healthGrade(s.health)
	case kindRestartedLately, kindOOM:
		out.Status = view.GradeWarn
	}
	return out
}

// why is what there is to say of a container that is not simply running, and "" of one that is.
func (d shownContainer) why(now time.Time) string {
	starved := "killed for want of memory (it has no limit of its own)"
	if d.Memory > 0 {
		starved = "killed for want of memory (its limit is " + format.Bytes(d.Memory) + ")"
	}
	code := "exited with code " + strconv.Itoa(d.Code)
	switch strings.ToLower(d.Status) {
	case "running":
		var said []string
		if strings.EqualFold(d.Health, "unhealthy") {
			said = append(said, "its health check failed "+timesInARow(d.Failing))
		}
		if d.runState().restartedLately(now) {
			last := ", "
			if d.Restarts > 1 {
				last = ", the last "
			}
			said = append(said, "docker restarted it "+times(d.Restarts)+last+format.RelativeAt(d.Started, now))
		}
		if d.OOM {
			said = append(said, "a process of it was "+starved)
		}
		return format.And(said)
	case "restarting":
		if d.OOM {
			code = "was " + starved
		}
		return "it " + code + ", and docker starts it again: " + times(d.Restarts) + " so far"
	case "paused":
		return "its processes are held until somebody unpauses it"
	case "dead":
		return "docker could not remove all of it"
	case "removing":
		return "docker is removing it"
	}
	switch {
	case d.Failure != "":
		return "docker could not start it: " + string(d.Failure)
	case strings.EqualFold(d.Status, "created"):
		return "it was never started"
	case d.OOM:
		return "a process of it was " + starved + ", and it " + code
	}
	return "it " + code + exitMeaning[d.Code]
}

// timesInARow is times for what is counted from the last success.
func timesInARow(n int) string {
	if n > 1 {
		return times(n) + " in a row"
	}
	return "the last time"
}

// exitMeaning is what a code says of the end where docker itself is the usual reason for it.
var exitMeaning = map[int]string{
	0:   ", so it finished",
	137: ", so it was killed, as `docker stop` does to one that does not end in time",
	143: ", so it was told to end, as `docker stop` does first",
}

func (d shownContainer) card(tag string, now time.Time) view.KeyValue {
	pairs := []view.Pair{d.status(now)}
	// Nearly every line is a name somebody chose, or begins with a word that grades nothing.
	add := func(key, value string) {
		if value != "" {
			pairs = append(pairs, view.Pair{Key: key, Value: value, Status: view.GradePlain})
		}
	}
	when := func(key string, t time.Time) {
		if !t.IsZero() {
			add(key, format.When(t))
		}
	}
	add("why", d.why(now))
	add("name", strings.TrimPrefix(d.Name, "/"))
	add("id", short(d.ID))
	if d.Started.IsZero() {
		when("created", d.Created)
	}
	when("started", d.Started)
	if !d.running() && !strings.EqualFold(d.Status, "paused") {
		when("ended", d.Finished)
	}
	add("restarts", strconv.Itoa(d.Restarts))
	add("restart policy", d.policy())
	add("image", d.Image)
	add("image id", short(d.ImageID))
	add("image tag", tag)
	add("compose project", composeName(d.Project))
	add("compose service", composeName(d.Service))
	add("published ports", d.published())
	for _, row := range d.networks() {
		add(row[0], row[1])
	}
	add("cpu limit", d.cpuLimit())
	memory := "none"
	if d.Memory > 0 {
		memory = format.Bytes(d.Memory)
	}
	add("memory limit", memory)
	return view.KeyValue{Pairs: pairs}
}

// composeName is a name compose gave, and "" for anything else a label of that key holds: a label is
// free text, and this page shows none.
func composeName(label string) string {
	if !nameRe.MatchString(label) {
		return ""
	}
	return label
}

func (d shownContainer) policy() string {
	switch {
	case d.AutoRemove:
		return "none: docker removes it once it ends"
	case d.Policy == "" || d.Policy == "no":
		return "none"
	case d.Retries > 0:
		return d.Policy + ", " + times(d.Retries) + " at most"
	}
	return d.Policy
}

// published is the ports of the host that lead to the container, as `docker ps` writes them.
func (d shownContainer) published() string {
	bound, later := d.Ports, ""
	if len(bound) == 0 && !d.running() {
		bound, later = d.Bindings, " (when it runs)"
	}
	var out []string
	for _, port := range slices.Sorted(maps.Keys(bound)) {
		for _, host := range bound[port] {
			from := cmp.Or(host.Port, "a free port")
			if host.IP != "" {
				from = net.JoinHostPort(host.IP, from)
			}
			out = append(out, from+"->"+port)
		}
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ") + later
}

// networks is a line for each network, under the key docker.container.inspect gives it.
func (d shownContainer) networks() [][2]string {
	if of, ok := strings.CutPrefix(d.NetworkMode, "container:"); ok {
		return [][2]string{{"network", "that of container " + short(of)}}
	}
	var out [][2]string
	for _, name := range slices.Sorted(maps.Keys(d.Networks)) {
		n := d.Networks[name]
		address := strings.Join(slices.DeleteFunc([]string{n.IPAddress, n.GlobalIPv6Address}, func(ip string) bool { return ip == "" }), ", ")
		switch {
		case name == "host":
			address = "the host's own"
		case name == "none":
			address = "it has no network"
		case address == "" && !d.running():
			address = "no address while it does not run"
		}
		out = append(out, [2]string{"network " + name, cmp.Or(address, "no address")})
	}
	return out
}

func (d shownContainer) cpuLimit() string {
	cpus := float64(d.NanoCPUs) / 1e9
	if cpus == 0 && d.CPUQuota > 0 {
		// The kernel's own period, which docker says as 0.
		cpus = float64(d.CPUQuota) / float64(cmp.Or(d.CPUPeriod, 100_000))
	}
	var out []string
	if cpus > 0 {
		out = append(out, strconv.FormatFloat(cpus, 'g', 4, 64)+" "+plural(int(math.Ceil(cpus)), "cpu", "cpus"))
	}
	if d.CPUSet != "" {
		out = append(out, "cpus "+d.CPUSet+" only")
	}
	return cmp.Or(strings.Join(out, ", "), "none")
}

func (d shownContainer) usagePage(u usage) view.KeyValue {
	held, most, _ := strings.Cut(u.Memory, " / ")
	memory := held + ", with no limit but the " + most + " of the host"
	if d.Memory > 0 {
		memory = held + " of the " + most + " it is limited to (" + u.Share + ")"
	}
	pairs := []view.Pair{
		{Key: "cpu", Value: u.CPU + " of one cpu"},
		{Key: "memory", Value: memory},
	}
	// Docker counts a container's own interfaces, and one on the host's network has none.
	if _, host := d.Networks["host"]; !host {
		in, out, _ := strings.Cut(u.Network, " / ")
		pairs = append(pairs, view.Pair{Key: "network", Value: in + " received, " + out + " sent"})
	}
	read, written, _ := strings.Cut(u.Block, " / ")
	return view.KeyValue{Pairs: append(pairs,
		view.Pair{Key: "disk", Value: read + " read, " + written + " written"},
		view.Pair{Key: "processes", Value: u.PIDs + ", threads included"})}
}

// mountTable is what is mounted where. What is behind a bind is a path of the host, which this read
// does not know (shownFormat) and docker.container.inspect shows.
func (d shownContainer) mountTable() view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "destination", Role: view.RoleTitle}, {Name: "type"}, {Name: "volume", Kind: view.KindName}, {Name: "mode"},
	}}
	mode := func(writable bool) view.Cell {
		if writable {
			return view.Plain("rw")
		}
		return view.Plain("ro")
	}
	// Docker keeps them in no order, and they moved about the page at each reading.
	slices.SortFunc(d.Mounts, func(a, b shownMount) int { return strings.Compare(a.Destination, b.Destination) })
	for _, m := range d.Mounts {
		volume := view.Plain("")
		if m.Volume != "" {
			volume = view.Name(m.Volume)
		}
		t.Add(view.Plain(m.Destination), view.Plain(m.Type), volume, mode(m.RW))
	}
	for _, at := range slices.Sorted(maps.Keys(d.Tmpfs)) {
		t.Add(view.Plain(at), view.Plain("tmpfs"), view.Plain(""), mode(!slices.Contains(strings.Split(d.Tmpfs[at], ","), "ro")))
	}
	t.Total = len(t.Rows)
	return t
}
