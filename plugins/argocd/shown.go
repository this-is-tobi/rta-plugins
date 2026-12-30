package main

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What may be written of what Argo CD answers. An application is where people
// keep passwords: a Helm parameter, a value, a plugin's environment, the user of
// a repository's address. Argo CD hands all of it to whoever may read the
// application, and repeats it in its own messages, so nothing it says is written
// before it went through here.

// hidden stands in the place of what is not shown.
const hidden = "<hidden>"

// addresses are the keys whose value is an address, with a scheme or without.
var addresses = map[string]bool{"repoURL": true, "repo": true, "server": true, "sourceRepos": true, "components": true, "valueFiles": true}

// address is where a repository or a cluster is, without what its address
// carries besides: a user, a password, and a query, which is as often as not a
// signature. One that cannot be told apart from what it carries is hidden.
func address(raw string) string {
	raw = strings.TrimSpace(raw)
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		// A registry, or git's own form, whose colon is no port's.
		from, to, sure := located(raw, false)
		if !sure {
			return hidden
		}
		return plain(raw[from:to])
	}
	from, to, sure := located(rest, true)
	switch {
	case !schemeAlone.MatchString(scheme):
		return hidden
	case !sure:
		return plain(scheme) + "://" + hidden
	}
	return plain(scheme + "://" + rest[from:to])
}

var (
	schemeAlone = regexp.MustCompile(`^!?[a-zA-Z][a-zA-Z0-9+.-]*$`)
	hostAndPort = regexp.MustCompile(`^(\[[0-9a-fA-F:.]+\]|[\pL\pN._*-]*)(:[0-9]{0,5})?$`)
	// digest is the end of an image's address, whose @ is no user's.
	digest = regexp.MustCompile(`@sha256:[0-9a-f]{64}\b`)
)

// located is where the host and the path of an address begin and end, given from
// behind its scheme, false where they cannot be told from a credential.
//
// The user goes up to the last @ of the host's part. A password may hold any of
// the characters that end that part, though, and there may be an address in the
// path, so one more @ behind it says that some of a password may still be there.
// So does a host that is none: what stands behind its colon is no port.
func located(rest string, ported bool) (from, to int, sure bool) {
	host, path := rest, ""
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host, path = rest[:i], rest[i:]
	}
	if at := strings.LastIndexByte(digest.ReplaceAllStringFunc(host, blanked), '@'); at >= 0 {
		from = at + 1
	} else if ported && !hostAndPort.MatchString(host) {
		return 0, 0, false
	}
	if left := digest.ReplaceAllString(path, ""); strings.Contains(left, "@") || strings.Contains(left, "%40") {
		return 0, 0, false
	}
	to = len(rest)
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		to = len(host) + i
	}
	return from, to, true
}

// addressInText finds where an address begins in a sentence, which may be quoted
// in JSON with its slashes escaped.
var addressInText = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*:(?:\\*/){2}`)

// cut is a part of a sentence that is not shown, with a mark in its place or with
// none.
type cut struct {
	from, to int
	marked   bool
}

// credentials is what goes from a sentence for each address in it to be as address
// has it.
//
// An address ends at a space, or at the quote behind the last @ of the word it is
// in, a password being free to hold one. Without an @ it may be one that was cut
// inside its user: then it, and what follows it, is hidden.
func credentials(text string) []cut {
	var out []cut
	for at := 0; at < len(text); {
		end := len(text)
		if i := strings.IndexFunc(text[at:], unicode.IsSpace); i >= 0 {
			end = at + i
		}
		more := false
		if out, more = credentialsOfWord(out, text, at, end); !more {
			break
		}
		at = len(text) - len(strings.TrimLeftFunc(text[end:], unicode.IsSpace))
	}
	return out
}

// credentialsOfWord is credentials for the word between from and to, and false when
// nothing of the sentence behind it can be shown either.
func credentialsOfWord(out []cut, text string, from, to int) ([]cut, bool) {
	user := from + strings.LastIndexByte(digest.ReplaceAllStringFunc(text[from:to], blanked), '@')
	for {
		scheme := addressInText.FindStringIndex(text[from:to])
		if scheme == nil {
			return out, true
		}
		from += scheme[1]
		begin, hasUser := from, user >= from
		if hasUser {
			begin = user + 1
		}
		end := to
		if i := strings.IndexAny(text[begin:to], "\"'`<>"); i >= 0 {
			end = begin + i
		}
		end = max(begin, from+len(strings.TrimRight(text[from:end], ".,;:!)]}")))
		first, last, sure := located(text[from:end], true)
		switch {
		case hasUser && !sure:
			return append(out, cut{from, to, true}), true
		case !sure, !hasUser && mayBeCut(text[from+first:from+last], text[end:to], text[to:]):
			return append(out, cut{from, len(text), true}), false
		}
		out = append(out, cut{from: from, to: from + first}, cut{from: from + last, to: end})
		from = end
	}
}

