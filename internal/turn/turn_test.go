package turn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/ui"
)

type autoConfirm struct{}

func (autoConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (autoConfirm) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}

type quitConfirm struct{}

func (quitConfirm) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Quit, "", nil
}
func (quitConfirm) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Quit, "", nil
}

func fakeLLM(t *testing.T, replies []llm.Message) *llm.Client {
	t.Helper()
	var i int
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "test", "max_model_len": 8192}},
		})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if i >= len(replies) {
			http.Error(w, "no more", 500)
			return
		}
		msg := replies[i]
		i++
		if len(msg.ToolCalls) == 0 && msg.Content != "" {
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]any{"content": msg.Content}}},
			})
			_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return llm.New(srv.URL+"/v1", "test")
}

func testRunner(t *testing.T, client *llm.Client, conf agent.Confirmer) *Runner {
	t.Helper()
	if os.Getenv("XDG_STATE_HOME") == "" {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
	}
	return &Runner{
		Profile: config.Profile{Name: "default", Memory: config.Memory{SessionIdleMinutes: 30}, Agent: config.Agent{BuildThinking: "plan_step"}},
		Client:  client,
		Mem:     memory.NewGuard(nil, nil),
		Out:     io.Discard,
		Err:     io.Discard,
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
			return conf, func() {}, nil
		},
	}
}

func wireTestSink(r *Runner, plain, trace bool) {
	out, errw := r.Out, r.Err
	if out == nil {
		out = io.Discard
	}
	if errw == nil {
		errw = io.Discard
	}
	r.Sink = ui.NewEventSink(ui.EventSinkOptions{
		Out: out, Err: errw, Plain: plain,
		Panel: r.Profile.AnswerPanelOn(), JSONMaxLines: r.Profile.JSONMaxLines(),
		Trace: trace, ShowSummary: r.Profile.ShowStatsLine(),
	})
}

