package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// containerRow is one line of `docker ps --format json`.
type containerRow struct {
	ID           string `json:"ID"`
	Names        string `json:"Names"`
	Image        string `json:"Image"`
	State        string `json:"State"`
	Status       string `json:"Status"`
	HealthStatus string `json:"HealthStatus"`
	Ports        string `json:"Ports"`
	RunningFor   string `json:"RunningFor"`
	Size         string `json:"Size"`
	Mounts       string `json:"Mounts"`
}

func fetchContainers(ctx context.Context, c connection, all bool) ([]containerRow, *view.Error) {
	args := []string{"ps", "--format", "json", "--no-trunc"}
	if all {
		args = append(args, "--all")
	}
	raw, verr := run(ctx, c, args...)
	if verr != nil {
		return nil, verr
	}
	rows, verr := jsonLines[containerRow](raw)
	if verr != nil {
		return nil, verr
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].name() < rows[j].name() })
	return rows, nil
}

// name is what the container is called. Docker lists it under every name it goes by, and
// each container started with a `--link` to it adds one that has a slash in it and may come
// first: its own is the one without.
func (r containerRow) name() string {
	names := strings.Split(r.Names, ",")
	for _, n := range names {
		if !strings.Contains(n, "/") {
			return strings.TrimSpace(n)
		}
	}
	return strings.TrimSpace(names[0])
}

// health folds the healthcheck into one readable cell.
//
// Docker reports "none" for a container with no healthcheck declared, which
// is not the same as healthy and must not read as a problem either.
//
// **The verdict is not always in HealthStatus.** v27.3.1's `ps --format json`
// has no such field and v29 adds it, and where it is missing the verdict is
// only in the Status text the daemon writes — "Up 3 hours (unhealthy)", "Up 5
// seconds (health: starting)" — so a container failing its healthcheck read as
// one with none, in an overview whose summary promises what is unhealthy. v29
// reads the word out of that text when the field is empty, for the API versions
// that carry it nowhere else, and this does the same: the first parenthesis to
// the end of the text, and only when what is inside is one of the three words a
// healthcheck gives. "(Paused)" and "(137)" are in the same place and are not
// one, which is why the word is checked and not merely taken.
func health(r containerRow) string {
	return declaredHealth(cmp.Or(r.HealthStatus, healthInStatus(r.Status)))
}

// declaredHealth is the verdict docker gives, and "" for a container that declares no
// healthcheck.
func declaredHealth(verdict string) string {
	if strings.EqualFold(verdict, "none") {
		return ""
	}
	return verdict
}

func healthInStatus(status string) string {
	_, inner, ok := strings.Cut(status, "(")
	if !ok || !strings.HasSuffix(inner, ")") {
		return ""
	}
	word := strings.TrimPrefix(strings.TrimSuffix(inner, ")"), "health: ")
	switch word {
	case "healthy", "unhealthy", "starting":
		return word
	}
	return ""
}

// kind is how a container stands, as far as an overview has room to say: the
// states a person is told apart by, and not the daemon's own list.
type kind int

const (
	// kindFine is a container that is running and not failing its healthcheck,
	// and the ones with no healthcheck are in it: rta does not know what they
	// should be doing.
	kindFine kind = iota
	// kindExitedCleanly is a one-shot that finished: a migration, a seed, a
	// build step. Finished is not failed, and kube.overview does not count a
	// Succeeded pod either.
	kindExitedCleanly
	kindUnhealthy
	kindRestarting
	kindDead
	// kindRestartedLately is running, and was restarted by its policy within
	// restartWindow: a loop caught between two exits.
	kindRestartedLately
	// kindOOM is running after a process of it was killed for memory.
	kindOOM
	// kindCrashed is a container that exited with a code other than 0 within
	// the last day, which may be a job that failed or a service that went down,
	// and the code says which of the usual causes (137 is a kill, often the
	// memory limit).
	kindCrashed
	// kindCrashedEarlier is the same after that day: counted, and no longer
	// graded. Graded for ever, one job that failed in the spring kept the tile
	// of a healthy daemon amber until somebody removed the container.
	kindCrashedEarlier
	// kindNeverStarted was created more than a day ago and never run: counted,
	// and no more graded than an exit that old.
	kindNeverStarted
	// kindStopped is the rest: paused, created within the day and not started,
	// removing, and an exit whose code the status text does not give.
	kindStopped
)

