package web

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// streamedOutput is the joined tool_output deltas of one tool, in frame order.
func streamedOutput(t *testing.T, lt *liveTurn, agent, id string) (string, int) {
	t.Helper()
	lt.mu.Lock()
	frames := append([]frame(nil), lt.frames...)
	lt.mu.Unlock()
	var b strings.Builder
	n := 0
	for _, f := range frames {
		if f.typ != "tool_output" {
			continue
		}
		d := frameDataOf(t, f)
		data, _ := d["data"].(map[string]any)
		if data == nil {
			data = d
		}
		gotAgent, _ := data["agent"].(string)
		if data["id"] != id || gotAgent != agent {
			continue
		}
		delta, _ := data["delta"].(string)
		b.WriteString(delta)
		n++
	}
	return b.String(), n
}

// TestLiveToolOutputMasksASecretSplitAcrossChunks: a key in a command's output
// is cut across two tool_output chunks at every position. The page never gets
// it, and the joined output is the masked output, in order. The held tail is
// sent before tool_finished.
func TestLiveToolOutputMasksASecretSplitAcrossChunks(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	out := strings.Repeat("compiling package\n", 4) + "export OPENAI_API_KEY=" + key + "\nok done\n"
	for i := 1; i < len(out); i++ {
		lt := &liveTurn{id: "turn-1", session: "s1", workspace: t.TempDir(), startedAt: time.Now()}
		sink := &webSink{turn: lt}
		sink.Emit(event.ToolStarted{ID: "c1", Tool: "run_shell", Mode: "exec"})
		sink.Emit(event.ToolOutput{ID: "c1", Delta: out[:i]})
		sink.Emit(event.ToolOutput{ID: "c1", Delta: out[i:]})
		sink.Emit(event.ToolFinished{ID: "c1", Name: "run_shell", OK: true})
		got, _ := streamedOutput(t, lt, "", "c1")
		if strings.Contains(got, key) || strings.Contains(got, key[:20]) {
			t.Fatalf("split at %d leaked the key: %q", i, got)
		}
		if !strings.HasPrefix(got, strings.Repeat("compiling package\n", 4)) || !strings.HasSuffix(got, "\nok done\n") {
			t.Fatalf("split at %d changed the output: %q", i, got)
		}
		lt.mu.Lock()
		last := lt.frames[len(lt.frames)-1].typ
		lt.mu.Unlock()
		if last != "tool_finished" {
			t.Fatalf("split at %d: last frame %s, want tool_finished after the flushed tail", i, last)
		}
	}
}

// TestLiveToolOutputNormalTextUnchangedAndOrdered: output with no secret
// reaches the page byte for byte, in order, per agent.
func TestLiveToolOutputNormalTextUnchangedAndOrdered(t *testing.T) {
	lt := &liveTurn{id: "turn-1", session: "s1", workspace: t.TempDir(), startedAt: time.Now()}
	sink := &webSink{turn: lt}
	var want strings.Builder
	for i := 0; i < 40; i++ {
		chunk := "line " + strings.Repeat("y", i%9) + "\n"
		want.WriteString(chunk)
		sink.Emit(event.ToolOutput{Agent: "a1", ID: "c1", Delta: chunk})
		sink.Emit(event.ToolOutput{Agent: "a2", ID: "c1", Delta: "other\n"})
	}
	sink.Emit(event.ToolOutput{Agent: "a1", ID: "c1", Truncated: true})
	sink.Emit(event.ToolFinished{Agent: "a2", ID: "c1", Name: "run_shell", OK: true})
	got, n := streamedOutput(t, lt, "a1", "c1")
	if got != want.String() {
		t.Fatalf("a1 output changed:\n%q\nwant\n%q", got, want.String())
	}
	if n < 2 {
		t.Fatalf("%d frames: the output was held until the end", n)
	}
	other, _ := streamedOutput(t, lt, "a2", "c1")
	if other != strings.Repeat("other\n", 40) {
		t.Fatalf("a2 output %q", other)
	}
}
