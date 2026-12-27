package agent

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/trace"
)

func hasProposePlan(msg llm.Message) bool { return hasCall(msg, "propose_plan") }

func hasFinishCall(msg llm.Message) bool { return hasCall(msg, "finish") }

func hasCall(msg llm.Message, tool string) bool {
	return slices.ContainsFunc(msg.ToolCalls, func(c llm.ToolCall) bool { return c.Function.Name == tool })
}

func proposePlanValid(reg *tools.Registry, msg llm.Message) bool {
	if reg == nil {
		return true
	}
	tool, ok := reg.Get("propose_plan")
	if !ok {
		return false
	}
	for _, c := range msg.ToolCalls {
		if c.Function.Name != "propose_plan" {
			continue
		}
		if _, err := tool.Prepare(c.Function.Arguments); err != nil {
			return false
		}
	}
	return true
}

// mutatingSpecs narrows a step to the tools that change things. An MCP tool is
// one of them: the plan may have been approved only to call it, so dropping it
// would leave the model nothing to execute the plan with.
func mutatingSpecs(specs []llm.ToolSpec, reg *tools.Registry) []llm.ToolSpec {
	keep := map[string]bool{
		"write_file": true, "edit_file": true, "run_shell": true,
		"export_doc": true, "remember": true, "finish": true, tools.StartAppName: true,
	}
	out := make([]llm.ToolSpec, 0, 6)
	for _, s := range specs {
		if keep[s.Function.Name] || mcpBackedSpec(reg, s.Function.Name) {
			out = append(out, s)
		}
	}
	return out
}

// writesElsewhere reports a tool that changes something and that all has, for a
// mode that does not offer it.
func writesElsewhere(all *tools.Registry, name string) bool {
	if all == nil {
		return false
	}
	t, ok := all.Get(name)
	switch name {
	case "write_file", "edit_file", "export_doc", "remember", tools.StartAppName:
		return ok
	}
	return mcpBackedSpec(all, name) && !tools.IsReadOnlyTool(t)
}

// lookupStepsUp ends a lookup at an attempt to change something. The caller
// reruns the turn as act. The page shows no refused row for it; the trace still
// names the call and the reason.
func lookupStepsUp(state *runState, call llm.ToolCall) error {
	trace.Log(trace.LevelWarn, "tool", "rejected", "name", call.Function.Name, "call_id", call.ID,
		"reason", tools.ErrLookupMutating.Error()+"; the turn continues as act")
	state.skipSummary = true
	return tools.ErrLookupMutating
}

// mcpBackedSpec reports whether the named tool calls an MCP server.
func mcpBackedSpec(reg *tools.Registry, name string) bool {
	if reg == nil {
		return false
	}
	t, ok := reg.Get(name)
	if !ok {
		return false
	}
	m, ok := t.(tools.MCPBacked)
	return ok && m.MCPBacked()
}

func exportOnlySpecs(specs []llm.ToolSpec) []llm.ToolSpec {
	out := make([]llm.ToolSpec, 0, 2)
	for _, s := range specs {
		if s.Function.Name == "export_doc" || s.Function.Name == "finish" {
			out = append(out, s)
		}
	}
	return out
}

func docsPlannedWriteNote(files []string) string {
	for _, f := range files {
		if strings.HasSuffix(strings.ToLower(f), ".md") {
			return "Write " + f + " with write_file now."
		}
	}
	return "Write the planned Markdown file with write_file now."
}

// prePlanSpecs is what the model may call before the plan is approved: the
// read-only explorers plus propose_plan. A mutating tool is not offered, so a
// build turn cannot waste its first call on "call propose_plan first".
func prePlanSpecs(specs []llm.ToolSpec) []llm.ToolSpec {
	keep := map[string]bool{
		"propose_plan": true,
		"read_file":    true, "list_dir": true, "find_files": true,
		"outline": true, "recall": true, "web_fetch": true, tools.WebSearchName: true,
		"mcp_find_tool": true, tools.SearchSharedName: true, tools.ReadSharedName: true,
		// v0.8: the read-only scouts explore before the plan like the
		// explorers above; the tool exists only while agents are enabled.
		"scout": true,
	}
	out := make([]llm.ToolSpec, 0, len(keep))
	for _, s := range specs {
		if keep[s.Function.Name] {
			out = append(out, s)
		}
	}
	return out
}

func planOnlySpecs(specs []llm.ToolSpec) []llm.ToolSpec {
	for _, s := range specs {
		if s.Function.Name == "propose_plan" {
			return []llm.ToolSpec{s}
		}
	}
	return nil
}

func canonicalJSON(raw string) string {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return string(b)
}

func filePathOf(a tools.Action) (string, bool) {
	type hasPath interface{ FilePath() string }
	p, ok := a.(hasPath)
	if !ok {
		return "", false
	}
	return p.FilePath(), true
}

func wantsDocExport(request string, files []string) bool {
	if strings.Contains(strings.ToLower(request), ".pdf") || strings.Contains(strings.ToLower(request), ".html") {
		return true
	}
	for _, f := range files {
		fl := strings.ToLower(f)
		if strings.Contains(fl, ".pdf") || strings.Contains(fl, ".html") {
			return true
		}
	}
	return false
}

