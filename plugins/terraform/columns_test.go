package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, and the ones a line too short gives up, first to go first.
type hints struct{ title, spare string }

func hintsOf(tbl view.Table) hints {
	var spare []string
	for _, i := range tbl.DropOrder() {
		spare = append(spare, tbl.Columns[i].Name)
	}
	return hints{title: tbl.Columns[tbl.TitleColumn()].Name, spare: strings.Join(spare, ", ")}
}

// An output is read for its value, and a resource's address already spells its
// type and its module: neither is cut for what repeats or only describes it.
func TestAValueAndAnAddressKeepTheirRoom(t *testing.T) {
	fakeTerraform(t)
	for id, want := range map[string]hints{
		"terraform.output.list": {title: "Name", spare: "Type"},
		"terraform.state.list":  {title: "Address", spare: "Module, Type"},
	} {
		v, err := run(t, id, map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if got := hintsOf(v.(view.Table)); got != want {
			t.Errorf("%s: got %+v, want %+v", id, got, want)
		}
	}
}
