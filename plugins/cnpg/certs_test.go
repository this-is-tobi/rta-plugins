package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// certsExpiring is a cluster whose certificates expire that long from now, by the
// name of their Secrets, in the spelling the operator writes them in. The operator
// names the ones it generates <cluster>-ca, -server and -replication, and the CRD
// documents the ones it is given under spec.certificates
// (https://cloudnative-pg.io/documentation/current/certificates/).
func certsExpiring(in map[string]time.Duration) cluster {
	c := healthy()
	c.Status.Certificates.Expirations = map[string]string{}
	for secret, d := range in {
		c.Status.Certificates.Expirations[secret] = time.Now().Add(d).UTC().Format("2006-01-02 15:04:05 -0700 MST")
	}
	return c
}

func certificateFinding(c cluster) (grade, detail string) {
	for _, row := range problemTable(c, pointers{}).Rows {
		if row[0] == "certificates" {
			return row[1], row[2]
		}
	}
	return "", ""
}

// The operator renews a certificate it generated seven days before it expires, so
// one it has not renewed by then is late, and one of twenty days is a cluster with
// nothing wrong.
func TestACertificateTheOperatorRenewsIsLateOnlyPastItsRenewal(t *testing.T) {
	for left, want := range map[time.Duration]string{
		89 * day:            "",
		20 * day:            "",
		7*day - time.Hour:   "",
		6*day + time.Minute: "",
		6*day - time.Minute: "warn",
		time.Hour:           "warn",
		-time.Hour:          "fail",
	} {
		grade, detail := certificateFinding(certsExpiring(map[string]time.Duration{"app-db-server": left}))
		if grade != want {
			t.Errorf("with %s left it is graded %q (%q), want %q", left, grade, detail, want)
		}
		if grade == "warn" && !strings.Contains(detail, "the operator renews it 7 days before that, and has not") {
			t.Errorf("detail = %q, want it to say whose turn it was", detail)
		}
	}
}

// One somebody supplied is theirs to renew, a month ahead, and the page does not
// send them to the operator for it.
func TestACertificateSomebodySuppliedIsTheirsAMonthAhead(t *testing.T) {
	for left, want := range map[time.Duration]string{
		31 * day:             "",
		30*day - time.Minute: "warn",
		-time.Hour:           "fail",
	} {
		c := certsExpiring(map[string]time.Duration{"corp-server-tls": left})
		c.Spec.Certificates.ServerTLSSecret = "corp-server-tls"
		grade, detail := certificateFinding(c)
		if grade != want {
			t.Errorf("with %s left it is graded %q (%q), want %q", left, grade, detail, want)
		}
		if grade == "warn" && (!strings.Contains(detail, "whoever issued it renews it") || strings.Contains(detail, "has not")) {
			t.Errorf("detail = %q, want it to say whose it is", detail)
		}
	}
}

// The first to expire may be the one the operator is about to renew.
func TestTheCertificateThatIsNamedIsTheOneThatIsLate(t *testing.T) {
	c := certsExpiring(map[string]time.Duration{
		"app-db-replication": 20 * day, "corp-ca": 25 * day, "corp-server-tls": 26 * day,
	})
	c.Spec.Certificates.ServerCASecret, c.Spec.Certificates.ServerTLSSecret = "corp-ca", "corp-server-tls"
	grade, detail := certificateFinding(c)
	if grade != "warn" || !strings.HasPrefix(detail, "corp-ca expires in 24d (and 1 more) — ") {
		t.Errorf("%q %q, want the first of the supplied ones and that there is another", grade, detail)
	}
	if v := overviewOf(t, c)["Certificates"]; !strings.Contains(v, "19d (app-db-replication), renewed by the operator") {
		t.Errorf("Certificates = %q, want the first to expire and who renews it", v)
	}
}

// Each of the four Secrets may be supplied on its own, by the names the CRD gives
// them.
func TestEverySecretAClusterMayBringIsReadFromItsSpec(t *testing.T) {
	for _, field := range []string{"serverCASecret", "serverTLSSecret", "clientCASecret", "replicationTLSSecret"} {
		doc := aCluster("app-db", "prod", func(c map[string]any) {
			c["spec"].(map[string]any)["certificates"] = map[string]any{field: "corp"}
			c["status"].(map[string]any)["certificates"] = map[string]any{"expirations": map[string]any{
				"corp": time.Now().Add(20 * day).UTC().Format("2006-01-02 15:04:05 -0700 MST"),
			}}
		})
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var c cluster
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		if grade, detail := certificateFinding(c); grade != "warn" {
			t.Errorf("%s: %q %q, want the certificate somebody has to renew", field, grade, detail)
		}
	}
}
