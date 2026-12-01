package web

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	id      string
	session string
	cancel  context.CancelFunc
	mu      sync.Mutex
	frames  []frame
	subs    map[chan frame]struct{}
	done    bool
	exit    int
	pending map[string]*pendingQuestion
	cancelC chan struct{}
}

// newTurn builds the turn state. The caller registers it as the active turn
// under turnMu before starting runTurn, so a turn that finishes at once can
// never leave a stale active pointer behind.
func (s *Server) newTurn(ctx context.Context, sessionID string) (*liveTurn, context.Context) {
	tctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	lt := &liveTurn{id: randomID(), session: sessionID, cancel: cancel, subs: map[chan frame]struct{}{}, cancelC: make(chan struct{})}
	return lt, tctx
}

// runTurn runs one turn on the shared core and closes its stream.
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
	res := s.opts.StartTurn(tctx, req, sink, ask)
	// Free the active slot before the final frame is published: once a client
	// has seen stream_closed, a session stream request must already answer 204
	// instead of replaying the finished turn.
	s.turnMu.Lock()
	if s.active == lt {
		s.active = nil
	}
	s.turnMu.Unlock()
	lt.finish(res.ExitCode)
}

func (lt *liveTurn) finish(code int) {
	lt.mu.Lock()
	lt.done = true
	lt.exit = code
	close(lt.cancelC)
	lt.mu.Unlock()
	data, _ := json.Marshal(map[string]any{"exit_code": code, "status": statusFor(code)})
	lt.publish("stream_closed", data)
	lt.cancel()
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

func (lt *liveTurn) publish(typ string, data []byte) {
	lt.mu.Lock()
	lt.frames = append(lt.frames, frame{id: uint64(len(lt.frames) + 1), typ: typ, data: data})
	if len(lt.frames) > ringMax {
		lt.frames = lt.frames[len(lt.frames)-ringMax:]
	}
	f := lt.frames[len(lt.frames)-1]
	subs := make([]chan frame, 0, len(lt.subs))
	for ch := range lt.subs {
		subs = append(subs, ch)
	}
	lt.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- f:
		default:
		}
	}
}

type webSink struct {
	server *Server
	turn   *liveTurn
	mu     sync.Mutex
}

func (w *webSink) WantsPlanEvents() bool { return true }

func (w *webSink) Emit(e event.Event) {
	if started, ok := e.(event.TurnStarted); ok && w.turn.session != "" {
		// The turn belongs to the session the server resolved before the run,
		// so the opening frame names it for the page.
		started.Session = w.turn.session
		e = started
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
	s.turnMu.Lock()
	active := s.active
	last := s.last
	s.turnMu.Unlock()
	var lt *liveTurn
	if session != "" {
		// A session stream exists only while that session's turn is the active
		// one; a finished turn is never replayed on a session stream.
		if active == nil || active.session != session {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		lt = active
	} else {
		lt = active
		if lt == nil {
			lt = last
		}
	}
	if lt == nil {
		if r.URL.Query().Get("turn") != "" {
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

	lastID, _ := strconv.ParseUint(r.Header.Get("Last-Event-ID"), 10, 64)
	lt.mu.Lock()
	frames := append([]frame(nil), lt.frames...)
	done := lt.done
	ch := make(chan frame, 64)
	if !done {
		lt.subs[ch] = struct{}{}
	}
	lt.mu.Unlock()

	writeFrame := func(f frame) bool {
		if f.id <= lastID {
			return true
		}
		_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", f.id, f.typ, f.data)
		return err == nil
	}
	if lastID > 0 && len(frames) > 0 && lastID < frames[0].id {
		reset, _ := json.Marshal(map[string]any{"reason": "history evicted"})
		_, _ = fmt.Fprintf(w, "event: context_reset\ndata: %s\n\n", reset)
	}
	sentClosed := false
	for _, f := range frames {
		if !writeFrame(f) {
			s.closeSub(lt, ch)
			return
		}
		if f.typ == "stream_closed" {
			sentClosed = true
		}
	}
	flusher.Flush()
	if done {
		s.closeSub(lt, ch)
		return
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			s.closeSub(lt, ch)
			return
		case <-ticker.C:
			_, _ = io.WriteString(w, ": keepalive\n\n")
			flusher.Flush()
		case f, ok := <-ch:
			if !ok {
				return
			}
			if !writeFrame(f) {
				s.closeSub(lt, ch)
				return
			}
			flusher.Flush()
			if f.typ == "stream_closed" {
				sentClosed = true
			}
			if sentClosed {
				s.closeSub(lt, ch)
				return
			}
		}
	}
}

func (s *Server) closeSub(lt *liveTurn, ch chan frame) {
	lt.mu.Lock()
	delete(lt.subs, ch)
	lt.mu.Unlock()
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
	lt, tctx := s.newTurn(r.Context(), sessionID)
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
	id, err := s.opts.Sessions.CreateSession(ctx, store.NewSession{
		Profile: s.opts.Profile, CWD: s.opts.CWD, Mode: turn.SessionMode(req.Intent),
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
		lt.cancel()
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
	var body struct {
		QuestionID string `json:"question_id"`
		Decision   string `json:"decision"`
		Choice     string `json:"choice"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(&body); err != nil {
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
	choice := body.Decision
	if choice == "" {
		choice = body.Choice
	}
	status, msg := lt.answer(body.QuestionID, interaction.Answer{Choice: interaction.Choice(choice)})
	s.turnMu.Unlock()
	if status != 204 {
		writeError(w, status, "bad_request", msg)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
