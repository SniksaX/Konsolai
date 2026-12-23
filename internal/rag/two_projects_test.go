package rag

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/SniksaX/Konsolai/internal/store"
)

// oneVector embeds every text the same way, so only the project decides what a
// search can see.
type oneVector struct{}

func (oneVector) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = make([]float32, store.EmbeddingDim)
		out[i][0] = 1
	}
	return out, nil
}

// TestTwoProjectsIndexTheSameFile: two clones hold the same file. Both index
// it and both recall it, and recall in one never returns the other's copy.
func TestTwoProjectsIndexTheSameFile(t *testing.T) {
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Skipf("test database: %v", err)
	}
	schema := fmt.Sprintf("rag_two_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(context.Background())
	})
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	st, err := store.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if !st.RAGAvailable(ctx) {
		t.Skip("the test database has no pgvector")
	}

	var ids []int64
	for i := 0; i < 2; i++ {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "greet.go"), []byte("package greet\n\nfunc Zebra() string { return \"zebra\" }\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		id, err := st.UpsertProject(ctx, root, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		if _, err := Index(ctx, st, oneVector{}, "home", id, root, "", nil); err != nil {
			t.Fatalf("index project %d: %v", i+1, err)
		}
	}
	seen := map[int64]bool{}
	for i, id := range ids {
		hits, err := Search(ctx, st, oneVector{}, nil, "home", &id, "zebra", "code", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) != 1 || !strings.Contains(hits[0].Content, "Zebra") {
			t.Fatalf("project %d recalls %d chunks, want its own copy of the file", i+1, len(hits))
		}
		if seen[hits[0].ID] {
			t.Fatalf("project %d recalls the other project's copy", i+1)
		}
		seen[hits[0].ID] = true
	}
}
