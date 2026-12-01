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

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// postgresWeb is the real web server wired to the real Postgres session
// service, in a project directory the store has never seen.
type postgresWeb struct {
	*approvalServer
	service   *session.Postgres
	projectID *int64
}

// startPostgresWeb builds the production chain with a scripted provider.
func startPostgresWeb(t *testing.T, decision string, replies ...llm.Message) *postgresWeb {
	t.Helper()
	client, provider, endpoint := testsupport.NewProvider(t, decision, replies...)
	return startPostgresWebClient(t, client, endpoint, provider)
}

// startPostgresWebClient builds the production chain with an explicit client,
// for the blocking and dead-endpoint cases.
func startPostgresWebClient(t *testing.T, client *llm.Client, endpoint string, provider *testsupport.ScriptedProvider) *postgresWeb {
	t.Helper()
	databaseURL := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(st.Close)
	projectDir := t.TempDir()
	// A bare .git marker makes repo.Root treat the directory as a project, so
	// the turn upserts a project row and the session stores its id.
	if err := os.MkdirAll(filepath.Join(projectDir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(projectDir)
	profile := approvalProfile(endpoint)
	profile.LLM.Retries = 0
	profile.Name = e2eUniqueName("web-pg")
	svc := session.NewPostgres(st)
	mem := memory.NewGuard(st, nil)
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: mem,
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
	projectID, err := svc.UpsertProject(ctx, projectDir, nil, nil)
	if err != nil {
		t.Fatalf("upsert project: %v", err)
	}
	return &postgresWeb{
		approvalServer: &approvalServer{t: t, base: httpSrv.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider},
		service:        svc, projectID: &projectID,
	}
}

// blockingClient returns a model endpoint that never answers, so a turn can be
// cancelled while it is running.
func blockingClient(t *testing.T) (*llm.Client, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	endpoint := srv.URL + "/v1"
	return llm.New(endpoint, "test"), endpoint
}

// e2eBrowserTurn is the browser-shaped POST: text only, no session_id and no
// intent (the page sends neither). It prints the response body on failure so a
// rejected session row shows the real cause.
func e2eBrowserTurn(t *testing.T, a *approvalServer, text, sessionID string) (string, string) {
	t.Helper()
	body := map[string]string{"text": text}
	if sessionID != "" {
		body["session_id"] = sessionID
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	status, payload := a.postTurnJSON(string(raw))
	if status != http.StatusCreated {
		t.Fatalf("POST /api/turns: status %d body %s", status, payload)
	}
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(payload, &out); err != nil || out.TurnID == "" || out.SessionID == "" {
		t.Fatalf("POST /api/turns: decode %s: %v", payload, err)
	}
	return out.TurnID, out.SessionID
}

// assertSessionRow checks the stored row the sessions CHECK constraints cover.
func assertSessionRow(t *testing.T, server *postgresWeb, sessionID, wantMode, wantModel, wantStatus string) store.Session {
	t.Helper()
	row, err := server.service.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored session %s: %v", sessionID, err)
	}
	if wantMode != "" && row.Mode != wantMode {
		t.Fatalf("session mode %q, want %q", row.Mode, wantMode)
	}
	if wantModel != "" && row.Model != wantModel {
		t.Fatalf("session model %q, want %q", row.Model, wantModel)
	}
	if row.Status != wantStatus {
		t.Fatalf("session status %q, want %q", row.Status, wantStatus)
	}
	return row
}

// TestWebPostgresBrowserTurn is the browser-shaped first turn: POST /api/turns
// with no session_id and no intent must create a session row the database
// accepts, run the turn, and let the page read it back.
func TestWebPostgresBrowserTurn(t *testing.T) {
	server := startPostgresWeb(t, approvalAnswerDecision,
		testsupport.ContentMessage("stored answer"),
		testsupport.ContentMessage("continued answer"),
		testsupport.ContentMessage("second answer"),
	)
	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "hey", "")
	stream := server.openEvents()
	defer stream.close()
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	if turnID == "" || sessionID == "" {
		t.Fatal("browser turn returned no ids")
	}
	row := assertSessionRow(t, server, sessionID, "answer", "test", "finished")
	if row.ProjectID == nil || server.projectID == nil || *row.ProjectID != *server.projectID {
		t.Fatalf("session project %v, want the upserted project %v", row.ProjectID, server.projectID)
	}

	// The page APIs show the row: title in the list, messages and trajectory.
	var list struct {
		Projects []struct {
			Sessions []struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"sessions"`
		} `json:"projects"`
	}
	e2eGetJSON(t, server.approvalServer, "/api/sessions", &list)
	found := false
	for _, project := range list.Projects {
		for _, item := range project.Sessions {
			if item.ID == sessionID {
				found = strings.TrimSpace(item.Title) != ""
			}
		}
	}
	if !found {
		t.Fatalf("session %s missing from /api/sessions or with an empty title", sessionID)
	}
	var detail struct {
		Messages []json.RawMessage `json:"messages"`
	}
	e2eGetJSON(t, server.approvalServer, "/api/sessions/"+sessionID, &detail)
	if len(detail.Messages) < 2 {
		t.Fatalf("session detail messages %d, want at least the user and assistant", len(detail.Messages))
	}
	var trajectory struct {
		Events []json.RawMessage `json:"events"`
	}
	e2eGetJSON(t, server.approvalServer, "/api/sessions/"+sessionID+"/trajectory", &trajectory)
	if len(trajectory.Events) == 0 {
		t.Fatal("trajectory has no events")
	}

	// Continuing the stored session appends instead of creating a new one.
	_, continued := e2eBrowserTurn(t, server.approvalServer, "again", sessionID)
	if continued != sessionID {
		t.Fatalf("continued session %q, want %q", continued, sessionID)
	}
	stream2 := server.openEvents()
	defer stream2.close()
	assertTurnEnd(t, stream2.collectUntilClosed(), 0, "finished")
	var continuedDetail struct {
		Messages []json.RawMessage `json:"messages"`
	}
	e2eGetJSON(t, server.approvalServer, "/api/sessions/"+sessionID, &continuedDetail)
	if len(continuedDetail.Messages) <= len(detail.Messages) {
		t.Fatalf("continued session messages %d, want more than %d", len(continuedDetail.Messages), len(detail.Messages))
	}

	// A second turn from the same directory without a session_id is a NEW
	// session in the same upserted project.
	_, second := e2eBrowserTurn(t, server.approvalServer, "second session", "")
	if second == sessionID {
		t.Fatal("browser-like turn resumed the older session")
	}
	stream3 := server.openEvents()
	defer stream3.close()
	assertTurnEnd(t, stream3.collectUntilClosed(), 0, "finished")
	row2 := assertSessionRow(t, server, second, "answer", "test", "finished")
	if row2.ProjectID == nil || server.projectID == nil || *row2.ProjectID != *server.projectID {
		t.Fatalf("second session project %v, want %v", row2.ProjectID, server.projectID)
	}
}

// postgresDecision is one scripted router reply for the intent matrix.
func postgresDecision(intent, effort string) string {
	return `{"intent":"` + intent + `","language":"en","reason":"test","reasoning":false,"effort":"` + effort + `","task":"other","continues_session":0,"needs_memory":false}`
}

// TestWebPostgresIntentRows runs a browser-shaped turn for every intent the
// router can pick and checks the stored rows against the sessions CHECK
// constraints (mode, model, status).
func TestWebPostgresIntentRows(t *testing.T) {
	cases := []struct {
		intent  string
		reply   string
		answers []llm.Message
	}{
		{intent: "answer", reply: approvalAnswerDecision, answers: []llm.Message{testsupport.ContentMessage("an answer")}},
		{intent: "lookup", reply: postgresDecision("lookup", "low"), answers: []llm.Message{testsupport.FinishCall()}},
		{intent: "act", reply: postgresDecision("act", "low"), answers: []llm.Message{
			testsupport.Assistant(testsupport.ToolCall("r1", "read_file", `{"path":"a.txt"}`)),
			testsupport.FinishCall(),
		}},
		{intent: "build", reply: buildDecision, answers: []llm.Message{
			approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
			testsupport.FinishCall(),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.intent, func(t *testing.T) {
			server := startPostgresWeb(t, tc.reply, tc.answers...)
			if tc.intent == "act" {
				if err := os.WriteFile(filepath.Join(server.projectDir, "a.txt"), []byte("text\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "do the "+tc.intent+" turn", "")
			stream := server.openEvents()
			defer stream.close()
			// A build turn asks for the plan first; reject it and let the
			// scripted finish close the turn.
			if tc.intent == "build" {
				plan, _ := nextQuestion(t, stream, "plan_approval")
				server.answerQuestion(turnID, plan.QuestionID, "reject")
			}
			tail := stream.collectUntilClosed()
			if code := lastExit(t, tail); code != 0 {
				t.Fatalf("%s turn exit %d, want 0", tc.intent, code)
			}
			assertSessionRow(t, server, sessionID, tc.intent, "test", "finished")
			// The message roles and action decisions the web path stores must be
			// the values the schema CHECK constraints accept.
			msgs, err := server.service.LoadMessages(context.Background(), sessionID)
			if err != nil {
				t.Fatalf("%s messages: %v", tc.intent, err)
			}
			if len(msgs) == 0 {
				t.Fatalf("%s stored no messages", tc.intent)
			}
			for _, msg := range msgs {
				switch msg.Role {
				case "user", "assistant", "tool":
				default:
					t.Fatalf("%s stored message role %q outside the CHECK", tc.intent, msg.Role)
				}
			}
			// An action row only exists if its decision passed the actions CHECK;
			// the act turn runs one read_file tool, so it must have stored one.
			acts, err := server.service.ListActions(context.Background(), sessionID)
			if err != nil {
				t.Fatalf("%s actions: %v", tc.intent, err)
			}
			if tc.intent == "act" && len(acts) == 0 {
				t.Fatal("act turn stored no actions")
			}
		})
	}
}

// TestWebPostgresTurnStatuses pins the status values the sessions CHECK
// constraint accepts for a cancelled and a failed turn.
func TestWebPostgresTurnStatuses(t *testing.T) {
	t.Run("cancelled", func(t *testing.T) {
		client, endpoint := blockingClient(t)
		server := startPostgresWebClient(t, client, endpoint, nil)
		turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "cancel me", "")
		stream := server.openEvents()
		defer stream.close()
		if first, ok := stream.next(); !ok || first.Type != "turn_started" {
			t.Fatalf("first frame %q", first.Type)
		}
		server.cancelTurn(turnID)
		tail := stream.collectUntilClosed()
		assertTurnEnd(t, tail, 130, "aborted")
		row := assertSessionRow(t, server, sessionID, "", "", "aborted")
		if row.Mode == "" {
			t.Fatalf("cancelled session has an empty mode: %+v", row)
		}
	})
	t.Run("failed", func(t *testing.T) {
		client := llm.New("http://127.0.0.1:1/v1", "test")
		server := startPostgresWebClient(t, client, "http://127.0.0.1:1/v1", nil)
		_, sessionID := e2eBrowserTurn(t, server.approvalServer, "fail me", "")
		stream := server.openEvents()
		defer stream.close()
		tail := stream.collectUntilClosed()
		if code := lastExit(t, tail); code == 0 {
			t.Fatal("dead endpoint turn finished (exit 0)")
		}
		// The placeholder mode must stay a value the sessions CHECK accepts; the
		// turn may or may not have routed before the call failed.
		assertSessionRow(t, server, sessionID, "", "test", "failed")
	})
}
