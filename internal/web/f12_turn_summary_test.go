package web_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// startFinishStoringServer builds the real web server with the session service
// ALSO wired into the turn recorder (memory.NewGuardService), so the stored
// messages and actions of a turn are exactly what the page reads back. The
// shared startApprovalServer leaves the recorder on a nil service, which is fine
// for stream-only tests but stores nothing.
func startFinishStoringServer(t *testing.T, decision string, replies ...llm.Message) *approvalServer {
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
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test",
		History: "not-saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		StartTurn: startTurn,
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, h.URL)
	return &approvalServer{t: t, base: h.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider, sessions: svc}
}

// finishCallMessage script one assistant finish call body.
func finishCallMessage(summary string) map[string]any {
	return map[string]any{"summary": summary}
}

// TestCompletedTurnStoresFinishSummaryNotSynthetic is the F12 proof through the
// real web chain: a completed turn's stored messages contain no synthetic
// "not executed: turn ended" content, the finish tool reply carries the real
// summary (so the stored tool-calls group stays loadable), and the summary is
// also the final assistant message the page renders in full markdown.
func TestCompletedTurnStoresFinishSummaryNotSynthetic(t *testing.T) {
	summary := "# Done\n\nAll **good**: `go test ./...` passes.\n\n- one\n- two\n"
	body, _ := json.Marshal(finishCallMessage(summary))
	server := startFinishStoringServer(t, approvalActDecision,
		testsupport.Assistant(testsupport.ToolCall("finish-1", "finish", string(body))))
	_, sessionID := server.postTurnIDs("do the thing", "act")
	stream := server.openEvents()
	defer stream.close()
	stream.collectUntilClosed()

	detail := server.sessionDetail(sessionID)
	messages := detailMessages(t, detail)
	if len(messages) == 0 {
		t.Fatal("the completed turn stored no messages")
	}
	var finishReply map[string]any
	var assistantAnswer map[string]any
	for _, message := range messages {
		content, _ := message["content"].(string)
		if strings.Contains(content, "not executed: turn ended") {
			t.Fatalf("the page detail carries the synthetic finish reply: %q", content)
		}
		if message["role"] == "tool" && message["tool_call_id"] == "finish-1" {
			finishReply = message
		}
		if message["role"] == "assistant" && strings.TrimSpace(content) == strings.TrimSpace(summary) {
			assistantAnswer = message
		}
	}
	if finishReply == nil {
		t.Fatal("the stored history has no finish tool reply (the tool_calls group is dangling)")
	}
	if finishReply["content"] != summary {
		t.Fatalf("finish tool reply %q, want the real summary", finishReply["content"])
	}
	if assistantAnswer == nil {
		t.Fatal("no assistant message carries the finish summary as the answer text")
	}
	last := messages[len(messages)-1]
	if last["role"] != "assistant" || last["content"] != summary {
		t.Fatalf("last stored message %v, want the summary as the final assistant content", last["role"])
	}
	if assistantAnswer["content_truncated"] == true {
		t.Fatal("the assistant answer is truncated in the page detail")
	}
	if html, _ := assistantAnswer["html"].(string); strings.TrimSpace(html) == "" {
		t.Fatal("the page detail has no rendered markdown for the finish summary")
	}
}

// TestCompletedTurnStoresLongFinishSummaryWhole proves the answer text is not
// capped by the tool-content display cap: an 8 KiB+ finish summary reaches the
// page detail whole as the final assistant message (the finish tool reply, a
// tool row, may carry the API cap marker).
func TestCompletedTurnStoresLongFinishSummaryWhole(t *testing.T) {
	summary := "# Turn summary\n\n" + strings.Repeat("- item with **bold** and `code`\n", 400)
	body, _ := json.Marshal(finishCallMessage(summary))
	server := startFinishStoringServer(t, approvalActDecision,
		testsupport.Assistant(testsupport.ToolCall("finish-1", "finish", string(body))))
	_, sessionID := server.postTurnIDs("do the thing", "act")
	stream := server.openEvents()
	defer stream.close()
	stream.collectUntilClosed()

	detail := server.sessionDetail(sessionID)
	messages := detailMessages(t, detail)
	var assistantAnswer map[string]any
	for _, message := range messages {
		if message["role"] == "assistant" && message["content"] == summary {
			assistantAnswer = message
		}
	}
	if assistantAnswer == nil {
		t.Fatalf("the long finish summary is not the final assistant content (%d messages)", len(messages))
	}
	if len(summary) <= 8192 {
		t.Fatalf("the test summary is only %d bytes", len(summary))
	}
	if assistantAnswer["content_truncated"] == true {
		t.Fatal("the long assistant answer is marked truncated")
	}
}

// detailMessages narrows the messages array of one session detail body.
func detailMessages(t *testing.T, detail map[string]any) []map[string]any {
	t.Helper()
	raw, ok := detail["messages"].([]any)
	if !ok {
		t.Fatalf("session detail has no messages array: %v", detail)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		message, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("session message is not an object: %v", entry)
		}
		out = append(out, message)
	}
	return out
}

// postTurnInSession posts one turn that continues a stored session.
func postTurnInSession(t *testing.T, server *approvalServer, text, intent, sessionID string) (string, string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"text": text, "intent": intent, "session_id": sessionID})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.browser.Post(server.base+"/api/turns", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("continue turn: status %d", resp.StatusCode)
	}
	var created struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	return created.TurnID, created.SessionID
}

// TestFinishedTurnHistoryStaysLoadableForTheNextTurn proves the stored pairing
// is valid for future model history: a second turn in the same session sends the
// core the first turn's assistant finish call, its real summary tool reply and
// the final assistant answer, and never the synthetic "not executed" content.
func TestFinishedTurnHistoryStaysLoadableForTheNextTurn(t *testing.T) {
	summary := "# Done\n\n- the answer **here**\n"
	body, _ := json.Marshal(finishCallMessage(summary))
	server := startFinishStoringServer(t, approvalActDecision,
		testsupport.Assistant(testsupport.ToolCall("finish-1", "finish", string(body))),
		testsupport.ContentMessage("second answer"))
	_, sessionID := server.postTurnIDs("first turn", "act")
	firstStream := server.openEvents()
	firstStream.collectUntilClosed()
	firstStream.close()

	postTurnInSession(t, server, "second turn", "act", sessionID)
	stream := server.openEvents()
	defer stream.close()
	stream.collectUntilClosed()

	chats := server.provider.ChatRequests()
	if len(chats) < 2 {
		t.Fatalf("%d model requests, want at least the second turn", len(chats))
	}
	last := chats[len(chats)-1]
	var finishReply *llm.Message
	var answer *llm.Message
	for index := range last {
		message := &last[index]
		if message.Role == llm.RoleTool && message.ToolCallID == "finish-1" {
			finishReply = message
		}
		if message.Role == llm.RoleAssistant && strings.TrimSpace(message.Content) == strings.TrimSpace(summary) {
			answer = message
		}
		if strings.Contains(message.Content, "not executed: turn ended") {
			t.Fatalf("the continued history sent the synthetic reply: %q", message.Content)
		}
	}
	if finishReply == nil || finishReply.Content != summary {
		t.Fatalf("the continued history has no valid finish tool reply: %+v", finishReply)
	}
	if answer == nil {
		t.Fatal("the continued history has no assistant answer message")
	}
}
