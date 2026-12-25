package sandbox

import (
	"slices"
	"strings"
	"testing"
)

func builtLines(p Packages) string {
	var out []string
	for _, b := range p.Built {
		out = append(out, b.Line()+": "+strings.Join(b.Files, " "))
	}
	return strings.Join(out, "\n")
}

// TestBuildOutput: a new folder of build output is one entry with the command
// that made it. What a check finds in it stays a file of its own, and the folder
// is copied with the rest.
func TestBuildOutput(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"client/a.js": "a\n", "old/dist/x.js": "x\n", "kept/dist/x.js": "x\n"})
		git(t, b.project, "init", "-q")
		git(t, b.project, "add", "client", "kept")
		b.run("rm -r kept/dist")
		b.stage("own/build/mine.js", "mine\n")
		build := `mkdir -p client/dist/assets; echo h > client/dist/index.html; seq 5000 > client/dist/assets/index-1.js; echo c > client/dist/assets/index-1.css`
		b.runCmd(Command{Line: "true && " + build, Shown: "npm run build"})
		b.run(`cd client/dist; echo '{"scripts":{"postinstall":"x"}}' > package.json; printf 'a\342\200\256b\n' > hidden.js; ln -s index.html link; echo x > run.sh; chmod +x run.sh; echo x > tsconfig.json; mkfifo pipe`)
		b.run("mkdir -p api/out; echo 1 > api/out/main.js; echo 2 > own/build/theirs.js; echo 2 > old/dist/y.js; mkdir kept/dist; echo 2 > kept/dist/y.js")
		b.run("cat client/dist/index.html")

		p := b.preview()
		want(t, "built", builtLines(p.Packages), "api/out, 1 file, made by "+cutLine("mkdir -p api/out; echo 1 > api/out/main.js; echo 2 > own/build/theirs.js; echo 2 > old/dist/y.js; mkdir kept/dist; echo 2 > kept/dist/y.js", 120)+": api/out/main.js\n"+
			"client/dist, 3 files, made by npm run build: client/dist/assets/index-1.css client/dist/assets/index-1.js client/dist/index.html")
		why := map[string]string{}
		for _, o := range p.Offers {
			why[o.Path] = o.Reason
		}
		if len(why) != 14 || why["client/dist/package.json"] == "" || why["client/dist/hidden.js"] == "" {
			t.Errorf("offered %q", why)
		}
		if len(p.Refused) != 1 || p.Refused[0].Path != "client/dist/pipe" {
			t.Errorf("refused %v", p.Refused)
		}
		_, left, err := b.l.Leftovers(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		// Without the content nobody knows yet about the hidden character.
		if i := slices.IndexFunc(left.Built, func(b Built) bool { return b.Folder == "client/dist" }); i < 0 || left.Built[i].Command != "npm run build" || len(left.Built[i].Files) != 4 {
			t.Errorf("with a plan: %s", builtLines(left))
		}
		if rep := b.keepAll(b.all(p)); len(rep.Refused) > 0 {
			t.Errorf("refused %s", refused(rep))
		}
		if b.read("client/dist/index.html") != "h\n" || b.read("api/out/main.js") != "1\n" {
			t.Error("the build output was not copied")
		}
		// Now the project has it, so a new build shows its files.
		b.run("echo 2 > client/dist/index.html; echo 2 > client/dist/new.js")
		want(t, "built again", builtLines(b.preview().Packages), "")
	})
}

// TestBuildOutputWithNetwork: the command is known there too, and git may ignore
// the folder, which stays a question of its own.
func TestBuildOutputWithNetwork(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".gitignore": "build\n", "a": "a\n"})
		git(t, b.project, "init", "-q")
		b.runCmd(Command{Line: "mkdir dist build; echo 1 > dist/a.js; echo 1 > build/a.js", Shown: "npm run fetch", Network: true})
		p := b.preview()
		want(t, "built", builtLines(p.Packages), "dist, 1 file, made by npm run fetch: dist/a.js")
		if len(p.Folders) != 1 || p.Folders[0].Path != "build" {
			t.Errorf("folders %v", p.Folders)
		}
	})
}

// TestCoverage: a report is left out like a tool cache, source code is not.
func TestCoverage(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"src/cover/cover.go": "source\n", "api/coverage/lcov.info": "old\n", "kept/coverage/index.html": "old\n"})
		git(t, b.project, "init", "-q")
		git(t, b.project, "add", "src", "kept")
		b.stage("lib/coverage/index.html", "mine\n")
		b.run(`mkdir -p coverage/lcov-report; echo 1 > coverage/lcov.info; echo 1 > coverage/lcov-report/sorter.js; echo n > api/coverage/lcov.info; echo n > api/coverage/x.json
echo n > kept/coverage/index.html; echo n > lib/coverage/more.js; mv src/cover src/coverage`)
		p := b.preview()
		want(t, "left out", p.LeftOut(), "Left out: 2 tool caches (api/coverage, coverage)")
		var offered []string
		for _, o := range p.Offers {
			offered = append(offered, o.Path)
		}
		want(t, "offered", strings.Join(offered, " "), "kept/coverage/index.html lib/coverage/index.html lib/coverage/more.js src/cover/cover.go src/coverage/cover.go")
		want(t, "built", builtLines(p.Packages), "src/coverage, 1 file, made by "+cutLine(VisibleName(b.l.ran[0].line), 120)+": src/coverage/cover.go")
		if rep := b.keepAll(b.all(p)); len(rep.Refused) > 0 {
			t.Errorf("refused %s", refused(rep))
		}
		if exists(b.path("coverage")) || b.read("api/coverage/lcov.info") != "old\n" || b.read("src/coverage/cover.go") != "source\n" {
			t.Error("a report reached the project, or source code did not")
		}
	})
}

// TestBuildOutputWithoutGit: then nothing is tracked, and an old folder is still
// the project's own.
func TestBuildOutputWithoutGit(t *testing.T) {
	onEachMethod(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"build/tool.js": "mine\n"})
		b.runCmd(Command{Line: "mkdir dist; echo 1 > dist/a.js; echo 2 > build/tool.js; echo 2 > build/b.js", Shown: "make"})
		want(t, "built", builtLines(b.preview().Packages), "dist, 1 file, made by make: dist/a.js")
	})
}
