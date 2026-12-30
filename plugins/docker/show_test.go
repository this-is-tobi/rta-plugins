package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"text/template"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const shownID = "0123456789abcdef0123456789abcdef"

// inspectAnswer is what docker inspect holds of a container that runs and is well, with the parts
// that change what it says of it in place of its own: `State.Status` names one.
func inspectAnswer(t *testing.T, changes map[string]any) map[string]any {
	t.Helper()
	const well = `{"Id":"` + shownID + `","Name":"/web","Created":"2026-01-02T03:04:05.6Z","RestartCount":0,"Image":"sha256:aaaaaaaaaaaaaaaa",` +
		`"State":{"Status":"running","ExitCode":0,"OOMKilled":false,"Error":"","StartedAt":"2026-01-02T03:04:06.7Z","FinishedAt":"0001-01-01T00:00:00Z"},` +
		`"Config":{"Image":"shop/web:1","Labels":{}},` +
		`"HostConfig":{"RestartPolicy":{"Name":"no","MaximumRetryCount":0},"AutoRemove":false,"NanoCpus":0,"CpuQuota":0,"CpuPeriod":0,` +
		`"CpusetCpus":"","Memory":0,"PortBindings":{},"NetworkMode":"bridge"},` +
		`"NetworkSettings":{"Ports":{},"Networks":{"bridge":{"IPAddress":"172.17.0.2","GlobalIPv6Address":""}}},"Mounts":[]}`
	var answer map[string]any
	if err := json.Unmarshal([]byte(well), &answer); err != nil {
		t.Fatal(err)
	}
	for path, value := range changes {
		part, words := answer, strings.Split(path, ".")
		for _, word := range words[:len(words)-1] {
			part = part[word].(map[string]any)
		}
		part[words[len(words)-1]] = value
	}
	return answer
}

// asDocker is what the docker CLI prints of answer in a format. The CLI too fills the format from
// the daemon's own JSON, once its own type has no field of one of the names, and fails the call for
// a field that is not there.
func asDocker(t *testing.T, format string, answer any) string {
	t.Helper()
	tmpl := template.Must(template.New("").Option("missingkey=error").Funcs(template.FuncMap{"json": func(v any) (string, error) {
		raw, err := json.Marshal(v)
		return string(raw), err
	}}).Parse(format))
	raw, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	dec, plain := json.NewDecoder(bytes.NewReader(raw)), any(nil)
	dec.UseNumber()
	if err := dec.Decode(&plain); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := tmpl.Execute(&out, plain); err != nil {
		t.Fatalf("docker would refuse the format: %v", err)
	}
	return out.String()
}

const (
	sameImage  = "echo sha256:aaaaaaaaaaaaaaaa"
	statsShown = `echo '{"cpu":"12.50%","memory":"48MiB / 64MiB","share":"75.00%","network":"1.7kB / 126B","block":"1.54MB / 3kB","pids":"9"}'`
)

// shown is the page of the container docker inspect answers so of. tag and stats are the script of
// the call each is for.
func shown(t *testing.T, answer map[string]any, tag, stats string) (page view.Sections, calls string) {
	t.Helper()
	dir := t.TempDir()
	answered, called := filepath.Join(dir, "answer"), filepath.Join(dir, "calls")
	if err := os.WriteFile(answered, []byte(asDocker(t, shownFormat, answer)), 0o600); err != nil {
		t.Fatal(err)
	}
	scriptedDocker(t, "case \"$*\" in\n"+
		"  stats*) echo \"$*\" >> '"+called+"'; "+stats+" ;;\n"+
		"  'image inspect'*) echo \"$*\" >> '"+called+"'; "+tag+" ;;\n"+
		"  inspect*) cat '"+answered+"' ;;\n"+
		"  *) echo \"no call of the page's: $*\" >&2; exit 1 ;;\n"+
		"esac\n")
	v, err := capabilityNamed(t, "docker.container.show").Run(t.Context(), capReq(t, "docker.container.show", map[string]any{"container": "web"}))
	if err != nil {
		t.Fatal(err)
	}
	made, err := os.ReadFile(called)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return v.(view.Sections), string(made)
}

