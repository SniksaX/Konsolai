package web

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const ringMax = 4096

type frame struct {
	id   uint64
	typ  string
	data []byte
}

type liveTurn struct {
	id        string
	session   string
	cancel    context.CancelFunc
	startedAt time.Time
	intent    string
	model     string

	mu        sync.Mutex
	frames    []frame
	nextID    uint64
	subs      map[chan struct{}]struct{}
	done      bool
	exit      int
	cancelled bool
	pending   map[string]*pendingQuestion
	cancelC   chan struct{}
}

// activeTurnJSON is the discovery view of the one running turn. It is served by
// GET /api/turns/active and embedded as active_turn in the bootstrap and in the
// owning session's detail, so a reattaching page can rebuild its live state.
type activeTurnJSON struct {
	TurnID          string          `json:"turn_id"`
	SessionID       string          `json:"session_id"`
	Status          string          `json:"status"`
	StartedAt       string          `json:"started_at"`
	Intent          string          `json:"intent"`
	Model           string          `json:"model"`
	PendingQuestion json.RawMessage `json:"pending_question"`
	LastEventID     uint64          `json:"last_event_id"`
}

// newTurn builds the turn state. The caller registers it as the active turn
// under turnMu before starting runTurn, so a turn that finishes at once can
// never leave a stale active pointer behind.
func (s *Server) newTurn(ctx context.Context, sessionID string, req TurnRequest) (*liveTurn, context.Context) {
	tctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	model := req.Model
	if model == "" {
		model = s.mainModelID()
	}
	lt := &liveTurn{
		id: randomID(), session: sessionID, cancel: cancel, startedAt: time.Now().UTC(),
		intent: req.Intent, model: model,
		subs: map[chan struct{}]struct{}{}, cancelC: make(chan struct{}),
	}
	return lt, tctx
}

// runTurn runs one turn on the shared core and closes its stream. Every path
// ends with exactly one turn_ended frame, then stream_closed, and frees the
// active slot, so a page can never be left without a terminal frame.
func (s *Server) runTurn(tctx context.Context, req TurnRequest, lt *liveTurn) {
	req.SessionID = lt.session
	sink := &webSink{server: s, turn: lt}
	// The page may pick "ask" or "all_safe" for one turn; an absent value keeps
	// the process approval mode. The never-auto rules are inside the policy, so
	// a per-turn mode cannot widen them.
	approval := req.Approval
	if approval == "" {
		approval = s.opts.Approval
	}
	auto := func() bool { return approval == "all_safe" }
	ask := NewInteractor(auto, &webTransport{turn: lt})
	res, recovered := s.callStartTurn(tctx, req, sink, ask)
	cancelled := lt.wasCancelled()
	end := sink.takeEnded()
	switch {
	case recovered != nil:
		// A panic in the turn goroutine must not kill the process or leave the
		// page without a terminal frame: log the stack and end the turn failed.
		s.logTurnPanic(lt, recovered)
		end = &turnEnd{status: event.StatusFailed, exitCode: 1, reason: "internal error"}
	case end == nil:
		// The starter returned without publishing a turn_ended (a pre-turn
		// configuration failure, for instance); synthesize the terminal frame so
		// the page always gets a status and exit code.
		end = &turnEnd{status: statusFor(res.ExitCode), exitCode: res.ExitCode}
	}
	if cancelled && (end.exitCode == 3 || end.exitCode == 130) {
		end.exitCode = 130
		end.status = event.StatusAborted
	}
	if end.reason == "" {
		end.reason = turnReason(end.exitCode, cancelled, sink.errorText())
	}
	lt.publishEnded(end)
	// Free the active slot before the final frame is published: once a client
	// has seen stream_closed, a session stream request must already answer 204
	// instead of replaying the finished turn.
	s.freeActive(lt)
	lt.finish(end.exitCode)
}

// callStartTurn runs the core with panic recovery: a turn goroutine must never
// take the process down or leave the active slot held.
func (s *Server) callStartTurn(tctx context.Context, req TurnRequest, sink event.Sink, ask interaction.Interactor) (res turn.Result, recovered any) {
	defer func() {
		if p := recover(); p != nil {
			recovered = p
		}
	}()
	return s.opts.StartTurn(tctx, req, sink, ask), nil
}

