package web_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// The R2 regenerate contract: GET /api/sessions/{id}/regenerate reports whether
// the session can be regenerated, POST starts a new turn that reuses the stored
// user row (no second user row), deletes the old answer's transcript tail and,
// only when asked, undoes the files the last answer changed.

// regenerateInfo is the documented GET body.
type regenerateInfo struct {
	CanRegenerate   bool   `json:"can_regenerate"`
	Running         bool   `json:"running"`
	LastUserMessage string `json:"last_user_message"`
	FilesChanged    int    `json:"files_changed"`
}

// getRegenerateInfo calls the GET route.
func (a *approvalServer) getRegenerateInfo(id string) (int, regenerateInfo, []byte) {
	a.t.Helper()
	status, raw := a.getRaw("/api/sessions/" + id + "/regenerate")
	var out regenerateInfo
	if status == http.StatusOK {
		if err := json.Unmarshal(raw, &out); err != nil {
			a.t.Fatalf("decode regenerate info: %v (body %s)", err, raw)
		}
	}
	return status, out, raw
}

// postRegenerate calls the POST route with one raw body and returns the status
// and decoded turn/session ids when it started a turn.
func (a *approvalServer) postRegenerate(id, body string) (int, string, string, []byte) {
	a.t.Helper()
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/sessions/"+id+"/regenerate", bytes.NewReader([]byte(body)))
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
	if resp.StatusCode != http.StatusCreated {
		return resp.StatusCode, "", "", raw
	}
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("decode regenerate: %v (body %s)", err, raw)
	}
	return resp.StatusCode, out.TurnID, out.SessionID, raw
}

// appendStoredMessage appends one stored message to a session and returns its seq.
func (a *approvalServer) appendStoredMessage(id, role, content string) int {
	a.t.Helper()
	seq, err := a.sessions.NextSeq(context.Background(), id)
	if err != nil {
		a.t.Fatalf("next seq: %v", err)
	}
	if err := a.sessions.AppendMessage(context.Background(), id, seq, store.Message{Role: role, Content: content, CWD: a.projectDir}); err != nil {
		a.t.Fatalf("append message: %v", err)
	}
	return seq
}

// recordStoredFileChange records one file change row and returns its seq.
func (a *approvalServer) recordStoredFileChange(id, path string, existed bool, before []byte, afterHash, diff string) int {
	a.t.Helper()
	seq, err := a.sessions.NextSeq(context.Background(), id)
	if err != nil {
		a.t.Fatalf("next seq: %v", err)
	}
	if err := a.sessions.RecordFileChange(context.Background(), store.FileChangeIn{
		SessionID: id, Seq: seq, Path: path, ExistedBefore: existed, Before: before, AfterHash: afterHash, Diff: diff,
	}); err != nil {
		a.t.Fatalf("record file change: %v", err)
	}
	return seq
}

// seedConversation stores one finished exchange with a tail: user, assistant,
// a second user and a second assistant, plus an action and one file change.
func (a *approvalServer) seedConversation(id string) {
	a.t.Helper()
	a.appendStoredMessage(id, "user", "first question")
	a.appendStoredMessage(id, "assistant", "first answer")
	a.appendStoredMessage(id, "user", "second question")
	a.appendStoredMessage(id, "assistant", "second answer")
	seq, err := a.sessions.NextSeq(context.Background(), id)
	if err != nil {
		a.t.Fatal(err)
	}
	if err := a.sessions.RecordAction(context.Background(), store.ActionIn{
		SessionID: id, Seq: seq, Tool: "write_file", Args: []byte(`{"path":"notes.txt"}`),
		Kind: "write", Decision: "approved", Output: "wrote notes.txt",
	}); err != nil {
		a.t.Fatalf("record action: %v", err)
	}
	content := []byte("new content")
	if err := os.WriteFile(filepath.Join(a.projectDir, "notes.txt"), content, 0o644); err != nil {
		a.t.Fatalf("write notes.txt: %v", err)
	}
	a.recordStoredFileChange(id, "notes.txt", true, []byte("old content"), sha256Hex(content), "--- a/notes.txt\n+++ b/notes.txt\n")
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// startRegenerateServer is the real web chain whose runner records into the
// same in-memory session service the routes serve: the regenerate transcript
// reads must see the turn writes. The stock approval helper uses a guard with
// no service, which is enough for approval frames but not for a stored
// transcript.
func startRegenerateServer(t *testing.T, decision string, replies ...llm.Message) *approvalServer {
	t.Helper()
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	client, provider, endpoint := testsupport.NewProvider(t, decision, replies...)
	profile := approvalProfile(endpoint)
	svc := session.NewMemory(session.MemoryOptions{})
	runtime := corestate.New(corestate.Options{})
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
		Runtime: runtime, Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test", History: "not-saved",
		Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}}, StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, h.URL)
	return &approvalServer{t: t, base: h.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider, sessions: svc}
}

