package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/store"
)

// historyMethods is the phase-1 history surface both concrete backends
// implement. Phase 2 adds these three methods to Service; the tests use this
// local interface so they compile before the interface grows.
type historyMethods interface {
	DeleteSession(ctx context.Context, profile, id string) (HistoryCounts, error)
	ClearSessions(ctx context.Context, profile, cwd string, all, includeFacts bool) (HistoryCounts, error)
	RenameSession(ctx context.Context, profile, id, title string) (string, error)
}

type historyBackend struct {
	name string
	svc  Service
	hm   historyMethods
}

// historyBackends returns one in-memory and one Postgres backend; the Postgres
// one skips the whole subtest cleanly when no test database is configured.
func historyBackends(t *testing.T) []historyBackend {
	t.Helper()
	backends := []historyBackend{{name: "memory", svc: NewMemory(MemoryOptions{})}}
	if pg := openHistoryPostgres(t); pg != nil {
		backends = append(backends, historyBackend{name: "postgres", svc: pg})
	}
	for i := range backends {
		hm, ok := backends[i].svc.(historyMethods)
		if !ok {
			t.Fatalf("%s backend does not implement the history methods", backends[i].name)
		}
		backends[i].hm = hm
	}
	return backends
}

// openHistoryPostgres opens a throwaway schema, or returns nil when the test
// database is not configured.
func openHistoryPostgres(t *testing.T) *Postgres {
	t.Helper()
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		return nil
	}
	var tok [6]byte
	if _, err := rand.Read(tok[:]); err != nil {
		t.Fatal(err)
	}
	schema := "ksh_" + hex.EncodeToString(tok[:])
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
	st, err := store.OpenWith(ctx, raw, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return NewPostgres(st)
}

// histSession creates one session for the tests.
func histSession(t *testing.T, svc Service, profile string, pid *int64, cwd, title string) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{
		Profile: profile, ProjectID: pid, CWD: cwd, Mode: "answer", Model: "test", Title: title,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// histMessage appends one user message.
func histMessage(t *testing.T, svc Service, id, content string) {
	t.Helper()
	ctx := context.Background()
	seq, err := svc.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: content}); err != nil {
		t.Fatal(err)
	}
}

// histFileChange records one file change row.
func histFileChange(t *testing.T, svc Service, id string) {
	t.Helper()
	if err := svc.RecordFileChange(context.Background(), store.FileChangeIn{
		SessionID: id, Seq: 99, Path: "a.txt", ExistedBefore: false, AfterHash: "hash", Diff: "+hi",
	}); err != nil {
		t.Fatal(err)
	}
}

// mustHistory returns the backend's history surface.
func mustHistory(t *testing.T, b historyBackend) historyMethods {
	t.Helper()
	if b.hm == nil {
		t.Fatalf("%s backend has no history surface", b.name)
	}
	return b.hm
}

