package session

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/store"
)

type serviceFactory struct {
	name string
	open func(t *testing.T) Service
}

func serviceFactories(t *testing.T) []serviceFactory {
	t.Helper()
	return []serviceFactory{
		{"memory", func(*testing.T) Service { return NewMemory(MemoryOptions{}) }},
		{"postgres", openPostgresService},
	}
}

func openPostgresService(t *testing.T) Service {
	t.Helper()
	url := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	schema := "ksvc_" + hex.EncodeToString(raw[:])
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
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
	st, err := store.OpenWith(ctx, url, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return NewPostgres(st)
}

// runContract is shared by both backends: same methods, same observable shape.
func runContract(t *testing.T, svc Service) {
	t.Helper()
	ctx := context.Background()

	pid, err := svc.UpsertProject(ctx, "/work/app", []string{"go"}, []string{"go test"})
	if err != nil {
		t.Fatal(err)
	}
	if pid <= 0 {
		t.Fatalf("project id %d", pid)
	}
	if again, err := svc.UpsertProject(ctx, "/work/app", []string{"go"}, []string{"go run"}); err != nil || again != pid {
		t.Fatalf("project upsert %d %v", again, err)
	}

	id, err := svc.CreateSession(ctx, store.NewSession{
		Profile: "p", ProjectID: &pid, CWD: "/work/app", Mode: "answer", Model: "m", Title: "hello",
	})
	if err != nil || id == "" {
		t.Fatalf("create session %q %v", id, err)
	}
	seq, err := svc.NextSeq(ctx, id)
	if err != nil || seq != 1 {
		t.Fatalf("next seq %d %v", seq, err)
	}
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "hi", CWD: "/work/app"}); err != nil {
		t.Fatal(err)
	}
	seq, _ = svc.NextSeq(ctx, id)
	if err := svc.AppendMessage(ctx, id, seq, store.Message{Role: "assistant", Content: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.TouchSession(ctx, id); err != nil {
		t.Fatal(err)
	}

	msgs, err := svc.LoadMessages(ctx, id)
	if err != nil || len(msgs) != 2 || msgs[0].Role != "user" || msgs[1].Content != "hello" {
		t.Fatalf("messages %+v %v", msgs, err)
	}
	// Bounded page reads: the newest page, oldest→newest inside it, and the
	// beforeSeq cursor selecting the older messages.
	page, more, err := svc.LoadMessagesPage(ctx, id, 1, 0)
	if err != nil || !more || len(page) != 1 || page[0].Seq != 2 {
		t.Fatalf("newest message page %+v more=%v err=%v", page, more, err)
	}
	page, more, err = svc.LoadMessagesPage(ctx, id, 1, 2)
	if err != nil || more || len(page) != 1 || page[0].Seq != 1 {
		t.Fatalf("older message page %+v more=%v err=%v", page, more, err)
	}
	if _, _, err := svc.LoadMessagesPage(ctx, id, 0, 0); err == nil {
		t.Fatal("zero message page limit accepted")
	}
	if _, _, err := svc.ListActionsPage(ctx, id, 10); err != nil {
		t.Fatalf("list actions page: %v", err)
	}
	asked, err := Questions(ctx, svc, id)
	if err != nil || len(asked) != 0 {
		t.Fatalf("questions of a session without any: %+v %v", asked, err)
	}
	when := time.Now().Add(-time.Hour).Truncate(time.Millisecond)
	if err := svc.RecordAction(ctx, store.ActionIn{SessionID: id, Seq: 1, Tool: store.QuestionTool, Kind: "readonly", Decision: "approved", Duration: 439 * time.Second, StartedAt: when}); err != nil {
		t.Fatal(err)
	}
	if asked, err = Questions(ctx, svc, id); err != nil || len(asked) != 1 || asked[0].DurationMS != 439_000 || !asked[0].StartedAt.Equal(when) {
		t.Fatalf("questions %+v %v", asked, err)
	}
	if _, _, err := svc.ListFileChangesPage(ctx, id, 10); err != nil {
		t.Fatalf("list changes page: %v", err)
	}
	sess, err := svc.SessionByID(ctx, id)
	if err != nil || sess.ID != id || sess.Title != "hello" || sess.Status != "active" {
		t.Fatalf("session %+v %v", sess, err)
	}

	if err := svc.RecordAction(ctx, store.ActionIn{SessionID: id, Seq: 1, Tool: "write_file", Decision: "code_running_refused"}); err != nil {
		t.Fatalf("record code_running_refused: %v", err)
	}
	for _, decision := range []string{"code_running_approved", "code_running_rejected"} {
		if err := svc.RecordAction(ctx, store.ActionIn{SessionID: id, Seq: 2, Tool: "write_file", Decision: decision}); err != nil {
			t.Fatalf("record %s: %v", decision, err)
		}
	}
	if err := svc.RecordFileChange(ctx, store.FileChangeIn{SessionID: id, Seq: 1, Path: "a.txt", Diff: "+x"}); err != nil {
		t.Fatal(err)
	}
	changes, err := svc.ListFileChanges(ctx, id)
	if err != nil || len(changes) != 1 || changes[0].Path != "a.txt" {
		t.Fatalf("changes %+v %v", changes, err)
	}

	if err := svc.PutWebCache(ctx, "https://example.test", "t", "body", time.Hour); err != nil {
		t.Fatal(err)
	}
	title, text, ok, err := svc.GetWebCache(ctx, "https://example.test")
	if err != nil || !ok || title != "t" || text != "body" {
		t.Fatalf("cache %q %q %v %v", title, text, ok, err)
	}

	uid, err := svc.AddUserFact(ctx, "p", "likes go", "explicit")
	if err != nil || uid <= 0 {
		t.Fatalf("user fact %d %v", uid, err)
	}
	pidFact, err := svc.AddProjectFact(ctx, pid, "uses go", nil)
	if err != nil || pidFact <= 0 {
		t.Fatalf("project fact %d %v", pidFact, err)
	}
	user, proj, err := svc.ListFacts(ctx, "p", &pid)
	if err != nil || len(user) != 1 || len(proj) != 1 || user[0].Fact != "likes go" || proj[0].Fact != "uses go" {
		t.Fatalf("facts %+v %+v %v", user, proj, err)
	}
	if err := svc.DeleteFact(ctx, "user", uid); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.ListFacts(ctx, "p", &pid); err != nil {
		t.Fatal(err)
	}
	if user, _, _ := svc.ListFacts(ctx, "p", &pid); len(user) != 0 {
		t.Fatalf("deleted user fact still listed: %+v", user)
	}

	recent, err := svc.RecentSessions(ctx, "p", &pid, "/work/app", 30*time.Minute, 3)
	if err != nil || len(recent) != 1 || recent[0].ID != id {
		t.Fatalf("recent %+v %v", recent, err)
	}
	numbered, err := svc.NumberedSessions(ctx, "p", &pid, "/work/app", 5, true)
	if err != nil || len(numbered) != 1 || numbered[0].ID != id {
		t.Fatalf("numbered %+v %v", numbered, err)
	}

	if err := svc.SetCompact(ctx, id, 1, "summary"); err != nil {
		t.Fatal(err)
	}
	sess, err = svc.SessionByID(ctx, id)
	if err != nil || sess.CompactSummary != "summary" {
		t.Fatalf("compact %+v %v", sess, err)
	}
	if _, err := svc.ListActions(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecentShellOutputs(ctx, "p", 2); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.WelcomeMemory(ctx, "p", &pid); err != nil {
		t.Fatal(err)
	}
	if rows, _, _, err := svc.WelcomeRecent(ctx, "p", &pid, "/work/app", 4); err != nil || len(rows) != 1 {
		t.Fatalf("welcome recent %+v %v", rows, err)
	}
	if _, err := svc.ModelRate(ctx, "m", 3); err != nil {
		t.Fatal(err)
	}
	// Ownership: the process working on a session is recorded on the row, and
	// the cleanup closes a dead same-host owner but never a live owner or a
	// foreign host (two processes may share one database).
	me := store.CurrentOwner()
	liveID, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/owned", Mode: "answer", Model: "m", Title: "live owner"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSessionOwner(ctx, liveID, me); err != nil {
		t.Fatalf("set owner: %v", err)
	}
	owned, err := svc.SessionByID(ctx, liveID)
	if err != nil || owned.OwnerHost != me.Host || owned.OwnerPID != me.PID || owned.OwnerStart != me.Start {
		t.Fatalf("stored owner %+v %v", owned, err)
	}
	deadID, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/owned", Mode: "answer", Model: "m", Title: "dead owner"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSessionOwner(ctx, deadID, store.Owner{Host: me.Host, PID: deadPID}); err != nil {
		t.Fatal(err)
	}
	foreignID, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/owned", Mode: "answer", Model: "m", Title: "foreign owner"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSessionOwner(ctx, foreignID, store.Owner{Host: "another-host.invalid", PID: deadPID}); err != nil {
		t.Fatal(err)
	}
	closed, err := svc.CloseDeadOwnedSessions(ctx, me, 24*time.Hour)
	if err != nil {
		t.Fatalf("close dead owned: %v", err)
	}
	if closed != 1 {
		t.Fatalf("cleanup closed %d, want only the dead same-host owner", closed)
	}
	for id, want := range map[string]string{liveID: "active", deadID: "aborted", foreignID: "active"} {
		row, err := svc.SessionByID(ctx, id)
		if err != nil || row.Status != want {
			t.Fatalf("session %s status %q want %q err=%v", id, row.Status, want, err)
		}
	}

	latest, err := store.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	if version, err := svc.SchemaVersion(ctx); err != nil || version != latest {
		t.Fatalf("schema %d %v, want latest %d", version, err, latest)
	}
	if _, err := svc.UsageReport(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := svc.PruneIfDue(ctx, 30); err != nil {
		t.Fatal(err)
	}
	if err := svc.EndSession(ctx, id, "finished"); err != nil {
		t.Fatal(err)
	}
	sess, err = svc.SessionByID(ctx, id)
	if err != nil || sess.Status != "finished" {
		t.Fatalf("end %+v %v", sess, err)
	}
	if n, err := svc.CloseSessions(ctx, "p", &pid, "/work/app"); err != nil || n != 1 {
		t.Fatalf("close sessions %d %v", n, err)
	}
}

