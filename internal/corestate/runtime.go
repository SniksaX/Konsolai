// Package corestate owns the mutable policy state of one core runtime.
//
// A Runtime is created once at process entry (or once per isolated core, so
// another session in the same process has its own) and passed down explicitly. Two Runtime values never share a
// decision: a remote-use decline, an MCP private-server confirmation, or an llm
// tool_choice/reasoning downgrade held by one is invisible to the other.
//
// Not every package-level cache belongs here. Pure caches stay where they are:
// they memoize facts and never change a decision. Classification for this
// batch:
//
//	runtime policy (moved here)
//	  - remote-use decision, prompt hook, paint hooks, interactive check,
//	    session token total (config/remote_gate.go wiring is integrator-owned)
//	  - MCP private-server asked/ok decisions (turn/mcp.go)
//	  - llm forced-tool_choice downgrade, reasoning_effort fallback, and
//	    rate-limit memory (llm/client.go)
//	pure cache (stays, documented at the declaration)
//	  - config host classification (config/remote.go remoteCache)
//	  - llm reachability (llm/reach.go reachCache)
//	  - mcp manager sessions and cached tool lists
//	  - tools DNS lookup and shell quiet-duration test hooks
//	config snapshot (stays, per profile and re-read each turn)
//	  - MCP trust/private labels and allow/deny globs (turn.MCPRuntime.Profile)
package corestate

import "sync"

// Options configures a Runtime.
type Options struct {
	// RemotePrompt answers the remote-use question for one host. Nil means the
	// caller has no prompt hook; RemoteDecision.Ask then fails clearly.
	RemotePrompt func(host string) (bool, error)
	// RemoteInteractive reports whether a terminal can answer that question.
	// Nil means no interactive terminal.
	RemoteInteractive func() bool
	// RemoteCommandHint adds the REPL's "/remote allow" recovery hint to a
	// remote-decline message. One-shot runs leave it false: a one-shot has no
	// slash commands.
	RemoteCommandHint bool
	// PerChat says that chats run side by side, as in the web page. An answer to
	// a remote model, a web search or a private MCP server then counts only for
	// the chat that showed the question, and a call without a chat is refused.
	// A terminal has one chat at a time and leaves it false.
	PerChat bool
}

// Runtime is the mutable state of one core. Nil accessors return nil so a
// caller may pass a nil Runtime while the entry wiring is still partial.
type Runtime struct {
	remote *RemoteDecision
	mcp    *MCPState
	llm    *LLMPolicy
}

// New creates the mutable state for one core.
func New(opts Options) *Runtime {
	rt := &Runtime{
		remote: NewRemoteDecision(opts.RemotePrompt, opts.RemoteInteractive),
		mcp:    NewMCPState(),
		llm:    NewLLMPolicy(),
	}
	rt.remote.SetCommandHint(opts.RemoteCommandHint)
	rt.remote.perChat, rt.mcp.perChat = opts.PerChat, opts.PerChat
	return rt
}

// Remote returns the remote-use decision and prompt hooks.
func (r *Runtime) Remote() *RemoteDecision {
	if r == nil {
		return nil
	}
	return r.remote
}

// MCP returns the MCP private-server decisions.
func (r *Runtime) MCP() *MCPState {
	if r == nil {
		return nil
	}
	return r.mcp
}

// LLM returns the shared llm downgrade and rate-limit memory. Clients attached
// to this Runtime share it; clients without a Runtime keep their own.
func (r *Runtime) LLM() *LLMPolicy {
	if r == nil {
		return nil
	}
	return r.llm
}

// SessionState is the per-session handle passed into one turn. It shares its
// Runtime's policy today; the handle lets one session take a narrower view
// without a new global.
type SessionState struct {
	mu      sync.Mutex
	runtime *Runtime
}

// NewSession returns a session handle over this Runtime.
func (r *Runtime) NewSession() *SessionState {
	return &SessionState{runtime: r}
}

// Runtime returns the shared policy, or nil for a zero SessionState.
func (s *SessionState) Runtime() *Runtime {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runtime
}

// Remote returns the process runtime's remote decision.
func (s *SessionState) Remote() *RemoteDecision { return s.Runtime().Remote() }

// MCP returns the process runtime's MCP decisions.
func (s *SessionState) MCP() *MCPState { return s.Runtime().MCP() }

// LLM returns the process runtime's llm policy memory.
func (s *SessionState) LLM() *LLMPolicy { return s.Runtime().LLM() }
