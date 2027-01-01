package turn

import (
	"fmt"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// Three steps in a row that bring nothing new end a round. A test that fails in
// another way each time is news. The same failure again and a refused step are
// not.
func TestTurnStopsOnlyWithoutNews(t *testing.T) {
	e := boxEngine(t)
	const stopped = "Stopped: three steps in a row brought nothing new"
	const failing = `n=$(cat n 2>/dev/null); echo "x$n" > n; echo "the case ${n:-first} is wrong"; exit 1` + "\n"
	for name, c := range map[string]struct {
		step func(i int) llm.Message
		n    int
		stop bool
	}{
		"other failures": {func(i int) llm.Message { return sh(fmt.Sprint("s", i), "sh t.sh") }, 6, false},
		"same failure":   {func(i int) llm.Message { return sh(fmt.Sprint("s", i), "sh -c 'echo broken; exit 1'") }, 4, true},
		"refused":        {func(i int) llm.Message { return sh(fmt.Sprint("s", i), fmt.Sprintf("echo %d > /etc/shop-%d", i, i)) }, 3, true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("t.sh", failing, b.dir)
			b.at(pick(interaction.ChoiceApprove, ""))
			calls := []llm.Message{write("w", "a.txt", "two\n")}
			for i := range c.n {
				calls = append(calls, c.step(i))
			}
			b.run(append(calls, finishAt("f", "done", nil))...)
			q := b.last()[0]
			if c.stop {
				has(t, "the question", q.Title+q.Detail, stopped)
				if len(b.bodies) < c.n+1 {
					t.Errorf("only %d requests", len(b.bodies))
				}
				return
			}
			lacks(t, "the question", q.Title+q.Detail, "Stopped")
		})
	}
}
