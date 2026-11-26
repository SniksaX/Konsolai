package session_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// Step 0 for the session service: record the exact current behaviour of the
// store and memory layers against the test database, plus the degraded
// Postgres-absent behaviour. The recordings are the freeze; the Batch 3
// refactor must not change them.

var sessionStep0Recordings map[string]string

// stepCase is one recording scenario. db marks the cases that need the test DB.
type stepCase struct {
	db bool
	// fn returns the canonical lines for the recording.
	fn func(t *testing.T) []string
}

// stepEnv is one disposable database schema plus the memory layer over it.
type stepEnv struct {
	t      *testing.T
	store  *store.Store
	admin  *pgxpool.Pool
	guard  *memory.Guard
	schema string
}

const (
	stepProfile = "rec"
	stepCWD     = "/work/app"
)

func newStepEnv(t *testing.T) *stepEnv {
	t.Helper()
	url := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	schema := "krec_" + hex.EncodeToString(raw[:])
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
	s, err := store.OpenWith(ctx, url, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return &stepEnv{t: t, store: s, admin: admin, guard: memory.NewGuard(s, nil), schema: schema}
}

// exec runs one statement against the disposable schema (used only to
// backdate rows so age-sensitive lines are deterministic).
func (e *stepEnv) exec(sql string, args ...any) {
	e.t.Helper()
	sql = strings.ReplaceAll(sql, "{s}", pgx.Identifier{e.schema}.Sanitize())
	if _, err := e.admin.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatalf("admin exec: %v", err)
	}
}

func (e *stepEnv) profile() config.Profile {
	prof := config.Builtin()
	prof.Name = stepProfile
	prof.Memory.SessionIdleMinutes = 30
	return prof
}

func (e *stepEnv) projectID(t *testing.T) int64 {
	t.Helper()
	id, err := e.store.UpsertProject(context.Background(), stepCWD, []string{"go"}, []string{"go test"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// --- normalizers: volatile values become stable words ---

func slotSession(id string) string {
	if id == "" {
		return "<none>"
	}
	return "<session>"
}

func slotProject(id *int64) string {
	if id == nil {
		return "<none>"
	}
	return "<project>"
}

func slotBool(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func slotAge(d time.Duration) string {
	if d <= 0 {
		return "age=0"
	}
	return "age>0"
}

func slotMessages(msgs []store.Message) []string {
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, fmt.Sprintf("msg seq=%d role=%s content=%q calls=%s tool_call_id=%q",
			m.Seq, m.Role, m.Content, string(m.ToolCalls), m.ToolCallID))
	}
	return out
}

func canonicalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "<json-error>"
	}
	return string(b)
}

// stepCases returns every Step 0 scenario keyed by name.
func stepCases() map[string]stepCase {
	return map[string]stepCase{
		"project-upsert": {db: true, fn: caseProjectUpsert},
		"sessions":       {db: true, fn: caseSessions},
		"resume-recent":  {db: true, fn: caseResumeRecent},
		"actions":        {db: true, fn: caseActions},
		"file-changes":   {db: true, fn: caseFileChanges},
		"facts":          {db: true, fn: caseFacts},
		"web-cache":      {db: true, fn: caseWebCache},
		"prune":          {db: true, fn: casePrune},
		"close-sessions": {db: true, fn: caseCloseSessions},
		"guard-disabled": {fn: caseGuardDisabled},
		"local-fallback": {fn: caseLocalFallback},
	}
}

func caseProjectUpsert(t *testing.T) []string {
	e := newStepEnv(t)
	t.Helper()
	ctx := context.Background()
	id, err := e.store.UpsertProject(ctx, stepCWD, []string{"go"}, []string{"go test"})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	id2, err := e.store.UpsertProject(ctx, stepCWD, []string{"go", "node"}, []string{"npm test"})
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	lines := []string{
		"upsert project=" + slotProject(&id),
		"upsert idempotent=" + slotBool(id == id2),
	}
	// The turn helper adds the .git gate and the memory failure path.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	pid := turn.UpsertProject(ctx, e.guard, root)
	lines = append(lines, "turn upsert project="+slotProject(pid))
	plain := t.TempDir()
	lines = append(lines, "turn upsert without .git="+slotProject(turn.UpsertProject(ctx, e.guard, plain)))
	return lines
}

