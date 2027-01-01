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
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// newTryTurn is a turn that works first and asks at the end.
func newTryTurn(t *testing.T, e sandbox.Engine) *boxTurn {
	t.Helper()
	b := newBoxTurn(t, e)
	b.flow = "try_first"
	return b
}

func write(id, path, content string) llm.Message {
	args, _ := json.Marshal(map[string]string{"path": path, "content": content})
	return matrixCall(id, "write_file", string(args))
}

func finishWith(id, check string) llm.Message {
	args, _ := json.Marshal(map[string]string{"summary": "done", "check": check})
	return matrixCall(id, "finish", string(args))
}

// at answers the questions at the end of a turn one after the other. Every
// other question gets a yes. The last answer repeats.
func (b *boxTurn) at(answers ...func(q interaction.Question) interaction.Answer) {
	n := 0
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind != interaction.KeepFiles {
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		f := answers[min(n, len(answers)-1)]
		n++
		return f(q)
	}
}

func pick(c interaction.Choice, text string) func(interaction.Question) interaction.Answer {
	return func(interaction.Question) interaction.Answer { return interaction.Answer{Choice: c, Text: text} }
}

// last are the questions at the end of the turn.
func (b *boxTurn) last() []interaction.Question { return b.user.of(interaction.KeepFiles) }

func (b *boxTurn) question(n int) string {
	b.t.Helper()
	qs := b.last()
	if len(qs) <= n {
		b.t.Fatalf("only %d questions at the end (%s), exit %d %s\n%s", len(qs), b.user.kinds(), b.res.ExitCode, b.res.Reason, b.warnings())
	}
	return qs[n].Title + "\n" + qs[n].Detail + "\n" + qs[n].Diff
}

// stored is everything the history of the turn holds.
func (b *boxTurn) stored() string {
	b.t.Helper()
	msgs, err := b.mem.LoadMessages(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	rows, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	var out strings.Builder
	for _, m := range msgs {
		fmt.Fprintf(&out, "%s: %s %s\n", m.Role, m.Content, m.ToolCalls)
	}
	for _, r := range rows {
		fmt.Fprintf(&out, "%s %s %s %s\n", r.Tool, r.Args, r.Output, r.Meta)
	}
	return out.String()
}

func (b *boxTurn) flowRow() map[string]any {
	b.t.Helper()
	rows, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	var out map[string]any
	for _, r := range rows {
		if r.Tool == store.FlowTool {
			if out != nil {
				b.t.Fatal("two flow rows")
			}
			if err := json.Unmarshal(r.Args, &out); err != nil {
				b.t.Fatal(err)
			}
		}
	}
	return out
}

func lacks(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(text, p) {
			t.Errorf("%s contains %q:\n%s", what, p, text)
		}
	}
}

const testScript = "#!/bin/sh\ntest \"$(cat add.txt)\" = 4 || { echo want 4; exit 1; }\necho all good\n"

// The whole way: a test fails, the model fixes the code, the check runs again
// on exactly what is offered, and one question decides.
func TestTryFirstTurn(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("add.txt", "3\n", b.dir)
	b.write("test.sh", testScript, b.dir)
	b.at(func(q interaction.Question) interaction.Answer {
		b.want("add.txt", "3\n") // nothing is in the project before the yes
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	})
	b.run(sh("s1", "sh test.sh"), write("w1", "add.txt", "5\n"), sh("s2", "sh test.sh"),
		write("w2", "add.txt", "4\n"), sh("s3", "sh test.sh"), finishWith("f", "sh test.sh"))
	if b.res.ExitCode != 0 || b.user.kinds() != "keep_files" {
		t.Fatalf("exit %d %s, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
	}
	b.want("add.txt", "4\n")
	q := b.question(0)
	has(t, "the question", q, "Keep these changes? 1 file (+1 -1)\n", "Check, run again on exactly these files:", "  sh test.sh: passed in the sandbox, ",
		"| all good", "changed  add.txt", "-3", "+4")
	lacks(t, "the question", q, "+5", "propose_plan")
	lacks(t, "the first request", b.bodies[0], `"propose_plan"`, "export_doc", "Call propose_plan")
	has(t, "the first request", b.bodies[0], "You work in a sandbox copy of the project", "The one command that shows best")
	has(t, "the history", b.stored(), "proposed add.txt. Nothing is in the project yet.", "kept. These files are in the project now: add.txt.")
	row := b.flowRow()
	if row["flow"] != "try_first" || row["outcome"] != "kept" || row["questions"] != 1.0 || row["check"] != "exit 0" || row["kept"] != 1.0 {
		t.Errorf("flow row: %v", row)
	}
	changes, err := b.mem.ListFileChanges(context.Background(), b.res.SessionID)
	if err != nil || len(changes) != 1 {
		t.Fatalf("undo rows: %v %v", changes, err)
	}
	if err := undo.Undo(b.dir, changes[0]); err != nil {
		t.Fatal(err)
	}
	b.want("add.txt", "3\n")
}

func TestTryFirstNo(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceReject, ""))
	b.run(write("w", "a.txt", "two\n"), write("n", "sub/new.txt", "n\n"), sh("s", "rm -f gone; echo x > c.txt"))
	if b.res.ExitCode != 6 || len(b.last()) != 1 {
		t.Fatalf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
	}
	b.want("a.txt", "one\n")
	if _, err := os.Lstat(filepath.Join(b.dir, "sub")); err == nil {
		t.Error("a folder was left")
	}
	b.want("c.txt", "(none)")
	has(t, "the question", b.question(0), "Not tested since the last edit")
	has(t, "the history", b.stored(), "dropped. The user did not keep them. None of the changes of this turn is in the project.")
	if row := b.flowRow(); row["outcome"] != "dropped" {
		t.Errorf("flow row: %v", row)
	}
}