// logTurnPanic writes the panic and its stack to the server's (injectable) log.
func (s *Server) logTurnPanic(lt *liveTurn, value any) {
	logw := s.opts.LogWriter
	if logw == nil {
		logw = os.Stderr
	}
	fmt.Fprintf(logw, "konsolai web: turn %s panicked: %v\n%s\n", lt.id, value, debug.Stack())
}

// freeActive clears the active slot if it still names this turn.
func (s *Server) freeActive(lt *liveTurn) {
	s.turnMu.Lock()
	if s.active == lt {
		s.active = nil
	}
	s.turnMu.Unlock()
}

// reasonURL matches a URL-like token so a raw fallback reason cannot leak an
// endpoint, a connection string or a credential.
var reasonURL = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://\S+`)

// turnReason is the short, sanitized reason carried by a failed or aborted
// turn_ended. A finished turn carries none.
func turnReason(exitCode int, cancelled bool, captured string) string {
	switch exitCode {
	case 0:
		return ""
	case 130:
		if cancelled {
			return "canceled by user"
		}
		return "canceled"
	case 3:
		if cancelled {
			return "canceled by user"
		}
		return "aborted"
	case 6:
		// A refusal has its own status; no extra reason is needed.
		return ""
	}
	return classifyTurnError(captured)
}

// classifyTurnError maps the core's last error line to one short stable phrase.
// Anything unrecognized is sanitized and truncated: a reason never carries a
// URL, SQL, a connection string or a credential.
func classifyTurnError(captured string) string {
	lines := strings.Split(strings.TrimSpace(captured), "\n")
	line := ""
	for i := len(lines) - 1; i >= 0; i-- {
		if trimmed := strings.TrimSpace(lines[i]); trimmed != "" {
			line = trimmed
			break
		}
	}
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "remote use declined"), strings.Contains(lower, "remote confirmation"),
		strings.Contains(lower, "remote use refused"), strings.Contains(lower, "allow_remote is false"):
		return "the remote model was declined"
	case strings.Contains(lower, "stopped responding"), strings.Contains(lower, "idle timeout"):
		return "the model server stopped responding"
	case strings.Contains(lower, "cannot reach the model server"), strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "connection reset"), strings.Contains(lower, "no such host"):
		return "the model server is unreachable"
	case strings.Contains(lower, "timed out"), strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline exceeded"):
		return "the model call timed out"
	case strings.Contains(lower, "no answer"):
		return "the model returned no answer"
	case strings.Contains(lower, "propose_plan"):
		return "the model proposed no plan"
	case strings.Contains(lower, "stopped after") && strings.Contains(lower, "steps"):
		return "the step limit was reached"
	case strings.Contains(lower, "stopped:"):
		return "the task was not completed"
	case strings.Contains(lower, "aborted"):
		return "aborted"
	case strings.Contains(lower, "model server returned an error"):
		return "the model server returned an error"
	case strings.Contains(lower, "session"), strings.Contains(lower, "sql"), strings.Contains(lower, "postgres"):
		return "the session store failed"
	}
	return sanitizeReason(line)
}

