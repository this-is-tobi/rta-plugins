package main

import (
	"maps"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// hints is what a table tells a screen of its columns: the one a row is read
// by, the ones a program keys the row on, the ones a line too short gives up,
// first to go first, and the ones whose values are never cut.
type hints struct{ title, ids, spare, whole string }

func hintsOf(t view.Table) hints {
	h := hints{title: t.Columns[t.TitleColumn()].Name}
	var ids, spare, whole []string
	for _, c := range t.Columns {
		if c.Role == view.RoleID {
			ids = append(ids, c.Name)
		}
		if c.Whole {
			whole = append(whole, c.Name)
		}
	}
	for _, i := range t.DropOrder() {
		spare = append(spare, t.Columns[i].Name)
	}
	h.ids, h.spare, h.whole = strings.Join(ids, ", "), strings.Join(spare, ", "), strings.Join(whole, ", ")
	return h
}

// An issue is read by its title and opened by its number, so a line too short
// for the list keeps those two and where the issue stands, and gives up first
// the repository, which every row of a listing repeats. What says that
// something failed is never given up, nor a job's id, which is the next thing
// typed: a run's page is read to find the log to fetch. The branch goes last of
// a run's columns, after the id, since most runs are of one workflow and the
// branch says whose each is; read for one branch, it says nothing.
func TestEveryListSaysWhichColumnNamesARow(t *testing.T) {
	srv := fakeGitHub(t, map[string]string{
		"/orgs/o/repos":                  `[{"full_name":"o/r"}]`,
		"/search/issues":                 `{"total_count":1,"items":[{"number":1,"title":"t","state":"open"}]}`,
		"/repos/o/r/pulls":               `[{"number":2,"title":"t","state":"open"}]`,
		"/repos/o/r/actions/runs":        `{"total_count":1,"workflow_runs":[{"id":3,"name":"ci"}]}`,
		"/repos/o/r/actions/runs/3/jobs": `{"total_count":1,"jobs":[{"id":4,"name":"lint"}]}`,
		"/repos/o/r/releases":            `[{"tag_name":"v1","name":"one"}]`,
		"/repos/o/r/issues/1":            `{"number":1,"title":"t","state":"open","comments":1}`,
		"/repos/o/r/issues/1/comments":   `[{"user":{"login":"ann"},"body":"fixed, but only for the CLI"}]`,
	})
	for _, tc := range []struct {
		id     string
		inputs map[string]any
		want   hints
	}{
		{"github.repo.list", map[string]any{"owner": "o"},
			hints{title: "Repository", spare: "Language, Default branch, Open issues + PRs, Visibility"}},
		{"github.issue.list", map[string]any{"repo": "o/r"},
			hints{title: "Title", ids: "#", spare: "Repo, Labels, Comments, Author, Updated"}},
		{"github.pr.list", map[string]any{"repo": "o/r"},
			hints{title: "Title", ids: "#", spare: "Repo, Head, Base, Author, Draft, Updated"}},
		{"github.run.list", map[string]any{"repo": "o/r"},
			hints{title: "Workflow", ids: "ID", spare: "Repo, Event, Started, ID, Branch"}},
		{"github.run.list", map[string]any{"repo": "o/r", "branch": "main"},
			hints{title: "Workflow", ids: "ID", spare: "Repo, Branch, Event, Started, ID"}},
		{"github.run.show", map[string]any{"repo": "o/r", "id": 3}, hints{title: "Job", spare: "Repo, Duration"}},
		{"github.release.list", map[string]any{"repo": "o/r"}, hints{title: "Tag", spare: "Repo, Author"}},
		{"github.issue.show", map[string]any{"repo": "o/r", "number": 1}, hints{title: "Author", whole: "Comment"}},
	} {
		in := map[string]any{"url": srv.URL, "token": fakeToken}
		maps.Copy(in, tc.inputs)
		v, err := run(t, tc.id, in)
		if err != nil {
			t.Errorf("%s: %v", tc.id, err)
			continue
		}
		if page, ok := v.(view.Sections); ok {
			v = listOf(t, page, "comments")
		}
		if got := hintsOf(v.(view.Table)); got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.id, got, tc.want)
		}
	}
}

// The lists about you cross repositories, so which row it is takes both the
// repository and the number, and neither is ever given up; the ones of one
// repository give it up first.
func TestTheListsOfThePageSayWhichColumnNamesARow(t *testing.T) {
	page := newMorningGitHub(t).page(nil)
	for id, want := range map[string]hints{
		"review":    {title: "Title", spare: "Updated, Author, Draft, Opened"},
		"yours":     {title: "Title", spare: "Updated"},
		"assigned":  {title: "Title", spare: "Labels, Updated"},
		"incidents": {title: "Title", ids: "#", spare: "Repo, Comments, Author, Opened"},
		"pulls":     {title: "Title", ids: "#", spare: "Repo, Author, Draft, Updated"},
		"issues":    {title: "Title", ids: "#", spare: "Repo, Labels, Updated"},
		"branch":    {title: "Workflow", ids: "ID", spare: "Repo, Started, By, Commit"},
	} {
		if got := hintsOf(listOf(t, page, id)); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", id, got, want)
		}
	}
}
