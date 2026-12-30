package agent

import (
	"crypto/sha256"
	"errors"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// ErrStalled ends a turn whose last stallLimit steps produced no new tool
// result, no failure that the model had not seen, and no plan. A call that is
// refused never ran, so it brings nothing.
var ErrStalled = errors.New("agent: three steps in a row produced no new tool result or plan")

// stallLimit is how many consecutive steps without progress end a turn.
const stallLimit = 3

// ErrMarkupLeak ends a turn whose final answer was tool-call markup written as
// text: the one plain line replaced it, so no answer was shown and the turn did
// not complete. It exits like the stall stop.
var ErrMarkupLeak = errors.New("agent: the model answered with tool-call markup, so no answer was shown")

// markupNudge asks the model to use the tool interface after it printed a tool
// call as text.
const markupNudge = "Your last reply contained tool-call markup (<tool_call> or <function=...>) as plain text, so nothing ran. Call tools through the function-calling interface, or answer in plain text without markup."

// markupLine replaces a final answer that still holds tool-call markup after
// the nudge.
const markupLine = "The model answered with tool-call markup instead of text, so no answer is shown. Ask again or try another model."

// leaksToolMarkup reports a reply that holds a tool call written as text.
func leaksToolMarkup(text string) bool {
	low := strings.ToLower(text)
	return strings.Contains(low, "<tool_call>") || strings.Contains(low, "<function=")
}

// noteProgress records one successful tool result and reports whether it is new
// this turn. A plan is always progress. For the MCP tools and their find tool
// the same call with the same output is not; other tools repeat legitimately
// (a build, a read after an edit), so any success counts for them.
func (s *runState) noteProgress(name, args, output string, kind tools.ActionKind, tool tools.Tool) bool {
	if kind == tools.Plan {
		return true
	}
	if _, mcp := tool.(tools.MCPBacked); !mcp && name != tools.MCPFindToolName {
		return true
	}
	if s.seenResult == nil {
		s.seenResult = map[string]struct{}{}
	}
	sum := sha256.Sum256([]byte(output))
	key := name + "\x00" + args + "\x00" + string(sum[:])
	if _, dup := s.seenResult[key]; dup {
		return false
	}
	s.seenResult[key] = struct{}{}
	return true
}

// newFailure reports a failure that the model has not seen in this round: news,
// such as a test that fails in another way. The same command with the same
// result is none, and what differs only in a time or an address is the same.
func (s *runState) newFailure(name, args, folder, cmd, output string) bool {
	if cmd != "" {
		args, output = folder+"\x00"+foldSpace(cmd), sameResult(output)
	}
	key := name + "\x00" + args + "\x00" + output
	if s.failedWith[key] {
		return false
	}
	if s.failedWith == nil {
		s.failedWith = map[string]bool{}
	}
	s.failedWith[key] = true
	return true
}

// retireExhausted drops a tool that says it has nothing left to offer (the MCP
// find tool after its last search), so the model is not shown a tool that only
// refuses.
func retireExhausted(cfg Config, specs []llm.ToolSpec, name string, tool tools.Tool) (Config, []llm.ToolSpec) {
	r, ok := tool.(interface{ Exhausted() bool })
	if !ok || !r.Exhausted() {
		return cfg, specs
	}
	cfg.Tools = cfg.Tools.Without(name)
	return cfg, cfg.Tools.Specs()
}
