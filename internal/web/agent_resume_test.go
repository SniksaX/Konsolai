package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// resumeFixture is one stored session with one finished agent and a fake
// agent-turn starter.
type resumeFixture struct {
	server  *Server
	mem     *session.Memory
	session string
	started []AgentTurnRequest
}

func newResumeFixture(t *testing.T, seam AgentTurnFunc) *resumeFixture {
	t.Helper()
	mem := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	id, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", CWD: t.TempDir(), Mode: "act", Model: "m", Title: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mem.RecordAgentRun(ctx, id, store.AgentRun{
		Turn: 1, Agent: "a1", Task: "find main", Status: "done", Model: "m", Effort: "medium",
		TokensIn: 100, TokensOut: 20, Transcript: []byte(`[{"role":"user","content":"find main"}]`),
	}); err != nil {
		t.Fatal(err)
	}
	s := &Server{opts: Options{Sessions: mem, StartAgentTurn: seam, Profile: "p", CWD: t.TempDir()}, maxTurns: 4}
	return &resumeFixture{server: s, mem: mem, session: id}
}

func (f *resumeFixture) post(t *testing.T, agent, body string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/sessions/"+f.session+"/agents/"+agent+"/messages", strings.NewReader(body))
	r.URL.Path = "/api/sessions/" + f.session + "/agents/" + agent + "/messages"
	w := httptest.NewRecorder()
	f.server.sessionOne(w, r)
	var bodyOut struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &bodyOut)
	return w, bodyOut.TurnID
}

// TestAgentResumeFinishedSessionStartsNewTurn pins the reloaded-session path:
// the follow-up creates a NEW turn on that session, runs only the stored agent
// on its transcript + the new message through the normal turn sink, and leaves
// the lead conversation untouched.
func TestAgentResumeFinishedSessionStartsNewTurn(t *testing.T) {
	frameAgent := make(chan string, 1)
	fake := func(_ context.Context, req AgentTurnRequest) (AgentTurn, error) {
		return AgentTurn{Run: func(_ context.Context, sink event.Sink) turn.Result {
			sink.Emit(event.AgentStarted{Agent: req.Agent, Task: req.Text})
			frameAgent <- req.Agent
			return turn.Result{ExitCode: 0}
		}}, nil
	}
	f := newResumeFixture(t, fake)
	w, turnID := f.post(t, "a1", `{"text":"what about tests?"}`)
	if w.Code != http.StatusCreated || turnID == "" {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"session_id":"`+f.session+`"`) {
		t.Fatalf("TurnCreated body %s", w.Body.String())
	}
	if got := <-frameAgent; got != "a1" {
		t.Fatalf("frames agent %q", got)
	}
	// Wait for the agent turn to close, then read its frames: they keep the
	// agent attribution and end with the existing turn_ended/stream_closed.
	var lt *liveTurn
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		lt = f.server.turnForStream(turnID)
		if lt != nil {
			lt.mu.Lock()
			done := lt.done
			lt.mu.Unlock()
			if done {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if lt == nil {
		t.Fatal("the agent turn is not retained")
	}
	lt.mu.Lock()
	frames := append([]frame(nil), lt.frames...)
	lt.mu.Unlock()
	var seenAgent, seenEnded, seenClosed bool
	for _, fr := range frames {
		payload := string(fr.data)
		if strings.Contains(payload, `"agent":"a1"`) {
			seenAgent = true
		}
		if fr.typ == "turn_ended" {
			seenEnded = true
		}
		if fr.typ == "stream_closed" {
			seenClosed = true
		}
	}
	if !seenAgent || !seenEnded || !seenClosed {
		t.Fatalf("agent frames missing attribution/terminal frames: %+v", frames)
	}
	// The lead conversation is not changed: no user message row was written and
	// the agent run rows are untouched by the route.
	msgs, err := f.mem.LoadMessages(context.Background(), f.session)
	if err != nil || len(msgs) != 0 {
		t.Fatalf("lead conversation changed: %v %v", msgs, err)
	}
}

// TestAgentResumeErrors pins the 4xx answers: empty text, unknown session,
// unknown/not-owned agent, a lead turn already running (409), the seam's budget
// refusal, and the unwired adapter (501).
func TestAgentResumeErrors(t *testing.T) {
	ok := func(context.Context, AgentTurnRequest) (AgentTurn, error) {
		return AgentTurn{Run: func(context.Context, event.Sink) turn.Result { return turn.Result{} }}, nil
	}
	f := newResumeFixture(t, ok)
	// Busy: a lead turn is already running in the session.
	f.server.turns = map[string]*liveTurn{f.session: {id: "live", session: f.session}}
	if w, _ := f.post(t, "a1", `{"text":"hi"}`); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "a turn is running") {
		t.Fatalf("busy status %d body %s", w.Code, w.Body.String())
	}
	f.server.turns = nil

	cases := []struct {
		name  string
		agent string
		body  string
		seam  AgentTurnFunc
		want  int
		msg   string
	}{
		{name: "empty", agent: "a1", body: `{"text":"  "}`, want: http.StatusBadRequest, msg: "message is empty"},
		{name: "bad json", agent: "a1", body: `{`, want: http.StatusBadRequest, msg: "body must be"},
		{name: "unknown agent", agent: "a9", body: `{"text":"hi"}`, want: http.StatusNotFound, msg: "agent not found"},
		{name: "bad agent id", agent: "x", body: `{"text":"hi"}`, want: http.StatusNotFound, msg: "agent not found"},
		{name: "budget", agent: "a1", body: `{"text":"hi"}`, want: http.StatusConflict, msg: "agent budget exhausted",
			seam: func(context.Context, AgentTurnRequest) (AgentTurn, error) {
				return AgentTurn{}, &AgentTurnError{Status: http.StatusConflict, Code: "conflict", Message: "agent budget exhausted"}
			}},
		{name: "unwired", agent: "a1", body: `{"text":"hi"}`, want: http.StatusNotImplemented, msg: "not wired"},
		{name: "internal", agent: "a1", body: `{"text":"hi"}`, want: http.StatusInternalServerError, msg: "could not start",
			seam: func(context.Context, AgentTurnRequest) (AgentTurn, error) { return AgentTurn{}, context.Canceled }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seam := tc.seam
			if seam == nil && tc.name != "unwired" {
				seam = ok
			}
			f := newResumeFixture(t, seam)
			w, _ := f.post(t, tc.agent, tc.body)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
			if tc.msg != "" && !strings.Contains(w.Body.String(), tc.msg) {
				t.Fatalf("body %s misses %q", w.Body.String(), tc.msg)
			}
		})
	}
	// Unknown session: reuse the fixture but point the path at another id.
	r := httptest.NewRequest(http.MethodPost, "/api/sessions/nope/agents/a1/messages", strings.NewReader(`{"text":"hi"}`))
	w := httptest.NewRecorder()
	f.server.sessionOne(w, r)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "session not found") {
		t.Fatalf("unknown session %d %s", w.Code, w.Body.String())
	}
}
