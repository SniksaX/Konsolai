package web_test

// WEB-25 Track T: independent verification of G1 (a session's approval mode also
// governs the RUNNING turn) through the shipped web surface. S's
// w25_approval_midturn_test.go pins the switched-turn behaviour; these tests
// strengthen the same contract at the frame level and for the cases S does not
// assert:
//
//   - the exact question-frame census of one switched turn (no duplicates, no
//     replay, the never-auto questions still ask), with the stored row;
//   - a pending question is never retroactively answered: switching the mode
//     while a question waits leaves that question waiting and answerable, and
//     the new mode only governs the next question;
//   - with TWO turns running at once, switching session A leaves session B's
//     pending question and its following question untouched (per-stream counts),
//     and each stored session row keeps its own mode.

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// v25QuestionKinds returns the kind of every question frame in order.
func v25QuestionKinds(t *testing.T, frames []approvalFrame) []string {
	t.Helper()
	var kinds []string
	for _, frame := range frames {
		if frame.Type != "question" {
			continue
		}
		kinds = append(kinds, frame.question(t).Kind)
	}
	return kinds
}

// v25HasPendingKind reports whether the active-turn snapshot still waits on the
// given question kind.
func v25HasPendingKind(t *testing.T, server *approvalServer, turnID, kind string) bool {
	t.Helper()
	active := server.activeTurnFor(turnID)
	if active == nil || active.PendingQuestion == nil {
		return false
	}
	return strings.Contains(string(active.PendingQuestion), `"kind":"`+kind+`"`)
}

// v25StoredMode asserts GET /api/sessions/{id} and the session list row both
// carry the given approval mode.
func v25StoredMode(t *testing.T, server *approvalServer, sessionID, want string) {
	t.Helper()
	if got := server.sessionApprovalMode(sessionID); got != want {
		t.Fatalf("session detail approval_mode %q, want %q", got, want)
	}
	if got := server.listedApprovalMode(sessionID); got != want {
		t.Fatalf("session list approval_mode %q, want %q", got, want)
	}
}

// TestW25G1SwitchedTurnQuestionCensus drives the maintainer's chain and counts
// EVERY question frame: plan, the first plan-external command, then only the
// code-running write. The approve_all answer and the following approve switch the
// running turn after the pending question, so no ordinary question may appear
// again and nothing may be duplicated by a replay.
func TestW25G1SwitchedTurnQuestionCensus(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "touch run1.txt"}),
		approvalToolCall("s2", "run_shell", map[string]any{"command": "touch run2.txt"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "extra1.txt", "content": "one\n"}),
		approvalToolCall("w2", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
		testsupport.FinishCall(),
	)
	turnID, sessionID := server.postTurnIDs("run the probes", "build")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	_, planFrame := stream.collectUntilQuestion()
	if kind := planFrame.question(t).Kind; kind != "plan_approval" {
		t.Fatalf("first question %q, want plan_approval", kind)
	}
	server.answerQuestion(turnID, planFrame.question(t).QuestionID, "approve")

	_, outsideFrame := stream.collectUntilQuestion()
	outside := outsideFrame.question(t)
	if outside.Kind != "outside_plan" || !strings.Contains(outside.Title, "run1.txt") {
		t.Fatalf("second question %+v, want the run1.txt outside_plan", outside)
	}
	server.answerQuestion(turnID, outside.QuestionID, "approve_all")

	tail, sensitiveFrame := stream.collectUntilQuestion()
	sensitive := sensitiveFrame.question(t)
	if sensitive.Kind != "sensitive_write" {
		t.Fatalf("after the switch the question is %q, want sensitive_write; frames %v", sensitive.Kind, frameTypes(tail))
	}
	server.answerQuestion(turnID, sensitive.QuestionID, "reject")
	rest := stream.collectUntilClosed()
	assertTurnEnd(t, rest, 6, "refused")

	// Frame-level census: exactly one frame per asked question, in order, and no
	// ordinary question after the approve_all switch.
	frames := append(append([]approvalFrame{planFrame, outsideFrame}, tail...), rest...)
	kinds := v25QuestionKinds(t, frames)
	want := []string{"plan_approval", "outside_plan", "sensitive_write"}
	if strings.Join(kinds, ",") != strings.Join(want, ",") {
		t.Fatalf("question kinds %v, want exactly %v", kinds, want)
	}
	if len(kinds) != len(want) {
		t.Fatalf("%d question frames (%v), want the %d asked kinds", len(kinds), kinds, len(want))
	}
	for _, name := range []string{"run1.txt", "run2.txt", "extra1.txt"} {
		if _, err := server.readFile(name); err != nil {
			t.Fatalf("the switched turn did not run %s without a question: %v", name, err)
		}
	}
	v25StoredMode(t, server, sessionID, "all_safe")
}

