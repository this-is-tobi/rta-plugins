package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A token as Vault's own lookup answers it, from the sample of
// https://developer.hashicorp.com/vault/api-docs/auth/token#lookup-a-token-self:
// a login of 32 days, renewable, ten seconds old. creation_ttl is what the token
// was made with and never changes; ttl is what is left, and a renewal sets it
// back to creation_ttl, or to period where there is one
// (https://developer.hashicorp.com/vault/docs/concepts/tokens#periodic-tokens).
func lookedUp(changed map[string]any) map[string]any {
	created := time.Now().Add(-10 * time.Second)
	data := map[string]any{
		"creation_time": created.Unix(), "creation_ttl": 2764800, "ttl": 2764790,
		"expire_time": created.Add(2764800 * time.Second).UTC().Format(time.RFC3339Nano),
		"issue_time":  created.UTC().Format(time.RFC3339Nano), "explicit_max_ttl": 0,
		"num_uses": 0, "orphan": true, "path": "auth/ldap2/login/tesla", "display_name": "ldap2-tesla",
		"policies": []string{"default", "testgroup2-policy"}, "renewable": true,
	}
	for k, v := range changed {
		data[k] = v
	}
	return data
}

func overviewWithToken(t *testing.T, data map[string]any) view.KeyValue {
	t.Helper()
	body, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		t.Fatal(err)
	}
	routes := vaultRoutes(t)
	routes["/v1/auth/token/lookup-self"] = string(body)
	kv, _ := compactOf(t, routes)
	assertFitsATile(t, kv)
	return kv
}

// A token in the last tenth of what a renewal gives it, and in the last week
// whatever that is, is one nothing renews. What renews a token does it sooner:
// Vault's own client at a third of its life left, and it gives up on a token it
// may not extend between a fifth and a tenth, to log in for another.
func TestATokenIsGradedInTheLastTenthOfItsLife(t *testing.T) {
	const minute, hour, day = 60, 3600, 86400
	for name, tc := range map[string]struct {
		data map[string]any
		row  string
		warn string
	}{
		"the sample of Vault's documentation": {nil, "expires in 32d, renewable", ""},
		"32 days, a tenth left":               {map[string]any{"ttl": 276480}, "expires in 3d4h, renewable", ""},
		"32 days, a second less":              {map[string]any{"ttl": 276479}, "expires in 3d4h, renewable", "the token expires in 3d4h"},
		"a year, eight days left": {map[string]any{"creation_ttl": 365 * day, "ttl": 8 * day, "renewable": false},
			"expires in 8d, not renewable", ""},
		"a year, a week left": {map[string]any{"creation_ttl": 365 * day, "ttl": 7 * day, "renewable": false},
			"expires in 7d, not renewable", ""},
		"a year, under a week left": {map[string]any{"creation_ttl": 365 * day, "ttl": 7*day - hour, "renewable": false},
			"expires in 6d23h, not renewable", "the token expires in 6d23h"},
		"a login of an hour, ten minutes left":  {map[string]any{"creation_ttl": hour, "ttl": 10 * minute}, "expires in 10m, renewable", ""},
		"a login of an hour, five minutes left": {map[string]any{"creation_ttl": hour, "ttl": 5 * minute}, "expires in 5m, renewable", "the token expires in 5m"},
		"a period of a day where a client renews it": {map[string]any{"period": day, "creation_ttl": day, "ttl": 8 * hour},
			"expires in 8h, renewable", ""},
		"a period of a day nothing renewed": {map[string]any{"period": day, "creation_ttl": day, "ttl": 2 * hour},
			"expires in 2h, renewable", "the token expires in 2h"},
		"a period shorter than what it was made with": {map[string]any{"period": hour, "creation_ttl": 30 * day, "ttl": 40 * minute},
			"expires in 40m, renewable", ""},
		"how long it was made for is not said": {map[string]any{"creation_ttl": nil, "ttl": 1 * minute}, "expires in 1m, renewable", ""},
		"in its last second":                   {map[string]any{"ttl": 0}, "expires now", "the token expires now"},
	} {
		t.Run(name, func(t *testing.T) {
			kv := overviewWithToken(t, lookedUp(tc.data))
			assertToken(t, kv, tc.row, tc.warn)
		})
	}
}

