package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// releases is a GitHub that answers by the path as it was sent, and keeps what
// it was asked.
type releases struct {
	*httptest.Server
	asked []string
}

// answer is a status and a body, or a budget that is spent.
type answer struct {
	status int
	body   string
}

var spentBudget = answer{http.StatusForbidden, ""}

func releaseGitHub(t *testing.T, routes map[string]answer) *releases {
	t.Helper()
	g := &releases{}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.asked = append(g.asked, r.URL.RequestURI())
		a, ok := routes[r.URL.EscapedPath()]
		if !ok {
			a = answer{http.StatusNotFound, `{"message":"Not Found"}`}
		}
		if a == spentBudget {
			w.Header().Set("X-RateLimit-Remaining", "0")
			a.body = `{"message":"API rate limit exceeded"}`
		}
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *releases) show(t *testing.T, tag, token string) (view.Sections, *view.Error) {
	t.Helper()
	in := map[string]any{"url": g.URL, "repo": "o/r", "tag": tag}
	if token != "" {
		in["token"] = token
	}
	v, verr := reach(t, "github.release.show", plugin.Inputs{Caller: in})
	if verr != nil {
		return view.Sections{}, verr
	}
	return v.(view.Sections), nil
}

// page is the one page g answers for tag, which has to be one.
func (g *releases) page(t *testing.T, tag string) (view.KeyValue, view.Table, view.Text) {
	t.Helper()
	v, verr := g.show(t, tag, fakeToken)
	if verr != nil {
		t.Fatal(told(verr))
	}
	if len(v.Items) != 3 || v.Items[0].ID != "release" || v.Items[1].ID != "files" || v.Items[2].ID != "notes" {
		t.Fatalf("sections = %+v", v.Items)
	}
	return v.Items[0].View.(view.KeyValue), v.Items[1].View.(view.Table), v.Items[2].View.(view.Text)
}

func said(kv view.KeyValue) string {
	lines := make([]string, 0, len(kv.Pairs))
	for _, p := range kv.Pairs {
		lines = append(lines, p.Key+": "+p.Value)
	}
	return strings.Join(lines, "\n")
}

const (
	releasedCommitSHA = "cd3f2ad064fbeca17d330e321fef0591eaa0fea5"
	releaseV2         = `{"id":2,"tag_name":"v2","name":"Two","author":{"login":"ann"},"published_at":"2026-05-01T10:00:00Z",` +
		`"html_url":"https://github.com/o/r/releases/tag/v2","target_commitish":"main","immutable":true,"body":"## Fixed\n- the probe",` +
		`"assets":[{"name":"r_linux.tgz","size":2048,"download_count":40,"created_at":"2026-05-01T09:00:00Z","digest":"sha256:ab12"},` +
		`{"name":"checksums.txt","size":100,"download_count":2,"created_at":"2026-05-01T09:01:00Z","digest":null}]}`
)

