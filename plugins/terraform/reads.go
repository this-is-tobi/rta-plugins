package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

type outputRep struct {
	Sensitive bool            `json:"sensitive"`
	Type      json.RawMessage `json:"type"`
	Value     json.RawMessage `json:"value"`
}

func outputs(ctx context.Context, req plugin.Request) (map[string]outputRep, *view.Error) {
	raw, verr := tf(ctx, req, readTimeout, "output", "-json")
	if verr != nil {
		return nil, verr
	}
	out := map[string]outputRep{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, view.Errorf("terraform.response.malformed", "%s output -json did not answer with JSON", req.String("binary"))
	}
	return out, nil
}

// typeName is an output's type as a person reads it: "string", or the
// constructor of a structural one, "object", "list" — its full shape is in
// the value.
func typeName(raw json.RawMessage) string {
	var simple string
	if json.Unmarshal(raw, &simple) == nil {
		return simple
	}
	var structural []json.RawMessage
	if json.Unmarshal(raw, &structural) == nil && len(structural) > 0 {
		var ctor string
		if json.Unmarshal(structural[0], &ctor) == nil {
			return ctor
		}
	}
	return ""
}

// plain is a value as it is used: a string without its quotes, anything else
// as compact JSON, which a YAML reader also takes as it is.
func plain(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var buf bytes.Buffer
	if json.Compact(&buf, raw) == nil {
		return buf.String()
	}
	return string(raw)
}

// --- outputs ---------------------------------------------------------------

func outputListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "terraform.output.list",
		Title:      "Outputs",
		Summary:    "The working directory's outputs, with every sensitive value withheld",
		Keywords:   []string{"values", "tfvars"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Each output's name, type and value, a long value cut at 120 characters. An output the " +
			"configuration marks sensitive shows no value here: `terraform.output.get` returns one value " +
			"whole, behind a grant naming it.",
		Agent: "Outputs of the working directory: name, type, value (cut at 120 characters); sensitive ones show " +
			"no value, and terraform.output.get returns one whole behind a grant.",
		Run: runOutputList,
	})
}

func runOutputList(ctx context.Context, req plugin.Request) (view.View, error) {
	outs, verr := outputs(ctx, req)
	if verr != nil {
		return nil, verr
	}
	names := make([]string, 0, len(outs))
	for n := range outs {
		names = append(names, n)
	}
	sort.Strings(names)
	t := view.Table{Columns: []view.Column{col("Name"), {Name: "Type", Priority: 1}, col("Value")}}
	for _, n := range names {
		o := outs[n]
		value := format.Clip(plain(o.Value), 120)
		if o.Sensitive {
			value = "(sensitive)"
		}
		t.Add(view.Plain(n), view.Plain(typeName(o.Type)), view.Plain(value))
	}
	return finish(t, "no outputs — the configuration declares none, or nothing was applied yet"), nil
}

func outputGetCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "terraform.output.get",
		Summary:    "One output's value, as it is, sensitive or not, ready to hand to Helm or a values file",
		Keywords:   []string{"inject", "secret", "reveal"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Scope:      "name",
		Idempotent: true,
		Reveals:    true,
		Examples:   []plugin.Example{{Title: "the database address", Inputs: map[string]any{"name": "db_host"}}},
		Description: "The value of one output and nothing else: a string without quotes, any other type as " +
			"JSON, which is also YAML — so a Helm value set from it, or a values file made of it, takes it " +
			"as it comes.\n\n" +
			"**Classified write for what it discloses, not what it changes**: an output marked sensitive " +
			"comes back as stored, and an agent holding the grant has it in its context from then on. " +
			"`terraform.output.list` names them without their values.",
		Agent: "The value of one output by `name`, sensitive ones included: strings unquoted, other types as JSON. Needs a grant naming the output.",
		Run:   runOutputGet,
	}, plugin.Field{Name: "name", Type: plugin.String, Positional: true, Required: true, Help: "the output to read"})
}

