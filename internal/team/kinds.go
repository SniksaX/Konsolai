package team

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// Kind says what a tool can do. Every tool of a team is one of three.
type Kind int

const (
	// Acts outside: it cannot be taken back, so it always waits for the user's
	// yes. It is the zero value: an unknown tool counts as this kind.
	Acts Kind = iota
	// Reads only.
	Reads
	// Changes files in the sealed copy only.
	Changes
)

// Reach is the kind of a tool and what its results can hold.
type Reach struct {
	Kind Kind
	// Private says that it shows the project or other data of the user.
	Private bool
	// Stranger says that it brings text that somebody else wrote.
	Stranger bool
}

// builtin are Konsolai's own tools. run_shell is one of them only because the
// shell of a worker has no network and nothing outside its copy.
var builtin = map[string]Reach{
	"read_file": {Kind: Reads, Private: true}, "list_dir": {Kind: Reads, Private: true}, "find_files": {Kind: Reads, Private: true},
	"search": {Kind: Reads, Private: true}, "outline": {Kind: Reads, Private: true},
	"write_file": {Kind: Changes, Private: true}, "edit_file": {Kind: Changes, Private: true}, "run_shell": {Kind: Changes, Private: true},
	tools.SearchSharedName: {Kind: Reads, Private: true}, tools.ReadSharedName: {Kind: Reads, Private: true},
	"web_fetch": {Kind: Reads, Stranger: true}, tools.WebSearchName: {Kind: Reads, Stranger: true},
	"finish": {Kind: Reads}, cannotName: {Kind: Reads},
}

// reachOf looks a tool up. What the user's settings say about a tool never makes
// one of Konsolai's own weaker. The result of an unknown tool can hold anything.
func reachOf(name string, settings map[string]Reach) Reach {
	if r, ok := builtin[name]; ok {
		return r
	}
	if r, ok := settings[name]; ok {
		return r
	}
	return Reach{Kind: Acts, Stranger: true}
}

// bothSides reports tools that show private data and tools that read what strangers
// write in one hand. A stranger's text could then ask for that data, and the address
// of the next page is a way out. No question can make that safe.
func bothSides(names []string, settings map[string]Reach) bool {
	var private, stranger bool
	for _, n := range names {
		r := reachOf(n, settings)
		private = private || r.Private
		stranger = stranger || r.Stranger && r.Kind == Reads
	}
	return private && stranger
}

// fileTools take a "path" and could read or write outside the copy: read_file
// opens every file of the user, and after a yes write_file writes there.
var fileTools = map[string]bool{"read_file": true, "list_dir": true, "find_files": true, "search": true, "outline": true, "write_file": true, "edit_file": true}

// insideTool keeps a file tool in the project.
type insideTool struct {
	tools.Tool
	guard *safety.Guard
}

func (i insideTool) Prepare(raw string) (tools.Action, error) {
	var args struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal([]byte(raw), &args)
	if p := strings.TrimSpace(args.Path); p != "" {
		// Not only the text of the path: a link in the project can lead away.
		if abs, err := i.guard.ResolveReadDir(p); err != nil || !i.guard.Contains(abs) {
			return nil, fmt.Errorf("%s: a worker has only its own copy of the project; %s is outside", i.Spec().Function.Name, p)
		}
	}
	return i.Tool.Prepare(raw)
}

// strangerTool notes that its member has read what a stranger wrote. The note
// comes before the call, so nothing can arrive without it.
type strangerTool struct {
	tools.Tool
	note func()
}

func (s strangerTool) Prepare(raw string) (tools.Action, error) {
	a, err := s.Tool.Prepare(raw)
	if err == nil {
		s.note()
	}
	return a, err
}

// startTool starts the app of the project. mayNot is that of actTool.
type startTool struct {
	tools.Tool
	mayNot func() string
}

func (s startTool) Prepare(raw string) (tools.Action, error) {
	if why := s.mayNot(); why != "" {
		return nil, fmt.Errorf("%s: %s. Name start_command in finish: then the user has a button for it", tools.StartAppName, why)
	}
	return s.Tool.Prepare(raw)
}

// ForUser is the tool behind the button. A member that may not start the app names the
// command in finish, and only the click of the user starts it, after a question with it.
func (s startTool) ForUser() tools.Tool { return s.Tool }

// actTool asks the user before each call of a tool that acts outside. mayNot says
// why this member may not even ask, or is "".
type actTool struct {
	tools.Tool
	who    string
	mayNot func() string
	// after stores that the user said yes, before the call runs.
	after func(call string) error
}

func (t actTool) Prepare(raw string) (tools.Action, error) {
	if why := t.mayNot(); why != "" {
		return nil, fmt.Errorf("%s: refused: %s", t.Spec().Function.Name, why)
	}
	a, err := t.Tool.Prepare(raw)
	if err != nil {
		return nil, err
	}
	return act{Action: a, tool: t, raw: raw}, nil
}

