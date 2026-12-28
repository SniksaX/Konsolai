package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openSchema(t *testing.T) *Store {
	t.Helper()
	u := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if u == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	schema := "kt_" + hex.EncodeToString(b[:])
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, u)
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

	cfg, err := pgxpool.ParseConfig(u)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.ConnectTimeout = queryTimeout
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET search_path TO "+ident+", public")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{pool: pool, allowUpgrade: true}
	t.Cleanup(s.Close)
	return s
}

func openTest(t *testing.T) *Store {
	t.Helper()
	s := openSchema(t)
	if err := s.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMigrateIdempotent(t *testing.T) {
	s := openTest(t)
	if err := s.migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSessionResumeWindow(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	pid, err := s.UpsertProject(ctx, "/tmp/p", []string{"go"}, []string{"go test"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", ProjectID: &pid, CWD: "/tmp/p", Mode: "do", Model: "m", Title: "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.FindResumableSession(ctx, "home", &pid, "/tmp/p", "do", 30*time.Minute)
	if err != nil || !ok || got.ID != id {
		t.Fatalf("active resume: ok=%v id=%s err=%v", ok, got.ID, err)
	}
	if err := s.EndSession(ctx, id, "finished"); err != nil {
		t.Fatal(err)
	}
	got, ok, err = s.FindResumableSession(ctx, "home", &pid, "/tmp/p", "do", 30*time.Minute)
	if err != nil || !ok || got.ID != id {
		t.Fatalf("finished resume: ok=%v id=%s err=%v", ok, got.ID, err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now() - interval '2 hours' WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
	_, ok, err = s.FindResumableSession(ctx, "home", &pid, "/tmp/p", "do", 30*time.Minute)
	if err != nil || ok {
		t.Fatalf("stale should miss: ok=%v err=%v", ok, err)
	}
}

func TestResumeFailedSession(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/fail", Mode: "build", Model: "m", Title: "mid-build",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, id, 1, Message{Role: "user", Content: "keep me"}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession(ctx, id, "failed"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.FindResumableSession(ctx, "home", nil, "/tmp/fail", "build", 30*time.Minute)
	if err != nil || !ok || got.ID != id {
		t.Fatalf("failed resume: ok=%v id=%s err=%v", ok, got.ID, err)
	}
	msgs, err := s.LoadMessages(ctx, id)
	if err != nil || len(msgs) != 1 || msgs[0].Content != "keep me" {
		t.Fatalf("msgs kept %+v err=%v", msgs, err)
	}
}

func TestResumeModeFamily(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	doID, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/p", Mode: "do", Model: "m", Title: "do-title",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession(ctx, doID, "finished"); err != nil {
		t.Fatal(err)
	}
	codeID, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/p", Mode: "code", Model: "m", Title: "code-title",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession(ctx, codeID, "finished"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.FindResumableSession(ctx, "home", nil, "/tmp/p", "answer", 30*time.Minute)
	if err != nil || !ok || got.ID != codeID {
		t.Fatalf("resume ignores mode: ok=%v id=%s want=%s err=%v", ok, got.ID, codeID, err)
	}
	_ = doID
}

func TestResumeAppendsNoNewRow(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/p", Mode: "do", Model: "m", Title: "first request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, id, 1, Message{Role: "user", Content: "first request", CWD: "/tmp/p/svc"}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession(ctx, id, "finished"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.FindResumableSession(ctx, "home", nil, "/tmp/p", "do", 30*time.Minute)
	if err != nil || !ok || got.ID != id || got.Title != "first request" {
		t.Fatalf("resume %+v ok=%v err=%v", got, ok, err)
	}
	if err := s.AppendMessage(ctx, got.ID, 2, Message{Role: "user", Content: "follow up"}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE cwd = $1`, "/tmp/p").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("sessions %d want 1", n)
	}
	msgs, err := s.LoadMessages(ctx, id)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("msgs %d err=%v", len(msgs), err)
	}
	if msgs[0].CWD != "/tmp/p/svc" {
		t.Fatalf("cwd %q", msgs[0].CWD)
	}
}

func TestSeqOrderingAndRedaction(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/x", Mode: "do", Model: "m", Title: "t",
	})
	if err != nil {
		t.Fatal(err)
	}
	secret := awsAccessKey()
	for i, role := range []string{"user", "assistant", "tool"} {
		seq, err := s.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if seq != i+1 {
			t.Fatalf("seq %d want %d", seq, i+1)
		}
		if err := s.AppendMessage(ctx, id, seq, Message{Role: role, Content: "msg " + secret}); err != nil {
			t.Fatal(err)
		}
	}
	msgs, err := s.LoadMessages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 || msgs[0].Role != "user" || msgs[2].Role != "tool" {
		t.Fatalf("order %+v", msgs)
	}
	for _, m := range msgs {
		if strings.Contains(m.Content, secret) {
			t.Fatalf("secret stored: %q", m.Content)
		}
		if !strings.Contains(m.Content, "[REDACTED:aws]") {
			t.Fatalf("want redaction: %q", m.Content)
		}
	}
	hex := abuseHex()
	seq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, id, seq, Message{Role: "assistant", Content: "key ABUSEIPDB_KEY=" + hex}); err != nil {
		t.Fatal(err)
	}
	msgs, err = s.LoadMessages(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	last := msgs[len(msgs)-1]
	if strings.Contains(last.Content, hex) || strings.Contains(last.Content, "9833069884e231b0") {
		t.Fatalf("abuse key stored: %q", last.Content)
	}
	seq, err = s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAction(ctx, ActionIn{
		SessionID: id, Seq: seq, Tool: "run_shell",
		Args: skArgs(),
		Kind: "mutating", Decision: "approved", Output: "token=supersecret1",
	}); err != nil {
		t.Fatal(err)
	}
	var args, output string
	if err := s.pool.QueryRow(ctx, `SELECT args::text, output FROM actions WHERE session_id = $1::uuid`, id).Scan(&args, &output); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(args, skPrefix()) || strings.Contains(output, "supersecret1") {
		t.Fatalf("action not redacted args=%s out=%s", args, output)
	}
}

func TestActionFullOutput(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "fullout", CWD: "/tmp/x", Mode: "do", Model: "m", Title: "t",
	})
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("x", 9000)
	seq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAction(ctx, ActionIn{
		SessionID: id, Seq: seq, Tool: "run_shell",
		Args: []byte(`{"cmd":"echo"}`), Kind: "read_only", Decision: "auto",
		Output: big,
	}); err != nil {
		t.Fatal(err)
	}
	var out, full string
	if err := s.pool.QueryRow(ctx, `SELECT output, full_output FROM actions WHERE session_id = $1::uuid`, id).Scan(&out, &full); err != nil {
		t.Fatal(err)
	}
	if len(out) != maxOutput {
		t.Fatalf("output len %d want %d", len(out), maxOutput)
	}
	if full != big {
		t.Fatalf("full_output len %d want %d", len(full), len(big))
	}
	got, err := s.RecentShellOutputs(ctx, "fullout", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != big {
		t.Fatalf("%d %d", len(got), len(got[0]))
	}
}

func TestSensitiveFileUndoBlocked(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/x", Mode: "code", Model: "m", Title: "t",
	})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordFileChange(ctx, FileChangeIn{
		SessionID: id, Seq: seq, Path: ".env", ExistedBefore: true,
		Before: []byte("SECRET=1"), AfterHash: "aaa", Diff: "-SECRET=1",
	}); err != nil {
		t.Fatal(err)
	}
	seq, err = s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	big := make([]byte, maxBefore+1)
	if err := s.RecordFileChange(ctx, FileChangeIn{
		SessionID: id, Seq: seq, Path: "big.bin", ExistedBefore: true,
		Before: big, AfterHash: "bbb", Diff: "big",
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.UndoCandidates(ctx, nil, "/tmp/x")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("got %d rows", len(rows))
	}
	byPath := map[string]FileChangeRow{}
	for _, r := range rows {
		byPath[r.Path] = r
	}
	if byPath[".env"].UndoBlocked != "sensitive file" || byPath[".env"].BeforeContent != nil {
		t.Fatalf(".env %+v", byPath[".env"])
	}
	if byPath["big.bin"].UndoBlocked != "too large" || byPath["big.bin"].BeforeContent != nil {
		t.Fatalf("big %+v", byPath["big.bin"])
	}
}

func TestPruneIfDue(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/old", Mode: "do", Model: "m", Title: "old",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now() - interval '200 days' WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneIfDue(ctx, 90); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE id = $1::uuid`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("old session not pruned")
	}
	id2, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/old", Mode: "do", Model: "m", Title: "also-old",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now() - interval '200 days' WHERE id = $1::uuid`, id2); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneIfDue(ctx, 90); err != nil {
		t.Fatal(err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE id = $1::uuid`, id2).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("second prune within 24h should skip")
	}
}

func TestWebCacheExpiry(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if err := s.PutWebCache(ctx, "https://ex", "T", "hello", time.Hour); err != nil {
		t.Fatal(err)
	}
	title, text, ok, err := s.GetWebCache(ctx, "https://ex")
	if err != nil || !ok || title != "T" || text != "hello" {
		t.Fatalf("hit title=%q text=%q ok=%v err=%v", title, text, ok, err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE web_cache SET expires_at = now() - interval '1 second' WHERE url = $1`, "https://ex"); err != nil {
		t.Fatal(err)
	}
	_, _, ok, err = s.GetWebCache(ctx, "https://ex")
	if err != nil || ok {
		t.Fatalf("expired should miss ok=%v err=%v", ok, err)
	}
}

func TestFacts(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	pid, err := s.UpsertProject(ctx, "/tmp/p", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	uid, err := s.AddUserFact(ctx, "home", "I use pnpm", "explicit")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddProjectFact(ctx, pid, "module demo", nil); err != nil {
		t.Fatal(err)
	}
	u, p, err := s.ListFacts(ctx, "home", &pid)
	if err != nil {
		t.Fatal(err)
	}
	if len(u) != 1 || u[0].ID != uid || len(p) != 1 {
		t.Fatalf("user=%+v project=%+v", u, p)
	}
	if err := s.DeleteFact(ctx, "user", uid); err != nil {
		t.Fatal(err)
	}
	u, _, err = s.ListFacts(ctx, "home", &pid)
	if err != nil || len(u) != 0 {
		t.Fatalf("after delete user=%+v err=%v", u, err)
	}
}

func TestRecentSessions(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	gitID, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/k", Mode: "answer", Model: "m", Title: "how do I list git branches?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, gitID, 1, Message{Role: "user", Content: "how do I list git branches?"}); err != nil {
		t.Fatal(err)
	}
	if err := s.EndSession(ctx, gitID, "finished"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE sessions SET last_activity_at = now() - interval '3 minutes' WHERE id = $1::uuid`, gitID); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 200)
	pdfID, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/k", Mode: "build", Model: "m", Title: "PDF build about konsolai",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, pdfID, 1, Message{Role: "user", Content: long}); err != nil {
		t.Fatal(err)
	}
	got, err := s.RecentSessions(ctx, "home", nil, "/tmp/k", 30*time.Minute, 3)
	if err != nil || len(got) != 2 {
		t.Fatalf("n=%d err=%v", len(got), err)
	}
	if got[0].ID != pdfID || got[0].Title != "PDF build about konsolai" {
		t.Fatalf("want pdf first %+v", got[0])
	}
	if len(got[0].LastUserMessage) != 120 {
		t.Fatalf("cut %d %q", len(got[0].LastUserMessage), got[0].LastUserMessage)
	}
	if got[1].ID != gitID || got[1].LastUserMessage != "how do I list git branches?" {
		t.Fatalf("want git second %+v", got[1])
	}
	if got[1].Age < 2*time.Minute {
		t.Fatalf("git age %s", got[1].Age)
	}
}

func TestOpenRequiresPostgres13(t *testing.T) {
	if os.Getenv("KONSOLAI_TEST_DATABASE_URL") == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	s := openTest(t)
	var ver int
	if err := s.pool.QueryRow(context.Background(), "SELECT current_setting('server_version_num')::int").Scan(&ver); err != nil {
		t.Fatal(err)
	}
	if ver < minServerVersion {
		t.Fatalf("unexpected version %d", ver)
	}
}

func TestClosedSessionsHiddenFromResume(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	pid, err := s.UpsertProject(ctx, "/tmp/closed", []string{"go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", ProjectID: &pid, CWD: "/tmp/closed", Mode: "act", Model: "m", Title: "keep",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.FindResumableSession(ctx, "home", &pid, "/tmp/closed", "act", 30*time.Minute)
	if err != nil || !ok || got.ID != id {
		t.Fatalf("before close ok=%v id=%s err=%v", ok, got.ID, err)
	}
	n, err := s.CloseSessions(ctx, "home", &pid, "/tmp/closed")
	if err != nil || n != 1 {
		t.Fatalf("close n=%d err=%v", n, err)
	}
	_, ok, err = s.FindResumableSession(ctx, "home", &pid, "/tmp/closed", "act", 30*time.Minute)
	if err != nil || ok {
		t.Fatalf("resume after close ok=%v err=%v", ok, err)
	}
	hist, err := s.HistorySessions(ctx, "home", &pid, "/tmp/closed", 10)
	if err != nil || len(hist) != 0 {
		t.Fatalf("history %d err=%v", len(hist), err)
	}
	recent, err := s.RecentSessions(ctx, "home", &pid, "/tmp/closed", 30*time.Minute, 3)
	if err != nil || len(recent) != 0 {
		t.Fatalf("recent %d err=%v", len(recent), err)
	}
	ver, err := s.SchemaVersion(ctx)
	if err != nil || ver < 4 {
		t.Fatalf("schema %d err=%v", ver, err)
	}
}

func TestSessionCompactFields(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/c", Mode: "answer", Model: "m", Title: "t",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AppendMessage(ctx, id, 1, Message{Role: "user", Content: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCompact(ctx, id, 1, "summary here"); err != nil {
		t.Fatal(err)
	}
	got, err := s.SessionByID(ctx, id)
	if err != nil || got.CompactSummary != "summary here" || got.CompactedUpto == nil || *got.CompactedUpto != 1 {
		t.Fatalf("%+v err=%v", got, err)
	}
}

func TestRedactsPersistedSecrets(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	secret := skKey()
	id, err := s.CreateSession(ctx, NewSession{
		Profile: "home", CWD: "/tmp/redact", Mode: "build", Model: "m",
		Title: "token " + secret,
	})
	if err != nil {
		t.Fatal(err)
	}
	var title string
	if err := s.pool.QueryRow(ctx, `SELECT title FROM sessions WHERE id = $1::uuid`, id).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(title, secret) {
		t.Fatalf("title kept the secret: %q", title)
	}

	seq, err := s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordAction(ctx, ActionIn{
		SessionID: id, Seq: seq, Tool: "run_shell", Kind: "mutating", Decision: "rejected",
		RejectReason: "no: " + secret, Meta: "meta " + secret, Output: "ok",
	}); err != nil {
		t.Fatal(err)
	}
	var reason, meta string
	if err := s.pool.QueryRow(ctx, `SELECT reject_reason, meta FROM actions WHERE session_id = $1::uuid AND seq = $2`, id, seq).Scan(&reason, &meta); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(reason, secret) || strings.Contains(meta, secret) {
		t.Fatalf("action kept the secret: %q %q", reason, meta)
	}

	if _, err := s.AddUserFact(ctx, "home", "my token is "+secret, "explicit"); err != nil {
		t.Fatal(err)
	}
	var fact string
	if err := s.pool.QueryRow(ctx, `SELECT fact FROM user_facts WHERE profile = 'home'`).Scan(&fact); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fact, secret) {
		t.Fatalf("fact kept the secret: %q", fact)
	}

	seq, err = s.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	raw := "API_KEY=" + abuseHex() + "\n"
	if err := s.RecordFileChange(ctx, FileChangeIn{
		SessionID: id, Seq: seq, Path: "notes.txt", ExistedBefore: true,
		Before: []byte(raw), AfterHash: "after", Diff: "+x",
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.UndoCandidates(ctx, nil, "/tmp/redact")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.Path != "notes.txt" {
			continue
		}
		found = true
		if r.UndoBlocked != "redacted content" || r.BeforeContent != nil {
			t.Fatalf("file change %+v", r)
		}
	}
	if !found {
		t.Fatal("file change row missing")
	}
}