func runOutputGet(ctx context.Context, req plugin.Request) (view.View, error) {
	name := strings.TrimSpace(req.String("name"))
	if req.DryRun {
		return preview(req, "output -json and return "+strconv.Quote(name)+"'s value")
	}
	outs, verr := outputs(ctx, req)
	if verr != nil {
		return nil, verr
	}
	o, ok := outs[name]
	if !ok {
		names := make([]string, 0, len(outs))
		for n := range outs {
			names = append(names, n)
		}
		sort.Strings(names)
		hint := "there are no outputs: the configuration declares none, or nothing was applied yet"
		if len(names) > 0 {
			hint = "it has " + strings.Join(names, ", ")
		}
		return nil, view.Errorf("terraform.output.unknown", "no output named %q", name).WithHint(hint).WithInput("name")
	}
	value := plain(o.Value)
	return view.Text{Body: value, Syntax: view.SyntaxIn(value)}, nil
}

// --- state -----------------------------------------------------------------

func stateListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "terraform.state.list",
		Title:       "Resources",
		Summary:     "Every resource the state tracks, by address",
		Keywords:    []string{"resources", "inventory"},
		Safety:      plugin.Read,
		Idempotent:  true,
		Description: "Each resource address the state holds, with its type and module, as `terraform state list` prints them. Names only: no attribute of any resource is read.",
		Agent:       "Resource addresses in the state, with type and module. No attributes.",
		Run:         runStateList,
	}, plugin.Field{Name: "filter", Type: plugin.String, Default: "", Help: "only addresses containing this text"})
}

func runStateList(ctx context.Context, req plugin.Request) (view.View, error) {
	raw, verr := tf(ctx, req, readTimeout, "state", "list")
	if verr != nil {
		return nil, verr
	}
	filter := strings.TrimSpace(req.String("filter"))
	t := view.Table{Columns: []view.Column{col("Address"), {Name: "Type", Priority: 1}, {Name: "Module", Priority: 2}}}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		addr := strings.TrimSpace(sc.Text())
		if addr == "" || (filter != "" && !strings.Contains(addr, filter)) {
			continue
		}
		typ, module := split(addr)
		t.Add(view.Plain(addr), view.Plain(typ), view.Plain(module))
	}
	return finish(t, "the state tracks no resources"), nil
}

// split is an address's resource type and module path: module.a.module.b.
// aws_instance.web[0] is type aws_instance in module a.b, and a data source
// is marked so.
func split(addr string) (string, string) {
	parts := strings.Split(addr, ".")
	var modules []string
	i := 0
	for i+1 < len(parts) && parts[i] == "module" {
		modules = append(modules, parts[i+1])
		i += 2
	}
	typ := ""
	if i < len(parts) {
		typ = parts[i]
		if typ == "data" && i+1 < len(parts) {
			typ = "data." + parts[i+1]
		}
	}
	return typ, strings.Join(modules, ".")
}

// --- workspaces ------------------------------------------------------------

func workspaceListCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:          "terraform.workspace.list",
		Title:       "Workspaces",
		Summary:     "The workspaces of the working directory, and which one is selected",
		Keywords:    []string{"environments", "selected"},
		Safety:      plugin.Read,
		Idempotent:  true,
		Description: "Each workspace the backend holds, with the selected one marked: every other read here is of the selected workspace's state, so this is how to tell which environment an answer came from.",
		Agent:       "Workspaces, the selected one marked; every other read is of the selected one.",
		Run:         runWorkspaceList,
	})
}

func runWorkspaceList(ctx context.Context, req plugin.Request) (view.View, error) {
	raw, verr := tf(ctx, req, readTimeout, "workspace", "list")
	if verr != nil {
		return nil, verr
	}
	t := view.Table{Columns: []view.Column{col("Workspace"), {Name: "Selected", Kind: view.KindStatus}}}
	for _, l := range strings.Split(string(raw), "\n") {
		name, selected := strings.CutPrefix(strings.TrimSpace(l), "* ")
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		mark := view.Plain("")
		if selected {
			mark = view.Status("selected", view.GradeOK)
		}
		t.Add(view.Plain(name), mark)
	}
	return finish(t, "no workspaces"), nil
}

