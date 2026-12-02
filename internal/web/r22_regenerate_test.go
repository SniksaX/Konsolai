package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// WEB-22 Track T: the R2 regenerate contract, written from docs/web-api.md and
// kept tolerant until S3 merges. Every test first probes the route: the current
// mux answers an unmounted /api/sessions/{id}/regenerate with the plain-text
// 404 from http.NotFound, while a mounted route always answers the JSON error
// contract, so a plain-text 404 skips the test with a clear reason. Once S3 is
// merged the probe passes and the assertions run.
//
// The helpers r22Do/r22JSON/r22SeedSession are shared by the approval-mode and
// active-turn files in this package.

// r22Do sends one request through the real page browser (cookie jar; the
// browser transport adds the loopback Origin to every non-GET request) and
// returns the status, content type and body.
func r22Do(t *testing.T, server *approvalServer, method, target string, body []byte) (int, string, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, server.base+target, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), raw
}

// r22JSON decodes one JSON object body.
func r22JSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode JSON %q: %v", raw, err)
	}
	return out
}

// r22SkipWhenPlain404 skips a test whose S3 route is not mounted yet. A mounted
// route answers JSON for every error; the unmounted mux path answers the
// plain-text 404 from http.NotFound.
func r22SkipWhenPlain404(t *testing.T, status int, contentType string, route string) {
	t.Helper()
	if status == http.StatusNotFound && !strings.Contains(contentType, "application/json") {
		t.Skipf("S3 route %s is not merged into the running dev server yet (plain-text 404)", route)
	}
}

// r22SeedSession creates one stored session in the server's project through the
// session service.
func r22SeedSession(t *testing.T, server *approvalServer, title string) string {
	t.Helper()
	id, err := server.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: approvalProfile("http://127.0.0.1:1/v1").Name,
		CWD:     server.projectDir, Mode: "answer", Model: "test", Title: title,
	})
	if err != nil {
		t.Fatalf("seed session %q: %v", title, err)
	}
	return id
}

// r22Append stores one message on a seeded session.
func r22Append(t *testing.T, server *approvalServer, sessionID, role, content string) {
	t.Helper()
	ctx := context.Background()
	seq, err := server.sessions.NextSeq(ctx, sessionID)
	if err != nil {
		t.Fatalf("next seq: %v", err)
	}
	if err := server.sessions.AppendMessage(ctx, sessionID, seq, store.Message{Role: role, Content: content, CWD: server.projectDir}); err != nil {
		t.Fatalf("append %s message: %v", role, err)
	}
}

// r22SeedAnsweredSession stores one answered turn (a user question and an
// assistant answer) and returns the session id.
func r22SeedAnsweredSession(t *testing.T, server *approvalServer, question, answer string) string {
	t.Helper()
	id := r22SeedSession(t, server, "Regenerate this answer")
	r22Append(t, server, id, "user", question)
	r22Append(t, server, id, "assistant", answer)
	return id
}

// r22StoredMessages reads the stored message roles and contents of one session.
func r22StoredMessages(t *testing.T, server *approvalServer, sessionID string) []store.Message {
	t.Helper()
	messages, err := server.sessions.LoadMessages(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("load messages: %v", err)
	}
	return messages
}

// TestR22RegenerateInfoShape pins GET /api/sessions/{id}/regenerate: the shape,
// the last user message, the process idle flag, the 404 for an unknown session,
// the readable-but-not-regenerable empty session, and the GET-never-mutates rule.
func TestR22RegenerateInfoShape(t *testing.T) {
	server := startApprovalServer(t)
	id := r22SeedAnsweredSession(t, server, "replace this answer", "old answer")

	target := "/api/sessions/" + url.PathEscape(id) + "/regenerate"
	status, contentType, raw := r22Do(t, server, http.MethodGet, target, nil)
	r22SkipWhenPlain404(t, status, contentType, target)
	if status != http.StatusOK {
		t.Fatalf("GET regenerate info: %d %s", status, raw)
	}
	info := r22JSON(t, raw)
	if info["can_regenerate"] != true {
		t.Fatalf("can_regenerate %v (%s)", info["can_regenerate"], raw)
	}
	if info["running"] != false {
		t.Fatalf("running %v (%s)", info["running"], raw)
	}
	if info["last_user_message"] != "replace this answer" {
		t.Fatalf("last_user_message %v (%s)", info["last_user_message"], raw)
	}
	if info["files_changed"] != float64(0) {
		t.Fatalf("files_changed %v (%s)", info["files_changed"], raw)
	}

	// GET never mutates.
	if messages := r22StoredMessages(t, server, id); len(messages) != 2 {
		t.Fatalf("regenerate info changed the messages: %+v", messages)
	}

	// Unknown session is the JSON 404.
	status, _, raw = r22Do(t, server, http.MethodGet, "/api/sessions/no-such-session/regenerate", nil)
	if status != http.StatusNotFound {
		t.Fatalf("unknown session info: %d %s", status, raw)
	}
	if code := r22JSON(t, raw)["error"].(map[string]any)["code"]; code != "not_found" {
		t.Fatalf("unknown session code %v (%s)", code, raw)
	}

	// A stored session without a user message is readable but not regenerable.
	empty := r22SeedSession(t, server, "Empty session")
	status, _, raw = r22Do(t, server, http.MethodGet, "/api/sessions/"+url.PathEscape(empty)+"/regenerate", nil)
	if status != http.StatusOK {
		t.Fatalf("empty session info: %d %s", status, raw)
	}
	if r22JSON(t, raw)["can_regenerate"] != false {
		t.Fatalf("empty session can_regenerate %s", raw)
	}
}

