package turn

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// storedUserRows counts the stored user messages of a session.
func storedUserRows(t *testing.T, svc *session.Memory, id string) int {
	t.Helper()
	msgs, err := svc.LoadMessages(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range msgs {
		if m.Role == "user" {
			n++
		}
	}
	return n
}

// TestEscalationStoresTheUserMessageOnce: a turn that escalates (a lookup to
// act, an answer to lookup) reruns with the same request but stores the user
// message once, whether the turn records it (the terminal) or reuses the row
// the page stored before the turn (ReuseUserMessage).
func TestEscalationStoresTheUserMessageOnce(t *testing.T) {
	cases := []struct {
		name   string
		intent string
		reps   []llm.Message
		want   string
	}{
		{"lookup to act", "lookup", []llm.Message{
			matrixCall("s1", "run_shell", `{"cmd":"touch made.txt"}`),
			matrixCall("f1", "finish", `{"summary":"done"}`),
		}, "act"},
		{"answer to lookup", "answer", []llm.Message{
			matrixCall("e1", "escalate", `{"intent":"lookup","reason":"needs the files"}`),
			matrixCall("f1", "finish", `{"summary":"looked"}`),
		}, "lookup"},
	}
	for _, tc := range cases {
		for _, reuse := range []bool{false, true} {
			name := tc.name
			if reuse {
				name += " reusing the stored row"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				dir := t.TempDir()
				svc := session.NewMemory(session.MemoryOptions{})
				id, err := svc.CreateSession(ctx, store.NewSession{Profile: "default", CWD: dir, Mode: tc.intent, Title: "esc"})
				if err != nil {
					t.Fatal(err)
				}
				const text = "make a marker file"
				if reuse {
					if err := svc.AppendMessage(ctx, id, 1, store.Message{Role: "user", Content: text}); err != nil {
						t.Fatal(err)
					}
				}
				rec := &matrixRecorder{reps: tc.reps}
				r := testRunner(t, rec.client(t), autoConfirm{})
				r.Mem = memory.NewGuardService(svc, nil)
				res := r.RunTurn(ctx, Request{Text: text, Intent: tc.intent, Yes: true, Cwd: dir, SessionID: id, ReuseUserMessage: reuse})
				if res.ExitCode != 0 || res.Intent != tc.want {
					t.Fatalf("exit %d intent %q reason %q", res.ExitCode, res.Intent, res.Reason)
				}
				if got := storedUserRows(t, svc, id); got != 1 {
					t.Fatalf("%d stored user messages, want 1", got)
				}
			})
		}
	}
}
