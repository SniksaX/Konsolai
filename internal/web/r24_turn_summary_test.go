package web_test

// WEB-24 Track T: the turn end summary contract (F12). A COMPLETED turn must not
// store the synthetic "not executed: turn ended" tool reply; the agent's finish
// summary is stored once, in full (multi-line markdown preserved) and appears
// exactly once in the session-detail JSON. An interrupted turn stays
// distinguishable: aborted status, exit 130, and it may carry the synthetic
// reply because the call really never ran. The checks skip with a clear reason
// until Track F merges the fix.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// r24FinishSummary is one multi-line finish summary; the markdown list must
// survive in full.
const r24FinishSummary = "Built the shop.\n\n- wrote main.go\n- tests pass"

// r24SummaryReplies is the scripted build turn that ends with a real finish
// summary: a plan, one normal write and the finish call.
func r24SummaryReplies() []llm.Message {
	finishArgs, err := json.Marshal(map[string]string{"summary": r24FinishSummary})
	if err != nil {
		panic(err)
	}
	return []llm.Message{
		approvalPlan("build the shop", []string{"main.go"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "main.go", "content": "package main\n"}),
		testsupport.Assistant(testsupport.ToolCall("finish-1", "finish", string(finishArgs))),
	}
}

// r24SessionDetailMessages decodes the messages of one session detail body.
func r24SessionDetailMessages(t *testing.T, server *approvalServer, sessionID string) []map[string]any {
	t.Helper()
	detail := server.sessionDetail(sessionID)
	raw, err := json.Marshal(detail["messages"])
	if err != nil {
		t.Fatalf("encode messages: %v", err)
	}
	var messages []map[string]any
	if err := json.Unmarshal(raw, &messages); err != nil {
		t.Fatalf("decode messages: %v", err)
	}
	return messages
}

// r24AssertCompletedSummary checks the stored session of a completed turn
// against the merged F12 shape: the finish tool reply carries the real summary
// (so the tool_calls group stays loadable) and the summary is also the final
// assistant message with rendered markdown; the synthetic "not executed: turn
// ended" row never appears.
func r24AssertCompletedSummary(t *testing.T, server *approvalServer, sessionID string) {
	t.Helper()
	messages := r24SessionDetailMessages(t, server, sessionID)
	if len(messages) == 0 {
		t.Fatal("the completed turn stored no messages")
	}
	var finishReply map[string]any
	var summaryRows int
	var summaryAssistant map[string]any
	for _, message := range messages {
		content, _ := message["content"].(string)
		if strings.Contains(content, llm.MissingToolReply) {
			t.Fatalf("the completed turn stored the synthetic finish reply: %q", content)
		}
		if strings.Contains(content, "Built the shop.") {
			summaryRows++
			if !strings.Contains(content, "- wrote main.go") || !strings.Contains(content, "- tests pass") {
				t.Fatalf("the stored finish summary is not full: %q", content)
			}
			if strings.Contains(content, "…") {
				t.Fatalf("the stored finish summary is truncated: %q", content)
			}
		}
		if message["role"] == "tool" && message["tool_call_id"] == "finish-1" {
			finishReply = message
		}
		if message["role"] == "assistant" && strings.TrimSpace(content) == strings.TrimSpace(r24FinishSummary) {
			summaryAssistant = message
		}
	}
	if finishReply == nil {
		t.Fatal("the stored history has no finish tool reply (the tool_calls group is dangling)")
	}
	if finishReply["content"] != r24FinishSummary {
		t.Fatalf("finish tool reply %q, want the real summary", finishReply["content"])
	}
	if summaryAssistant == nil {
		t.Fatal("no assistant message carries the finish summary as the answer text")
	}
	last := messages[len(messages)-1]
	if last["role"] != "assistant" || last["content"] != r24FinishSummary {
		t.Fatalf("last stored message %v, want the finish summary as the final assistant content", last["role"])
	}
	if summaryAssistant["content_truncated"] == true {
		t.Fatal("the assistant finish summary is truncated in the page detail")
	}
	html, _ := summaryAssistant["html"].(string)
	if !strings.Contains(html, "<li>wrote main.go</li>") {
		t.Fatalf("the page detail has no rendered markdown for the finish summary: %q", html)
	}
	if summaryRows != 2 {
		t.Fatalf("the finish summary is stored in %d rows, want the finish reply and the assistant answer; messages %+v", summaryRows, messages)
	}

	// Session-detail JSON: no synthetic reply anywhere.
	resp, raw := server.getRaw("/api/sessions/" + sessionID)
	if resp != http.StatusOK {
		t.Fatalf("session detail: status %d body %s", resp, raw)
	}
	if strings.Contains(string(raw), llm.MissingToolReply) {
		t.Fatalf("the session detail JSON leaks the synthetic turn-end reply: %s", raw)
	}
}

