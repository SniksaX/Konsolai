package web_test

import (
	"net/http"
	"net/url"
	"testing"
)

// TestFinishedTurnAnswers204AtOnce pins the session stream rule: once the turn
// stream has delivered stream_closed, GET /events?session=<id> must answer 204
// without waiting for the active slot to be cleared after the fact.
func TestFinishedTurnAnswers204AtOnce(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID, sessionID := server.postTurnIDs("write a file", "")
	stream := server.openEvents()
	_, questionFrame := stream.collectUntilQuestion()
	question := questionFrame.question(t)
	server.answerQuestion(turnID, question.QuestionID, "approve")
	tail := stream.collectUntilClosed()
	stream.close()
	assertTurnEnd(t, tail, 0, "finished")

	resp, err := server.browser.Get(server.base + "/events?session=" + url.QueryEscape(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("finished session stream: status %d, want 204", resp.StatusCode)
	}
}