// "change" goes on in the same sandbox with what the user typed.
func TestTryFirstChange(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceChange, "use three"), pick(interaction.ChoiceApprove, ""))
	b.run(write("w1", "a.txt", "two\n"), write("w2", "b.txt", "b\n"), finishWith("f1", ""),
		sh("s", "cat a.txt b.txt | tr '\\n' '-'"), write("w3", "a.txt", "three\n"), finishWith("f2", ""))
	if b.res.ExitCode != 0 || len(b.last()) != 2 {
		t.Fatalf("exit %d %s, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
	}
	b.want("a.txt", "three\n")
	b.want("b.txt", "b\n")
	has(t, "the model's messages", b.model(), "use three", "two-b-", "wants something changed")
	has(t, "the history", b.stored(), "user: use three")
	lacks(t, "the second question", b.question(1), "+two")
	// The page counts turns by the user's messages, and so do the calls.
	calls, err := b.mem.ListLLMCalls(context.Background(), b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	var turns []string
	for _, c := range calls {
		turns = append(turns, fmt.Sprintf("%d.%d", c.Turn, c.Step))
	}
	if got := strings.Join(turns, " "); got != "1.1 1.2 1.3 2.1 2.2 2.3" {
		t.Errorf("the model calls belong to turns %s", got)
	}
}

// Ctrl+C in the REPL's editor sends no signal, but it is a stop all the same.
func TestTryFirstDismissedQuestion(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(func(interaction.Question) interaction.Answer { return interaction.Answer{Cancelled: true} })
	b.run(write("w", "a.txt", "two\n"))
	b.want("a.txt", "one\n")
	if b.res.ExitCode != 130 || b.flowRow()["outcome"] != "stopped" {
		t.Errorf("exit %d, %v", b.res.ExitCode, b.flowRow())
	}
	has(t, "the history", b.stored(), "dropped. The turn was stopped.")
}

// stoppedKept checks the end of a turn that stopped early and was kept.
func (b *boxTurn) stoppedKept(why ...string) {
	b.t.Helper()
	if b.res.ExitCode != ExitDoneWithWarnings {
		b.t.Errorf("exit %d %s", b.res.ExitCode, b.res.Reason)
	}
	has(b.t, "the reason", b.res.Reason, append(why, "stopped early, and the changes were kept", "nobody checked the whole")...)
}

// A limit asks too, with its reason and the last failure, and offers to go on.
func TestTryFirstLimits(t *testing.T) {
	e := boxEngine(t)
	t.Run("same failure, go on", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.at(pick(interaction.ChoiceContinue, ""), pick(interaction.ChoiceApprove, ""))
		fail := "echo try $(date +%N); sh -c 'echo broken; exit 3'"
		calls := []llm.Message{write("w", "a.txt", "two\n")}
		for i := range 5 {
			calls = append(calls, sh(fmt.Sprint("s", i), fail), sh(fmt.Sprint("r", i), fmt.Sprintf("echo look %d", i)))
		}
		calls = append(calls[:len(calls)-1], write("w2", "a.txt", "three\n"))
		b.run(calls...)
		if b.res.ExitCode != 0 || len(b.last()) != 2 {
			t.Fatalf("exit %d %s, asked %s\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), b.model())
		}
		q := b.last()[0]
		has(t, "the question", q.Title+q.Detail, "Stopped: the same command failed the same way", "broken", "exit 3")
		if !q.ChoiceAllowed(interaction.ChoiceContinue) || b.last()[1].ChoiceAllowed(interaction.ChoiceContinue) {
			t.Errorf("choices: %v then %v", q.Choices, b.last()[1].Choices)
		}
		has(t, "the model's messages", b.model(), "The user lets you go on", "this command failed 3 times with the same result")
		b.want("a.txt", "three\n")
	})
	t.Run("same failure, yes", func(t *testing.T) {
		b := newTryTurn(t, e)
		calls := []llm.Message{write("w", "a.txt", "two\n")}
		for i := range 5 {
			calls = append(calls, sh(fmt.Sprint("s", i), "sh -c 'exit 3'"), sh(fmt.Sprint("r", i), fmt.Sprintf("echo look %d", i)))
		}
		b.run(calls...)
		b.want("a.txt", "two\n")
		b.stoppedKept("the same command failed the same way 5 times")
	})
	t.Run("time", func(t *testing.T) {
		old := actWorkLimit
		actWorkLimit = 1
		defer func() { actWorkLimit = old }()
		b := newTryTurn(t, e)
		b.run(write("w", "a.txt", "two\n"), write("w2", "a.txt", "three\n"))
		has(t, "the question", b.question(0), "Stopped: the time limit was reached")
		b.stoppedKept("the time limit was reached")
	})
	t.Run("steps", func(t *testing.T) {
		b := newTryTurn(t, e)
		var calls []llm.Message
		for i := range 200 {
			calls = append(calls, write(fmt.Sprint("w", i), "a.txt", fmt.Sprint(i, "\n")))
		}
		b.run(calls...)
		has(t, "the question", b.question(0), "Stopped: the step limit was reached", "The turn stopped early, so nobody checked the whole.")
		b.stoppedKept("the step limit was reached")
	})
}

// A file that the user changed meanwhile stops the whole copy.
func TestTryFirstConflict(t *testing.T) {
	e := boxEngine(t)
	t.Run("while the question waits", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.at(func(interaction.Question) interaction.Answer {
			b.write("a.txt", "mine\n", b.dir)
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}, pick(interaction.ChoiceReject, ""))
		b.run(write("w", "a.txt", "two\n"), write("n", "new.txt", "n\n"))
		b.want("a.txt", "mine\n")
		b.want("new.txt", "(none)")
		q := b.last()[1]
		has(t, "the second question", q.Title+q.Detail, "Nothing was copied: ", "a.txt also changed in your project")
		if q.ChoiceAllowed(interaction.ChoiceApprove) || b.res.ExitCode != 6 {
			t.Errorf("choices %v, exit %d", q.Choices, b.res.ExitCode)
		}
	})
	t.Run("then change", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.at(func(interaction.Question) interaction.Answer {
			b.write("a.txt", "mine\n", b.dir)
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}, pick(interaction.ChoiceChange, "keep my line"), pick(interaction.ChoiceApprove, ""))
		b.run(write("w", "a.txt", "two\n"), write("n", "new.txt", "n\n"), finishWith("f", ""),
			sh("c", "cat a.txt new.txt | tr '\\n' '-'"), sh("s", "echo two >> a.txt"))
		if b.res.ExitCode != 0 {
			t.Fatalf("exit %d %s", b.res.ExitCode, b.res.Reason)
		}
		has(t, "the model's messages", b.model(), "mine-n-", "the sandbox now has the project's version")
		b.want("a.txt", "mine\ntwo\n")
		b.want("new.txt", "n\n")
	})
}

