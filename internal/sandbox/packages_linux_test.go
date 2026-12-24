package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// npmLine stands for one plain npm install.
const npmLine = `mkdir -p node_modules/a/lib node_modules/@s/b node_modules/.bin && echo a > node_modules/a/i.js && echo l > node_modules/a/lib/l.js && echo b > node_modules/@s/b/i.js && ln -sf ../a/i.js node_modules/.bin/a && echo {} > node_modules/.package-lock.json`

func (b *box) install(line string) int {
	b.t.Helper()
	_, code := b.runCmd(Command{Line: line, Network: true, Install: &PlainInstall{Text: "npm install a", Dir: b.project, Folders: []string{"node_modules"}, Locks: []string{"package-lock.json"}}})
	return code
}

// said is what the questions say about the packages, in short.
func said(p Packages) string {
	var out []string
	for _, in := range p.Installs {
		out = append(out, in.Lines()...)
	}
	for _, o := range p.Others {
		out = append(out, "ask "+o.Path)
	}
	if s := p.LeftOut(); s != "" {
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

const whole = "2 packages, 4 files, 1 program in node_modules"

func withInstalls(t *testing.T, e *engine, files map[string]string) *box {
	t.Helper()
	all := map[string]string{".gitignore": "node_modules/\n"}
	for name, text := range files {
		all[name] = text
	}
	b := newBox(t, e, all)
	git(t, b.project, "init", "-q")
	return b
}

// TestInstallAndWhatComesAfter: what an install left is one line. What changed
// after it, however it was done, is asked about.
func TestInstallAndWhatComesAfter(t *testing.T) {
	const first = "1 package, 2 files, 1 program in node_modules\nask node_modules/a"
	const gone = "a part of it was deleted after its download"
	for name, tc := range map[string]struct {
		then string
		want string
	}{
		"nothing":               {"true", whole},
		"only a look":           {"cat node_modules/a/i.js", whole},
		"another text":          {"echo x >> node_modules/a/i.js", first},
		"same size and time":    {"touch -r node_modules/a/i.js t; printf 'x\\n' > node_modules/a/i.js; touch -r t node_modules/a/i.js; rm t", first},
		"another file there":    {"echo x > t; cp -p node_modules/a/i.js u; mv t node_modules/a/i.js; rm u", first},
		"the same file moved":   {"mv node_modules/a/i.js node_modules/a/j.js", first},
		"a file more":           {"echo x > node_modules/a/new.js", first},
		"a file less":           {"rm node_modules/a/lib/l.js", first},
		"it may run":            {"chmod +x node_modules/a/i.js", first},
		"another link":          {"ln -sf ../@s/b/i.js node_modules/.bin/a", "2 packages, 4 files in node_modules\nask node_modules/.bin/a"},
		"a new program":         {"echo x > node_modules/.bin/c", whole + "\nask node_modules/.bin/c"},
		"a new package":         {"mkdir node_modules/c && echo c > node_modules/c/i.js", whole + "\nask node_modules/c"},
		"a package in one":      {"mkdir -p node_modules/a/node_modules/c && echo c > node_modules/a/node_modules/c/i.js", whole + "\nask node_modules/a/node_modules/c"},
		"tool caches":           {"mkdir -p node_modules/.vite node_modules/.vitest-cache/v && echo x > node_modules/.vite/x && echo x > node_modules/.vitest-cache/v/x", whole + "\nLeft out: 2 tool caches in node_modules (.vite, .vitest-cache)"},
		"a cache of a download": {"mkdir -p node_modules/a/__pycache__ && echo x > node_modules/a/__pycache__/x", whole + "\nLeft out: 1 tool cache in node_modules (a/__pycache__)"},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := withInstalls(t, e, nil)
				b.install(npmLine)
				time.Sleep(15 * time.Millisecond)
				b.run(tc.then)
				p := b.preview()
				want(t, "the packages", said(p.Packages), tc.want)
				_, left, err := b.l.Leftovers(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				want(t, "with a plan", said(left), tc.want)
				if name == "a file less" && (len(p.Others) != 1 || p.Others[0].Why != gone) {
					t.Errorf("%+v", p.Others)
				}
			})
		})
	}
}

