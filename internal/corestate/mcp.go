package corestate

import "sync"

// MCPState is the mutable MCP policy of one core: one private-server
// confirmation per runtime, remembered for both allow and refuse. The
// per-server trust and private labels stay a config snapshot in the caller
// (turn.MCPRuntime re-reads its profile each turn); only the confirmation
// decisions are session state.
type MCPState struct {
	mu    sync.Mutex
	asked map[string]bool
	ok    map[string]bool
}

// NewMCPState creates empty confirmation maps.
func NewMCPState() *MCPState {
	return &MCPState{asked: map[string]bool{}, ok: map[string]bool{}}
}

// PrivateAllowed applies the private-server rule for a remote main model: one
// confirmation per runtime, remembered for both allow and refuse. A local main
// model needs none. yes skips the prompt. A nil confirm refuses unless yes.
func (s *MCPState) PrivateAllowed(server string, remoteMain, yes bool, confirm func(string) (bool, error)) bool {
	if !remoteMain {
		return true
	}
	if s == nil {
		return false
	}
	s.mu.Lock()
	if s.ok[server] {
		s.mu.Unlock()
		return true
	}
	if s.asked[server] {
		s.mu.Unlock()
		return false
	}
	s.mu.Unlock()
	ok := false
	if yes {
		ok = true
	} else if confirm != nil {
		allow, err := confirm(server)
		ok = err == nil && allow
	}
	s.mu.Lock()
	s.asked[server] = true
	if ok {
		s.ok[server] = true
	}
	s.mu.Unlock()
	return ok
}

// PrivateConfirmed reports whether a private server was already allowed in this
// runtime. It never prompts.
func (s *MCPState) PrivateConfirmed(server string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ok[server]
}

// Reset forgets every private-server answer.
func (s *MCPState) Reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.asked = map[string]bool{}
	s.ok = map[string]bool{}
	s.mu.Unlock()
}