func TestCleanSessionTitle(t *testing.T) {
	for _, tc := range []struct {
		name    string
		raw     string
		want    string
		wantErr error
	}{
		{name: "plain", raw: "hello", want: "hello"},
		{name: "trim", raw: "  hello world  ", want: "hello world"},
		{name: "controls stripped", raw: "a\x00b\tc\nd\x7f e", want: "abcd e"},
		{name: "unicode kept", raw: "  résumé — ünïcode  ", want: "résumé — ünïcode"},
		{name: "at limit", raw: strings.Repeat("é", MaxSessionTitleRunes), want: strings.Repeat("é", MaxSessionTitleRunes)},
		{name: "over limit", raw: strings.Repeat("é", MaxSessionTitleRunes+1), wantErr: ErrTitleTooLong},
		{name: "empty", raw: "", wantErr: ErrEmptyTitle},
		{name: "only spaces", raw: " \t\n ", wantErr: ErrEmptyTitle},
		{name: "only controls", raw: "\x00\x01\x1b", wantErr: ErrEmptyTitle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CleanSessionTitle(tc.raw)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("title %q err %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestHistoryDeleteOnlyThatSession(t *testing.T) {
	for _, b := range historyBackends(t) {
		t.Run(b.name, func(t *testing.T) {
			ctx := context.Background()
			hm := mustHistory(t, b)
			pid, err := b.svc.UpsertProject(ctx, "/work/history-delete", nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			target := histSession(t, b.svc, "p1", &pid, "/work/history-delete", "delete me")
			other := histSession(t, b.svc, "p1", &pid, "/work/history-delete", "keep me")
			foreign := histSession(t, b.svc, "p2", &pid, "/work/history-delete", "other profile")
			histMessage(t, b.svc, target, "hello")
			histMessage(t, b.svc, target, "again")
			histMessage(t, b.svc, other, "other session")
			histFileChange(t, b.svc, target)
			if _, err := b.svc.AddUserFact(ctx, "p1", "uses tabs", "explicit"); err != nil {
				t.Fatal(err)
			}
			if _, err := b.svc.AddProjectFact(ctx, pid, "project fact", &target); err != nil {
				t.Fatal(err)
			}

			counts, err := hm.DeleteSession(ctx, "p1", target)
			if err != nil {
				t.Fatal(err)
			}
			want := HistoryCounts{Sessions: 1, Messages: 2, FileChanges: 1}
			if counts != want {
				t.Fatalf("counts %+v, want %+v", counts, want)
			}
			if _, err := b.svc.SessionByID(ctx, target); err == nil {
				t.Fatal("deleted session still resolves")
			}
			if msgs, err := b.svc.LoadMessages(ctx, target); err == nil && len(msgs) != 0 {
				t.Fatalf("deleted session messages %d", len(msgs))
			}
			if _, err := b.svc.SessionByID(ctx, other); err != nil {
				t.Fatalf("other session: %v", err)
			}
			if msgs, err := b.svc.LoadMessages(ctx, other); err != nil || len(msgs) != 1 {
				t.Fatalf("other messages %d %v", len(msgs), err)
			}
			if _, err := b.svc.SessionByID(ctx, foreign); err != nil {
				t.Fatalf("foreign session: %v", err)
			}
			user, project, err := b.svc.ListFacts(ctx, "p1", &pid)
			if err != nil || len(user) != 1 || len(project) != 1 {
				t.Fatalf("facts after delete: user %+v project %+v err %v", user, project, err)
			}
			for _, id := range []string{"not-a-uuid", target + "x", foreign} {
				if _, err := hm.DeleteSession(ctx, "p1", id); !errors.Is(err, ErrSessionNotFound) {
					t.Fatalf("delete %q: %v, want ErrSessionNotFound", id, err)
				}
			}
		})
	}
}

func TestHistoryClearProjectScope(t *testing.T) {
	for _, b := range historyBackends(t) {
		t.Run(b.name, func(t *testing.T) {
			ctx := context.Background()
			hm := mustHistory(t, b)
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			sub := filepath.Join(root, "sub")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			other := t.TempDir()
			pid, err := b.svc.UpsertProject(ctx, root, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			one := histSession(t, b.svc, "p1", &pid, root, "project one")
			two := histSession(t, b.svc, "p1", &pid, sub, "project two")
			outside := histSession(t, b.svc, "p1", nil, other, "outside project")
			foreign := histSession(t, b.svc, "p2", &pid, root, "other profile")
			for _, id := range []string{one, two, outside, foreign} {
				histMessage(t, b.svc, id, "hello")
			}
			if _, err := b.svc.AddUserFact(ctx, "p1", "fact one", "explicit"); err != nil {
				t.Fatal(err)
			}
			if _, err := b.svc.AddProjectFact(ctx, pid, "project fact", nil); err != nil {
				t.Fatal(err)
			}

			counts, err := hm.ClearSessions(ctx, "p1", sub, false, false)
			if err != nil {
				t.Fatal(err)
			}
			if counts.Sessions != 2 || counts.Messages != 2 || counts.UserFacts != 0 || counts.ProjectFacts != 0 {
				t.Fatalf("project clear counts %+v", counts)
			}
			for _, id := range []string{one, two} {
				if _, err := b.svc.SessionByID(ctx, id); err == nil {
					t.Fatalf("project session %s survived", id)
				}
			}
			for _, id := range []string{outside, foreign} {
				if _, err := b.svc.SessionByID(ctx, id); err != nil {
					t.Fatalf("kept session %s: %v", id, err)
				}
			}
			user, project, err := b.svc.ListFacts(ctx, "p1", &pid)
			if err != nil || len(user) != 1 || len(project) != 1 {
				t.Fatalf("facts after clear without include_facts: user %+v project %+v err %v", user, project, err)
			}
		})
	}
}

func TestHistoryClearProjectScopeWithFacts(t *testing.T) {
	for _, b := range historyBackends(t) {
		t.Run(b.name, func(t *testing.T) {
			ctx := context.Background()
			hm := mustHistory(t, b)
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			pid, err := b.svc.UpsertProject(ctx, root, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			sid := histSession(t, b.svc, "p1", &pid, root, "project session")
			other := t.TempDir()
			kept := histSession(t, b.svc, "p1", nil, other, "outside")
			if _, err := b.svc.AddUserFact(ctx, "p1", "user fact", "explicit"); err != nil {
				t.Fatal(err)
			}
			if _, err := b.svc.AddProjectFact(ctx, pid, "project fact", &sid); err != nil {
				t.Fatal(err)
			}

			counts, err := hm.ClearSessions(ctx, "p1", root, false, true)
			if err != nil {
				t.Fatal(err)
			}
			if counts.Sessions != 1 || counts.ProjectFacts != 1 || counts.UserFacts != 0 {
				t.Fatalf("counts %+v", counts)
			}
			if _, err := b.svc.SessionByID(ctx, sid); err == nil {
				t.Fatal("project session survived")
			}
			if _, err := b.svc.SessionByID(ctx, kept); err != nil {
				t.Fatalf("outside session: %v", err)
			}
			user, project, err := b.svc.ListFacts(ctx, "p1", &pid)
			if err != nil || len(user) != 1 || len(project) != 0 {
				t.Fatalf("facts after project clear with facts: user %+v project %+v err %v", user, project, err)
			}
		})
	}
}

func TestHistoryClearAllScopeWithFacts(t *testing.T) {
	for _, b := range historyBackends(t) {
		t.Run(b.name, func(t *testing.T) {
			ctx := context.Background()
			hm := mustHistory(t, b)
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			pid, err := b.svc.UpsertProject(ctx, root, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			unused, err := b.svc.UpsertProject(ctx, filepath.Join(t.TempDir(), "unused"), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			one := histSession(t, b.svc, "p1", &pid, root, "p1 project")
			two := histSession(t, b.svc, "p1", nil, t.TempDir(), "p1 outside")
			foreign := histSession(t, b.svc, "p2", &pid, root, "p2 project")
			if _, err := b.svc.AddUserFact(ctx, "p1", "p1 fact", "explicit"); err != nil {
				t.Fatal(err)
			}
			if _, err := b.svc.AddUserFact(ctx, "p2", "p2 fact", "explicit"); err != nil {
				t.Fatal(err)
			}
			if _, err := b.svc.AddProjectFact(ctx, pid, "owned fact", &one); err != nil {
				t.Fatal(err)
			}
			if _, err := b.svc.AddProjectFact(ctx, unused, "unused fact", nil); err != nil {
				t.Fatal(err)
			}

			counts, err := hm.ClearSessions(ctx, "p1", t.TempDir(), true, true)
			if err != nil {
				t.Fatal(err)
			}
			// The in-memory backend has no profile column on user facts, so
			// clearing "all" with facts removes every in-memory user fact there.
			wantUserFacts := int64(1)
			if b.name == "memory" {
				wantUserFacts = 2
			}
			if counts.Sessions != 2 || counts.UserFacts != wantUserFacts || counts.ProjectFacts != 1 {
				t.Fatalf("all clear counts %+v (want user_facts %d)", counts, wantUserFacts)
			}
			for _, id := range []string{one, two} {
				if _, err := b.svc.SessionByID(ctx, id); err == nil {
					t.Fatalf("p1 session %s survived", id)
				}
			}
			if _, err := b.svc.SessionByID(ctx, foreign); err != nil {
				t.Fatalf("p2 session was cleared: %v", err)
			}
			user, project, err := b.svc.ListFacts(ctx, "p1", &pid)
			if err != nil || len(user) != 0 || len(project) != 0 {
				t.Fatalf("p1 facts after all clear: user %+v project %+v err %v", user, project, err)
			}
			if b.name == "postgres" {
				// The in-memory backend has no profile column on user facts, so
				// only the Postgres backend can prove another profile survives.
				user, _, err = b.svc.ListFacts(ctx, "p2", nil)
				if err != nil || len(user) != 1 {
					t.Fatalf("p2 user facts %+v err %v", user, err)
				}
			}
			if _, project, err = b.svc.ListFacts(ctx, "p2", &unused); err != nil || len(project) != 1 {
				t.Fatalf("unused project facts %+v err %v", project, err)
			}
		})
	}
}

func TestHistoryClearOutsideProjectUsesCwd(t *testing.T) {
	for _, b := range historyBackends(t) {
		t.Run(b.name, func(t *testing.T) {
			ctx := context.Background()
			hm := mustHistory(t, b)
			here := t.TempDir()
			elsewhere := t.TempDir()
			one := histSession(t, b.svc, "p1", nil, here, "here")
			two := histSession(t, b.svc, "p1", nil, elsewhere, "elsewhere")
			counts, err := hm.ClearSessions(ctx, "p1", here, false, false)
			if err != nil {
				t.Fatal(err)
			}
			if counts.Sessions != 1 {
				t.Fatalf("counts %+v", counts)
			}
			if _, err := b.svc.SessionByID(ctx, one); err == nil {
				t.Fatal("cwd session survived")
			}
			if _, err := b.svc.SessionByID(ctx, two); err != nil {
				t.Fatalf("other cwd session: %v", err)
			}
		})
	}
}

func TestHistoryRenameOnlyChangesTitle(t *testing.T) {
	for _, b := range historyBackends(t) {
		t.Run(b.name, func(t *testing.T) {
			ctx := context.Background()
			hm := mustHistory(t, b)
			id := histSession(t, b.svc, "p1", nil, "/work/rename", "before")
			before, err := b.svc.SessionByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			title, err := CleanSessionTitle("  after — ünïcode  ")
			if err != nil {
				t.Fatal(err)
			}
			stored, err := hm.RenameSession(ctx, "p1", id, title)
			if err != nil {
				t.Fatal(err)
			}
			if stored != title {
				t.Fatalf("stored %q, want %q", stored, title)
			}
			after, err := b.svc.SessionByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if after.Title != title {
				t.Fatalf("title %q", after.Title)
			}
			if after.Mode != before.Mode || after.Status != before.Status || after.Model != before.Model ||
				after.CWD != before.CWD || !after.LastActivity.Equal(before.LastActivity) {
				t.Fatalf("rename changed another field: before %+v after %+v", before, after)
			}
			if _, err := hm.RenameSession(ctx, "p1", "not-a-uuid", "x"); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("malformed id: %v", err)
			}
			if _, err := hm.RenameSession(ctx, "p2", id, "x"); !errors.Is(err, ErrSessionNotFound) {
				t.Fatalf("other profile rename: %v", err)
			}
		})
	}
}

func TestAutoTitleEndsAfterAWord(t *testing.T) {
	word := strings.Repeat("a", 100)
	for _, tc := range []struct{ message, want string }{
		{"Fix the slug", "Fix the slug"},
		{strings.Repeat("a", 80), strings.Repeat("a", 80)},
		{"Quick one please, and give this session a rather long title about hyphens everywhere", "Quick one please, and give this session a rather long title about hyphens…"},
		{strings.Repeat("abcd ", 20), strings.TrimSpace(strings.Repeat("abcd ", 16)) + "…"},
		{word, word[:80]}, // no word to end after
		{"> The slug is wrong.\n> \n> Fix it.\n\nWhy is it wrong?", "Why is it wrong?"},
		{"> only a quote", "> only a quote"},
	} {
		if got := AutoTitle(tc.message); got != tc.want {
			t.Errorf("AutoTitle(%q) = %q, want %q", tc.message, got, tc.want)
		}
	}
}