// TestNoPlainInstall: without a plain install that ended well, everything in the
// folder is one question.
func TestNoPlainInstall(t *testing.T) {
	const all = "ask node_modules/.bin/a\nask node_modules/.package-lock.json\nask node_modules/@s/b\nask node_modules/a"
	for name, tc := range map[string]struct {
		run  func(b *box)
		want string
	}{
		"offline":          {func(b *box) { b.run(npmLine) }, all},
		"a longer command": {func(b *box) { b.runCmd(Command{Line: npmLine, Network: true}) }, all},
		"it failed":        {func(b *box) { b.install(npmLine + "; exit 1") }, all},
		"another one on top": {func(b *box) {
			b.install(npmLine)
			b.runCmd(Command{Line: "mkdir -p node_modules/a; echo x > node_modules/a/i.js", Network: true})
		}, "1 package, 2 files, 1 program in node_modules\nask node_modules/a"},
		"two installs": {func(b *box) {
			b.install(npmLine)
			b.install("mkdir -p node_modules/c && echo c > node_modules/c/i.js")
		}, "1 package, 1 file in node_modules\n" + whole},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := withInstalls(t, e, nil)
				tc.run(b)
				got := strings.Split(said(b.preview().Packages), "\n")
				slices.Sort(got)
				wanted := strings.Split(tc.want, "\n")
				slices.Sort(wanted)
				want(t, "the packages", strings.Join(got, "\n"), strings.Join(wanted, "\n"))
			})
		})
	}
}

// TestInstallOverOldPackages: replaced and deleted files are counted. What an
// offline command changes in a package of before keeps its diff.
func TestInstallOverOldPackages(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := withInstalls(t, e, map[string]string{"node_modules/a/i.js": "old\n", "node_modules/a/gone.js": "g\n", "node_modules/o/i.js": "o\n", "node_modules/o/j.js": "j\n"})
		b.install("rm node_modules/a/gone.js; " + npmLine)
		b.run("echo mine >> node_modules/o/i.js; mkdir node_modules/c; echo c > node_modules/c/i.js")
		p := b.preview()
		want(t, "the packages", said(p.Packages), whole+"\n1 package was there before: 1 file replaced, 1 deleted\nask node_modules/c")
		for _, o := range p.Offers {
			if diff := !o.Install && !o.Other; diff != (o.Path == "node_modules/o/i.js") {
				t.Errorf("%s: install %v, other %v", o.Path, o.Install, o.Other)
			}
		}
		// A no to the rest keeps the install.
		s := b.all(p)
		s.Folders, s.Without = nil, nil
		for _, f := range p.Folders {
			if f.Installed > 0 {
				s.Folders = append(s.Folders, f.Path)
			}
		}
		for _, o := range p.Others {
			s.Without = append(s.Without, o.Paths...)
		}
		b.keepAll(s)
		want(t, "the project", b.read("node_modules/a/i.js")+b.read("node_modules/@s/b/i.js")+b.read("node_modules/o/i.js")+b.read("node_modules/c/i.js"), "a\nb\no\nmine\n")
	})
}

// TestCutInstallOverAnOldPackage: when a later command deletes a part of what the
// install brought into an old package, the rest of it is no part of the install:
// each file shows its diff, as every change to an old package does. A tool cache
// in an old folder is offered nowhere.
func TestCutInstallOverAnOldPackage(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := withInstalls(t, e, map[string]string{"node_modules/a/i.js": "old\n", "node_modules/a/gone.js": "g\n"})
		b.install("rm node_modules/a/gone.js; " + npmLine)
		b.run("rm node_modules/a/lib/l.js; mkdir node_modules/.vite; echo x > node_modules/.vite/x")
		p := b.preview()
		want(t, "the packages", said(p.Packages), "1 package, 2 files, 1 program in node_modules\nLeft out: 1 tool cache in node_modules (.vite)")
		var shown []string
		for _, o := range p.Offers {
			if !o.Install && !o.Other && o.Diff != "" {
				shown = append(shown, o.Path)
			}
		}
		want(t, "with a diff", strings.Join(shown, " "), "node_modules/a/gone.js node_modules/a/i.js")
		if strings.Contains(offers(p), ".vite") || len(p.Refused) > 0 {
			t.Errorf("offers %s, refused %+v", offers(p), p.Refused)
		}
		for rel := range b.leftovers() {
			if strings.Contains(rel, ".vite") {
				t.Errorf("with a plan it offers %s", rel)
			}
		}
	})
}

