package web

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// TestHeldToolOutputIsFlushedAfterAQuietSpell: a command prints one short
// line and then works silently. The held line reaches the page within about
// 600 ms, long before the command ends.
func TestHeldToolOutputIsFlushedAfterAQuietSpell(t *testing.T) {
	lt := &liveTurn{id: "turn-1", session: "s1", workspace: t.TempDir(), startedAt: time.Now()}
	sink := &webSink{turn: lt}
	sink.Emit(event.ToolStarted{ID: "c1", Tool: "run_shell", Mode: "exec"})
	began := time.Now()
	sink.Emit(event.ToolOutput{ID: "c1", Delta: "building...\n"})
	if got, _ := streamedOutput(t, lt, "", "c1"); got != "" {
		t.Fatalf("the short line was sent before the quiet spell: %q", got)
	}
	deadline := began.Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := streamedOutput(t, lt, "", "c1"); got == "building...\n" {
			if waited := time.Since(began); waited > 600*time.Millisecond {
				t.Fatalf("the held line came after %v, want about 500 ms", waited)
			}
			sink.Emit(event.ToolFinished{ID: "c1", Name: "run_shell", OK: true})
			if got, n := streamedOutput(t, lt, "", "c1"); got != "building...\n" || n != 1 {
				t.Fatalf("after finish: %q in %d frames, want the line once", got, n)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the held line never reached the page during a 2 s pause")
}

// TestSplitSecretWithoutPauseIsStillMaskedAndOrdered: chunks that follow each
// other quickly are masked as one stream, and the idle flush never reorders
// them.
func TestSplitSecretWithoutPauseIsStillMaskedAndOrdered(t *testing.T) {
	key := "sk-" + strings.Repeat("Z9", 20)
	lt := &liveTurn{id: "turn-1", session: "s1", workspace: t.TempDir(), startedAt: time.Now()}
	sink := &webSink{turn: lt}
	sink.Emit(event.ToolOutput{ID: "c1", Delta: "step 1\nusing " + key[:12]})
	sink.Emit(event.ToolOutput{ID: "c1", Delta: key[12:] + " now\nstep 2\n"})
	time.Sleep(700 * time.Millisecond)
	sink.Emit(event.ToolOutput{ID: "c1", Delta: "step 3\n"})
	sink.Emit(event.ToolFinished{ID: "c1", Name: "run_shell", OK: true})
	got, _ := streamedOutput(t, lt, "", "c1")
	if strings.Contains(got, key[:12]) || strings.Contains(got, key[12:]) {
		t.Fatalf("the split key leaked: %q", got)
	}
	if !strings.HasPrefix(got, "step 1\nusing [REDACTED") || !strings.HasSuffix(got, " now\nstep 2\nstep 3\n") {
		t.Fatalf("output out of order or changed: %q", got)
	}
}
