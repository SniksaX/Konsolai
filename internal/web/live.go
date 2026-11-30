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

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
)

const ringMax = 4096

type frame struct {
	id   uint64
	typ  string
	data []byte
}

type liveTurn struct {
	id      string
	cancel  context.CancelFunc
	mu      sync.Mutex
	frames  []frame
	subs    map[chan frame]struct{}
	done    bool
	exit    int
	pending map[string]*pendingQuestion
	cancelC chan struct{}
}

func (s *Server) newTurn(ctx context.Context, req TurnRequest) (*liveTurn, context.Context) {
	id := randomID()
	tctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	lt := &liveTurn{id: id, cancel: cancel, subs: map[chan frame]struct{}{}, cancelC: make(chan struct{})}
	go func() {
		sink := &webSink{server: s, turn: lt}
		auto := func() bool { return s.opts.Approval == "all_safe" }
		ask := interaction.NewPolicy(auto, &webTransport{turn: lt})
		res := s.opts.StartTurn(tctx, req, sink, ask)
		lt.finish(res.ExitCode)
		s.turnMu.Lock()
		if s.active == lt {
			s.active = nil
		}
		s.turnMu.Unlock()
	}()
	return lt, tctx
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
	case 3:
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
	s.turnMu.Lock()
	lt := s.active
	if lt == nil {
		lt = s.last
	}
	s.turnMu.Unlock()
	if lt == nil {
		if r.URL.Query().Get("session") != "" || r.URL.Query().Get("turn") != "" {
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
	s.turnMu.Lock()
	if s.active != nil {
		s.turnMu.Unlock()
		writeError(w, http.StatusConflict, "busy", "a turn is already running in this process")
		return
	}
	lt, _ := s.newTurn(r.Context(), req)
	s.active = lt
	s.last = lt
	s.turnMu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"turn_id": lt.id, "session_id": ""})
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
		writeError(w, http.StatusConflict, "busy", "turn is not active")
		return
	}
	choice := body.Decision
	if choice == "" {
		choice = body.Choice
	}
	status, msg := lt.answer(body.QuestionID, interaction.Answer{Choice: interaction.Choice(choice)})
	s.turnMu.Unlock()
	if status != 204 {
		code := "bad_request"
		if status == 409 {
			code = "busy"
		}
		writeError(w, status, code, msg)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
