package main

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The writes here act on one server or one volume the grant names, and none
// of them can lose data: a stopped server starts again with its disks, a
// reboot is a reboot, and a snapshot only adds. Deleting, resizing, rebuilding
// or rescuing a server, and anything that changes a network or a security
// group, are not here — each reaches past the one thing a grant names, or
// cannot be taken back.

// These servers are somebody's, and two projects have a web-1 as often as not. Which one a
// call reaches is settled by credentials and a region nobody reads at the moment they press
// a key, so a write takes both by name, and a list says of each of its rows which they are:
// the key on the row hands them over, the line that asks says them, and a call whose
// credentials turn out to be for another project changes nothing.
//
// Not the `project` and `region` settings, which choose: those are the operator's, and
// these only ever refuse, so whoever may make the call may state them.
const (
	inProject = "in-project"
	inRegion  = "in-region"
)

func placeFields() []plugin.Field {
	return []plugin.Field{
		{Name: inProject, Type: plugin.String, Help: "act only if the credentials are for this project, by name or id"},
		{Name: inRegion, Type: plugin.String, Help: "act only if this is the region that is asked"},
	}
}

// rowKey is a key on the row of a list, for the one the column named record names, in the
// project and the region the row says.
func rowKey(key, label, target, input, record string) plugin.Action {
	return plugin.Action{Key: key, Label: label, Target: target, Source: plugin.ActionRow, Confirm: true,
		Seed: map[string]string{input: record, inProject: projectColumn, inRegion: regionColumn}}
}

// elsewhere refuses a call meant for another project or region than the one this session
// acts in with the service of types.
func (s *session) elsewhere(types []string) *view.Error {
	sf := s.req.Surface()
	if want := strings.TrimSpace(s.req.String(inProject)); want != "" && want != s.project && want != s.projectID {
		return view.Errorf("openstack.project.other", "the credentials are for project %s, and this call is for %s",
			firstOf(s.project, s.projectID), want).
			WithHint("nothing was changed: " + sf.SettingName("application-credential-id") + ", or " + sf.SettingName("project") +
				" with a password, says which project").WithInput(inProject)
	}
	want := strings.TrimSpace(s.req.String(inRegion))
	if want == "" {
		return nil
	}
	asked, verr := s.endpoint(types...)
	if verr == nil && asked.Region != want {
		verr = view.Errorf("openstack.region.other", "the region asked is %s, and this call is for %s", asked.Region, want).
			WithHint("nothing was changed: " + sf.SettingName("region") + " says which region").WithInput(inRegion)
	}
	return verr
}

// meantFor is what a preview says of the project and the region a call was given, which it
// has not checked: it asked the cloud nothing.
func meantFor(req plugin.Request) string {
	project, region := strings.TrimSpace(req.String(inProject)), strings.TrimSpace(req.String(inRegion))
	switch {
	case project != "" && region != "":
		return ", if its credentials are for project " + project + " and its region is " + region
	case project != "":
		return ", if its credentials are for project " + project
	case region != "":
		return ", if its region is " + region
	}
	return ""
}

func serverField(help string) plugin.Field {
	return plugin.Field{Name: "server", Type: plugin.String, Required: true, Positional: true,
		Help: help + ", by name or id"}
}

func serverStartCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "openstack.server.start",
		Summary:     "Start a stopped server",
		Keywords:    []string{"boot", "power", "on"},
		Examples:    []plugin.Example{{Title: "start one server", Inputs: map[string]any{"server": "web-1"}}},
		Description: "Powers on a server in SHUTOFF. Nova answers at once and boots it in the background; `openstack.server.list` shows it ACTIVE when it is up.",
		Agent:       "Starts a SHUTOFF server by `server` (name or id). Needs a grant naming the server.",
		// Idempotent: a second start finds the server running, and Nova
		// refuses it without changing anything.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "server",
		Flash:      true,
		Run:        serverAction("start", "start", "starting"),
	}, append([]plugin.Field{serverField("the server to start")}, placeFields()...)...)
}

func serverStopCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.server.stop",
		Summary:  "Stop a running server",
		Keywords: []string{"shutdown", "power", "off"},
		Examples: []plugin.Example{{Title: "stop one server", Inputs: map[string]any{"server": "web-1"}}},
		Description: "Shuts a server down to SHUTOFF, keeping its disks, addresses and configuration; " +
			"`openstack.server.start` brings it back. What it loses is whatever was only in memory, and its " +
			"service until then.",
		Agent: "Stops a running server by `server` (name or id); reversible with openstack.server.start. Needs a grant naming the server.",
		// Write and not Destructive: reversible, as docker.container.stop is.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "server",
		Flash:      true,
		Run:        serverAction("stop", "stop", "stopping"),
	}, append([]plugin.Field{serverField("the server to stop")}, placeFields()...)...)
}

func serverRestartCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.server.restart",
		Summary:  "Reboot a server",
		Keywords: []string{"bounce", "hung", "power"},
		Examples: []plugin.Example{
			{Title: "reboot one server", Inputs: map[string]any{"server": "web-1"}},
			{Title: "power-cycle a hung one", Inputs: map[string]any{"server": "web-1", "hard": true}},
		},
		Description: "A soft reboot asks the guest to restart itself, which a hung guest never does; `hard` " +
			"power-cycles it instead, as pulling the plug would, with what that does to writes in flight.",
		Agent: "Reboots a server by `server` (name or id); `hard` power-cycles a hung one. Not idempotent. Needs a grant naming the server.",
		// Not Idempotent: each call is another reboot and another outage.
		Safety:     plugin.Write,
		Idempotent: false,
		NeedsGrant: true,
		Scope:      "server",
		Flash:      true,
		Run:        serverAction("reboot", "reboot", "rebooting"),
	}, append([]plugin.Field{serverField("the server to reboot"),
		{Name: "hard", Type: plugin.Bool, Default: false,
			Help: "power-cycle rather than ask the guest — for one that does not answer"}}, placeFields()...)...)
}

func unnamedServer(req plugin.Request) *view.Error {
	return view.Errorf("openstack.server.missing", "no server named").
		WithHint(listsThem(req, serverList)).WithInput("server")
}

// serverAction is the Run of one server action. A dry run checks the inputs
// and goes no further: authenticating to look the server up is already a
// request to the cloud.
func serverAction(action, verb, doing string) func(context.Context, plugin.Request) (view.View, error) {
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		ref := strings.TrimSpace(req.String("server"))
		if ref == "" {
			return nil, unnamedServer(req)
		}
		hard := action == "reboot" && req.Bool("hard")
		if req.DryRun {
			base, verr := keystoneURL(req)
			if verr != nil {
				return nil, verr
			}
			what := verb
			if hard {
				what = "power-cycle"
			}
			return view.Text{Body: "would " + what + " server " + ref + " on the cloud at " + req.Reached(base.Host) + meantFor(req)}, nil
		}
		return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
			if verr := s.elsewhere(computeTypes); verr != nil {
				return nil, verr
			}
			sv, verr := s.findServer(ctx, ref)
			if verr != nil {
				return nil, verr
			}
			var body map[string]any
			switch action {
			case "start":
				body = map[string]any{"os-start": nil}
			case "stop":
				body = map[string]any{"os-stop": nil}
			default:
				kind := "SOFT"
				if hard {
					kind = "HARD"
				}
				body = map[string]any{"reboot": map[string]string{"type": kind}}
			}
			if verr := s.post(ctx, computeTypes, "servers/"+url.PathEscape(sv.ID)+"/action", body, nil); verr != nil {
				if verr.Code == "openstack.conflict" {
					verr = s.notInThisState(verr, action, hard, sv)
				}
				return nil, verr
			}
			// The names are other people's, and what the server was is what this
			// call has just changed: none of them is a verdict on what was done.
			return view.KeyValue{Pairs: []view.Pair{
				{Key: doing, Value: sv.Name, Status: view.GradePlain},
				{Key: "id", Value: sv.ID},
				{Key: "was", Value: sv.Status, Status: view.GradePlain},
				{Key: "project", Value: s.project, Status: view.GradePlain},
				{Key: "region", Value: s.regionOf(computeTypes), Status: view.GradePlain},
			}}, nil
		})
	}
}

// broughtBackBy is the command of OpenStack's own client that undoes each state a server is
// put in by hand and that nothing here changes.
var broughtBackBy = map[string]string{"PAUSED": "unpause", "SUSPENDED": "resume", "SHELVED": "unshelve", "SHELVED_OFFLOADED": "unshelve"}

