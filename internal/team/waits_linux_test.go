package team

import (
	"testing"
	"time"
)

// The board says that the lead waits only while it does, so its mark does not turn for nothing.
func TestBoardShowsThatTheLeadWaits(t *testing.T) {
	var team *Team
	state := func() string { return team.Board().Members[0].State }
	var before, during, after string
	b := newBench(t, map[string]string{"a.txt": "a\n"}, map[string][]step{
		leadName: {
			agree("", nil), give(order{"id": "one", "worker": "a", "goal": "One."}),
			then(func() { before = state() }, do("team_wait", obj{})),
			then(func() { after = state() }, do("team_join", obj{"task": "one"})), done("Done."),
		},
		"a": {then(func() {
			for end := time.Now().Add(20 * time.Second); during != "waiting" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				during = state()
			}
		}, write("b.txt", "b\n")), done("Done.")},
	})
	team = b.start(card("a"))
	b.goOn(team)
	if before != "working" || during != "waiting" || after != "working" || state() != "over" {
		t.Errorf("the lead is %q before, %q while it waits, %q after and %q at the end", before, during, after, state())
	}
}
