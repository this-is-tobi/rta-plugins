package main

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The shapes decoded here are cut down to what a row shows. A field left out
// is a field the plugin never holds, which is also how the text an issue's
// author wrote stays out of every listing.

type userRep struct {
	Username string `json:"username"`
}

type projectRep struct {
	PathWithNamespace string    `json:"path_with_namespace"`
	Visibility        string    `json:"visibility"`
	Archived          bool      `json:"archived"`
	DefaultBranch     string    `json:"default_branch"`
	OpenIssues        int       `json:"open_issues_count"`
	LastActivityAt    time.Time `json:"last_activity_at"`
}

type issueRep struct {
	IID            int       `json:"iid"`
	Title          string    `json:"title"`
	State          string    `json:"state"`
	Author         userRep   `json:"author"`
	Labels         []string  `json:"labels"`
	UserNotesCount int       `json:"user_notes_count"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type pipelineRep struct {
	ID        int64     `json:"id"`
	Ref       string    `json:"ref"`
	Source    string    `json:"source"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	WebURL    string    `json:"web_url"`
}

type mrRep struct {
	IID                 int          `json:"iid"`
	Title               string       `json:"title"`
	State               string       `json:"state"`
	Draft               bool         `json:"draft"`
	Author              userRep      `json:"author"`
	SourceBranch        string       `json:"source_branch"`
	TargetBranch        string       `json:"target_branch"`
	HasConflicts        bool         `json:"has_conflicts"`
	DetailedMergeStatus string       `json:"detailed_merge_status"`
	ChangesCount        string       `json:"changes_count"`
	UserNotesCount      int          `json:"user_notes_count"`
	HeadPipeline        *pipelineRep `json:"head_pipeline"`
	CreatedAt           time.Time    `json:"created_at"`
	UpdatedAt           time.Time    `json:"updated_at"`
	WebURL              string       `json:"web_url"`
}

type jobRep struct {
	Name  string `json:"name"`
	Stage string `json:"stage"`
}

// stateField is the open/closed/all filter, in the words the other forge
// plugins use; GitLab's own for open is "opened", and merge requests add
// merged.
func stateField(options ...string) plugin.Field {
	return plugin.Field{Name: "state", Short: "s", Type: plugin.String, Default: "open",
		Options: append([]string{"open", "closed"}, append(options, "all")...), Help: "which to list"}
}

// stateQuery is the state filter as GitLab spells it; all is no filter.
func stateQuery(q url.Values, state string) {
	switch state {
	case "all", "":
	case "open":
		q.Set("state", "opened")
	default:
		q.Set("state", state)
	}
}

func stateWord(state string) string {
	if state == "all" {
		return ""
	}
	return state + " "
}

// stateCell grades open, merged and closed the way a reader scans for them:
// open is work in flight, and closed without a merge is work dropped.
func stateCell(state string) view.Cell {
	switch state {
	case "opened":
		return view.Status("open", "ok")
	case "merged":
		return view.Status(state, "info")
	}
	return view.Status(state, "off")
}

// --- projects --------------------------------------------------------------

func projectListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.project.list",
		Summary:  "A group's projects, or the token's own, most recently active first",
		Keywords: []string{"repositories", "repos", "groups"},
		Examples: []plugin.Example{{Title: "a group's projects, subgroups included", Inputs: map[string]any{"group": "platform"}}},
		Description: "The projects `group` holds, its subgroups' included, or — without `group` — those the " +
			"token's user is a member of. Archived projects are listed and say so.",
		Agent: "Projects of `group` (a full group path, subgroups included), or the token user's memberships when omitted, most recently active first.",
		Run:   runProjectList,
	},
		plugin.Field{Name: "group", Short: "g", Type: plugin.String, Config: "group", Default: "",
			Help: "the group whose projects to list, by its full path — the token user's memberships when omitted"},
		limitField("project.list.limit", 30, "how many projects to list"),
	)
}