// standing is what the kind of a container is told from, whichever call answered it: `ps`
// writes the exit and its age into a sentence, and `inspect` gives a code and a time.
type standing struct {
	state, health string
	// code is what it exited with, where coded says that docker gave one.
	code  int
	coded bool
	// old is whether its exit, or its creation for one never started, is no longer news.
	old bool
}

func (r containerRow) standing() standing {
	s := standing{state: r.State, health: health(r)}
	switch strings.ToLower(r.State) {
	case "created":
		s.old = !lately(strings.TrimSuffix(r.RunningFor, " ago"))
	case "exited":
		s.code, s.coded = exitCode(r)
		s.old = !exitedLately(r)
	}
	return s
}

func (s standing) kind() kind {
	switch strings.ToLower(s.state) {
	case "running":
		if strings.EqualFold(s.health, "unhealthy") {
			return kindUnhealthy
		}
		return kindFine
	case "restarting":
		return kindRestarting
	case "dead":
		return kindDead
	case "created":
		if s.old {
			return kindNeverStarted
		}
	case "exited":
		switch {
		case !s.coded:
			return kindStopped
		case s.code == 0:
			return kindExitedCleanly
		case s.old:
			return kindCrashedEarlier
		}
		return kindCrashed
	}
	return kindStopped
}

// rank orders what an overview lists: the containers that are broken now, then
// the ones that crashed, then the rest. Finished ones are not listed.
func (k kind) rank() int {
	switch k {
	case kindUnhealthy, kindRestarting, kindDead:
		return 0
	case kindRestartedLately, kindOOM, kindCrashed:
		return 1
	}
	return 2
}

// kindWith is kind with what only `inspect` says of a container that is up.
func (s standing) kindWith(run runState, now time.Time) kind {
	k := s.kind()
	if k != kindFine {
		return k
	}
	switch {
	case run.restartedLately(now):
		return kindRestartedLately
	case run.oom:
		return kindOOM
	}
	return k
}

// word is what is said beside the name of a container that is listed.
func (k kind) word(r containerRow, s runState, now time.Time) string {
	up := func() string { return "up " + format.Uptime(now.Sub(s.started)) }
	oom := ""
	if s.oom {
		oom = ", process OOM-killed"
	}
	switch k {
	case kindUnhealthy:
		if s.restartedLately(now) {
			return "unhealthy, restarted " + times(s.restarts) + oom
		}
		return "unhealthy" + oom
	case kindRestarting:
		if s.oom {
			return "restarting, OOM-killed"
		}
		return "restarting"
	case kindRestartedLately:
		return "restarted " + times(s.restarts) + ", " + up() + oom
	case kindOOM:
		return "process OOM-killed, " + up()
	case kindDead:
		return "dead"
	case kindCrashed:
		code, _ := exitCode(r)
		word := fmt.Sprintf("exit %d", code)
		if age := exitAge(r); age != "" {
			word += ", " + shortAge(age)
		}
		return word
	}
	if r.State == "" {
		return "not running"
	}
	return strings.ToLower(r.State)
}

// exitedStatus is how the daemon writes the status of a container that exited:
// "Exited (137) 3 days ago".
var exitedStatus = regexp.MustCompile(`^Exited \((\d+)\)(?: (.+) ago)?`)

// exitCode is the code a container exited with, read from the status text the
// daemon writes, which is the only place a `ps` carries it. It is only for a
// container that has exited, and says false for one whose status gives none, so
// that a code is never made up.
func exitCode(r containerRow) (int, bool) {
	if !strings.EqualFold(r.State, "exited") {
		return 0, false
	}
	m := exitedStatus.FindStringSubmatch(r.Status)
	if m == nil {
		return 0, false
	}
	code, err := strconv.Atoi(m[1])
	return code, err == nil
}

// exitAge is how long ago the daemon says the container exited, in its own
// words ("3 days", "About an hour"), and "" where the status gives none.
func exitAge(r containerRow) string {
	m := exitedStatus.FindStringSubmatch(r.Status)
	if m == nil {
		return ""
	}
	return m[2]
}

