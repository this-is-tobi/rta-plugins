package main

import (
	"context"
	"fmt"
	"strconv"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// streamView is a stream: the metadata pairs, its newest entries, and the consumer
// groups that read it, where it has any.
//
// The newest and not the first, as for a list: a stream is written at its end, and
// one that is trimmed to a length has nothing of interest at the other. They are asked
// for with a count, so that a stream of millions costs what one of a hundred does.
//
// A row is one field of an entry and not one entry: the fields and their values are
// anybody's text, and joined in one cell there is no telling where one ends.
func streamView(ctx context.Context, c *client, key string, meta []view.Pair) (view.View, error) {
	r, err := c.do(ctx, "XREVRANGE", key, "+", "-", "COUNT", strconv.Itoa(maxValueItems+1))
	if err != nil {
		return nil, classify(err, c.addr, c.req)
	}
	entries := r.items
	held := boundOf(len(entries), c.count(ctx, "XLEN", key), "newest", "entries")
	if held.cut {
		entries = entries[:maxValueItems]
	}
	t := view.Table{Empty: "no entries", Columns: []view.Column{
		{Name: "ID"}, {Name: "Field", Kind: view.KindName}, {Name: "Value"},
	}}
	long := false
	for _, e := range entries {
		if len(e.items) < 2 {
			continue
		}
		fields := e.items[1].pairs()
		if len(fields) > maxValueItems {
			fields, long = fields[:maxValueItems], true
		}
		for _, f := range fields {
			t.Add(view.Plain(e.items[0].text()), view.Name(f[0]), view.Plain(written(f[1])))
		}
	}
	if held.cut {
		t.Warnings = append(t.Warnings, view.Error{Code: "redis.key.entries.partial",
			Message: held.shown, Hint: "redis-cli reads the rest"})
	}
	if long {
		t.Warnings = append(t.Warnings, view.Error{Code: "redis.key.fields.partial",
			Message: fmt.Sprintf("of an entry with more, the first %s are shown", format.CountOf(maxValueItems, "field")),
			Hint:    "redis-cli reads the rest"})
	}
	// The rows are fields, so the count of the entries is no total of theirs.
	if t.More = held.cut || long; !t.More {
		t.Total = len(t.Rows)
	}

	meta = append(meta, view.Pair{Key: "entries", Value: held.says})
	sections := []view.Section{{ID: "entries", Title: "entries", View: t}}
	groups, err := c.do(ctx, "XINFO", "GROUPS", key)
	if err != nil {
		meta = append(meta, view.Pair{Key: "consumer groups", Value: view.CouldNotRead(unreadReason(err, "XINFO GROUPS"))})
	} else if n := len(groups.items); n > 0 {
		meta = append(meta, view.Pair{Key: "consumer groups", Value: strconv.Itoa(n)})
		sections = append(sections, view.Section{ID: "groups", Title: "consumer groups", View: groupsTable(groups.items)})
	}
	return view.Sections{Items: append([]view.Section{{ID: "key", Title: "key", View: view.KeyValue{Pairs: meta}}}, sections...)}, nil
}

// groupsTable is who reads the stream and how far behind it is. Lag is empty before
// redis 7.0, and where the server says it does not know, which it does of a group
// that was moved or of a stream with entries deleted: neither is a lag of 0.
func groupsTable(groups []reply) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Group", Kind: view.KindName, Role: view.RoleTitle},
		{Name: "Consumers", Kind: view.KindNumber},
		{Name: "Pending", Kind: view.KindNumber},
		{Name: "Lag", Kind: view.KindNumber},
		{Name: "Last delivered", Priority: 1},
	}}
	for i, g := range groups {
		if i == maxValueItems {
			t.Warnings = append(t.Warnings, view.Error{Code: "redis.key.groups.partial",
				Message: fmt.Sprintf("the first %d of %d consumer groups are shown", maxValueItems, len(groups)),
				Hint:    "redis-cli reads the rest"})
			break
		}
		f := map[string]string{}
		for _, p := range g.pairs() {
			f[p[0]] = p[1]
		}
		t.Add(view.Name(f["name"]), view.Plain(f["consumers"]), view.Plain(f["pending"]), view.Plain(f["lag"]),
			view.Plain(f["last-delivered-id"]))
	}
	t.Total = len(groups)
	return t
}
