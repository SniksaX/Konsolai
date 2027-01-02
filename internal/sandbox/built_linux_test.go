package sandbox

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func builtLines(p Packages) string {
	var out []string
	for _, b := range p.Built {
		out = append(out, b.Line()+": "+strings.Join(b.Files, " "))
	}
	return strings.Join(out, "\n")
}

func extraLines(p Preview) string {
	var out []string
	for _, x := range p.Extras {
		out = append(out, x.Line()+": "+strings.Join(x.Names, " "))
	}
	return strings.Join(out, "\n")
}

// with adds the yes to these extras.
func (b *box) with(s Selection, p Preview, names ...string) Selection {
	b.t.Helper()
	for _, name := range names {
		i := slices.IndexFunc(p.Extras, func(x Extra) bool { return x.Folder == name })
		if i < 0 {
			b.t.Fatalf("no extra %q in\n%s", name, extraLines(p))
		}
		for _, o := range p.Extras[i].Offers {
			s.Approved[o.Path] = o.Approval
		}
		if e := p.Extras[i].Entry; e != nil {
			s.Folders = append(s.Folders, e.Path)
		}
	}
	return s
}

// TestBuildOutput: a new folder of build output is one Extra with the command
// that made most of it, whatever a check finds in it. It is copied only when the user
// asks for it.
func TestBuildOutput(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"client/a.js": "a\n", "old/dist/x.js": "x\n", "kept/dist/x.js": "x\n"})
		git(t, b.project, "init", "-q")
		git(t, b.project, "add", "client", "kept")
		b.run("rm -r kept/dist")
		b.stage("own/build/mine.js", "mine\n")
		build := `mkdir -p client/dist/assets; echo h > client/dist/index.html; seq 5000 > client/dist/assets/index-1.js; echo c > client/dist/assets/index-1.css`
		// Each command needs a time of its own, or its files count for the next one.
		b.runCmd(Command{Line: "true && " + build, Shown: "npm run build"})
		b.nextTick()
		b.run(`cd client/dist; echo '{"scripts":{"postinstall":"x"}}' > package.json; printf 'a\342\200\256b\n' > hidden.js; ln -s index.html link; echo r > run.sh; chmod +x run.sh; echo t > tsconfig.json; mkfifo pipe`)
		b.nextTick()
		b.run("mkdir -p api/out; echo 1 > api/out/main.js; echo 2 > own/build/theirs.js; echo 2 > old/dist/y.js; mkdir kept/dist; echo 2 > kept/dist/y.js")
		b.nextTick()
		b.run("cat client/dist/index.html")

		p := b.preview()
		want(t, "built", extraLines(p), "api/out, 1 file, made by "+cutLine("mkdir -p api/out; echo 1 > api/out/main.js; echo 2 > own/build/theirs.js; echo 2 > old/dist/y.js; mkdir kept/dist; echo 2 > kept/dist/y.js", 120)+": api/out/main.js\n"+
			"client/dist, 8 files, made by "+Built{Command: b.l.ran[2].line}.Made()+", no diff can show 2 of them, 1 more cannot be copied: client/dist/assets/index-1.css client/dist/assets/index-1.js client/dist/hidden.js client/dist/index.html client/dist/link client/dist/package.json client/dist/run.sh client/dist/tsconfig.json")
		why := map[string]string{}
		for _, o := range p.Offers {
			why[o.Path] = o.Reason
		}
		// A folder with a file of a file tool, of git or of the project is none.
		if len(why) != 5 || slices.ContainsFunc(p.Offers, func(h Held) bool { return strings.HasPrefix(h.Path, "client/") || h.Extra }) {
			t.Errorf("offered %q", why)
		}
		if len(p.Refused) != 0 {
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
		if rep := b.keepAll(b.with(b.all(p), p, "client/dist")); refused(rep) != "client/dist/pipe: it is a pipe, a socket or a device" {
			t.Errorf("refused %s", refused(rep))
		}
		if b.read("client/dist/index.html") != "h\n" || exists(b.path("api/out")) {
			t.Error("the build output was not copied, or the other one was")
		}
		// Now the project has it, so a new build shows its files.
		b.run("echo 2 > client/dist/index.html; echo 2 > client/dist/new.js")
		if p := b.preview(); strings.Contains(extraLines(p), "client/dist") || !strings.Contains(offers(p), "client/dist/new.js") {
			t.Errorf("built again: %s, offered %s", extraLines(p), offers(p))
		}
	})
}