func runProjectList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		limit := req.Int("limit")
		q := url.Values{"per_page": {strconv.Itoa(limit)}, "order_by": {"last_activity_at"}, "simple": {"false"}}
		path := "projects"
		group := strings.Trim(strings.TrimSpace(req.String("group")), "/")
		switch {
		case group != "":
			path = "groups/" + encodePath(group) + "/projects"
			q.Set("include_subgroups", "true")
		case s.token == "":
			return nil, view.Errorf("gitlab.group.missing", "no group named, and no token to list its user's projects").
				WithHint(req.Surface().InputName("group") + " names a group; without it, the projects the token's user " +
					"is a member of are listed: " + tokenSources(req)).
				WithInput("group")
		default:
			q.Set("membership", "true")
		}
		var projects []projectRep
		more, verr := s.page(ctx, path, q, &projects)
		if verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("Project"), col("Visibility"), col("Default branch"),
			{Name: "Open issues", Kind: view.KindNumber}, timeCol("Last activity")}}
		for _, p := range projects {
			name := p.PathWithNamespace
			if p.Archived {
				name += " (archived)"
			}
			t.Add(view.Plain(name), view.Plain(p.Visibility), view.Plain(p.DefaultBranch),
				view.Count(p.OpenIssues), stampCell(p.LastActivityAt))
		}
		if more {
			t = partial(t, limit, "project", req.Surface())
		}
		return finish(t, "no projects"), nil
	})
}

// --- issues ----------------------------------------------------------------

func issueListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "gitlab.issue.list",
		Summary:     "A project's issues, most recently updated first",
		Keywords:    []string{"bugs", "tickets", "backlog"},
		Examples:    []plugin.Example{{Title: "closed issues labelled bug", Inputs: map[string]any{"state": "closed", "label": "bug"}}},
		Description: "Each issue's number within the project, title, state, author, labels and how many comments it has.",
		Agent:       "Issues of `project` (full path), newest update first, filtered by state and label.",
		Run:         runIssueList,
	},
		projectField(), stateField(),
		plugin.Field{Name: "label", Short: "l", Type: plugin.String, Default: "", Help: "only issues carrying this label"},
		limitField("issue.list.limit", 30, "how many issues to list"),
	)
}

func runIssueList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.project()
		if verr != nil {
			return nil, verr
		}
		limit := req.Int("limit")
		q := url.Values{"per_page": {strconv.Itoa(limit)}, "order_by": {"updated_at"}}
		stateQuery(q, req.String("state"))
		if label := strings.TrimSpace(req.String("label")); label != "" {
			q.Set("labels", label)
		}
		var issues []issueRep
		more, verr := s.page(ctx, path+"/issues", q, &issues)
		if verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{{Name: "#", Kind: view.KindNumber}, col("Title"), {Name: "State", Kind: view.KindStatus},
			col("Author"), col("Labels"), {Name: "Comments", Kind: view.KindNumber}, timeCol("Updated")}}
		for _, i := range issues {
			t.Add(view.Count(i.IID), view.Plain(format.Clip(i.Title, 80)), stateCell(i.State),
				view.Plain(i.Author.Username), view.Plain(format.Clip(strings.Join(i.Labels, ", "), 60)), view.Count(i.UserNotesCount),
				stampCell(i.UpdatedAt))
		}
		if more {
			t = partial(t, limit, "issue", req.Surface())
		}
		return finish(t, "no "+stateWord(req.String("state"))+"issues"), nil
	})
}

// --- merge requests --------------------------------------------------------

func mrListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.mr.list",
		Summary:  "A project's merge requests, most recently updated first",
		Keywords: []string{"mrs", "pulls", "review"},
		Examples: []plugin.Example{{Title: "open merge requests into main", Inputs: map[string]any{"target": "main"}}},
		Description: "Each merge request's number, title, state, author, branches and whether it is a draft. " +
			"`gitlab.mr.show` adds whether it can merge and how its pipeline went.",
		Agent: "Merge requests of `project` (full path), newest update first, filtered by state and target branch. The pipeline is in gitlab.mr.show.",
		Run:   runMRList,
	},
		projectField(), stateField("merged"),
		plugin.Field{Name: "target", Short: "t", Type: plugin.String, Default: "", Help: "only merge requests into this branch"},
		limitField("mr.list.limit", 30, "how many merge requests to list"),
	)
}

