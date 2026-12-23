package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// sameFileInTwoProjects stores one identical file for two projects and checks
// that each project gets its own copy, that storing it again adds nothing, and
// that deleting one project removes its copy only.
func sameFileInTwoProjects(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	chunk := ChunkIn{Ref: json.RawMessage(`{"path":"a.go"}`), Content: "func Same() {}", Embedding: unitVec(1)}
	var ids []int64
	for _, root := range []string{"/a", "/b"} {
		id, err := s.UpsertProject(ctx, root, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		if n, err := s.PersistCodeFile(ctx, "home", id, "a.go", "sha", []ChunkIn{chunk}); err != nil || n != 1 {
			t.Fatalf("project %s: stored %d chunks, err=%v, want 1", root, n, err)
		}
	}
	again := chunk
	again.Profile, again.ProjectID, again.Source = "home", &ids[1], "code"
	if added, err := s.InsertChunk(ctx, again); err != nil || added {
		t.Fatalf("same chunk again: added=%v err=%v, want no second copy", added, err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM projects WHERE id = $1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	var orphans, total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE project_id IS NULL), count(*) FROM memory_chunks`).Scan(&orphans, &total); err != nil {
		t.Fatal(err)
	}
	if orphans != 0 || total != 1 {
		t.Fatalf("after the project delete: %d chunks without a project, %d in all, want 0 and 1", orphans, total)
	}
}

func TestMigration0022FreshDatabase(t *testing.T) {
	sameFileInTwoProjects(t, openTest(t))
}

// TestMigration0022AfterResetDim: /set rag reset-dim runs 0007 again, which
// brings the old constraint back, so it must apply 0022 again too.
func TestMigration0022AfterResetDim(t *testing.T) {
	s := openTest(t)
	if err := s.ResetEmbeddingDim(context.Background(), EmbeddingDim); err != nil {
		t.Fatal(err)
	}
	sameFileInTwoProjects(t, s)
}

// TestMigration0022WithoutTheTable: pgvector was missing at 0007, so there is
// no memory_chunks when 0022 runs; reset-dim creates it later.
func TestMigration0022WithoutTheTable(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 21)
	ctx := context.Background()
	for _, q := range []string{`DROP TABLE memory_files`, `DROP TABLE memory_chunks`, `UPDATE meta SET value = 'unavailable' WHERE key = 'rag'`} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate without the table: %v", err)
	}
	if ver, err := s.SchemaVersion(ctx); err != nil || ver < 22 {
		t.Fatalf("schema %d err=%v, want at least 22", ver, err)
	}
	// The reset drops by plain name and the test's search_path ends in public,
	// so empty stand-ins keep it away from the tables other tests share.
	for _, q := range []string{`CREATE TABLE memory_files ()`, `CREATE TABLE memory_chunks ()`} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ResetEmbeddingDim(ctx, EmbeddingDim); err != nil {
		t.Fatal(err)
	}
	sameFileInTwoProjects(t, s)
}

// TestMigration0022UpgradeKeepsRows: a database at 0021 where project 1 owns
// the only copy of a file that project 2 also marked as indexed. The upgrade
// keeps every chunk, forgets only project 2's mark, and project 2 can then
// store its own copy.
func TestMigration0022UpgradeKeepsRows(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 21)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var ids []int64
	for _, root := range []string{"/a", "/b"} {
		id, err := s.UpsertProject(ctx, root, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	const insert = `INSERT INTO memory_chunks (profile, project_id, source, ref, content, content_hash, embedding)
		VALUES ('home', $1, $2, $3::jsonb, $4, $5, $6::vector)`
	add := func(project *int64, source, ref, content string) {
		t.Helper()
		exec(insert, project, source, ref, content, ContentHash(content), VectorLiteral(unitVec(1)))
	}
	same := "func Same() {}"
	add(&ids[0], "code", `{"path":"a.go"}`, same)
	add(&ids[1], "code", `{"path":"own.go"}`, "func Own() {}")
	add(&ids[1], "turn", `{"session":"x"}`, "a stored turn")
	add(nil, "web", `{"url":"https://example.com"}`, "a page with no project")
	// The old key: project 2 cannot store the text project 1 owns.
	if _, err := s.pool.Exec(ctx, insert, ids[1], "code", `{"path":"a.go"}`, same, ContentHash(same), VectorLiteral(unitVec(1))); err == nil {
		t.Fatal("0021 accepted the second copy, the test does not start from the old key")
	}
	const mark = `INSERT INTO memory_files (project_id, path, sha256) VALUES ($1, $2, 'sha')`
	exec(mark, ids[0], "a.go")
	exec(mark, ids[1], "a.go")
	exec(mark, ids[1], "own.go")

	rows := func() string {
		t.Helper()
		var out string
		if err := s.pool.QueryRow(ctx, `SELECT string_agg(concat_ws('|', id, profile, project_id, source, ref, content, content_hash, embedding, created_at), E'\n' ORDER BY id) FROM memory_chunks`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := rows()
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if ver, err := s.SchemaVersion(ctx); err != nil || ver < 22 {
		t.Fatalf("schema %d err=%v, want at least 22", ver, err)
	}
	if after := rows(); after != before {
		t.Fatal("the upgrade changed stored chunks")
	}
	var old int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'memory_chunks'::regclass AND contype = 'u'`).Scan(&old); err != nil || old != 0 {
		t.Fatalf("%d unique constraints left, err=%v, want 0", old, err)
	}
	var def string
	if err := s.pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'memory_chunks_dedupe'`).Scan(&def); err != nil {
		t.Fatalf("index: %v", err)
	}
	if !strings.Contains(def, "UNIQUE") || !strings.Contains(def, "project_id") {
		t.Fatalf("index %s", def)
	}
	for _, c := range []struct {
		project int64
		path    string
		want    bool
	}{{ids[0], "a.go", true}, {ids[1], "a.go", false}, {ids[1], "own.go", true}} {
		if _, ok, err := s.MemoryFileSHA(ctx, c.project, c.path); err != nil || ok != c.want {
			t.Fatalf("project %d %s marked as indexed: %v err=%v, want %v", c.project, c.path, ok, err, c.want)
		}
	}
	if n, err := s.PersistCodeFile(ctx, "home", ids[1], "a.go", "sha", []ChunkIn{{Ref: json.RawMessage(`{"path":"a.go"}`), Content: same, Embedding: unitVec(1)}}); err != nil || n != 1 {
		t.Fatalf("project 2 after the upgrade: stored %d chunks, err=%v, want 1", n, err)
	}
	// Texts with no project are still kept once.
	noProject := ChunkIn{Profile: "home", Source: "web", Ref: json.RawMessage(`{}`), Content: "a page with no project", Embedding: unitVec(1)}
	if added, err := s.InsertChunk(ctx, noProject); err != nil || added {
		t.Fatalf("page with no project again: added=%v err=%v, want no second copy", added, err)
	}
}
