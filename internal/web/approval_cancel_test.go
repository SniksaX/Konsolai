package web_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// buildDecision is the scripted router reply for a build turn, which always
// needs a plan.
const buildDecision = `{"intent":"build","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// actWriteTurn is the scripted act turn: a plan that writes a.txt, the write
// and the finish call.
func actWriteTurn() []llm.Message {
	return []llm.Message{
		testsupport.PlanCall("write a file", "a.txt"),
		approvalToolCall("w1", "write_file", map[string]any{"path": "a.txt", "content": "hello"}),
		testsupport.FinishCall(),
	}
}

// nextFrameOfType reads frames until one of the given type appears.
func nextFrameOfType(t *testing.T, stream *approvalStream, want string) approvalFrame {
	t.Helper()
	var seen []approvalFrame
	for {
		f, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended before %q; frames %v", want, frameTypes(seen))
		}
		seen = append(seen, f)
		if f.Type == want {
			return f
		}
	}
}

// TestCancelWhileQuestionPending cancels while the plan question is open: the
// question is released, the turn ends aborted (exit 130), and the active slot
// is free again so the next turn starts instead of answering 409.
func TestCancelWhileQuestionPending(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID, sessionID := server.postTurnIDs("write a file", "")
	stream := server.openEvents()
	_, questionFrame := stream.collectUntilQuestion()
	_ = questionFrame.question(t)

	server.cancelTurn(turnID)
	tail := stream.collectUntilClosed()
	stream.close()
	assertNoQuestion(t, tail)
	assertTurnEnd(t, tail, 130, "aborted")
	server.waitTurnDone(sessionID)
	assertNoFile(t, server, "a.txt")

	// The slot is free: a new turn is accepted, not 409.
	_, session2 := server.postTurnIDs("write a file", "")
	server.waitTurnDone(session2)
}

// TestAnswerErrors covers the three answer errors the contract names: a
// malformed body, a duplicate answer and a choice the question does not offer.
// A rejected choice leaves the question pending, so a valid answer still works.
func TestAnswerErrors(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID := server.postTurn("write a file", "")
	stream := server.openEvents()
	defer stream.close()
	question, _ := nextQuestion(t, stream, "plan_approval")

	if status, raw := server.postAnswer(turnID, `{"question_id":`); status != 400 {
		t.Fatalf("malformed answer: status %d body %s", status, raw)
	}
	notOffered := fmt.Sprintf(`{"question_id":%q,"decision":"not-a-choice"}`, question.QuestionID)
	if status, raw := server.postAnswer(turnID, notOffered); status != 400 {
		t.Fatalf("unoffered choice: status %d body %s", status, raw)
	}
	// The rejected answers did not consume the question.
	server.answerQuestion(turnID, question.QuestionID, "approve")
	duplicate := fmt.Sprintf(`{"question_id":%q,"decision":"approve"}`, question.QuestionID)
	if status, raw := server.postAnswer(turnID, duplicate); status != 400 {
		t.Fatalf("duplicate answer: status %d body %s", status, raw)
	}
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	content, err := server.readFile("a.txt")
	if err != nil || content != "hello" {
		t.Fatalf("approved write missing: %q %v", content, err)
	}
}

// TestReconnectWithPendingQuestion reconnects the turn stream after the
// question's SSE id: the pending question is replayed once (same question id),
// not asked again, and can still be answered.
func TestReconnectWithPendingQuestion(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID := server.postTurn("write a file", "")
	stream := server.openEvents()
	// Drop after the opening frame, before the question is delivered.
	opening, ok := stream.next()
	if !ok || opening.Type != "turn_started" {
		t.Fatalf("first frame %q", opening.Type)
	}
	if opening.ID == "" {
		t.Fatal("turn_started frame has no SSE id")
	}
	stream.close()

	stream2 := server.openEventsFrom(opening.ID)
	defer stream2.close()
	replayed, replayedFrames := nextQuestion(t, stream2, "plan_approval")
	if replayed.QuestionID == "" {
		t.Fatal("replayed question has no id")
	}
	if got := questionCount(replayedFrames); got != 1 {
		t.Fatalf("reconnect replayed %d questions, want 1: %v", got, frameTypes(replayedFrames))
	}
	server.answerQuestion(turnID, replayed.QuestionID, "approve")
	tail := stream2.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	content, err := server.readFile("a.txt")
	if err != nil || content != "hello" {
		t.Fatalf("write after reconnect missing: %q %v", content, err)
	}
}

// questionCount counts the question frames in one frame list.
func questionCount(frames []approvalFrame) int {
	n := 0
	for _, f := range frames {
		if f.Type == "question" {
			n++
		}
	}
	return n
}

// TestBuildPlanFrame checks a build turn publishes the plan data (summary,
// steps, files, commands) on the plan_shown frame before the plan question.
func TestBuildPlanFrame(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
	)
	turnID := server.postTurn("build the docs", "")
	stream := server.openEvents()
	defer stream.close()
	frame := nextFrameOfType(t, stream, "plan_shown")
	shown, ok := frame.wire(t).(event.PlanShown)
	if !ok {
		t.Fatalf("plan frame payload %s", frame.Data)
	}
	plan := shown.Plan
	if !strings.HasSuffix(plan.Summary, "write the guide") {
		t.Fatalf("plan summary %q", plan.Summary)
	}
	if len(plan.Steps) == 0 || plan.Steps[0] != "step one" {
		t.Fatalf("plan steps %v", plan.Steps)
	}
	if len(plan.Files) != 1 || plan.Files[0] != "docs/guide.md" {
		t.Fatalf("plan files %v", plan.Files)
	}
	if len(plan.Commands) != 1 || plan.Commands[0] != "go build ./..." {
		t.Fatalf("plan commands %v", plan.Commands)
	}
	question, _ := nextQuestion(t, stream, "plan_approval")
	server.answerQuestion(turnID, question.QuestionID, "reject")
	tail := stream.collectUntilClosed()
	assertNoQuestion(t, tail)
}
