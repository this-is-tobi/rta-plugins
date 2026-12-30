package main

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func valuesOf(text string) fields { return fields{"helm": fields{"values": text}} }

func jsonnetOf(code string) fields {
	return fields{"directory": fields{"jsonnet": fields{"extVars": list{fields{"name": "p", "value": code, "code": true}}}}}
}

// Whoever writes a message may leave some of it out, and what is left of a value is
// still most of a password.
func TestWhatIsLeftOfAValueThatWasCutIsHidden(t *testing.T) {
	pass := made("hunt", "er2x9")
	long := pass + "-correct-horse-battery"
	for name, c := range map[string]struct {
		source          fields
		message, secret string
	}{
		"at the end":           {parametersOf(long), "admission denied: the password " + long[:18], pass},
		"with dots":            {parametersOf(long), `the password "` + long[:18] + `..." is weak`, pass},
		"with an ellipsis":     {parametersOf(long), "the password -p" + long[:18] + "… is weak", pass},
		"counted":              {parametersOf(long), `the password "` + long[:18] + `" (12 more characters) is weak`, pass},
		"in its middle":        {parametersOf(long), "input_value='" + long[:14] + "..." + long[20:] + "'", pass},
		"at its beginning":     {parametersOf(long), "input_value='..." + long[14:] + "' is weak", long[20:]},
		"with a space behind":  {parametersOf(long), "the password [...] " + long[14:] + " is weak", long[20:]},
		"in a window of JSON":  {valuesOf("password: " + long + "\nport: 8080\n"), `v1.ConfigMap.Data: ReadString: expects " or n, but found 8, error found in #10 byte of ...|battery","port":8080},"k|..., bigger context ...|` + long[4:] + `","port":8080},"kind":"ConfigMap"|...`, long[4:]},
		"by what is shown now": {parametersOf(long), strings.Repeat("x", longestSaid-12) + "-p" + long, pass},
	} {
		t.Run(name, func(t *testing.T) { wantUnsaid(t, saying(c.message, c.source), c.secret) })
	}
}

func TestASentenceThatEndsLosesNoWordForIt(t *testing.T) {
	held := heldAs("table-of-contents", "ound-of-music", "available-replicas", "default/x")
	for _, text := range []string{"spec.selector: field is immutable", "configmaps x not found", "1 of 3 updated replicas are unavailable",
		"waiting... for 2 more"} {
		if got := said(text, held...); got != text {
			t.Errorf("said(%q) = %q", text, got)
		}
	}
}

func TestAValueIsFoundWhereverAnApplicationWritesIt(t *testing.T) {
	pass := made("hunt", "er2x9")
	script := "curl https://h.example.com/x?y=1\nmysql -uroot -p" + pass + " shop\n"
	for name, c := range map[string]struct {
		source          fields
		message, secret string
	}{
		"an address before it, quoted": {parametersOf(script), "spec.x: Invalid value: " + quoted(t, script) + ": must be shorter", pass},
		"between two addresses": {parametersOf("https://u:p@one.example.com/x " + pass + " https://two"),
			"the value https://u:p@one.example.com/x " + pass + " https://two is bad", pass},
		"a variable of a program":           {jsonnetOf("local p = '" + pass + "'; { password: p }"), "RUNTIME ERROR: the password " + pass + " is weak", pass},
		"an argument in a program":          {jsonnetOf("std.join('-', ['abcde', '" + pass + "'])"), "RUNTIME ERROR: the password " + pass + " is weak", pass},
		"a key":                             {valuesOf("tokens:\n  " + pass + ": admin\n"), `strict decoding error: unknown field "spec.tokens.` + pass + `" in it`, pass},
		"a key of an object":                {fields{"helm": fields{"valuesObject": fields{"tokens": fields{pass: "admin"}}}}, "unknown field spec.tokens." + pass + " in it", pass},
		"a short one before its name":       {valuesOf("env:\n- value: \"917\"\n  name: PIN\n"), "the PIN 917 is weak", "917"},
		"a short number before its name":    {valuesOf("env:\n- value: 917\n  name: PIN\n"), "the PIN 917 is weak", "917"},
		"a short one under a long key":      {valuesOf(strings.Repeat("a", 5*longestKey) + ": 917\n"), "the value of " + strings.Repeat("a", 5*longestKey) + "=917 is weak", "917"},
		"a long number":                     {valuesOf("pin: 123456789012345678\n"), "the pin 123456789012345680 is bad", "1234567890123456"},
		"a number with a zero at its end":   {valuesOf("pin: 73519284.50\n"), "the pin 73519284.5 is bad", "73519284"},
		"a number with a zero before it":    {valuesOf("pin: 0973519284\n"), "the pin 973519284 is bad", "973519284"},
		"a parameter that becomes a number": {parametersOf("73519284.50"), "the pin 7.35192845e+07 is bad", "7.35192845"},
		"a character Go writes as bytes":    {parametersOf("é" + pass), `the value "\xc3\xa9` + pass + `" is bad`, pass},
		"a character JSON writes as two":    {parametersOf("\U0001F511" + pass), `the value "\ud83d\udd11` + pass + `" is bad`, pass},
	} {
		t.Run(name, func(t *testing.T) { wantUnsaid(t, saying(c.message, c.source), c.secret) })
	}
}

