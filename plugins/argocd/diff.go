package main

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func appDiffCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:       "argocd.app.diff",
		Title:    "Diff",
		Summary:  "What a sync would change in one application, as a unified diff of the live manifests against the desired ones",
		Keywords: []string{"drift", "outofsync", "changes", "compare"},
		Examples: []plugin.Example{
			{Title: "what a sync would change", Inputs: map[string]any{"app": "guestbook"}},
			{Title: "what it would change in the Deployments", Inputs: map[string]any{"app": "guestbook", "kind": "Deployment"}},
		},
		Description: "The two states Argo CD itself compares, as of its last comparison: the live one with what it is told to ignore left " +
			"out, and the one it expects after a sync. `-` is what runs and `+` what git says. A resource that is in the cluster and no " +
			"longer in git is named and not drawn, since a sync asked for here leaves it.\n\nThe values and the annotations of a Secret are " +
			"never shown: one that a sync would change says so. Nor is the copy of a manifest some tool keeps in an annotation. Of an " +
			"Application, an ApplicationSet and an AppProject only the fields known to hold no secret are: a parameter, a Helm value, a " +
			"patch and what a generator makes them from are hidden. Both hold wherever one stands, in a list or in what another kind deploys, and " +
			"a text that is a Secret's manifest is hidden whole. A manifest longer than Kubernetes takes is named and not compared. " +
			"Two requests.\n\n" +
			"**Behind a grant naming the application, for what it discloses**: a manifest holds what somebody put in a ConfigMap, in an " +
			"environment variable, or in the values of another tool's kind: a HelmRelease, or a ClusterSecret, which is not masked as a Secret is.",
		Agent: "Unified diff, `-` live and `+` desired, of the resources a sync would change; `kind` and `name` narrow it. Secret values " +
			"are hidden, and so are parameters and values in Argo CD's own kinds; a changed one is marked. As of the last comparison: argocd.app.refresh makes a new one. Needs a grant naming the " +
			"application.",
		// Write for what it discloses, and scoped so a grant names the one application
		// whose manifests it opens.
		Safety:     plugin.Write,
		Idempotent: true,
		NeedsGrant: true,
		Scope:      "app",
		Run:        runAppDiff,
	}, appField(),
		plugin.Field{Name: "kind", Type: plugin.String, Positional: true, Default: "", Help: "only resources of this kind, such as Deployment"},
		plugin.Field{Name: "name", Type: plugin.String, Default: "", Help: "only the resources of this name"},
	)
}