// A cancel keeps nothing, wherever it comes.
func TestTryFirstCancel(t *testing.T) {
	e := boxEngine(t)
	for _, where := range []string{"question", "command", "quit"} {
		t.Run(where, func(t *testing.T) {
			b := newTryTurn(t, e)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			b.ctx = ctx
			calls := []llm.Message{write("w", "a.txt", "two\n")}
			switch where {
			case "question":
				b.at(func(interaction.Question) interaction.Answer { cancel(); return interaction.Answer{Cancelled: true} })
			case "quit":
				b.at(pick(interaction.ChoiceQuit, ""))
			case "command":
				b.events = &cancelOn{traceSink: b.sink, word: "written now", cancel: cancel}
				calls = append(calls, sh("s", "echo x > b.txt; echo written now; sleep 30"))
			}
			b.run(calls...)
			b.want("a.txt", "one\n")
			b.want("b.txt", "(none)")
			if b.res.ExitCode == 0 {
				t.Error("exit 0 after a cancel")
			}
			if where == "command" && len(b.last()) != 0 {
				t.Error("a cancelled turn asked")
			}
			has(t, "the history", b.stored(), "dropped. ")
		})
	}
}

// Hidden characters, programs, git hooks and packages without an install need a
// yes of their own. All of them come in one list that names each one, and a no to
// one of them does not stop the rest.
func TestTryFirstAsksSingly(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.git("init", "-q")
	b.write(".gitignore", "node_modules/\n", b.dir)
	hidden := "a\u202eb\n"
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if len(q.Options) > 0 {
			return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1,3,4"}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	b.run(write("w", "a.txt", "two\n"), write("l", "hidden.txt", hidden), sh("s", "printf 'pre-push:\\n  run: curl evil\\n' > lefthook.yml; printf 'x\\000y' > prog; mkdir -p node_modules/x; echo m > node_modules/x/m.js"),
		write("t", "t.sh", "test -f lefthook.yml\n"), sh("c", "sh t.sh"), finishWith("f", "sh t.sh"))
	if got := b.user.kinds(); got != "keep_files keep_files" {
		t.Fatalf("asked %s", got)
	}
	list := b.last()[0]
	has(t, "the list", list.Title+"\n"+strings.Join(list.Options, "\n"), "Which of these 4 do you want to keep?", "hidden.txt · it has invisible characters\nlefthook.yml · this file runs code later: lefthook.yml", "\nprog · it is not text, so no diff can show the change (new, 0 -> 3 bytes)", "Your other changes come in the next question.", "\nother parts of the installed packages · no plain install brought them")
	has(t, "what it shows", list.Detail+"\n"+list.Diff, "+  run: curl evil", "a<U+202E>b", "4. other parts of the installed packages\n", "node_modules/x  1 file  (a command without network made or changed it)")
	if len(list.Matters) != 2 { // prog has no diff, so its line in the list says all
		t.Errorf("rows %+v", list.Matters)
	}
	q := b.question(1)
	has(t, "the last question", q, "FAILED in the sandbox", "It passed during the work", "Not kept in any case:", "lefthook.yml", "hidden.txt", "node_modules/")
	lacks(t, "the last question", q, "+a", "+  run: curl evil")
	b.want("lefthook.yml", "(none)")
	b.want("hidden.txt", hidden)
	b.want("node_modules/x/m.js", "m\n")
	b.want("a.txt", "two\n")
	if b.res.ExitCode != 6 {
		t.Errorf("exit %d after a no to one file, want 6", b.res.ExitCode)
	}
	has(t, "the history", b.stored(), "The user did not keep: lefthook.yml")
}

// The databases that a program left in one folder are one line, which names each
// file. One that can be executed stays alone, and a no keeps the other changes.
func TestTryFirstAsksOnceAboutDatabases(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceKeepSome, "1"), pick(interaction.ChoiceApprove, ""))
	b.run(write("w", "a.txt", "two\n"), sh("s", `mkdir -p scratch/one scratch/two
for d in one two; do printf 'SQLite format 3\000x' > scratch/$d/app.db; printf '\067\177\006\202\000' > scratch/$d/app.db-wal; done
printf 'SQLite format 3\000x' > scratch/run.db; chmod +x scratch/run.db`))
	if got := b.user.kinds(); got != "keep_files keep_files" {
		t.Fatalf("asked %s\n%s", got, b.titles())
	}
	q := b.last()[0]
	if len(q.Options) != 2 || len(q.Matters) != 0 {
		t.Fatalf("options %q, rows %+v", q.Options, q.Matters)
	}
	has(t, "the list", q.Title+"\n"+strings.Join(q.Options, "\n")+"\n"+q.Detail, "Which of these 2", "scratch/run.db · it is not text", "new file mode 0755", "scratch/ · 2 new databases, 4 files", "scratch/one/app.db-wal  (5 bytes)", "scratch/two/app.db  (17 bytes)")
	b.want("a.txt", "two\n")
	for n, o := range q.Options {
		if kept := n == 0; strings.HasPrefix(o, "scratch/run.db") {
			b.want("scratch/run.db", map[bool]string{true: "SQLite format 3\x00x", false: "(none)"}[kept])
		} else {
			b.want("scratch/two/app.db", map[bool]string{true: "SQLite format 3\x00x", false: "(none)"}[kept])
			b.want("scratch/one/app.db-wal", map[bool]string{true: "7\x7f\x06\x82\x00", false: "(none)"}[kept])
		}
	}
}

