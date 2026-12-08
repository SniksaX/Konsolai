package store

import (
	"context"
	"testing"
	"time"
)

// TestMigration0019AddsNullableRateLimits: on a database at 0018 with a stored
// model call, 0019 adds llm_calls.rate_limits as a nullable JSON column with no
// default. The old row keeps NULL and reads back with no waits; a new row
// stores its waits and reads them back.
func TestMigration0019AddsNullableRateLimits(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 18)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Title: "old calls"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO llm_calls (session_id, seq, turn, step, started_at, duration_ms)
		VALUES ($1::uuid, 1, 1, 1, $2, 900)`, id, time.Now().UTC()); err != nil {
		t.Fatalf("insert at 0018: %v", err)
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if ver, err := s.SchemaVersion(ctx); err != nil || ver < 19 {
		t.Fatalf("schema %d err=%v, want at least 19", ver, err)
	}
	var dataType, nullable string
	var def *string
	if err := s.pool.QueryRow(ctx, `SELECT data_type, is_nullable, column_default FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'llm_calls' AND column_name = 'rate_limits'`).Scan(&dataType, &nullable, &def); err != nil {
		t.Fatalf("rate_limits column: %v", err)
	}
	if dataType != "jsonb" || nullable != "YES" || def != nil {
		t.Fatalf("rate_limits is %s nullable=%s default=%v, want nullable jsonb with no default", dataType, nullable, def)
	}
	if err := s.VerifySchema(ctx); err != nil {
		t.Fatal(err)
	}

	waits := []byte(`[{"attempt":1,"retry_after_s":2,"waited_ms":2003}]`)
	if _, err := s.RecordLLMCall(ctx, id, LLMCall{Turn: 1, Step: 2, StartedAt: time.Now().UTC(), DurationMS: 50, RateLimits: waits}); err != nil {
		t.Fatal(err)
	}
	calls, err := s.ListLLMCalls(ctx, id)
	if err != nil || len(calls) != 2 {
		t.Fatalf("calls %+v err=%v", calls, err)
	}
	if calls[0].RateLimits != nil {
		t.Fatalf("the old row reads back waits: %s", calls[0].RateLimits)
	}
	if string(calls[1].RateLimits) != `[{"attempt": 1, "waited_ms": 2003, "retry_after_s": 2}]` {
		t.Fatalf("stored waits %s", calls[1].RateLimits)
	}
}
