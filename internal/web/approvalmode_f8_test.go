package web_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// f8SessionWithMode creates one stored web session with an explicit approval
// mode, so a turn posted with that session id runs under it.
func f8SessionWithMode(t *testing.T, server *approvalServer, mode string) string {
	t.Helper()
	id, err := server.sessions.CreateSession(context.Background(), store.NewSession{
		Profile: "web-approval", CWD: server.projectDir, Mode: "answer", Model: "test", Title: "f8",
	})
	if err != nil {
		t.Fatal(err)
	}
	if mode != "" {
		if err := server.sessions.SetSessionApprovalMode(context.Background(), id, mode); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

// TestAllSafeDoesNotAskTheOutsidePlanShell is the browser bug F8 chain test:
// under the session's all_safe mode the plan and the plan-external run_shell
// are auto-answered without a page question, the shell really runs, while the
// code-running write still asks the page. Under ask mode both the plan and the
// outside-plan shell ask.
func TestAllSafeDoesNotAskTheOutsidePlanShell(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probe", []string{"notes.md"}, nil),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "touch outside-marker.txt"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
		testsupport.FinishCall(),
	)
	sessionID := f8SessionWithMode(t, server, session.ApprovalModeAllSafe)
	status, raw, turnID, returnedSession := postTurnBody(t, server, map[string]any{
		"text": "run the probe", "session_id": sessionID,
	})
	if status != http.StatusCreated || returnedSession != sessionID {
		t.Fatalf("all_safe turn: status %d session %q body %s", status, returnedSession, raw)
	}
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	// The first (and only) page question is the code-running write: the plan and
	// the outside-plan shell never reached the page.
	frames, questionFrame := stream.collectUntilQuestion()
	question := questionFrame.question(t)
	if question.Kind != "sensitive_write" {
		t.Fatalf("first all_safe question kind %q, want sensitive_write; frames %v", question.Kind, frameTypes(frames))
	}
	if _, err := os.Stat(filepath.Join(server.projectDir, "outside-marker.txt")); err != nil {
		t.Fatalf("the plan-external shell did not run before the question: %v", err)
	}
	server.answerQuestion(turnID, question.QuestionID, "reject")
	assertTurnEnd(t, stream.collectUntilClosed(), 6, "refused")
	if _, err := os.Stat(filepath.Join(server.projectDir, "Makefile")); !os.IsNotExist(err) {
		t.Fatalf("the rejected sensitive write created a file: %v", err)
	}
}

// TestAskModeAsksTheOutsidePlanShell is the contrast: with the session's
// approval mode ask, the plan question and then the outside-plan shell question
// both reach the page, and rejecting the shell keeps it from running.
func TestAskModeAsksTheOutsidePlanShell(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probe", nil, []string{"go vet ./..."}),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "touch outside-marker.txt"}),
		testsupport.FinishCall(),
	)
	sessionID := f8SessionWithMode(t, server, session.ApprovalModeAsk)
	status, raw, turnID, _ := postTurnBody(t, server, map[string]any{
		"text": "run the probe", "session_id": sessionID,
	})
	if status != http.StatusCreated {
		t.Fatalf("ask turn: status %d body %s", status, raw)
	}
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	_, planFrame := stream.collectUntilQuestion()
	if plan := planFrame.question(t); plan.Kind != "plan_approval" {
		t.Fatalf("first ask question kind %q, want plan_approval", plan.Kind)
	}
	server.answerQuestion(turnID, planFrame.question(t).QuestionID, "approve")
	_, outsideFrame := stream.collectUntilQuestion()
	outside := outsideFrame.question(t)
	if outside.Kind != "outside_plan" {
		t.Fatalf("second ask question kind %q, want outside_plan", outside.Kind)
	}
	if text := string(outsideFrame.Data); !strings.Contains(text, "outside plan") || !strings.Contains(text, "touch outside-marker.txt") {
		t.Fatalf("outside-plan question does not name the shell: %s", text)
	}
	server.answerQuestion(turnID, outside.QuestionID, "reject")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	if _, err := os.Stat(filepath.Join(server.projectDir, "outside-marker.txt")); !os.IsNotExist(err) {
		t.Fatalf("the rejected outside-plan shell ran: %v", err)
	}
}
