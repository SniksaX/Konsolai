package ui_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// liveVisibilitySequence is the scripted historical event stream the byte
// comparison renders: one of every kind the terminal sink understands, in an
// order a real turn produces.
func liveVisibilitySequence() []event.Event {
	return []event.Event{
		event.TurnStarted{Session: "s", Intent: "act", Model: "test"},
		event.Busy{ID: "understanding", Label: "understanding", On: true},
		event.Busy{ID: "understanding", On: false},
		event.Busy{ID: "agent-step", Label: "planning", On: true},
		event.Busy{ID: "agent-step", On: false},
		event.PlanShown{Plan: event.Plan{
			Summary: "plan: write a.go", Steps: []string{"write a.go"}, Files: []string{"a.go"},
		}},
		event.ToolStarted{ID: "1", Tool: "read_file", Summary: "read_file a.go", InPlan: true},
		event.ToolFinished{ID: "1", OK: true, Meta: "3 lines", Duration: 1200 * time.Millisecond},
		event.ToolRejected{ID: "2", Tool: "write_file", Reason: "outside the approved plan"},
		event.TextDelta{Text: "hello "},
		event.TextDelta{Text: "world\n"},
		event.AnswerEnded{Text: "hello world\n", Kind: event.AnswerStream},
		event.DiffStat{Files: []string{"a.go | 2 +-"}},
		event.Notice{Level: event.LevelWarn, Text: "watch out"},
		event.TurnEnded{Status: "finished", ExitCode: 0},
	}
}

// liveVisibilityKinds is the interleaved live-visibility stream: one of each new
// kind between every pair of historical events.
func liveVisibilityKinds() []event.Event {
	return []event.Event{
		event.ModelStatus{Phase: event.ModelWaitingFirstToken, Tokens: 0, ElapsedMS: 0},
		event.ModelStatus{Phase: event.ModelStreaming, Tokens: 17, ElapsedMS: 250},
		event.ToolOutput{ID: "1", Delta: "live chunk\n"},
		event.ToolOutput{ID: "1", Delta: "", Truncated: true},
		event.FileChanged{Path: "a.go", IsNew: true, LinesAdded: 2, LinesRemoved: 0, Diff: "diff", OriginalBytes: 4},
	}
}

// renderTerminalSequence renders events through the real terminal sink.
func renderTerminalSequence(events []event.Event, opts ui.EventSinkOptions) (out, errw string) {
	var outBuf, errBuf bytes.Buffer
	opts.Out = &outBuf
	opts.Err = &errBuf
	sink := ui.NewEventSink(opts)
	for _, e := range events {
		sink.Emit(e)
	}
	return outBuf.String(), errBuf.String()
}

// TestNewEventKindsAreIgnoredByTerminalSink is the TERMINAL FROZEN guard: the
// v0.8 live-visibility kinds must change no terminal byte. A stream with the new
// kinds interleaved renders exactly the bytes of the same stream without them,
// in both the default and the plain mode; the new kinds alone render nothing.
func TestNewEventKindsAreIgnoredByTerminalSink(t *testing.T) {
	historical := liveVisibilitySequence()
	live := liveVisibilityKinds()

	interleaved := make([]event.Event, 0, len(historical)+(len(historical)-1)*len(live))
	for index, e := range historical {
		interleaved = append(interleaved, e)
		if index < len(historical)-1 {
			interleaved = append(interleaved, live...)
		}
	}

	for _, opts := range []struct {
		name string
		opts ui.EventSinkOptions
	}{
		{"default", ui.EventSinkOptions{}},
		{"plain", ui.EventSinkOptions{Plain: true}},
	} {
		t.Run(opts.name, func(t *testing.T) {
			wantOut, wantErr := renderTerminalSequence(historical, opts.opts)
			gotOut, gotErr := renderTerminalSequence(interleaved, opts.opts)
			if gotOut != wantOut {
				t.Fatalf("stdout differs with the live kinds\n got: %q\nwant: %q", gotOut, wantOut)
			}
			if gotErr != wantErr {
				t.Fatalf("stderr differs with the live kinds\n got: %q\nwant: %q", gotErr, wantErr)
			}
			if strings.TrimSpace(wantOut) == "" {
				t.Fatal("the historical sequence rendered no bytes; the comparison is empty")
			}

			// The live kinds alone render nothing at all.
			liveOut, liveErr := renderTerminalSequence(live, opts.opts)
			if liveOut != "" || liveErr != "" {
				t.Fatalf("the live kinds alone rendered %q / %q", liveOut, liveErr)
			}
		})
	}
}
