package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
)

// clarifyModel is one fake endpoint for the main agent and its scouts. The
// main agent asks one clarifying question when offered, then (when offered)
// starts one scout, then finishes. Scouts finish at once.
type clarifyModel struct {
	mu          sync.Mutex
	scoutTools  [][]string
	clarifyTold string
}

func (m *clarifyModel) client(t *testing.T) (*llm.Client, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		names := toolNamesOf(raw)
		asked, scouted := false, false
		m.mu.Lock()
		for _, msg := range req.Messages {
			if msg.Role != llm.RoleTool {
				continue
			}
			switch msg.ToolCallID {
			case "c1":
				asked = true
				m.clarifyTold = msg.Content
			case "call-scout":
				scouted = true
			}
		}
		var reply llm.Message
		switch {
		case strings.Contains(string(raw), "You are a Konsolai scout"):
			m.scoutTools = append(m.scoutTools, names)
			reply = matrixCall("f1", "finish", `{"summary":"main.go defines main"}`)
		case !asked && slices.Contains(names, agent.ClarifyToolName):
			reply = matrixCall("c1", agent.ClarifyToolName, `{"question":"Which rename?","options":["the file","the function","both"]}`)
		case !scouted && (slices.Contains(names, "scout") || slices.Contains(names, "agent_spawn")):
			reply = matrixCall("call-scout", "scout", `{"tasks":["find main"]}`)
		default:
			reply = matrixCall("fin", "finish", `{"summary":"done"}`)
		}
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": reply}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	c := llm.New(srv.URL+"/v1", "test")
	c.PinContext(32768)
	c.SetRetry(0, 0)
	return c, srv.URL + "/v1"
}

// clarifyTurnRunner is a runner on the fake model with a recording sink and
// agents on, over a project with main.go.
func clarifyTurnRunner(t *testing.T, model *clarifyModel, conf *countConfirm) (*Runner, *event.Recorder, string) {
	t.Helper()
	client, url := model.client(t)
	r := testRunner(t, client, conf)
	r.Mem = memory.NewGuardService(session.NewMemory(session.MemoryOptions{}), nil)
	prof := r.Profile
	prof.Roles.Main = "main"
	prof.Models = map[string]config.Model{"main": {Endpoint: url, Model: "test"}}
	prof.Agents.Mode = config.AgentsOn
	r.Profile = prof
	sink := &event.Recorder{}
	r.Sink = sink
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return r, sink, dir
}

// TestClarifyWithYesIsSkippedNotOption1: a one-shot act turn on --yes has
// nobody to answer the clarifying question. The model is told the question was
// skipped (never option 1 or any option), one muted line names the question,
// and the approve-everything confirmer is never asked.
func TestClarifyWithYesIsSkippedNotOption1(t *testing.T) {
	model := &clarifyModel{}
	conf := &countConfirm{}
	r, sink, dir := clarifyTurnRunner(t, model, conf)
	res := r.RunTurn(context.Background(), Request{Text: "rename it", Intent: "act", Cwd: dir, New: true, Yes: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	model.mu.Lock()
	told := model.clarifyTold
	model.mu.Unlock()
	if !strings.Contains(told, "skipped") || strings.Contains(told, "option") {
		t.Fatalf("the model was told %q, want the skip reply", told)
	}
	if n := conf.count(); n != 0 {
		t.Fatalf("%d questions reached the --yes confirmer, want 0", n)
	}
	muted := 0
	for _, e := range sink.Events() {
		if n, ok := e.(event.Notice); ok && n.Level == event.LevelMuted && n.Text == agent.ClarifySkippedLine+"Which rename?" {
			muted++
		}
	}
	if muted != 1 {
		t.Fatalf("%d muted skip lines, want 1", muted)
	}
}

// TestScoutToolsNeverHaveClarify: in an act turn where the main agent is
// offered ask_clarification, its scouts are never offered it.
func TestScoutToolsNeverHaveClarify(t *testing.T) {
	model := &clarifyModel{}
	r, _, dir := clarifyTurnRunner(t, model, &countConfirm{})
	if res := r.RunTurn(context.Background(), Request{Text: "map and rename", Intent: "act", Cwd: dir, New: true, Yes: true}); res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if model.clarifyTold == "" {
		t.Fatal("the main agent was not offered ask_clarification")
	}
	if len(model.scoutTools) == 0 {
		t.Fatal("no scout ran")
	}
	for _, names := range model.scoutTools {
		if slices.Contains(names, agent.ClarifyToolName) {
			t.Fatalf("a scout was offered %s: %v", agent.ClarifyToolName, names)
		}
	}
}