// notInThisState is Nova's refusal of an act, said of the server by its name and with what
// to do next, where the state the server was in a moment before is the reason. Nova says
// "Cannot 'start' instance 3fa85f64-… while it is in vm_state active", which is true and
// leaves the reader to look up both.
//
// Only where the state is the reason: a server that is locked, or busy with something else,
// is refused the same way in a state that allows the act, and there Nova's words are the
// ones that say why.
func (s *session) notInThisState(refused *view.Error, action string, hard bool, sv namedRep) *view.Error {
	sf := s.req.Surface()
	next := func(id string, args ...plugin.Arg) string {
		args = append([]plugin.Arg{{Name: "server", Value: sv.Name, Positional: true}}, args...)
		return "`" + sf.Call(id, append(args, s.req.ReachArgs()...)...) + "`"
	}
	say := func(state, hint string) *view.Error {
		return view.Errorf(refused.Code, "%s is %s", sv.Name, state).WithHint(hint)
	}
	status := strings.ToUpper(sv.Status)
	state := map[string]string{"SHUTOFF": "stopped", "ERROR": "in ERROR", "PAUSED": "paused", "SUSPENDED": "suspended",
		"SHELVED": "shelved", "SHELVED_OFFLOADED": "shelved"}[status]
	bringBack := "`openstack server " + broughtBackBy[status] + "` brings it back"
	const soft = ", and only a running server takes a soft reboot"
	switch {
	case action == "start" && status == "ACTIVE":
		return say("running already", next("openstack.server.restart")+" reboots it")
	case action == "stop" && status == "SHUTOFF":
		return say("stopped already", next("openstack.server.start")+" starts it")
	case action == "start" && status == "ERROR":
		return say(state+", and only a stopped server starts",
			next("openstack.server.restart", plugin.Arg{Name: "hard", Value: true})+" power-cycles it")
	case action == "reboot" && !hard && status == "SHUTOFF":
		return say(state+soft, next("openstack.server.start")+" starts it")
	case action == "reboot" && !hard && status == "ERROR":
		return say(state+soft, sf.InputName("hard")+" power-cycles it as it is").WithInput("hard")
	case action == "reboot" && !hard && (status == "PAUSED" || status == "SUSPENDED"):
		return say(state+soft, bringBack+" as it was, and "+sf.InputName("hard")+" power-cycles it as it is").WithInput("hard")
	// A hard reboot is taken by a server that is paused or suspended, so its refusal is
	// for something else.
	case strings.HasPrefix(status, "SHELVED"), broughtBackBy[status] != "" && action != "reboot":
		return say(state+", and has to be brought back first", bringBack)
	}
	return refused
}

var uuidShape = regexp.MustCompile(`^[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}$`)

type namedRep struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

// findServer is the one server a name or an id denotes. A name two servers
// share is refused rather than resolved to either: the grant named one thing,
// and acting on the wrong one of two is the mistake it was given to prevent.
func (s *session) findServer(ctx context.Context, ref string) (namedRep, *view.Error) {
	if uuidShape.MatchString(ref) {
		var one struct {
			Server namedRep `json:"server"`
		}
		if verr := s.get(ctx, computeTypes, "servers/"+url.PathEscape(ref), nil, &one); verr == nil {
			return one.Server, nil
		} else if verr.Code != "openstack.notfound" {
			return namedRep{}, verr
		}
	}
	var answer struct {
		Servers []namedRep `json:"servers"`
	}
	// Nova matches name as a regular expression, so the name is anchored and
	// quoted, and the answer is filtered for the exact name all the same.
	q := url.Values{"name": {"^" + regexp.QuoteMeta(ref) + "$"}}
	if verr := s.get(ctx, computeTypes, "servers/detail", q, &answer); verr != nil {
		return namedRep{}, verr
	}
	return pickOne(answer.Servers, ref, "server", listsThem(s.req, serverList))
}

func (s *session) findVolume(ctx context.Context, ref string) (namedRep, *view.Error) {
	if uuidShape.MatchString(ref) {
		var one struct {
			Volume namedRep `json:"volume"`
		}
		if verr := s.get(ctx, volumeTypes, "volumes/"+url.PathEscape(ref), nil, &one); verr == nil {
			return one.Volume, nil
		} else if verr.Code != "openstack.notfound" {
			return namedRep{}, verr
		}
	}
	var answer struct {
		Volumes []namedRep `json:"volumes"`
	}
	if verr := s.get(ctx, volumeTypes, "volumes/detail", url.Values{"name": {ref}}, &answer); verr != nil {
		return namedRep{}, verr
	}
	return pickOne(answer.Volumes, ref, "volume", listsThem(s.req, volumeList))
}

const (
	serverList = "openstack.server.list"
	volumeList = "openstack.volume.list"
)

// listsThem is where a server or a volume that was not found is looked up, spelled for the
// caller.
func listsThem(req plugin.Request, lister string) string {
	return req.Surface().CapabilityName(lister) + " lists them, with their ids"
}

