package session

import (
	"context"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestChatContract runs on both backends: a chat is in no folder and in no
// project, until it is opened in one.
func TestChatContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		t.Run(f.name, func(t *testing.T) {
			svc := f.open(t)
			ctx := context.Background()
			create := func(kind, cwd string) string {
				t.Helper()
				id, err := svc.CreateSession(ctx, store.NewSession{Kind: kind, Profile: "p", CWD: cwd, Mode: "answer", Title: kind + cwd})
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			code := create("", "/work/app")
			chat := create(store.KindChat, "")
			ids := func(kind string) []string {
				t.Helper()
				rows, err := svc.SessionsOfKind(ctx, "p", kind, "", 10)
				if err != nil {
					t.Fatal(err)
				}
				var out []string
				for _, r := range rows {
					if r.Kind != kind {
						t.Errorf("row %q has kind %q, want %q", r.Title, r.Kind, kind)
					}
					out = append(out, r.ID)
				}
				return out
			}
			if got := ids(store.KindChat); len(got) != 1 || got[0] != chat {
				t.Fatalf("chats = %q", got)
			}
			if got := ids(store.KindCode); len(got) != 1 || got[0] != code {
				t.Fatalf("code sessions = %q", got)
			}
			// The history of a folder is not that of the chats.
			for _, cwd := range []string{"", "/tmp/loose"} {
				if n, err := svc.ClearSessions(ctx, "p", cwd, false, false); err != nil || n.Sessions != 0 {
					t.Fatalf("clearing the project %q deleted %d sessions: %v", cwd, n.Sessions, err)
				}
			}
			if err := svc.OpenInFolder(ctx, "p", code, "/work/app", nil); !errors.Is(err, ErrNotChat) {
				t.Fatalf("a code session was opened again: %v", err)
			}
			if err := svc.OpenInFolder(ctx, "other", chat, "/work/app", nil); err == nil {
				t.Fatal("a chat of another profile was opened")
			}
			if err := svc.OpenInFolder(ctx, "p", chat, "/work/new", nil); err != nil {
				t.Fatal(err)
			}
			got, err := svc.SessionByID(ctx, chat)
			if err != nil {
				t.Fatal(err)
			}
			if got.Kind != store.KindCode || got.CWD != "/work/new" {
				t.Fatalf("after opening: kind %q, folder %q", got.Kind, got.CWD)
			}
			if n := len(ids(store.KindChat)); n != 0 {
				t.Fatalf("%d chats left", n)
			}
		})
	}
}