func sectionOf(page view.Sections, id string) view.View {
	for _, s := range page.Items {
		if s.ID == id {
			return s.View
		}
	}
	return nil
}

// rowsOf is the lines of a section of the page by their key.
func rowsOf(t *testing.T, page view.Sections, id string) map[string]string {
	t.Helper()
	kv, ok := sectionOf(page, id).(view.KeyValue)
	if !ok {
		t.Fatalf("the page has no lines under %q", id)
	}
	rows := map[string]string{}
	for _, p := range kv.Pairs {
		rows[p.Key] = p.Value
	}
	return rows
}

func ago(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339Nano) }

// The verdict is the first line and the reason the second, in a sentence.
func TestThePageOfAContainerSaysHowItIsAndWhy(t *testing.T) {
	long := 3 * time.Hour
	for _, tc := range []struct {
		name    string
		changes map[string]any
		status  string
		grade   view.Grade
		why     string
	}{
		{"running", map[string]any{}, "running", view.GradeOK, ""},
		{"healthy", map[string]any{"State.Health": map[string]any{"Status": "healthy", "FailingStreak": 0}}, "running, healthy", view.GradeOK, ""},
		{"no healthcheck", map[string]any{"State.Health": map[string]any{"Status": "none", "FailingStreak": 0}}, "running", view.GradeOK, ""},
		{"starting", map[string]any{"State.Health": map[string]any{"Status": "starting", "FailingStreak": 1}},
			"running, health check starting", view.GradeRunning, ""},
		{"unhealthy", map[string]any{"State.Health": map[string]any{"Status": "unhealthy", "FailingStreak": 5}},
			"running, unhealthy", view.GradeFail, "its health check failed 5 times in a row"},
		{"unhealthy at the first check", map[string]any{"State.Health": map[string]any{"Status": "unhealthy", "FailingStreak": 1}},
			"running, unhealthy", view.GradeFail, "its health check failed the last time"},
		{"restarted lately", map[string]any{"RestartCount": 7, "State.StartedAt": ago(3 * time.Minute)},
			"running", view.GradeWarn, "docker restarted it 7 times, the last 3m ago"},
		{"restarted once", map[string]any{"RestartCount": 1, "State.StartedAt": ago(3 * time.Minute)},
			"running", view.GradeWarn, "docker restarted it once, 3m ago"},
		{"restarted long ago", map[string]any{"RestartCount": 7, "State.StartedAt": ago(long)}, "running", view.GradeOK, ""},
		{"a process killed for memory", map[string]any{"State.OOMKilled": true, "HostConfig.Memory": 64 << 20},
			"running", view.GradeWarn, "a process of it was killed for want of memory (its limit is 64.0 MiB)"},
		{"several at once", map[string]any{"State.OOMKilled": true, "RestartCount": 2, "State.StartedAt": ago(3 * time.Minute),
			"State.Health": map[string]any{"Status": "unhealthy", "FailingStreak": 5}}, "running, unhealthy", view.GradeFail,
			"its health check failed 5 times in a row, docker restarted it 2 times, the last 3m ago and " +
				"a process of it was killed for want of memory (it has no limit of its own)"},
		{"exited cleanly", map[string]any{"State.Status": "exited", "State.FinishedAt": ago(long)},
			"exited", view.GradeInfo, "it exited with code 0, so it finished"},
		{"crashed", map[string]any{"State.Status": "exited", "State.ExitCode": 1, "State.FinishedAt": ago(long)},
			"exited", view.GradeWarn, "it exited with code 1"},
		// The verdict of the healthcheck stays on a container that stopped, and is of the run that ended.
		{"crashed when unhealthy", map[string]any{"State.Status": "exited", "State.ExitCode": 1, "State.FinishedAt": ago(long),
			"State.Health": map[string]any{"Status": "unhealthy", "FailingStreak": 5}}, "exited", view.GradeWarn, "it exited with code 1"},
		{"killed", map[string]any{"State.Status": "exited", "State.ExitCode": 137, "State.FinishedAt": ago(long)},
			"exited", view.GradeWarn, "it exited with code 137, so it was killed, as `docker stop` does to one that does not end in time"},
		{"stopped", map[string]any{"State.Status": "exited", "State.ExitCode": 143, "State.FinishedAt": ago(long)},
			"exited", view.GradeWarn, "it exited with code 143, so it was told to end, as `docker stop` does first"},
		{"killed for memory", map[string]any{"State.Status": "exited", "State.ExitCode": 137, "State.OOMKilled": true,
			"State.FinishedAt": ago(long), "HostConfig.Memory": 32 << 20}, "exited", view.GradeWarn,
			"a process of it was killed for want of memory (its limit is 32.0 MiB), and it exited with code 137"},
		{"crash loop", map[string]any{"State.Status": "restarting", "State.ExitCode": 3, "RestartCount": 15},
			"restarting", view.GradeWarn, "it exited with code 3, and docker starts it again: 15 times so far"},
		{"crash loop for memory", map[string]any{"State.Status": "restarting", "State.ExitCode": 137, "State.OOMKilled": true, "RestartCount": 15},
			"restarting", view.GradeWarn, "it was killed for want of memory (it has no limit of its own), and docker starts it again: 15 times so far"},
		{"never started", map[string]any{"State.Status": "created", "Created": ago(long)}, "created", view.GradeWarn, "it was never started"},
		{"paused", map[string]any{"State.Status": "paused"}, "paused", view.GradeWarn, "its processes are held until somebody unpauses it"},
		{"dead", map[string]any{"State.Status": "dead"}, "dead", view.GradeFail, "docker could not remove all of it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, _ := shown(t, inspectAnswer(t, tc.changes), sameImage, statsShown)
			card := sectionOf(page, "container").(view.KeyValue)
			if first := card.Pairs[0]; first.Key != view.StatusKey || first.Value != tc.status || card.Grade(0) != tc.grade {
				t.Errorf("the first line is %s: %q, graded %q, want %s: %q, graded %q", first.Key, first.Value, card.Grade(0), view.StatusKey, tc.status, tc.grade)
			}
			why := ""
			if card.Pairs[1].Key == "why" {
				why = card.Pairs[1].Value
			}
			if why != tc.why {
				t.Errorf("why = %q, want %q", why, tc.why)
			}
		})
	}
}

