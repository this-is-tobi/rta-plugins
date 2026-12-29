package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func volumeListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "docker.volume.list",
		Title:    "Volumes",
		Summary:  "Volumes, the biggest first, with the containers that use them",
		Keywords: []string{"unused", "dangling", "orphaned", "anonymous", "disk", "storage", "prune"},
		Description: "Every volume of the daemon: its size, the containers that use it, its driver and when it " +
			"was created. A stopped container still uses its volumes. One that none uses says `no container` and " +
			"is graded warn, since it is what a tidy-up looks for; nothing here removes it.\n\n" +
			"The sizes are those of `docker system df -v`, for which the daemon adds up every file of every " +
			"volume. That takes it seconds on a host with many, and when it does not answer in time, or refuses, " +
			"the list comes by name without them and says so. It adds up its own local volumes and no other: one " +
			"that a driver keeps elsewhere, or a local one mounted from NFS or CIFS, says `not measured`.\n\n" +
			"An anonymous volume is listed under the 64 characters docker named it, since docker takes no shorter " +
			"form. **The labels and the driver options of a volume are not shown, nor asked for**: the options of " +
			"one on NFS or CIFS hold its login.",
		Agent: "Every volume, the biggest first, with its size, the containers that use it (stopped ones included), its " +
			"driver and when it was created. `used by` reads `no container` where nothing does. A size is " +
			"`not measured` for a volume kept outside the daemon's own disk.",
		Safety:     plugin.Read,
		Idempotent: true,
		// The same `system df` as the overview's.
		Refresh: overviewRefresh,
		Run:     runVolumeList,
	})
}

// volume is what docker says of one volume, a part of it at each of the calls that ask.
type volume struct {
	Name    string    `json:"name"`
	Driver  string    `json:"driver"`
	Created string    `json:"created"`
	Size    string    `json:"size"`
	created time.Time // the zero time where docker does not say
	bytes   int64     // -1 where docker does not say
	users   []string
}

// Each selects what the list shows and nothing else, as runStateFormat does. A volume's labels and the
// options of its driver are in all three answers unless they are left out here, and a volume on NFS or
// CIFS has its login in them.
const (
	volumeFormat     = `{"name":{{json .Name}},"driver":{{json .Driver}}}`
	volumeDateFormat = `{"name":{{json .Name}},"created":{{json .CreatedAt}}}`
	volumeSizeFormat = `{{range .Volumes}}{"name":{{json .Name}},"size":{{json .Size}}}{{println}}{{end}}`
)

// datesAtOnce is how many volumes one command names. A system bounds the length of a command line, and
// an anonymous volume takes 65 bytes of it.
const datesAtOnce = 1000

func runVolumeList(ctx context.Context, req plugin.Request) (view.View, error) {
	c, verr := connectionOf(req)
	if verr != nil {
		return nil, verr
	}
	raw, verr := run(ctx, c, "volume", "ls", "--format", volumeFormat)
	if verr != nil {
		return nil, verr
	}
	volumes, verr := jsonLines[volume](raw)
	if verr != nil {
		return nil, verr
	}
	if len(volumes) == 0 {
		t := volumeTable(nil)
		t.Empty = "no volumes"
		return t, nil
	}
	// Nothing without them: every volume would read as one nobody uses, to somebody about to remove
	// those that are.
	containers, verr := fetchContainers(ctx, c, true)
	if verr != nil {
		return nil, verr
	}
	users := volumeUsers(containers)
	dates, datesErr := fetchVolumeDates(ctx, c, volumes)
	sizes, sizesErr := fetchVolumeSizes(ctx, c)
	for i := range volumes {
		v := &volumes[i]
		v.users, v.created, v.bytes = users[v.Name], dates[v.Name], -1
		if sizesErr != nil {
			continue
		}
		v.Size = "not measured"
		// A size below nothing is how the daemon spells one it did not add up.
		if n, ok := sizeBytes(sizes[v.Name]); ok && n >= 0 {
			v.Size, v.bytes = sizes[v.Name], n
		}
	}
	slices.SortFunc(volumes, func(a, b volume) int {
		return cmp.Or(cmp.Compare(b.bytes, a.bytes), strings.Compare(a.Name, b.Name))
	})
	t := volumeTable(volumes)
	if sizesErr != nil {
		t.Warnings = append(t.Warnings, c.unsized(sizesErr))
	}
	if datesErr != nil {
		t.Warnings = append(t.Warnings, view.Error{Code: datesErr.Code, Hint: datesErr.Hint,
			Message: "when they were created could not be read: " + datesErr.Message})
	}
	return t, nil
}

