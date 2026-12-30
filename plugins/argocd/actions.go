package main

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The two that change something name an application and nothing else. What is
// deployed is what the application tracks in git, as it is written there: a
// revision, an option, or a list of resources of the caller's would deploy
// something nobody reviewed, and a prune, a force or a replace removes what a
// grant naming the application says nothing of.

func appRefreshCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.app.refresh",
		Title:    "Refresh",
		Summary:  "Have Argo CD compare one application with git again, now",
		Keywords: []string{"reconcile", "drift"},
		Examples: []plugin.Example{{Title: "look at git again after a push", Inputs: map[string]any{"app": "guestbook"}}},
		Description: "Argo CD compares every few minutes, or when git tells it to; this asks for it now, waits for it, and answers with how the " +
			"application stands. `hard` renders the manifests again too, which a chart or a plugin that reads something beside git " +
			"needs.\n\n**Behind a grant naming the application**: where its sync is automated, what differs is then deployed, and " +
			"what git no longer has removed if its policy prunes. A dry run says which it is, and names what would go.",
		Agent: "Compares the application with git again and returns its sync, health and revision. With automated sync, what differs is " +
			"then deployed, and what git no longer has removed where it prunes. `hard` also drops the cached manifests. Needs a grant naming the application.",
		// Not Idempotent: each call reads git anew, and what is there by then may be
		// deployed.
		Safety:     plugin.Write,
		Idempotent: false,
		NeedsGrant: true,
		Scope:      "app",
		Flash:      true,
		Run:        runAppRefresh,
	}, appField(), plugin.Field{Name: "hard", Type: plugin.Bool, Help: "render the manifests again too, in place of the ones Argo CD keeps"})
}

func appSyncCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.app.sync",
		Title:    "Sync",
		Summary:  "Deploy what git says of one application",
		Keywords: []string{"apply", "gitops", "rollout"},
		Examples: []plugin.Example{{Title: "deploy what git says", Inputs: map[string]any{"app": "guestbook"}}},
		Description: "Applies every resource the application declares, at the newest commit of what it tracks, with the options it states of " +
			"its own, and runs its hooks. It starts the sync and does not wait for its end, which `argocd.app.show` tells.\n\nIt " +
			"removes nothing: a resource git no longer has is left, and named, though the application's own automated policy may prune it " +
			"afterwards. It cannot be asked to prune, to force, to replace, to " +
			"skip a hook or to deploy another revision. An application that replaces or forces by its own sync options still does.\n\n" +
			"Refused while an operation runs, while a sync window is closed, when the application is in sync already, and when Argo CD " +
			"could not compare it, since nobody can say then what would be deployed. A dry run names what a sync would touch, and the namespace " +
			"it would make, from reads alone.\n\n**Behind a grant naming the application**: it changes what runs.",
		Agent: "Starts a sync to what git says and returns at once; argocd.app.show says how it ended. Never prunes, forces or takes a " +
			"revision; resources git no longer has are left and named. Refused when already in sync, while an operation runs or a sync " +
			"window is closed. Needs a grant naming the application.",
		// Not Idempotent: git may have moved between two calls, and each runs the
		// application's hooks.
		Safety:     plugin.Write,
		Idempotent: false,
		NeedsGrant: true,
		Scope:      "app",
		Flash:      true,
		Run:        runAppSync,
	}, appField())
}

// runAppRefresh reads the application before it asks for anything: that it is the
// one named, and which values a refusal must not repeat, is known then.
func runAppRefresh(ctx context.Context, req plugin.Request) (view.View, error) {
	return withApp(ctx, req, func(ctx context.Context, s *session, ref appRef, a appRep) (view.View, error) {
		if req.DryRun {
			return a.standing(named("would compare with git", ref.String()), req.Surface()), nil
		}
		q := ref.query()
		q.Set("refresh", "normal")
		if req.Bool("hard") {
			q.Set("refresh", "hard")
		}
		ctx, cancel := context.WithTimeout(ctx, refreshWait)
		defer cancel()
		var now appRep
		if verr := s.send(ctx, http.MethodGet, "/api/v1/"+ref.path(""), q, nil, &now); verr != nil {
			if verr.Code == "argocd.timeout" {
				return nil, view.Errorf("argocd.refresh.unfinished", "Argo CD was asked to compare %s with git, and had not done so within %s",
					ref, format.Duration(refreshWait)).
					WithHint(req.Surface().CapabilityName("argocd.app.show") + " says when it was last compared")
			}
			return nil, verr
		}
		if verr := s.keep(ref, &now); verr != nil {
			return nil, verr
		}
		return now.standing(named("compared with git", ref.String()), req.Surface()), nil
	})
}

