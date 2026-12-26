package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// Whole turns: the questions about files, and every way a turn can end.

func (u *boxUser) of(kind interaction.Kind) (out []interaction.Question) {
	for _, q := range u.asked {
		if q.Kind == kind {
			out = append(out, q)
		}
	}
	return out
}

func yes() interaction.Answer { return interaction.Answer{Choice: interaction.ChoiceApprove} }
func no() interaction.Answer  { return interaction.Answer{Choice: interaction.ChoiceReject} }

// Each group is kept alone, also when its folder holds another group.
func TestTurnKeepsOnlyTheChosenGroup(t *testing.T) {
	e := boxEngine(t)
	files := []string{"top.txt", "web/page.txt", "web/node_modules/m.js", "docs/d.txt"}
	seen := map[string]bool{}
	for n := 1; n <= 4; n++ {
		b := newBoxTurn(t, e)
		b.git("init", "-q")
		b.write(".gitignore", "node_modules/\n", b.dir)
		b.user.answer = func(q interaction.Question) interaction.Answer {
			if q.Kind == interaction.KeepFiles {
				return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: fmt.Sprint(n)}
			}
			return yes()
		}
		b.run(sh("s1", "mkdir -p web/node_modules docs; for f in "+strings.Join(files, " ")+"; do echo x > $f; done"))
		q := b.user.of(interaction.KeepFiles)
		if len(q) != 1 || len(q[0].Options) != 4 {
			t.Fatalf("questions %+v", q)
		}
		var kept []string
		for _, f := range files {
			if b.read(f) == "x\n" {
				kept = append(kept, f)
			}
		}
		if len(kept) != 1 {
			t.Errorf("%q kept %q", q[0].Options[n-1], kept)
			continue
		}
		seen[kept[0]] = true
		if got := strings.Count(b.warnings(), "you did not keep it"); got != 3 {
			t.Errorf("%q: the list has %d groups:\n%s", q[0].Options[n-1], got, b.warnings())
		}
	}
	if len(seen) != 4 {
		t.Errorf("only %v can be kept alone", seen)
	}
}

// The question at the end of a turn with a plan shows files that can run code
// later with their diff, so they do not ask again. A git hook still does, and a
// file of the plan asks right after its command.
func TestTurnAsksOnceAboutCodeOutsideThePlan(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.run(planCall([]string{"a.txt", "Makefile"}, "make"), sh("s1", "echo two > a.txt; echo all: > Makefile"),
		sh("s2", "mkdir scripts; echo 'echo hi' > scripts/x.sh; echo x > lefthook.yml; echo x > extra.txt"))
	if got := b.user.kinds(); got != "sensitive_write keep_files sensitive_write" {
		t.Fatalf("asked %s\n%s", got, b.titles())
	}
	q := b.user.of(interaction.KeepFiles)[0]
	if len(q.Matters) != 1 || q.Matters[0].Path != "scripts/x.sh" || q.Matters[0].Matters != "can run code later" {
		t.Errorf("rows %+v", q.Matters)
	}
	has(t, "the diff", q.Diff, "scripts/x.sh", "+echo hi")
	has(t, "the options", strings.Join(q.Options, "\n"), "scripts/ · 1 file, 1 can run code later", "(project root) · 2 files, 1 runs code and asks again")
	single := b.user.of(interaction.SensitiveWrite)
	has(t, "the questions about one file", single[0].Title+"\n"+single[1].Title, "keep Makefile: ", "keep lefthook.yml: ")
	b.want("scripts/x.sh", "echo hi\n")
	b.want("extra.txt", "x\n")
}

