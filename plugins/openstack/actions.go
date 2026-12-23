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
		Run:        serverAction("start", "start", "starting"),
	}, serverField("the server to start"))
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
		Run:        serverAction("stop", "stop", "stopping"),
	}, serverField("the server to stop"))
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
		Run:        serverAction("reboot", "reboot", "rebooting"),
	},
		serverField("the server to reboot"),
		plugin.Field{Name: "hard", Type: plugin.Bool, Default: false,
			Help: "power-cycle rather than ask the guest — for one that does not answer"},
	)
}

// serverAction is the Run of one server action. A dry run checks the inputs
// and goes no further: authenticating to look the server up is already a
// request to the cloud.
func serverAction(action, verb, doing string) func(context.Context, plugin.Request) (view.View, error) {
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		ref := strings.TrimSpace(req.String("server"))
		if ref == "" {
			return nil, view.Errorf("openstack.server.missing", "no server named").WithInput("server")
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
			return view.Text{Body: "would " + what + " server " + ref + " on the cloud at " + req.Reached(base.Host)}, nil
		}
		return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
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
				return nil, verr
			}
			// The names are other people's, and what the server was is what this
			// call has just changed: none of them is a verdict on what was done.
			return view.KeyValue{Pairs: []view.Pair{
				{Key: doing, Value: sv.Name, Status: view.StatusPlain},
				{Key: "id", Value: sv.ID},
				{Key: "was", Value: sv.Status, Status: view.StatusPlain},
				{Key: "project", Value: s.project, Status: view.StatusPlain},
			}}, nil
		})
	}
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
	return pickOne(answer.Servers, ref, "server", "openstack.server.list")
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
	return pickOne(answer.Volumes, ref, "volume", "openstack.volume.list")
}

func pickOne(found []namedRep, ref, noun, lister string) (namedRep, *view.Error) {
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
			WithHint(lister + " lists them, with their ids").WithInput(noun)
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
	},
		plugin.Field{Name: "volume", Type: plugin.String, Required: true, Positional: true, Help: "the volume, by name or id"},
		plugin.Field{Name: "name", Type: plugin.String, Default: "", Help: "the snapshot's name; the volume's and the time when omitted"},
		plugin.Field{Name: "attached", Type: plugin.Bool, Default: false,
			Help: "allow a volume attached to a server — crash-consistent, as a power cut leaves it"},
	)
}

func runVolumeSnapshot(ctx context.Context, req plugin.Request) (view.View, error) {
	ref := strings.TrimSpace(req.String("volume"))
	if ref == "" {
		return nil, view.Errorf("openstack.volume.missing", "no volume named").WithInput("volume")
	}
	if req.DryRun {
		base, verr := keystoneURL(req)
		if verr != nil {
			return nil, verr
		}
		return view.Text{Body: "would snapshot volume " + ref + " on the cloud at " + req.Reached(base.Host)}, nil
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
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
			return nil, verr
		}
		return view.KeyValue{Pairs: []view.Pair{
			{Key: "snapshot", Value: made.Snapshot.Name, Status: view.StatusPlain},
			{Key: "id", Value: made.Snapshot.ID},
			{Key: "status", Value: made.Snapshot.Status},
			{Key: "of volume", Value: firstOf(vol.Name, vol.ID), Status: view.StatusPlain},
		}}, nil
	})
}
