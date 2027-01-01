package turn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// The output of a build is one line of the last question. A yes to the changes
// does not keep it, and its number does.
func TestTryFirstBuildOutput(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.git("init", "-q")
	choice := interaction.Answer{Choice: interaction.ChoiceApprove}
	b.user.answer = func(interaction.Question) interaction.Answer { return choice }
	b.write("make.sh", "mkdir -p client/dist/assets coverage\nseq 2000 > client/dist/assets/app.js\necho page > client/dist/index.html\necho x > coverage/lcov.info\n", b.dir)
	b.run(write("w", "a.txt", "two\n"), sh("b", "sh make.sh"))
	has(t, "the question", b.question(0), "1  client/dist, 2 files, made by sh make.sh", "2  coverage, 1 file, made by sh make.sh")
	r := b.last()[0].Review
	if len(b.last()) != 1 || len(r.Extras) != 2 || len(r.Files) != 1 || r.Files[0].Path != "a.txt" || !strings.Contains(r.ExtraDiff, "client/dist/index.html") {
		t.Errorf("%d questions, extras %+v, files %+v", len(b.last()), r.Extras, r.Files)
	}
	b.want("a.txt", "two\n")
	b.want("client/dist/index.html", "(none)")
	b.want("coverage/lcov.info", "(none)")
	has(t, "the history", b.stored(), "Not kept, which is normal: client/dist, coverage. A build makes its output again.")

	choice = interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1"}
	b.run(write("w", "a.txt", "three\n"), sh("b", "sh make.sh"))
	b.want("a.txt", "three\n")
	b.want("client/dist/index.html", "page\n")
	b.want("coverage/lcov.info", "(none)")
}

const ignoredBuild = `mkdir -p client/dist
seq 600 > client/dist/app.js
echo page > client/dist/index.html
ln -s index.html client/dist/link
printf '#!/bin/sh\n' > client/dist/run.sh
chmod +x client/dist/run.sh
printf 'a\342\200\256b\n' > client/dist/hidden.js
`

// A build folder that git ignores is one answer, whatever is in it. It is one
// record, so /undo takes all of it away.
func TestTryFirstIgnoredBuildOutput(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write(".gitignore", "dist\n", b.dir)
	b.git("init", "-q")
	b.write("make.sh", ignoredBuild, b.dir)
	b.user.answer = func(interaction.Question) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1"}
	}
	b.run(write("w", "a.txt", "two\n"), sh("b", "sh make.sh"), sh("c", "test ! -e client/dist/nothing"))
	q := b.question(0)
	has(t, "the question", q, "1  client/dist, 5 files, made by sh make.sh, git ignores it, no diff can show 2 of them")
	lacks(t, "the questions", b.user.kinds()+q, "keep the new folder", "hidden.js")
	r := b.last()[0].Review
	if n := len(b.user.of(interaction.SensitiveWrite)); n != 0 || len(r.Extras) != 1 || !r.Extras[0].Ignored || len(r.Extras[0].Names) != 5 || len(r.Files) != 1 || !strings.Contains(r.ExtraDiff, "+page") {
		t.Errorf("%d questions for one file, extras %+v, files %+v", n, r.Extras, r.Files)
	}
	b.want("client/dist/index.html", "page\n")
	if b.res.ExitCode != 0 {
		t.Errorf("exit %d", b.res.ExitCode)
	}
	rows, err := b.mem.ListFileChanges(b.ctx, b.res.SessionID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%d changes, %v", len(rows), err)
	}
	todo, err := undo.Plan(b.dir, rows)
	if err != nil || len(todo) != 2 {
		t.Fatalf("%d to undo, %v", len(todo), err)
	}
	for _, row := range todo {
		if err := undo.Undo(b.dir, row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Lstat(filepath.Join(b.dir, "client", "dist")); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}
}

// With a plan the folder is one line of the question too.
func TestPlanFirstIgnoredBuildOutput(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.flow = "plan_first"
	b.write(".gitignore", "dist\n", b.dir)
	b.git("init", "-q")
	b.write("make.sh", ignoredBuild, b.dir)
	b.run(planCall([]string{"a.txt"}, "sh make.sh"), write("w", "a.txt", "two\n"), sh("b", "sh make.sh"))
	qs := b.user.of(interaction.KeepFiles)
	if len(qs) != 1 {
		t.Fatalf("asked %s", b.user.kinds())
	}
	has(t, "the question", qs[0].Detail, "client/dist, 2 files, made by sh make.sh, git ignores it", "link     client/dist/link", "new      client/dist/run.sh", "client/dist/hidden.js")
	has(t, "the option", strings.Join(qs[0].Options, "\n"), "client/dist/ · 3 files, 1 asks again · client/dist, 2 files, made by")
	b.want("client/dist/index.html", "page\n")
}

// With a plan, a file of the build is not one of the files outside the plan.
func TestPlanFirstBuildOutput(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.flow = "plan_first"
	b.git("init", "-q")
	b.write("make.sh", "mkdir dist\necho 1 > dist/a.js\necho 2 > dist/b.js\necho 3 > other.txt\n", b.dir)
	b.run(planCall([]string{"a.txt"}, "sh make.sh"), write("w", "a.txt", "two\n"), sh("b", "sh make.sh"))
	qs := b.user.of(interaction.KeepFiles)
	if len(qs) != 1 {
		t.Fatalf("asked %s", b.user.kinds())
	}
	has(t, "the question", qs[0].Detail, "dist, 2 files, made by sh make.sh", "other.txt")
	if strings.Contains(qs[0].Detail, "dist/b.js") {
		t.Error(qs[0].Detail)
	}
	b.want("dist/b.js", "2\n")
}

