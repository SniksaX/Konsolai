package corestate

import (
	"context"
	"errors"
	"sync"
)

// MCPState is the mutable MCP policy of one core: one private-server
// confirmation per runtime or per chat, remembered for both allow and refuse. The
// per-server trust and private labels stay a config snapshot in the caller
// (turn.MCPRuntime re-reads its profile each turn); only the confirmation
// decisions are session state.
type MCPState struct {
	mu    sync.Mutex
	asked map[string]bool
	ok    map[string]bool
	// perChat is Options.PerChat. It never changes.
	perChat bool
}

// key names the answer of a chat for a server. ok is false for a call that does
// not say its chat although it must.
func (s *MCPState) key(chat, server string) (key string, ok bool) {
	chat, ok = scope(s.perChat, chat)
	return chat + "\x00" + server, ok
}

// NewMCPState creates empty confirmation maps.
func NewMCPState() *MCPState {
	return &MCPState{asked: map[string]bool{}, ok: map[string]bool{}}
}

// PrivateAllowed is ChatPrivateAllowed for a runtime with one chat at a time.
func (s *MCPState) PrivateAllowed(server string, remoteMain, yes bool, confirm func(string) (bool, error)) bool {
	return s.ChatPrivateAllowed("", server, remoteMain, yes, confirm)
}

// ChatPrivateAllowed applies the private-server rule for a remote main model:
// one confirmation per chat, or per runtime with one chat at a time, remembered
// for both allow and refuse. A local main model needs none. yes skips the
// prompt. A nil confirm refuses unless yes. A stop at the question of a chat is
// no answer.
func (s *MCPState) ChatPrivateAllowed(chat, server string, remoteMain, yes bool, confirm func(string) (bool, error)) bool {
	if !remoteMain {
		return true
	}
	if s == nil {
		return false
	}
	key, known := s.key(chat, server)
	if !known {
		return false
	}
	s.mu.Lock()
	if s.ok[key] {
		s.mu.Unlock()
		return true
	}
	if s.asked[key] {
		s.mu.Unlock()
		return false
	}
	s.mu.Unlock()
	ok := false
	if yes {
		ok = true
	} else if confirm != nil {
		allow, err := confirm(server)
		if s.perChat && errors.Is(err, context.Canceled) {
			return false
		}
		ok = err == nil && allow
	}
	s.mu.Lock()
	s.asked[key] = true
	if ok {
		s.ok[key] = true
	}
	s.mu.Unlock()
	return ok
}

// PrivateConfirmed is ChatPrivateConfirmed for a runtime with one chat at a time.
func (s *MCPState) PrivateConfirmed(server string) bool { return s.ChatPrivateConfirmed("", server) }

// ChatPrivateConfirmed reports whether a private server was already allowed in
// this chat. It never prompts.
func (s *MCPState) ChatPrivateConfirmed(chat, server string) bool {
	if s == nil {
		return false
	}
	key, ok := s.key(chat, server)
	s.mu.Lock()
	defer s.mu.Unlock()
	return ok && s.ok[key]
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
