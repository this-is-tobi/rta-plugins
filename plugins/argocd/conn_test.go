package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// authority is a CA made for one test, and the file ca-file names it by.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	file string
}

func newAuthority(t *testing.T) *authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return &authority{cert: cert, key: key, file: file}
}

// issue is a certificate from a for names, an IP address among them read as
// one, good until notAfter.
func (a *authority) issue(t *testing.T, notAfter time.Time, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: names[0]},
		NotBefore: notAfter.Add(-2 * time.Hour), NotAfter: notAfter, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
			continue
		}
		tmpl.DNSNames = append(tmpl.DNSNames, name)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, a.cert, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// serveTLS is an HTTPS server on 127.0.0.1 presenting cert, whose refused
// handshakes are ones these tests mean and nothing prints.
func serveTLS(t *testing.T, cert tls.Certificate, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// Where a call goes, how its server is checked and what it is read with are the
// operator's on every capability: an agent that could name any of them would
// choose where the token goes, or which certificate is good enough.
func TestTheConnectionIsTheOperatorsOnEveryCapability(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		local := map[string]bool{}
		for _, f := range c.Inputs {
			local[f.Name] = f.Local
		}
		for _, name := range []string{"url", "ca-file", "tls-server-name", "token"} {
			if !local[name] {
				t.Errorf("%s: %s is not there, or can be named by an agent", c.ID, name)
			}
		}
	}
}

// Go sends an Authorization header on to a subdomain. The far side never sees a
// request here, and a sync is sent nowhere it was not asked of.
func TestARedirectKeepsTheTokenHome(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the other host was reached, with Authorization %q", r.Header.Get("Authorization"))
	}))
	t.Cleanup(far.Close)
	near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(far.URL, "127.0.0.1", "localhost", 1)+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(near.Close)
	for _, id := range []string{"argocd.app.show", "argocd.app.refresh", "argocd.app.sync"} {
		_, verr := outcome(t, id, map[string]any{"url": near.URL, "token": fakeToken, "app": "shop"}, false)
		wantCode(t, verr, "argocd.redirect.refused")
	}
}

func TestTheRedirectOfASyncIsFollowedNowhere(t *testing.T) {
	var posts []string
	srv := argo(t, driftedAnswers())
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts = append(posts, r.URL.Path)
			http.Redirect(w, r, "/elsewhere"+r.URL.Path, http.StatusTemporaryRedirect)
			return
		}
		srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	_, verr := outcome(t, "argocd.app.sync", map[string]any{"url": front.URL, "token": fakeToken, "app": "shop"}, false)
	wantCode(t, verr, "argocd.redirect.refused")
	if len(posts) != 1 {
		t.Errorf("it was sent to %q", posts)
	}
}

func TestAnAnswerHasABound(t *testing.T) {
	defer func(n int64) { maxResponseBytes = n }(maxResponseBytes)
	maxResponseBytes = 64
	exact := `{"items":[]` + strings.Repeat(" ", 64-12) + `}`
	srv := argo(t, map[string]string{"/v1/clusters": exact, "/v1/repositories": exact + " "})
	if _, verr := srv.run(t, "argocd.cluster.list", nil); verr != nil {
		t.Errorf("an answer as long as the bound: %s", told(t, nil, verr))
	}
	_, verr := srv.run(t, "argocd.repo.list", nil)
	wantCode(t, verr, "argocd.response.toolarge")
}

func TestWhatArgoCDRefusesARequestForIsSaid(t *testing.T) {
	for name, c := range map[string]struct {
		answer, token, code, input string
	}{
		"no token":        {`401 {"code":16,"message":"no session information"}`, "", "argocd.token.required", "token"},
		"a refused token": {`401 {"code":16,"message":"invalid session: token is expired"}`, fakeToken, "argocd.auth.failed", "token"},
		"no such place":   {`404 Not Found`, fakeToken, "argocd.notfound", ""},
		"a web page":      {`<!doctype html><title>Argo CD</title>`, fakeToken, "argocd.response.malformed", ""},
		"a failure":       {`500 {"code":2,"message":"cache is gone"}`, fakeToken, "argocd.request.failed", ""},
		"no permission":   {`403 {"code":7,"message":"permission denied: clusters, get, x"}`, fakeToken, "argocd.denied", ""},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			status, rest, ok := strings.Cut(c.answer, " ")
			if n := map[string]int{"401": 401, "403": 403, "404": 404, "500": 500}[status]; ok && n > 0 {
				w.WriteHeader(n)
				_, _ = io.WriteString(w, rest)
				return
			}
			_, _ = io.WriteString(w, c.answer)
		}))
		_, verr := outcome(t, "argocd.cluster.list", map[string]any{"url": srv.URL, "token": c.token}, false)
		srv.Close()
		if verr == nil || verr.Code != c.code || verr.Input != c.input {
			t.Errorf("%s: %s", name, told(t, nil, verr))
		}
	}
}

