package main

import (
	"context"
	"errors"
	"io"
	"net/http"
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
func (s *session) download(ctx context.Context, path string) (logEnd, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	httpReq, verr := s.request(ctx, http.MethodGet, s.address(path, nil), nil)
	if verr != nil {
		return logEnd{}, verr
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
		return logEnd{}, s.refused(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if storage != nil {
		return s.stored(ctx, storage)
	}
	switch code := resp.StatusCode; {
	case s.token == "" && (code == http.StatusForbidden || code == http.StatusNotFound):
		return logEnd{}, view.Errorf("github.log.token", "reading a job's log needs a token, even on a public repository").
			WithHint("it is read from " + tokenSources(s.req))
	case code == http.StatusGone || code == http.StatusNotFound:
		return logEnd{}, logGone()
	case code >= 300:
		payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		if err != nil {
			return logEnd{}, s.refused(err)
		}
		return logEnd{}, s.classifyStatus(resp, payload)
	}
	end, err := readLogEnd(resp.Body)
	if err != nil {
		return logEnd{}, s.refused(err)
	}
	return end, nil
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
func (s *session) stored(ctx context.Context, u *url.URL) (logEnd, *view.Error) {
	client, verr := service.ElsewhereClient(s.req)
	if verr != nil {
		return logEnd{}, verr
	}
	client.CheckRedirect = overHTTPS
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return logEnd{}, s.unstored(u, err)
	}
	httpReq.Header.Set("User-Agent", "rta-plugin-github/"+version)
	resp, err := client.Do(httpReq)
	if err != nil {
		return logEnd{}, s.unstored(u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	u = resp.Request.URL
	switch code := resp.StatusCode; {
	case code == http.StatusGone || code == http.StatusNotFound:
		return logEnd{}, logGone()
	case code >= 300:
		return logEnd{}, view.Errorf("github.log.failed", "%s, where GitHub keeps the log, answered %d", u.Host, code).
			WithHint("GitHub signs the storage's address for a minute, and reading the log again asks for a new one")
	}
	end, err := readLogEnd(resp.Body)
	if err != nil {
		return logEnd{}, s.unstored(u, err)
	}
	return end, nil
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
func (s *session) unstored(u *url.URL, err error) *view.Error {
	return service.ElsewhereRefusal(s.req, u, "GitHub's answer leads to "+u.Host+" for the log and no setting does: this machine "+
		"has to reach it as well as GitHub", err)
}

func logGone() *view.Error {
	return view.Errorf("github.log.gone", "the log is not there to read").
		WithHint("logs are kept for the repository's retention period, ninety days by default, and only " +
			"for a job that has finished")
}