// volumeUsers is the containers that mount each volume, by its name.
//
// `ps` joins what a container mounts at commas, a volume by its name and a folder of the host by its
// path. No volume of docker's own has a comma in its name; a path may, and the part after it can then
// read as a volume, which errs on the side of a volume that is used.
func volumeUsers(containers []containerRow) map[string][]string {
	users := map[string][]string{}
	for _, r := range containers {
		mounts := strings.Split(r.Mounts, ",")
		slices.Sort(mounts)
		for _, name := range slices.Compact(mounts) {
			users[name] = append(users[name], r.name())
		}
	}
	return users
}

// fetchVolumeDates is when each volume was created, which neither the listing nor the sizes say.
func fetchVolumeDates(ctx context.Context, c connection, volumes []volume) (map[string]time.Time, *view.Error) {
	var names []string
	for _, v := range volumes {
		// The name is docker's answer and goes on its command line, where one that opens with a dash is
		// a flag. A driver of its own may give a volume any name.
		if checkName("volume", v.Name) == nil {
			names = append(names, v.Name)
		}
	}
	dates := map[string]time.Time{}
	for some := range slices.Chunk(names, datesAtOnce) {
		raw, verr := run(ctx, c, append([]string{"volume", "inspect", "--format", volumeDateFormat}, some...)...)
		got, unread := jsonLines[volume](raw)
		if unread != nil {
			return dates, unread
		}
		for _, v := range got {
			// Left at the zero time by a driver that does not say.
			dates[v.Name], _ = time.Parse(time.RFC3339, v.Created)
		}
		// One removed since the list was made fails the call and is no failure of it: the others were
		// answered.
		if verr != nil && !strings.Contains(strings.ToLower(verr.Message), "no such volume") {
			return dates, verr
		}
	}
	return dates, nil
}

// fetchVolumeSizes is the size of each volume the daemon adds up.
func fetchVolumeSizes(ctx context.Context, c connection) (map[string]string, *view.Error) {
	raw, verr := run(ctx, c, "system", "df", "-v", "--format", volumeSizeFormat)
	if verr != nil {
		return nil, verr
	}
	got, verr := jsonLines[volume](raw)
	if verr != nil {
		return nil, verr
	}
	sizes := make(map[string]string, len(got))
	for _, v := range got {
		sizes[v.Name] = v.Size
	}
	return sizes, nil
}

// unsized is why the sizes are missing, beside the volumes they are of. The daemon answered for those,
// so one that gives no size in time is adding them up, and not down as classify takes it to be.
func (c connection) unsized(verr *view.Error) view.Error {
	out := view.Error{Code: verr.Code, Message: "the sizes could not be read: " + verr.Message, Hint: verr.Hint}
	if verr.Code == "docker.unreachable" {
		out.Hint = "the daemon answered for the rest, and for these it adds up every file of every volume: `" +
			c.line("system", "df", "-v") + "` waits for as long as that takes"
	}
	return out
}

func volumeTable(volumes []volume) view.Table {
	// The driver goes first, which is `local` of nearly every volume, and then what `used by` says
	// already. Who uses a volume and how big it is are what it is looked up for.
	t := view.Table{Columns: []view.Column{
		{Name: "name", Kind: view.KindName, Role: view.RoleTitle}, {Name: "size", Kind: view.KindBytes},
		{Name: "used by", Kind: view.KindStatus}, {Name: "containers", Kind: view.KindNumber, Priority: 2},
		{Name: "driver", Priority: 3}, {Name: "created", Kind: view.KindTimestamp, Priority: 1},
	}}
	for _, v := range volumes {
		// Words with a space in them, which no container's name has.
		users := view.Status("no container", view.GradeWarn)
		if len(v.users) > 0 {
			users = view.Status(strings.Join(v.users, ", "), view.GradePlain)
		}
		created := view.Plain("")
		if !v.created.IsZero() {
			created = view.Ago(v.created)
		}
		t.Add(view.Name(v.Name), sizeCell(v.Size), users, view.Count(len(v.users)), view.Plain(v.Driver), created)
	}
	t.Total = len(t.Rows)
	return t
}
