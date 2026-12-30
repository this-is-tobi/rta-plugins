package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"
)

// held is a value too short to be known by itself, folded as a message is compared,
// and the end of the key it stands under.
type held struct{ key, value string }

// shortest is the length from which a value is taken out wherever it stands.
// Taking every "1", "on" and "80" out would leave no sentence to read, so a
// shorter one goes only where it stands behind its own key.
const shortest = 4

// ordinary are the values too common to tell anything, and to be missed in a
// sentence.
var ordinary = map[string]bool{"true": true, "false": true, "null": true, "http": true, "https": true}

// decode is Argo CD's JSON as T, and with it every value in it that known does not
// say is harmless.
func decode[T any](raw []byte, out *T, known shape) ([]*withheld, error) {
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, err
	}
	whole, err := numbered(raw)
	if err != nil {
		return nil, err
	}
	c := newCollector()
	c.known("", whole, known)
	return []*withheld{c.withheld()}, nil
}

// numbered is JSON with its numbers as they are written: a float64 has not the
// digits of every one.
func numbered(raw []byte) (whole any, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	err = dec.Decode(&whole)
	return whole, err
}

// mostRead is how many bytes are looked at for the values of one answer, each of
// them several times over: as a text, as its lines, and as what the text holds.
// More than the largest application Kubernetes keeps comes to, unless it was made
// to be looked at for long.
const mostRead = 16 << 20

type collector struct {
	values map[string]bool
	short  map[held]bool
	// names are the keys, each of which begins its line.
	names map[string]bool
	// read are the texts looked through already. An application has its source once
	// for each deployment it had.
	read map[passage]bool
	// room is what is left of mostRead, below zero once something was not looked at.
	room int
}

type passage struct {
	key, text string
	depth     int
}

func newCollector() *collector {
	return &collector{values: map[string]bool{}, short: map[held]bool{}, names: map[string]bool{}, read: map[passage]bool{}, room: mostRead}
}

// spend reports whether text may still be looked at.
func (c *collector) spend(text string) bool {
	if c.room >= 0 {
		c.room -= len(text) + 1
	}
	return c.room >= 0
}

// known goes through a value of which sh says what may be shown.
func (c *collector) known(key string, value any, sh shape) {
	switch v := value.(type) {
	case []any:
		for _, e := range v {
			c.known(key, e, sh)
		}
	case map[string]any:
		for name, e := range v {
			below, ok := sh.at(name)
			switch {
			case !ok:
				c.any(titleOf(v, name), e, 0)
			case below == nil:
				c.harmless(name, e)
			default:
				c.known(name, e, below)
			}
		}
	default:
		// An object where one is known to be, written as JSON.
		if text, ok := value.(string); ok && strings.HasPrefix(text, "{") {
			if inside, err := numbered([]byte(text)); err == nil {
				c.known(key, inside, sh)
				return
			}
		}
		c.any(key, value, 0)
	}
}

// titleOf is what a message would call the value under key: a parameter and a
// variable are a name and a value side by side, and a parameter's name is a path
// in the values, of which the end is the key.
func titleOf(entry map[string]any, key string) string {
	if name, ok := entry["name"].(string); ok {
		return lastOf(name)
	}
	return key
}

func lastOf(path string) string { return path[strings.LastIndexByte(path, '.')+1:] }

// harmless is a value that may be shown, except for what an address in it carries.
func (c *collector) harmless(key string, value any) {
	switch v := value.(type) {
	case string:
		if addresses[key] && !strings.Contains(v, "://") {
			c.address(v)
		}
		c.carried(v)
	case []any:
		for _, e := range v {
			c.harmless(key, e)
		}
	case map[string]any:
		c.any(key, v, 0)
	}
}

// deepest is how many texts inside one another are opened: Helm values that hold a
// configuration file that holds one more are three.
const deepest = 8