// TestRegenerateReplacesTheAnswer drives the whole flow: an answer turn is
// stored, the page regenerates it, and the transcript keeps exactly one user
// row while the assistant row is the new answer.
func TestRegenerateReplacesTheAnswer(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision,
		testsupport.ContentMessage("first answer"),
		testsupport.ContentMessage("regenerated answer"),
	)
	turnID, sessionID := server.postTurnIDs("hello", "")
	stream := server.openEvents()
	tail := stream.collectUntilClosed()
	stream.close()
	assertTurnEnd(t, tail, 0, "finished")
	_ = turnID

	status, info, raw := server.getRegenerateInfo(sessionID)
	if status != http.StatusOK {
		t.Fatalf("GET regenerate: status %d body %s", status, raw)
	}
	if !info.CanRegenerate || info.Running || info.LastUserMessage != "hello" || info.FilesChanged != 0 {
		t.Fatalf("regenerate info %+v", info)
	}

	status, regenTurnID, regenSessionID, raw := server.postRegenerate(sessionID, `{}`)
	if status != http.StatusCreated || regenTurnID == "" || regenSessionID != sessionID {
		t.Fatalf("POST regenerate: status %d session %q body %s", status, regenSessionID, raw)
	}
	stream2 := server.openEvents()
	tail2 := stream2.collectUntilClosed()
	stream2.close()
	assertNoQuestion(t, tail2)
	assertTurnEnd(t, tail2, 0, "finished")

	msgs, err := server.sessions.LoadMessages(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("load messages: %v", err)
	}
	users, assistants := 0, 0
	assistantContent := ""
	for _, m := range msgs {
		switch m.Role {
		case "user":
			users++
		case "assistant":
			assistants++
			assistantContent = m.Content
		}
	}
	if users != 1 || msgs[0].Content != "hello" {
		t.Fatalf("messages after regenerate %+v, want one user row", msgs)
	}
	if assistants != 1 || assistantContent != "regenerated answer" {
		t.Fatalf("assistant rows %+v, want the regenerated answer", msgs)
	}
}

// TestRegenerateNotFound covers the two 404s: an unknown session and a session
// with no user message to reuse.
func TestRegenerateNotFound(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision)
	if status, _, raw := server.getRegenerateInfo("missing"); status != http.StatusNotFound {
		t.Fatalf("GET unknown: status %d body %s", status, raw)
	}
	if status, _, _, raw := server.postRegenerate("missing", `{}`); status != http.StatusNotFound {
		t.Fatalf("POST unknown: status %d body %s", status, raw)
	}
	empty := server.createSession("no user yet")
	if status, _, _, raw := server.postRegenerate(empty, `{}`); status != http.StatusNotFound {
		t.Fatalf("POST empty session: status %d body %s", status, raw)
	}
	if status, info, raw := server.getRegenerateInfo(empty); status != http.StatusOK || info.CanRegenerate || info.LastUserMessage != "" {
		t.Fatalf("GET empty session: status %d info %+v body %s", status, info, raw)
	}
}

