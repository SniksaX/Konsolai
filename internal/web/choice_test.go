package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// choiceServer is a page server whose turns only say which model they got. The
// test replaces the list of models, as a change in Settings does.
type choiceServer struct {
	*approvalServer
	mu     sync.Mutex
	models []web.Model
	got    chan web.TurnRequest
}

func (c *choiceServer) setModels(rows ...web.Model) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.models = rows
}

func startChoiceServer(t *testing.T) *choiceServer {
	t.Helper()
	c := &choiceServer{got: make(chan web.TurnRequest, 8)}
	c.setModels(
		web.Model{Name: "main", Entry: "big", Model: "big-id", Remote: true},
		web.Model{Name: "local-qwen", Entry: "local-qwen", Model: ""},
	)
	svc, dir := session.NewMemory(session.MemoryOptions{}), t.TempDir()
	srv, err := web.New(web.Options{Sessions: svc, CWD: dir, Profile: "p", Version: "test", History: "saved", Approval: "ask",
		LiveModels: func() []web.Model {
			c.mu.Lock()
			defer c.mu.Unlock()
			return c.models
		},
		StartTurn: func(_ context.Context, req web.TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
			c.got <- req
			return turn.Result{SessionID: req.SessionID}
		}})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	c.approvalServer = &approvalServer{t: t, base: h.URL, browser: approvalExchange(t, srv, h.URL), srv: srv, sessions: svc, projectDir: dir}
	return c
}

// send starts a turn with a JSON body and returns its session and what the
// runner got.
func (c *choiceServer) send(body map[string]any) (string, web.TurnRequest) {
	c.t.Helper()
	raw, _ := json.Marshal(body)
	status, answer := c.postTurnJSON(string(raw))
	if status != http.StatusCreated {
		c.t.Fatalf("POST /api/turns: %d %s", status, answer)
	}
	var made struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(answer, &made); err != nil {
		c.t.Fatal(err)
	}
	req := <-c.got
	c.waitTurnDone(made.SessionID)
	return made.SessionID, req
}

func TestChosenModelIsSavedWithTheSession(t *testing.T) {
	c := startChoiceServer(t)
	id, req := c.send(map[string]any{"text": "x", "model": "entry:local-qwen", "sub_agents": "off"})
	if req.Model != "entry:local-qwen" {
		t.Fatalf("the turn got model %q", req.Model)
	}
	// What a page reads after a reload.
	if d := c.sessionDetail(id); d["model"] != "local-qwen" || d["sub_agents"] != "off" {
		t.Fatalf("after a reload: model %v, sub-agents %v", d["model"], d["sub_agents"])
	}
	// A turn that names nothing gets the saved choice, not the main model.
	if _, req = c.send(map[string]any{"text": "y", "session_id": id}); req.Model != "entry:local-qwen" || req.SubAgents != "off" {
		t.Fatalf("the next turn got model %q and sub-agents %q", req.Model, req.SubAgents)
	}
	// A new main model in Settings counts for new sessions only.
	c.setModels(web.Model{Name: "main", Entry: "local-qwen"}, web.Model{Name: "big", Entry: "big", Model: "big-id", Remote: true})
	if _, req = c.send(map[string]any{"text": "z", "session_id": id}); req.Model != "entry:local-qwen" {
		t.Errorf("after a change of the roles: %q", req.Model)
	}
	first, req := c.send(map[string]any{"text": "a"})
	if req.Model != "entry:local-qwen" || c.sessionDetail(first)["model"] != "local-qwen" {
		t.Errorf("a new session got %q", req.Model)
	}
}

func TestPatchSavesTheChoice(t *testing.T) {
	c := startChoiceServer(t)
	id, _ := c.send(map[string]any{"text": "x"})
	for _, patch := range []struct {
		body             string
		model, subAgents any
	}{
		{`{"model":"entry:local-qwen"}`, "local-qwen", nil},
		{`{"sub_agents":"on"}`, "local-qwen", "on"},
		{`{"model":"main"}`, "big", "on"},
	} {
		status, raw := c.patchJSON("/api/sessions/"+id, patch.body)
		var answer map[string]any
		if err := json.Unmarshal(raw, &answer); err != nil || status != http.StatusOK {
			t.Fatalf("%s: %d %s", patch.body, status, raw)
		}
		d := c.sessionDetail(id)
		if answer["model"] != patch.model || d["model"] != patch.model || answer["sub_agents"] != patch.subAgents || d["sub_agents"] != patch.subAgents {
			t.Errorf("%s: the answer has %v and %v, the session %v and %v", patch.body, answer["model"], answer["sub_agents"], d["model"], d["sub_agents"])
		}
	}
	for _, bad := range []string{`{"model":"entry:none"}`, `{"model":""}`, `{"sub_agents":"many"}`} {
		if status, raw := c.patchJSON("/api/sessions/"+id, bad); status != http.StatusBadRequest {
			t.Errorf("%s: %d %s", bad, status, raw)
		}
	}
	if d := c.sessionDetail(id); d["model"] != "big" {
		t.Errorf("a refused choice was saved: %v", d["model"])
	}
}

// The chosen model was removed from the settings: the turn does not start, and
// no other model takes its place.
func TestMissingChosenModelStopsTheTurn(t *testing.T) {
	c := startChoiceServer(t)
	id, _ := c.send(map[string]any{"text": "x", "model": "entry:local-qwen"})
	c.setModels(web.Model{Name: "main", Entry: "big", Model: "big-id", Remote: true})
	for _, body := range []string{`{"text":"y","session_id":"` + id + `"}`, `{"text":"y","session_id":"` + id + `","model":"entry:local-qwen"}`} {
		status, raw := c.postTurnJSON(body)
		if status != http.StatusConflict || !strings.Contains(string(raw), "model_gone") || !strings.Contains(string(raw), "local-qwen is not in the settings any more") {
			t.Errorf("%s: %d %s", body, status, raw)
		}
	}
	if len(c.got) != 0 {
		t.Fatalf("a turn started with %q", (<-c.got).Model)
	}
	if _, req := c.send(map[string]any{"text": "z", "session_id": id, "model": "entry:big"}); req.Model != "entry:big" || c.sessionDetail(id)["model"] != "big" {
		t.Errorf("the new choice: %q", req.Model)
	}
}

// An answer that is made again removes what came after its question. The choice
// that the user made in between stays.
func TestRegenerateKeepsTheChoice(t *testing.T) {
	c := startChoiceServer(t)
	id, _ := c.send(map[string]any{"text": "x"})
	c.seedConversation(id)
	if status, raw := c.patchJSON("/api/sessions/"+id, `{"model":"entry:local-qwen","sub_agents":"off"}`); status != http.StatusOK {
		t.Fatalf("%d %s", status, raw)
	}
	if status, _, _, raw := c.postRegenerate(id, `{"undo_files":false}`); status != http.StatusCreated {
		t.Fatalf("%d %s", status, raw)
	}
	if req := <-c.got; req.Model != "entry:local-qwen" || req.SubAgents != "off" {
		t.Errorf("the turn got %q and %q", req.Model, req.SubAgents)
	}
	c.waitTurnDone(id)
	if d := c.sessionDetail(id); d["model"] != "local-qwen" || d["sub_agents"] != "off" {
		t.Errorf("afterwards: %v and %v", d["model"], d["sub_agents"])
	}
}
