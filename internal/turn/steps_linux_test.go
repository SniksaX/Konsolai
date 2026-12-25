package turn

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// steps lists the tool calls of a turn with their place and their lines, first
// as the live events said them and then as the history holds them.
func (b *boxTurn) steps() (live, kept string) {
	b.t.Helper()
	step := func(id, place string, added, removed *int) string {
		s := id
		if place != "" {
			s += " " + place
		}
		if added != nil && removed != nil {
			s += fmt.Sprintf(" +%d -%d", *added, *removed)
		}
		return s + "\n"
	}
	for _, e := range b.sink.snapshot() {
		if f, ok := e.(event.ToolFinished); ok {
			live += step(f.ID, f.Place, f.Added, f.Removed)
		}
	}
	rows, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, r := range store.WithoutFlow(rows) {
		if r.Tool == "finish" {
			continue
		}
		var added, removed *int
		if a, d, ok := tools.EditLines(r.Tool, r.Args, r.Meta); ok && !r.IsError {
			added, removed = &a, &d
		}
		kept += step(r.ToolCallID, r.Place, added, removed)
	}
	return live, kept
}

func TestStepsOfATurn(t *testing.T) {
	e := boxEngine(t)
	off := func(r *Runner) { r.Profile.Safety.Sandbox = "off" }
	edit := func(id, old, text string) llm.Message {
		args, _ := json.Marshal(map[string]string{"path": "n.txt", "old_str": old, "new_str": text})
		return matrixCall(id, "edit_file", string(args))
	}
	for _, tc := range []struct {
		name, flow string
		setup      func(*Runner)
		places     [2]string // of a plain command and of one that needs network
	}{
		{"try first", "try_first", nil, [2]string{"sealed", "network"}},
		{"plan first", "plan_first", nil, [2]string{"sealed", "network"}},
		{"no sandbox", "plan_first", off, [2]string{"host", "host"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBoxTurn(t, e)
			b.flow, b.setup, b.yes, b.repl = tc.flow, tc.setup, tc.flow == "plan_first", true
			b.run(write("w1", "n.txt", "1\n2\n3\n"), edit("e1", "1\n", "a\nb\n"),
				edit("e2", "3\n", ""), sh("s1", "true"), shNeeds("s2", "false", "network"))
			b.want("n.txt", "a\nb\n2\n")
			want := fmt.Sprintf("w1 +3 -0\ne1 +2 -1\ne2 +0 -1\ns1 %s\ns2 %s\n", tc.places[0], tc.places[1])
			if live, kept := b.steps(); live != want || kept != want {
				t.Errorf("live\n%skept\n%swant\n%s", live, kept, want)
			}
		})
	}
}

// A command that was running when the turn was stopped is a step like any other.
func TestStepOfAStoppedTurn(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.yes, b.setup = true, func(r *Runner) { r.Profile.Safety.Sandbox = "off" }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.ctx, b.events = ctx, &cancelOn{traceSink: b.sink, word: "started", cancel: cancel}
	b.run(sh("s1", "true"), sh("s2", "echo started; sleep 30"))
	if b.res.ExitCode == 0 {
		t.Fatal("exit 0 after a stop")
	}
	if live, kept := b.steps(); live != "s1 host\ns2 host\n" || kept != live {
		t.Errorf("live\n%skept\n%s", live, kept)
	}
	rows, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ToolCallID == "s2" && (!r.IsError || r.ExitCode != nil || r.Meta != store.StoppedMeta || !strings.Contains(r.Output, "stopped")) {
			t.Errorf("the stopped command: %+v", r)
		}
	}
}
