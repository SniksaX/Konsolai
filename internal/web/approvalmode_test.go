package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// The R3 contract: one session carries its own approval mode. GET /api/sessions
// rows and GET /api/sessions/{id} expose it, PATCH sets title and/or mode, an
// approve_all answer on a plan or a per-action confirmation persists all_safe,
// and a later turn with no explicit approval uses the stored mode. The
// never-auto kinds stay asked.

// patchJSON sends one PATCH and returns the status and body.
func (a *approvalServer) patchJSON(target, body string) (int, []byte) {
	a.t.Helper()
	req, err := http.NewRequest(http.MethodPatch, a.base+target, bytes.NewReader([]byte(body)))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// postTurnSessionBody POSTs one turn with an explicit session and body and
// returns the turn and session ids.
func (a *approvalServer) postTurnSessionBody(body map[string]any) (string, string) {
	a.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns", bytes.NewReader(raw))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	bodyRaw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		a.t.Fatalf("POST /api/turns: status %d body %s", resp.StatusCode, bodyRaw)
	}
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(bodyRaw, &out); err != nil {
		a.t.Fatalf("POST /api/turns: decode %s: %v", bodyRaw, err)
	}
	return out.TurnID, out.SessionID
}

// createSession stores one empty session through the server's session service.
func (a *approvalServer) createSession(title string) string {
	a.t.Helper()
	id, err := a.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: "web-approval", CWD: a.projectDir, Mode: "answer", Model: "test", Title: title,
	})
	if err != nil {
		a.t.Fatalf("create session: %v", err)
	}
	return id
}

// sessionApprovalMode reads approval_mode from GET /api/sessions/{id}.
func (a *approvalServer) sessionApprovalMode(id string) string {
	a.t.Helper()
	detail := a.sessionDetail(id)
	mode, _ := detail["approval_mode"].(string)
	return mode
}

