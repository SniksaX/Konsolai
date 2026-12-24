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
func TestManyInstalledFiles(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"x": "x\n"})
		b.install(fmt.Sprintf("mkdir -p node_modules/a; for i in $(seq %d); do echo $i > node_modules/a/$i; done", MaxFolderFiles+1))
		p := b.preview()
		if len(p.Installs)+len(p.Others)+len(p.Offers) != 0 || len(p.Refused) != 1 || p.Refused[0].Path != "node_modules" {
			t.Errorf("%+v %+v", p.Packages, p.Refused)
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
		"of nobody":          {install: write("x", "https://npm.example.test"), reason: "1 package in it not from registry.npmjs.org", show: "node_modules/x 1.0.0\n  from \"https://npm.example.test/x.tgz\"\n  a server that is no registry of this project"},
		"plain http":         {install: write("x", "http://registry.npmjs.org"), reason: "1 package in it", show: "node_modules/x 1.0.0\n  from \"http://registry.npmjs.org/x.tgz\"\n  plain http, which others on the way can change"},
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
