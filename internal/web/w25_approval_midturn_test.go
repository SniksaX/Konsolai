package web_test

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"context"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// G1: the session's approval mode also governs the RUNNING turn of that session.
// These tests drive the real page server and the real core: a turn started in
// "ask" must follow a mid-turn approve_all answer or a PATCH of the session
// selector from the next question on, and only that session's turn.

// w25PatchMode PATCHes one session's approval mode and returns the echoed row.
func w25PatchMode(t *testing.T, server *approvalServer, sessionID, mode string) map[string]any {
	t.Helper()
	body := `{"approval_mode":"` + mode + `"}`
	req, err := http.NewRequest(http.MethodPatch, server.base+"/api/sessions/"+sessionID, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw := make([]byte, 0, 256)
	buf := make([]byte, 256)
	for {
		n, err := resp.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if err != nil {
			break
		}
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH approval_mode %s: status %d body %s", mode, resp.StatusCode, raw)
	}
	var echo map[string]any
	if err := json.Unmarshal(raw, &echo); err != nil {
		t.Fatalf("PATCH approval_mode response: %v (%s)", err, raw)
	}
	if echo["id"] != sessionID || echo["approval_mode"] != mode {
		t.Fatalf("PATCH approval_mode echo %s, want id=%s mode=%s", raw, sessionID, mode)
	}
	return echo
}

// w25ReadUntil reads frames until done matches, failing on a closed stream.
func w25ReadUntil(t *testing.T, stream *approvalStream, what string, done func(approvalFrame) bool) []approvalFrame {
	t.Helper()
	var frames []approvalFrame
	for {
		f, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended before %s; frames %v", what, frameTypes(frames))
		}
		frames = append(frames, f)
		if done(f) {
			return frames
		}
	}
}

// w25NoQuestion fails when any frame is a question of any kind.
func w25NoQuestion(t *testing.T, frames []approvalFrame, when string) {
	t.Helper()
	for _, f := range frames {
		if f.Type == "question" {
			t.Fatalf("a turn that switched to all_safe still asked %q during %s: %s", f.question(t).Kind, when, f.Data)
		}
	}
}

// w25HasFrame reports whether frames contain one of type typ whose data names
// the given tool-call id.
func w25HasFrame(frames []approvalFrame, typ, id string) bool {
	for _, f := range frames {
		if f.Type == typ && strings.Contains(string(f.Data), `"id":"`+id+`"`) {
			return true
		}
	}
	return false
}

// TestW25ApproveAllSwitchesTheRunningTurn is the maintainer's chain: a turn
// started in ask asks the plan and the first plan-external run_shell; answering
// "Yes for all" on that outside-plan question switches the RUNNING turn, so the
// following plan-external actions (the second shell and two out-of-plan writes)
// run with no further question, while the code-running write still asks.
func TestW25ApproveAllSwitchesTheRunningTurn(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "touch run1.txt"}),
		approvalToolCall("s2", "run_shell", map[string]any{"command": "touch run2.txt"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "extra1.txt", "content": "extra one\n"}),
		approvalToolCall("w2", "write_file", map[string]any{"path": "extra2.txt", "content": "extra two\n"}),
		approvalToolCall("w3", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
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
		t.Fatalf("outside-plan question %+v", outside)
	}
	server.answerQuestion(turnID, outside.QuestionID, "approve_all")

	// From here on the running turn is all_safe: no ordinary question may reach
	// the page again, and the code-running write must still do so.
	frames, sensitiveFrame := stream.collectUntilQuestion()
	w25NoQuestion(t, frames[:len(frames)-1], "the switched turn")
	sensitive := sensitiveFrame.question(t)
	if sensitive.Kind != "sensitive_write" {
		t.Fatalf("after approve_all the first question is %q, want sensitive_write; frames %v", sensitive.Kind, frameTypes(frames))
	}
	for _, name := range []string{"run1.txt", "run2.txt", "extra1.txt", "extra2.txt"} {
		if _, err := os.Stat(filepath.Join(server.projectDir, name)); err != nil {
			t.Fatalf("the switched turn did not run %s without a question: %v", name, err)
		}
	}

	server.answerQuestion(turnID, sensitive.QuestionID, "reject")
	assertTurnEnd(t, stream.collectUntilClosed(), 6, "refused")
	if mode := server.sessionDetail(sessionID)["approval_mode"]; mode != "all_safe" {
		t.Fatalf("session row mode %v, want all_safe", mode)
	}
}