// TestRegenerateBadBody: the body must be a JSON object; anything else is 400.
func TestRegenerateBadBody(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision)
	id := server.createSession("bad body")
	server.appendStoredMessage(id, "user", "hello")
	for _, body := range []string{`{`, `[`, `{"undo_files":"yes"}`} {
		if status, _, _, raw := server.postRegenerate(id, body); status != http.StatusBadRequest {
			t.Fatalf("POST regenerate body %q: status %d body %s", body, status, raw)
		}
	}
}

// TestRegenerateRunning: the session's running turn blocks both routes with the
// documented 409 message, and nothing is deleted.
func TestRegenerateRunning(t *testing.T) {
	server := startRegenerateServer(t, approvalActDecision, writeMakefileTurn()...)
	turnID, sessionID := server.postTurnIDs("write a Makefile", "")
	stream := server.openEvents()
	defer stream.close()
	nextQuestion(t, stream, "plan_approval")

	before, _ := server.sessions.LoadMessages(context.Background(), sessionID)
	status, _, raw := server.getRegenerateInfo(sessionID)
	if status != http.StatusConflict || !strings.Contains(string(raw), "a turn is running in this session; stop it first") {
		t.Fatalf("GET running: status %d body %s", status, raw)
	}
	if status, _, _, raw := server.postRegenerate(sessionID, `{}`); status != http.StatusConflict {
		t.Fatalf("POST running: status %d body %s", status, raw)
	}
	after, _ := server.sessions.LoadMessages(context.Background(), sessionID)
	if len(before) != len(after) {
		t.Fatalf("409 changed the transcript: before %d after %d", len(before), len(after))
	}
	server.cancelTurn(turnID)
	stream.collectUntilClosed()
}

// TestRegenerateDeletesTailAndKeepsFiles: regenerate without undo_files deletes
// the old answer's messages, actions and file-change rows, keeps the files on
// disk, and appends the new answer.
func TestRegenerateDeletesTailAndKeepsFiles(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision, testsupport.ContentMessage("fresh answer"))
	id := server.createSession("tail")
	server.seedConversation(id)
	if status, info, raw := server.getRegenerateInfo(id); status != http.StatusOK || !info.CanRegenerate || info.FilesChanged != 1 || info.LastUserMessage != "second question" {
		t.Fatalf("GET info: status %d %+v body %s", status, info, raw)
	}

	status, _, sessionID, raw := server.postRegenerate(id, `{"undo_files":false}`)
	if status != http.StatusCreated || sessionID != id {
		t.Fatalf("POST regenerate: status %d session %q body %s", status, sessionID, raw)
	}
	stream := server.openEvents()
	tail := stream.collectUntilClosed()
	stream.close()
	assertTurnEnd(t, tail, 0, "finished")

	msgs, err := server.sessions.LoadMessages(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 || msgs[0].Content != "first question" || msgs[1].Content != "first answer" || msgs[2].Content != "second question" || msgs[3].Content != "fresh answer" {
		t.Fatalf("kept messages %+v, want the two earlier turns up to the last user row plus the new answer", msgs)
	}
	acts, _ := server.sessions.ListActions(context.Background(), id)
	if len(acts) != 0 {
		t.Fatalf("old actions survived: %+v", acts)
	}
	changes, _ := server.sessions.ListFileChanges(context.Background(), id)
	if len(changes) != 0 {
		t.Fatalf("old file changes survived: %+v", changes)
	}
	content, err := os.ReadFile(filepath.Join(server.projectDir, "notes.txt"))
	if err != nil || string(content) != "new content" {
		t.Fatalf("notes.txt %q err=%v, want kept content", content, err)
	}
}