// TestR22RegenerateReplacesTheAnswer pins POST /api/sessions/{id}/regenerate:
// it starts a turn that reuses the stored user row (no duplicate), deletes the
// old answer tail, and returns the documented ids.
func TestR22RegenerateReplacesTheAnswer(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision, testsupport.ContentMessage("regenerated answer"))
	id := r22SeedAnsweredSession(t, server, "replace this answer", "old answer")

	target := "/api/sessions/" + url.PathEscape(id) + "/regenerate"
	// Route probe first, so an unmerged S3 skips before any turn starts.
	status, contentType, raw := r22Do(t, server, http.MethodGet, target, nil)
	r22SkipWhenPlain404(t, status, contentType, target)
	if status != http.StatusOK {
		t.Fatalf("GET regenerate info: %d %s", status, raw)
	}

	status, _, raw = r22Do(t, server, http.MethodPost, target, []byte(`{"undo_files":false}`))
	if status != http.StatusCreated {
		t.Fatalf("POST regenerate: %d %s", status, raw)
	}
	created := r22JSON(t, raw)
	turnID, _ := created["turn_id"].(string)
	sessionID, _ := created["session_id"].(string)
	if turnID == "" || sessionID != id {
		t.Fatalf("POST regenerate ids turn=%q session=%q want session %q (%s)", turnID, sessionID, id, raw)
	}
	stream := server.openEvents()
	_ = stream.collectUntilClosed()
	stream.close()

	messages := r22StoredMessages(t, server, id)
	users := 0
	var userText string
	for _, message := range messages {
		if message.Role == "user" {
			users++
			userText = message.Content
		}
	}
	if users != 1 || userText != "replace this answer" {
		t.Fatalf("the reused user row is wrong: users=%d text=%q messages=%+v", users, userText, messages)
	}
	joined := ""
	for _, message := range messages {
		joined += message.Content + "\n"
	}
	if strings.Contains(joined, "old answer") {
		t.Fatalf("the old assistant answer survived the regenerate: %+v", messages)
	}
	if !strings.Contains(joined, "regenerated answer") {
		t.Fatalf("the regenerated answer is missing: %+v", messages)
	}
}

// TestR22RegenerateKeepsFilesUnlessUndo pins the undo_files flag: no POST leaves
// the files untouched, undo_files=false keeps them, and undo_files=true runs the
// undo machinery before the tail is deleted.
func TestR22RegenerateKeepsFilesUnlessUndo(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision, testsupport.ContentMessage("regenerated answer"))
	id := server.createSession("keep the files")
	server.seedConversation(id)
	generated := filepath.Join(server.projectDir, "notes.txt")
	target := "/api/sessions/" + url.PathEscape(id) + "/regenerate"
	status, contentType, raw := r22Do(t, server, http.MethodGet, target, nil)
	r22SkipWhenPlain404(t, status, contentType, target)
	if status != http.StatusOK {
		t.Fatalf("GET regenerate info: %d %s", status, raw)
	}
	if filesChanged := r22JSON(t, raw)["files_changed"]; filesChanged != float64(1) {
		t.Fatalf("files_changed %v, want 1 (%s)", filesChanged, raw)
	}

	// The page asks first; cancelling means no POST and the file must stay.
	if _, err := os.Stat(generated); err != nil {
		t.Fatalf("GET info touched the generated file: %v", err)
	}

	// undo_files=false keeps the files.
	status, _, raw = r22Do(t, server, http.MethodPost, target, []byte(`{"undo_files":false}`))
	if status != http.StatusCreated {
		t.Fatalf("POST regenerate keep: %d %s", status, raw)
	}
	created := r22JSON(t, raw)
	turnID, _ := created["turn_id"].(string)
	if turnID != "" {
		stream := server.openEvents()
		_ = stream.collectUntilClosed()
		stream.close()
	}
	content, err := os.ReadFile(generated)
	if err != nil || string(content) != "new content" {
		t.Fatalf("undo_files=false changed notes.txt: %q err=%v", content, err)
	}

	// undo_files=true runs the undo machinery before the tail is deleted; use a
	// fresh session because the keep flow above already deleted its tail rows.
	undoServer := startRegenerateServer(t, approvalAnswerDecision, testsupport.ContentMessage("regenerated answer"))
	undoID := undoServer.createSession("undo the files")
	undoServer.seedConversation(undoID)
	undoTarget := "/api/sessions/" + url.PathEscape(undoID) + "/regenerate"
	status, _, raw = r22Do(t, undoServer, http.MethodPost, undoTarget, []byte(`{"undo_files":true}`))
	if status != http.StatusCreated {
		t.Fatalf("POST regenerate undo: %d %s", status, raw)
	}
	created = r22JSON(t, raw)
	if created["session_id"] != undoID {
		t.Fatalf("undo session %v (%s)", created["session_id"], raw)
	}
	undoStream := undoServer.openEvents()
	_ = undoStream.collectUntilClosed()
	undoStream.close()
	content, err = os.ReadFile(filepath.Join(undoServer.projectDir, "notes.txt"))
	if err != nil || string(content) != "old content" {
		t.Fatalf("undo_files=true did not restore notes.txt: %q err=%v", content, err)
	}
	undoMessages := r22StoredMessages(t, undoServer, undoID)
	if len(undoMessages) != 4 || undoMessages[len(undoMessages)-1].Content != "regenerated answer" {
		t.Fatalf("messages after undo regenerate %+v", undoMessages)
	}
}