// TestR24CompletedTurnStoresNoSyntheticReply is the F12 gate over the memory
// chain: the completed build turn's finish summary is real, full and unique,
// with no "not executed: turn ended" row.
func TestR24CompletedTurnStoresNoSyntheticReply(t *testing.T) {
	server := startB7Web(t, buildDecision, r24SummaryReplies()...)
	turnID, sessionID := server.postTurnIDs("build the shop", "")
	stream := server.openEvents()
	defer stream.close()
	for {
		frame, ok := stream.next()
		if !ok {
			t.Fatalf("build turn stream ended before stream_closed")
		}
		if frame.Type == "question" {
			question := frame.question(t)
			server.answerQuestion(turnID, question.QuestionID, "approve_all")
		}
		if frame.Type == "stream_closed" {
			break
		}
	}
	stored, err := server.sessions.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if stored.Status != "finished" {
		t.Fatalf("completed session status %q, want finished", stored.Status)
	}
	r24AssertCompletedSummary(t, server, sessionID)
}

// TestR24InterruptedTurnStaysDistinguishable covers the other side of F12: an
// interrupted turn reports aborted/exit 130 and, unlike a completed one, may
// carry the synthetic reply, so the page can tell the two apart.
func TestR24InterruptedTurnStaysDistinguishable(t *testing.T) {
	server := startB7Web(t, buildDecision, approvalPlan("write a file", []string{"a.txt"}, nil))
	turnID, sessionID := server.postTurnIDs("interrupt me", "")
	stream := server.openEvents()
	defer stream.close()
	if _, questionFrame := stream.collectUntilQuestion(); questionFrame.Type != "question" {
		t.Fatalf("first frame %q, want the plan question", questionFrame.Type)
	}
	server.cancelTurn(turnID)
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 130, "aborted")

	stored, err := server.sessions.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if stored.Status != "aborted" {
		t.Fatalf("interrupted session status %q, want aborted", stored.Status)
	}
	detail := server.sessionDetail(sessionID)
	if status, _ := detail["status"].(string); status != "aborted" {
		t.Fatalf("interrupted session detail status %v, want aborted", detail["status"])
	}
	// The interrupted turn must never look completed: no finish summary reaches
	// the stored transcript, and a dangling finish call (should one exist) uses
	// the agent's distinct interrupted marker, never the completed summary.
	for _, message := range r24SessionDetailMessages(t, server, sessionID) {
		content, _ := message["content"].(string)
		if strings.Contains(content, r24FinishSummary) {
			t.Fatalf("an interrupted turn stored a finish summary: %q", content)
		}
		if message["role"] == "tool" && message["tool_call_id"] == "finish-1" {
			if content != agent.FinishInterruptedReply {
				t.Fatalf("interrupted finish reply %q, want the distinct %q", content, agent.FinishInterruptedReply)
			}
		}
	}
}

// TestR24PostgresCompletedSummary is the Postgres variant of the F12 gate: the
// stored messages come from the same recorder over the real database service.
func TestR24PostgresCompletedSummary(t *testing.T) {
	server := startPostgresWeb(t, buildDecision, r24SummaryReplies()...)
	turnID, sessionID := server.postTurnIDs("build the shop", "")
	stream := server.openEvents()
	defer stream.close()
	for {
		frame, ok := stream.next()
		if !ok {
			t.Fatalf("build turn stream ended before stream_closed")
		}
		if frame.Type == "question" {
			question := frame.question(t)
			server.answerQuestion(turnID, question.QuestionID, "approve_all")
		}
		if frame.Type == "stream_closed" {
			break
		}
	}
	r24AssertCompletedSummary(t, server.approvalServer, sessionID)
}