// withoutCredentials is a sentence with each address in it as address has it.
func withoutCredentials(text string) string { return without(text, nil, credentials(text)) }

// without is a text without these parts, and with a mark in place of each run of the
// bytes that are hidden or are in a part that has one. What repeats a value and is
// in an address goes with what the address loses.
func without(text string, hide []bool, cuts []cut) string {
	const (
		dropped = 1 << iota
		marked
	)
	gone := make([]byte, len(text))
	for i, h := range hide {
		if h {
			gone[i] = marked
		}
	}
	for _, c := range cuts {
		for i := c.from; i < c.to; i++ {
			if gone[i] = dropped; c.marked {
				gone[i] = marked
			}
		}
	}
	var out strings.Builder
	for i := 0; i < len(text); {
		if gone[i] == 0 {
			out.WriteByte(text[i])
			i++
			continue
		}
		run := byte(0)
		for ; i < len(text) && gone[i] != 0; i++ {
			run |= gone[i]
		}
		if run&marked != 0 {
			out.WriteString(hidden)
		}
	}
	return out.String()
}

// blanked is as long as text and has no @.
func blanked(text string) string { return strings.Repeat(" ", len(text)) }

// mayBeCut reports whether an address without a user can be the beginning of one:
// a quote is in the middle of its word, or the sentence ends in it before a path
// behind a host with a dot in its name.
func mayBeCut(where, word, behind string) bool {
	const quotes = "\"'`"
	if len(word) > 1 && strings.IndexByte(quotes, word[0]) >= 0 && wordy(word[1]) {
		return true
	}
	for _, rest := range []string{word, behind} {
		if strings.Trim(rest, ".,;:!)]}<> \t\r\n"+quotes) != "" {
			return false
		}
	}
	host, _, hasPath := strings.Cut(where, "/")
	return host != "" && (!hasPath || !strings.Contains(host, "."))
}

// longestSaid is how much of a sentence is shown, which is more than anybody reads
// of one: each place of it is compared with every value.
const longestSaid = 8 << 10

// said is a sentence of Argo CD's on one line, without what it repeats of a
// credential, of the values of the answers it is about, and of a manifest. The last
// goes first, being told by the quotes it is in.
func said(text string, of ...*withheld) string { return saidWhole(withoutRefused(text), of...) }

// saidWhole is said with the values of a manifest, but for an object, which may be a
// Secret. It is for a person, who reads the manifests with argocd.app.diff.
//
// What an address carries and what repeats a value are both looked for in the
// sentence as it came: without either, the other would be left with nothing to be
// known by. The values go before an object is looked for, which one of them may
// begin.
func saidWhole(text string, of ...*withheld) string {
	text = withoutCommand(text)
	if plain(text) == "" {
		return ""
	}
	if slices.ContainsFunc(of, func(w *withheld) bool { return w.all }) {
		return hidden
	}
	behind := ""
	if len(text) > longestSaid {
		end := longestSaid
		for !utf8.RuneStart(text[end]) {
			end--
		}
		text, behind = text[:end], text[end:]
	}
	return plain(withoutObjects(without(text, repeated(text, behind != "", of), credentials(text)), behind))
}

var (
	// objectBegins is where a sentence turns into an object: one Kubernetes refuses, or the
	// patch of one, which a server before v2.13.4 writes whole with a Secret in it. Or
	// into a piece of one, from its middle: what a reader of JSON shows of where it
	// stopped.
	objectBegins = regexp.MustCompile(`(map\[|\{\s*\\*")|(?i:value): *\\*"? *([\w.*&]*[\[{])|found in #\d+ byte of ()`)
	// unmarshaled is the scalar the YAML parser quotes, its first letters where it is
	// long.
	unmarshaled = regexp.MustCompile("(!![a-z]+ )`[^`]*`")
)

// immutable is the one thing said behind an object that is worth keeping, and is
// the same whatever the object is.
const immutable = "field is immutable"

