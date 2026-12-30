package main

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// --- applications ---

func appListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.app.list",
		Title:    "Applications",
		Summary:  "Applications with their sync, their health and how the last operation ended, the worst first",
		Keywords: []string{"gitops", "drift", "outofsync", "degraded", "deployment"},
		Examples: []plugin.Example{
			{Title: "what is not in sync or not healthy", Inputs: map[string]any{"unhealthy": true}},
			{Title: "the applications of one project", Inputs: map[string]any{"project": []string{"payments"}}},
		},
		Description: "A sync of `Unknown` is one Argo CD could not make: it could not read what git says, or where to deploy it, " +
			"and `argocd.app.show` says why. The revision is the one last compared with, empty for an application of several " +
			"sources, whose page has each. An application outside Argo CD's own namespace is named namespace/name, as every " +
			"capability here takes it.\n\nArgo CD leaves out what the token may not read and does not say so, so an empty list may be a " +
			"token with no permission. Two requests, and neither asks for what an application is rendered with.",
		Agent: "Sync, health, last operation and its end, revision, project and destination of each, worst first. `unhealthy` " +
			"keeps those not both Synced and Healthy. A sync of Unknown means the comparison failed: argocd.app.show says why. " +
			"Applications the token may not read are left out unsaid.",
		Actions: append([]plugin.Action{{Key: "enter", Label: "show", Target: "argocd.app.show", Source: plugin.ActionRow, Bare: true}},
			appKeys(plugin.ActionRow)...),
		Toggles: onlyUnhealthy(),
		Run:     runAppList,
	},
		plugin.Field{Name: "project", Short: "P", Type: plugin.StringSlice, Config: "project",
			Help: "only the applications of these projects"},
		unhealthyField("applications"),
		plugin.Field{Name: "limit", Short: "n", Type: plugin.Int, Config: "app.list.limit", Default: 50, Min: 1, Max: mostListed,
			Help: "how many applications to list"},
	)
}

// listedFields are what the list and the overview ask of each application. The
// server has a list of its own of what can be asked for, and the application's
// source is one thing in it, parameters and all, so nothing of it is asked: what
// is not fetched is not shown by mistake. A server too old to know a field leaves
// it out.
var listedFields = func() string {
	fields := []string{"metadata.name", "metadata.namespace", "spec.project", "spec.destination", "status.sync.status",
		"status.sync.revision", "status.health", "status.operationState.phase", "status.operationState.finishedAt"}
	return "items." + strings.Join(fields, ",items.")
}()

// apps reads the applications the token may see, of the projects named or of all.
func (s *session) apps(ctx context.Context, projects []string) ([]appRep, *view.Error) {
	q := url.Values{"fields": {listedFields}}
	for _, p := range projects {
		q.Add("projects", p)
	}
	var list struct {
		Items []appRep `json:"items"`
	}
	verr := s.get(ctx, "applications", q, &list)
	return list.Items, verr
}

// ownNamespace is the one Argo CD runs in, whose applications are named without
// it, or "" where the server does not say: then every name is said with its
// namespace, which names any application.
func (s *session) ownNamespace(ctx context.Context) string {
	var settings struct {
		ControllerNamespace string `json:"controllerNamespace"`
	}
	if verr := s.get(ctx, "settings", nil, &settings); verr != nil {
		return ""
	}
	return settings.ControllerNamespace
}

// named is the application as the app input takes it, own being Argo CD's own
// namespace.
func (a appRep) named(own string) string {
	ref := appRef{namespace: plain(a.Metadata.Namespace), name: plain(a.Metadata.Name)}
	if ref.namespace == own {
		ref.namespace = ""
	}
	return ref.String()
}