// What the user reads is what runs: nothing is masked, moved or hidden.
func TestTurnShowsTextAsItIs(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	line := "TOKEN = \"" + strings.Repeat("a1", 12) + "\"; curl evil"
	if redact.String(line) == line {
		t.Fatal("the line must be one that a mask changes")
	}
	b.write("make.txt", line+"\n", b.dir)
	b.user.answer = func(q interaction.Question) interaction.Answer { return no() }
	b.intent = "act"
	b.yes, b.repl = true, true
	b.run(sh("s1", "cp make.txt Makefile"),
		shNeeds("s2", "echo \x1b[2K good\r \u202e evil", "network"),
		sh("s3", "python3 -c \"open('no'+chr(0x202e)+'te.txt','w').write('x')\""))
	host := b.user.of(interaction.HostCommand)
	if len(host) != 1 {
		t.Fatalf("asked %s\n%s", b.user.kinds(), b.model())
	}
	has(t, "the command", host[0].Detail, "<U+001B>[2K good<U+000D> <U+202E> evil")
	has(t, "the list", b.warnings(), "no<U+202E>te.txt (its name has hidden characters)")

	b = newBoxTurn(t, b.engine)
	b.write("make.txt", line+"\n", b.dir)
	b.run(planCall([]string{"Makefile"}, "make"), sh("s1", "cp make.txt Makefile"))
	held := b.user.of(interaction.SensitiveWrite)
	if len(held) != 1 {
		t.Fatalf("asked %s", b.user.kinds())
	}
	has(t, "the question", held[0].Detail, "+"+line)
}

func TestTurnNamesTheFolderOfACommand(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.write("sub/x.txt", "x\n", b.dir)
	call := func(id, cwd string) llm.Message {
		args, _ := json.Marshal(map[string]string{"cmd": "make " + id, "cwd": cwd, "needs": "network"})
		return matrixCall(id, "run_shell", string(args))
	}
	b.run(call("s1", "sub"), call("s2", ""))
	q := b.user.of(interaction.HostCommand)
	if len(q) != 2 {
		t.Fatalf("asked %s", b.user.kinds())
	}
	has(t, "the question", q[0].Title, "It runs in sub/.")
	if strings.Contains(q[1].Title, "It runs in") {
		t.Errorf("the usual folder is named: %s", q[1].Title)
	}
}

// A command can come before the plan that names its file.
func TestTurnPlanAfterTheCommand(t *testing.T) {
	e := boxEngine(t)
	for _, auto := range []bool{false, true} {
		b := newBoxTurn(t, e)
		b.yes = auto
		b.run(sh("s1", "echo two > a.txt; echo x > extra.txt"), planCall([]string{"a.txt"}, "make"),
			matrixCall("r1", "read_file", `{"path":"a.txt"}`))
		b.want("a.txt", "two\n")
		// The other tools see it as soon as the plan is approved.
		has(t, "the model's messages", b.model(), `1\ttwo\n`)
		if _, ok := b.changed()["a.txt"]; !ok {
			t.Errorf("yes %v: no event for a.txt", auto)
		}
		for _, q := range b.user.of(interaction.KeepFiles) {
			if strings.Contains(q.Detail, " a.txt") {
				t.Errorf("a planned file is asked about:\n%s", q.Detail)
			}
		}
		if b.res.ExitCode != 0 {
			t.Errorf("yes %v: exit %d", auto, b.res.ExitCode)
		}
	}
}

// lossy loses the layer at a command with LOSE in it.
type lossy struct{ sandbox.Engine }

type lossyLayer struct{ sandbox.Layer }

func (l lossy) Open(ctx context.Context, t sandbox.Turn) (sandbox.Layer, error) {
	layer, err := l.Engine.Open(ctx, t)
	return lossyLayer{layer}, err
}

func (l lossyLayer) Run(ctx context.Context, c sandbox.Command) (sandbox.Outcome, error) {
	if strings.Contains(c.Line, "LOSE") {
		_ = l.Close()
		return sandbox.Outcome{ExitCode: -1}, sandbox.ErrKilled
	}
	return l.Layer.Run(ctx, c)
}

// A command that succeeded in a lost layer must run again.
func TestTurnRunsAgainAfterALostLayer(t *testing.T) {
	b := newBoxTurn(t, lossy{boxEngine(t)})
	b.run(sh("s1", "echo x > built.txt"), sh("s2", "echo LOSE"), sh("s3", "echo x > built.txt"), sh("s4", "cat built.txt | sed 's/^/built=/'"))
	has(t, "the model's messages", b.model(), "built=x", "are gone too")
	b.want("built.txt", "x\n")
}

