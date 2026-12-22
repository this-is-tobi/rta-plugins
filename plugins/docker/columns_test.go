package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, the ones a program keys the row on, and the ones a line too short gives
// up, first to go first.
type hints struct{ title, ids, spare string }

func hintsOf(tbl view.Table) hints {
	var ids, spare []string
	for _, c := range tbl.Columns {
		if c.Role == view.RoleID {
			ids = append(ids, c.Name)
		}
	}
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	return hints{tbl.Columns[tbl.TitleColumn()].Name, strings.Join(ids, ", "), strings.Join(spare, ", ")}
}

// A line too short for the listing gives up the ports, then the image, then the
// id, and never what says a container is down: its state, its health and the
// status that holds the exit code. The id outlasts the image because it is what
// the next command takes where the name is long enough to be cut. An image left
// behind by a newer one has no name but its id, so the id outlasts when the
// image was made.
func TestAContainerKeepsItsNameAndHowItIs(t *testing.T) {
	if got, want := hintsOf(containerTable(nil)), (hints{"name", "id", "ports, image, id"}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got, want := hintsOf(imageTable(nil)), (hints{"image", "id", "created"}); got != want {
		t.Errorf("images: got %+v, want %+v", got, want)
	}
}

// Several mounts are of one type, and what a container calls a mount is where
// it finds it.
func TestAMountIsNamedByWhereTheContainerFindsIt(t *testing.T) {
	scriptedDocker(t, `echo '[{"Name":"/web","Mounts":[{"Type":"bind","Source":"/srv/etc","Destination":"/etc/app"}]}]'`+"\n")
	v, err := runInspect(t.Context(), capReq(t, "docker.container.inspect", map[string]any{"container": "web"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.(view.Sections).Items {
		if s.ID == "mounts" {
			if got, want := hintsOf(s.View.(view.Table)), (hints{title: "destination"}); got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
			return
		}
	}
	t.Error("the page has no mounts")
}