// A container is graded on its page as on the row it was opened from, whatever its age: `ps` rounds
// the hours it writes, and an exit of a day and a quarter of an hour is one of 24 hours there.
func TestThePageOfAContainerGradesItAsItsRowDoes(t *testing.T) {
	for _, tc := range []struct {
		state, said string
		code        int
		age         time.Duration
	}{
		{"exited", "Exited (1) 24 hours ago", 1, 24*time.Hour + 15*time.Minute},
		{"exited", "Exited (1) 25 hours ago", 1, 24*time.Hour + 45*time.Minute},
		{"exited", "Exited (0) 25 hours ago", 0, 25 * time.Hour},
		{"created", "24 hours ago", 0, 24*time.Hour + 15*time.Minute},
		{"created", "25 hours ago", 0, 24*time.Hour + 45*time.Minute},
		{"paused", "Up 2 hours (Paused)", 0, time.Hour},
		{"restarting", "Restarting (1) 5 seconds ago", 1, 5 * time.Second},
	} {
		row := containerTable([]containerRow{{Names: "web", State: tc.state, Status: tc.said, RunningFor: tc.said}})
		page, _ := shown(t, inspectAnswer(t, map[string]any{"State.Status": tc.state, "State.ExitCode": tc.code,
			"State.FinishedAt": ago(tc.age), "Created": ago(tc.age)}), sameImage, statsShown)
		if got, want := sectionOf(page, "container").(view.KeyValue).Grade(0), row.Grade(0, 3); got != want {
			t.Errorf("%s, %q: the page grades it %q and its row %q", tc.state, tc.said, got, want)
		}
	}
}

