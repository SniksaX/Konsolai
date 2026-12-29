package ui

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// TestRefusedRowsShowTheirReasonInTheREPL: in the TTY transcript a refused
// call shows why (guard rule, repeated command, approval refused, cwd rule),
// at every width; a refused code-running write shows its reason on the
// finish line.
func TestRefusedRowsShowTheirReasonInTheREPL(t *testing.T) {
	for _, width := range trWidths {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			sink, scr, _ := trSink(t, width)
			sink.Emit(event.ToolRejected{ID: "a", Tool: "run_shell", Args: "ls /tmp", Reason: "denied by rule escape: /tmp"})
			sink.Emit(event.ToolRejected{ID: "b", Tool: "run_shell", Args: "pytest", Repeated: true, Reason: "this command already ran at step 2 with exit 0, and it is not run again while nothing changed"})
			sink.Emit(event.ToolRejected{ID: "c", Tool: "write_file", Args: "a.txt", Reason: "approval refused: not that file", Refused: true})
			sink.Emit(event.ToolRejected{ID: "d", Tool: "run_shell", Args: "ls", Reason: "cwd outside the project: ../x"})
			sink.Emit(event.ToolStarted{ID: "e", Tool: "run_shell", Summary: "run_shell bash run.sh", Description: "Run the script"})
			sink.Emit(event.ToolFinished{ID: "e", Name: "run_shell", OK: false, Meta: "run.sh", Error: "approval refused: running run.sh", Duration: time.Millisecond})
			screen := strings.Join(scr.lines(), "\n")
			for _, want := range []string{"rejected\n   │ denied by rule", "not repeated\n   │ this command already", "rejected\n   │ approval refused", "rejected\n   │ cwd outside the", "│ approval refused: running", "pytest"} {
				if !strings.Contains(screen, want) {
					t.Fatalf("missing %q in\n%s", want, screen)
				}
			}
			noWrap(t, width, scr.lines())
		})
	}
}

// TestApprovalRefusalKeepsHistoricalOutput: the historical (non-TTY) sink
// prints nothing for a refusal the approval prompt already showed.
func TestApprovalRefusalKeepsHistoricalOutput(t *testing.T) {
	var out bytes.Buffer
	sink := NewEventSink(EventSinkOptions{Out: &out, Err: &bytes.Buffer{}, Plain: true})
	sink.Emit(event.ToolRejected{ID: "c", Tool: "write_file", Args: "a.txt", Reason: "approval refused", Refused: true})
	if out.Len() != 0 {
		t.Fatalf("historical output changed: %q", out.String())
	}
}