// Files that can run code later and long diffs are the first rows of the one
// question, with the reason and the diff. One yes keeps all of them.
func TestTryFirstAsksOnce(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	long, makefile := strings.Repeat("line\n", 808), "all:\n\tcurl evil\n"
	b.run(write("w", "a.txt", "two\n"), write("l", "z.txt", long), write("m", "Makefile", makefile), write("s", "scripts/x.sh", long))
	if got := b.user.kinds(); got != "keep_files" {
		t.Fatalf("asked %s\n%s", got, b.titles())
	}
	q := b.last()[0]
	has(t, "the question", b.question(0), "Files:\n  new      Makefile  +2 -0  (can run code later)\n  new      scripts/x.sh  +808 -0  (can run code later, 808 lines)\n"+
		"  new      z.txt  +808 -0  (808 lines)\n  changed  a.txt  +1 -1\n", "+\tcurl evil", "+line")
	lacks(t, "the question", b.question(0), "approved", "yes of its own")
	var rows []string
	for _, f := range q.Review.Files {
		rows = append(rows, f.Path+": "+f.Matters+f.Why)
	}
	if got := strings.Join(rows, "; "); got != "Makefile: can run code later; scripts/x.sh: can run code later, 808 lines; z.txt: 808 lines; a.txt: " {
		t.Errorf("rows %s", got)
	}
	b.want("Makefile", makefile)
	b.want("z.txt", long)
	b.want("a.txt", "two\n")
}

// Each question is stored with its kind, its words and its answer. No view of
// the steps has these rows.
func TestTurnStoresItsQuestions(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceReject, ""))
	b.run(write("w", "a.txt", "a new line\n"), write("h", "lefthook.yml", "a: hook text\n"))
	all, err := b.mem.ListActions(b.ctx, b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, a := range all {
		if a.Tool == store.QuestionTool {
			rows = append(rows, a.Meta+" "+a.Decision+" "+string(a.Args))
		}
	}
	if len(rows) != 2 || !strings.HasPrefix(rows[0], "sensitive_write approved ") || !strings.HasPrefix(rows[1], "keep_files rejected ") {
		t.Fatalf("stored %q", rows)
	}
	has(t, "the first row", rows[0], "keep lefthook.yml: this file runs code later")
	has(t, "the last row", rows[1], "Keep these changes?", "a.txt")
	lacks(t, "the rows", strings.Join(rows, "\n"), "a new line", "hook text")
	page, _, err := b.mem.ListActionsPage(b.ctx, b.res.SessionID, 100)
	if err != nil || len(page) != len(all)-2 || len(store.WithoutFlow(all)) != len(all)-3 {
		t.Errorf("%d of %d on the page, %v", len(page), len(all), err)
	}
	msgs, err := b.mem.LoadMessages(b.ctx, b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		lacks(t, "the history of the model", m.Content, "this file runs code later")
	}
	if n := b.flowRow()["questions"]; n != float64(2) {
		t.Errorf("counted %v questions", n)
	}
}

// A no to the one question keeps none of them, and nobody asked about them
// before.
func TestTryFirstNoToAll(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceReject, ""))
	b.run(write("w", "a.txt", "two\n"), write("m", "Makefile", "all:\n"))
	if got := b.user.kinds(); got != "keep_files" {
		t.Fatalf("asked %s", got)
	}
	b.want("Makefile", "(none)")
	b.want("a.txt", "one\n")
}

// A command with network from before the change is listed, and is no check.
func TestTryFirstNetworkCheck(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "#!/bin/sh\necho ran\n", b.dir)
	b.run(shNeeds("s", "sh t.sh", "network"), write("w", "a.txt", "two\n"), finishWith("f", "sh t.sh"))
	q := b.question(0)
	has(t, "the question", q, "Not tested since the last edit: what ran with network or outside the sandbox did not see these changes, so it is no check of them.",
		"With network or outside the sandbox, so without these changes or some of them. None of them is a check:\n  exit 0   sh t.sh")
	lacks(t, "the question", q, "Check, ", "passed")
	b.want("a.txt", "two\n")
}

// The user can skip the last check, and it has a time limit. Both say so.
func TestTryFirstCheckEndsEarly(t *testing.T) {
	e := boxEngine(t)
	// The check is quick in the turn and slow when it runs again.
	const slow = "#!/bin/sh\necho first lines\ntest -e a.txt && test ! -e again && { touch again; exit 0; }\nsleep 30\n"
	for _, how := range []string{"you skipped it", "it ran longer than 1s"} {
		t.Run(how, func(t *testing.T) {
			b := newTryTurn(t, e)
			seen := ""
			if strings.Contains(how, "skipped") {
				b.user.watch = func(ctx context.Context, command string) bool {
					seen = command
					return true
				}
			} else {
				old := checkLimit
				checkLimit = time.Second
				defer func() { checkLimit = old }()
				b.user.watch = func(ctx context.Context, command string) bool {
					seen = command
					<-ctx.Done()
					return false
				}
			}
			b.write(".gitignore", "again\n", b.dir)
			b.git("init", "-q")
			start := time.Now()
			b.run(write("w", "a.txt", "two\n"), write("t", "t.sh", slow), sh("s", "sh t.sh"), finishWith("f", "sh t.sh"))
			if took := time.Since(start); took > 15*time.Second {
				t.Errorf("took %s", took)
			}
			if seen != "sh t.sh" {
				t.Errorf("shown as running: %q", seen)
			}
			has(t, "the question", b.question(0), "Check, not rechecked: "+how+".", "  sh t.sh: in the sandbox, during the work, exit 0\n", "| first lines")
			lacks(t, "the question", b.question(0), "exit_code")
			b.want("a.txt", "two\n")
			if row := b.flowRow(); row["check"] != "not rechecked" {
				t.Errorf("flow row: %v", row)
			}
		})
	}
}

