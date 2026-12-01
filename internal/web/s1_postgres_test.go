package web_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// postgresIsolatedWeb is the production chain over an isolated Postgres schema:
// no row of another test or another track's run can leak into it.
type postgresIsolatedWeb struct {
	*approvalServer
	service *session.Postgres
	store   *store.Store
	schema  string
}

// openIsolatedStore creates a throwaway schema in the test database and opens
// the store on it. It skips when KONSOLAI_TEST_DATABASE_URL is not set.
func openIsolatedStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	databaseURL := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test database admin: %v", err)
	}
	schema := strings.ReplaceAll(e2eUniqueName("web17_s"), "-", "_")
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		admin.Close()
		t.Fatalf("create isolated schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+ident+" CASCADE")
		admin.Close()
	})
	st, err := store.OpenWith(ctx, databaseURL, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatalf("open isolated store: %v", err)
	}
	t.Cleanup(st.Close)
	return st, schema
}

// startPostgresS1Server builds the real web chain over an isolated schema and a
// scripted provider. The profile name is unique too, so list queries never see
// another test's sessions.
func startPostgresS1Server(t *testing.T, decision string, replies ...llm.Message) *postgresIsolatedWeb {
	t.Helper()
	st, schema := openIsolatedStore(t)
	ctx := context.Background()
	current, err := st.CurrentSchema(ctx)
	if err != nil || current != schema {
		t.Fatalf("store schema %q (err %v), want isolated %q", current, err, schema)
	}
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(projectDir)
	client, provider, endpoint := testsupport.NewProvider(t, decision, replies...)
	profile := approvalProfile(endpoint)
	profile.Name = e2eUniqueName("web17-pg")
	profile.LLM.Retries = 0
	client.SetRetry(0, 0)
	svc := session.NewPostgres(st)
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: memory.NewGuard(st, nil),
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test",
		History: "saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	return &postgresIsolatedWeb{
		approvalServer: &approvalServer{t: t, base: httpSrv.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider, sessions: svc},
		service:        svc,
		store:          st,
		schema:         schema,
	}
}

// trajectoryEvents reads the stored trajectory of one session.
func (a *postgresIsolatedWeb) trajectoryEvents(sessionID string) []map[string]any {
	a.t.Helper()
	status, raw := a.getRaw("/api/sessions/" + sessionID + "/trajectory")
	if status != http.StatusOK {
		a.t.Fatalf("GET trajectory: status %d body %s", status, raw)
	}
	var out struct {
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("decode trajectory: %v (%s)", err, raw)
	}
	return out.Events
}

