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
// the project, which every row of a listing repeats. What says that something
// failed is never given up, nor a job's id, which is the next thing typed: a
// pipeline's page is read to find the log to fetch. The pipelines of one ref
// all say it, so read for one they are named by their id.
func TestEveryListSaysWhichColumnNamesARow(t *testing.T) {
	srv := fakeGitLab(t, map[string]string{
		"/projects":                                   `[{"path_with_namespace":"g/p"}]`,
		"/projects/g%2Fp/issues?state=opened":         `[{"iid":1,"title":"t","state":"opened"}]`,
		"/projects/g%2Fp/merge_requests?state=opened": `[{"iid":2,"title":"t","state":"opened"}]`,
		"/projects/g%2Fp/pipelines":                   `[{"id":3,"ref":"main","status":"success"}]`,
		"/projects/g%2Fp/pipelines/3/jobs":            `[{"id":4,"name":"lint","stage":"test"}]`,
		"/projects/g%2Fp/releases":                    `[{"tag_name":"v1","name":"one"}]`,
		"/projects/g%2Fp/issues/1":                    `{"iid":1,"title":"t","state":"opened","user_notes_count":1}`,
		"/projects/g%2Fp/issues/1/notes":              `[{"author":{"username":"ann"},"body":"fixed, but only for the runner"}]`,
	})
	for _, tc := range []struct {
		id     string
		inputs map[string]any
		want   hints
	}{
		{"gitlab.project.list", nil,
			hints{title: "Project", spare: "Default branch, Open issues, Visibility"}},
		{"gitlab.issue.list", map[string]any{"project": "g/p"},
			hints{title: "Title", ids: "#", spare: "Project, Labels, Comments, Author, Updated"}},
		{"gitlab.mr.list", map[string]any{"project": "g/p"},
			hints{title: "Title", ids: "!", spare: "Project, Source, Target, Author, Draft, Updated"}},
		{"gitlab.pipeline.list", map[string]any{"project": "g/p"},
			hints{title: "Ref", ids: "ID", spare: "Project, Source, Created"}},
		{"gitlab.pipeline.list", map[string]any{"project": "g/p", "ref": "main"},
			hints{title: "ID", spare: "Project, Ref, Source, Created"}},
		{"gitlab.pipeline.show", map[string]any{"project": "g/p", "id": 3},
			hints{title: "Job", spare: "Project, Duration, Stage"}},
		{"gitlab.release.list", map[string]any{"project": "g/p"}, hints{title: "Tag", spare: "Project, Author"}},
		{"gitlab.issue.show", map[string]any{"project": "g/p", "number": 1}, hints{title: "Author", whole: "Comment"}},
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

// The lists about you cross projects, so which row it is takes both the project
// and the number, and neither is ever given up; the ones of one project give it
// up first. A pipeline of the default branch has no name but its id.
func TestTheListsOfThePageSayWhichColumnNamesARow(t *testing.T) {
	page := newMorningGitLab(t).page(nil)
	for id, want := range map[string]hints{
		"review":    {title: "Title", spare: "Updated, Author, Draft, Opened"},
		"yours":     {title: "Title", spare: "Updated"},
		"assigned":  {title: "Title", spare: "Labels, Updated"},
		"incidents": {title: "Title", ids: "#", spare: "Project, Comments, Author, Opened"},
		"mrs":       {title: "Title", ids: "!", spare: "Project, Author, Draft, Updated"},
		"issues":    {title: "Title", ids: "#", spare: "Project, Labels, Updated"},
		"branch":    {title: "ID", spare: "Project, Started, Source, Commit"},
	} {
		if got := hintsOf(listOf(t, page, id)); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", id, got, want)
		}
	}
}
