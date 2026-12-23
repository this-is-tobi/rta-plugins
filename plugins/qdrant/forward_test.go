package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/url"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// An instance behind a kube: or ssh: forward is dialled at the forward's end,
// 127.0.0.1, and its certificate is for the name it answers as, which it
// rarely is. These run the real client against a server with a certificate
// for svc.example.internal alone, as a cluster service's is, dialled at
// 127.0.0.1 the way a forward's end is.

// instanceBehindAForward serves an empty collection list over TLS on
// 127.0.0.1 with a certificate for svc.example.internal, issued by a CA whose
// file it returns beside the url: the one the host fills when the profile's
// connection says tunnel-tls: true.
func instanceBehindAForward(t *testing.T) (at, caFile string) {
	t.Helper()
	ca := newAuthority(t)
	return serveTLS(t, ca.issue(t, soon(), "svc.example.internal"), noCollections).URL, ca.file
}

// Through a forward, a certificate for the instance's own name is refused as
// one checked for the forward's end, with the name it is for and the setting
// that checks that name instead; given the name, the call is answered; given
// another, the certificate is refused for it. Reached directly, the host in
// the url is what the reader chose, and the refusal names the certificate's own.
func TestThroughAForwardTheCertificateIsCheckedForTheNameGiven(t *testing.T) {
	at, ca := instanceBehindAForward(t)
	through := func(values map[string]any, tunnel plugin.Tunnel) plugin.Request {
		values["url"], values["ca-file"] = at, ca
		return req(t, "qdrant.collection.list", values).WithProfile("lab", tunnel)
	}

	_, verr := collectionTable(context.Background(), through(map[string]any{}, plugin.TunnelKube))
	if verr == nil || verr.Code != "qdrant.tls.forward" {
		t.Fatalf("through a forward with no name: %+v, want qdrant.tls.forward", verr)
	}
	for _, want := range []string{"profile lab (through its kube: forward)", "svc.example.internal", "127.0.0.1"} {
		if !strings.Contains(verr.Message, want) {
			t.Errorf("message %q does not name %q", verr.Message, want)
		}
	}
	if !strings.Contains(verr.Hint, "--tls-server-name") {
		t.Errorf("hint %q does not name the setting", verr.Hint)
	}

	if _, verr := collectionTable(context.Background(),
		through(map[string]any{"tls-server-name": "svc.example.internal"}, plugin.TunnelKube)); verr != nil {
		t.Fatalf("the name the certificate is for was refused: %s: %s", verr.Code, verr.Message)
	}

	_, verr = collectionTable(context.Background(),
		through(map[string]any{"tls-server-name": "other.example.internal"}, plugin.TunnelKube))
	if verr == nil || verr.Code != "qdrant.tls.name" || !strings.Contains(verr.Hint, "the name in --tls-server-name") {
		t.Errorf("a name the certificate is not for: %+v, want qdrant.tls.name naming the setting", verr)
	}

	_, verr = collectionTable(context.Background(), through(map[string]any{}, plugin.TunnelNone))
	if verr == nil || verr.Code != "qdrant.tls.name" || !strings.Contains(verr.Message, "svc.example.internal, not for 127.0.0.1") {
		t.Errorf("reached directly: %+v, want qdrant.tls.name saying what the certificate is for", verr)
	}
}

// The refusal names the setting as its reader changes it: an agent is told
// it is the operator's, never an argument it could pass.
func TestAForwardRefusalNamesTheSettingForItsSurface(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "https://127.0.0.1:54321/", Err: &tls.CertificateVerificationError{
		Err: x509.HostnameError{Certificate: &x509.Certificate{DNSNames: []string{"a", "b", "c", "d"}}, Host: "127.0.0.1"}}}
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "--tls-server-name",
		plugin.SurfaceTUI: "the tls-server-name box",
		plugin.SurfaceMCP: "the operator's `tls-server-name` setting",
	} {
		r := req(t, "qdrant.overview", nil).WithProfile("lab", plugin.TunnelSSH).WithSurface(sf)
		verr := classify(err, r)
		if verr.Code != "qdrant.tls.forward" || !strings.Contains(verr.Hint, want) {
			t.Errorf("%s: %s %q, want %q in the hint", sf, verr.Code, verr.Hint, want)
		}
		if !strings.Contains(verr.Message, "(through its ssh: forward) is for a, b, c and 1 more") {
			t.Errorf("%s: %q does not list the certificate's names", sf, verr.Message)
		}
	}
}

// A dump's restore line connects as the dump did, the name the certificate
// was checked for included.
func TestTheRestoreLineCarriesTheServerName(t *testing.T) {
	got := restoreCommand(req(t, "qdrant.dump", map[string]any{"url": "https://10.0.0.9:6333",
		"tls-server-name": "svc.example.internal"}), "docs", "/backups/docs.snapshot")
	if !strings.Contains(got, "--tls-server-name svc.example.internal") {
		t.Errorf("restore = %q, want the server name on it", got)
	}
}
