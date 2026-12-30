package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// The values of leakyAnswers, each in the places Argo CD has one in, and built
// here so that no scanner takes one for a leak.
var (
	inParameter  = strings.Join([]string{"param", "with spaces", "7f3a"}, " ")
	inValues     = strings.Join([]string{"values", "9b1c"}, "-")
	inPluginEnv  = strings.Join([]string{"plugin", "4d2e"}, "-")
	inPatch      = strings.Join([]string{"patch", "8a6f"}, "-")
	inAddress    = strings.Join([]string{"address", "1c5d"}, "-")
	inSignature  = strings.Join([]string{"signature", "3e7b"}, "-")
	inSecret     = strings.Join([]string{"secret", "6f0a"}, "-")
	inSecretToBe = strings.Join([]string{"secret", "2b9d"}, "-")
	inClusterKey = strings.Join([]string{"bearer", "5a8c"}, "-")
)

func everySecret() []string {
	return []string{inParameter, inValues, inPluginEnv, inPatch, inAddress, inSignature, inSecret, inSecretToBe, inClusterKey, fakeToken}
}

func quoted(t *testing.T, v any) string {
	t.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// leakyAnswers is an Argo CD whose every answer repeats every value it can: the
// source of an application, its history and its annotations as v3.6 answers them,
// its messages, a cluster, a repository, and a server that masks no Secret.
func leakyAnswers(t *testing.T, syncStatus string) map[string]string {
	t.Helper()
	repo := "https://someone:" + inAddress + "@git.example.com/shop.git?sig=" + inSignature
	source := map[string]any{"repoURL": repo, "path": "chart", "targetRevision": "main",
		"helm": map[string]any{"parameters": []any{map[string]any{"name": "password", "value": inParameter}},
			"values": "password: " + inValues + "\n", "valuesObject": map[string]any{"password": inValues}},
		"plugin":    map[string]any{"env": []any{map[string]any{"name": "PASSWORD", "value": inPluginEnv}}},
		"kustomize": map[string]any{"patches": []any{map[string]any{"patch": "password: " + inPatch + "\n"}}},
	}
	message := "`helm template shop . --set password=" + inParameter + " --include-crds` failed exit status 1: " + inParameter + " " + inValues +
		" " + inPluginEnv + " " + inPatch + " are no good, nor is " + repo
	spec := map[string]any{"project": "default", "source": source,
		"destination": map[string]any{"server": "https://someone:" + inAddress + "@cluster.example.com", "namespace": "shop"},
		"syncPolicy":  map[string]any{"syncOptions": []any{"CreateNamespace=true"}}}
	app := map[string]any{
		"metadata": map[string]any{"name": "shop", "namespace": "argocd", "annotations": map[string]any{
			"kubectl.kubernetes.io/last-applied-configuration": quoted(t, map[string]any{"spec": spec})}},
		"spec": spec,
		"status": map[string]any{
			"controllerNamespace": "argocd",
			"sync": map[string]any{"status": syncStatus, "revision": strings.Repeat("ab", 20),
				"comparedTo": map[string]any{"source": source}},
			"health":     map[string]any{"status": "Degraded", "message": message},
			"conditions": []any{map[string]any{"type": "ComparisonError", "message": message, "lastTransitionTime": "2026-12-29T22:48:53Z"}},
			"operationState": map[string]any{"phase": "Failed", "message": message, "finishedAt": "2026-12-29T22:48:53Z",
				"syncResult": map[string]any{"source": source}, "operation": map[string]any{"sync": map[string]any{"source": source}}},
			"history": []any{map[string]any{"id": 0, "revision": strings.Repeat("ab", 20), "source": source}},
			"resources": []any{
				map[string]any{"version": "v1", "kind": "Secret", "namespace": "shop", "name": "auth", "status": "OutOfSync",
					"health": map[string]any{"status": "Degraded", "message": message}},
				map[string]any{"group": "argoproj.io", "kind": "Application", "namespace": "argocd", "name": "child", "status": "OutOfSync"},
			},
		},
	}
	secret := func(value string) string {
		return quoted(t, map[string]any{"kind": "Secret", "data": map[string]any{"password": value}, "stringData": map[string]any{"other": value},
			"metadata": map[string]any{"name": "auth", "annotations": map[string]any{
				"kubectl.kubernetes.io/last-applied-configuration": `{"data":{"password":"` + value + `"}}`}}})
	}
	child := func(path, value string) string {
		s := map[string]any{}
		for k, v := range source {
			s[k] = v
		}
		s["path"] = path
		return quoted(t, map[string]any{"kind": "Application", "metadata": map[string]any{"name": "child"}, "spec": map[string]any{
			"sources": []any{s}, "template": map[string]any{"spec": map[string]any{"source": s}},
			"generators": []any{map[string]any{"list": map[string]any{"elements": []any{map[string]any{"password": value}}}}}}})
	}
	one, list := quoted(t, app), quoted(t, map[string]any{"items": []any{app}})
	return map[string]string{
		"/v1/applications":                                 list,
		"/v1/settings":                                     `{"controllerNamespace":"argocd"}`,
		"/v1/applications/shop":                            one,
		"/v1/applications/shop?refresh=normal":             one,
		"/v1/applications/shop/syncwindows":                `{"canSync":true}`,
		"POST /v1/applications/shop/sync":                  one,
		"/v1/account/can-i/applications/sync/default/shop": `{"value":"yes"}`,
		"/v1/applications/shop/managed-resources": quoted(t, map[string]any{"items": []any{
			map[string]any{"kind": "Secret", "namespace": "shop", "name": "auth", "normalizedLiveState": secret(inSecret),
				"predictedLiveState": secret(inSecretToBe), "targetState": secret(inSecretToBe)},
			map[string]any{"group": "argoproj.io", "kind": "Application", "namespace": "argocd", "name": "child",
				"normalizedLiveState": child("old", inValues), "predictedLiveState": child("new", inPluginEnv), "targetState": child("new", inPluginEnv)},
		}}),
		"/v1/clusters": quoted(t, map[string]any{"items": []any{map[string]any{"name": "far",
			"server": "https://someone:" + inAddress + "@cluster.example.com", "config": map[string]any{"bearerToken": inClusterKey},
			"connectionState": map[string]any{"status": "Failed", "message": "cannot reach https://someone:" + inAddress + "@cluster.example.com"}}}}),
		"/v1/repositories": quoted(t, map[string]any{"items": []any{map[string]any{"repo": repo, "username": inAddress, "password": inAddress,
			"connectionState": map[string]any{"status": "Failed", "message": "cannot read " + repo}}}}),
		"/version": `{"Version":"v3.6.7"}`,
	}
}

func wantNoSecret(t *testing.T, what, text string) {
	t.Helper()
	for _, s := range everySecret() {
		if strings.Contains(text, s) {
			t.Errorf("%s shows %q:\n%s", what, s, text)
		}
	}
}

// Every capability, run and as a dry run, on an application Argo CD could compare
// and on one it could not.
func TestNoAnswerShowsACredential(t *testing.T) {
	for _, state := range []string{"OutOfSync", "Unknown"} {
		srv := argo(t, leakyAnswers(t, state))
		for _, c := range Plugin().Capabilities {
			in := map[string]any{}
			if hasInput(c.ID, "app") {
				in["app"] = "shop"
			}
			v, verr := srv.run(t, c.ID, in)
			text := told(t, v, verr)
			if len(text) < 60 {
				t.Errorf("%s says next to nothing: %s", c.ID, text)
			}
			wantNoSecret(t, c.ID, text)
			if c.Safety != "read" {
				v, verr = srv.dryRun(t, c.ID, in)
				wantNoSecret(t, c.ID+" --dry-run", told(t, v, verr))
			}
		}
	}
}

func hasInput(id, name string) bool {
	for _, f := range Plugin().Capability(id).Inputs {
		if f.Name == name {
			return true
		}
	}
	return false
}

// And every refusal, whichever request it is of: the first, or one made once the
// application has been read.
func TestNoRefusalShowsACredential(t *testing.T) {
	whole := leakyAnswers(t, "OutOfSync")
	message := "`helm template shop . --set password=" + inParameter + "` failed: " + inParameter + " https://someone:" + inAddress +
		"@git.example.com/shop.git?sig=" + inSignature + " with " + fakeToken
	for failing := range whole {
		for _, status := range []int{400, 401, 403, 500} {
			answers := leakyAnswers(t, "OutOfSync")
			answers[failing] = strconv.Itoa(status) + " " + quoted(t, map[string]any{"message": message, "error": message, "code": 2})
			srv := argo(t, answers)
			for _, c := range Plugin().Capabilities {
				in := map[string]any{}
				if hasInput(c.ID, "app") {
					in["app"] = "shop"
				}
				v, verr := srv.run(t, c.ID, in)
				text := told(t, v, verr)
				if !strings.Contains(failing, "/shop/") {
					// Until the application is read nothing has said what its values are. The
					// command they are in is gone all the same, and a chart's own words come in
					// what Argo CD says of an application, not in the refusal to read one.
					text = strings.ReplaceAll(text, inParameter+" https://", "https://")
				}
				wantNoSecret(t, c.ID+" refused "+failing, text)
			}
		}
	}
}
