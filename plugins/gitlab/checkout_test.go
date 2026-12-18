package main

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The checkout fills project on a read only: a write, and log.get with it, is
// checked against a grant naming the project, which a call has to say. A
// write declared without its Scope would take the clone's project unasked.
func TestTheCheckoutNeverFillsAWritesProject(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		for _, f := range c.Inputs {
			if fills := plugin.CheckoutFills(c, f); f.Name == "project" && fills != (c.Safety == plugin.Read) {
				t.Errorf("%s (%s): the checkout fills its project: %v", c.ID, c.Safety, fills)
			}
		}
	}
}
