package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// selfSignedPEM builds a base64'd PEM the way a `kubernetes.io/tls` Secret's
// tls.crt field holds one, with the given expiry — everything certRow is
// meant to judge. No key is attached here because certRow has no use for one;
// that is a property of this helper, not of the wire, where the key does
// arrive (see the package comment in cert.go, and the test at the bottom of
// this file that pins what actually happens to it).
func selfSignedPEM(t *testing.T, cn string, notAfter time.Time) string {
	t.Helper()
	return certPEM(t, cn, notAfter.Add(-24*time.Hour), notAfter)
}

// certPEM is selfSignedPEM for a certificate whose whole life matters, which is
// what says how much of it is left.
func certPEM(t *testing.T, cn string, notBefore, notAfter time.Time) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return base64.StdEncoding.EncodeToString(block)
}

// certRowOf is what a listing prints of a Secret's tls.crt: the subject and the
// status at the moment of asking.
func certRowOf(b64PEM string) (subject, status string) {
	c := parseCert(b64PEM)
	return c.Subject, c.status(time.Now())
}

func TestCertRow(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		pem := selfSignedPEM(t, "healthy.example.com", time.Now().Add(90*24*time.Hour))
		subject, status := certRowOf(pem)
		if subject != "healthy.example.com" || status != "ok" {
			t.Errorf("certRow = %q, %q, want healthy.example.com, ok", subject, status)
		}
	})

	t.Run("expiring soon", func(t *testing.T) {
		pem := selfSignedPEM(t, "soon.example.com", time.Now().Add(10*24*time.Hour))
		_, status := certRowOf(pem)
		if status != "expiring soon" {
			t.Errorf("certRow status = %q, want expiring soon", status)
		}
	})

	t.Run("expired", func(t *testing.T) {
		pem := selfSignedPEM(t, "gone.example.com", time.Now().Add(-24*time.Hour))
		_, status := certRowOf(pem)
		if status != "expired" {
			t.Errorf("certRow status = %q, want expired", status)
		}
	})

	t.Run("not base64", func(t *testing.T) {
		_, status := certRowOf("not valid base64!!!")
		if status != "invalid — tls.crt is not valid base64" {
			t.Errorf("certRow status = %q, want the base64 diagnosis", status)
		}
	})

	t.Run("not a certificate", func(t *testing.T) {
		garbage := base64.StdEncoding.EncodeToString([]byte("hello"))
		_, status := certRowOf(garbage)
		if status != "invalid — tls.crt has no parseable certificate" {
			t.Errorf("certRow status = %q, want the no-certificate diagnosis", status)
		}
	})
}

func TestCertPressure(t *testing.T) {
	cert := func(name string, notAfter time.Time) tlsCert {
		return tlsCert{Namespace: "prod", Name: name, NotAfter: notAfter}
	}
	certs := []tlsCert{
		cert("web-tls", time.Now().Add(-time.Hour)),
		cert("api-tls", time.Now().Add(5*24*time.Hour)),
		cert("fine-tls", time.Now().Add(365*24*time.Hour)),
		// No expiry to compare: the zero time is long past, and an invalid
		// certificate counted as expired would say the wrong thing about it.
		{Namespace: "prod", Name: "bad-tls", Problem: "tls.crt is not valid base64"},
	}

	trouble := certPressure(certs, time.Now())
	for name, got := range map[string][]tlsCert{
		"web-tls": trouble.expired, "bad-tls": trouble.invalid, "api-tls": trouble.soon,
	} {
		if len(got) != 1 || got[0].Name != name {
			t.Errorf("%v, want %s alone", got, name)
		}
	}
}

// What names a certificate first is what is wanted first: of the ones about to
// lapse the one with least left, and of the lapsed the one that lapsed last, which
// is the outage of today and not a Secret nobody has used for a year.
func TestTheCertificateNamedFirstIsTheMostPressing(t *testing.T) {
	now := time.Now()
	cert := func(name string, left time.Duration) tlsCert {
		return tlsCert{Namespace: "prod", Name: name, NotAfter: now.Add(left)}
	}
	trouble := certPressure([]tlsCert{cert("a", 20*day), cert("b", 3*day), cert("c", -300*day), cert("d", -time.Hour)}, now)
	if len(trouble.soon) != 2 || trouble.soon[0].Name != "b" {
		t.Errorf("about to lapse: %v, want b first", trouble.soon)
	}
	if len(trouble.expired) != 2 || trouble.expired[0].Name != "d" {
		t.Errorf("lapsed: %v, want d first", trouble.expired)
	}
}

// managedSecret is a TLS Secret as the controller that keeps it leaves it. For
// cert-manager that is the annotations it writes with the certificate, of which
// certificate-name is the Certificate that renews it (cert-manager,
// pkg/apis/certmanager/v1/types.go, CertificateNameKey; the example of
// https://cert-manager.io/docs/usage/certificate/), and for CloudNativePG the
// Cluster that owns the Secret (cloudnative-pg,
// internal/controller/cluster_pki.go, SetAsOwnedBy).
func managedSecret(t *testing.T, by renewer, name, crt string) string {
	t.Helper()
	metadata := obj{"name": name, "namespace": "prod"}
	switch by {
	case certManager:
		metadata["annotations"] = obj{
			"cert-manager.io/certificate-name": name, "cert-manager.io/issuer-kind": "ClusterIssuer",
			"cert-manager.io/issuer-name": "letsencrypt", "cert-manager.io/common-name": "www.example.com",
		}
	case cloudNativePG:
		metadata["ownerReferences"] = []obj{{"apiVersion": "postgresql.cnpg.io/v1", "kind": "Cluster",
			"name": "pg", "controller": true}}
	}
	return jsonOf(t, obj{"metadata": metadata, "data": obj{"tls.crt": crt}})
}

