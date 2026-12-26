package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// inspectedPage is the first section of the page of one container, from what docker inspect
// says of it.
func inspectedPage(t *testing.T, inspect string) view.KeyValue {
	t.Helper()
	scriptedDocker(t, "case \"$*\" in\n  *inspect*) echo '"+inspect+"' ;;\nesac\n")
	v, err := runInspect(t.Context(), capReq(t, "docker.container.inspect", map[string]any{"container": "failed"}))
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Sections).Items[0].View.(view.KeyValue)
}

// The state and the health of a container are graded. What somebody called it, the image it
// was made from and the command it runs are not: a worker started with "failed --requeue" was
// a red line on the page of a container that is well.
func TestThePageOfAContainerGradesItsStateAndNotTheWordsInIt(t *testing.T) {
	page := inspectedPage(t, `[{"Name":"/failed","Id":"0123456789abcdef","Config":{"Image":"error","Cmd":["failed","--requeue"]},`+
		`"State":{"Status":"running","Running":true,"Health":{"Status":"unhealthy"}}}]`)
	graded := map[string]view.Grade{}
	for i, p := range page.Pairs {
		graded[p.Key] = page.Grade(i)
	}
	for _, key := range []string{"name", "image", "command"} {
		if graded[key] != view.GradePlain {
			t.Errorf("%s is graded %q, want no grade", key, graded[key])
		}
	}
	for key, want := range map[string]view.Grade{"state": view.GradeRunning, "health": view.GradeFail} {
		if graded[key] != want {
			t.Errorf("%s is graded %q, want %q", key, graded[key], want)
		}
	}
	well := inspectedPage(t, `[{"Name":"/web","Id":"0123456789abcdef","State":{"Status":"running","Running":true}}]`)
	if got := well.Grade(3); well.Pairs[3].Key != "state" || got != view.GradeOK {
		t.Errorf("the state of a container that is well is graded %q, want %q", got, view.GradeOK)
	}
}

// A container on several networks is read again and again, and its networks moved about the
// page at each reading.
func TestTheNetworksOfAContainerKeepTheirOrder(t *testing.T) {
	const inspect = `[{"Name":"/web","Id":"0123456789abcdef","State":{"Status":"running","Running":true},"NetworkSettings":{"Networks":{` +
		`"shop":{"IPAddress":"10.0.0.4"},"admin":{"IPAddress":"10.0.0.1"},"metrics":{"IPAddress":"10.0.0.3"},"cache":{"IPAddress":"10.0.0.2"},` +
		`"idle":{"IPAddress":""}}}}]`
	want := []string{"network admin 10.0.0.1", "network cache 10.0.0.2", "network metrics 10.0.0.3", "network shop 10.0.0.4"}
	for range 5 {
		var got []string
		for _, p := range inspectedPage(t, inspect).Pairs {
			if strings.HasPrefix(p.Key, "network ") {
				got = append(got, p.Key+" "+p.Value)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("networks = %q, want %q", got, want)
		}
	}
}