// Argo CD answers the same for an application that is not there and for one the
// token may not read. The refusal says both, and never one of them.
func TestADeniedApplicationMayNotBeThere(t *testing.T) {
	for _, id := range []string{"argocd.app.show", "argocd.resource.list", "argocd.app.diff", "argocd.app.refresh", "argocd.app.sync"} {
		_, verr := argo(t, nil).run(t, id, map[string]any{"app": "nobody"})
		wantCode(t, verr, "argocd.app.denied")
		if verr != nil && (verr.Input != "app" || !strings.Contains(verr.Message, "no such application, or the token may not read it")) {
			t.Error(told(t, nil, verr))
		}
	}
}

func TestAServerIsNamedOrTheCallSaysWhere(t *testing.T) {
	_, verr := outcome(t, "argocd.overview", map[string]any{"token": fakeToken}, false)
	wantCode(t, verr, "argocd.url.missing")
	if verr != nil && (verr.Absent == "" || verr.Input != "url") {
		t.Errorf("a tile has nothing to say of it: %s", told(t, nil, verr))
	}
}

// A server may be under a path of its own, and an address is written with a slash
// at its end as often as not.
func TestAServerUnderAPathIsAskedThere(t *testing.T) {
	srv := argo(t, map[string]string{"/v1/clusters": `{}`})
	var asked []string
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		http.StripPrefix("/argo", srv.Config.Handler).ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	for _, end := range []string{"/argo", "/argo/"} {
		if _, verr := outcome(t, "argocd.cluster.list", map[string]any{"url": front.URL + end, "token": fakeToken}, false); verr != nil {
			t.Error(told(t, nil, verr))
		}
	}
	if !slices.Equal(asked, []string{"/argo/api/v1/clusters", "/argo/api/v1/clusters"}) {
		t.Errorf("it asked %q", asked)
	}
	_, verr := outcome(t, "argocd.app.show", map[string]any{"url": front.URL + "/argo", "token": fakeToken, "app": "nobody"}, false)
	wantCode(t, verr, "argocd.app.denied")
}

func TestANameThatNamesNoApplicationIsNotAsked(t *testing.T) {
	srv := argo(t, nil)
	for _, name := range []string{"..", "../shop", "shop/..", "a/b/c", "/shop", "shop/", "-shop", "team-a/-shop", "-team/shop", "Shop", "shop?x=1",
		"shop%2f..", "shop#a", "shop ", " shop", "shop\n", "sh op", ".shop", "shop.", "a..b", "team.a/shop", strings.Repeat("a", 254),
		strings.Repeat("a", 64) + "/shop"} {
		for _, id := range []string{"argocd.app.show", "argocd.app.sync", "argocd.app.refresh", "argocd.app.diff"} {
			for _, dry := range []bool{false, true} {
				_, verr := outcome(t, id, srv.inputs(map[string]any{"app": name}), dry)
				if verr == nil || verr.Code != "argocd.app.invalid" || verr.Input != "app" {
					t.Errorf("%s of %q: %s", id, name, told(t, nil, verr))
				}
			}
		}
	}
	if len(srv.asked) > 0 {
		t.Errorf("the server was asked %q", srv.asked)
	}
	for _, name := range []string{"shop", "shop.v2", "9shop", "team-a/shop", strings.Repeat("a", 253)} {
		if _, verr := srv.run(t, "argocd.app.show", map[string]any{"app": name}); verr == nil || verr.Code == "argocd.app.invalid" {
			t.Errorf("%q: %s", name, told(t, nil, verr))
		}
	}
}

