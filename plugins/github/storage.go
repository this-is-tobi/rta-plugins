package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// download reads a body GitHub serves by redirecting to storage on another
// host, as it serves a job's log.
//
// Two requests through two clients, so that what belongs to GitHub stays with
// it: the redirect is read and not followed, and the storage is asked by a
// client that was never given the token, the name in tls-server-name, or a
// certificate the operator trusted for GitHub. The storage's address is signed
// and needs nothing else. Only over https, so a log never crosses in the clear.
func (s *session) download(ctx context.Context, path string) ([]byte, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	httpReq, verr := s.request(ctx, http.MethodGet, s.address(path, nil), nil)
	if verr != nil {
		return nil, verr
	}
	var storage *url.URL
	client := *s.http
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		err := service.Redirects.CheckRedirect(next, via)
		var refusal *plugin.RedirectRefusal
		if !errors.As(err, &refusal) || !s.toStorage(refusal.Reason, via[len(via)-1].URL, next.URL) {
			return err
		}
		if next.URL.Scheme != "https" {
			return view.Errorf("github.redirect.refused", "%s serves the log from %s over plain HTTP, where rta does not read one",
				s.reached(), next.URL.Host).WithHint(neverInTheClear)
		}
		storage = next.URL
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, s.refused(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if storage != nil {
		return s.stored(ctx, storage)
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.refused(err)
	}
	switch code := resp.StatusCode; {
	case s.token == "" && (code == http.StatusForbidden || code == http.StatusNotFound):
		return nil, view.Errorf("github.log.token", "reading a job's log needs a token, even on a public repository").
			WithHint("it is read from " + tokenSources(s.req))
	case code == http.StatusGone || code == http.StatusNotFound:
		return nil, logGone()
	case code >= 300:
		return nil, s.classifyStatus(resp, payload)
	}
	return payload, nil
}

// toStorage reports whether a redirect service did not follow, for reason, is
// GitHub handing the log over to its storage.
//
// Not one for the path that was asked for, under the API's base or another
// (sentOn): that is the API sent on whole, to https or to the server's public
// name, and url is what has to change. Asked there without the token, the API
// answers that a log it has is not there.
//
// Any other to another host or port is. One from plain http to https on
// GitHub's own hostname is too when it leads to a server beside it, which
// service takes for the API behind https: refused as that, the log is never
// read. Https's own port and the port that was asked are no server beside it,
// but the API again.
func (s *session) toStorage(reason plugin.RedirectReason, asked, next *url.URL) bool {
	if s.sentOn(asked, next) {
		return false
	}
	switch reason {
	case plugin.RedirectElsewhere:
		return true
	case plugin.RedirectUpgrade:
		port := next.Port()
		return port != "" && port != "443" && port != asked.Port()
	}
	return false
}

// sentOn reports whether next is what was asked for at another address: the
// same path, or what of it is below the API's base under any other. A slash
// after it, which a front often adds, is no change of path.
func (s *session) sentOn(asked, next *url.URL) bool {
	base, err := url.Parse(s.base)
	if err != nil {
		return false
	}
	from, to := strings.TrimRight(asked.Path, "/"), strings.TrimRight(next.Path, "/")
	own, below := strings.CutPrefix(from, base.Path)
	return from == to || below && strings.HasSuffix(to, own)
}

// stored reads the log at u, the address GitHub signed for it.
func (s *session) stored(ctx context.Context, u *url.URL) ([]byte, *view.Error) {
	client, verr := storageClient(s.req)
	if verr != nil {
		return nil, verr
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, s.unstored(u, err)
	}
	httpReq.Header.Set("User-Agent", "rta-plugin-github/"+version)
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, s.unstored(u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	u = resp.Request.URL
	switch code := resp.StatusCode; {
	case code == http.StatusGone || code == http.StatusNotFound:
		return nil, logGone()
	case code >= 300:
		return nil, view.Errorf("github.log.failed", "%s, where GitHub keeps the log, answered %d", u.Host, code).
			WithHint("GitHub signs the storage's address for a minute, and reading the log again asks for a new one")
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.unstored(u, err)
	}
	return payload, nil
}

// storageClient is what a log's storage is asked with. ca-file is the one
// setting read for it, since an enterprise's own CA may have issued both
// servers' certificates and only the operator knows; service's client is not
// used, whose TLS settings are the ones for the server url names.
func storageClient(req plugin.Request) (*http.Client, *view.Error) {
	t, verr := caTransport(req)
	if verr != nil {
		return nil, verr
	}
	return &http.Client{Transport: t, CheckRedirect: overHTTPS}, nil
}

// caTransport checks every certificate it meets against the CA in ca-file, or
// this machine's own trust store when it names none, and reads no other
// setting.
func caTransport(req plugin.Request) (*http.Transport, *view.Error) {
	roots, verr := plugin.CAPool(req, service.Namespace, "ca-file")
	if verr != nil {
		return nil, verr
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = http.ProxyFromEnvironment
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	return t, nil
}

// overHTTPS follows the redirects of the storage itself, such as a bucket's to
// the region it is in: another host again, which is sent nothing it was not
// signed for.
func overHTTPS(next *http.Request, via []*http.Request) error {
	from := via[len(via)-1].URL.Host
	if next.URL.Scheme != "https" {
		return view.Errorf("github.redirect.refused", "%s, where GitHub keeps the log, sends it on to %s over plain HTTP, "+
			"where rta does not read one", from, next.URL.Host).WithHint(neverInTheClear)
	}
	if len(via) > 5 {
		return view.Errorf("github.redirect.refused", "%s, where GitHub keeps the log, redirected this call more than five times",
			from).WithHint("the storage, or a proxy in front of it, redirects in a loop")
	}
	// Go names there the address the call was sent on from, signature included.
	next.Header.Del("Referer")
	return nil
}

const neverInTheClear = "a log holds whatever its job printed, and never crosses the network in the clear: the storage " +
	"the server keeps its logs in has to answer over https"

// unstored words a call that ended before the storage at u answered it, or the
// host it sent the call on to.
//
// Not service's to word: that is GitHub's address in every sentence, for
// another host's failure, and it hands the host the certificate an untrusted
// server presented, to be trusted as the server url names, which through a
// kube: forward is done without asking anybody. And never with the request's
// own address, which is signed: whoever holds it reads the log.
func (s *session) unstored(u *url.URL, err error) *view.Error {
	var already *view.Error
	if errors.As(err, &already) {
		return already
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		if last, perr := url.Parse(urlErr.URL); perr == nil && last.Host != "" {
			u = last
		}
		err = urlErr.Err
	}
	sf := s.req.Surface()
	named := "GitHub's answer leads to " + u.Host + " for the log and no setting does: this machine has to reach it as well as GitHub"
	if s.req.Tunnel() != plugin.TunnelNone {
		named += ", and the profile's forward does not lead there"
	}
	if unreadRedirect(err) {
		return view.Errorf("github.redirect.refused", "%s, where GitHub keeps the log, sends it on to an address that does not parse", u.Host).
			WithHint("the storage, or a proxy in front of it, sends that address, and it is theirs to fix")
	}
	if unreadHeader(err) {
		return view.Errorf("github.response.malformed", "%s, where GitHub keeps the log, answered with a header that does not parse", u.Host).
			WithHint("the storage, or a proxy in front of it, sends that header, and it is theirs to fix")
	}
	unread := view.Errorf("github.conn.failed", "could not read the log from %s, where GitHub keeps it: %v", u.Host, err)
	var dnsErr *net.DNSError
	var hostErr x509.HostnameError
	var verifyErr *tls.CertificateVerificationError
	var netErr net.Error
	switch {
	case errors.As(err, &dnsErr):
		return view.Errorf("github.host.unknown", "no address for %q", dnsErr.Name).
			WithHint(sf.DNSHint(dnsErr.Name) + "; " + named)
	// Whatever failed at the proxy says nothing of the storage, its
	// certificate included, and Go's own words name the proxy's address.
	case plugin.AtProxy(err):
		return unread.WithHint("the proxy HTTPS_PROXY names did not take the call, and NO_PROXY naming " + u.Hostname() +
			" reaches the storage without it")
	case plugin.CertUntrusted(err):
		return view.Errorf("github.tls.untrusted", "%s, where GitHub keeps the log, presented a certificate nothing here trusts", u.Host).
			WithHint("the log's storage is a host of its own: " + sf.CAHint("ca-file") +
				", beside GitHub's own CA when that file already names one")
	case errors.As(err, &hostErr):
		return view.Errorf("github.tls.name", "the certificate behind %s, where GitHub keeps the log, is for %s, not for %s", u.Host,
			plugin.CertNames(hostErr.Certificate), hostErr.Host).
			WithHint("GitHub's answer leads to that host, and the storage's certificate has to be for it: " +
				sf.SettingName("tls-server-name") + " is the name of GitHub's own alone")
	case errors.As(err, &verifyErr):
		hint := plugin.CertPolicyHint(err)
		if hint == "" {
			hint = "a certificate is checked for its dates and the use it was issued for, as well as for who issued it: " +
				"the storage's own is what has to be renewed or reissued"
			// Go says one thing of an expired certificate and of an expired CA.
			if strings.TrimSpace(s.req.String("ca-file")) != "" {
				hint += ", or the CA in " + sf.SettingName("ca-file") + " exported again when that copy is what expired"
			}
		}
		return view.Errorf("github.tls.rejected", "%s, where GitHub keeps the log, presented a certificate that does not verify: %v",
			u.Host, verifyErr.Err).WithHint(hint)
	case plugin.DialUnroutable(err):
		return view.Errorf("github.conn.unreachable", "%s, where GitHub keeps the log, cannot be reached from this machine: %v",
			u.Host, err).WithHint("no route leads there from here, as when a VPN the storage sits behind is down; " + named)
	case plugin.DialRefused(err):
		return view.Errorf("github.conn.refused", "nothing is listening on %s, where GitHub keeps the log", u.Host).WithHint(named)
	case errors.As(err, &netErr) && netErr.Timeout():
		return view.Errorf("github.timeout", "%s, where GitHub keeps the log, did not answer in time", u.Host).
			WithHint("a firewall that drops rather than refuses looks exactly like this; " + named)
	}
	return unread.WithHint(named)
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

func logGone() *view.Error {
	return view.Errorf("github.log.gone", "the log is not there to read").
		WithHint("logs are kept for the repository's retention period, ninety days by default, and only " +
			"for a job that has finished")
}
