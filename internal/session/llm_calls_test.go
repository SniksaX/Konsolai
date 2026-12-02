package session

import (
	"context"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestLLMCallContract runs the same trajectory-detail storage contract against
// both backends: per-session sequence, ordered reads, nullable fields, isolation
// and the session-delete cascade.
func TestLLMCallContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc := f.open(t)
			ctx := context.Background()
			id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "trajectory"})
			if err != nil {
				t.Fatal(err)
			}
			other, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "other"})
			if err != nil {
				t.Fatal(err)
			}
			started := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
			first := store.LLMCall{
				Turn: 1, Step: 1, Model: "m", StartedAt: started, DurationMS: 900,
				FirstTokenMS: msPtr(100), GenerationMS: msPtr(600),
				PromptTokens: tokPtr(50), CompletionTokens: tokPtr(20), ReasoningTokens: tokPtr(3),
				ReasoningText: "why", ToolCalls: []byte(`[{"id":"c1","name":"run_shell","arguments":"{}"}]`),
			}
			if seq, err := svc.RecordLLMCall(ctx, id, first); err != nil || seq != 1 {
				t.Fatalf("record first: seq %d err %v", seq, err)
			}
			if seq, err := svc.RecordLLMCall(ctx, id, store.LLMCall{Turn: 1, Step: 2, StartedAt: started}); err != nil || seq != 2 {
				t.Fatalf("record second: seq %d err %v", seq, err)
			}
			if _, err := svc.RecordLLMCall(ctx, other, store.LLMCall{Turn: 1, Step: 1, StartedAt: started}); err != nil {
				t.Fatal(err)
			}
			got, err := svc.ListLLMCalls(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 2 || got[0].Seq != 1 || got[1].Seq != 2 {
				t.Fatalf("calls %+v", got)
			}
			if got[0].FirstTokenMS == nil || *got[0].FirstTokenMS != 100 || got[0].ReasoningText != "why" ||
				len(got[0].ToolCalls) == 0 {
				t.Fatalf("first call lost data: %+v", got[0])
			}
			if got[1].FirstTokenMS != nil || got[1].PromptTokens != nil || got[1].ToolCalls != nil {
				t.Fatalf("unknown data was invented: %+v", got[1])
			}
			otherCalls, err := svc.ListLLMCalls(ctx, other)
			if err != nil || len(otherCalls) != 1 {
				t.Fatalf("other session calls %v err=%v", otherCalls, err)
			}
			// Deleting the session removes the calls; a read reports empty (the
			// memory backend refuses the unknown session instead).
			if _, err := svc.DeleteSession(ctx, "p", id); err != nil {
				t.Fatal(err)
			}
			if left, err := svc.ListLLMCalls(ctx, id); err == nil && len(left) != 0 {
				t.Fatalf("%d calls survived the session delete", len(left))
			}
		})
	}
}

// TestLLMCallRegenerateContract proves both backends drop the re-run turn's
// calls with the messages they describe.
func TestLLMCallRegenerateContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc := f.open(t)
			ctx := context.Background()
			id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "trajectory"})
			if err != nil {
				t.Fatal(err)
			}
			for turn, text := range []string{"first", "second"} {
				seq, err := svc.NextSeq(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: text}); err != nil {
					t.Fatal(err)
				}
				seq, err = svc.NextSeq(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "assistant", Content: "answer " + text}); err != nil {
					t.Fatal(err)
				}
				if _, err := svc.RecordLLMCall(ctx, id, store.LLMCall{Turn: turn + 1, Step: 1, StartedAt: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := svc.DeleteRegenerateTail(ctx, "p", id); err != nil {
				t.Fatalf("delete regenerate tail: %v", err)
			}
			calls, err := svc.ListLLMCalls(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(calls) != 1 || calls[0].Turn != 1 {
				t.Fatalf("calls after regenerate %+v, want only turn 1", calls)
			}
		})
	}
}

// TestMemoryLLMCallCap bounds the in-memory table like the other memory tables.
func TestMemoryLLMCallCap(t *testing.T) {
	mem := NewMemory(MemoryOptions{})
	ctx := context.Background()
	id, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/w", Mode: "answer", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now().UTC()
	for i := 0; i < memoryLLMCallCap+10; i++ {
		if _, err := mem.RecordLLMCall(ctx, id, store.LLMCall{Turn: 1, Step: i + 1, StartedAt: started}); err != nil {
			t.Fatal(err)
		}
	}
	calls, err := mem.ListLLMCalls(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != memoryLLMCallCap {
		t.Fatalf("%d in-memory calls, want the %d cap", len(calls), memoryLLMCallCap)
	}
	if last := calls[len(calls)-1]; last.Seq != memoryLLMCallCap+10 {
		t.Fatalf("latest seq %d, want %d", last.Seq, memoryLLMCallCap+10)
	}
}

func tokPtr(n int) *int { return &n }

func msPtr(n int64) *int64 { return &n }
