package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// pagedGitHub answers every path with one page of rows, and says with a Link
// header that another follows, or with total_count how many there are in all.
func pagedGitHub(t *testing.T, more bool, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
			return
		}
		if more {
			w.Header().Set("Link", `<https://api.github.com/x?page=2>; rel="next"`)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func listOfCut(t *testing.T, id string, srv *httptest.Server, inputs map[string]any) view.Table {
	t.Helper()
	in := map[string]any{"url": srv.URL, "token": fakeToken}
	for k, v := range inputs {
		in[k] = v
	}
	v, err := run(t, id, in)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Table)
}

// A listing that stopped at its limit, with the API saying only that a next page
// exists, says in a field that it goes on: a warning is a sentence, and the key
// that asks for more rows, a filter and a script go by the field. A total of
// the rows sent would say they are all there are.
func TestAListTheAPIDidNotCountSaysItGoesOn(t *testing.T) {
	for _, tc := range []struct {
		id, path, body string
	}{
		{"github.repo.list", "/user/repos", `[{"full_name":"o/r"},{"full_name":"o/s"}]`},
		{"github.pr.list", "/repos/o/r/pulls", `[{"number":1,"title":"a"},{"number":2,"title":"b"}]`},
		{"github.release.list", "/repos/o/r/releases", `[{"tag_name":"v2"},{"tag_name":"v1"}]`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			srv := pagedGitHub(t, true, map[string]string{tc.path: tc.body})
			inputs := map[string]any{"limit": 2}
			if tc.id != "github.repo.list" {
				inputs["repo"] = "o/r"
			}
			cut := listOfCut(t, tc.id, srv, inputs)
			if len(cut.Rows) != 2 || !cut.More || cut.Total != 0 {
				t.Errorf("%d rows, more %v, total %d; want 2 rows, more and no total", len(cut.Rows), cut.More, cut.Total)
			}
			if len(cut.Warnings) != 1 || cut.Warnings[0].Code != "github.list.partial" ||
				!strings.Contains(cut.Warnings[0].Hint, "up to 100") {
				t.Errorf("warnings = %+v, want the one that says how to ask for more", cut.Warnings)
			}

			whole := listOfCut(t, tc.id, pagedGitHub(t, false, map[string]string{tc.path: tc.body}), inputs)
			if whole.More || whole.Total != 2 || len(whole.Warnings) != 0 {
				t.Errorf("a list with no next page: more %v, total %d, warnings %v", whole.More, whole.Total, whole.Warnings)
			}
		})
	}
}

// Where the API counted the whole list, the count is the answer: a number says
// more than that there is a rest.
func TestAListTheAPICountedSaysHowMany(t *testing.T) {
	for name, tc := range map[string]struct {
		id, path, body string
		total          int
	}{
		"issues": {"github.issue.list", "/search/issues",
			`{"total_count":41,"items":[{"number":1,"title":"a"},{"number":2,"title":"b"}]}`, 41},
		"runs": {"github.run.list", "/repos/o/r/actions/runs",
			`{"total_count":41,"workflow_runs":[{"id":1,"name":"ci"},{"id":2,"name":"ci"}]}`, 41},
	} {
		t.Run(name, func(t *testing.T) {
			srv := pagedGitHub(t, false, map[string]string{tc.path: tc.body})
			cut := listOfCut(t, tc.id, srv, map[string]any{"repo": "o/r", "limit": 2})
			if cut.Total != tc.total || cut.More {
				t.Errorf("total %d, more %v; want %d and no more", cut.Total, cut.More, tc.total)
			}
			if len(cut.Warnings) != 1 {
				t.Errorf("warnings = %+v, want the one that says how to ask for more", cut.Warnings)
			}
		})
	}
}

// Runs are counted past what one call answers where GitHub holds back the rest of a
// filtered list, so a page shorter than its limit is not the whole of them.
func TestARunListShorterThanItsCountDoesNotClaimAll(t *testing.T) {
	srv := pagedGitHub(t, false, map[string]string{
		"/repos/o/r/actions/runs": `{"total_count":41,"workflow_runs":[{"id":1,"name":"ci"}]}`,
	})
	cut := listOfCut(t, "github.run.list", srv, map[string]any{"repo": "o/r", "limit": 30})
	if cut.Total != 41 || len(cut.Warnings) != 0 {
		t.Errorf("total %d, warnings %v; want 41 and no advice to raise a limit that was not reached", cut.Total, cut.Warnings)
	}
}