// sanitizeReason strips the core prefix and any URL, flattens the line and caps
// its length. It is the last line of defence for the turn_ended reason.
func sanitizeReason(line string) string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "konsolai: ")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = reasonURL.ReplaceAllString(s, "<url>")
	s = strings.Map(func(r rune) rune {
		if r < 32 {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if runes := []rune(s); len(runes) > 120 {
		s = strings.TrimSpace(string(runes[:120])) + "..."
	}
	if s == "" {
		return "turn failed"
	}
	return s
}

// turnEnd is the terminal state of one turn before it is framed: the closed
// status and exit code plus a short sanitized reason for a failed or aborted
// turn.
type turnEnd struct {
	status   string
	exitCode int
	reason   string
}

// turnEndedData is the wire payload of a turn_ended frame.
type turnEndedData struct {
	Status   string `json:"status"`
	ExitCode int    `json:"exit_code"`
	Reason   string `json:"reason,omitempty"`
}

// publishEnded publishes the single turn_ended frame of the turn.
func (lt *liveTurn) publishEnded(end *turnEnd) {
	payload, err := json.Marshal(map[string]any{
		"version": event.Version, "type": "turn_ended",
		"data": turnEndedData{Status: end.status, ExitCode: end.exitCode, Reason: end.reason},
	})
	if err != nil {
		return
	}
	lt.publish("turn_ended", payload)
}

// finish publishes the final stream_closed frame and closes the turn. The done
// flag and the terminal frame become visible in the same critical section, so a
// page that opens the stream in that instant always sees the terminal frame
// before the connection ends.
func (lt *liveTurn) finish(code int) {
	lt.mu.Lock()
	if lt.done {
		lt.mu.Unlock()
		return
	}
	lt.done = true
	lt.exit = code
	data, _ := json.Marshal(map[string]any{"exit_code": code, "status": statusFor(code)})
	subs := lt.appendLocked("stream_closed", data)
	lt.mu.Unlock()
	notifySubs(subs)
	close(lt.cancelC)
	lt.cancel()
}

// markCancelled records the user's stop request so the end frame reports the
// cancellation even when the core exits with its generic abort code.
func (lt *liveTurn) markCancelled() {
	lt.mu.Lock()
	lt.cancelled = true
	lt.mu.Unlock()
	lt.cancel()
}

func (lt *liveTurn) wasCancelled() bool {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	return lt.cancelled
}

func statusFor(code int) string {
	switch code {
	case 0:
		return "finished"
	case 3, 130:
		return "aborted"
	case 6:
		return "refused"
	default:
		return "failed"
	}
}

// publish appends one frame to the ring and wakes the live subscribers.
func (lt *liveTurn) publish(typ string, data []byte) {
	lt.mu.Lock()
	subs := lt.appendLocked(typ, data)
	lt.mu.Unlock()
	notifySubs(subs)
}

// appendLocked appends one frame to the ring and returns the subscribers to
// wake. The id is monotonic: after the ring evicts the oldest frames the ids
// never repeat, so a reconnecting page can dedupe and resume by Last-Event-ID.
func (lt *liveTurn) appendLocked(typ string, data []byte) []chan struct{} {
	lt.nextID++
	lt.frames = append(lt.frames, frame{id: lt.nextID, typ: typ, data: data})
	if len(lt.frames) > ringMax {
		lt.frames = lt.frames[len(lt.frames)-ringMax:]
	}
	subs := make([]chan struct{}, 0, len(lt.subs))
	for ch := range lt.subs {
		subs = append(subs, ch)
	}
	return subs
}

func notifySubs(subs []chan struct{}) {
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// questionPayload builds the question object a question frame carries; the
// active turn API publishes the very same object as pending_question.
func questionPayload(p *pendingQuestion) []byte {
	choices := make([]map[string]string, 0, len(p.q.Choices))
	for _, c := range p.q.Choices {
		choices = append(choices, map[string]string{"label": string(c), "decision": string(c)})
	}
	payload, _ := json.Marshal(map[string]any{
		"question_id": p.id, "kind": p.q.Kind.String(), "title": p.q.Title, "detail": p.q.Detail,
		"choices": choices, "default": string(p.q.Default),
	})
	return payload
}

// view snapshots the discovery fields of the running turn.
func (lt *liveTurn) view() activeTurnJSON {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	return activeTurnJSON{
		TurnID: lt.id, SessionID: lt.session, Status: "running",
		StartedAt: lt.startedAt.UTC().Format(time.RFC3339),
		Intent:    lt.intent, Model: lt.model,
		PendingQuestion: lt.pendingQuestionJSONLocked(),
		LastEventID:     lt.nextID,
	}
}

func (lt *liveTurn) pendingQuestionJSONLocked() json.RawMessage {
	// At most one core question is open at a time; picking the lowest id keeps
	// the view stable if an adapter ever publishes two.
	var chosen *pendingQuestion
	for _, p := range lt.pending {
		if chosen == nil || p.id < chosen.id {
			chosen = p
		}
	}
	if chosen == nil {
		return nil
	}
	return questionPayload(chosen)
}

// activeTurnView is the running turn, or nil when the process is idle.
func (s *Server) activeTurnView() *activeTurnJSON {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if s.active == nil {
		return nil
	}
	view := s.active.view()
	return &view
}

// activeTurnForSession is the running turn when it belongs to the session.
func (s *Server) activeTurnForSession(sessionID string) *activeTurnJSON {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if s.active == nil || s.active.session != sessionID {
		return nil
	}
	view := s.active.view()
	return &view
}

type webSink struct {
	server *Server
	turn   *liveTurn
	mu     sync.Mutex
	ended  *turnEnd
	errBuf []byte
}

// maxCapturedError bounds the turn's captured error text.
const maxCapturedError = 8 << 10

// Write captures the core's error lines for this turn (the runner's Err writer
// is bound to the sink), so turn_ended can carry a reason instead of only an
// exit code. It never fails and never blocks the turn.
func (w *webSink) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.errBuf = append(w.errBuf, p...)
	if len(w.errBuf) > maxCapturedError {
		w.errBuf = append([]byte(nil), w.errBuf[len(w.errBuf)-maxCapturedError:]...)
	}
	w.mu.Unlock()
	return len(p), nil
}

// errorText returns the captured error text of this turn.
func (w *webSink) errorText() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.errBuf)
}