// TestW25G1PendingQuestionIsNotRetroactivelyAnswered switches the mode while an
// outside-plan question is pending: the pending question must stay pending and
// answerable (the switch never answers it), the next ordinary action then runs
// unasked, and only the never-auto write asks again.
func TestW25G1PendingQuestionIsNotRetroactivelyAnswered(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "touch run1.txt"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "extra1.txt", "content": "one\n"}),
		approvalToolCall("w2", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
		testsupport.FinishCall(),
	)
	turnID, sessionID := server.postTurnIDs("run the probes", "build")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	_, planFrame := stream.collectUntilQuestion()
	server.answerQuestion(turnID, planFrame.question(t).QuestionID, "approve")
	_, outsideFrame := stream.collectUntilQuestion()
	outside := outsideFrame.question(t)
	if outside.Kind != "outside_plan" {
		t.Fatalf("second question %q, want outside_plan", outside.Kind)
	}

	// The mode switch arrives while the question is pending. It must not answer
	// it: the active-turn snapshot still names the same pending question.
	w25PatchMode(t, server, sessionID, "all_safe")
	if !v25HasPendingKind(t, server, turnID, "outside_plan") {
		t.Fatalf("PATCH all_safe retroactively answered the pending outside_plan question: %+v", server.activeTurnFor(turnID))
	}
	// The page can still answer the pending question, and the switch applies to
	// the next question only.
	server.answerQuestion(turnID, outside.QuestionID, "approve")

	frames, sensitiveFrame := stream.collectUntilQuestion()
	if stray := v25QuestionKinds(t, frames[:len(frames)-1]); len(stray) != 0 {
		t.Fatalf("after the pending answer the switched turn asked again: %v", stray)
	}
	sensitive := sensitiveFrame.question(t)
	if sensitive.Kind != "sensitive_write" {
		t.Fatalf("first question after the switch %q, want sensitive_write", sensitive.Kind)
	}
	server.answerQuestion(turnID, sensitive.QuestionID, "reject")
	assertTurnEnd(t, stream.collectUntilClosed(), 6, "refused")
	v25StoredMode(t, server, sessionID, "all_safe")
}

