package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

type stepRep struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

type jobRep struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	Steps       []stepRep `json:"steps"`
}

// --- one run's jobs --------------------------------------------------------

func runShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "github.run.show",
		Summary:  "One Actions run's jobs: how each ended, how long it took, and the step that failed",
		Keywords: []string{"steps", "ci", "failure"},
		Examples: []plugin.Example{{Title: "the jobs of a run", Inputs: map[string]any{"id": 1234567890}}},
		Description: "Each job of the run (its latest attempt), its outcome and duration, and for a job that failed " +
			"the step it failed at — the place to start reading. The job's id is what `github.log.get` takes.",
		Agent: "Jobs of one Actions run by `id` (from github.run.list): outcome, duration, failed step, job id for github.log.get.",
		Run:   runRunShow,
	},
		plugin.Field{Name: "id", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: "the run's id, from github.run.list"},
		repoField(),
	)
}

func runRunShow(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.repo()
		if verr != nil {
			return nil, verr
		}
		var answer struct {
			Total int      `json:"total_count"`
			Jobs  []jobRep `json:"jobs"`
		}
		q := url.Values{"per_page": {"100"}}
		if verr := s.get(ctx, path+"/actions/runs/"+strconv.Itoa(req.Int("id"))+"/jobs", q, &answer); verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Job"), {Name: "Result", Kind: view.KindStatus},
			{Name: "Duration", Kind: view.KindDuration}, col("Failed step"), col("Job ID")}}
		for _, j := range answer.Jobs {
			t.Add(view.Plain(j.Name), runCell(runRep{Status: j.Status, Conclusion: j.Conclusion}), duration(j.StartedAt, j.CompletedAt),
				view.Plain(failedStep(j.Steps)), view.Plain(strconv.FormatInt(j.ID, 10)))
		}
		if answer.Total > len(answer.Jobs) {
			t = partial(t, len(answer.Jobs), "job", req.Surface())
		}
		return finish(t, "the run has no jobs"), nil
	})
}

func duration(start, end time.Time) view.Cell {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return view.Plain("")
	}
	d := end.Sub(start).Round(time.Second)
	return view.Duration(d.String(), d)
}

func failedStep(steps []stepRep) string {
	for _, st := range steps {
		if st.Conclusion == "failure" || st.Conclusion == "timed_out" {
			return st.Name
		}
	}
	return ""
}

// --- one job's log ---------------------------------------------------------

func logGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "github.log.get",
		Summary:  "The last lines of one Actions job's log",
		Keywords: []string{"logs", "output", "ci", "failure"},
		Examples: []plugin.Example{{Title: "the end of a failed job's log", Inputs: map[string]any{"id": 1234567890, "lines": 200}}},
		Description: "The tail of the job's log, as the runner wrote it, timestamps included — where a failure " +
			"says why. `github.run.show` gives the job ids.\n\n" +
			"**Behind a grant naming the repository, for what it discloses**: a log holds whatever the job " +
			"printed, and GitHub masks only the secrets it was told about.",
		Agent: "The last `lines` lines of one Actions job's log by job `id` (from github.run.show). Needs a grant naming the repo.",
		// Write for what it discloses, and scoped so a grant names the one
		// repository whose logs it opens.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "repo",
		Run:        runLogGet,
	},
		plugin.Field{Name: "id", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: "the job's id, from github.run.show"},
		plugin.Field{Name: "lines", Short: "l", Type: plugin.Int, Config: "log.get.lines", Default: 100, Min: 1, Max: 5000,
			Help: "how many lines from the end"},
		repoField(),
	)
}

func runLogGet(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		s, verr := connect(req)
		if verr != nil {
			return nil, verr
		}
		if _, verr := s.repo(); verr != nil {
			return nil, verr
		}
		return view.Text{Body: "would read the last " + format.CountOf(req.Int("lines"), "line") + " of job " +
			strconv.Itoa(req.Int("id")) + "'s log in " + req.String("repo") + " on " + s.reached()}, nil
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.repo()
		if verr != nil {
			return nil, verr
		}
		body, verr := s.download(ctx, path+"/actions/jobs/"+strconv.Itoa(req.Int("id"))+"/logs")
		if verr != nil {
			return nil, verr
		}
		return view.Text{Body: tail(string(body), req.Int("lines")), Empty: "the job wrote no log"}, nil
	})
}