// TestLeftOutOfAFolder: tool caches and what the user did not agree to are not
// in the copy, not in its record and not there for the last check.
func TestLeftOutOfAFolder(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := withInstalls(t, e, nil)
		b.install(npmLine)
		b.run("mkdir -p node_modules/.vite node_modules/c; echo x > node_modules/.vite/x; echo c > node_modules/c/i.js; ln -s ../../.gitignore node_modules/c/out")
		p := b.preview()
		if len(p.Folders) != 1 || p.Folders[0].Files != 6 || p.Folders[0].Installed != 5 || p.Folders[0].Others != 1 {
			t.Fatalf("%+v", p.Folders)
		}
		title, detail := p.Question()
		if !strings.Contains(title, "keep this part of the installed packages?") || !strings.HasPrefix(detail, "node_modules/c  1 file  (a command without network made or changed it)\nNot copied with it:\n  node_modules/c/out (the link leaves the folder: ../../.gitignore)") {
			t.Errorf("%s\n%s", title, detail)
		}
		var out bytes.Buffer
		if _, _, err := b.l.Recheck(context.Background(), Check{Line: "LC_ALL=C ls -A node_modules node_modules/a", Folders: []string{"node_modules"}, Without: []string{"node_modules/c"}, Out: &out}); err != nil {
			t.Fatal(err)
		}
		// The link in .bin was not chosen here.
		want(t, "the check sees", strings.Join(strings.Fields(out.String()), " "), "node_modules: .bin .package-lock.json @s a node_modules/a: i.js lib")
		s, _ := b.links(p, "node_modules")
		s.Without = []string{"node_modules/c"}
		rep := b.keepAll(s)
		if len(rep.Refused) > 0 || exists(b.path("node_modules/.vite")) || exists(b.path("node_modules/c")) || b.read("node_modules/.bin/a") != "a\n" {
			t.Errorf("refused %q, .vite %v, c %v, .bin/a %q", refused(rep), exists(b.path("node_modules/.vite")), exists(b.path("node_modules/c")), b.read("node_modules/.bin/a"))
		}
		mark, err := MarkFolder(b.path("node_modules"))
		if last := b.records[len(b.records)-1]; err != nil || last.AfterHash != mark || last.Files != 5 {
			t.Errorf("recorded %+v, on disk %s %v", last, mark, err)
		}
	})
}

// TestNewAnswerForNewParts: the version of the one question follows its parts.
func TestNewAnswerForNewParts(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := withInstalls(t, e, nil)
		b.install(npmLine)
		b.run("echo x >> node_modules/a/i.js")
		one := b.preview().Packages.Version
		b.run("echo src > src.js")
		want(t, "after a change elsewhere", b.preview().Packages.Version, one)
		b.run("touch -r node_modules/a/i.js t; printf 'a\\ny\\n' > node_modules/a/i.js; touch -r t node_modules/a/i.js; rm t")
		if b.preview().Packages.Version == one {
			t.Error("the same yes counts for another text")
		}
	})
}