// withoutObjects cuts a sentence where it turns into an object: what that is of,
// and what it holds, is not said, and it may be a Secret. behind is what was left
// out of the sentence already.
func withoutObjects(text, behind string) string {
	text = unmarshaled.ReplaceAllString(text, "${1}"+hidden)
	at := objectBegins.FindStringSubmatchIndex(text)
	if at == nil {
		if behind != "" {
			text += "…"
		}
		return text
	}
	out := text[:max(at[2], at[4], at[6])] + hidden
	if strings.Contains(text[at[1]:], immutable) || strings.Contains(behind, immutable) {
		out += ": " + immutable
	}
	return out
}

var (
	// refusing is how Kubernetes says that it did not take a value, up to that value: the
	// field, then what is wrong with it
	// (https://github.com/kubernetes/apimachinery/blob/master/pkg/util/validation/field/errors.go).
	// An apply says it of a value of another type.
	refusing = regexp.MustCompile(`(?i)(\S+: )?\b(?:(?:invalid|unsupported|duplicate) value: *|expected [a-z]+, got &)`)
	// bareValue is a value written without quotes, as a number is, and what may follow one.
	bareValue = regexp.MustCompile(`^([-+.\w]+)(?:[:,\]\n]|$)`)
	// tellsNothing is a value that says nothing of what is stored: an empty one, a yes or a
	// no, and the bare name of a type, which is all that a rule of a CRD says it refused.
	tellsNothing = regexp.MustCompile(`^(?:\\*"(?:|object|array|string|integer|number|boolean|null)\\*"|true|false|null)$`)
)

// withoutRefused is text without the values of a manifest that Kubernetes says it
// refused. Which field, and why, is what helps, and a field of a resource of
// somebody's own is as often a password as not. What is refused under metadata is a
// name or a label, but for an annotation, which may hold anything.
//
// The reason may quote the value a second time, so it goes from the rest of the text
// too. What a chart, or a webhook, says in words of its own cannot be told from a
// value it repeats, and is left as it is.
func withoutRefused(text string) string {
	leads := refusing.FindAllStringSubmatchIndex(text, -1)
	if leads == nil {
		return text
	}
	var out strings.Builder
	var again []string
	begin := leads[0][0]
	done := begin
	for _, at := range leads {
		from := at[1]
		// One that a value holds went with it.
		if from <= done {
			continue
		}
		value := refusedValue(text[from:])
		if at[2] >= 0 && namesOnly(text[at[2]:at[3]]) || tellsNothing.MatchString(value) {
			continue
		}
		out.WriteString(text[done:from] + hidden)
		done = from + len(value)
		if done == len(text) && strings.Contains(value, immutable) {
			out.WriteString(": " + immutable)
		}
		if strings.HasSuffix(value, `"`) {
			again = append(again, value, hidden)
		}
	}
	out.WriteString(text[done:])
	return text[:begin] + strings.NewReplacer(again...).Replace(out.String())
}

// namesOnly reports whether what a field at path is given is a name and no value.
func namesOnly(path string) bool {
	path = strings.TrimLeft(path, "[('\"`\\.")
	return strings.HasPrefix(path, "metadata.") && !strings.HasPrefix(path, "metadata.annotations")
}

// refusedValue is the value text begins with, or all of text where nobody can say
// where that ends: an object, or a value that is not written as Kubernetes writes one.
func refusedValue(text string) string {
	if bare := bareValue.FindStringSubmatch(text); bare != nil {
		return bare[1]
	}
	escapes := len(text) - len(strings.TrimLeft(text, `\`))
	if !strings.HasPrefix(text[escapes:], `"`) {
		return text
	}
	run := 0
	for i := escapes + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			run++
		case '"':
			// The whole sentence may have been quoted in turn, and each time it was a quote
			// of the value's own has more escapes before it than the one that ends the value.
			if run <= escapes || (run-escapes)/(escapes+1)%2 == 0 {
				return text[:i+1]
			}
			run = 0
		default:
			run = 0
		}
	}
	return text
}

// withoutCommand cuts the helm command out of a message. Argo CD quotes it whole
// when a chart does not render, every --set and its value in it with nothing to
// tell where a value ends, and takes out what follows --username and --password
// alone. It is quoted as `helm …` failed, so everything to the last such end goes,
// or to the end of the text where it was cut before one.
func withoutCommand(text string) string {
	start := strings.Index(text, "`helm ")
	if start < 0 {
		return text
	}
	rest := text[start+1:]
	end := strings.LastIndex(rest, "` failed")
	if end < 0 {
		end = strings.LastIndexByte(rest, '`')
	}
	after := ""
	if end >= 0 {
		after = rest[end+1:]
	}
	return text[:start] + "helm" + after
}

// plain is text on one line, without the characters that say something to a
// terminal and nothing to a reader.
func plain(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}
