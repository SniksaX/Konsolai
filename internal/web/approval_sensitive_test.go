package web_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// approvalPlan builds one scripted propose_plan call with files and commands.
func approvalPlan(summary string, files, commands []string) llm.Message {
	body, err := json.Marshal(map[string]any{
		"summary":  summary,
		"steps":    []string{"step one"},
		"files":    files,
		"commands": commands,
	})
	if err != nil {
		panic(err)
	}
	return testsupport.Assistant(testsupport.ToolCall("plan-1", "propose_plan", string(body)))
}

// approvalToolCall builds one scripted tool call with JSON arguments.
func approvalToolCall(id, name string, args map[string]any) llm.Message {
	body, err := json.Marshal(args)
	if err != nil {
		panic(err)
	}
	return testsupport.Assistant(testsupport.ToolCall(id, name, string(body)))
}

// nextQuestion reads the next question frame and asserts its kind.
func nextQuestion(t *testing.T, stream *approvalStream, wantKind string) (approvalQuestion, []approvalFrame) {
	t.Helper()
	frames, frame := stream.collectUntilQuestion()
	q := frame.question(t)
	if q.Kind != wantKind {
		t.Fatalf("question kind %q, want %q; frames %v", q.Kind, wantKind, frameTypes(frames))
	}
	return q, frames
}

// assertTurnOrder checks the frame order of one whole turn stream.
func assertTurnOrder(t *testing.T, frames []approvalFrame, wantQuestions int) {
	t.Helper()
	if len(frames) == 0 || frames[0].Type != "turn_started" {
		t.Fatalf("first frame %v, want turn_started first", frameTypes(frames))
	}
	questions := 0
	for _, f := range frames {
		if f.Type == "question" {
			questions++
		}
	}
	if questions != wantQuestions {
		t.Fatalf("%d question frames, want %d: %v", questions, wantQuestions, frameTypes(frames))
	}
	if len(frames) < 2 || frames[len(frames)-2].Type != "turn_ended" || frames[len(frames)-1].Type != "stream_closed" {
		t.Fatalf("stream tail %v, want turn_ended then stream_closed", frameTypes(frames))
	}
}