// TestManyInstalledFiles: a folder that git does not ignore keeps its limit.
// TestManyInstalledFiles: a new folder of packages is kept as a whole whatever its
// size, also when git does not ignore it or is not there.
func TestManyInstalledFiles(t *testing.T) {
	for name, repository := range map[string]bool{"no git": false, "not ignored": true} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, map[string]string{"x": "x\n", "web/x": "x\n"})
				if repository {
					git(t, b.project, "init", "-q")
				}
				b.install(fmt.Sprintf("for at in . web; do mkdir -p $at/node_modules/a; for i in $(seq %d); do echo $i > $at/node_modules/a/$i; done; done", MaxFolderFiles+1))
				p := b.preview()
				if len(p.Installs) != 1 || len(p.Others)+len(p.Offers)+len(p.Refused)+len(p.Stays) != 0 || len(p.Folders) != 2 {
					t.Fatalf("%+v %+v %+v", p.Packages, p.Refused, p.Folders)
				}
				list, packages, err := b.l.Leftovers(context.Background())
				if groups, rest := PackageGroups(list, packages); err != nil || len(groups) != 1 || len(rest) != 0 {
					t.Errorf("%+v %+v %v", groups, rest, err)
				}
				if rep := b.keepAll(b.all(p)); len(rep.Kept) != 2 || len(rep.Refused) != 0 {
					t.Errorf("%+v", rep)
				}
				want(t, "kept", b.read("web/node_modules/a/501"), "501\n")
			})
		})
	}
}

// changeMany rewrites n files of the package big, which newLarge puts there.
func changeMany(n int) string {
	return fmt.Sprintf("for i in $(seq %d); do echo new > node_modules/big/$i; done", n)
}

func newLarge(t *testing.T, e *engine) *box {
	t.Helper()
	files := map[string]string{"package-lock.json": "{}\n", "node_modules/big/gone": "g\n", "node_modules/kept/i.js": "k\n"}
	for i := range MaxFolderFiles + 1 {
		files[fmt.Sprint("node_modules/big/", i+1)] = "old\n"
	}
	return withInstalls(t, e, files)
}

// TestFolderThatStays: a plain install over the limit takes nothing of the folder
// out of the sandbox, not even a new package, and the last check sees all of it.
func TestFolderThatStays(t *testing.T) {
	const more = "; rm node_modules/big/gone; echo '{\"packages\":{}}' > package-lock.json; " + npmLine
	for name, tc := range map[string]struct {
		install, then string
		files         int
		why           string
		more          bool
	}{
		"too many files":      {install: changeMany(MaxFolderFiles) + more, files: MaxFolderFiles + 2, why: "more than the 500"},
		"one large file":      {install: "head -c 17000000 /dev/zero > node_modules/big/1" + more, files: 3, why: "one of them larger than 16 MB"},
		"a folder of its own": {install: "cp -r node_modules/kept k; rm -rf node_modules; mkdir -p node_modules/big; mv k node_modules/kept; " + changeMany(MaxFolderFiles) + "; " + npmLine + "; echo '{\"packages\":{}}' > package-lock.json", files: MaxFolderFiles + 2, why: "more than the 500"},
		"and a later change":  {install: changeMany(MaxFolderFiles) + more, then: "mkdir -p node_modules/.vite && echo c > node_modules/.vite/c; echo x > node_modules/big/x", files: MaxFolderFiles + 3, why: "more than the 500", more: true},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newLarge(t, e)
				b.install(tc.install)
				if tc.then != "" {
					b.run(tc.then)
				}
				b.run("mkdir src; echo s > src/s.js")
				check := func(what string, p Packages) {
					t.Helper()
					if len(p.Stays) != 1 || len(p.Others) != 0 || len(p.Caches) != 0 {
						t.Fatalf("%s: %+v", what, p)
					}
					// npm rewrites an unchanged file too, so it can count.
					s := p.Stays[0]
					if s.Path != "node_modules" || s.Files < tc.files || s.Files > tc.files+2 || !strings.Contains(s.Why, tc.why) || s.More != tc.more {
						t.Errorf("%s: %+v, want %d files", what, s, tc.files)
					}
					want(t, what, said(p), "package-lock.json  0 packages listed, none added")
				}
				p := b.preview()
				check("without a plan", p.Packages)
				want(t, "offers", offers(p), "package-lock.json src/s.js")
				if len(p.Folders)+len(p.Refused)+len(p.Conflicts) != 0 {
					t.Errorf("%+v %+v", p.Folders, p.Refused)
				}
				list, packages, err := b.l.Leftovers(context.Background())
				if err != nil || len(list) != 2 {
					t.Fatalf("%+v %v", list, err)
				}
				check("with a plan", packages)

				recheck := func(stays ...string) string {
					var out bytes.Buffer
					const see = "cat node_modules/big/2 node_modules/a/i.js node_modules/kept/i.js src/s.js 2>/dev/null; readlink node_modules/.bin/a; ls node_modules/big/gone node_modules/.vite 2>/dev/null; echo x > node_modules/kept/i.js"
					if _, _, err := b.l.Recheck(context.Background(), Check{Line: see, Files: []string{"src/s.js"}, Stays: stays, Out: &out}); err != nil {
						t.Fatal(err)
					}
					return out.String()
				}
				text := "new\n"
				if name == "one large file" {
					text = "old\n"
				}
				want(t, "the last check", recheck("node_modules"), text+"a\nk\ns\n../a/i.js\n")
				want(t, "a check without them", recheck(), "old\nk\ns\nnode_modules/big/gone\n")
				if rep := b.keepLeft(nil, "node_modules", "node_modules/a", "node_modules/big/1"); len(rep.Kept) != 0 {
					t.Errorf("kept %s", kept(rep))
				}
				if rep := b.keepAll(b.all(p)); kept(rep) != "package-lock.json src/s.js" {
					t.Errorf("kept %s, %+v", kept(rep), rep.Refused)
				}
				want(t, "an old package", b.read("node_modules/big/2")+b.read("node_modules/big/gone"), "old\ng\n")
				if exists(b.path("node_modules/a")) || exists(b.path("node_modules/.bin")) {
					t.Error("a part of the new install is in the project")
				}
			})
		})
	}
}