// any is a value nothing is known of, all of which is held.
func (c *collector) any(key string, value any, depth int) {
	switch v := value.(type) {
	case string:
		c.text(key, v, depth)
	case json.Number:
		c.number(key, v.String())
	case []any:
		for _, e := range v {
			c.any(key, e, depth)
		}
	case map[string]any:
		for name, e := range v {
			c.name(name)
			c.any(titleOf(v, name), e, depth)
		}
	}
}

func (c *collector) add(key, value string) {
	if value == "" || !c.spend(value) {
		return
	}
	switch value = strings.TrimSpace(folded(value)); {
	case value == "" || ordinary[strings.ToLower(value)]:
	case len(value) >= shortest:
		c.values[value] = true
	default:
		c.short[held{key: keyEnd(key), value: value}] = true
	}
}

// name is a key, which is a word and no secret, unless it is one nobody would
// choose: a map of tokens has them for its keys.
func (c *collector) name(key string) {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if len(key) >= 8 && strings.ContainsAny(key, "0123456789") && strings.ContainsAny(key, letters) {
		c.add("", key)
		return
	}
	c.names[folded(key)] = true
}

// longestNumber is longer than any that means something.
const longestNumber = 64

// number is a number as it is written and as a template writes it: Helm has every
// one of its values' as a float64, and Go writes a long one with an exponent.
func (c *collector) number(key, written string) {
	c.add(key, written)
	digits := strings.ReplaceAll(written, "_", "")
	n, err := strconv.ParseFloat(digits, 64)
	if whole, notWhole := strconv.ParseInt(digits, 0, 64); notWhole == nil {
		c.add(key, strconv.FormatInt(whole, 10))
		n, err = float64(whole), nil
	}
	if err == nil {
		c.add(key, fmt.Sprint(n))
		// As JSON has it, which a template writes one as too.
		c.add(key, strconv.FormatFloat(n, 'f', -1, 64))
	}
}

var (
	// inQuotes is what is quoted in a line of something that is no YAML: a script, a
	// program.
	inQuotes = regexp.MustCompile(`'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`)
	// emptyLines are nothing to a value, and the scanner goes back over all of them
	// for each.
	emptyLines = regexp.MustCompile(`[\r\n](?:[ \t]*[\r\n])+`)
)

// text is a text and all that can be read in it: its lines, what stands behind a
// key in one, what an address carries, and what it holds as YAML, which JSON is
// too.
func (c *collector) text(key, text string, depth int) {
	this := passage{key, text, depth}
	if c.read[this] || !c.spend(text) {
		return
	}
	c.read[this] = true
	// Helm makes a number of a text that is one.
	if len(text) <= longestNumber {
		c.number(key, text)
	}
	c.add(key, text)
	c.carried(text)
	for line := range strings.Lines(text) {
		c.add(key, line)
		c.assigned(key, line)
		for _, quoted := range inQuotes.FindAllString(line, -1) {
			c.add(key, quoted)
		}
	}
	if depth == deepest || !strings.ContainsAny(text, "\n:#[{&!'\"-?") {
		return
	}
	tokens, whole := tokenized(text)
	// A name and a value side by side, in whichever order.
	under, named, unnamed := key, "", ""
	for _, t := range tokens {
		switch t.Type {
		case token.IntegerType, token.BinaryIntegerType, token.OctetIntegerType, token.HexIntegerType, token.FloatType:
			c.number(under, t.Value)
			if under == "value" {
				unnamed = t.Value
			}
		case token.StringType, token.SingleQuoteType, token.DoubleQuoteType, token.CommentType, token.InvalidType:
			switch {
			case t.NextType() == token.MappingValueType:
				c.name(t.Value)
				if under = t.Value; under == "value" && named != "" {
					under = named
				}
			case t.Value != text:
				switch under {
				case "name":
					named = lastOf(t.Value)
					c.number(named, unnamed)
				case "value":
					unnamed = t.Value
				}
				c.text(under, t.Value, depth+1)
			}
		}
	}
	if !whole {
		for _, between := range []string{",", ",[]{}"} {
			for _, word := range strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(between, r) }) {
				c.add(key, word)
				c.add(key, strings.Trim(word, "[]{}@!&*"))
			}
		}
	}
}