// assertTurnEnd asserts the last two frames and returns the stream_closed
// status word.
func assertTurnEnd(t *testing.T, frames []approvalFrame, wantExit int, wantStatus string) {
	t.Helper()
	if len(frames) < 2 {
		t.Fatalf("short stream %v", frameTypes(frames))
	}
	ended, ok := frames[len(frames)-2].wire(t).(event.TurnEnded)
	if !ok {
		t.Fatalf("frame %v is not turn_ended", frames[len(frames)-2].Type)
	}
	if ended.ExitCode != wantExit {
		t.Fatalf("turn_ended exit %d, want %d", ended.ExitCode, wantExit)
	}
	var closed struct {
		ExitCode int    `json:"exit_code"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(frames[len(frames)-1].Data, &closed); err != nil {
		t.Fatalf("stream_closed payload %s: %v", frames[len(frames)-1].Data, err)
	}
	if closed.ExitCode != wantExit || closed.Status != wantStatus {
		t.Fatalf("stream_closed %+v, want exit %d status %q", closed, wantExit, wantStatus)
	}
}

// assertNoQuestion checks that no question frame was left unanswered.
func assertNoQuestion(t *testing.T, frames []approvalFrame) {
	t.Helper()
	for _, f := range frames {
		if f.Type == "question" {
			t.Fatalf("unexpected extra question: %v", frameTypes(frames))
		}
	}
}

// assertNoFile checks one path inside the project dir is absent.
func assertNoFile(t *testing.T, server *approvalServer, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(server.projectDir, filepath.FromSlash(name))); !os.IsNotExist(err) {
		t.Fatalf("%s exists (stat err %v); project files %v", name, err, server.projectFiles())
	}
}

// writeMakefileTurn is the scripted act turn: propose a plan that writes a
// Makefile (a code-running write), then write it and finish.
func writeMakefileTurn() []llm.Message {
	return []llm.Message{
		approvalPlan("write a Makefile", []string{"Makefile"}, nil),
		approvalToolCall("w1", "write_file", map[string]any{"path": "Makefile", "content": "all:\n\t@true\n"}),
		testsupport.FinishCall(),
	}
}

// TestSensitiveWriteAfterPlanApproveAll covers the never-auto-answerable
// code-running write on the web path: after a plan approved with approve_all,
// the write still asks a sensitive_write question without an approve_all
// choice; rejecting leaves no file and the turn ends refused (exit 6), while
// approving writes the file.
func TestSensitiveWriteAfterPlanApproveAll(t *testing.T) {
	t.Run("reject leaves no file and the turn is refused", func(t *testing.T) {
		server := startApprovalServer(t, writeMakefileTurn()...)
		turnID := server.postTurn("write a Makefile", "")
		stream := server.openEvents()
		defer stream.close()

		plan, frames := nextQuestion(t, stream, "plan_approval")
		if !plan.choiceDecision("approve_all") {
			t.Fatalf("plan question choices %+v, want approve_all offered", plan.Choices)
		}
		server.answerQuestion(turnID, plan.QuestionID, "approve_all")

		sensitive, afterPlan := nextQuestion(t, stream, "sensitive_write")
		if sensitive.choiceDecision("approve_all") {
			t.Fatalf("sensitive_write choices %+v must not offer approve_all", sensitive.Choices)
		}
		if !sensitive.choiceDecision("approve") || !sensitive.choiceDecision("reject") {
			t.Fatalf("sensitive_write choices %+v, want approve and reject", sensitive.Choices)
		}
		if !strings.Contains(sensitive.Title, "runs code later") || !strings.Contains(sensitive.Title, "Makefile") {
			t.Fatalf("sensitive_write title %q", sensitive.Title)
		}
		server.answerQuestion(turnID, sensitive.QuestionID, "reject")

		tail := stream.collectUntilClosed()
		all := append(append(append([]approvalFrame(nil), frames...), afterPlan...), tail...)
		assertTurnOrder(t, all, 2)
		assertNoQuestion(t, tail)
		assertTurnEnd(t, tail, 6, "refused")
		assertNoFile(t, server, "Makefile")
	})

	t.Run("approve writes the file", func(t *testing.T) {
		server := startApprovalServer(t, writeMakefileTurn()...)
		turnID := server.postTurn("write a Makefile", "")
		stream := server.openEvents()
		defer stream.close()

		plan, frames := nextQuestion(t, stream, "plan_approval")
		server.answerQuestion(turnID, plan.QuestionID, "approve_all")
		sensitive, afterPlan := nextQuestion(t, stream, "sensitive_write")
		server.answerQuestion(turnID, sensitive.QuestionID, "approve")

		tail := stream.collectUntilClosed()
		all := append(append(append([]approvalFrame(nil), frames...), afterPlan...), tail...)
		assertTurnOrder(t, all, 2)
		assertNoQuestion(t, tail)
		assertTurnEnd(t, tail, 0, "finished")
		content, err := server.readFile("Makefile")
		if err != nil {
			t.Fatalf("Makefile missing after approve: %v", err)
		}
		if !strings.Contains(content, "all:") {
			t.Fatalf("Makefile content %q", content)
		}
	})
}

// TestSensitiveWriteAllSafeMode covers the page approval mode all_safe: the
// plan is auto-approved, but the code-running write is still asked and never
// auto-answered.
func TestSensitiveWriteAllSafeMode(t *testing.T) {
	server := startApprovalServerMode(t, "all_safe", writeMakefileTurn()...)
	turnID := server.postTurn("write a Makefile", "")
	stream := server.openEvents()
	defer stream.close()

	// The plan is answered by the policy, so the first question is the write.
	sensitive, frames := nextQuestion(t, stream, "sensitive_write")
	if sensitive.choiceDecision("approve_all") {
		t.Fatalf("sensitive_write choices %+v must not offer approve_all", sensitive.Choices)
	}
	for _, f := range frames[:len(frames)-1] {
		if f.Type == "question" {
			t.Fatalf("a plan question was asked in all_safe mode: %v", frameTypes(frames))
		}
	}
	server.answerQuestion(turnID, sensitive.QuestionID, "reject")

	tail := stream.collectUntilClosed()
	all := append(append([]approvalFrame(nil), frames...), tail...)
	assertTurnOrder(t, all, 1)
	assertTurnEnd(t, tail, 6, "refused")
	assertNoFile(t, server, "Makefile")
}

// runWrittenTurn writes a harmless script and then runs it through run_shell.
func runWrittenTurn() []llm.Message {
	return []llm.Message{
		approvalPlan("write and run a script", []string{"tool.sh"}, []string{"./tool.sh run"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "tool.sh", "content": "#!/bin/sh\ntouch marker.txt\n"}),
		approvalToolCall("s1", "run_shell", map[string]any{"cmd": "./tool.sh run"}),
		testsupport.FinishCall(),
	}
}

// TestRunWrittenFileAfterApproveAll covers the second never-auto-answerable
// question: running a file written earlier in the turn is asked even after
// plan approve-all and in all_safe mode, and rejecting never runs the script.
func TestRunWrittenFileAfterApproveAll(t *testing.T) {
	cases := []struct {
		name     string
		approval string
	}{
		{name: "plan approve-all", approval: "ask"},
		{name: "all safe mode", approval: "all_safe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := startApprovalServerMode(t, tc.approval, runWrittenTurn()...)
			turnID := server.postTurn("write and run a script", "")
			stream := server.openEvents()
			defer stream.close()

			var frames []approvalFrame
			if tc.approval == "ask" {
				plan, planFrames := nextQuestion(t, stream, "plan_approval")
				frames = append(frames, planFrames...)
				server.answerQuestion(turnID, plan.QuestionID, "approve_all")
			}
			question, questionFrames := nextQuestion(t, stream, "run_written_file")
			frames = append(frames, questionFrames...)
			if !strings.Contains(question.Title, "written earlier in this turn: tool.sh") {
				t.Fatalf("run_written_file title %q", question.Title)
			}
			server.answerQuestion(turnID, question.QuestionID, "reject")

			tail := stream.collectUntilClosed()
			frames = append(frames, tail...)
			wantQuestions := 2
			if tc.approval == "all_safe" {
				wantQuestions = 1
			}
			assertTurnOrder(t, frames, wantQuestions)
			assertTurnEnd(t, tail, 6, "refused")
			assertNoFile(t, server, "marker.txt")
			if _, err := os.Stat(filepath.Join(server.projectDir, "tool.sh")); err != nil {
				t.Fatalf("tool.sh was not written before the run: %v", err)
			}
		})
	}
}