// TestLargeChangeWithoutAnInstall: nothing brings it back, so there is no command
// to name, and the folder is refused.
func TestLargeChangeWithoutAnInstall(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newLarge(t, e)
		b.run(changeMany(MaxFolderFiles+1) + "; mkdir node_modules/a; echo a > node_modules/a/i.js; echo s > s.js")
		p := b.preview()
		if len(p.Stays)+len(p.Others)+len(p.Folders) != 0 || len(p.Refused) != 1 || p.Refused[0].Path != "node_modules" {
			t.Errorf("%+v %+v", p.Packages, p.Refused)
		}
		want(t, "offers", offers(p), "s.js")
		if e := b.leftovers()["node_modules"]; !e.Never || !strings.HasPrefix(e.Reason, "it has 501 changed files") {
			t.Errorf("%+v", e)
		}
		if rep := b.keepLeft(nil, "node_modules", "s.js"); kept(rep) != "s.js" || refused(rep) == "" {
			t.Errorf("%s, %s", kept(rep), refused(rep))
		}
	})
}

// TestFoldersCountAlone: the files of packages below a folder do not count for the
// folder.
func TestFoldersCountAlone(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := withInstalls(t, e, map[string]string{"web/node_modules/a/i.js": "a\n"})
		b.run("for i in $(seq 300); do echo x > web/node_modules/a/$i; echo x > web/$i; done")
		if p := b.preview(); len(p.Refused) != 0 || len(p.Offers) != 600 {
			t.Errorf("%d offers, %+v", len(p.Offers), p.Refused)
		}
		groups, _ := Groups(values(b.leftovers()))
		names := []string{}
		for _, g := range groups {
			names = append(names, fmt.Sprintf("%s %d %v", g.Name, g.Files, g.TooMany))
		}
		slices.Sort(names)
		want(t, "groups", strings.Join(names, ", "), "web 300 false, web/node_modules 300 false")
	})
}

