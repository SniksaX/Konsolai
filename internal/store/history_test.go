package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// openHistoryStore opens an isolated schema for the history query tests, so the
// shared public schema is never touched and the tests skip cleanly when no test
// database is configured.
func openHistoryStore(t *testing.T) *Store {
	t.Helper()
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	var tok [6]byte
	if _, err := rand.Read(tok[:]); err != nil {
		t.Fatal(err)
	}
	schema := "kth_" + hex.EncodeToString(tok[:])
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+ident+" CASCADE")
		admin.Close()
	})
	st, err := OpenWith(ctx, raw, OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

// historySession creates one session row for the tests.
func historySession(t *testing.T, st *Store, profile, mode string, projectID *int64, cwd, title string) string {
	t.Helper()
	id, err := st.CreateSession(context.Background(), NewSession{
		Profile: profile, ProjectID: projectID, CWD: cwd, Mode: mode, Model: "test", Title: title,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// historyMessage appends one message row to a session.
func historyMessage(t *testing.T, st *Store, sessionID string, seq int, role, content string) {
	t.Helper()
	if err := st.AppendMessage(context.Background(), sessionID, seq, Message{Role: role, Content: content}); err != nil {
		t.Fatal(err)
	}
}

// historyAction records one action row.
func historyAction(t *testing.T, st *Store, sessionID string, seq int) {
	t.Helper()
	if err := st.RecordAction(context.Background(), ActionIn{
		SessionID: sessionID, Seq: seq, Tool: "read_file", Args: []byte(`{"path":"a"}`),
		Kind: "read", Decision: "auto", Output: "ok",
	}); err != nil {
		t.Fatal(err)
	}
}

// historyStat records one turn_stats row.
func historyStat(t *testing.T, st *Store, sessionID string) {
	t.Helper()
	if _, err := st.pool.Exec(context.Background(), `
		INSERT INTO turn_stats (session_id, intent, model, endpoint, prompt_tokens, completion_tokens, model_ms)
		VALUES ($1::uuid, 'answer', 'test', 'http://127.0.0.1:9/v1', 3, 2, 7)`, sessionID); err != nil {
		t.Fatal(err)
	}
}

// countRows counts one session-scoped child table.
func countRows(t *testing.T, st *Store, table, sessionID string) int64 {
	t.Helper()
	var n int64
	if err := st.pool.QueryRow(context.Background(),
		"SELECT count(*) FROM "+table+" WHERE session_id = $1::uuid", sessionID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeleteSessionHistoryRemovesOnlyThatSession(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	pidA, err := st.UpsertProject(ctx, "/work/a", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pidB, err := st.UpsertProject(ctx, "/work/b", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	target := historySession(t, st, "p1", "answer", &pidA, "/work/a", "delete me")
	other := historySession(t, st, "p1", "act", &pidB, "/work/b", "keep me")
	foreign := historySession(t, st, "p2", "answer", &pidA, "/work/a", "other profile")

	historyMessage(t, st, target, 1, "user", "hello")
	historyMessage(t, st, target, 2, "assistant", "hi")
	historyAction(t, st, target, 3)
	if err := st.RecordFileChange(ctx, FileChangeIn{
		SessionID: target, Seq: 4, Path: "a.txt", ExistedBefore: false, AfterHash: "abc", Diff: "+hi",
	}); err != nil {
		t.Fatal(err)
	}
	historyStat(t, st, target)
	historyMessage(t, st, other, 1, "user", "other session")

	if _, err := st.AddUserFact(ctx, "p1", "uses tabs", "explicit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectFact(ctx, pidA, "project fact a", &target); err != nil {
		t.Fatal(err)
	}

	counts, err := st.DeleteSessionHistory(ctx, "p1", target)
	if err != nil {
		t.Fatal(err)
	}
	want := HistoryCounts{Sessions: 1, Messages: 2, Actions: 1, FileChanges: 1, TurnStats: 1}
	if counts != want {
		t.Fatalf("counts %+v, want %+v", counts, want)
	}
	if _, err := st.SessionByID(ctx, target); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("deleted session still resolvable: %v", err)
	}
	for _, table := range []string{"messages", "actions", "file_changes", "turn_stats"} {
		if n := countRows(t, st, table, target); n != 0 {
			t.Fatalf("%s rows after delete: %d", table, n)
		}
	}

	// The other sessions, profiles and rows are untouched.
	if _, err := st.SessionByID(ctx, other); err != nil {
		t.Fatalf("other session: %v", err)
	}
	if msgs, err := st.LoadMessages(ctx, other); err != nil || len(msgs) != 1 {
		t.Fatalf("other session messages %d %v", len(msgs), err)
	}
	if _, err := st.SessionByID(ctx, foreign); err != nil {
		t.Fatalf("foreign profile session: %v", err)
	}

	// Facts survive a single delete; the FK only nulls the source session.
	user, project, err := st.ListFacts(ctx, "p1", &pidA)
	if err != nil {
		t.Fatal(err)
	}
	if len(user) != 1 || user[0].Fact != "uses tabs" {
		t.Fatalf("user facts %+v", user)
	}
	if len(project) != 1 || project[0].Fact != "project fact a" {
		t.Fatalf("project facts %+v", project)
	}
	var source *string
	if err := st.pool.QueryRow(ctx, `SELECT source_session::text FROM project_facts WHERE project_id = $1`, pidA).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if source != nil {
		t.Fatalf("project fact source_session %q, want NULL", *source)
	}

	for _, id := range []string{target + "nope", "not-a-uuid", foreign} {
		if _, err := st.DeleteSessionHistory(ctx, "p1", id); !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("delete %q: %v, want ErrSessionNotFound", id, err)
		}
	}
	if _, err := st.SessionByID(ctx, foreign); err != nil {
		t.Fatalf("foreign session deleted through the wrong profile: %v", err)
	}
}

func TestClearSessionHistoryScopeAndFacts(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	pidA, err := st.UpsertProject(ctx, "/work/project-a", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pidB, err := st.UpsertProject(ctx, "/work/project-b", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pidC, err := st.UpsertProject(ctx, "/work/project-c", nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	s1 := historySession(t, st, "p1", "answer", &pidA, "/work/project-a", "a one")
	s2 := historySession(t, st, "p1", "act", &pidA, "/work/project-a/sub", "a two")
	s3 := historySession(t, st, "p1", "build", &pidB, "/work/project-b", "b one")
	s4 := historySession(t, st, "p2", "answer", &pidA, "/work/project-a", "other profile")
	for i, id := range []string{s1, s2, s3, s4} {
		historyMessage(t, st, id, 1, "user", "hello")
		if i < 2 {
			historyStat(t, st, id)
		}
	}
	for _, profile := range []string{"p1", "p2"} {
		if _, err := st.AddUserFact(ctx, profile, "fact of "+profile, "explicit"); err != nil {
			t.Fatal(err)
		}
	}
	for _, pid := range []int64{pidA, pidB, pidC} {
		if _, err := st.AddProjectFact(ctx, pid, "fact of project", nil); err != nil {
			t.Fatal(err)
		}
	}

	// Project scope keeps facts by default and never touches other profiles or
	// projects.
	counts, err := st.ClearSessionHistory(ctx, "p1", &pidA, "/work/project-a", false, false)
	if err != nil {
		t.Fatal(err)
	}
	want := HistoryCounts{Sessions: 2, Messages: 2, TurnStats: 2}
	if counts != want {
		t.Fatalf("project clear counts %+v, want %+v", counts, want)
	}
	for _, id := range []string{s1, s2} {
		if _, err := st.SessionByID(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("project session %s survived: %v", id, err)
		}
	}
	for _, id := range []string{s3, s4} {
		if _, err := st.SessionByID(ctx, id); err != nil {
			t.Fatalf("kept session %s: %v", id, err)
		}
	}
	user, project, err := st.ListFacts(ctx, "p1", &pidA)
	if err != nil {
		t.Fatal(err)
	}
	if len(user) != 1 || len(project) != 1 {
		t.Fatalf("facts after clear without include_facts: user %+v project %+v", user, project)
	}

	// All scope with facts removes the profile's sessions, its user facts and
	// the facts of every project that still owned one of its sessions (project
	// B here); project A was already cleared above and project C was never used
	// by p1, so their facts stay.
	counts, err = st.ClearSessionHistory(ctx, "p1", nil, "", true, true)
	if err != nil {
		t.Fatal(err)
	}
	want = HistoryCounts{Sessions: 1, Messages: 1, UserFacts: 1, ProjectFacts: 1}
	if counts != want {
		t.Fatalf("all clear counts %+v, want %+v", counts, want)
	}
	if _, err := st.SessionByID(ctx, s3); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("p1 session survived all clear: %v", err)
	}
	if _, err := st.SessionByID(ctx, s4); err != nil {
		t.Fatalf("p2 session was cleared: %v", err)
	}
	user, project, err = st.ListFacts(ctx, "p1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(user) != 0 || len(project) != 0 {
		t.Fatalf("p1 facts after include_facts clear: user %+v project %+v", user, project)
	}
	user, _, err = st.ListFacts(ctx, "p2", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(user) != 1 {
		t.Fatalf("p2 user facts %+v", user)
	}
	if _, project, err = st.ListFacts(ctx, "p2", &pidB); err != nil || len(project) != 0 {
		t.Fatalf("project B facts %+v %v", project, err)
	}
	if _, project, err = st.ListFacts(ctx, "p2", &pidA); err != nil || len(project) != 1 {
		t.Fatalf("project A facts %+v %v", project, err)
	}
	if _, project, err = st.ListFacts(ctx, "p2", &pidC); err != nil || len(project) != 1 {
		t.Fatalf("project C facts %+v %v", project, err)
	}
}

func TestClearSessionHistoryOutsideProjectUsesCwd(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	here := historySession(t, st, "p1", "answer", nil, "/tmp/here", "here")
	elsewhere := historySession(t, st, "p1", "answer", nil, "/tmp/elsewhere", "elsewhere")

	counts, err := st.ClearSessionHistory(ctx, "p1", nil, "/tmp/here", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Sessions != 1 {
		t.Fatalf("cwd clear counts %+v", counts)
	}
	if _, err := st.SessionByID(ctx, here); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("cwd session survived: %v", err)
	}
	if _, err := st.SessionByID(ctx, elsewhere); err != nil {
		t.Fatalf("other cwd session was cleared: %v", err)
	}
}

func TestRenameSessionTitleOnlyChangesTitle(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	pid, err := st.UpsertProject(ctx, "/work/rename", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := historySession(t, st, "p1", "answer", &pid, "/work/rename", "before")
	before, err := st.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	stored, err := st.RenameSessionTitle(ctx, "p1", id, "after — ünïcode")
	if err != nil {
		t.Fatal(err)
	}
	if stored != "after — ünïcode" {
		t.Fatalf("stored title %q", stored)
	}
	after, err := st.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Title != stored {
		t.Fatalf("title %q", after.Title)
	}
	if after.Mode != before.Mode || after.Status != before.Status || after.Model != before.Model ||
		after.CWD != before.CWD || !after.LastActivity.Equal(before.LastActivity) {
		t.Fatalf("rename changed another column: before %+v after %+v", before, after)
	}

	if _, err := st.RenameSessionTitle(ctx, "p1", "not-a-uuid", "x"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("malformed id: %v", err)
	}
	if _, err := st.RenameSessionTitle(ctx, "p2", id, "x"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("other profile rename: %v", err)
	}
	if now, err := st.SessionByID(ctx, id); err != nil || now.Title != stored {
		t.Fatalf("title changed through wrong profile: %q %v", now.Title, err)
	}
}

func TestProjectIDByRootIsReadOnly(t *testing.T) {
	st := openHistoryStore(t)
	ctx := context.Background()
	pid, err := st.UpsertProject(ctx, "/work/root", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.ProjectIDByRoot(ctx, "/work/root")
	if err != nil || !ok || got != pid {
		t.Fatalf("lookup %d %v %v", got, ok, err)
	}
	if _, ok, err := st.ProjectIDByRoot(ctx, "/work/absent"); err != nil || ok {
		t.Fatalf("absent root ok=%v err=%v", ok, err)
	}
	var n int64
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM projects WHERE root = '/work/absent'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("read helper created a project row: %d", n)
	}
}