// TestBuildOutputWithNetwork: the line says that the command had network.
func TestBuildOutputWithNetwork(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".gitignore": "build\n", "a": "a\n"})
		git(t, b.project, "init", "-q")
		b.runCmd(Command{Line: "mkdir dist build; echo 1 > dist/a.js; echo 1 > build/a.js", Shown: "npm run fetch", Network: true})
		p := b.preview()
		want(t, "built", extraLines(p), "build, 1 file, made by npm run fetch with network, git ignores it: build/a.js\ndist, 1 file, made by npm run fetch with network: dist/a.js")
		if len(p.Folders) != 0 {
			t.Errorf("folders %v", p.Folders)
		}
	})
}

// TestCoverage: a report is kept only when the user asks for it. Source code that
// a command moved into such a folder is a file like any other.
func TestCoverage(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"src/cover/cover.go": "source\n", "api/coverage/lcov.info": "old\n", "kept/coverage/index.html": "old\n"})
		git(t, b.project, "init", "-q")
		git(t, b.project, "add", "src", "kept")
		b.stage("lib/coverage/index.html", "mine\n")
		b.run(`mkdir -p coverage/lcov-report; echo 1 > coverage/lcov.info; echo 1 > coverage/lcov-report/sorter.js; echo n > api/coverage/lcov.info; echo n > api/coverage/x.json
echo n > kept/coverage/index.html; echo n > lib/coverage/more.js; mv src/cover src/coverage`)
		p := b.preview()
		var offered []string
		for _, o := range p.Offers {
			offered = append(offered, o.Path)
		}
		want(t, "offered", strings.Join(offered, " "), "api/coverage/lcov.info api/coverage/x.json kept/coverage/index.html lib/coverage/index.html lib/coverage/more.js src/cover/cover.go src/coverage/cover.go")
		want(t, "built", extraLines(p), "coverage, 2 files, made by "+Built{Command: b.l.ran[0].line}.Made()+": coverage/lcov-report/sorter.js coverage/lcov.info")
		if rep := b.keepAll(b.all(p)); len(rep.Refused) > 0 {
			t.Errorf("refused %s", refused(rep))
		}
		if exists(b.path("coverage")) || b.read("src/coverage/cover.go") != "source\n" {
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
		want(t, "built", extraLines(b.preview()), "dist, 1 file, made by make: dist/a.js")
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

func (b *box) ignoredLeft() string {
	var all []Entry
	for _, e := range b.leftovers() {
		all = append(all, e)
	}
	return ignoredLines(all)
}

// nextTick returns when the clock of the file system is past every file there is.
// A file with the time at which a command starts could be from before it, so its
// folder would keep a question.
func (b *box) nextTick() {
	b.t.Helper()
	before, err := b.l.clock()
	now := before
	for end := time.Now().Add(10 * time.Second); err == nil && now <= before && time.Now().Before(end); {
		time.Sleep(100 * time.Microsecond)
		now, err = b.l.clock()
	}
	if err != nil || now <= before {
		b.t.Fatalf("the clock of the file system stands still at %d: %v", now, err)
	}
}

// TestIgnoredBuildOutput: offline commands made all of the folder, so one line is
// enough. It is still one record, and what a check finds is named.
func TestIgnoredBuildOutput(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := ignoredBox(t, e)
		b.runCmd(Command{Line: `mkdir -p client/dist/assets/dist; cd client/dist; echo h > index.html; seq 5000 > assets/app.js; printf '\211PNG\0\1' > assets/dist/logo.png`, Shown: "npm run build"})
		b.nextTick()
		b.run(`cd client/dist; ln -s index.html link; echo x > run.sh; chmod +x run.sh; printf 'a\342\200\256b\n' > hidden.js; echo '{"scripts":{"postinstall":"x"}}' > package.json; echo x > tsconfig.json; printf '\177ELF\0\0\0\0\0' > lib.so; ln -s ../../.. away; mkfifo pipe`)
		const line = "client/dist, 3 files, made by npm run build, git ignores it"
		p := b.preview()
		if len(p.Folders)+len(p.Offers)+len(p.Refused) != 0 || len(p.Extras) != 1 {
			t.Fatalf("folders %+v, offers %s, extras %s", p.Folders, offers(p), extraLines(p))
		}
		x := p.Extras[0]
		if x.Files != 9 || x.NoDiff != 4 || x.Left != 2 || x.Entry == nil || !x.Ignored || x.Command == "" {
			t.Errorf("%s, entry %v, %q", x.Line(), x.Entry != nil, x.Names)
		}
		if !strings.Contains(x.Diff, "diff --git a/client/dist/index.html b/client/dist/index.html\n--- ") || !strings.Contains(x.Diff, "+h\n") {
			t.Errorf("%.500s", x.Diff)
		}

		built := b.leftovers()["client/dist"].Built
		if built == nil {
			t.Fatal("no build output with a plan")
		}
		var odd, asks []string
		for _, h := range built.Odd {
			if odd = append(odd, h.Path[len("client/dist/"):]); h.Reason != "" {
				asks = append(asks, h.Path[len("client/dist/"):])
			}
			if h.Within != "client/dist" {
				t.Errorf("%+v", h)
			}
		}
		want(t, "named", strings.Join(odd, " "), "hidden.js lib.so link package.json run.sh tsconfig.json")
		want(t, "asked", strings.Join(asks, " "), "hidden.js lib.so package.json")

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
			want(t, name, b.ignoredLeft(), tc.want)
			_ = b.l.Close()
			_ = removeTree(b.project)
		}

		// The user removed it while the command ran, or the sandbox was lost.
		b := ignoredBox(t, e)
		put(t, b.path("dist/a"), "mine\n")
		b.run("rm -r dist; mkdir dist; echo 1 > dist/a")
		_ = removeTree(b.path("dist"))
		want(t, "there before", b.ignoredLeft(), "")
		b.reopen(Turn{})
		b.run("mkdir dist; echo 1 > dist/a")
		want(t, "before the loss", b.ignoredLeft(), "dist, 1 file, made by mkdir dist; echo 1 > dist/a, git ignores it")
		s, err := b.l.Save(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		b.reopen(Turn{})
		if err := b.l.Restore(t.Context(), s); err != nil {
			t.Fatal(err)
		}
		b.run("echo 2 > dist/b; chmod 600 dist/a")
		want(t, "restored", b.ignoredLeft(), "")
	})
}