// TestCommandToRun is the lock file's when there is one, and else the approved
// commands.
func TestCommandToRun(t *testing.T) {
	npm := func(text, again string) *PlainInstall {
		return &PlainInstall{Text: text, Folders: []string{"node_modules"}, Locks: []string{"package-lock.json", "npm-shrinkwrap.json"}, Again: again}
	}
	pip := &PlainInstall{Text: "pip install x", Folders: []string{"venv"}}
	for name, tc := range map[string]struct {
		dir      string
		installs []*PlainInstall
		lock     string
		staged   map[string]bool
		want     string
	}{
		"a lock file":             {installs: []*PlainInstall{npm("npm install a", "npm install")}, lock: "package-lock.json", want: "npm install"},
		"a new one is kept":       {installs: []*PlainInstall{npm("npm install a", "npm install")}, staged: map[string]bool{"package-lock.json": true}, want: "npm install"},
		"none":                    {installs: []*PlainInstall{npm("npm install a", "npm install")}, want: "npm install a"},
		"it is deleted":           {installs: []*PlainInstall{npm("npm install a", "npm install")}, lock: "package-lock.json", staged: map[string]bool{"package-lock.json": false}, want: "npm install a"},
		"two installs":            {installs: []*PlainInstall{npm("npm install a", "npm install --legacy-peer-deps"), npm("npm install b --ignore-scripts", "npm install --ignore-scripts")}, lock: "package-lock.json", want: "npm install --legacy-peer-deps --ignore-scripts"},
		"two without a lock file": {installs: []*PlainInstall{npm("npm install a", "npm install"), npm("npm install b", "npm install")}, want: "npm install a && npm install b"},
		"no lock files at all":    {installs: []*PlainInstall{pip}, want: "pip install x"},
		"below":                   {dir: "my web", installs: []*PlainInstall{npm("npm install a", "npm install")}, lock: "my web/package-lock.json", want: "(cd 'my web' && npm install)"},
		"below without":           {dir: "web", installs: []*PlainInstall{npm("npm install a", "npm install")}, want: "(cd web && npm install a)"},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				files := map[string]string{}
				top := tc.installs[0].Folders[0]
				if tc.dir != "" {
					top = tc.dir + "/" + top
				}
				for i := range MaxFolderFiles + 1 {
					files[fmt.Sprint(top, "/big/", i)] = "old\n"
				}
				if tc.lock != "" {
					files[tc.lock] = "{}\n"
				}
				b := newBox(t, e, files)
				for i, in := range tc.installs {
					in := *in
					in.Dir = b.path(tc.dir)
					b.runCmd(Command{Line: fmt.Sprintf("cd '%s'; for i in $(seq %d %d); do echo x > big/$i; done; echo x > by%d", b.path(top), i, MaxFolderFiles*(1-i), i), Network: true, Install: &in})
				}
				p := b.preview()
				if len(p.Stays) != 1 || p.Stays[0].More {
					t.Fatalf("%+v", p.Packages)
				}
				want(t, "the command", ToRun(p.Stays, tc.staged), tc.want)
			})
		})
	}
}

