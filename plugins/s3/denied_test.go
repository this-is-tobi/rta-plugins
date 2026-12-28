package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/minio/minio-go/v7"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// denyingEverything answers every request as a server does one it will not
// serve, and counts the ones that carried a signature.
func denyingEverything(t *testing.T) (endpoint string, signed *atomic.Int32) {
	t.Helper()
	signed = new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			signed.Add(1)
		}
		w.Header().Set("Content-Type", "application/xml")
		s3Error(w, http.StatusForbidden, "AccessDenied", "Access Denied.")
	}))
	t.Cleanup(srv.Close)
	return srv.URL, signed
}

// A call without both keys leaves unsigned, and the server's AccessDenied was
// read as valid credentials with too few rights: the reader went to look at a
// policy for a key that had never been sent.
func TestACallThatWentOutUnsignedIsNotSaidToHaveValidCredentials(t *testing.T) {
	const (
		access, secret = "an-identifier", "not-to-be-shown"
		fromAccess     = "the access key is read from --access-key or `access-key:` under this plugin's section in rta's config"
		fromSecret     = "the secret key is read from $RTA_S3_SECRET_KEY or --secret-key, or mapped from the store in a profile's secrets:"
	)
	for name, tc := range map[string]struct {
		access, secret string
		want, not      []string
	}{
		"no secret key": {access, "", []string{"the secret key is empty, and a call missing either key is sent unsigned", fromSecret},
			[]string{"the access key is"}},
		"no access key": {"", secret, []string{"the access key is empty, and a call missing either key is sent unsigned", fromAccess},
			[]string{"the secret key is"}},
		"neither": {"", "", []string{"the access key and the secret key are empty, and a call missing either key is sent unsigned",
			fromAccess + ", and " + fromSecret}, nil},
		"both": {access, secret, []string{"the credentials are valid but not authorized for this",
			"at most the rights of its parent user"}, []string{"unsigned", "is empty", "are empty"}},
	} {
		for id, values := range map[string]map[string]any{
			"s3.bucket.list": {},
			"s3.overview":    {},
			"s3.object.list": {"bucket": "shop"},
			"s3.object.show": {"bucket": "shop", "key": "k"},
		} {
			t.Run(name+", "+id, func(t *testing.T) {
				endpoint, signed := denyingEverything(t)
				call := map[string]any{"url": endpoint, "access-key": tc.access, "secret-key": tc.secret}
				for k, v := range values {
					call[k] = v
				}
				_, err := capabilityOf(t, id).Run(context.Background(), req(t, id, call).WithSurface(plugin.SurfaceCLI))
				verr := view.AsError(err, "")
				if verr == nil || verr.Code != "s3.denied" {
					t.Fatalf("error = %v, want s3.denied", err)
				}
				both := tc.access != "" && tc.secret != ""
				if got := signed.Load() > 0; got != both {
					t.Fatalf("signed = %v, want %v: the refusal below explains the wrong call", got, both)
				}
				if got := strings.Contains(verr.Message, "refused a call sent unsigned: Access Denied."); got == both {
					t.Errorf("message = %q, signed = %v", verr.Message, both)
				}
				for _, want := range tc.want {
					if !strings.Contains(verr.Hint, want) {
						t.Errorf("hint = %q, want %q in it", verr.Hint, want)
					}
				}
				for _, not := range tc.not {
					if strings.Contains(verr.Hint, not) {
						t.Errorf("hint = %q, want no %q", verr.Hint, not)
					}
				}
				if strings.Contains(verr.Message+verr.Hint, secret) {
					t.Error("the refusal holds the secret key")
				}
			})
		}
	}
}

// Unsigned is how a public bucket is read, so an empty key is no refusal of
// the plugin's own.
func TestAPublicBucketIsReadWithNoKeyAtAll(t *testing.T) {
	a := newAccount(t, map[string][]fakeKey{"public": numberedKeys(2)})
	_, err := capabilityOf(t, "s3.object.list").Run(context.Background(), req(t, "s3.object.list",
		map[string]any{"url": a.URL, "bucket": "public"}))
	if err != nil {
		t.Fatalf("a public bucket was not read without a key: %v", err)
	}
}

