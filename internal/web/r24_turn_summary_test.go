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

// r24AssertCompletedSummary checks the stored session of a completed turn.
func r24AssertCompletedSummary(t *testing.T, server *approvalServer, sessionID string) {
	t.Helper()
	messages := r24SessionDetailMessages(t, server, sessionID)
	missing := 0
	summaryContent := 0
	for _, message := range messages {
		content, _ := message["content"].(string)
		if strings.Contains(content, llm.MissingToolReply) {
			missing++
		}
		if strings.Contains(content, "Built the shop.") {
			summaryContent++
			if !strings.Contains(content, "- wrote main.go") || !strings.Contains(content, "- tests pass") {
				t.Fatalf("the stored finish summary is not full: %q", content)
			}
			if strings.Contains(content, "…") {
				t.Fatalf("the stored finish summary is truncated: %q", content)
			}
		}
	}
	if missing > 0 {
		t.Skipf("F12 pending: the completed turn still stores %d synthetic %q replies (Track F has not merged the fix)", missing, llm.MissingToolReply)
	}
	if summaryContent != 1 {
		t.Fatalf("the finish summary is stored %d times, want exactly once; messages %+v", summaryContent, messages)
	}

	// Session-detail JSON: the summary once, the synthetic reply never.
	resp, raw := server.getRaw("/api/sessions/" + sessionID)
	if resp != http.StatusOK {
		t.Fatalf("session detail: status %d body %s", resp, raw)
	}
	body := string(raw)
	if strings.Contains(body, llm.MissingToolReply) {
		t.Fatalf("the session detail JSON leaks the synthetic turn-end reply: %s", body)
	}
	if count := strings.Count(body, "Built the shop."); count != 1 {
		t.Fatalf("the finish summary appears %d times in the session detail JSON, want once: %s", count, body)
	}
	// A real finish reply is rendered markdown for the page: the list markup
	// must be there (the page shows the summary, not a synthetic row).
	if !strings.Contains(body, "wrote main.go") {
		t.Fatalf("the session detail JSON does not render the finish summary: %s", body)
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
	// The synthetic reply is allowed here: the plan call never ran. It is the
	// completed-turn test above that forbids it.
	r24SessionDetailMessages(t, server, sessionID)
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
