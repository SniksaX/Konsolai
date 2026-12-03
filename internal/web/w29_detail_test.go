package web

// WEB-29 T1: shape-level trajectory tests (one TOOL event per tool call, an
// unmatched provider call still becomes one ASSISTANT event, no event cap).

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// w29DetailEvent is the decoded extended trajectory event.
type w29DetailEvent struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Lane       string  `json:"lane"`
	Summary    string  `json:"summary"`
	Start      *string `json:"start"`
	DurationMS *int64  `json:"duration_ms"`
	Tokens     *struct {
		Prompt     *int `json:"prompt"`
		Completion *int `json:"completion"`
		Reasoning  *int `json:"reasoning"`
	} `json:"tokens"`
	Result        *string `json:"result"`
	ResultPreview string  `json:"result_preview"`
	Schema        string  `json:"schema"`
	Timing        *struct {
		StartedAt  string `json:"started_at"`
		DurationMS int64  `json:"duration_ms"`
	} `json:"timing"`
	ToolCalls []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"tool_calls"`
}

type w29DetailBody struct {
	Events     []w29DetailEvent `json:"events"`
	TotalCount int              `json:"total_count"`
}

func w29Decode(t *testing.T, base string, client *http.Client, id string) w29DetailBody {
	t.Helper()
	resp := do(t, base, client, http.MethodGet, "/api/sessions/"+id+"/trajectory", nil)
	defer resp.Body.Close()
	var body w29DetailBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

func w29Summaries(events []w29DetailEvent) []string {
	out := make([]string, 0, len(events))
	for _, ev := range events {
		out = append(out, ev.ID+":"+ev.Summary)
	}
	sort.Strings(out)
	return out
}

// TestW29ToolMessageDoesNotBecomeAnEvent pins the shape on the small in-memory
// fixture: one assistant tool call + its stored tool message + one action row
// must produce exactly ONE TOOL event carrying the result.
func TestW29ToolMessageDoesNotBecomeAnEvent(t *testing.T) {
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
	var body w29DetailBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var tools []w29DetailEvent
	for _, ev := range body.Events {
		if ev.Kind == "TOOL" {
			tools = append(tools, ev)
		}
	}
	if len(tools) != 1 {
		t.Fatalf("tool events %d, want 1 (the tool message is not a second event): %v", len(tools), w29Summaries(tools))
	}
	if tools[0].Result == nil || !strings.Contains(*tools[0].Result, "wrote a.txt") {
		t.Fatalf("tool event result %v", tools[0].Result)
	}
	if tools[0].Summary != "write_file" && !strings.HasPrefix(tools[0].Summary, "write_file ") {
		t.Fatalf("tool summary %q, want the tool name and its args", tools[0].Summary)
	}
	if len(tools[0].ToolCalls) != 1 || tools[0].ToolCalls[0].ID != "call-1" {
		t.Fatalf("tool event call block %+v, want the one call id", tools[0].ToolCalls)
	}
}

// TestW29UnmatchedProviderCallStillAppears: a recorded call with no stored
// assistant message (old/partial session) must still be one ASSISTANT event.
func TestW29UnmatchedProviderCallStillAppears(t *testing.T) {
	svc, id := trajectoryFixture(t)
	ctx := context.Background()
	prompt, completion := 11, 7
	if _, err := svc.RecordLLMCall(ctx, id, store.LLMCall{
		Turn: 1, Step: 7, Model: "orphan-model", StartedAt: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), DurationMS: 55,
		PromptTokens: &prompt, CompletionTokens: &completion,
	}); err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{Sessions: svc, CWD: "/work/app", Profile: "p", History: "not-saved", Approval: "ask", Port: 0, Token: "exchange-token", Dist: distFS()})
	if err != nil {
		t.Fatal(err)
	}
	client, base := exchange(t, srv.Handler())
	resp := do(t, base, client, http.MethodGet, "/api/sessions/"+id+"/trajectory", nil)
	defer resp.Body.Close()
	var body w29DetailBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	var orphan *w29DetailEvent
	for i := range body.Events {
		if body.Events[i].Timing != nil && body.Events[i].Schema == "" && body.Events[i].Kind == "ASSISTANT" && body.Events[i].Tokens != nil && body.Events[i].Tokens.Prompt != nil && *body.Events[i].Tokens.Prompt == prompt {
			orphan = &body.Events[i]
		}
	}
	if orphan == nil {
		t.Fatalf("recorded provider call with no assistant message produced no ASSISTANT event: %+v", body.Events)
	}
	if orphan.Start == nil || orphan.DurationMS == nil || *orphan.DurationMS != 55 {
		t.Fatalf("orphan model event timing %+v", orphan)
	}
	if body.TotalCount != len(body.Events) {
		t.Fatalf("total_count %d != events %d", body.TotalCount, len(body.Events))
	}
}

// TestW29NoEventCap: 60 actions plus the stored messages are all returned and
// total_count says so; no presentation may claim a short list is complete.
func TestW29NoEventCap(t *testing.T) {
	baseSvc, id := trajectoryFixture(t)
	actions := make([]store.ActionRow, 0, 60)
	for i := 0; i < 60; i++ {
		actions = append(actions, store.ActionRow{Seq: 100 + i, Tool: "read_file", Args: []byte(`{"path":"a.txt"}`), Kind: "read", Output: "line"})
	}
	svc := actionService{Service: baseSvc, actions: actions}
	srv, err := New(Options{Sessions: svc, CWD: "/work/app", Profile: "p", History: "not-saved", Approval: "ask", Port: 0, Token: "exchange-token", Dist: distFS()})
	if err != nil {
		t.Fatal(err)
	}
	client, base := exchange(t, srv.Handler())
	resp := do(t, base, client, http.MethodGet, "/api/sessions/"+id+"/trajectory", nil)
	defer resp.Body.Close()
	var body w29DetailBody
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Events) < 64 {
		t.Fatalf("events %d, want all 64 (4 messages + 60 actions)", len(body.Events))
	}
	if body.TotalCount != len(body.Events) {
		t.Fatalf("total_count %d != events %d", body.TotalCount, len(body.Events))
	}
	ids := map[string]bool{}
	for _, ev := range body.Events {
		if ids[ev.ID] {
			t.Fatalf("duplicate event id %q", ev.ID)
		}
		ids[ev.ID] = true
	}
}
