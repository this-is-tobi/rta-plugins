package main

import (
	"bytes"
	"context"
	"errors"
	"io"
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
			"the step it failed at — the place to start reading. The job's id is what `github.log.get` takes, " +
			"and in the TUI L on a job opens the end of its log. R there runs the run's failed jobs again and X " +
			"cancels it, each asking first.",
		Agent: "Jobs of one Actions run by `id` (from github.run.list): outcome, duration, failed step, job id for github.log.get.",
		Run:   runRunShow,
		// Bare, since the row has all the log needs: which job, and the repository
		// it is in, which log.get takes from no checkout. An agent calls log.get
		// under its grant as before; the key is a person's.
		Actions: []plugin.Action{{Key: "L", Label: "log", Target: "github.log.get", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"id": "Job ID"}},
			// The run's and no job's: GitHub runs again every job of it that failed.
			retryRun(plugin.ActionSelf), cancelRun(plugin.ActionSelf)},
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
		// Job ID declares nothing. As an id it would be given up before the
		// failed step is cut, and it is the next thing typed: the page is read
		// to find which job's log to fetch.
		t := view.Table{Columns: []view.Column{col("Job"), {Name: "Result", Kind: view.KindStatus},
			{Name: "Duration", Kind: view.KindDuration, Priority: 1}, col("Failed step"), col("Job ID"), repoCol()}}
		repo := listedRepo(path)
		for _, j := range answer.Jobs {
			t.Add(view.Plain(j.Name), runCell(runRep{Status: j.Status, Conclusion: j.Conclusion}), duration(j.StartedAt, j.CompletedAt),
				view.Plain(failedStep(j.Steps)), view.Plain(strconv.FormatInt(j.ID, 10)), view.Plain(repo))
		}
		// One page of jobs, which no input raises, so the warning offers none.
		if answer.Total > len(answer.Jobs) {
			t.Total = answer.Total
			t.Warnings = append(t.Warnings, view.Error{
				Code:    "github.list.partial",
				Message: "the first " + format.CountOf(len(answer.Jobs), "job") + " of " + strconv.Itoa(answer.Total) + " are listed",
				Hint:    "the run's page on GitHub lists them all",
			})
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
		end, verr := s.download(ctx, path+"/actions/jobs/"+strconv.Itoa(req.Int("id"))+"/logs")
		if verr != nil {
			return nil, verr
		}
		body := tail(end.text, req.Int("lines"))
		return view.Text{Body: body, Syntax: "log", Empty: "the job wrote no log",
			Warnings: end.warnings(body, req.Int("lines"))}, nil
	})
}

// maxLogBytes bounds what is read of a log to reach its end, which is served from
// the front only; maxResponseBytes is what is held of it meanwhile.
var maxLogBytes int64 = 256 << 20

// logEnd is the last of a log.
type logEnd struct {
	text string
	// cut is set when the log began before text does.
	cut bool
	// unread is set when the log goes on past maxLogBytes: text is not its end.
	unread bool
}

// readLogEnd reads a log through and holds its last maxResponseBytes. A log is as
// long as its job was talkative, and says why the job failed at its end.
func readLogEnd(r io.Reader) (logEnd, error) {
	const chunk = 1 << 20
	var end logEnd
	var held bytes.Buffer
	// One byte past the bound tells a log that ends on it from one that goes on.
	r = io.LimitReader(r, maxLogBytes+1)
	read := int64(0)
	for {
		n, err := io.CopyN(&held, r, chunk)
		read += n
		if over := held.Len() - int(maxResponseBytes); over > 0 {
			held.Next(over)
			end.cut = true
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return logEnd{}, err
		}
	}
	if read > maxLogBytes {
		end.unread = true
		held.Truncate(held.Len() - 1)
	}
	end.text = held.String()
	// What is left of the line the cut went through is no line of the log, unless
	// it is all there is.
	if _, whole, ok := strings.Cut(end.text, "\n"); end.cut && ok && whole != "" {
		end.text = whole
	}
	return end, nil
}

// warnings says where shown, the lines out of the log's end, is not what was
// asked for.
func (e logEnd) warnings(shown string, lines int) []view.Error {
	const whole = "the job's page on GitHub has the whole log"
	switch {
	case e.unread:
		return []view.Error{{Code: "github.log.partial", Hint: whole,
			Message: "the log is longer than the " + format.Bytes(maxLogBytes) + " read of one: these lines are from its middle, " +
				"and its end was not read"}}
	case e.cut && strings.Count(shown, "\n")+1 < lines:
		return []view.Error{{Code: "github.log.partial", Hint: whole,
			Message: "the last " + format.Bytes(maxResponseBytes) + " of the log, which is what is held of one, are fewer than the " +
				format.CountOf(lines, "line") + " asked for"}}
	}
	return nil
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
	ID          int64     `json:"id"`
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Author      userRep   `json:"author"`
	PublishedAt time.Time `json:"published_at"`
}

func releaseListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "github.release.list",
		Title:    "Releases",
		Summary:  "A repository's releases, newest first",
		Keywords: []string{"tags", "versions", "changelog"},
		Description: "Each release's tag, title, whether it is the latest, a draft or a pre-release, who published it and " +
			"when. GitHub's list does not say which is the latest, so a list with rows is two requests. " +
			"`github.release.show` adds a release's notes, its files and its commit, and in the TUI enter on a release opens it.",
		Agent: "Releases of `repo`, newest first: tag, title, latest/draft/pre-release, author, published. " +
			"Notes and files are in github.release.show.",
		Run:     runReleaseList,
		Actions: []plugin.Action{{Key: "enter", Label: "show", Target: "github.release.show", Source: plugin.ActionRow, Bare: true}},
		Copy:    "Tag",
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
		var latest int64
		if len(rels) > 0 {
			latest = s.latestRelease(ctx, path)
		}
		t := view.Table{Columns: []view.Column{col("Tag"), col("Title"), col("Kind"), {Name: "Author", Priority: 1},
			timeCol("Published"), repoCol()}}
		for _, r := range rels {
			t.Add(view.Plain(r.TagName), view.Plain(oneLine(r.Name)), view.Plain(releaseKind(r, latest != 0 && r.ID == latest)),
				view.Plain(r.Author.Login), stampCell(r.PublishedAt), view.Plain(listedRepo(path)))
		}
		if more {
			t = partial(t, limit, "release", req.Surface())
		}
		return finish(t, "no releases"), nil
	})
}

// latestRelease is the id of the release GitHub calls the latest, which its list
// does not say. It is zero where there is none, which GitHub answers with a 404,
// and where it could not be read: the mark is all that is lost, and the list
// stands without it.
func (s *session) latestRelease(ctx context.Context, path string) int64 {
	var latest releaseRep
	if verr := s.get(ctx, path+"/releases/latest", nil, &latest); verr != nil {
		return 0
	}
	return latest.ID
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
