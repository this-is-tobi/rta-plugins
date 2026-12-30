package main

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// withheld is what one answer of Argo CD's holds that no message may repeat, in the
// order that finds it in one: an application may have as many values as it has
// messages.
type withheld struct {
	// values are the ones that go wherever they stand, folded and sorted, and within
	// is the place of the longest other one each begins with, -1 for none.
	values []string
	within []int
	// backwards are the values read from their ends, for one a message has only the
	// end of.
	backwards []string
	// short are the ones that go behind their key alone, with the lengths those keys
	// have.
	short map[held]bool
	keyed []int
	// names are the keys, which are no secret where one stands alone.
	names map[string]bool
	// all is set where there was more to read than is read: what a message may repeat
	// is not known then, and none is shown.
	all bool
}

func (c *collector) withheld() *withheld {
	w := &withheld{values: slices.Sorted(maps.Keys(c.values)), short: c.short, names: c.names, all: c.room < 0}
	w.within = make([]int, len(w.values))
	w.backwards = make([]string, len(w.values))
	for i, v := range w.values {
		w.backwards[i] = backwards(v)
		// What the one before begins with is all this one can begin with, and that one.
		before := i - 1
		for before >= 0 && !strings.HasPrefix(v, w.values[before]) {
			before = w.within[before]
		}
		w.within[i] = before
	}
	slices.Sort(w.backwards)
	lengths := map[int]bool{}
	for h := range w.short {
		lengths[len(h.key)] = true
	}
	delete(lengths, 0)
	w.keyed = slices.Collect(maps.Keys(lengths))
	return w
}

func backwards(text string) string {
	out := []byte(text)
	slices.Reverse(out)
	return string(out)
}

// longestKey is how much of the end of a key is compared.
const longestKey = 64

// keyEnd is a key as it is compared with what stands before a value.
func keyEnd(key string) string {
	key = strings.ToLower(key)
	return key[max(0, len(key)-longestKey):]
}

// longest is how much of the beginning of text is a value, the longest there is.
func (w *withheld) longest(text string) int {
	i, exact := slices.BinarySearch(w.values, text)
	if exact {
		return len(text)
	}
	// The value before text in their order begins with every one that text begins
	// with.
	i--
	if i < 0 {
		return 0
	}
	for common := commonPrefix(text, w.values[i]); i >= 0 && len(w.values[i]) > common; {
		i = w.within[i]
	}
	if i < 0 {
		return 0
	}
	return len(w.values[i])
}

// commonPrefix is how many bytes two texts begin with alike.
func commonPrefix(a, b string) int {
	const stride = 64
	most, n := min(len(a), len(b)), 0
	for n+stride <= most && a[n:n+stride] == b[n:n+stride] {
		n += stride
	}
	for n < most && a[n] == b[n] {
		n++
	}
	return n
}

// behindItsKey is how long the short value at a place of a sentence is, 0 for none.
// One is taken for one where its key is said: `pin: 123`, `pin=123`, "the pin 123",
// and Kubernetes's `spec.pin: Invalid value: 123`.
func (w *withheld) behindItsKey(text string, at int) int {
	const between = " :=([{>-"
	if len(w.short) == 0 || at == 0 || strings.IndexByte(between, text[at-1]) < 0 {
		return 0
	}
	// As far back as a key and what stands between go.
	before := strings.TrimRight(text[max(0, at-4*longestKey):at], between)
	before = strings.ToLower(strings.TrimRight(strings.TrimSuffix(before, "Invalid value"), between))
	for n := min(shortest-1, len(text)-at); n > 0; n-- {
		if at+n < len(text) && wordy(text[at+n]) {
			continue
		}
		for _, k := range w.keyed {
			if k <= len(before) && w.short[held{key: before[len(before)-k:], value: text[at : at+n]}] {
				return n
			}
		}
	}
	return 0
}

// cutThere is where a message says that it left something out.
var cutThere = regexp.MustCompile(`\s*(?:[(\[<{]*(?:\.{2,}|…)[)\]>}]*|[(\[<{]+\s*(?:\+?\d+ (?:more|bytes|char)|truncated|omitted|snip|cut\b))`)

// cutValues finds what is left of a value where a message was cut: the beginning of
// one before the cut, and the end of one behind it. A message that ends without
// saying so may have been cut there, and then what is before its end is only taken
// for a value where a word begins. A key is none, though a line of the values begins
// with it.
func (w *withheld) cutValues(text string, wasCut bool, found func(from, to int)) {
	turned, from := backwards(text), 0
	for _, cut := range append(cutThere.FindAllStringIndex(text, -1), []int{len(text), len(text)}) {
		to := cut[0]
		for at := from; at+shortest <= to; at++ {
			if to == len(text) && !wasCut && at > 0 && wordy(text[at-1]) {
				continue
			}
			if !w.names[text[at:to]] && anyBegins(w.values, text[at:to]) {
				found(at, to)
				break
			}
		}
		for end := to; from > 0 && end-from >= shortest; end-- {
			if anyBegins(w.backwards, turned[len(text)-end:len(text)-from]) {
				found(from, end)
				break
			}
		}
		from = cut[1]
		for from < len(text) && text[from] == ' ' {
			from++
		}
	}
}