func caseSessions(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	pid := e.projectID(t)
	prof := e.profile()
	longRequest := strings.Repeat("r", 100)
	id := turn.CreateSession(ctx, e.guard, prof, &pid, stepCWD, "answer", longRequest)
	lines := []string{"create session=" + slotSession(id)}
	sess, err := e.store.SessionByID(ctx, id)
	if err != nil {
		t.Fatalf("session by id: %v", err)
	}
	lines = append(lines,
		fmt.Sprintf("session profile=%s cwd=%s mode=%s model=%q title_len=%d title=%q",
			sess.Profile, sess.CWD, sess.Mode, sess.Model, len(sess.Title), sess.Title),
		"session project="+slotProject(sess.ProjectID),
		"session status="+sess.Status+" ended="+slotBool(sess.EndedAt != nil),
		"session compact="+slotBool(sess.CompactedUpto != nil),
	)
	rec := memory.NewRecorder(e.guard, id, stepCWD)
	if err := rec.Message(ctx, llm.Message{Role: llm.RoleUser, Content: "hello there"}); err != nil {
		t.Fatalf("append user: %v", err)
	}
	if err := rec.Message(ctx, llm.Message{Role: llm.RoleAssistant, Content: "calling", ToolCalls: []llm.ToolCall{{
		ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "read_file", Arguments: `{"path":"a.txt"}`},
	}}}); err != nil {
		t.Fatalf("append assistant: %v", err)
	}
	msgs, err := e.store.LoadMessages(ctx, id)
	if err != nil {
		t.Fatalf("load messages: %v", err)
	}
	lines = append(lines, slotMessages(msgs)...)
	lines = append(lines, "to_llm="+canonicalJSON(memory.ToLLM(msgs)))
	next, err := e.store.NextSeq(ctx, id)
	if err != nil {
		t.Fatalf("next seq: %v", err)
	}
	lines = append(lines, fmt.Sprintf("next_seq=%d", next))
	if err := e.store.EndSession(ctx, id, "finished"); err != nil {
		t.Fatalf("end session: %v", err)
	}
	ended, err := e.store.SessionByID(ctx, id)
	if err != nil {
		t.Fatalf("ended session: %v", err)
	}
	lines = append(lines, "ended status="+ended.Status+" ended="+slotBool(ended.EndedAt != nil))
	if err := e.store.SetCompact(ctx, id, 2, "summary text"); err != nil {
		t.Fatalf("set compact: %v", err)
	}
	compacted, err := e.store.SessionByID(ctx, id)
	if err != nil {
		t.Fatalf("compacted session: %v", err)
	}
	lines = append(lines,
		"compacted upto="+canonicalJSON(compacted.CompactedUpto),
		"compacted summary="+compacted.CompactSummary,
	)
	list, err := e.store.ListSessions(ctx, stepProfile, 10)
	if err != nil {
		t.Fatalf("list sessions: %v", err)
	}
	for _, s := range list {
		lines = append(lines, fmt.Sprintf("list title=%q status=%s mode=%s model=%q", s.Title, s.Status, s.Mode, s.Model))
	}
	return lines
}