func runMRList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.project()
		if verr != nil {
			return nil, verr
		}
		limit := req.Int("limit")
		q := url.Values{"per_page": {strconv.Itoa(limit)}, "order_by": {"updated_at"}}
		stateQuery(q, req.String("state"))
		if target := strings.TrimSpace(req.String("target")); target != "" {
			q.Set("target_branch", target)
		}
		var mrs []mrRep
		more, verr := s.page(ctx, path+"/merge_requests", q, &mrs)
		if verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{{Name: "!", Kind: view.KindNumber}, col("Title"), {Name: "State", Kind: view.KindStatus},
			col("Author"), col("Source"), col("Target"), col("Draft"), timeCol("Updated")}}
		for _, m := range mrs {
			t.Add(view.Count(m.IID), view.Plain(format.Clip(m.Title, 80)), stateCell(m.State), view.Plain(m.Author.Username),
				view.Plain(m.SourceBranch), view.Plain(m.TargetBranch), view.Plain(yesNo(m.Draft)), stampCell(m.UpdatedAt))
		}
		if more {
			t = partial(t, limit, "merge request", req.Surface())
		}
		return finish(t, "no "+stateWord(req.String("state"))+"merge requests"), nil
	})
}

func mrShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.mr.show",
		Summary:  "One merge request: whether it can merge, its approvals, its size, and how its pipeline went",
		Keywords: []string{"mr", "pipeline", "ci", "review"},
		Examples: []plugin.Example{{Title: "merge request 42", Inputs: map[string]any{"number": 42}}},
		Description: "State, author, branches, size, GitLab's own merge status, who approved and how many " +
			"approvals are still needed, and the head pipeline's status with the jobs that failed named.",
		Agent: "One merge request of `project` by `number` (its !iid): state, merge status, approvals, size and the head pipeline, failed jobs named.",
		Run:   runMRShow,
	},
		plugin.Field{Name: "number", Type: plugin.Int, Required: true, Positional: true, Min: 1, Help: "the merge request's number, its !iid"},
		projectField(),
	)
}

func runMRShow(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.project()
		if verr != nil {
			return nil, verr
		}
		var m mrRep
		if verr := s.get(ctx, path+"/merge_requests/"+strconv.Itoa(req.Int("number")), nil, &m); verr != nil {
			return nil, verr
		}
		state := m.State
		if state == "opened" {
			state = "open"
		}
		if m.Draft {
			state += " (draft)"
		}
		rows := []view.Pair{
			{Key: "title", Value: m.Title},
			{Key: "state", Value: state},
			{Key: "author", Value: m.Author.Username},
			{Key: "branches", Value: m.SourceBranch + " → " + m.TargetBranch},
			{Key: "merge status", Value: mergeStatus(m)},
			{Key: "changes", Value: firstOf(m.ChangesCount, "0") + " files, " + format.CountOf(m.UserNotesCount, "comment")},
			{Key: "created", Value: m.CreatedAt.UTC().Format(time.RFC3339)},
			{Key: "updated", Value: m.UpdatedAt.UTC().Format(time.RFC3339)},
		}
		var approvals approvalsRep
		if verr := s.get(ctx, path+"/merge_requests/"+strconv.Itoa(req.Int("number"))+"/approvals", nil, &approvals); verr != nil {
			rows = append(rows, view.Pair{Key: "approvals", Value: view.CouldNotRead(verr.Message)})
		} else {
			rows = append(rows, view.Pair{Key: "approvals", Value: approvalSummary(approvals)})
		}
		if p := m.HeadPipeline; p != nil {
			rows = append(rows, view.Pair{Key: "pipeline", Value: p.Status + " (#" + strconv.FormatInt(p.ID, 10) + ")"})
			if p.Status == "failed" {
				var jobs []jobRep
				q := url.Values{"scope[]": {"failed"}, "per_page": {"100"}}
				if verr := s.get(ctx, path+"/pipelines/"+strconv.FormatInt(p.ID, 10)+"/jobs", q, &jobs); verr != nil {
					rows = append(rows, view.Pair{Key: "failed", Value: view.CouldNotRead(verr.Message)})
				} else if len(jobs) > 0 {
					names := make([]string, 0, len(jobs))
					for _, j := range jobs {
						names = append(names, j.Stage+"/"+j.Name)
					}
					rows = append(rows, view.Pair{Key: "failed", Value: strings.Join(names, ", ")})
				}
			}
		} else {
			rows = append(rows, view.Pair{Key: "pipeline", Value: "none"})
		}
		rows = append(rows, view.Pair{Key: "url", Value: m.WebURL})
		return view.KeyValue{Pairs: rows}, nil
	})
}

