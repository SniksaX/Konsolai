package turn

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// traceSink opts into the live events and records them.
type traceSink struct {
	mu     sync.Mutex
	events []event.Event
}

func (s *traceSink) Emit(e event.Event) {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
}

func (s *traceSink) WantsLiveEvents() bool { return true }

func (s *traceSink) snapshot() []event.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]event.Event(nil), s.events...)
}

// traceFixture builds a session service behind a guard and a runner whose sink
// opts into the live events.
func traceFixture(t *testing.T) (*Runner, session.Service, string, *traceSink) {
	t.Helper()
	svc := session.NewMemory(session.MemoryOptions{})
	guard := memory.NewGuardService(svc, nil)
	ctx := context.Background()
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "trajectory"})
	if err != nil {
		t.Fatal(err)
	}
	sink := &traceSink{}
	return &Runner{Mem: guard, Sink: sink}, svc, id, sink
}

// appendMessage stores one message and returns its sequence.
func appendTraceMessage(t *testing.T, svc session.Service, id, role, content string) {
	t.Helper()
	ctx := context.Background()
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: role, Content: content}); err != nil {
		t.Fatal(err)
	}
}

func intPointer(n int) *int       { return &n }
func int64Pointer(n int64) *int64 { return &n }

// TestTrajectoryTraceRecordsCalls is the F9 recorder contract: one row per
// stored assistant message, turn from the user boundaries, step 1-based inside
// the turn, unknown data null, the live frame emitted per completed call and a
// discarded call never stored.
func TestTrajectoryTraceRecordsCalls(t *testing.T) {
	r, svc, id, sink := traceFixture(t)
	ctx := context.Background()
	appendTraceMessage(t, svc, id, "user", "first question")
	r.trace.Store(r.beginTrajectory(id))
	if r.trace.Load() == nil {
		t.Fatal("recorder not armed")
	}

	started := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	r.trace.Load().onCall(llm.CallTrace{
		Model: "test-model", StartedAt: started, Duration: 1200 * time.Millisecond,
		FirstToken: 300 * time.Millisecond, Generation: 800 * time.Millisecond,
		HaveFirst: true, HaveGeneration: true,
		Usage:         llm.Usage{PromptTokens: 100, CompletionTokens: 40, ReasoningTokens: 7},
		ReasoningText: "the provider returned this",
		ToolCalls:     []llm.ToolCall{{ID: "call-1", Function: llm.FunctionCall{Name: "write_file", Arguments: `{"path":"a.txt"}`}}},
	})
	tap := &sessionTap{trace: r.trace.Load()}
	if err := tap.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "the answer"}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.ListLLMCalls(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("%d rows, want 1", len(rows))
	}
	row := rows[0]
	if row.Seq != 1 || row.Turn != 1 || row.Step != 1 || row.Model != "test-model" {
		t.Fatalf("row identity %+v", row)
	}
	if row.DurationMS != 1200 || row.FirstTokenMS == nil || *row.FirstTokenMS != 300 ||
		row.GenerationMS == nil || *row.GenerationMS != 800 {
		t.Fatalf("row timing %+v", row)
	}
	if row.PromptTokens == nil || *row.PromptTokens != 100 || row.CompletionTokens == nil ||
		*row.CompletionTokens != 40 || row.ReasoningTokens == nil || *row.ReasoningTokens != 7 {
		t.Fatalf("row tokens %+v", row)
	}
	if row.ReasoningText != "the provider returned this" || len(row.ToolCalls) == 0 {
		t.Fatalf("row text/tool calls %+v", row)
	}
	if !row.StartedAt.Equal(started) {
		t.Fatalf("started_at %v", row.StartedAt)
	}

	// A failed/discarded call completes but stores nothing: its pending trace is
	// replaced by the next accepted call, which becomes step 2.
	r.trace.Load().onCall(llm.CallTrace{Model: "discarded", StartedAt: started})
	r.trace.Load().onCall(llm.CallTrace{Model: "second", StartedAt: started.Add(time.Second)})
	if err := tap.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "second answer"}); err != nil {
		t.Fatal(err)
	}
	rows, err = svc.ListLLMCalls(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1].Seq != 2 || rows[1].Step != 2 || rows[1].Model != "second" {
		t.Fatalf("rows after the discarded call %+v", rows)
	}
	if rows[1].FirstTokenMS != nil || rows[1].PromptTokens != nil || rows[1].ToolCalls != nil {
		t.Fatalf("unknown data was invented: %+v", rows[1])
	}

	// The next turn restarts the step counter.
	appendTraceMessage(t, svc, id, "user", "second question")
	r.trace.Store(r.beginTrajectory(id))
	r.trace.Load().onCall(llm.CallTrace{Model: "third", StartedAt: started.Add(2 * time.Second)})
	if err := (&sessionTap{trace: r.trace.Load()}).Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "third answer"}); err != nil {
		t.Fatal(err)
	}
	rows, err = svc.ListLLMCalls(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[2].Turn != 2 || rows[2].Step != 1 {
		t.Fatalf("rows after the second turn %+v", rows)
	}

	// Every completed call reaches the live sink as one model_call frame, even
	// the discarded one (the page shows live activity, the row is stored only
	// when its message was accepted).
	var frames []event.ModelCall
	for _, e := range sink.snapshot() {
		if call, ok := e.(event.ModelCall); ok {
			frames = append(frames, call)
		}
	}
	if len(frames) != 4 {
		t.Fatalf("%d model_call frames, want 4", len(frames))
	}
	if frames[0].Model != "test-model" || frames[0].Reasoning != "the provider returned this" ||
		len(frames[0].ToolCalls) != 1 || frames[0].ToolCalls[0].Name != "write_file" {
		t.Fatalf("first live frame %+v", frames[0])
	}
	if frames[0].PromptTokens == nil || *frames[0].PromptTokens != 100 {
		t.Fatalf("live tokens %+v", frames[0])
	}
	if frames[1].Model != "discarded" || frames[2].Model != "second" || frames[3].Model != "third" {
		t.Fatalf("live frame order %q %q %q", frames[1].Model, frames[2].Model, frames[3].Model)
	}
}

