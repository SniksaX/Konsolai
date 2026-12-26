package web_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/testsupport"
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

// TestApprovedPlanWithoutAChangeOnThePage: the page gets the sentence as the
// reason of a failed turn, and finds it again in the session.
func TestApprovedPlanWithoutAChangeOnThePage(t *testing.T) {
	a := startRegenerateServer(t, approvalActDecision, approvalPlan("change a.txt", []string{"a.txt"}, nil), testsupport.FinishCall())
	turnID, sessionID := a.postTurnIDs("change a.txt", "")
	stream := a.openEvents()
	defer stream.close()
	plan, _ := nextQuestion(t, stream, "plan_approval")
	a.answerQuestion(turnID, plan.QuestionID, "approve")
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 5, "failed")
	const reason = `"The plan was approved, but nothing was changed"`
	i := slices.Index(frameTypes(tail), "turn_ended")
	if i < 0 || !strings.Contains(string(tail[i].Data), `"reason":`+reason) {
		t.Errorf("frames %v", tail)
	}
	if _, raw := a.getRaw("/api/sessions/" + sessionID); !strings.Contains(string(raw), `"last_reason":`+reason) {
		t.Errorf("session %s", raw)
	}
}
