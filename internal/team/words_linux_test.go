package team

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// says is a lead or a worker that writes words and calls no tool.
func says(text string) step {
	return func(asked) llm.Message { return llm.Message{Role: llm.RoleAssistant, Content: text} }
}

// A lead that only writes a sentence while its worker works is told once. When it stops
// all the same, the run waits, and "Go on" has the files of the worker.
func TestLeadEndsWithWords(t *testing.T) {
	for _, again := range []bool{false, true} {
		at := make(chan struct{})
		b := newBench(t, sample, map[string][]step{
			leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), then(func() { <-at }, says("The task is given. I wait for it.")), joins("true")},
			"api":    {write("app/api.py", apiPy), hang(at), done("notes() is there.")},
		})
		if again {
			b.model.scripts[leadName][3] = says("I wait for it.")
		} else {
			b.model.scripts["api"][1] = then(func() { close(at) }, done("notes() is there."))
		}
		team := b.run(card("api"))
		told := 0
		for _, m := range b.model.calls(leadName)[3].Messages {
			if m.Role == llm.RoleSystem && strings.Contains(m.Content, "others still work for you") {
				told++
			}
		}
		if told != 1 {
			t.Errorf("the lead was told %d times", told)
		}
		if again {
			line := team.Board().Line
			if line.State != RunPaused || line.Why == "" || team.Snapshot().task("api-1").Status != Paused {
				t.Fatalf("the run must wait: %+v %+v", line, team.Snapshot().task("api-1"))
			}
			if _, err := os.Stat(filepath.Join(b.project, "app/api.py")); err == nil {
				t.Error("a file is in the project without a question")
			}
			b.script(leadName, joins("true"))
			b.goOn(team)
		}
		b.status(team, map[string]Status{"api-1": Joined})
		if !team.Snapshot().Closed || readFile(t, b.project, "app/api.py") != apiPy {
			t.Error("the work of the worker is not there at the end")
		}
	}
}
