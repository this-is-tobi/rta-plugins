package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func keyShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "redis.key.show",
		Summary:  "Everything about one key except what it holds",
		Keywords: []string{"type", "ttl", "size", "encoding", "idle", "info"},
		Examples: []plugin.Example{
			{Title: "one key's page", Inputs: map[string]any{"key": "session:42"}},
		},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "One key's type, how much it holds, how long it has left, when it was last used, the memory it " +
			"takes and how the server encodes it, and for a stream the consumer groups that read it with how much " +
			"waits for each.\n\n" +
			"Never a value, a member or a hash's field name: this is the read tier, and redis.key.get is where " +
			"contents live.\n\n" +
			"The idle time is `OBJECT IDLETIME`, or `OBJECT FREQ` on a server that evicts by how often a key is used. " +
			"Looking leaves both as they were from Redis 7.2 on, which lets a connection ask for it (`CLIENT " +
			"NO-TOUCH`); an older server counts the look as a use, after the page has read them.\n\n" +
			"What the ACL user may not run, or a managed server does not have, is left out and named in a warning.",
		Agent: "One key without what it holds: its type, size or number of members, time to live, idle time, memory " +
			"and encoding, and a stream's consumer groups. `key` is the exact key.",
		Actions: []plugin.Action{{Key: "v", Label: "reveal", Target: "redis.key.get", Source: plugin.ActionSelf, Confirm: true}},
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withClient(ctx, req, func(ctx context.Context, c *client) (view.View, error) {
				v, err := keyShowView(ctx, c, req)
				return v, keyDrawing(ctx, c, req, "redis.key.show").Answer(err, req)
			})
		},
	}, plugin.Field{Name: "key", Type: plugin.String, Positional: true, Required: true,
		Help: "the exact key to describe"})
}

// keyCounts is how much a key of each type holds: the line that says it, and the command
// that counts without returning any of it. A type that is not here is a module's own.
var keyCounts = map[string]struct{ line, command string }{
	"string": {"size", "STRLEN"},
	"hash":   {"fields", "HLEN"},
	"list":   {"members", "LLEN"},
	"set":    {"members", "SCARD"},
	"zset":   {"members", "ZCARD"},
	"stream": {"entries", "XLEN"},
}

