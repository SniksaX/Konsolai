package store

import (
	"context"
	"strings"
	"testing"
)

// TestMigration0013AddsSessionApprovalMode proves the R3 migration is additive
// and safe on a populated schema-12 database: an existing session keeps its data
// and reads approval_mode "ask", the default applies to the column, and the
// CHECK constraint refuses a mode the approval policy cannot mean.
func TestMigration0013AddsSessionApprovalMode(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 12)
	ctx := context.Background()
	pid, err := s.UpsertProject(ctx, "/work/app", []string{"go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Insert the pre-migration row with the schema-12 SQL: CreateSession now
	// writes the approval_mode column the migration is about to add.
	var id string
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO sessions (profile, project_id, cwd, mode, model, title, status)
		VALUES ('p', $1, '/work/app', 'answer', 'm', 'keep me', 'active') RETURNING id::text`, pid).Scan(&id); err != nil {
		t.Fatalf("create session on schema 12: %v", err)
	}
	seq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// Not AppendMessage: it writes a column of a later migration.
	if _, err := s.pool.Exec(ctx, `INSERT INTO messages (session_id, seq, role, content, token_estimate) VALUES ($1::uuid, $2, 'user', 'hello', 1)`, id, seq); err != nil {
		t.Fatal(err)
	}

	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate to 13: %v", err)
	}
	latest, err := LatestVersion()
	if err != nil || latest < 13 {
		t.Fatalf("latest %d err=%v", latest, err)
	}
	ver, err := s.SchemaVersion(ctx)
	if err != nil || ver != latest {
		t.Fatalf("schema after upgrade %d err=%v, want latest %d", ver, err, latest)
	}

	// The pre-migration row keeps its data and reads the default mode.
	var mode string
	if err := s.pool.QueryRow(ctx, `SELECT approval_mode FROM sessions WHERE id = $1::uuid`, id).Scan(&mode); err != nil {
		t.Fatalf("read approval_mode: %v", err)
	}
	if mode != "ask" {
		t.Fatalf("pre-migration session approval_mode %q, want %q", mode, "ask")
	}
	sess, err := s.SessionByID(ctx, id)
	if err != nil || sess.Title != "keep me" {
		t.Fatalf("pre-migration session changed: %+v err=%v", sess, err)
	}
	var content string
	if err := s.pool.QueryRow(ctx, `SELECT content FROM messages WHERE session_id = $1::uuid`, id).Scan(&content); err != nil || content != "hello" {
		t.Fatalf("pre-migration message %q err=%v", content, err)
	}

	// The constraint accepts the two real modes and refuses anything else.
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET approval_mode = 'all_safe' WHERE id = $1::uuid`, id); err != nil {
		t.Fatalf("set all_safe: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET approval_mode = 'never' WHERE id = $1::uuid`, id); err == nil || !strings.Contains(err.Error(), "sessions_approval_mode_check") {
		t.Fatalf("unknown approval mode accepted: err=%v", err)
	}

	// A session created after the migration gets the default too.
	fresh, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "fresh"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT approval_mode FROM sessions WHERE id = $1::uuid`, fresh).Scan(&mode); err != nil || mode != "ask" {
		t.Fatalf("new session approval_mode %q err=%v, want %q", mode, err, "ask")
	}
}