// What somebody wrote into a container, or it printed, is on no page of it. All of it but docker's
// word on a failed start is left out by the format already, and never reaches this program.
func TestNothingWrittenIntoAContainerIsOnItsPage(t *testing.T) {
	// Built here and not written out, so that no scanner takes the test for a leak.
	secret := func(where string) string { return "correct" + "-horse-" + where }
	answer := inspectAnswer(t, map[string]any{
		"Path":              secret("path"),
		"Args":              []string{secret("args")},
		"Config.Cmd":        []string{secret("cmd")},
		"Config.Entrypoint": []string{secret("entrypoint")},
		"Config.Env":        []string{"DB_PASSWORD=" + secret("env")},
		"Config.Labels": map[string]any{"note": secret("label"), "com.docker.compose.project": "shop",
			"com.docker.compose.service": "web " + secret("service"), "com.docker.compose.project.working_dir": secret("folder")},
		"Config.Healthcheck": map[string]any{"Test": []string{"CMD", secret("check")}},
		"State.Status":       "created",
		"State.Error":        `failed to create task: exec: "` + secret("error") + `": stat ` + secret("error") + `: no such file or directory`,
		"State.Health": map[string]any{"Status": "unhealthy", "FailingStreak": 5,
			"Log": []any{map[string]any{"ExitCode": 1, "Output": secret("health")}}},
		"HostConfig.Binds": []string{"/home/" + secret("bind") + ":/conf"},
		"Mounts": []any{
			map[string]any{"Type": "bind", "Source": "/home/" + secret("source"), "Destination": "/conf", "RW": false},
			map[string]any{"Type": "volume", "Name": "shop-data", "Source": "/var/lib/docker/" + secret("volume"), "Destination": "/data", "RW": true},
		},
	})
	said := asDocker(t, shownFormat, answer)
	if n := strings.Count(said, "correct-horse"); n != 3 || strings.Count(said, secret("error")) != 2 {
		t.Errorf("docker prints more than its word on the start and the label of the service: %s", said)
	}
	page, _ := shown(t, answer, sameImage, statsShown)
	drawn, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(drawn), "correct-horse") {
		t.Errorf("the page holds what somebody wrote into the container: %s", drawn)
	}
	rows := rowsOf(t, page, "container")
	if rows["why"] != "docker could not start it: its command is not in the image" || rows["compose project"] != "shop" {
		t.Errorf("rows = %v, want the kind of failure and the project compose named", rows)
	}
	if _, ok := rows["compose service"]; ok {
		t.Errorf("compose service = %q, which is free text and no name of compose's", rows["compose service"])
	}
	if len(page.Warnings) != 1 || !page.Warnings[0].Advisory || !strings.Contains(page.Warnings[0].Hint, "docker inspect") {
		t.Errorf("warnings = %+v, want where docker's own words can be read", page.Warnings)
	}
}

func TestAFailedStartIsSaidByItsKind(t *testing.T) {
	const runtime = "failed to create task for container: failed to create shim task: OCI runtime create failed: runc create failed: " +
		"unable to start container process: error during container init: "
	for _, tc := range []struct{ said, want string }{
		{"", ""},
		{runtime + `exec: "serve": executable file not found in $PATH`, "its command is not in the image"},
		{runtime + `exec: "/serve": stat /serve: no such file or directory`, "its command is not in the image"},
		{runtime + `exec: "/etc/passwd": permission denied`, "its command may not be run"},
		{runtime + `exec: "/serve": exec format error`, "its command is made for another kind of machine"},
		{runtime + `error mounting "/srv/conf" to rootfs at "/etc/hosts": not a directory`, "something it mounts could not be put in its place"},
		{"driver failed programming external connectivity on endpoint web (0123): Bind for 0.0.0.0:8080 failed: port is already allocated", "a port it publishes is taken"},
		{"ports are not available: listen tcp 0.0.0.0:80: bind: address already in use", "a port it publishes is taken"},
		{"failed to set up container networking: network shop not found", "a network it was attached to is gone"},
		{"unable to find user web: no matching entries in passwd file", "the user it runs as is not in the image"},
		{"failed to discover GPU vendor from CDI: no known GPU vendor found", "it gave a reason this page has no words for"},
		// A command is what somebody wrote, and holds whatever words it holds.
		{runtime + `exec: "say \"port is already allocated\"": executable file not found in $PATH`, "its command is not in the image"},
	} {
		if got := failureOf(tc.said); string(got) != tc.want {
			t.Errorf("failureOf(%q) = %q, want %q", tc.said, got, tc.want)
		}
	}
}

