package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// trajectoryDetailBody is the decoded extended trajectory response.
type trajectoryDetailBody struct {
	Events []struct {
		ID            string                 `json:"id"`
		Kind          string                 `json:"kind"`
		Lane          string                 `json:"lane"`
		Summary       string                 `json:"summary"`
		Detail        string                 `json:"detail"`
		Start         *string                `json:"start"`
		DurationMS    *int64                 `json:"duration_ms"`
		Tokens        map[string]*int        `json:"tokens"`
		Result        *string                `json:"result"`
		Turn          int                    `json:"turn"`
		Step          int                    `json:"step"`
		Schema        string                 `json:"schema"`
		ResultPreview string                 `json:"result_preview"`
		Timing        map[string]interface{} `json:"timing"`
		Reasoning     *string                `json:"reasoning"`
		ToolCalls     []event.ToolCallBlock  `json:"tool_calls"`
	} `json:"events"`
}

// actionService lets the trajectory shape test feed stored actions: the
// in-memory session backend does not keep the actions table.
type actionService struct {
	session.Service
	actions []store.ActionRow
}

func (s actionService) ListActions(context.Context, string) ([]store.ActionRow, error) {
	return append([]store.ActionRow(nil), s.actions...), nil
}

// trajectoryFixture builds one session with a user/assistant/tool pair, an
// action and one recorded model call on step 1.
func trajectoryFixture(t *testing.T) (session.Service, string) {
	t.Helper()
	svc := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "act", Title: "trajectory"})
	if err != nil {
		t.Fatal(err)
	}
	appendMsg := func(role, content, toolCallID string, toolCalls []byte) int {
		t.Helper()
		seq, err := svc.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.AppendMessage(ctx, id, seq, store.Message{
			Role: role, Content: content, ToolCalls: toolCalls, ToolCallID: toolCallID,
		}); err != nil {
			t.Fatal(err)
		}
		return seq
	}
	appendMsg("user", "write a file", "", nil)
	appendMsg("assistant", "I will write it", "", []byte(`[{"id":"call-1","type":"function","function":{"name":"write_file","arguments":"{\"path\":\"a.txt\"}"}}]`))
	appendMsg("tool", "wrote a.txt", "call-1", nil)
	appendMsg("assistant", "done", "", nil)
	first := int64(300)
	gen := int64(800)
	prompt, completion, reasoning := 100, 40, 7
	reasonText := "the provider reasoning"
	started := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	if _, err := svc.RecordLLMCall(ctx, id, store.LLMCall{
		Turn: 1, Step: 1, Model: "test-model", StartedAt: started, DurationMS: 1200,
		FirstTokenMS: &first, GenerationMS: &gen,
		PromptTokens: &prompt, CompletionTokens: &completion, ReasoningTokens: &reasoning,
		ReasoningText: reasonText,
		ToolCalls:     []byte(`[{"id":"call-1","name":"write_file","arguments":"{\"path\":\"a.txt\"}"}]`),
	}); err != nil {
		t.Fatal(err)
	}
	return svc, id
}

