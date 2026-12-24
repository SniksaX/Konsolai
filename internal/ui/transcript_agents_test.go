package ui

import (
	"bytes"
	"strconv"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// agentFrames is a scout's run as the terminal sink receives it: started 12s
// before the fixed clock, one model call, one described step.
func agentFrames(sink *EventSink) {
	start := time.Unix(1_700_000_000, 0).Add(-12 * time.Second).UTC().Format(time.RFC3339Nano)
	sink.Emit(event.AgentStarted{Agent: "a1", Name: "repo-scan", Task: "scan the repo", Effort: "max", StartedAt: start})
	sink.Emit(event.AgentStarted{Agent: "a2", Name: "deps-check", Task: "check the deps", StartedAt: start})
	sink.Emit(event.ModelCall{Agent: "a1", PromptTokens: intp(1200), CompletionTokens: intp(300)})
	sink.Emit(event.ToolStarted{Agent: "a1", ID: "c1", Tool: "run_shell", Summary: "go list ./...", Description: "List the packages"})
	sink.Emit(event.ToolOutput{Agent: "a1", ID: "c1", Delta: "example/internal/app\n"})
}

// TestTranscriptAgentsBlock (v0.9.0): while a turn runs, the agents are a
// compact block like the to-do block, one line per agent (name, status,
// current step, tokens, time), redrawn in place under the transcript, cut to
// the terminal width; it is printed once in its final state at the end and
// nothing redraws after the turn.
func TestTranscriptAgentsBlock(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			w := min(width, 100)
			spin := " " + spinFrame(sink.tr.now()) + " "
			sink.Emit(event.ToolStarted{ID: "s1", Tool: "scout", Summary: "scout", Description: "Send two scouts"})
			agentFrames(sink)
			step := ""
			if width >= 80 {
				step = "  List the packages"
			}
			// The agent's output never reaches the lead's transcript.
			trWant(t, scr, spin+"Send two scouts"+map[bool]string{true: "       scout"}[width >= 80], "",
				trRow(w, spin+"repo-scan  running"+step, "1.5k tok    12s"),
				trRow(w, spin+"deps-check  running", "12s"), "",
				trRow(w, " Working   0s", "ctrl+c stops"))
			sink.Emit(event.AgentEnded{Agent: "a2", Name: "deps-check", Status: event.AgentDone, TokensIn: 400, TokensOut: 50, DurationMS: 3000})
			sink.Emit(event.AgentEnded{Agent: "a1", Name: "scanner", Status: event.AgentFailed, TokensIn: 2000, TokensOut: 400, DurationMS: 12500})
			sink.Emit(event.ToolFinished{ID: "s1", Name: "scout", OK: true, Duration: 13 * time.Second})
			sink.Emit(event.TurnEnded{Status: event.StatusFinished})
			want := []string{trRow(w, " ✓ Send two scouts"+map[bool]string{true: "       scout"}[width >= 80], "13s"), "",
				trRow(w, " ✗ scanner  failed"+step, "2.4k tok    13s"),
				trRow(w, " ✓ deps-check  done", "450 tok   3.0s")}
			trWant(t, scr, want...)
			noWrap(t, width, scr.lines())
			// Nothing redraws after the turn: a later line lands under it.
			sink.Emit(event.Notice{Text: "next"})
			trWant(t, scr, append(want, " next")...)
		})
	}
}

// TestTranscriptAgentsBlockWithAnswer: the block is committed once when the
// answer starts, above the answer, and is not printed again at the turn end.
func TestTranscriptAgentsBlockWithAnswer(t *testing.T) {
	sink, scr, _ := trSink(t, 80)
	agentFrames(sink)
	sink.Emit(event.AgentEnded{Agent: "a1", Status: event.AgentDone, TokensIn: 10, TokensOut: 5, DurationMS: 1000})
	sink.Emit(event.AgentEnded{Agent: "a2", Status: event.AgentStopped, DurationMS: 2000})
	sink.Emit(event.AnswerEnded{Text: "", Kind: event.AnswerStream})
	sink.Emit(event.TurnEnded{Status: event.StatusFinished})
	trWant(t, scr, trRow(80, " ✓ repo-scan  done  List the packages", "15 tok   1.0s"), trRow(80, " – deps-check  stopped", "2.0s"))
}

// TestAgentFramesNonTTYUnchanged: the historical (non-TTY) sink does not opt
// into live frames, and a scout forwards its frames only to a parent that does
// (event.WantsLiveEvents), so a non-TTY run never receives an agent frame and
// its bytes stay those of the parent's summary row.
func TestAgentFramesNonTTYUnchanged(t *testing.T) {
	var out, errw bytes.Buffer
	sink := NewEventSink(EventSinkOptions{Out: &out, Err: &errw, ShowSummary: true})
	if event.WantsLiveEvents(sink) {
		t.Fatal("the non-TTY sink opted into live frames: scouts would forward to it")
	}
	// The lead's own frames still print as before; agent_started/ended print nothing.
	sink.Emit(event.AgentStarted{Agent: "a1", Name: "repo-scan", Task: "scan"})
	sink.Emit(event.AgentEnded{Agent: "a1", Status: event.AgentDone})
	if out.Len() != 0 || errw.Len() != 0 {
		t.Fatalf("non-TTY sink printed agent frames: %q %q", out.String(), errw.String())
	}
}
