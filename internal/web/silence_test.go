package web_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// assertContiguousIDs checks every SSE id is strictly the previous one plus one.
// A dropped frame shows up as a gap, a repeated id as a duplicate: both break
// the browser's reconnect/dedupe contract.
func assertContiguousIDs(t *testing.T, frames []approvalFrame) {
	t.Helper()
	want := uint64(1)
	for _, f := range frames {
		got, err := strconv.ParseUint(f.ID, 10, 64)
		if err != nil {
			t.Fatalf("frame %q has id %q: %v", f.Type, f.ID, err)
		}
		if got != want {
			t.Fatalf("frame %q id %d, want %d (duplicate or missed frame); stream %v", f.Type, got, want, frameTypes(frames))
		}
		want++
	}
}

// TestSilentModelKeepsSSEAlive reproduces a long silent model call: the answer
// reply stays silent for several injected keepalive intervals. The stream must
// stay open (keepalive comments arrive, no terminal frame), then deliver the
// turn frames after the silence and close once, with no duplicate or missed id.
func TestSilentModelKeepsSSEAlive(t *testing.T) {
	release := make(chan struct{})
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil,
		func(o *web.Options) { o.KeepAlive = 25 * time.Millisecond },
		nil,
		testsupport.ContentMessage("the slow answer"),
	)
	server.provider.HoldNextReply(release)

	turnID, _ := server.postTurnIDs("say hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	// The model is silent: the connection stays open and keepalive comments
	// arrive for several intervals. No terminal frame may be delivered.
	during := stream.waitForKeepalives(3)
	for _, f := range during {
		if f.Type == "turn_ended" || f.Type == "stream_closed" {
			t.Fatalf("turn ended during the silent model call: %v", frameTypes(during))
		}
	}

	// The same connection delivers the turn frames after the silence.
	close(release)
	tail := stream.collectUntilClosed()
	all := append(append([]approvalFrame(nil), during...), tail...)
	assertContiguousIDs(t, all)

	if len(all) == 0 || all[0].Type != "turn_started" {
		t.Fatalf("first frame %v, want turn_started", frameTypes(all))
	}
	answerFrames := 0
	for _, f := range tail {
		if f.Type == "text_delta" || f.Type == "answer_ended" {
			answerFrames++
		}
	}
	if answerFrames == 0 {
		t.Fatalf("no answer frame after the silence; frames %v", frameTypes(tail))
	}
	if len(tail) < 2 || tail[len(tail)-2].Type != "turn_ended" || tail[len(tail)-1].Type != "stream_closed" {
		t.Fatalf("stream tail %v, want turn_ended then stream_closed", frameTypes(tail))
	}
	assertTurnEnd(t, tail, 0, "finished")
}

// TestSlowConsumerLosesNoFrames drives a subscriber that does not read while the
// turn publishes far more frames than the socket buffers: every frame must still
// arrive, in order, once the consumer resumes reading. The old live fan-out
// dropped frames for a slow subscriber, which is how a page could miss both the
// pending question and the terminal frame of a running turn.
func TestSlowConsumerLosesNoFrames(t *testing.T) {
	const frameCount = 400
	big := strings.Repeat("x", 32*1024)
	armed := make(chan struct{})
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, nil,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return func(_ context.Context, _ web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
				<-armed
				for i := 0; i < frameCount; i++ {
					sink.Emit(event.TextDelta{Text: big})
				}
				return turn.Result{}
			}
		})
	turnID, _ := server.postTurnIDs("flood", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	close(armed)

	frames := stream.collectUntilClosed()
	assertContiguousIDs(t, frames)
	deltas := 0
	for _, f := range frames {
		if f.Type == "text_delta" {
			deltas++
		}
	}
	if deltas != frameCount {
		t.Fatalf("received %d text_delta frames, want %d; frames %v", deltas, frameCount, frameTypes(frames))
	}
	if len(frames) < 2 || frames[len(frames)-2].Type != "turn_ended" || frames[len(frames)-1].Type != "stream_closed" {
		t.Fatalf("stream tail %v, want turn_ended then stream_closed", frameTypes(frames))
	}
}