func tail(text string, n int) string {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// download reads a body GitHub serves by redirecting to storage on another
// host, as it serves logs. The redirect is followed and the token is not
// carried: the storage URL is signed and needs nothing else. Only to https,
// so a log never crosses in the clear.
func (s *session) download(ctx context.Context, path string) ([]byte, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/"+path, nil)
	if err != nil {
		return nil, view.Errorf("github.url.invalid", "%v", err).WithInput("url")
	}
	httpReq.Header.Set("Accept", "application/vnd.github+json")
	httpReq.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	httpReq.Header.Set("User-Agent", "rta-plugin-github/"+version)
	if s.token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+s.token)
	}
	client := *s.http
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("stopped after 5 redirects")
		}
		if r.URL.Host != via[0].URL.Host {
			if r.URL.Scheme != "https" {
				return redirectRefused{to: r.URL.Redacted()}
			}
			// Go keeps Authorization on a redirect to the same hostname on
			// another port; the storage URL is signed and needs none, so it
			// goes on no hop that leaves the API's own address.
			r.Header.Del("Authorization")
		}
		return nil
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, s.classifyTransport(err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.classifyTransport(err)
	}
	if resp.StatusCode >= 300 {
		if s.token == "" && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound) {
			return nil, view.Errorf("github.log.token", "reading a job's log needs a token, even on a public repository").
				WithHint("it is read from " + tokenSources(s.req))
		}
		if resp.StatusCode == http.StatusGone || (resp.StatusCode == http.StatusNotFound && s.token != "") {
			return nil, view.Errorf("github.log.gone", "the log is not there to read").
				WithHint("logs are kept for the repository's retention period, ninety days by default, and only " +
					"for a job that has finished")
		}
		return nil, s.classifyStatus(resp, payload)
	}
	return payload, nil
}

// --- releases --------------------------------------------------------------

type releaseRep struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Author      userRep   `json:"author"`
	PublishedAt time.Time `json:"published_at"`
}

func releaseListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "github.release.list",
		Title:       "Releases",
		Summary:     "A repository's releases, newest first",
		Keywords:    []string{"tags", "versions", "changelog"},
		Description: "Each release's tag, title, whether it is a draft or a pre-release, who published it and when.",
		Agent:       "Releases of `repo`, newest first: tag, title, draft/pre-release, author, published.",
		Run:         runReleaseList,
	},
		repoField(),
		limitField("release.list.limit", 20, "how many releases to list"),
	)
}

func runReleaseList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.repo()
		if verr != nil {
			return nil, verr
		}
		limit := req.Int("limit")
		var rels []releaseRep
		more, verr := s.page(ctx, path+"/releases", url.Values{"per_page": {strconv.Itoa(limit)}}, &rels)
		if verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Tag"), col("Title"), col("Kind"), col("Author"), timeCol("Published")}}
		for _, r := range rels {
			kind := "release"
			switch {
			case r.Draft:
				kind = "draft"
			case r.Prerelease:
				kind = "pre-release"
			}
			t.Add(view.Plain(r.TagName), view.Plain(format.Clip(r.Name, 60)), view.Plain(kind), view.Plain(r.Author.Login),
				stampCell(r.PublishedAt))
		}
		if more {
			t = partial(t, limit, "release", req.Surface())
		}
		return finish(t, "no releases"), nil
	})
}

// --- reviews ---------------------------------------------------------------

type reviewRep struct {
	User  userRep `json:"user"`
	State string  `json:"state"`
}

// reviewSummary is where a pull request's review stands: each reviewer's
// latest verdict, a comment never replacing one, as GitHub itself counts them.
func reviewSummary(reviews []reviewRep) string {
	latest := map[string]string{}
	var order []string
	for _, r := range reviews {
		if r.State == "COMMENTED" || r.State == "PENDING" {
			continue
		}
		if _, seen := latest[r.User.Login]; !seen {
			order = append(order, r.User.Login)
		}
		latest[r.User.Login] = r.State
	}
	byState := map[string][]string{}
	for _, who := range order {
		byState[latest[who]] = append(byState[latest[who]], who)
	}
	var parts []string
	if who := byState["CHANGES_REQUESTED"]; len(who) > 0 {
		parts = append(parts, "changes requested by "+strings.Join(who, ", "))
	}
	if who := byState["APPROVED"]; len(who) > 0 {
		parts = append(parts, "approved by "+strings.Join(who, ", "))
	}
	if len(parts) == 0 {
		return "none yet"
	}
	return strings.Join(parts, "; ")
}