// ask runs id as the host does on a surface, in's values resolved over the
// declared defaults and a tunnel in names opened.
func ask(t *testing.T, id string, in plugin.Inputs, surface plugin.Surface) (view.View, *view.Error) {
	t.Helper()
	v, err := declared(t, id).Run(context.Background(), plugin.ResolveRequest(declared(t, id), in, false, false).WithSurface(surface))
	if err == nil {
		return v, nil
	}
	verr, ok := err.(*view.Error)
	if !ok {
		t.Fatalf("%s: %v is no coded refusal", id, err)
	}
	return v, verr
}

// Argo CD makes itself a certificate for the names of its own Service. Through a
// forward the host fills url with an end on this machine, which the certificate
// is not for: its CA and the name in tls-server-name are what the call is checked
// by.
func TestAServerBehindAForwardIsCheckedForItsOwnName(t *testing.T) {
	ca := newAuthority(t)
	fake := argo(t, map[string]string{"/v1/clusters": `{}`})
	srv := serveTLS(t, ca.issue(t, time.Now().Add(time.Hour), "argocd-server"), fake.Config.Handler.ServeHTTP)
	reach := func(name string) *view.Error {
		values := map[string]any{"url": srv.URL, "ca-file": ca.file, "token": fakeToken, "tls-server-name": name}
		_, verr := ask(t, "argocd.cluster.list", plugin.Inputs{Profile: values, ProfileName: "lab", Tunnel: plugin.TunnelKube,
			Coordinate: "kube:lab/argocd/svc/argocd-server:443"}, plugin.SurfaceCLI)
		return verr
	}
	if verr := reach("argocd-server"); verr != nil {
		t.Error(told(t, nil, verr))
	}
	wantCode(t, reach("somebody-else"), "argocd.tls.name")
}

// A hint names an input and a capability as its reader does: a flag and a command
// at a terminal, an argument and a tool to an agent, which has neither.
func TestARefusalIsWordedForItsSurface(t *testing.T) {
	srv := argo(t, driftedAnswers())
	long := listAnswers(slices.Repeat([]string{listed("a", "argocd", "Synced", "Healthy", "")}, 3)...)
	many := argo(t, long)
	for surface, want := range map[plugin.Surface][4]string{
		plugin.SurfaceCLI: {"`rta argocd app list`", "`rta argocd resource list`", "--limit", "`rta argocd app refresh`"},
		plugin.SurfaceMCP: {"argocd_app_list", "argocd_resource_list", `"limit"`, "argocd_app_refresh"},
		plugin.SurfaceTUI: {"argocd.app.list", "argocd.resource.list", "limit box", "argocd.app.refresh"},
	} {
		given := func(more map[string]any) plugin.Inputs { return plugin.Inputs{Caller: srv.inputs(more)} }
		_, denied := ask(t, "argocd.app.show", given(map[string]any{"app": "nobody"}), surface)
		_, absent := ask(t, "argocd.app.diff", given(map[string]any{"app": "shop", "kind": "Pod"}), surface)
		_, unseen := ask(t, "argocd.app.sync", plugin.Inputs{Caller: argo(t, map[string]string{"/v1/applications/shop": strings.Replace(drifted,
			`"status":"OutOfSync","revision"`, `"status":"Synced","revision"`, 1)}).inputs(map[string]any{"app": "shop"})}, surface)
		v, verr := ask(t, "argocd.app.list", plugin.Inputs{Caller: many.inputs(map[string]any{"limit": 2})}, surface)
		if verr != nil {
			t.Fatal(told(t, nil, verr))
		}
		for i, hint := range []string{denied.Hint, absent.Hint, v.(view.Table).Warnings[0].Hint, unseen.Hint} {
			if !strings.Contains(hint, want[i]) {
				t.Errorf("on %s the hint is %q, want %q in it", surface, hint, want[i])
			}
			if surface == plugin.SurfaceMCP && (strings.Contains(hint, "--") || strings.Contains(hint, "rta argocd")) {
				t.Errorf("an agent is told %q", hint)
			}
		}
	}
}

// A controller that does not take the application up leaves the request waiting,
// and the comparison is asked for all the same.
func TestARefreshThatIsNotDoneSaysItWasAsked(t *testing.T) {
	_, verr := unanswered(t, 50*time.Millisecond)
	wantCode(t, verr, "argocd.refresh.unfinished")
}

func unanswered(t *testing.T, wait time.Duration) (view.View, *view.Error) {
	t.Helper()
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.URL.Query().Has("refresh") {
			_, _ = w.Write([]byte(drifted))
			return
		}
		select {
		case <-done:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(done) })
	defer func(d time.Duration) { refreshWait = d }(refreshWait)
	refreshWait = wait
	return outcome(t, "argocd.app.refresh", map[string]any{"url": srv.URL, "token": fakeToken, "app": "shop"}, false)
}

