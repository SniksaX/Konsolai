package store

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func lifetimeChunk(t *testing.T, st *Store, projectID *int64, source, sessionID, content string, dim int) {
	t.Helper()
	ref, _ := json.Marshal(map[string]any{"session_id": sessionID, "title": "t"})
	ok, err := st.InsertChunk(context.Background(), ChunkIn{
		Profile: "home", ProjectID: projectID, Source: source, Ref: ref, Content: content, Embedding: unitVec(dim),
	})
	if err != nil || !ok {
		t.Fatalf("insert %q: %v %v", content, ok, err)
	}
}

func chunkCount(t *testing.T, st *Store, where string, args ...any) int {
	t.Helper()
	var n int
	if err := st.pool.QueryRow(context.Background(), `SELECT count(*) FROM memory_chunks WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeletingASessionDeletesItsChunks(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	if !st.RAGAvailable(ctx) {
		t.Skip("pgvector is not available")
	}
	gone := historySession(t, st, "home", "answer", nil, "/a", "gone")
	kept := historySession(t, st, "home", "answer", nil, "/a", "kept")
	for i, id := range []string{gone, kept} {
		lifetimeChunk(t, st, nil, "turn", id, fmt.Sprint("turn text ", i), i)
		lifetimeChunk(t, st, nil, "summary", id, fmt.Sprint("summary text ", i), i)
	}
	if _, err := st.DeleteSessionHistory(ctx, "home", gone); err != nil {
		t.Fatal(err)
	}
	if n := chunkCount(t, st, `ref->>'session_id' = $1`, gone); n != 0 {
		t.Fatalf("%d chunks of the deleted session remain", n)
	}
	if n := chunkCount(t, st, `ref->>'session_id' = $1`, kept); n != 2 {
		t.Fatalf("%d chunks of the kept session, want 2", n)
	}
	if _, err := st.ClearSessionHistory(ctx, "home", nil, "/a", false, false); err != nil {
		t.Fatal(err)
	}
	if n := chunkCount(t, st, `true`); n != 0 {
		t.Fatalf("%d chunks remain after a clear", n)
	}
}

func TestPruneDeletesOldAndOrphanChunks(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	if !st.RAGAvailable(ctx) {
		t.Skip("pgvector is not available")
	}
	old := historySession(t, st, "home", "answer", nil, "/a", "old")
	kept := historySession(t, st, "home", "answer", nil, "/a", "kept")
	lifetimeChunk(t, st, nil, "turn", old, "old turn", 0)
	lifetimeChunk(t, st, nil, "turn", "00000000-0000-0000-0000-000000000001", "orphan of an earlier delete", 1)
	lifetimeChunk(t, st, nil, "turn", kept, "kept turn", 2)
	lifetimeChunk(t, st, nil, "web", "", "old page", 3)
	lifetimeChunk(t, st, nil, "web", "", "new page", 4)
	for _, q := range []string{
		`UPDATE sessions SET last_activity_at = now() - interval '200 days' WHERE title = 'old'`,
		`UPDATE memory_chunks SET created_at = now() - interval '200 days' WHERE content = 'old page'`,
	} {
		if _, err := st.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.PruneIfDue(ctx, 90); err != nil {
		t.Fatal(err)
	}
	if n := chunkCount(t, st, `content IN ('kept turn', 'new page')`); n != 2 {
		t.Fatalf("%d live chunks, want 2", n)
	}
	if n := chunkCount(t, st, `true`); n != 2 {
		t.Fatalf("%d chunks after the prune, want 2", n)
	}
}

func TestRecallStaysInItsProject(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	if !st.RAGAvailable(ctx) {
		t.Skip("pgvector is not available")
	}
	a, err := st.UpsertProject(ctx, "/a", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.UpsertProject(ctx, "/b", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	lifetimeChunk(t, st, &a, "turn", "", "client secret plan", 0)
	lifetimeChunk(t, st, &a, "web", "", "client page plan", 1)
	for name, tc := range map[string]struct {
		project *int64
		want    int
	}{"own": {&a, 2}, "other": {&b, 0}, "none": {nil, 0}} {
		vec, err := st.SearchVector(ctx, "home", tc.project, "all", unitVec(0), 10)
		if err != nil {
			t.Fatal(err)
		}
		txt, err := st.SearchText(ctx, "home", tc.project, "all", "plan", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(vec) != tc.want || len(txt) != tc.want {
			t.Fatalf("%s project: vector %d text %d, want %d", name, len(vec), len(txt), tc.want)
		}
	}
}
