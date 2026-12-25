package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// pagedGitLab answers every path with the body prepared for it, saying a next
// page exists when next is set and how many the listing holds when total is
// given, which GitLab leaves out past ten thousand rows.
func pagedGitLab(t *testing.T, next bool, total string, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.EscapedPath()
		if q := r.URL.Query().Get("state"); q != "" {
			key += "?state=" + q
		}
		body, ok := routes[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"404 Not Found"}`))
			return
		}
		if next {
			w.Header().Set("X-Next-Page", "2")
		}
		if total != "" {
			w.Header().Set("X-Total", total)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

var listsOfTwo = []struct {
	id, path, body string
}{
	{"gitlab.project.list", "/projects", `[{"path_with_namespace":"g/a"},{"path_with_namespace":"g/b"}]`},
	{"gitlab.issue.list", "/projects/g%2Fp/issues?state=opened", `[{"iid":1},{"iid":2}]`},
	{"gitlab.mr.list", "/projects/g%2Fp/merge_requests?state=opened", `[{"iid":1},{"iid":2}]`},
	{"gitlab.pipeline.list", "/projects/g%2Fp/pipelines", `[{"id":1},{"id":2}]`},
	{"gitlab.release.list", "/projects/g%2Fp/releases", `[{"tag_name":"v2"},{"tag_name":"v1"}]`},
}

func listOfCut(t *testing.T, srv *httptest.Server, id string, extra map[string]any) view.Table {
	t.Helper()
	in := map[string]any{"url": srv.URL, "token": fakeToken}
	if id != "gitlab.project.list" {
		in["project"] = "g/p"
	}
	for k, v := range extra {
		in[k] = v
	}
	v, err := run(t, id, in)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("%s answered a %T", id, v)
	}
	return tbl
}

// A list cut at its limit that GitLab did not count says it goes on in a field,
// for what reads the answer without reading the sentence.
func TestAListGitLabDidNotCountSaysItGoesOn(t *testing.T) {
	for _, l := range listsOfTwo {
		routes := map[string]string{l.path: l.body}
		cut := listOfCut(t, pagedGitLab(t, true, "", routes), l.id, map[string]any{"limit": 2})
		if !cut.More || cut.Total != 0 {
			t.Errorf("%s cut: more = %v, total = %d; want a list that goes on, uncounted", l.id, cut.More, cut.Total)
		}
		if len(cut.Warnings) != 1 || cut.Warnings[0].Code != "gitlab.list.partial" ||
			!strings.Contains(cut.Warnings[0].Hint, "up to 100") {
			t.Errorf("%s cut: warnings = %+v", l.id, cut.Warnings)
		}
		whole := listOfCut(t, pagedGitLab(t, false, "", routes), l.id, nil)
		if whole.More || whole.Total != 2 || len(whole.Warnings) != 0 {
			t.Errorf("%s whole: more = %v, total = %d, warnings = %+v", l.id, whole.More, whole.Total, whole.Warnings)
		}
	}
}

// GitLab counts a list up to ten thousand rows, and the count says more than a
// flag does.
func TestAListGitLabCountedSaysHowMany(t *testing.T) {
	for _, l := range listsOfTwo {
		cut := listOfCut(t, pagedGitLab(t, true, "41", map[string]string{l.path: l.body}), l.id, map[string]any{"limit": 2})
		if cut.Total != 41 || cut.More || len(cut.Warnings) != 1 {
			t.Errorf("%s: total = %d, more = %v, warnings = %+v; want 41 of them and one warning",
				l.id, cut.Total, cut.More, cut.Warnings)
		}
	}
}

// At a hundred there is no higher limit to ask for, so the hint does not send
// anyone after one.
func TestAtTheMostACallListsNoHintSaysRaiseIt(t *testing.T) {
	srv := pagedGitLab(t, true, "", map[string]string{"/projects/g%2Fp/releases": "[" + strings.Repeat(`{"tag_name":"v"},`, 99) + `{"tag_name":"v"}]`})
	cut := listOfCut(t, srv, "gitlab.release.list", map[string]any{"limit": mostListed})
	if !cut.More || len(cut.Warnings) != 1 || strings.Contains(cut.Warnings[0].Hint, "raise") {
		t.Errorf("more = %v, warnings = %+v; want the list to go on and no advice to raise the limit", cut.More, cut.Warnings)
	}
}

// The jobs of a pipeline are one page that no input raises, so the warning
// offers no limit, and More, which asks for a limit to be raised, is not said.
func TestAPipelineWithMoreJobsThanOnePageSaysHowMany(t *testing.T) {
	jobs := `[{"id":2,"name":"b","status":"success"},{"id":1,"name":"a","status":"success"}]`
	for _, tc := range []struct {
		total string
		want  int
	}{{"141", 141}, {"", 0}} {
		srv := pagedGitLab(t, true, tc.total, map[string]string{"/projects/g%2Fp/pipelines/5/jobs": jobs})
		tbl := listOfCut(t, srv, "gitlab.pipeline.show", map[string]any{"id": 5})
		if tbl.Total != tc.want || tbl.More {
			t.Errorf("X-Total %q: total = %d, more = %v; want total %d and no more", tc.total, tbl.Total, tbl.More, tc.want)
		}
		if len(tbl.Warnings) != 1 || strings.Contains(tbl.Warnings[0].Hint, "limit") {
			t.Errorf("X-Total %q: warnings = %+v, want one that offers no limit", tc.total, tbl.Warnings)
		}
	}
}

// The latest few comments are part of a thread the page counted, so the table
// says how long the thread is rather than how many rows it drew.
func TestTheLatestCommentsAreCountedAsAllThereAre(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects/g%2Fp/issues/7": `{"iid":7,"title":"t","state":"opened","author":{"username":"ann"},"user_notes_count":12}`,
		"/projects/g%2Fp/issues/7/notes": `[{"body":"second","author":{"username":"bob"}},
			{"body":"first","author":{"username":"cy"}}]`,
	})
	v := showIssue(t, srv)
	for _, s := range v.(view.Sections).Items {
		if s.ID != "comments" {
			continue
		}
		tbl := s.View.(view.Table)
		if len(tbl.Rows) != 2 || tbl.Total != 12 || tbl.More {
			t.Errorf("comments = %d rows of %d, more %v; want 2 of 12", len(tbl.Rows), tbl.Total, tbl.More)
		}
		return
	}
	t.Fatal("the page has no comments section")
}