// TestW25PatchSwitchesTheRunningTurnBothWays drives the selector PATCH while the
// turn runs: all_safe stops the next out-of-plan write question, ask resumes it,
// and the stored session row follows each switch.
func TestW25PatchSwitchesTheRunningTurnBothWays(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "touch run1.txt"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "extra1.txt", "content": "extra one\n"}),
		approvalToolCall("w2", "write_file", map[string]any{"path": "extra2.txt", "content": "extra two\n"}),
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

	// all_safe while the outside-plan question is pending: the next out-of-plan
	// write must run without a question. The two holds let the PATCH back to ask
	// happen deterministically between two model calls.
	firstHold := make(chan struct{})
	secondHold := make(chan struct{})
	server.provider.HoldNextReply(firstHold)
	server.provider.HoldNextReply(secondHold)
	w25PatchMode(t, server, sessionID, "all_safe")
	server.answerQuestion(turnID, outside.QuestionID, "approve")
	close(firstHold)
	frames := w25ReadUntil(t, stream, "the first out-of-plan write to finish", func(f approvalFrame) bool {
		if f.Type == "question" {
			t.Fatalf("all_safe asked instead of auto-answering: %s", f.Data)
		}
		return f.Type == "tool_finished" && strings.Contains(string(f.Data), `"id":"w1"`)
	})
	if !w25HasFrame(frames, "tool_finished", "w1") {
		t.Fatalf("the first out-of-plan write did not finish; frames %v", frameTypes(frames))
	}

	// Back to ask while the next model call is held: the next ordinary question
	// must ask again.
	w25PatchMode(t, server, sessionID, "ask")
	close(secondHold)
	_, askedFrame := stream.collectUntilQuestion()
	asked := askedFrame.question(t)
	if asked.Kind != "outside_plan" || !strings.Contains(asked.Title, "extra2.txt") {
		t.Fatalf("after PATCH ask the question is %+v, want the extra2.txt outside_plan", asked)
	}
	server.answerQuestion(turnID, asked.QuestionID, "approve")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	if mode := server.sessionDetail(sessionID)["approval_mode"]; mode != "ask" {
		t.Fatalf("session row mode %v, want ask", mode)
	}
	for _, name := range []string{"run1.txt", "extra1.txt", "extra2.txt"} {
		if _, err := os.Stat(filepath.Join(server.projectDir, name)); err != nil {
			t.Fatalf("the turn did not run %s: %v", name, err)
		}
	}
}

// TestW25PlanApproveAllSwitchesTheRunningTurn proves an approve_all on the plan
// question also switches the running turn: the plan-external actions stop asking
// immediately and only the code-running write still asks.
func TestW25PlanApproveAllSwitchesTheRunningTurn(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the notes", []string{"notes.md"}, nil),
		approvalToolCall("s1", "run_shell", map[string]any{"command": "touch run1.txt"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "extra1.txt", "content": "plan notes\n"}),
		approvalToolCall("w2", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
		testsupport.FinishCall(),
	)
	turnID, sessionID := server.postTurnIDs("write the notes", "build")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	_, planFrame := stream.collectUntilQuestion()
	server.answerQuestion(turnID, planFrame.question(t).QuestionID, "approve_all")

	frames, sensitiveFrame := stream.collectUntilQuestion()
	w25NoQuestion(t, frames[:len(frames)-1], "the plan-approve-all turn")
	sensitive := sensitiveFrame.question(t)
	if sensitive.Kind != "sensitive_write" {
		t.Fatalf("after plan approve_all the first question is %q, want sensitive_write; frames %v", sensitive.Kind, frameTypes(frames))
	}
	for _, name := range []string{"run1.txt", "extra1.txt"} {
		if _, err := os.Stat(filepath.Join(server.projectDir, name)); err != nil {
			t.Fatalf("the plan-approve-all turn did not run %s without a question: %v", name, err)
		}
	}
	server.answerQuestion(turnID, sensitive.QuestionID, "reject")
	assertTurnEnd(t, stream.collectUntilClosed(), 6, "refused")
	if mode := server.sessionDetail(sessionID)["approval_mode"]; mode != "all_safe" {
		t.Fatalf("session row mode %v, want all_safe", mode)
	}
}