// An application by another name is somebody else's, whichever of them answered.
func TestAnAnswerOfAnotherApplicationIsNone(t *testing.T) {
	for _, name := range []string{"other", "../../../../../applications/other?refresh=hard", ""} {
		srv := argo(t, map[string]string{"/v1/applications/shop": quoted(t, fields{"metadata": fields{"name": name, "namespace": "argocd"}})})
		for _, c := range Plugin().Capabilities {
			if hasInput(c.ID, "app") {
				_, verr := srv.run(t, c.ID, fields{"app": "shop"})
				wantCode(t, verr, "argocd.response.mismatch")
			}
		}
		if slices.ContainsFunc(srv.asked, func(s string) bool { return s != "/v1/applications/shop" }) {
			t.Errorf("it asked %q", srv.asked)
		}
	}
	_, verr := argo(t, map[string]string{"/v1/applications/shop?appNamespace=team-a": drifted}).run(t, "argocd.app.show", fields{"app": "team-a/shop"})
	wantCode(t, verr, "argocd.response.mismatch")
}

// Something before Argo CD, or Argo CD itself, may say back what it was called
// with, in a name as well as in a sentence.
func TestNoAnswerRepeatsTheTokenItWasAskedWith(t *testing.T) {
	message := "upstream refused: Authorization: Bearer " + fakeToken
	app := saying(message, nil)
	app["status"].(fields)["conditions"] = list{fields{"type": fakeToken, "message": message}}
	app["status"].(fields)["health"] = fields{"status": fakeToken}
	wantUnsaid(t, app, fakeToken)
	srv := argo(t, map[string]string{
		"/v1/applications": quoted(t, fields{"items": list{app}}),
		"/v1/clusters":     quoted(t, fields{"items": list{fields{"name": fakeToken, "connectionState": fields{"status": "Failed", "message": message}}}}),
		"/v1/repositories": quoted(t, fields{"items": list{fields{"repo": "https://" + fakeToken, "connectionState": fields{"status": "Failed", "message": message}}}}),
		"/version":         quoted(t, fields{"Version": fakeToken})})
	for _, id := range []string{"argocd.overview", "argocd.app.list", "argocd.cluster.list", "argocd.repo.list"} {
		v, verr := srv.run(t, id, nil)
		if text := told(t, v, verr); verr != nil || strings.Contains(text, fakeToken) {
			t.Errorf("%s: %s", id, text)
		}
	}
}

// A call that ends before its answer does may end with words of the server's, as
// an HTTP/2 one does.
func TestACallThatEndsEarlyRepeatsNoToken(t *testing.T) {
	in := plugin.Inputs{Caller: fields{"url": "http://127.0.0.1:1", "token": fakeToken}}
	s, verr := connect(plugin.ResolveRequest(declared(t, "argocd.overview"), in, false, false))
	if verr != nil {
		t.Fatal(told(t, nil, verr))
	}
	verr = s.refused(errors.New("server sent GOAWAY: Bearer " + fakeToken + " is no good"))
	wantCode(t, verr, "argocd.conn.failed")
	if text := told(t, nil, verr); strings.Contains(text, fakeToken) || !strings.Contains(text, "GOAWAY") {
		t.Error(text)
	}
}

// One too short to be looked for in the JSON goes out of the sentences still.
func TestAShortTokenIsNotRepeatedEither(t *testing.T) {
	short := made("s3", "cr3")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/repositories" {
			w.WriteHeader(http.StatusBadGateway)
		}
		_, _ = w.Write([]byte(`{"error":"no ` + short + `","items":[{"name":"x","connectionState":{"message":"no ` + short + `"}}]}`))
	}))
	defer srv.Close()
	for _, id := range []string{"argocd.cluster.list", "argocd.repo.list"} {
		v, verr := outcome(t, id, fields{"url": srv.URL, "token": short}, false)
		if text := told(t, v, verr); strings.Contains(text, short) || !strings.Contains(text, "no "+hidden) {
			t.Errorf("%s: %s", id, text)
		}
	}
}

