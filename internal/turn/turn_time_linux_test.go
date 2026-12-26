package turn

import (
	"context"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
)

// The row at the end of a turn has the time of every answer, also of the
// question at the very end, and none of it is work.
func TestTurnRowHasTheTimeOfTheAnswers(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	const wait = 400 * time.Millisecond
	b.user.answer = func(interaction.Question) interaction.Answer {
		time.Sleep(wait)
		return yes()
	}
	b.run(sh("s1", "echo x > extra.txt"))
	asked := len(b.user.asked)
	if asked == 0 {
		t.Fatal("nothing was asked")
	}
	row := b.flowRow()
	if got, want := row["answer_ms"].(float64), float64(asked)*400; got < want || got > want+300 {
		t.Errorf("answer_ms = %v, want about %v", got, want)
	}
	rows, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Tool == store.FlowTool && (r.StartedAt == nil || time.Since(*r.StartedAt) > time.Minute) {
			t.Errorf("the row does not say when the turn ended: %v", r.StartedAt)
		}
	}
}