// wayOut keeps the shell of a member that read a stranger's text in the sandbox: a
// command with network, or outside the sandbox, is a way out like any other.
type wayOut struct {
	tools.Tool
	mayNot func() string
}

func (w wayOut) Prepare(raw string) (tools.Action, error) {
	a, err := w.Tool.Prepare(raw)
	if err != nil {
		return nil, err
	}
	if o, ok := a.(interface{ Access() interaction.Access }); ok && (o.Access().Network || o.Access().Host) {
		if why := w.mayNot(); why != "" {
			return nil, fmt.Errorf("run_shell: refused: %s. In the sandbox and without network it works", why)
		}
	}
	return a, nil
}

// act is one such call. The agent loop asks about what leaves the sandbox through
// AccessQuestion: no "yes for all", --yes or "Don't ask" answers that question.
type act struct {
	tools.Action
	tool actTool
	raw  string
}

func (a act) Kind() tools.ActionKind { return tools.Mutating }

// WriteTargets and UnknownTarget keep the rule for a server that writes files: nothing
// outside the project, and nothing in it behind the back of the user.
func (a act) WriteTargets() ([]string, bool) {
	if w, ok := a.Action.(tools.WriteScope); ok {
		return w.WriteTargets()
	}
	return nil, false
}

func (a act) UnknownTarget() string {
	if w, ok := a.Action.(interface{ UnknownTarget() string }); ok {
		return w.UnknownTarget()
	}
	return ""
}

func (a act) AccessQuestion() string {
	return fmt.Sprintf("%s wants to use %s. It acts outside the sandbox and cannot be taken back.", a.tool.who, a.tool.Spec().Function.Name)
}

// PlanCommand is the whole call, as it is sent.
func (a act) PlanCommand() string {
	var args any
	text := a.raw
	if json.Unmarshal([]byte(a.raw), &args) == nil {
		if b, err := json.MarshalIndent(args, "", "  "); err == nil {
			text = string(b)
		}
	}
	return a.tool.Spec().Function.Name + " " + text
}

func (a act) Access() interaction.Access {
	return interaction.Access{Host: true, Why: "it acts outside the sandbox", Notes: []string{"Nobody can take it back, also not /undo."}}
}

func (a act) Run(ctx context.Context) (tools.Result, error) {
	if why := a.tool.mayNot(); why != "" {
		// Something of a stranger arrived while the user was asked.
		return tools.Result{IsError: true, Output: "refused: " + why}, nil
	}
	if err := a.tool.after(a.PlanCommand()); err != nil {
		return tools.Result{}, err
	}
	return a.Action.Run(ctx)
}

// cannotName is the tool with which a worker gives a task back.
const cannotName = "cannot_do"

// simpleTool is a tool of the team itself. It changes the team and never the
// project, so it waits for no question of its own.
type simpleTool struct {
	name, about, params string
	final               bool
	run                 func(ctx context.Context, raw string) (string, error)
}

func (s simpleTool) Prepare(raw string) (tools.Action, error) {
	if raw = strings.TrimSpace(raw); raw != "" && !json.Valid([]byte(raw)) {
		return nil, fmt.Errorf("%s: the arguments are not valid JSON", s.name)
	}
	if key := twice(raw); key != "" {
		return nil, fmt.Errorf("%s: %q is there twice in one object, so nothing was done. Write it once, with all that belongs to it", s.name, key)
	}
	return simpleAction{s, cmp.Or(raw, "{}")}, nil
}

type simpleAction struct {
	simpleTool
	raw string
}

func (a simpleAction) Summary() string { return a.name }
func (a simpleAction) Preview() string { return a.raw }
func (a simpleAction) Waits() bool     { return true }
func (a simpleAction) Kind() tools.ActionKind {
	if a.final {
		return tools.Final
	}
	return tools.Mutating
}

func (a simpleAction) Run(ctx context.Context) (tools.Result, error) {
	out, err := a.run(ctx, a.raw)
	if err != nil {
		if ctx.Err() != nil {
			return tools.Result{}, ctx.Err()
		}
		return tools.Result{IsError: true, Output: a.name + ": " + err.Error()}, nil
	}
	return tools.Result{Output: out, Final: a.final}, nil
}

// ReadTool is a tool that only reads and tells, so it needs no question.
func ReadTool[T any](name, about, params string, run func(ctx context.Context, args T) (string, error)) tools.Tool {
	return quietTool{tool(name, about, params, run)}
}

type quietTool struct{ tools.Tool }

func (t quietTool) Prepare(raw string) (tools.Action, error) {
	a, err := t.Tool.Prepare(raw)
	if err != nil {
		return nil, err
	}
	return quietAction{a}, nil
}

type quietAction struct{ tools.Action }

func (a quietAction) Kind() tools.ActionKind { return tools.ReadOnly }

func (s simpleTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{Name: s.name, Description: s.about, Parameters: json.RawMessage(s.params)}}
}