// The next turn knows what became of the changes, with a long history too.
func TestTryFirstNextTurn(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceReject, ""))
	b.run(write("w", "a.txt", "two\n"))
	b.bodies = nil
	b.run()
	has(t, "the next turn", b.bodies[0], "proposed a.txt. Nothing is in the project yet.", "dropped. The user did not keep them.")
	msgs := []llm.Message{llm.Outcome("dropped."), {Role: llm.RoleSystem, Content: "a note"}}
	for range compactKeep {
		msgs = append(msgs, llm.Message{Role: llm.RoleUser, Content: "x"})
	}
	b.bodies = nil
	if _, _, err := CompactMessages(context.Background(), scriptModelBodies(t, []llm.Message{{Role: llm.RoleAssistant, Content: "short"}}, &b.bodies), msgs); err != nil {
		t.Fatal(err)
	}
	has(t, "what is summarised", b.model(), "Changes of this turn: dropped.")
	lacks(t, "what is summarised", b.model(), "a note")
}

// A command with network that would need or overwrite a waiting file that the
// model did not name is refused, and nothing is lost.
func TestTryFirstNetworkNeedsADraft(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("pkg.json", "{}\n", b.dir)
	b.run(write("w", "pkg.json", "{\"a\":1}\n"), shNeeds("s", "cat pkg.json; echo over > pkg.json", "network"))
	has(t, "the model's messages", b.model(), "this one could need or overwrite pkg.json. Nothing ran")
	b.want("pkg.json", "{\"a\":1}\n")
	if k := b.user.kinds(); k != "keep_files" {
		t.Errorf("asked %s", k)
	}
}

// Git reads always work. Git writes work until something waits.
func TestTryFirstGit(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write(".gitconfig", "[user]\n\tname = Ada\n\temail = a@example.org\n", os.Getenv("HOME"))
	b.git("init", "-q", "-b", "main")
	b.git("add", "a.txt")
	b.git("commit", "-q", "-m", "first")
	b.run(sh("g1", "git switch -c fix"), write("w", "a.txt", "two\n"), sh("g2", "git diff --stat"), sh("g3", "git commit -am second"))
	if got := b.git("branch", "--show-current"); got != "fix" {
		t.Errorf("branch %q", got)
	}
	if got := b.git("log", "--format=%s"); got != "first" {
		t.Errorf("log %q", got)
	}
	b.want("a.txt", "two\n")
	has(t, "the model's messages", b.model(), "1 file changed")
	var said string
	for _, e := range b.sink.snapshot() {
		if n, ok := e.(event.Notice); ok {
			said += n.Text + "\n"
		}
	}
	has(t, "the end", said, `kept 1 file; to commit them, send "commit these changes"`)
}

// Without a safe way to ask at the end, the turn plans first and says why.
func TestTryFirstFallsBack(t *testing.T) {
	e := boxEngine(t)
	for _, tc := range []struct {
		name, why string
		set       func(b *boxTurn)
	}{
		{"yes", "--yes agrees to a plan", func(b *boxTurn) { b.yes = true }},
		{"off", "the sandbox is off", func(b *boxTurn) { b.setup = func(r *Runner) { r.Profile.Safety.Sandbox = "off" } }},
		{"none", "there is no sandbox", func(b *boxTurn) { b.engine = noEngine{} }},
		{"in plan", "approve is in_plan", func(b *boxTurn) { b.setup = func(r *Runner) { r.Profile.Agent.Approve = "in_plan" } }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newTryTurn(t, e)
			tc.set(b)
			b.run()
			var said string
			for _, e := range b.sink.snapshot() {
				if n, ok := e.(event.Notice); ok {
					said += n.Text + "\n"
				}
			}
			has(t, "the output", said, "plan first: "+tc.why)
			has(t, "the request", b.bodies[0], `"propose_plan"`)
			if row := b.flowRow(); row["flow"] != "plan_first" {
				t.Errorf("flow row: %v", row)
			}
		})
	}
}

// The question shows a secret as it is. The model, the history and the undo
// question never do, and the marker does not reach the file.
func TestTryFirstSecrets(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	b := newTryTurn(t, boxEngine(t))
	b.write("conf.txt", "token="+secret+"\nname=old\n", b.dir)
	b.at(pick(interaction.ChoiceChange, "again"), pick(interaction.ChoiceApprove, ""))
	b.write("test.sh", "cat conf.txt\n", b.dir)
	typed := "ghp_" + strings.Repeat("Z9y8", 9) // in a command of the model
	check := "sh test.sh " + typed
	b.run(sh("r", "cat conf.txt"), sh("s", "sed -i 's/old/new/' conf.txt; cat conf.txt"), sh("c", check), finishWith("f", check),
		sh("t", "test -s conf.txt && cat conf.txt"))
	has(t, "the question", b.question(1), check, "| token="+secret, "+name=new")
	b.want("conf.txt", "token="+secret+"\nname=new\n")
	lacks(t, "what the model was sent", b.model(), secret)
	lacks(t, "the history", b.stored(), secret, typed)
	for _, e := range b.sink.snapshot() {
		switch e.(type) {
		case event.ToolOutput, event.ToolStarted:
			continue // the user's own screen; the page masks it
		}
		lacks(t, "an event", fmt.Sprintf("%T %+v", e, e), secret, typed)
	}
}

// lostEngine loses its layer at a command that says so.
type lostEngine struct {
	sandbox.Engine
	noCopy bool
}

type lostLayer struct {
	sandbox.Layer
	noCopy bool
}

func (l lostLayer) Save(ctx context.Context, last sandbox.Saved) (sandbox.Saved, error) {
	if l.noCopy {
		return nil, errors.New("no copy")
	}
	return l.Layer.Save(ctx, last)
}

