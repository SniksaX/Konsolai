package agent

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

func rejectedEvents(rec *event.Recorder) []event.ToolRejected {
	var out []event.ToolRejected
	for _, e := range rec.Events() {
		if r, ok := e.(event.ToolRejected); ok {
			out = append(out, r)
		}
	}
	return out
}

func finishedEvents(rec *event.Recorder) []event.ToolFinished {
	var out []event.ToolFinished
	for _, e := range rec.Events() {
		if f, ok := e.(event.ToolFinished); ok {
			out = append(out, f)
		}
	}
	return out
}

// TestApprovalRefusalCarriesItsReason: a "no" at the approval prompt is a
// rejected row with its reason, marked Refused so the historical terminal
// output (which already showed the prompt) is unchanged.
func TestApprovalRefusalCarriesItsReason(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"not that file", "approval refused: not that file"},
		{"", "approval refused"},
	} {
		rec := &event.Recorder{}
		_, _, err := setupCfg(t, []llm.Message{
			assistant(call("1", "write_file", `{"path":"a.txt","content":"x"}`)),
			{Role: llm.RoleAssistant, Content: "ok"},
		}, stubConfirm{d: interaction.Reject, reason: tc.typed}, Config{Sink: rec})
		if err != nil {
			t.Fatal(err)
		}
		got := rejectedEvents(rec)
		if len(got) != 1 || got[0].ID != "1" || got[0].Reason != tc.want || !got[0].Refused {
			t.Fatalf("typed %q: tool_rejected %+v", tc.typed, got)
		}
	}
}

// TestRunWrittenRefusalCarriesItsReason: refusing to run a file written this
// turn finishes the call with the reason as its error line.
func TestRunWrittenRefusalCarriesItsReason(t *testing.T) {
	rec := &event.Recorder{}
	conf := &runWrittenConfirm{runDecision: interaction.Reject}
	_, _, _ = setupCfg(t, writeThenRunReplies("scripts/run.sh", "bash scripts/run.sh"), conf, Config{MaxSteps: 5, Sink: rec})
	for _, f := range finishedEvents(rec) {
		if f.ID == "r1" {
			if f.OK || !strings.HasPrefix(f.Error, "approval refused: running scripts/run.sh") {
				t.Fatalf("run row %+v", f)
			}
			return
		}
	}
	t.Fatal("no tool_finished for the refused run")
}

// TestBlockedShellCallCarriesItsReason: a guard rule and the cwd rule each
// reject the call with the rule as the reason.
func TestBlockedShellCallCarriesItsReason(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{`{"cmd":"ls","cwd":"../elsewhere"}`, "cwd outside the project"},
		{`{"cmd":"sudo ls"}`, "denied by rule privilege"},
	} {
		rec := &event.Recorder{}
		_, _, _ = setupCfg(t, []llm.Message{
			assistant(call("1", "run_shell", tc.args)),
			{Role: llm.RoleAssistant, Content: "ok"},
		}, nil, Config{Sink: rec, MaxSteps: 3})
		got := rejectedEvents(rec)
		if len(got) != 1 || !strings.Contains(got[0].Reason, tc.want) || got[0].Refused {
			t.Fatalf("%s: tool_rejected %+v", tc.args, got)
		}
	}
}
