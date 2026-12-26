package turn

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// takeBack takes back everything that the history of the turn holds.
func (b *boxTurn) takeBack() undo.Result {
	b.t.Helper()
	rows, err := b.mem.ListFileChanges(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	slices.Reverse(rows) // the newest first
	res, err := undo.Apply(b.dir, rows, nil, func(r store.FileChangeRow) error { return b.mem.MarkReverted(context.Background(), r.ID) })
	if err != nil {
		b.t.Fatal(err)
	}
	return res
}

const hostLine = "echo two > a.txt; echo n > new.txt; rm old.txt; echo ran"

// A command outside the sandbox changes the project itself. Its changes are
// shown and undone like all others, with every flow and without a sandbox.
func TestHostCommandChangesAreRecorded(t *testing.T) {
	e := boxEngine(t)
	for _, c := range []struct {
		name, flow string
		setup      func(b *boxTurn)
	}{
		{"try first", "try_first", nil},
		{"plan first", "plan_first", nil},
		{"no safe sandbox", "plan_first", func(b *boxTurn) { b.engine = noEngine{} }},
		{"sandbox off", "plan_first", func(b *boxTurn) { b.setup = func(r *Runner) { r.Profile.Safety.Sandbox = "off" } }},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBoxTurn(t, e)
			b.flow = c.flow
			b.write("old.txt", "old\n", b.dir)
			if c.setup != nil {
				c.setup(b)
			}
			call := shNeeds("h", hostLine, "host")
			if c.flow == "plan_first" {
				b.run(planCall(nil, hostLine), call)
			} else {
				b.run(call)
			}
			if b.res.ExitCode != 0 {
				t.Fatalf("exit %d %s", b.res.ExitCode, b.res.Reason)
			}
			b.want("a.txt", "two\n")
			ch := b.changed()
			if a, n, o := ch["a.txt"], ch["new.txt"], ch["old.txt"]; len(ch) != 3 || a.LinesAdded != 1 || a.LinesRemoved != 1 || !n.IsNew || !o.IsDeleted {
				t.Errorf("events: %+v", ch)
			}
			lacks(t, "the warnings", b.warnings(), "/undo")
			res := b.takeBack()
			if len(res.Restored) != 2 || len(res.Removed) != 1 || len(res.Skipped) != 0 {
				t.Errorf("undo: %+v", res)
			}
			b.want("a.txt", "one\n")
			b.want("old.txt", "old\n")
			b.want("new.txt", "(none)")
		})
	}
}

func TestHostCommandThatFailsOrIsStopped(t *testing.T) {
	e := boxEngine(t)
	t.Run("fails", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.run(shNeeds("h", "echo two > a.txt; exit 3", "host"))
		b.takeBack()
		b.want("a.txt", "one\n")
	})
	t.Run("stopped", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.events = &cancelOn{traceSink: b.sink, word: "written now", cancel: b.stoppable()}
		b.run(shNeeds("h", "echo two > a.txt; echo written now; sleep 30", "host"))
		b.want("a.txt", "two\n")
		if _, ok := b.changed()["a.txt"]; b.res.ExitCode != 130 || !ok {
			t.Errorf("exit %d, events %+v", b.res.ExitCode, b.changed())
		}
		b.takeBack()
		b.want("a.txt", "one\n")
	})
}

// What has no record is named to the user and to the model.
func TestHostCommandNamesWhatUndoMisses(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("big.txt", strings.Repeat("x\n", 600_000), b.dir)
	b.run(shNeeds("h", "echo two > a.txt; echo x >> big.txt; ln -s a.txt link", "host"))
	const note = "this command changed files that /undo does not cover: big.txt, link"
	has(t, "the warnings", b.warnings(), note)
	has(t, "the model's messages", b.model(), note)
	if res := b.takeBack(); len(res.Restored) != 1 {
		t.Errorf("undo: %+v", res)
	}
}

// A file that waits in the sandbox stays when a command outside changes the
// project's version of it.
func TestHostCommandKeepsWhatWaits(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceReject, ""))
	b.run(write("w", "a.txt", "draft\n"), shNeeds("h", "echo host > a.txt; echo b > b.txt", "host"), sh("s", "cat a.txt b.txt | tr '\\n' '-'"))
	has(t, "the model's messages", b.model(), "draft-b-")
	b.want("a.txt", "host\n")
	b.takeBack()
	b.want("a.txt", "one\n")
	b.want("b.txt", "(none)")
}

// Text of a here-document that looks like a path keeps the command in the
// sandbox.
func TestCommentInHereDocumentStaysInTheSandbox(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceApprove, ""))
	b.run(sh("s", "cat >> a.txt <<'EOF'\n/* styles */\n.a { color: red; }\nEOF"))
	if got := b.user.kinds(); got != "keep_files" {
		t.Errorf("asked %s", got)
	}
	b.want("a.txt", "one\n/* styles */\n.a { color: red; }\n")
}
