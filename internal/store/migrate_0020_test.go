package store

import (
	"context"
	"testing"
	"time"
)

// TestMigration0020AddsNullableCachedTokens: on a database at 0019 with a
// stored model call, 0020 adds llm_calls.cached_tokens as a nullable integer
// with no default and no backfill. The old row keeps NULL (unknown); a new row
// stores 0 and a positive count, and a row without the value stays NULL.
func TestMigration0020AddsNullableCachedTokens(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 19)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "cached calls"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO llm_calls (session_id, seq, turn, step, started_at, duration_ms, prompt_tokens)
		VALUES ($1::uuid, 1, 1, 1, $2, 900, 1200)`, id, time.Now().UTC()); err != nil {
		t.Fatalf("insert at 0019: %v", err)
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if ver, err := s.SchemaVersion(ctx); err != nil || ver < 20 {
		t.Fatalf("schema %d err=%v, want at least 20", ver, err)
	}
	var dataType, nullable string
	var def *string
	if err := s.pool.QueryRow(ctx, `SELECT data_type, is_nullable, column_default FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'llm_calls' AND column_name = 'cached_tokens'`).Scan(&dataType, &nullable, &def); err != nil {
		t.Fatalf("cached_tokens column: %v", err)
	}
	if dataType != "integer" || nullable != "YES" || def != nil {
		t.Fatalf("cached_tokens is %s nullable=%s default=%v, want nullable integer with no default", dataType, nullable, def)
	}
	if err := s.VerifySchema(ctx); err != nil {
		t.Fatal(err)
	}
	zero, hits := 0, 800
	for _, n := range []*int{&zero, &hits, nil} {
		if _, err := s.RecordLLMCall(ctx, id, LLMCall{Turn: 1, Step: 2, StartedAt: time.Now().UTC(), DurationMS: 50, CachedTokens: n}); err != nil {
			t.Fatal(err)
		}
	}
	calls, err := s.ListLLMCalls(ctx, id)
	if err != nil || len(calls) != 4 {
		t.Fatalf("calls %+v err=%v", calls, err)
	}
	if calls[0].CachedTokens != nil {
		t.Fatalf("the old row reads back cached tokens: %d", *calls[0].CachedTokens)
	}
	if calls[1].CachedTokens == nil || *calls[1].CachedTokens != 0 {
		t.Fatalf("a reported 0 did not read back: %v", calls[1].CachedTokens)
	}
	if calls[2].CachedTokens == nil || *calls[2].CachedTokens != 800 {
		t.Fatalf("cached tokens %v, want 800", calls[2].CachedTokens)
	}
	if calls[3].CachedTokens != nil {
		t.Fatalf("an unreported value was stored: %d", *calls[3].CachedTokens)
	}
}
