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

// TestBuildOutputWithNetwork: the command is known there too. A folder that git
// ignores stays a question of its own then.
func TestBuildOutputWithNetwork(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".gitignore": "build\n", "a": "a\n"})
		git(t, b.project, "init", "-q")
		b.runCmd(Command{Line: "mkdir dist build; echo 1 > dist/a.js; echo 1 > build/a.js", Shown: "npm run fetch", Network: true})
		p := b.preview()
		want(t, "built", builtLines(p.Packages), "dist, 1 file, made by npm run fetch: dist/a.js")
		if len(p.Folders) != 1 || p.Folders[0].Path != "build" || p.Folders[0].Built != nil {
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

// ignoredBox is a project in which git ignores each folder of build output.
func ignoredBox(t *testing.T, e *engine) *box {
	b := newBox(t, e, map[string]string{".gitignore": "dist\nbuild\nout\nother\n", "client/a.js": "a\n"})
	git(t, b.project, "init", "-q")
	git(t, b.project, "add", ".")
	return b
}

// ignoredLines are the folders of build output that need no question.
func ignoredLines(folders []Entry) string {
	var out []string
	for _, f := range folders {
		if f.Built != nil {
			out = append(out, f.Built.Line())
		}
	}
	return strings.Join(out, "\n")
}

// TestIgnoredBuildOutput: offline commands made all of the folder, so one line is
// enough. It is still one record, and what a check finds is named.
func TestIgnoredBuildOutput(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := ignoredBox(t, e)
		b.runCmd(Command{Line: `mkdir -p client/dist/assets/dist; cd client/dist; echo h > index.html; seq 5000 > assets/app.js; printf '\211PNG\0\1' > assets/dist/logo.png`, Shown: "npm run build"})
		b.run(`cd client/dist; ln -s index.html link; echo x > run.sh; chmod +x run.sh; printf 'a\342\200\256b\n' > hidden.js; echo '{"scripts":{"postinstall":"x"}}' > package.json; echo x > tsconfig.json; printf '\177ELF\0\0\0\0\0' > lib.so; ln -s ../../.. away; mkfifo pipe`)
		const line = "client/dist, 3 files, made by npm run build, git ignores it"
		p := b.preview()
		if len(p.Folders) != 1 || len(p.Offers) != 0 {
			t.Fatalf("folders %+v, offers %s", p.Folders, offers(p))
		}
		want(t, "line", ignoredLines(p.Folders), line)
		built := p.Folders[0].Built
		var odd, asks []string
		for _, h := range built.Odd {
			if odd = append(odd, h.Path[len("client/dist/"):]); h.Reason != "" {
				asks = append(asks, h.Path[len("client/dist/"):])
			}
			if h.Within != "client/dist" || h.Diff == "" {
				t.Errorf("%+v", h)
			}
		}
		want(t, "named", strings.Join(odd, " "), "hidden.js lib.so link package.json run.sh tsconfig.json")
		want(t, "asked", strings.Join(asks, " "), "hidden.js lib.so package.json")
		if !strings.Contains(built.Diff, "diff --git a/client/dist/index.html b/client/dist/index.html\n--- ") || !strings.Contains(built.Diff, "+h\n") || strings.Contains(built.Diff, "hidden.js") {
			t.Errorf("%.500s", built.Diff)
		}
		if len(p.Refused) != 2 || p.Refused[0].Path != "client/dist/away" || p.Refused[1].Path != "client/dist/pipe" {
			t.Errorf("refused %v", p.Refused)
		}

		// With a plan, the first try holds what needs a yes and copies nothing of it.
		want(t, "left", ignoredLines([]Entry{b.leftovers()["client/dist"]}), line)
		rep := b.keepLeft(nil, "client/dist")
		want(t, "held", held(rep)+"|"+kept(rep)+"|"+strings.Join(rep.Waiting, " "), "client/dist/hidden.js client/dist/lib.so client/dist/package.json||client/dist")
		rep = b.keepLeft(map[string]string{"client/dist/lib.so": rep.Held[1].Approval}, "client/dist")
		want(t, "kept", kept(rep), "client/dist")
		for name, there := range map[string]bool{"index.html": true, "assets/dist/logo.png": true, "link": true, "run.sh": true, "tsconfig.json": true, "lib.so": true, "hidden.js": false, "package.json": false, "away": false, "pipe": false} {
			if exists(b.path("client/dist/"+name)) != there {
				t.Errorf("%s exists: %v", name, !there)
			}
		}
		mark, err := MarkFolder(b.path("client/dist"))
		if err != nil || len(b.records) != 1 || b.records[0].AfterHash != mark || b.records[0].Files != 7 {
			t.Errorf("%v %+v", err, b.records)
		}
	})
}