// TestW25PatchIsolatesOtherSessions switches one session's running turn and
// proves the other session's running turn keeps asking exactly as before.
func TestW25PatchIsolatesOtherSessions(t *testing.T) {
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalPlan("run the probes", []string{"notes.md"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "extra1.txt", "content": "one\n"}),
		testsupport.FinishCall(),
		approvalToolCall("w1", "write_file", map[string]any{"path": "extra2.txt", "content": "two\n"}),
		testsupport.FinishCall(),
	)
	turnA, sessionA := server.postTurnIDs("run the probes", "build")
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	turnB, sessionB := server.postTurnIDs("run the probes", "build")
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()

	_, planA := streamA.collectUntilQuestion()
	_, planB := streamB.collectUntilQuestion()
	w25PatchMode(t, server, sessionA, "all_safe")
	server.answerQuestion(turnA, planA.question(t).QuestionID, "approve")

	// Session A follows the selector: its out-of-plan write runs unasked and the
	// turn finishes. The two turns share one scripted reply queue, so session B
	// is approved only after A has taken its replies; B's turn stays live at its
	// plan question while A is switched. Session B is untouched and still asks
	// its out-of-plan write.
	framesA := streamA.collectUntilClosed()
	w25NoQuestion(t, framesA, "the switched session A")
	assertTurnEnd(t, framesA, 0, "finished")
	server.answerQuestion(turnB, planB.question(t).QuestionID, "approve")
	_, questionB := streamB.collectUntilQuestion()
	if kind := questionB.question(t).Kind; kind != "outside_plan" {
		t.Fatalf("session B asked %q, want outside_plan", kind)
	}
	if active := server.activeTurnFor(turnB); active == nil || !strings.Contains(string(active.PendingQuestion), "outside_plan") {
		t.Fatalf("session B lost its pending outside_plan question: %+v", active)
	}
	server.answerQuestion(turnB, questionB.question(t).QuestionID, "approve")
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")
	if mode := server.sessionDetail(sessionA)["approval_mode"]; mode != "all_safe" {
		t.Fatalf("session A row mode %v, want all_safe", mode)
	}
	if mode := server.sessionDetail(sessionB)["approval_mode"]; mode != "ask" {
		t.Fatalf("session B row mode %v, want ask", mode)
	}
}

// contextWithDeadline bounds the real-client script: node builds the api.ts
// entry with vite, so the whole run gets a firm deadline.
func contextWithDeadline(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), scaledTestTimeout(120*time.Second))
}

// TestW25ApprovalMidturnClient runs the real page client (web/src/api.ts built by
// vite) against the real server: approve_all on the first question of a turn,
// no further question, the turn ends, and the PATCH-based mid-turn switch both
// ways with the stored row following.
func TestW25ApprovalMidturnClient(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the live client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(webDir, "tests", "live", "client_approval_midturn.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("live client script %s: %v", script, err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the live client test")
	}

	// Turn 1: plan answered with approve_all, then one out-of-plan write that must
	// run unasked, then the finish. Turn 2: plan (answered after the client PATCHes
	// all_safe), one out-of-plan write that must run unasked, then the
	// code-running write that asks after the client PATCHes ask.
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the notes", []string{"notes.md"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "client-one.txt", "content": "one\n"}),
		testsupport.FinishCall(),
		approvalPlan("write the notes", []string{"notes.md"}, nil),
		approvalToolCall("w2", "write_file", map[string]any{"path": "client-two.txt", "content": "two\n"}),
		approvalToolCall("w3", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
		testsupport.FinishCall(),
		testsupport.FinishCall(),
	)
	ctx, cancel := contextWithDeadline(t)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.base, server.srv.Token())
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("approval mid-turn client output:\n%s", output)
	if err != nil {
		t.Fatalf("the real client script failed: %v", err)
	}
	text := string(output)
	for _, name := range []string{"client-one.txt", "client-two.txt"} {
		if _, err := os.Stat(filepath.Join(server.projectDir, name)); err != nil {
			t.Fatalf("the real client turn did not write %s unasked: %v", name, err)
		}
	}
	for _, marker := range []string{
		"MARK turn1-plan-approve-all",
		"MARK turn1-no-second-question",
		"MARK turn1-finished status=finished",
		"MARK turn1-mode all_safe",
		"MARK turn2-patched-all-safe",
		"MARK turn2-outside-shell-no-question",
		"MARK turn2-sensitive-question kind=sensitive_write",
		"MARK turn2-patched-ask",
		"MARK turn2-finished exit=6",
		"MARK turn2-mode ask",
		"APPROVAL-MIDTURN-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("live client output misses %q\n%s", marker, text)
		}
	}
}