// standing is how the application stands in a few lines behind first, and what Argo CD
// does by itself with what differs.
func (a appRep) standing(first view.Pair, sf plugin.Surface) view.KeyValue {
	pairs := []view.Pair{
		first,
		{Key: "sync", Value: syncWord(a.Status.Sync.Status), Status: syncGrade(a.Status.Sync.Status)},
		{Key: "health", Value: plain(a.Status.Health.Status), Status: a.healthGrade()},
	}
	if at := revisions(a.Status.Sync.Revision, a.Status.Sync.Revisions); at != "" {
		pairs = append(pairs, named("revision", at))
	}
	for _, c := range a.Status.Conditions {
		pairs = append(pairs, view.Pair{Key: "condition", Value: plain(c.Type) + ": " + format.Clip(a.said(c.Message), 400), Status: conditionGrade(c.Type)})
	}
	if a.automated() {
		then := "its sync is automated: Argo CD deploys what differs"
		if a.prunes() {
			then += ", and removes what git no longer has"
			if _, left := a.divided(); len(left) > 0 {
				then += ": " + strings.Join(left, ", ")
			}
		}
		pairs = append(pairs, named("then", then))
	}
	return view.KeyValue{Pairs: pairs, Warnings: a.inPart(nil, sf)}
}

func windowRefusal(sf plugin.Surface) *view.Error {
	return view.Errorf("argocd.sync.window", "a sync window of the project keeps the application from being synced now").
		WithHint("the project's sync windows say when, and whether a sync by hand is let through; Argo CD's administrator changes them, and " +
			sf.CapabilityName("argocd.app.diff") + " says meanwhile what waits")
}

func runningRefusal(sf plugin.Surface) *view.Error {
	return view.Errorf("argocd.sync.running", "an operation is under way on the application already").
		WithHint(sf.CapabilityName("argocd.app.show") + " says how far it is; ask again once it has ended")
}

// whatOfLeft is what becomes of a resource a sync asked for here leaves.
func (a appRep) whatOfLeft() string {
	if a.prunes() {
		return "this sync leaves it: the application's automated policy may remove it afterwards"
	}
	return "nothing is removed"
}

// divided is what a sync has something to do about, and what is in the cluster
// and not in git any more, which it leaves.
func (a appRep) divided() (changed []resourceRep, left []string) {
	for _, r := range a.Status.Resources {
		switch {
		case r.Hook:
		case r.RequiresPruning:
			left = append(left, r.title())
		case r.Status != inSync:
			changed = append(changed, r)
		}
	}
	return changed, left
}

// refuseSync says why the application is not to be synced now, from what was read
// of it. Argo CD would take most of these, do nothing or fail, and answer as if it
// had begun.
func (a appRep) refuseSync(sf plugin.Surface) *view.Error {
	refresh := sf.CapabilityName("argocd.app.refresh")
	changed, left := a.divided()
	switch {
	case a.busy():
		return runningRefusal(sf)
	case a.uncompared():
		why := a.notCompared(sf)
		return &why
	case a.Status.Sync.Status == inSync:
		return view.Errorf("argocd.sync.nothing", "the application is in sync with git already, as of %s: there is nothing to deploy",
			format.Ago(a.Status.ReconciledAt)).
			WithHint(refresh + " compares it with git again, for a commit Argo CD has not seen yet")
	case len(changed) == 0 && len(left) > 0:
		return view.Errorf("argocd.sync.leftover", "everything git says is deployed: what is out of sync is %s git no longer has, %s",
			format.CountOf(len(left), "resource"), strings.Join(left, ", ")).
			WithHint("this plugin removes nothing: pruning is done in Argo CD")
	}
	return nil
}

