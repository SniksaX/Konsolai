package web

import (
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// v0.8 read-only scouts on the page: the per-agent Stop route and the frame
// helpers that keep a scout's tool rows apart from the main agent's.

// maxFrameArguments caps the tool-call arguments a tool_started frame carries.
const maxFrameArguments = 4 << 10

// agentIDPattern is the scout id the core assigns ("a1", "a2", ...).
var agentIDPattern = regexp.MustCompile(`^a[0-9]{1,4}$`)

// toolKey is the live key of one tool call: the call id, prefixed by the scout
// id for a scout's call, so two agents that reuse a call id never share a row.
func toolKey(agent, id string) string {
	if agent == "" {
		return id
	}
	return agent + ":" + id
}

// frameArguments caps raw tool-call arguments on a rune boundary.
func frameArguments(raw string) string {
	if len(raw) <= maxFrameArguments {
		return raw
	}
	cut := maxFrameArguments
	for cut > 0 && !utf8.RuneStart(raw[cut]) {
		cut--
	}
	return raw[:cut]
}

// frameTime is the server time stamped on a live frame.
func frameTime() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// AttachScoutStop keeps the stop function of the turn's scouts, so the page can
// stop one scout while the main agent and the other scouts go on.
func (w *webSink) AttachScoutStop(stop func(agent string) bool) {
	w.turn.mu.Lock()
	w.turn.scoutStop = stop
	w.turn.mu.Unlock()
}

// stopScout stops one running scout of the turn; false when none runs.
func (lt *liveTurn) stopScout(agent string) bool {
	lt.mu.Lock()
	stop := lt.scoutStop
	lt.mu.Unlock()
	return stop != nil && stop(agent)
}

// stopAgentHTTP serves POST /api/turns/{id}/agents/{agent}/cancel: 204 when
// the scout was running and is now stopping, 404 when the turn or the scout is
// not running.
func (s *Server) stopAgentHTTP(w http.ResponseWriter, r *http.Request, turnID, rest string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	agent, action, ok := strings.Cut(strings.TrimPrefix(rest, "agents/"), "/")
	if !ok || action != "cancel" || !agentIDPattern.MatchString(agent) {
		writeError(w, http.StatusNotFound, "not_found", "agent not found")
		return
	}
	lt := s.activeTurnByID(turnID)
	if lt == nil {
		writeError(w, http.StatusNotFound, "not_found", "turn not found")
		return
	}
	if !lt.stopScout(agent) {
		writeError(w, http.StatusNotFound, "not_found", "agent not running")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
