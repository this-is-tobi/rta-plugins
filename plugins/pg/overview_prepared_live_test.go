//go:build livepg

// A prepared transaction on a real server, which takes a server that allows them:
// listednames_live_test.go's setup with `-c max_prepared_transactions=5` after the
// image's name.
package main

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The statement the page gives is run as it is written, for a name with a quote, an
// escape sequence and a backslash in it.
func TestThePageNamesAPreparedTransactionAndWhatEndsIt(t *testing.T) {
	ctx := context.Background()
	conn, verr := connect(ctx, reqFor(t, "pg.status", liveValues(t, map[string]any{"database": "postgres"})))
	if verr != nil {
		t.Fatal(verr)
	}
	defer func() { _ = conn.Close(ctx) }()
	var allowed int
	if err := conn.QueryRow(ctx, "select current_setting('max_prepared_transactions')::int").Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	if allowed == 0 {
		t.Skip("the server has max_prepared_transactions = 0")
	}
	const gid = "it's\\an \x1b[31modd one"
	for _, sql := range []string{"begin", "create table rta_prepared (id int)", "prepare transaction " + sqlLiteral(gid)} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = conn.Exec(ctx, "rollback prepared "+sqlLiteral(gid)) })

	page := runLive(t, "pg.overview", map[string]any{"database": "postgres", "detail": true}).(view.Sections)
	var ends string
	for _, s := range page.Items {
		switch v := s.View.(type) {
		case view.KeyValue:
			if oldest := valueOf(v.Pairs, "oldest xact"); oldest != "<no such row>" &&
				!strings.HasSuffix(oldest, ", prepared ("+plugin.ListedName(gid)+" in postgres)") {
				t.Errorf("oldest xact = %q, want the prepared transaction", oldest)
			}
		case view.Table:
			if strings.EqualFold(s.Title, "prepared transactions") && len(v.Rows) == 1 {
				ends = v.Rows[0][4]
			}
		}
	}
	_, rollback, ok := strings.Cut(ends, " or ")
	if !ok {
		t.Fatalf("the page ends it by %q, want the two statements", ends)
	}
	if _, err := conn.Exec(ctx, rollback); err != nil {
		t.Fatalf("%s: %v", rollback, err)
	}
	var left int
	if err := conn.QueryRow(ctx, "select count(*) from pg_prepared_xacts").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d prepared transactions left, %v", left, err)
	}
}
