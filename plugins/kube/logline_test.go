package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// kubectl writes a line of client-go's log for each try at a server that does not answer, and
// then says what happened. The first line was taken for the sentence, so the answer to a
// cluster that is down opened with a time, a process id and a file of client-go's source.
func TestAnAnswerIsWhatKubectlSaysAndNotALineOfItsLog(t *testing.T) {
	const tried = `E0921 04:13:36.061482   94227 memcache.go:265] "Unhandled Error" err="couldn't get current server API group list: ` +
		`Get \"https://10.0.0.1:6443/api?timeout=32s\": dial tcp 10.0.0.1:6443: connect: connection refused"` + "\n"
	for _, tc := range []struct{ name, stderr, code, message string }{
		{"a server that refuses", tried + tried + "The connection to the server 10.0.0.1:6443 was refused - did you specify the right host or port?\n",
			"kube.unreachable", "The connection to the server 10.0.0.1:6443 was refused - did you specify the right host or port?"},
		{"the same, with nothing logged", "The connection to the server 10.0.0.1:6443 was refused - did you specify the right host or port?",
			"kube.unreachable", "The connection to the server 10.0.0.1:6443 was refused - did you specify the right host or port?"},
		{"a credential that is refused", `E0921 04:13:36.061482   94227 memcache.go:265] "Unhandled Error" err="couldn't get current server API ` +
			`group list: the server has asked for the client to provide credentials"` + "\n" +
			"error: You must be logged in to the server (the server has asked for the client to provide credentials)\n",
			"kube.auth.failed", "You must be logged in to the server (the server has asked for the client to provide credentials)"},
		{"a value logged over several lines", `W0921 04:13:36.061482   94227 warnings.go:70] "a warning" text=<` +
			"\n\tfirst of two\n\tsecond of two\n >\nUnable to connect to the server: net/http: TLS handshake timeout\n",
			"kube.unreachable", "Unable to connect to the server: net/http: TLS handshake timeout"},
		{"nothing but the log", tried, "kube.unreachable", strings.TrimSpace(tried)},
	} {
		verr := classify(context.Background(), &exec.ExitError{}, tc.stderr, []string{"get", "pods"}, plugin.SurfaceCLI)
		if verr.Code != tc.code || verr.Message != tc.message {
			t.Errorf("%s: %s %q, want %s %q", tc.name, verr.Code, verr.Message, tc.code, tc.message)
		}
	}
}