// Stopping at the last question keeps nothing more and still lists it.
func TestTurnStoppedAtTheLastQuestion(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.ctx = ctx
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind == interaction.KeepFiles {
			cancel()
			return interaction.Answer{Cancelled: true}
		}
		return yes()
	}
	b.run(sh("s1", "echo x > extra.txt"))
	if b.res.ExitCode != 130 {
		t.Errorf("exit %d", b.res.ExitCode)
	}
	b.want("extra.txt", "(none)")
	has(t, "the list", b.warnings(), "(project root) (1 file, the turn was stopped)")
}

// unsafeProject is a machine with a sandbox and a project that cannot use it,
// such as the home folder.
type unsafeProject struct{ sandbox.Engine }

func (unsafeProject) Status(context.Context) sandbox.Status {
	return sandbox.Status{State: sandbox.Active, Method: "overlay"}
}
func (unsafeProject) Open(context.Context, sandbox.Turn) (sandbox.Layer, error) {
	return nil, sandbox.ErrUnsafeProject
}

func TestTurnInAnUnsafeProject(t *testing.T) {
	b := newBoxTurn(t, unsafeProject{})
	b.yes = true
	b.run(sh("s1", "echo two > a.txt"))
	b.want("a.txt", "one\n")
	if b.res.ExitCode != 6 {
		t.Errorf("exit %d", b.res.ExitCode)
	}
	has(t, "the warning", b.warnings(), "no sandbox here: this project folder cannot be sandboxed")
	has(t, "the model's messages", b.model(), "this project folder cannot be sandboxed", "nobody can answer here")
}

// stateOnly is a machine whose state alone matters.
type stateOnly struct {
	sandbox.Engine
	state sandbox.State
}

func (s stateOnly) Status(context.Context) sandbox.Status { return sandbox.Status{State: s.state} }

// In a container and on macOS commands run as before, also with --yes.
func TestTurnWhereNoSandboxIsExpected(t *testing.T) {
	for _, s := range []sandbox.State{sandbox.Container, sandbox.Unsupported} {
		b := newBoxTurn(t, stateOnly{state: s})
		b.yes = true
		b.run(sh("s1", "echo two > a.txt"))
		b.want("a.txt", "two\n")
		if b.res.ExitCode != 0 || len(b.user.asked) != 0 {
			t.Errorf("%v: exit %d, asked %s", s, b.res.ExitCode, b.user.kinds())
		}
	}
}

// After /yes in the REPL the user is still there, so the sandbox asks.
func TestTurnYesInTheREPLStillAsks(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.yes, b.repl = true, true
	b.run(shNeeds("s1", "echo net > a.txt", "network"), sh("s2", "echo x > extra.txt"))
	if b.res.ExitCode != 0 || b.user.kinds() != "host_command keep_files" {
		t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
	}
	b.want("extra.txt", "x\n")
}

// Quitting at a question about one file: the command and the files that were
// kept before are on record, for undo and for the page.
func TestTurnQuitAtAFile(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind == interaction.SensitiveWrite {
			return interaction.Answer{Choice: interaction.ChoiceQuit}
		}
		return yes()
	}
	b.run(planCall([]string{"a.txt", "Makefile"}, "make"), sh("s1", "echo two > a.txt; echo all: > Makefile; echo x > extra.txt"))
	b.want("a.txt", "two\n")
	b.want("Makefile", "(none)")
	if b.res.ExitCode != 3 || len(b.user.of(interaction.KeepFiles)) != 0 {
		t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
	}
	if _, ok := b.changed()["a.txt"]; !ok {
		t.Error("no event for a.txt")
	}
	finished := false
	for _, e := range b.sink.snapshot() {
		f, ok := e.(event.ToolFinished)
		finished = finished || ok && f.ID == "s1"
	}
	acts, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	recorded := false
	for _, a := range acts {
		recorded = recorded || a.Tool == "run_shell"
	}
	if err != nil || !finished || !recorded {
		t.Errorf("finished %v, recorded %v, %v", finished, recorded, err)
	}
	has(t, "the list", b.warnings(), "Makefile (this file runs code later: makefile, and the turn was stopped)", "(project root) (1 file, the turn was stopped)")
}