// TestExtras: which files are build output or left by tests, and which never are.
func TestExtras(t *testing.T) {
	next := `mkdir -p .next/server/app .next/cache; echo built > .next/server/app/page.js; seq 9 > .next/BUILD_ID; printf '\0\1\2' > .next/cache/1.sst; printf '{"a":%5000s1}' > .next/x.map; `
	const page = "export default 1\nexport const a = 2\n"
	for name, tc := range map[string]struct {
		files map[string]string
		add   string
		run   []string
		stage string
		want  string // Folder, Files, NoDiff
		other string // what the usual question has
	}{
		"new":                    {run: []string{next}, want: ".next 4 2"},
		"ignored":                {files: map[string]string{".gitignore": ".next\n"}, run: []string{next}, want: ".next 4 2"},
		"built before":           {files: map[string]string{".next/BUILD_ID": "old\n", ".next/old": "x\n"}, run: []string{"rm .next/old; " + next}, want: ".next 5 2"},
		"a page is gone":         {files: map[string]string{"app/page.js": page, "app/a": "1\n"}, add: "app", run: []string{next + "cp app/page.js .next/page.js; rm app/page.js"}, want: ".next 5 2", other: "app/page.js"},
		"tracked":                {files: map[string]string{"out/a.js": "1\n"}, add: "out", run: []string{"echo 2 > out/b.js"}, other: "out/b.js"},
		"there and not made":     {files: map[string]string{"out/a.js": "1\n"}, run: []string{"echo 2 > out/b.js"}, other: "out/b.js"},
		"a file tool wrote":      {stage: "dist/own.js", run: []string{"echo 2 > dist/b.js"}, other: "dist/b.js dist/own.js"},
		"moved and changed":      {files: map[string]string{"src/a.js": page}, add: "src", run: []string{"mkdir build; mv src/a.js build/a.js; echo more >> build/a.js"}, other: "build/a.js src/a.js"},
		"compiled again":         {files: map[string]string{"src/a.js": page}, add: "src", run: []string{"mkdir dist; echo compiled > dist/a.js; rm src/a.js"}, want: "dist 1 0", other: "src/a.js"},
		"deleted":                {files: map[string]string{".next/a": "1\n"}, run: []string{"rm -r .next"}, other: ".next/a"},
		"build info":             {files: map[string]string{"old.tsbuildinfo": "1\n"}, add: "old.tsbuildinfo", run: []string{"echo 2 > old.tsbuildinfo; echo 2 > tsconfig.tsbuildinfo"}, want: "tsconfig.tsbuildinfo 1 0", other: "old.tsbuildinfo"},
		"left by tests":          {run: []string{"echo 1 > server.log; echo 1 > notes.txt; echo x > cookies.txt", `printf '# Netscape HTTP Cookie File\n' > jar`}, want: " 3 0", other: "notes.txt"},
		"a folder for tries":     {stage: "scratch/try.mjs", run: []string{"mkdir -p scratch/db; echo 1 > scratch/db/a.db; echo 1 > notes.txt"}, want: " 2 0", other: "notes.txt"},
		"not a try":              {run: []string{"mkdir scratch; echo 1 > scratch/a.txt; printf 'SQLite format 3\\000x' > scratch/a.db; echo 1 > scratch/Makefile; printf 'a\\342\\200\\256b\\n' > scratch/hidden.txt; printf 'x\\000y' > scratch/prog; printf '#!/bin/sh\\n' > scratch/run.sh; chmod +x scratch/run.sh"}, want: " 3 1", other: "scratch/Makefile scratch/hidden.txt scratch/prog"},
		"scratch of the project": {files: map[string]string{"scratch/a.txt": "1\n"}, run: []string{"echo 2 > scratch/b.txt"}, other: "scratch/b.txt"},
		"moved into scratch":     {files: map[string]string{"src/a.js": page}, add: "src", run: []string{"mkdir scratch; mv src/a.js scratch/a.js"}, other: "scratch/a.js src/a.js"},
		"a log of git":           {files: map[string]string{"server.log": "1\n"}, add: "server.log", run: []string{"echo 2 >> server.log"}, other: "server.log"},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, tc.files)
				git(t, b.project, "init", "-q")
				if tc.add != "" {
					git(t, b.project, "add", tc.add)
				}
				if tc.stage != "" {
					b.stage(tc.stage, "mine\n")
				}
				for _, line := range tc.run {
					b.run(line)
				}
				p := b.preview()
				var got []string
				for _, x := range p.Extras {
					got = append(got, fmt.Sprintf("%s %d %d", x.Folder, x.Files, x.NoDiff))
				}
				want(t, "extras", strings.Join(got, "|"), tc.want)
				want(t, "others", offers(p), tc.other)
				if len(p.Folders)+len(p.Refused)+len(p.Conflicts) != 0 {
					t.Errorf("folders %v, refused %v, conflicts %v", p.Folders, p.Refused, p.Conflicts)
				}
				var names []string
				for _, x := range p.Extras {
					names = append(names, x.Folder)
				}
				if rep := b.keepAll(b.with(b.all(p), p, names...)); len(rep.Refused) > 0 {
					t.Errorf("refused %s", refused(rep))
				}
				if left := b.preview(); len(left.Extras)+len(left.Offers) != 0 {
					t.Errorf("left after a yes to all: %s, %s", extraLines(left), offers(left))
				}
			})
		})
	}
}
