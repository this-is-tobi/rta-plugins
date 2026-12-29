package main

import (
	"slices"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// The answers here are held to the docker command's own: each of these was
// another one, or left something out, when both were asked the same question.

// listedImages is the image list where docker answers plain for `image ls` and
// dangling for the same with `--filter dangling=true`.
func listedImages(t *testing.T, plain, dangling string) []imageRow {
	t.Helper()
	scriptedDocker(t, "case \" $* \" in\n  *\" --filter dangling=true \"*) echo '"+dangling+"' ;;\n  *\" image ls \"*) echo '"+plain+"' ;;\nesac\n")
	c, verr := connectionOf(capReq(t, "docker.image.list", nil))
	if verr != nil {
		t.Fatal(verr)
	}
	rows, verr := fetchImages(t.Context(), c)
	if verr != nil {
		t.Fatal(verr)
	}
	return rows
}

func namesOf(rows []imageRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.name()
	}
	return out
}

const (
	taggedTwice = `{"ID":"sha256:aaaa","Repository":"alpine","Tag":"3","Size":"26.6MB"}
{"ID":"sha256:aaaa","Repository":"alpine","Tag":"latest","Size":"26.6MB"}`
	// pulledByDigest is an image pulled by its digest, which has no tag and is no
	// leftover: docker does not count it as dangling, nor prune it as one.
	pulledByDigest = `{"ID":"sha256:bbbb","Repository":"kindest/node","Tag":"<none>","Size":"1.3GB"}`
	leftover       = `{"ID":"sha256:cccc","Repository":"<none>","Tag":"<none>","Size":"300MB"}`
)

// Since v29 a plain `docker image ls` leaves the dangling images out, so none was
// listed, and the ones pulled by digest were called dangling in their place.
func TestTheDanglingImagesAreTheOnesDockerSaysAre(t *testing.T) {
	want := []string{"kindest/node:<none>", "<dangling>", "alpine:3", "alpine:latest"}
	for name, plain := range map[string]string{
		"left out of the plain list": taggedTwice + "\n" + pulledByDigest,
		"in the plain list too":      taggedTwice + "\n" + leftover + "\n" + pulledByDigest,
	} {
		rows := listedImages(t, plain, leftover)
		if got := namesOf(rows); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
		// An image under two tags is one image, as it is to `docker info` and to
		// `docker system df`.
		if got := imagesRow(rows, nil); got != "3, 1 dangling" {
			t.Errorf("%s: the images are %q, want %q", name, got, "3, 1 dangling")
		}
	}
	if got := namesOf(listedImages(t, taggedTwice, "")); !slices.Equal(got, []string{"alpine:3", "alpine:latest"}) {
		t.Errorf("with nothing dangling: %q", got)
	}
}

// Before v29 an image whose tag moved on to a newer one keeps its repository in the
// list, and is dangling to docker all the same.
func TestAnImageThatLostItsTagIsDangling(t *testing.T) {
	const old = `{"ID":"sha256:dddd","Repository":"alpine","Tag":"<none>","Size":"8MB"}`
	rows := listedImages(t, taggedTwice+"\n"+old, old)
	if got := namesOf(rows); !slices.Equal(got, []string{"alpine:3", "alpine:latest", "<dangling>"}) {
		t.Errorf("listed as %q", got)
	}
}

// inspectedRows is the rows of the page of one container, by their key.
func inspectedRows(t *testing.T, inspect string) map[string]string {
	t.Helper()
	return rowsByKey(inspectedPage(t, inspect).Pairs)
}

// The daemon answers 0 for the exit code of a container that never ran and dates its
// end in the year 1, and the page said that it had exited with 0. One that could not be
// started has a code and no end, and one the daemon is about to start again has both.
func TestTheExitCodeIsOfARunThatEnded(t *testing.T) {
	const never = "0001-01-01T00:00:00Z"
	for name, tc := range map[string]struct {
		state, want string
	}{
		"created": {`"Status":"created","Running":false,"ExitCode":0,"FinishedAt":"` + never + `"`, ""},
		"not startable": {
			`"Status":"created","Running":false,"ExitCode":127,"FinishedAt":"` + never + `"`, "127"},
		"finished": {
			`"Status":"exited","Running":false,"ExitCode":0,"FinishedAt":"2026-12-29T20:40:39.32562238Z"`, "0"},
		"in a crash loop": {
			`"Status":"restarting","Running":true,"Restarting":true,"ExitCode":5,"FinishedAt":"2026-12-29T20:40:52.919182928Z"`, "5"},
		"running after a crash": {
			`"Status":"running","Running":true,"ExitCode":0,"FinishedAt":"2026-12-29T20:40:52.919182928Z"`, ""},
	} {
		got, there := inspectedRows(t, `[{"Name":"/web","Id":"0123456789abcdef","State":{`+tc.state+`}}]`)["exit code"]
		if got != tc.want || there != (tc.want != "") {
			t.Errorf("%s: the exit code is %q, want %q", name, got, tc.want)
		}
	}
}

// Written with spaces alone, `sh -c 'echo a; sleep 1'` read as a shell that runs echo and
// a sleep beside it. `docker ps` quotes the argument that holds the space.
func TestACommandKeepsItsArgumentsApart(t *testing.T) {
	got := inspectedRows(t, `[{"Name":"/web","Id":"0123456789abcdef","Config":{"Cmd":["sh","-c","echo a; sleep 1",""]}}]`)["command"]
	if want := "sh -c 'echo a; sleep 1' ''"; got != want {
		t.Errorf("command = %q, want %q", got, want)
	}
}

// A container on a network with IPv6 alone had no network on its page.
func TestAnAddressOfIPv6IsAnAddress(t *testing.T) {
	page := inspectedPage(t, `[{"Name":"/web","Id":"0123456789abcdef","State":{"Status":"running","Running":true},"NetworkSettings":{"Networks":{`+
		`"both":{"IPAddress":"172.20.0.2","GlobalIPv6Address":"fd14:84c0:e883:1::2"},"six":{"IPAddress":"","GlobalIPv6Address":"fd14:84c0:e883::2"}}}}]`)
	var got []view.Pair
	for _, p := range page.Pairs {
		if p.Key == "network both" || p.Key == "network six" {
			got = append(got, view.Pair{Key: p.Key, Value: p.Value})
		}
	}
	want := []view.Pair{
		{Key: "network both", Value: "172.20.0.2, fd14:84c0:e883:1::2"},
		{Key: "network six", Value: "fd14:84c0:e883::2"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("networks = %v, want %v", got, want)
	}
}