func (w *webSink) WantsPlanEvents() bool { return true }

// takeEnded returns the turn_ended the core published, and forgets it. The
// server publishes it itself once it knows the reason and the final exit code,
// so exactly one terminal frame reaches the ring.
func (w *webSink) takeEnded() *turnEnd {
	w.mu.Lock()
	defer w.mu.Unlock()
	end := w.ended
	w.ended = nil
	return end
}

func (w *webSink) recordEnded(e event.TurnEnded) {
	w.mu.Lock()
	if w.ended == nil {
		w.ended = &turnEnd{status: e.Status, exitCode: e.ExitCode}
	}
	w.mu.Unlock()
}

func (w *webSink) Emit(e event.Event) {
	switch ended := e.(type) {
	case event.TurnStarted:
		if w.turn.session != "" {
			// The turn belongs to the session the server resolved before the run,
			// so the opening frame names it for the page.
			ended.Session = w.turn.session
			e = ended
		}
	case event.TurnEnded:
		w.recordEnded(ended)
		return
	}
	data, err := event.Marshal(e)
	if err != nil {
		return
	}
	w.turn.publish(event.Type(e), data)
}

func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	if s.opts.StartTurn == nil {
		writeError(w, http.StatusNotImplemented, "internal", "event stream is not wired in this adapter yet")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	session := r.URL.Query().Get("session")
	turnID := r.URL.Query().Get("turn")
	s.turnMu.Lock()
	active := s.active
	last := s.last
	s.turnMu.Unlock()
	var lt *liveTurn
	switch {
	case turnID != "":
		// A turn stream names exactly one turn: the live one, or the last
		// finished one so a reattaching page can replay its ring. It never
		// silently streams a different turn.
		if active != nil && active.id == turnID {
			lt = active
		} else if last != nil && last.id == turnID {
			lt = last
		}
	case session != "":
		// A session stream exists only while that session's turn is the active
		// one; a finished turn is never replayed on a session stream.
		if active == nil || active.session != session {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		lt = active
	default:
		lt = active
		if lt == nil {
			lt = last
		}
	}
	if lt == nil {
		if turnID != "" || session != "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeError(w, http.StatusNotFound, "not_found", "no turn stream")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal", "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	// Subscribe before the first snapshot: a frame published in between only
	// sets the wake signal, so the pull loop below never misses or repeats one.
	lastID, _ := strconv.ParseUint(r.Header.Get("Last-Event-ID"), 10, 64)
	signal := make(chan struct{}, 1)
	lt.mu.Lock()
	if lastID > 0 && len(lt.frames) > 0 && lastID < lt.frames[0].id-1 {
		reset, _ := json.Marshal(map[string]any{"version": event.Version, "type": "context_reset", "data": map[string]any{"reason": "history evicted"}})
		_, _ = fmt.Fprintf(w, "event: context_reset\ndata: %s\n\n", reset)
		lastID = lt.frames[0].id - 1
	}
	lt.subs[signal] = struct{}{}
	lt.mu.Unlock()
	defer s.closeSub(lt, signal)

	keepAlive := s.opts.KeepAlive
	if keepAlive <= 0 {
		keepAlive = 20 * time.Second
	}
	ticker := time.NewTicker(keepAlive)
	defer ticker.Stop()

	writeFrame := func(f frame) bool {
		_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", f.id, f.typ, f.data)
		return err == nil
	}
	sent := lastID
	for {
		frames, done := lt.framesAfter(sent)
		for _, f := range frames {
			if !writeFrame(f) {
				return
			}
			sent = f.id
			if f.typ == "stream_closed" {
				flusher.Flush()
				return
			}
		}
		if len(frames) > 0 {
			flusher.Flush()
		}
		if done {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = io.WriteString(w, ": keepalive\n\n")
			flusher.Flush()
		case <-signal:
		}
	}
}

func (s *Server) closeSub(lt *liveTurn, ch chan struct{}) {
	lt.mu.Lock()
	delete(lt.subs, ch)
	lt.mu.Unlock()
}

// framesAfter returns every ring frame newer than id, in id order, plus whether
// the turn has finished.
func (lt *liveTurn) framesAfter(id uint64) ([]frame, bool) {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	out := make([]frame, 0, len(lt.frames))
	for _, f := range lt.frames {
		if f.id > id {
			out = append(out, f)
		}
	}
	return out, lt.done
}

func (s *Server) startTurnHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	if s.opts.StartTurn == nil {
		writeError(w, http.StatusNotImplemented, "internal", "turns are not wired in this adapter yet")
		return
	}
	var req TurnRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid turn request")
		return
	}
	if len(req.Text) > maxBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "bad_request", "turn too large")
		return
	}
	if req.Model != "" && !s.modelAllowed(req.Model) {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown model")
		return
	}
	switch req.Approval {
	case "", "ask", "all_safe":
	default:
		writeError(w, http.StatusBadRequest, "bad_request", "unknown approval mode")
		return
	}
	s.turnMu.Lock()
	if s.active != nil {
		s.turnMu.Unlock()
		writeError(w, http.StatusConflict, "busy", "a turn is already running in this process")
		return
	}
	if req.SessionID == "" {
		req.UpdateRouting = true
	}
	sessionID, status, code, message := s.turnSessionID(w, r, req)
	if status != 0 {
		s.turnMu.Unlock()
		if message != "" {
			writeError(w, status, code, message)
		}
		return
	}
	lt, tctx := s.newTurn(r.Context(), sessionID, req)
	s.active = lt
	s.last = lt
	s.turnMu.Unlock()
	go s.runTurn(tctx, req, lt)
	writeJSON(w, http.StatusCreated, map[string]any{"turn_id": lt.id, "session_id": sessionID})
}

