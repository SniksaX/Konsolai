package turn

import (
	"bytes"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

const nothingChanged = "The plan was approved, but nothing was changed"

// An approved plan that names files and changes nothing is not finished.
func TestApprovedPlanWithoutAChange(t *testing.T) {
	e := boxEngine(t)
	for name, c := range map[string]struct {
		set   func(b *boxTurn)
		calls []llm.Message
		exit  int
	}{
		"no change":           {nil, []llm.Message{planCall([]string{"a.txt", "b.txt"})}, 5},
		"no change, --yes":    {func(b *boxTurn) { b.yes = true }, []llm.Message{planCall([]string{"a.txt"})}, 5},
		"only looked":         {nil, []llm.Message{planCall([]string{"a.txt"}, "cat a.txt"), sh("s", "cat a.txt")}, 5},
		"changed and back":    {nil, []llm.Message{planCall([]string{"a.txt"}), sh("s1", "echo two > a.txt"), sh("s2", "echo one > a.txt")}, 5},
		"one of two files":    {nil, []llm.Message{planCall([]string{"a.txt", "b.txt"}), write("w", "b.txt", "new\n")}, 0},
		"one of two, command": {nil, []llm.Message{planCall([]string{"a.txt", "b.txt"}, "make"), sh("s", "echo two > a.txt")}, 0},
		"deleted":             {nil, []llm.Message{planCall([]string{"a.txt"}, "rm a.txt"), sh("s", "rm a.txt")}, 0},
		"commands only":       {nil, []llm.Message{planCall(nil, "cat a.txt"), sh("s", "cat a.txt")}, 0},
		"another file":        {nil, []llm.Message{planCall([]string{"a.txt"}, "make"), sh("s", "echo n > n.txt")}, 0},
		"no sandbox":          {func(b *boxTurn) { b.engine = noEngine{} }, []llm.Message{planCall([]string{"a.txt"}, "cat a.txt"), sh("s", "cat a.txt")}, 5},
		"no sandbox, command": {func(b *boxTurn) { b.engine = noEngine{} }, []llm.Message{planCall([]string{"a.txt"}, "echo two > a.txt"), sh("s", "echo two > a.txt")}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBoxTurn(t, e)
			b.intent = "build"
			if c.set != nil {
				c.set(b)
			}
			var errs bytes.Buffer
			b.setup = func(r *Runner) { r.Err = &errs }
			b.run(c.calls...)
			if b.res.ExitCode != c.exit {
				t.Errorf("exit %d (%s), want %d", b.res.ExitCode, b.res.Reason, c.exit)
			}
			want, outcome := "", "finished"
			if c.exit != 0 {
				want, outcome = nothingChanged, "not finished"
			}
			if b.res.Reason != want {
				t.Errorf("reason %q, want %q", b.res.Reason, want)
			}
			if said := strings.Contains(errs.String(), "konsolai: "+nothingChanged+"\n"); said != (c.exit != 0) {
				t.Errorf("the terminal says:\n%s", errs.String())
			}
			if row := b.flowRow(); row["outcome"] != outcome {
				t.Errorf("flow row: %v", row)
			}
		})
	}
}