// --- plan ------------------------------------------------------------------

func planCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         planID,
		Summary:    "Whether the infrastructure matches the configuration: what a plan would change, and what drifted",
		Keywords:   []string{"diff", "changes", "plan"},
		Safety:     plugin.Write,
		NeedsGrant: true,
		Description: "Runs a plan without a lock and without saving it, and lists what it would create, update, " +
			"replace or destroy, and what changed outside Terraform since the last apply. Nothing is applied, " +
			"and nothing here can apply it.\n\n" +
			"**Behind a grant for what it runs, not what it changes**: a plan refreshes every resource " +
			"through its provider with the credentials this machine holds, and runs whatever external data " +
			"sources the configuration declares.",
		Agent: "Plans without locking or saving and lists each resource change (create, update, replace, delete) and drift. Applies nothing. Needs a grant.",
		Run:   runPlan,
	})
}

type planLine struct {
	Type    string `json:"type"`
	Message string `json:"@message"`
	Change  struct {
		Resource struct {
			Addr string `json:"addr"`
		} `json:"resource"`
		Action string `json:"action"`
	} `json:"change"`
	Changes struct {
		Add    int `json:"add"`
		Change int `json:"change"`
		Remove int `json:"remove"`
		Import int `json:"import"`
	} `json:"changes"`
	Diagnostic struct {
		Severity string `json:"severity"`
		Summary  string `json:"summary"`
	} `json:"diagnostic"`
}

func runPlan(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.DryRun {
		return preview(req, "plan -json -lock=false, saving nothing")
	}
	raw, verr := tf(ctx, req, planTimeout, "plan", "-json", "-lock=false", "-input=false")
	// A failed plan still streamed its diagnostics, which say why better than
	// stderr does.
	var rows [][]string
	var summary string
	var errs []string
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var l planLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		switch l.Type {
		case "planned_change":
			rows = append(rows, []string{l.Change.Resource.Addr, l.Change.Action, "planned"})
		case "resource_drift":
			rows = append(rows, []string{l.Change.Resource.Addr, l.Change.Action, "drifted"})
		case "change_summary":
			c := l.Changes
			summary = strconv.Itoa(c.Add) + " to add, " + strconv.Itoa(c.Change) + " to change, " +
				strconv.Itoa(c.Remove) + " to destroy"
			if c.Import > 0 {
				summary += ", " + strconv.Itoa(c.Import) + " to import"
			}
		case "diagnostic":
			if l.Diagnostic.Severity == "error" {
				errs = append(errs, l.Diagnostic.Summary)
			}
		}
	}
	if len(errs) > 0 {
		return nil, view.Errorf("terraform.plan.failed", "%s", format.Clip(oneLine(strings.Join(errs, "; ")), 300)).
			WithHint(req.Surface().SettingsHint("terraform.overview"))
	}
	if verr != nil {
		return nil, verr
	}
	t := view.Table{Columns: []view.Column{col("Resource"), {Name: "Action", Kind: view.KindStatus}, col("Why")}}
	for _, r := range rows {
		t.Add(view.Plain(r[0]), actionCell(r[1]), view.Plain(r[2]))
	}
	if summary != "" {
		t.Warnings = append(t.Warnings, view.Error{Code: "terraform.plan.summary", Message: "plan: " + summary})
	}
	return finish(t, "no changes: the infrastructure matches the configuration"), nil
}

func actionCell(action string) view.Cell {
	switch action {
	case "create":
		return view.Status(action, view.GradeOK)
	case "update", "move", "import":
		return view.Status(action, view.GradeWarn)
	case "delete", "replace", "remove":
		return view.Status(action, view.GradeFail)
	}
	return view.Status(action, view.GradeInfo)
}

// --- overview --------------------------------------------------------------