func TestReleaseShowWithNoTagIsTheLatestInTwoRequests(t *testing.T) {
	g := releaseGitHub(t, map[string]answer{
		"/repos/o/r/releases/latest":   {200, releaseV2},
		"/repos/o/r/commits/tags%2Fv2": {200, `{"sha":"` + releasedCommitSHA + `","files":[{"filename":"x"}]}`},
	})
	card, files, notes := g.page(t, "")
	want := strings.Join([]string{"tag: v2", "title: Two", "kind: latest", "author: ann", "published: 2026-05-01T10:00:00Z",
		"commit: " + releasedCommitSHA, "immutable: yes, and GitHub attests to its tag, its commit and its files",
		"files: 2, 2.1 KiB in all", "downloads: 42", "url: https://github.com/o/r/releases/tag/v2"}, "\n")
	if got := said(card); got != want {
		t.Errorf("the card is\n%s\nwant\n%s", got, want)
	}
	if got := cells(t, files, "Name"); !slices.Equal(got, []string{"r_linux.tgz", "checksums.txt"}) || files.Total != 2 || files.More {
		t.Errorf("files = %v, total %d, more %v", got, files.Total, files.More)
	}
	for column, want := range map[string]string{"Size": "2.0 KiB", "Downloads": "40", "Digest": "sha256:ab12"} {
		if got := cells(t, files, column)[0]; got != want {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
	if at := slices.IndexFunc(files.Columns, func(c view.Column) bool { return c.Name == "Uploaded" }); at < 0 ||
		files.Values[0][at] != "2026-05-01T09:00:00Z" {
		t.Errorf("when the first file was uploaded is not said: %v %v", files.Columns, files.Values)
	}
	if notes.Body != "## Fixed\n- the probe" || !notes.Markdown {
		t.Errorf("notes = %+v", notes)
	}
	if want := []string{"/repos/o/r/releases/latest", "/repos/o/r/commits/tags%2Fv2?per_page=1"}; !slices.Equal(g.asked, want) {
		t.Errorf("asked %v, want %v", g.asked, want)
	}
}

// The mark is GitHub's answer to one question, whether this is the latest, and a
// release read by its tag did not ask it.
func TestAReleaseReadByItsTagSaysTheKindItsAnswerHolds(t *testing.T) {
	for name, tc := range map[string]struct{ body, kind string }{
		"a release":     {`{"tag_name":"v2"}`, "release"},
		"a pre-release": {`{"tag_name":"v2","prerelease":true}`, "pre-release"},
	} {
		g := releaseGitHub(t, map[string]answer{
			"/repos/o/r/releases/tags/v2":  {200, tc.body},
			"/repos/o/r/commits/tags%2Fv2": {200, `{"sha":"` + releasedCommitSHA + `"}`},
		})
		card, files, notes := g.page(t, " v2\n")
		if got := lineOf(t, card, "kind").Value; got != tc.kind {
			t.Errorf("%s is said to be %q", name, got)
		}
		// Neither an old server's silence nor a release of no files is a figure.
		if text := said(card); strings.Contains(text, "immutable") || strings.Contains(text, "downloads") || !strings.Contains(text, "files: none") {
			t.Errorf("%s: the card says what the answer did not:\n%s", name, text)
		}
		if len(files.Rows) != 0 || files.Empty != "no files" || notes.Body != "" || notes.Empty != "no notes" {
			t.Errorf("%s: files %+v, notes %+v", name, files, notes)
		}
		if len(g.asked) != 2 {
			t.Errorf("%s: asked %v", name, g.asked)
		}
	}
}

// A tag is one segment of the path whatever it holds. The "/" of a repository that
// releases several components, and what an address gives a meaning to, reach the
// endpoint asked for and no other.
func TestATagIsOneSegmentOfThePath(t *testing.T) {
	for tag, segment := range map[string]string{
		"plugins/github/v1.2.0": "plugins%2Fgithub%2Fv1.2.0",
		"50%":                   "50%25",
		"%2e%2e":                "%252e%252e",
		"a#b":                   "a%23b",
		"a?per_page=100":        "a%3Fper_page=100",
		"v1..2":                 "v1..2",
		"latest":                "latest",
	} {
		g := releaseGitHub(t, map[string]answer{
			"/repos/o/r/releases/tags/" + segment:  {200, `{"tag_name":` + quoted(tag) + `}`},
			"/repos/o/r/commits/tags%2F" + segment: {200, `{"sha":"` + releasedCommitSHA + `"}`},
		})
		card, _, _ := g.page(t, tag)
		if got := lineOf(t, card, "commit").Value; got != releasedCommitSHA {
			t.Errorf("%q: the commit is %q, asked %v", tag, got, g.asked)
		}
		if want := []string{"/repos/o/r/releases/tags/" + segment, "/repos/o/r/commits/tags%2F" + segment + "?per_page=1"}; !slices.Equal(g.asked, want) {
			t.Errorf("%q: asked %v, want %v", tag, g.asked, want)
		}
	}
}

// Encoding leaves a dot segment as it is, and an address reads one as a step out of
// the place it is put in, so no request is made with it: not for a tag somebody typed,
// nor for one the answer names.
func TestATagThatIsAStepIsNeverSent(t *testing.T) {
	g := releaseGitHub(t, map[string]answer{"/repos/o/r/releases/latest": {200, `{"tag_name":"../../../user"}`}})
	for _, tag := range []string{"..", ".", "../latest", "a/../../b", "a/./b", "a//b", "/a", "a/"} {
		if _, verr := g.show(t, tag, fakeToken); code(verr) != "github.tag.invalid" || verr.Input != "tag" {
			t.Errorf("%q: %s, want github.tag.invalid on tag", tag, told(verr))
		}
	}
	if len(g.asked) != 0 {
		t.Fatalf("a tag that is a step was sent: %v", g.asked)
	}
	card, _, _ := g.page(t, "")
	if got := lineOf(t, card, "commit").Value; !strings.HasPrefix(got, view.CouldNotRead("")) || len(g.asked) != 1 {
		t.Errorf("the answer's tag was asked for: commit %q, %v", got, g.asked)
	}
}

// GitHub answers a draft's tag as it does one nothing was released under, and holds the
// draft in its list alone, for who may push. So it is looked for there, and only with a token.
func TestADraftIsFoundInTheListAndItsTagIsNotRead(t *testing.T) {
	g := releaseGitHub(t, map[string]answer{"/repos/o/r/releases": {200,
		`[{"tag_name":"v3","draft":true,"name":"Three","target_commitish":"main","author":{"login":"ann"},"body":"soon"},` + releaseV2 + `]`}})
	card, _, notes := g.page(t, "v3")
	for key, want := range map[string]string{"kind": "draft", "published": "not yet",
		"commit": "none yet: publishing it tags main, unless the tag is there already"} {
		if got := lineOf(t, card, key).Value; got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if notes.Body != "soon" {
		t.Errorf("notes = %q", notes.Body)
	}
	if want := []string{"/repos/o/r/releases/tags/v3", "/repos/o/r/releases?per_page=100"}; !slices.Equal(g.asked, want) {
		t.Errorf("asked %v, want %v", g.asked, want)
	}
}

func TestATagWithoutAReleaseIsRefusedByItsOwnCode(t *testing.T) {
	list := map[string]answer{"/repos/o/r/releases": {200, "[" + releaseV2 + "]"}}
	for name, tc := range map[string]struct {
		routes      map[string]answer
		tag, token  string
		code        string
		asked       int
		hint, never string
	}{
		// The list was read, so the repository is there and can be read.
		"by its tag":            {list, "v9", fakeToken, "github.release.notfound", 2, "a tag can have no release", "private"},
		"by its tag, no token":  {list, "v9", "", "github.release.notfound", 1, "a private repository answers 404", ""},
		"no latest":             {list, "", fakeToken, "github.release.notfound", 1, "neither a draft nor a pre-release is the latest", ""},
		"a hidden repository":   {nil, "v9", fakeToken, "github.notfound", 2, "", ""},
		"the budget":            {map[string]answer{"/repos/o/r/releases/tags/v9": spentBudget}, "v9", "", "github.rate.limited", 1, "", ""},
		"the budget, then":      {map[string]answer{"/repos/o/r/releases": spentBudget}, "v9", fakeToken, "github.rate.limited", 2, "", ""},
		"refused to this token": {map[string]answer{"/repos/o/r/releases/tags/v9": {403, `{"message":"no"}`}}, "v9", fakeToken, "github.denied", 1, "", ""},
	} {
		g := releaseGitHub(t, tc.routes)
		_, verr := g.show(t, tc.tag, tc.token)
		if code(verr) != tc.code || len(g.asked) != tc.asked {
			t.Errorf("%s: %s after %v, want %s after %d requests", name, told(verr), g.asked, tc.code, tc.asked)
			continue
		}
		if !strings.Contains(verr.Hint, tc.hint) || tc.never != "" && strings.Contains(verr.Hint, tc.never) {
			t.Errorf("%s: the hint is %q", name, verr.Hint)
		}
		// The box to change is the tag, where one was given.
		if tc.code == "github.release.notfound" && (verr.Input == "tag") != (tc.tag != "") {
			t.Errorf("%s: the refusal is about %q", name, verr.Input)
		}
		if tc.code == "github.release.notfound" && !strings.Contains(verr.Hint, "rta github release list --repo o/r") {
			t.Errorf("%s: the hint does not name the list: %q", name, verr.Hint)
		}
	}
}

// The commit is a line of the page: what stopped its read is said there, and the rest
// of the release stands.
func TestACommitThatCouldNotBeReadLeavesThePageStanding(t *testing.T) {
	g := releaseGitHub(t, map[string]answer{"/repos/o/r/releases/latest": {200, releaseV2}, "/repos/o/r/commits/tags%2Fv2": spentBudget})
	card, files, _ := g.page(t, "")
	if got, want := lineOf(t, card, "commit").Value, view.CouldNotRead("the token has spent this hour's request budget"); got != want {
		t.Errorf("commit = %q, want %q", got, want)
	}
	if len(files.Rows) != 2 {
		t.Errorf("%d files", len(files.Rows))
	}
}

func TestAReleaseOfHundredsOfFilesShowsTheFirstAndCountsThemAll(t *testing.T) {
	assets := make([]string, 300)
	for i := range assets {
		assets[i] = fmt.Sprintf(`{"name":"f%d","size":1024,"download_count":1}`, i)
	}
	g := releaseGitHub(t, map[string]answer{"/repos/o/r/releases/latest": {200, `{"tag_name":"v2","assets":[` + strings.Join(assets, ",") + `]}`}})
	card, files, _ := g.page(t, "")
	if len(files.Rows) != filesShown || files.Total != 300 || files.More {
		t.Errorf("%d rows of %d, more %v", len(files.Rows), files.Total, files.More)
	}
	if len(files.Warnings) != 1 || files.Warnings[0].Code != "github.list.partial" ||
		files.Warnings[0].Message != "the first 50 of 300 files" {
		t.Errorf("warnings = %+v", files.Warnings)
	}
	if text := said(card); !strings.Contains(text, "files: 300, 300.0 KiB in all") || !strings.Contains(text, "downloads: 300") {
		t.Errorf("the card counts the rows shown:\n%s", text)
	}
}

// Notes are bounded as an issue's description is, by characters and not by lines: a
// changelog on one line is as long as any other. They are handed over as they were
// written, since what a terminal may not be sent is the host's to take out of every view.
func TestNotesAreCutAsADescriptionIs(t *testing.T) {
	body := "\x1b[31mred\x07\r\n```\n" + strings.Repeat("x", 9000)
	g := releaseGitHub(t, map[string]answer{"/repos/o/r/releases/latest": {200, `{"tag_name":"v2","body":` + quoted(body) + `}`}})
	_, _, notes := g.page(t, "")
	kept, line, ok := strings.Cut(notes.Body, "\n```\n\n*cut at ")
	if !ok || !strings.HasPrefix(body, kept) || utf8.RuneCountInString(kept) != descriptionCut {
		t.Fatalf("%d characters kept, their block closed: %v", utf8.RuneCountInString(kept), ok)
	}
	if want := fmt.Sprintf("4000 of %d characters; the release's page has the rest*", len(body)); line != want {
		t.Errorf("the cut says %q, want %q", line, want)
	}
}

func TestTheListCopiesATag(t *testing.T) {
	if got := declared(t, "github.release.list").Copy; got != "Tag" {
		t.Errorf("c copies %q", got)
	}
}

func TestATagIsCompletedFromTheLastReleases(t *testing.T) {
	g := releaseGitHub(t, map[string]answer{"/repos/o/r/releases": {200, `[{"tag_name":"","draft":true},{"tag_name":"v2"},{"tag_name":"v1"}]`}})
	complete := func(repo string) []string {
		for _, f := range declared(t, "github.release.show").Inputs {
			if f.Name == "tag" {
				if !f.Live || !f.Positional || f.Required {
					t.Errorf("tag = %+v", f)
				}
				return f.Suggest(context.Background(), request(t, "github.release.show",
					plugin.Inputs{Caller: map[string]any{"url": g.URL, "token": fakeToken, "repo": repo}}))
			}
		}
		t.Fatal("no tag input")
		return nil
	}
	if got := complete("o/r"); !slices.Equal(got, []string{"v2", "v1"}) || len(g.asked) != 1 {
		t.Errorf("completed with %v after %v", got, g.asked)
	}
	// A completion that cannot answer says nothing.
	for _, repo := range []string{"o/none", "not-a-repo", ""} {
		if got := complete(repo); got != nil {
			t.Errorf("%q completed with %v", repo, got)
		}
	}
}

// quoted is s as a JSON string.
func quoted(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}
