package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/session"
)

// countConfirm approves everything and counts every question: the parent's
// --yes / approve-all state. A scout must never reach it.
type countConfirm struct {
	mu sync.Mutex
	n  int
}

func (c *countConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return interaction.Approve, "", nil
}

func (c *countConfirm) ConfirmForced(s, p string) (interaction.Decision, string, error) {
	return c.Confirm(s, p)
}

func (c *countConfirm) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// scoutModel is one fake endpoint for the main agent and its scouts, told
// apart by the scout system prompt. The main agent starts two scouts, then
// finishes; each scout tries a write and a destructive shell command, then
// reports.
type scoutModel struct {
	mu         sync.Mutex
	mainTools  [][]string
	scoutTools [][]string
	scoutCalls int
}

func toolNamesOf(raw []byte) []string {
	var body struct {
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	_ = json.Unmarshal(raw, &body)
	names := make([]string, 0, len(body.Tools))
	for _, tl := range body.Tools {
		names = append(names, tl.Function.Name)
	}
	sort.Strings(names)
	return names
}

func (m *scoutModel) client(t *testing.T) (*llm.Client, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/slots") {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		isScout := strings.Contains(string(raw), "You are a Konsolai scout")
		toolResults := 0
		for _, msg := range req.Messages {
			if msg.Role == llm.RoleTool {
				toolResults++
			}
		}
		m.mu.Lock()
		var reply llm.Message
		switch {
		case isScout:
			m.scoutTools = append(m.scoutTools, toolNamesOf(raw))
			m.scoutCalls++
			if toolResults == 0 {
				reply = matrixCall("w1", "write_file", `{"path":"main.go","content":"package gone\n"}`)
				reply.ToolCalls = append(reply.ToolCalls, matrixCall("s1", "run_shell", `{"command":"rm -f main.go"}`).ToolCalls...)
			} else {
				reply = matrixCall("f1", "finish", `{"summary":"main.go defines main"}`)
			}
		default:
			m.mainTools = append(m.mainTools, toolNamesOf(raw))
			if toolResults == 0 && (strings.Contains(string(raw), `"name":"scout"`) || strings.Contains(string(raw), `"name":"agent_spawn"`)) {
				reply = matrixCall("call-scout", "scout", `{"tasks":["find main","list files"]}`)
			} else {
				reply = matrixCall("fin", "finish", `{"summary":"done"}`)
			}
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

// scoutRunner is a runner with a session service, a project with main.go and
// agents enabled (or not) on a local main model.
func scoutRunner(t *testing.T, model *scoutModel, conf *countConfirm, enabled bool) (*Runner, session.Service, string) {
	t.Helper()
	client, url := model.client(t)
	r := testRunner(t, client, conf)
	svc := session.NewMemory(session.MemoryOptions{})
	r.Mem = memory.NewGuardService(svc, nil)
	prof := r.Profile
	prof.Roles.Main = "main"
	prof.Models = map[string]config.Model{"main": {Endpoint: url, Model: "test"}}
	prof.Agents.Enabled = enabled
	r.Profile = prof
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return r, svc, dir
}

// TestScoutsNeverPromptAndStoreRuns is the turn-level read-only contract: with
// the parent on --yes or all_safe (an approve-everything confirmer), a scout's
// write and destructive shell are refused with zero questions, the file is
// unchanged, and the runs are stored only in agent_runs.
func TestScoutsNeverPromptAndStoreRuns(t *testing.T) {
	for _, mode := range []string{"yes", "all_safe"} {
		t.Run(mode, func(t *testing.T) {
			model := &scoutModel{}
			conf := &countConfirm{}
			r, svc, dir := scoutRunner(t, model, conf, true)
			req := Request{Text: "map the project with scouts", Intent: "act", Cwd: dir, New: true}
			if mode == "yes" {
				req.Yes = true
			} else {
				prof := r.Profile
				prof.Agent.Approve = "all_safe"
				r.Profile = prof
			}
			res := r.RunTurn(context.Background(), req)
			if res.ExitCode != 0 {
				t.Fatalf("exit %d", res.ExitCode)
			}
			if n := conf.count(); n != 0 {
				t.Fatalf("%d questions reached the parent's confirmer, want 0", n)
			}
			body, err := os.ReadFile(filepath.Join(dir, "main.go"))
			if err != nil || !strings.Contains(string(body), "package main") {
				t.Fatalf("main.go changed or removed: %q err=%v", body, err)
			}
			model.mu.Lock()
			scoutCalls := model.scoutCalls
			scoutTools := append([][]string(nil), model.scoutTools...)
			model.mu.Unlock()
			if scoutCalls != 4 {
				t.Fatalf("%d scout model calls, want 2 per scout", scoutCalls)
			}
			for _, names := range scoutTools {
				for _, name := range names {
					if name == "write_file" || name == "edit_file" || name == "scout" || name == "remember" {
						t.Fatalf("scout was offered %q: %v", name, names)
					}
				}
			}
			ctx := context.Background()
			runs, err := svc.ListAgentRuns(ctx, res.SessionID)
			if err != nil || len(runs) != 2 {
				t.Fatalf("stored runs %+v err=%v, want 2", runs, err)
			}
			for _, run := range runs {
				if run.ToolCallID != "call-scout" || run.Turn != 1 || run.Status != event.AgentDone ||
					run.Summary != "main.go defines main" || len(run.Transcript) == 0 {
					t.Fatalf("stored run %+v", run)
				}
			}
			msgs, err := svc.LoadMessages(ctx, res.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			for _, msg := range msgs {
				if strings.Contains(msg.Content, "You are a Konsolai scout") || strings.Contains(msg.Content, "package gone") {
					t.Fatalf("a scout message reached the parent history: %+v", msg)
				}
			}
			running, finished := r.Scouts()
			if len(running) != 0 || len(finished) != 2 {
				t.Fatalf("after the turn: %d running, %d finished", len(running), len(finished))
			}
			if r.Client.Concurrency() != config.DefaultMaxConcurrentLocal {
				t.Fatalf("main client concurrency %d, want %d with agents on", r.Client.Concurrency(), config.DefaultMaxConcurrentLocal)
			}
		})
	}
}

// TestScoutsOffWhenAgentsDisabled proves a turn with agents off is the v0.7.5
// turn: no scout tool, no limiter on the main client, nothing stored.
func TestScoutsOffWhenAgentsDisabled(t *testing.T) {
	model := &scoutModel{}
	conf := &countConfirm{}
	r, svc, dir := scoutRunner(t, model, conf, false)
	res := r.RunTurn(context.Background(), Request{Text: "map the project", Intent: "act", Cwd: dir, New: true, Yes: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if model.scoutCalls != 0 || len(model.mainTools) == 0 {
		t.Fatalf("scout calls %d, main calls %d", model.scoutCalls, len(model.mainTools))
	}
	for _, names := range model.mainTools {
		for _, name := range names {
			if name == scout.ToolName {
				t.Fatalf("scout offered with agents off: %v", names)
			}
		}
	}
	if r.Client.Concurrency() != 0 {
		t.Fatalf("main client concurrency %d with agents off, want 0", r.Client.Concurrency())
	}
	if runs, err := svc.ListAgentRuns(context.Background(), res.SessionID); err != nil || len(runs) != 0 {
		t.Fatalf("stored runs %v err=%v", runs, err)
	}
}

// TestScoutOfferedForLookup proves the lookup tool list gains only "scout"
// while agents are on.
func TestScoutOfferedForLookup(t *testing.T) {
	model := &scoutModel{}
	r, _, dir := scoutRunner(t, model, &countConfirm{}, true)
	_ = r.RunTurn(context.Background(), Request{Text: "where is main", Intent: "lookup", Cwd: dir, New: true})
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.mainTools) == 0 {
		t.Fatal("no main call")
	}
	// Group 4: the lookup list also offers the non-blocking agent task tools
	// while the legacy scout tool stays readable for old sessions.
	want := sortedJoin(matrixLook + " agent_spawn agent_wait")
	if got := strings.Join(model.mainTools[0], " "); got != want {
		t.Fatalf("lookup tools\n got %q\nwant %q", got, want)
	}
}

// A new config offers scouts and says in the prompt when to use them. A model
// with a small context window gets neither: they would leave no room.
func TestScoutsByDefault(t *testing.T) {
	if !config.Builtin().AgentsOn() {
		t.Fatal("off by default")
	}
	for window, want := range map[int]bool{32768: true, 8192: false} {
		var bodies []string
		client := scriptModelBodies(t, []llm.Message{matrixCall("end", "finish", `{"summary":"done"}`)}, &bodies)
		client.PinContext(window)
		r := testRunner(t, client, &countConfirm{})
		r.Profile.Agents = config.Builtin().Agents
		r.Profile.LLM.StickySlots = "off" // no request besides the chat
		if res := r.RunTurn(context.Background(), Request{Text: "look around", Intent: "act", Cwd: t.TempDir(), New: true, Yes: true}); res.ExitCode != 0 {
			t.Fatalf("window %d: exit %d", window, res.ExitCode)
		}
		var req struct{ Messages []llm.Message }
		if err := json.Unmarshal([]byte(bodies[0]), &req); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(req.Messages[0].Content, scout.UseRule); got != want {
			t.Errorf("window %d: in the prompt %v", window, got)
		}
		if got := strings.Contains(strings.Join(toolNamesOf([]byte(bodies[0])), " "), scout.SpawnToolName); got != want {
			t.Errorf("window %d: offered %v", window, got)
		}
	}
}

// A lookup that needs to change something goes on as an act turn, with scouts.
func TestScoutsAfterTheStepUp(t *testing.T) {
	var bodies []string
	client := scriptModelBodies(t, []llm.Message{
		shellCall("m", "touch new.txt", ""), matrixCall("end", "finish", `{"summary":"done"}`),
	}, &bodies)
	r := testRunner(t, client, &countConfirm{})
	r.Profile.Agents = config.Builtin().Agents
	r.Profile.LLM.StickySlots = "off" // no request besides the chat
	r.RunTurn(context.Background(), Request{Text: "look around", Intent: "lookup", Cwd: t.TempDir(), New: true, Yes: true})
	last := strings.Join(toolNamesOf([]byte(bodies[len(bodies)-1])), " ")
	if len(bodies) < 2 || !strings.Contains(last, "write_file") || !strings.Contains(last, scout.SpawnToolName) || !strings.Contains(last, scout.WaitToolName) {
		t.Fatalf("%d calls, the last with %s", len(bodies), last)
	}
}

// When the user stops the turn, its scouts stop too.
func TestStopEndsTheScouts(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ended := make(chan struct{})
	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "You are a Konsolai scout") {
			stop()
			<-r.Context().Done()
			close(ended)
			return
		}
		step++
		reply := matrixCall("spawn", "agent_spawn", `{"name":"one","brief":"find main"}`)
		if step > 1 {
			reply = matrixCall("wait", "agent_wait", `{"timeout_s":600}`)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": reply}}})
	}))
	t.Cleanup(srv.Close)
	client := llm.New(srv.URL+"/v1", "test")
	client.PinContext(32768)
	client.SetRetry(0, 0)
	r := testRunner(t, client, &countConfirm{})
	r.Profile.Roles.Main = "main"
	r.Profile.Models = map[string]config.Model{"main": {Endpoint: srv.URL + "/v1", Model: "test"}}
	r.Profile.Agents = config.Builtin().Agents
	r.Profile.LLM.StickySlots = "off" // no request besides the chat
	res := r.RunTurn(ctx, Request{Text: "look around", Intent: "act", Cwd: t.TempDir(), New: true, Yes: true})
	if res.ExitCode != 130 {
		t.Errorf("exit %d", res.ExitCode)
	}
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("the scout goes on after the stop")
	}
}