// A cluster and a repository are answered without their credentials, and what a
// server that forgot one says of it is no less one.
func TestAConnectionRepeatsNoCredentialOfIts(t *testing.T) {
	pass := made("hunt", "er2x9")
	state := fields{"status": "Failed", "message": "refused " + pass}
	srv := argo(t, map[string]string{
		"/v1/clusters": quoted(t, fields{"items": list{fields{"name": "x", "config": fields{"password": pass}, "connectionState": state},
			fields{"name": "y", "server": "https://u:" + pass + "@h.example.com", "connectionState": state}}}),
		"/v1/repositories": quoted(t, fields{"items": list{fields{"repo": "https://x/y", "sshPrivateKey": "BEGIN\n" + pass + "\nEND", "connectionState": state},
			fields{"repo": "u:" + pass + "@git.example.com/a", "connectionState": state}}})})
	for _, id := range []string{"argocd.cluster.list", "argocd.repo.list"} {
		v, verr := srv.run(t, id, nil)
		if text := told(t, v, verr); verr != nil || strings.Contains(text, pass) {
			t.Errorf("%s: %s", id, text)
		}
	}
}

// Half a value is one still, so a refusal is cut to its length last.
func TestARefusalIsCutBehindItsValues(t *testing.T) {
	pass := made("correcthorse", "batterystaple")
	answers := driftedAnswers()
	answers["/v1/applications/shop"] = strings.Replace(drifted, `"path":"web"`, `"path":"web","helm":{"values":"p: `+pass+`"}`, 1)
	for _, before := range []int{0, 260, 279, 290} {
		answers["POST /v1/applications/shop/sync"] = `400 ` + quoted(t, fields{"message": strings.Repeat("x", before) + " " + pass + " is refused"})
		_, verr := argo(t, answers).run(t, "argocd.app.sync", fields{"app": "shop"})
		if text := told(t, nil, verr); verr == nil || strings.Contains(text, pass[:8]) {
			t.Errorf("behind %d letters: %s", before, text)
		}
	}
}

// What an application is refused for is told by Argo CD's own words, whichever
// values the application has.
func TestAValueInTheWordsOfARefusalDoesNotHideWhatItIs(t *testing.T) {
	answers := driftedAnswers()
	answers["/v1/applications/shop"] = strings.Replace(drifted, `"path":"web"`, `"path":"web","helm":{"values":"a: blocked\nb: denied\n"}`, 1)
	for answer, code := range map[string]string{`403 {"message":"cannot sync: blocked by sync window"}`: "argocd.sync.window",
		`403 {"message":"permission denied: applications, sync, default/shop"}`: "argocd.denied"} {
		answers["POST /v1/applications/shop/sync"] = answer
		_, verr := argo(t, answers).run(t, "argocd.app.sync", fields{"app": "shop"})
		wantCode(t, verr, code)
	}
}

// A redirect to any other address is refused, under each of its codes, and an
// address with more in it than one is not called.
func TestTheTokenIsSentToTheAddressGivenAlone(t *testing.T) {
	far := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("%s arrived with Authorization %q", r.URL, r.Header.Get("Authorization"))
	}))
	defer far.Close()
	for _, to := range []string{far.URL, strings.Replace(far.URL, "127.0.0.1", "localhost", 1), strings.TrimPrefix(far.URL, "http:"),
		strings.Replace(far.URL, "http://", "http://u:p@", 1), strings.Replace(far.URL, "http", "https", 1)} {
		for _, code := range []int{301, 302, 303, 307, 308} {
			near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", to+"/x?token="+fakeToken)
				w.WriteHeader(code)
			}))
			_, verr := outcome(t, "argocd.overview", fields{"url": near.URL, "token": fakeToken}, false)
			if verr == nil || strings.Contains(told(t, nil, verr), fakeToken) {
				t.Errorf("%d to %s: %s", code, to, told(t, nil, verr))
			}
			near.Close()
		}
	}
	for _, base := range []string{"https://u:" + fakeToken + "@h", "https://h?x=" + fakeToken, "https://h#" + fakeToken, "ftp://h",
		"https://u:a/" + fakeToken + "@h"} {
		_, verr := outcome(t, "argocd.overview", fields{"url": base, "token": fakeToken}, false)
		wantCode(t, verr, "argocd.url.invalid")
		if strings.Contains(told(t, nil, verr), fakeToken) {
			t.Errorf("%s: %s", base, told(t, nil, verr))
		}
	}
}