// Whatever stands around a value where it is held and where it is said, an address
// most of all, whose end is a guess.
func TestAValueIsFoundWhateverIsAroundIt(t *testing.T) {
	r := rand.New(rand.NewPCG(77, 78))
	pass := made("Zq7x", "K9wv")
	around := []string{pass, " ", "\n", "\"", "'", ":", "=", "https://", "u:p@", "h.example.com", "/x", "?a=1", "#", ",", "{", "}", "[", "]", "word", "é",
		"\\", "\t", "-p", "@", "&", ": ", "- ", "... ", "|", "<", "%40", ";"}
	some := func(n int) string {
		var out strings.Builder
		for range r.IntN(n) {
			out.WriteString(around[r.IntN(len(around))])
		}
		return out.String()
	}
	for range 1000 {
		value := some(6) + pass + some(6)
		held, err := decode([]byte(quoted(t, fields{"spec": fields{"source": parametersOf(value)}})), &struct{}{}, answered)
		if err != nil {
			t.Fatal(err)
		}
		before, behind := some(4), some(4)
		if strings.Contains(before+behind, pass) {
			continue
		}
		for _, says := range []string{value, quoted(t, value), quoted(t, quoted(t, value))} {
			if got := said(before+" the word "+says+" is bad "+behind, held...); repeats(got, pass) {
				t.Fatalf("%q in %q is said: %q", value, says, got)
			}
		}
	}
}

// A key is most often a word that a sentence cannot do without.
func TestAKeyThatIsAWordStaysInASentence(t *testing.T) {
	const text = "the replicaCount of autoscaling is no number, nor is sha256"
	app := saying(text, valuesOf("autoscaling:\n  replicaCount: many\n  sha256: none\n"))
	if got := everyWord(t, app); !strings.Contains(got, text) {
		t.Errorf("a key is hidden: %s", got)
	}
}

// An answer with more in it than is looked through says so little rather than what
// was not looked for.
func TestNoSentenceIsShownWhereTheValuesAreNotAllKnown(t *testing.T) {
	c := newCollector()
	c.room = 1000
	c.text("", "a value of an application", 0)
	if got := said("an ordinary sentence", c.withheld()); got == hidden {
		t.Error("a sentence is hidden with room left")
	}
	c.text("", strings.Repeat("one more ", 1000), 0)
	if got := said("an ordinary sentence", c.withheld()); got != hidden {
		t.Errorf("said %q", got)
	}
	if got := said(" \n", c.withheld()); got != "" {
		t.Errorf("nothing is said to be %q", got)
	}
}

func TestALongSentenceIsCutAndSaysSo(t *testing.T) {
	got := said("a" + strings.Repeat("é ", longestSaid))
	if len(got) > longestSaid+len("…") || !strings.HasSuffix(got, "é …") {
		t.Errorf("%d bytes, ending in %q", len(got), got[len(got)-9:])
	}
	object := `spec.template: Invalid value: {"a":"` + strings.Repeat("b", 2*longestSaid) + `"}: field is immutable`
	if got, want := said(object), "spec.template: Invalid value: "+hidden+": field is immutable"; got != want {
		t.Errorf("said %q, want %q", got, want)
	}
}

// Finding every value at once is finding each by itself.
func TestEveryValueIsFoundWhereverItIs(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	word := func(n int) string {
		out := make([]byte, n)
		for i := range out {
			out[i] = "ab"[r.IntN(2)]
		}
		return string(out)
	}
	for range 5000 {
		values := make([]string, 1+r.IntN(12))
		for i := range values {
			values[i] = word(shortest + r.IntN(5))
		}
		text := word(r.IntN(40))
		want, got := make([]bool, len(text)), make([]bool, len(text))
		for _, v := range values {
			for at := range text {
				for i := range len(v) {
					if strings.HasPrefix(text[at:], v) {
						want[at+i] = true
					}
				}
			}
		}
		w := heldAs(values...)[0]
		for at := range text {
			for i := range w.longest(text[at:]) {
				got[at+i] = true
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%q in %q: %v, want %v", values, text, got, want)
		}
	}
}