// shortAge is the daemon's age in the width a row of names has: "3h ago" for
// "3 hours". A wording this does not know is said as it came.
func shortAge(age string) string {
	switch age {
	case "Less than a second":
		return "just now"
	case "About a minute":
		return "1m ago"
	case "About an hour":
		return "1h ago"
	}
	if n, unit, ok := strings.Cut(age, " "); ok {
		switch strings.TrimSuffix(unit, "s") {
		case "second", "minute", "hour":
			return n + unit[:1] + " ago"
		}
	}
	return age + " ago"
}

// olderThanADay matches the ages the daemon writes for more than a day. It
// counts in hours up to 47, then in days, weeks, months and years
// (github.com/docker/go-units, HumanDuration).
var olderThanADay = regexp.MustCompile(`^(\d+) (hours|days|weeks|months|years)$`)

// lately is whether what happened that long ago, in the daemon's words, is still
// news. An age this cannot read is taken as recent: what nobody can date is
// named rather than hidden.
func lately(age string) bool {
	m := olderThanADay.FindStringSubmatch(age)
	if m == nil {
		return true
	}
	n, _ := strconv.Atoi(m[1])
	return m[2] == "hours" && n <= 24
}

// exitedLately is whether an exit is still news.
//
// Neither a 137 nor a 143 is excused for having followed a `docker stop`: the
// daemon keeps no word of who asked for a stop in anything `ps` or `inspect`
// answer, so the age is all there is to judge it by.
func exitedLately(r containerRow) bool { return lately(exitAge(r)) }

// cell is a container's state, graded as the overview grades the container
// where rta has no grade for the daemon's word, or another: one that docker keeps
// starting again does not run.
func (s standing) cell() view.Cell {
	switch s.kind() {
	case kindFine:
		return view.Status(s.state, runningGrade(s.health))
	case kindExitedCleanly:
		return view.Status(s.state, view.GradeInfo)
	case kindCrashedEarlier, kindNeverStarted:
		return view.Status(s.state, view.GradePlain)
	case kindCrashed, kindStopped:
		return view.Status(s.state, view.GradeWarn)
	case kindRestarting:
		return view.Status(s.state, view.GradeFail)
	}
	return view.Plain(s.state)
}

// runningGrade is how a running container stands, by what its healthcheck says.
// "Running" by itself is a word for something under way, which a container is until
// its first healthcheck answers; one that fails it is said beside it, as its health.
func runningGrade(health string) view.Grade {
	if grade := healthGrade(health); grade != "" && grade != view.GradeOK {
		return view.GradeRunning
	}
	return view.GradeOK
}

// healthGrade is a healthcheck's verdict, "" where there is none.
func healthGrade(verdict string) view.Grade {
	switch strings.ToLower(verdict) {
	case "healthy":
		return view.GradeOK
	case "starting":
		return view.GradeRunning
	case "unhealthy":
		return view.GradeFail
	}
	return ""
}

func containerTable(rows []containerRow) view.Table {
	t := view.Table{
		// The ports go first, the widest cell of a container that publishes any,
		// and then the image. The id goes last: every call that takes it takes
		// the name, but a name too long for its column is not one a person can
		// copy off the line, and twelve characters beside it are. Where a line has
		// room for neither, it says under the table that the id is hidden. The
		// status stays: it is where the exit code is.
		Columns: []view.Column{
			{Name: "name"}, {Name: "id", Role: view.RoleID, Priority: 1}, {Name: "image", Priority: 2},
			{Name: "state", Kind: view.KindStatus}, {Name: "health", Kind: view.KindStatus},
			{Name: "status"}, {Name: "ports", Priority: 3},
		},
		Rows: make([][]string, 0, len(rows)), Total: len(rows),
	}
	for _, r := range rows {
		t.Add(view.Plain(r.name()), view.Plain(short(r.ID)), view.Plain(r.Image), r.standing().cell(), view.Status(health(r), healthGrade(health(r))),
			view.Plain(r.Status), view.Plain(r.Ports))
	}
	return t
}

