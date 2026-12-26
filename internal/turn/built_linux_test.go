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

// The output of a build is one line of the last question, and the same yes
// keeps it. A coverage report is left out.
func TestTryFirstBuildOutput(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.git("init", "-q")
	b.write("make.sh", "mkdir -p client/dist/assets coverage\nseq 2000 > client/dist/assets/app.js\necho page > client/dist/index.html\necho x > coverage/lcov.info\n", b.dir)
	b.run(write("w", "a.txt", "two\n"), sh("b", "sh make.sh"))
	has(t, "the question", b.question(0), "client/dist, 2 files, made by sh make.sh")
	r := b.last()[0].Review
	if len(b.last()) != 1 || len(r.Built) != 1 || len(r.Files) != 1 || r.Files[0].Path != "a.txt" || !strings.Contains(r.BuiltDiff, "client/dist/index.html") {
		t.Errorf("%d questions, built %+v, files %+v", len(b.last()), r.Built, r.Files)
	}
	b.want("a.txt", "two\n")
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

// A build folder that git ignores goes with the same yes. It is one record, so
// /undo takes all of it away.
func TestTryFirstIgnoredBuildOutput(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write(".gitignore", "dist\n", b.dir)
	b.git("init", "-q")
	b.write("make.sh", ignoredBuild, b.dir)
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if strings.Contains(q.Title, "hidden.js") {
			return interaction.Answer{Choice: interaction.ChoiceReject}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	b.run(write("w", "a.txt", "two\n"), sh("b", "sh make.sh"), sh("c", "test ! -e client/dist/nothing"))
	q := b.question(0)
	has(t, "the question", q, "client/dist, 2 files, made by sh make.sh, git ignores it", "client/dist/link", "client/dist/run.sh", "client/dist/hidden.js (you did not approve it)")
	lacks(t, "the questions", b.user.kinds()+q, "keep the new folder")
	r := b.last()[0].Review
	if len(r.Built) != 1 || !r.Built[0].Ignored || len(r.Built[0].Names) != 2 || len(r.Files) != 3 || !strings.Contains(r.BuiltDiff, "+page") {
		t.Errorf("built %+v, files %+v", r.Built, r.Files)
	}
	b.want("client/dist/index.html", "page\n")
	b.want("client/dist/hidden.js", "(none)")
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