// TestTrackedPackages: a folder in which git tracks a file is like any other
// folder of the project.
func TestTrackedPackages(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"vendor/a/b/c.php": "old\n", "web/vendor/a/b/c.php": "old\n"})
		git(t, b.project, "init", "-q")
		git(t, b.project, "add", "vendor")
		in := &PlainInstall{Text: "composer install", Dir: b.project, Folders: []string{"vendor"}, Locks: []string{"composer.lock"}}
		b.runCmd(Command{Line: "for at in . web; do cd $at; echo new >> vendor/a/b/c.php; mkdir -p vendor/x/y vendor/a/b/.cache; echo y > vendor/x/y/y.php; echo c > vendor/a/b/.cache/c; done; cd ..; echo {} > composer.lock", Network: true, Install: in})
		p := b.preview()
		want(t, "the packages", said(p.Packages), "2 packages, 3 files in web/vendor\n1 package was there before: 1 file replaced, 0 deleted\ncomposer.lock")
		diffs := map[string]string{}
		for _, o := range p.Offers {
			if strings.HasPrefix(o.Path, "vendor/") {
				diffs[o.Path] = o.Diff
				if o.Install || o.Other {
					t.Errorf("%s is sorted", o.Path)
				}
			}
		}
		if len(diffs) != 3 || !strings.Contains(diffs["vendor/a/b/c.php"], "+new") || !strings.Contains(diffs["vendor/x/y/y.php"], "+y") || diffs["vendor/a/b/.cache/c"] == "" {
			t.Errorf("%+v", diffs)
		}
		// The limit is the one of every folder, and the reason too.
		b.run("for i in $(seq 501); do echo x > vendor/a/b/$i; done")
		if p := b.preview(); len(p.Stays) != 0 || len(p.Refused) != 1 || p.Refused[0].Path != "vendor" || strings.Contains(offers(p), " vendor/") {
			t.Errorf("%+v %+v", p.Refused, p.Stays)
		}
		// git is asked again for each question.
		git(t, b.project, "rm", "-q", "-r", "--cached", "vendor")
		if p := b.preview(); len(p.Refused) != 0 || len(p.Stays) != 1 || p.Stays[0].Path != "vendor" || !p.Stays[0].More {
			t.Errorf("%+v %+v", p.Refused, p.Stays)
		}
	})
}

func TestOwnFolders(t *testing.T) {
	in := &PlainInstall{Folders: []string{"node_modules"}, Locks: []string{"package-lock.json"}}
	for _, tc := range []struct {
		dir, rel string
		want     bool
	}{
		{".", "node_modules/a/i.js", true}, {"web", "node_modules/a/i.js", true}, {"web", "web/node_modules/a/i.js", true}, {".", "web/node_modules/a/i.js", true},
		{"web", "api/node_modules/a/i.js", false}, {"web", "website/node_modules/a", false}, {".", "vendor/a/b/c", false}, {".", "src/a.js", false},
		{".", "package-lock.json", true}, {"web", "api/package-lock.json", false}, {".", "yarn.lock", false},
	} {
		if got := in.owns(tc.dir, tc.rel); got != tc.want {
			t.Errorf("an install in %s owns %s: %v", tc.dir, tc.rel, got)
		}
	}
}