// What a container is made of and connected to, with its limits said where it has none: that is the
// one that takes all the host has.
func TestThePageOfAContainerSaysWhatItIsConnectedToAndLimitedTo(t *testing.T) {
	page, _ := shown(t, inspectAnswer(t, nil), sameImage, statsShown)
	want := map[string]string{"name": "web", "id": "0123456789ab", "restarts": "0", "restart policy": "none", "image": "shop/web:1",
		"image id": "aaaaaaaaaaaa", "published ports": "none", "network bridge": "172.17.0.2", "cpu limit": "none", "memory limit": "none"}
	rows := rowsOf(t, page, "container")
	for key, value := range want {
		if rows[key] != value {
			t.Errorf("%s = %q, want %q", key, rows[key], value)
		}
	}
	for _, key := range []string{"why", "image tag", "ended", "created", "compose project"} {
		if value, ok := rows[key]; ok {
			t.Errorf("%s = %q on the page of a container there is no such thing to say of", key, value)
		}
	}

	host := func(ip, port string) map[string]any { return map[string]any{"HostIp": ip, "HostPort": port} }
	for _, tc := range []struct {
		name    string
		changes map[string]any
		want    map[string]string
	}{
		{"limits", map[string]any{"HostConfig.NanoCpus": 1500000000, "HostConfig.Memory": 512 << 20},
			map[string]string{"cpu limit": "1.5 cpus", "memory limit": "512.0 MiB"}},
		{"a quota, and the kernel's period", map[string]any{"HostConfig.CpuQuota": 50000, "HostConfig.CpusetCpus": "0-1"},
			map[string]string{"cpu limit": "0.5 cpu, cpus 0-1 only"}},
		{"a quota of a period", map[string]any{"HostConfig.CpuQuota": 100000, "HostConfig.CpuPeriod": 50000},
			map[string]string{"cpu limit": "2 cpus"}},
		{"ports", map[string]any{"NetworkSettings.Ports": map[string]any{"9000/tcp": nil,
			"80/tcp": []any{host("0.0.0.0", "8080"), host("::", "8080")}, "443/tcp": []any{host("127.0.0.1", "49153")}},
			"HostConfig.PortBindings": map[string]any{"443/tcp": []any{host("127.0.0.1", "")}}},
			map[string]string{"published ports": "127.0.0.1:49153->443/tcp, 0.0.0.0:8080->80/tcp, [::]:8080->80/tcp"}},
		{"ports of one that is stopped", map[string]any{"State.Status": "exited", "HostConfig.PortBindings": map[string]any{
			"80/tcp": []any{host("", "8080")}, "443/tcp": []any{host("", "")}}},
			map[string]string{"published ports": "a free port->443/tcp, 8080->80/tcp (when it runs)", "network bridge": "172.17.0.2"}},
		{"networks", map[string]any{"NetworkSettings.Networks": map[string]any{
			"shop": map[string]any{"IPAddress": "10.0.0.2", "GlobalIPv6Address": "fd00::2"}, "idle": map[string]any{"IPAddress": "", "GlobalIPv6Address": ""}}},
			map[string]string{"network shop": "10.0.0.2, fd00::2", "network idle": "no address"}},
		{"the host's network", map[string]any{"NetworkSettings.Networks": map[string]any{"host": map[string]any{"IPAddress": ""}}},
			map[string]string{"network host": "the host's own"}},
		{"another's network", map[string]any{"HostConfig.NetworkMode": "container:fedcba9876543210", "NetworkSettings.Networks": map[string]any{}},
			map[string]string{"network": "that of container fedcba987654"}},
		{"no address once stopped", map[string]any{"State.Status": "exited", "NetworkSettings.Networks": map[string]any{"shop": map[string]any{"IPAddress": ""}}},
			map[string]string{"network shop": "no address while it does not run"}},
		{"restart policy", map[string]any{"HostConfig.RestartPolicy": map[string]any{"Name": "on-failure", "MaximumRetryCount": 3}},
			map[string]string{"restart policy": "on-failure, 3 times at most"}},
		{"removed when it ends", map[string]any{"HostConfig.AutoRemove": true}, map[string]string{"restart policy": "none: docker removes it once it ends"}},
		{"compose", map[string]any{"Config.Labels": map[string]any{"com.docker.compose.project": "shop", "com.docker.compose.service": "web"}},
			map[string]string{"compose project": "shop", "compose service": "web"}},
	} {
		page, _ := shown(t, inspectAnswer(t, tc.changes), sameImage, statsShown)
		rows := rowsOf(t, page, "container")
		for key, value := range tc.want {
			if rows[key] != value {
				t.Errorf("%s: %s = %q, want %q", tc.name, key, rows[key], value)
			}
		}
	}
}

