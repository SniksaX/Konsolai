package turn

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/team"
)

// A page gets what a worker thinks and writes as one state, not too often and without old
// thoughts, and its steps as they are.
func TestWhatAWorkerDoesNow(t *testing.T) {
	page := &lockedLog{}
	sink := newMemberSink(page, "api").(*memberSink)
	at := time.Unix(0, 0)
	sink.clock = func() time.Time { return at }
	wants := func(what string, want ...event.Event) {
		t.Helper()
		got := page.all()
		page.events = nil
		if len(got) != len(want) {
			t.Fatalf("%s: %+v", what, got)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: %+v, want %+v", what, got[i], want[i])
			}
		}
	}

	sink.Emit(event.ModelStatus{Phase: event.ModelWaitingFirstToken})
	wants("the call begins", event.AgentNow{Agent: "api", Phase: event.ModelWaitingFirstToken})
	sink.Emit(event.ModelStatus{Phase: event.ModelThinking, Tokens: 1})
	sink.Emit(event.ReasoningDelta{Delta: "First "})
	sink.Emit(event.ReasoningDelta{Delta: "the "})
	wants("the same moment", event.AgentNow{Agent: "api", Phase: event.ModelThinking, Tokens: 1})
	at = at.Add(nowEvery)
	sink.Emit(event.ReasoningDelta{Delta: "routes."})
	wants("later", event.AgentNow{Agent: "api", Phase: event.ModelThinking, Tokens: 1, Text: "First the routes."})
	sink.Emit(event.ToolOutput{ID: "1", Delta: "ok"})
	wants("the output of a command")

	step := event.ToolStarted{ID: "1", Tool: "read_file"}
	sink.Emit(step)
	step.Agent = "api"
	wants("a step", event.AgentNow{Agent: "api"}, step)
	sink.Emit(event.ModelStatus{Phase: event.ModelWaitingFirstToken})
	wants("the next call", event.AgentNow{Agent: "api", Phase: event.ModelWaitingFirstToken})

	// A command can hang, so the page knows what runs and since when.
	at = time.UnixMilli(5000)
	run := event.ToolStarted{ID: "2", Tool: "run_shell", Args: "npm test"}
	sink.Emit(run)
	run.Agent = "api"
	wants("a command", event.AgentNow{Agent: "api", Phase: event.NowCommand, Text: "npm test", Since: 5000}, run)
	ended := event.ToolFinished{ID: "2", Name: "run_shell", OK: true}
	sink.Emit(ended)
	ended.Agent = "api"
	wants("its end", event.AgentNow{Agent: "api"}, ended)

	// The page gets all of the lead, as in a turn without a team, and its state too.
	lead := newMemberSink(page, team.LeadName)
	thinks := event.ModelStatus{Phase: event.ModelThinking, Tokens: 1}
	lead.Emit(thinks)
	lead.Emit(event.ReasoningDelta{Delta: "I wait."})
	wants("the lead", event.AgentNow{Agent: team.LeadName, Phase: event.ModelThinking, Tokens: 1}, thinks, event.ReasoningDelta{Delta: "I wait."})

	if got := lastText("x" + strings.Repeat("é", nowText/2)); got != strings.Repeat("é", nowText/2) {
		t.Errorf("a long thought has %d bytes", len(got))
	}
	if got := lastText(strings.Repeat("é", nowText) + "x"); len(got) != nowText-1 || !strings.HasPrefix(got, "é") {
		t.Errorf("a cut thought has %d bytes and begins with %q", len(got), got[:2])
	}
	if sink := newMemberSink(&event.Recorder{}, "api"); event.WantsLiveEvents(sink) {
		t.Error("the terminal gets live states")
	}
}
