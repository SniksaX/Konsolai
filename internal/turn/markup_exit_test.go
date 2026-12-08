package turn

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

const leakedMarkup = "<tool_call><function=finish><parameter=summary>all done</parameter></function></tool_call>"

// TestLeakedMarkupFallbackExitsLikeTheStallStop: when the model answers with
// tool-call markup twice, no answer is shown, so the turn ends with the same
// exit code as the stall stop (5), not 0. The plain line is still printed and
// the raw markup never is.
func TestLeakedMarkupFallbackExitsLikeTheStallStop(t *testing.T) {
	p := &mcpProvider{script: []llm.Message{
		{Role: llm.RoleAssistant, Content: leakedMarkup},
		{Role: llm.RoleAssistant, Content: leakedMarkup},
	}}
	r, _, _ := twoServerRunner(t, p)
	var out, errB bytes.Buffer
	r.Out, r.Err = &out, &errB
	wireTestSink(r, true, false)
	res := r.RunTurn(context.Background(), Request{Text: "What is in billy?", Intent: "lookup", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 5 {
		t.Fatalf("exit %d, want 5 like the stall stop", res.ExitCode)
	}
	if !strings.Contains(out.String(), "tool-call markup instead of text") {
		t.Fatalf("the plain line is gone: %q", out.String())
	}
	if shown := out.String() + errB.String(); strings.Contains(shown, "<tool_call>") || strings.Contains(shown, "<function=") {
		t.Fatalf("raw markup was rendered:\n%s", shown)
	}
}

// TestLeakedMarkupInFinishSummaryExitsNonZero: the same fallback through the
// finish tool's summary.
func TestLeakedMarkupInFinishSummaryExitsNonZero(t *testing.T) {
	p := &mcpProvider{script: []llm.Message{finishCall(leakedMarkup)}}
	r, _, _ := twoServerRunner(t, p)
	var out bytes.Buffer
	r.Out = &out
	wireTestSink(r, true, false)
	res := r.RunTurn(context.Background(), Request{Text: "What is in billy?", Intent: "lookup", Yes: true, Cwd: t.TempDir(), New: true})
	if res.ExitCode != 5 {
		t.Fatalf("exit %d, want 5", res.ExitCode)
	}
	if strings.Contains(out.String(), "<tool_call>") {
		t.Fatalf("raw markup was rendered: %q", out.String())
	}
}
