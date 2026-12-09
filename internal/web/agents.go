package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/scout"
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

// AttachScoutRename keeps the session's agent rename function, so the page
// can rename one agent by id.
func (w *webSink) AttachScoutRename(rename func(agent, name string) (string, error)) {
	w.turn.mu.Lock()
	w.turn.scoutRename = rename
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
	if ok && action == "rename" && agentIDPattern.MatchString(agent) {
		s.renameAgentHTTP(w, r, turnID, agent)
		return
	}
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

// maxRenameBody caps the rename request body.
const maxRenameBody = 4 << 10

// renameAgentHTTP serves POST /api/turns/{id}/agents/{agent}/rename with
// {"name": "..."}: 200 with {"agent", "name"} (the name as stored, slugged),
// 400 for a bad body or a refused name, 404 when the turn or the agent is
// unknown. Names live in memory; the id stays the key.
func (s *Server) renameAgentHTTP(w http.ResponseWriter, r *http.Request, turnID, agent string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	lt := s.activeTurnByID(turnID)
	if lt == nil {
		writeError(w, http.StatusNotFound, "not_found", "turn not found")
		return
	}
	lt.mu.Lock()
	rename := lt.scoutRename
	lt.mu.Unlock()
	if rename == nil {
		writeError(w, http.StatusNotFound, "not_found", "agent not found")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRenameBody)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "body must be {\"name\": \"...\"}")
		return
	}
	name, err := rename(agent, body.Name)
	if errors.Is(err, scout.ErrNoAgent) {
		writeError(w, http.StatusNotFound, "not_found", "agent not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", redact.String(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"agent": agent, "name": redact.String(name)})
}