func runContainerList(ctx context.Context, req plugin.Request) (view.View, error) {
	c, verr := connectionOf(req)
	if verr != nil {
		return nil, verr
	}
	rows, verr := fetchContainers(ctx, c, req.Bool("all"))
	if verr != nil {
		return nil, verr
	}
	t := containerTable(rows)
	t.Empty = "no running containers"
	if req.Bool("all") {
		t.Empty = "no containers"
	}
	return t, nil
}

// inspected is the part of `docker inspect` this plugin renders.
type inspected struct {
	ID    string `json:"Id"`
	Name  string `json:"Name"`
	State struct {
		Status     string `json:"Status"`
		Running    bool   `json:"Running"`
		ExitCode   int    `json:"ExitCode"`
		StartedAt  string `json:"StartedAt"`
		FinishedAt string `json:"FinishedAt"`
		Health     *struct {
			Status       string `json:"Status"`
			FailingCount int    `json:"FailingStreak"`
		} `json:"Health"`
	} `json:"State"`
	Config struct {
		Image  string   `json:"Image"`
		Cmd    []string `json:"Cmd"`
		Env    []string `json:"Env"`
		Labels map[string]string
	} `json:"Config"`
	HostConfig struct {
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
		AutoRemove bool `json:"AutoRemove"`
	} `json:"HostConfig"`
	Mounts []struct {
		Type        string `json:"Type"`
		Source      string `json:"Source"`
		Destination string `json:"Destination"`
		RW          bool   `json:"RW"`
	} `json:"Mounts"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress         string `json:"IPAddress"`
			GlobalIPv6Address string `json:"GlobalIPv6Address"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

// exited is whether the exit code is of a run that is over. A container that never ran
// has 0 for one and an end in the year 1, and one that could not be started has the code
// of that and no end. Between two runs of a crash loop the daemon says that it is running,
// and `docker ps` gives the code of the one that ended.
func (d inspected) exited() bool {
	if d.State.Running && d.State.Status != "restarting" {
		return false
	}
	end, err := time.Parse(time.RFC3339Nano, d.State.FinishedAt)
	return d.State.ExitCode != 0 || err == nil && !end.IsZero()
}

// commandLine is a command as `docker ps` writes it, with quotes around an argument that
// spaces alone would not keep apart from the next.
func commandLine(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		if arg == "" || strings.ContainsFunc(arg, unicode.IsSpace) {
			arg = "'" + arg + "'"
		}
		quoted[i] = arg
	}
	return strings.Join(quoted, " ")
}

// inspectOne is what the daemon says about the container the request names,
// which runInspect and runEnv both read: the two differ in what they hand
// back of it, not in how they ask.
func inspectOne(ctx context.Context, req plugin.Request) (d inspected, name string, c connection, verr *view.Error) {
	c, verr = connectionOf(req)
	if verr != nil {
		return d, "", c, verr
	}
	name = strings.TrimSpace(req.String("container"))
	if verr = checkName("container", name); verr != nil {
		return d, name, c, verr.WithInput("container")
	}
	// --type, because docker inspect answers for whatever object holds the
	// name: an image, a volume or a network called web was read as the
	// container web, and container.env showed that image's environment as
	// the container's.
	raw, verr := run(ctx, c, "inspect", "--type=container", name)
	if verr != nil {
		return d, name, c, ofContainer(verr)
	}
	var got []inspected
	if err := json.Unmarshal(raw, &got); err != nil {
		return d, name, c, view.Errorf("docker.unreadable", "docker's answer could not be read: %v", err)
	}
	if len(got) == 0 {
		return d, name, c, c.notFound(name)
	}
	return got[0], name, c, nil
}

