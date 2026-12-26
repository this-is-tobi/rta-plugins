package main

import (
	"context"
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

type pipelineJobRep struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Stage         string  `json:"stage"`
	Status        string  `json:"status"`
	Duration      float64 `json:"duration"`
	FailureReason string  `json:"failure_reason"`
	AllowFailure  bool    `json:"allow_failure"`
}

// --- one pipeline's jobs ---------------------------------------------------

func pipelineShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.pipeline.show",
		Summary:  "One pipeline's jobs: stage, status, duration, and why the failed ones failed",
		Keywords: []string{"ci", "stages", "failure"},
		Examples: []plugin.Example{{Title: "the jobs of a pipeline", Inputs: map[string]any{"id": 123456}}},
		Description: "Each job of the pipeline (its latest try), in stage order, with its status, how long it ran " +
			"and GitLab's reason for a failure; a job allowed to fail says so. The job's id is what " +
			"`gitlab.log.get` takes, and in the TUI L on a job opens the end of its log. R there runs that job again, " +
			"P the pipeline's failed jobs, and X cancels the pipeline, each asking first.",
		Agent: "Jobs of one pipeline by `id` (from gitlab.pipeline.list): stage, status, duration, failure reason, job id for gitlab.log.get.",
		Run:   runPipelineShow,
		// Bare, since the row has all the log needs: which job, and the project it
		// is in, which log.get takes from no checkout. An agent calls log.get under
		// its grant as before; the key is a person's.
		Actions: []plugin.Action{{Key: "L", Label: "log", Target: "gitlab.log.get", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"id": "Job ID"}},
			{Key: "R", Label: "retry job", Target: "gitlab.job.retry", Source: plugin.ActionRow, Confirm: true,
				Seed: map[string]string{"id": "Job ID"}},
			retryPipeline("P", plugin.ActionSelf), cancelPipeline(plugin.ActionSelf)},
	},
		plugin.Field{Name: "id", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: "the pipeline's id, from gitlab.pipeline.list"},
		projectField(),
	)
}

func runPipelineShow(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.project()
		if verr != nil {
			return nil, verr
		}
		var jobs []pipelineJobRep
		q := url.Values{"per_page": {"100"}}
		more, total, verr := s.page(ctx, path+"/pipelines/"+strconv.Itoa(req.Int("id"))+"/jobs", q, &jobs)
		if verr != nil {
			return nil, verr
		}
		// The API lists the newest job first; a pipeline reads in stage order,
		// which is the order jobs were created in, so the oldest first.
		for i, j := 0, len(jobs)-1; i < j; i, j = i+1, j-1 {
			jobs[i], jobs[j] = jobs[j], jobs[i]
		}
		// The rows are in stage order already, so the stage goes before the job's
		// name is cut. Job ID declares nothing: as an id it would be given up
		// before the reason is cut, and it is the next thing typed, the page being
		// read to find which job's log to fetch.
		t := view.Table{Columns: []view.Column{{Name: "Stage", Priority: 1}, {Name: "Job", Role: view.RoleTitle},
			{Name: "Status", Kind: view.KindStatus}, {Name: "Duration", Kind: view.KindDuration, Priority: 2},
			col("Why it failed"), col("Job ID"), projectCol()}}
		listed := listedProject(path)
		for _, j := range jobs {
			status := pipelineCell(j.Status)
			if j.Status == "failed" && j.AllowFailure {
				status = view.Status("failed (allowed)", view.GradeWarn)
			}
			d := time.Duration(j.Duration * float64(time.Second)).Round(time.Second)
			dur := view.Plain("")
			if d > 0 {
				dur = view.Duration(d.String(), d)
			}
			t.Add(view.Plain(j.Stage), view.Plain(j.Name), status, dur,
				view.Plain(strings.ReplaceAll(j.FailureReason, "_", " ")), view.Plain(strconv.FormatInt(j.ID, 10)),
				view.Plain(listed))
		}
		// One page of jobs, which no input raises, so the warning offers none and
		// the table does not say More, which asks for a limit to be raised. A
		// list GitLab did not count carries no Total either: the rows would read
		// as all of them.
		uncounted := false
		if more {
			message := "the first " + format.CountOf(len(jobs), "job") + " are listed; there are more"
			if total > len(jobs) {
				t.Total = total
				message = "the first " + format.CountOf(len(jobs), "job") + " of " + strconv.Itoa(total) + " are listed"
			} else {
				uncounted = true
			}
			t.Warnings = append(t.Warnings, view.Error{Code: "gitlab.list.partial", Message: message,
				Hint: "the pipeline's page on GitLab lists them all"})
		}
		t = finish(t, "the pipeline has no jobs")
		if uncounted {
			t.Total = 0
		}
		return t, nil
	})
}

// --- one job's log ---------------------------------------------------------

func logGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.log.get",
		Summary:  "The last lines of one CI job's log",
		Keywords: []string{"trace", "output", "failure"},
		Examples: []plugin.Example{{Title: "the end of a failed job's log", Inputs: map[string]any{"id": 123456, "lines": 200}}},
		Description: "The tail of the job's log as the runner wrote it, with its terminal colours removed — where a " +
			"failure says why. `gitlab.pipeline.show` gives the job ids.\n\n" +
			"**Behind a grant naming the project, for what it discloses**: a log holds whatever the job printed, " +
			"and GitLab masks only the variables marked masked.",
		Agent: "The last `lines` lines of one CI job's log by job `id` (from gitlab.pipeline.show). Needs a grant naming the project.",
		// Write for what it discloses, and scoped so a grant names the one
		// project whose logs it opens.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "project",
		Run:        runLogGet,
	},
		plugin.Field{Name: "id", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: "the job's id, from gitlab.pipeline.show"},
		plugin.Field{Name: "lines", Short: "l", Type: plugin.Int, Config: "log.get.lines", Default: 100, Min: 1, Max: 5000,
			Help: "how many lines from the end"},
		projectField(),
	)
}

func runLogGet(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		s, verr := connect(req)
		if verr != nil {
			return nil, verr
		}
		if _, verr := s.project(); verr != nil {
			return nil, verr
		}
		return view.Text{Body: "would read the last " + format.CountOf(req.Int("lines"), "line") + " of job " +
			strconv.Itoa(req.Int("id")) + "'s log in " + req.String("project") + " on " + s.reached()}, nil
	}
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.project()
		if verr != nil {
			return nil, verr
		}
		body, verr := s.raw(ctx, path+"/jobs/"+strconv.Itoa(req.Int("id"))+"/trace")
		if verr != nil {
			return nil, verr
		}
		return view.Text{Body: tail(plainLog(string(body)), req.Int("lines")), Syntax: "log", Empty: "the job wrote no log"}, nil
	})
}

// raw is a GET whose answer is text rather than JSON.
func (s *session) raw(ctx context.Context, path string) ([]byte, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/"+path, nil)
	if err != nil {
		return nil, view.Errorf("gitlab.url.invalid", "%v", err).WithInput("url")
	}
	httpReq.Header.Set("User-Agent", "rta-plugin-gitlab/"+version)
	if s.token != "" {
		httpReq.Header.Set("PRIVATE-TOKEN", s.token)
	}
	resp, err := s.http.Do(httpReq)
	if err != nil {
		return nil, s.refused(err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, s.refused(err)
	}
	if resp.StatusCode >= 300 {
		return nil, s.classifyStatus(resp, payload)
	}
	return payload, nil
}

// plainLog is a log as a terminal would have left it on screen: each line is
// what follows its last carriage return — a progress bar's final state, and
// the heading of a section GitLab marks with section_start:<time>:<name>\r —
// with colour codes removed. Section ends, which leave nothing on screen,
// leave nothing here.
func plainLog(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		section := strings.HasPrefix(l, "section_start:") || strings.HasPrefix(l, "section_end:")
		if k := strings.LastIndexByte(strings.TrimRight(l, "\r"), '\r'); k >= 0 {
			l = l[k+1:]
		} else if section {
			l = ""
		}
		l = stripANSI(strings.TrimRight(l, "\r"))
		if section && strings.TrimSpace(l) == "" {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func tail(text string, n int) string {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// --- releases --------------------------------------------------------------

type releaseRep struct {
	TagName    string    `json:"tag_name"`
	Name       string    `json:"name"`
	Upcoming   bool      `json:"upcoming_release"`
	Author     userRep   `json:"author"`
	ReleasedAt time.Time `json:"released_at"`
}

func releaseListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "gitlab.release.list",
		Title:       "Releases",
		Summary:     "A project's releases, newest first",
		Keywords:    []string{"tags", "versions", "changelog"},
		Description: "Each release's tag, title, who made it and when it was released — or will be, for an upcoming one.",
		Agent:       "Releases of `project`, newest first: tag, title, author, released (upcoming marked).",
		Run:         runReleaseList,
	},
		projectField(),
		limitField("release.list.limit", 20, "how many releases to list"),
	)
}

func runReleaseList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.project()
		if verr != nil {
			return nil, verr
		}
		limit := req.Int("limit")
		var rels []releaseRep
		more, total, verr := s.page(ctx, path+"/releases", url.Values{"per_page": {strconv.Itoa(limit)}}, &rels)
		if verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Tag"), col("Title"), {Name: "Author", Priority: 1}, timeCol("Released")}}
		for _, r := range rels {
			title := oneLine(r.Name)
			if r.Upcoming {
				title = "(upcoming) " + title
			}
			t.Add(view.Plain(r.TagName), view.Plain(title), view.Plain(r.Author.Username), stampCell(r.ReleasedAt))
		}
		if more {
			t = partial(t, total, limit, "release", req.Surface())
		}
		return finish(t, "no releases"), nil
	})
}

// --- approvals -------------------------------------------------------------

type approvalsRep struct {
	ApprovalsLeft int `json:"approvals_left"`
	ApprovedBy    []struct {
		User userRep `json:"user"`
	} `json:"approved_by"`
}

func approvalSummary(a approvalsRep) string {
	names := make([]string, 0, len(a.ApprovedBy))
	for _, ap := range a.ApprovedBy {
		names = append(names, ap.User.Username)
	}
	var parts []string
	if len(names) > 0 {
		parts = append(parts, "approved by "+strings.Join(names, ", "))
	}
	if a.ApprovalsLeft > 0 {
		parts = append(parts, format.CountOf(a.ApprovalsLeft, "more approval")+" needed")
	}
	if len(parts) == 0 {
		return "none yet, and none required"
	}
	return strings.Join(parts, "; ")
}
