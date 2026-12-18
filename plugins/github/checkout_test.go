package main

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The checkout fills repo on a read only: a write, and log.get with it, is
// checked against a grant naming the repository, which a call has to say. A
// write declared without its Scope would take the clone's repository unasked.
func TestTheCheckoutNeverFillsAWritesRepository(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		for _, f := range c.Inputs {
			if fills := plugin.CheckoutFills(c, f); f.Name == "repo" && fills != (c.Safety == plugin.Read) {
				t.Errorf("%s (%s): the checkout fills its repo: %v", c.ID, c.Safety, fills)
			}
		}
	}
}