func runAppSync(ctx context.Context, req plugin.Request) (view.View, error) {
	return withApp(ctx, req, func(ctx context.Context, s *session, ref appRef, a appRep) (view.View, error) {
		sf := req.Surface()
		if verr := a.refuseSync(sf); verr != nil {
			return nil, verr
		}
		var windows struct {
			CanSync *bool `json:"canSync"`
		}
		if verr := s.get(ctx, ref.path("/syncwindows"), ref.query(), &windows); verr != nil {
			return nil, verr
		}
		// Left out where it is false by a server that leaves out what is empty.
		if windows.CanSync == nil || !*windows.CanSync {
			return nil, windowRefusal(sf)
		}
		if req.DryRun {
			return s.previewSync(ctx, ref, a)
		}
		// Nothing beside the name. Prune is said to be false, which it is unsaid, for
		// whoever reads the request; the options are the application's own as long as
		// the request has none.
		body, err := json.Marshal(struct {
			Name         string `json:"name"`
			AppNamespace string `json:"appNamespace,omitempty"`
			Prune        bool   `json:"prune"`
		}{ref.name, ref.namespace, false})
		if err != nil {
			return nil, view.Errorf("argocd.request.failed", "%v", err)
		}
		ctx, cancel := context.WithTimeout(ctx, requestTimeout)
		defer cancel()
		var begun appRep
		if verr := s.send(ctx, http.MethodPost, "/api/v1/"+ref.path("/sync"), nil, body, &begun); verr != nil {
			return nil, verr
		}
		// The application is answered with the operation it was given. Without one
		// nothing says that Argo CD took it.
		if verr := s.keep(ref, &begun); verr != nil || !begun.busy() {
			return nil, view.Errorf("argocd.sync.unconfirmed", "%s took the request and did not say that a sync of %s began", s.reached(), ref).
				WithHint(sf.CapabilityName("argocd.app.show") + " says whether one did")
		}
		changed, left := a.divided()
		pairs := []view.Pair{named("sync started", ref.String())}
		if op := begun.Operation; op != nil {
			if at := revisions(op.Sync.Revision, op.Sync.Revisions); at != "" {
				pairs = append(pairs, named("revision", at))
			}
		}
		pairs = append(pairs, named("changes", format.CountOf(len(changed), "resource")))
		if len(left) > 0 {
			pairs = append(pairs, named("left", strings.Join(left, ", ")+": git no longer has it, and "+a.whatOfLeft()))
		}
		follow := append([]plugin.Arg{{Name: "app", Value: ref.String(), Positional: true}}, service.ReachArgs(req)...)
		return view.KeyValue{Pairs: append(pairs, named("follow", sf.Call("argocd.app.show", follow...)))}, nil
	})
}

// ownOptions is the annotation a resource states sync options of its own in.
const ownOptions = "argocd.argoproj.io/sync-options"

// drastic is which of the options replace or delete what runs, rather than
// changing it.
func drastic(options []string) []string {
	var out []string
	for _, o := range options {
		o = strings.TrimSpace(o)
		if strings.EqualFold(o, "Replace=true") || strings.EqualFold(o, "Force=true") {
			out = append(out, o)
		}
	}
	return out
}

// object is what tells a resource of an application from every other: two kinds of
// one name are told apart by their group alone.
type object struct{ group, kind, namespace, name string }

// statedOptions is which of the managed resources state such an option of their
// own.
func statedOptions(managed []managedRep) map[object][]string {
	out := map[object][]string{}
	for _, m := range managed {
		var target struct {
			Metadata struct {
				Annotations map[string]string `json:"annotations"`
			} `json:"metadata"`
		}
		if json.Unmarshal([]byte(m.Target), &target) == nil {
			out[object{m.Group, m.Kind, m.Namespace, m.Name}] = drastic(strings.Split(target.Metadata.Annotations[ownOptions], ","))
		}
	}
	return out
}

// touched is every resource a sync does something to that has an effect, and the
// one it leaves, and how many it only applies again as they are. One that states
// Replace or Force is replaced by every sync, in sync or not, unless the
// application has what is in sync left alone.
func (a appRep) touched(stated map[object][]string) (t view.Table, unchanged int) {
	t.Columns = []view.Column{col("Kind"), {Name: "Namespace", Priority: 3}, {Name: "Name", Role: view.RoleTitle}, col("Would be"),
		{Name: "Wave", Kind: view.KindNumber, Priority: 4}}
	for _, r := range a.Status.Resources {
		would, options := "changed", stated[object{r.Group, r.Kind, r.Namespace, r.Name}]
		switch {
		case r.Hook:
			would = "run: a hook"
		case r.RequiresPruning:
			would = "left: git no longer has it"
			if a.prunes() {
				would += "; the automated policy may remove it afterwards"
			}
		case r.health().Status == missing:
			would = "created"
		case r.Status == inSync && a.leavesInSync():
			continue
		case len(options) > 0:
			would = "replaced: it states " + strings.Join(options, ", ")
		case r.Status == inSync:
			unchanged++
			continue
		}
		t.Add(view.Plain(plain(r.Kind)), view.Plain(plain(r.Namespace)), view.Plain(plain(r.Name)), view.Plain(would), waveCell(r))
	}
	return finish(t, "every resource is applied again as it is"), unchanged
}

