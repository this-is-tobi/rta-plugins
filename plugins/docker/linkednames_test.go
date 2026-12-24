package main

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/sdktest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A container that another one was started with `--link` to is listed under every name it
// goes by, that of the link among them: "web/db,db". That was the cell of the list, and the name
// a row put in front of inspect, stop and rm, which refuse it for its slash.
func TestAContainerAnotherOneLinksToIsListedUnderItsOwnName(t *testing.T) {
	scriptedDocker(t, "case \"$*\" in\n"+
		"  *inspect*) echo '[{\"Id\":\"abcdef123456\",\"Name\":\"/db\"}]' ;;\n"+
		"  *ps*) echo '{\"ID\":\"abcdef123456\",\"Names\":\"web/db,db\",\"Image\":\"postgres\",\"State\":\"running\",\"Status\":\"Up 2 hours\"}'\n"+
		"        echo '{\"ID\":\"123456abcdef\",\"Names\":\"queue\",\"Image\":\"redis\",\"State\":\"running\",\"Status\":\"Up 2 hours\"}' ;;\n"+
		"esac\n")
	v, err := sdktest.Run(context.Background(), Plugin(), "docker.container.list", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 2 || rows[0][0] != "db" || rows[1][0] != "queue" {
		t.Fatalf("the list names %v, want db and then queue", rows)
	}

	v, err = sdktest.Run(context.Background(), Plugin(), "docker.container.stop", map[string]any{"container": rows[0][0]}, true)
	if err != nil {
		t.Fatal(err)
	}
	if said := v.(view.Text).Body; !strings.HasPrefix(said, "would stop db (postgres)") {
		t.Errorf("the dry run of the stop of that row says %q", said)
	}

	// The name the link gave it still finds it, as docker finds it by that one.
	if _, ok := findContainer([]containerRow{{Names: "web/db,db"}}, "web/db"); !ok {
		t.Error("the container is not found by the name the link gave it")
	}
	if got := (containerRow{Names: "web/db"}).name(); got != "web/db" {
		t.Errorf("a container with no name but a link's is named %q", got)
	}
}
