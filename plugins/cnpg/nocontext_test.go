package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// What kubectl says when it has no cluster to ask, which is that the one it tried in its
// place, on this machine, is not there.
const nothingOnLocalhost = `E1018 23:21:40.718598   43556 memcache.go:381] "Couldn't get current server API group list" ` +
	`err="Get \"http://localhost:8080/api?timeout=15s\": dial tcp [::1]:8080: connect: connection refused"
The connection to the server localhost:8080 was refused - did you specify the right host or port?`

const twoContexts = `{"current-context":"","contexts":[{"name":"prod"},{"name":"staging"}]}`

// kubectlWith answers a reading of its file with config, or fails it when there is none,
// and fails everything else with stderr. The calls made are what it returns.
func kubectlWith(t *testing.T, config, stderr string) func() []string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	writeFile(t, calls, "")
	writeFile(t, filepath.Join(dir, "stderr"), stderr)
	view := "false"
	if config != "" {
		writeFile(t, filepath.Join(dir, "config.json"), config)
		view = "cat " + filepath.Join(dir, "config.json") + " && exit 0"
	}
	fakeKubectl(t, `echo "$*" >> `+calls+`
if [ "$1 $2" = "config view" ]; then `+view+`; fi
cat `+filepath.Join(dir, "stderr")+` >&2
exit 1
`)
	return func() []string { return strings.Split(strings.TrimSpace(readFile(t, calls)), "\n") }
}

// A kubeconfig with contexts and none of them current, or with none at all, sends kubectl to
// localhost:8080, and the listing came back as a cluster that did not answer, with a VPN to
// check. What is missing is a context to ask.
func TestAListingWithNoCurrentContextSaysThatAndNotThatAClusterIsSilent(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		given        map[string]any
		code         string
		message      string
		hint         string
	}{
		{"contexts, none current", twoContexts, nil, "cnpg.context.none", "no kubeconfig context is current", "get-contexts"},
		{"no context at all", `{"current-context":"","contexts":null}`, nil, "cnpg.context.none", "no kubeconfig context", "KUBECONFIG names the files"},
		{"a context that is there", `{"current-context":"proxy","contexts":[{"name":"proxy"}]}`, nil, "cnpg.unreachable", "", "check the VPN"},
		{"a context the call gives", twoContexts, map[string]any{"context": "prod"}, "cnpg.unreachable", "", "check the VPN"},
		{"a file kubectl cannot read", "", nil, "cnpg.unreachable", "", "check the VPN"},
	} {
		kubectlWith(t, tc.config, nothingOnLocalhost)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := runList(ctx, req(tc.given))
		cancel()
		verr := view.AsError(err, "cnpg.test.none")
		if err == nil || verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint) {
			t.Errorf("%s: %+v, want %s with %q", tc.name, verr, tc.code, tc.hint)
		}
		if tc.message != "" && verr.Message != tc.message {
			t.Errorf("%s: says %q, want %q", tc.name, verr.Message, tc.message)
		}
	}
}

// Only that address says kubectl had no cluster to ask. Any other that refused is a server
// the kubeconfig names, and the file is not read to be told so.
func TestAServerThatRefusedIsNotPutDownToTheContext(t *testing.T) {
	calls := kubectlWith(t, twoContexts, "The connection to the server 10.0.0.1:6443 was refused - did you specify the right host or port?")
	_, err := runList(context.Background(), req(nil))
	if verr := view.AsError(err, "cnpg.test.none"); err == nil || verr.Code != "cnpg.unreachable" {
		t.Errorf("%+v, want the server that refused", verr)
	}
	if got := calls(); len(got) != 1 {
		t.Errorf("kubectl was run %d times, want once: %q", len(got), got)
	}
}

// A kubectl that gives that answer to everything, reading its own file included, is asked for
// the file once: the failure of the question is not a reason to put it again.
func TestAKubectlThatFailsTheSameWayOnItsOwnFileIsNotAskedForever(t *testing.T) {
	calls := kubectlWith(t, "", nothingOnLocalhost)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := runList(ctx, req(nil)); err == nil {
		t.Error("a kubectl that fails is no error")
	}
	if got := calls(); len(got) != 2 {
		t.Errorf("kubectl was run %d times, want the listing and one reading of its file", len(got))
	}
}
