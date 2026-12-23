package main

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// What the rules of a bucket do, as
// https://docs.aws.amazon.com/AmazonS3/latest/userguide/intro-lifecycle-rules.html has
// it: an expiry of a bucket that keeps versions only makes the object an old version,
// which stays until a rule for old versions takes it; of two rules over the same object
// the shorter wins; a filter holds a rule to part of the bucket; and an upload that was
// begun and never finished is taken by a rule of its own.
func TestTheRetentionRowSaysWhatTheRulesDo(t *testing.T) {
	const (
		month     = `<Expiration><Days>30</Days></Expiration>`
		week      = `<Expiration><Days>7</Days></Expiration>`
		old14     = `<NoncurrentVersionExpiration><NoncurrentDays>14</NoncurrentDays></NoncurrentVersionExpiration>`
		old14but3 = `<NoncurrentVersionExpiration><NoncurrentDays>14</NoncurrentDays><NewerNoncurrentVersions>3</NewerNoncurrentVersions></NoncurrentVersionExpiration>`
		uploads2  = `<AbortIncompleteMultipartUpload><DaysAfterInitiation>2</DaysAfterInitiation></AbortIncompleteMultipartUpload>`
	)
	rule := func(filter string, actions ...string) string {
		return `<Rule><ID>r</ID><Status>Enabled</Status><Filter>` + filter + `</Filter>` + strings.Join(actions, "") + `</Rule>`
	}
	off := func(actions string) string { return strings.Replace(rule("", actions), "Enabled", "Disabled", 1) }
	for name, tc := range map[string]struct {
		versioning string
		rules      []string
		want       string
	}{
		"everything has a rule":   {"Enabled", []string{rule("", month, old14, uploads2)}, "30d, old versions 14d, unfinished uploads 2d"},
		"old versions pile up":    {"Enabled", []string{rule("", month)}, "30d, old versions kept, no rule for unfinished uploads"},
		"versions were suspended": {"Suspended", []string{rule("", month)}, "30d, old versions kept, no rule for unfinished uploads"},
		"no versions to keep":     {"off", []string{rule("", month, old14, uploads2)}, "30d, unfinished uploads 2d"},
		"whether it has versions is not known": {"denied", []string{rule("", month)},
			"30d, no rule for unfinished uploads"},
		"not known, and a rule for them": {"denied", []string{rule("", month, old14)},
			"30d, old versions 14d, no rule for unfinished uploads"},
		"the newest old versions are kept": {"Enabled", []string{rule("", old14but3, uploads2)},
			"objects kept, old versions 14d (newest 3 kept), unfinished uploads 2d"},
		"only old versions expire": {"Enabled", []string{rule("", old14)}, "objects kept, old versions 14d, no rule for unfinished uploads"},
		"nothing expires": {"off", []string{rule("", `<Transition><Days>30</Days><StorageClass>GLACIER</StorageClass></Transition>`)},
			"objects kept, no rule for unfinished uploads"},
		"the shorter of two wins": {"off", []string{rule("", month), rule("", week)}, "7d, no rule for unfinished uploads"},
		"a shorter one for a prefix": {"off", []string{rule("", month), rule("<Prefix>tmp/</Prefix>", week)},
			"7d to 30d, no rule for unfinished uploads"},
		"a longer one for a prefix is none": {"off", []string{rule("", week), rule("<Prefix>tmp/</Prefix>", month)},
			"7d, no rule for unfinished uploads"},
		"part of the bucket by prefix": {"Enabled", []string{rule("<Prefix>tmp/</Prefix>", month)},
			"30d for part of it, old versions kept, no rule for unfinished uploads"},
		"part of it by tag": {"off", []string{rule("<Tag><Key>k</Key><Value>v</Value></Tag>", month)},
			"30d for part of it, no rule for unfinished uploads"},
		"part of it by size": {"off", []string{rule("<And><Prefix></Prefix><ObjectSizeGreaterThan>9</ObjectSizeGreaterThan></And>", month)},
			"30d for part of it, no rule for unfinished uploads"},
		"part of it, two ways": {"off", []string{rule("<Prefix>a/</Prefix>", month), rule("<Prefix>b/</Prefix>", week)},
			"7d to 30d for part of it, no rule for unfinished uploads"},
		"part of it, as the older form says it": {"off", []string{`<Rule><Prefix>tmp/</Prefix><Status>Enabled</Status>` + month + `</Rule>`},
			"30d for part of it, no rule for unfinished uploads"},
		"until a day": {"off", []string{rule("", `<Expiration><Date>2027-01-31T00:00:00Z</Date></Expiration>`)},
			"until 2027-01-31, no rule for unfinished uploads"},
		"a rule turned off does nothing": {"off", []string{rule("", month), off(week)}, "30d, no rule for unfinished uploads"},
		"every rule turned off":          {"Enabled", []string{off(month), off(week)}, "none enabled (2 rules disabled)"},
		// MinIO's own, which take an object and all its versions together
		// (https://min.io/docs/minio/linux/reference/minio-mc/mc-ilm-rule-add.html).
		"all versions at once": {"Enabled", []string{rule("", `<Expiration><Days>30</Days><ExpiredObjectAllVersions>true</ExpiredObjectAllVersions></Expiration>`)},
			"30d, old versions 30d, no rule for unfinished uploads"},
		"all versions, its other form": {"Enabled", []string{rule("", `<AllVersionsExpiration><Days>30</Days></AllVersionsExpiration>`)},
			"30d, old versions 30d, no rule for unfinished uploads"},
		"by count alone": {"Enabled", []string{rule("", `<NoncurrentVersionExpiration><NewerNoncurrentVersions>5</NewerNoncurrentVersions></NoncurrentVersionExpiration>`)},
			"objects kept, 5 old versions kept, no rule for unfinished uploads"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newBucketFake(t, "backups", numberedKeys(3))
			f.versioning = tc.versioning
			f.lifecycle = `<LifecycleConfiguration>` + strings.Join(tc.rules, "") + `</LifecycleConfiguration>`
			kv := tileOf(t, f, map[string]any{})
			if got, want := pairOf(kv, "retention"), (view.Pair{Key: "retention", Value: tc.want}); got != want {
				t.Errorf("retention = %+v\nwant        %+v", got, want)
			}
			if got := rowOf(kv, "status"); got != "ok" {
				t.Errorf("status = %q: what a bucket keeps is its owner's choice", got)
			}
			assertFitsATile(t, kv)
		})
	}
}
