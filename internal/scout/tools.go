package scout

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// BaseTools is the read-only tool set of a scout (design section 5, B3)
// without the conditional entries: recall is added when RAG is enabled, and
// read-only MCP tools (with mcp_find_tool) when the turn offers them. Every
// other tool, the scout tool included, is unknown to a scout.
var BaseTools = []string{"read_file", "list_dir", "find_files", "search", "outline", "run_shell", "web_fetch", tools.WebSearchName, "finish"}

// Names is the exact tool set of one scout.
func Names(rag bool, mcp []tools.Tool) []string {
	names := append([]string(nil), BaseTools...)
	if rag {
		names = append(names, "recall")
	}
	for _, t := range mcp {
		if tools.IsReadOnlyTool(t) {
			names = append(names, t.Spec().Function.Name)
		}
	}
	return names
}

// readOnlyMCP keeps the MCP tools that declare every call read-only.
func readOnlyMCP(list []tools.Tool) []tools.Tool {
	var out []tools.Tool
	for _, t := range list {
		if tools.IsReadOnlyTool(t) {
			out = append(out, t)
		}
	}
	return out
}

// pathTools are the scout file tools that take a "path" argument.
var pathTools = map[string]bool{"read_file": true, "list_dir": true, "find_files": true, "search": true, "outline": true}

// confinedFile keeps a scout file tool inside the project: the parent's read
// tools may read anywhere the user can (minus the sensitive denylist), a
// scout reads only inside the root and the extra roots of the turn.
type confinedFile struct {
	tools.Tool
	guard *safety.Guard
}

func (c confinedFile) Prepare(raw string) (tools.Action, error) {
	var args struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal([]byte(raw), &args)
	if p := strings.TrimSpace(args.Path); p != "" && c.guard != nil {
		abs, err := c.guard.ResolveReadDir(p)
		if err == nil && !c.guard.InsideAllowed(abs) {
			return nil, fmt.Errorf("%s: sub-agents read inside the project only; %s is outside", c.Spec().Function.Name, p)
		}
	}
	return c.Tool.Prepare(raw)
}

// readOnlyShell wraps run_shell for a scout. The registry is built with
// ReadOnlyShell, so a mutating command fails in Prepare; for a lookup turn
// that error escalates the turn to act, which a scout must never do. Here it
// becomes an ordinary tool error the scout sees.
type readOnlyShell struct {
	tools.Tool
	guard *safety.Guard
}

func (r readOnlyShell) Prepare(raw string) (tools.Action, error) {
	a, err := r.Tool.Prepare(raw)
	if errors.Is(err, tools.ErrLookupMutating) {
		return nil, fmt.Errorf("run_shell: sub-agents run read-only commands only; this command is refused")
	}
	if err != nil {
		return a, err
	}
	if cmd, ok := a.(interface{ PlanCommand() string }); ok && r.guard != nil {
		dir := ""
		if c, ok := a.(interface{ EffectiveCwd() string }); ok {
			dir = c.EffectiveCwd()
		}
		if cerr := r.guard.CheckReadInside(cmd.PlanCommand(), dir); cerr != nil {
			return nil, fmt.Errorf("run_shell: sub-agents read inside the project only: %v", cerr)
		}
	}
	return a, nil
}

// confine wraps the scout's shell and file tools with the read-only and
// inside-the-project rules.
func confine(guard *safety.Guard) func(tools.Tool) tools.Tool {
	return func(t tools.Tool) tools.Tool {
		name := t.Spec().Function.Name
		if name == "run_shell" {
			return readOnlyShell{Tool: t, guard: guard}
		}
		if pathTools[name] {
			return confinedFile{Tool: t, guard: guard}
		}
		return t
	}
}