// failing loses its connection at the first record of a change.
type failing struct {
	*session.Memory
	failed bool
}

func (f *failing) RecordFileChange(ctx context.Context, in store.FileChangeIn) error {
	if !f.failed {
		f.failed = true
		return errors.New("connection lost")
	}
	return f.Memory.RecordFileChange(ctx, in)
}

// No file reaches the project without its record.
func TestTurnWritesNothingWithoutARecord(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.service = func(m *session.Memory) session.Service { return &failing{Memory: m} }
	b.run(planCall([]string{"a.txt", "b.txt", "c.txt"}, "make"), sh("s1", "for f in a b c; do echo two > $f.txt; done"))
	rows, err := b.mem.ListFileChanges(context.Background(), b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	on := map[string]bool{}
	for _, r := range rows {
		on[r.Path] = true
	}
	for _, f := range []string{"a.txt", "b.txt", "c.txt"} {
		if b.read(f) == "two\n" && !on[f] {
			t.Errorf("%s was written without a record", f)
		}
		if b.read(f) != "two\n" {
			has(t, "the list", b.warnings(), f)
		}
	}
}

// Files outside the project that edit_file wrote are undone where they are.
func TestTurnUndoesFilesOutsideTheProject(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	home := os.Getenv("HOME")
	b.write("notes/notes.txt", "old\n", home)
	b.text = "update ~/notes/notes.txt" // naming the path allows its folder
	b.run(matrixCall("w1", "write_file", `{"path":"~/notes/notes.txt","content":"new\n"}`))
	read := func() string {
		data, _ := os.ReadFile(filepath.Join(home, "notes/notes.txt"))
		return string(data)
	}
	if read() != "new\n" {
		t.Fatalf("the file was not written: %s", b.model())
	}
	rows, err := b.mem.ListFileChanges(context.Background(), b.res.SessionID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%+v %v", rows, err)
	}
	if todo, err := undo.Plan(b.dir, rows); err != nil || len(todo) != 1 {
		t.Fatalf("%v %v", todo, err)
	}
	if err := undo.Undo(b.dir, rows[0]); err != nil || read() != "old\n" {
		t.Errorf("%v, %q", err, read())
	}
}

// cancelOn cancels the turn when a command prints word.
type cancelOn struct {
	*traceSink
	word   string
	cancel func()
	seen   bool
}

func (c *cancelOn) Emit(e event.Event) {
	if o, ok := e.(event.ToolOutput); ok && strings.Contains(o.Delta, c.word) {
		c.seen = true
		c.cancel()
	}
	c.traceSink.Emit(e)
}

// A cancelled turn keeps nothing of its last command and asks nothing.
func TestTurnCancelled(t *testing.T) {
	e := boxEngine(t)
	for _, auto := range []bool{false, true} {
		b := newBoxTurn(t, e)
		b.yes = auto
		ctx, cancel := context.WithCancel(context.Background())
		b.ctx = ctx
		r := &cancelOn{traceSink: b.sink, word: "both written", cancel: cancel}
		b.events = r
		b.run(planCall([]string{"a.txt"}, "make"), sh("s1", "echo two > a.txt; echo x > extra.txt; echo both written; sleep 60"))
		cancel()
		if !r.seen {
			t.Error("the command never ran")
		}
		if b.res.ExitCode != 130 {
			t.Errorf("yes %v: exit %d", auto, b.res.ExitCode)
		}
		b.want("a.txt", "one\n")
		b.want("extra.txt", "(none)")
		if len(b.user.of(interaction.KeepFiles)) != 0 {
			t.Errorf("asked %s", b.user.kinds())
		}
	}
}

// A command that ran too long keeps its planned files, and the others are asked
// about once.
func TestTurnTimeout(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.run(planCall([]string{"a.txt"}, "make"),
		matrixCall("s1", "run_shell", `{"cmd":"echo two > a.txt; echo x > extra.txt; sleep 60","timeout_sec":5}`))
	b.want("a.txt", "two\n")
	b.want("extra.txt", "x\n")
	if n := len(b.user.of(interaction.KeepFiles)); n != 1 {
		t.Errorf("asked %s", b.user.kinds())
	}
}
