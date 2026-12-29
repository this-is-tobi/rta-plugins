package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// volumed is what a fake docker holds: a line for each volume of the listing, the dates and the sizes,
// and one for each container. A script, where there is one, is what the call runs in place of answering.
type volumed struct {
	volumes, containers, dates, sizes  []string
	psScript, datesScript, sizesScript string
}

// anonymous is the name docker gives a volume nobody named.
var anonymous = strings.Repeat("deadbeef", 8)

func aVolume(name, driver string) string { return fmt.Sprintf(`{"name":%q,"driver":%q}`, name, driver) }

func aDate(name, created string) string {
	return fmt.Sprintf(`{"name":%q,"created":%q}`, name, created)
}

func aSize(name, size string) string { return fmt.Sprintf(`{"name":%q,"size":%q}`, name, size) }

func mounting(container, state, mounts string) string {
	return fmt.Sprintf(`{"ID":"sha256:%064x","Names":%q,"State":%q,"Mounts":%q}`, len(container), container, state, mounts)
}

// shop is a daemon with a volume of each kind.
var shop = volumed{
	volumes: []string{aVolume("cache", "local"), aVolume("db-data", "local"), aVolume(anonymous, "local"),
		aVolume("shared", "local"), aVolume("scratch", "local"), aVolume("remote", "rclone")},
	containers: []string{mounting("db", "running", "db-data"), mounting("web", "running", "shared,/srv/cache"),
		mounting("backup", "exited", "db-data,/etc/localtime,shared")},
	dates: []string{aDate("cache", "2026-12-01T10:00:00Z"), aDate("db-data", "2025-03-04T05:06:07+02:00"),
		aDate(anonymous, "2026-12-20T10:00:00Z"), aDate("shared", "2026-12-02T10:00:00Z"), aDate("scratch", ""),
		aDate("remote", "2026-12-02T10:00:00Z")},
	sizes: []string{aSize("cache", "0B"), aSize("db-data", "1.14GB"), aSize(anonymous, "103.3MB"), aSize("scratch", "0B"),
		aSize("remote", "-1B")},
}

// serve puts it on the plugin's docker and returns what that docker was asked.
func (v volumed) serve(t *testing.T) func() []string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	answers := func(name string, lines []string, script string) string {
		if script != "" {
			return script
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return "cat '" + path + "'"
	}
	scriptedDocker(t, "echo \"$*\" >> '"+calls+"'\n"+
		"case \" $* \" in\n"+
		"  *\" volume ls \"*) "+answers("volumes", v.volumes, "")+" ;;\n"+
		"  *\" volume inspect \"*) "+answers("dates", v.dates, v.datesScript)+" ;;\n"+
		"  *\" system df \"*) "+answers("sizes", v.sizes, v.sizesScript)+" ;;\n"+
		"  *\" ps \"*) "+answers("containers", v.containers, v.psScript)+" ;;\n"+
		"esac\n")
	return func() []string {
		raw, err := os.ReadFile(calls)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSpace(string(raw)), "\n")
	}
}

func listVolumes(ctx context.Context, t *testing.T) (view.Table, *view.Error) {
	t.Helper()
	v, err := capabilityNamed(t, "docker.volume.list").Run(ctx, capReq(t, "docker.volume.list", nil))
	if err != nil {
		return view.Table{}, view.AsError(err, "docker.test.none")
	}
	return v.(view.Table), nil
}

// column is what one column of the table reads, or what a program is given of it.
func column(t *testing.T, tbl view.Table, name string, value bool) []string {
	t.Helper()
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == name })
	if at < 0 {
		t.Fatalf("no %s among the columns %+v", name, tbl.Columns)
	}
	out := make([]string, 0, len(tbl.Rows))
	for i, row := range tbl.Rows {
		if value {
			out = append(out, tbl.Value(i, at))
			continue
		}
		out = append(out, row[at])
	}
	return out
}

// Reading what volumes there are discloses none of what is in them, and nothing here removes one. The
// sizes cost the daemon what docker.overview's do, so a tile of it is re-run no faster.
func TestTheVolumesAreReadWithoutAGrant(t *testing.T) {
	c := capabilityNamed(t, "docker.volume.list")
	if c.Safety != plugin.Read || c.NeedsGrant || !c.Idempotent || len(c.Actions) != 0 || c.Refresh < overviewRefresh {
		t.Errorf("safety %v, needs a grant %v, idempotent %v, actions %+v, refresh %s, want a plain read no faster than %s",
			c.Safety, c.NeedsGrant, c.Idempotent, c.Actions, c.Refresh, overviewRefresh)
	}
	for _, c := range Plugin().Capabilities {
		if strings.HasPrefix(c.ID, "docker.volume.") && c.Safety != plugin.Read {
			t.Errorf("%s does more than read a volume", c.ID)
		}
	}
}