// listedApprovalMode reads approval_mode from the matching GET /api/sessions row.
func (a *approvalServer) listedApprovalMode(id string) string {
	a.t.Helper()
	status, raw := a.getRaw("/api/sessions")
	if status != http.StatusOK {
		a.t.Fatalf("GET /api/sessions: status %d body %s", status, raw)
	}
	var out struct {
		Projects []struct {
			Sessions []map[string]any `json:"sessions"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("decode sessions: %v (body %s)", err, raw)
	}
	for _, project := range out.Projects {
		for _, row := range project.Sessions {
			if row["id"] == id {
				mode, _ := row["approval_mode"].(string)
				return mode
			}
		}
	}
	a.t.Fatalf("session %s missing from the list: %s", id, raw)
	return ""
}

// decodeApprovalBody decodes one PATCH session response.
type decodeApprovalBody struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	ApprovalMode string `json:"approval_mode"`
}

func decodeApproval(t *testing.T, raw []byte) decodeApprovalBody {
	t.Helper()
	var out decodeApprovalBody
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode session patch: %v (body %s)", err, raw)
	}
	return out
}

// TestSessionApprovalModePatch covers PATCH /api/sessions/{id} with a title, an
// approval mode, both, and the invalid/unknown cases; GET list and detail rows
// must carry the same value.
func TestSessionApprovalModePatch(t *testing.T) {
	server := startApprovalServer(t)
	id := server.createSession("mode test")

	if mode := server.sessionApprovalMode(id); mode != "ask" {
		t.Fatalf("new session approval_mode %q, want ask", mode)
	}
	if mode := server.listedApprovalMode(id); mode != "ask" {
		t.Fatalf("listed new session approval_mode %q, want ask", mode)
	}

	status, raw := server.patchJSON("/api/sessions/"+id, `{"approval_mode":"all_safe"}`)
	if status != http.StatusOK {
		t.Fatalf("PATCH approval_mode: status %d body %s", status, raw)
	}
	patch := decodeApproval(t, raw)
	if patch.ID != id || patch.Title != "mode test" || patch.ApprovalMode != "all_safe" {
		t.Fatalf("PATCH response %+v", patch)
	}
	if mode := server.sessionApprovalMode(id); mode != "all_safe" {
		t.Fatalf("detail after PATCH %q, want all_safe", mode)
	}
	if mode := server.listedApprovalMode(id); mode != "all_safe" {
		t.Fatalf("list after PATCH %q, want all_safe", mode)
	}

	// Title and mode together; the response echoes both.
	status, raw = server.patchJSON("/api/sessions/"+id, `{"title":"Renamed ünïcode","approval_mode":"ask"}`)
	if status != http.StatusOK {
		t.Fatalf("PATCH title+mode: status %d body %s", status, raw)
	}
	patch = decodeApproval(t, raw)
	if patch.Title != "Renamed ünïcode" || patch.ApprovalMode != "ask" {
		t.Fatalf("PATCH title+mode response %+v", patch)
	}

	// A title-only PATCH keeps the stored mode.
	status, raw = server.patchJSON("/api/sessions/"+id, `{"title":"Only a title"}`)
	if status != http.StatusOK {
		t.Fatalf("PATCH title only: status %d body %s", status, raw)
	}
	patch = decodeApproval(t, raw)
	if patch.Title != "Only a title" || patch.ApprovalMode != "ask" {
		t.Fatalf("PATCH title only response %+v", patch)
	}
	// A mode-only PATCH keeps the stored title.
	status, raw = server.patchJSON("/api/sessions/"+id, `{"approval_mode":"all_safe"}`)
	if status != http.StatusOK {
		t.Fatalf("PATCH mode only: status %d body %s", status, raw)
	}
	patch = decodeApproval(t, raw)
	if patch.Title != "Only a title" || patch.ApprovalMode != "all_safe" {
		t.Fatalf("PATCH mode only response %+v", patch)
	}

	// Invalid mode, empty body and unknown session are refused.
	if status, raw := server.patchJSON("/api/sessions/"+id, `{"approval_mode":"never"}`); status != http.StatusBadRequest {
		t.Fatalf("invalid mode: status %d body %s", status, raw)
	}
	if status, raw := server.patchJSON("/api/sessions/"+id, `{}`); status != http.StatusBadRequest {
		t.Fatalf("empty patch: status %d body %s", status, raw)
	}
	if status, raw := server.patchJSON("/api/sessions/missing", `{"approval_mode":"all_safe"}`); status != http.StatusNotFound {
		t.Fatalf("unknown session patch: status %d body %s", status, raw)
	}
}

// TestNewSessionInheritsProcessApprovalMode: a web session starts with the
// process default, so a server started in all_safe keeps that mode until the
// page changes the session row.
func TestNewSessionInheritsProcessApprovalMode(t *testing.T) {
	server := startApprovalServerMode(t, "all_safe",
		approvalPlan("write a", []string{"a.txt"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "a.txt", "content": "hello"}),
		testsupport.FinishCall(),
	)
	turnID, sessionID := server.postTurnIDs("write a", "act")
	stream := server.openEvents()
	defer stream.close()
	// The plan is auto-approved by the inherited mode: no question is asked.
	tail := stream.collectUntilClosed()
	assertNoQuestion(t, tail)
	assertTurnEnd(t, tail, 0, "finished")
	_ = turnID
	if mode := server.sessionApprovalMode(sessionID); mode != "all_safe" {
		t.Fatalf("new session approval_mode %q, want inherited all_safe", mode)
	}
}

// TestApproveAllPersistsSessionApprovalMode is the R3 core: approving a plan
// with approve_all stores all_safe on the session row, and a later turn with no
// explicit approval auto-approves the plan because of the stored mode.
func TestApproveAllPersistsSessionApprovalMode(t *testing.T) {
	writeTurn := func(summary, path, content string) []llm.Message {
		return []llm.Message{
			approvalPlan(summary, []string{path}, nil),
			approvalToolCall("w-"+path, "write_file", map[string]any{"path": path, "content": content}),
			testsupport.FinishCall(),
		}
	}
	replies := append(writeTurn("write a", "a.txt", "hello"), writeTurn("write b", "b.txt", "again")...)
	server := startApprovalServer(t, replies...)

	turnID, sessionID := server.postTurnIDs("write a", "")
	stream := server.openEvents()
	defer stream.close()
	plan, frames := nextQuestion(t, stream, "plan_approval")
	if !plan.choiceDecision("approve_all") {
		t.Fatalf("plan choices %+v, want approve_all offered", plan.Choices)
	}
	server.answerQuestion(turnID, plan.QuestionID, "approve_all")
	tail := stream.collectUntilClosed()
	assertTurnOrder(t, append(frames, tail...), 1)
	assertTurnEnd(t, tail, 0, "finished")

	if mode := server.sessionApprovalMode(sessionID); mode != "all_safe" {
		t.Fatalf("session approval_mode after approve_all %q, want all_safe", mode)
	}

	// The next turn has no approval in the body: the stored all_safe mode must
	// auto-approve the plan instead of asking again.
	_, sessionID = server.postTurnSessionBody(map[string]any{
		"text": "write b", "intent": "act", "session_id": sessionID,
	})
	stream2 := server.openEvents()
	defer stream2.close()
	tail2 := stream2.collectUntilClosed()
	assertNoQuestion(t, tail2)
	assertTurnEnd(t, tail2, 0, "finished")
	if files := server.projectFiles(); len(files) != 2 {
		t.Fatalf("project files after the stored-mode turn %v, want a.txt and b.txt", files)
	}
}

// TestExplicitTurnApprovalBeatsSessionMode: an explicit body approval still
// wins over the stored session mode: the stored all_safe would auto-approve the
// plan, but the turn body asks for "ask", so the plan question appears.
func TestExplicitTurnApprovalBeatsSessionMode(t *testing.T) {
	server := startApprovalServer(t,
		approvalPlan("write a", []string{"a.txt"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "a.txt", "content": "hello"}),
		testsupport.FinishCall(),
	)
	id := server.createSession("explicit turn mode")
	if status, raw := server.patchJSON("/api/sessions/"+id, `{"approval_mode":"all_safe"}`); status != http.StatusOK {
		t.Fatalf("PATCH all_safe: %d %s", status, raw)
	}

	turnID, sessionID := server.postTurnSessionBody(map[string]any{
		"text": "write a", "intent": "act", "session_id": id, "approval": "ask",
	})
	if sessionID != id {
		t.Fatalf("turn session %q, want %q", sessionID, id)
	}
	stream := server.openEvents()
	defer stream.close()
	plan, frames := nextQuestion(t, stream, "plan_approval")
	if plan.Kind != "plan_approval" {
		t.Fatalf("first question kind %q, want plan_approval", plan.Kind)
	}
	if len(frames) == 0 || frames[0].Type != "turn_started" {
		t.Fatalf("first frame %v, want turn_started first", frameTypes(frames))
	}

	// Stop the turn: the override has been proven by the question above and
	// the remaining questions belong to the follow-up behaviour, not to the
	// stored-mode default.
	server.cancelTurn(turnID)
	tail := stream.collectUntilClosed()
	assertTurnOrder(t, append(frames, tail...), 1)
	if code := lastExit(t, tail); code == 0 {
		t.Fatalf("cancelled turn finished with exit 0")
	}
}

// TestSessionAllSafeStillAsksSensitiveWrite: all_safe is an approval mode only;
// the code-running write question still always asks and does not change the
// stored mode.
func TestSessionAllSafeStillAsksSensitiveWrite(t *testing.T) {
	server := startApprovalServer(t, writeMakefileTurn()...)
	id := server.createSession("sensitive write mode")
	if status, raw := server.patchJSON("/api/sessions/"+id, `{"approval_mode":"all_safe"}`); status != http.StatusOK {
		t.Fatalf("PATCH all_safe: %d %s", status, raw)
	}

	turnID, sessionID := server.postTurnSessionBody(map[string]any{"text": "write a Makefile", "session_id": id})
	if sessionID != id {
		t.Fatalf("turn session %q, want %q", sessionID, id)
	}
	stream := server.openEvents()
	defer stream.close()
	sensitive, frames := nextQuestion(t, stream, "sensitive_write")
	if sensitive.choiceDecision("approve_all") {
		t.Fatalf("sensitive_write choices %+v must not offer approve_all", sensitive.Choices)
	}
	server.answerQuestion(turnID, sensitive.QuestionID, "reject")
	tail := stream.collectUntilClosed()
	assertTurnOrder(t, append(frames, tail...), 1)
	assertTurnEnd(t, tail, 6, "refused")
	assertNoFile(t, server, "Makefile")
	if mode := server.sessionApprovalMode(id); mode != "all_safe" {
		t.Fatalf("sensitive_write changed the session mode to %q", mode)
	}
}

// TestRemoteConfirmDoesNotChangeSessionMode: the remote-model confirmation is
// not a plan or per-action confirmation, so approving it never stores a mode.
func TestRemoteConfirmDoesNotChangeSessionMode(t *testing.T) {
	server := startRemoteApprovalServer(t, true, testsupport.ContentMessage("remote answer"))
	turnID, sessionID := server.postTurnIDs("hello", "")
	stream := server.openEvents()
	defer stream.close()
	question, _ := nextQuestion(t, stream, "remote_confirm")
	server.answerQuestion(turnID, question.QuestionID, "yes")
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	if mode := server.sessionApprovalMode(sessionID); mode != "ask" {
		t.Fatalf("remote_confirm changed the session mode to %q", mode)
	}
}

// startRemoteAllSafeServer is the remote-model server of approval_remote_test
// started with the page all_safe mode, so R3 can prove the consent question is
// still asked.
func startRemoteAllSafeServer(t *testing.T, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSite(t, "all_safe", approvalAnswerDecision, func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
		u, err := url.Parse(profile.MainEndpoint())
		if err != nil {
			t.Fatal(err)
		}
		remote := "http://0.0.0.0:" + u.Port() + "/v1"
		if !config.URLIsRemote(remote) {
			t.Fatalf("test endpoint %q is not classified remote", remote)
		}
		profile.SetMain(remote, "test", false)
		profile.Privacy.AllowRemote = true
		var askMu sync.Mutex
		var activeAsk interaction.Interactor
		runtime := corestate.New(corestate.Options{
			RemotePrompt: func(host string) (bool, error) {
				askMu.Lock()
				ask := activeAsk
				askMu.Unlock()
				return web.RemotePrompt(ask)(host)
			},
			RemoteInteractive: func() bool { return true },
		})
		return app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
			Runtime: runtime, Version: "test", CWD: projectDir,
			SetAsk: func(ask interaction.Interactor) {
				askMu.Lock()
				activeAsk = ask
				askMu.Unlock()
			},
		})
	}, replies...)
}

// TestAllSafeStillAsksRemoteConfirm is the T-reported never-auto leak: the page
// all_safe mode used to auto-approve the remote-model consent through the legacy
// policy. The consent question must reach the page even in all_safe mode.
func TestAllSafeStillAsksRemoteConfirm(t *testing.T) {
	server := startRemoteAllSafeServer(t, testsupport.ContentMessage("remote answer"))
	turnID := server.postTurn("hello", "")
	stream := server.openEvents()
	defer stream.close()
	question, frames := nextQuestion(t, stream, "remote_confirm")
	if !question.choiceDecision("yes") || !question.choiceDecision("no") {
		t.Fatalf("remote_confirm choices %+v, want yes and no", question.Choices)
	}
	server.answerQuestion(turnID, question.QuestionID, "yes")
	tail := stream.collectUntilClosed()
	assertTurnOrder(t, append(frames, tail...), 1)
	assertTurnEnd(t, tail, 0, "finished")
}
