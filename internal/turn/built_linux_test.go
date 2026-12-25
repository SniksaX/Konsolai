package turn

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/scout"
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
		r.Profile.Agents = config.Builtin().Agents
		r.Profile.LLM.StickySlots = "off" // no request besides the chat
	}
	const note = "Scouts see the project without your changes, which still wait in the sandbox."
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