// keyShowView reads the idle time first, and what counts a key's members last. The OBJECT
// and MEMORY commands, TYPE and TTL look a key up without marking it used; STRLEN, HLEN
// and their like, and XINFO, mark it, which sets the idle time back to nothing and is one
// more use to a server that evicts by them. CLIENT NO-TOUCH says that none of what this
// connection asks is a use, so that the second look at a key does not report the first.
// It is Redis 7.2's, so its refusal is an older server, a proxy or an ACL user without it,
// and the order is what is left.
func keyShowView(ctx context.Context, c *client, req plugin.Request) (view.View, error) {
	key := req.String("key")
	_, _ = c.do(ctx, "CLIENT", "NO-TOUCH", "ON")
	idle, idleErr := c.do(ctx, "OBJECT", "IDLETIME", key)
	typ, err := c.do(ctx, "TYPE", key)
	if err != nil {
		return nil, classify(err, c.addr, c.req)
	}
	if typ.text() == "none" {
		return nil, noKey(c, req, key)
	}
	p := &keyPage{c: c, card: view.KeyValue{Numbers: map[string]float64{}, Pairs: []view.Pair{
		{Key: "key", Value: plugin.ListedName(key)},
		{Key: "type", Value: typ.text()},
	}}}
	used := view.Pair{Key: "idle", Value: span(secondsOf(idle.num)), Figure: "idle_seconds"}
	var srv *serverError
	if asServerError(idleErr, &srv) && !refused(idleErr) {
		// Told from any other error by asking, and not by its sentence: a server keeps
		// the one or the other.
		if freq, err := c.do(ctx, "OBJECT", "FREQ", key); err == nil {
			idle, idleErr = freq, nil
			used = view.Pair{Key: "frequency", Figure: "frequency",
				Value: strconv.FormatInt(freq.num, 10) + " of 255, the server's logarithmic count of its uses"}
		}
	}
	encoding, encoded := p.ask(ctx, "encoding", "OBJECT", "ENCODING", key)
	memory, weighed := p.ask(ctx, "memory", "MEMORY", "USAGE", key)
	ttl, timed := p.ask(ctx, "time to live", "TTL", key)

	if count, ok := keyCounts[typ.text()]; ok {
		if n, ok := p.ask(ctx, count.line, count.command, key); ok {
			line := view.Pair{Key: count.line, Value: strconv.FormatInt(n.num, 10), Figure: count.line}
			if count.line == "size" {
				line.Value, line.Figure = format.Bytes(n.num), "size_bytes"
			}
			p.number(line, n)
		}
	}
	if timed {
		line := view.Pair{Key: "ttl", Value: ttlText(ttl.num)}
		if ttl.num < 0 {
			p.card.Pairs = append(p.card.Pairs, line)
		} else {
			line.Figure = "ttl_seconds"
			p.number(line, ttl)
			p.card.Pairs = append(p.card.Pairs, view.Pair{Key: "expires", Value: format.When(time.Now().Add(secondsOf(ttl.num)))})
		}
	}
	if p.answered("idle time", idle, idleErr, "OBJECT", "IDLETIME") {
		p.number(used, idle)
	}
	if weighed {
		p.number(view.Pair{Key: "memory", Value: format.Bytes(memory.num), Figure: "memory_bytes"}, memory)
	}
	if encoded {
		p.card.Pairs = append(p.card.Pairs, view.Pair{Key: "encoding", Value: encoding.text()})
	}
	var groups []reply
	if typ.text() == "stream" {
		if r, ok := p.ask(ctx, "consumer groups", "XINFO", "GROUPS", key); ok {
			groups = r.items
			p.card.Pairs = append(p.card.Pairs, view.Pair{Key: "consumer groups", Value: strconv.Itoa(len(groups))})
		}
	}
	if p.lost != nil {
		return nil, classify(p.lost, c.addr, c.req)
	}
	if len(groups) == 0 {
		return p.card, nil
	}
	return view.Sections{Items: []view.Section{
		{ID: "key", Title: "key", View: p.card},
		{ID: "groups", Title: "consumer groups", View: groupsTable(groups)},
	}}, nil
}

// keyPage gathers what the server says of one key. Each fact is a command of its own that
// the ACL user may be refused or the server not have, and the others stand without it.
type keyPage struct {
	c    *client
	card view.KeyValue
	// lost is why the connection ended, after which nothing was asked.
	lost error
}

// ask reads one fact, called what where it could not be read. command ends in the key.
func (p *keyPage) ask(ctx context.Context, what string, command ...string) (reply, bool) {
	if p.lost != nil {
		return reply{}, false
	}
	r, err := p.c.do(ctx, command...)
	return r, p.answered(what, r, err, command[:len(command)-1]...)
}

// answered reports whether r is a fact, and otherwise notes which one is left out and why.
// A null is neither: the key went since its type was read, or its type has no such fact.
func (p *keyPage) answered(what string, r reply, err error, command ...string) bool {
	var srv *serverError
	switch {
	case err == nil:
		return !r.null
	case !asServerError(err, &srv):
		p.lost = err
		return false
	}
	w := view.Error{Code: "redis.key.show.partial",
		Message: what + " not shown: " + unreadReason(err, strings.Join(command, " "))}
	if refused(err) {
		w.Hint = "it needs +" + strings.ToLower(strings.Join(command, "|"))
	}
	p.card.Warnings = append(p.card.Warnings, w)
	return false
}

// number adds a line and, under its figure, the number it is the sentence of.
func (p *keyPage) number(line view.Pair, r reply) {
	p.card.Pairs = append(p.card.Pairs, line)
	p.card.Numbers[line.Figure] = float64(r.num)
}
