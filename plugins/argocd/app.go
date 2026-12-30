package main

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// appRep is an application as Argo CD answers it, of what is drawn here. Its
// annotations are left where they are: kubectl keeps the whole of the manifest in
// one, parameters and all.
type appRep struct {
	Metadata struct {
		Name            string     `json:"name"`
		Namespace       string     `json:"namespace"`
		DeletionAt      *time.Time `json:"deletionTimestamp"`
		OwnerReferences []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"ownerReferences"`
	} `json:"metadata"`
	Spec struct {
		Project     string      `json:"project"`
		Destination destination `json:"destination"`
		Source      *sourceRep  `json:"source"`
		Sources     []sourceRep `json:"sources"`
		// SourceHydrator is in place of either where Argo CD renders the manifests into
		// a branch of their own, which is what it deploys.
		SourceHydrator *struct {
			Dry struct {
				RepoURL string `json:"repoURL"`
			} `json:"drySource"`
			Sync struct {
				RepoURL string `json:"repoURL"`
				Path    string `json:"path"`
				Branch  string `json:"targetBranch"`
			} `json:"syncSource"`
		} `json:"sourceHydrator"`
		SyncPolicy struct {
			Automated *struct {
				Enabled  *bool `json:"enabled"`
				Prune    bool  `json:"prune"`
				SelfHeal bool  `json:"selfHeal"`
			} `json:"automated"`
			SyncOptions []string `json:"syncOptions"`
			Namespace   *struct {
				Labels      map[string]string          `json:"labels"`
				Annotations map[string]json.RawMessage `json:"annotations"`
			} `json:"managedNamespaceMetadata"`
		} `json:"syncPolicy"`
	} `json:"spec"`
	// What was asked for and the controller has not begun: a moment later it is
	// Status.OperationState.
	Operation *struct {
		Sync struct {
			Revision  string   `json:"revision"`
			Revisions []string `json:"revisions"`
		} `json:"sync"`
	} `json:"operation"`
	Status struct {
		Sync struct {
			Status    string   `json:"status"`
			Revision  string   `json:"revision"`
			Revisions []string `json:"revisions"`
		} `json:"sync"`
		Health     healthRep `json:"health"`
		Conditions []struct {
			Type    string    `json:"type"`
			Message string    `json:"message"`
			At      time.Time `json:"lastTransitionTime"`
		} `json:"conditions"`
		OperationState *operationRep   `json:"operationState"`
		History        []deploymentRep `json:"history"`
		Resources      []resourceRep   `json:"resources"`
		ReconciledAt   time.Time       `json:"reconciledAt"`
		// The namespace Argo CD runs in.
		ControllerNamespace string `json:"controllerNamespace"`
	} `json:"status"`

	held []*withheld
	// whole is that a person reads it, and short how many messages an agent was given
	// without what they repeat of a manifest.
	whole bool
	short *int
}

type healthRep struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

type destination struct {
	Server    string `json:"server"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

func (d destination) String() string {
	at := plain(d.Name)
	if at == "" {
		at = address(d.Server)
	}
	if d.Namespace != "" {
		at += " " + plain(d.Namespace)
	}
	return at
}

type operationRep struct {
	Phase      string    `json:"phase"`
	Message    string    `json:"message"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt"`
	Operation  struct {
		InitiatedBy initiator `json:"initiatedBy"`
	} `json:"operation"`
}

type initiator struct {
	Username  string `json:"username"`
	Automated bool   `json:"automated"`
}

func (i initiator) String() string {
	if i.Automated {
		return "automated sync"
	}
	return plain(i.Username)
}

type deploymentRep struct {
	ID          int64     `json:"id"`
	Revision    string    `json:"revision"`
	Revisions   []string  `json:"revisions"`
	DeployedAt  time.Time `json:"deployedAt"`
	InitiatedBy initiator `json:"initiatedBy"`
}

type resourceRep struct {
	Group           string     `json:"group"`
	Kind            string     `json:"kind"`
	Namespace       string     `json:"namespace"`
	Name            string     `json:"name"`
	Status          string     `json:"status"`
	Health          *healthRep `json:"health"`
	SyncWave        int64      `json:"syncWave"`
	Hook            bool       `json:"hook"`
	RequiresPruning bool       `json:"requiresPruning"`
}

func (r resourceRep) title() string { return titled(r.Namespace, r.Kind, r.Name) }

func (r resourceRep) health() healthRep {
	if r.Health == nil {
		return healthRep{}
	}
	return *r.Health
}

// fine is a resource with nothing to say of it: in sync, and healthy or of a kind
// that has no health. A hook is compared with nothing: once it ran, Argo CD says of
// it that it needs pruning, as it does of what git no longer has.
func (r resourceRep) fine() bool {
	h := r.health().Status
	return (r.Hook || r.Status == inSync) && (h == "" || h == healthy)
}

// syncCell is the resource's sync, a hook having none.
func (r resourceRep) syncCell() view.Cell {
	switch {
	case r.Hook:
		return view.Status("hook", view.GradePlain)
	case r.RequiresPruning:
		return view.Status(syncWord(r.Status)+", not in git", syncGrade(r.Status))
	}
	return view.Status(syncWord(r.Status), syncGrade(r.Status))
}

// sourceRep is where an application's manifests come from. What it is rendered
// with is read to be counted, never to be written.
type sourceRep struct {
	RepoURL        string `json:"repoURL"`
	Path           string `json:"path"`
	Chart          string `json:"chart"`
	Ref            string `json:"ref"`
	TargetRevision string `json:"targetRevision"`
	Helm           struct {
		Parameters   []json.RawMessage `json:"parameters"`
		Values       string            `json:"values"`
		ValuesObject json.RawMessage   `json:"valuesObject"`
	} `json:"helm"`
	Kustomize struct {
		Patches []json.RawMessage `json:"patches"`
	} `json:"kustomize"`
	Plugin struct {
		Env        []json.RawMessage `json:"env"`
		Parameters []json.RawMessage `json:"parameters"`
	} `json:"plugin"`
}

// line is the source on one line: the repository, what of it, at which revision
// and what that was when it was last compared, and how much it is rendered with.
func (s sourceRep) line(compared string) string {
	out := address(s.RepoURL)
	if s.Chart != "" {
		out += " · chart " + said(s.Chart)
	}
	if s.Path != "" {
		out += " · " + said(s.Path)
	}
	if s.Ref != "" {
		out += " · as $" + said(s.Ref)
	}
	out += " · at " + tracked(s.TargetRevision)
	if compared != "" && compared != s.TargetRevision {
		out += " (" + shortRevision(compared) + ")"
	}
	for _, n := range []struct {
		count int
		noun  string
	}{
		{len(s.Helm.Parameters), "Helm parameter"},
		{len(s.Kustomize.Patches), "patch"},
		{len(s.Plugin.Env), "plugin variable"},
		{len(s.Plugin.Parameters), "plugin parameter"},
	} {
		if n.count > 0 {
			out += " · " + format.CountOf(n.count, n.noun)
		}
	}
	if s.Helm.Values != "" || len(s.Helm.ValuesObject) > 0 {
		out += " · Helm values of its own"
	}
	return out
}

func tracked(revision string) string {
	if revision == "" {
		return "HEAD"
	}
	return said(revision)
}

// sources is every source, an application having either the one or the list.
func (a appRep) sources() []sourceRep {
	if len(a.Spec.Sources) > 0 {
		return a.Spec.Sources
	}
	if h := a.Spec.SourceHydrator; h != nil {
		return []sourceRep{{RepoURL: cmp.Or(h.Sync.RepoURL, h.Dry.RepoURL), Path: h.Sync.Path, TargetRevision: h.Sync.Branch}}
	}
	if a.Spec.Source != nil {
		return []sourceRep{*a.Spec.Source}
	}
	return nil
}

// sourceLines are the application's sources, one line each, numbered as its list
// has them.
func (a appRep) sourceLines() []view.Pair {
	sources := a.sources()
	pairs := make([]view.Pair, 0, len(sources))
	for i, src := range sources {
		key, compared := "source", a.Status.Sync.Revision
		if len(a.Spec.Sources) > 0 {
			key += " " + strconv.Itoa(i+1)
			compared = ""
			if i < len(a.Status.Sync.Revisions) {
				compared = a.Status.Sync.Revisions[i]
			}
		}
		pairs = append(pairs, named(key, src.line(compared)))
	}
	return pairs
}

// UnmarshalJSON reads the application, and what in it must not be repeated:
// Argo CD hands out what it is rendered with to whoever may read it, now, in the
// last operation and in every deployment before.
func (a *appRep) UnmarshalJSON(raw []byte) (err error) {
	type plain appRep
	a.held, err = decode(raw, (*plain)(a), answered)
	return err
}

// said is what Argo CD says of the application, without what it repeats of the
// values it holds. An agent is given it without those of a manifest too, which it
// needs a grant to read with argocd.app.diff.
func (a appRep) said(text string) string {
	if a.whole {
		return saidWhole(text, a.held...)
	}
	part := withoutRefused(text)
	if part != text && a.short != nil {
		*a.short++
	}
	return saidWhole(part, a.held...)
}

// inPart is out with a word on the messages an agent was given in part, after the
// last of them was said.
func (a appRep) inPart(out []view.Error, sf plugin.Surface) []view.Error {
	if a.short == nil || *a.short == 0 {
		return out
	}
	return append(out, view.Error{Code: "argocd.message.partial", Advisory: true,
		Message: format.CountOf(*a.short, "message") + " shown without the value that was refused, which can be a password",
		Hint:    sf.CapabilityName("argocd.app.diff") + " shows the manifest that has it, and needs a grant naming the application"})
}

// Argo CD's words for a state.
const (
	inSync      = "Synced"
	outOfSync   = "OutOfSync"
	unknown     = "Unknown"
	healthy     = "Healthy"
	progressing = "Progressing"
	degraded    = "Degraded"
	suspended   = "Suspended"
	missing     = "Missing"
	running     = "Running"
	terminating = "Terminating"
	succeeded   = "Succeeded"
)

// uncompared reports whether Argo CD could not say how the application stands
// against git: it has not looked yet, or could not read what git says.
func (a appRep) uncompared() bool {
	return a.Status.Sync.Status == "" || a.Status.Sync.Status == unknown
}

// healthGrade is how the application's health reads. One Argo CD could not
// compare has no resource it knows of, and is Healthy for having none: that is no
// news of anything.
func (a appRep) healthGrade() view.Grade {
	if a.uncompared() && a.Status.Health.Status == healthy {
		return view.GradePlain
	}
	return healthGrade(a.Status.Health.Status)
}

func syncGrade(status string) view.Grade {
	switch status {
	case inSync:
		return view.GradeOK
	case outOfSync, "":
		return view.GradeWarn
	case unknown:
		return view.GradeFail
	}
	return view.GradePlain
}

func healthGrade(status string) view.Grade {
	switch status {
	case healthy:
		return view.GradeOK
	case progressing:
		return view.GradeRunning
	case degraded:
		return view.GradeFail
	case missing, unknown:
		return view.GradeWarn
	case suspended:
		return view.GradeInfo
	}
	return view.GradePlain
}

func operationGrade(phase string) view.Grade {
	switch phase {
	case succeeded:
		return view.GradeOK
	case running, terminating:
		return view.GradeRunning
	case "Failed", "Error":
		return view.GradeFail
	}
	return view.GradePlain
}

func syncWord(status string) string {
	if status == "" {
		return "not compared yet"
	}
	return plain(status)
}

// busy reports whether an operation runs, or was asked for and has not begun.
func (a appRep) busy() bool {
	op := a.Status.OperationState
	return a.Operation != nil || op != nil && (op.Phase == running || op.Phase == terminating)
}

func (a appRep) automated() bool {
	auto := a.Spec.SyncPolicy.Automated
	return auto != nil && (auto.Enabled == nil || *auto.Enabled)
}

// prunes reports whether Argo CD removes by itself what git no longer has.
func (a appRep) prunes() bool { return a.automated() && a.Spec.SyncPolicy.Automated.Prune }

// revisions is one revision, or each source's.
func revisions(one string, several []string) string {
	if one != "" || len(several) == 0 {
		return shortRevision(one)
	}
	out := make([]string, len(several))
	for i, r := range several {
		out[i] = shortRevision(r)
	}
	return strings.Join(out, ", ")
}

var commit = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// shortRevision is a commit by the characters git and Argo CD's own pages name it
// by, and anything else, a chart's version or a branch, whole.
func shortRevision(r string) string {
	if commit.MatchString(r) {
		return r[:8]
	}
	return plain(r)
}

// appRef is an application as the app input names it.
type appRef struct{ namespace, name string }

func (r appRef) String() string {
	if r.namespace == "" {
		return r.name
	}
	return r.namespace + "/" + r.name
}

// path is where the API has the application, or rest of it, under /api/v1.
func (r appRef) path(rest string) string { return "applications/" + url.PathEscape(r.name) + rest }

// query is what a request about the application says beside its name.
func (r appRef) query() url.Values {
	q := url.Values{}
	if r.namespace != "" {
		q.Set("appNamespace", r.namespace)
	}
	return q
}

// objectName and namespaceName are what Kubernetes names an object and a
// namespace. An application's name is a segment of the address asked and the
// whole of what a grant is held to, so nothing else is taken for one: not a
// slash more, not a "..", not a name that reads as a flag.
var (
	objectName    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
	namespaceName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
)

func appNamed(req plugin.Request) (appRef, *view.Error) {
	given := req.String("app")
	namespace, name, both := strings.Cut(given, "/")
	if !both {
		namespace, name = "", given
	}
	if len(name) > 253 || !objectName.MatchString(name) || both && (len(namespace) > 63 || !namespaceName.MatchString(namespace)) {
		return appRef{}, view.Errorf("argocd.app.invalid", "%q names no application", format.Clip(given, 100)).
			WithHint("an application's name, or namespace/name, in the lowercase letters, digits, dashes and dots Kubernetes names an " +
				"object with; " + req.Surface().CapabilityName("argocd.app.list") + " lists them").
			WithInput("app")
	}
	return appRef{namespace: namespace, name: name}, nil
}

// app reads one application, named by the app input.
func (s *session) app(ctx context.Context, ref appRef) (appRep, *view.Error) {
	var a appRep
	if verr := s.get(ctx, ref.path(""), ref.query(), &a); verr != nil {
		return a, verr
	}
	return a, s.keep(ref, &a)
}

// keep has everything said from here on, of the application or by a later refusal,
// go without the values it holds and without those of an earlier answer, which it
// may have lost since. An answer that is of another application than ref is none:
// what is asked next, and what a sync is said to touch, would be that one's.
func (s *session) keep(ref appRef, a *appRep) *view.Error {
	if a.Metadata.Name != ref.name || ref.namespace != "" && a.Metadata.Namespace != ref.namespace {
		return view.Errorf("argocd.response.mismatch", "%s answered with another application than %s", s.reached(), ref).
			WithHint("something between here and Argo CD answers for it, or " + s.req.Surface().SettingName("url") + " is not Argo CD's own address")
	}
	s.held = append(s.held, a.held...)
	a.held = s.held
	a.whole, a.short = s.req.Surface() != plugin.SurfaceMCP, new(int)
	return nil
}

// withApp reads the application a call names, and hands it on.
func withApp(ctx context.Context, req plugin.Request,
	fn func(context.Context, *session, appRef, appRep) (view.View, error)) (view.View, error) {
	ref, verr := appNamed(req)
	if verr != nil {
		return nil, verr
	}
	s, verr := connect(req)
	if verr != nil {
		return nil, verr
	}
	a, verr := s.app(ctx, ref)
	if verr != nil {
		return nil, verr
	}
	return fn(ctx, s, ref, a)
}

// trouble orders applications, the worst first: what is broken where it runs,
// then what Argo CD cannot tell, what it failed to deploy, what is not there, what
// is behind git, and what is on its way.
func (a appRep) trouble() int {
	op := ""
	if a.Status.OperationState != nil {
		op = a.Status.OperationState.Phase
	}
	health := a.Status.Health.Status
	for i, is := range []bool{
		health == degraded,
		a.uncompared(),
		operationGrade(op) == view.GradeFail,
		health == missing,
		a.Status.Sync.Status == outOfSync,
		health == unknown,
		health == progressing || a.busy(),
		health == suspended,
	} {
		if is {
			return i
		}
	}
	return 100
}

func worstFirst(apps []appRep) {
	slices.SortStableFunc(apps, func(a, b appRep) int {
		return cmp.Or(cmp.Compare(a.trouble(), b.trouble()), strings.Compare(a.Metadata.Name, b.Metadata.Name),
			strings.Compare(a.Metadata.Namespace, b.Metadata.Namespace))
	})
}