// The biggest first, since a full disk is why somebody looks, and what no size is known of last. What
// nobody uses is told apart in words no container can be called, for a stopped container still uses its
// volumes and a folder of the host that ends in the name of one is none.
func TestTheVolumesSayHowBigTheyAreAndWhoUsesThem(t *testing.T) {
	shop.serve(t)
	tbl, verr := listVolumes(t.Context(), t)
	if verr != nil || len(tbl.Rows) != 6 || tbl.Total != 6 || len(tbl.Warnings) != 0 {
		t.Fatalf("%d volumes of %d, warnings %+v, %+v, want the six and nothing beside them", len(tbl.Rows), tbl.Total, tbl.Warnings, verr)
	}
	for name, want := range map[string][]string{
		// In full: docker takes no shorter form of a volume's name.
		"name":       {"db-data", anonymous, "cache", "scratch", "remote", "shared"},
		"driver":     {"local", "local", "local", "local", "rclone", "local"},
		"size":       {"1.14GB", "103.3MB", "0B", "0B", "not measured", "not measured"},
		"used by":    {"backup, db", "no container", "no container", "no container", "no container", "backup, web"},
		"containers": {"2", "0", "0", "0", "0", "2"},
	} {
		if got := column(t, tbl, name, false); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string][]string{
		"size":    {"1140000000", "103300000", "0", "0", "", ""},
		"created": {"2025-03-04T03:06:07Z", "2026-12-20T10:00:00Z", "2026-12-01T10:00:00Z", "", "2026-12-02T10:00:00Z", "2026-12-02T10:00:00Z"},
	} {
		if got := column(t, tbl, name, true); !slices.Equal(got, want) {
			t.Errorf("a program reads %s as %q, want %q", name, got, want)
		}
	}
	if created := column(t, tbl, "created", false); created[3] != "" || !strings.HasSuffix(created[0], "ago") {
		t.Errorf("created = %q, want how long ago and nothing where docker says nothing", created)
	}
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "used by" })
	for i, want := range []view.Grade{view.GradePlain, view.GradeWarn, view.GradeWarn, view.GradeWarn, view.GradeWarn, view.GradePlain} {
		if got := tbl.Grade(i, at); got != want {
			t.Errorf("%s is graded %q, want %q", tbl.Rows[i][0], got, want)
		}
	}
}

// A container that mounts one volume in two places uses it once, and what it is called is no verdict on
// the volume.
func TestAVolumeMountedTwiceIsUsedOnce(t *testing.T) {
	volumed{volumes: []string{aVolume("data", "local")}, containers: []string{mounting("failed", "running", "data,data")}}.serve(t)
	tbl, verr := listVolumes(t.Context(), t)
	if verr != nil {
		t.Fatal(verr)
	}
	if got := column(t, tbl, "used by", false); !slices.Equal(got, []string{"failed"}) {
		t.Errorf("used by %q, want the container once", got)
	}
	at := slices.IndexFunc(tbl.Columns, func(c view.Column) bool { return c.Name == "used by" })
	if got := tbl.Grade(0, at); got != view.GradePlain {
		t.Errorf("the volume of a container called failed is graded %q", got)
	}
}

