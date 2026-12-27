package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

// rowsOf returns every row of a table as text, in a fixed order, without the
// given columns.
func rowsOf(t *testing.T, s *Store, table string, without ...string) []string {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT (to_jsonb(t) - $1::text[])::text FROM `+table+` t ORDER BY 1`, append([]string{}, without...))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	return out
}

func tables(t *testing.T, s *Store) []string {
	t.Helper()
	var out []string
	if err := s.pool.QueryRow(context.Background(), `
		SELECT array_agg(table_name::text ORDER BY table_name) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// Migration 0025 on a v1.0 database with many sessions: every row of every
// table stays as it was, and every folder is a project.
func TestMigration0025KeepsEverySession(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 24)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO projects (root) SELECT '/work/repo' || i FROM generate_series(1, 20) i`,
		`INSERT INTO sessions (profile, project_id, cwd, mode, model, title, status, kind, last_activity_at)
		 SELECT 'p' || i % 2,
			CASE WHEN i % 4 = 0 THEN (SELECT id FROM projects WHERE root = '/work/repo' || (i % 20 + 1)) END,
			CASE i % 4 WHEN 0 THEN '/work/repo' || (i % 20 + 1) || '/sub' WHEN 1 THEN '' ELSE '/work/plain' || i % 30 END,
			'code', 'm', 'session ' || i, 'finished', CASE i % 4 WHEN 1 THEN 'chat' ELSE 'code' END, now() - make_interval(mins => i)
		 FROM generate_series(1, 3000) i`,
		`INSERT INTO messages (session_id, seq, role, content, token_estimate) SELECT id, 1, 'user', 'message of ' || title, 3 FROM sessions`,
		`INSERT INTO messages (session_id, seq, role, content, token_estimate) SELECT id, 2, 'assistant', 'answer', 2 FROM sessions`,
		`INSERT INTO actions (session_id, seq, tool, args, kind, decision, is_error, duration_ms) SELECT id, 1, 'read_file', '{"path":"a"}', 'read', 'auto', false, 3 FROM sessions`,
		`INSERT INTO llm_calls (session_id, seq, turn, step, model, started_at, duration_ms, prompt_tokens) SELECT id, 1, 1, 1, 'm', now(), 5, 100 FROM sessions`,
		`INSERT INTO project_prefs (profile, path, label) VALUES ('p0', '/work/repo1', 'First')`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	names, before := tables(t, s), map[string][]string{}
	for _, name := range names {
		if name != "schema_migrations" {
			before[name] = rowsOf(t, s, name)
		}
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.VerifySchema(ctx); err != nil {
		t.Fatal(err)
	}
	for name, want := range before {
		if got := rowsOf(t, s, name, "shared_project_id", "shared_tokens"); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %d rows before, %d after, or another content", name, len(want), len(got))
		}
	}
	for _, profile := range []string{"p0", "p1"} {
		var folders, sessions, chats int
		if err := s.pool.QueryRow(ctx, `
			SELECT count(DISTINCT COALESCE(r.root, s.cwd)) FILTER (WHERE s.kind = 'code'),
				count(*) FILTER (WHERE s.kind = 'code'), count(*) FILTER (WHERE s.kind = 'chat')
			FROM sessions s LEFT JOIN projects r ON r.id = s.project_id WHERE s.profile = $1`, profile).Scan(&folders, &sessions, &chats); err != nil {
			t.Fatal(err)
		}
		list, err := s.SharedProjects(ctx, profile)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, p := range list {
			n += p.Sessions
			if p.Folder == "" || strings.HasSuffix(p.Folder, "/sub") || p.Name != "" || p.Files != 0 || p.Rules != "" {
				t.Errorf("%+v", p)
			}
		}
		if len(list) != folders || n != sessions || folders == 0 {
			t.Errorf("%s: %d projects of %d folders with %d of %d sessions, %d chats", profile, len(list), folders, n, sessions, chats)
		}
	}
	if fix := schemaFix("sessions", "shared_project_id"); fix != "0025_shared_projects.sql" {
		t.Error(fix)
	}
	if fix := schemaFix("llm_calls", "shared_tokens"); fix != "0025_shared_projects.sql" {
		t.Error(fix)
	}
}

// A database that v1.0 uses is refused, and nothing in it changes.
func TestOlderDatabaseIsRefused(t *testing.T) {
	s := openSchema(t)
	s.allowUpgrade = false
	ctx := context.Background()
	applySchemaUpTo(t, s, 24)
	id := oldSession(t, s, NewSession{Profile: "p", CWD: "/work/app", Mode: "code", Title: "old"})
	before := tables(t, s)

	for _, value := range []string{"", "false", "1"} {
		t.Setenv(UpgradeVariable, value)
		err := s.migrate(ctx)
		var refused *UpgradeError
		if !errors.As(err, &refused) || refused.Version != 24 || !strings.Contains(err.Error(), UpgradeVariable+"=true") {
			t.Fatalf("%q: %v", value, err)
		}
	}
	if v, err := s.SchemaVersion(ctx); err != nil || v != 24 || !reflect.DeepEqual(tables(t, s), before) {
		t.Fatalf("schema %d %v, tables %v", v, err, tables(t, s))
	}

	t.Setenv(UpgradeVariable, "true")
	if err := s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Setenv(UpgradeVariable, "")
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("a database with projects is refused: %v", err)
	}
	if p, ok, err := s.SessionSharedProject(ctx, id); err != nil || !ok || p.Folder != "/work/app" {
		t.Fatalf("%+v %v %v", p, ok, err)
	}
}

func TestNewDatabaseNeedsNoUpgradeVariable(t *testing.T) {
	s := openSchema(t)
	s.allowUpgrade = false
	t.Setenv(UpgradeVariable, "")
	if err := s.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSharedProjects(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	repo, err := s.UpsertProject(ctx, "/work/shop", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	newSession := func(ns NewSession) string {
		t.Helper()
		ns.Profile, ns.Mode = "p", "code"
		id, err := s.CreateSession(ctx, ns)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	inRepo := newSession(NewSession{ProjectID: &repo, CWD: "/work/shop/api"})
	plain := newSession(NewSession{CWD: "/work/notes"})
	chat := newSession(NewSession{Kind: KindChat})
	projectOf := func(session string) SharedProject {
		t.Helper()
		p, _, err := s.SessionSharedProject(ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if _, err := s.SaveProjectPref(ctx, ProjectPref{Profile: "p", Path: "/work/notes", Label: "My notes"}); err != nil {
		t.Fatal(err)
	}
	if a, b := projectOf(inRepo), projectOf(plain); a.Folder != "/work/shop" || a.Title != "shop" || b.Folder != "/work/notes" || b.Title != "My notes" {
		t.Fatalf("%+v %+v", a, b)
	}
	if _, ok, err := s.SessionSharedProject(ctx, chat); ok || err != nil {
		t.Fatalf("a chat has a project: %v", err)
	}

	// The folder that is already a project gets the name.
	shop, err := s.CreateSharedProject(ctx, "p", "Shop", "/work/shop")
	if err != nil || shop.ID != projectOf(inRepo).ID || shop.Title != "Shop" || shop.Sessions != 1 {
		t.Fatalf("%+v %v", shop, err)
	}
	if _, err := s.CreateSharedProject(ctx, "p", "Other", "/work/shop"); !errors.Is(err, ErrSharedFolderTaken) {
		t.Fatal(err)
	}
	if _, err := s.CreateSharedProject(ctx, "p", "SHOP", ""); !errors.Is(err, ErrSharedNameTaken) {
		t.Fatal(err)
	}
	if _, err := s.CreateSharedProject(ctx, "q", "Shop", "/work/shop"); err != nil {
		t.Fatalf("another profile: %v", err)
	}

	// In and out again.
	for _, id := range []string{chat, plain} {
		if err := s.SetSessionSharedProject(ctx, "p", id, &shop.ID); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.SharedProjects(ctx, "p")
	if err != nil || len(list) != 1 || list[0].Sessions != 3 {
		t.Fatalf("the empty folder project should be gone: %+v %v", list, err)
	}
	if rows, err := s.SharedProjectSessions(ctx, "p", shop.ID, 2); err != nil || len(rows) != 2 {
		t.Fatalf("%+v %v", rows, err)
	}
	if rows, err := s.SharedProjectSessions(ctx, "q", shop.ID, 9); err != nil || len(rows) != 0 {
		t.Fatalf("another profile: %+v %v", rows, err)
	}
	ids, err := s.SharedProjectsOfSessions(ctx, "p", []string{chat, plain, inRepo})
	if err != nil || ids[chat] != (SessionProject{ID: shop.ID}) || ids[plain].ID != shop.ID || ids[plain].Home == shop.ID || ids[plain].Home == 0 || ids[inRepo] != (SessionProject{ID: shop.ID, Home: shop.ID}) {
		t.Fatalf("%v %v", ids, err)
	}
	if err := s.SetSessionSharedProject(ctx, "p", plain, nil); err != nil || projectOf(plain).Folder != "/work/notes" {
		t.Fatalf("%v", err)
	}
	if err := s.SetSessionSharedProject(ctx, "q", chat, &shop.ID); !errors.Is(err, ErrNoSharedProject) {
		t.Fatalf("a project of another profile: %v", err)
	}
	if err := s.SetSessionSharedProject(ctx, "p", "nope", nil); !errors.Is(err, ErrSessionNotFound) {
		t.Fatal(err)
	}

	// Changes.
	p, err := s.UpdateSharedProject(ctx, "p", shop.ID, SharedProjectChange{Rules: ptr("Always use Bun.")})
	if err != nil || p.Rules != "Always use Bun." || p.Name != "Shop" || p.Folder != "/work/shop" {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err = s.UpdateSharedProject(ctx, "p", shop.ID, SharedProjectChange{Folder: ptr("/work/notes")}); err != nil || projectOf(plain).ID != shop.ID {
		t.Fatalf("an empty folder project did not give way: %+v %v", p, err)
	}
	if projectOf(inRepo).Folder != "/work/shop" || projectOf(inRepo).ID == shop.ID {
		t.Fatal("the session of the old folder is in no project of its own")
	}
	if _, err := s.UpdateSharedProject(ctx, "p", shop.ID+999, SharedProjectChange{Folder: ptr("/work/shop")}); !errors.Is(err, ErrNoSharedProject) {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.AllowSharedHost(ctx, shop.ID, "models.example"); err != nil {
			t.Fatal(err)
		}
	}
	if p, _ = s.SharedProject(ctx, "p", shop.ID); !reflect.DeepEqual(p.RemoteHosts, []string{"models.example"}) {
		t.Fatalf("%+v", p)
	}
	if err := s.AllowSharedHost(ctx, shop.ID, "other.example"); err != nil {
		t.Fatal(err)
	}
	for range 2 { // taking back twice is no error
		if p, err = s.ForbidSharedHost(ctx, "p", shop.ID, "models.example"); err != nil || !reflect.DeepEqual(p.RemoteHosts, []string{"other.example"}) {
			t.Fatalf("%+v %v", p, err)
		}
	}
	if _, err = s.ForbidSharedHost(ctx, "another", shop.ID, "other.example"); !errors.Is(err, ErrNoSharedProject) {
		t.Fatal(err)
	}
	if p, _ = s.SharedProject(ctx, "p", shop.ID); len(p.RemoteHosts) != 1 {
		t.Fatalf("another profile took it back: %+v", p)
	}

	// Files.
	f, err := s.SaveSharedFile(ctx, shop.ID, "notes.md", SharedText, []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.SaveSharedFile(ctx, shop.ID, "notes.md", SharedText, []byte("three"))
	if err != nil || again.ID != f.ID || again.Size != 5 || again.SHA256 == f.SHA256 {
		t.Fatalf("%+v %v", again, err)
	}
	if got, err := s.SharedFile(ctx, shop.ID, f.ID); err != nil || string(got.Content) != "three" || got.Name != "notes.md" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.SharedFile(ctx, shop.ID+1, f.ID); !errors.Is(err, ErrNoSharedFile) {
		t.Fatal(err)
	}
	if _, err := s.SaveSharedFile(ctx, shop.ID, "big", SharedText, make([]byte, MaxSharedBytes)); !errors.Is(err, ErrSharedFull) {
		t.Fatal(err)
	}
	if _, err := s.SaveSharedFile(ctx, shop.ID+999, "a", SharedText, nil); !errors.Is(err, ErrNoSharedProject) {
		t.Fatal(err)
	}
	if files, err := s.SharedFiles(ctx, shop.ID); err != nil || len(files) != 1 || files[0].Content != nil {
		t.Fatalf("%+v %v", files, err)
	}

	// Deleting a project keeps its sessions.
	if err := s.DeleteSharedProject(ctx, "q", shop.ID); !errors.Is(err, ErrNoSharedProject) {
		t.Fatal(err)
	}
	if err := s.DeleteSharedProject(ctx, "p", shop.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.SessionSharedProject(ctx, chat); ok || err != nil {
		t.Fatal("the chat is still in the deleted project", err)
	}
	if _, err := s.SessionByID(ctx, chat); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSharedFile(ctx, shop.ID, f.ID); !errors.Is(err, ErrNoSharedFile) {
		t.Fatal("the files of a deleted project are still there", err)
	}
}

func TestUsageOfSharedFiles(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/shop", Mode: "code"})
	if err != nil {
		t.Fatal(err)
	}
	p, _, err := s.SessionSharedProject(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range []LLMCall{{PromptTokens: ptr(100), SharedTokens: ptr(40)}, {PromptTokens: ptr(10), SharedTokens: ptr(40)}, {PromptTokens: ptr(5)}} {
		c.Turn, c.Step, c.Model, c.StartedAt = 1, 1, "m", now
		if _, err := s.RecordLLMCall(ctx, id, c); err != nil {
			t.Fatal(err)
		}
	}
	calls, err := s.ListLLMCalls(ctx, id)
	if err != nil || len(calls) != 3 || calls[0].SharedTokens == nil || *calls[0].SharedTokens != 40 || calls[2].SharedTokens != nil {
		t.Fatalf("%+v %v", calls, err)
	}
	rows, err := s.Usage(ctx, "p", []UsageDay{{Day: "d", From: now.Add(-time.Hour), To: now.Add(time.Hour)}})
	if err != nil || len(rows) != 1 || rows[0].InputTokens != 115 || rows[0].SharedTokens != 50 || rows[0].ProjectID != p.ID {
		t.Fatalf("%+v %v", rows, err)
	}
}