// A tag is moved by a pull or a build, and the container goes on with the image it was made from.
func TestThePageOfAContainerSaysThatTheTagOfItsImageMoved(t *testing.T) {
	for _, tc := range []struct{ name, image, answers, want string }{
		{"still the image", "shop/web:1", sameImage, ""},
		{"moved", "shop/web:1", "echo sha256:bbbbbbbbbbbbbbbb", "moved: it names bbbbbbbbbbbb now, and this container still runs the image before"},
		{"gone", "shop/web:1", "echo 'Error response from daemon: No such image: shop/web:1' >&2; exit 1", "gone: no image here is called that any more"},
		{"a digest", "shop/web@sha256:aaaa", "echo sha256:bbbbbbbbbbbbbbbb", ""},
	} {
		page, calls := shown(t, inspectAnswer(t, map[string]any{"State.Status": "exited", "Config.Image": tc.image}), tc.answers, statsShown)
		if got := rowsOf(t, page, "container")["image tag"]; got != tc.want {
			t.Errorf("%s: image tag = %q, want %q", tc.name, got, tc.want)
		}
		if asked := strings.Contains(calls, "image inspect"); asked == strings.Contains(tc.image, "@") {
			t.Errorf("%s: the calls are %q", tc.name, calls)
		}
	}
	page, _ := shown(t, inspectAnswer(t, nil), "echo 'permission denied' >&2; exit 1", statsShown)
	if len(page.Items) != 2 || len(page.Warnings) != 1 || page.Warnings[0].Advisory || !strings.Contains(page.Warnings[0].Message, "permission denied") {
		t.Errorf("page = %+v, want it whole and a warning that the tag could not be read", page)
	}
}

func TestThePageOfARunningContainerSaysWhatItUses(t *testing.T) {
	page, calls := shown(t, inspectAnswer(t, map[string]any{"HostConfig.Memory": 64 << 20}), sameImage, statsShown)
	want := map[string]string{"cpu": "12.50% of one cpu", "memory": "48MiB of the 64MiB it is limited to (75.00%)",
		"network": "1.7kB received, 126B sent", "disk": "1.54MB read, 3kB written", "processes": "9, threads included"}
	if got := rowsOf(t, page, "usage"); !reflect.DeepEqual(got, want) {
		t.Errorf("usage = %v, want %v", got, want)
	}
	// By the id that was found, for lookUp's reason, and once: a stream has no end.
	if !strings.Contains(calls, "stats --no-stream ") || !strings.Contains(calls, " "+shownID+"\n") {
		t.Errorf("the calls are %q, want one reading of the container that was found", calls)
	}

	page, _ = shown(t, inspectAnswer(t, map[string]any{"NetworkSettings.Networks": map[string]any{"host": map[string]any{"IPAddress": ""}}}),
		sameImage, statsShown)
	got := rowsOf(t, page, "usage")
	if got["memory"] != "48MiB, with no limit but the 64MiB of the host" {
		t.Errorf("memory = %q of a container without a limit", got["memory"])
	}
	if _, ok := got["network"]; ok {
		t.Errorf("network = %q of a container on the host's network, which docker counts nothing of", got["network"])
	}

	for _, state := range []string{"exited", "created", "paused", "restarting", "dead"} {
		page, calls := shown(t, inspectAnswer(t, map[string]any{"State.Status": state}), sameImage, statsShown)
		if sectionOf(page, "usage") != nil || strings.Contains(calls, "stats") {
			t.Errorf("%s: what it uses was read, and it does not run", state)
		}
	}
}