func TestLanguagePromptIgnoresRouterSpanish(t *testing.T) {
	var bodies []string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "test", "max_model_len": 8192}},
		})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if strings.Contains(string(b), `"intent"`) || len(bodies) == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{
					"role": "assistant", "content": `{"intent":"answer","language":"es","reason":"hi","reasoning":false,"effort":"none","task":"other","continues_session":0}`,
				}}},
			})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": "hello"}}},
		})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	client := llm.New(srv.URL+"/v1", "test")
	r := testRunner(t, client, autoConfirm{})
	// The snapshot names the session folder (0.7.1 A9); t.TempDir() puts this
	// test's name, "...Spanish...", in that path, so use a neutral folder.
	cwd, err := os.MkdirTemp("", "konsolai-lang-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(cwd) })
	res := r.RunTurn(context.Background(), Request{Text: "hiiii !", Yes: true, Cwd: cwd, New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	joined := strings.Join(bodies, "\n")
	if !strings.Contains(joined, "Reply in English, the language of the user's latest message.") {
		t.Fatalf("missing english instruction in %q", joined)
	}
	if strings.Contains(joined, "Spanish") || strings.Contains(joined, `(es)`) {
		t.Fatalf("spanish leaked %q", joined)
	}
}

func TestRunTurnAnswer(t *testing.T) {
	client := fakeLLM(t, []llm.Message{{Role: llm.RoleAssistant, Content: "hello there"}})
	r := testRunner(t, client, autoConfirm{})
	var errB strings.Builder
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "hi", Intent: "answer", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d err=%s", res.ExitCode, errB.String())
	}
	if res.Intent != "answer" {
		t.Fatalf("intent %s", res.Intent)
	}
	if !strings.Contains(res.Answer, "hello") {
		t.Fatalf("answer %q", res.Answer)
	}
}

func TestRunTurnAgentFinish(t *testing.T) {
	client := fakeLLM(t, []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
			ID: "1", Type: "function", Function: llm.FunctionCall{Name: "finish", Arguments: `{"summary":"looked up"}`},
		}}},
	})
	r := testRunner(t, client, autoConfirm{})
	res := r.RunTurn(context.Background(), Request{Text: "what is here", Intent: "lookup", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if res.Intent != "lookup" {
		t.Fatalf("intent %s", res.Intent)
	}
}

func TestRunTurnResumeLocal(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	cwd := t.TempDir()
	if err := memory.SaveLast(memory.LastSession{
		Profile:  "default",
		CWD:      cwd,
		Title:    "earlier",
		Messages: []llm.Message{{Role: llm.RoleUser, Content: "first"}, {Role: llm.RoleAssistant, Content: "ok"}},
	}); err != nil {
		t.Fatal(err)
	}
	client := fakeLLM(t, []llm.Message{{Role: llm.RoleAssistant, Content: "again"}})
	r := testRunner(t, client, autoConfirm{})
	var out strings.Builder
	r.Out = &out
	wireTestSink(r, false, false)
	res := r.RunTurn(context.Background(), Request{Text: "and then?", Intent: "answer", Yes: true, Cwd: cwd})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if !strings.Contains(out.String(), "continuing session") {
		t.Fatalf("want resume line, got %q", out.String())
	}
}

func TestRunTurnResolvesWindow(t *testing.T) {
	client := fakeLLM(t, []llm.Message{{Role: llm.RoleAssistant, Content: "ok"}})
	if client.ContextWindow() != 32768 {
		t.Fatalf("pre-turn window %d", client.ContextWindow())
	}
	r := testRunner(t, client, autoConfirm{})
	res := r.RunTurn(context.Background(), Request{Text: "hi", Intent: "answer", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if client.ContextWindow() != 8192 {
		t.Fatalf("want max_model_len 8192, got %d", client.ContextWindow())
	}
}

func TestThinkingForEffort(t *testing.T) {
	if g := ThinkingFor(intent.Decision{Intent: intent.Answer, Effort: intent.EffortNone}, "", ThinkAuto); g != agent.ThinkOff {
		t.Fatalf("none %v", g)
	}
	if g := ThinkingFor(intent.Decision{Intent: intent.Answer, Effort: intent.EffortLow}, "", ThinkAuto); g != agent.ThinkOff {
		t.Fatalf("low %v", g)
	}
	if g := ThinkingFor(intent.Decision{Intent: intent.Answer, Effort: intent.EffortHigh}, "", ThinkAuto); g != agent.ThinkOn {
		t.Fatalf("high %v", g)
	}
	if g := ThinkingFor(intent.Decision{Intent: intent.Lookup}, "plan_step", ThinkAuto); g != agent.ThinkLookup {
		t.Fatalf("lookup %v", g)
	}
	if g := ThinkingFor(intent.Decision{Intent: intent.Act}, "plan_step", ThinkAuto); g != agent.ThinkPlanStep {
		t.Fatalf("act %v", g)
	}
	if g := ThinkingFor(intent.Decision{Intent: intent.Answer, Effort: intent.EffortNone}, "", ThinkAlways); g != agent.ThinkOn {
		t.Fatalf("override on %v", g)
	}
	if g := ThinkingFor(intent.Decision{Intent: intent.Answer, Effort: intent.EffortHigh}, "", ThinkNever); g != agent.ThinkOff {
		t.Fatalf("override off %v", g)
	}
}

func TestStripThinkPrefix(t *testing.T) {
	got, ok := StripThinkPrefix("think hard why is this slow")
	if !ok || got != "why is this slow" {
		t.Fatalf("%q %v", got, ok)
	}
	got, ok = StripThinkPrefix("Réfléchis bien: fix the bug")
	if !ok || got != "fix the bug" {
		t.Fatalf("%q %v", got, ok)
	}
	if _, ok := StripThinkPrefix("hello"); ok {
		t.Fatal("no prefix")
	}
}

func TestRAGOffDropsRecall(t *testing.T) {
	reg := tools.NewRegistry(nil, nil, nil, nil, nil)
	if _, ok := registryForRAG(reg, false).Get("recall"); ok {
		t.Fatal("recall offered while rag is off")
	}
	if _, ok := registryForRAG(reg, true).Get("recall"); !ok {
		t.Fatal("recall missing while rag is on")
	}
	names := lookupToolNames(false)
	for _, n := range names {
		if n == "recall" {
			t.Fatal("lookup lists recall while rag is off")
		}
	}
	found := false
	for _, n := range lookupToolNames(true) {
		if n == "recall" {
			found = true
		}
	}
	if !found {
		t.Fatal("lookup omits recall while rag is on")
	}
}

func TestFastUnreachableFallsBack(t *testing.T) {
	llm.ResetReachCache()
	t.Cleanup(llm.ResetReachCache)
	client := fakeLLM(t, []llm.Message{{Role: llm.RoleAssistant, Content: `{"intent":"answer","language":"en","reason":"hi","reasoning":false,"effort":"none","task":"other","continues_session":0}`}, {Role: llm.RoleAssistant, Content: "hello"}})
	r := testRunner(t, client, autoConfirm{})
	r.Profile.SetFast("fast", "http://127.0.0.1:1/v1", "mini", false)
	r.FastClient = llm.NewFast(r.Profile.FastEndpoint(), "mini")
	var errB strings.Builder
	r.Err = &errB
	wireTestSink(r, false, true)
	res := r.RunTurn(context.Background(), Request{Text: "hi", Trace: true, Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d %s", res.ExitCode, errB.String())
	}
	if r.RouterSource != "main" {
		t.Fatalf("source %s", r.RouterSource)
	}
	if !strings.Contains(errB.String(), "router") || !strings.Contains(errB.String(), "effort") {
		t.Fatalf("trace %q", errB.String())
	}
	if !strings.Contains(errB.String(), "stats: steps=1 rejects=0 outside_plan=0 think_tokens=") {
		t.Fatalf("stats %q", errB.String())
	}
}

func TestRunTurnMaxStepsExit(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	replies := make([]llm.Message, 0, 15)
	for i := 0; i < 15; i++ {
		replies = append(replies, llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
			ID: fmt.Sprintf("%d", i), Type: "function",
			Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`},
		}}})
	}
	r := testRunner(t, fakeLLM(t, replies), autoConfirm{})
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "read a", Intent: "lookup", Yes: true, Cwd: cwd, New: true})
	if res.ExitCode != 4 {
		t.Fatalf("exit %d: %s", res.ExitCode, errB.String())
	}
	if !strings.Contains(errB.String(), "stopped after") {
		t.Fatalf("stderr %q", errB.String())
	}
}

func TestRunTurnInterruptExit(t *testing.T) {
	started := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "test", "max_model_len": 8192}},
		})
	})
	done := make(chan struct{})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-req.Context().Done():
		case <-done:
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(done) })

	r := testRunner(t, llm.New(srv.URL+"/v1", "test"), autoConfirm{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	res := r.RunTurn(ctx, Request{Text: "hello", Intent: "answer", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 130 {
		t.Fatalf("exit %d", res.ExitCode)
	}
}

func TestRunTurnAbortExit(t *testing.T) {
	plan := llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
		ID: "1", Type: "function", Function: llm.FunctionCall{Name: "propose_plan", Arguments: `{"summary":"x","steps":["y"],"files":["a.txt"]}`},
	}}}
	client := fakeLLM(t, []llm.Message{plan, plan})
	r := testRunner(t, client, quitConfirm{})
	res := r.RunTurn(context.Background(), Request{Text: "write a", Intent: "act", Yes: false, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 3 {
		t.Fatalf("exit %d", res.ExitCode)
	}
}

func TestShellOutputRing(t *testing.T) {
	var r Runner
	if _, ok := r.ShellOutput(0); ok {
		t.Fatal("empty")
	}
	r.RememberShell("one")
	r.RememberShell("two")
	r.RememberShell("three")
	got, ok := r.ShellOutput(0)
	if !ok || got != "three" {
		t.Fatalf("last %q %v", got, ok)
	}
	got, ok = r.ShellOutput(1)
	if !ok || got != "two" {
		t.Fatalf("back1 %q %v", got, ok)
	}
	if _, ok := r.ShellOutput(3); ok {
		t.Fatal("overflow")
	}
	for i := 0; i < 8; i++ {
		r.RememberShell(strings.Repeat("x", 10) + string(rune('a'+i)))
	}
	if len(r.shellOut) != 5 {
		t.Fatalf("kept %d", len(r.shellOut))
	}
	big := strings.Repeat("z", maxShellBytes+50)
	r.RememberShell(big)
	got, _ = r.ShellOutput(0)
	if len(got) != maxShellBytes {
		t.Fatalf("clip %d", len(got))
	}
}

func TestFastWindowTooFull(t *testing.T) {
	if FastWindowTooFull(49, 100) {
		t.Fatal("49 of 100")
	}
	if !FastWindowTooFull(61, 100) {
		t.Fatal("61 of 100")
	}
	if FastWindowTooFull(4915, 8192) {
		t.Fatal("60% of 8192 is still ok")
	}
	if !FastWindowTooFull(4916, 8192) {
		t.Fatal("over 60%")
	}
}

func TestFastSkippedWhenHistoryTooLarge(t *testing.T) {
	llm.ResetReachCache()
	t.Cleanup(llm.ResetReachCache)
	router := `{"intent":"answer","language":"en","reason":"hi","reasoning":false,"effort":"none","task":"other","continues_session":0}`
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "mini", "meta": map[string]any{"n_ctx": 32}}},
			})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": router}}},
		})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(fast.Close)
	client := fakeLLM(t, []llm.Message{{Role: llm.RoleAssistant, Content: "from-main"}})
	r := testRunner(t, client, autoConfirm{})
	r.FastClient = llm.NewFast(fast.URL+"/v1", "mini")
	var errB strings.Builder
	r.Err = &errB
	wireTestSink(r, false, true)
	res := r.RunTurn(context.Background(), Request{Text: "hi", Trace: true, Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d %s", res.ExitCode, errB.String())
	}
	if !strings.Contains(errB.String(), "fast model skipped (history too large)") {
		t.Fatalf("trace %q", errB.String())
	}
	if !strings.Contains(res.Answer, "from-main") {
		t.Fatalf("answer %q", res.Answer)
	}
}

func TestActLowSkipsPlanGate(t *testing.T) {
	client := fakeLLM(t, []llm.Message{
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
			ID: "1", Type: "function", Function: llm.FunctionCall{Name: "write_file", Arguments: `{"path":"a.txt","content":"hi"}`},
		}}},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
			ID: "2", Type: "function", Function: llm.FunctionCall{Name: "finish", Arguments: `{"summary":"wrote"}`},
		}}},
	})
	r := testRunner(t, client, autoConfirm{})
	cwd := t.TempDir()
	res := r.RunTurn(context.Background(), Request{Text: "write a.txt", Intent: "act", Yes: true, Cwd: cwd, New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	b, err := os.ReadFile(cwd + "/a.txt")
	if err != nil || string(b) != "hi" {
		t.Fatalf("file %q %v", b, err)
	}
}

func TestActHighKeepsPlanGate(t *testing.T) {
	llm.ResetReachCache()
	t.Cleanup(llm.ResetReachCache)
	client := fakeLLM(t, []llm.Message{
		{Role: llm.RoleAssistant, Content: `{"intent":"act","language":"en","reason":"multi-step","reasoning":true,"effort":"high","task":"other","continues_session":0}`},
		{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
			ID: "1", Type: "function", Function: llm.FunctionCall{Name: "write_file", Arguments: `{"path":"a.txt","content":"no"}`},
		}}},
		{Role: llm.RoleAssistant, Content: "blocked"},
	})
	r := testRunner(t, client, autoConfirm{})
	cwd := t.TempDir()
	res := r.RunTurn(context.Background(), Request{Text: "set up a project with several files", Yes: true, Cwd: cwd, New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if _, err := os.Stat(cwd + "/a.txt"); !os.IsNotExist(err) {
		t.Fatal("high effort act must keep the plan gate")
	}
}

func TestUnreachableModelPrintsFriendlyLine(t *testing.T) {
	var errb strings.Builder
	r := testRunner(t, llm.New("http://127.0.0.1:1/v1", ""), nil)
	r.Err = &errb
	res := r.RunTurn(context.Background(), Request{Text: "hi", Cwd: t.TempDir(), Plain: true})
	if res.ExitCode != 1 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	got := errb.String()
	// The id is empty, so the model-list probe decides the turn. That probe can
	// never claim the host is down: it says what was checked and that no chat
	// call was made.
	if !strings.Contains(got, "a model probe could not reach") || !strings.Contains(got, "made no chat call") {
		t.Fatalf("%q", got)
	}
	if strings.Contains(got, "llm: list models") || strings.Contains(got, "cannot reach the model server") {
		t.Fatalf("probe wording claims the host is down: %q", got)
	}
}

func TestRunTurnRepeatedRejectExit(t *testing.T) {
	bad := llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
		ID: "1", Type: "function", Function: llm.FunctionCall{Name: "propose_plan", Arguments: "not a plan"},
	}}}
	client := fakeLLM(t, []llm.Message{bad, bad, bad, bad})
	r := testRunner(t, client, autoConfirm{})
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "write a", Intent: "build", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 5 {
		t.Fatalf("exit %d, want 5", res.ExitCode)
	}
	if !strings.Contains(errB.String(), "konsolai: stopped: ") || !strings.Contains(errB.String(), "propose_plan") {
		t.Fatalf("stderr %q", errB.String())
	}
	stopped := 0
	for _, line := range strings.Split(strings.TrimSpace(errB.String()), "\n") {
		if strings.Contains(line, "konsolai: stopped:") {
			stopped++
		}
	}
	if stopped != 1 {
		t.Fatalf("stopped lines %d: %q", stopped, errB.String())
	}
}

func TestSessionStatusCodes(t *testing.T) {
	for code, want := range map[int]string{0: "finished", 1: "failed", 3: "aborted", 4: "failed", 5: "failed", 6: "refused", 130: "aborted"} {
		if got := SessionStatus(code); got != want {
			t.Errorf("code %d: %q, want %q", code, got, want)
		}
	}
	if !incompleteTurn(5) {
		t.Error("a rejected turn must be continuable")
	}
}

func TestRemoteRefusedBeforeRequest(t *testing.T) {
	c := config.Builtin()
	c.Models["api"] = config.Model{Endpoint: "http://203.0.113.9/v1"}
	c.Roles.Main = "api"
	c.Privacy.AllowRemote = false
	r := testRunner(t, fakeLLM(t, nil), autoConfirm{})
	r.Profile = c
	var errB bytes.Buffer
	r.Err = &errB
	res := r.RunTurn(context.Background(), Request{Text: "hi", Intent: "answer", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 6 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if !strings.Contains(errB.String(), "privacy.allow_remote") {
		t.Fatalf("stderr %q", errB.String())
	}
}
