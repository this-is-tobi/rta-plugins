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

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "github.overview",
		Summary:  "Who the token is, how much of its hourly budget is left, and the repository at a glance",
		Keywords: []string{"summary", "status", "ratelimit", "whoami"},
		Refresh:  5 * time.Minute,
		Description: "The first row, `status`, is the verdict: ok, or warn with the reason — under a tenth of the " +
			"hour's request budget left, or an archived repository. Then the account the token belongs to " +
			"(anonymous without one), the budget left and when it comes back, and, when `repo` is set, its " +
			"visibility, default branch, open issues and pull requests, and last push. Reading the budget " +
			"costs none of it.",
		Agent: "`status` (ok, or warn for a budget under a tenth or an archived repo), the token's account, the " +
			"request budget left and its reset, and with `repo` its visibility, default branch, open issue and " +
			"PR counts and last push.",
		Run: runOverview,
	},
		repoField(),
	)
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	return withSession(ctx, req, func(ctx context.Context, s *session) (view.View, error) {
		var warns []string
		var rows []view.Pair
		add := func(k, v string) { rows = append(rows, view.Pair{Key: k, Value: v}) }

		account := "anonymous — public repositories only"
		if s.token != "" {
			var me userRep
			if verr := s.get(ctx, "user", nil, &me); verr != nil {
				return nil, verr
			}
			account = me.Login
		}
		add("account", account)

		var limits struct {
			Resources struct {
				Core struct {
					Limit     int   `json:"limit"`
					Remaining int   `json:"remaining"`
					Reset     int64 `json:"reset"`
				} `json:"core"`
			} `json:"resources"`
		}
		if verr := s.get(ctx, "rate_limit", nil, &limits); verr != nil {
			// A GitHub Enterprise Server with rate limiting off answers 404 here,
			// which is a server without a budget rather than a failure.
			if verr.Code != "github.notfound" {
				add("requests left", view.CouldNotRead(verr.Message))
			}
		} else if core := limits.Resources.Core; core.Limit > 0 {
			add("requests left", strconv.Itoa(core.Remaining)+" of "+strconv.Itoa(core.Limit)+
				", back to full at "+time.Unix(core.Reset, 0).UTC().Format(time.RFC3339))
			if core.Remaining*10 < core.Limit {
				warns = append(warns, "under a tenth of the request budget left")
			}
		}

		if strings.TrimSpace(req.String("repo")) != "" {
			path, verr := s.repo()
			if verr != nil {
				return nil, verr
			}
			var r repoRep
			if verr := s.get(ctx, path, nil, &r); verr != nil {
				return nil, verr
			}
			add("repository", r.FullName)
			add("visibility", visibility(r))
			add("default branch", r.DefaultBranch)
			if prs, verr := s.openPRs(ctx, path); verr != nil {
				add("open", view.CouldNotRead(verr.Message))
			} else {
				// open_issues_count counts pull requests too; the difference is the issues.
				add("open", format.CountOf(r.OpenIssues-prs, "issue")+", "+format.CountOf(prs, "pull request"))
			}
			if !r.PushedAt.IsZero() {
				add("last push", r.PushedAt.UTC().Format(time.RFC3339))
			}
			if r.Archived {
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

// openPRs counts a repository's open pull requests from the search API's
// total, which answers in one request what listing them would take pages for.
func (s *session) openPRs(ctx context.Context, path string) (int, *view.Error) {
	repo := strings.TrimPrefix(path, "repos/")
	var found struct {
		Total int `json:"total_count"`
	}
	q := url.Values{"q": {"repo:" + unescape(repo) + " is:pr is:open"}, "per_page": {"1"}}
	if verr := s.get(ctx, "search/issues", q, &found); verr != nil {
		return 0, verr
	}
	return found.Total, nil
}

func unescape(p string) string {
	if u, err := url.PathUnescape(p); err == nil {
		return u
	}
	return p
}