// TestIgnoredBuildOutputAsks: when it is not sure that offline commands of this
// turn made every file, the folder keeps its question.
func TestIgnoredBuildOutputAsks(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		online := func(line string) Command { return Command{Line: line, Network: true} }
		for name, tc := range map[string]struct {
			prepare func(b *box)
			cmds    []Command
			want    string
		}{
			"made with network":     {nil, []Command{online("mkdir dist; echo 1 > dist/a")}, ""},
			"one file with network": {nil, []Command{online("mkdir dist; echo 1 > dist/a"), {Line: "echo 2 > dist/b"}}, ""},
			"network at the end":    {nil, []Command{{Line: "mkdir dist; echo 1 > dist/a"}, online("mkdir -p dist; echo 2 > dist/b")}, ""},
			"network, then changed": {nil, []Command{online("mkdir dist; echo 1 > dist/a"), {Line: "echo 2 >> dist/a; chmod 600 dist/a"}}, ""},
			"network, then moved":   {nil, []Command{online("echo 1 > a"), {Line: "mkdir dist; mv a dist/b"}}, ""},
			"network, folder moved": {nil, []Command{online("mkdir x; echo 1 > x/a"), {Line: "mv x dist"}}, ""},
			"network elsewhere":     {nil, []Command{online("echo 1 > a"), {Line: "mkdir dist; echo 1 > dist/a"}}, "dist, 1 file, made by mkdir dist; echo 1 > dist/a, git ignores it"},
			"not a build name":      {nil, []Command{{Line: "mkdir -p other/dist; echo 1 > other/dist/a"}}, ""},
			"packages inside":       {nil, []Command{{Line: "mkdir -p dist/node_modules/p; echo 1 > dist/a; echo 1 > dist/node_modules/p/i.js"}}, ""},
			"too many odd files":    {nil, []Command{{Line: "mkdir dist; echo 1 > dist/a; for i in $(seq 21); do ln -s a dist/$i; done"}}, ""},
			"more than 500 files":   {nil, []Command{{Line: "mkdir dist; for i in $(seq 600); do echo $i > dist/$i; done", Shown: "make"}}, "dist, 600 files, made by make, git ignores it"},
			"git tracks one of them": {func(b *box) {
				put(t, b.path("dist/a"), "1\n")
				git(t, b.project, "add", "-f", "dist")
				_ = removeTree(b.path("dist"))
			}, []Command{{Line: "mkdir dist; echo 1 > dist/b"}}, ""},
			"there at the start":     {func(b *box) { put(t, b.path("dist/a"), "1\n") }, []Command{{Line: "rm -r dist; mkdir dist; echo 2 > dist/a"}}, ""},
			"written by a file tool": {func(b *box) { b.stage("dist/a", "1\n") }, []Command{{Line: "echo 2 > dist/b"}}, ""},
		} {
			b := ignoredBox(t, e)
			if tc.prepare != nil {
				tc.prepare(b)
			}
			for _, c := range tc.cmds {
				b.runCmd(c)
			}
			p := b.preview()
			want(t, name, ignoredLines(p.Folders), tc.want)
			if name != "there at the start" && len(p.Folders) != 1 {
				t.Errorf("%s: folders %v", name, p.Folders)
			}
			_ = b.l.Close()
			_ = removeTree(b.project)
		}

		// The user removed it while the command ran, or the sandbox was lost.
		b := ignoredBox(t, e)
		put(t, b.path("dist/a"), "mine\n")
		b.run("rm -r dist; mkdir dist; echo 1 > dist/a")
		_ = removeTree(b.path("dist"))
		want(t, "there before", ignoredLines(b.preview().Folders), "")
		b.reopen(Turn{})
		b.run("mkdir dist; echo 1 > dist/a")
		want(t, "before the loss", ignoredLines(b.preview().Folders), "dist, 1 file, made by mkdir dist; echo 1 > dist/a, git ignores it")
		s, err := b.l.Save(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		b.reopen(Turn{})
		if err := b.l.Restore(t.Context(), s); err != nil {
			t.Fatal(err)
		}
		b.run("echo 2 > dist/b; chmod 600 dist/a")
		want(t, "restored", ignoredLines(b.preview().Folders), "")
	})
}