// TestW25G1TwoRunningSessionsOnlyTheSwitchedOneChanges runs two turns at once:
// after switching session A, A's pending question is untouched and its next
// ordinary action runs unasked, while session B still asks its next ordinary
// question and keeps its own stored mode.
func TestW25G1TwoRunningSessionsOnlyTheSwitchedOneChanges(t *testing.T) {
	// Reply order follows the real model-call order the test drives:
	// planA, planB (both turns started), a1 (A's plan-external command),
	// b1 (B's plan-external write), then A's two normal-command calls after
	// its pending answer, then B's finish (A refuses before any finish).
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalToolCall("a1", "run_shell", map[string]any{"command": "touch a-run1.txt"}),
		approvalToolCall("b1", "write_file", map[string]any{"path": "b-extra.txt", "content": "b\n"}),
		approvalToolCall("a2", "write_file", map[string]any{"path": "a-extra.txt", "content": "a\n"}),
		approvalToolCall("a3", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
		// A continues one step after the rejected code-running write and is then
		// refused; B's second ordinary write and finish follow.
		testsupport.FinishCall(),
		approvalToolCall("b2", "write_file", map[string]any{"path": "b-extra2.txt", "content": "b2\n"}),
		testsupport.FinishCall(),
	)
	turnA, sessionA := server.postTurnIDs("run the probes", "build")
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	_, planA := streamA.collectUntilQuestion()
	if kind := planA.question(t).Kind; kind != "plan_approval" {
		t.Fatalf("session A first question %q", kind)
	}

	turnB, sessionB := server.postTurnIDs("run the probes", "build")
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()
	_, planB := streamB.collectUntilQuestion()
	if kind := planB.question(t).Kind; kind != "plan_approval" {
		t.Fatalf("session B first question %q", kind)
	}
	if turnA == turnB || sessionA == sessionB {
		t.Fatalf("the two turns are not independent: %s/%s %s/%s", turnA, turnB, sessionA, sessionB)
	}

	// Both plans approved: each session now waits on its own outside-plan
	// question (A's first command, B's first write).
	server.answerQuestion(turnA, planA.question(t).QuestionID, "approve")
	server.answerQuestion(turnB, planB.question(t).QuestionID, "approve")
	_, outsideA := streamA.collectUntilQuestion()
	if kind := outsideA.question(t).Kind; kind != "outside_plan" {
		t.Fatalf("session A second question %q", kind)
	}
	_, outsideB := streamB.collectUntilQuestion()
	if kind := outsideB.question(t).Kind; kind != "outside_plan" {
		t.Fatalf("session B second question %q", kind)
	}

	// Switch ONLY session A while its question is pending.
	w25PatchMode(t, server, sessionA, "all_safe")
	if !v25HasPendingKind(t, server, turnA, "outside_plan") {
		t.Fatalf("the switch answered A's pending question")
	}
	if !v25HasPendingKind(t, server, turnB, "outside_plan") {
		t.Fatalf("switching A disturbed B's pending question")
	}

	// A answers its pending question and the rest of the turn asks only the
	// never-auto write; B is still waiting exactly where it was.
	server.answerQuestion(turnA, outsideA.question(t).QuestionID, "approve")
	tailA, sensitiveA := streamA.collectUntilQuestion()
	if stray := v25QuestionKinds(t, tailA[:len(tailA)-1]); len(stray) != 0 {
		t.Fatalf("the switched session A asked again: %v", stray)
	}
	if kind := sensitiveA.question(t).Kind; kind != "sensitive_write" {
		t.Fatalf("session A question after the switch %q", kind)
	}
	if !v25HasPendingKind(t, server, turnB, "outside_plan") {
		t.Fatalf("session B's pending question vanished while A ran")
	}
	server.answerQuestion(turnA, sensitiveA.question(t).QuestionID, "reject")
	assertTurnEnd(t, streamA.collectUntilClosed(), 6, "refused")

	// Session B was never switched: answering its pending question makes the
	// next ordinary action ask again.
	server.answerQuestion(turnB, outsideB.question(t).QuestionID, "approve")
	tailB, askedB := streamB.collectUntilQuestion()
	if kind := askedB.question(t).Kind; kind != "outside_plan" {
		t.Fatalf("session B next question %q, want outside_plan (B must stay on ask)", kind)
	}
	if len(v25QuestionKinds(t, tailB[:len(tailB)-1])) != 0 {
		t.Fatalf("session B asked extra questions before its next outside_plan")
	}
	server.answerQuestion(turnB, askedB.question(t).QuestionID, "approve")
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")

	// Per-session rows keep their own mode.
	v25StoredMode(t, server, sessionA, "all_safe")
	v25StoredMode(t, server, sessionB, "ask")
}
