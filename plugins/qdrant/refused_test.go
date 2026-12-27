package main

import (
	"net"
	"strings"
	"testing"
)

// nothingListens is the address of no server: port 1, which the kernel hands to nobody. The port
// of a listener closed a moment ago is one it may give to the next server that asks.
const nothingListens = "127.0.0.1:1"

// A port nothing listens on is answered with what a person asks next: which
// setting to change, and which ports the product serves on. Qdrant named its
// ports and never the setting, and sent its reader to guess which one held the
// address.
func TestARefusedConnectionNamesTheSettingAndThePortsQdrantServesOn(t *testing.T) {
	_, dialErr := net.Dial("tcp", nothingListens)
	if dialErr == nil {
		t.Fatal("a port nothing listens on accepted a connection")
	}
	verr := classify(dialErr, req(t, "qdrant.overview", map[string]any{"url": "http://" + nothingListens}))
	if verr.Code != "qdrant.conn.refused" {
		t.Fatalf("code = %q, want qdrant.conn.refused", verr.Code)
	}
	for _, want := range []string{"is the server up, and is --url right?", "listens on 6333", "6334 is its gRPC port"} {
		if !strings.Contains(verr.Hint, want) {
			t.Errorf("hint %q does not say %q", verr.Hint, want)
		}
	}
}