func runAppList(ctx context.Context, req plugin.Request) (view.View, error) {
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	projects := req.StringSlice("project")
	apps, verr := s.apps(ctx, projects)
	if verr != nil {
		return nil, verr
	}
	empty := "no application the token may read"
	if len(projects) > 0 {
		empty += " in " + format.PluralOf(len(projects), "project") + " " + strings.Join(projects, ", ")
	}
	if req.Bool("unhealthy") {
		if n := len(apps); n > 0 {
			empty = "every application is in sync and healthy (" + strconv.Itoa(n) + " checked)"
		}
		apps = slices.DeleteFunc(apps, func(a appRep) bool {
			return a.Status.Sync.Status == inSync && a.Status.Health.Status == healthy
		})
	}
	worstFirst(apps)
	total, limit := len(apps), req.Int("limit")
	apps = apps[:min(total, limit)]
	own := ""
	if len(apps) > 0 {
		own = s.ownNamespace(ctx)
	}
	t := view.Table{Columns: []view.Column{
		{Name: "App", Role: view.RoleTitle}, status("Sync"), status("Health"), {Name: "Operation", Kind: view.KindStatus, Priority: 2},
		{Name: "Ended", Kind: view.KindTimestamp, Priority: 4}, {Name: "Revision", Priority: 3}, {Name: "Project", Priority: 5},
		{Name: "Destination", Priority: 6},
	}}
	for _, a := range apps {
		phase, ended := "", time.Time{}
		if op := a.Status.OperationState; op != nil {
			phase, ended = op.Phase, op.FinishedAt
		}
		t.Add(view.Plain(a.named(own)),
			view.Status(syncWord(a.Status.Sync.Status), syncGrade(a.Status.Sync.Status)),
			view.Status(plain(a.Status.Health.Status), a.healthGrade()),
			view.Status(plain(phase), operationGrade(phase)),
			stampCell(ended),
			view.Plain(shortRevision(a.Status.Sync.Revision)),
			view.Plain(plain(a.Spec.Project)),
			view.Plain(a.Spec.Destination.String()))
	}
	if total > len(t.Rows) {
		return partial(t, total, "application", req.Surface()), nil
	}
	return finish(t, empty), nil
}

// deploymentsShown is how many of an application's last deployments its page has.
const deploymentsShown = 5

func appShowCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.app.show",
		Title:    "Application",
		Summary:  "One application: how it stands against git, why it is unhealthy, how its last sync ended and what was deployed before",
		Keywords: []string{"gitops", "drift", "outofsync", "degraded", "history"},
		Examples: []plugin.Example{{Title: "why an application is not healthy", Inputs: map[string]any{"app": "guestbook"}}},
		Description: "Its sources and the revision each was compared at, its destination, sync policy and options, its health, the last " +
			"operation and what it ended with, and the ApplicationSet that generated it. Then what Argo CD has to say of it " +
			"(`conditions`), the resources that are not in sync or not healthy, and its last five deployments.\n\nWhat it is " +
			"rendered with — Helm parameters and values, a plugin's variables, Kustomize patches — is said by its count and never " +
			"shown: people keep passwords there. It is taken out of Argo CD's own messages too, which quote it, so `<hidden>` in one " +
			"stands where a value of the application was, an ordinary word as well as a password. What a chart made of a value first, a hash " +
			"of it for one, cannot be told from another word. The value of a manifest that Kubernetes refused is `<hidden>` for an agent too, which " +
			"`argocd.app.diff` shows behind its grant; one that a chart or a webhook writes in words of its own cannot be told, and is not hidden. A message is cut at 8 KiB, and hidden whole in an application with more in it " +
			"than is looked through, 16 MiB. One request.",
		Agent: "`summary` (sync, health, sources with revisions, sync policy, last operation and its message, ApplicationSet), " +
			"`conditions` (why a comparison failed), `resources` (only those not in sync or not healthy; argocd.resource.list has " +
			"all), `deployments` (the last five). Parameters and values are counted, never shown, and are `<hidden>` in a message. So is a value of a manifest that was refused: argocd.app.diff, with a grant " +
			"naming the application, shows the manifest.",
		Actions: appKeys(plugin.ActionSelf),
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withApp(ctx, req, showApp)
		},
	}, appField())
}

func showApp(ctx context.Context, s *session, ref appRef, a appRep) (view.View, error) {
	page := plugin.NewPage(ctx, s.req)
	page.PutAs("summary", "Summary", a.summary(ref))
	if len(a.Status.Conditions) > 0 {
		t := view.Table{Columns: []view.Column{status("Condition"), {Name: "Message", Role: view.RoleTitle},
			{Name: "Since", Kind: view.KindTimestamp}}}
		for _, c := range a.Status.Conditions {
			t.Add(view.Status(plain(c.Type), conditionGrade(c.Type)), view.Plain(a.said(c.Message)), stampCell(c.At))
		}
		page.PutAs("conditions", "Conditions", finish(t, ""))
	}
	odd := slices.DeleteFunc(slices.Clone(a.Status.Resources), resourceRep.fine)
	empty := "all " + format.CountOf(len(a.Status.Resources), "resource") + " in sync, and none unhealthy"
	if len(a.Status.Resources) == 0 {
		empty = "Argo CD knows of no resource of it"
	}
	page.PutAs("resources", "Resources that need a look", finish(a.resourceTable(odd), empty))
	page.PutAs("deployments", "Last deployments", a.deployments())
	out := page.View()
	out.Warnings = a.inPart(out.Warnings, s.req.Surface())
	return out, nil
}

