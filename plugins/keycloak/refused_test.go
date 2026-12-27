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
// setting to change, and which ports the product serves on. The hint named the
// setting and left its reader to know that Keycloak listens on 8080 and 8443.
func TestARefusedConnectionNamesTheSettingAndThePortsKeycloakServesOn(t *testing.T) {
	_, dialErr := net.Dial("tcp", nothingListens)
	if dialErr == nil {
		t.Fatal("a port nothing listens on accepted a connection")
	}
	base := "http://" + nothingListens
	s := &session{req: req(t, "keycloak.overview", map[string]any{"url": base}), base: base}
	verr := s.classifyTransport(dialErr)
	if verr.Code != "keycloak.conn.refused" ||
		!strings.Contains(verr.Hint, "is the server up, and is --url right? Keycloak listens on 8080 for HTTP and 8443 for HTTPS") {
		t.Errorf("%s %q, want keycloak.conn.refused naming the setting and the ports", verr.Code, verr.Hint)
	}
}