// TestWebPostgresS1BuildPlanDeliversQuestion reproduces the S1 sequence against
// Postgres: a build turn lists the folder, proposes a plan, the plan question
// reaches the stream, answering continues (the planned write happens), the turn
// ends, and an immediate second turn is accepted instead of a stale 409.
func TestWebPostgresS1BuildPlanDeliversQuestion(t *testing.T) {
	server := startPostgresS1Server(t, buildDecision,
		// First build turn: list the folder, then propose and carry out a plan.
		approvalToolCall("l1", "list_dir", map[string]any{"path": "."}),
		approvalPlan("write the notes", []string{"notes.md"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "notes.md", "content": "hello from web17"}),
		testsupport.FinishCall(),
		// Immediate second turn: another plan and write in the same session.
		approvalPlan("extend the notes", []string{"notes.md"}, nil),
		approvalToolCall("w2", "write_file", map[string]any{"path": "notes.md", "content": "hello from web17, again"}),
		testsupport.FinishCall(),
	)
	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "write the notes", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	frames, questionFrame := stream.collectUntilQuestion()
	question := questionFrame.question(t)
	if question.Kind != "plan_approval" {
		t.Fatalf("first question kind %q, want plan_approval", question.Kind)
	}
	sawTool := false
	for _, f := range frames {
		if f.Type == "tool_started" && strings.Contains(string(f.Data), "list") {
			sawTool = true
		}
	}
	if !sawTool {
		t.Fatalf("no list_dir tool frame before the plan question: %v", frameTypes(frames))
	}
	server.answerQuestion(turnID, question.QuestionID, "approve")
	tail := stream.collectUntilClosed()
	assertTurnOrder(t, append(frames, tail...), 1)
	ended := assertOneEnded(t, tail)
	if ended.Status != "finished" || ended.ExitCode != 0 {
		t.Fatalf("S1 turn ended %+v, want finished/0", ended)
	}
	if content, err := server.readFile("notes.md"); err != nil || content != "hello from web17" {
		t.Fatalf("planned write missing: %q %v", content, err)
	}
	row, err := server.service.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if row.Status != "finished" {
		t.Fatalf("stored session status %q, want finished", row.Status)
	}
	if events := server.trajectoryEvents(sessionID); len(events) == 0 {
		t.Fatal("stored trajectory is empty after the turn")
	}

	// The immediate second turn is accepted (no stale active slot / 409).
	secondTurn, secondSession := e2eBrowserTurn(t, server.approvalServer, "write the notes again", sessionID)
	if secondSession != sessionID {
		t.Fatalf("continued turn session %q, want %q", secondSession, sessionID)
	}
	second := server.openEventsForTurn(secondTurn)
	defer second.close()
	_, secondFrame := second.collectUntilQuestion()
	secondQuestion := secondFrame.question(t)
	server.answerQuestion(secondTurn, secondQuestion.QuestionID, "approve")
	secondEnded := assertOneEnded(t, second.collectUntilClosed())
	if secondEnded.Status != "finished" || secondEnded.ExitCode != 0 {
		t.Fatalf("second turn ended %+v, want finished/0", secondEnded)
	}
	if content, err := server.readFile("notes.md"); err != nil || content != "hello from web17, again" {
		t.Fatalf("second write missing: %q %v", content, err)
	}
}

// TestWebPostgresS2FailureHasReasonThenRetry reproduces the S2 report against
// Postgres: a turn that fails on the provider ends failed/exit 1 with a
// sanitized reason (instead of only "0 steps"), and an immediate retry works.
func TestWebPostgresS2FailureHasReasonThenRetry(t *testing.T) {
	server := startPostgresS1Server(t, approvalAnswerDecision,
		testsupport.ContentMessage("first attempt"),
		testsupport.ContentMessage("retry answer"),
	)
	for i := 0; i < 12; i++ {
		server.provider.FailNextReply(http.StatusInternalServerError)
	}
	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "say hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	failed := stream.collectUntilClosed()
	ended := assertOneEnded(t, failed)
	if ended.Status != "failed" || ended.ExitCode != 1 {
		t.Fatalf("failed turn ended %+v, want failed/1", ended)
	}
	assertSanitizedReason(t, ended.Reason)
	for _, f := range failed {
		if f.Type == "stats_ready" {
			t.Fatalf("a failed turn published a stats_ready frame (the 0-steps display): %v", frameTypes(failed))
		}
	}
	if status, _ := server.getActiveTurn(); status != http.StatusNoContent {
		t.Fatalf("active turn after a failure: status %d, want 204", status)
	}

	// The retry is a browser-shaped continuation of the same session and must
	// be accepted, not 409.
	server.provider.ClearControls()
	retry, retrySession := e2eBrowserTurn(t, server.approvalServer, "say hello again", sessionID)
	if retrySession != sessionID {
		t.Fatalf("retry session %q, want %q", retrySession, sessionID)
	}
	retryStream := server.openEventsForTurn(retry)
	defer retryStream.close()
	retryEnded := assertOneEnded(t, retryStream.collectUntilClosed())
	if retryEnded.Status != "finished" || retryEnded.ExitCode != 0 {
		t.Fatalf("retry ended %+v, want finished/0", retryEnded)
	}
	row, err := server.service.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored retried session: %v", err)
	}
	if row.Status != "finished" {
		t.Fatalf("retried session status %q, want finished", row.Status)
	}
}
