package turn

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sysctx"
)

// TestAnswerStreamEmitsDeltaAndEnd proves the wired path emits the streamed
// answer as data (TextDelta per chunk, one AnswerEnded stream) instead of the
// legacy renderer writes.
func TestAnswerStreamEmitsDeltaAndEnd(t *testing.T) {
	client, _ := newBatch2Provider(t, llm.Message{Role: llm.RoleAssistant, Content: "first line\nsecond line\n"})
	r := batch2Runner(t, client)
	var out strings.Builder
	r.Out = &out
	sink := &event.Recorder{}
	r.Sink = sink
	code, answer, _, _, _ := r.runAnswer(context.Background(), client, client, sysctx.Snapshot{}, nil, nil,
		"show me", "", agent.AnswerPrompt, false, Request{Plain: true},
		intent.Decision{Intent: intent.Answer}, 0)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var deltas, ended int
	var streamed strings.Builder
	busyOn, busyOff := 0, 0
	for _, e := range sink.Events() {
		switch v := e.(type) {
		case event.TextDelta:
			deltas++
			streamed.WriteString(v.Text)
		case event.AnswerEnded:
			if v.Kind != event.AnswerStream {
				t.Fatalf("kind %q", v.Kind)
			}
			ended++
			if v.Text != answer {
				t.Fatalf("AnswerEnded text %q, want %q", v.Text, answer)
			}
		case event.Busy:
			if v.ID == "answer" {
				if v.On {
					busyOn++
				} else {
					busyOff++
				}
			}
		}
	}
	if deltas == 0 {
		t.Fatal("no TextDelta events")
	}
	if ended != 1 {
		t.Fatalf("AnswerEnded events = %d", ended)
	}
	if strings.TrimSpace(streamed.String()) != strings.TrimSpace(answer) {
		t.Fatalf("streamed deltas %q do not match answer %q", streamed.String(), answer)
	}
	if busyOn == 0 || busyOff == 0 {
		t.Fatalf("Busy answer on/off = %d/%d", busyOn, busyOff)
	}
	if out.Len() != 0 {
		t.Fatalf("legacy renderer wrote to Out with a wired sink: %q", out.String())
	}
}