func caseResumeRecent(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	prof := e.profile()
	ids := map[string]string{}
	for _, title := range []string{"alpha", "beta", "gamma"} {
		id, err := e.store.CreateSession(ctx, store.NewSession{
			Profile: stepProfile, CWD: stepCWD, Mode: "answer", Title: title,
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		ids[title] = id
		rec := memory.NewRecorder(e.guard, id, stepCWD)
		if err := rec.Message(ctx, llm.Message{Role: llm.RoleUser, Content: "ask " + title}); err != nil {
			t.Fatalf("append %s: %v", title, err)
		}
	}
	e.exec(`UPDATE {s}.sessions SET last_activity_at = now() - interval '25 minutes' WHERE title = 'alpha'`)
	e.exec(`UPDATE {s}.sessions SET last_activity_at = now() - interval '15 minutes' WHERE title = 'beta'`)
	e.exec(`UPDATE {s}.sessions SET last_activity_at = now() - interval '5 minutes' WHERE title = 'gamma'`)
	lines := []string{"sessions=" + slotBool(len(ids) == 3)}

	recent, err := e.store.RecentSessions(ctx, stepProfile, nil, stepCWD, time.Hour, 3)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}
	for _, r := range recent {
		lines = append(lines, fmt.Sprintf("recent title=%s last_user=%q %s", r.Title, r.LastUserMessage, slotAge(r.Age)))
	}
	recentNone, err := e.store.RecentSessions(ctx, stepProfile, nil, stepCWD, time.Minute, 3)
	if err != nil {
		t.Fatalf("recent none: %v", err)
	}
	lines = append(lines, "recent within 1m="+slotBool(len(recentNone) > 0))

	found, ok, err := e.store.FindResumableSession(ctx, stepProfile, nil, stepCWD, "answer", time.Hour)
	if err != nil {
		t.Fatalf("find resumable: %v", err)
	}
	lines = append(lines, fmt.Sprintf("resume found=%s title=%s status=%s mode=%s", slotBool(ok), found.Title, found.Status, found.Mode))
	foundNone, okNone, err := e.store.FindResumableSession(ctx, stepProfile, nil, stepCWD, "answer", time.Minute)
	if err != nil {
		t.Fatalf("find resumable none: %v", err)
	}
	lines = append(lines, "resume within 1m found="+slotBool(okNone)+" title="+slotSession(foundNone.ID))

	numbered, err := e.store.NumberedSessions(ctx, stepProfile, nil, stepCWD, 10, false)
	if err != nil {
		t.Fatalf("numbered: %v", err)
	}
	for _, row := range numbered {
		lines = append(lines, fmt.Sprintf("numbered title=%s first_user=%q intent=%s here=%s",
			row.Title, row.FirstUser, row.Intent, slotBool(store.Here(nil, stepCWD, row.Session))))
	}

	cands := turn.FindCandidates(ctx, e.guard, prof, nil, stepCWD)
	for _, c := range cands {
		lines = append(lines, fmt.Sprintf("candidate title=%s last_user=%q id=%s %s",
			c.Title, c.LastUser, slotSession(c.ID), slotAge(c.Age)))
	}
	return lines
}

func caseActions(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	id, err := e.store.CreateSession(ctx, store.NewSession{Profile: stepProfile, CWD: stepCWD, Mode: "act", Title: "action session"})
	if err != nil {
		t.Fatal(err)
	}
	rec := memory.NewRecorder(e.guard, id, stepCWD)
	if err := rec.Action(ctx, agent.ActionRecord{
		Tool: "read_file", Args: json.RawMessage(`{"path":"a.txt"}`),
		Kind: tools.ReadOnly, Decision: "auto", Output: "file body",
	}); err != nil {
		t.Fatalf("action read: %v", err)
	}
	if err := rec.Action(ctx, agent.ActionRecord{
		Tool: "read_file", Args: json.RawMessage(`{"path":"missing.txt"}`),
		Kind: tools.ReadOnly, Decision: "auto", IsError: true, Meta: "not found", Output: "error: not found",
	}); err != nil {
		t.Fatalf("action error: %v", err)
	}
	rows, err := e.store.ListActions(ctx, id)
	if err != nil {
		t.Fatalf("list actions: %v", err)
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf("action seq=%d tool=%s kind=%s args=%s output=%q",
			row.Seq, row.Tool, row.Kind, string(row.Args), row.Output))
	}
	return lines
}

func caseFileChanges(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	id, err := e.store.CreateSession(ctx, store.NewSession{Profile: stepProfile, CWD: stepCWD, Mode: "build", Title: "change session"})
	if err != nil {
		t.Fatal(err)
	}
	rec := memory.NewRecorder(e.guard, id, stepCWD)
	if err := rec.FileChange(ctx, tools.FileChange{
		Path: "new.txt", ExistedBefore: false, AfterHash: "after-new", Diff: "+++ b/new.txt\n+hello\n",
	}); err != nil {
		t.Fatalf("file change new: %v", err)
	}
	if err := rec.FileChange(ctx, tools.FileChange{
		Path: "old.txt", ExistedBefore: true, Before: []byte("old\n"), AfterHash: "after-old",
		Diff: "--- a/old.txt\n+++ b/old.txt\n-old\n+new\n",
	}); err != nil {
		t.Fatalf("file change old: %v", err)
	}
	rows, err := e.store.ListFileChanges(ctx, id)
	if err != nil {
		t.Fatalf("list file changes: %v", err)
	}
	lines := make([]string, 0, len(rows)+2)
	for _, row := range rows {
		lines = append(lines, fmt.Sprintf("change seq=%d path=%s existed=%s before=%q before_hash=%s after=%s blocked=%q",
			row.Seq, row.Path, slotBool(row.ExistedBefore), string(row.BeforeContent), row.BeforeHash, row.AfterHash, row.UndoBlocked))
	}
	undo, err := e.store.UndoCandidates(ctx, nil, stepCWD)
	if err != nil {
		t.Fatalf("undo candidates: %v", err)
	}
	for _, row := range undo {
		lines = append(lines, fmt.Sprintf("undo path=%s seq=%d existed=%s", row.Path, row.Seq, slotBool(row.ExistedBefore)))
	}
	return lines
}