// Only the account's listing has a permission the refusal is sure of. The
// overview asks for it when no bucket is named, and the bucket list always,
// since the names it is given narrow what the listing answered.
func TestARefusedAccountListingNamesItsPermissionAndNoOtherCallDoes(t *testing.T) {
	for name, tc := range map[string]struct {
		id      string
		values  map[string]any
		listing bool
	}{
		"the bucket list":             {"s3.bucket.list", map[string]any{}, true},
		"the bucket list of one name": {"s3.bucket.list", map[string]any{"bucket": []string{"shop"}}, true},
		"the overview":                {"s3.overview", map[string]any{}, true},
		"the overview of one bucket":  {"s3.overview", map[string]any{"bucket": []string{"shop"}}, false},
		"the keys of one bucket":      {"s3.object.list", map[string]any{"bucket": "shop"}, false},
		"one object":                  {"s3.object.show", map[string]any{"bucket": "shop", "key": "k"}, false},
		"the policy of one bucket":    {"s3.policy.get", map[string]any{"bucket": "shop"}, false},
		"the tree of one bucket":      {"s3.object.tree", map[string]any{"bucket": "shop"}, false},
	} {
		for sf, spelled := range map[plugin.Surface]string{
			plugin.SurfaceCLI: "`rta s3 overview --profile lab` reads the buckets --bucket names, or a profile's `only: bucket:`, without that listing",
			plugin.SurfaceMCP: "`s3_overview {\"profile\":\"lab\"}` reads the buckets the \"bucket\" argument names, or a profile's `only: bucket:`, without that listing",
		} {
			t.Run(name+", "+string(sf), func(t *testing.T) {
				endpoint, _ := denyingEverything(t)
				// Through a forward, the call a hint offers reaches the server by
				// the profile alone.
				r := reqFor(t, tc.id, endpoint, tc.values).WithProfile("lab", plugin.TunnelKube).WithSurface(sf)
				_, err := capabilityOf(t, tc.id).Run(context.Background(), r)
				verr := view.AsError(err, "")
				if verr == nil || verr.Code != "s3.denied" {
					t.Fatalf("error = %v, want s3.denied", err)
				}
				if !strings.HasPrefix(verr.Hint, "the credentials are valid but not authorized for this — ") {
					t.Errorf("hint = %q", verr.Hint)
				}
				if !tc.listing {
					if strings.Contains(verr.Hint, "s3:") {
						t.Errorf("hint = %q names a permission this call was not refused for", verr.Hint)
					}
					return
				}
				for _, want := range []string{"takes s3:ListAllMyBuckets, or on some servers s3:ListBucket on at least one bucket", spelled} {
					if !strings.Contains(verr.Hint, want) {
						t.Errorf("hint = %q, want %q in it", verr.Hint, want)
					}
				}
			})
		}
	}
}

// A listing the server refused because it does not know the key is about the
// key, and a permission would be one more thing to look for in the wrong place.
func TestAListingRefusedForItsKeyNamesTheKeyAndNoPermission(t *testing.T) {
	a := newAccount(t, nil)
	a.badKey = true
	for _, id := range []string{"s3.bucket.list", "s3.overview"} {
		_, err := capabilityOf(t, id).Run(context.Background(), reqFor(t, id, a.URL, map[string]any{}))
		verr := view.AsError(err, "")
		if verr == nil || verr.Code != "s3.auth.failed" {
			t.Fatalf("%s: error = %v, want s3.auth.failed", id, err)
		}
		if !strings.HasPrefix(verr.Hint, "the secret key is read from ") || strings.Contains(verr.Hint, "s3:List") {
			t.Errorf("%s: hint = %q, want where the key is read from and no permission", id, verr.Hint)
		}
	}
}

// Under a profile the host reads the profile's own variable for the secret and
// the plugin's not at all, so a refusal naming the latter sent the reader to
// export one the call never looks at. A labeled instance has no variable.
func TestARefusedKeyNamesWhereTheProfileReadsItFrom(t *testing.T) {
	for _, tc := range []struct {
		profile, secret, access, not string
	}{
		{"", "the secret key is read from $RTA_S3_SECRET_KEY or --secret-key, or mapped from the store in a profile's secrets:",
			"--access-key or `access-key:` under this plugin's section in rta's config", "RTA_PROFILE_"},
		{"lab", "the secret key is read from $RTA_PROFILE_LAB_SECRET_KEY or --secret-key, or mapped from the store in profile lab's secrets:",
			"--access-key or `access-key:` in profile lab's set:", "RTA_S3_SECRET_KEY"},
		{"lab/eu", "the secret key is read from --secret-key, or mapped from the store in profile lab/eu's secrets:",
			"--access-key or `access-key:` in profile lab/eu's set:", "$"},
	} {
		empty := req(t, "s3.object.show", map[string]any{"bucket": "shop", "key": "k"}).
			WithProfile(tc.profile, plugin.TunnelNone).WithSurface(plugin.SurfaceCLI)
		given := empty.With(map[string]any{"access-key": "test", "secret-key": "test"})
		for name, got := range map[string]struct {
			verr *view.Error
			want []string
		}{
			"sent unsigned": {classify(minio.ErrorResponse{Code: minio.AccessDenied}, empty), []string{tc.secret, tc.access}},
			"rejected":      {classify(minio.ErrorResponse{Code: minio.SignatureDoesNotMatch}, given), []string{tc.secret + " — check it, and --access-key"}},
		} {
			for _, want := range got.want {
				if !strings.Contains(got.verr.Hint, want) {
					t.Errorf("profile %q, %s: hint = %q, want %q in it", tc.profile, name, got.verr.Hint, want)
				}
			}
			if strings.Contains(got.verr.Hint, tc.not) {
				t.Errorf("profile %q, %s: hint = %q, want no %q", tc.profile, name, got.verr.Hint, tc.not)
			}
		}
	}
}

// The settings are the operator's, and an agent is told where they are read
// from and never to set one.
func TestAnUnsignedCallNamesTheOperatorsSettingsToAnAgent(t *testing.T) {
	r := req(t, "s3.object.show", map[string]any{"bucket": "shop", "key": "k"}).WithSurface(plugin.SurfaceMCP)
	hint := classify(minio.ErrorResponse{Code: minio.AccessDenied}, r).Hint
	for _, want := range []string{"or the operator's `secret-key` setting", "read from the operator's `access-key` setting"} {
		if !strings.Contains(hint, want) {
			t.Errorf("hint = %q, want %q in it", hint, want)
		}
	}
	if strings.Contains(hint, "--") {
		t.Errorf("hint = %q names a flag to a reader with no terminal", hint)
	}
}