// The page is worth having without the figures, and says that they are missing.
func TestThePageOfAContainerIsWholeWithoutWhatItUses(t *testing.T) {
	old := usageTimeout
	t.Cleanup(func() { usageTimeout = old })
	for _, tc := range []struct {
		name, answers, code string
		wait                time.Duration
	}{
		{"docker gave up", `echo '{"cpu":"--","memory":"-- / --","share":"--","network":"--","block":"--","pids":"--"}'`, "docker.container.usage.late", old},
		{"nothing printed", "true", "docker.container.usage.late", old},
		{"figures too late", "sleep 1; " + statsShown, "docker.container.usage.late", 50 * time.Millisecond},
		{"refused", "echo 'permission denied' >&2; exit 1", "docker.denied", old},
	} {
		usageTimeout = tc.wait
		page, _ := shown(t, inspectAnswer(t, nil), sameImage, tc.answers)
		if sectionOf(page, "container") == nil || sectionOf(page, "usage") != nil {
			t.Errorf("%s: page = %+v, want the container and no figures", tc.name, page.Items)
		}
		if len(page.Warnings) != 1 || page.Warnings[0].Code != tc.code || page.Warnings[0].Advisory ||
			!strings.Contains(page.Warnings[0].Message, "what the container uses could not be read") {
			t.Errorf("%s: warnings = %+v, want %s", tc.name, page.Warnings, tc.code)
		}
	}
}

// A volume is named and a folder of the host is not: that is a path of the machine, which
// docker.container.inspect shows behind a grant.
func TestThePageOfAContainerSaysWhatIsMountedWhere(t *testing.T) {
	page, _ := shown(t, inspectAnswer(t, map[string]any{
		"Mounts": []any{
			map[string]any{"Type": "volume", "Name": "shop-data", "Source": "/var/lib/docker/volumes/shop-data/_data", "Destination": "/data", "RW": true},
			map[string]any{"Type": "bind", "Source": "/home/me/conf", "Destination": "/conf", "RW": false},
		},
		"HostConfig.Tmpfs": map[string]any{"/run": "size=1m", "/cache": "ro,size=1m"},
	}), sameImage, statsShown)
	table, ok := sectionOf(page, "mounts").(view.Table)
	if !ok {
		t.Fatalf("page = %+v, want what it mounts", page)
	}
	want := [][]string{{"/conf", "bind", "", "ro"}, {"/data", "volume", "shop-data", "rw"}, {"/cache", "tmpfs", "", "ro"}, {"/run", "tmpfs", "", "rw"}}
	if !slices.EqualFunc(table.Rows, want, slices.Equal[[]string]) {
		t.Errorf("mounts = %v, want %v", table.Rows, want)
	}
	page, _ = shown(t, inspectAnswer(t, nil), sameImage, statsShown)
	if sectionOf(page, "mounts") != nil {
		t.Error("the page has an empty table for a container that mounts nothing")
	}
}

// An agent may call it as it calls the list, so it takes no grant, and says of a name docker does
// not hold which input is wrong.
func TestThePageOfAContainerIsAReadThatAsksNobody(t *testing.T) {
	c := capabilityNamed(t, "docker.container.show")
	if c.Safety != plugin.Read || c.NeedsGrant || c.Scope != "container" {
		t.Errorf("safety = %v, grant = %v, scope = %q, want a read of one container without a grant", c.Safety, c.NeedsGrant, c.Scope)
	}
	scriptedDocker(t, "echo 'Error response from daemon: No such container: web' >&2; exit 1\n")
	for name, code := range map[string]string{"web": "docker.notfound", "--host=tcp://elsewhere:2375": "docker.name.invalid"} {
		_, err := c.Run(t.Context(), capReq(t, c.ID, map[string]any{"container": name}))
		verr, ok := err.(*view.Error)
		if !ok || verr.Code != code || fmt.Sprint(verr.Input) != "container" {
			t.Errorf("%s: err = %v, want %s of the container input", name, err, code)
		}
	}
	// The id is on the command line of the calls that follow, where this one would be an option.
	scriptedDocker(t, "case \"$*\" in\n  inspect*) echo '"+asDocker(t, shownFormat, inspectAnswer(t, map[string]any{"Id": "--no-trunc"}))+"' ;;\nesac\n")
	if _, err := c.Run(t.Context(), capReq(t, c.ID, map[string]any{"container": "web"})); err == nil || err.(*view.Error).Code != "docker.name.invalid" {
		t.Errorf("err = %v of an id that is an option, want it refused", err)
	}
}