func overviewCapability() plugin.Capability {
	return cap(plugin.Capability{
		ID:         "terraform.overview",
		Title:      "Infrastructure",
		Summary:    "The working directory at a glance: tool version, workspace, resources and outputs",
		Keywords:   []string{"summary", "status"},
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "The first row, `status`, is the verdict: ok, or warn naming what could not be read, asking for the " +
			"`init` the directory needs, or saying the workspace has no state: nothing was applied here, or this is not the directory or the workspace that was meant. " +
			"A directory with no configuration in it is said to have none, and has no page. " +
			"Then which directory it is and the workspace selected in it, how many resources the state tracks and how many " +
			"outputs it has, the sensitive ones counted, and the tool with its version and whether a newer release is out.\n\n" +
			"**Whether the infrastructure drifted is not checked here**, and the `drift` row says so: finding out runs a plan, " +
			"which is `terraform.plan.show`'s, behind a grant. In the TUI, `p` on the opened page opens it, with the directory of " +
			"the page in its form. A tile leads with the directory's own name where its path is too long for it, and names no key.",
		Agent: "`status` (ok, or warn for a part that could not be read, a directory that needs `init`, or a workspace with no state), directory, workspace, resource and output counts, tool version and whether a newer one is out. `drift` is never checked here: terraform.plan.show does, behind a grant. `numbers` holds resources, outputs and sensitive_outputs.",
		// Four runs of the tool, two of which read the state from wherever its
		// backend keeps it, to say what an apply changes.
		Refresh: 5 * time.Minute,
		// For the TUI alone, whose page has the room and the key a tile has not.
		Detailed: true,
		// Not bare: a plan runs the configuration's providers with the
		// operator's credentials, so the key opens its form and never runs it.
		Actions: []plugin.Action{{Key: planKey, Label: "plan", Target: planID}},
		Run:     runOverview,
	})
}

const (
	planID  = "terraform.plan.show"
	planKey = "p"
)

// tileCells is what a dashboard tile gives a value of this page.
const tileCells = 25

// onATile is whether the answer is drawn on a dashboard tile, which cuts a line
// that every other reader gets whole.
func onATile(req plugin.Request) bool {
	return req.Surface() == plugin.SurfaceTUI && !req.Bool("detail")
}

// directoryLine is the working directory as its reader knows it. A path says the
// most at its end, which is where a tile cuts it, so a long one leads there with
// the directory's own name.
func directoryLine(dir string, tile bool) view.Pair {
	if abs, err := plugin.AbsPath(dir); err == nil {
		dir = abs
	}
	if home, err := os.UserHomeDir(); err == nil {
		dir = plugin.ShortHome(dir, home)
	}
	if tile && utf8.RuneCountInString(dir) > tileCells {
		dir = filepath.Base(dir) + ", in " + filepath.Dir(dir)
	}
	return view.Pair{Key: "directory", Value: plugin.ListedName(dir), Status: view.GradePlain}
}

// driftLine says the question this page does not ask, and who does: a page that
// was silent on it read as saying there is no drift. Not graded, since nothing
// was found out.
//
// The key is named on the opened page alone, which is where it answers: on the
// dashboard the same letter opens the plugins.
func driftLine(req plugin.Request) view.Pair {
	value := "not checked"
	switch sf := req.Surface(); {
	case onATile(req):
	case sf == plugin.SurfaceTUI:
		value += " — " + planKey + " plans it"
	case sf == plugin.SurfaceMCP:
		value += " — " + planCall(req) + " plans it, behind a grant"
	default:
		value += " — " + planCall(req) + " plans it"
	}
	return view.Pair{Key: "drift", Value: value, Status: view.GradePlain}
}

