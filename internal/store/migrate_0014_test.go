package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestMigration0014AddsTrajectoryDetail proves the F9 migration is additive and
// safe on a populated schema-13 database: existing rows survive, llm_calls
// appears with the contracted shape, and it works with the store methods.
func TestMigration0014AddsTrajectoryDetail(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 13)
	ctx := context.Background()

	pid, err := s.UpsertProject(ctx, "/work/app", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", ProjectID: &pid, CWD: "/work/app", Mode: "answer", Title: "keep me"})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// Not AppendMessage: it writes a column of a later migration.
	if _, err := s.pool.Exec(ctx, `INSERT INTO messages (session_id, seq, role, content, token_estimate) VALUES ($1::uuid, $2, 'user', 'hello', 1)`, id, seq); err != nil {
		t.Fatal(err)
	}

	var tableCount int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = 'llm_calls'`).Scan(&tableCount); err != nil {
		t.Fatal(err)
	}
	if tableCount != 0 {
		t.Fatalf("llm_calls exists before the migration")
	}

	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate to latest: %v", err)
	}
	latest, err := LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	ver, err := s.SchemaVersion(ctx)
	if err != nil || ver != latest {
		t.Fatalf("schema after upgrade %d err=%v, want latest %d", ver, err, latest)
	}
	if latest < 14 {
		t.Fatalf("latest %d, want at least 14", latest)
	}

	// The pre-migration session and message survived.
	sess, err := s.SessionByID(ctx, id)
	if err != nil || sess.Title != "keep me" {
		t.Fatalf("pre-migration session changed: %+v err=%v", sess, err)
	}
	var content string
	if err := s.pool.QueryRow(ctx, `SELECT content FROM messages WHERE session_id = $1::uuid`, id).Scan(&content); err != nil || content != "hello" {
		t.Fatalf("pre-migration message %q err=%v", content, err)
	}

	// Column defaults match the contract for a row inserted with the minimum.
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO llm_calls (session_id, seq, started_at)
		VALUES ($1::uuid, 1, $2)`, id, time.Now().UTC()); err != nil {
		t.Fatalf("minimal insert: %v", err)
	}
	var turn, step int
	var model, reasoning string
	var duration int64
	if err := s.pool.QueryRow(ctx, `
		SELECT turn, step, model, duration_ms, reasoning_text FROM llm_calls
		WHERE session_id = $1::uuid AND seq = 1`, id).Scan(&turn, &step, &model, &duration, &reasoning); err != nil {
		t.Fatal(err)
	}
	if turn != 0 || step != 0 || model != "" || duration != 0 || reasoning != "" {
		t.Fatalf("defaults turn=%d step=%d model=%q duration=%d reasoning=%q", turn, step, model, duration, reasoning)
	}

	// The unique (session_id, seq) constraint refuses a duplicate.
	_, err = s.pool.Exec(ctx, `
		INSERT INTO llm_calls (session_id, seq, started_at) VALUES ($1::uuid, 1, $2)`,
		id, time.Now().UTC())
	if err == nil || !strings.Contains(err.Error(), "llm_calls_session_id_seq_key") {
		t.Fatalf("duplicate seq error %v", err)
	}

	// Deleting the session cascades its calls away.
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM llm_calls`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d llm_calls rows survived the session delete", left)
	}
}

// TestMigration0014AdditiveOnFullSchema pins that applying the migration again
// (an already-migrated schema) is a no-op rather than an error: every statement
// is IF NOT EXISTS.
func TestMigration0014AdditiveOnFullSchema(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	body, err := migrationFS.ReadFile("migrations/0014_trajectory_detail.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range splitSQL(string(body)) {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("re-applying the migration statement failed: %v", err)
		}
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate after a re-applied 0014: %v", err)
	}
}
