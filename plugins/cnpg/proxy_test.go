package main

import (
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
	list := func(values map[string]any) func(*testing.T) error {
		return func(t *testing.T) error {
			_, err := runList(t.Context(), plugin.NewRequest(values, false, false))
			return err
		}
	}
	for name, tc := range map[string]struct {
		call  func(*testing.T) error
		asked string
	}{
		"a list":                {list(map[string]any{}), "config view --minify -o"},
		"a list of one context": {list(map[string]any{"context": "homelab"}), "config view --minify --context=homelab -o"},
		"an object that is made": {func(t *testing.T) error {
			if verr := createJSON(t.Context(), selection{context: "homelab"}, []byte("{}"), nil); verr != nil {
				return verr
			}
			return nil
		}, "config view --minify --context=homelab -o"},
	} {
		t.Run(name, func(t *testing.T) {
			password := droppedProxy(t, "")
			calls := proxiedKubectl(t)
			var verr *view.Error
			if err := tc.call(t); !errors.As(err, &verr) || verr.Code != "cnpg.proxy.invalid" {
				t.Fatalf("answered %v, want cnpg.proxy.invalid", err)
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
	droppedProxy(t, "k8s.example")
	calls := proxiedKubectl(t)
	if _, err := runList(t.Context(), plugin.NewRequest(map[string]any{}, false, false)); err != nil {
		t.Fatal(err)
	}
	if verr := createJSON(t.Context(), selection{}, []byte("{}"), nil); verr != nil {
		t.Fatal(verr)
	}
	if sent := toTheCluster(calls()); len(sent) != 2 {
		t.Errorf("the cluster was asked %q, want the list and the object", sent)
	}
}

// Completion asks the cluster too, of the context beside the box, and the contexts
// themselves are read from a file that no proxy stands in the way of.
func TestCompletionLeavesNoOtherWay(t *testing.T) {
	droppedProxy(t, "")
	calls := proxiedKubectl(t)
	if got := suggestNamespaces(t.Context(), plugin.NewRequest(map[string]any{"context": "homelab"}, false, false)); got != nil {
		t.Errorf("offers %q of a cluster it may not ask", got)
	}
	if got := calls(); len(got) != 1 || !strings.HasPrefix(got[0], "config view --minify --context=homelab ") {
		t.Errorf("kubectl was asked %q, want only where the context homelab leads", got)
	}
	if got := suggestContexts(t.Context(), plugin.NewRequest(map[string]any{}, false, false)); !slices.Equal(got, []string{"homelab"}) {
		t.Errorf("offers the contexts %q, want homelab", got)
	}
}
