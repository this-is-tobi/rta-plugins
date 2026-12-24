package family

import (
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What the caller's own statement may begin with.
//
// **The READ ONLY transaction refuses a write to a table, for as long as it lasts, and
// that is not every way to change a server.** A statement can end the transaction and go
// on without it: a procedure may COMMIT, or START TRANSACTION, and write after it, and
// MariaDB runs a compound statement (BEGIN NOT ATOMIC ... END) that belongs to no
// procedure, so the commit and the DELETE behind it fit in the one statement a call
// sends. And what changes the server and no table is nothing the transaction has an
// opinion on: KILL, SET GLOBAL, FLUSH, SHUTDOWN, a RESET that deletes the binary logs.
//
// So a statement is held to the words that begin one that reads. It is no blocklist,
// which against a language with this many ways to spell a write is a promise nobody can
// keep: the words are few, a text beginning with one holds no second statement (the
// driver never offers the server several in one text), and nothing such a statement
// calls may commit, a function being refused it. What it goes on to do, a WITH that
// deletes or an EXPLAIN that runs an UPDATE, is inside the transaction and the server's
// to refuse, which is why nothing after the first word is read here but the one thing
// such a statement does outside every table (writesFile).
var readingWords = map[string]bool{
	"SELECT": true, "WITH": true, "TABLE": true, "VALUES": true, "(": true,
	"SHOW": true, "DESCRIBE": true, "DESC": true, "EXPLAIN": true,
}

// analyzedWords are what follows ANALYZE where MariaDB runs a statement and shows how it
// went. ANALYZE TABLE is the other one of that name: it commits, and writes statistics.
var analyzedWords = map[string]bool{"FORMAT": true, "SELECT": true, "WITH": true, "(": true}

// checkStatement refuses a statement that is not one of those that read, and a text that
// holds none, before anything is connected to.
func checkStatement(req plugin.Request) *view.Error {
	word, rest := nextWord(req.String("sql"))
	reads := readingWords[word]
	if word == "ANALYZE" {
		after, _ := nextWord(rest)
		reads = analyzedWords[after]
	}
	switch {
	case reads && writesFile(req.String("sql")):
		return view.Errorf(engine.NS+".query.readonly", "a statement with INTO OUTFILE or INTO DUMPFILE is not one that only reads").
			WithHint("it writes a file on the server, which the READ ONLY transaction does not refuse: take the rows from " +
				"this answer instead. The two words are refused wherever they stand, in a string and as a name too").
			WithInput("sql")
	case reads:
		return nil
	case word == "" || word == ";":
		return view.Errorf(engine.NS+".query.empty", "there is no statement to run, only blanks or comments").
			WithInput("sql")
	}
	return view.Errorf(engine.NS+".query.readonly", "a statement that begins with %s is not one that only reads",
		listed(format.Clip(word, 40))).
		WithHint("one that begins with SELECT, WITH, TABLE, VALUES, SHOW, DESCRIBE or EXPLAIN is. The READ ONLY " +
			"transaction it runs in holds for those: a CALL may end it and write, and a KILL or a SET changes " +
			"the server — by design, whatever the account may do").
		WithInput("sql")
}

// writesFile reports whether text holds OUTFILE or DUMPFILE, the words a statement that
// writes its rows to a file on the server cannot be spelled without: a keyword has no
// quoted form and no escape, and is read by its letters alone, in either case.
//
// Looked for in the whole text and not where the grammar would have it. To know a string
// or a comment from the rest takes the server's own reading of both, which its sql_mode
// and its version change, so a value that holds the word is refused with the statement
// that means it. A digit before it is no part of the word: the version a comment the
// server runs begins with stands right against what is in it (/*!50000OUTFILE).
func writesFile(text string) bool {
	upper := upperASCII(text)
	for _, word := range []string{"OUTFILE", "DUMPFILE"} {
		for from := 0; ; {
			at := strings.Index(upper[from:], word)
			if at < 0 {
				break
			}
			start, end := from+at, from+at+len(word)
			before := start > 0 && inWord(upper[start-1]) && (upper[start-1] < '0' || upper[start-1] > '9')
			if !before && (end == len(upper) || !inWord(upper[end])) {
				return true
			}
			from = end
		}
	}
	return false
}

// blanks are what the server's lexer passes over between two words.
const blanks = " \t\n\v\f\r"

// nextWord is the first word of text past its blanks and comments, a keyword in upper
// case, and what follows it: one character where no word begins, and "" where nothing
// is left.
//
// **It stops where the server would go on reading, and never the other way.** What is
// passed over here and run there would be a statement nobody judged. So a comment the
// server runs the inside of (/*! and MariaDB's /*M!) is no comment, `--` begins one only
// before a blank, a comment left open is not closed for it, and a zero byte ends one, as
// it does for the server.
func nextWord(text string) (word, rest string) {
	for {
		text = strings.TrimLeft(text, blanks)
		switch {
		case text == "":
			return "", ""
		case strings.HasPrefix(text, "/*!"):
			return "/*!", text[len("/*!"):]
		case strings.HasPrefix(text, "/*M!"):
			return "/*M!", text[len("/*M!"):]
		case strings.HasPrefix(text, "/*"):
			_, after, closed := strings.Cut(text[len("/*"):], "*/")
			if !closed {
				return "/*", ""
			}
			text = after
		case text[0] == '#', opensDashes(text):
			end := strings.IndexAny(text, "\n\x00")
			if end < 0 {
				return "", ""
			}
			text = text[end:]
		default:
			return cutWord(text)
		}
	}
}

func opensDashes(text string) bool {
	after, dashes := strings.CutPrefix(text, "--")
	return dashes && (after == "" || strings.IndexByte(blanks, after[0]) >= 0)
}

// cutWord cuts the word text begins with, whole as the server reads one: every byte of a
// character outside ASCII is part of a name to it, so SELECTé is a name and no SELECT.
//
// Upper case by ASCII alone, for the same reason: Unicode has other letters whose upper
// case is an S, and a name written with one is a name to the server too.
func cutWord(text string) (word, rest string) {
	end := 0
	for end < len(text) && inWord(text[end]) {
		end++
	}
	if end == 0 {
		return text[:1], text[1:]
	}
	return upperASCII(text[:end]), text[end:]
}

func upperASCII(text string) string {
	upper := []byte(text)
	for i, c := range upper {
		if 'a' <= c && c <= 'z' {
			upper[i] = c - 'a' + 'A'
		}
	}
	return string(upper)
}

func inWord(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_' || c == '$' || c >= 0x80
}