// TestLockFileOfAnInstall: a long lock file asks only for odd packages, and only
// while it is as the install left it. A registry counts when the project had set
// it before the turn.
func TestLockFileOfAnInstall(t *testing.T) {
	const entry = `"node_modules/%s":{"version":"1.0.0","resolved":"%s/x.tgz"}`
	write := func(name, host string) string {
		return fmt.Sprintf(`printf '%%s' '{"packages":{%s,%s}}' > package-lock.json`, fmt.Sprintf(entry, "good", "https://registry.npmjs.org"), fmt.Sprintf(entry, name, host))
	}
	for name, tc := range map[string]struct {
		install, then, npmrc string
		reason, show         string
	}{
		"registry":           {install: write("x", "https://registry.npmjs.org")},
		"of the project":     {install: write("x", "https://npm.example.test"), npmrc: "registry=https://npm.example.test/\n"},
		"of nobody":          {install: write("x", "https://npm.example.test"), reason: "1 package in it with an address that is not at registry.npmjs.org", show: "node_modules/x 1.0.0\n  address \"https://npm.example.test/x.tgz\"\n  a server that is no registry of this project"},
		"plain http":         {install: write("x", "http://registry.npmjs.org"), reason: "1 package in it", show: "node_modules/x 1.0.0\n  address \"http://registry.npmjs.org/x.tgz\"\n  plain http, which others on the way can change"},
		"no lock file":       {install: "echo '{' > package-lock.json", reason: "it cannot be read as a lock file"},
		"changed by a write": {install: write("x", "https://evil.test"), then: "echo >> package-lock.json"},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				files := map[string]string{"package.json": "{}\n"}
				if tc.npmrc != "" {
					files[".npmrc"] = tc.npmrc
				}
				b := withInstalls(t, e, files)
				b.install(tc.install)
				if tc.then != "" {
					b.run(tc.then)
				}
				p := b.preview()
				if len(p.Offers) != 1 || !strings.HasPrefix(p.Offers[0].Reason, tc.reason) || (tc.reason == "") != (p.Offers[0].Reason == "") {
					t.Fatalf("%+v", p.Offers)
				}
				// Shown is what the text says, without the marks around it.
				if show := strings.ReplaceAll(p.Offers[0].Show, `"`, ""); show != strings.ReplaceAll(tc.show, `"`, "") {
					t.Errorf("shows %q, want %q", show, tc.show)
				}
				if p.Offers[0].Install != (tc.then == "") {
					t.Errorf("as the install left it: %v", p.Offers[0].Install)
				}
			})
		})
	}
	// The rule reads the file, so it is the same after a longer command, and with
	// "work" in it the file is like any other.
	for name, tc := range map[string]struct {
		run    func(b *box)
		other  bool
		reason string
	}{
		"a longer command":            {func(b *box) { b.runCmd(Command{Line: write("x", "https://registry.npmjs.org"), Network: true}) }, true, ""},
		"a longer command, of nobody": {func(b *box) { b.runCmd(Command{Line: write("x", "https://evil.test"), Network: true}) }, false, "1 package in it with an address"},
		"then a write": {func(b *box) {
			b.runCmd(Command{Line: write("x", "https://registry.npmjs.org"), Network: true})
			b.run("echo >> package-lock.json")
		}, false, ""},
		"offline":           {func(b *box) { b.run(write("x", "https://registry.npmjs.org")) }, false, ""},
		"another lock file": {func(b *box) { b.runCmd(Command{Line: "echo x > yarn.lock", Network: true}) }, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := withInstalls(t, e, map[string]string{"package.json": "{}\n"})
				tc.run(b)
				p := b.preview()
				if len(p.Offers) != 1 || !strings.HasPrefix(p.Offers[0].Reason, tc.reason) || (tc.reason == "") != (p.Offers[0].Reason == "") {
					t.Fatalf("%+v", p.Offers)
				}
				if o := p.Offers[0]; o.Other != tc.other || o.Install || (len(p.OtherLocks) == 1) != tc.other || (o.Show != "") != (tc.reason != "") {
					t.Errorf("%+v %+v", o, p.OtherLocks)
				}
			})
		})
	}
	t.Run("a yes counts for one version", func(t *testing.T) {
		onEachParallel(t, func(t *testing.T, e *engine) {
			b := withInstalls(t, e, map[string]string{"package.json": "{}\n"})
			b.runCmd(Command{Line: npmLine + "; " + write("x", "https://registry.npmjs.org"), Network: true})
			p := b.preview()
			if again := b.preview(); again.Version != p.Version {
				t.Error("the version changes by itself")
			}
			b.runCmd(Command{Line: write("y", "https://registry.npmjs.org"), Network: true})
			if now := b.preview(); len(now.OtherLocks) != 1 || now.Version == p.Version {
				t.Errorf("another lock file has the same version: %+v", now.OtherLocks)
			}
		})
	})
	t.Run("set after the turn began", func(t *testing.T) {
		onEachParallel(t, func(t *testing.T, e *engine) {
			b := withInstalls(t, e, map[string]string{"package.json": "{}\n"})
			_ = b.l.Close()
			since := time.Now()
			time.Sleep(20 * time.Millisecond)
			put(t, b.path(".npmrc"), "registry=https://npm.example.test/\n")
			old := since.Add(-time.Hour)
			if err := os.Chtimes(b.path(".npmrc"), old, old); err != nil {
				t.Fatal(err)
			}
			b.reopen(Turn{Since: since})
			b.install(write("x", "https://npm.example.test"))
			if p := b.preview(); len(p.Offers) != 1 || p.Offers[0].Reason == "" {
				t.Errorf("%+v", p.Offers)
			}
		})
	})
}
