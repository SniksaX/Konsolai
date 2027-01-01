package web

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
)

// The stream keeps only the newest state of each worker, so many of them never push a step
// out, and a secret in a thought is masked.
func TestTheStreamKeepsOneStateOfEachWorker(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	lt := &liveTurn{id: "turn-1", session: "s1", workspace: t.TempDir(), startedAt: time.Now()}
	sink := &webSink{turn: lt}
	sink.Emit(event.ToolStarted{Agent: "api", ID: "c1", Tool: "read_file"})
	for range ringMax {
		sink.Emit(event.AgentNow{Agent: "api", Phase: event.ModelThinking, Text: "old"})
		sink.Emit(event.AgentNow{Agent: "page", Phase: event.ModelThinking, Text: "old"})
	}
	sink.Emit(event.AgentNow{Agent: "api", Phase: event.ModelThinking, Text: "the key is " + key})
	lt.mu.Lock()
	defer lt.mu.Unlock()
	if len(lt.frames) != 3 || lt.frames[0].typ != "tool_started" || lt.frames[1].of != "page" || lt.frames[2].of != "api" {
		t.Fatalf("%d frames: %+v", len(lt.frames), lt.frames)
	}
	if got := string(lt.frames[2].data); strings.Contains(got, key) || !strings.Contains(got, "the key is") {
		t.Errorf("the thought: %s", got)
	}
}