func caseFacts(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	pid := e.projectID(t)
	id, err := e.store.CreateSession(ctx, store.NewSession{Profile: stepProfile, ProjectID: &pid, CWD: stepCWD, Mode: "act", Title: "fact session"})
	if err != nil {
		t.Fatal(err)
	}
	fs := memory.NewFactStore(e.guard, stepProfile, &pid, id)
	if err := fs.Add(ctx, "favourite language is Go", ""); err != nil {
		t.Fatalf("add user fact: %v", err)
	}
	if err := fs.Add(ctx, "project uses Go 1.27", "project"); err != nil {
		t.Fatalf("add project fact: %v", err)
	}
	user, project, err := e.store.ListFacts(ctx, stepProfile, &pid)
	if err != nil {
		t.Fatalf("list facts: %v", err)
	}
	lines := make([]string, 0, len(user)+len(project)+4)
	for _, f := range user {
		lines = append(lines, fmt.Sprintf("fact scope=%s source=%s text=%q", f.Scope, f.Source, f.Fact))
	}
	for _, f := range project {
		lines = append(lines, fmt.Sprintf("fact scope=%s source=%s text=%q", f.Scope, f.Source, f.Fact))
	}
	block := turn.LoadFactsBlock(ctx, e.guard, stepProfile, &pid)
	lines = append(lines, "facts block="+strings.TrimSpace(block))
	if len(user) > 0 {
		if err := e.store.DeleteFact(ctx, "user", user[0].ID); err != nil {
			t.Fatalf("delete fact: %v", err)
		}
		after, _, err := e.store.ListFacts(ctx, stepProfile, &pid)
		if err != nil {
			t.Fatalf("list facts after delete: %v", err)
		}
		lines = append(lines, "user facts after delete="+fmt.Sprint(len(after)))
	}
	return lines
}

func caseWebCache(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	wc := memory.NewWebCache(e.guard)
	if err := wc.Put(ctx, "https://example.test/page", "title one", "body one", time.Hour); err != nil {
		t.Fatalf("put: %v", err)
	}
	title, text, ok := wc.Get(ctx, "https://example.test/page")
	lines := []string{fmt.Sprintf("get ok=%s title=%q text=%q", slotBool(ok), title, text)}
	if err := wc.Put(ctx, "https://example.test/page", "title two", "body two", time.Hour); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	title, text, ok = wc.Get(ctx, "https://example.test/page")
	lines = append(lines, fmt.Sprintf("overwrite ok=%s title=%q text=%q", slotBool(ok), title, text))
	_, _, miss := wc.Get(ctx, "https://example.test/missing")
	lines = append(lines, "missing ok="+slotBool(miss))
	if err := wc.Put(ctx, "https://example.test/expired", "stale", "stale body", time.Hour); err != nil {
		t.Fatalf("put expired: %v", err)
	}
	e.exec(`UPDATE {s}.web_cache SET expires_at = now() - interval '1 second' WHERE url = 'https://example.test/expired'`)
	_, _, expired := wc.Get(ctx, "https://example.test/expired")
	lines = append(lines, "expired ok="+slotBool(expired))
	return lines
}