// TestTrajectoryTraceWithoutServiceIsSilent keeps a headless memory-off turn
// free of recording and live frames; a live page sink still gets the frames.
func TestTrajectoryTraceWithoutServiceIsSilent(t *testing.T) {
	r := &Runner{}
	if tr := r.beginTrajectory("session"); tr != nil {
		t.Fatal("recorder armed without a session service or a live sink")
	}
	live := &traceSink{}
	r = &Runner{Sink: live}
	tr := r.beginTrajectory("session")
	if tr == nil {
		t.Fatal("recorder not armed for a live sink")
	}
	tr.onCall(llm.CallTrace{Model: "live-only", StartedAt: time.Now().UTC()})
	tr.onAssistantMessage(context.Background())
	frames := live.snapshot()
	if len(frames) != 1 {
		t.Fatalf("%d live frames, want 1", len(frames))
	}
	if call, ok := frames[0].(event.ModelCall); !ok || call.Model != "live-only" {
		t.Fatalf("frame %#v", frames[0])
	}
	// Nil-safe calls are part of the integration: a disabled recorder never
	// panics and emits nothing.
	var nilTrace *trajectoryTrace
	nilTrace.onCall(llm.CallTrace{})
	nilTrace.onAssistantMessage(context.Background())
	tr = &trajectoryTrace{}
	tr.onAssistantMessage(context.Background())
}

// TestCallTracePointerHelpers guards the nullable conversion helpers used by
// the recorder.
func TestCallTracePointerHelpers(t *testing.T) {
	if *intPointer(3) != 3 || *int64Pointer(4) != 4 {
		t.Fatal("pointer helpers")
	}
}
