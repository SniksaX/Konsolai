package commands

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func TestHistoryAndResumeOfAChat(t *testing.T) {
	ctx := context.Background()
	svc := session.NewMemory(session.MemoryOptions{})
	id, err := svc.CreateSession(ctx, store.NewSession{Kind: store.KindChat, Profile: "p1", Mode: "answer", Title: "about monads"})
	if err != nil {
		t.Fatal(err)
	}
	env, out, _, _ := historyManageEnv(t, t.TempDir(), svc)
	if code := runHistory(ctx, env, nil); code != 0 || !strings.HasSuffix(strings.TrimSpace(out.String()), "about monads  chat") {
		t.Errorf("%d %q", code, out.String())
	}
	out.Reset()
	if code := runHistory(ctx, env, []string{"--here"}); code != 0 || strings.Contains(out.String(), "monads") {
		t.Errorf("a chat is in the folder: %d %q", code, out.String())
	}
	var got turn.Request
	env.RunTurn = func(_ context.Context, req turn.Request) turn.Result { got = req; return turn.Result{} }
	if code := runResume(ctx, env, []string{"1", "go on"}); code != 0 || got.ResumeSession != id {
		t.Errorf("%d %+v", code, got)
	}
}
