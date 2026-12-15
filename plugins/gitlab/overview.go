package main

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "gitlab.overview",
		Summary:  "Who the token is, the instance's version, and the project at a glance",
		Keywords: []string{"summary", "status", "whoami"},
		Refresh:  5 * time.Minute,
		Description: "The first row, `status`, is the verdict: ok, or warn with the reason — an archived project, " +
			"or a default branch whose latest pipeline failed. Then the account the token belongs to " +
			"(anonymous without one), the instance's version where the token may read it, and, when " +
			"`project` is set, its visibility, default branch, open issues and merge requests, the default " +
			"branch's latest pipeline and the last activity.",
		Agent: "`status` (ok, or warn for an archived project or a failed default-branch pipeline), the token's " +
			"account, the instance version, and with `project` its visibility, default branch, open issue and " +
			"MR counts, latest default-branch pipeline and last activity.",
		Run: runOverview,
	},
		projectField(),
	)
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		var warns []string
		var rows []view.Pair
		add := func(k, v string) { rows = append(rows, view.Pair{Key: k, Value: v}) }

		account := "anonymous — public projects only"
		if s.token != "" {
			var me userRep
			if verr := s.get(ctx, "user", nil, &me); verr != nil {
				return nil, verr
			}
			account = me.Username
			var v struct {
				Version string `json:"version"`
			}
			if verr := s.get(ctx, "version", nil, &v); verr == nil && v.Version != "" {
				add("version", v.Version)
			}
		}
		rows = append([]view.Pair{{Key: "account", Value: account}}, rows...)

		if strings.TrimSpace(req.String("project")) != "" {
			path, verr := s.project()
			if verr != nil {
				return nil, verr
			}
			var p projectRep
			if verr := s.get(ctx, path, nil, &p); verr != nil {
				return nil, verr
			}
			add("project", p.PathWithNamespace)
			add("visibility", p.Visibility)
			add("default branch", p.DefaultBranch)
			// Both counted from the listings: open_issues_count is left out of the
			// project for a caller who may not read its issues, anonymous on
			// gitlab.com among them, and decodes as a confident zero.
			issues, verr := s.count(ctx, path+"/issues", url.Values{"state": {"opened"}})
			mrs, verr2 := s.count(ctx, path+"/merge_requests", url.Values{"state": {"opened"}})
			switch {
			case verr != nil:
				add("open", view.CouldNotRead(verr.Message))
			case verr2 != nil:
				add("open", view.CouldNotRead(verr2.Message))
			default:
				add("open", issues+" issues, "+mrs+" merge requests")
			}
			if p.DefaultBranch != "" {
				var latest []pipelineRep
				q := url.Values{"ref": {p.DefaultBranch}, "per_page": {"1"}}
				if verr := s.get(ctx, path+"/pipelines", q, &latest); verr != nil {
					add("latest pipeline", view.CouldNotRead(verr.Message))
				} else if len(latest) > 0 {
					add("latest pipeline", latest[0].Status+" (#"+strconv.FormatInt(latest[0].ID, 10)+", "+
						latest[0].CreatedAt.UTC().Format(time.RFC3339)+")")
					if latest[0].Status == "failed" {
						warns = append(warns, "the latest pipeline on "+p.DefaultBranch+" failed")
					}
				}
			}
			if !p.LastActivityAt.IsZero() {
				add("last activity", p.LastActivityAt.UTC().Format(time.RFC3339))
			}
			if p.Archived {
				warns = append(warns, "archived")
			}
		}

		status := "ok"
		if len(warns) > 0 {
			status = "warn — " + strings.Join(warns, "; ")
		}
		return view.KeyValue{Pairs: append([]view.Pair{{Key: "status", Value: status}}, rows...)}, nil
	})
}

// count is a listing's total from its X-Total header, read off a one-row page.
// GitLab leaves the header out past ten thousand rows, which reads as "more
// than 10000" rather than a number it does not have.
func (s *session) count(ctx context.Context, path string, q url.Values) (string, *view.Error) {
	q.Set("per_page", "1")
	h, verr := s.do(ctx, http.MethodGet, path, q, nil)
	if verr != nil {
		return "", verr
	}
	if total := h.Get("X-Total"); total != "" {
		return total, nil
	}
	return "more than 10000", nil
}
