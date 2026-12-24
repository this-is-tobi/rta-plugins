package main

import (
	"cmp"
	"context"
	"io"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

const (
	// suggestedFrom is how much of an archive is decompressed to answer a press of tab. A
	// tar is read from its start to know its names, and a person is waiting: what the
	// first of it holds is offered, and the rest is typed.
	suggestedFrom = 32 << 20
	// maxSuggested is how many names are offered. The shell narrows them by what is typed
	// after they are answered, so what is cut is out of reach of any typing: the deepest
	// go first, which leaves every folder near the top.
	maxSuggested = 2000
)

// suggestNames completes the name of an entry, or of a folder alone, from the archive the
// call names. Not Live, since a shell never asks a Live input, and so without the
// passphrase, which no completion is given: a sealed archive offers names only to an
// identity file that opens it.
func suggestNames(foldersOnly bool) func(context.Context, plugin.Request) []string {
	return func(ctx context.Context, req plugin.Request) []string {
		src, verr := openSource(req, "file")
		if verr != nil {
			return nil
		}
		defer src.Close()
		b := newBudget(req, src.size)
		b.left = min(b.left, suggestedFrom)
		j := newJudge()
		names := map[string]bool{}
		// What was found before the walk stopped is offered whatever stopped it.
		_ = src.walk(b, func(e entry, _ io.Reader) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if j.count >= req.Int("max-entries") {
				return errStop
			}
			clean, _ := j.check(e)
			if clean == "" || !utf8.ValidString(e.name) {
				return nil
			}
			if e.kind == kindDir || !foldersOnly {
				names[e.name] = true
			}
			// The folders it is in, which an archive need not have an entry for, spelled as
			// this entry spells them.
			name := strings.TrimSuffix(e.name, "/")
			for i := strings.LastIndexByte(name, '/'); i > 0; i = strings.LastIndexByte(name[:i], '/') {
				if names[name[:i+1]] || path.Clean(name[:i+1]) == "." {
					break
				}
				names[name[:i+1]] = true
			}
			return nil
		})
		out := make([]string, 0, len(names))
		for name := range names {
			out = append(out, name)
		}
		slices.SortFunc(out, func(a, b string) int {
			return cmp.Or(cmp.Compare(depth(a), depth(b)), cmp.Compare(a, b))
		})
		return out[:min(len(out), maxSuggested)]
	}
}

// depth is how many folders name is in, a folder's own slash not counted.
func depth(name string) int { return strings.Count(strings.TrimSuffix(name, "/"), "/") }
