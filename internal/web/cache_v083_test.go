package web

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestTrajectoryCallCarriesItsCachedTokens: a stored call's cached tokens
// reach the Trajectory token block; a call without them omits the field.
func TestTrajectoryCallCarriesItsCachedTokens(t *testing.T) {
	prompt, cached := 1200, 900
	var hit trajectoryDetailEvent
	attachCall(&hit, store.LLMCall{StartedAt: time.Now(), PromptTokens: &prompt, CachedTokens: &cached})
	if hit.Tokens == nil || hit.Tokens.Cached == nil || *hit.Tokens.Cached != 900 {
		t.Fatalf("tokens %+v", hit.Tokens)
	}
	var plain trajectoryDetailEvent
	attachCall(&plain, store.LLMCall{StartedAt: time.Now(), PromptTokens: &prompt})
	raw, err := json.Marshal(plain.Tokens)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "cached") {
		t.Fatalf("a call without a cache count carries one: %s", raw)
	}
}

// TestTurnStatsSumTheCachedTokens: the turn block sums the cached tokens and
// the prompt tokens of the calls that reported them, for a true hit rate, and
// the generation time with its tokens for tokens per second; a turn whose
// calls never reported either has none of these fields.
func TestTurnStatsSumTheCachedTokens(t *testing.T) {
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	n := func(v int) *int { return &v }
	ms := func(v int64) *int64 { return &v }
	msgs := []store.Message{{Seq: 1, Role: "user", CreatedAt: at}, {Seq: 2, Role: "assistant", CreatedAt: at}, {Seq: 3, Role: "user", CreatedAt: at}}
	calls := []store.LLMCall{
		{Turn: 1, StartedAt: at, PromptTokens: n(1000), CachedTokens: n(600), CompletionTokens: n(50), GenerationMS: ms(500)},
		{Turn: 1, StartedAt: at, PromptTokens: n(1000), CachedTokens: n(0)},
		{Turn: 1, StartedAt: at, PromptTokens: n(500)},
		{Turn: 2, StartedAt: at, PromptTokens: n(700)},
	}
	turns := turnStatsList(msgs, 1, calls, nil, nil)
	if len(turns) != 2 {
		t.Fatalf("%d turns", len(turns))
	}
	if turns[0].CachedTokens == nil || *turns[0].CachedTokens != 600 || turns[0].CachePromptTokens != 2000 || turns[0].PromptTokens != 2500 ||
		turns[0].GenerationMS != 500 || turns[0].GenerationTokens != 50 {
		t.Fatalf("turn 1 %+v", turns[0])
	}
	raw, err := json.Marshal(turns[1])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "cache") || strings.Contains(string(raw), "generation") {
		t.Fatalf("turn 2 carries cache fields: %s", raw)
	}
}