// A certificate a controller renews is nobody's work until the controller is late:
// cert-manager renews with a third of the life left, or as late as the Certificate's
// renewBefore says (its documentation's own example is fifteen days of ninety), and
// CloudNativePG a ninety-day one with seven days left. Read on a person's thirty
// days, each of them was amber for days of every renewal cycle of a healthy cluster.
func TestACertificateAControllerRenewsWarnsOnceItsRenewalIsOverdue(t *testing.T) {
	for name, tc := range map[string]struct {
		by         renewer
		life, left time.Duration
		want       string
	}{
		"nobody known, just inside thirty days": {"", 90 * day, 30*day - time.Hour, "expiring soon"},
		"nobody known, just outside":            {"", 90 * day, 30*day + time.Hour, "ok"},

		"cert-manager, renewing at a third":             {certManager, 90 * day, 29 * day, "ok"},
		"cert-manager, its documentation's renewBefore": {certManager, 90 * day, 15*day - time.Hour, "ok"},
		"cert-manager, an eighth left and an hour":      {certManager, 90 * day, 90*day/8 + time.Hour, "ok"},
		"cert-manager, an eighth left less an hour":     {certManager, 90 * day, 90*day/8 - time.Hour, "expiring — cert-manager has not renewed it"},
		"cert-manager, a year with a month's notice":    {certManager, 365 * day, 29 * day, "ok"},
		"cert-manager, a year and three weeks left":     {certManager, 365 * day, 21*day - time.Hour, "expiring — cert-manager has not renewed it"},
		"cert-manager, a day-long one with four hours":  {certManager, day, 4 * time.Hour, "ok"},
		"cert-manager, a day-long one with two hours":   {certManager, day, 2 * time.Hour, "expiring — cert-manager has not renewed it"},

		"CloudNativePG, eight days left":               {cloudNativePG, 90 * day, 8 * day, "ok"},
		"CloudNativePG, renewed at its next reconcile": {cloudNativePG, 90 * day, 7*day - time.Hour, "ok"},
		"CloudNativePG, a day past its renewal":        {cloudNativePG, 90 * day, 6*day - time.Hour, "expiring — CloudNativePG has not renewed it"},

		"expired whoever renews it": {certManager, 90 * day, -time.Hour, "expired"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newScriptedCluster(t)
			notAfter := time.Now().Add(tc.left)
			c.secrets([]string{managedSecret(t, tc.by, "web-tls", certPEM(t, "web", notAfter.Add(-tc.life), notAfter))})
			table := certListRun(t, map[string]any{"namespace": "prod"}).(view.Table)
			row := table.Rows[0]
			if got := row[columnNamed(table.Columns, "status")]; got != tc.want {
				t.Errorf("status = %q, want %q", got, tc.want)
			}
			if got := row[columnNamed(table.Columns, "renewed by")]; got != string(tc.by) {
				t.Errorf("renewed by = %q, want %q", got, tc.by)
			}
		})
	}
}

// Only the Cluster of CloudNativePG renews the Secret it owns: another operator's
// kind of the same name says nothing of a renewal, and neither does a Secret with no
// owner at all.
func TestAnOwnerThatRenewsNothingLeavesAPersonsThirtyDays(t *testing.T) {
	c := newScriptedCluster(t)
	notAfter := time.Now().Add(20 * 24 * time.Hour)
	c.secrets([]string{jsonOf(t, obj{
		"metadata": obj{"name": "web-tls", "namespace": "prod",
			"ownerReferences": []obj{{"apiVersion": "cluster.x-k8s.io/v1beta1", "kind": "Cluster", "name": "eu"}}},
		"data": obj{"tls.crt": certPEM(t, "web", notAfter.Add(-90*24*time.Hour), notAfter)},
	})})
	table := certListRun(t, map[string]any{"namespace": "prod"}).(view.Table)
	if got := table.Rows[0][columnNamed(table.Columns, "status")]; got != "expiring soon" {
		t.Errorf("status = %q, want expiring soon", got)
	}
}

// The claim this replaces was that tls.key "is never requested" — false, and
// false in a way no test caught because the struct omitting the field looks
// like proof until you check the wire. There is no field projection for a
// Secret's data in the Kubernetes API, so the key always arrives; what this
// capability controls is only what happens next. That is the property pinned
// here: a Secret carrying private key material renders a certificate and
// nothing else, with the key surviving nowhere in the result.
func TestThePrivateKeyArrivesAndIsDroppedRatherThanRendered(t *testing.T) {
	const marker = "MARKER-PRIVATE-KEY-MUST-NEVER-BE-RENDERED"
	encodedKey := base64.StdEncoding.EncodeToString([]byte(marker))
	crt := selfSignedPEM(t, "kept.example.com", time.Now().Add(90*24*time.Hour))

	withFixtureKubectl(t, `{"items":[{"metadata":{"name":"web-tls","namespace":"prod"},"data":{`+
		`"tls.crt":"`+crt+`","tls.key":"`+encodedKey+`"}}]}`)

	v, err := runCertList(context.Background(), saReq(plugin.SurfaceCLI, false, map[string]any{
		"namespace": "prod",
	}))
	if err != nil {
		t.Fatal(err)
	}
	rendered := fmt.Sprintf("%#v", v)
	if !strings.Contains(rendered, "kept.example.com") {
		t.Fatalf("the certificate sharing the Secret with the key was not read:\n%s", rendered)
	}
	for _, forbidden := range []string{marker, encodedKey} {
		if strings.Contains(rendered, forbidden) {
			t.Errorf("private key material reached the rendered view:\n%s", rendered)
		}
	}
}
