package web_test

import (
	"net/http"
	"testing"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// TestRegenerateCarriesTheComposerModel: Retry replays the stored message
// through regenerate and must send the composer's model with it. The server
// checks that model like a new turn's: an unknown one is refused (400) and the
// stored answer is left alone, a configured one starts the turn.
func TestRegenerateCarriesTheComposerModel(t *testing.T) {
	server := startRegenerateServer(t, approvalAnswerDecision, testsupport.ContentMessage("again"))
	id := server.createSession("model")
	server.appendStoredMessage(id, "user", "hello")
	server.appendStoredMessage(id, "assistant", "first answer")

	status, _, _, raw := server.postRegenerate(id, `{"model":"not-a-model"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("unknown model: status %d body %s", status, raw)
	}
	if status, _, _, raw = server.postRegenerate(id, `{"sub_agents":"many"}`); status != http.StatusBadRequest {
		t.Fatalf("unknown sub_agents: status %d body %s", status, raw)
	}
	if info := func() bool { _, i, _ := server.getRegenerateInfo(id); return i.CanRegenerate }(); !info {
		t.Fatal("the refused request changed the session")
	}
	status, turnID, _, raw := server.postRegenerate(id, `{"model":"main","sub_agents":"on"}`)
	if status != http.StatusCreated || turnID == "" {
		t.Fatalf("configured model: status %d body %s", status, raw)
	}
	stream := server.openEvents()
	tail := stream.collectUntilClosed()
	stream.close()
	assertTurnEnd(t, tail, 0, "finished")
}
