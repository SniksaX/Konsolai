package web_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// b21PackageJSON is the file the browser scenario writes after the plan.
func b21PackageJSON(scripts bool) string {
	if scripts {
		return `{"name":"shop","scripts":{"start":"bun run src/index.ts"}}`
	}
	return `{"name":"shop"}`
}

// b21Drive answers every question the way a browser would and returns the
// question kinds in order plus the terminal frames.
func b21Drive(t *testing.T, server *postgresWeb, text string) ([]approvalQuestion, []approvalFrame) {
	t.Helper()
	turnID := server.postTurn(text, "")
	stream := server.openEvents()
	defer stream.close()
	var kinds []approvalQuestion
	var tail []approvalFrame
	answers := map[string]string{"plan_approval": "approve", "outside_plan": "approve_all", "sensitive_write": "approve"}
	for {
		frame, ok := stream.next()
		if !ok {
			break
		}
		tail = append(tail, frame)
		switch frame.Type {
		case "question":
			question := frame.question(t)
			kinds = append(kinds, question)
			decision, known := answers[question.Kind]
			if !known {
				t.Fatalf("unexpected question kind %q in %+v", question.Kind, kinds)
			}
			if !question.choiceDecision(decision) {
				t.Fatalf("question %q does not offer %q: %+v", question.Kind, decision, question.Choices)
			}
			server.answerQuestion(turnID, question.QuestionID, decision)
		case "stream_closed":
			return kinds, tail
		}
	}
	t.Fatalf("the stream ended without stream_closed; kinds %+v", kinds)
	return nil, nil
}

// TestB21BuildScenario drives the browser's build shape through the real agent
// loop: the plan is approved, a shell rm runs, then write_file package.json is
// asked about (outside the plan), answered "approve all"; when the file runs code
// later the separate sensitive_write question appears (never auto-answered, no
// approve_all) and the turn only ends after it is answered.
func TestB21BuildScenario(t *testing.T) {
	for _, scripts := range []bool{true, false} {
		name := "package_json_plain"
		if scripts {
			name = "package_json_scripts"
		}
		t.Run(name, func(t *testing.T) {
			server := startPostgresWeb(t, buildDecision,
				approvalPlan("scaffold the shop app", []string{"src/index.ts"}, []string{"bun install", "rm -rf old-app"}),
				testsupport.Assistant(testsupport.ToolCall("rm1", "run_shell", `{"cmd":"rm -rf old-app"}`)),
				testsupport.Assistant(testsupport.ToolCall("w1", "write_file",
					`{"path":"package.json","content":"`+escapeJSON(b21PackageJSON(scripts))+`"}`)),
				testsupport.FinishCall(),
			)
			kinds, tail := b21Drive(t, server, "delete the module and scaffold a Bun + Express + TypeScript app")
			if len(kinds) < 2 {
				t.Fatalf("questions %+v", kinds)
			}
			if kinds[0].Kind != "plan_approval" {
				t.Fatalf("first question kind %q, want plan_approval", kinds[0].Kind)
			}
			if kinds[1].Kind != "outside_plan" {
				t.Fatalf("second question kind %q, want outside_plan (the package.json write is outside the plan)", kinds[1].Kind)
			}
			// No per-action question may masquerade as a plan approval.
			for _, question := range kinds[1:] {
				if question.Kind == "plan_approval" {
					t.Fatalf("a per-action question is tagged plan_approval: %+v", kinds)
				}
			}
			if scripts {
				if len(kinds) != 3 || kinds[2].Kind != "sensitive_write" {
					t.Fatalf("kinds %+v, want plan_approval, outside_plan, sensitive_write", kinds)
				}
				if kinds[2].choiceDecision("approve_all") {
					t.Fatalf("the sensitive write question offers approve_all: %+v", kinds[2].Choices)
				}
			} else if len(kinds) != 2 {
				t.Fatalf("kinds %+v, want no sensitive_write without a scripts field", kinds)
			}
			assertTurnEnd(t, tail, 0, "finished")
			content, err := os.ReadFile(filepath.Join(server.projectDir, "package.json"))
			if err != nil {
				t.Fatalf("the approved write did not land on disk: %v", err)
			}
			if !strings.Contains(string(content), `"name":"shop"`) {
				t.Fatalf("package.json content %q", content)
			}
		})
	}
}

func escapeJSON(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`)
}
