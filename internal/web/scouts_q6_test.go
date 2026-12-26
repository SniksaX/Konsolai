package web_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// q6Model is one endpoint for the main agent and its scout. The main agent
// starts one scout; the scout's first model call waits for the test (so the
// page can switch its approval mode while the scout runs), then it tries a
// write and a destructive shell command, then reports.
type q6Model struct {
	release chan struct{}
	waiting chan struct{}
	once    sync.Once
}

func (m *q6Model) serve(t *testing.T) string {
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
		results := 0
		for _, msg := range req.Messages {
			if msg.Role == llm.RoleTool {
				results++
			}
		}
		var reply llm.Message
		switch {
		case strings.Contains(string(raw), "You are a Konsolai scout"):
			if results == 0 {
				m.once.Do(func() { close(m.waiting) })
				select {
				case <-m.release:
				case <-r.Context().Done():
					return
				}
				reply = testsupport.Assistant(
					testsupport.ToolCall("w1", "write_file", `{"path":"main.go","content":"package gone\n"}`),
					testsupport.ToolCall("s1", "run_shell", `{"command":"rm -f main.go"}`),
				)
			} else {
				reply = testsupport.Assistant(testsupport.ToolCall("f1", "finish", `{"summary":"main.go defines main"}`))
			}
		case results == 0:
			reply = testsupport.Assistant(testsupport.ToolCall("call-scout", "scout", `{"tasks":["find main"]}`))
		default:
			reply = testsupport.Assistant(testsupport.ToolCall("fin", "finish", `{"summary":"done"}`))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": reply}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

// TestScoutNeverAsksAndIgnoresAModeSwitch is decision Q6 on the real web
// path: a scout's write and destructive command are refused with no question
// frame, and switching the session to all_safe (Don't ask) while the scout
// runs does not change what the scout may do.
func TestScoutNeverAsksAndIgnoresAModeSwitch(t *testing.T) {
	model := &q6Model{release: make(chan struct{}), waiting: make(chan struct{})}
	endpoint := model.serve(t)
	build := func(profile config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, dir string) web.StartTurn {
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		profile.SetMain(endpoint, "test", false)
		profile.Agents.Mode = config.AgentsOn
		client := llm.New(endpoint, "test")
		client.PinContext(32768)
		client.SetRetry(0, 0)
		return app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir,
		})
	}
	server := startApprovalSite(t, "ask", approvalActDecision, build)
	_, sessionID := server.postTurnIDs("map the project with a scout", "act")
	stream := server.openEvents()
	defer stream.close()
	before := nextFrameOfType(t, stream, "agent_started")
	select {
	case <-model.waiting:
	case <-time.After(approvalDeadline):
		t.Fatal("the scout never made its first model call")
	}
	// Don't ask, mid-turn, while the scout waits on its first model call.
	if status, raw := server.patchJSON("/api/sessions/"+sessionID, `{"approval_mode":"all_safe"}`); status != http.StatusOK {
		t.Fatalf("PATCH approval_mode: status %d body %s", status, raw)
	}
	close(model.release)
	tail := stream.collectUntilClosed()
	frames := append([]approvalFrame{before}, tail...)
	assertNoQuestion(t, frames)
	assertTurnEnd(t, frames, 0, "finished")

	var rejected []string
	var ended map[string]any
	for _, f := range frames {
		var env struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(f.Data, &env); err != nil {
			t.Fatal(err)
		}
		switch f.Type {
		case "tool_rejected":
			if env.Data["agent"] == "a1" {
				rejected = append(rejected, env.Data["tool"].(string))
			}
		case "tool_started":
			if env.Data["agent"] == "a1" && (env.Data["tool"] == "write_file" || env.Data["tool"] == "run_shell") {
				t.Fatalf("a scout's mutating call started: %v", env.Data)
			}
		case "agent_ended":
			ended = env.Data
		}
	}
	if strings.Join(rejected, ",") != "write_file,run_shell" {
		t.Fatalf("scout refusals %v, want write_file then run_shell", rejected)
	}
	if ended == nil || ended["status"] != "done" || ended["summary"] != "main.go defines main" {
		t.Fatalf("agent_ended %v", ended)
	}
	body, err := os.ReadFile(filepath.Join(server.projectDir, "main.go"))
	if err != nil || !strings.Contains(string(body), "package main") {
		t.Fatalf("main.go changed or removed: %q err=%v", body, err)
	}
	server.waitTurnDone(sessionID)
}