func pickOne(found []namedRep, ref, noun, lookup string) (namedRep, *view.Error) {
	var exact []namedRep
	for _, f := range found {
		if f.Name == ref {
			exact = append(exact, f)
		}
	}
	switch len(exact) {
	case 1:
		return exact[0], nil
	case 0:
		return namedRep{}, view.Errorf("openstack."+noun+".unknown", "no %s named %q in the project", noun, ref).
			WithHint(lookup).WithInput(noun)
	}
	ids := make([]string, len(exact))
	for i, e := range exact {
		ids[i] = e.ID
	}
	return namedRep{}, view.Errorf("openstack."+noun+".ambiguous", "%d %ss are named %q", len(exact), noun, ref).
		WithHint("name one by its id: " + strings.Join(ids, ", ")).WithInput(noun)
}

// --- volume snapshot -------------------------------------------------------

func volumeSnapshotCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "openstack.volume.snapshot",
		Summary:  "Take a snapshot of one volume, before a change that might need undoing",
		Keywords: []string{"backup", "cinder", "copy"},
		Examples: []plugin.Example{
			{Title: "snapshot a detached volume", Inputs: map[string]any{"volume": "db-data"}},
			{Title: "snapshot one in use", Inputs: map[string]any{"volume": "db-data", "attached": true}},
		},
		Description: "Asks Cinder for a snapshot of the volume, named after it and the time unless `name` says " +
			"otherwise. A volume attached to a server is refused unless `attached` is set, and what that " +
			"takes is what a power cut would have left on disk — crash-consistent, not quiesced.\n\n" +
			"Only adds: nothing is changed or removed, and the snapshot counts against the project's quota.",
		Agent: "Snapshots one volume by `volume` (name or id); `attached` allows one in use (crash-consistent). Not idempotent: each call is another snapshot. Needs a grant naming the volume.",
		// Not Idempotent: each call is another snapshot, and another share
		// of the quota.
		Safety:     plugin.Write,
		Idempotent: false,
		NeedsGrant: true,
		Scope:      "volume",
		Run:        runVolumeSnapshot,
	}, append([]plugin.Field{{Name: "volume", Type: plugin.String, Required: true, Positional: true, Help: "the volume, by name or id"},
		{Name: "name", Type: plugin.String, Default: "", Help: "the snapshot's name; the volume's and the time when omitted"},
		{Name: "attached", Type: plugin.Bool, Default: false,
			Help: "allow a volume attached to a server — crash-consistent, as a power cut leaves it"}}, placeFields()...)...)
}

func runVolumeSnapshot(ctx context.Context, req plugin.Request) (view.View, error) {
	ref := strings.TrimSpace(req.String("volume"))
	if ref == "" {
		return nil, view.Errorf("openstack.volume.missing", "no volume named").
			WithHint(listsThem(req, volumeList)).WithInput("volume")
	}
	if req.DryRun {
		base, verr := keystoneURL(req)
		if verr != nil {
			return nil, verr
		}
		return view.Text{Body: "would snapshot volume " + ref + " on the cloud at " + req.Reached(base.Host) + meantFor(req)}, nil
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		if verr := s.elsewhere(volumeTypes); verr != nil {
			return nil, verr
		}
		vol, verr := s.findVolume(ctx, ref)
		if verr != nil {
			return nil, verr
		}
		name := strings.TrimSpace(req.String("name"))
		if name == "" {
			name = firstOf(vol.Name, vol.ID) + " " + time.Now().UTC().Format("2006-01-02T15:04Z")
		}
		snap := map[string]any{"volume_id": vol.ID, "name": name}
		// Sent only when set: from Cinder's 3.66 on, a snapshot of a volume in
		// use needs no flag, and an explicit false is refused.
		if req.Bool("attached") {
			snap["force"] = true
		}
		var made struct {
			Snapshot namedRep `json:"snapshot"`
		}
		if verr := s.post(ctx, volumeTypes, "snapshots", map[string]any{"snapshot": snap}, &made); verr != nil {
			// Cinder says the volume must be available, which it is not while a server has it.
			if verr.Code == "openstack.conflict" && vol.Status == "in-use" && !req.Bool("attached") {
				verr = view.Errorf(verr.Code, "%s is attached to a server", firstOf(vol.Name, vol.ID)).
					WithHint(req.Surface().InputName("attached") + " takes the snapshot all the same, of what a power cut " +
						"would have left on the disk").WithInput("attached")
			}
			return nil, verr
		}
		return view.KeyValue{Pairs: []view.Pair{
			{Key: "snapshot", Value: made.Snapshot.Name, Status: view.GradePlain},
			{Key: "id", Value: made.Snapshot.ID},
			{Key: "status", Value: made.Snapshot.Status},
			{Key: "of volume", Value: firstOf(vol.Name, vol.ID), Status: view.GradePlain},
			{Key: "project", Value: s.project, Status: view.GradePlain},
			{Key: "region", Value: s.regionOf(volumeTypes), Status: view.GradePlain},
		}}, nil
	})
}