// conditionGrade is a condition's: Argo CD names an error's type …Error and a
// warning's …Warning.
func conditionGrade(kind string) view.Grade {
	if strings.HasSuffix(kind, "Error") {
		return view.GradeFail
	}
	return view.GradeWarn
}

func (a appRep) summary(ref appRef) view.KeyValue {
	health := view.Pair{Key: "health", Value: plain(a.Status.Health.Status), Status: a.healthGrade()}
	if m := a.said(a.Status.Health.Message); m != "" {
		health.Value += " — " + m
	}
	pairs := []view.Pair{
		named("app", ref.String()),
		{Key: "sync", Value: syncWord(a.Status.Sync.Status), Status: syncGrade(a.Status.Sync.Status)},
		health,
	}
	if a.Metadata.DeletionAt != nil {
		pairs = append(pairs, view.Pair{Key: "deletion", Value: "being deleted, since " + a.Metadata.DeletionAt.UTC().Format(time.RFC3339),
			Status: view.GradeWarn})
	}
	pairs = append(pairs, a.operation()...)
	if !a.Status.ReconciledAt.IsZero() {
		pairs = append(pairs, named("compared", format.Ago(a.Status.ReconciledAt)))
	}
	pairs = append(pairs, a.sourceLines()...)
	pairs = append(pairs, named("destination", a.Spec.Destination.String()), named("project", plain(a.Spec.Project)),
		named("sync policy", a.policy()))
	if options := a.Spec.SyncPolicy.SyncOptions; len(options) > 0 {
		pairs = append(pairs, named("sync options", plain(strings.Join(options, ", "))))
	}
	for _, o := range a.Metadata.OwnerReferences {
		pairs = append(pairs, named("generated by", plain(o.Kind)+" "+plain(o.Name)))
	}
	return view.KeyValue{Pairs: pairs}
}

// operation is the last thing Argo CD was asked to do with the application, and
// how it went.
func (a appRep) operation() []view.Pair {
	op := a.Status.OperationState
	if op == nil {
		if a.Operation != nil {
			return []view.Pair{{Key: "operation", Value: "asked for, not begun", Status: view.GradeRunning}}
		}
		return []view.Pair{named("operation", "none: it was never synced")}
	}
	line := plain(op.Phase)
	switch {
	case !op.FinishedAt.IsZero():
		line += " " + format.Ago(op.FinishedAt)
	case !op.StartedAt.IsZero():
		line += ", begun " + format.Ago(op.StartedAt)
	}
	if by := op.Operation.InitiatedBy.String(); by != "" {
		line += ", by " + by
	}
	pairs := []view.Pair{{Key: "operation", Value: line, Status: operationGrade(op.Phase)}}
	if m := a.said(op.Message); m != "" {
		pairs = append(pairs, named("message", m))
	}
	return pairs
}

func (a appRep) policy() string {
	if !a.automated() {
		return "by hand"
	}
	auto := a.Spec.SyncPolicy.Automated
	line := "automated"
	if a.prunes() {
		line += ", removing what git no longer has"
	}
	if auto.SelfHeal {
		line += ", undoing what is changed in the cluster"
	}
	return line
}

// deployments are the last of the history, which Argo CD keeps oldest first.
func (a appRep) deployments() view.Table {
	t := view.Table{Columns: []view.Column{{Name: "ID", Kind: view.KindNumber, Role: view.RoleID}, {Name: "Revision", Role: view.RoleTitle},
		{Name: "Deployed", Kind: view.KindTimestamp}, col("By")}}
	last := slices.Clone(a.Status.History)
	slices.Reverse(last)
	for _, d := range last[:min(len(last), deploymentsShown)] {
		t.Add(view.Count(d.ID), view.Plain(revisions(d.Revision, d.Revisions)), stampCell(d.DeployedAt), view.Plain(d.InitiatedBy.String()))
	}
	return finish(t, "never deployed")
}

// --- resources ---

func resourceListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.resource.list",
		Title:    "Resources",
		Summary:  "Every resource of one application, with its sync, its health and why it is not healthy",
		Keywords: []string{"manifest", "drift", "outofsync", "degraded", "prune"},
		Examples: []plugin.Example{
			{Title: "the resources of an application that ask for a look", Inputs: map[string]any{"app": "guestbook", "unhealthy": true}},
		},
		Description: "The resources git declares and the ones it no longer does, the worst first, as of the last comparison. One to be " +
			"pruned says so: it is in the cluster and not in git, and a sync asked for here leaves it. The wave is the order a sync " +
			"applies them in. A kind Argo CD has no health of has none here. What a resource makes in turn, a Deployment's pods, is " +
			"`kube.pod.list`'s to say.",
		Agent: "Kind, namespace, name, sync, health with its message, and sync wave of each resource, worst first. `unhealthy` keeps " +
			"those out of sync or not healthy.",
		Actions: []plugin.Action{{Key: "d", Label: "diff", Target: "argocd.app.diff", Source: plugin.ActionRow, Bare: true,
			Seed: map[string]string{"app": plugin.FromPage, "kind": "Kind", "name": "Name"}}},
		Toggles: onlyUnhealthy(),
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
			return withApp(ctx, req, func(_ context.Context, _ *session, _ appRef, a appRep) (view.View, error) {
				resources := a.Status.Resources
				empty := "Argo CD knows of no resource of it"
				if n := len(resources); req.Bool("unhealthy") && n > 0 {
					resources = slices.DeleteFunc(slices.Clone(resources), resourceRep.fine)
					empty = "every resource is in sync, and none is unhealthy (" + strconv.Itoa(n) + " checked)"
				}
				t := finish(a.resourceTable(resources), empty)
				if a.uncompared() {
					t.Warnings = append(t.Warnings, a.notCompared(req.Surface()))
				}
				t.Warnings = a.inPart(t.Warnings, req.Surface())
				return t, nil
			})
		},
	}, appField(), unhealthyField("resources"))
}

// notCompared says that what is drawn of an application is not how it stands, with
// Argo CD's own reason for it.
func (a appRep) notCompared(sf plugin.Surface) view.Error {
	why := "it has not looked yet"
	for _, c := range a.Status.Conditions {
		if conditionGrade(c.Type) == view.GradeFail {
			why = format.Clip(a.said(c.Message), 400)
			break
		}
	}
	return view.Error{
		Code:    "argocd.app.uncompared",
		Message: "Argo CD could not compare the application with git: " + why,
		Hint:    "once that is put right, " + sf.CapabilityName("argocd.app.refresh") + " has it look again",
	}
}

// resourceTable is resources, the worst first.
func (a appRep) resourceTable(resources []resourceRep) view.Table {
	resources = slices.Clone(resources)
	rank := func(r resourceRep) int {
		for i, is := range []bool{r.health().Status == degraded, r.health().Status == missing, r.Status != inSync && !r.Hook, !r.fine()} {
			if is {
				return i
			}
		}
		return 100
	}
	slices.SortStableFunc(resources, func(a, b resourceRep) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.Kind, b.Kind), strings.Compare(a.Namespace, b.Namespace),
			strings.Compare(a.Name, b.Name))
	})
	t := view.Table{Columns: []view.Column{col("Kind"), {Name: "Namespace", Priority: 3}, {Name: "Name", Role: view.RoleTitle}, status("Sync"),
		status("Health"), {Name: "Message", Priority: 2}, {Name: "Wave", Kind: view.KindNumber, Priority: 4}}}
	for _, r := range resources {
		h := r.health()
		t.Add(view.Plain(plain(r.Kind)), view.Plain(plain(r.Namespace)), view.Plain(plain(r.Name)),
			r.syncCell(), view.Status(plain(h.Status), healthGrade(h.Status)),
			view.Plain(a.said(h.Message)), waveCell(r))
	}
	return t
}

// waveCell is the wave of a resource that states one: the rest are all in the
// first, 0.
func waveCell(r resourceRep) view.Cell {
	if r.SyncWave == 0 {
		return view.Plain("")
	}
	return view.Count(r.SyncWave)
}

// --- clusters and repositories ---

type connectionRep struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// connected and failed are Argo CD's words for a connection it made and one it
// could not. A third, Unknown, is a cluster nothing is deployed to, which it does
// not watch.
const (
	connected = "Successful"
	failed    = "Failed"
)

func connectionGrade(c connectionRep) view.Grade {
	switch c.Status {
	case connected:
		return view.GradeOK
	case failed:
		return view.GradeFail
	}
	return view.GradeInfo
}

type clusterRep struct {
	Name            string        `json:"name"`
	Server          string        `json:"server"`
	Project         string        `json:"project"`
	ServerVersion   string        `json:"serverVersion"`
	ConnectionState connectionRep `json:"connectionState"`
	Info            struct {
		ServerVersion     string `json:"serverVersion"`
		ApplicationsCount int64  `json:"applicationsCount"`
	} `json:"info"`

	held []*withheld
}

func (c *clusterRep) UnmarshalJSON(raw []byte) (err error) {
	type plain clusterRep
	c.held, err = decode(raw, (*plain)(c), answeredCluster)
	return err
}

func clusterListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.cluster.list",
		Title:    "Clusters",
		Summary:  "The clusters Argo CD deploys to, with their version, whether it reaches them and how many applications each has",
		Keywords: []string{"destination", "kubernetes", "connection"},
		Description: "The ones it does not reach come first, with its reason. A cluster no application is deployed to is not watched, so its " +
			"connection is `Unknown`, which is no fault. Argo CD leaves out what the token may not read and does not say so.",
		Agent: "Server, Kubernetes version, connection with its message and application count of each. A connection of Unknown is a " +
			"cluster with no application, which is no fault.",
		Run: runClusterList,
	})
}

func (s *session) clusters(ctx context.Context) ([]clusterRep, *view.Error) {
	var list struct {
		Items []clusterRep `json:"items"`
	}
	verr := s.get(ctx, "clusters", nil, &list)
	return list.Items, verr
}

func runClusterList(ctx context.Context, req plugin.Request) (view.View, error) {
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	clusters, verr := s.clusters(ctx)
	if verr != nil {
		return nil, verr
	}
	slices.SortStableFunc(clusters, func(a, b clusterRep) int {
		return cmp.Or(failedFirst(a.ConnectionState, b.ConnectionState), strings.Compare(a.Name, b.Name))
	})
	t := view.Table{Columns: []view.Column{{Name: "Cluster", Role: view.RoleTitle}, {Name: "Server", Priority: 2}, {Name: "Version", Priority: 3},
		status("Connection"), {Name: "Message", Priority: 1}, {Name: "Apps", Kind: view.KindNumber}}}
	for _, c := range clusters {
		t.Add(view.Plain(plain(c.Name)), view.Plain(address(c.Server)), view.Plain(plain(cmp.Or(c.Info.ServerVersion, c.ServerVersion))),
			view.Status(plain(c.ConnectionState.Status), connectionGrade(c.ConnectionState)), view.Plain(said(c.ConnectionState.Message, slices.Concat(s.held, c.held)...)),
			view.Count(c.Info.ApplicationsCount))
	}
	return finish(t, "no cluster the token may read"), nil
}

func failedFirst(a, b connectionRep) int {
	rank := func(c connectionRep) int {
		if c.Status == failed {
			return 0
		}
		return 1
	}
	return cmp.Compare(rank(a), rank(b))
}

type repoRep struct {
	Repo            string        `json:"repo"`
	Name            string        `json:"name"`
	Type            string        `json:"type"`
	Project         string        `json:"project"`
	ConnectionState connectionRep `json:"connectionState"`

	held []*withheld
}

func (r *repoRep) UnmarshalJSON(raw []byte) (err error) {
	type plain repoRep
	r.held, err = decode(raw, (*plain)(r), answeredRepository)
	return err
}

func repoListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.repo.list",
		Title:    "Repositories",
		Summary:  "The repositories Argo CD deploys from, and whether it can read each",
		Keywords: []string{"repository", "git", "helm", "oci", "connection"},
		Description: "The ones it cannot read come first, with its reason. An address is written without the user, the password and the query " +
			"it may hold. Argo CD tries a git repository's HEAD, so one whose default branch is missing is said to fail while the " +
			"branches applications track still deploy. It lists those configured in it, not a public one an application merely names, " +
			"and leaves out what the token may not read without saying so.",
		Agent: "Address without credentials, type, project, and connection with its message of each repository configured in Argo CD.",
		Run:   runRepoList,
	})
}

func (s *session) repos(ctx context.Context) ([]repoRep, *view.Error) {
	var list struct {
		Items []repoRep `json:"items"`
	}
	verr := s.get(ctx, "repositories", nil, &list)
	return list.Items, verr
}

func runRepoList(ctx context.Context, req plugin.Request) (view.View, error) {
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	repos, verr := s.repos(ctx)
	if verr != nil {
		return nil, verr
	}
	slices.SortStableFunc(repos, func(a, b repoRep) int {
		return cmp.Or(failedFirst(a.ConnectionState, b.ConnectionState), strings.Compare(address(a.Repo), address(b.Repo)))
	})
	t := view.Table{Columns: []view.Column{{Name: "Repository", Role: view.RoleTitle}, col("Type"), {Name: "Project", Priority: 3},
		status("Connection"), {Name: "Message", Priority: 1}}}
	for _, r := range repos {
		t.Add(view.Plain(address(r.Repo)), view.Plain(plain(cmp.Or(r.Type, "git"))), view.Plain(plain(r.Project)),
			view.Status(plain(r.ConnectionState.Status), connectionGrade(r.ConnectionState)), view.Plain(said(r.ConnectionState.Message, slices.Concat(s.held, r.held)...)))
	}
	return finish(t, "no repository the token may read"), nil
}