func runInspect(ctx context.Context, req plugin.Request) (view.View, error) {
	d, name, c, verr := inspectOne(ctx, req)
	if verr != nil {
		return nil, verr
	}

	pairs := []view.Pair{
		{Key: "name", Value: strings.TrimPrefix(d.Name, "/"), Status: view.GradePlain},
		{Key: "id", Value: short(d.ID)},
		{Key: "image", Value: d.Config.Image, Status: view.GradePlain},
		{Key: "state", Value: d.State.Status},
	}
	if d.State.Status == "running" {
		verdict := ""
		if h := d.State.Health; h != nil {
			verdict = h.Status
		}
		pairs[len(pairs)-1].Status = runningGrade(verdict)
	}
	if d.exited() {
		pairs = append(pairs, view.Pair{Key: "exit code", Value: fmt.Sprintf("%d", d.State.ExitCode)})
	}
	if h := d.State.Health; h != nil {
		v := h.Status
		if h.FailingCount > 0 {
			v += fmt.Sprintf(" (%d failing in a row)", h.FailingCount)
		}
		pairs = append(pairs, view.Pair{Key: "health", Value: v, Status: healthGrade(h.Status)})
	}
	if p := d.HostConfig.RestartPolicy.Name; p != "" && p != "no" {
		pairs = append(pairs, view.Pair{Key: "restart policy", Value: p})
	}
	if len(d.Config.Cmd) > 0 {
		pairs = append(pairs, view.Stored("command", commandLine(d.Config.Cmd)))
	}
	for _, network := range slices.Sorted(maps.Keys(d.NetworkSettings.Networks)) {
		n := d.NetworkSettings.Networks[network]
		ips := slices.DeleteFunc([]string{n.IPAddress, n.GlobalIPv6Address}, func(ip string) bool { return ip == "" })
		if len(ips) > 0 {
			pairs = append(pairs, view.Pair{Key: "network " + network, Value: strings.Join(ips, ", ")})
		}
	}

	// The environment is masked below, and a mask says where the value can be
	// read: the call that returns it, spelled for whoever is looking at this.
	if len(d.Config.Env) > 0 {
		pairs = append(pairs, view.Pair{Key: view.RevealKey, Value: c.sf.Call("docker.container.env",
			append([]plugin.Arg{{Name: "container", Value: name, Positional: true}}, c.callArgs()...)...)})
	}
	sections := []view.Section{
		{ID: "container", Title: "Container", View: view.KeyValue{Pairs: pairs}},
	}
	if len(d.Mounts) > 0 {
		rows := make([][]string, 0, len(d.Mounts))
		for _, m := range d.Mounts {
			mode := "ro"
			if m.RW {
				mode = "rw"
			}
			rows = append(rows, []string{m.Type, m.Source, m.Destination, mode})
		}
		sections = append(sections, view.Section{ID: "mounts", Title: "Mounts", View: view.Table{
			Columns: []view.Column{{Name: "type"}, {Name: "source"}, {Name: "destination", Role: view.RoleTitle}, {Name: "mode"}},
			Rows:    rows, Total: len(rows),
		}})
	}
	sections = append(sections, view.Section{
		ID: "environment", Title: "Environment", View: envView(d.Config.Env, true)})
	return view.Sections{Items: sections}, nil
}

// runEnv is the environment of one container, values as set: the reveal that
// the inspect page's masked column points at.
func runEnv(ctx context.Context, req plugin.Request) (view.View, error) {
	d, _, _, verr := inspectOne(ctx, req)
	if verr != nil {
		return nil, verr
	}
	return envView(d.Config.Env, false), nil
}