// TestTrajectoryDetailShape checks the extended event objects through the real
// route: the old fields keep their meaning, the F9 fields carry the recorded
// data of step 1, missing data is null, and the turn/step rule is the
// documented one (user starts a turn, assistant starts a step, tools join it).
func TestTrajectoryDetailShape(t *testing.T) {
	baseSvc, id := trajectoryFixture(t)
	svc := actionService{Service: baseSvc, actions: []store.ActionRow{
		{Seq: 5, Tool: "write_file", Args: []byte(`{"path":"a.txt"}`), Kind: "write", Output: "wrote a.txt\nsecond line"},
	}}
	srv, err := New(Options{Sessions: svc, CWD: "/work/app", Profile: "p", History: "not-saved", Approval: "ask", Port: 0, Token: "exchange-token", Dist: distFS()})
	if err != nil {
		t.Fatal(err)
	}
	client, base := exchange(t, srv.Handler())
	resp := do(t, base, client, http.MethodGet, "/api/sessions/"+id+"/trajectory", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("trajectory status %d", resp.StatusCode)
	}
	var body trajectoryDetailBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, ev := range body.Events {
		kinds = append(kinds, ev.ID+":"+ev.Kind)
	}
	if len(body.Events) != 4 {
		t.Fatalf("%d events %v, want 4 (one tool event for the one tool call)", len(body.Events), kinds)
	}
	user, writer, answer, action := body.Events[0], body.Events[1], body.Events[2], body.Events[3]
	if user.Kind != "USER" || user.Turn != 1 || user.Step != 0 || user.Schema != "" {
		t.Fatalf("user event %+v", user)
	}
	if writer.Kind != "ASSISTANT" || writer.Turn != 1 || writer.Step != 1 {
		t.Fatalf("assistant event %+v", writer)
	}
	if writer.Summary != "I will write it" || writer.Detail != "I will write it" {
		t.Fatalf("historical fields changed: %+v", writer)
	}
	if writer.Timing == nil {
		t.Fatal("assistant timing is null")
	}
	if writer.Timing["started_at"] != "2026-12-02T12:00:00Z" {
		t.Fatalf("started_at %v", writer.Timing["started_at"])
	}
	if writer.Timing["duration_ms"] != float64(1200) || writer.Timing["first_token_ms"] != float64(300) ||
		writer.Timing["generation_ms"] != float64(800) {
		t.Fatalf("timing %+v", writer.Timing)
	}
	if writer.Start == nil || *writer.Start != "2026-12-02T12:00:00Z" || writer.DurationMS == nil || *writer.DurationMS != 1200 {
		t.Fatalf("top-level model timing start=%v duration=%v", writer.Start, writer.DurationMS)
	}
	if writer.Tokens == nil || writer.Tokens["prompt"] == nil || *writer.Tokens["prompt"] != 100 ||
		writer.Tokens["completion"] == nil || *writer.Tokens["completion"] != 40 ||
		writer.Tokens["reasoning"] == nil || *writer.Tokens["reasoning"] != 7 {
		t.Fatalf("tokens %+v", writer.Tokens)
	}
	if writer.Reasoning == nil || *writer.Reasoning != "the provider reasoning" {
		t.Fatalf("reasoning %v", writer.Reasoning)
	}
	if len(writer.ToolCalls) != 1 || writer.ToolCalls[0].Name != "write_file" || writer.ToolCalls[0].ID != "call-1" {
		t.Fatalf("tool calls %+v", writer.ToolCalls)
	}
	if writer.ResultPreview != "I will write it" {
		t.Fatalf("assistant preview %q", writer.ResultPreview)
	}
	// The second assistant message has no recorded call: its F9 fields are null.
	if answer.Kind != "ASSISTANT" || answer.Step != 2 || answer.Timing != nil || answer.Tokens != nil || answer.Reasoning != nil {
		t.Fatalf("uncalled assistant %+v", answer)
	}
	if answer.ToolCalls != nil {
		t.Fatalf("uncalled assistant tool calls %+v", answer.ToolCalls)
	}
	// The stored tool reply is merged into its action: one TOOL event carries
	// the tool name/args, the action result and the one-line preview.
	if action.Kind != "TOOL" || action.Schema != "write_file" || action.Result == nil || *action.Result != "wrote a.txt\nsecond line" {
		t.Fatalf("action event %+v", action)
	}
	if action.ResultPreview != "wrote a.txt" {
		t.Fatalf("action preview %q", action.ResultPreview)
	}
	// 0.7.1 A25: the title is the tool and its display target, not raw JSON.
	if action.Summary != "write_file a.txt" {
		t.Fatalf("action summary %q, want the tool name and its target", action.Summary)
	}
	if len(action.ToolCalls) != 1 || action.ToolCalls[0].Name != "write_file" || action.ToolCalls[0].ID != "call-1" {
		t.Fatalf("action tool block %+v", action.ToolCalls)
	}
	if action.Start != nil || action.DurationMS != nil {
		t.Fatalf("old action rows without started_at must keep null timing: %+v", action)
	}
	for _, ev := range body.Events {
		if ev.Turn < 0 || ev.Step < 0 {
			t.Fatalf("negative numbering %+v", ev)
		}
	}
}

// TestTrajectoryDetailNullsAndMissingSession covers a session with no model
// calls (every F9 field null) and the 404 the historical route returned.
func TestTrajectoryDetailNullsAndMissingSession(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "plain"})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}
	seq, err = svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "assistant", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{Sessions: svc, CWD: "/work/app", Profile: "p", Port: 0, Token: "exchange-token", Dist: distFS()})
	if err != nil {
		t.Fatal(err)
	}
	client, base := exchange(t, srv.Handler())
	resp := do(t, base, client, http.MethodGet, "/api/sessions/"+id+"/trajectory", nil)
	defer resp.Body.Close()
	var body trajectoryDetailBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Events) != 2 {
		t.Fatalf("%d events", len(body.Events))
	}
	for _, ev := range body.Events {
		if ev.Timing != nil || ev.Tokens != nil || ev.Reasoning != nil || ev.ToolCalls != nil {
			t.Fatalf("event without a call has data: %+v", ev)
		}
		if ev.Turn != 1 {
			t.Fatalf("turn %d, want 1", ev.Turn)
		}
	}
	missing := do(t, base, client, http.MethodGet, "/api/sessions/11111111-1111-1111-1111-111111111111/trajectory", nil)
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing session status %d", missing.StatusCode)
	}
	var apiErr struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(missing.Body).Decode(&apiErr); err != nil || apiErr.Error.Code != "not_found" {
		t.Fatalf("missing session error %+v err=%v", apiErr, err)
	}
}

// TestTrajectoryDetailPreviewCaps keeps the one-line, already-capped preview.
func TestTrajectoryDetailPreviewCaps(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"one line\nsecond line", "one line"},
		{"  trimmed  ", "trimmed"},
		{strings.Repeat("x", maxResultPreviewRunes+50), strings.Repeat("x", maxResultPreviewRunes-1) + "…"},
	}
	for _, tc := range cases {
		if got := previewLine(tc.in); got != tc.want {
			t.Errorf("previewLine(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