// Scouts do not see what waits in the sandbox, and the tool says so then.
func TestScoutToolSaysThatChangesWait(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.setup = func(r *Runner) {
		r.Profile.Agents.Mode = config.AgentsOn
		r.Profile.LLM.StickySlots = "off" // no request besides the chat
	}
	const note = "Sub-agents see the project without your changes, which still wait in the sandbox."
	spawn := func(id string) llm.Message {
		return matrixCall(id, scout.SpawnToolName, `{"name":"`+id+`","brief":"look"}`)
	}
	b.run(spawn("before"), write("w", "a.txt", "two\n"), spawn("after"))
	results := map[string]string{}
	msgs, err := b.mem.LoadMessages(b.ctx, b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.Role == string(llm.RoleTool) {
			results[m.ToolCallID] = m.Content
		}
	}
	for id, want := range map[string]bool{"before": false, "after": true} {
		if got := results[id]; !strings.Contains(got, "spawned") || strings.Contains(got, note) != want {
			t.Errorf("%s the change: %q", id, got)
		}
	}
}

// When a turn changes nothing else, build output is still offered. A no, or
// nobody to ask, is then no refusal: a build makes it again.
func TestTryFirstOnlyBuildOutput(t *testing.T) {
	e := boxEngine(t)
	for name, tc := range map[string]struct {
		answer interaction.Answer
		kept   bool
	}{
		"no":     {interaction.Answer{Choice: interaction.ChoiceReject}, false},
		"number": {interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("make.sh", "mkdir dist\necho 1 > dist/a.js\n", b.dir)
			b.user.answer = func(interaction.Question) interaction.Answer { return tc.answer }
			b.run(sh("b", "sh make.sh"))
			q := b.last()[0]
			if q.Title != "Only build output or what tests left is there. Keep any of it?" || q.ChoiceAllowed(interaction.ChoiceApprove) {
				t.Errorf("%q %q", q.Title, q.Choices)
			}
			if b.res.ExitCode != 0 {
				t.Errorf("exit %d, %s", b.res.ExitCode, b.res.Reason)
			}
			if tc.kept {
				b.want("dist/a.js", "1\n")
				return
			}
			b.want("dist/a.js", "(none)")
			has(t, "the history", b.stored(), "not kept: dist. No file of the project changed in this turn.")
		})
	}
}

// What test commands left is one group with every name, and no yes to the
// changes keeps it.
func TestTryFirstLeftByTests(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.run(write("w", "a.txt", "two\n"), sh("s", "echo started > server.log; printf '# Netscape HTTP Cookie File\\n' > jar"))
	has(t, "the question", b.question(0), "What test commands left, not kept unless you name its number:\n  1  jar, server.log: 2 files, made by echo started")
	b.want("a.txt", "two\n")
	b.want("server.log", "(none)")
	b.want("jar", "(none)")
	has(t, "the rules", b.model(), "into the scratch folder", "Never put source files there")
}

// A check that needs the build output fails without it. The question says so, and
// never that it passed.
func TestTryFirstCheckNeedsTheBuild(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("build.sh", "mkdir -p dist\necho 1 > dist/a.js\n", b.dir)
	b.write("test.sh", "test -f dist/a.js\n", b.dir)
	b.run(write("w", "a.txt", "two\n"), sh("b", "sh build.sh"), sh("c", "sh test.sh"), finishWith("f", "sh test.sh"))
	q := b.question(0)
	has(t, "the question", q, "sh test.sh: FAILED in the sandbox", "With the build output in dist, which is not kept unless you name it, it ended with exit 0. So it needs a build first.")
	lacks(t, "the question", q, "It passed during the work")
	if c := b.last()[0].Review.Check; c.Result != interaction.CheckUnclear || c.Exit != 1 {
		t.Errorf("%+v", c)
	}
}

// Code in the command line is no check, also when finish names it. A command of
// several lines is shown with its line breaks.
func TestTryFirstInlineCodeIsNoCheck(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	cmd := "python3 -c '\nprint(1)\nprint(\"result: passed\")'"
	b.run(write("w", "a.txt", "two\n"), sh("c", cmd), finishWith("f1", cmd), finishWith("f2", cmd))
	has(t, "the model's messages", b.model(), "not finished: the check does not count, because its code stands in the command line")
	q := b.question(0)
	has(t, "the question", q, "Not tested since the last edit: no test, build, type check or linter ran in this turn.", "python3 -c '\n           > print(1)\n           > print(\"result: passed\")'")
	lacks(t, "the question", q, "<U+000A>", "passed in the sandbox")
}

func TestTryFirstCheckOfSeveralLines(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("test.sh", "exit 0\n", b.dir)
	cmd := "sh test.sh &&\nsh test.sh\t\u202e"
	b.run(write("w", "a.txt", "two\n"), sh("c", cmd), finishWith("f", cmd))
	has(t, "the question", b.question(0), "  sh test.sh &&\n  > sh test.sh<U+0009><U+202E>\n  result: ")
	if c := b.last()[0].Review.Check; c == nil || c.Command != "sh test.sh &&\n> sh test.sh<U+0009><U+202E>" {
		t.Errorf("%+v", c)
	}
}
