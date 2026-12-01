package web_test

import (
	"encoding/json"
	"testing"
)

// TestQuestionFrameContract pins the wire shape of a pending question. The
// browser's SSE parser accepts only version-stamped frames
// ({"version":1,"type":"question","data":{...}}), so a bare question object is
// dropped and the turn waits for an answer the page never shows: the orphan
// turn behind the "finished/Send while the server still runs" report.
func TestQuestionFrameContract(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID := server.postTurn("write a file", "")
	stream := server.openEvents()
	defer stream.close()
	_, frame := stream.collectUntilQuestion()
	question := frame.question(t)

	var env struct {
		Version int             `json:"version"`
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(frame.Data, &env); err != nil {
		t.Fatalf("question frame is not JSON: %v (data %s)", err, frame.Data)
	}
	if env.Version != 1 {
		t.Fatalf("question frame version %d, want 1 (data %s)", env.Version, frame.Data)
	}
	if env.Type != "question" {
		t.Fatalf("question frame type %q, want question (data %s)", env.Type, frame.Data)
	}
	var payload approvalQuestion
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		t.Fatalf("decode question payload: %v (data %s)", err, env.Data)
	}
	if payload.QuestionID != question.QuestionID || payload.Kind != question.Kind {
		t.Fatalf("envelope payload %+v does not match question %+v", payload, question)
	}
	if len(payload.Choices) == 0 || !payload.choiceDecision("approve") {
		t.Fatalf("envelope payload choices %+v", payload.Choices)
	}

	// The turn still answers and ends normally.
	server.answerQuestion(turnID, question.QuestionID, "approve")
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
}
