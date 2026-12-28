package main

import (
	"testing"

	"github.com/this-is-tobi/rta/pkg/format"
)

// A CPU quantity reads in cores in the forms kube meets: millicores in a spec
// and nanocores in what metrics-server reports.
func TestACPUQuantityReadsInCores(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"500m", 0.5, true},
		{"1", 1, true},
		{"2.5", 2.5, true},
		{"0m", 0, true},
		{"148912532n", 0.148912532, true},
		{"0n", 0, true},
		{"", 0, false},
		{"nope", 0, false},
		{"m", 0, false},
		{"n", 0, false},
	}
	for _, c := range cases {
		got, ok := format.ParseQuantity(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ParseQuantity(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestParseBytes(t *testing.T) {
	cases := []struct {
		in   string
		want uint64
		ok   bool
	}{
		{"8Gi", 8 * 1 << 30, true},
		{"512Mi", 512 * 1 << 20, true},
		{"1Ki", 1 << 10, true},
		{"1000000000", 1_000_000_000, true},
		{"8G", 8_000_000_000, true},
		{"0", 0, true},
		{"", 0, false},
		{"nope", 0, false},
		{"-5Gi", 0, false},
	}
	for _, c := range cases {
		got, ok := parseBytes(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("parseBytes(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPercentOf(t *testing.T) {
	cases := []struct {
		used, hard float64
		want       string
	}{
		{2, 4, "50%"},
		{4, 4, "100%"},
		{0, 4, "0%"},
		{1, 0, ""},
		{1, -1, ""},
		// The nearest float to 0.29 is a little under it, and so is the share a
		// quota is worked out to before it is written.
		{29, 100, "29%"},
		{0.29, 1, "29%"},
		{57, 100, "57%"},
		// Whole means whole: what is not quite full is not said to be.
		{996, 1000, "99%"},
		{99.9999, 100, "99%"},
	}
	for _, c := range cases {
		if got := percentOf(c.used, c.hard); got != c.want {
			t.Errorf("percentOf(%v, %v) = %q, want %q", c.used, c.hard, got, c.want)
		}
	}
}
