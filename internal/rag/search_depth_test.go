package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// depthBackend is a SearchBackend with a fixed candidate set.
type depthBackend struct{ hits []store.SearchHit }

func (b depthBackend) RAGAvailable(context.Context) bool { return true }
func (b depthBackend) SearchVector(_ context.Context, _ string, _ *int64, _ string, _ []float32, limit int) ([]store.SearchHit, error) {
	return capHits(b.hits, limit), nil
}
func (b depthBackend) SearchText(_ context.Context, _ string, _ *int64, _, _ string, limit int) ([]store.SearchHit, error) {
	return capHits(b.hits, limit), nil
}

func capHits(hits []store.SearchHit, limit int) []store.SearchHit {
	if limit < 0 || limit > len(hits) {
		limit = len(hits)
	}
	return hits[:limit]
}

// depthEmbedder returns a one-dimension vector.
type depthEmbedder struct{}

func (depthEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	return [][]float32{{1}}, nil
}

func depthHits(n int) []store.SearchHit {
	hits := make([]store.SearchHit, n)
	for i := range hits {
		ref, _ := json.Marshal(map[string]string{"path": fmt.Sprintf("p%02d.go", i)})
		hits[i] = store.SearchHit{ID: int64(i + 1), Source: "code", Ref: ref, Content: "chunk"}
	}
	return hits
}

func depthTune() Tune {
	t := Tune{}
	t.Search.VectorTop = 64
	t.Search.TextTop = 64
	t.Search.RerankTop = 64
	t.Search.RRFK = 60
	t.Search.K = 10
	return t
}

// TestSearchTuneDepthCaps proves the eval-only path returns the requested
// depth while the public SearchTune keeps its historical max of 10.
func TestSearchTuneDepthCaps(t *testing.T) {
	ctx := context.Background()
	backend := depthBackend{hits: depthHits(80)}
	tune := depthTune()
	public, err := SearchTune(ctx, backend, depthEmbedder{}, nil, "p", nil, "query", "code", 40, tune)
	if err != nil {
		t.Fatal(err)
	}
	if len(public) != maxK {
		t.Fatalf("SearchTune returned %d hits, want the historical cap %d", len(public), maxK)
	}
	deep, err := SearchTuneDepth(ctx, backend, depthEmbedder{}, nil, "p", nil, "query", "code", 40, tune)
	if err != nil {
		t.Fatal(err)
	}
	if len(deep) != 40 {
		t.Fatalf("SearchTuneDepth returned %d hits, want 40", len(deep))
	}
	// The eval cap is still bounded.
	over, err := SearchTuneDepth(ctx, backend, depthEmbedder{}, nil, "p", nil, "query", "code", 500, tune)
	if err != nil {
		t.Fatal(err)
	}
	if len(over) != maxEvalK {
		t.Fatalf("SearchTuneDepth returned %d hits, want cap %d", len(over), maxEvalK)
	}
}

// TestSearchTuneUnchangedK proves k <= maxK behaves exactly as before.
func TestSearchTuneUnchangedK(t *testing.T) {
	backend := depthBackend{hits: depthHits(20)}
	hits, err := SearchTune(context.Background(), backend, depthEmbedder{}, nil, "p", nil, "query", "code", 6, depthTune())
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 6 {
		t.Fatalf("len %d, want 6", len(hits))
	}
}
