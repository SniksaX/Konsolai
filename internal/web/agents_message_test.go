package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/scout"
)

// messageServer is a minimal server with one live turn whose agent-chat hook is
// under test.
func messageServer(t *testing.T, send func(agent, text string) error) (*Server, *liveTurn) {
	t.Helper()
	lt := &liveTurn{id: "t1", session: "s1"}
	lt.scoutMessage = send
	s := &Server{turns: map[string]*liveTurn{"s1": lt}}
	return s, lt
}

func messageRequest(t *testing.T, method, agent, body string) (*http.Request, *httptest.ResponseRecorder) {
	t.Helper()
	r := httptest.NewRequest(method, "/api/turns/t1/agents/"+agent+"/messages", strings.NewReader(body))
	return r, httptest.NewRecorder()
}

// TestAgentMessageRouteRunningQueues is the running-agent route: the page's
// message is accepted with the turn body and handed to the queue sender once.
func TestAgentMessageRouteRunningQueues(t *testing.T) {
	var gotAgent, gotText string
	s, _ := messageServer(t, func(agent, text string) error {
		gotAgent, gotText = agent, text
		return nil
	})
	r, w := messageRequest(t, http.MethodPost, "a1", `{"text":"  check the tests  "}`)
	s.agentMessageHTTP(w, r, "t1", "a1")
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if gotAgent != "a1" || gotText != "check the tests" {
		t.Fatalf("queued %q for %q", gotText, gotAgent)
	}
	var body struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.TurnID != "t1" || body.SessionID != "s1" {
		t.Fatalf("TurnCreated body %s (%v)", w.Body.String(), err)
	}
}

// TestAgentMessageRouteFinishedResumes is the finished-agent route: the same
// request resumes the agent (the hook runs the continuation) and answers 201.
func TestAgentMessageRouteFinishedResumes(t *testing.T) {
	calls := 0
	s, _ := messageServer(t, func(agent, text string) error {
		calls++
		if agent != "a1" || text != "what about tests?" {
			t.Fatalf("resume got %q for %q", text, agent)
		}
		return nil
	})
	r, w := messageRequest(t, http.MethodPost, "a1", `{"text":"what about tests?"}`)
	s.agentMessageHTTP(w, r, "t1", "a1")
	if w.Code != http.StatusCreated || calls != 1 {
		t.Fatalf("status %d calls %d body %s", w.Code, calls, w.Body.String())
	}
}

// TestAgentMessageRouteErrors pins the documented 4xx answers.
func TestAgentMessageRouteErrors(t *testing.T) {
	tests := []struct {
		name   string
		method string
		agent  string
		body   string
		send   func(agent, text string) error
		turn   bool
		want   int
		msg    string
	}{
		{name: "method", method: http.MethodGet, agent: "a1", turn: true, send: func(string, string) error { return nil }, want: 405},
		{name: "unknown turn", method: http.MethodPost, agent: "a1", body: `{"text":"hi"}`, want: 404, msg: "turn not running"},
		{name: "turn without scouts", method: http.MethodPost, agent: "a1", body: `{"text":"hi"}`, turn: true, want: 404, msg: "turn not running"},
		{name: "bad json", method: http.MethodPost, agent: "a1", body: `{`, turn: true, send: func(string, string) error { return nil }, want: 400, msg: "body must be"},
		{name: "empty message", method: http.MethodPost, agent: "a1", body: `{"text":"   "}`, turn: true, send: func(string, string) error { return nil }, want: 400, msg: "message is empty"},
		{name: "unknown agent", method: http.MethodPost, agent: "a9", body: `{"text":"hi"}`, turn: true, send: func(string, string) error { return scout.ErrNoAgent }, want: 404, msg: "agent not found"},
		{name: "budget", method: http.MethodPost, agent: "a1", body: `{"text":"hi"}`, turn: true, send: func(string, string) error { return scout.ErrBudgetExhausted }, want: 409, msg: "agent budget exhausted"},
		{name: "internal", method: http.MethodPost, agent: "a1", body: `{"text":"hi"}`, turn: true, send: func(string, string) error { return errors.New("boom") }, want: 500, msg: "could not send"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := &Server{}
			if tc.turn {
				s, _ = messageServer(t, tc.send)
			}
			r, w := messageRequest(t, tc.method, tc.agent, tc.body)
			s.agentMessageHTTP(w, r, "t1", tc.agent)
			if w.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
			if tc.msg != "" && !strings.Contains(w.Body.String(), tc.msg) {
				t.Fatalf("body %s misses %q", w.Body.String(), tc.msg)
			}
		})
	}
}

// TestAgentMessageRouteIsDispatched proves the turn router reaches the route
// (and a malformed agent id is refused before it).
func TestAgentMessageRouteIsDispatched(t *testing.T) {
	s, _ := messageServer(t, func(string, string) error { return nil })
	r := httptest.NewRequest(http.MethodPost, "/api/turns/t1/agents/a1/messages", strings.NewReader(`{"text":"hi"}`))
	w := httptest.NewRecorder()
	s.turnActionHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("dispatch status %d body %s", w.Code, w.Body.String())
	}
	r = httptest.NewRequest(http.MethodPost, "/api/turns/t1/agents/x/messages", strings.NewReader(`{"text":"hi"}`))
	w = httptest.NewRecorder()
	s.turnActionHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("malformed agent status %d body %s", w.Code, w.Body.String())
	}
}