func casePrune(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	if _, err := e.store.CreateSession(ctx, store.NewSession{Profile: stepProfile, CWD: stepCWD, Mode: "answer", Title: "old"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.CreateSession(ctx, store.NewSession{Profile: stepProfile, CWD: stepCWD, Mode: "answer", Title: "fresh"}); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE {s}.sessions SET last_activity_at = now() - interval '400 days' WHERE title = 'old'`)
	wc := memory.NewWebCache(e.guard)
	if err := wc.Put(ctx, "https://example.test/expired", "stale", "stale body", time.Hour); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE {s}.web_cache SET expires_at = now() - interval '1 second' WHERE url = 'https://example.test/expired'`)
	if err := e.store.PruneIfDue(ctx, 90); err != nil {
		t.Fatalf("prune: %v", err)
	}
	list, err := e.store.ListSessions(ctx, stepProfile, 10)
	if err != nil {
		t.Fatalf("list after prune: %v", err)
	}
	lines := []string{"after prune sessions=" + fmt.Sprint(len(list))}
	for _, s := range list {
		lines = append(lines, "after prune title="+s.Title)
	}
	_, _, hit := wc.Get(ctx, "https://example.test/expired")
	lines = append(lines, "after prune expired cache ok="+slotBool(hit))
	if err := e.store.PruneIfDue(ctx, 90); err != nil {
		t.Fatalf("second prune: %v", err)
	}
	lines = append(lines, "second prune ok=true")
	return lines
}

func caseCloseSessions(t *testing.T) []string {
	e := newStepEnv(t)
	ctx := context.Background()
	for _, title := range []string{"one", "two"} {
		if _, err := e.store.CreateSession(ctx, store.NewSession{Profile: stepProfile, CWD: stepCWD, Mode: "answer", Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	closed, err := e.store.CloseSessions(ctx, stepProfile, nil, stepCWD)
	if err != nil {
		t.Fatalf("close sessions: %v", err)
	}
	lines := []string{fmt.Sprintf("closed=%d", closed)}
	_, ok, err := e.store.FindResumableSession(ctx, stepProfile, nil, stepCWD, "answer", time.Hour)
	if err != nil {
		t.Fatalf("find after close: %v", err)
	}
	lines = append(lines, "resume after close found="+slotBool(ok))
	numbered, err := e.store.NumberedSessions(ctx, stepProfile, nil, stepCWD, 10, false)
	if err != nil {
		t.Fatalf("numbered after close: %v", err)
	}
	lines = append(lines, "numbered after close="+fmt.Sprint(len(numbered)))
	return lines
}

func caseGuardDisabled(t *testing.T) []string {
	g := memory.NewGuard(nil, nil)
	lines := []string{"disabled=" + slotBool(g.Disabled()), "store=" + slotBool(g.Store() != nil)}
	ctx := context.Background()
	rec := memory.NewRecorder(g, "session", stepCWD)
	lines = append(lines,
		"recorder message err="+errText(rec.Message(ctx, llm.Message{Role: llm.RoleUser, Content: "x"})),
		"recorder action err="+errText(rec.Action(ctx, agent.ActionRecord{Tool: "read_file", Kind: tools.ReadOnly})),
		"recorder file change err="+errText(rec.FileChange(ctx, tools.FileChange{Path: "a.txt"})),
	)
	wc := memory.NewWebCache(g)
	_, _, ok := wc.Get(ctx, "https://example.test")
	lines = append(lines, "web get ok="+slotBool(ok), "web put err="+errText(wc.Put(ctx, "https://example.test", "t", "b", time.Hour)))
	fs := memory.NewFactStore(g, stepProfile, nil, "session")
	lines = append(lines,
		"fact user err="+errText(fs.Add(ctx, "fact", "")),
		"fact project err="+errText(fs.Add(ctx, "fact", "project")),
	)
	called := false
	g.Do(func(memory.Backend) error { called = true; return nil })
	lines = append(lines, "do called="+slotBool(called))
	lines = append(lines, "still disabled="+slotBool(g.Disabled()))
	var nilStore *store.Store
	g2 := memory.NewGuard(nilStore, nil)
	lines = append(lines, "nil store disabled="+slotBool(g2.Disabled()))
	return lines
}

func errText(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

func caseLocalFallback(t *testing.T) []string {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx := context.Background()
	g := memory.NewGuard(nil, nil)
	prof := config.Builtin()
	prof.Name = stepProfile
	prof.Memory.SessionIdleMinutes = 30
	if err := memory.SaveLast(memory.LastSession{
		Profile: stepProfile, CWD: stepCWD, Title: "saved title",
		Messages: []llm.Message{{Role: llm.RoleUser, Content: "hi"}, {Role: llm.RoleAssistant, Content: "hello"}},
	}); err != nil {
		t.Fatalf("save last: %v", err)
	}
	sess, ok := memory.LoadLast(stepProfile, stepCWD, time.Hour)
	lines := []string{
		"load ok=" + slotBool(ok),
		"load title=" + sess.Title,
		fmt.Sprintf("load messages=%s", canonicalJSON(sess.Messages)),
		"load updated=" + slotBool(!sess.UpdatedAt.IsZero()),
	}
	_, wrongProfile := memory.LoadLast("other", stepCWD, time.Hour)
	_, wrongCWD := memory.LoadLast(stepProfile, "/elsewhere", time.Hour)
	lines = append(lines, "wrong profile ok="+slotBool(wrongProfile), "wrong cwd ok="+slotBool(wrongCWD))
	cands := turn.FindCandidates(ctx, g, prof, nil, stepCWD)
	lines = append(lines, "candidates="+fmt.Sprint(len(cands)))
	for _, c := range cands {
		lines = append(lines, fmt.Sprintf("candidate title=%s last_user=%q %s", c.Title, c.LastUser, slotAge(c.Age)))
	}
	lines = append(lines,
		"create session="+slotSession(turn.CreateSession(ctx, g, prof, nil, stepCWD, "answer", "task")),
		"upsert project="+slotProject(turn.UpsertProject(ctx, g, stepCWD)),
		"facts block="+fmt.Sprintf("%q", turn.LoadFactsBlock(ctx, g, stepProfile, nil)),
	)
	if err := memory.ClearLast(); err != nil {
		t.Fatalf("clear last: %v", err)
	}
	_, okAfter := memory.LoadLast(stepProfile, stepCWD, time.Hour)
	lines = append(lines, "after clear ok="+slotBool(okAfter), "candidates after clear="+fmt.Sprint(len(turn.FindCandidates(ctx, g, prof, nil, stepCWD))))
	return lines
}

// runStepCase runs one case with its own disposable environment.
func runStepCase(t *testing.T, name string, c stepCase) []string {
	t.Helper()
	if c.db && os.Getenv("KONSOLAI_TEST_DATABASE_URL") == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	return c.fn(t)
}

func TestSessionStep0Recordings(t *testing.T) {
	if len(sessionStep0Recordings) == 0 {
		t.Skip("recordings data not present yet")
	}
	cases := stepCases()
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		name := name
		t.Run(name, func(t *testing.T) {
			want, ok := sessionStep0Recordings[name]
			if !ok {
				t.Fatalf("no recording for %q; regenerate with KONSOLAI_RECORD=1", name)
			}
			got := strings.Join(runStepCase(t, name, cases[name]), "\n")
			if got != want {
				t.Fatalf("recording differs\n got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestRecordSessionStep0 regenerates the data file. It never runs unless asked.
func TestRecordSessionStep0(t *testing.T) {
	if os.Getenv("KONSOLAI_RECORD") != "1" {
		t.Skip("set KONSOLAI_RECORD=1 to regenerate the recordings")
	}
	if os.Getenv("KONSOLAI_TEST_DATABASE_URL") == "" {
		t.Fatal("KONSOLAI_TEST_DATABASE_URL is required to regenerate the recordings")
	}
	cases := stepCases()
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("// Code generated by KONSOLAI_RECORD=1 go test ./internal/session -run TestRecordSessionStep0; DO NOT EDIT.\n\n")
	b.WriteString("package session_test\n\nfunc init() {\n\tsessionStep0Recordings = map[string]string{\n")
	for _, name := range names {
		got := strings.Join(runStepCase(t, name, cases[name]), "\n")
		fmt.Fprintf(&b, "\t\t%q: %q,\n", name, got)
	}
	b.WriteString("\t}\n}\n")
	const path = "recordings_step0_data_test.go"
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("gofmt", "-w", path).CombinedOutput(); err != nil {
		t.Fatalf("gofmt %s: %v %s", path, err, out)
	}
}
