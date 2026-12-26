package web

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// A server that stops says that changes wait, also while a question is open.
func TestWaitingChanges(t *testing.T) {
	s := &Server{}
	if n := s.waitingChanges(); n != 0 {
		t.Fatalf("%d sessions wait", n)
	}
	for _, q := range []interaction.Question{
		interaction.HostCommandQuestion("x", "make"),
		interaction.ReviewQuestion("keep?", "", "", []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject}),
	} {
		lt, _ := s.newTurn(context.Background(), q.Kind.String(), "", TurnRequest{})
		lt.pending = map[string]*pendingQuestion{"q": {id: "q", q: q}}
		s.registerTurnLocked(lt)
	}
	if n := s.waitingChanges(); n != 1 {
		t.Errorf("%d sessions wait, want 1", n)
	}
	for n, want := range map[int]string{
		1: "Changes in one session were not kept. They end with this server, and your project is as it was.",
		2: "Changes in 2 sessions were not kept. They end with this server, and your project is as it was.",
	} {
		if got := waitingLine(n); got != want {
			t.Errorf("%q", got)
		}
	}
}
