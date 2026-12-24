package main

import (
	"context"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// unwrappedAs is the page of vault.wrap.get when the token held answer.
func unwrappedAs(t *testing.T, answer string) (view.KeyValue, error) {
	t.Helper()
	srv, _ := recordingVault(t, map[string]string{"/v1/sys/wrapping/unwrap": answer})
	v, err := runWrapGet(context.Background(), vaultReq(t, "vault.wrap.get", srv.URL, map[string]any{"wrapping-token": "made-up"}))
	page, _ := v.(view.KeyValue)
	return page, err
}

// Vault wraps any answer, and a login's has no data: the token it gave is beside
// it. The page of one was empty, the call had succeeded, and the one read the
// wrapping token had was spent, so the login was lost with nothing said. A token
// that never expires says so, since "0s" reads as one that is out of time. The
// policies are names somebody chose, and one called failover is no failure.
func TestAWrappedLoginIsTheTokenItGave(t *testing.T) {
	page, err := unwrappedAs(t, `{"data":null,"auth":{"client_token":"made-up-login","accessor":"made-up-accessor",`+
		`"policies":["failover","app"],"lease_duration":3600,"renewable":true}}`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"token": "made-up-login", "token_accessor": "made-up-accessor", "token_policies": "failover, app",
		"token_duration": "1h", "token_renewable": "true"}
	got := pairsOf(t, page)
	for line, value := range want {
		if got[line] != value {
			t.Errorf("%s = %q, want %q", line, got[line], value)
		}
	}
	if len(got) != len(want) || len(page.Redacted) != 0 {
		t.Errorf("the page is %+v, want %v and no mask", page, want)
	}
	if got := pairOf(page, "token_policies"); got.Status != view.StatusPlain {
		t.Errorf("the policies are graded %q, want a line nothing grades", got.Status)
	}

	page, err = unwrappedAs(t, `{"auth":{"client_token":"made-up-login","policies":["root"],"lease_duration":0}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := pairsOf(t, page)["token_duration"]; got != "does not expire" {
		t.Errorf("a token with no end lasts %q", got)
	}
}

// A credential Vault issued ends with its lease, and the lease's id is what
// renews it, revokes it and asks after it (vault.lease.show). It is beside the
// data too, and once the wrapping token is spent nothing else holds it.
func TestAWrappedCredentialNamesItsLease(t *testing.T) {
	page, err := unwrappedAs(t, `{"lease_id":"database/creds/app/made-up","lease_duration":600,"renewable":true,`+
		`"data":{"username":"v-app","password":"made-up"}}`)
	if err != nil {
		t.Fatal(err)
	}
	got := pairsOf(t, page)
	for line, value := range map[string]string{"username": "v-app", "password": "made-up",
		"lease_id": "database/creds/app/made-up", "lease_duration": "10m", "lease_renewable": "true"} {
		if got[line] != value {
			t.Errorf("%s = %q, want %q", line, got[line], value)
		}
	}

	// A secret somebody wrapped has no lease, and no line for one.
	page, err = unwrappedAs(t, `{"lease_id":"","lease_duration":0,"data":{"password":"made-up"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := pairsOf(t, page); len(got) != 1 {
		t.Errorf("the page of a wrapped secret is %v, want its one field", got)
	}
}

// And a token that held nothing at all says that, where a page with no line on
// it said the call had gone well.
func TestAnUnwrapThatHeldNothingSaysSo(t *testing.T) {
	_, err := unwrappedAs(t, `{"request_id":"made-up","data":null}`)
	if ve := view.AsError(err, ""); err == nil || ve.Code != "vault.answer.empty" {
		t.Errorf("an empty answer is %+v, want the refusal that names it", err)
	}
}
