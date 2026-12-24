package main

import (
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// readingWords are what the caller's own statement may begin with.
//
// **The READ ONLY transaction refuses a write to a table, and that is not every way to
// change a server.** COPY ... TO PROGRAM starts a program there and COPY ... TO writes a
// file, a DO block runs either from inside, and LOAD brings a library into the server,
// all of them in a transaction that reads only, for a role that may. A NOTIFY, a
// CHECKPOINT and a CALL are not reads either.
//
// So a statement is held to the words that begin one that reads. It is no blocklist,
// which against a language with this many ways to spell a write is a promise nobody can
// keep: the words are few, and a text beginning with one holds no second statement (the
// message it is sent in takes one, and the server refuses another behind a semicolon).
// What it goes on to do, a WITH that deletes or an EXPLAIN that runs an UPDATE, is inside
// the transaction and the server's to refuse, which is why nothing after the first word
// is read here.
//
// What is left is a function a SELECT calls, which is the role's: one that ends a session
// or writes through a connection of its own is refused by no first word (readOnly).
var readingWords = map[string]bool{
	"SELECT": true, "WITH": true, "TABLE": true, "VALUES": true, "(": true,
	"SHOW": true, "EXPLAIN": true,
}

// checkStatement refuses a statement that is not one of those that read, and a text that
// holds none, before anything is connected to.
func checkStatement(req plugin.Request) *view.Error {
	word := firstWord(req.String("sql"))
	switch {
	case readingWords[word]:
		return nil
	case word == "":
		return view.Errorf("pg.query.empty", "there is no statement to run, only blanks or comments").
			WithInput("sql")
	}
	return view.Errorf("pg.query.readonly", "a statement that begins with %s is not one that only reads",
		plugin.ListedName(format.Clip(word, 40))).
		WithHint("one that begins with SELECT, WITH, TABLE, VALUES, SHOW or EXPLAIN is. The READ ONLY " +
			"transaction it runs in keeps those from writing to a table: a COPY can write a file on the server " +
			"or start a program there, and a DO block can do the same — by design, whatever the role may do").
		WithInput("sql")
}

// firstWord is the first word of text past its blanks, its comments and the statements
// with nothing in them, a keyword in upper case: one character where no word begins, and
// "" where nothing is left.
//
// **It stops where the server would go on reading, and never the other way.** What is
// passed over here and run there would be a statement nobody judged. So a comment inside a
// comment has to be closed before the outer one is, as PostgreSQL has it, a line comment
// ends at a carriage return too, and a comment left open is not closed for it.
func firstWord(text string) string {
	for {
		text = strings.TrimLeft(text, " \t\n\v\f\r;")
		switch {
		case strings.HasPrefix(text, "--"):
			end := strings.IndexAny(text, "\r\n")
			if end < 0 {
				return ""
			}
			text = text[end:]
		case strings.HasPrefix(text, "/*"):
			after, closed := pastComment(text)
			if !closed {
				return "/*"
			}
			text = after
		default:
			return leadingWord(text)
		}
	}
}

// pastComment is what follows the comment text begins with, and whether it is closed.
func pastComment(text string) (after string, closed bool) {
	for i, depth := 0, 0; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], "/*"):
			depth++
			i += len("/*")
		case strings.HasPrefix(text[i:], "*/"):
			depth--
			i += len("*/")
			if depth == 0 {
				return text[i:], true
			}
		default:
			i++
		}
	}
	return "", false
}

// leadingWord cuts the word text begins with, whole as the server reads one: every byte of
// a character outside ASCII is part of a name to it, so SELECTé is a name and no SELECT.
//
// Upper case by ASCII alone, for the same reason: Unicode has other letters whose upper
// case is an S, and a name written with one is a name to the server too.
func leadingWord(text string) string {
	end := 0
	for end < len(text) && inWord(text[end]) {
		end++
	}
	if end == 0 {
		return text[:min(1, len(text))]
	}
	upper := []byte(text[:end])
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
