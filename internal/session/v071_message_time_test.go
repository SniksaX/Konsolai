package session

import (
	"context"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// 0.7.1 A24: both backends return the time each message was stored, so the
// page can measure every turn from its user message.
func TestV071MessagesCarryCreatedAt(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			ctx := context.Background()
			svc := f.open(t)
			id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "times"})
			if err != nil {
				t.Fatal(err)
			}
			before := time.Now().Add(-time.Minute)
			if err := svc.AppendMessage(ctx, id, 1, store.Message{Role: "user", Content: "hi", TokenEstimate: 1}); err != nil {
				t.Fatal(err)
			}
			msgs, err := svc.LoadMessages(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(msgs) != 1 || msgs[0].CreatedAt.Before(before) {
				t.Fatalf("messages %+v, want a stored time", msgs)
			}
		})
	}
}
