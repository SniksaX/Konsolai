package store

import (
	"context"
	"testing"
)

// oldSession makes a session in a schema that has no sessions.kind yet.
func oldSession(t *testing.T, s *Store, ns NewSession) string {
	t.Helper()
	var id string
	err := s.pool.QueryRow(context.Background(), `
		INSERT INTO sessions (profile, project_id, cwd, mode, model, title, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'active') RETURNING id::text`,
		ns.Profile, ns.ProjectID, ns.CWD, ns.Mode, ns.Model, ns.Title).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Migration 0024: a session from before is a code session, and only the two
// kinds can be stored.
func TestMigration0024SessionKind(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 23)
	ctx := context.Background()
	id := oldSession(t, s, NewSession{Profile: "p", CWD: "/work/app", Mode: "act", Title: "old"})
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifySchema(ctx); err != nil {
		t.Fatal(err)
	}
	if sess, err := s.SessionByID(ctx, id); err != nil || sess.Kind != KindCode || sess.CWD != "/work/app" {
		t.Fatalf("%+v %v", sess, err)
	}
	if _, err := s.CreateSession(ctx, NewSession{Kind: "other", Profile: "p", Mode: "answer"}); err == nil {
		t.Fatal("an unknown kind was stored")
	}
	if fix := schemaFix("sessions", "kind"); fix != "0024_session_kind.sql" {
		t.Fatal(fix)
	}
}
