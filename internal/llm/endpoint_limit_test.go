package llm

import (
	"testing"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// TestEndpointLimitSharedAcrossModels: two models on one endpoint share one
// limiter of one size, whatever each client was built with; the explicit
// agents.max_parallel value wins over the host default.
func TestEndpointLimitSharedAcrossModels(t *testing.T) {
	_, url := newGateServer(t, 4)
	rt := corestate.New(corestate.Options{})
	a := New(url, "model-a")
	a.SetRuntime(rt)
	a.SetConcurrency(3)
	b := New(url, "model-b")
	b.SetRuntime(rt)
	b.SetConcurrency(3)
	la, lb := a.limiter(), b.limiter()
	if la != lb || la.Max() != 3 {
		t.Fatalf("limiters %p/%p max %d, want one of 3", la, lb, la.Max())
	}
	a.SetMaxParallel(5)
	b.SetMaxParallel(5)
	for i := 0; i < 3; i++ {
		if a.limiter().Max() != 5 || b.limiter().Max() != 5 {
			t.Fatalf("max flips: a %d b %d", a.limiter().Max(), b.limiter().Max())
		}
	}
	if c := a.Child(); c.limiter() != la || c.limiter().Max() != 5 {
		t.Fatal("a child client does not share the endpoint limit")
	}
}