// anyBegins reports whether one of the sorted texts begins with this.
func anyBegins(sorted []string, with string) bool {
	i, _ := slices.BinarySearch(sorted, with)
	return i < len(sorted) && strings.HasPrefix(sorted[i], with)
}

// repeated is which bytes of a text repeat a value, wasCut saying that the text went
// on.
func repeated(text string, wasCut bool, all []*withheld) []bool {
	out := make([]bool, len(text))
	plainly, origins := fold(text)
	// How far the longest value that begins at each place goes.
	reach := make([]int, len(plainly))
	found := func(from, to int) { reach[from] = max(reach[from], to) }
	for _, w := range all {
		for at := range len(plainly) {
			if n := cmp.Or(w.longest(plainly[at:]), w.behindItsKey(plainly, at)); n > 0 {
				found(at, at+n)
			}
		}
		w.cutValues(plainly, wasCut, found)
	}
	for at := 0; at < len(plainly); at++ {
		if reach[at] == 0 {
			continue
		}
		from, end := at, reach[at]
		for ; at < end; at++ {
			end = max(end, reach[at])
		}
		for i := origins[from].from; i < origins[end-1].to; i++ {
			out[i] = true
		}
		at--
	}
	return out
}

// origin is where in a text a byte of its folded form comes from.
type origin struct{ from, to int }

// fold is a text as it is compared, whatever quoted it: Go, JSON and YAML each put
// a value of more than letters between quotes of their own and write some of it as
// escapes, and a message may be one quoted in another. The quotes and the
// backslashes go, an escape is what it stands for, white space of any length is one
// space, and what plain leaves out of a sentence is left out here.
func fold(text string) (string, []origin) {
	origins := make([]origin, 0, len(text))
	return folding(text, func(from, to, size int) {
		for range size {
			origins = append(origins, origin{from, to})
		}
	}, func(to int) { origins[len(origins)-1].to = to }), origins
}

// folded is fold for a text nobody asks the origins of.
func folded(text string) string {
	return folding(text, func(int, int, int) {}, func(int) {})
}

// folding folds a text. put is told of what each part of it came from, and longer
// that the last one goes on.
func folding(text string, put func(from, to, size int), longer func(to int)) string {
	out := make([]byte, 0, len(text))
	for i := 0; i < len(text); {
		from := i
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		var char [utf8.UTFMax]byte
		written := utf8.EncodeRune(char[:], r)
		if r == '\\' {
			for i < len(text) && text[i] == '\\' {
				i++
			}
			escaped, one, n := unescaped(text[i:])
			if n == 0 {
				continue
			}
			i += n
			if r = escaped; one {
				char[0], written = byte(escaped&0xff), 1
			} else {
				written = utf8.EncodeRune(char[:], r)
			}
		}
		switch {
		case unicode.IsSpace(r):
			if len(out) > 0 && out[len(out)-1] == ' ' {
				longer(i)
				continue
			}
			out = append(out, ' ')
			put(from, i, 1)
		case strings.ContainsRune("\"'`", r), unicode.IsControl(r), unicode.Is(unicode.Cf, r):
		default:
			out = append(out, char[:written]...)
			put(from, i, written)
		}
	}
	return string(out)
}

// unescaped is what an escape stands for, given from behind its backslash, whether
// that is one byte of a text rather than a character, and how long it is: 0 for
// none.
func unescaped(text string) (r rune, one bool, size int) {
	// JSON in letters alone writes a character as the two halves UTF-16 has it in.
	if first, ok := unit(text); ok && utf16.IsSurrogate(first) {
		behind := strings.TrimLeft(text[5:], `\`)
		if second, ok := unit(behind); ok {
			if r = utf16.DecodeRune(first, second); r != unicode.ReplacementChar {
				return r, false, len(text) - len(behind) + 5
			}
		}
		return 0, false, 0
	}
	// No escape is longer than this, and all that is behind it would be copied for
	// each.
	near := `\` + text[:min(len(text), 9)]
	r, multibyte, rest, err := strconv.UnquoteChar(near, 0)
	if err != nil {
		return 0, false, 0
	}
	return r, r >= utf8.RuneSelf && !multibyte, len(near) - len(rest) - 1
}

// unit is the number in a \u escape, given from behind its backslash.
func unit(text string) (rune, bool) {
	if len(text) < 5 || text[0] != 'u' {
		return 0, false
	}
	n, err := strconv.ParseUint(text[1:5], 16, 16)
	return rune(n), err == nil
}

func wordy(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= utf8.RuneSelf
}