// TestR22RegenerateErrors pins the POST refusals: a bad body, a session with no
// stored user message and a process-busy turn are refused without a new turn.
func TestR22RegenerateErrors(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision, testsupport.ContentMessage("held"))
	empty := r22SeedSession(t, server, "No user message")
	target := "/api/sessions/" + url.PathEscape(empty) + "/regenerate"
	status, contentType, raw := r22Do(t, server, http.MethodGet, target, nil)
	r22SkipWhenPlain404(t, status, contentType, target)
	if status != http.StatusOK {
		t.Fatalf("GET regenerate info: %d %s", status, raw)
	}

	// A malformed body is a plain 400 bad_request.
	status, _, raw = r22Do(t, server, http.MethodPost, target, []byte(`{not json`))
	if status != http.StatusBadRequest {
		t.Fatalf("bad regenerate body: %d %s", status, raw)
	}
	if code, _ := r22JSON(t, raw)["error"].(map[string]any)["code"].(string); code != "bad_request" {
		t.Fatalf("bad regenerate body code %q (%s)", code, raw)
	}

	// A session with no last user message cannot be regenerated.
	status, _, raw = r22Do(t, server, http.MethodPost, target, []byte(`{"undo_files":false}`))
	if status != http.StatusNotFound {
		t.Fatalf("regenerate without a user message: %d %s", status, raw)
	}
	if code, _ := r22JSON(t, raw)["error"].(map[string]any)["code"].(string); code != "not_found" {
		t.Fatalf("regenerate without a user message code %q (%s)", code, raw)
	}

	// A running turn in the SAME session blocks the destructive regenerate
	// before any deletion (another session's turn would not block it: turns are
	// per session and the process cap is what limits concurrency).
	claimed := r22SeedAnsweredSession(t, server, "target question", "target answer")
	release := make(chan struct{})
	server.provider.HoldNextReply(release)
	heldStatus, heldRaw, heldTurn, _ := postTurnBody(t, server, map[string]any{"text": "held turn", "session_id": claimed})
	if heldStatus != http.StatusCreated {
		t.Fatalf("held turn in the claimed session: %d %s", heldStatus, heldRaw)
	}
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	r22WaitForTurn(t, server, heldTurn, 5*time.Second)
	status, _, raw = r22Do(t, server, http.MethodPost, "/api/sessions/"+url.PathEscape(claimed)+"/regenerate", []byte(`{}`))
	if status != http.StatusConflict {
		t.Fatalf("regenerate while a turn runs: %d %s", status, raw)
	}
	if code, _ := r22JSON(t, raw)["error"].(map[string]any)["code"].(string); code != "busy" {
		t.Fatalf("regenerate while a turn runs code %q (%s)", code, raw)
	}
	if message, _ := r22JSON(t, raw)["error"].(map[string]any)["message"].(string); message != "a turn is running in this session; stop it first" {
		t.Fatalf("regenerate busy message %q", message)
	}
}

// r22WaitForTurn waits (deadline-bounded) until GET /api/turns/active reports
// the turn as running or the process busy in the current contract.
func r22WaitForTurn(t *testing.T, server *approvalServer, turnID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		status, _, raw := r22Do(t, server, http.MethodGet, "/api/turns/active", nil)
		if status == http.StatusOK && (len(raw) == 0 || strings.Contains(string(raw), turnID)) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("turn %s never became active (last %d %s)", turnID, status, raw)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// r22WaitIdle waits (deadline-bounded) until GET /api/turns/active reports the
// process idle.
func r22WaitIdle(t *testing.T, server *approvalServer, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		status, _, raw := r22Do(t, server, http.MethodGet, "/api/turns/active", nil)
		idle := status == http.StatusNoContent
		if status == http.StatusOK {
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			turns, _ := body["turns"].([]any)
			idle = turns != nil && len(turns) == 0
		}
		if idle {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the process never became idle (last %d %s)", status, raw)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
