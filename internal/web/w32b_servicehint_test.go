package web_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// WEB-32b: the web turn asks ONE local-service question when a check command
// fails because a local service is unreachable, through the same question frame
// and answer route as every other page question. These tests drive the real
// production chain (web server + app.WebStarter + agent loop + real run_shell).

// serviceHintShell is one failing check command: a real shell run that records
// each attempt and prints the connection-refused shape of a missing local
// service.
const serviceHintShell = `printf 'run\n' >> attempts.txt; echo "dial tcp 127.0.0.1:5432: connect: connection refused"; exit 1`

// serviceHintReplies is the scripted act turn around that check: propose a plan
// that declares the command, run it, then finish once the question is resolved.
func serviceHintReplies() []llm.Message {
	return []llm.Message{
		approvalPlan("run the local check", nil, []string{"go vet ./..."}),
		approvalToolCall("s1", "run_shell", map[string]any{"command": serviceHintShell}),
		testsupport.FinishCall(),
	}
}

// startServiceHintTurn starts one act turn and answers its plan question, so the
// check command runs and the local-service question (if wired) becomes pending.
func startServiceHintTurn(t *testing.T, server *approvalServer) (turnID string, stream *approvalStream, check *approvalQuestion) {
	t.Helper()
	turnID, _ = server.postTurnIDs("run the local check", "")
	stream = server.openEventsForTurn(turnID)
	_, planFrame := stream.collectUntilQuestion()
	plan := planFrame.question(t)
	if plan.Kind != "plan_approval" {
		t.Fatalf("first question kind %q, want plan_approval", plan.Kind)
	}
	server.answerQuestion(turnID, plan.QuestionID, "approve")
	// The plan declares another command, so the check is an outside-plan action: the
	// page approves it once, then the failed local-service check asks the hint.
	_, outsideFrame := stream.collectUntilQuestion()
	outside := outsideFrame.question(t)
	if outside.Kind != "outside_plan" {
		t.Fatalf("second question kind %q, want outside_plan", outside.Kind)
	}
	server.answerQuestion(turnID, outside.QuestionID, "approve")
	_, qf := stream.collectUntilQuestion()
	question := qf.question(t)
	return turnID, stream, &question
}

// attemptLines counts how many times the check command really ran.
func attemptLines(t *testing.T, projectDir string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(projectDir, "attempts.txt"))
	if err != nil {
		t.Fatalf("read attempts: %v", err)
	}
	return strings.Count(string(b), "run")
}

// TestW32bServiceHintRetry proves the retry choice waits for the page's answer,
// re-runs the check exactly once, never starts anything itself, and leaves the
// turn's recorded status alone.
func TestW32bServiceHintRetry(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision, serviceHintReplies()...)
	turnID, stream, question := startServiceHintTurn(t, server)
	defer stream.close()

	if !strings.Contains(question.Title, "needs a service on 127.0.0.1:5432 that isn't reachable") {
		t.Fatalf("question title %q does not name the service", question.Title)
	}
	if len(question.Choices) != 3 {
		t.Fatalf("%d choices, want exactly 3: %+v", len(question.Choices), question.Choices)
	}
	wantChoices := []string{"Start it and retry", "Continue without this check", "Stop"}
	for i, want := range wantChoices {
		if question.Choices[i].Label != want || question.Choices[i].Decision != want {
			t.Fatalf("choice %d = %+v, want label/decision %q", i, question.Choices[i], want)
		}
	}
	if got := attemptLines(t, server.projectDir); got != 1 {
		t.Fatalf("the check ran %d times before the answer, want 1", got)
	}

	server.answerQuestion(turnID, question.QuestionID, "Start it and retry")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	if got := attemptLines(t, server.projectDir); got != 2 {
		t.Fatalf("the check ran %d times after retry, want exactly 2 (original + one retry)", got)
	}
}

// TestW32bServiceHintContinue proves continue leaves the failed check recorded
// and does not re-run it.
func TestW32bServiceHintContinue(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision, serviceHintReplies()...)
	turnID, stream, question := startServiceHintTurn(t, server)
	defer stream.close()
	server.answerQuestion(turnID, question.QuestionID, "Continue without this check")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	if got := attemptLines(t, server.projectDir); got != 1 {
		t.Fatalf("continue re-ran the check: %d runs, want 1", got)
	}
}

// TestW32bServiceHintStop proves stop ends the turn with the aborted status.
func TestW32bServiceHintStop(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision, serviceHintReplies()...)
	turnID, stream, question := startServiceHintTurn(t, server)
	defer stream.close()
	server.answerQuestion(turnID, question.QuestionID, "Stop")
	assertTurnEnd(t, stream.collectUntilClosed(), 3, "aborted")
	if got := attemptLines(t, server.projectDir); got != 1 {
		t.Fatalf("stop re-ran the check: %d runs, want 1", got)
	}
}
