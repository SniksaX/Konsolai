package session

import (
	"context"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestAgentRunContract runs the scout run storage contract against both
// backends: ordered reads, the round trip, isolation, the parent history left
// untouched, the regenerate cleanup and the session-delete cascade.
func TestAgentRunContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc := f.open(t)
			ctx := context.Background()
			id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "scouts"})
			if err != nil {
				t.Fatal(err)
			}
			other, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "other"})
			if err != nil {
				t.Fatal(err)
			}
			for turn, text := range []string{"first", "second"} {
				for _, role := range []string{"user", "assistant"} {
					seq, err := svc.NextSeq(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: role, Content: text}); err != nil {
						t.Fatal(err)
					}
				}
				started := time.Date(2026, 12, 6, 9, turn, 0, 0, time.UTC)
				ended := started.Add(time.Second)
				for _, agent := range []string{"a1", "a2"} {
					run := store.AgentRun{Turn: turn + 1, ToolCallID: "call-" + text, Agent: agent, Task: "task " + agent,
						Status: "done", Model: "m", TokensIn: 10, TokensOut: 5, StartedAt: started, EndedAt: &ended,
						Summary: "summary " + agent, Transcript: []byte(`[{"role":"assistant","content":"x"}]`)}
					if _, err := svc.RecordAgentRun(ctx, id, run); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := svc.RecordAgentRun(ctx, other, store.AgentRun{Turn: 1, Agent: "a1", StartedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			got, err := svc.ListAgentRuns(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 4 || got[0].Agent != "a1" || got[1].Agent != "a2" || got[2].Turn != 2 {
				t.Fatalf("runs %+v", got)
			}
			if got[0].Task != "task a1" || got[0].Summary != "summary a1" || got[0].TokensIn != 10 ||
				got[0].EndedAt == nil || len(got[0].Transcript) == 0 {
				t.Fatalf("first run lost data: %+v", got[0])
			}
			msgs, err := svc.LoadMessages(ctx, id)
			if err != nil || len(msgs) != 4 {
				t.Fatalf("parent messages %d err=%v, want 4", len(msgs), err)
			}
			if otherRuns, err := svc.ListAgentRuns(ctx, other); err != nil || len(otherRuns) != 1 {
				t.Fatalf("other session runs %v err=%v", otherRuns, err)
			}
			if _, err := svc.DeleteRegenerateTail(ctx, "p", id); err != nil {
				t.Fatalf("delete regenerate tail: %v", err)
			}
			kept, err := svc.ListAgentRuns(ctx, id)
			if err != nil || len(kept) != 2 || kept[0].Turn != 1 || kept[1].Turn != 1 {
				t.Fatalf("runs after regenerate %+v err=%v, want only turn 1", kept, err)
			}
			if _, err := svc.DeleteSession(ctx, "p", id); err != nil {
				t.Fatal(err)
			}
			if left, err := svc.ListAgentRuns(ctx, id); err == nil && len(left) != 0 {
				t.Fatalf("%d runs survived the session delete", len(left))
			}
		})
	}
}

// TestMemoryAgentRunCap bounds the in-memory table like the other memory tables.
func TestMemoryAgentRunCap(t *testing.T) {
	mem := NewMemory(MemoryOptions{})
	ctx := context.Background()
	id, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/w", Mode: "answer", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < memoryAgentRunCap+5; i++ {
		if _, err := mem.RecordAgentRun(ctx, id, store.AgentRun{Turn: 1, Agent: "a1", StartedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := mem.ListAgentRuns(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != memoryAgentRunCap || runs[len(runs)-1].ID != int64(memoryAgentRunCap+5) {
		t.Fatalf("%d in-memory runs (last %d), want the %d cap", len(runs), runs[len(runs)-1].ID, memoryAgentRunCap)
	}
}