// managedRep is one resource of an application in the states Argo CD holds of it,
// each a JSON document in a string, "null" where there is none.
type managedRep struct {
	Group     string `json:"group"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Hook      bool   `json:"hook"`
	Live      string `json:"normalizedLiveState"`
	Desired   string `json:"predictedLiveState"`
	Target    string `json:"targetState"`
}

func (m managedRep) title() string { return titled(m.Namespace, m.Kind, m.Name) }

// titled is a resource as a diff's header and a sentence name it.
func titled(namespace, kind, name string) string {
	out := plain(kind) + "/" + plain(name)
	if namespace != "" {
		out = plain(namespace) + "/" + out
	}
	return out
}

func (s *session) managed(ctx context.Context, ref appRef, kind, name string) ([]managedRep, *view.Error) {
	q := ref.query()
	for key, value := range map[string]string{"kind": kind, "name": name} {
		if value != "" {
			q.Set(key, value)
		}
	}
	var list struct {
		Items []managedRep `json:"items"`
	}
	verr := s.get(ctx, ref.path("/managed-resources"), q, &list)
	return list.Items, verr
}

// maxDiffBytes is how much of a diff is drawn: past it a screen draws no colour
// either, and nobody reads on.
const maxDiffBytes = 512 << 10

// longestManifest is the most Kubernetes takes in one request. A longer one is in
// git alone and is refused once it is applied.
const longestManifest = 3 << 20

func runAppDiff(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		ref, verr := appNamed(req)
		if verr != nil {
			return nil, verr
		}
		s, verr := connect(req)
		if verr != nil {
			return nil, verr
		}
		return view.Text{Body: "would read the live and the desired manifests of " + ref.String() + " on " + s.reached()}, nil
	}
	return withApp(ctx, req, func(ctx context.Context, s *session, ref appRef, a appRep) (view.View, error) {
		sf := req.Surface()
		// Without a comparison there is no desired state, and an empty answer would
		// say that nothing differs.
		if a.uncompared() {
			why := a.notCompared(sf)
			return nil, &why
		}
		kind, name, verr := a.narrowed(req)
		if verr != nil {
			return nil, verr
		}
		managed, verr := s.managed(ctx, ref, kind, name)
		if verr != nil {
			if verr.Code == "argocd.response.toolarge" {
				verr = verr.WithHint(sf.InputName("kind") + " or " + sf.InputName("name") + " asks for some of the manifests only")
			}
			return nil, verr
		}
		var body strings.Builder
		d := differ{cells: maxDiffCells}
		var warnings []view.Error
		var left []string
		for _, m := range managed {
			if m.Hook {
				continue
			}
			if len(m.Live) > longestManifest || len(m.Desired) > longestManifest {
				warnings = append(warnings, view.Error{Code: "argocd.diff.toolong",
					Message: m.title() + " was not compared: its manifest is longer than " + format.Bytes(longestManifest) + ", more than Kubernetes takes"})
				continue
			}
			live, desired, err := m.states()
			if err != nil {
				warnings = append(warnings, view.Error{Code: "argocd.diff.unreadable",
					Message: m.title() + " could not be compared: its manifest is not the JSON expected"})
				continue
			}
			if desired == nil {
				if live != nil {
					left = append(left, m.title())
				}
				continue
			}
			// What is behind the end of what is drawn is not worth the comparing.
			if body.Len() <= maxDiffBytes {
				body.WriteString(d.unified(m.title(), document(live), document(desired)))
			}
		}
		text := strings.TrimSuffix(body.String(), "\n")
		if len(text) > maxDiffBytes {
			text = text[:strings.LastIndexByte(text[:maxDiffBytes], '\n')]
			warnings = append(warnings, view.Error{Code: "argocd.diff.partial",
				Message: "the diff is longer than the " + format.Bytes(maxDiffBytes) + " drawn of one",
				Hint:    sf.InputName("kind") + " or " + sf.InputName("name") + " narrows it"})
		}
		if len(left) > 0 {
			warnings = append(warnings, a.leftBehind(left))
		}
		return view.Text{Body: text, Syntax: "diff", Empty: "a sync would change nothing", Warnings: warnings}, nil
	})
}

// leftBehind says which resources a sync leaves in the cluster.
func (a appRep) leftBehind(names []string) view.Error {
	hint := "this plugin removes nothing: pruning is done in Argo CD"
	if a.prunes() {
		hint = "the application's automated policy prunes: Argo CD may remove what git no longer has at any time"
	}
	return view.Error{Code: "argocd.app.leftover", Advisory: true,
		Message: format.CountOf(len(names), "resource") + " git no longer has, left in the cluster: " + strings.Join(names, ", "), Hint: hint}
}

// narrowed is the kind and the name asked for, spelled as Argo CD does, which
// answers a kind in another case with nothing at all.
func (a appRep) narrowed(req plugin.Request) (kind, name string, verr *view.Error) {
	kind, name = strings.TrimSpace(req.String("kind")), strings.TrimSpace(req.String("name"))
	if kind == "" && name == "" {
		return "", "", nil
	}
	for _, r := range a.Status.Resources {
		if (kind == "" || strings.EqualFold(r.Kind, kind)) && (name == "" || r.Name == name) {
			if kind != "" {
				kind = r.Kind
			}
			return kind, name, nil
		}
	}
	what, input := "no resource of that name", "name"
	if name == "" {
		what, input = "no resource of that kind", "kind"
	} else if kind != "" {
		what = "no resource of that kind and name"
	}
	return "", "", view.Errorf("argocd.resource.notfound", "the application has %s", what).
		WithHint(req.Surface().CapabilityName("argocd.resource.list") + " lists what it has").WithInput(input)
}

// states are the live and the desired manifest as they may be shown, nil for one
// that is not there.
func (m managedRep) states() (live, desired map[string]any, err error) {
	if live, err = manifest(m.Live); err != nil {
		return nil, nil, err
	}
	if desired, err = manifest(m.Desired); err != nil {
		return nil, nil, err
	}
	conceal(m, live, desired)
	return live, desired, nil
}

func manifest(raw string) (map[string]any, error) {
	if raw == "" {
		return nil, nil
	}
	// As they are written: a float64 has not the digits of every number.
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// conceal takes out of both states what is not to be shown, and what the cluster
// keeps for itself.
//
// Argo CD masks the values of a Secret before it answers. They are masked here
// again, so that what is shown does not rest on the version of the server. The
// annotation kubectl and Argo CD keep the applied manifest in is the whole of it
// a second time, and goes from every kind: it is masked where Argo CD masks, and
// says nothing the manifest does not.
func conceal(m managedRep, live, desired map[string]any) {
	for _, state := range []map[string]any{live, desired} {
		meta, _ := state["metadata"].(map[string]any)
		for _, own := range []string{"managedFields", "resourceVersion", "uid", "generation", "creationTimestamp", "selfLink"} {
			delete(meta, own)
		}
		if notes, ok := meta["annotations"].(map[string]any); ok {
			delete(notes, lastApplied)
			if len(notes) == 0 {
				delete(meta, "annotations")
			}
		}
	}
	if live == nil && desired == nil {
		return
	}
	switch {
	case m.Kind == "Secret" && m.Group == "":
		concealSecret(live, desired)
	case m.Group == "argoproj.io" && !elsewhere[m.Kind]:
		// What is known of no kind shows nothing but its keys.
		sideBySide(live, desired, shapes[m.Kind].concealed)
	default:
		concealInside(live, desired)
	}
}

// elsewhere are the kinds of argoproj.io that are not Argo CD's, but those of the
// projects beside it: they are what somebody runs, as a Deployment is, and are
// shown as one.
var elsewhere = map[string]bool{"Rollout": true, "Experiment": true, "AnalysisRun": true, "AnalysisTemplate": true,
	"ClusterAnalysisTemplate": true, "Workflow": true, "WorkflowTemplate": true, "ClusterWorkflowTemplate": true, "CronWorkflow": true,
	"EventBus": true, "EventSource": true, "Sensor": true}

// changed is the mark of a value that is another one in the desired state.
const changed = hidden + ", another one"

// sideBySide has f make what is shown of each entry of two maps, or of two lists,
// from its value in both states, nil where there is none. It is false, and
// nothing is done, for two values that are not of one shape.
func sideBySide(live, desired any, f func(key string, live, desired any) (any, any)) bool {
	was, isMap := live.(map[string]any)
	is, isMapToo := desired.(map[string]any)
	if (isMap || live == nil) && (isMapToo || desired == nil) {
		names := slices.Collect(maps.Keys(was))
		for name := range is {
			if _, both := was[name]; !both {
				names = append(names, name)
			}
		}
		for _, name := range names {
			l, there := was[name]
			d, thereToo := is[name]
			l, d = f(name, l, d)
			if there {
				was[name] = l
			}
			if thereToo {
				is[name] = d
			}
		}
		return isMap || isMapToo
	}
	first, isList := live.([]any)
	second, isListToo := desired.([]any)
	if !isList && live != nil || !isListToo && desired != nil {
		return false
	}
	for i := range max(len(first), len(second)) {
		var l, d any
		if i < len(first) {
			l = first[i]
		}
		if i < len(second) {
			d = second[i]
		}
		l, d = f("", l, d)
		if i < len(first) {
			first[i] = l
		}
		if i < len(second) {
			second[i] = d
		}
	}
	return true
}

// masked is a value in both states with a mark in place of all it holds: its keys
// stay, and which of them a sync changes.
func masked(_ string, live, desired any) (any, any) {
	switch {
	case live == nil && desired == nil:
		return nil, nil
	case sideBySide(live, desired, masked):
		return live, desired
	case composite(live) || composite(desired):
		// Another shape: there is nothing to compare, and each goes by itself.
		live, _ = masked("", live, nil)
		_, desired = masked("", nil, desired)
		return live, desired
	case live == nil:
		return nil, hidden
	case desired == nil:
		return hidden, nil
	case same(live, desired):
		return hidden, hidden
	}
	return hidden, changed
}

func composite(v any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return true
	}
	return false
}

func same(a, b any) bool {
	x, err := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err == nil && err2 == nil && string(x) == string(y)
}

// concealed is what is under key of a value of this shape, as it may be shown.
func (s shape) concealed(key string, live, desired any) (any, any) {
	below, ok := s.at(key)
	switch {
	case !ok:
		return masked(key, live, desired)
	case below == nil:
		return shown(key, live, desired)
	}
	return below.within(live, desired)
}

// within is a whole value of this shape, or a list of them.
func (s shape) within(live, desired any) (any, any) {
	_, isList := live.([]any)
	_, isListToo := desired.([]any)
	each := s.concealed
	if isList || isListToo {
		each = func(_ string, l, d any) (any, any) { return s.within(l, d) }
	}
	if sideBySide(live, desired, each) {
		return live, desired
	}
	if live != nil && desired != nil && (composite(live) || composite(desired)) {
		live, _ = s.within(live, nil)
		_, desired = s.within(nil, desired)
		return live, desired
	}
	return masked("", live, desired)
}

// shown is a value that may be: a word or a list of them, without what an address
// in it carries. Anything else under its key is not what was meant to be shown.
func shown(key string, live, desired any) (any, any) {
	for _, v := range []any{live, desired} {
		list, _ := v.([]any)
		if _, isMap := v.(map[string]any); isMap || slices.ContainsFunc(list, composite) {
			return masked(key, live, desired)
		}
	}
	if composite(live) || composite(desired) {
		one := func(_ string, l, d any) (any, any) { return shown(key, l, d) }
		if !sideBySide(live, desired, one) {
			live, _ = shown(key, live, nil)
			_, desired = shown(key, nil, desired)
		}
		return live, desired
	}
	was, is := clean(key, live), clean(key, desired)
	// A credential that is another one is a change, and there is nothing else of it
	// to be seen.
	if text, ok := is.(string); ok && live != nil && same(was, is) && !same(live, desired) {
		is = text + " " + changed
	}
	return was, is
}

func clean(key string, value any) any {
	text, ok := value.(string)
	switch {
	case !ok:
		return value
	case addresses[key], strings.Contains(text, "://") && !strings.ContainsFunc(text, unicode.IsSpace):
		return address(text)
	}
	return withoutCredentials(text)
}

var (
	// secret is a Secret, and what names one: a reference is of its kind too. Its
	// values are hidden under a key it does not have as well, which one written wrong
	// has them under.
	secret = keys("apiVersion kind type immutable name namespace group version uid resourceVersion fieldPath optional valuesKey targetPath",
		shape{"metadata": keys("name generateName namespace labels finalizers ownerReferences", nil)})
	secretList = keys("apiVersion kind", nil)
)

func concealSecret(live, desired any) {
	each := func(key string, l, d any) (any, any) {
		if below, known := secret.at(key); known && below != nil {
			sideBySide(l, d, func(name string, l, d any) (any, any) {
				if _, harmless := below.at(name); harmless {
					return l, d
				}
				return masked(name, l, d)
			})
			return l, d
		} else if known {
			return l, d
		}
		return masked(key, l, d)
	}
	if !sideBySide(live, desired, each) {
		sideBySide(live, nil, each)
		sideBySide(nil, desired, each)
	}
}

// kindOf is what a manifest says it is, "" for what is none.
func kindOf(value any) (group, kind string) {
	object, _ := value.(map[string]any)
	version, _ := object["apiVersion"].(string)
	kind, _ = object["kind"].(string)
	group, _, _ = strings.Cut(version, "/")
	return group, kind
}

// conceals is what hides a manifest of this kind where it stands inside another, nil
// for one that is shown.
func conceals(group, kind string) func(live, desired any) (any, any) {
	known, argo := shapes[kind]
	switch {
	case kind == "Secret":
		return func(live, desired any) (any, any) { concealSecret(live, desired); return live, desired }
	case kind == "SecretList":
		return secretList.within
	case group == "argoproj.io" && !elsewhere[kind] && kind != "", group == "" && argo:
		return known.within
	}
	return nil
}

// concealInside hides the manifests inside a manifest, at any depth: a Secret or an
// application in a list or in a template of them, one written as a text, and the
// copy a tool keeps in an annotation of what it applied, which is masked nowhere.
func concealInside(live, desired any) (any, any) {
	for _, state := range []any{live, desired} {
		// Where the two are of different kinds the rules of either hide what the other
		// has under a key they do not know.
		if hide := conceals(kindOf(state)); hide != nil {
			return hide(live, desired)
		}
	}
	within := func(key string, l, d any) (any, any) {
		if key == "annotations" {
			return concealNotes(l, d)
		}
		return concealInside(l, d)
	}
	switch {
	case sideBySide(live, desired, within):
	case composite(live) && desired != nil || composite(desired) && live != nil:
		live, _ = concealInside(live, nil)
		_, desired = concealInside(nil, desired)
	case secretAsText(live) || secretAsText(desired):
		return masked("", live, desired)
	}
	return live, desired
}

// concealNotes is concealInside for annotations, of which one that holds more than a
// word is hidden whatever it is.
func concealNotes(live, desired any) (any, any) {
	each := func(name string, l, d any) (any, any) {
		if holdsManifest(l) || holdsManifest(d) {
			return masked(name, l, d)
		}
		return l, d
	}
	switch {
	case sideBySide(live, desired, each):
	case composite(live) && desired != nil || composite(desired) && live != nil:
		live, _ = concealNotes(live, nil)
		_, desired = concealNotes(nil, desired)
	default:
		return each("", live, desired)
	}
	return live, desired
}

// secretKind is the line of YAML or the pair of JSON by which a text is, or has in
// it, a Secret. YAML may have a tag or an anchor before the word, or the word on a line of
// its own behind the sign of a block.
var secretKind = regexp.MustCompile(`(?m)(?:^|[\s{,"'\\-])kind[\\"']*\s*:\s*(?:[!&]\S*\s+|[|>][-+\d]*\s+)*[\\"']*Secret(?:List)?(?:[\s,}"'\\#]|$)`)

// secretAsText reports whether a value is a text with a Secret in it: a manifest for
// somebody else to apply.
func secretAsText(value any) bool {
	text, ok := value.(string)
	return ok && secretKind.MatchString(text)
}

// holdsManifest reports whether an annotation's value is an object rather than a
// word, whoever wrote it and under whatever name: JSON, quoted once more or not,
// YAML, or either compressed or encoded.
func holdsManifest(value any) bool {
	text, ok := value.(string)
	if !ok {
		return composite(value)
	}
	text = strings.TrimLeft(text, " \t\r\n\"'\\")
	// What gzip, zstd and an opening brace are in base64.
	for _, begins := range []string{"{", "[", "H4sI", "KLUv", "eyJ", "ewo"} {
		if strings.HasPrefix(text, begins) {
			return true
		}
	}
	return manifestLine.MatchString(text)
}

var manifestLine = regexp.MustCompile(`(?m)^[ \t-]*"?(apiVersion|kind|data|stringData|metadata|spec)"?[ \t]*:`)

// contextLines is how much of what does not change is drawn around what does.
const contextLines = 3

// unified is the diff of two texts, given as their lines, under the headers a
// patch has; "" when they are the same.
func (d *differ) unified(title string, live, desired []string) string {
	edits := d.lineEdits(live, desired)
	var b strings.Builder
	for i := 0; i < len(edits); {
		if edits[i].op == ' ' {
			i++
			continue
		}
		// A hunk goes on for as long as the next change is within reach of its
		// context, and that one's.
		start, end := max(0, i-contextLines), i
		for next := i; next < len(edits) && next-end <= 2*contextLines; next++ {
			if edits[next].op != ' ' {
				end = next
			}
		}
		stop := min(len(edits), end+contextLines+1)
		if b.Len() == 0 {
			from := "live/" + title
			if len(live) == 0 {
				from = "/dev/null"
			}
			b.WriteString("--- " + from + "\n+++ desired/" + title + "\n")
		}
		hunk := edits[start:stop]
		olds, news := 0, 0
		for _, e := range hunk {
			if e.op != '+' {
				olds++
			}
			if e.op != '-' {
				news++
			}
		}
		b.WriteString("@@ -" + span(hunk[0].old, olds) + " +" + span(hunk[0].new, news) + " @@\n")
		for _, e := range hunk {
			b.WriteByte(e.op)
			b.WriteString(e.line + "\n")
		}
		i = stop
	}
	return b.String()
}

// span is a hunk's place in one of the texts: the line it begins at, counted from
// one, and how many lines of it there are. One with none is said to be after the
// line before it.
func span(before, count int) string {
	if count > 0 {
		before++
	}
	return strconv.Itoa(before) + "," + strconv.Itoa(count)
}

// edit is one line of a diff, with how many lines of each text are before it.
type edit struct {
	op       byte
	line     string
	old, new int
}

const (
	// maxDiffCells bounds what one answer is compared with, one for each pair of
	// lines, and maxPageCells what one resource of it takes. Past either the part that
	// differs is drawn as all removed and all added, which is true, and longer than it
	// needs to be.
	maxDiffCells = 64 << 20
	maxPageCells = 4 << 20
)

// differ compares texts, with what is left to it of maxDiffCells.
type differ struct{ cells int }

// lineEdits is the shortest way from one text to the other. What they begin and
// end with alike is put aside first, which is all there is of most manifests.
func (d *differ) lineEdits(a, b []string) []edit {
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	var out []edit
	i, j := 0, 0
	put := func(op byte) {
		e := edit{op: op, old: i, new: j}
		if op == '+' {
			e.line = b[j]
		} else {
			e.line = a[i]
		}
		out = append(out, e)
		if op != '+' {
			i++
		}
		if op != '-' {
			j++
		}
	}
	for i < head {
		put(' ')
	}
	endA, endB := len(a)-tail, len(b)-tail
	rows, cols := endA-head, endB-head
	if cells := rows * cols; cells <= min(maxPageCells, d.cells) {
		d.cells -= cells
		// common[r*(cols+1)+c] is how many lines the rest of the two have in common.
		common := make([]int32, (rows+1)*(cols+1))
		for r := rows - 1; r >= 0; r-- {
			for c := cols - 1; c >= 0; c-- {
				at := r*(cols+1) + c
				if a[head+r] == b[head+c] {
					common[at] = common[at+cols+2] + 1
				} else {
					common[at] = max(common[at+cols+1], common[at+1])
				}
			}
		}
		for i < endA && j < endB {
			at := (i-head)*(cols+1) + j - head
			switch {
			case a[i] == b[j]:
				put(' ')
			case common[at+cols+1] >= common[at+1]:
				put('-')
			default:
				put('+')
			}
		}
	}
	for i < endA {
		put('-')
	}
	for j < endB {
		put('+')
	}
	for i < len(a) {
		put(' ')
	}
	return out
}