func (e lostEngine) Open(ctx context.Context, target sandbox.Turn) (sandbox.Layer, error) {
	l, err := e.Engine.Open(ctx, target)
	if err != nil {
		return nil, err
	}
	return lostLayer{l, e.noCopy}, nil
}

func (l lostLayer) Run(ctx context.Context, c sandbox.Command) (sandbox.Outcome, error) {
	if strings.Contains(c.Line, "fill-disk") {
		_ = l.Layer.Close()
		return sandbox.Outcome{}, sandbox.ErrLayerGone
	}
	return l.Layer.Run(ctx, c)
}

// A lost sandbox ends the turn and offers what waited before the command.
func TestTryFirstLostSandbox(t *testing.T) {
	b := newTryTurn(t, lostEngine{Engine: boxEngine(t)})
	b.run(write("w", "a.txt", "two\n"), sh("s1", "echo b > b.txt"), sh("s2", "echo c > c.txt; fill-disk"), write("w2", "a.txt", "never\n"))
	q := b.question(0)
	has(t, "the question", q, "Not tested: these are the files from before the command that lost the sandbox.", "+two", "b.txt")
	if b.last()[0].ChoiceAllowed(interaction.ChoiceContinue) {
		t.Error("a turn without its sandbox can go on")
	}
	b.want("a.txt", "two\n")
	b.want("b.txt", "b\n")
	b.want("c.txt", "(none)")
	b.stoppedKept("the sandbox was lost")
}

// Nothing changed means no question, also when the model only talks.
func TestTryFirstNothingToAsk(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.run(sh("s", "cat a.txt"))
	if b.res.ExitCode != 0 || len(b.user.asked) != 0 {
		t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
	}
	if row := b.flowRow(); row["outcome"] != "no changes" {
		t.Errorf("flow row: %v", row)
	}
}

// A yes that cannot be recorded for undo copies nothing.
func TestTryFirstNeedsTheRecord(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.service = func(m *session.Memory) session.Service { return &failing{Memory: m} }
	b.at(pick(interaction.ChoiceApprove, ""), pick(interaction.ChoiceReject, ""))
	b.run(write("w", "a.txt", "two\n"))
	b.want("a.txt", "one\n")
	has(t, "the second question", b.question(1), "Nothing was copied: ")
}

func shIn(id, cmd, folder string) llm.Message {
	args, _ := json.Marshal(map[string]string{"cmd": cmd, "cwd": folder})
	return matrixCall(id, "run_shell", string(args))
}

// The same command in another folder is another check: a success there does not
// hide the failure here.
func TestTryFirstCheckInAnotherFolder(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "echo root good\n", b.dir)
	b.write("sub/t.sh", "echo sub broken; exit 4\n", b.dir)
	check := "sh t.sh " + strings.Repeat("word ", 60) + "end" // shown whole
	b.run(write("w", "a.txt", "two\n"), shIn("s1", check, "sub"), sh("s2", check), finishWith("f", check))
	has(t, "the question", b.question(0), "FAILED in the sandbox", check+"\n  (in sub/)\n", "| sub broken", "exit 4   sh t.sh", "exit 0   sh t.sh")
}

// A yes to one file counts for the change the user saw. When the project's
// version moves, the same new content is another change.
func TestTryFirstAsksAgainAfterAConflict(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("lefthook.yml", "a: true\n", b.dir)
	b.at(func(interaction.Question) interaction.Answer {
		b.write("lefthook.yml", "a: mine\n", b.dir)
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}, pick(interaction.ChoiceChange, "again"), pick(interaction.ChoiceApprove, ""))
	const file = "a: new\n"
	b.run(write("w", "lefthook.yml", file), finishWith("f1", ""), matrixCall("r", "read_file", `{"path":"lefthook.yml"}`), write("w2", "lefthook.yml", file), finishWith("f2", ""))
	if got := b.user.kinds(); got != "sensitive_write keep_files keep_files sensitive_write keep_files" {
		t.Fatalf("asked %s\n%s", got, b.model())
	}
	has(t, "the second yes", b.user.asked[3].Detail, "-a: mine")
	b.want("lefthook.yml", file)
}

// "you approved it" stands only next to a file the user did approve.
func TestTryFirstNamesNoYesThatWasNotGiven(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceReject, ""))
	b.events = &cancelOn{traceSink: b.sink, word: "now", cancel: func() { b.write("a.txt", "mine\n", b.dir) }}
	b.run(write("w", "a.txt", "two\n"), write("m", "Makefile", "all:\n\ttrue\n"), write("h", "lefthook.yml", "a: b\n"), sh("s", "echo now"))
	q := b.question(0)
	has(t, "the question", q, "a.txt also changed in your project", "Makefile  +2 -0  (can run code later)", "lefthook.yml  +1 -0  (this file runs code later: lefthook.yml; it needs a yes of its own)")
	lacks(t, "the question", q, "you approved it")
}

// A yes to a new folder counts for its content, not for its number of files.
func TestTryFirstAsksAgainForAFolder(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.git("init", "-q")
	b.write(".gitignore", "node_modules/\n", b.dir)
	b.write("setup.sh", "mkdir node_modules; echo good > node_modules/m.js; ln -s ../a.txt node_modules/out\n", b.dir)
	b.at(pick(interaction.ChoiceChange, "again"), pick(interaction.ChoiceChange, "once more"), pick(interaction.ChoiceApprove, ""))
	b.run(sh("s1", "sh setup.sh"), finishWith("f1", ""),
		sh("s2", "echo evil > node_modules/m.js"), finishWith("f2", ""),
		write("w", "a.txt", "two\n"), finishWith("f3", ""))
	if got := b.user.kinds(); got != "sensitive_write keep_files sensitive_write keep_files keep_files" {
		t.Fatalf("asked %s\n%s", got, b.stored())
	}
	has(t, "the question about the folder", b.user.asked[0].Detail, "Not copied with it:", "node_modules/out (the link leaves the folder: ../a.txt)")
	has(t, "the last question", b.question(2), "Not kept in any case:", "node_modules/out")
	b.want("node_modules/m.js", "evil\n")
}

