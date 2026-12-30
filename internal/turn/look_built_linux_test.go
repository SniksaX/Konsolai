package turn

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// After a build that passed, the look opens the built app and not the dev
// server, as long as the output is whole and fits the files. The page of the dev
// server has a fault here, so the question shows which one was opened.
func TestLookAtTheBuiltApp(t *testing.T) {
	for _, name := range []string{"node", "npm"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is not installed")
		}
	}
	const (
		serve   = `require("http").createServer((q,s)=>{ s.setHeader("content-type","text/html"); s.end(require("fs").readFileSync("FILE")) }).listen(PORT)`
		scripts = `{"scripts":{"dev":"node dev.js","build":"node build.js","start":"node start.js"}}`
		note    = "It was the app as the last build made it, started with npm run start."
		fault   = "devOnly"
	)
	build := func(id string) llm.Message { return sh(id, "npm run build 2>&1 | tail -5") }
	style := func(id, text string) llm.Message { return write(id, "app/page.css", text) }
	named := map[string]any{"start_command": "npm run dev", "start_port": 4321}
	for name, c := range map[string]struct {
		steps  []llm.Message
		finish map[string]any
		pkg    string
		built  bool
	}{
		"built":                {steps: []llm.Message{style("w", "p{}"), build("b")}, built: true},
		"dev is named":         {steps: []llm.Message{style("w", "p{}"), build("b")}, finish: named, built: true},
		"text changed since":   {steps: []llm.Message{style("w", "p{}"), build("b"), write("r", "README.md", "new\n"), sh("t", "npm run build >/dev/null && ls")}, built: true},
		"no build":             {steps: []llm.Message{style("w", "p{}")}},
		"page changed since":   {steps: []llm.Message{style("w", "p{}"), build("b"), style("w2", "p{margin:0}")}},
		"changed by a command": {steps: []llm.Message{style("w", "p{}"), build("b"), sh("s", "echo 'h1{}' > app/more.css")}},
		"last build failed":    {steps: []llm.Message{style("w", "p{}"), build("b"), style("w2", "broken"), build("b2")}},
		"output changed since": {steps: []llm.Message{style("w", "p{}"), build("b"), sh("s", "rm dist/index.html; echo x > dist/other.html")}},
		"no start script":      {steps: []llm.Message{style("w", "p{}"), build("b")}, pkg: `{"scripts":{"dev":"node dev.js","build":"node build.js"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			if c.pkg == "" {
				c.pkg = scripts
			}
			// A whole turn has the real limits, and a busy computer can take longer to
			// start a browser. Only then a case runs again.
			var l *interaction.ReviewLook
			for try := 0; try < 3 && (l == nil || l.Why != ""); try++ {
				if l != nil {
					t.Logf("again, nobody looked: %s", l.Why)
				}
				b := newLookTurn(t, false)
				b.write("package.json", c.pkg, b.dir)
				b.write("dev.html", strings.Replace(pageGood, "</body>", "<script>devOnly()</script></body>", 1), b.dir)
				b.write("good.html", pageGood, b.dir)
				b.write("dev.js", strings.NewReplacer("FILE", "dev.html", "PORT", "4321").Replace(serve), b.dir)
				b.write("start.js", strings.NewReplacer("FILE", "dist/index.html", "PORT", "4322").Replace(serve), b.dir)
				b.write("build.js", `const fs=require("fs"); if (fs.readFileSync("app/page.css","utf8").includes("broken")) process.exit(1); fs.mkdirSync("dist",{recursive:true}); fs.copyFileSync("good.html","dist/index.html")`, b.dir)
				b.at(pick(interaction.ChoiceApprove, ""))
				b.run(append(c.steps, finishAt("f1", "done", c.finish), finishAt("f2", "still", c.finish))...)
				l = b.look(0)
			}
			text := strings.Join(append(l.Found, l.Notes...), "\n")
			if l.Why != "" {
				t.Fatalf("nobody looked: %s\n%s", l.Why, l.Output)
			}
			if got := strings.Contains(text, note); got != c.built || strings.Contains(text, fault) == c.built {
				t.Errorf("the built app: %v, want %v\n%s", got, c.built, text)
			}
		})
	}
}