func mergeStatus(m mrRep) string {
	switch {
	case m.State != "opened":
		return "—"
	case m.HasConflicts:
		return "conflicts with " + m.TargetBranch
	case m.DetailedMergeStatus == "mergeable":
		return "mergeable"
	case m.DetailedMergeStatus != "":
		return strings.ReplaceAll(m.DetailedMergeStatus, "_", " ")
	}
	return "not computed yet; ask again in a moment"
}

func firstOf(candidates ...string) string {
	for _, c := range candidates {
		if c != "" {
			return c
		}
	}
	return ""
}

// --- pipelines -------------------------------------------------------------

func pipelineListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.pipeline.list",
		Summary:  "A project's CI pipelines, newest first",
		Keywords: []string{"ci", "builds", "jobs", "pipelines"},
		Examples: []plugin.Example{{Title: "failed pipelines on main", Inputs: map[string]any{"ref": "main", "status": "failed"}}},
		Description: "Each pipeline's ref, what started it, its status and when. `status` filters as the API does " +
			"(running, pending, success, failed, canceled, skipped, manual…).",
		Agent: "CI pipelines of `project` (full path), newest first, filtered by ref and status.",
		Run:   runPipelineList,
	},
		projectField(),
		plugin.Field{Name: "ref", Short: "r", Type: plugin.String, Default: "", Help: "only pipelines for this branch or tag"},
		plugin.Field{Name: "status", Type: plugin.String, Default: "", Help: "only pipelines with this status, such as failed or running"},
		limitField("pipeline.list.limit", 20, "how many pipelines to list"),
	)
}

func runPipelineList(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		path, verr := s.project()
		if verr != nil {
			return nil, verr
		}
		limit := req.Int("limit")
		q := url.Values{"per_page": {strconv.Itoa(limit)}}
		if ref := strings.TrimSpace(req.String("ref")); ref != "" {
			q.Set("ref", ref)
		}
		if st := strings.TrimSpace(req.String("status")); st != "" {
			q.Set("status", st)
		}
		var pipelines []pipelineRep
		more, verr := s.page(ctx, path+"/pipelines", q, &pipelines)
		if verr != nil {
			return nil, verr
		}
		t := view.Table{Columns: []view.Column{col("ID"), col("Ref"), col("Source"), {Name: "Status", Kind: view.KindStatus}, timeCol("Created")}}
		for _, p := range pipelines {
			t.Add(view.Plain(strconv.FormatInt(p.ID, 10)), view.Plain(p.Ref), view.Plain(p.Source), pipelineCell(p.Status),
				stampCell(p.CreatedAt))
		}
		if more {
			t = partial(t, limit, "pipeline", req.Surface())
		}
		return finish(t, "no pipelines"), nil
	})
}

func pipelineCell(status string) view.Cell {
	switch status {
	case "success":
		return view.Status(status, "ok")
	case "failed":
		return view.Status(status, "fail")
	case "running", "pending", "created", "preparing", "waiting_for_resource", "scheduled":
		return view.Status(strings.ReplaceAll(status, "_", " "), "info")
	}
	return view.Status(strings.ReplaceAll(status, "_", " "), "warn")
}
