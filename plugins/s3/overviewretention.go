package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/minio/minio-go/v7/pkg/lifecycle"

	"github.com/this-is-tobi/rta/pkg/format"
)

// retentionText says how long the enabled lifecycle rules of a bucket keep what is in
// it: the objects, their old versions where it keeps versions, and the uploads that
// were begun and never finished. None is a fact worth a row, since it is a bucket that
// keeps everything until somebody deletes it.
//
// **An expiry deletes nothing in a bucket that keeps versions.** It makes the object an
// old version, which stays, and is paid for, until a rule for old versions takes it: a
// bucket whose row said that objects expire after 30 days had kept every one of them.
// Nor is an unfinished upload an object, in any listing or under any expiry, and it
// takes a rule of its own.
//
// What no rule says is said for the versions as "kept", which is what happens, and for
// the uploads as the absence of a rule, which is all that is known: MinIO removes them
// by itself after a day, and S3 never does.
//
// versioning is the word its row has, "" where the key may not read it: whether the
// bucket has old versions is then not known, and only a rule for them is told.
func retentionText(rules []lifecycle.Rule, versioning string) string {
	enabled := slices.DeleteFunc(slices.Clone(rules), func(r lifecycle.Rule) bool { return r.Status != "Enabled" })
	switch {
	case len(rules) == 0:
		return "none"
	case len(enabled) == 0:
		return "none enabled (" + format.CountOf(len(rules), "rule") + " disabled)"
	}
	var objects, versions, uploads kept
	var until string
	newest := 0
	for _, r := range enabled {
		part := partOfBucket(r)
		allVersions := r.AllVersionsExpiration.Days
		if r.Expiration.DeleteAll.IsEnabled() {
			allVersions = int(r.Expiration.Days)
		}
		objects.add(int(r.Expiration.Days), part)
		objects.add(r.AllVersionsExpiration.Days, part)
		versions.add(allVersions, part)
		versions.add(int(r.NoncurrentVersionExpiration.NoncurrentDays), part)
		uploads.add(int(r.AbortIncompleteMultipartUpload.DaysAfterInitiation), part)
		newest = max(newest, r.NoncurrentVersionExpiration.NewerNoncurrentVersions)
		if !r.Expiration.IsDateNull() {
			until = "until " + r.Expiration.Date.UTC().Format("2006-01-02") + part.words()
		}
	}

	parts := []string{objects.text()}
	if !objects.any() {
		parts[0] = "objects kept"
		if until != "" {
			parts[0] = until
		}
	}
	switch hasOld := versioning == "enabled" || versioning == "suspended"; {
	case versioning == "off":
	case versions.any() && newest > 0:
		parts = append(parts, "old versions "+versions.text()+" (newest "+strconv.Itoa(newest)+" kept)")
	case versions.any():
		parts = append(parts, "old versions "+versions.text())
	case newest > 0:
		parts = append(parts, strconv.Itoa(newest)+" old versions kept")
	case hasOld:
		parts = append(parts, "old versions kept")
	}
	if uploads.any() {
		parts = append(parts, "unfinished uploads "+uploads.text())
	} else {
		parts = append(parts, "no rule for unfinished uploads")
	}
	return strings.Join(parts, ", ")
}

// coverage is whether a rule is for the whole bucket or for part of it.
type coverage bool

const partly coverage = true

func (c coverage) words() string {
	if c == partly {
		return " for part of it"
	}
	return ""
}

// partOfBucket is whether a rule is held to some of the bucket's objects: by prefix,
// in either of the places a rule has for it, by tag or by size.
func partOfBucket(r lifecycle.Rule) coverage {
	f := r.RuleFilter
	return coverage(r.Prefix != "" || !f.IsNull() || f.And.Prefix != "" || len(f.And.Tags) > 0 ||
		f.And.ObjectSizeGreaterThan > 0 || f.And.ObjectSizeLessThan > 0)
}

// kept is after how many days the rules of a bucket take something: the rules over the
// whole of it, and those over part of it.
type kept struct{ whole, part []int }

func (k *kept) add(days int, c coverage) {
	switch {
	case days <= 0:
	case c == partly:
		k.part = append(k.part, days)
	default:
		k.whole = append(k.whole, days)
	}
}

func (k kept) any() bool { return len(k.whole)+len(k.part) > 0 }

// text is the days, or from how many to how many. Of two rules over one object the
// shorter wins, so what is over the whole bucket is the most anything is kept.
func (k kept) text() string {
	if !k.any() {
		return ""
	}
	all := slices.Concat(k.whole, k.part)
	first, last, words := slices.Min(all), slices.Max(all), partly.words()
	if len(k.whole) > 0 {
		last, words = slices.Min(k.whole), ""
	}
	if first == last {
		return strconv.Itoa(first) + "d" + words
	}
	return strconv.Itoa(first) + "d to " + strconv.Itoa(last) + "d" + words
}