// envView renders the environment, masked or as set.
//
// **Inspect masks every value, and that is not caution for its own sake.** A
// container's environment carries plaintext credentials by convention, and a
// grant to look at one container's state is not a grant to copy its
// credentials into a terminal transcript, a tmux scrollback and, over MCP, a
// model's context. Redacted names the columns every renderer must mask, so
// `-o json` and a person's screen agree about it.
//
// **docker.container.env is the other half**: the same table with nothing
// marked, behind a grant of its own that names the container. Deciding which
// variables are secret by their names is a guess, so the choice is not made
// per variable; it is made once, per container, by the person who issues the
// grant.
func envView(env []string, masked bool) view.View {
	rows := make([][]string, 0, len(env))
	for _, e := range env {
		name, value, found := strings.Cut(e, "=")
		if !found {
			name, value = e, ""
		}
		rows = append(rows, []string{name, value})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	t := view.Table{
		Columns: []view.Column{{Name: "variable"}, {Name: "value"}},
		Rows:    rows,
		Total:   len(rows),
		Empty:   "this container declares no environment variables",
	}
	if masked {
		t.Redacted = []string{"value"}
	}
	return t
}

// act is what stop, restart and rm differ in: the verb, with the flags that go before
// the container on docker's command line, and what each has to say.
type act struct {
	verb string
	args []string
	// idle is the answer for a container there is nothing to do to, and "" for any other;
	// nil for an act that always has something to do.
	idle    func(containerRow) string
	preview func(containerRow) string
	done    func(containerRow) view.KeyValue
}

// mutate is the shared shape of stop, restart and rm: name the container,
// confirm it exists, describe what would happen, then do it.
//
// One function because the three differ only in the verb and in what they
// have to say about consequences — and because a dry-run that is assembled
// separately from the act it previews is a dry-run that drifts from it.
//
// target is the container it finds and acts on: the name the call gave, or
// the id a check made of that name answered with, so that what was checked is
// what is acted on (runStop).
func mutate(ctx context.Context, req plugin.Request, target string, a act) (view.View, error) {
	c, verr := connectionOf(req)
	if verr != nil {
		return nil, verr
	}
	name := strings.TrimSpace(req.String("container"))
	if verr := checkName("container", name); verr != nil {
		return nil, verr.WithInput("container")
	}
	// No input named here: a target that is not the name checked above is the
	// id the daemon's inspect answered with, so a refusal of it is of docker's
	// answer, not of a value the call was given.
	if verr := checkName("container", target); verr != nil {
		return nil, verr
	}
	found, verr := lookUp(ctx, c, name, target)
	if verr != nil {
		return nil, verr
	}
	if a.idle != nil {
		if nothing := a.idle(found); nothing != "" {
			return view.Text{Body: nothing}, nil
		}
	}
	if req.DryRun {
		return view.Text{Body: a.preview(found)}, nil
	}
	if _, verr := run(ctx, c, append(append([]string{a.verb}, a.args...), found.ID)...); verr != nil {
		return nil, ofContainer(verr)
	}
	return a.done(found), nil
}

// up is whether the daemon takes the container for running, which it does for one that is
// paused and for one it is about to start again as well: it stops either as it stops any
// other, and removes neither.
func (r containerRow) up() bool {
	switch strings.ToLower(r.State) {
	case "running", "paused", "restarting":
		return true
	}
	return false
}

// down is whether the container is not running. Not the opposite of up: a state this does
// not know is neither, and is left for the daemon to answer about.
func (r containerRow) down() bool {
	switch strings.ToLower(r.State) {
	case "exited", "created", "dead":
		return true
	}
	return false
}

// lookUp is the container target is on the daemon c reaches; name is what the
// call gave, which the refusal of one that is not there says.
//
// **What is found is acted on by its id.** The card and the receipt are of the
// row found here, and a command given the name again has the daemon resolve it
// a second time, by rules of its own and among the containers there are by then.
func lookUp(ctx context.Context, c connection, name, target string) (containerRow, *view.Error) {
	// Every container, stopped ones included: `rm` acts on a stopped
	// container and `stop` needs to know it is already stopped, so the
	// running-only default would make both of them wrong.
	rows, verr := fetchContainers(ctx, c, true)
	if verr != nil {
		return containerRow{}, verr
	}
	found, ok := findContainer(rows, target)
	if !ok {
		return containerRow{}, c.notFound(name)
	}
	// The id is docker's answer and goes on its command line, where one that
	// opens with a dash is a flag. No input is named: none was given it.
	if verr := checkName("container", found.ID); verr != nil {
		return containerRow{}, verr
	}
	return found, nil
}

// findContainer matches the way docker does: by full id, then by name, then by
// the start of an id that opens no other.
//
// **Each is looked for in every row before the next is.** A name may be the
// first letters of another container's id, and row by row the first one either
// fitted was taken: the preview named one container, and docker, which was
// given the name, acted on the other.
func findContainer(rows []containerRow, want string) (containerRow, bool) {
	for _, r := range rows {
		if r.ID == want {
			return r, true
		}
	}
	for _, r := range rows {
		// Names is comma-separated when a container has several.
		for _, n := range strings.Split(r.Names, ",") {
			if strings.TrimSpace(n) == want {
				return r, true
			}
		}
	}
	var opened []containerRow
	for _, r := range rows {
		if len(want) >= 4 && strings.HasPrefix(r.ID, want) {
			opened = append(opened, r)
		}
	}
	if len(opened) != 1 {
		return containerRow{}, false
	}
	return opened[0], true
}

func runStop(ctx context.Context, req plugin.Request) (view.View, error) {
	name := strings.TrimSpace(req.String("container"))
	// The same connection mutate builds and refuses on first: the receipt
	// below runs only after it has answered, so this one cannot be the invalid
	// one, and is read for the daemon the line that starts it again names.
	c, _ := connectionOf(req)
	// **A container started with --rm is removed as it stops.** The daemon
	// deletes it, its writable layer and its anonymous volumes, and there is
	// nothing for `docker start` to bring back — so the stop the description
	// calls reversible, and the class Write is set by, is not the act this one
	// is. The receipt said "reversible — yes" over a container that no longer
	// existed.
	//
	// A person is told so before and after, and goes ahead: whoever started
	// the container with --rm meant it to go when it stops. An agent is
	// refused. Its grant was for the stop that can be undone; removing a
	// running container is two decisions, the same two rm refuses to make in
	// one call, and the second is not one a grant to stop was asked for.
	//
	// **An agent's stop that could not be judged is refused too.** An inspect
	// that failed — a daemon slower than the command's timeout, an ssh
	// DOCKER_HOST that dropped the connection, an answer that does not parse —
	// read as "not started with --rm", and the stop went on to remove the
	// container the refusal is there to keep, under a receipt saying `docker
	// start` brings it back. Only a name the daemon does not hold goes on, to
	// be refused in mutate's words.
	//
	// **And what is stopped is what was judged.** The stop named the container
	// again, and the daemon resolved that name a second time: a name moved to
	// another container in between was judged on one and stopped the other. The
	// stop is sent to the id the inspect answered with.
	id, removes, judged, refused := stopTarget(ctx, req)
	if refused != nil {
		return nil, refused
	}
	if req.Surface() == plugin.SurfaceMCP {
		switch {
		case judged != nil && judged.Code != "docker.notfound":
			return nil, view.Refusef("docker.container.unjudged",
				"whether stopping %s removes it could not be told, so it was not stopped: %s", name, judged.Message).
				WithHint("a grant to stop covers a stop that can be undone: try again once docker answers, " +
					"or ask the operator to stop it")
		case removes:
			return nil, view.Refusef("docker.container.autoremove",
				"%s was started to remove itself when it stops (AutoRemove), so stopping it removes it, "+
					"with nothing left to start again", name).
				WithHint("a grant to stop covers a stop that can be undone: ask the operator to stop it, " +
					"which removes it")
		}
	}
	target := name
	if id != "" {
		target = id
	}
	return mutate(ctx, req, target, act{
		verb: "stop", args: []string{fmt.Sprintf("--time=%d", stopSeconds)},
		// The daemon answers such a stop with success and changes nothing, and a receipt
		// that said "stopped" over it told of something that did not happen.
		idle: func(r containerRow) string {
			if !r.down() {
				return ""
			}
			return fmt.Sprintf("%s is not running (%s), so there is nothing to stop", r.name(), strings.ToLower(r.State))
		},
		preview: func(r containerRow) string {
			line := fmt.Sprintf("would stop %s (%s), giving it %ds to exit before the daemon kills it",
				r.name(), r.Image, stopSeconds)
			if removes {
				line += " — it was started to remove itself when it stops (AutoRemove), so the daemon " +
					"removes it, with its writable layer and anonymous volumes, and it cannot be started again"
			}
			return line
		},
		done: func(r containerRow) view.KeyValue {
			reversible := "yes — `" + c.startLine(r.name()) + "` brings it back unchanged"
			var gone []view.Error
			if removes {
				reversible = "no — it was started to remove itself when it stops (AutoRemove), and the daemon removed it"
				// A stop from a key on a list leaves one word in the footer, and the row is as
				// gone from the running ones as that of a container docker can start again. A
				// receipt with a warning on it opens instead.
				gone = []view.Error{{Code: "docker.container.removed", Advisory: true,
					Message: r.name() + " is gone: stopping it removed it"}}
			}
			return view.KeyValue{Warnings: gone, Pairs: []view.Pair{
				{Key: "stopped", Value: r.name()},
				{Key: "image", Value: r.Image},
				{Key: "reversible", Value: reversible},
			}}
		},
	})
}

// stopTarget is the container a stop of the one the request names acts on: the
// id the daemon's inspect answered with, and whether it is running and was
// started with --rm (HostConfig.AutoRemove), so that the daemon removes it the
// moment it stops. judged is the inspect's failure, when it failed:
// docker.notfound for a name the daemon does not hold, and anything else for a
// container whose stop nothing could judge.
//
// refused is a refusal of the call made before the daemon is asked — a name
// docker would read as a flag, a connection setting that is no connection —
// which the stop itself answers the same way. It was taken for an inspect that
// failed, and an agent's `-web` was told that whether stopping it removes it
// could not be told, to try again once docker answers.
func stopTarget(ctx context.Context, req plugin.Request) (id string, removes bool, judged, refused *view.Error) {
	if _, verr := connectionOf(req); verr != nil {
		return "", false, nil, verr
	}
	if verr := checkName("container", strings.TrimSpace(req.String("container"))); verr != nil {
		return "", false, nil, verr.WithInput("container")
	}
	d, _, _, verr := inspectOne(ctx, req)
	if verr != nil {
		return "", false, verr, nil
	}
	return d.ID, d.State.Running && d.HostConfig.AutoRemove, nil, nil
}

func runRestart(ctx context.Context, req plugin.Request) (view.View, error) {
	name := strings.TrimSpace(req.String("container"))
	return mutate(ctx, req, name, act{
		verb: "restart", args: []string{fmt.Sprintf("--time=%d", stopSeconds)},
		preview: func(r containerRow) string {
			return fmt.Sprintf("would restart %s (%s) — it keeps its id, volumes and configuration, "+
				"and loses whatever was only in memory", r.name(), r.Image)
		},
		done: func(r containerRow) view.KeyValue {
			return view.KeyValue{Pairs: []view.Pair{
				{Key: "restarted", Value: r.name()},
				{Key: "image", Value: r.Image},
			}}
		},
	})
}

func runRemove(ctx context.Context, req plugin.Request) (view.View, error) {
	name := strings.TrimSpace(req.String("container"))
	c, verr := connectionOf(req)
	if verr != nil {
		return nil, verr
	}
	if verr := checkName("container", name); verr != nil {
		return nil, verr.WithInput("container")
	}
	found, verr := lookUp(ctx, c, name, name)
	if verr != nil {
		return nil, verr
	}
	// Refused before the daemon would refuse it, so the reason is rta's and
	// names the remedy. **No --force here on purpose**: killing a running
	// container and removing it are two decisions, and only one of them was
	// asked for. An operator who means both says so in two calls, and the
	// second one is the one they will remember consenting to.
	if found.up() {
		return nil, view.Errorf("docker.container.running",
			"%s is %s, and this removes stopped containers only", found.name(), strings.ToLower(found.State)).
			WithHint("stop it first: `" + req.Surface().Call("docker.container.stop",
				append([]plugin.Arg{{Name: "container", Value: found.name(), Positional: true}},
					c.callArgs()...)...) + "`")
	}
	if req.DryRun {
		return view.Text{Body: fmt.Sprintf(
			"would remove %s (%s, %s) — its writable layer goes with it, so anything written "+
				"inside it that was not on a volume is gone for good", found.name(), found.Image, found.Status)}, nil
	}
	if _, verr := run(ctx, c, "rm", found.ID); verr != nil {
		return nil, ofContainer(verr)
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "removed", Value: found.name()},
		{Key: "image", Value: found.Image},
		{Key: "gone with it", Value: "the container's writable layer — named volumes are untouched"},
	}}, nil
}

// suggestContainers completes a container name.
//
// Every container including stopped ones, because the mutations that use this
// act on stopped ones too — completing only what is running would hide
// exactly the containers `rm` exists for.
func suggestContainers(ctx context.Context, req plugin.Request) []string {
	c, verr := connectionOf(req)
	// None of a daemon whose containers the call would then refuse to touch.
	if verr != nil || c.contextUnread() {
		return nil
	}
	rows, verr := fetchContainers(ctx, c, true)
	if verr != nil {
		return nil
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		name := r.name()
		if name == "" {
			continue
		}
		out = append(out, name+"\t"+r.State+", "+r.Image)
	}
	sort.Strings(out)
	return out
}
