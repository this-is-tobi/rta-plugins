package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// droppedProxy sets a proxy variable that kubectl cannot read, for a password with a bare %
// in it, and answers with the password. No other proxy variable of this machine is left.
func droppedProxy(t *testing.T, except string) string {
	t.Helper()
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
	}
	password := strings.Repeat("9x", 4)
	t.Setenv("HTTPS_PROXY", "http://alice:"+password+"%@egress.corp:3128")
	t.Setenv("NO_PROXY", except)
	return password
}

// proxiedKubectl is a kubectl whose cluster is k8s.example, and what it was asked, a line for
// each call. It says where the cluster is, which contexts there are, and no more objects than
// none.
func proxiedKubectl(t *testing.T) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\ncase \"$*\" in\n" +
		"'config view --minify'*) echo https://k8s.example:6443 ;;\n" +
		"'config get-contexts'*) echo homelab ;;\n" +
		"config*) echo '{\"current-context\":\"homelab\",\"contexts\":[{\"name\":\"homelab\",\"context\":{\"cluster\":\"c\"}}]," +
		"\"clusters\":[{\"name\":\"c\",\"cluster\":{\"server\":\"https://k8s.example:6443\"}}]}' ;;\n" +
		"*-o=name*) echo namespace/payments ;;\n" +
		"*) echo '{\"items\":[]}' ;;\nesac\n"
	path := filepath.Join(dir, "kubectl")
	if err := writeKubectl(path, script); err != nil {
		t.Fatal(err)
	}
	orig := kubectlBin
	kubectlBin = path
	t.Cleanup(func() { kubectlBin = orig })
	return func() []string {
		t.Helper()
		raw, err := os.ReadFile(log)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return strings.FieldsFunc(string(raw), func(r rune) bool { return r == '\n' })
	}
}

// toTheCluster are the calls that are about more than the kubeconfig.
func toTheCluster(calls []string) []string {
	return slices.DeleteFunc(slices.Clone(calls), func(line string) bool { return strings.HasPrefix(line, "config ") })
}

// kubectl drops a proxy variable it cannot read, says nothing, and calls the cluster without
// the proxy: a call that would leave that way is refused, and names the variable alone.
func TestNoCallLeavesPastAProxyThatDoesNotRead(t *testing.T) {
	for name, tc := range map[string]struct {
		run    func(context.Context, plugin.Request) (view.View, error)
		values map[string]any
		asked  string
	}{
		"a list":                 {runPodList, map[string]any{}, "config view --minify -o"},
		"a list of one context":  {runPodList, map[string]any{"context": "homelab"}, "config view --minify --context=homelab -o"},
		"an object that is made": {runServiceAccountProvision, map[string]any{"name": "ci", "namespace": "payments", "grant": []string{"kube.pod.list"}, "ttl": "1h"}, "config view --minify --context=homelab -o"},
	} {
		t.Run(name, func(t *testing.T) {
			password := droppedProxy(t, "")
			calls := proxiedKubectl(t)
			_, err := tc.run(t.Context(), plugin.NewRequest(tc.values, false, true))
			var verr *view.Error
			if !errors.As(err, &verr) || verr.Code != "kube.proxy.invalid" {
				t.Fatalf("answered %v, want kube.proxy.invalid", err)
			}
			if said := verr.Message + verr.Hint; !strings.Contains(said, "HTTPS_PROXY") || strings.Contains(said, password) {
				t.Errorf("says %q, want the variable and nothing of its value", said)
			}
			if sent := toTheCluster(calls()); len(sent) > 0 {
				t.Errorf("the cluster was asked %q", sent)
			}
			if !slices.ContainsFunc(calls(), func(line string) bool { return strings.HasPrefix(line, tc.asked) }) {
				t.Errorf("kubectl was asked %q, want where the call's own context leads (%s)", calls(), tc.asked)
			}
		})
	}
}

func TestACallThatNoProxyStandsInTheWayOfIsMade(t *testing.T) {
	t.Run("a cluster that is reached without one", func(t *testing.T) {
		droppedProxy(t, "k8s.example")
		calls := proxiedKubectl(t)
		if _, err := runPodList(t.Context(), plugin.NewRequest(map[string]any{}, false, false)); err != nil {
			t.Fatal(err)
		}
		if len(toTheCluster(calls())) == 0 {
			t.Error("the cluster was not asked")
		}
	})
	t.Run("the contexts of the kubeconfig", func(t *testing.T) {
		droppedProxy(t, "")
		proxiedKubectl(t)
		v, err := runContextList(t.Context(), plugin.NewRequest(map[string]any{}, false, false))
		if err != nil {
			t.Fatal(err)
		}
		if rows := v.(view.Table).Rows; len(rows) != 1 {
			t.Errorf("%d contexts, want the one there is", len(rows))
		}
	})
}

// It says of every read to come what it says of the first, so a page of a hundred and twenty
// asks where the cluster is as often as reads run at once. The page is that of a cluster
// nobody called, which is no question about a VPN.
func TestThePageOfAProxyThatDoesNotReadSaysTheClusterWasNotCalled(t *testing.T) {
	password := droppedProxy(t, "")
	calls := proxiedKubectl(t)
	names := make([]string, 30)
	for i := range names {
		names[i] = "team-" + strings.Repeat("a", i+1)
	}
	page := rowsOf(compactOf(t, map[string]any{"namespace": names}))
	if want := "fail — the cluster was never contacted"; page["status"] != want {
		t.Errorf("status = %q, want %q", page["status"], want)
	}
	if said := page["cluster"] + page["what to check"]; !strings.Contains(said, "HTTPS_PROXY") || strings.Contains(said, password) {
		t.Errorf("says %q, want the variable and nothing of its value", said)
	}
	if sent := toTheCluster(calls()); len(sent) > 0 {
		t.Errorf("the cluster was asked %q", sent)
	}
	looks := slices.DeleteFunc(calls(), func(line string) bool { return !strings.HasPrefix(line, "config view --minify") })
	if len(looks) > readsAtOnce {
		t.Errorf("kubectl was asked %d times where the cluster is, want no more than run at once (%d)", len(looks), readsAtOnce)
	}
}