// The jobs of a run are one page of a hundred, which no input raises: the answer
// says how many there are, and offers no limit that does not exist.
func TestARunWithMoreJobsThanOnePageSaysHowMany(t *testing.T) {
	srv := pagedGitHub(t, false, map[string]string{
		"/repos/o/r/actions/runs/3/jobs": `{"total_count":141,"jobs":[{"id":4,"name":"lint"},{"id":5,"name":"test"}]}`,
	})
	jobs := listOfCut(t, "github.run.show", srv, map[string]any{"repo": "o/r", "id": 3})
	if jobs.Total != 141 || jobs.More {
		t.Errorf("total %d, more %v; want 141 and no more", jobs.Total, jobs.More)
	}
	if len(jobs.Warnings) != 1 || strings.Contains(jobs.Warnings[0].Hint, "limit") {
		t.Errorf("warnings = %+v, want one that names no limit input", jobs.Warnings)
	}
}

// At the most a call lists, raising the limit brings nothing, and the hint does
// not send anybody to do it.
func TestAtTheMostACallListsNoHintSaysRaiseIt(t *testing.T) {
	var rows []string
	for n := range mostListed {
		rows = append(rows, `{"tag_name":"v`+strconv.Itoa(n)+`"}`)
	}
	srv := pagedGitHub(t, true, map[string]string{"/repos/o/r/releases": "[" + strings.Join(rows, ",") + "]"})
	cut := listOfCut(t, "github.release.list", srv, map[string]any{"repo": "o/r", "limit": mostListed})
	if !cut.More {
		t.Error("a list that goes on past a hundred does not say so")
	}
	if len(cut.Warnings) != 1 || strings.Contains(cut.Warnings[0].Hint, "raise") {
		t.Errorf("warnings = %+v, want no advice to raise the limit", cut.Warnings)
	}
}

// GitHub's list does not say which release is the latest, and it is not always
// the first there: a pre-release or a patch to an older line stands above it.
// Where nothing says which it is, the list is what it was, with no error: the
// mark is all that is lost.
func TestTheReleaseGitHubCallsLatestIsMarked(t *testing.T) {
	releases := `[{"id":3,"tag_name":"v3-rc","prerelease":true},{"id":2,"tag_name":"v1.9.1"},` +
		`{"id":1,"tag_name":"v2"},{"tag_name":"v0"}]`
	unmarked := []string{"pre-release", "release", "release", "release"}
	for name, tc := range map[string]struct {
		status int
		latest string
		want   []string
	}{
		"below the first row":     {http.StatusOK, `{"id":1,"tag_name":"v2"}`, []string{"pre-release", "release", "latest", "release"}},
		"not among the rows":      {http.StatusOK, `{"id":9,"tag_name":"v9"}`, unmarked},
		"no full release":         {http.StatusNotFound, `{"message":"Not Found"}`, unmarked},
		"a failure":               {http.StatusInternalServerError, `{"message":"no"}`, unmarked},
		"an answer cut in halves": {http.StatusOK, `{"id":1,`, unmarked},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/repos/o/r/releases/latest" {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.latest))
				return
			}
			_, _ = w.Write([]byte(releases))
		}))
		t.Cleanup(srv.Close)
		tbl := listOfCut(t, "github.release.list", srv, map[string]any{"repo": "o/r"})
		var kinds []string
		for _, row := range tbl.Rows {
			kinds = append(kinds, row[2])
		}
		if !slices.Equal(kinds, tc.want) || len(tbl.Warnings) != 0 {
			t.Errorf("%s: kinds %q, warnings %v; want %q and none", name, kinds, tbl.Warnings, tc.want)
		}
	}
}

// With no release there is none to mark, and the request is one of the hour's
// sixty without a token.
func TestAnEmptyReleaseListAsksForNoLatest(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	listOfCut(t, "github.release.list", srv, map[string]any{"repo": "o/r"})
	if want := []string{"/repos/o/r/releases"}; !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
}

// The comments on an issue's page are its latest five: the table counts all of
// them, or an agent reads five as the whole thread.
func TestTheLatestCommentsAreCountedAsAllThereAre(t *testing.T) {
	srv := pagedGitHub(t, false, map[string]string{
		"/repos/o/r/issues/7":          `{"number":7,"title":"t","state":"open","comments":3,"user":{"login":"ann"}}`,
		"/repos/o/r/issues/7/comments": `[{"user":{"login":"a"},"body":"one"},{"user":{"login":"b"},"body":"two"}]`,
	})
	v, err := run(t, "github.issue.show", map[string]any{"url": srv.URL, "token": fakeToken, "repo": "o/r", "number": 7})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.(view.Sections).Items {
		if s.ID != "comments" {
			continue
		}
		tbl := s.View.(view.Table)
		if len(tbl.Rows) != 2 || tbl.Total != 3 {
			t.Errorf("%d rows of %d, want 2 of the 3 the issue counts", len(tbl.Rows), tbl.Total)
		}
		return
	}
	t.Error("the page has no comments section")
}