// turnSessionID resolves the session for one turn. A given id must exist; an
// absent one creates a new session, so a turn never resumes an older session
// by cwd or idle time. A nil session service leaves the id empty.
func (s *Server) turnSessionID(w http.ResponseWriter, r *http.Request, req TurnRequest) (string, int, string, string) {
	ctx := r.Context()
	if s.opts.Sessions == nil {
		if req.SessionID != "" {
			return "", http.StatusNotFound, "not_found", "session not found"
		}
		return "", 0, "", ""
	}
	if req.SessionID != "" {
		if _, err := s.opts.Sessions.SessionByID(ctx, req.SessionID); err != nil {
			return "", http.StatusNotFound, "not_found", "session not found"
		}
		return req.SessionID, 0, "", ""
	}
	title := req.Text
	if utf8.RuneCountInString(title) > 80 {
		title = string([]rune(title)[:80])
	}
	// The intent and serving model are only known after the turn's router runs,
	// so the pre-created row carries schema-valid placeholders; the turn writes
	// the routed values back (turn.Request.UpdateRouting).
	var projectID *int64
	if s.opts.ProjectID != nil {
		projectID = s.opts.ProjectID(ctx, s.opts.CWD)
	}
	id, err := s.opts.Sessions.CreateSession(ctx, store.NewSession{
		Profile: s.opts.Profile, ProjectID: projectID, CWD: s.opts.CWD, Mode: turn.SessionMode(req.Intent),
		Model: s.mainModelID(), Title: title,
	})
	if err != nil {
		s.writeSessionCreateError(w, err)
		// The response is already written; the sentinel status stops the caller
		// from writing a second one and from starting a turn with no row.
		return "", http.StatusInternalServerError, "", ""
	}
	return id, 0, "", ""
}