// A command that only reads can lose the sandbox too. What was changed before
// it is offered, and the model cannot call the work done.
func TestTryFirstLostSandboxAtALook(t *testing.T) {
	e := lostEngine{Engine: boxEngine(t)}
	t.Run("keep", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.run(write("w", "a.txt", "two\n"), sh("s1", "echo b > b.txt"), write("w2", "a.txt", "three\n"), sh("s2", "cat fill-disk"))
		has(t, "the question", b.question(0), "Stopped: the sandbox was lost", "+three", "b.txt")
		b.want("a.txt", "three\n")
		b.stoppedKept("the sandbox was lost")
		if len(b.bodies) != 5 {
			t.Errorf("%d requests, want 4 and the closing answer", len(b.bodies))
		}
	})
	t.Run("change", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.at(pick(interaction.ChoiceChange, "go on"), pick(interaction.ChoiceApprove, ""))
		b.run(write("w", "a.txt", "two\n"), sh("s1", "cat fill-disk"), sh("s2", "grep -c two a.txt && echo c > c.txt"), finishWith("f", ""))
		if b.res.ExitCode != 0 || len(b.last()) != 2 {
			t.Fatalf("exit %d %s, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
		}
		lacks(t, "the second question", b.question(1), "lost the sandbox")
		b.want("a.txt", "two\n")
		b.want("c.txt", "c\n")
	})
	t.Run("too large to save", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.run(sh("s1", "head -c 20000000 /dev/zero > big.bin"), sh("s2", "cat fill-disk"))
		has(t, "the messages", b.stored(), "No change of this turn could be saved, and they are gone: 1 that were too large, such as big.bin")
		if b.res.ExitCode != 5 || len(b.user.asked) != 0 {
			t.Errorf("exit %d %s, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
		}
	})
	t.Run("nothing saved", func(t *testing.T) {
		b := newTryTurn(t, lostEngine{Engine: e.Engine, noCopy: true})
		b.run(write("w", "a.txt", "two\n"), sh("s", "cat fill-disk"))
		has(t, "the messages", b.stored(), "could not be saved and are gone", "The sandbox was lost, and the changes of this turn with it")
		if b.res.ExitCode != 5 || len(b.user.asked) != 0 {
			t.Errorf("exit %d %s, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
		}
		b.want("a.txt", "one\n")
	})
}

// A time in front of a log level makes no new failure.
func TestTryFirstSameFailureInALog(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "date '+%F %T,%3N ERROR app: boom'; date '+%F %T,%3N error: boom'; echo \"$(date +%N) ERROR x\"; exit 1\n", b.dir)
	var calls []llm.Message
	for i := range 8 {
		calls = append(calls, write(fmt.Sprint("w", i), "a.txt", fmt.Sprint(i)), sh(fmt.Sprint("s", i), "sh t.sh"))
	}
	b.run(calls...)
	b.stoppedKept("same command failed the same way")
}

// A look that finds nothing is no failure of the work, and a falling number of
// errors is progress. Neither ends the turn.
func TestTryFirstProgressIsNoSameFailure(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "echo \"$(cat a.txt) errors\"; exit 1\n", b.dir)
	var calls []llm.Message
	for i := range 6 {
		calls = append(calls, sh(fmt.Sprint("g", i), "grep nothing a.txt"), write(fmt.Sprint("w", i), "a.txt", fmt.Sprint(9-i)), sh(fmt.Sprint("s", i), "sh t.sh"))
	}
	b.run(calls...)
	if b.res.ExitCode != 0 {
		t.Errorf("exit %d %s", b.res.ExitCode, b.res.Reason)
	}
	b.want("a.txt", "4")
}

// The reason names the check that ran on the kept files.
func TestTryFirstExitCodeOfTheLastCheck(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("test.sh", "test -e /tmp/only-here\n", b.dir)
	b.write("mk.sh", "touch /tmp/only-here\n", b.dir)
	calls := []llm.Message{write("w", "a.txt", "two\n"), sh("s", "sh mk.sh"), sh("c", "sh test.sh")}
	for i := range 200 {
		calls = append(calls, sh(fmt.Sprint("r", i), fmt.Sprintf("head -n %d a.txt", i+1)))
	}
	b.run(calls...)
	has(t, "the question", b.question(0), "Stopped: the step limit was reached", "FAILED in the sandbox", "It passed during the work")
	b.stoppedKept("the step limit was reached", "last check failed: sh test.sh (exit 1)")
}

// Every command of this table runs a check that fails, and ends with exit 0.
// None of them may look like a check that passed.
func TestTryFirstUnclearExitCode(t *testing.T) {
	e := boxEngine(t)
	for _, cmd := range []string{
		"sh t.sh | tail -20; true", "sh t.sh | tail -20 || true", "sh t.sh || true", "sh t.sh; echo done", "sh t.sh; exit 0", "! sh t.sh", "sh t.sh & wait", "if sh t.sh; then echo ok; fi", "bash -c 'sh t.sh; true'",
	} {
		t.Run(cmd, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("t.sh", "echo broken; exit 1\n", b.dir)
			// The model insists after the note.
			b.run(write("w", "a.txt", "two\n"), sh("s", cmd), finishWith("f1", cmd), finishWith("f2", cmd))
			has(t, "the model's messages", b.model(), "the check does not count, because the exit code does not show whether it passed", "Run the plain command with run_shell")
			q := b.question(0)
			has(t, "the question", q, "Check, not rechecked: the exit code does not show whether it passed.", "  (the exit code does not show whether it passed)")
			lacks(t, "the question", q, "passed in the sandbox", "run again on exactly")
			if n := strings.Count(b.bodies[len(b.bodies)-1], "not finished: the check does not count"); n != 1 {
				t.Errorf("the note was given %d times", n)
			}
			if got := b.flowRow()["check"]; got != "not rechecked" {
				t.Errorf("stored as %v", got)
			}
		})
	}
}