// tokenized is text as the tokens of YAML, false where some of it is none. The
// tokens and not the document: they are all there is to know here, a text that is
// no YAML has them too, and nothing recurses into it or follows an alias.
func tokenized(text string) (tokens token.Tokens, whole bool) {
	// Somebody else's text, in somebody else's scanner: one it cannot take is read by
	// its words.
	defer func() {
		if recover() != nil {
			tokens, whole = nil, false
		}
	}()
	// It drops a tab from the middle of a value, which is compared as a space.
	tokens = lexer.Tokenize(strings.ReplaceAll(emptyLines.ReplaceAllString(text, "\n"), "\t", " "))
	open := 0
	for _, t := range tokens {
		switch t.Type {
		case token.InvalidType:
			return tokens, false
		case token.MappingStartType, token.SequenceStartType:
			open++
		case token.MappingEndType, token.SequenceEndType:
			// What goes on behind the last bracket is a bracket inside a value.
			if open--; open < 0 || open == 0 && t.Next != nil && t.Next.Position.Line == t.Position.Line &&
				t.Next.Type != token.CommentType && t.Next.Type != token.MappingValueType {
				return tokens, false
			}
		}
	}
	return tokens, open == 0
}

// assigned is what stands behind a = or a : in a line that is no YAML for it: a
// properties file, a connection string, a user and a password.
func (c *collector) assigned(key, line string) {
	if name, value, ok := cutAssigned(line); ok {
		c.add(name, value)
		if before, _, commented := strings.Cut(value, " #"); commented {
			c.add(name, before)
		}
	}
	for _, word := range strings.FieldsFunc(line, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",;&", r) }) {
		if name, value, ok := cutAssigned(word); ok && !strings.HasPrefix(value, "//") {
			c.add(name, value)
		}
	}
}

func cutAssigned(text string) (name, value string, ok bool) {
	i := strings.IndexAny(text, "=:")
	if i <= 0 {
		return "", "", false
	}
	return strings.Trim(text[:i], " \t\"'-"), text[i+1:], true
}

// carried is what the addresses in a text carry: the password of the user, or the
// user where that is all there is, which is how a token is given, and what the
// query says. Where the user ends is a guess when the password has an @ or a space
// in it, so each end there can be is taken.
func (c *collector) carried(text string) {
	_, whole, ok := strings.Cut(text, "://")
	if !ok {
		return
	}
	c.address(whole)
	// Each up to the next: a text may be nothing but addresses.
	for rest := range strings.SplitSeq(whole, "://") {
		c.address(rest)
	}
}

func (c *collector) address(rest string) {
	rest = digest.ReplaceAllString(rest, "")
	line, _, _ := strings.Cut(rest, "\n")
	word := rest
	if i := strings.IndexFunc(rest, unicode.IsSpace); i >= 0 {
		word = rest[:i]
	}
	for _, at := range []int{strings.IndexByte(line, '@'), strings.LastIndexByte(word, '@'), strings.LastIndexByte(line, '@')} {
		if at < 0 {
			continue
		}
		user, password, both := strings.Cut(rest[:at], ":")
		if !both {
			password = user
		}
		c.encoded(password)
	}
	// What ends the sentence or the quote the address is in is no part of it.
	if _, query, ok := strings.Cut(strings.TrimRight(word, "\"'`<>.,;:!)]}"), "?"); ok {
		for _, part := range strings.FieldsFunc(query, func(r rune) bool { return r == '&' || r == '#' }) {
			_, value, _ := strings.Cut(part, "=")
			c.encoded(value)
		}
	}
}

// encoded is a part of an address, as it stands in it and as it is meant.
func (c *collector) encoded(part string) {
	c.add("", part)
	if meant, err := url.PathUnescape(part); err == nil {
		c.add("", meant)
	}
}