// namespaceMade is what a sync does to the namespace of the destination, "" where
// the application does not ask for one. It is no resource of the application, so
// nothing else names it.
func (a appRep) namespaceMade() string {
	if !slices.Contains(a.Spec.SyncPolicy.SyncOptions, "CreateNamespace=true") || a.Spec.Destination.Namespace == "" {
		return ""
	}
	out := plain(a.Spec.Destination.Namespace) + ", where it is missing"
	meta := a.Spec.SyncPolicy.Namespace
	if meta == nil {
		return out
	}
	if len(meta.Labels) > 0 {
		var set []string
		for _, key := range slices.Sorted(maps.Keys(meta.Labels)) {
			set = append(set, plain(key)+"="+plain(meta.Labels[key]))
		}
		out += "; labelled " + strings.Join(set, ", ") + " in any case"
	}
	if n := len(meta.Annotations); n > 0 {
		out += "; given " + format.CountOf(n, "annotation")
	}
	return out
}

// leavesInSync reports whether a sync applies only what is out of sync, by the
// application's own option. Argo CD compares it to the letter.
func (a appRep) leavesInSync() bool {
	return slices.Contains(a.Spec.SyncPolicy.SyncOptions, "ApplyOutOfSyncOnly=true")
}

// mayBeSynced is where Argo CD says whether the token may sync the application.
// RBAC names one by its project, and by its namespace too when that is not Argo
// CD's own, whether or not the call said it. The reference is the call's: the
// project alone is the answer's word, and one that is no name is not asked about.
func (a appRep) mayBeSynced(ref appRef) (string, bool) {
	project := cmp.Or(a.Spec.Project, "default")
	if !objectName.MatchString(project) {
		return "", false
	}
	path := "account/can-i/applications/sync/" + url.PathEscape(project) + "/"
	if ref.namespace != "" && ref.namespace != a.Status.ControllerNamespace {
		path += url.PathEscape(ref.namespace) + "/"
	}
	return path + url.PathEscape(ref.name), true
}

// previewSync is what a sync would do, from reads alone. Argo CD has a dry run of
// its own, which is an operation as any other: it is written into the
// application, and stands there as the last one it had.
func (s *session) previewSync(ctx context.Context, ref appRef, a appRep) (view.View, error) {
	var may struct {
		Value string `json:"value"`
	}
	if path, ok := a.mayBeSynced(ref); ok {
		if verr := s.get(ctx, path, nil, &may); verr == nil && may.Value == "no" {
			return nil, view.Errorf("argocd.denied", "the token may read the application and not sync it").
				WithHint("the token's account or project role needs `applications, sync` in Argo CD's RBAC, argocd-rbac-cm or the project's roles")
		}
	}
	managed, verr := s.managed(ctx, ref, "", "")
	if verr != nil {
		return nil, verr
	}
	t, unchanged := a.touched(statedOptions(managed))
	changed, left := a.divided()
	pairs := []view.Pair{
		named("would sync", ref.String()),
		named("revision", revisions(a.Status.Sync.Revision, a.Status.Sync.Revisions)+", compared "+format.Ago(a.Status.ReconciledAt)+
			"; a commit made since is deployed in its place"),
	}
	pairs = append(pairs, a.sourceLines()...)
	pairs = append(pairs, named("destination", a.Spec.Destination.String()), named("changes", format.CountOf(len(changed), "resource")))
	if a.leavesInSync() {
		pairs = append(pairs, named("untouched", "what is in sync: the application states ApplyOutOfSyncOnly=true"))
	}
	if unchanged > 0 {
		pairs = append(pairs, named("applied again", format.CountOf(unchanged, "resource")+" in sync already"))
	}
	if made := a.namespaceMade(); made != "" {
		pairs = append(pairs, named("creates namespace", made))
	}
	if len(left) > 0 {
		pairs = append(pairs, named("left", format.CountOf(len(left), "resource")+" git no longer has; "+a.whatOfLeft()))
	}
	if options := drastic(a.Spec.SyncPolicy.SyncOptions); len(options) > 0 {
		what := "every resource"
		if a.leavesInSync() {
			what = "every resource that differs"
		}
		pairs = append(pairs, view.Pair{Key: "replaces", Value: what + ": the application states " + strings.Join(options, ", "), Status: view.GradeWarn})
	}
	pairs = append(pairs, named("hooks", "any git declares run too; Argo CD names one only once it ran"))
	page := plugin.NewPage(ctx, s.req)
	page.PutAs("summary", "What a sync would do", view.KeyValue{Pairs: pairs})
	page.PutAs("resources", "Resources", t)
	return page.View(), nil
}
