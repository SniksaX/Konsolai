package store

import (
	"context"
	"strings"
	"testing"
)

// TestMigration0011AddsSessionOwner proves the dead-owner migration is
// additive and safe on a populated schema-10 database: existing sessions keep
// their data, the owner columns default to "unknown", and the schema version
// moves to 11.
func TestMigration0011AddsSessionOwner(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 10)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "keep me"})
	if err != nil {
		t.Fatalf("create session on schema 10: %v", err)
	}
	if err := s.EndSession(ctx, id, "finished"); err != nil {
		t.Fatalf("end session on schema 10: %v", err)
	}

	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate to 11: %v", err)
	}
	ver, err := s.SchemaVersion(ctx)
	if err != nil || ver != 11 {
		t.Fatalf("schema after upgrade %d err=%v, want 11", ver, err)
	}
	latest, err := LatestVersion()
	if err != nil || latest != 11 {
		t.Fatalf("latest %d err=%v, want 11", latest, err)
	}

	sess, err := s.SessionByID(ctx, id)
	if err != nil {
		t.Fatalf("read the pre-migration session: %v", err)
	}
	if sess.Title != "keep me" || sess.Status != "finished" {
		t.Fatalf("pre-migration session changed: %+v", sess)
	}
	var host, start string
	var pid int
	if err := s.pool.QueryRow(ctx, `
		SELECT owner_host, owner_pid, owner_start FROM sessions WHERE id = $1::uuid`, id).
		Scan(&host, &pid, &start); err != nil {
		t.Fatalf("read the owner defaults: %v", err)
	}
	if host != "" || pid != 0 || start != "" {
		t.Fatalf("owner defaults %q/%d/%q, want unknown", host, pid, start)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'sessions'
		ORDER BY column_name`)
	if err != nil {
		t.Fatal(err)
	}
	cols := ""
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		cols += name + " "
	}
	rows.Close()
	for _, want := range []string{"owner_host", "owner_pid", "owner_start"} {
		if !strings.Contains(cols, want) {
			t.Fatalf("column %q missing from %q", want, cols)
		}
	}
}
