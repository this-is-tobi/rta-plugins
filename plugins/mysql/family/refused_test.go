package family

import (
	"net"
	"strings"
	"testing"
)

// A port nothing listens on is answered with what a person asks next: which
// settings to change, and which port the product serves on. The hint named the
// settings and left its reader to know the port.
func TestARefusedConnectionNamesTheSettingsAndThePortTheServerServesOn(t *testing.T) {
	// Port 1, which the kernel hands to nobody, and not the port of a listener closed a
	// moment ago, which it may give to the next server that asks.
	_, dialErr := net.Dial("tcp", "127.0.0.1:1")
	if dialErr == nil {
		t.Fatal("a port nothing listens on accepted a connection")
	}
	verr := classify(dialErr, req(t, "mysql.overview", map[string]any{}))
	if verr.Code != "mysql.conn.refused" ||
		!strings.Contains(verr.Hint, "is the server up, and are --host and --port right? MySQL listens on 3306") {
		t.Errorf("%s %q, want mysql.conn.refused naming the settings and the port", verr.Code, verr.Hint)
	}
}
