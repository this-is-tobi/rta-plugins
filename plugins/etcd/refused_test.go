package main

import (
	"net"
	"strings"
	"testing"
)

// A port nothing listens on is answered with what a person asks next: which
// setting to change, and which port the product serves on. etcd named its ports
// and never the setting, and sent its reader to guess which one held the
// address.
func TestARefusedConnectionNamesTheSettingAndThePortTheClusterServesOn(t *testing.T) {
	_, dialErr := net.Dial("tcp", nothingListens)
	if dialErr == nil {
		t.Fatal("a port nothing listens on accepted a connection")
	}
	verr := classify(dialErr, req(t, "etcd.overview", map[string]any{"address": nothingListens}))
	if verr.Code != "etcd.conn.refused" {
		t.Fatalf("code = %q, want etcd.conn.refused", verr.Code)
	}
	for _, want := range []string{"is the cluster up, and is --address right?", "2379 for clients", "2380 for peers"} {
		if !strings.Contains(verr.Hint, want) {
			t.Errorf("hint %q does not say %q", verr.Hint, want)
		}
	}
}
