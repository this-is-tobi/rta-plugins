package main

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A server with ssl = off answers the request for TLS with a refusal of its own,
// and a mode that insists on TLS stops there. Said as that, with the setting
// that says TLS is not wanted: it was answered "could not connect", with the page
// of every setting for a hint, about a server that had just answered.
func TestAServerThatOffersNoTLSIsNamedAsThat(t *testing.T) {
	port, logins := fakePG(t, nil)
	for _, mode := range []string{"require", "verify-full"} {
		_, verr := connect(context.Background(), reqFor(t, "pg.status",
			map[string]any{"host": "127.0.0.1", "port": port, "sslmode": mode, "password": "not" + "-sent"}))
		if verr == nil || verr.Code != "pg.tls.unsupported" || !strings.Contains(verr.Message, "does not offer TLS") {
			t.Fatalf("%s: got %v, want pg.tls.unsupported", mode, verr)
		}
		if !strings.Contains(verr.Hint, "--sslmode disable") {
			t.Errorf("%s: hint = %q, want the mode that asks for no TLS", mode, verr.Hint)
		}
	}
	if in := logins(); len(in) != 0 {
		t.Errorf("a mode that insists on TLS logged in without it: %+v", in)
	}
}

// Through a forward the mode is the host's, and one given beside it opens no
// forward at all, so the way back to a plain connection is the setting that
// turned TLS on there.
func TestAServerThatOffersNoTLSBehindAForwardIsNotAnsweredWithTheMode(t *testing.T) {
	port, _ := fakePG(t, nil)
	_, verr := connect(context.Background(), reqFor(t, "pg.status", map[string]any{"host": "127.0.0.1", "port": port,
		"sslmode": "disable", "tls-server-name": "db.internal"}).WithProfile("prod", plugin.TunnelSSH))
	if verr == nil || verr.Code != "pg.tls.unsupported" {
		t.Fatalf("got %v, want pg.tls.unsupported", verr)
	}
	if strings.Contains(verr.Hint, "--sslmode") || !strings.Contains(verr.Hint, "--tls-server-name") {
		t.Errorf("hint = %q, want the setting that turned TLS on and not the mode the forward sets", verr.Hint)
	}
}