// planCall is the plan of this very directory: the command alone would plan the one it is
// typed in, and with the other tool.
func planCall(req plugin.Request) string {
	var given []plugin.Arg
	if dir := req.String("dir"); dir != "" {
		given = append(given, plugin.Arg{Name: "dir", Value: dir})
	}
	if tool := req.String("binary"); tool != defaultBinary {
		given = append(given, plugin.Arg{Name: "binary", Value: tool})
	}
	if len(given) == 0 {
		return req.Surface().CapabilityName(planID)
	}
	return "`" + req.Surface().Call(planID, given...) + "`"
}

// holdsNothing reports whether there is nothing of Terraform's or OpenTofu's in dir: no
// configuration, and nothing an init or an apply left there, which either tool reads
// without one. A folder that cannot be listed is the tool's to say something about.
//
// The tool does not say it: in a folder of anything it has a version, the default
// workspace, no state and no outputs, which read as an infrastructure nobody applied.
func holdsNothing(dir string) bool {
	entries, err := os.ReadDir(cmp.Or(dir, "."))
	if err != nil {
		return false
	}
	return !slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		name := e.Name()
		if name == ".terraform" || name == "terraform.tfstate" || name == "terraform.tfstate.d" {
			return true
		}
		name = strings.TrimSuffix(name, ".json")
		return strings.HasSuffix(name, ".tf") || strings.HasSuffix(name, ".tofu")
	})
}

func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	raw, verr := tf(ctx, req, readTimeout, "version", "-json")
	if verr != nil {
		return nil, verr
	}
	var v struct {
		Version  string `json:"terraform_version"`
		Platform string `json:"platform"`
		Outdated bool   `json:"terraform_outdated"`
	}
	_ = json.Unmarshal(raw, &v)
	tool := req.String("binary") + " " + v.Version
	if v.Outdated {
		tool += ", and a newer release is out"
	}
	_, dir, verr := workdir(req)
	if verr != nil {
		return nil, verr
	}
	if holdsNothing(dir) {
		return nil, emptyFolder(req)
	}
	rows := []view.Pair{directoryLine(dir, onATile(req))}
	numbers := map[string]float64{}
	var verdict view.Verdict
	missed := func(key string, verr *view.Error) {
		rows = append(rows, view.Pair{Key: key, Value: view.CouldNotRead(verr.Message)})
		if verr.Code == initCode {
			verdict.Warn("run " + req.String("binary") + " init")
			return
		}
		verdict.Unread(key)
	}
	if ws, verr := tf(ctx, req, readTimeout, "workspace", "show"); verr != nil {
		missed("workspace", verr)
	} else {
		rows = append(rows, view.Pair{Key: "workspace", Value: plugin.ListedName(strings.TrimSpace(string(ws))), Status: view.GradePlain})
	}
	if list, verr := tf(ctx, req, readTimeout, "state", "list"); verr != nil && verr.Code == noStateCode {
		verdict.Warn("no state here")
		numbers["resources"] = 0
		rows = append(rows, view.Pair{Key: "resources", Value: "none — nothing was applied in this workspace", Figure: "resources"})
	} else if verr != nil {
		missed("resources", verr)
	} else {
		n := 0
		for _, l := range strings.Split(string(list), "\n") {
			if strings.TrimSpace(l) != "" {
				n++
			}
		}
		numbers["resources"] = float64(n)
		rows = append(rows, view.Pair{Key: "resources", Value: strconv.Itoa(n), Figure: "resources"})
	}
	if outs, verr := outputs(ctx, req); verr != nil {
		missed("outputs", verr)
	} else {
		sensitive := 0
		for _, o := range outs {
			if o.Sensitive {
				sensitive++
			}
		}
		numbers["outputs"], numbers["sensitive_outputs"] = float64(len(outs)), float64(sensitive)
		rows = append(rows, view.Pair{Key: "outputs", Value: strconv.Itoa(len(outs)) + ", " + strconv.Itoa(sensitive) + " sensitive"})
	}
	rows = append(rows, driftLine(req), view.Pair{Key: "tool", Value: tool})
	return view.KeyValue{Pairs: append([]view.Pair{verdict.Line()}, rows...), Numbers: numbers}, nil
}
