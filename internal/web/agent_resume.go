package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// Group 3f: the agent chat of a finished/reloaded session. A follow-up to a
// stored agent starts a NEW turn on that session, runs only that agent on its
// stored transcript plus the new message, and streams its frames on the normal
// turn SSE. The lead conversation is never touched: no user message, action,
// turn stats or summary row is written for this turn; only the agent run row's
// transcript is updated (through the existing agent_runs store write).

// AgentTurnRequest is one stored-agent follow-up handed to the app starter.
type AgentTurnRequest struct {
	SessionID string
	Agent     string
	Text      string
	CWD       string
	// Run is the newest stored run of the agent (its masked transcript and the
	// model/effort/tokens spawned with it).
	Run store.AgentRun
}

// AgentTurn is one validated, ready-to-run agent follow-up.
type AgentTurn struct {
	// Run streams the agent's frames through sink and returns the turn result
	// so the web layer can close the turn stream with the existing frames.
	Run func(ctx context.Context, sink event.Sink) turn.Result
}

// AgentTurnFunc builds an AgentTurn, validating the agent (known, owned,
// budget, model) BEFORE a turn is created, so a refusal is a plain 4xx.
type AgentTurnFunc func(ctx context.Context, req AgentTurnRequest) (AgentTurn, error)

// AgentTurnError is a refusal of an agent follow-up with an HTTP status.
type AgentTurnError struct {
	Status  int
	Code    string
	Message string
}

func (e *AgentTurnError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// agentSessionMessageHTTP serves
// POST /api/sessions/{session}/agents/{agent}/messages with {"text": "..."}.
// It starts a new turn on the session (same TurnCreated body as POST
// /api/turns) that runs only the stored agent; its frames carry the agent id
// and stream on the normal turn stream.
func (s *Server) agentSessionMessageHTTP(w http.ResponseWriter, r *http.Request, sessionID, agent string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	if s.opts.Sessions == nil || s.opts.StartAgentTurn == nil {
		writeError(w, http.StatusNotImplemented, "internal", "agent messages are not wired in this adapter yet")
		return
	}
	if !agentIDPattern.MatchString(agent) {
		writeError(w, http.StatusNotFound, "not_found", "agent not found")
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAgentMessageBody)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "body must be {\"text\": \"...\"}")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "message is empty")
		return
	}
	sess, err := s.opts.Sessions.SessionByID(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "session not found")
		return
	}
	if sess.TeamID != nil {
		// A sub-agent has other tools than the worker had, and what it read of strangers
		// would come with it.
		writeError(w, http.StatusConflict, "team", "Write to the lead of the team, or to this worker under Work.")
		return
	}
	runs, err := s.opts.Sessions.ListAgentRuns(r.Context(), sessionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the session agents")
		return
	}
	run, ok := newestAgentRun(runs, agent)
	if !ok {
		// Unknown or not owned by this session: ListAgentRuns is the ownership
		// check, a run never appears under another session.
		writeError(w, http.StatusNotFound, "not_found", "agent not found")
		return
	}
	prepared, err := s.opts.StartAgentTurn(r.Context(), AgentTurnRequest{
		SessionID: sessionID, Agent: agent, Text: text, CWD: sess.CWD, Run: run,
	})
	if err != nil {
		var refusal *AgentTurnError
		if errors.As(err, &refusal) {
			writeError(w, refusal.Status, refusal.Code, refusal.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", "could not start the agent")
		return
	}

	s.turnMu.Lock()
	if s.refuseClosing(w) {
		s.turnMu.Unlock()
		return
	}
	if s.turns[sessionID] != nil {
		s.turnMu.Unlock()
		writeError(w, http.StatusConflict, "busy", "a turn is running in this session; stop it first")
		return
	}
	if len(s.turns) >= s.maxTurns {
		s.turnMu.Unlock()
		writeError(w, http.StatusTooManyRequests, "busy", "too many turns are running in this process")
		return
	}
	lt, tctx := s.newTurn(r.Context(), sessionID, sess.CWD, TurnRequest{SessionID: sessionID, Text: text})
	s.registerTurnLocked(lt)
	s.turnsRun.Go(func() { s.runAgentTurn(tctx, lt, prepared) })
	s.turnMu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"turn_id": lt.id, "session_id": sessionID})
}

// newestAgentRun finds the newest stored run of one agent.
func newestAgentRun(runs []store.AgentRun, agent string) (store.AgentRun, bool) {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Agent == agent {
			return runs[i], true
		}
	}
	return store.AgentRun{}, false
}

// runAgentTurn runs one stored-agent follow-up and closes its stream with the
// existing terminal frames. The lead conversation is untouched: no session
// message row is written and no turn stats/summary is produced; the starter
// writes only the agent run's transcript back.
func (s *Server) runAgentTurn(tctx context.Context, lt *liveTurn, prepared AgentTurn) {
	sink := &webSink{server: s, turn: lt}
	res, recovered := callAgentRun(tctx, prepared, sink)
	cancelled := lt.wasCancelled()
	exitCode := res.ExitCode
	status := statusFor(exitCode)
	if recovered != nil {
		s.logTurnPanic(lt, recovered)
		exitCode, status = 1, event.StatusFailed
	}
	if cancelled {
		exitCode, status = 130, event.StatusAborted
	}
	end := &turnEnd{status: status, exitCode: exitCode, reason: "", durationMS: max(0, timeSinceMS(lt.startedAt)-lt.waitedFor().Milliseconds())}
	if strings.TrimSpace(res.Reason) != "" {
		end.reason = sanitizeReason(res.Reason)
	}
	trace.Log(traceLevelFor(status), "turn", "end", "turn", lt.id, "session", lt.session,
		"status", status, "exit_code", exitCode, "agent_turn", true, "ms", end.durationMS)
	lt.publishEnded(end, nil)
	s.freeTurn(lt)
	lt.finish(exitCode)
}

// callAgentRun runs the starter with panic recovery.
func callAgentRun(ctx context.Context, prepared AgentTurn, sink event.Sink) (res turn.Result, recovered any) {
	defer func() {
		if p := recover(); p != nil {
			recovered = p
		}
	}()
	if prepared.Run == nil {
		return turn.Result{ExitCode: 1, Reason: "agent run is not wired"}, nil
	}
	return prepared.Run(ctx, sink), nil
}

// timeSinceMS is the wall duration of a turn in milliseconds.
func timeSinceMS(started time.Time) int64 {
	if started.IsZero() {
		return 0
	}
	return time.Since(started).Milliseconds()
}

// traceLevelFor maps a terminal status to the trace level used by lead turns.
func traceLevelFor(status string) trace.Level {
	switch status {
	case event.StatusFailed:
		return trace.LevelError
	case event.StatusAborted, event.StatusDoneWithWarnings:
		return trace.LevelWarn
	}
	return trace.LevelInfo
}
