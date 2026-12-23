package main

import (
	"context"
	"errors"
	stdnet "net"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// secretValue is a password made at run time, so that none is written here.
func secretValue() string { return "pw-" + strconv.FormatInt(time.Now().UnixNano(), 36) }

// counted is a port that counts what dials it and says nothing.
func counted(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	ln, err := stdnet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var calls atomic.Int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			calls.Add(1)
			_ = conn.Close()
		}
	}()
	return ln.Addr().String(), &calls
}

// A cluster's redirect names a node the operator did not name, and nothing
// dials it: the password goes to the address the settings lead to alone.
func TestARedirectedKeyIsNotFollowedToTheNodeNamed(t *testing.T) {
	node, calls := counted(t)
	password := secretValue()
	for _, redirect := range []string{"MOVED", "ASK"} {
		srv := newFakeServer(t, map[string]string{
			"AUTH " + password: "+OK\r\n",
			"TYPE k":           "-" + redirect + " 3999 " + node + "\r\n",
			"TTL k":            "-" + redirect + " 3999 " + node + "\r\n",
		})
		_, err := run(t, "redis.key.get", srv, map[string]any{"key": "k", "password": password})
		if ve := view.AsError(err, "x"); ve.Code != "redis.cluster.redirect" {
			t.Fatalf("%s: %s, want redis.cluster.redirect", redirect, ve.Code)
		}
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("the node a redirect named was dialled %d times", n)
	}
}

// Every setting that means something only over TLS turns it on by itself, and
// half of a client pair is refused before anything is dialled, so no password
// goes out in the clear beside it.
func TestNoTLSSettingLeavesTheCallInTheClear(t *testing.T) {
	ca := newTestCA(t)
	cert, key := pairFiles(t, ca)
	caFile := writeFile(t, "ca.pem", ca.pem)
	for name, values := range map[string]map[string]any{
		"the switch":    {"tls": true},
		"a CA":          {"ca-file": caFile},
		"a server name": {"tls-server-name": "cache.internal"},
		"a client pair": {"cert-file": cert, "key-file": key},
	} {
		plan, verr := service.TLS(req(t, "redis.overview", values))
		if verr != nil || plan.Config == nil {
			t.Errorf("%s: no TLS (%v)", name, verr)
		}
	}
	address, calls := counted(t)
	for name, values := range map[string]map[string]any{
		"a certificate alone": {"cert-file": cert},
		"a key alone":         {"key-file": key},
	} {
		values["address"], values["password"] = address, secretValue()
		if _, verr := connect(context.Background(), req(t, "redis.overview", values)); verr == nil {
			t.Errorf("%s: connected", name)
		}
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("half a client pair was dialled %d times", n)
	}
}

// An address is written by hand, and a credential typed into it is said by
// no refusal.
func TestACredentialTypedIntoTheAddressIsNotRepeated(t *testing.T) {
	password := secretValue()
	for _, address := range []string{
		"user:" + password + "@127.0.0.1:6379",
		"redis://:" + password + "@cache.internal:6379",
		"cache.internal?password=" + password,
	} {
		_, verr := connect(context.Background(), req(t, "redis.overview", map[string]any{"address": address}))
		if verr == nil || verr.Code != "redis.address.invalid" || verr.Input != "address" {
			t.Fatalf("%v, want redis.address.invalid naming address", verr)
		}
		if said := verr.Message + "\n" + verr.Hint; strings.Contains(said, password) {
			t.Errorf("the refusal repeats the password: %q", said)
		}
	}
}

// The forms an address has always taken still reach the server they reached,
// and the port given to one that names none is in what a failure says.
func TestTheFormsOfAnAddressStillReachTheSameServer(t *testing.T) {
	srv := newFakeServer(t, nil)
	_, port, err := stdnet.SplitHostPort(srv.addr())
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{srv.addr(), ":" + port, "  " + srv.addr() + " ", "localhost:" + port} {
		c, verr := connect(context.Background(), req(t, "redis.overview", map[string]any{"address": address}))
		if verr != nil {
			t.Errorf("%q: %s: %s", address, verr.Code, verr.Message)
			continue
		}
		c.Close()
	}
	for written, dialled := range map[string]string{
		"": "localhost:6379", "::1": "[::1]:6379", "[::1]": "[::1]:6379", "cache.internal": "cache.internal:6379",
	} {
		target, verr := service.Target(withHost(req(t, "redis.overview", map[string]any{"address": written})))
		if verr != nil || target.Host != dialled {
			t.Errorf("%q: dials %v (%v), want %s", written, target, verr, dialled)
		}
	}
	got := classify(errors.New("dial tcp: connect: connection refused"), "cache.internal:6379",
		req(t, "redis.overview", map[string]any{"address": "cache.internal"}))
	if !strings.Contains(got.Message, "cache.internal:6379") {
		t.Errorf("message = %q, want the port dialled", got.Message)
	}
}

// A certificate nothing vouches for is handed to the host, which is how the
// operator trusts it on first use; a server that does not answer keeps
// Redis's own reason for it.
func TestAnUntrustedServerIsOfferedForTrustAndASilentOneKeepsItsHint(t *testing.T) {
	addr := tlsServer(t, newTestCA(t).serverCert(t, "127.0.0.1"))
	_, verr := connect(context.Background(), req(t, "redis.overview", map[string]any{"address": addr, "tls": true}))
	if verr == nil || verr.Code != "redis.tls.untrusted" || len(verr.Presented) == 0 {
		t.Fatalf("%v, want redis.tls.untrusted with the chain presented", verr)
	}
	late := classify(&stdnet.OpError{Op: "dial", Net: "tcp", Err: syscall.ETIMEDOUT}, "cache.internal:6379",
		req(t, "redis.overview", nil).WithSurface(plugin.SurfaceCLI))
	if late.Code != "redis.timeout" || !strings.Contains(late.Hint, "blocked on a long command") {
		t.Errorf("%s %q, want redis.timeout naming a long command", late.Code, late.Hint)
	}
}