// TestRegenerateUndoFiles: undo_files=true first reverts the last answer's file
// change with the /undo machinery, then replaces the answer; a file modified
// since refuses the undo with 400 and leaves the transcript intact.
func TestRegenerateUndoFiles(t *testing.T) {
	t.Run("undo restores the file", func(t *testing.T) {
		server := startRegenerateServer(t, approvalAnswerDecision, testsupport.ContentMessage("fresh answer"))
		id := server.createSession("undo")
		server.seedConversation(id)
		status, _, sessionID, raw := server.postRegenerate(id, `{"undo_files":true}`)
		if status != http.StatusCreated || sessionID != id {
			t.Fatalf("POST regenerate: status %d body %s", status, raw)
		}
		stream := server.openEvents()
		tail := stream.collectUntilClosed()
		stream.close()
		assertTurnEnd(t, tail, 0, "finished")
		content, err := os.ReadFile(filepath.Join(server.projectDir, "notes.txt"))
		if err != nil || string(content) != "old content" {
			t.Fatalf("notes.txt %q err=%v, want the before content", content, err)
		}
		msgs, _ := server.sessions.LoadMessages(context.Background(), id)
		if len(msgs) != 4 || msgs[len(msgs)-1].Content != "fresh answer" {
			t.Fatalf("messages after undo regenerate %+v", msgs)
		}
	})

	t.Run("a modified file refuses the undo", func(t *testing.T) {
		server := startRegenerateServer(t, approvalAnswerDecision)
		id := server.createSession("undo refused")
		server.seedConversation(id)
		if err := os.WriteFile(filepath.Join(server.projectDir, "notes.txt"), []byte("modified by hand"), 0o644); err != nil {
			t.Fatal(err)
		}
		if status, _, _, raw := server.postRegenerate(id, `{"undo_files":true}`); status != http.StatusBadRequest {
			t.Fatalf("POST regenerate modified file: status %d body %s", status, raw)
		}
		msgs, _ := server.sessions.LoadMessages(context.Background(), id)
		if len(msgs) != 4 {
			t.Fatalf("refused undo changed the transcript: %+v", msgs)
		}
		content, _ := os.ReadFile(filepath.Join(server.projectDir, "notes.txt"))
		if string(content) != "modified by hand" {
			t.Fatalf("refused undo changed the file to %q", content)
		}
	})
}

// TestRegenerateProcessCap proves the manager's cap check runs before the
// destructive step: at the cap the regenerate answers the documented 429 (plus
// Retry-After) and the stored transcript is untouched.
func TestRegenerateProcessCap(t *testing.T) {
	replies := make([]llm.Message, 0, web.DefaultMaxTurns)
	for i := 0; i < web.DefaultMaxTurns; i++ {
		replies = append(replies, approvalPlan("write a", []string{"a.txt"}, nil))
	}
	server := startRegenerateServer(t, approvalActDecision, replies...)
	target := server.createSession("idle target")
	server.appendStoredMessage(target, "user", "keep me")

	turnIDs := make([]string, 0, web.DefaultMaxTurns)
	for i := 0; i < web.DefaultMaxTurns; i++ {
		turnID, _ := server.postTurnIDs("write a", "")
		turnIDs = append(turnIDs, turnID)
		deadline := time.Now().Add(5 * time.Second)
		for len(server.getActiveTurns()) != i+1 {
			if time.Now().After(deadline) {
				t.Fatalf("active turns did not reach %d", i+1)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}

	req, err := http.NewRequest(http.MethodPost, server.base+"/api/sessions/"+target+"/regenerate", bytes.NewReader([]byte(`{"undo_files":true}`)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("POST regenerate at cap: status %d body %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After %q, want 1", got)
	}
	if msg := string(body); !strings.Contains(msg, "too many turns are running in this process") || !strings.Contains(msg, "stop one first") {
		t.Fatalf("cap message %s", msg)
	}
	msgs, _ := server.sessions.LoadMessages(context.Background(), target)
	if len(msgs) != 1 {
		t.Fatalf("cap refusal changed the transcript: %+v", msgs)
	}
	if _, _, raw := server.getRegenerateInfo(target); len(raw) == 0 {
		t.Fatal("regenerate info empty after cap refusal")
	}

	for _, id := range turnIDs {
		server.cancelTurn(id)
	}
}