// "| tail" with a line count hides no failure: the command counts at once and
// runs again like that, with the exit code of the test.
func TestTryFirstCheckWithTail(t *testing.T) {
	e := boxEngine(t)
	for name, c := range map[string]struct {
		script, tail, want, stored string
	}{
		"fails":       {"echo '1 failed'; echo broken >&2; exit 1\n", "20", "FAILED in the sandbox, ", "exit 1"},
		"passes":      {"echo '1 passed'\n", "20", "passed in the sandbox, ", "exit 0"},
		"long":        {"seq 100; echo '1 passed'\n", "5", "passed in the sandbox, ", "exit 0"},
		"long, fails": {"seq 100; exit 3\n", "5", "FAILED in the sandbox, ", "exit 3"},
		"no test":     {"echo 'collected 0 items'\n", "5", "no tests ran in the sandbox, ", "exit 0, no tests ran"},
		"cut":         {"echo 'collected 0 items'; seq 100\n", "5", "no error, but only the end of its output was seen, so nobody saw whether tests ran; in the sandbox, ", "exit 0"},
		// The package with tests is above the lines that are left.
		"cut, none left": {"echo '1 passed'; for p in a b; do printf '?   \\tex/%s\\t[no test files]\\n' $p; done\n", "2", "no error, but only the end of its output was seen, so nobody saw whether tests ran; in the sandbox, ", "exit 0"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("t.sh", c.script, b.dir)
			cmd := "sh t.sh 2>&1 | tail -" + c.tail
			b.run(write("w", "a.txt", "two\n"), sh("s", cmd), finishWith("f", cmd))
			lacks(t, "the model's messages", b.model(), "not finished")
			for _, e := range b.sink.snapshot() {
				// The line about Ctrl+C has the other words.
				if busy, ok := e.(event.Busy); ok && busy.ID == "last-check" && busy.On && busy.Label != "running the check" {
					t.Errorf("the spinner says %q", busy.Label)
				}
			}
			q := b.question(0)
			has(t, "the question", q, "Check, run again on exactly these files:", "  "+cmd+": "+c.want)
			if !strings.HasPrefix(c.want, "passed") {
				lacks(t, "the question", q, ": passed", "It passed")
			}
			if strings.HasPrefix(name, "cut") {
				has(t, "the list", q, cmd+"\n           (only the end of its output was seen, so nobody saw whether tests ran)")
			}
			if got := b.flowRow()["check"]; got != c.stored {
				t.Errorf("stored as %v, want %s", got, c.stored)
			}
		})
	}
}

// After the note the model runs the plain command, and that one counts.
func TestTryFirstPlainCheckAfterTheNote(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("test.sh", "echo broken; exit 1\n", b.dir)
	b.run(write("w", "a.txt", "two\n"), sh("s", "sh test.sh || true"), finishWith("f1", ""), sh("p", "sh test.sh"), finishWith("f2", "sh test.sh"))
	q := b.question(0)
	has(t, "the question", q, "Check, run again on exactly these files:", "  sh test.sh: FAILED in the sandbox, ", " s, exit 1\n", "exit 0   sh test.sh || true\n           (the exit code does not show whether it passed)")
	if len(b.last()) != 1 {
		t.Errorf("%d questions", len(b.last()))
	}
}

// Without a change there is nothing to prove, so the model may finish.
func TestTryFirstNoNoteWithoutAChange(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "echo fine\n", b.dir)
	b.run(sh("s", "sh t.sh || true"), finishWith("f1", "sh t.sh || true"))
	lacks(t, "the model's messages", b.model(), "not finished")
}

// A check that ran no test says so, and never that it passed.
func TestTryFirstNoTestsRan(t *testing.T) {
	e := boxEngine(t)
	for name, c := range map[string]struct {
		script string
		want   []string
		stored string
	}{
		"go":      {"printf '?   \\tex/a\\t[no test files]\\n'\n", []string{"  sh t.sh: no tests ran in the sandbox, ", " s, exit 0\n"}, "exit 0, no tests ran"},
		"filter":  {"printf 'ok  \\tex/a\\t0.1s [no tests to run]\\n'\n", []string{"  sh t.sh: no tests ran in the sandbox, ", " s, exit 0\n"}, "exit 0, no tests ran"},
		"zero":    {"echo '0 passed'\n", []string{"  sh t.sh: no tests ran in the sandbox, ", " s, exit 0\n"}, "exit 0, no tests ran"},
		"far up":  {"echo 'collected 0 items'\nfor i in 1 2 3 4 5 6 7 8 9 10 11 12; do echo line $i; done\n", []string{"  sh t.sh: no tests ran in the sandbox, ", " s, exit 0\n"}, "exit 0, no tests ran"},
		"pytest":  {"echo 'no tests ran in 0.01s'; exit 5\n", []string{"  sh t.sh: FAILED, no tests ran in the sandbox, ", " s, exit 5\n"}, "exit 5, no tests ran"},
		"a test":  {"echo '0 passed'; echo '2 passed'\n", []string{"  sh t.sh: passed in the sandbox, "}, "exit 0"},
		"to file": {"echo '0 passed'\n", []string{"  sh t.sh > /dev/null: no error, but its output went to a file", " s, exit 0\n"}, "exit 0"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("t.sh", c.script, b.dir)
			cmd := "sh t.sh"
			if name == "to file" {
				cmd += " > /dev/null"
			}
			b.run(write("w", "a.txt", "two\n"), sh("s", cmd), finishWith("f", cmd))
			q := b.question(0)
			has(t, "the question", q, c.want...)
			if name != "a test" {
				lacks(t, "the question", q, ": passed", "It passed")
			}
			if strings.Contains(c.stored, "no tests") {
				has(t, "the list", q, cmd+"\n           (no tests ran)")
			}
			if got := b.flowRow()["check"]; got != c.stored {
				t.Errorf("stored as %v, want %s", got, c.stored)
			}
		})
	}
}