// An explicit max TTL is the end of a token whatever renews it. The end of one
// with a period is news, since a token is given a period to be renewed for ever;
// one without a period is a login, which what made it makes again, and is held to
// its last tenth like any other.
func TestATokenWithAPeriodIsGradedForTheEndNoRenewalMoves(t *testing.T) {
	const hour, day = 3600, 86400
	at := func(left int, changed map[string]any) map[string]any {
		created := time.Now().Add(-time.Duration(30*day-left) * time.Second)
		data := lookedUp(changed)
		data["explicit_max_ttl"], data["creation_time"] = 30*day, created.Unix()
		data["expire_time"] = time.Now().Add(time.Duration(changed["ttl"].(int)) * time.Second).UTC().Format(time.RFC3339Nano)
		return data
	}
	for name, tc := range map[string]struct {
		data map[string]any
		row  string
		warn string
	}{
		"ten days from it": {at(10*day, map[string]any{"period": day, "creation_ttl": day, "ttl": 20 * hour}),
			"expires in 20h, renewable", ""},
		"two days from it": {at(2*day, map[string]any{"period": day, "creation_ttl": day, "ttl": 20 * hour}),
			"ends in 2d for good (explicit max TTL)", "the token ends in 2d for good"},
		"a login two days from it": {at(2*day, map[string]any{"creation_ttl": day, "ttl": 20 * hour}),
			"expires in 20h, renewable", ""},
	} {
		t.Run(name, func(t *testing.T) {
			assertToken(t, overviewWithToken(t, tc.data), tc.row, tc.warn)
		})
	}
}

// A root token, which nothing ends: said, and no warning, whatever anybody thinks
// of using one.
func TestATokenThatNeverExpiresSaysSoWithoutAGrade(t *testing.T) {
	kv := overviewWithToken(t, lookedUp(map[string]any{"ttl": 0, "creation_ttl": 0, "expire_time": nil,
		"renewable": false, "policies": []string{"root"}}))
	assertToken(t, kv, "does not expire", "")
	if _, there := kv.Numbers["token_ttl_seconds"]; there {
		t.Errorf("numbers = %v: a token that never expires has no seconds left to count", kv.Numbers)
	}
}

func TestTheSecondsATokenHasLeftAreANumber(t *testing.T) {
	kv := overviewWithToken(t, lookedUp(nil))
	if got := kv.Numbers["token_ttl_seconds"]; got != 2764790 {
		t.Errorf("token_ttl_seconds = %v, want 2764790", got)
	}
}

// Vault counts the lookup itself: -1 is the answer to the one that spent the last
// use, after which the token is gone.
func TestATokenWithNoUsesLeftIsAWarningAndSaysThatFirst(t *testing.T) {
	kv := overviewWithToken(t, lookedUp(map[string]any{"num_uses": -1}))
	assertToken(t, kv, "no uses left, this page spent the last one", "the token has no uses left")
	assertToken(t, overviewWithToken(t, lookedUp(map[string]any{"num_uses": 2, "ttl": 600, "creation_ttl": 900})),
		"expires in 10m, renewable, has 2 uses left; this page spends one", "")
}

// A Vault that says the token is not one, as recent ones do for one that expired
// or was revoked, is not a policy that refuses it: nothing works with that token.
// An older Vault says "permission denied" alone, and the row cannot tell the two
// apart.
func TestATokenTheVaultDoesNotKnowIsAFailure(t *testing.T) {
	for name, reason := range map[string]string{
		"an expired one":   "2 errors occurred:\n\t* permission denied\n\t* invalid token\n\n",
		"a mistyped batch": "2 errors occurred:\n\t* permission denied\n\t* bad token\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			routes := vaultRoutes(t)
			routes["/v1/auth/token/lookup-self"] = refusedFor + reason
			routes["/v1/sys/storage/raft/autopilot/state"] = refusedFor + reason
			kv, _ := compactOf(t, routes)
			if got, want := pairOf(kv, "token"), (view.Pair{Key: "token", Value: "not valid: expired, revoked or mistyped", Status: view.GradeFail}); got != want {
				t.Errorf("token = %+v, want %+v", got, want)
			}
			if got, want := rowOf(kv, "status"), "fail — the token is not valid"; got != want {
				t.Errorf("status = %q, want %q", got, want)
			}
		})
	}
}

func assertToken(t *testing.T, kv view.KeyValue, row, warn string) {
	t.Helper()
	want, status := view.Pair{Key: "token", Value: row}, "ok"
	if warn != "" {
		want.Status, status = view.GradeWarn, "warn — "+warn
	}
	if got := pairOf(kv, "token"); got != want {
		t.Errorf("token = %+v, want %+v", got, want)
	}
	if got := rowOf(kv, "status"); got != status {
		t.Errorf("status = %q, want %q", got, status)
	}
}
