package web_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// TestApprovalActTurn drives one act turn through the real web server: the
// scripted model proposes a plan that writes a.txt, asks for approval, then
// writes the file and finishes. Approving must run the write and end cleanly;
// rejecting must write nothing and still end cleanly. The project dir is the
// process cwd (t.Chdir in the helper), as `konsolai web` runs in its project.
func TestApprovalActTurn(t *testing.T) {
	cases := []struct {
		name        string
		decision    string
		wantWritten bool
	}{
		{name: "approve", decision: "approve", wantWritten: true},
		{name: "reject", decision: "reject", wantWritten: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := startApprovalServer(t,
				testsupport.PlanCall("write a file", "a.txt"),
				testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"a.txt","content":"hello"}`)),
				testsupport.FinishCall(),
			)
			turnID := server.postTurn("write a file", "")
			stream := server.openEvents()
			defer stream.close()

			beforeQuestion, questionFrame := stream.collectUntilQuestion()
			if len(beforeQuestion) == 0 || beforeQuestion[0].Type != "turn_started" {
				t.Fatalf("first frame %v, want turn_started first", frameTypes(beforeQuestion))
			}
			question := questionFrame.question(t)
			if question.Kind != "plan_approval" {
				t.Fatalf("question kind %q, want plan_approval (title %q)", question.Kind, question.Title)
			}
			if !strings.Contains(question.Title, "plan:") {
				t.Fatalf("plan question title %q", question.Title)
			}

			server.answerQuestion(turnID, question.QuestionID, tc.decision)
			afterQuestion := stream.collectUntilClosed()

			// Nothing may follow stream_closed.
			if extra, ok := stream.next(); ok {
				t.Fatalf("frame after stream_closed: %s", extra.Type)
			}

			frames := append(append([]approvalFrame(nil), beforeQuestion...), afterQuestion...)
			questions := 0
			for _, f := range frames {
				if f.Type == "question" {
					questions++
				}
			}
			if questions != 1 {
				t.Fatalf("%d question frames, want exactly 1; stream %v", questions, frameTypes(frames))
			}
			// The stream ends with turn_ended plus the final stream_closed.
			if len(afterQuestion) < 2 {
				t.Fatalf("frames after the question: %v", frameTypes(afterQuestion))
			}
			endedFrame := afterQuestion[len(afterQuestion)-2]
			closedFrame := afterQuestion[len(afterQuestion)-1]
			if endedFrame.Type != "turn_ended" {
				t.Fatalf("last turn event %q, want turn_ended; stream %v", endedFrame.Type, frameTypes(frames))
			}
			if closedFrame.Type != "stream_closed" {
				t.Fatalf("final frame %q, want stream_closed; stream %v", closedFrame.Type, frameTypes(frames))
			}
			if _, ok := endedFrame.wire(t).(event.TurnEnded); !ok {
				t.Fatalf("turn_ended frame payload %s", endedFrame.Data)
			}

			files := server.projectFiles()
			if tc.wantWritten {
				if len(files) != 1 || files[0] != "a.txt" {
					t.Fatalf("project files %v, want [a.txt]", files)
				}
				content, err := server.readFile("a.txt")
				if err != nil {
					t.Fatalf("read a.txt: %v", err)
				}
				if content != "hello" {
					t.Fatalf("a.txt %q, want %q", content, "hello")
				}
				return
			}
			if len(files) != 0 {
				t.Fatalf("project files %v after reject, want none", files)
			}
			if _, err := os.Stat(filepath.Join(server.projectDir, "a.txt")); !os.IsNotExist(err) {
				t.Fatalf("a.txt exists after reject (stat err %v)", err)
			}
		})
	}
}