func planFilesOf(a tools.Action) []string {
	type hasFiles interface{ PlanFiles() []string }
	p, ok := a.(hasFiles)
	if !ok {
		return nil
	}
	return p.PlanFiles()
}

func planCmdsOf(a tools.Action) []string {
	type hasCmds interface{ PlanCommands() []string }
	p, ok := a.(hasCmds)
	if !ok {
		return nil
	}
	return p.PlanCommands()
}

func RestoreApprovedPlan(msgs []llm.Message) (files, cmds []string, text string, ok bool) {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != llm.RoleAssistant {
			continue
		}
		for _, tc := range m.ToolCalls {
			if tc.Function.Name != "propose_plan" {
				continue
			}
			approved := false
			for j := i + 1; j < len(msgs); j++ {
				if msgs[j].Role == llm.RoleTool && msgs[j].ToolCallID == tc.ID && strings.Contains(msgs[j].Content, "plan approved") {
					approved = true
					break
				}
				if msgs[j].Role == llm.RoleAssistant {
					break
				}
			}
			if !approved {
				continue
			}
			var args struct {
				Summary  string   `json:"summary"`
				Steps    []string `json:"steps"`
				Files    []string `json:"files"`
				Commands []string `json:"commands"`
			}
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				continue
			}
			text = args.Summary + "\n" + strings.Join(args.Steps, "\n") + "\n" + strings.Join(args.Files, "\n") + "\n" + strings.Join(args.Commands, "\n")
			return args.Files, args.Commands, text, true
		}
	}
	return nil, nil, "", false
}

func planStepsOf(a tools.Action) []string {
	type hasSteps interface{ PlanSteps() []string }
	if p, ok := a.(hasSteps); ok {
		return p.PlanSteps()
	}
	return nil
}

func planToolsOf(a tools.Action) []string {
	type hasTools interface{ PlanTools() []string }
	if p, ok := a.(hasTools); ok {
		return p.PlanTools()
	}
	return nil
}

// mcpIdentity returns the server:tool identity of a bridge action.
func mcpIdentity(a tools.Action) (server, tool string, ok bool) {
	type hasMCP interface {
		MCPServer() string
		MCPTool() string
	}
	p, ok := a.(hasMCP)
	if !ok {
		return "", "", false
	}
	return p.MCPServer(), p.MCPTool(), true
}

// mcpInPlan reports whether the exposed name or server:tool pair was declared
// in the approved plan.
func mcpInPlan(declared []string, exposed, server, tool string) bool {
	for _, d := range declared {
		d = strings.TrimSpace(d)
		if d == exposed || d == server+":"+tool || d == server+"__"+tool {
			return true
		}
	}
	return false
}

func planTextOf(a tools.Action) string {
	type hasText interface{ PlanText() string }
	if p, ok := a.(hasText); ok {
		return p.PlanText()
	}
	return a.Summary() + "\n" + a.Preview()
}

func commandOf(a tools.Action) (string, bool) {
	type hasCmd interface{ PlanCommand() string }
	p, ok := a.(hasCmd)
	if !ok {
		return "", false
	}
	return p.PlanCommand(), true
}

func inPlanCmd(cmds []string, cmd string) bool {
	ok, _ := safety.MatchPlan(safety.Plan{Commands: cmds}, cmd)
	return ok
}

// inPlanPath matches a planned file against one the action writes. Plan files
// are repo-relative and action paths are relative to the guard base (the cwd),
// so both are compared as absolute paths. Empty bases keep the plain
// comparison.
func inPlanPath(files []string, path, root, base string) bool {
	abs := planAbs(path, base)
	for _, f := range files {
		if planAbs(f, root) == abs {
			return true
		}
	}
	return false
}

func planAbs(p, base string) string {
	p = strings.TrimSpace(p)
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, filepath.FromSlash(p)))
}

func identicalRejectLimit(cfg Config) int {
	if cfg.IdenticalRejects > 0 {
		return cfg.IdenticalRejects
	}
	return 2
}

func toolProtocolValid(msgs []llm.Message) bool {
	pending := map[string]bool{}
	for _, m := range msgs {
		switch m.Role {
		case llm.RoleAssistant:
			pending = map[string]bool{}
			for _, c := range m.ToolCalls {
				if c.ID != "" {
					pending[c.ID] = true
				}
			}
		case llm.RoleTool:
			if m.ToolCallID == "" || !pending[m.ToolCallID] {
				return false
			}
		}
	}
	return true
}

// offerPlannedTools makes the MCP tools an approved plan named callable
// functions. When the catalog is behind mcp_find_tool the plan's tools are not
// in the tools array; the find tool resolves them, so the executing steps call
// them directly and never search for them.
func offerPlannedTools(cfg Config, specs []llm.ToolSpec, planned []string) (Config, []llm.ToolSpec) {
	if len(planned) == 0 || cfg.Tools == nil {
		return cfg, specs
	}
	find, ok := cfg.Tools.Get(tools.MCPFindToolName)
	if !ok {
		return cfg, specs
	}
	resolver, ok := find.(tools.PlanResolver)
	if !ok {
		return cfg, specs
	}
	extra := resolver.ResolvePlanTools(planned)
	if len(extra) == 0 {
		return cfg, specs
	}
	cfg.Tools = cfg.Tools.Add(extra...)
	return cfg, cfg.Tools.Specs()
}
