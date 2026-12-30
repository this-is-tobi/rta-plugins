//go:build !race

package main

import (
	"strings"
	"testing"
	"time"
)

// An application is somebody else's text, and may be nothing but addresses or
// brackets: each is read up to the next, and not to the end of all of them. The
// bound is far above the one and far below the other.
func TestALongTextIsReadOnce(t *testing.T) {
	for name, text := range map[string]string{
		"addresses":         strings.Repeat("https://u:p@h/", 30000),
		"addresses in JSON": "[" + strings.Repeat(`{"u":"https://h.example.com/a?x=1"},`, 10000) + "{}]",
		"users":             strings.Repeat("a@", 200000),
		"brackets":          strings.Repeat("[", 400000),
		"backslashes":       strings.Repeat(`\\`, 200000),
		"assignments":       strings.Repeat("a=b ", 100000),
		"empty lines":       "a: |\n" + strings.Repeat("\n", 200000),
		"other empty lines": "a: |\n" + strings.Repeat("\r", 200000),
		"escaped JSON":      `a: "[` + strings.Repeat(`{\"b\":\"cpu\"},`, 25000) + `0]"`,
		"one letter":        "- " + strings.Repeat("a", 400000),
		"many values":       "- " + strings.Join(strings.Fields(strings.Repeat("aaaa aaaaa aaaaaa ", 25000)), "\n- "),
	} {
		app := []byte(quoted(t, saying("the message of it", fields{"helm": fields{"values": text}})))
		start := time.Now()
		held, err := decode(app, &struct{}{}, answered)
		if err != nil {
			t.Fatal(err)
		}
		_ = said(text, held...)
		if took := time.Since(start); took > 10*time.Second {
			t.Errorf("%s: %s", name, took)
		}
	}
}
