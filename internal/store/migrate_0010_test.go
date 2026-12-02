package store

import (
	"context"
	"io/fs"
	"sort"
	"strings"
	"testing"
)

// applySchemaUpTo applies the embedded migrations up to (and including) max
// manually, exactly like an older binary would have, so the next Migrate call
// proves the upgrade path.
func applySchemaUpTo(t *testing.T, s *Store, max int) {
	t.Helper()
	ctx := context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version int PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		version, err := migrationVersion(name)
		if err != nil {
			t.Fatal(err)
		}
		if version > max {
			continue
		}
		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if version == 7 {
			if err := applyRAGMigration(ctx, tx, string(body), "vector"); err != nil {
				t.Fatal(err)
			}
		} else {
			for _, stmt := range splitSQL(string(body)) {
				if _, err := tx.Exec(ctx, stmt); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// TestMigration0010UpgradesSchema9 proves a v0.5.0 schema-9 database upgrades
// cleanly through 10 to the current schema and accepts the code-running
// decision values.
func TestMigration0010UpgradesSchema9(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 9)
	ver, err := s.SchemaVersion(context.Background())
	if err != nil || ver != 9 {
		t.Fatalf("schema before upgrade %d err=%v", ver, err)
	}
	if err := s.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	latest, err := LatestVersion()
	if err != nil || latest < 10 {
		t.Fatalf("latest %d err=%v", latest, err)
	}
	ver, err = s.SchemaVersion(context.Background())
	if err != nil || ver != latest {
		t.Fatalf("schema after upgrade %d err=%v, want latest %d", ver, err, latest)
	}
	var def string
	err = s.pool.QueryRow(context.Background(), `
		SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conname = 'actions_decision_check'
		  AND connamespace = current_schema()::regnamespace`).Scan(&def)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"code_running_approved", "code_running_rejected", "code_running_refused"} {
		if !strings.Contains(def, want) {
			t.Fatalf("constraint misses %s: %s", want, def)
		}
	}
}

// TestMigrationVersionsAreContiguous pins the migration numbering so a gap or
// duplicate prefix cannot slip in.
func TestMigrationVersionsAreContiguous(t *testing.T) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	versions := make([]int, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		v, err := migrationVersion(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		versions = append(versions, v)
	}
	sort.Ints(versions)
	for i, v := range versions {
		if v != i+1 {
			t.Fatalf("migration numbering %v", versions)
		}
	}
	// The count is not pinned: additive migrations keep landing. The versions
	// remain contiguous and the last one is the schema the code expects.
	if len(versions) == 0 || versions[len(versions)-1] != len(versions) {
		t.Fatalf("migration numbering %v", versions)
	}
}
