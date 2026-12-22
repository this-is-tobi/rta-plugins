package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// isKeystone reports whether u is on the server url names: its scheme, its
// host and its port. A cloud that serves everything behind one address has its
// services there too, and they are that server, checked as the operator said.
func (s *session) isKeystone(u *url.URL) bool { return origin(u) == origin(s.base) }

func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return u.Scheme + "://" + strings.ToLower(net.JoinHostPort(u.Hostname(), port))
}

// catalogClient is what a service at an address of its own is asked with.
//
// Not service's client, whose TLS settings are the ones for the server url
// names: held to the name in tls-server-name, or to a certificate the operator
// trusted for Keystone, whoever answers at a service's address with either
// would be sent the token. ca-file is the one setting read for both, as a
// private cloud's one CA has issued every certificate it serves.
func catalogClient(req plugin.Request) (*http.Client, *view.Error) {
	roots, verr := plugin.CAPool(req, service.Namespace, "ca-file")
	if verr != nil {
		return nil, verr
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = http.ProxyFromEnvironment
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	return &http.Client{Transport: t, CheckRedirect: service.Redirects.CheckRedirect}, nil
}

// unanswered words a call that ended before the service at u answered it.
//
// Not service's to word: that is Keystone's address and Keystone's setting in
// every sentence, for another server's failure, and it hands the host the
// certificate an untrusted server presented, to be trusted as the one url
// names, which through a kube: forward is done without asking anybody.
func (s *session) unanswered(u *url.URL, err error) *view.Error {
	sf, at := s.req.Surface(), s.reached(u)
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	if unreadRedirect(err) {
		return view.Errorf("openstack.redirect.refused", "%s answered with a redirect to an address that does not parse", at).
			WithHint("the service, or a proxy in front of it, sends that address, and it is theirs to fix; " + s.listed())
	}
	if unreadHeader(err) {
		return view.Errorf("openstack.response.malformed", "%s answered with a header that does not parse", at).
			WithHint("the service, or a proxy in front of it, sends that header, and it is theirs to fix; " + s.listed())
	}
	var redirect *plugin.RedirectRefusal
	if errors.As(err, &redirect) {
		if redirect.Reason == plugin.RedirectLoop {
			return view.Errorf("openstack.redirect.refused", "%s redirected this call more than five times", at).
				WithHint("the service, or a proxy in front of it, redirects in a loop, and that is theirs to fix; " + s.listed())
		}
		return view.Errorf("openstack.redirect.refused", "%v", redirect).
			WithHint("the token goes to the addresses the catalog names and no further, and a write is sent once: " + s.listed())
	}
	unread := view.Errorf("openstack.conn.failed", "could not reach %s: %v", at, err).WithHint(s.listed())
	var netErr net.Error
	var dnsErr *net.DNSError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return s.late(at)
	case errors.As(err, &dnsErr):
		return view.Errorf("openstack.host.unknown", "no address for %q", dnsErr.Name).
			WithHint(sf.DNSHint(dnsErr.Name) + "; " + s.listed())
	// Whatever failed at the proxy says nothing of the service, its
	// certificate included, and Go's own words name the proxy's address.
	case plugin.AtProxy(err):
		variable := "HTTPS_PROXY"
		if u.Scheme == "http" {
			variable = "HTTP_PROXY"
		}
		return unread.WithHint("the proxy " + variable + " names did not take the call, and NO_PROXY naming " + u.Hostname() +
			" reaches the service without it; " + s.listed())
	case plugin.CertUntrusted(err):
		if strings.TrimSpace(s.req.String("ca-file")) != "" {
			return view.Errorf("openstack.tls.untrusted", "%s presented a certificate the CA in %s does not vouch for", at,
				sf.SettingName("ca-file")).
				WithHint("that file is read for every service of the cloud, and holds each CA that issued one's certificate; " +
					s.listed())
		}
		return view.Errorf("openstack.tls.untrusted", "%s presented a certificate nothing here trusts", at).
			WithHint("a cloud behind an internal CA wants that CA rather than verification turned off: " + sf.CAHint("ca-file") +
				"; " + s.listed())
	}
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		return view.Errorf("openstack.tls.name", "the certificate behind %s is for %s, not for %s", at,
			plugin.CertNames(hostErr.Certificate), hostErr.Host).
			WithHint(sf.SettingName("tls-server-name") + " is the name of Keystone's certificate alone; " + s.listed())
	}
	var verifyErr *tls.CertificateVerificationError
	if errors.As(err, &verifyErr) {
		hint := plugin.CertPolicyHint(err)
		if hint == "" {
			hint = "a certificate is checked for its dates and the use it was issued for, as well as for who issued it"
			// Go says one thing of an expired certificate and of an expired CA.
			if strings.TrimSpace(s.req.String("ca-file")) != "" {
				hint += ": the CA in " + sf.SettingName("ca-file") + " is exported again when that copy is what expired"
			}
		}
		return view.Errorf("openstack.tls.rejected", "%s presented a certificate that does not verify: %v", at, verifyErr.Err).
			WithHint(hint + "; " + s.listed())
	}
	switch {
	case plugin.DialUnroutable(err):
		return view.Errorf("openstack.conn.unreachable", "%s cannot be reached from this machine: %v", at, err).
			WithHint("no route leads there from here, as when a VPN the cloud sits behind is down; " + s.listed())
	case plugin.DialRefused(err):
		return view.Errorf("openstack.conn.refused", "nothing is listening on %s", at).WithHint(s.listed())
	case errors.As(err, &netErr) && netErr.Timeout():
		return s.late(at)
	}
	return unread
}

// unreadRedirect reports whether err is Go's for a redirect to an address it
// could not parse. It has no type, and quotes the address whole, with the
// credential or the signature it holds.
func unreadRedirect(err error) bool {
	return strings.Contains(err.Error(), "failed to parse Location header")
}

// unreadHeader reports whether err is Go's for an answer with a header that
// does not parse, which it quotes whole: a Location with a control character in
// it is one, refused before it is read as an address (unreadRedirect).
func unreadHeader(err error) bool {
	var said textproto.ProtocolError
	return errors.As(err, &said) && strings.HasPrefix(string(said), "malformed MIME header")
}

func (s *session) late(at string) *view.Error {
	return view.Errorf("openstack.timeout", "%s did not answer in time", at).
		WithHint("a firewall that drops rather than refuses looks exactly like this; " + s.listed())
}

// listed is where a service's address came from and what changes it: no
// setting holds one, so the settings to name are the ones that choose.
func (s *session) listed() string {
	hint := "the address comes from the cloud's catalog, which " + s.req.Surface().SettingName("interface", "region") + " choose from"
	if s.req.Tunnel() != plugin.TunnelNone {
		hint += ", and the profile's forward carries the calls to Keystone alone"
	}
	return hint
}
