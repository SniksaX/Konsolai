package web_test

import (
	"slices"
	"strings"
	"testing"
)

// TestTurnFlowOfTheRealCore: the value comes through the real runner, after
// turn_started, and a page that loads during the question gets it too.
func TestTurnFlowOfTheRealCore(t *testing.T) {
	a := startRegenerateServer(t, approvalActDecision, writeMakefileTurn()...)
	turnID, _ := a.postTurnIDs("write a Makefile", "")
	stream := a.openEvents()
	defer stream.close()
	_, frames := nextQuestion(t, stream, "plan_approval")
	types := frameTypes(frames)
	i := slices.Index(types, "turn_flow")
	if i < 1 || types[0] != "turn_started" || slices.Contains(types[i+1:], "turn_flow") {
		t.Fatalf("frames %v", types)
	}
	if got := string(frames[i].Data); got != `{"data":{"try_first":false},"type":"turn_flow","version":1}` {
		t.Errorf("frame %s", got)
	}
	if _, raw := a.getRaw("/api/turns/active"); !strings.Contains(string(raw), `"try_first":false`) {
		t.Errorf("active turn %s", raw)
	}
	a.cancelTurn(turnID)
	stream.collectUntilClosed()
}
