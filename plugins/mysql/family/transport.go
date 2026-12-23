package family

import (
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// transport is how a call's settings have its server checked, the host and
// every file they name read, or the refusal of what cannot be used.
//
// Refused before anything dials, and before a dump or a restore's dry run
// describes a child that would be refused the same way.
func transport(req plugin.Request) (*plugin.TLSPlan, *view.Error) {
	service := engine.service()
	if _, verr := service.Target(req); verr != nil {
		return nil, verr
	}
	return service.TLS(req)
}

// withoutCallsCA is a client's argv or its own words without the path of a CA
// written for this call alone (Request.Temporary). The client is given that
// file, and the dry run that shows the argv and the refusal that quotes the
// client both outlive it.
func withoutCallsCA(req plugin.Request, text string) string {
	path := plugin.ExpandHome(req.String("ca-file"))
	if path == "" || !req.Temporary("ca-file") {
		return text
	}
	return strings.ReplaceAll(text, path, "<the CA the profile reads for each call>")
}

// serverName is the name the certificate is checked for in place of the
// host's, or "" for the host.
func serverName(req plugin.Request) string { return strings.TrimSpace(req.String("tls-server-name")) }

// tlsFiles is the client's flags for the files a plan names, the CA and the
// client pair, which MySQL's client and MariaDB's spell alike. The plan names
// a CA only under a mode that reads one.
func tlsFiles(plan *plugin.TLSPlan) []string {
	var args []string
	for _, file := range []struct{ flag, path string }{
		{"--ssl-ca=", plan.CAFile},
		{"--ssl-cert=", plan.CertFile},
		{"--ssl-key=", plan.KeyFile},
	} {
		if file.path != "" {
			args = append(args, file.flag+file.path)
		}
	}
	return args
}

// checkClientTLS refuses, before anything dials, a dump or a restore whose
// child could not do what the in-process connection does.
//
// **The MySQL client checks a certificate for the host it dials and no other
// name.** It has no setting for one, as the driver rta connects with has
// (tls-server-name), so a child handed a name would check the forward's end
// or nothing, and a pre-flight that verified one name was followed by a child
// that verified another. Said here rather than found out as a connection the
// child lost.
//
// **Not for a kube: forward, which ends at a PostgreSQL TLS connection's close
// and does not at this server's.** Measured against a real kubectl
// port-forward to a MySQL 8.4 that takes TLS only: the same forward served
// call after call, each closing cleanly, so the pre-flight leaves the child
// one. A CA with no name is checked by the pre-flight for the forward's end
// itself, and the child checks the same.
func checkClientTLS(req plugin.Request) *view.Error {
	sf := req.Surface()
	if serverName(req) != "" {
		return view.Errorf(engine.NS+".tls.client.name", "%s names a certificate to check, and the "+engine.Product+" client a dump "+
			"or a restore runs checks the certificate for the host it dials and no other name",
			sf.SettingName("tls-server-name")).
			WithHint("reach the server by a host its certificate names, as a profile with no kube: or ssh: " +
				"coordinate does, and give no " + sf.SettingName("tls-server-name"))
	}
	return nil
}
