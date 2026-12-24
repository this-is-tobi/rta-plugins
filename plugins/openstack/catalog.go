package main

import (
	"net"
	"net/url"
	"strings"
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

// listed is where a service's address came from and what changes it: no
// setting holds one, so the settings to name are the ones that choose.
func (s *session) listed() string {
	return "the address comes from the cloud's catalog, which " + s.req.Surface().SettingName("interface", "region") + " choose from"
}
