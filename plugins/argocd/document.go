package main

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// document is a manifest as the lines of the YAML it would be written as, which
// is what its reader knows it by, and what a change of one line of a
// configuration file is one line in. nil for no manifest.
//
// Written to be read and not to be applied: the keys are in the order of the
// alphabet, and a text that YAML would take for something else is in quotes.
func document(manifest map[string]any) []string {
	if manifest == nil {
		return nil
	}
	var p page
	p.put("", "", manifest)
	return p.lines
}

// deepestLine is how far in a value is still written on lines of its own, a step
// being two spaces. Nobody writes one deeper, and what is further in is on one line.
const (
	step        = "  "
	deepestLine = 64
)

type page struct{ lines []string }

// put writes a value: head is what its first line begins with, a key or a dash in
// it, and below what each other one does.
func (p *page) put(head, below string, value any) {
	if nested(value) && len(below) >= deepestLine*len(step) {
		p.lines = append(p.lines, head+onOneLine(value))
		return
	}
	switch v := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			name, in := head+scalar(key)+":", below+step
			if nested(v[key]) && len(in) < deepestLine*len(step) {
				p.lines = append(p.lines, name)
				p.put(in, in, v[key])
			} else {
				p.put(name+" ", in, v[key])
			}
			head = below
		}
		if len(v) == 0 {
			p.lines = append(p.lines, head+"{}")
		}
	case []any:
		for _, e := range v {
			p.put(head+"- ", below+step, e)
			head = below
		}
		if len(v) == 0 {
			p.lines = append(p.lines, head+"[]")
		}
	case string:
		mark, body, ok := block(v)
		if !ok {
			p.lines = append(p.lines, head+scalar(v))
			return
		}
		p.lines = append(p.lines, head+mark)
		for line := range strings.SplitSeq(body, "\n") {
			if line != "" {
				line = below + line
			}
			p.lines = append(p.lines, line)
		}
	case json.Number:
		p.lines = append(p.lines, head+v.String())
	case bool:
		p.lines = append(p.lines, head+strconv.FormatBool(v))
	default:
		p.lines = append(p.lines, head+"null")
	}
}

// onOneLine is a value as JSON, which YAML has as its own.
func onOneLine(value any) string {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return strconv.Quote(hidden)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// nested reports whether a value begins on the line below its key.
func nested(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		return len(v) > 0
	case []any:
		return len(v) > 0
	}
	return false
}

// block is a text of several lines as YAML's literal block, and the mark of one. Not
// one whose lines a terminal would take for more than text.
func block(text string) (mark, body string, ok bool) {
	if !strings.Contains(strings.TrimSuffix(text, "\n"), "\n") || strings.HasPrefix(text, " ") || strings.ContainsFunc(text, unprintable) {
		return "", "", false
	}
	if trimmed, ok := strings.CutSuffix(text, "\n"); ok {
		return "|", trimmed, true
	}
	return "|-", text, true
}

func unprintable(r rune) bool {
	return r != '\n' && r != '\t' && !unicode.IsPrint(r)
}

// bare is a text YAML reads as that text with no quotes around it.
var bare = regexp.MustCompile(`^[A-Za-z_./<][A-Za-z0-9_./<>:=,@+ -]*$`)

// otherwise is what YAML reads as something else than the text.
var otherwise = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|y|n|null|\.inf|\.nan)$`)

func scalar(text string) string {
	if bare.MatchString(text) && !otherwise.MatchString(text) && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, ":") &&
		!strings.Contains(text, ": ") {
		return text
	}
	return strconv.Quote(text)
}