func TestServiceContract(t *testing.T) {
	for _, f := range serviceFactories(t) {
		f := f
		t.Run(f.name, func(t *testing.T) {
			svc := f.open(t)
			runContract(t, svc)
		})
	}
}

// TestMemoryCaps proves the in-memory backend evicts oldest instead of growing.
func TestMemoryCaps(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{MaxSessions: 2, MaxMessagesPerSession: 3, MaxFacts: 2})
	pid, err := m.UpsertProject(ctx, "/p", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	id1, _ := m.CreateSession(ctx, store.NewSession{Profile: "p", Title: "one"})
	id2, _ := m.CreateSession(ctx, store.NewSession{Profile: "p", Title: "two"})
	id3, err := m.CreateSession(ctx, store.NewSession{Profile: "p", Title: "three", ProjectID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SessionByID(ctx, id1); err == nil {
		t.Fatal("oldest session was not evicted")
	}
	if _, err := m.SessionByID(ctx, id2); err != nil {
		t.Fatalf("second session missing: %v", err)
	}
	for i := 0; i < 5; i++ {
		seq, _ := m.NextSeq(ctx, id3)
		if err := m.AppendMessage(ctx, id3, seq, store.Message{Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	msgs, _ := m.LoadMessages(ctx, id3)
	if len(msgs) != 3 {
		t.Fatalf("message cap %d", len(msgs))
	}
	for i := 0; i < 4; i++ {
		if _, err := m.AddUserFact(ctx, "p", "fact", "explicit"); err != nil {
			t.Fatal(err)
		}
	}
	user, _, _ := m.ListFacts(ctx, "p", &pid)
	if len(user) != 2 {
		t.Fatalf("fact cap %d", len(user))
	}
	m.Close()
	if _, err := m.CreateSession(ctx, store.NewSession{}); err == nil {
		t.Fatal("closed memory backend accepted a session")
	}
}

// TestMemoryConcurrentAppends is the race/contract check for parallel writers
// and readers.
func TestMemoryConcurrentAppends(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(MemoryOptions{MaxMessagesPerSession: 64})
	id, err := m.CreateSession(ctx, store.NewSession{Profile: "p", Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				seq, err := m.NextSeq(ctx, id)
				if err != nil {
					return
				}
				_ = m.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "m"})
				if i%10 == 0 {
					_, _ = m.LoadMessages(ctx, id)
					_ = m.TouchSession(ctx, id)
				}
			}
		}(w)
	}
	wg.Wait()
	msgs, err := m.LoadMessages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) > 64 {
		t.Fatalf("unbounded messages %d", len(msgs))
	}
}

// TestMemoryBackendIsNotUsedByEntryPoints keeps the in-memory backend a choice
// of `konsolai web` alone: no other entry point may silently select it.
func TestMemoryBackendIsNotUsedByEntryPoints(t *testing.T) {
	for _, dir := range []string{"../../cmd/konsolai", "../../internal/repl"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			body, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(body), "NewMemory(") {
				// The web command is the explicit frontend that selects the
				// in-memory backend when no database is configured.
				if dir == "../../cmd/konsolai" && e.Name() == "web_cmd.go" {
					continue
				}
				t.Fatalf("%s/%s selects the in-memory session backend", dir, e.Name())
			}
		}
	}
}
