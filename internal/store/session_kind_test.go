package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// Recall in a chat finds chats only, and no other recall finds one: not in a
// project, and not outside of any.
func TestRecallKeepsChatsApart(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if !s.RAGAvailable(ctx) {
		t.Skip("the test database has no pgvector")
	}
	pid, err := s.UpsertProject(ctx, "/work/app", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	add := func(kind, cwd, source, text string, project *int64) string {
		t.Helper()
		id, err := s.CreateSession(ctx, NewSession{Kind: kind, Profile: "p", ProjectID: project, CWD: cwd, Mode: "answer", Title: text})
		if err != nil {
			t.Fatal(err)
		}
		ref, _ := json.Marshal(map[string]string{"session_id": id, "title": text})
		if source == "web" || source == "code" {
			ref = []byte(`{}`)
		}
		if ok, err := s.InsertChunk(ctx, ChunkIn{Profile: "p", ProjectID: project, Source: source, Ref: ref, Content: "zebra " + text, Embedding: unitVec(0)}); err != nil || !ok {
			t.Fatal(ok, err)
		}
		return id
	}
	chat := add(KindChat, "", "turn", "chat", nil)
	add(KindChat, "", "summary", "chat summary", nil)
	add(KindCode, "/tmp/loose", "turn", "loose", nil)
	add(KindCode, "/tmp/loose", "web", "loose web", nil)
	add(KindCode, "/work/app", "turn", "app", &pid)
	add(KindCode, "/work/app", "code", "app code", &pid)

	check := func(project *int64, scope string, want ...string) {
		t.Helper()
		byVector, err := s.SearchVector(ctx, "p", project, scope, unitVec(0), 30)
		if err != nil {
			t.Fatal(err)
		}
		byText, err := s.SearchText(ctx, "p", project, scope, "zebra", 30)
		if err != nil {
			t.Fatal(err)
		}
		for _, hits := range [][]SearchHit{byVector, byText} {
			var got []string
			for _, h := range hits {
				got = append(got, h.Content[len("zebra "):])
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("project %v scope %q: got %q, want %q", project != nil, scope, got, want)
			}
		}
	}
	check(nil, ScopeChats, "chat", "chat summary")
	check(nil, "all", "loose", "loose web")
	check(nil, "sessions", "loose")
	check(&pid, "all", "app", "app code")

	// In a folder it is a session of the project, also for recall.
	if err := s.OpenInFolder(ctx, "p", chat, "/work/app", &pid); err != nil {
		t.Fatal(err)
	}
	check(nil, ScopeChats, "chat summary")
	check(nil, "sessions", "loose")
	check(&pid, "sessions", "app", "chat")
	if err := s.OpenInFolder(ctx, "p", chat, "/work/app", &pid); !errors.Is(err, ErrNotChat) {
		t.Fatal(err)
	}
}