// The options of a volume on NFS or CIFS hold its login and its labels hold what anybody put there. They
// are not left out of the answer, they are never asked for, so no answer and no failure can hold one.
func TestTheOptionsAndLabelsOfAVolumeAreNeverAskedFor(t *testing.T) {
	asked := shop.serve(t)
	if _, verr := listVolumes(t.Context(), t); verr != nil {
		t.Fatal(verr)
	}
	want := []string{
		`volume ls --format {"name":{{json .Name}},"driver":{{json .Driver}}}`,
		"ps --format json --no-trunc --all",
		`volume inspect --format {"name":{{json .Name}},"created":{{json .CreatedAt}}} cache db-data ` + anonymous + " shared scratch remote",
		`system df -v --format {{range .Volumes}}{"name":{{json .Name}},"size":{{json .Size}}}{{println}}{{end}}`,
	}
	if got := asked(); !slices.Equal(got, want) {
		t.Errorf("docker was asked\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The sizes are what the daemon takes long over, and a list without them still says what there is and who
// uses it. It says that they are missing, as a part of it and not as advice.
func TestTheVolumesAreListedWithoutTheirSizes(t *testing.T) {
	reached := filepath.Join(t.TempDir(), "reached")
	for name, tc := range map[string]struct {
		script string
		ctx    context.Context
		code   string
		hint   string
	}{
		"refused":               {"echo 'Error response from daemon: the disk usage is not to be asked for' >&2; exit 1", t.Context(), "docker.failed", ""},
		"not in the form asked": {"echo json", t.Context(), "docker.unreadable", ""},
		"not in time":           {"touch '" + reached + "'; exec sleep 60", outOfTime(t, reached), "docker.unreachable", "`docker system df -v`"},
	} {
		v := shop
		v.sizesScript = tc.script
		v.serve(t)
		tbl, verr := listVolumes(tc.ctx, t)
		if verr != nil {
			t.Errorf("%s: %+v, want the list without the sizes", name, verr)
			continue
		}
		if got, want := column(t, tbl, "name", false), []string{"cache", "db-data", anonymous, "remote", "scratch", "shared"}; !slices.Equal(got, want) {
			t.Errorf("%s: %q, want every volume by its name", name, got)
		}
		if got := column(t, tbl, "size", false); !slices.Equal(got, make([]string, 6)) {
			t.Errorf("%s: sizes %q of an answer that gave none", name, got)
		}
		if len(tbl.Warnings) != 1 || tbl.Warnings[0].Code != tc.code || tbl.Warnings[0].Advisory ||
			!strings.Contains(tbl.Warnings[0].Message, "sizes") || !strings.Contains(tbl.Warnings[0].Hint, tc.hint) ||
			strings.Contains(tbl.Warnings[0].Hint, "may not be running") {
			t.Errorf("%s: %+v, want %s to say that the sizes are missing, and %q", name, tbl.Warnings, tc.code, tc.hint)
		}
	}
}

// A volume is said to be nobody's by a list of every container. Without one, every volume would be said
// to be, to somebody about to remove those that are.
func TestAVolumeIsNotSaidToBeUnusedWithoutTheContainers(t *testing.T) {
	v := shop
	v.psScript = "echo 'Error response from daemon: the containers are not to be asked for' >&2; exit 1"
	v.serve(t)
	if tbl, verr := listVolumes(t.Context(), t); verr == nil || verr.Code != "docker.failed" {
		t.Errorf("got %+v, %+v, want the failure", tbl.Rows, verr)
	}
}

// When a volume was created is one more thing the list can do without. One removed since the list was
// made fails the call that asks and is no failure of it: the others were answered.
func TestTheVolumesAreListedWithoutTheirDates(t *testing.T) {
	const answered = "echo '{\"name\":\"cache\",\"created\":\"2026-12-01T10:00:00Z\"}'; "
	for script, want := range map[string][]string{
		answered + "echo 'Error response from daemon: get scratch: no such volume' >&2; exit 1": nil,
		answered + "echo 'Error response from daemon: boom' >&2; exit 1":                        {"docker.failed"},
		"echo 'not json'": {"docker.unreadable"},
	} {
		v := shop
		v.datesScript = script
		v.serve(t)
		tbl, verr := listVolumes(t.Context(), t)
		if verr != nil {
			t.Errorf("%q: %+v, want the list", script, verr)
			continue
		}
		if len(tbl.Rows) != 6 || !slices.Equal(warned(tbl), want) {
			t.Fatalf("%q: %d volumes and the warnings %v, want 6 and %v", script, len(tbl.Rows), warned(tbl), want)
		}
		if len(tbl.Warnings) == 1 && (tbl.Warnings[0].Advisory || !strings.Contains(tbl.Warnings[0].Message, "created")) {
			t.Errorf("%q: %+v, want it to say which part is missing", script, tbl.Warnings[0])
		}
		if got := column(t, tbl, "created", true)[2]; strings.HasPrefix(script, answered) && got != "2026-12-01T10:00:00Z" {
			t.Errorf("%q: cache was created %q, which docker did say", script, got)
		}
	}
}

// One command line holds so much and no more, and a build machine leaves thousands of volumes behind. A
// name that reads as a flag is on none.
func TestTheDatesAreAskedForSoManyAtATime(t *testing.T) {
	v := volumed{volumes: []string{aVolume("--format={{json .}}", "odd")}}
	for i := range datesAtOnce + 1 {
		v.volumes = append(v.volumes, aVolume(fmt.Sprintf("v%d", i), "local"))
	}
	asked := v.serve(t)
	tbl, verr := listVolumes(t.Context(), t)
	if verr != nil || len(tbl.Rows) != datesAtOnce+2 {
		t.Fatalf("%d volumes, %+v, want them all", len(tbl.Rows), verr)
	}
	var named []int
	for _, call := range asked() {
		if _, names, ok := strings.Cut(call, `"created":{{json .CreatedAt}}} `); ok {
			named = append(named, len(strings.Fields(names)))
		}
		if strings.Contains(call, "{{json .}}") {
			t.Errorf("docker was asked %.200s", call)
		}
	}
	if want := []int{datesAtOnce, 1}; !slices.Equal(named, want) {
		t.Errorf("the dates were asked of %v volumes at a time, want %v", named, want)
	}
}

// A daemon with no volume is asked nothing more: the sizes cost it as much for none.
func TestNoVolumesIsTheirTable(t *testing.T) {
	asked := volumed{}.serve(t)
	assertEmptyTable(t, answer(t, "docker.volume.list", nil), "no volumes")
	if calls := asked(); len(calls) != 1 {
		t.Errorf("docker was asked %q, want the list alone", calls)
	}
}

// A line too short for the listing keeps the name, the size and who uses it.
func TestAVolumeKeepsItsNameItsSizeAndWhoUsesIt(t *testing.T) {
	if got, want := hintsOf(volumeTable(nil)), (hints{"name", "", "driver, containers, created"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
