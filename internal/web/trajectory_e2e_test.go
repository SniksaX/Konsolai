package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// TestTrajectoryEndToEnd drives one real page turn through the production
// chain: a scripted provider, the shared runner with an in-memory session
// service behind the memory guard, the live SSE stream, the llm_calls rows and
// finally GET /api/sessions/{id}/trajectory.
func TestTrajectoryEndToEnd(t *testing.T) {
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	client, provider, endpoint := testsupport.NewProvider(t, approvalAnswerDecision,
		testsupport.ContentMessage("hello from the scripted model"))
	profile := approvalProfile(endpoint)
	svc := session.NewMemory(session.MemoryOptions{})
	guard := memory.NewGuardService(svc, nil)
	runtime := corestate.New(corestate.Options{})
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: guard, Runtime: runtime,
		Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test",
		History: "not-saved", Approval: "ask",
		Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, h.URL)

	// One answer turn: the router call and the answer call are real provider
	// requests; only the answer call is a trajectory step.
	body, err := json.Marshal(map[string]string{"text": "say hello"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := browser.Post(h.URL+"/api/turns", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/turns: status %d body %s", resp.StatusCode, raw)
	}
	var created struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode turn: %v", err)
	}
	// Read the live stream: it must carry one model_call frame with the
	// contracted data, then close.
	frames := readTurnFrames(t, browser, h.URL+"/events?turn="+url.QueryEscape(created.TurnID))
	var modelCalls []map[string]json.RawMessage
	closed := false
	for _, frame := range frames {
		switch frame.typ {
		case "model_call":
			modelCalls = append(modelCalls, frame.data)
		case "stream_closed":
			closed = true
		}
	}
	if !closed {
		t.Fatalf("stream did not close: %v", e2eFrameTypes(frames))
	}
	if len(modelCalls) != 1 {
		t.Fatalf("%d model_call frames (%v), want 1", len(modelCalls), e2eFrameTypes(frames))
	}
	call := modelCalls[0]
	for _, key := range []string{"model", "started_at", "duration_ms", "first_token_ms", "generation_ms",
		"prompt_tokens", "completion_tokens", "reasoning_tokens", "reasoning", "tool_calls"} {
		if _, ok := call[key]; !ok {
			t.Errorf("model_call frame missing %q: %v", key, call)
		}
	}
	if string(call["model"]) != `"test"` {
		t.Errorf("model %s", call["model"])
	}
	if provider.Calls() < 2 {
		t.Fatalf("the scripted provider served %d requests, want the router and answer calls", provider.Calls())
	}

	// The row is stored for the turn before the stream closes.
	calls, err := svc.ListLLMCalls(context.Background(), created.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("%d stored model calls, want 1", len(calls))
	}
	row := calls[0]
	if row.Turn != 1 || row.Step != 1 || row.Model != "test" {
		t.Fatalf("stored row %+v", row)
	}
	if row.FirstTokenMS == nil || row.GenerationMS == nil {
		t.Fatalf("streamed call lost its timing: %+v", row)
	}

	// The trajectory API joins the row into the assistant event.
	trajectory := getTrajectory(t, browser, h.URL, created.SessionID)
	if len(trajectory.Events) != 2 {
		t.Fatalf("%d trajectory events, want user+assistant", len(trajectory.Events))
	}
	user, assistant := trajectory.Events[0], trajectory.Events[1]
	if user.Kind != "USER" || user.Turn != 1 || user.Step != 0 {
		t.Fatalf("user event %+v", user)
	}
	if assistant.Kind != "ASSISTANT" || assistant.Turn != 1 || assistant.Step != 1 {
		t.Fatalf("assistant event %+v", assistant)
	}
	if assistant.Timing == nil {
		t.Fatalf("assistant timing is null: %+v", assistant)
	}
	if _, ok := assistant.Timing["started_at"]; !ok {
		t.Fatalf("timing without started_at: %+v", assistant.Timing)
	}
	if assistant.Tokens != nil {
		t.Fatalf("tokens invented for a provider that reported none: %+v", assistant.Tokens)
	}
	if assistant.Reasoning != nil || assistant.ToolCalls != nil {
		t.Fatalf("assistant invented reasoning/tool calls: %+v", assistant)
	}
	if !strings.Contains(assistant.Summary, "hello from the scripted model") {
		t.Fatalf("assistant summary %q", assistant.Summary)
	}
}

// frame is one decoded SSE frame.
type e2eFrame struct {
	typ  string
	data map[string]json.RawMessage
}

func e2eFrameTypes(frames []e2eFrame) []string {
	out := make([]string, 0, len(frames))
	for _, f := range frames {
		out = append(out, f.typ)
	}
	return out
}

// readTurnFrames reads the turn stream until stream_closed or the bounded
// deadline. It never polls: the read blocks on the connection.
func readTurnFrames(t *testing.T, client *http.Client, target string) []e2eFrame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), approvalDeadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events status %d", resp.StatusCode)
	}
	var frames []e2eFrame
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	var typ string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			typ = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			var envelope struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &envelope); err != nil {
				t.Fatalf("bad frame data %q: %v", line, err)
			}
			payload := []byte(envelope.Data)
			if envelope.Type != "" {
				typ = envelope.Type
			} else {
				// Server-specific frames (stream_closed, question) publish their
				// payload directly rather than inside the event envelope.
				payload = []byte(strings.TrimPrefix(line, "data: "))
			}
			var data map[string]json.RawMessage
			if err := json.Unmarshal(payload, &data); err != nil {
				t.Fatalf("bad frame payload %q: %v", payload, err)
			}
			frames = append(frames, e2eFrame{typ: typ, data: data})
			if typ == "stream_closed" {
				return frames
			}
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		t.Fatalf("read stream: %v", err)
	}
	return frames
}

// trajectoryResponse is the subset of the extended trajectory the end-to-end
// test asserts.
type trajectoryResponse struct {
	Events []struct {
		Kind      string                 `json:"kind"`
		Summary   string                 `json:"summary"`
		Turn      int                    `json:"turn"`
		Step      int                    `json:"step"`
		Timing    map[string]interface{} `json:"timing"`
		Tokens    map[string]*int        `json:"tokens"`
		Reasoning *string                `json:"reasoning"`
		ToolCalls []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"tool_calls"`
	} `json:"events"`
}

// getTrajectory fetches one session's extended trajectory.
func getTrajectory(t *testing.T, client *http.Client, base, sessionID string) trajectoryResponse {
	t.Helper()
	resp, err := client.Get(base + "/api/sessions/" + url.PathEscape(sessionID) + "/trajectory")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("trajectory status %d body %s", resp.StatusCode, raw)
	}
	var out trajectoryResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode trajectory %s: %v", raw, err)
	}
	return out
}
