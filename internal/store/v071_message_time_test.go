package store

import (
	"context"
	"testing"
	"time"
)

// 0.7.1 A24/A8: loaded messages carry their stored time, so a reloaded
// session can measure each turn from its user message to its last event.
func TestV071LoadedMessagesCarryCreatedAt(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "message time")
	before := time.Now().Add(-time.Minute)
	for seq, role := range []string{"user", "assistant"} {
		if err := s.AppendMessage(ctx, id, seq+1, Message{Role: role, Content: role, TokenEstimate: 1}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.LoadMessages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := s.LoadMessagesPage(ctx, id, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, msgs := range map[string][]Message{"LoadMessages": all, "LoadMessagesPage": page} {
		if len(msgs) != 2 {
			t.Fatalf("%s: %d messages", name, len(msgs))
		}
		for _, m := range msgs {
			if m.CreatedAt.IsZero() || m.CreatedAt.Before(before) {
				t.Fatalf("%s: message %d created_at %v", name, m.Seq, m.CreatedAt)
			}
		}
	}
}