// mainModelID is the configured main model id the bootstrap models list carries
// (the sessions.model column needs a value; an empty configured id is allowed).
func (s *Server) mainModelID() string {
	for _, m := range s.opts.Models {
		if m.Name == "main" {
			return m.Model
		}
	}
	if len(s.opts.Models) > 0 {
		return s.opts.Models[0].Model
	}
	return ""
}

func (s *Server) modelAllowed(name string) bool {
	for _, m := range s.opts.Models {
		if m.Name == name || m.Model == name {
			return true
		}
	}
	return false
}

func (s *Server) turnActionHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/turns/")
	if path == "active" {
		s.activeTurnHTTP(w, r)
		return
	}
	if path == "active/cancel" {
		s.cancelActiveHTTP(w, r)
		return
	}
	id, action, ok := strings.Cut(path, "/")
	_ = id
	if ok && action == "cancel" && r.Method == http.MethodPost {
		s.turnMu.Lock()
		lt := s.active
		if lt == nil || lt.id != id {
			s.turnMu.Unlock()
			writeError(w, http.StatusNotFound, "not_found", "turn not found")
			return
		}
		lt.markCancelled()
		s.turnMu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if ok && action == "answer" {
		s.answerHTTP(w, r, id)
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "turn not found")
}

// cancelActiveHTTP serves POST /api/turns/active/cancel: stop whatever turn is
// running without naming its id. It is idempotent and answers 204 when the
// process is already idle, so a page's Stop button never has to race a turn id.
func (s *Server) cancelActiveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	s.turnMu.Lock()
	lt := s.active
	if lt != nil {
		lt.markCancelled()
	}
	s.turnMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// activeTurnHTTP serves GET /api/turns/active: 204 when no turn runs, else the
// discovery view a page uses to attach to (or stop) a turn it did not start.
func (s *Server) activeTurnHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	if view := s.activeTurnView(); view != nil {
		writeJSON(w, http.StatusOK, view)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func randomID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%x", b)
}

func (s *Server) answerHTTP(w http.ResponseWriter, r *http.Request, turnID string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "bad_request", "method not allowed")
		return
	}
	// The one documented answer shape: the pending question id and the stable
	// decision id of an offered choice. The choice's human label is presentation
	// and never sent back; unknown fields (for example an index-style "choice")
	// are refused so a client can never answer with a list position instead of
	// the decision the server validates.
	var body struct {
		QuestionID string `json:"question_id"`
		Decision   string `json:"decision"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil ||
		strings.TrimSpace(body.QuestionID) == "" || strings.TrimSpace(body.Decision) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid answer")
		return
	}
	s.turnMu.Lock()
	lt := s.active
	if lt == nil || lt.id != turnID {
		s.turnMu.Unlock()
		writeError(w, http.StatusBadRequest, "bad_request", "turn is not active")
		return
	}
	status, msg := lt.answer(body.QuestionID, interaction.Answer{Choice: interaction.Choice(body.Decision)})
	s.turnMu.Unlock()
	if status == 204 && s.opts.AnswerBarrier != nil {
		if barrier := s.opts.AnswerBarrier(turnID); barrier != nil {
			select {
			case <-barrier:
			case <-r.Context().Done():
				return
			}
		}
	}
	if status != 204 {
		writeError(w, status, "bad_request", msg)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
