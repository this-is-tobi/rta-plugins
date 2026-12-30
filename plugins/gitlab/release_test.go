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

// releases is a GitLab that answers by the path as it was sent, and keeps what it
// was asked.
type releases struct {
	*httptest.Server
	asked []string
}

func releaseGitLab(t *testing.T, routes map[string]string) *releases {
	t.Helper()
	g := &releases{}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.asked = append(g.asked, r.URL.RequestURI())
		body, ok := routes[r.URL.EscapedPath()]
		switch {
		case !ok:
			w.WriteHeader(http.StatusNotFound)
			body = `{"message":"404 Not Found"}`
		case body == "":
			w.WriteHeader(http.StatusTooManyRequests)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *releases) show(t *testing.T, at, tag, token string) (view.Sections, *view.Error) {
	t.Helper()
	in := map[string]any{"url": g.URL + at, "project": "g/sub/p", "tag": tag}
	if token != "" {
		in["token"] = token
	}
	v, verr := reach(t, "gitlab.release.show", plugin.Inputs{Caller: in})
	if verr != nil {
		return view.Sections{}, verr
	}
	return v.(view.Sections), nil
}

// page is the one page g answers for tag, which has to be one.
func (g *releases) page(t *testing.T, tag string) (view.KeyValue, view.Table, view.Text) {
	t.Helper()
	v, verr := g.show(t, "", tag, fakeToken)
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
	releasesPath      = "/projects/g%2Fsub%2Fp/releases"
	releasedCommitSHA = "cd3f2ad064fbeca17d330e321fef0591eaa0fea5"
	releaseV2         = `{"tag_name":"v2","name":"Two","author":{"username":"ann"},"released_at":"2026-05-01T10:00:00Z",` +
		`"commit":{"id":"` + releasedCommitSHA + `","short_id":"cd3f2ad0"},"description":"## Fixed\n- the probe",` +
		`"milestones":[{"title":"2.0"},{"title":"spring"}],"_links":{"self":"https://gitlab.com/g/sub/p/-/releases/v2"},` +
		`"evidences":[{"sha":"aa11","collected_at":"2026-05-01T10:00:05Z"},{"sha":"bb22","collected_at":"2026-05-02T10:00:05Z"}],` +
		`"assets":{"count":3,"sources":[{"format":"zip","url":"https://gitlab.com/g/sub/p/-/archive/v2/p-v2.zip"}],` +
		`"links":[{"name":"p_linux.tgz","url":"https://ann:hunter2@files.example/p_linux.tgz?sig=abc#x","link_type":"package"},` +
		`{"name":"runbook","url":"https://files.example/run","link_type":"runbook"}]}}`
)

// GitLab lists a release dated ahead first, and it is not the latest until its day.
func TestReleaseShowWithNoTagIsTheNewestThatIsOutInOneRequest(t *testing.T) {
	g := releaseGitLab(t, map[string]string{releasesPath: `[{"tag_name":"v3","upcoming_release":true},` + releaseV2 + `,{"tag_name":"v1"}]`})
	card, files, notes := g.page(t, "")
	want := strings.Join([]string{"tag: v2", "title: Two", "kind: latest", "author: ann", "released: 2026-05-01T10:00:00Z",
		"commit: " + releasedCommitSHA, "milestones: 2.0, spring", "evidence: bb22, collected 2026-05-02T10:00:05Z, the last of 2",
		"files: 2 links, 1 source archive", "url: https://gitlab.com/g/sub/p/-/releases/v2"}, "\n")
	if got := said(card); got != want {
		t.Errorf("the card is\n%s\nwant\n%s", got, want)
	}
	for column, want := range map[string][]string{
		"Name":    {"p_linux.tgz", "runbook", "source (zip)"},
		"Kind":    {"package", "runbook", "source"},
		"Address": {"https://files.example/p_linux.tgz", "https://files.example/run", "https://gitlab.com/g/sub/p/-/archive/v2/p-v2.zip"},
	} {
		if got := cells(t, files, column); !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
	// An address that lost something to be shown is not one to paste, and says so.
	if files.Total != 3 || len(files.Warnings) != 1 || files.Warnings[0].Code != "gitlab.release.address" || !files.Warnings[0].Advisory ||
		!strings.HasPrefix(files.Warnings[0].Message, "1 address ") {
		t.Errorf("total %d, warnings %+v", files.Total, files.Warnings)
	}
	if notes.Body != "## Fixed\n- the probe" || !notes.Markdown {
		t.Errorf("notes = %+v", notes)
	}
	if want := []string{releasesPath + "?per_page=30"}; !slices.Equal(g.asked, want) {
		t.Errorf("asked %v, want %v", g.asked, want)
	}
}

func TestAReleaseReadByItsTagSaysWhatItsAnswerHolds(t *testing.T) {
	for name, tc := range map[string]struct{ body, kind string }{
		"a release":   {`{"tag_name":"v2"}`, "release"},
		"an upcoming": {`{"tag_name":"v2","upcoming_release":true}`, "upcoming"},
	} {
		g := releaseGitLab(t, map[string]string{releasesPath + "/v2": tc.body})
		card, files, notes := g.page(t, " v2\n")
		if got := lineOf(t, card, "kind").Value; got != tc.kind {
			t.Errorf("%s is said to be %q", name, got)
		}
		if got := lineOf(t, card, "commit").Value; !strings.HasPrefix(got, "not said") {
			t.Errorf("%s: an answer without its commit says %q", name, got)
		}
		if text := said(card); strings.Contains(text, "milestones") || strings.Contains(text, "evidence") || !strings.Contains(text, "files: none") {
			t.Errorf("%s: the card says what the answer did not:\n%s", name, text)
		}
		if len(files.Rows) != 0 || files.Empty != "no files" || len(files.Warnings) != 0 || notes.Body != "" || notes.Empty != "no notes" {
			t.Errorf("%s: files %+v, notes %+v", name, files, notes)
		}
		if len(g.asked) != 1 {
			t.Errorf("%s: asked %v", name, g.asked)
		}
	}
}

// A tag is one segment of the path whatever it holds, on an instance served under a
// path of its own too, and one that is a step out of its place is never sent.
func TestATagIsOneSegmentOfThePath(t *testing.T) {
	for tag, segment := range map[string]string{
		"plugins/github/v1.2.0": "plugins%2Fgithub%2Fv1.2.0",
		"50%":                   "50%25",
		"%2e%2e":                "%252e%252e",
		"a#b":                   "a%23b",
		"a?per_page=100":        "a%3Fper_page=100",
		"v1..2":                 "v1..2",
		"permalink/latest":      "permalink%2Flatest",
	} {
		for _, at := range []string{"/api/v4", "/dev/git/api/v4"} {
			want := at + releasesPath + "/" + segment
			g := releaseGitLab(t, map[string]string{want: `{"tag_name":` + quoted(tag) + `}`})
			if _, verr := g.show(t, at, tag, fakeToken); verr != nil {
				t.Errorf("%q: %s after %v", tag, told(verr), g.asked)
			}
			if !slices.Equal(g.asked, []string{want}) {
				t.Errorf("%q: asked %v, want %s", tag, g.asked, want)
			}
		}
	}
	g := releaseGitLab(t, nil)
	for _, tag := range []string{"..", ".", "../v1", "a/../../b", "a/./b", "a//b", "/a", "a/"} {
		if _, verr := g.show(t, "", tag, fakeToken); code(verr) != "gitlab.tag.invalid" || verr.Input != "tag" {
			t.Errorf("%q: %s, want gitlab.tag.invalid on tag", tag, told(verr))
		}
	}
	if len(g.asked) != 0 {
		t.Errorf("a tag that is a step was sent: %v", g.asked)
	}
}

func TestATagWithoutAReleaseIsRefusedByItsOwnCode(t *testing.T) {
	for name, tc := range map[string]struct {
		routes     map[string]string
		tag, token string
		code, hint string
	}{
		"by its tag":           {nil, "v9", fakeToken, "gitlab.release.notfound", "a tag can have no release"},
		"by its tag, no token": {nil, "v9", "", "gitlab.release.notfound", "a private project answers 404"},
		"none at all":          {map[string]string{releasesPath: `[]`}, "", fakeToken, "gitlab.release.notfound", "of the last 30"},
		"none out yet":         {map[string]string{releasesPath: `[{"tag_name":"v3","upcoming_release":true}]`}, "", fakeToken, "gitlab.release.notfound", "upcoming"},
		"a hidden project":     {nil, "", fakeToken, "gitlab.notfound", ""},
		"over the rate limit":  {map[string]string{releasesPath + "/v9": ""}, "v9", "", "gitlab.rate.limited", ""},
	} {
		g := releaseGitLab(t, tc.routes)
		_, verr := g.show(t, "", tc.tag, tc.token)
		if code(verr) != tc.code || !strings.Contains(verr.Hint, tc.hint) || len(g.asked) != 1 {
			t.Errorf("%s: %s after %v, want %s in one request", name, told(verr), g.asked, tc.code)
			continue
		}
		// The box to change is the tag, where one was given.
		if tc.code == "gitlab.release.notfound" && (verr.Input == "tag") != (tc.tag != "") {
			t.Errorf("%s: the refusal is about %q", name, verr.Input)
		}
		if tc.code == "gitlab.release.notfound" && !strings.Contains(verr.Hint, "rta gitlab release list --project g/sub/p") {
			t.Errorf("%s: the hint does not name the list: %q", name, verr.Hint)
		}
	}
}

func TestAReleaseOfHundredsOfFilesShowsTheFirstAndCountsThemAll(t *testing.T) {
	links := make([]string, 300)
	for i := range links {
		links[i] = fmt.Sprintf(`{"name":"f%d","url":"https://files.example/f?n=%d","link_type":"other"}`, i, i)
	}
	g := releaseGitLab(t, map[string]string{releasesPath + "/v2": `{"tag_name":"v2","assets":{"links":[` + strings.Join(links, ",") +
		`],"sources":[{"format":"zip","url":"https://gitlab.com/p.zip"}]}}`})
	card, files, _ := g.page(t, "v2")
	if len(files.Rows) != filesShown || files.Total != 301 || files.More {
		t.Errorf("%d rows of %d, more %v", len(files.Rows), files.Total, files.More)
	}
	if len(files.Warnings) != 2 || files.Warnings[0].Message != "50 addresses are shown without the credential or the query they hold" ||
		files.Warnings[1].Code != "gitlab.list.partial" || files.Warnings[1].Message != "the first 50 of 301 files" {
		t.Errorf("warnings = %+v", files.Warnings)
	}
	if got := lineOf(t, card, "files").Value; got != "300 links, 1 source archive" {
		t.Errorf("the card counts %q", got)
	}
}

// Whoever made the release wrote the address, and an address is a place a credential
// gets put.
func TestAnAddressIsShownWithoutWhatItCarries(t *testing.T) {
	for raw, want := range map[string]string{
		"https://files.example/a/b.tgz":               "https://files.example/a/b.tgz",
		"https://files.example:8443/@scope/b.tgz":     "https://files.example:8443/@scope/b.tgz",
		"https://ann:hunter2@files.example/b":         "https://files.example/b",
		"https://ann:hun@ter2@files.example/b":        "https://files.example/b",
		"https:/ann:hunter2@files.example/b":          "https:/files.example/b",
		`https:\\ann:hunter2@files.example\b`:         `files.example\b`,
		"ftp://ann@files.example/b":                   "ftp://files.example/b",
		"ann:hunter2@files.example/b":                 "files.example/b",
		"https://files.example/b?private_token=abc":   "https://files.example/b",
		"https://files.example/b#access_token=abc":    "https://files.example/b",
		"https://files.example/b?to=https://a:b@c/":   "https://files.example/b",
		" https://ann:hunter2@files.example/b?x=1 \n": "https://files.example/b",
		"https://ann:%zz^{@files.example/b":           "https://files.example/b",
		"tok3n:@files.example/b":                      "files.example/b",
		"":                                            "",
		// What a name carries behind its own @, and a tag that holds one.
		"https://files.example/npm/pack@1.2.3/a.js":                    "https://files.example/npm/pack@1.2.3/a.js",
		"https://gitlab.internal:8443/g/p/-/archive/p@1.2/p@1.2.zip":   "https://gitlab.internal:8443/g/p/-/archive/p@1.2/p@1.2.zip",
		"https://gitlab.internal:8443/@scope/p@1.2.tgz?job_token=a@b":  "https://gitlab.internal:8443/@scope/p@1.2.tgz",
		"https://ann:hunter2@files.example/@scope/b.tgz":               "https://files.example/@scope/b.tgz",
		"https://gitlab.internal:84432/s3cret@files.example/b":         "https://<hidden>",
		"https://gitlab.internal.example:8443/npm/pack@1.2.3/pack.tgz": "https://<hidden>",
		// A password that holds what ends a host.
		"https://bot:1234/s3cret@files.example/a.tgz": "https://<hidden>",
		"https://bot:s3/cret@files.example/a":         "https://<hidden>",
		"https://bot:12#s3cret@files.example/a":       "https://<hidden>",
		"https://bot:12?s3cret@files.example/a":       "https://<hidden>",
		"https://bot:12/@s3cret@files.example/a":      "https://<hidden>",
		"https://ann.b:12/s3cret@files.example/a":     "https://<hidden>",
		"https://s3/cret@files.example/a":             "https://<hidden>",
		"https://ann:p@s.s/cret@files.example/a":      "https://<hidden>",
		"bot:1234/s3cret\n@files.example/a":           "<hidden>",
	} {
		if got := plainAddress(raw, "https://gitlab.internal:8443"); got != want {
			t.Errorf("%q is shown as %q, want %q", raw, got, want)
		}
	}
}

// The archives of a tag that holds an `@` stand under the instance's own address, whose
// port is no password, and a link beside them that may hold one says so.
func TestAnAddressThatMayHoldACredentialIsHiddenWhole(t *testing.T) {
	answers := map[string]string{}
	g := releaseGitLab(t, answers)
	archive := g.URL + "/g/sub/p/-/archive/p@1.2/p-p@1.2.zip"
	answers[releasesPath+"/v2"] = `{"tag_name":"v2","assets":{"sources":[{"format":"zip","url":"` + archive + `"}],` +
		`"links":[{"name":"tool","url":"https://bot:1234/hunter2@files.example/tool"}]}}`
	_, files, _ := g.page(t, "v2")
	if got, want := cells(t, files, "Address"), []string{"https://<hidden>", archive}; !slices.Equal(got, want) {
		t.Errorf("the addresses are %q, want %q", got, want)
	}
	if len(files.Warnings) != 1 || files.Warnings[0].Code != "gitlab.release.address" || !strings.HasPrefix(files.Warnings[0].Message, "1 address ") {
		t.Errorf("warnings = %+v", files.Warnings)
	}
}

// Notes are bounded as an issue's description is, by characters and not by lines: a
// changelog on one line is as long as any other. They are handed over as they were
// written, since what a terminal may not be sent is the host's to take out of every view.
func TestNotesAreCutAsADescriptionIs(t *testing.T) {
	body := "\x1b[31mred\x07\r\n```\n" + strings.Repeat("x", 9000)
	g := releaseGitLab(t, map[string]string{releasesPath + "/v2": `{"tag_name":"v2","description":` + quoted(body) + `}`})
	_, _, notes := g.page(t, "v2")
	kept, line, ok := strings.Cut(notes.Body, "\n```\n\n*cut at ")
	if !ok || !strings.HasPrefix(body, kept) || utf8.RuneCountInString(kept) != descriptionCut {
		t.Fatalf("%d characters kept, their block closed: %v", utf8.RuneCountInString(kept), ok)
	}
	if want := fmt.Sprintf("4000 of %d characters; the release's page has the rest*", len(body)); line != want {
		t.Errorf("the cut says %q, want %q", line, want)
	}
}

func TestTheListCopiesATag(t *testing.T) {
	if got := declared(t, "gitlab.release.list").Copy; got != "Tag" {
		t.Errorf("c copies %q", got)
	}
}

func TestATagIsCompletedFromTheLastReleases(t *testing.T) {
	g := releaseGitLab(t, map[string]string{releasesPath: `[{"tag_name":"v3","upcoming_release":true},{"tag_name":"v2"}]`})
	complete := func(project string) []string {
		for _, f := range declared(t, "gitlab.release.show").Inputs {
			if f.Name == "tag" {
				if !f.Live || !f.Positional || f.Required {
					t.Errorf("tag = %+v", f)
				}
				return f.Suggest(context.Background(), request(t, "gitlab.release.show",
					plugin.Inputs{Caller: map[string]any{"url": g.URL, "token": fakeToken, "project": project}}))
			}
		}
		t.Fatal("no tag input")
		return nil
	}
	if got := complete("g/sub/p"); !slices.Equal(got, []string{"v3", "v2"}) || len(g.asked) != 1 {
		t.Errorf("completed with %v after %v", got, g.asked)
	}
	// A completion that cannot answer says nothing.
	for _, project := range []string{"g/none", "not-a-path", ""} {
		if got := complete(project); got != nil {
			t.Errorf("%q completed with %v", project, got)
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
